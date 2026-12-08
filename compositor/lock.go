package compositor

// #include "wlr.h"
import "C"

import (
	"log"
	"slices"
	"unsafe"
)

// Screen locking (ext-session-lock-v1), for swaylock and the like.
//
// While locked, everything but the lock is hidden: windows, bars, layer
// surfaces and the input method's window. The locker's surfaces get the
// keyboard and the pointer, and key bindings do not run, except the
// built-in VT switch. If the locker dies without unlocking, the screen
// stays locked and turns red, as in sway, until a new locker unlocks it:
// a crash must never unlock the session.

// Lock background colors: black under the locker's surfaces, red once
// the locker is gone.
var (
	lockColor     = [4]C.float{0, 0, 0, 1}
	abandonedLock = [4]C.float{0x90 / 255.0, 0, 0, 1}
)

// sessionLock is the locker currently holding the lock.
type sessionLock struct {
	s        *Server
	l        *C.struct_wlr_session_lock_v1
	surfaces []*lockSurface

	newSurface, unlock, destroy *listener
}

// lockSurface is the locker's surface on one output.
type lockSurface struct {
	sl   *sessionLock
	ls   *C.struct_wlr_session_lock_surface_v1
	tree *C.struct_wlr_scene_tree

	mapL, destroy *listener
}

func (s *Server) initSessionLock() {
	mgr := C.wlr_session_lock_manager_v1_create(s.display)
	s.newLock = listen(&mgr.events.new_lock, func(data unsafe.Pointer) {
		s.startLock((*C.struct_wlr_session_lock_v1)(data))
	})
}

func (s *Server) startLock(l *C.struct_wlr_session_lock_v1) {
	if s.lock != nil {
		// Another locker holds the lock; the protocol says the new one
		// is refused with "finished", which destroying it sends.
		C.wlr_session_lock_v1_destroy(l)
		return
	}
	log.Printf("ntw: session locked")
	sl := &sessionLock{s: s, l: l}
	s.lock = sl
	s.setLocked(true)

	sl.newSurface = listen(&l.events.new_surface, func(data unsafe.Pointer) {
		sl.addSurface((*C.struct_wlr_session_lock_surface_v1)(data))
	})
	sl.unlock = listen(&l.events.unlock, func(unsafe.Pointer) {
		log.Printf("ntw: session unlocked")
		sl.finish()
		s.setLocked(false)
	})
	sl.destroy = listen(&l.events.destroy, func(unsafe.Pointer) {
		// Destroyed without unlock: the locker died. Stay locked.
		log.Printf("ntw: the locker went away without unlocking; staying locked")
		sl.finish()
		s.lockAbandoned = true
		s.paintLock()
	})

	// Nothing but the lock background is drawn from the next frame on,
	// so the locker may be told the session is locked.
	C.wlr_session_lock_v1_send_locked(l)
}

// finish stops following the locker. Its surfaces' scene trees go away
// with the surfaces.
func (sl *sessionLock) finish() {
	for _, l := range []*listener{sl.newSurface, sl.unlock, sl.destroy} {
		l.remove()
	}
	for _, ls := range sl.surfaces {
		ls.mapL.remove()
		ls.destroy.remove()
	}
	sl.surfaces = nil
	if sl.s.lock == sl {
		sl.s.lock = nil
	}
}

func (sl *sessionLock) addSurface(ls *C.struct_wlr_session_lock_surface_v1) {
	s := sl.s
	o := s.outputs[ls.output]
	if o == nil {
		return
	}
	lsf := &lockSurface{sl: sl, ls: ls}
	lsf.tree = C.wlr_scene_subsurface_tree_create(s.lockTree, ls.surface)
	sl.surfaces = append(sl.surfaces, lsf)
	lsf.place(o)

	lsf.mapL = listen(&ls.surface.events._map, func(unsafe.Pointer) {
		s.refocusKeyboard()
		if s.cursor != nil {
			s.cursor.pointerMoved(nowMsec())
		}
	})
	lsf.destroy = listen(&ls.events.destroy, func(unsafe.Pointer) {
		lsf.mapL.remove()
		lsf.destroy.remove()
		sl.surfaces = slices.DeleteFunc(sl.surfaces, func(x *lockSurface) bool { return x == lsf })
		s.refocusKeyboard()
	})
}

// place puts the surface over its output and gives it the output's size.
func (lsf *lockSurface) place(o *output) {
	x, y, w, h := o.box()
	C.wlr_scene_node_set_position(&lsf.tree.node, C.int(x), C.int(y))
	C.wlr_session_lock_surface_v1_configure(lsf.ls, C.uint32_t(w), C.uint32_t(h))
}

// setLocked hides or shows everything but the lock.
func (s *Server) setLocked(on bool) {
	s.locked = on
	s.lockAbandoned = false
	for _, t := range []*C.struct_wlr_scene_tree{s.viewTree, s.floatTree, s.barTree, s.imeTree, s.dragTree,
		s.layers[0], s.layers[1], s.layers[2], s.layers[3]} {
		if t != nil {
			C.wlr_scene_node_set_enabled(&t.node, C.bool(!on))
		}
	}
	C.wlr_scene_node_set_enabled(&s.lockTree.node, C.bool(on))
	s.paintLock()
	if s.cursor != nil && on {
		s.cursor.cancelAll()
	}
	// showCurrent restores the top layer's state, the focus and the
	// pointer focus.
	s.showCurrent()
}

// paintLock sizes and colors each output's lock background.
func (s *Server) paintLock() {
	color := &lockColor[0]
	if s.lockAbandoned {
		color = &abandonedLock[0]
	}
	for _, o := range s.outputs {
		if o.lockBg == nil {
			continue
		}
		x, y, w, h := o.box()
		C.wlr_scene_node_set_position(&o.lockBg.node, C.int(x), C.int(y))
		C.wlr_scene_rect_set_size(o.lockBg, C.int(w), C.int(h))
		C.wlr_scene_rect_set_color(o.lockBg, color)
	}
}

// relayoutLock follows a change of an output's size.
func (s *Server) relayoutLock(o *output) {
	s.paintLock()
	if s.lock == nil {
		return
	}
	for _, lsf := range s.lock.surfaces {
		if lsf.ls.output == o.wlr {
			lsf.place(o)
		}
	}
}

// lockSurfaceFocus returns the surface that gets the keyboard while
// locked: the locker's surface on the primary output, or any of its
// mapped surfaces. nil when there is none yet.
func (s *Server) lockSurfaceFocus() *C.struct_wlr_surface {
	if s.lock == nil {
		return nil
	}
	var any *C.struct_wlr_surface
	for _, lsf := range s.lock.surfaces {
		if !lsf.ls.surface.mapped {
			continue
		}
		if s.primary != nil && lsf.ls.output == s.primary.wlr {
			return lsf.ls.surface
		}
		if any == nil {
			any = lsf.ls.surface
		}
	}
	return any
}
