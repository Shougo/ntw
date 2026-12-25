package compositor

// Laying out windows: which is shown where, which has the focus, and the
// tab and workspace operations behind the commands.

// #include "wlr.h"
import "C"

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Shougo/ntw/internal/tabs"
)

// viewBox is the area of the primary output left for windows: everything
// between the top and bottom bars.
func (s *Server) viewBox() (box, bool) {
	if s.primary == nil {
		return box{}, false
	}
	a := s.primary.usableBox()
	top, bottom := s.barHeights()
	return box{a.x, a.y + top, a.w, max(a.h-top-bottom, 1)}, true
}

// boxFor is the area for v: the whole primary output when v is
// fullscreen, the area between the bars otherwise.
func (s *Server) boxFor(v View) (box, bool) {
	if v.Fullscreen() && s.primary != nil {
		return s.primary.box(), true
	}
	return s.viewBox()
}

// arrange gives every view its area and shows only the current one.
// Floating views keep their size and are centered between the bars.
func (s *Server) arrange() {
	if s.shuttingDown {
		return
	}
	// Views on other workspaces get their size too, so switching
	// workspaces shows them at the right size at once.
	s.ws.All(func(v View) {
		if v.Floating() {
			if a, ok := s.viewBox(); ok {
				v.PlaceFloating(a)
			}
			return
		}
		if a, ok := s.boxFor(v); ok {
			v.Configure(a)
		}
	})
	for _, o := range s.outputs {
		s.placePinned(o)
	}
	s.showCurrent()
}

// setFullscreen sets the fullscreen state of v, a tab, as "fullscreen" and
// requestFullscreen do. A fullscreen view covers the whole output and the bars are
// hidden while it is the current view.
func (s *Server) setFullscreen(v View, on bool) {
	v.SetFullscreen(on)
	s.arrange()
}

// requestFullscreen makes v fullscreen or not, as the window itself or
// another program (a taskbar) asks: on the output wlrOut, or, when it is
// nil, among the tabs.
func (s *Server) requestFullscreen(v View, on bool, wlrOut *C.struct_wlr_output) {
	// Fullscreen on another output than the tabs' (wl-mirror): pinned
	// there.
	if o := s.pinTarget(wlrOut); on && o != nil &&
		(s.ws.Contains(v) || s.pinnedOutput(v) != nil) {
		s.pin(v, o)
		return
	}
	// Leaving fullscreen, or going fullscreen among the tabs: a pinned
	// window rejoins the tabs first.
	if p := s.pinnedOutput(v); p != nil {
		s.unpin(p)
		if !on {
			return
		}
	}
	if !s.ws.Contains(v) {
		v.SetFullscreen(on)
		return
	}
	// Fullscreen is for tabs: a floating window that asks for it becomes
	// the current tab first.
	if on && v.Floating() {
		s.setFloating(v, false)
	}
	s.setFullscreen(v, on)
}

// currentFullscreen says whether the view on screen is fullscreen.
func (s *Server) currentFullscreen() bool {
	v, ok := s.ws.Current().Current()
	return ok && v.Fullscreen()
}

// showCurrent shows the current view of the current workspace, hides every
// other view and moves the keyboard focus to the current view.
func (s *Server) showCurrent() {
	if s.shuttingDown {
		return
	}
	cur, _ := s.ws.Current().Current()
	floats := s.ws.CurrentFloats()
	s.ws.All(func(v View) { v.SetVisible(v == cur || slices.Contains(floats, v)) })
	// Stack the floating views in their order, the focused one on top.
	for _, v := range floats {
		v.Raise()
	}
	if v, ok := s.ws.Focused(); ok {
		s.focus(v)
	} else {
		s.focus(nil)
	}
	s.updateBar()
	// A fullscreen window covers the top layer (panels), as in sway;
	// overlay surfaces such as notifications stay above it.
	if t := s.layers[C.ZWLR_LAYER_SHELL_V1_LAYER_TOP]; t != nil {
		C.wlr_scene_node_set_enabled(&t.node, C.bool(!s.currentFullscreen() && !s.locked))
	}
	// What is on screen changed: an inhibitor may have come into view or
	// gone out of it.
	s.idle.update()
	s.refreshPointer()
	s.autosave.changed()
}

func (s *Server) focus(v View) {
	if s.focused == v {
		return
	}
	if s.focused != nil {
		s.focused.Activate(false)
	}
	s.focused = v
	// The keys now belong to another window: a menu of the old one closes,
	// and an on-demand layer surface gives them up.
	s.closeMenus()
	if v != nil {
		s.dropLayerFocus()
	}
	if v == nil {
		debugf("focus: none")
		s.refocusKeyboard()
		return
	}
	v.Activate(true)
	// Attention given.
	v.SetUrgent(false)
	s.refocusKeyboard()
}

