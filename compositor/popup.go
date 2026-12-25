package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// xdgPopup is a menu or tooltip. It is drawn in its parent's scene tree, so
// it shows and hides together with the parent view.
type xdgPopup struct {
	p    *C.struct_wlr_xdg_popup
	sigs listeners
}

func newXDGPopup(s *Server, p *C.struct_wlr_xdg_popup) {
	// A layer surface's popup has no parent yet when xdg-shell announces
	// it; the layer surface announces it again once it has one.
	if p.parent == nil {
		return
	}
	var parentTree *C.struct_wlr_scene_tree
	if parent := C.wlr_xdg_surface_try_from_wlr_surface(p.parent); parent != nil && parent.data != nil {
		parentTree = (*C.struct_wlr_scene_tree)(parent.data)
	} else if t := layerTreeOf(p.parent); t != nil {
		parentTree = t
	} else {
		return
	}
	p.base.data = unsafe.Pointer(C.wlr_scene_xdg_surface_create(parentTree, p.base))

	pp := &xdgPopup{p: p}
	pp.sigs.on(&p.base.surface.events.commit, func(unsafe.Pointer) {
		if pp.p.base.initial_commit {
			s.unconstrainPopup(pp.p)
			C.wlr_xdg_surface_schedule_configure(pp.p.base)
		}
	})
	// GTK moves its menus after they appear (xdg_popup.reposition); the
	// new position must be kept on screen too.
	pp.sigs.on(&p.events.reposition, func(unsafe.Pointer) {
		s.unconstrainPopup(pp.p)
	})
	pp.sigs.on(&p.events.destroy, func(unsafe.Pointer) {
		pp.sigs.removeAll()
	})
}

// unconstrainPopup keeps a menu inside the output, flipping or sliding
// it as its positioner allows, instead of letting it run off the screen.
func (s *Server) unconstrainPopup(p *C.struct_wlr_xdg_popup) {
	// The box is given in the coordinates of the root surface the popup
	// chain hangs from: a window or a layer surface.
	root := rootSurface(p.parent)
	if root == nil {
		return
	}
	o := s.outputOf(root)
	if o == nil {
		return
	}
	sx, sy, ok := surfaceOrigin(root)
	if !ok {
		return
	}
	a := o.box()
	b := box{a.x - sx, a.y - sy, a.w, a.h}.wlr()
	C.wlr_xdg_popup_unconstrain_from_box(p, &b)
}

// rootSurface returns the window or layer surface that surf belongs to,
// through subsurfaces and popups; nil when a popup has no parent.
func rootSurface(surf *C.struct_wlr_surface) *C.struct_wlr_surface {
	for surf != nil {
		surf = C.wlr_surface_get_root_surface(surf)
		p := C.wlr_xdg_popup_try_from_wlr_surface(surf)
		if p == nil {
			break
		}
		surf = p.parent
	}
	return surf
}

// outputOf returns the output that surf, of a window or a layer surface,
// is shown on. A panel, a pinned window and a floating window the user
// moved may be on another output than the tabs.
func (s *Server) outputOf(surf *C.struct_wlr_surface) *output {
	if l := s.layerOf(surf); l != nil {
		return l.out
	}
	if v := s.viewOf(surf); v != nil {
		if o := s.pinnedOutput(v); o != nil {
			return o
		}
		if v.Floating() {
			g := v.Geometry()
			at := C.wlr_output_layout_output_at(s.layout, C.double(g.x+g.w/2), C.double(g.y+g.h/2))
			if o := s.outputs[at]; o != nil {
				return o
			}
		}
	}
	return s.primary
}
