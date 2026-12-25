package compositor

// #include "wlr.h"
import "C"

import (
	"slices"
	"unsafe"
)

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

	sigs listeners
}

func (s *Server) initLayerShell() {
	shell := C.wlr_layer_shell_v1_create(s.display, 4)
	s.signals.on(&shell.events.new_surface, func(data unsafe.Pointer) {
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
	l.sigs.on(&surf.events._map, func(unsafe.Pointer) {
		// As in sway, a desktop below the windows does not take the
		// keyboard when it appears, only when it is clicked.
		if l.keyboard() != layerKeysNone && l.aboveWindows() {
			s.focusLayer(l)
		}
		s.arrangeLayers(l.out)
	})
	l.sigs.on(&surf.events.unmap, func(unsafe.Pointer) {
		s.unfocusLayer(l)
		s.arrangeLayers(l.out)
	})
	l.sigs.on(&surf.events.commit, func(unsafe.Pointer) { l.handleCommit() })
	l.sigs.on(&ls.events.new_popup, func(data unsafe.Pointer) {
		newXDGPopup(s, (*C.struct_wlr_xdg_popup)(data))
	})
	l.sigs.on(&ls.events.destroy, func(unsafe.Pointer) { l.handleDestroy() })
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
	if ls.surface.mapped && ls.current.committed&C.WLR_LAYER_SURFACE_V1_STATE_KEYBOARD_INTERACTIVITY != 0 {
		switch l.keyboard() {
		case layerKeysNone:
			l.s.unfocusLayer(l)
		case layerKeysExclusive:
			l.s.focusLayer(l)
		}
	}
	// The first commit wants a configure; later ones only when the
	// anchor, size, margins or exclusive zone changed.
	if ls.initial_commit || ls.current.committed != 0 {
		l.s.arrangeLayers(l.out)
	}
}

func (l *layerSurface) handleDestroy() {
	s := l.s
	l.sigs.removeAll()
	s.unfocusLayer(l)
	if o := l.out; o != nil {
		o.layers = slices.DeleteFunc(o.layers, func(x *layerSurface) bool { return x == l })
		// The scene node goes away with the surface.
		s.arrangeLayers(o)
	}
}

// arrangeLayers places the layer surfaces of o and computes the area they
// leave for the bars and windows (usable). Surfaces with an exclusive
// zone, such as a panel, are placed first and shrink that area; the
// others are then placed within what is left, as sway does.
func (s *Server) arrangeLayers(o *output) {
	if o == nil || o.lo == nil { // the output is going away or disabled
		return
	}
	full := o.box().wlr()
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

	u := boxOf(usable)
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
	layers := o.layers
	o.layers = nil // nobody finds one that is destroyed already
	for _, l := range layers {
		l.out = nil
		C.wlr_layer_surface_v1_destroy(l.ls)
	}
}

// layerKeys says how a layer surface wants the keyboard.
type layerKeys int

const (
	layerKeysNone layerKeys = iota
	// layerKeysOnDemand: like a window, it gets the keyboard when it
	// appears or is clicked, and loses it when a window is.
	layerKeysOnDemand
	// layerKeysExclusive: it has the keyboard as long as it is there.
	layerKeysExclusive
)

func (l *layerSurface) keyboard() layerKeys {
	switch l.ls.current.keyboard_interactive {
	case C.ZWLR_LAYER_SURFACE_V1_KEYBOARD_INTERACTIVITY_NONE:
		return layerKeysNone
	case C.ZWLR_LAYER_SURFACE_V1_KEYBOARD_INTERACTIVITY_EXCLUSIVE:
		// Below the windows the protocol leaves the choice to ntw: the
		// windows could otherwise never be typed in.
		if l.aboveWindows() {
			return layerKeysExclusive
		}
	}
	return layerKeysOnDemand
}

func (l *layerSurface) aboveWindows() bool {
	return l.ls.current.layer >= C.ZWLR_LAYER_SHELL_V1_LAYER_TOP
}

// focusLayer gives the keyboard to a layer surface that asks for it (a
// launcher, a lock screen helper). Windows keep their place; the keyboard
// returns to the window when the surface goes away. An exclusive surface
// yields only to another one.
func (s *Server) focusLayer(l *layerSurface) {
	if f := s.layerFocus; f == l ||
		(f != nil && f.keyboard() == layerKeysExclusive && l.keyboard() != layerKeysExclusive) {
		return
	}
	s.layerFocus = l
	s.closeMenus()
	s.refocusKeyboard()
}

// unfocusLayer takes the keyboard from l, which goes away or no longer
// wants it: another exclusive surface gets it, or else the window.
func (s *Server) unfocusLayer(l *layerSurface) {
	if s.layerFocus != l {
		return
	}
	s.layerFocus = nil
	for _, o := range s.outputs {
		for _, x := range o.layers {
			if x == l || !x.ls.surface.mapped || x.keyboard() != layerKeysExclusive {
				continue
			}
			if f := s.layerFocus; f == nil || x.ls.current.layer > f.ls.current.layer {
				s.layerFocus = x
			}
		}
	}
	s.closeMenus()
	s.refocusKeyboard()
}

// dropLayerFocus gives the keyboard back to the window when a layer
// surface has it only on demand, as the user turns to a window.
func (s *Server) dropLayerFocus() {
	if l := s.layerFocus; l != nil && l.keyboard() != layerKeysExclusive {
		s.unfocusLayer(l)
	}
}

// layerOf returns the layer surface that surf belongs to: the surface
// itself, one of its subsurfaces or one of its popups. nil for none.
func (s *Server) layerOf(surf *C.struct_wlr_surface) *layerSurface {
	if surf = rootSurface(surf); surf == nil {
		return nil
	}
	ls := C.wlr_layer_surface_v1_try_from_wlr_surface(surf)
	if ls == nil {
		return nil
	}
	o := s.outputs[ls.output]
	if o == nil {
		return nil
	}
	for _, l := range o.layers {
		if l.ls == ls {
			return l
		}
	}
	return nil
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
