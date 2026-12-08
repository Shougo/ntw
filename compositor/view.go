package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// View is a window that ntw manages. xdgView implements it for xdg-shell;
// an XWayland implementation will be added later.
//
// The tab, workspace and output logic deals only with View, so adding a new
// kind of window means adding one implementation of this interface.
type View interface {
	Title() string
	AppID() string
	Close()
	// Configure places the view at (x, y) in the layout and asks the
	// client to use the size w×h.
	Configure(x, y, w, h int)
	Activate(active bool)
	SetVisible(visible bool)
	Surface() *C.struct_wlr_surface
	// Fullscreen reports the view's fullscreen state; SetFullscreen sets
	// it and tells the client. The size comes with the next Configure.
	Fullscreen() bool
	SetFullscreen(on bool)
	// Floating reports whether the view floats above the tab;
	// SetFloating changes it. A floating view asks for the size w×h, or
	// picks its own size when both are 0. PlaceFloating centers it in
	// area at its current size.
	Floating() bool
	SetFloating(on bool, w, h int)
	PlaceFloating(area box)
	// Raise puts the view above its siblings in the scene.
	Raise()
}

// xdgView is an xdg-shell toplevel.
type xdgView struct {
	s    *Server
	tl   *C.struct_wlr_xdg_toplevel
	tree *C.struct_wlr_scene_tree

	fullscreen bool
	floating   bool
	placedW    int // size PlaceFloating last centered, to re-center on change
	placedH    int

	mapL, unmapL, commitL, destroyL *listener
	reqMaximize, reqFullscreen      *listener
	setTitle, setAppID              *listener
}

func newXDGView(s *Server, tl *C.struct_wlr_xdg_toplevel) {
	v := &xdgView{s: s, tl: tl}
	s.views[tl] = v

	// The scene tree follows the surface: wlroots destroys it with the
	// xdg_surface. Popups look up their parent's tree through base.data.
	v.tree = C.wlr_scene_xdg_surface_create(s.viewTree, tl.base)
	tl.base.data = unsafe.Pointer(v.tree)
	C.wlr_scene_node_set_enabled(&v.tree.node, false)

	surf := tl.base.surface
	v.mapL = listen(&surf.events._map, func(unsafe.Pointer) {
		// Judge floating again at map, as sway does: toolkits such as
		// GTK send the minimum and maximum size only after the first
		// commit.
		if !v.floating && !v.fullscreen && shouldFloat(v.tl) {
			v.SetFloating(true, 0, 0)
		}
		debugf("map: app_id=%q floating=%v", v.AppID(), v.floating)
		if v.floating {
			s.addFloatView(v)
		} else {
			s.addView(v)
		}
	})
	v.unmapL = listen(&surf.events.unmap, func(unsafe.Pointer) {
		debugf("unmap: app_id=%q", v.AppID())
		s.removeView(v)
	})
	v.commitL = listen(&surf.events.commit, func(unsafe.Pointer) { v.handleCommit() })
	v.destroyL = listen(&tl.events.destroy, func(unsafe.Pointer) { v.handleDestroy() })

	// xdg-shell requires a configure in reply to these requests even if
	// the state does not change. Every window already fills the space
	// between the bars, so a maximize request only gets the current
	// state again.
	reply := func(unsafe.Pointer) {
		if v.tl.base.initialized {
			C.wlr_xdg_surface_schedule_configure(v.tl.base)
		}
	}
	v.reqMaximize = listen(&tl.events.request_maximize, reply)
	// A fullscreen request (F11 in a browser, a video player) is granted,
	// as sway does. Before the first commit the request is only recorded:
	// handleCommit applies it.
	v.reqFullscreen = listen(&tl.events.request_fullscreen, func(unsafe.Pointer) {
		if !v.tl.base.initialized {
			return
		}
		on := bool(v.tl.requested.fullscreen)
		if on && v.tl.requested.fullscreen_output != nil {
			// wl-mirror asks for a given output. ntw shows windows on
			// one output only for now, so the window goes fullscreen
			// there.
			debugf("fullscreen on output %s requested; using the primary output",
				C.GoString(v.tl.requested.fullscreen_output.name))
		}
		if s.ws.contains(v) {
			// Fullscreen is for tabs: a floating window that asks for it
			// becomes the current tab first.
			if on && v.floating {
				s.setFloating(v, false)
			}
			s.setFullscreen(v, on)
		} else {
			v.SetFullscreen(on)
		}
	})

	// The bar shows the title (or the app_id when there is no title).
	v.setTitle = listen(&tl.events.set_title, func(unsafe.Pointer) { s.updateBar() })
	v.setAppID = listen(&tl.events.set_app_id, func(unsafe.Pointer) { s.updateBar() })
}

