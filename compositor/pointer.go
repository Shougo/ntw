package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// cursorSize is the xcursor size in pixels at scale 1.
const cursorSize = 24

// cursor tracks the pointer position over the outputs and forwards
// pointer events to the surface under it.
//
// A click focuses the window under the pointer: the current tab or a
// floating window above it.
type cursor struct {
	s        *Server
	wlr      *C.struct_wlr_cursor
	xcmgr    *C.struct_wlr_xcursor_manager
	cDefault *C.char

	motion, motionAbs, button, axis, frame *listener
	reqCursor, focusChange                 *listener
}

func newCursor(s *Server) *cursor {
	c := &cursor{s: s, cDefault: C.CString("default")}
	c.wlr = C.wlr_cursor_create()
	C.wlr_cursor_attach_output_layout(c.wlr, s.layout)
	// nil: the theme named by XCURSOR_THEME, or the default theme.
	c.xcmgr = C.wlr_xcursor_manager_create(nil, cursorSize)

	c.motion = listen(&c.wlr.events.motion, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_pointer_motion_event)(data)
		C.wlr_cursor_move(c.wlr, &ev.pointer.base, ev.delta_x, ev.delta_y)
		c.pointerMoved(ev.time_msec)
	})
	c.motionAbs = listen(&c.wlr.events.motion_absolute, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_pointer_motion_absolute_event)(data)
		C.wlr_cursor_warp_absolute(c.wlr, &ev.pointer.base, ev.x, ev.y)
		c.pointerMoved(ev.time_msec)
	})
	c.button = listen(&c.wlr.events.button, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_pointer_button_event)(data)
		// A click on another window (a floating one, or the tab under
		// a floating one) gives it the focus.
		if ev.state == C.WL_POINTER_BUTTON_STATE_PRESSED {
			surf, _, _ := s.surfaceAt(float64(c.wlr.x), float64(c.wlr.y))
			if v := s.viewOf(surf); v != nil && v != s.focused {
				s.focusView(v)
			}
		}
		C.wlr_seat_pointer_notify_button(s.seat, ev.time_msec, ev.button, ev.state)
	})
	c.axis = listen(&c.wlr.events.axis, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_pointer_axis_event)(data)
		C.wlr_seat_pointer_notify_axis(s.seat, ev.time_msec, ev.orientation,
			ev.delta, ev.delta_discrete, ev.source, ev.relative_direction)
	})
	c.frame = listen(&c.wlr.events.frame, func(unsafe.Pointer) {
		C.wlr_seat_pointer_notify_frame(s.seat)
	})

	// A client may set its own cursor image, but only while it has the
	// pointer focus.
	c.reqCursor = listen(&s.seat.events.request_set_cursor, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_pointer_request_set_cursor_event)(data)
		if s.seat.pointer_state.focused_client == ev.seat_client {
			C.wlr_cursor_set_surface(c.wlr, ev.surface, ev.hotspot_x, ev.hotspot_y)
		}
	})
	// When the pointer leaves every surface, nobody sets the image, so
	// show the default arrow.
	c.focusChange = listen(&s.seat.pointer_state.events.focus_change, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_pointer_focus_change_event)(data)
		if ev.new_surface == nil {
			C.wlr_cursor_set_xcursor(c.wlr, c.xcmgr, c.cDefault)
		}
	})

	return c
}

// destroy must run before the seat and the output layout are destroyed.
func (c *cursor) destroy() {
	for _, l := range []*listener{c.motion, c.motionAbs, c.button, c.axis,
		c.frame, c.reqCursor, c.focusChange} {
		l.remove()
	}
	C.wlr_xcursor_manager_destroy(c.xcmgr)
	C.wlr_cursor_destroy(c.wlr)
	C.free(unsafe.Pointer(c.cDefault))
}

func (c *cursor) attach(dev *C.struct_wlr_input_device) {
	C.wlr_cursor_attach_input_device(c.wlr, dev)
}

// pointerMoved sends enter and motion to the surface under the cursor, or
// clears the pointer focus when there is none.
func (c *cursor) pointerMoved(timeMsec C.uint32_t) {
	surf, sx, sy := c.s.surfaceAt(float64(c.wlr.x), float64(c.wlr.y))
	if surf == nil {
		C.wlr_cursor_set_xcursor(c.wlr, c.xcmgr, c.cDefault)
		C.wlr_seat_pointer_clear_focus(c.s.seat)
		return
	}
	C.wlr_seat_pointer_notify_enter(c.s.seat, surf, C.double(sx), C.double(sy))
	C.wlr_seat_pointer_notify_motion(c.s.seat, timeMsec, C.double(sx), C.double(sy))
}

// surfaceAt returns the client surface at layout coordinates (lx, ly) and
// the position inside it. Hidden tabs are disabled scene nodes, so only the
// current tab and its popups can be found.
func (s *Server) surfaceAt(lx, ly float64) (*C.struct_wlr_surface, float64, float64) {
	var sx, sy C.double
	node := C.wlr_scene_node_at(&s.scene.tree.node, C.double(lx), C.double(ly), &sx, &sy)
	if node == nil || node._type != C.WLR_SCENE_NODE_BUFFER {
		return nil, 0, 0
	}
	ss := C.wlr_scene_surface_try_from_buffer(C.wlr_scene_buffer_from_node(node))
	if ss == nil {
		return nil, 0, 0
	}
	return ss.surface, float64(sx), float64(sy)
}
