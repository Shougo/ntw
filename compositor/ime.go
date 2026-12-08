package compositor

// #include "wlr.h"
import "C"

import (
	"slices"
	"unsafe"
)

// Japanese input goes through two protocols, and ntw relays between them,
// as sway does (sway/input/text_input.c):
//
//   - text-input-v3: spoken by applications (GTK, Qt, ghostty, browsers).
//     It says where the text field is and receives the composed text.
//   - input-method-v2: spoken by the input method (fcitx5). It receives
//     the keys, shows the candidate window, and sends the preedit
//     (text being composed) and the committed text.
//
// Keys reach the input method through a keyboard grab: while fcitx5 holds
// one, ntw sends it every key that is not a binding, and fcitx5 sends the
// keys it does not use back through a virtual keyboard.
type imeRelay struct {
	s          *Server
	im         *C.struct_wlr_input_method_v2
	textInputs []*textInput
	popups     []*imePopup

	newTextInput, newInputMethod, focusChange *listener
	imCommit, imPopup, imGrab, imDestroy      *listener
	grabDestroy                               *listener
}

// textInput is one application's text-input-v3 object.
type textInput struct {
	r  *imeRelay
	ti *C.struct_wlr_text_input_v3
	// pending is the surface ti should enter once an input method
	// appears: without one, applications are not told they have a text
	// input focus, as in sway.
	pending *C.struct_wlr_surface

	enable, commit, disable, destroy *listener
}

// imePopup is the input method's candidate window.
type imePopup struct {
	r     *imeRelay
	p     *C.struct_wlr_input_popup_surface_v2
	tree  *C.struct_wlr_scene_tree
	shown bool

	mapL, unmapL, commit, destroy *listener
}

func (s *Server) initIME() {
	r := &imeRelay{s: s}
	s.ime = r
	tim := C.wlr_text_input_manager_v3_create(s.display)
	r.newTextInput = listen(&tim.events.new_text_input, func(data unsafe.Pointer) {
		r.addTextInput((*C.struct_wlr_text_input_v3)(data))
	})
	imm := C.wlr_input_method_manager_v2_create(s.display)
	r.newInputMethod = listen(&imm.events.new_input_method, func(data unsafe.Pointer) {
		r.setInputMethod((*C.struct_wlr_input_method_v2)(data))
	})
	// Follow the keyboard focus, whoever moves it (a tab switch, a click,
	// a layer surface).
	r.focusChange = listen(&s.seat.keyboard_state.events.focus_change, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_keyboard_focus_change_event)(data)
		r.setFocus(ev.new_surface)
	})
}

func (r *imeRelay) destroy() {
	for _, l := range []*listener{r.newTextInput, r.newInputMethod, r.focusChange} {
		l.remove()
	}
	r.dropInputMethod()
}

func surfaceClient(surf *C.struct_wlr_surface) *C.struct_wl_client {
	return C.wl_resource_get_client(surf.resource)
}

func (r *imeRelay) addTextInput(ti *C.struct_wlr_text_input_v3) {
	t := &textInput{r: r, ti: ti}
	r.textInputs = append(r.textInputs, t)

	t.enable = listen(&ti.events.enable, func(unsafe.Pointer) {
		if r.im == nil {
			return
		}
		C.wlr_input_method_v2_send_activate(r.im)
		r.sendState(t)
	})
	t.commit = listen(&ti.events.commit, func(unsafe.Pointer) {
		if r.im == nil || !bool(t.ti.current_enabled) {
			return
		}
		r.sendState(t)
	})
	t.disable = listen(&ti.events.disable, func(unsafe.Pointer) {
		if r.im == nil {
			return
		}
		C.wlr_input_method_v2_send_deactivate(r.im)
		C.wlr_input_method_v2_send_done(r.im)
		r.placePopups()
	})
	t.destroy = listen(&ti.events.destroy, func(unsafe.Pointer) {
		if bool(t.ti.current_enabled) && r.im != nil {
			C.wlr_input_method_v2_send_deactivate(r.im)
			C.wlr_input_method_v2_send_done(r.im)
		}
		for _, l := range []*listener{t.enable, t.commit, t.disable, t.destroy} {
			l.remove()
		}
		r.textInputs = slices.DeleteFunc(r.textInputs, func(x *textInput) bool { return x == t })
		r.placePopups()
	})

	// The application may already have the keyboard focus.
	if surf := r.s.seat.keyboard_state.focused_surface; surf != nil &&
		surfaceClient(surf) == C.wl_resource_get_client(ti.resource) {
		t.focus(surf)
	}
}

// focus tells t that its application has the keyboard focus on surf, or
// remembers surf until an input method appears.
func (t *textInput) focus(surf *C.struct_wlr_surface) {
	if t.r.im != nil {
		C.wlr_text_input_v3_send_enter(t.ti, surf)
		t.pending = nil
	} else {
		t.pending = surf
	}
}

