package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// xdg-activation lets one program bring another's window forward: a link
// clicked in a terminal raises the browser, a notification's action opens
// its window. ntw then switches to the window's workspace and tab.
//
// As in sway, only a token made from an input event (it carries a seat)
// may switch: a program cannot take the screen on its own. Its window is
// marked urgent instead.
func (s *Server) initActivation() {
	a := C.wlr_xdg_activation_v1_create(s.display)
	s.reqActivate = listen(&a.events.request_activate, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_xdg_activation_v1_request_activate_event)(data)
		v := s.viewOf(ev.surface)
		if v == nil || !s.ws.contains(v) {
			return
		}
		if ev.token.seat == nil {
			s.markUrgent(v)
			return
		}
		debugf("activate: app_id=%q", v.AppID())
		s.focusView(v)
	})
}

// The system bell (xdg-system-bell) is rung by terminals for BEL. The
// window it rings for is marked urgent, so a finished build on another
// workspace shows on the bar.
func (s *Server) initBell() {
	bell := C.wlr_xdg_system_bell_v1_create(s.display, 1)
	s.ringBell = listen(&bell.events.ring, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_xdg_system_bell_v1_ring_event)(data)
		if v := s.viewOf(ev.surface); v != nil && s.ws.contains(v) {
			s.markUrgent(v)
		}
	})
}
