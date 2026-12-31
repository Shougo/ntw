package compositor

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// These tests run ntw's Server on wlroots' headless backend, as the
// smoke test does, but call its methods directly: the layout, the
// choice of the primary output and the output commands are checked
// against real outputs, with windows the test makes up (testView).
//
// They need a real wlroots; the build here links a stub, whose
// functions do nothing. CI sets NTW_TEST_HEADLESS=1, where go test
// links Arch Linux's wlroots0.20.

// newHeadlessServer starts a Server with outputs headless outputs at
// scale 1. It returns their names in the order they are placed, left to
// right; wlroots numbers headless outputs across the whole test run
// (HEADLESS-1, HEADLESS-2, then HEADLESS-3 in the next test).
func newHeadlessServer(t *testing.T, outputs int) (*Server, []string) {
	t.Helper()
	if os.Getenv("NTW_TEST_HEADLESS") != "1" {
		t.Skip("needs a real wlroots: set NTW_TEST_HEADLESS=1")
	}
	// wlroots is not thread-safe: keep every call on one thread.
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("WLR_BACKENDS", "headless")
	t.Setenv("WLR_RENDERER", "pixman")
	t.Setenv("WLR_HEADLESS_OUTPUTS", strconv.Itoa(outputs))
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	s, err := NewServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Destroy)
	if _, err := s.Start(); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, o := range s.outputs {
		names = append(names, o.name)
	}
	if len(names) != outputs {
		t.Fatalf("%d outputs, want %d", len(names), outputs)
	}
	return s, autoOrder(names)
}

// line is how "output" lists the output named name, at its size now.
func line(t *testing.T, s *Server, name, rest string) string {
	t.Helper()
	o := outputNamed(t, s, name)
	return fmt.Sprintf("%s %dx%d %s", name, int(o.wlr.width), int(o.wlr.height), rest)
}

// run runs an ntwctl command and fails the test if it fails.
func run(t *testing.T, s *Server, cmd ...string) string {
	t.Helper()
	out, err := s.runCommand(cmd)
	if err != nil {
		t.Fatalf("%q: %v", cmd, err)
	}
	return out
}

// refused runs an ntwctl command that must fail.
func refused(t *testing.T, s *Server, cmd ...string) {
	t.Helper()
	if _, err := s.runCommand(cmd); err == nil {
		t.Errorf("%q succeeded", cmd)
	}
}

func outputNamed(t *testing.T, s *Server, name string) *output {
	t.Helper()
	for _, o := range s.outputs {
		if o.name == name {
			return o
		}
	}
	t.Fatalf("no output %s", name)
	return nil
}

func primaryName(s *Server) string {
	if s.primary == nil {
		return ""
	}
	return s.primary.name
}

