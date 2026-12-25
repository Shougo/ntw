package compositor

// #include "wlr.h"
// #include <wlr/util/region.h>
import "C"

import "unsafe"

// Games, Blender and VM viewers hold the pointer still or keep it inside
// their window with pointer-constraints, and read raw movement with
// relative-pointer. A constraint is active while its surface has the
// pointer focus, as in sway.
type pointerConstraints struct {
	s   *Server
	mgr *C.struct_wlr_pointer_constraints_v1
	rel *C.struct_wlr_relative_pointer_manager_v1

	active        *C.struct_wlr_pointer_constraint_v1
	activeDestroy *listener

	sigs listeners
}

func (s *Server) initPointerConstraints() {
	pc := &pointerConstraints{
		s:   s,
		mgr: C.wlr_pointer_constraints_v1_create(s.display),
		rel: C.wlr_relative_pointer_manager_v1_create(s.display),
	}
	s.constraints = pc
	pc.sigs.on(&pc.mgr.events.new_constraint, func(unsafe.Pointer) {
		// A constraint applies once its surface has the pointer; it may
		// have it already.
		pc.update()
	})
	pc.sigs.on(&s.seat.pointer_state.events.focus_change, func(unsafe.Pointer) {
		pc.update()
	})
}

func (pc *pointerConstraints) destroy() {
	pc.sigs.removeAll()
	pc.activeDestroy.remove()
	pc.active = nil
}

// update activates the constraint of the surface with the pointer focus,
// and deactivates the one that was active.
func (pc *pointerConstraints) update() {
	s := pc.s
	var c *C.struct_wlr_pointer_constraint_v1
	if surf := s.seat.pointer_state.focused_surface; surf != nil {
		c = C.wlr_pointer_constraints_v1_constraint_for_surface(pc.mgr, surf, s.seat)
	}
	if c == pc.active {
		return
	}
	if old := pc.active; old != nil {
		pc.deactivate(old, true)
	}
	if c != nil {
		debugf("pointer constraint active (type %d)", c._type)
		pc.active = c
		pc.activeDestroy = listen(&c.events.destroy, func(unsafe.Pointer) {
			// The client dropped it; it needs no deactivated event.
			pc.deactivate(c, false)
		})
		C.wlr_pointer_constraint_v1_send_activated(c)
	}
}

func (pc *pointerConstraints) deactivate(c *C.struct_wlr_pointer_constraint_v1, send bool) {
	pc.activeDestroy.remove()
	pc.activeDestroy = nil
	pc.active = nil
	// A locked pointer may say where the client drew it: put the real
	// cursor there, so it does not jump back to where it was locked.
	if c._type == C.WLR_POINTER_CONSTRAINT_V1_LOCKED && bool(c.current.cursor_hint.enabled) &&
		pc.s.cursor != nil && c.surface == pc.s.seat.pointer_state.focused_surface {
		ps := &pc.s.seat.pointer_state
		ox := float64(pc.s.cursor.wlr.x) - float64(ps.sx)
		oy := float64(pc.s.cursor.wlr.y) - float64(ps.sy)
		C.wlr_cursor_warp(pc.s.cursor.wlr, nil,
			C.double(ox+float64(c.current.cursor_hint.x)), C.double(oy+float64(c.current.cursor_hint.y)))
	}
	if send {
		C.wlr_pointer_constraint_v1_send_deactivated(c)
	}
}

// sendRelative passes raw pointer movement to clients that asked for it.
func (pc *pointerConstraints) sendRelative(ev *C.struct_wlr_pointer_motion_event) {
	if pc == nil {
		return
	}
	C.wlr_relative_pointer_manager_v1_send_relative_motion(pc.rel, pc.s.seat,
		C.uint64_t(ev.time_msec)*1000, ev.delta_x, ev.delta_y,
		ev.unaccel_dx, ev.unaccel_dy)
}

// constrain returns the part of a movement by (dx, dy) the active
// constraint allows: none when the pointer is locked, as far as the
// region's edge when it is confined. A pointer that is outside the region,
// as when the program confines it to a part of its window, moves freely
// until it is inside.
func (pc *pointerConstraints) constrain(dx, dy float64) (float64, float64) {
	if pc == nil || pc.active == nil {
		return dx, dy
	}
	c := pc.active
	if c._type == C.WLR_POINTER_CONSTRAINT_V1_LOCKED {
		return 0, 0
	}
	ps := &pc.s.seat.pointer_state
	sx, sy := float64(ps.sx), float64(ps.sy)
	var nx, ny C.double
	if !C.wlr_region_confine(&c.region, C.double(sx), C.double(sy),
		C.double(sx+dx), C.double(sy+dy), &nx, &ny) {
		return dx, dy
	}
	return float64(nx) - sx, float64(ny) - sy
}
