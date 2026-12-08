package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// wlroots does not install the protocol headers its layer shell and output
// power headers include, so they are generated here and kept in the
// repository; building
// ntw then needs no wlr-protocols package. Regenerate it with
// "go generate ./compositor" when wlroots moves to a new protocol version.
//
//go:generate sh -c "wayland-scanner server-header ${WLR_PROTOCOLS:-/usr/share/wlr-protocols}/unstable/wlr-layer-shell-unstable-v1.xml protocol/wlr-layer-shell-unstable-v1-protocol.h"
//go:generate sh -c "wayland-scanner server-header ${WLR_PROTOCOLS:-/usr/share/wlr-protocols}/unstable/wlr-output-power-management-unstable-v1.xml protocol/wlr-output-power-management-unstable-v1-protocol.h"

// Layer shell surfaces are notifications (mako), launchers (fuzzel,
// wofi), lock screens' helpers, wallpapers (swaybg) and panels. Each sits
// in one of four layers, from the bottom: background, bottom, top,
// overlay. Windows are between bottom and top.

// numLayers is the number of layer shell layers; the index is the
// protocol's layer value.
const numLayers = 4

// layerSurface is one layer shell surface.
type layerSurface struct {
	s     *Server
	ls    *C.struct_wlr_layer_surface_v1
	scene *C.struct_wlr_scene_layer_surface_v1
	out   *output
	layer C.enum_zwlr_layer_shell_v1_layer // the tree it is in

	mapL, unmapL, commitL, newPopupL, destroyL *listener
}

func (s *Server) initLayerShell() {
	shell := C.wlr_layer_shell_v1_create(s.display, 4)
	s.newLayer = listen(&shell.events.new_surface, func(data unsafe.Pointer) {
		s.addLayerSurface((*C.struct_wlr_layer_surface_v1)(data))
	})
}

func (s *Server) addLayerSurface(ls *C.struct_wlr_layer_surface_v1) {
	// A client that does not name an output gets the one windows are on.
	if ls.output == nil {
		if s.primary == nil {
			C.wlr_layer_surface_v1_destroy(ls)
			return
		}
		ls.output = s.primary.wlr
	}
	o := s.outputs[ls.output]
	if o == nil {
		C.wlr_layer_surface_v1_destroy(ls)
		return
	}

	l := &layerSurface{s: s, ls: ls, out: o, layer: ls.pending.layer}
	l.scene = C.wlr_scene_layer_surface_v1_create(s.layers[l.layer], ls)
	// Popups (a launcher's menu) find their parent's tree through data.
	ls.data = unsafe.Pointer(l.scene.tree)
	o.layers = append(o.layers, l)
	debugf("layer surface: namespace=%q layer=%d", C.GoString(ls.namespace), l.layer)

	surf := ls.surface
	l.mapL = listen(&surf.events._map, func(unsafe.Pointer) {
		if l.ls.current.keyboard_interactive != C.ZWLR_LAYER_SURFACE_V1_KEYBOARD_INTERACTIVITY_NONE {
			s.focusLayer(l)
		}
		s.arrangeLayers(l.out)
	})
	l.unmapL = listen(&surf.events.unmap, func(unsafe.Pointer) {
		s.unfocusLayer(l)
		s.arrangeLayers(l.out)
	})
	l.commitL = listen(&surf.events.commit, func(unsafe.Pointer) { l.handleCommit() })
	l.newPopupL = listen(&ls.events.new_popup, func(data unsafe.Pointer) {
		newXDGPopup(s, (*C.struct_wlr_xdg_popup)(data))
	})
	l.destroyL = listen(&ls.events.destroy, func(unsafe.Pointer) { l.handleDestroy() })
}

