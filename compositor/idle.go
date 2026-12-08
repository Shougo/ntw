package compositor

// #include "wlr.h"
import "C"

import (
	"slices"
	"unsafe"
)

// Idle handling, for swayidle and the like:
//
//   - ext-idle-notify: ntw reports every input event as activity; the
//     client is told when there has been none for its timeout.
//   - idle-inhibit: a video player or browser playing a video keeps the
//     session from going idle. As in sway, only an inhibitor on a surface
//     that is on screen counts: a paused video on a hidden tab does not
//     keep the screen on.
type idle struct {
	s          *Server
	notifier   *C.struct_wlr_idle_notifier_v1
	inhibitors []*idleInhibitor
	inhibited  bool

	newInhibitor *listener
}

type idleInhibitor struct {
	i       *C.struct_wlr_idle_inhibitor_v1
	destroy *listener
}

func (s *Server) initIdle() {
	d := &idle{s: s, notifier: C.wlr_idle_notifier_v1_create(s.display)}
	s.idle = d
	mgr := C.wlr_idle_inhibit_v1_create(s.display)
	d.newInhibitor = listen(&mgr.events.new_inhibitor, func(data unsafe.Pointer) {
		ii := &idleInhibitor{i: (*C.struct_wlr_idle_inhibitor_v1)(data)}
		d.inhibitors = append(d.inhibitors, ii)
		ii.destroy = listen(&ii.i.events.destroy, func(unsafe.Pointer) {
			ii.destroy.remove()
			d.inhibitors = slices.DeleteFunc(d.inhibitors, func(x *idleInhibitor) bool { return x == ii })
			d.update()
		})
		d.update()
	})
}

func (d *idle) destroy() {
	d.newInhibitor.remove()
	for _, ii := range d.inhibitors {
		ii.destroy.remove()
	}
	d.inhibitors = nil
}

// activity reports user input. Call it for every input event.
func (s *Server) activity() {
	if s.idle != nil {
		C.wlr_idle_notifier_v1_notify_activity(s.idle.notifier, s.seat)
	}
}

// update recomputes whether an inhibitor on screen holds off idleness. It
// runs when inhibitors come and go and when what is on screen changes.
func (d *idle) update() {
	if d == nil {
		return
	}
	on := false
	for _, ii := range d.inhibitors {
		if d.s.surfaceOnScreen(ii.i.surface) {
			on = true
			break
		}
	}
	if on != d.inhibited {
		d.inhibited = on
		debugf("idle inhibited: %v", on)
		C.wlr_idle_notifier_v1_set_inhibited(d.notifier, C.bool(on))
	}
}

// surfaceOnScreen says whether surf is shown: a window's surface counts
// when the window is the current tab or a floating window on the
// workspace on screen; any other mapped surface (a layer surface) counts
// as shown.
func (s *Server) surfaceOnScreen(surf *C.struct_wlr_surface) bool {
	if surf == nil || s.locked {
		return false
	}
	if v := s.viewOf(surf); v != nil {
		if s.pinnedOutput(v) != nil {
			return true
		}
		if cur, ok := s.ws.current().current(); ok && cur == v {
			return true
		}
		return slices.Contains(s.ws.currentFloats(), v)
	}
	return bool(C.wlr_surface_get_root_surface(surf).mapped)
}