// setFocus moves the text input focus to surf's application.
func (r *imeRelay) setFocus(surf *C.struct_wlr_surface) {
	deactivate := false
	for _, t := range r.textInputs {
		t.pending = nil
		if t.ti.focused_surface != nil && t.ti.focused_surface != surf {
			if bool(t.ti.current_enabled) {
				deactivate = true
			}
			C.wlr_text_input_v3_send_leave(t.ti)
		}
	}
	// One deactivate however many text inputs lost the focus.
	if deactivate && r.im != nil {
		C.wlr_input_method_v2_send_deactivate(r.im)
		C.wlr_input_method_v2_send_done(r.im)
	}
	if surf == nil {
		r.placePopups()
		return
	}
	for _, t := range r.textInputs {
		if t.ti.focused_surface == nil &&
			surfaceClient(surf) == C.wl_resource_get_client(t.ti.resource) {
			t.focus(surf)
		}
	}
	r.placePopups()
}

// sendState tells the input method about t's text field.
func (r *imeRelay) sendState(t *textInput) {
	ti := t.ti
	if ti.active_features&C.WLR_TEXT_INPUT_V3_FEATURE_SURROUNDING_TEXT != 0 {
		text := ti.current.surrounding.text
		if text == nil {
			empty := [1]C.char{}
			text = &empty[0]
		}
		C.wlr_input_method_v2_send_surrounding_text(r.im, text,
			ti.current.surrounding.cursor, ti.current.surrounding.anchor)
	}
	C.wlr_input_method_v2_send_text_change_cause(r.im, ti.current.text_change_cause)
	if ti.active_features&C.WLR_TEXT_INPUT_V3_FEATURE_CONTENT_TYPE != 0 {
		C.wlr_input_method_v2_send_content_type(r.im,
			ti.current.content_type.hint, ti.current.content_type.purpose)
	}
	C.wlr_input_method_v2_send_done(r.im)
	// The cursor rectangle may have moved: the candidate window follows.
	r.placePopups()
}

// active returns the text input that is enabled on the focused surface.
func (r *imeRelay) active() *textInput {
	for _, t := range r.textInputs {
		if bool(t.ti.current_enabled) && t.ti.focused_surface != nil {
			return t
		}
	}
	return nil
}

func (r *imeRelay) setInputMethod(im *C.struct_wlr_input_method_v2) {
	if r.im != nil {
		// One input method per seat, as in sway.
		C.wlr_input_method_v2_send_unavailable(im)
		return
	}
	r.im = im
	debugf("input method connected")
	r.imCommit = listen(&im.events.commit, func(unsafe.Pointer) { r.handleIMCommit() })
	r.imPopup = listen(&im.events.new_popup_surface, func(data unsafe.Pointer) {
		r.addPopup((*C.struct_wlr_input_popup_surface_v2)(data))
	})
	r.imGrab = listen(&im.events.grab_keyboard, func(data unsafe.Pointer) {
		r.handleGrab((*C.struct_wlr_input_method_keyboard_grab_v2)(data))
	})
	r.imDestroy = listen(&im.events.destroy, func(unsafe.Pointer) {
		debugf("input method gone")
		r.dropInputMethod()
	})

	// Applications that waited for an input method get their focus now.
	for _, t := range r.textInputs {
		if t.pending != nil {
			t.focus(t.pending)
		}
	}
}

// dropInputMethod forgets the input method. Applications lose their text
// input focus until another one appears.
func (r *imeRelay) dropInputMethod() {
	if r.im == nil {
		return
	}
	for _, l := range []*listener{r.imCommit, r.imPopup, r.imGrab, r.imDestroy, r.grabDestroy} {
		l.remove()
	}
	r.im = nil
	for _, t := range r.textInputs {
		if surf := t.ti.focused_surface; surf != nil {
			C.wlr_text_input_v3_send_leave(t.ti)
			t.pending = surf
		}
	}
}

// handleIMCommit passes the input method's preedit and committed text to
// the application.
func (r *imeRelay) handleIMCommit() {
	t := r.active()
	if t == nil {
		return
	}
	cur := &r.im.current
	if cur.preedit.text != nil {
		C.wlr_text_input_v3_send_preedit_string(t.ti, cur.preedit.text,
			cur.preedit.cursor_begin, cur.preedit.cursor_end)
	}
	if cur.commit_text != nil {
		C.wlr_text_input_v3_send_commit_string(t.ti, cur.commit_text)
	}
	if cur.delete.before_length != 0 || cur.delete.after_length != 0 {
		C.wlr_text_input_v3_send_delete_surrounding_text(t.ti,
			cur.delete.before_length, cur.delete.after_length)
	}
	C.wlr_text_input_v3_send_done(t.ti)
}

func (r *imeRelay) handleGrab(g *C.struct_wlr_input_method_keyboard_grab_v2) {
	debugf("input method grabbed the keyboard")
	// The grab needs a keyboard with a keymap. Not the seat's keyboard as
	// such: fcitx5 makes its own virtual keyboard, without a keymap, just
	// before it grabs, and that one must never feed its own grab.
	if kb := r.s.usableKeyboard(C.wl_resource_get_client(g.resource)); kb != nil {
		C.wlr_input_method_keyboard_grab_v2_set_keyboard(g, kb)
	}
	r.grabDestroy.remove()
	r.grabDestroy = listen(&g.events.destroy, func(unsafe.Pointer) {
		r.grabDestroy.remove()
		// The application missed the modifier changes the input method
		// saw; send it the current ones.
		if kb := C.wlr_seat_get_keyboard(r.s.seat); kb != nil {
			C.wlr_seat_keyboard_notify_modifiers(r.s.seat, &kb.modifiers)
		}
	})
}