func (v *xdgView) handleCommit() {
	if !v.tl.base.initial_commit {
		// A floating window that changed its size is centered again.
		if v.floating && bool(v.tl.base.surface.mapped) {
			g := v.tl.base.geometry
			if int(g.width) != v.placedW || int(g.height) != v.placedH {
				if x, y, w, h, ok := v.s.viewBox(); ok {
					v.PlaceFloating(box{x, y, w, h})
				}
			}
		}
		return
	}
	// Dialogs and the like float; the first configure lets them pick
	// their own size.
	if !bool(v.tl.requested.fullscreen) && shouldFloat(v.tl) {
		v.SetFloating(true, 0, 0)
		return
	}
	// The first configure decides the size the client maps with. Tell it
	// that it is tiled on every edge, as sway does for tabbed windows, so
	// it drops shadows and rounded corners.
	C.wlr_xdg_toplevel_set_tiled(v.tl,
		C.WLR_EDGE_TOP|C.WLR_EDGE_BOTTOM|C.WLR_EDGE_LEFT|C.WLR_EDGE_RIGHT)
	// A client may ask for fullscreen before it maps (mpv --fs).
	if v.tl.requested.fullscreen {
		v.SetFullscreen(true)
	}
	if _, _, w, h, ok := v.s.boxFor(v); ok {
		C.wlr_xdg_toplevel_set_size(v.tl, C.int32_t(w), C.int32_t(h))
	} else {
		C.wlr_xdg_toplevel_set_size(v.tl, 0, 0)
	}
}

func (v *xdgView) handleDestroy() {
	debugf("destroy: app_id=%q", v.AppID())
	v.mapL.remove()
	v.unmapL.remove()
	v.commitL.remove()
	v.destroyL.remove()
	v.reqMaximize.remove()
	v.reqFullscreen.remove()
	v.setTitle.remove()
	v.setAppID.remove()
	delete(v.s.views, v.tl)
	// Normally unmap already removed it; this covers a destroy without
	// unmap.
	v.s.removeView(v)
}

func (v *xdgView) Title() string { return C.GoString(v.tl.title) }
func (v *xdgView) AppID() string { return C.GoString(v.tl.app_id) }
func (v *xdgView) Close()        { C.wlr_xdg_toplevel_send_close(v.tl) }

func (v *xdgView) Configure(x, y, w, h int) {
	C.wlr_scene_node_set_position(&v.tree.node, C.int(x), C.int(y))
	if v.tl.base.initialized {
		C.wlr_xdg_toplevel_set_size(v.tl, C.int32_t(w), C.int32_t(h))
	}
}

func (v *xdgView) Activate(active bool) {
	if v.tl.base.initialized {
		C.wlr_xdg_toplevel_set_activated(v.tl, C.bool(active))
	}
}

func (v *xdgView) SetVisible(visible bool) {
	C.wlr_scene_node_set_enabled(&v.tree.node, C.bool(visible))
}

func (v *xdgView) Surface() *C.struct_wlr_surface { return v.tl.base.surface }

