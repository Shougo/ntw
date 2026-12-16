package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// View is a window that ntw manages. xdgView implements it for xdg-shell,
// the only kind of window: X11 applications come through
// xwayland-satellite, which turns them into xdg-shell windows.
//
// The tab, workspace and output logic deals only with View.
type View interface {
	Title() string
	AppID() string
	Close()
	// Configure places the view at area's top-left corner in the layout
	// and asks the client to use area's size.
	Configure(area box)
	Activate(active bool)
	SetVisible(visible bool)
	// Surface is the window's main surface, which gets the keyboard;
	// nil for none (the tests' windows).
	Surface() *wlrSurface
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

	// For moving and resizing a floating view: its box (borders not
	// included) and size limits; MoveTo moves it; RequestSize asks the
	// client for a size. Between BeginResize and EndResize, the edges
	// opposite those being resized stay in place whatever size the client
	// picks.
	Geometry() box
	Limits() sizeLimits
	MoveTo(x, y int)
	RequestSize(w, h int)
	BeginResize(edges uint32)
	EndResize()

	// Urgent reports whether the view wants attention; the bars mark it
	// until it gets the focus.
	Urgent() bool
	SetUrgent(on bool)
}

// wlrSurface is wlroots' surface, named so that the tests, which cannot
// use cgo, can implement View.
type wlrSurface = C.struct_wlr_surface

