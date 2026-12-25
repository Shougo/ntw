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
// floating window above it. Floating windows are moved with mod+left drag
// and resized with mod+right drag or by dragging their border, as in
// sway.
type cursor struct {
	s     *Server
	wlr   *C.struct_wlr_cursor
	xcmgr *C.struct_wlr_xcursor_manager
	image string // xcursor image ntw set last; "" when a client set one

	// A move or resize in progress.
	mode         grabMode
	grabView     View
	grabX, grabY float64 // pointer position when it began
	grabBox      box     // the view's box when it began
	grabEdges    uint32
	grabButton   uint32 // the button that started it; 0: any (a client's request)

	// focusX, focusY is where the surface with the pointer focus has
	// its origin, in layout coordinates. While a button is held, motion
	// goes to that surface relative to it, even outside it.
	focusX, focusY float64

	sigs listeners
}

type grabMode int

const (
	grabNone grabMode = iota
	grabMove
	grabResize
)

// Linux input button codes (linux/input-event-codes.h).
const (
	btnLeft  = 0x110
	btnRight = 0x111
)

func newCursor(s *Server) *cursor {
	c := &cursor{s: s}
	c.wlr = C.wlr_cursor_create()
	C.wlr_cursor_attach_output_layout(c.wlr, s.layout)
	// nil: the theme named by XCURSOR_THEME, or the default theme.
	c.xcmgr = C.wlr_xcursor_manager_create(nil, cursorSize)

	c.sigs.on(&c.wlr.events.motion, func(data unsafe.Pointer) {
		s.activity()
		ev := (*C.struct_wlr_pointer_motion_event)(data)
		s.constraints.sendRelative(ev)
		dx, dy := s.constraints.constrain(float64(ev.delta_x), float64(ev.delta_y))
		C.wlr_cursor_move(c.wlr, &ev.pointer.base, C.double(dx), C.double(dy))
		c.pointerMoved(ev.time_msec)
	})
	c.sigs.on(&c.wlr.events.motion_absolute, func(data unsafe.Pointer) {
		s.activity()
		ev := (*C.struct_wlr_pointer_motion_absolute_event)(data)
		// Absolute devices (a tablet, the nested backend's pointer) are
		// constrained by the movement they make.
		var lx, ly C.double
		C.wlr_cursor_absolute_to_layout_coords(c.wlr, &ev.pointer.base, ev.x, ev.y, &lx, &ly)
		dx, dy := s.constraints.constrain(float64(lx-c.wlr.x), float64(ly-c.wlr.y))
		C.wlr_cursor_move(c.wlr, &ev.pointer.base, C.double(dx), C.double(dy))
		c.pointerMoved(ev.time_msec)
	})
	c.sigs.on(&c.wlr.events.button, func(data unsafe.Pointer) {
		s.activity()
		ev := (*C.struct_wlr_pointer_button_event)(data)
		if ev.state != C.WL_POINTER_BUTTON_STATE_PRESSED {
			if c.mode != grabNone {
				// Only the button that started the grab ends it. The
				// window lost the pointer when the grab began; it gets
				// no release either way.
				if c.grabButton == 0 || c.grabButton == uint32(ev.button) {
					c.endGrab()
				}
				return
			}
			C.wlr_seat_pointer_notify_button(s.seat, ev.time_msec, ev.button, ev.state)
			if s.seat.pointer_state.button_count == 0 {
				// The implicit grab ends: the surface now under the
				// pointer gets the focus.
				c.pointerMoved(ev.time_msec)
			}
			return
		}
		if c.mode != grabNone || c.startGrab(uint32(ev.button)) {
			return // the press starts a move or resize; the client never sees it
		}
		if ev.button == btnLeft && s.barClick(int(c.wlr.x), int(c.wlr.y)) {
			return
		}
		// A click on another window (a floating one, or the tab under
		// a floating one) gives it the focus.
		surf, _, _ := s.surfaceAt(float64(c.wlr.x), float64(c.wlr.y))
		if v := s.viewOf(surf); v != nil {
			s.dropLayerFocus()
			if v != s.focused {
				s.focusView(v)
			}
		} else if l := s.layerOf(surf); l != nil && l.keyboard() != layerKeysNone {
			s.focusLayer(l)
		}
		C.wlr_seat_pointer_notify_button(s.seat, ev.time_msec, ev.button, ev.state)
	})
	c.sigs.on(&c.wlr.events.axis, func(data unsafe.Pointer) {
		s.activity()
		ev := (*C.struct_wlr_pointer_axis_event)(data)
		C.wlr_seat_pointer_notify_axis(s.seat, ev.time_msec, ev.orientation,
			ev.delta, ev.delta_discrete, ev.source, ev.relative_direction)
	})
	c.sigs.on(&c.wlr.events.frame, func(unsafe.Pointer) {
		C.wlr_seat_pointer_notify_frame(s.seat)
	})

	// A client may set its own cursor image, but only while it has the
	// pointer focus.
	c.sigs.on(&s.seat.events.request_set_cursor, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_pointer_request_set_cursor_event)(data)
		if s.seat.pointer_state.focused_client == ev.seat_client && c.mode == grabNone {
			C.wlr_cursor_set_surface(c.wlr, ev.surface, ev.hotspot_x, ev.hotspot_y)
			c.image = ""
		}
	})
	// When the pointer leaves every surface, nobody sets the image, so
	// show the default arrow.
	c.sigs.on(&s.seat.pointer_state.events.focus_change, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_pointer_focus_change_event)(data)
		if ev.new_surface == nil && c.mode == grabNone && c.image == "" {
			c.setImage("default")
		}
	})

	return c
}

