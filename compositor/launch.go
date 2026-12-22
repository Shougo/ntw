package compositor

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A launch is a program started by "spawn" with options that say where
// its window goes:
//
//	spawn --workspace 2 --app-id firefox firefox
//
// Unlike a rule, it places one window, the first that the program opens;
// the program's later windows open as usual. A file of such commands
// ("ntwctl session" writes one) starts a session's programs in place.
type launch struct {
	pid       int    // of the shell that runs the command
	cmd       string // the command, for "session"
	seq       int    // counts launches: tabs keep this order
	workspace int    // 1-based; 0 is the one on screen when the window opens
	appID     string // "" for any
	floating  bool
	noFocus   bool // do not become the workspace's current tab
	expires   time.Time
}

// launchTimeout is how long a launch waits for its window. It is long
// enough for many programs starting at once at login, and short enough
// that a program that opened no window does not catch, by its app_id, one
// opened much later.
const launchTimeout = time.Minute

// launches are the launches waiting for their windows.
type launches struct {
	waiting []launch // in the order of seq
	lastSeq int
	// placed has the seq of the tabs placed since something was last
	// waiting. They open in any order; this puts them in the order they
	// were launched.
	placed map[View]int
	// commands has the command that opened each window, while it is open.
	commands map[View]string
}

// parseSpawn splits the arguments of "spawn" into its options and the
// shell command. placed says whether there was an option.
func parseSpawn(args []string) (l launch, cmd string, placed bool, err error) {
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i], "--"); i++ {
		switch args[i] {
		case "--floating":
			l.floating = true
		case "--no-focus":
			l.noFocus = true
		case "--workspace", "--app-id":
			if i+1 == len(args) {
				return l, "", false, fmt.Errorf("%s wants a value", args[i])
			}
			if args[i] == "--app-id" {
				l.appID = args[i+1]
			} else if l.workspace, err = workspaceNumber(args[i+1]); err != nil {
				return l, "", false, err
			}
			i++
		default:
			return l, "", false, fmt.Errorf("unknown option %q", args[i])
		}
	}
	if i == len(args) {
		return l, "", false, fmt.Errorf("want a command")
	}
	return l, strings.Join(args[i:], " "), i > 0, nil
}

func cmdSpawn(s *Server, args []string) (string, error) {
	l, cmd, placed, err := parseSpawn(args)
	if err != nil {
		return "", err
	}
	pid, err := startShell(cmd)
	if err != nil {
		return "", err
	}
	if placed {
		l.pid, l.cmd = pid, cmd
		s.launches.add(l, time.Now())
	}
	return "", nil
}

func (ls *launches) add(l launch, now time.Time) {
	ls.expire(now)
	ls.lastSeq++
	l.seq = ls.lastSeq
	l.expires = now.Add(launchTimeout)
	ls.waiting = append(ls.waiting, l)
}

// expire drops the launches that waited too long. When none is left, the
// order of the tabs placed so far no longer matters: the user may have
// moved them since.
func (ls *launches) expire(now time.Time) {
	ls.waiting = slices.DeleteFunc(ls.waiting, func(l launch) bool { return !now.Before(l.expires) })
	if len(ls.waiting) == 0 {
		ls.placed = nil
	}
}

// pending says whether a launch still waits for its window.
func (ls *launches) pending() bool {
	ls.expire(time.Now())
	return len(ls.waiting) > 0
}

// find returns the launch that a window of process pid belongs to, nil
// for none. parent returns the parent of a process, 0 when unknown.
//
// The window belongs to the launch whose shell is the process or one of
// its ancestors. A program that hands over to an instance already running
// (browsers, ghostty), detaches itself, or shows its window through
// another process (X11 programs, through xwayland-satellite) is not found
// that way; then it is the first launch that names the window's app_id.
func (ls *launches) find(pid int, appID string, now time.Time, parent func(int) int) *launch {
	ls.expire(now)
	if len(ls.waiting) == 0 {
		return nil
	}
	for p, n := pid, 0; p > 1 && n < 64; p, n = parent(p), n+1 {
		for i := range ls.waiting {
			l := &ls.waiting[i]
			// With another app_id it is a splash screen or the like.
			if l.pid == p && (l.appID == "" || l.appID == appID) {
				return l
			}
		}
	}
	for i := range ls.waiting {
		if l := &ls.waiting[i]; l.appID != "" && l.appID == appID {
			return l
		}
	}
	return nil
}

// take removes the launch with the given seq from the waiting ones.
func (ls *launches) take(seq int) {
	ls.waiting = slices.DeleteFunc(ls.waiting, func(l launch) bool { return l.seq == seq })
}

// position is where a tab with the given seq goes among items: after the
// last tab launched before it, or else before the first launched after
// it, or else at def.
func (ls *launches) position(items []View, seq, def int) int {
	found := false
	for i, v := range items {
		switch o := ls.placed[v]; {
		case o == 0:
		case o < seq:
			def = i + 1
			found = true
		case !found:
			def = i
			found = true
		}
	}
	return def
}

// launchOf returns the launch that the window v belongs to, nil for none.
// It keeps waiting: a window is asked about before it maps, too.
// A dialog belongs to its parent.
func (s *Server) launchOf(v View) *launch {
	if len(s.launches.waiting) == 0 || v.Dialog() {
		return nil
	}
	return s.launches.find(v.PID(), v.AppID(), time.Now(), parentPID)
}

// addLaunched adds the mapped window v where its launch l says. n is the
// workspace, as for addView.
func (s *Server) addLaunched(v View, l launch, n int) {
	ls := &s.launches
	ls.take(l.seq)
	if ls.commands == nil {
		ls.commands = map[View]string{}
	}
	ls.commands[v] = l.cmd
	debugf("launch: app_id=%q workspace=%d", v.AppID(), n)
	if v.Floating() {
		s.addFloatView(v, n)
		return
	}
	t := s.ws.Tabs(n)
	t.Insert(ls.position(t.Items(), l.seq, t.AfterCurrent()), v, !l.noFocus)
	if ls.placed == nil {
		ls.placed = map[View]int{}
	}
	ls.placed[v] = l.seq
	s.arrange()
}

// parentPID returns the parent of process pid, 0 when it is unknown.
func parentPID(pid int) int {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	return statParent(string(b))
}

// statParent reads the parent from /proc/PID/stat: "PID (NAME) STATE
// PPID ...", where NAME may hold spaces and parentheses.
func statParent(stat string) int {
	f := strings.Fields(stat[strings.LastIndexByte(stat, ')')+1:])
	if len(f) < 2 {
		return 0
	}
	ppid, _ := strconv.Atoi(f[1])
	return ppid
}