// xdgView is an xdg-shell toplevel.
type xdgView struct {
	s    *Server
	tl   *C.struct_wlr_xdg_toplevel
	tree *C.struct_wlr_scene_tree

	fullscreen bool
	floating   bool
	placedW    int // size PlaceFloating last placed, to re-center on change
	placedH    int
	// fx, fy is the layout position of a floating window's top-left
	// corner (its window geometry, borders not included). userPlaced is
	// set once the user moved or resized it; it is then no longer
	// centered.
	fx, fy     int
	userPlaced bool
	border     [4]*C.struct_wlr_scene_rect // top, bottom, left, right
	active     bool
	// resizeStart is the box when a resize began, nil otherwise.
	resizeStart *box
	resizeEdges uint32
	urgent      bool
	area        box // a tab's area, from the last Configure
	sizeSent    sizeRequest

	sigs listeners
	// The window in other programs' window lists, while it is mapped.
	listed listedToplevel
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
	v.sigs.on(&surf.events._map, func(unsafe.Pointer) {
		// Judge floating again at map, as sway does: toolkits such as
		// GTK send the minimum and maximum size only after the first
		// commit, and the app_id and title may have arrived since.
		p := v.placement()
		if p.fullscreen && !v.fullscreen {
			v.SetFullscreen(true)
		}
		switch want := v.wantFloating(p); {
		case v.fullscreen && v.floating:
			v.SetFloating(false, 0, 0)
		case !v.fullscreen && want && !v.floating:
			v.SetFloating(true, 0, 0)
		case !want && v.floating:
			v.SetFloating(false, 0, 0)
		}
		debugf("map: app_id=%q title=%q floating=%v workspace=%d",
			v.AppID(), v.Title(), v.floating, p.workspace)
		if v.floating {
			s.addFloatView(v, p.workspace)
		} else {
			s.addView(v, p.workspace)
		}
		// Asked before mapping to be fullscreen on another output
		// (wl-mirror --fullscreen-output): pinned there.
		if o := s.pinTarget(v.tl.requested.fullscreen_output); v.fullscreen && o != nil {
			s.pin(v, o)
		}
		v.listed.add(v)
	})
	v.sigs.on(&surf.events.unmap, func(unsafe.Pointer) {
		debugf("unmap: app_id=%q", v.AppID())
		v.listed.remove()
		s.removeView(v)
	})
	v.sigs.on(&surf.events.commit, func(unsafe.Pointer) { v.handleCommit() })
	v.sigs.on(&tl.events.destroy, func(unsafe.Pointer) { v.handleDestroy() })

	// xdg-shell requires a configure in reply to these requests even if
	// the state does not change. Every window already fills the space
	// between the bars, so a maximize request only gets the current
	// state again.
	reply := func(unsafe.Pointer) {
		if v.tl.base.initialized {
			C.wlr_xdg_surface_schedule_configure(v.tl.base)
		}
	}
	v.sigs.on(&tl.events.request_maximize, reply)
	// A fullscreen request (F11 in a browser, a video player) is granted,
	// as sway does. Before the first commit the request is only recorded:
	// handleCommit applies it.
	v.sigs.on(&tl.events.request_fullscreen, func(unsafe.Pointer) {
		if !v.tl.base.initialized {
			return
		}
		on := bool(v.tl.requested.fullscreen)
		// Fullscreen on another output than the tabs' (wl-mirror):
		// pinned there.
		if o := s.pinTarget(v.tl.requested.fullscreen_output); on && o != nil &&
			(s.ws.Contains(v) || s.pinnedOutput(v) != nil) {
			s.pin(v, o)
			return
		}
		// Leaving fullscreen, or going fullscreen among the tabs: a
		// pinned window rejoins the tabs first.
		if p := s.pinnedOutput(v); p != nil {
			s.unpin(p)
			if !on {
				return
			}
		}
		if s.ws.Contains(v) {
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

	// Clients with their own title bars ask to be moved or resized when
	// it is dragged. Only floating windows can be.
	v.sigs.on(&tl.events.request_move, func(unsafe.Pointer) {
		if v.floating && s.cursor != nil {
			s.focusView(v)
			s.cursor.grabButton = 0 // the client's own button press
			s.cursor.beginMove(v)
		}
	})
	v.sigs.on(&tl.events.request_resize, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_xdg_toplevel_resize_event)(data)
		if v.floating && s.cursor != nil && ev.edges != 0 {
			s.focusView(v)
			s.cursor.grabButton = 0
			s.cursor.beginResize(v, uint32(ev.edges))
		}
	})

	// The bar shows the title (or the app_id when there is no title).
	v.sigs.on(&tl.events.set_title, func(unsafe.Pointer) {
		v.listed.update(v)
		s.updateBar()
	})
	v.sigs.on(&tl.events.set_app_id, func(unsafe.Pointer) {
		v.listed.update(v)
		s.updateBar()
	})
}

func (v *xdgView) handleCommit() {
	if !v.tl.base.initial_commit {
		// A tab smaller than its area stays centered as its size changes.
		if !v.floating && v.area.w > 0 {
			v.centerInArea()
		}
		// A floating window that changed its size gets new borders, and
		// is centered again unless the user placed it.
		if v.floating && bool(v.tl.base.surface.mapped) {
			g := v.tl.base.geometry
			if int(g.width) != v.placedW || int(g.height) != v.placedH {
				// While resizing, keep the edges the user is not
				// dragging in place.
				if st := v.resizeStart; st != nil {
					nb := anchorBox(*st, v.resizeEdges, int(g.width), int(g.height))
					v.fx, v.fy = nb.x, nb.y
				}
				if a, ok := v.s.viewBox(); ok {
					v.PlaceFloating(a)
				}
			}
		}
		if v.s.cursor != nil && bool(v.tl.base.surface.mapped) {
			v.s.cursor.enterIfUncovered()
		}
		return
	}
	// Dialogs and the like float; the first configure lets them pick
	// their own size.
	p := v.placement()
	wantFull := bool(v.tl.requested.fullscreen) || p.fullscreen
	if !wantFull && v.wantFloating(p) {
		v.SetFloating(true, 0, 0)
		return
	}
	// The first configure decides the size the client maps with. Tell it
	// that it is tiled on every edge, as sway does for tabbed windows, so
	// it drops shadows and rounded corners.
	C.wlr_xdg_toplevel_set_tiled(v.tl,
		C.WLR_EDGE_TOP|C.WLR_EDGE_BOTTOM|C.WLR_EDGE_LEFT|C.WLR_EDGE_RIGHT)
	// A client may ask for fullscreen before it maps (mpv --fs), or a
	// rule may.
	if wantFull {
		v.SetFullscreen(true)
	}
	// The first configure is sent whatever the size.
	v.sizeSent = sizeRequest{}
	if a, ok := v.s.boxFor(v); ok {
		v.requestSize(a.w, a.h)
	} else {
		v.requestSize(0, 0)
	}
}

func (v *xdgView) handleDestroy() {
	debugf("destroy: app_id=%q", v.AppID())
	v.sigs.removeAll()
	v.listed.remove()
	delete(v.s.views, v.tl)
	// Normally unmap already removed it; this covers a destroy without
	// unmap.
	v.s.removeView(v)
}

func (v *xdgView) Title() string { return C.GoString(v.tl.title) }
func (v *xdgView) AppID() string { return C.GoString(v.tl.app_id) }
func (v *xdgView) Close()        { C.wlr_xdg_toplevel_send_close(v.tl) }

func (v *xdgView) Configure(area box) {
	v.area = area
	v.centerInArea()
	if v.tl.base.initialized {
		v.requestSize(area.w, area.h)
	}
}

// requestSize asks the client for w×h. wlroots schedules a configure for
// every request, even of the size the client has already; arrange runs
// over every window whenever one opens or closes, so without this check
// every window would be configured, and redraw, each time.
func (v *xdgView) requestSize(w, h int) {
	if v.sizeSent.need(w, h) {
		C.wlr_xdg_toplevel_set_size(v.tl, C.int32_t(w), C.int32_t(h))
	}
}

// centerInArea places a tab in its area. A window that stays smaller than
// the area, such as a fixed-size dialog made a tab, is centered in it, as
// sway does; one that fills it is at its top-left corner.
func (v *xdgView) centerInArea() {
	a := v.area
	g := v.tl.base.geometry
	x := a.x + max(0, (a.w-int(g.width))/2)
	y := a.y + max(0, (a.h-int(g.height))/2)
	if g.width == 0 || g.height == 0 {
		x, y = a.x, a.y
	}
	C.wlr_scene_node_set_position(&v.tree.node, C.int(x), C.int(y))
	v.clip(true)
}

// clip cuts a tab down to its window geometry, or removes the cut. A
// client may draw shadows around the window (Electron apps do, 10px
// wide); on a tab they would reach into the output next to the primary
// one. With a second output there, Electron apps were seen to get their
// buffers back only seconds later and so to stop drawing, as if they
// ignored input; with the clip they work, as under sway, which clips
// tiled windows the same way.
// Popups are left out: they are drawn in the same tree but may extend
// past the window.
func (v *xdgView) clip(on bool) {
	n := C.ntw_surface_tree(v.tree)
	if n == nil {
		return
	}
	g := v.tl.base.geometry
	if !on || g.width == 0 || g.height == 0 {
		C.wlr_scene_subsurface_tree_set_clip(n, nil)
		return
	}
	C.wlr_scene_subsurface_tree_set_clip(n, &g)
}

func (v *xdgView) Activate(active bool) {
	v.active = active
	v.colorBorder()
	if v.tl.base.initialized {
		C.wlr_xdg_toplevel_set_activated(v.tl, C.bool(active))
	}
	v.listed.setActivated(active)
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
//     it cannot fill the screen.
//
// This is sway's own rule (wants_floating in xdg_shell.c). Anything else,
// such as the sway config's for_window [app_id="^$" title="^$"], is a
// "rule" in the init file.
func shouldFloat(tl *C.struct_wlr_xdg_toplevel) bool {
	c := tl.current
	return tl.parent != nil ||
		(c.min_width > 0 && c.min_height > 0 &&
			(c.min_width == c.max_width || c.min_height == c.max_height))
}

// placement is what the rules say about v now.
func (v *xdgView) placement() placement {
	return placementFor(v.s.rules, v.AppID(), v.Title())
}

// wantFloating says whether v should float: as a rule says, or else by
// shouldFloat.
func (v *xdgView) wantFloating(p placement) bool {
	if p.floating != nil {
		return *p.floating
	}
	return shouldFloat(v.tl)
}

func (v *xdgView) Floating() bool { return v.floating }

func (v *xdgView) SetFloating(on bool, w, h int) {
	v.floating = on
	v.placedW, v.placedH = 0, 0
	v.userPlaced = false
	tree := v.s.viewTree
	if on {
		tree = v.s.floatTree
	}
	C.wlr_scene_node_reparent(&v.tree.node, tree)
	v.showBorder(on)
	if !v.tl.base.initialized {
		return
	}
	if on {
		// Not tiled: it may draw its own shadows and corners.
		C.wlr_xdg_toplevel_set_tiled(v.tl, 0)
		v.requestSize(w, h)
	} else {
		C.wlr_xdg_toplevel_set_tiled(v.tl,
			C.WLR_EDGE_TOP|C.WLR_EDGE_BOTTOM|C.WLR_EDGE_LEFT|C.WLR_EDGE_RIGHT)
	}
}

// PlaceFloating centers the window in area, unless the user has placed
// it, and redraws its borders.
func (v *xdgView) PlaceFloating(area box) {
	g := v.tl.base.geometry
	w, h := int(g.width), int(g.height)
	if w == 0 || h == 0 {
		return // not committed a size yet; placed on the next commit
	}
	v.placedW, v.placedH = w, h
	if !v.userPlaced {
		v.fx = area.x + (area.w-w)/2
		v.fy = area.y + (area.h-h)/2
	}
	// The scene draws the window geometry at the tree's origin, so the
	// tree goes where the window's top-left corner should be.
	C.wlr_scene_node_set_position(&v.tree.node, C.int(v.fx), C.int(v.fy))
	v.clip(false)
	v.layoutBorder(w, h)
}

// MoveTo puts a floating window's top-left corner at (x, y); from then on
// it is no longer centered.
func (v *xdgView) MoveTo(x, y int) {
	v.fx, v.fy = x, y
	v.userPlaced = true
	C.wlr_scene_node_set_position(&v.tree.node, C.int(x), C.int(y))
}

// Geometry is the layout box of a floating window, borders not included.
func (v *xdgView) Geometry() box {
	g := v.tl.base.geometry
	return box{v.fx, v.fy, int(g.width), int(g.height)}
}

func (v *xdgView) Limits() sizeLimits {
	c := v.tl.current
	return sizeLimits{int(c.min_width), int(c.min_height), int(c.max_width), int(c.max_height)}
}

func (v *xdgView) RequestSize(w, h int) { v.requestSize(w, h) }

func (v *xdgView) BeginResize(edges uint32) {
	g := v.Geometry()
	v.resizeStart = &g
	v.resizeEdges = edges
	v.userPlaced = true
	C.wlr_xdg_toplevel_set_resizing(v.tl, true)
}

func (v *xdgView) EndResize() {
	v.resizeStart = nil
	C.wlr_xdg_toplevel_set_resizing(v.tl, false)
}

// borderWidth is the width of a floating window's border, in pixels: the
// 2 of sway's default_floating_border.
const borderWidth = 2

// Border colors, from the sway config's client colors (the child border
// is the background color there):
//
//	client.focused   #444444 #444444 #CCCCCC #2ECC71
//	client.unfocused #16404B #16404B #2ECC71 #222222
var (
	borderFocused   = [4]C.float{0x44 / 255.0, 0x44 / 255.0, 0x44 / 255.0, 1}
	borderUnfocused = [4]C.float{0x16 / 255.0, 0x40 / 255.0, 0x4b / 255.0, 1}
)

// showBorder creates the border of a floating window on first use, and
// shows or hides it. Tabs have no border: the tab bar marks them.
func (v *xdgView) showBorder(on bool) {
	if v.border[0] == nil {
		if !on {
			return
		}
		for i := range v.border {
			v.border[i] = C.wlr_scene_rect_create(v.tree, 0, 0, &borderUnfocused[0])
		}
		v.colorBorder()
	}
	for _, r := range v.border {
		C.wlr_scene_node_set_enabled(&r.node, C.bool(on))
	}
}

// layoutBorder puts the border around a w×h window, outside it.
func (v *xdgView) layoutBorder(w, h int) {
	if v.border[0] == nil {
		return
	}
	b := borderWidth
	for i, r := range [4]box{
		{-b, -b, w + 2*b, b}, // top
		{-b, h, w + 2*b, b},  // bottom
		{-b, 0, b, h},        // left
		{w, 0, b, h},         // right
	} {
		placeRect(v.border[i], r)
		// Keep the border below popups, which are drawn in the same tree.
		C.wlr_scene_node_lower_to_bottom(&v.border[i].node)
	}
}

func (v *xdgView) colorBorder() {
	c := &borderUnfocused[0]
	if v.active {
		c = &borderFocused[0]
	}
	for _, r := range v.border {
		if r != nil {
			C.wlr_scene_rect_set_color(r, c)
		}
	}
}

func (v *xdgView) Urgent() bool      { return v.urgent }
func (v *xdgView) SetUrgent(on bool) { v.urgent = on }

func (v *xdgView) Raise() { C.wlr_scene_node_raise_to_top(&v.tree.node) }

func (v *xdgView) Fullscreen() bool { return v.fullscreen }

func (v *xdgView) SetFullscreen(on bool) {
	v.fullscreen = on
	// This also schedules the configure the request needs.
	C.wlr_xdg_toplevel_set_fullscreen(v.tl, C.bool(on))
	v.listed.setFullscreen(on)
}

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
	if s.primary == nil {
		return
	}
	// The box is given in the coordinates of the root surface the popup
	// chain hangs from: a window or a layer surface.
	root := p.parent
	for root != nil {
		pp := C.wlr_xdg_popup_try_from_wlr_surface(root)
		if pp == nil {
			break
		}
		root = pp.parent
	}
	if root == nil {
		return
	}
	sx, sy, ok := surfaceOrigin(root)
	if !ok {
		return
	}
	a := s.primary.box()
	b := box{a.x - sx, a.y - sy, a.w, a.h}.wlr()
	C.wlr_xdg_popup_unconstrain_from_box(p, &b)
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