// destroy must run before the seat and the output layout are destroyed.
func (c *cursor) destroy() {
	c.sigs.removeAll()
	C.wlr_xcursor_manager_destroy(c.xcmgr)
	C.wlr_cursor_destroy(c.wlr)
}

// setImage shows the named xcursor image.
func (c *cursor) setImage(name string) {
	if c.image == name {
		return
	}
	c.image = name
	cname := C.CString(name)
	C.wlr_cursor_set_xcursor(c.wlr, c.xcmgr, cname)
	C.free(unsafe.Pointer(cname))
}

// startGrab starts a move or resize for a press of button, if the press
// is one: mod+left on a floating window moves it, mod+right resizes it
// from the nearest corner, and left on its border resizes that edge. It
// reports whether a grab started.
func (c *cursor) startGrab(button uint32) bool {
	s := c.s
	if s.dragging() {
		return false
	}
	lx, ly := int(c.wlr.x), int(c.wlr.y)
	v, edges := s.floatAt(lx, ly)
	if v == nil {
		return false
	}
	c.grabButton = button
	switch {
	case s.modPressed() && button == btnLeft:
		s.focusView(v)
		c.beginMove(v)
	case s.modPressed() && button == btnRight:
		s.focusView(v)
		c.beginResize(v, quadrantEdges(v.Geometry(), lx, ly))
	case edges != 0 && button == btnLeft:
		s.focusView(v)
		c.beginResize(v, edges)
	default:
		return false
	}
	return true
}

func (c *cursor) beginGrab(v View, mode grabMode) {
	c.mode = mode
	c.grabView = v
	c.grabX, c.grabY = float64(c.wlr.x), float64(c.wlr.y)
	c.grabBox = v.Geometry()
	// The window does not see the pointer while it is dragged.
	C.wlr_seat_pointer_notify_clear_focus(c.s.seat)
}

func (c *cursor) beginMove(v View) {
	c.beginGrab(v, grabMove)
	c.setImage("grabbing")
}

func (c *cursor) beginResize(v View, edges uint32) {
	c.beginGrab(v, grabResize)
	c.grabEdges = edges
	v.BeginResize(edges)
	c.setImage(resizeCursor(edges))
}

// endGrab ends a grab as releasing its button does: the surface now under
// the pointer gets the pointer focus.
func (c *cursor) endGrab() {
	c.dropGrab()
	c.pointerMoved(nowMsec())
}

// dropGrab ends any grab, as locking the screen does.
func (c *cursor) dropGrab() {
	if c.mode == grabResize {
		c.grabView.EndResize()
	}
	c.mode = grabNone
	c.grabView = nil
}

// dropGrabOf ends a grab on v, which is no longer a floating window.
func (c *cursor) dropGrabOf(v View) {
	if c != nil && c.mode != grabNone && c.grabView == v {
		c.dropGrab()
	}
}

// mayGrab says whether v may start a move or resize now, as the program
// asks: while a button pressed on the window is held. A request that comes
// after the release would leave the window hanging on the pointer.
func (c *cursor) mayGrab(v View) bool {
	if c == nil || c.mode != grabNone || c.s.locked || c.s.dragging() {
		return false
	}
	ps := &c.s.seat.pointer_state
	return ps.button_count > 0 && c.s.viewOf(ps.focused_surface) == v
}

// cancelGrab ends a grab on v, which is going away.
func (c *cursor) cancelGrab(v View) {
	if c.mode != grabNone && c.grabView == v {
		c.mode = grabNone
		c.grabView = nil
	}
}

