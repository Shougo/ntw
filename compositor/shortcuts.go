package compositor

// #include "wlr.h"
import "C"

import (
	"fmt"
	"slices"
	"unsafe"
)

// VM viewers and remote desktop clients ask, through
// keyboard-shortcuts-inhibit, to receive every key, mod combinations
// included. As in sway, the request takes effect while the window has the
// keyboard focus: key bindings then do not run, except those made with
// "bind --inhibited", and the built-in VT switch. Bind one of them to
// "shortcuts-inhibitor toggle" to get bindings back without leaving the
// window.
type shortcutsInhibit struct {
	s          *Server
	inhibitors []*shortcutsInhibitor

	newInhibitor, focusChange *listener
}

type shortcutsInhibitor struct {
	i *C.struct_wlr_keyboard_shortcuts_inhibitor_v1
	// off: the user turned it off with "shortcuts-inhibitor deactivate";
	// it stays off until turned on again.
	off     bool
	destroy *listener
}

func (s *Server) initShortcutsInhibit() {
	si := &shortcutsInhibit{s: s}
	s.shortcuts = si
	mgr := C.wlr_keyboard_shortcuts_inhibit_v1_create(s.display)
	si.newInhibitor = listen(&mgr.events.new_inhibitor, func(data unsafe.Pointer) {
		in := &shortcutsInhibitor{i: (*C.struct_wlr_keyboard_shortcuts_inhibitor_v1)(data)}
		si.inhibitors = append(si.inhibitors, in)
		in.destroy = listen(&in.i.events.destroy, func(unsafe.Pointer) {
			in.destroy.remove()
			si.inhibitors = slices.DeleteFunc(si.inhibitors,
				func(x *shortcutsInhibitor) bool { return x == in })
		})
		si.update()
	})
	si.focusChange = listen(&s.seat.keyboard_state.events.focus_change, func(unsafe.Pointer) {
		si.update()
	})
}

func (si *shortcutsInhibit) destroy() {
	si.newInhibitor.remove()
	si.focusChange.remove()
	for _, in := range si.inhibitors {
		in.destroy.remove()
	}
	si.inhibitors = nil
}

// update makes the inhibitor of the focused surface active, unless the
// user turned it off, and every other one inactive.
func (si *shortcutsInhibit) update() {
	focus := si.s.seat.keyboard_state.focused_surface
	for _, in := range si.inhibitors {
		want := in.i.surface == focus && !in.off
		if want == bool(in.i.active) {
			continue
		}
		debugf("shortcuts inhibitor active: %v", want)
		if want {
			C.wlr_keyboard_shortcuts_inhibitor_v1_activate(in.i)
		} else {
			C.wlr_keyboard_shortcuts_inhibitor_v1_deactivate(in.i)
		}
	}
}

// focused returns the inhibitor of the surface with the keyboard focus.
func (si *shortcutsInhibit) focused() *shortcutsInhibitor {
	if si == nil {
		return nil
	}
	focus := si.s.seat.keyboard_state.focused_surface
	for _, in := range si.inhibitors {
		if in.i.surface == focus {
			return in
		}
	}
	return nil
}

// inhibited says whether key bindings are inhibited now.
func (si *shortcutsInhibit) inhibited() bool {
	in := si.focused()
	return in != nil && bool(in.i.active)
}

// cmdShortcutsInhibitor is "shortcuts-inhibitor activate|deactivate|toggle",
// sway's "seat - shortcuts_inhibitor", for the focused window.
func cmdShortcutsInhibitor(s *Server, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("want activate, deactivate or toggle")
	}
	var set func(*shortcutsInhibitor)
	switch args[0] {
	case "activate":
		set = func(in *shortcutsInhibitor) { in.off = false }
	case "deactivate":
		set = func(in *shortcutsInhibitor) { in.off = true }
	case "toggle":
		set = func(in *shortcutsInhibitor) { in.off = !in.off }
	default:
		return "", fmt.Errorf("want activate, deactivate or toggle, not %q", args[0])
	}
	in := s.shortcuts.focused()
	if in == nil {
		return "", nil // the focused window asked for nothing
	}
	set(in)
	s.shortcuts.update()
	return "", nil
}