// shouldFloat says whether a new window floats instead of becoming a tab,
// judged at its first commit and again at map:
//
//   - it has a parent: a dialog of another window (file chooser, preferences);
//   - its width or height is fixed (minimum = maximum), as zenity's are:
//     it cannot fill the screen;
//   - it has neither app_id nor title, like the sway config's
//     for_window [app_id="^$" title="^$"] rule for splash and helper windows.
//
// The first two are sway's own rule (wants_floating in xdg_shell.c).
func shouldFloat(tl *C.struct_wlr_xdg_toplevel) bool {
	c := tl.current
	return tl.parent != nil ||
		(c.min_width > 0 && c.min_height > 0 &&
			(c.min_width == c.max_width || c.min_height == c.max_height)) ||
		(tl.app_id == nil || *tl.app_id == 0) && (tl.title == nil || *tl.title == 0)
}

func (v *xdgView) Floating() bool { return v.floating }

func (v *xdgView) SetFloating(on bool, w, h int) {
	v.floating = on
	v.placedW, v.placedH = 0, 0
	tree := v.s.viewTree
	if on {
		tree = v.s.floatTree
	}
	C.wlr_scene_node_reparent(&v.tree.node, tree)
	if !v.tl.base.initialized {
		return
	}
	if on {
		// Not tiled: it may draw its own shadows and corners.
		C.wlr_xdg_toplevel_set_tiled(v.tl, 0)
		C.wlr_xdg_toplevel_set_size(v.tl, C.int32_t(w), C.int32_t(h))
	} else {
		C.wlr_xdg_toplevel_set_tiled(v.tl,
			C.WLR_EDGE_TOP|C.WLR_EDGE_BOTTOM|C.WLR_EDGE_LEFT|C.WLR_EDGE_RIGHT)
	}
}

func (v *xdgView) PlaceFloating(area box) {
	g := v.tl.base.geometry
	w, h := int(g.width), int(g.height)
	if w == 0 || h == 0 {
		return // not committed a size yet; placed on the next commit
	}
	v.placedW, v.placedH = w, h
	// Center the window geometry; the surface may extend beyond it with
	// shadows (geometry x/y is that offset).
	x := area.x + (area.w-w)/2 - int(g.x)
	y := area.y + (area.h-h)/2 - int(g.y)
	C.wlr_scene_node_set_position(&v.tree.node, C.int(x), C.int(y))
}

func (v *xdgView) Raise() { C.wlr_scene_node_raise_to_top(&v.tree.node) }

func (v *xdgView) Fullscreen() bool { return v.fullscreen }

func (v *xdgView) SetFullscreen(on bool) {
	v.fullscreen = on
	// This also schedules the configure the request needs.
	C.wlr_xdg_toplevel_set_fullscreen(v.tl, C.bool(on))
}

// xdgPopup is a menu or tooltip. It is drawn in its parent's scene tree, so
// it shows and hides together with the parent view.
type xdgPopup struct {
	p                 *C.struct_wlr_xdg_popup
	commitL, destroyL *listener
}

func newXDGPopup(p *C.struct_wlr_xdg_popup) {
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
	pp.commitL = listen(&p.base.surface.events.commit, func(unsafe.Pointer) {
		if pp.p.base.initial_commit {
			C.wlr_xdg_surface_schedule_configure(pp.p.base)
		}
	})
	pp.destroyL = listen(&p.events.destroy, func(unsafe.Pointer) {
		pp.commitL.remove()
		pp.destroyL.remove()
	})
}

// viewOf returns the view a surface belongs to: the toplevel itself, one
// of its subsurfaces, or one of its popups (followed up to the toplevel).
// It returns nil for anything else, such as a layer surface.
func (s *Server) viewOf(surf *C.struct_wlr_surface) View {
	for range 16 { // popups nest only a few levels deep
		if surf == nil {
			return nil
		}
		root := C.wlr_surface_get_root_surface(surf)
		if tl := C.wlr_xdg_toplevel_try_from_wlr_surface(root); tl != nil {
			if v, ok := s.views[tl]; ok {
				return v
			}
			return nil
		}
		p := C.wlr_xdg_popup_try_from_wlr_surface(root)
		if p == nil {
			return nil
		}
		surf = p.parent
	}
	return nil
}