func (l *layerSurface) handleCommit() {
	ls := l.ls
	if !ls.initialized {
		return
	}
	// The client may move to another layer.
	if ls.current.layer != l.layer {
		l.layer = ls.current.layer
		C.wlr_scene_node_reparent(&l.scene.tree.node, l.s.layers[l.layer])
	}
	// The first commit wants a configure; later ones only when the
	// anchor, size, margins or exclusive zone changed.
	if ls.initial_commit || ls.current.committed != 0 {
		l.s.arrangeLayers(l.out)
	}
}

func (l *layerSurface) handleDestroy() {
	s := l.s
	for _, x := range []*listener{l.mapL, l.unmapL, l.commitL, l.newPopupL, l.destroyL} {
		x.remove()
	}
	s.unfocusLayer(l)
	if o := l.out; o != nil {
		for i, x := range o.layers {
			if x == l {
				o.layers = append(o.layers[:i], o.layers[i+1:]...)
				break
			}
		}
		// The scene node goes away with the surface.
		s.arrangeLayers(o)
	}
}

// arrangeLayers places the layer surfaces of o and computes the area they
// leave for the bars and windows (usable). Surfaces with an exclusive
// zone, such as a panel, are placed first and shrink that area; the
// others are then placed within what is left, as sway does.
func (s *Server) arrangeLayers(o *output) {
	if o == nil { // the output is going away
		return
	}
	x, y, w, h := o.box()
	full := C.struct_wlr_box{x: C.int(x), y: C.int(y), width: C.int(w), height: C.int(h)}
	usable := full

	infos := make([]layerInfo, len(o.layers))
	for i, l := range o.layers {
		infos[i] = layerInfo{
			layer:     int(l.ls.current.layer),
			exclusive: l.ls.current.exclusive_zone > 0,
			ready:     bool(l.ls.initialized),
		}
	}
	for _, i := range layerOrder(infos) {
		C.wlr_scene_layer_surface_v1_configure(o.layers[i].scene, &full, &usable)
	}

	u := box{int(usable.x), int(usable.y), int(usable.width), int(usable.height)}
	if u == o.usable {
		return
	}
	o.usable = u
	if o == s.primary {
		s.arrange()
	}
}

// layerInfo is what layerOrder needs to know about a layer surface.
type layerInfo struct {
	layer     int
	exclusive bool
	ready     bool // initialized: it may be configured
}

// layerOrder returns the indexes of the surfaces to configure, in order:
// the exclusive ones from the overlay layer down to the background, then
// the others in the same layer order.
func layerOrder(ls []layerInfo) []int {
	var order []int
	for _, exclusive := range []bool{true, false} {
		for layer := numLayers - 1; layer >= 0; layer-- {
			for i, l := range ls {
				if l.ready && l.layer == layer && l.exclusive == exclusive {
					order = append(order, i)
				}
			}
		}
	}
	return order
}

// destroyLayers closes the layer surfaces of an output that goes away.
func (o *output) destroyLayers() {
	for _, l := range append([]*layerSurface(nil), o.layers...) {
		l.out = nil
		C.wlr_layer_surface_v1_destroy(l.ls)
	}
	o.layers = nil
}

// focusLayer gives the keyboard to a layer surface that asks for it (a
// launcher, a lock screen helper). Windows keep their place; the keyboard
// returns to the window when the surface goes away.
func (s *Server) focusLayer(l *layerSurface) {
	s.layerFocus = l
	s.refocusKeyboard()
}

func (s *Server) unfocusLayer(l *layerSurface) {
	if s.layerFocus != l {
		return
	}
	s.layerFocus = nil
	s.refocusKeyboard()
}

// layerTreeOf returns the scene tree of a layer shell surface, for its
// popups, or nil when surf is not one.
func layerTreeOf(surf *C.struct_wlr_surface) *C.struct_wlr_scene_tree {
	ls := C.wlr_layer_surface_v1_try_from_wlr_surface(surf)
	if ls == nil || ls.data == nil {
		return nil
	}
	return (*C.struct_wlr_scene_tree)(ls.data)
}
