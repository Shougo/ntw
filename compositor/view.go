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
}

// xdgView is an xdg-shell toplevel.
type xdgView struct {
	s    *Server
	tl   *C.struct_wlr_xdg_toplevel
	tree *C.struct_wlr_scene_tree

	fullscreen bool

	mapL, unmapL, commitL, destroyL *listener
	reqMaximize, reqFullscreen      *listener
	setTitle, setAppID              *listener
}

func newXDGView(s *Server, tl *C.struct_wlr_xdg_toplevel) {
	v := &xdgView{s: s, tl: tl}

	// The scene tree follows the surface: wlroots destroys it with the
	// xdg_surface. Popups look up their parent's tree through base.data.
	v.tree = C.wlr_scene_xdg_surface_create(s.viewTree, tl.base)
	tl.base.data = unsafe.Pointer(v.tree)
	C.wlr_scene_node_set_enabled(&v.tree.node, false)

	surf := tl.base.surface
	v.mapL = listen(&surf.events._map, func(unsafe.Pointer) {
		debugf("map: app_id=%q", v.AppID())
		s.addView(v)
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
