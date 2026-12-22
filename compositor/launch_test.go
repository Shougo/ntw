package compositor

import (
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
