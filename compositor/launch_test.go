package compositor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseSpawn(t *testing.T) {
	l, cmd, placed, err := parseSpawn([]string{"--workspace", "2", "--app-id", "foot", "--no-focus", "foot", "--title", "a"})
	if err != nil || !placed || cmd != "foot --title a" || l.workspace != 2 || l.appID != "foot" || !l.noFocus || l.floating {
		t.Errorf("got %+v, %q, %v, %v", l, cmd, placed, err)
	}
	if _, cmd, placed, err := parseSpawn([]string{"foot"}); err != nil || placed || cmd != "foot" {
		t.Errorf("plain command: %q, %v, %v", cmd, placed, err)
	}
	for _, args := range [][]string{
		nil,
		{"--floating"},
		{"--workspace"},
		{"--workspace", "11", "foot"},
		{"--app-id"},
		{"--frob", "foot"},
	} {
		if _, _, _, err := parseSpawn(args); err == nil {
			t.Errorf("%q: no error", args)
		}
	}
}

func TestLaunchFind(t *testing.T) {
	now := time.Now()
	// 100 and 200 are the shells; 101 and 201 their children, 102 a
	// grandchild.
	parents := map[int]int{101: 100, 102: 101, 201: 200, 100: 10, 200: 10, 10: 1}
	parent := func(pid int) int { return parents[pid] }
	var ls launches
	ls.add(launch{pid: 100, workspace: 1, appID: "a"}, now)
	ls.add(launch{pid: 200, workspace: 2, appID: "b"}, now)
	ls.add(launch{pid: 300, workspace: 3, appID: "b"}, now)

	ws := func(pid int, appID string) int {
		if l := ls.find(pid, appID, now, parent); l != nil {
			return l.workspace
		}
		return 0
	}
	for _, c := range []struct {
		pid   int
		appID string
		want  int
	}{
		{100, "a", 1},      // the shell became the program
		{102, "a", 1},      // a wrapper script's child
		{201, "b", 2},      // the process decides before the app_id
		{300, "b", 3},      // so a later launch may get its window first
		{999, "b", 2},      // another process: the first with the app_id
		{101, "splash", 0}, // not the window waited for
		{999, "", 0},
		{0, "c", 0},
	} {
		if got := ws(c.pid, c.appID); got != c.want {
			t.Errorf("pid %d app_id %q: workspace %d, want %d", c.pid, c.appID, got, c.want)
		}
	}

	ls.take(2)
	if got := ws(999, "b"); got != 3 {
		t.Errorf("after taking the first b: workspace %d, want 3", got)
	}
	if l := ls.find(100, "a", now.Add(launchTimeout), parent); l != nil || len(ls.waiting) != 0 {
		t.Error("a launch waits longer than launchTimeout")
	}
}

func TestStatParent(t *testing.T) {
	for stat, want := range map[string]int{
		"42 (foot) S 41 42 42 0":      41,
		"42 (a) S 7 (b) S 41 42 42 0": 41,
		"42 (foot)":                   0,
		"":                            0,
	} {
		if got := statParent(stat); got != want {
			t.Errorf("%q: %d, want %d", stat, got, want)
		}
	}
}

// Whatever order the windows open in, the tabs end up in the order they
// were launched, with the right one current.
func TestHeadlessLaunchOrder(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	user := &testView{title: "user", appID: "user"}
	s.addView(user, 0)
	for _, order := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		vs := []*testView{{title: "a", pid: 900}, {title: "b", pid: 901}, {title: "c", pid: 902}}
		for i, v := range vs {
			s.launches.add(launch{pid: v.pid, workspace: 2, noFocus: i != 1}, time.Now())
		}
		for _, i := range order {
			l := s.launchOf(vs[i])
			if l == nil {
				t.Fatalf("%v: no launch for %s", order, vs[i].title)
			}
			s.addLaunched(vs[i], *l, l.workspace)
		}
		var got []string
		for _, v := range s.ws.Tabs(2).Items() {
			got = append(got, v.Title())
		}
		cur, _ := s.ws.Tabs(2).Current()
		if strings.Join(got, "") != "abc" || cur != View(vs[1]) {
			t.Errorf("opened in order %v: tabs %v, current %v", order, got, cur.Title())
		}
		if s.focused != View(user) || s.ws.Number() != 1 {
			t.Errorf("opened in order %v: the screen changed", order)
		}
		for _, v := range vs {
			s.removeView(v)
		}
	}
	// A dialog is not the window a launch waits for.
	s.launches.add(launch{pid: 900}, time.Now())
	if s.launchOf(&testView{pid: 900, dialog: true}) != nil {
		t.Error("a dialog took the launch")
	}
}