// grabFor returns the keyboard grab that should receive k's keys, or nil.
// The input method's own virtual keyboard is never sent back to it: those
// are the keys it chose not to use.
func (r *imeRelay) grabFor(k *keyboard) *C.struct_wlr_input_method_keyboard_grab_v2 {
	if r == nil || r.im == nil || r.im.keyboard_grab == nil || r.s.locked {
		return nil
	}
	g := r.im.keyboard_grab
	if k.virtualClient != nil && k.virtualClient == C.wl_resource_get_client(g.resource) {
		return nil
	}
	return g
}

func (r *imeRelay) addPopup(p *C.struct_wlr_input_popup_surface_v2) {
	ip := &imePopup{r: r, p: p}
	ip.tree = C.wlr_scene_subsurface_tree_create(r.s.imeTree, p.surface)
	C.wlr_scene_node_set_enabled(&ip.tree.node, false)
	r.popups = append(r.popups, ip)

	ip.mapL = listen(&p.surface.events._map, func(unsafe.Pointer) { r.placePopups() })
	ip.unmapL = listen(&p.surface.events.unmap, func(unsafe.Pointer) { r.placePopups() })
	ip.commit = listen(&p.surface.events.commit, func(unsafe.Pointer) { r.placePopups() })
	ip.destroy = listen(&p.events.destroy, func(unsafe.Pointer) {
		for _, l := range []*listener{ip.mapL, ip.unmapL, ip.commit, ip.destroy} {
			l.remove()
		}
		// The scene tree goes away with the surface.
		r.popups = slices.DeleteFunc(r.popups, func(x *imePopup) bool { return x == ip })
	})
}

// placePopups puts the candidate window below the text cursor of the
// active text input, or hides it when no text input is active.
func (r *imeRelay) placePopups() {
	if len(r.popups) == 0 {
		return
	}
	t := r.active()
	var cursor box
	var area box
	ok := t != nil
	if ok {
		var sx, sy int
		sx, sy, ok = surfaceOrigin(t.ti.focused_surface)
		rect := t.ti.current.cursor_rectangle
		cursor = box{sx + int(rect.x), sy + int(rect.y), int(rect.width), int(rect.height)}
		if r.s.primary != nil {
			x, y, w, h := r.s.primary.box()
			area = box{x, y, w, h}
		}
	}
	for _, ip := range r.popups {
		show := ok && bool(ip.p.surface.mapped)
		if show {
			w, h := int(ip.p.surface.current.width), int(ip.p.surface.current.height)
			x, y := popupPosition(cursor, w, h, area)
			C.wlr_scene_node_set_position(&ip.tree.node, C.int(x), C.int(y))
			// Tell the input method where the text cursor is, relative
			// to the candidate window.
			rel := C.struct_wlr_box{x: C.int(cursor.x - x), y: C.int(cursor.y - y),
				width: C.int(cursor.w), height: C.int(cursor.h)}
			C.wlr_input_popup_surface_v2_send_text_input_rectangle(ip.p, &rel)
		}
		if show != ip.shown {
			ip.shown = show
			C.wlr_scene_node_set_enabled(&ip.tree.node, C.bool(show))
		}
	}
}

// surfaceOrigin returns the layout position of a window's or layer
// surface's top-left corner.
func surfaceOrigin(surf *C.struct_wlr_surface) (x, y int, ok bool) {
	var tree *C.struct_wlr_scene_tree
	var gx, gy int
	if xs := C.wlr_xdg_surface_try_from_wlr_surface(surf); xs != nil && xs.data != nil {
		tree = (*C.struct_wlr_scene_tree)(xs.data)
		// The scene draws the window geometry at the tree's origin; the
		// surface may start before it (client-side shadows).
		gx, gy = int(xs.geometry.x), int(xs.geometry.y)
	} else if t := layerTreeOf(surf); t != nil {
		tree = t
	} else {
		return 0, 0, false
	}
	var lx, ly C.int
	if !C.wlr_scene_node_coords(&tree.node, &lx, &ly) {
		return 0, 0, false
	}
	return int(lx) - gx, int(ly) - gy, true
}

// popupPosition places a w×h candidate window below the text cursor,
// or above it when there is no room below, kept inside area (the
// output). An empty area leaves the position unclamped.
func popupPosition(cursor box, w, h int, area box) (x, y int) {
	x, y = cursor.x, cursor.y+cursor.h
	if area.w == 0 || area.h == 0 {
		return x, y
	}
	if y+h > area.y+area.h && cursor.y-h >= area.y {
		y = cursor.y - h
	}
	x = min(x, area.x+area.w-w)
	x = max(x, area.x)
	y = min(y, area.y+area.h-h)
	y = max(y, area.y)
	return x, y
}