// closeMenus closes the menu that has grabbed the input, if any. While it
// is open, wlroots sends every key to the program that opened it, whichever
// surface ntw gives the keyboard to. A drag and drop, which is a grab too,
// goes on: it may switch tabs on its way.
func (s *Server) closeMenus() {
	if !s.dragging() {
		s.endGrabs()
	}
}

// endGrabs takes the pointer and the keyboard back from a menu or a drag
// and drop, which ends with it.
func (s *Server) endGrabs() {
	C.wlr_seat_pointer_end_grab(s.seat)
	C.wlr_seat_keyboard_end_grab(s.seat)
}

// refocusKeyboard gives the keyboard to the layer surface that asked for
// it, or else to the focused view.
func (s *Server) refocusKeyboard() {
	var surf *C.struct_wlr_surface
	switch {
	case s.locked:
		// Only the locker gets keys while locked, not a menu that was
		// open: the password would go to its program.
		s.endGrabs()
		if surf = s.lockSurfaceFocus(); surf == nil {
			C.wlr_seat_keyboard_notify_clear_focus(s.seat)
			return
		}
	case s.layerFocus != nil:
		surf = s.layerFocus.ls.surface
	case s.focused != nil && s.focused.Surface() != nil:
		surf = s.focused.Surface()
	default:
		C.wlr_seat_keyboard_notify_clear_focus(s.seat)
		return
	}
	kb := C.wlr_seat_get_keyboard(s.seat)
	debugf("keyboard enter: layer=%v seat keyboard=%v", s.layerFocus != nil, kb != nil)
	if kb != nil {
		C.wlr_seat_keyboard_notify_enter(s.seat, surf,
			&kb.keycodes[0], kb.num_keycodes, &kb.modifiers)
	} else {
		C.wlr_seat_keyboard_notify_enter(s.seat, surf, nil, 0, nil)
	}
}

// addView is called when a tab view is mapped. It opens on the workspace
// on screen, or on workspace n (1-based) when a rule says so; the screen
// then stays where it is, as with sway's assign.
func (s *Server) addView(v View, n int) {
	s.ws.AddTo(n, v)
	s.arrange()
}

// floatAt returns the floating view on screen at (lx, ly), border and
// grab margin included, and the edges a press there would resize (0 on
// the window itself). The topmost view wins.
func (s *Server) floatAt(lx, ly int) (View, uint32) {
	if s.locked {
		return nil, 0
	}
	floats := s.ws.CurrentFloats()
	for i := len(floats) - 1; i >= 0; i-- {
		v := floats[i]
		g := v.Geometry()
		if lx >= g.x && lx < g.x+g.w && ly >= g.y && ly < g.y+g.h {
			return v, 0
		}
		if e := edgesAt(g, lx, ly); e != 0 {
			return v, e
		}
	}
	return nil, 0
}

// markUrgent marks v as wanting attention, unless it has the focus
// already, as sway does.
func (s *Server) markUrgent(v View) {
	if v == s.focused || v.Urgent() {
		return
	}
	debugf("urgent: app_id=%q", v.AppID())
	v.SetUrgent(true)
	s.updateBar()
}

// modPressed says whether mod is held on the keyboard last used.
func (s *Server) modPressed() bool {
	kb := C.wlr_seat_get_keyboard(s.seat)
	return kb != nil && uint32(C.wlr_keyboard_get_modifiers(kb))&s.mod != 0
}

// addFloatView is called when a floating view is mapped. It floats on the
// workspace on screen, or on workspace n, on top and focused.
func (s *Server) addFloatView(v View, n int) {
	s.ws.AddFloatTo(n, v)
	s.arrange()
}

// setFloating makes v float above the tab or turns it into a tab, as the
// "floating" command does. A tab that starts floating gets half the width
// and height of the window area, as it has no smaller size of its own.
func (s *Server) setFloating(v View, on bool) {
	if !s.ws.SetFloating(v, on) {
		return
	}
	// A tab cannot be moved or resized with the pointer.
	s.cursor.dropGrabOf(v)
	w, h := 0, 0
	if a, ok := s.viewBox(); ok && on {
		w, h = a.w/2, a.h/2
	}
	v.SetFloating(on, w, h)
	s.arrange()
}

// focusView gives v the focus, as a click or an activation request does:
// its workspace comes on screen, a floating view is raised, a tab becomes
// the current tab.
func (s *Server) focusView(v View) {
	if s.ws.FocusWindow(v) {
		s.showCurrent()
	}
}