func TestHeadlessSession(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	s.addView(&testView{title: "a\nb", appID: "x y"}, 2)
	s.addView(&testView{title: "current", appID: "cur"}, 2)
	s.addFloatView(&testView{title: "float", floating: true}, 3)
	s.addFloatView(&testView{title: "dialog", floating: true, dialog: true}, 3)
	run(t, s, "workspace", "3")

	var got []string
	for _, l := range strings.Split(run(t, s, "session"), "\n") {
		if strings.Contains(l, "ntwctl ") && !strings.Contains(l, `"ntwctl`) || l == "# a b" {
			got = append(got, l)
		}
	}
	want := []string{
		"# a b",
		"# ntwctl spawn --workspace 2 --app-id 'x y' --no-focus COMMAND",
		"# ntwctl spawn --workspace 2 --app-id cur COMMAND",
		"# ntwctl spawn --workspace 3 --floating COMMAND",
		"ntwctl workspace 3",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommandLine(t *testing.T) {
	for _, c := range []struct{ cmdline, exe, cwd, want string }{
		{"firefox\x00", "/usr/lib/firefox/firefox", "", "firefox"},
		{"nvim\x00it's a file\x00\x00", "/usr/bin/nvim", "/home/me/a b", `cd '/home/me/a b' && nvim 'it'\''s a file' ''`},
		{"mpv\x00a\x00\x00b\x00", "/usr/bin/mpv", "/", "mpv a '' b"},
		{"/opt/chrome/chrome --x=1 http://a/?b&c", "/opt/chrome/chrome", "", "/opt/chrome/chrome --x=1 'http://a/?b&c'"},
		{"/opt/My App/app\x00", "/opt/My App/app", "", "'/opt/My App/app'"},
		{"./ng\x00", "/home/me/ng/ng", "", "/home/me/ng/ng"},
		{"xwayland-satellite\x00:0\x00", "/usr/bin/xwayland-satellite", "", ""},
		{"", "", "", ""},
	} {
		if got := commandLine(c.cmdline, c.exe, c.cwd); got != c.want {
			t.Errorf("%q: got %s, want %s", c.cmdline, got, c.want)
		}
	}
}

func TestHeadlessAutosave(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	path := filepath.Join(t.TempDir(), "session")
	saved := func() string {
		b, _ := os.ReadFile(path)
		return string(b)
	}
	refused(t, s, "session", "autosave", "relative")
	refused(t, s, "session", "autosave", path, "more")
	refused(t, s, "session", "frob")
	run(t, s, "session", "autosave", path)
	if !strings.Contains(saved(), "ntwctl workspace 1\n") {
		t.Errorf("not saved at once: %q", saved())
	}

	// A launched window keeps its command. Nothing is saved until the
	// window is there.
	v := &testView{title: "v", pid: 900, appID: "v"}
	s.launches.add(launch{pid: 900, cmd: "flatpak run v", workspace: 2}, time.Now())
	run(t, s, "workspace", "3")
	if err := s.autosave.save(); err != nil || strings.Contains(saved(), "workspace 3") {
		t.Errorf("saved while a launch waits: %v", err)
	}
	s.addLaunched(v, *s.launchOf(v), 2)
	if err := s.autosave.save(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saved(), "\nntwctl spawn --workspace 2 --app-id v 'flatpak run v'\n") {
		t.Errorf("saved %q", saved())
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", fi.Mode(), err)
	}
	s.removeView(v)
	if len(s.launches.commands) != 0 {
		t.Error("the command of a closed window is kept")
	}

	run(t, s, "session", "autosave")
	if _, err := os.Stat(path); !os.IsNotExist(err) || s.autosave != nil {
		t.Errorf("still there after stopping: %v", err)
	}
}