func wantLines(t *testing.T, got string, want ...string) {
	t.Helper()
	if lines := strings.Split(got, "\n"); !slices.Equal(lines, want) {
		t.Errorf("got\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

func TestHeadlessOutputsAtStart(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	left, right := out[0], out[1]
	// Placed side by side by name; the first by name has the tabs.
	w := outputNamed(t, s, left).box().w
	wantLines(t, run(t, s, "output"),
		line(t, s, left, "at 0,0 scale 1 power on primary"),
		line(t, s, right, fmt.Sprintf("at %d,0 scale 1 power on", w)))
	if b := outputNamed(t, s, right).box(); b.x != w || b.y != 0 || b.w == 0 || b.h == 0 {
		t.Errorf("%s box = %v", right, b)
	}
}

func TestHeadlessDisableAndEnable(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	left, right := out[0], out[1]
	w := outputNamed(t, s, left).box().w
	run(t, s, "output", left, "disable")
	wantLines(t, run(t, s, "output"),
		line(t, s, left, "scale 1 power off disabled"),
		line(t, s, right, "at 0,0 scale 1 power on primary"))
	refused(t, s, "output", right, "disable")
	refused(t, s, "output", "*", "disable")
	if primaryName(s) != right {
		t.Errorf("primary %q after the refusals, want %s", primaryName(s), right)
	}

	// Back at the left; the tabs stay where they are, as neither
	// output is built in or preferred.
	run(t, s, "output", left, "enable")
	wantLines(t, run(t, s, "output"),
		line(t, s, left, "at 0,0 scale 1 power on"),
		line(t, s, right, fmt.Sprintf("at %d,0 scale 1 power on primary", w)))

	run(t, s, "output", left, "primary")
	if primaryName(s) != left {
		t.Errorf("primary %q, want %s", primaryName(s), left)
	}
	// The preferred output takes the tabs back when enabled again.
	run(t, s, "output", left, "disable")
	if primaryName(s) != right {
		t.Errorf("primary %q while %s is disabled", primaryName(s), left)
	}
	run(t, s, "output", left, "enable")
	if primaryName(s) != left {
		t.Errorf("primary %q after enable, want %s", primaryName(s), left)
	}
}

func TestHeadlessOutputCommandErrors(t *testing.T) {
	s, out := newHeadlessServer(t, 1)
	refused(t, s, "output", "HDMI-A-1", "disable")
	refused(t, s, "output", "HDMI-A-1", "power", "off")
	refused(t, s, "output", out[0], "scale", "8")
	// A scale for an output not plugged in is kept for later.
	run(t, s, "output", "HDMI-A-1", "scale", "2")
	if scaleFor(s.outputScales, "HDMI-A-1") != 2 {
		t.Error("the scale for HDMI-A-1 was not kept")
	}
}

func TestHeadlessScaleAndPower(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	left, right := out[0], out[1]
	before := outputNamed(t, s, left).box()
	run(t, s, "output", left, "scale", "2")
	half := box{0, 0, before.w / 2, before.h / 2}
	if b := outputNamed(t, s, left).box(); b != half {
		t.Errorf("%s box at scale 2 = %v, want %v", left, b, half)
	}
	// The output right of it moves in.
	wantLines(t, run(t, s, "output"),
		line(t, s, left, "at 0,0 scale 2 power on primary"),
		line(t, s, right, fmt.Sprintf("at %d,0 scale 1 power on", half.w)))

	// Power off keeps the output in the layout and the windows on it.
	run(t, s, "output", left, "power", "off")
	wantLines(t, run(t, s, "output"),
		line(t, s, left, "at 0,0 scale 2 power off primary"),
		line(t, s, right, fmt.Sprintf("at %d,0 scale 1 power on", half.w)))
	run(t, s, "output", left, "power", "toggle")
	if l := run(t, s, "output"); !strings.Contains(l, line(t, s, left, "at 0,0 scale 2 power on")) {
		t.Errorf("power toggle did not turn %s on:\n%s", left, l)
	}
}

// testView is a window for the tests: it records what ntw asks of it.
type testView struct {
	title, appID string
	pid          int
	dialog       bool

	area       box // from Configure
	configured int
	visible    bool
	active     bool
	fullscreen bool
	floating   bool
	geom       box // a floating window's box
	urgent     bool
	closed     bool
	tearing    bool
}

func (v *testView) Title() string            { return v.title }
func (v *testView) AppID() string            { return v.appID }
func (v *testView) PID() int                 { return v.pid }
func (v *testView) Dialog() bool             { return v.dialog }
func (v *testView) Close()                   { v.closed = true }
func (v *testView) Configure(area box)       { v.area = area; v.configured++ }
func (v *testView) Activate(active bool)     { v.active = active }
func (v *testView) SetVisible(visible bool)  { v.visible = visible }
func (v *testView) Surface() *wlrSurface     { return nil }
func (v *testView) Fullscreen() bool         { return v.fullscreen }
func (v *testView) SetFullscreen(on bool)    { v.fullscreen = on }
func (v *testView) Floating() bool           { return v.floating }
func (v *testView) WantsTearing() bool       { return v.tearing }
func (v *testView) Raise()                   {}
func (v *testView) Geometry() box            { return v.geom }
func (v *testView) Limits() sizeLimits       { return sizeLimits{} }
func (v *testView) MoveTo(x, y int)          { v.geom.x, v.geom.y = x, y }
func (v *testView) RequestSize(w, h int)     { v.geom.w, v.geom.h = w, h }
func (v *testView) BeginResize(edges uint32) {}
func (v *testView) EndResize()               {}
func (v *testView) Urgent() bool             { return v.urgent }
func (v *testView) SetUrgent(on bool)        { v.urgent = on }
func (v *testView) SetFloating(on bool, w, h int) {
	v.floating = on
	if on {
		v.geom.w, v.geom.h = w, h
	}
}

// PlaceFloating centers the window in area, as xdgView does for one the
// user has not moved.
func (v *testView) PlaceFloating(area box) {
	v.geom.x = area.x + (area.w-v.geom.w)/2
	v.geom.y = area.y + (area.h-v.geom.h)/2
}

// windowArea is where tabs go on the output named name: below the top bar
// and, docked, above the bottom one.
func windowArea(t *testing.T, s *Server, name string) box {
	t.Helper()
	b := outputNamed(t, s, name).box()
	top, bottom := s.barHeights()
	return box{b.x, b.y + top, b.w, b.h - top - bottom}
}

func TestHeadlessTabs(t *testing.T) {
	s, out := newHeadlessServer(t, 1)
	left := out[0]
	a := &testView{title: "a"}
	b := &testView{title: "b"}
	s.addView(a, 0)
	s.addView(b, 0)

	area := windowArea(t, s, left)
	for _, v := range []*testView{a, b} {
		if v.area != area {
			t.Errorf("%s: area %v, want %v", v.title, v.area, area)
		}
	}
	// The new tab is shown and focused; the other is hidden.
	if !b.visible || !b.active || a.visible || a.active || s.focused != View(b) {
		t.Errorf("after adding b: a visible=%v active=%v, b visible=%v active=%v",
			a.visible, a.active, b.visible, b.active)
	}

	run(t, s, "tab", "prev")
	if !a.visible || !a.active || b.visible || b.active {
		t.Error("tab prev did not show a")
	}
	run(t, s, "tab", "next")
	if !b.visible || a.visible {
		t.Error("tab next did not show b")
	}

	// A window closing gives the focus to the tab before it.
	s.removeView(b)
	if !a.visible || !a.active || s.focused != View(a) {
		t.Error("a did not get the focus back")
	}
	run(t, s, "close")
	if !a.closed {
		t.Error("close did not close the focused window")
	}
}

func TestHeadlessWorkspaces(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	a := &testView{title: "a"}
	b := &testView{title: "b"}
	s.addView(a, 0)
	s.addView(b, 3) // a rule's "workspace 3": the screen stays

	if !a.visible || b.visible || s.ws.Number() != 1 {
		t.Errorf("b opened on workspace 3 took the screen (workspace %d)", s.ws.Number())
	}
	run(t, s, "workspace", "3")
	if a.visible || !b.visible || !b.active {
		t.Error("workspace 3 does not show b")
	}
	run(t, s, "workspace", "prev")
	if s.ws.Number() != 1 || !a.visible {
		t.Errorf("workspace prev went to %d", s.ws.Number())
	}
	// The window goes; the screen stays.
	run(t, s, "tab", "move", "workspace", "5")
	if s.ws.Number() != 1 || a.visible || s.focused != nil {
		t.Error("tab move workspace 5 did not send a away")
	}
	run(t, s, "workspace", "5")
	if !a.visible {
		t.Error("a is not on workspace 5")
	}
	refused(t, s, "workspace", "11")
}

func TestHeadlessFullscreenAndFloating(t *testing.T) {
	s, out := newHeadlessServer(t, 1)
	left := out[0]
	v := &testView{title: "v"}
	s.addView(v, 0)

	run(t, s, "fullscreen")
	if !v.fullscreen || v.area != outputNamed(t, s, left).box() {
		t.Errorf("fullscreen: area %v", v.area)
	}
	run(t, s, "fullscreen")
	if v.fullscreen || v.area != windowArea(t, s, left) {
		t.Errorf("fullscreen off: area %v", v.area)
	}

	// A tab made floating gets half the window area, centered.
	run(t, s, "floating", "enable")
	area := windowArea(t, s, left)
	want := box{area.x + (area.w-area.w/2)/2, area.y + (area.h-area.h/2)/2, area.w / 2, area.h / 2}
	if !v.floating || v.geom != want {
		t.Errorf("floating: %v, want %v", v.geom, want)
	}
	if !v.visible || !v.active {
		t.Error("the floating window is not shown with the focus")
	}
	run(t, s, "floating", "disable")
	if v.floating || !s.ws.Contains(v) || s.ws.IsFloat(v) {
		t.Error("floating disable did not make it a tab again")
	}
}

func TestHeadlessWindowsFollowThePrimaryOutput(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	left, right := out[0], out[1]
	v := &testView{title: "v"}
	s.addView(v, 0)
	if v.area != windowArea(t, s, left) {
		t.Fatalf("area %v, not on %s", v.area, left)
	}
	run(t, s, "output", right, "primary")
	if v.area != windowArea(t, s, right) {
		t.Errorf("area %v, not on %s", v.area, right)
	}
	// The right output moves to 0,0 when the left one leaves the layout; the
	// window moves with it.
	run(t, s, "output", left, "disable")
	if b := outputNamed(t, s, right).box(); b.x != 0 || b.y != 0 {
		t.Fatalf("%s box %v, not at 0,0", right, b)
	}
	if v.area != windowArea(t, s, right) {
		t.Errorf("area %v after %s left", v.area, left)
	}
}

func TestHeadlessPinned(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	left, right := out[0], out[1]
	tab := &testView{title: "tab"}
	mirror := &testView{title: "wl-mirror"}
	s.addView(tab, 0)
	s.addView(mirror, 0)

	// wl-mirror --fullscreen-output on the right output: it leaves the
	// tabs and covers that output.
	o := s.pinTarget(outputNamed(t, s, right).wlr)
	if o == nil {
		t.Fatalf("%s is not a pin target", right)
	}
	s.pin(mirror, o)
	if s.ws.Contains(mirror) || !mirror.fullscreen || !mirror.visible || mirror.area != o.box() {
		t.Errorf("pinned: in tabs=%v fullscreen=%v visible=%v area=%v",
			s.ws.Contains(mirror), mirror.fullscreen, mirror.visible, mirror.area)
	}
	if !tab.visible || s.focused != View(tab) {
		t.Error("the tab is not shown while wl-mirror is pinned")
	}
	if s.pinTarget(outputNamed(t, s, left).wlr) != nil {
		t.Error("the primary output is a pin target")
	}

	// Its output going out of use brings it back to the tabs, but not on
	// screen: wl-mirror would mirror itself there.
	run(t, s, "output", right, "disable")
	if o.pinned != nil || !s.ws.Contains(mirror) || mirror.fullscreen || mirror.visible {
		t.Errorf("after disable: pinned=%v in tabs=%v fullscreen=%v visible=%v",
			o.pinned != nil, s.ws.Contains(mirror), mirror.fullscreen, mirror.visible)
	}
	if !tab.visible || s.focused != View(tab) {
		t.Error("after disable: the tab is no longer shown")
	}
}

// Without another tab to stay behind, a window whose output goes out of
// use waits on the next workspace.
func TestHeadlessPinnedAlone(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	mirror := &testView{title: "wl-mirror"}
	s.addView(mirror, 0)
	s.pin(mirror, outputNamed(t, s, out[1]))
	run(t, s, "output", out[1], "disable")
	if mirror.visible || s.focused != nil {
		t.Errorf("after disable: visible=%v focused=%v", mirror.visible, s.focused)
	}
	run(t, s, "workspace", "2")
	if !mirror.visible || s.focused != View(mirror) {
		t.Error("not shown on workspace 2")
	}
}

// The window itself and other programs (a taskbar) ask for fullscreen the
// same way.
func TestHeadlessRequestFullscreen(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	o := outputNamed(t, s, out[1])
	tab := &testView{title: "tab"}
	mirror := &testView{title: "wl-mirror"}
	s.addView(tab, 0)
	s.addView(mirror, 0)

	s.requestFullscreen(mirror, true, o.wlr)
	if o.pinned != View(mirror) || s.ws.Contains(mirror) {
		t.Fatal("not pinned to the output asked for")
	}
	// A taskbar takes a pinned window out of fullscreen: back to the tabs.
	s.requestFullscreen(mirror, false, nil)
	if o.pinned != nil || !s.ws.Contains(mirror) || mirror.fullscreen ||
		mirror.area != windowArea(t, s, out[0]) {
		t.Errorf("after leaving fullscreen: pinned=%v in tabs=%v fullscreen=%v area=%v",
			o.pinned != nil, s.ws.Contains(mirror), mirror.fullscreen, mirror.area)
	}

	// A floating window becomes a tab to go fullscreen.
	dlg := &testView{title: "dialog", floating: true}
	s.addFloatView(dlg, 0)
	s.requestFullscreen(dlg, true, nil)
	if dlg.floating || s.ws.IsFloat(dlg) || !dlg.fullscreen {
		t.Errorf("floating window: floating=%v fullscreen=%v", dlg.floating, dlg.fullscreen)
	}
}

func TestHeadlessBarMode(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	if s.bar == nil || s.bar.height == 0 {
		t.Skip("no bar font")
	}
	v := &testView{title: "v"}
	s.addView(v, 0)
	docked := v.area
	run(t, s, "bar", "mode", "hide")
	// The bottom bar no longer takes space.
	if v.area.h != docked.h+s.bar.height || v.area.y != docked.y {
		t.Errorf("bar mode hide: area %v, docked %v", v.area, docked)
	}
	run(t, s, "bar", "mode", "dock")
	if v.area != docked {
		t.Errorf("bar mode dock: area %v, want %v", v.area, docked)
	}
}

func TestHeadlessPinnedOutputBecomesPrimary(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	right := out[1]
	mirror := &testView{title: "wl-mirror"}
	s.addView(mirror, 0)
	o := outputNamed(t, s, right)
	s.pin(mirror, o)
	// The tabs come to its output: it joins them, as the current tab.
	run(t, s, "output", right, "primary")
	if o.pinned != nil || !s.ws.Contains(mirror) || mirror.fullscreen ||
		!mirror.visible || mirror.area != windowArea(t, s, right) {
		t.Errorf("pinned=%v in tabs=%v fullscreen=%v visible=%v area=%v",
			o.pinned != nil, s.ws.Contains(mirror), mirror.fullscreen, mirror.visible, mirror.area)
	}
}

func TestHeadlessTabOrderAndUrgent(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	a := &testView{title: "a"}
	b := &testView{title: "b"}
	c := &testView{title: "c"}
	for _, v := range []*testView{a, b, c} {
		s.addView(v, 0)
	}
	order := func() []string {
		var titles []string
		for _, v := range s.ws.Current().Items() {
			titles = append(titles, v.Title())
		}
		return titles
	}
	run(t, s, "tab", "move", "left")
	if got := order(); !slices.Equal(got, []string{"a", "c", "b"}) {
		t.Errorf("after tab move left: %v", got)
	}
	// A click on the first tab of the bar.
	s.selectTab(0)
	if !a.visible || !a.active || c.visible {
		t.Error("selectTab(0) did not show a")
	}

	// Urgent until it gets the focus; the focused window is never.
	s.markUrgent(a)
	if a.urgent {
		t.Error("the focused window was marked urgent")
	}
	s.markUrgent(b)
	if !b.urgent {
		t.Fatal("b is not urgent")
	}
	s.focusView(b) // an activation request
	if !b.visible || !b.active || b.urgent {
		t.Errorf("b after focusView: visible=%v active=%v urgent=%v", b.visible, b.active, b.urgent)
	}
}

func TestHeadlessFloatingWindowOverTab(t *testing.T) {
	s, out := newHeadlessServer(t, 1)
	tab := &testView{title: "tab"}
	dialog := &testView{title: "dialog", floating: true, geom: box{w: 400, h: 300}}
	s.addView(tab, 0)
	s.addFloatView(dialog, 0)

	area := windowArea(t, s, out[0])
	want := box{area.x + (area.w-400)/2, area.y + (area.h-300)/2, 400, 300}
	if dialog.geom != want {
		t.Errorf("dialog at %v, want centered %v", dialog.geom, want)
	}
	// Both shown; the dialog has the keyboard.
	if !tab.visible || !dialog.visible || !dialog.active || tab.active {
		t.Errorf("tab visible=%v active=%v, dialog visible=%v active=%v",
			tab.visible, tab.active, dialog.visible, dialog.active)
	}
	// A click on the tab under it.
	s.focusView(tab)
	if !tab.active || dialog.active || !dialog.visible {
		t.Error("the tab did not get the focus with the dialog still shown")
	}
	if v, _ := s.floatAt(want.x+10, want.y+10); v != View(dialog) {
		t.Errorf("floatAt the dialog = %v", v)
	}
	if v, _ := s.floatAt(area.x+1, area.y+1); v != nil {
		t.Errorf("floatAt outside the dialog = %v", v)
	}
}

// An open menu has the keyboard to itself until it closes. It must close
// when the screen is locked, or the password goes to its program, and when
// another window gets the focus.
func TestHeadlessMenusClose(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	a, b := &testView{title: "a"}, &testView{title: "b"}
	s.addView(a, 0)
	s.addView(b, 0)

	s.startTestGrab()
	s.showCurrent()
	if !s.keyboardGrabbed() {
		t.Error("the menu closed though the focus stayed")
	}
	run(t, s, "tab", "next")
	if s.keyboardGrabbed() {
		t.Error("the menu stayed open on a hidden tab")
	}

	s.startTestGrab()
	s.setLocked(true)
	if s.keyboardGrabbed() {
		t.Error("the menu kept the keyboard on the lock screen")
	}
	s.startTestGrab() // opened late, by a program that was slow
	s.refocusKeyboard()
	if s.keyboardGrabbed() {
		t.Error("a menu took the keyboard from the lock screen")
	}
	s.setLocked(false)
}

// A window that stops floating while it is dragged stays in its place as
// a tab.
func TestHeadlessDragEndsWithFloating(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	v := &testView{title: "a", floating: true, geom: box{0, 0, 200, 100}}
	s.addFloatView(v, 0)
	s.cursor.beginMove(v)
	run(t, s, "floating", "disable")
	if s.cursor.mode != grabNone {
		t.Error("the tab still follows the pointer")
	}
}

// A status command whose output makes no sense is ended, so that the same
// command starts again on reload.
func TestHeadlessStatusCommandNonsense(t *testing.T) {
	s, _ := newHeadlessServer(t, 1)
	run(t, s, "bar", "status-command", `echo '{"version":1}'; echo '[ nonsense'; exec cat /dev/zero`)
	for range 100 {
		if s.status.hasExited() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the command still runs")
}