// removeView is called when a view is unmapped.
func (s *Server) removeView(v View) {
	delete(s.launches.commands, v)
	if o := s.pinnedOutput(v); o != nil {
		o.pinned = nil
		if s.cursor != nil {
			s.cursor.cancelGrab(v)
		}
		return
	}
	found, onCurrent := s.ws.Remove(v)
	if !found {
		return
	}
	if s.cursor != nil {
		s.cursor.cancelGrab(v)
	}
	if s.focused == v {
		s.focused = nil
	}
	if onCurrent {
		s.showCurrent()
	} else {
		s.updateBar() // the workspace list may have lost an entry
		s.autosave.changed()
	}
}

// selectTab shows the i-th tab of the current workspace and focuses it.
func (s *Server) selectTab(i int) {
	if s.ws.Current().SelectIndex(i) {
		s.ws.FocusTab()
		s.showCurrent()
	}
}

func (s *Server) nextView() {
	s.ws.FocusTab()
	s.ws.Current().Next()
	s.showCurrent()
}

func (s *Server) prevView() {
	s.ws.FocusTab()
	s.ws.Current().Prev()
	s.showCurrent()
}

// moveView moves the current tab d places in the bar (-1: left, 1: right).
func (s *Server) moveView(d int) {
	if s.ws.Current().MoveCurrent(d) {
		s.updateBar()
		s.autosave.changed()
	}
}

// switchWorkspace shows workspace n (1-based).
func (s *Server) switchWorkspace(n int) {
	if s.ws.SwitchTo(n) {
		s.showCurrent()
	}
}

// stepWorkspace shows the next (1) or previous (-1) workspace with windows.
func (s *Server) stepWorkspace(d int) {
	if s.ws.Step(d) {
		s.showCurrent()
	}
}

// moveViewToWorkspace sends the focused view, tab or floating, to
// workspace n (1-based). The workspace on screen stays, as with sway's
// "move container to workspace".
func (s *Server) moveViewToWorkspace(n int) {
	if s.ws.MoveCurrentTo(n) {
		s.showCurrent()
	}
}

// closeView closes the focused view, floating or not.
func (s *Server) closeView() {
	if v, ok := s.ws.Focused(); ok {
		v.Close()
	}
}

func cmdClose(s *Server, _ []string) (string, error) {
	s.closeView()
	return "", nil
}

func cmdWorkspace(s *Server, args []string) (string, error) {
	// "workspace N name NAME" names a workspace for the bar; without
	// NAME the name is removed.
	if len(args) >= 2 && args[1] == "name" {
		n, err := workspaceNumber(args[0])
		if err != nil {
			return "", err
		}
		s.wsNames[n-1] = strings.Join(args[2:], " ")
		s.updateBar()
		return "", nil
	}
	if len(args) != 1 {
		return "", fmt.Errorf("want a number, next or prev")
	}
	switch args[0] {
	case "next":
		s.stepWorkspace(1)
	case "prev":
		s.stepWorkspace(-1)
	default:
		n, err := workspaceNumber(args[0])
		if err != nil {
			return "", err
		}
		s.switchWorkspace(n)
	}
	return "", nil
}

// workspaceNumber parses a workspace number from 1 to tabs.NumWorkspaces.
func workspaceNumber(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > tabs.NumWorkspaces {
		return 0, fmt.Errorf("workspace wants a number from 1 to %d, not %q", tabs.NumWorkspaces, s)
	}
	return n, nil
}

func cmdFloating(s *Server, args []string) (string, error) {
	v, ok := s.ws.Focused()
	on, err := toggleArg(ok && s.ws.IsFloat(v), args)
	if err != nil || !ok {
		return "", err
	}
	s.setFloating(v, on)
	return "", nil
}

func cmdFullscreen(s *Server, args []string) (string, error) {
	v, ok := s.ws.Current().Current()
	cur := ok && v.Fullscreen()
	on, err := toggleArg(cur, args)
	if err != nil || !ok {
		return "", err
	}
	s.setFullscreen(v, on)
	return "", nil
}

// toggleArg returns the state "fullscreen ARGS" or "floating ARGS" asks
// for when the current state is cur. No argument means toggle, as in sway.
func toggleArg(cur bool, args []string) (bool, error) {
	switch strings.Join(args, " ") {
	case "", "toggle":
		return !cur, nil
	case "enable":
		return true, nil
	case "disable":
		return false, nil
	}
	return cur, fmt.Errorf("want toggle, enable or disable, not %q", strings.Join(args, " "))
}

func cmdTab(s *Server, args []string) (string, error) {
	switch strings.Join(args, " ") {
	case "next":
		s.nextView()
	case "prev":
		s.prevView()
	case "move left":
		s.moveView(-1)
	case "move right":
		s.moveView(1)
	default:
		if len(args) == 3 && args[0] == "move" && args[1] == "workspace" {
			n, err := workspaceNumber(args[2])
			if err != nil {
				return "", err
			}
			s.moveViewToWorkspace(n)
			return "", nil
		}
		return "", fmt.Errorf("unknown tab command %q", strings.Join(args, " "))
	}
	return "", nil
}