// dragged moves or resizes the grabbed view to follow the pointer.
func (c *cursor) dragged() {
	v := c.grabView
	dx := int(float64(c.wlr.x) - c.grabX)
	dy := int(float64(c.wlr.y) - c.grabY)
	switch c.mode {
	case grabMove:
		v.MoveTo(c.grabBox.x+dx, c.grabBox.y+dy)
	case grabResize:
		nb := resizeBox(c.grabBox, c.grabEdges, dx, dy, v.Limits())
		v.RequestSize(nb.w, nb.h)
	}
}

func (c *cursor) attach(dev *C.struct_wlr_input_device) {
	C.wlr_cursor_attach_input_device(c.wlr, dev)
}

// pointerMoved sends enter and motion to the surface under the cursor, or
// clears the pointer focus when there is none.
func (c *cursor) pointerMoved(timeMsec C.uint32_t) {
	if c.mode != grabNone {
		c.dragged()
		return
	}
	ps := &c.s.seat.pointer_state
	if ps.button_count > 0 && ps.focused_surface != nil && !c.s.dragging() {
		// Implicit grab, as Wayland asks: while a button is held, the
		// surface it was pressed on keeps the pointer focus and gets
		// motion even outside itself (negative or past its size), so
		// that a selection dragged past a window's edge can scroll.
		// Without this, the focus moved to whatever was under the
		// pointer, and the client took the leave as a release.
		C.wlr_seat_pointer_notify_motion(c.s.seat, timeMsec,
			C.double(float64(c.wlr.x)-c.focusX), C.double(float64(c.wlr.y)-c.focusY))
		return
	}
	c.s.moveDragIcon()
	c.s.dragHover(int(c.wlr.x), int(c.wlr.y))
	// Over a floating window's border: show where it would resize. Not
	// during drag and drop, which needs the surface under the pointer.
	if _, edges := c.s.floatAt(int(c.wlr.x), int(c.wlr.y)); edges != 0 && !c.s.dragging() {
		c.setImage(resizeCursor(edges))
		C.wlr_seat_pointer_notify_clear_focus(c.s.seat)
		return
	}
	surf, sx, sy := c.s.surfaceAt(float64(c.wlr.x), float64(c.wlr.y))
	if surf == nil {
		c.setImage("default")
		// The notify variant, so that a drag and drop hears of it too:
		// dropping on a bar must not drop into the window left before.
		C.wlr_seat_pointer_notify_clear_focus(c.s.seat)
		return
	}
	if surf != c.s.seat.pointer_state.focused_surface {
		// The client sets its own image on enter.
		c.image = ""
	}
	c.focusX, c.focusY = float64(c.wlr.x)-sx, float64(c.wlr.y)-sy
	C.wlr_seat_pointer_notify_enter(c.s.seat, surf, C.double(sx), C.double(sy))
	C.wlr_seat_pointer_notify_motion(c.s.seat, timeMsec, C.double(sx), C.double(sy))
}

// refreshPointer sends enter and motion again after what is under the
// pointer changed though the pointer did not move.
func (s *Server) refreshPointer() {
	if s.cursor != nil {
		s.cursor.pointerMoved(nowMsec())
	}
}

// enterIfUncovered sends enter to the surface under the pointer when it
// does not have the pointer focus yet, though the pointer did not move: a
// window that mapped or grew under a still pointer. arrange already does
// this at map, but at that point the new buffer is not in the scene yet
// (the map signal comes before the commit signal that the scene listens
// to), so the window got no enter until the pointer moved, and could not
// set or hide its pointer image (wl_pointer.set_cursor needs the enter
// serial). Called after a window's commit, once the scene has its buffer.
func (c *cursor) enterIfUncovered() {
	ps := &c.s.seat.pointer_state
	if c.mode != grabNone || ps.button_count > 0 || c.s.dragging() || c.s.locked {
		return
	}
	surf, _, _ := c.s.surfaceAt(float64(c.wlr.x), float64(c.wlr.y))
	if surf == nil || surf == ps.focused_surface {
		return
	}
	c.pointerMoved(nowMsec())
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

// nowMsec returns CLOCK_MONOTONIC in milliseconds, the clock of input
// event timestamps.
func nowMsec() C.uint32_t {
	var ts C.struct_timespec
	C.clock_gettime(C.CLOCK_MONOTONIC, &ts)
	return C.uint32_t(int64(ts.tv_sec)*1000 + int64(ts.tv_nsec)/1000000)
}
