package compositor

// #include "wlr.h"
import "C"

import "unsafe"

type keyboard struct {
	s    *Server
	kb   *C.struct_wlr_keyboard
	sigs listeners
	// virtual: made by a client through virtual-keyboard (wtype, an IME,
	// a remote desktop). It brings its own keymap, which ntw keeps.
	// virtualClient is that client.
	virtual       bool
	virtualClient *C.struct_wl_client
}

func (s *Server) handleNewInput(dev *C.struct_wlr_input_device) {
	debugf("new input: type=%d name=%q", dev._type, C.GoString(dev.name))
	switch dev._type {
	case C.WLR_INPUT_DEVICE_KEYBOARD:
		s.addKeyboard(dev)
	case C.WLR_INPUT_DEVICE_POINTER:
		s.cursor.attach(dev)
		s.addPointer(dev)
	case C.WLR_INPUT_DEVICE_SWITCH:
		s.addSwitch(dev)
	}

	if dev._type == C.WLR_INPUT_DEVICE_KEYBOARD {
		s.keyboardsChanged()
	} else {
		s.updateCapabilities()
	}
}

// updateCapabilities tells clients which devices the seat has. A pointer
// is always advertised, as tinywl does: clients cope with a pointer that
// never moves, and a mouse plugged in later then works without a
// capability change. A keyboard is advertised only while there is one
// with a keymap: a client told it has a keyboard but sent no keymap may
// crash (fuzzel did).
func (s *Server) updateCapabilities() {
	var caps C.uint32_t = C.WL_SEAT_CAPABILITY_POINTER
	if s.usableKeyboard(nil) != nil {
		caps |= C.WL_SEAT_CAPABILITY_KEYBOARD
	}
	debugf("seat capabilities: %#x", caps)
	C.wlr_seat_set_capabilities(s.seat, caps)
}

// usableKeyboard returns a keyboard with a keymap, preferring a real one
// to a virtual one, and never one made by the client skip (an input
// method's own virtual keyboard). nil when there is none.
func (s *Server) usableKeyboard(skip *C.struct_wl_client) *C.struct_wlr_keyboard {
	var virtual *C.struct_wlr_keyboard
	for kb, k := range s.keyboards {
		if kb.keymap == nil || (skip != nil && k.virtualClient == skip) {
			continue
		}
		if !k.virtual {
			return kb
		}
		virtual = kb
	}
	return virtual
}

// keyboardsChanged follows a keyboard being added or removed: the seat
// needs a keyboard with a keymap, so that clients entered get one, and
// the capabilities must say whether there is any.
func (s *Server) keyboardsChanged() {
	if cur := C.wlr_seat_get_keyboard(s.seat); cur == nil || cur.keymap == nil {
		if kb := s.usableKeyboard(nil); kb != nil {
			C.wlr_seat_set_keyboard(s.seat, kb)
		}
	}
	s.updateCapabilities()
	// A keyboard can appear after a window got the focus (the nested
	// backend creates its keyboard late). Enter the focused surface again
	// so the client learns the keyboard focus with the keymap.
	s.refocusKeyboard()
}

func (s *Server) addKeyboard(dev *C.struct_wlr_input_device) {
	kb := C.wlr_keyboard_from_input_device(dev)
	k := &keyboard{s: s, kb: kb}
	if vk := C.wlr_input_device_get_virtual_keyboard(dev); vk != nil {
		k.virtual = true
		k.virtualClient = C.wl_resource_get_client(vk.resource)
	} else {
		s.applyKeyboard(kb)
	}

	k.sigs.on(&kb.events.modifiers, func(unsafe.Pointer) {
		s.modHeld(uint32(C.wlr_keyboard_get_modifiers(k.kb))&s.mod != 0)
		// While the input method grabs the keyboard, it gets the
		// modifiers instead of the application.
		if g := s.ime.grabFor(k); g != nil {
			C.wlr_input_method_keyboard_grab_v2_set_keyboard(g, k.kb)
			C.wlr_input_method_keyboard_grab_v2_send_modifiers(g, &k.kb.modifiers)
			return
		}
		C.wlr_seat_set_keyboard(s.seat, k.kb)
		C.wlr_seat_keyboard_notify_modifiers(s.seat, &k.kb.modifiers)
	})
	k.sigs.on(&kb.events.key, func(data unsafe.Pointer) {
		k.handleKey((*C.struct_wlr_keyboard_key_event)(data))
	})
	k.sigs.on(&dev.events.destroy, func(unsafe.Pointer) {
		k.sigs.removeAll()
		delete(s.keyboards, k.kb)
		// wlroots drops a destroyed keyboard from the seat; pick another.
		if C.wlr_seat_get_keyboard(s.seat) == k.kb {
			C.wlr_seat_set_keyboard(s.seat, nil)
		}
		s.keyboardsChanged()
	})
	// A virtual keyboard gets its keymap from its client after it is
	// created; only then can it serve the seat.
	k.sigs.on(&kb.events.keymap, func(unsafe.Pointer) { s.keyboardsChanged() })
	s.keyboards[kb] = k

	// The newest keyboard serves the seat, as long as it has a keymap: a
	// virtual keyboard has none yet when it is created.
	if kb.keymap != nil {
		C.wlr_seat_set_keyboard(s.seat, kb)
	}
}

func (k *keyboard) handleKey(ev *C.struct_wlr_keyboard_key_event) {
	s := k.s
	s.activity()
	// While locked only the VT switch runs; every other key goes to the
	// locker.
	if ev.state == C.WL_KEYBOARD_KEY_STATE_PRESSED &&
		(k.switchVT(ev.keycode) || (!s.locked && k.runBinding(ev.keycode))) {
		return
	}
	if s.locked {
		// A program may have opened a menu, which takes the keys, since
		// the screen was locked.
		s.refocusKeyboard()
	}
	// Bindings come first; other keys go to the input method while it
	// grabs the keyboard, as in sway.
	if s.lat != nil && ev.state == C.WL_KEYBOARD_KEY_STATE_PRESSED {
		path := "direct"
		if s.ime.grabFor(k) != nil {
			path = "ime"
		}
		s.lat.key(unsafe.Pointer(s.seat.keyboard_state.focused_surface), path)
	}
	if g := s.ime.grabFor(k); g != nil {
		C.wlr_input_method_keyboard_grab_v2_set_keyboard(g, k.kb)
		C.wlr_input_method_keyboard_grab_v2_send_key(g, ev.time_msec, ev.keycode, C.uint32_t(ev.state))
		return
	}
	debugf("key: code=%d state=%d focused surface=%v",
		ev.keycode, ev.state, s.seat.keyboard_state.focused_surface != nil)
	C.wlr_seat_set_keyboard(s.seat, k.kb)
	C.wlr_seat_keyboard_notify_key(s.seat, ev.time_msec, ev.keycode, C.uint32_t(ev.state))
}

// switchVT handles Ctrl+Alt+F1..F12, which xkb turns into the keysyms
// XF86Switch_VT_1..12, and reports whether the key was one of them.
//
// The kernel does not switch VTs by itself while a compositor runs: the
// compositor owns the keyboard and the display through its session, so it
// must ask the session to switch. This is built in, not a binding, so a
// broken or missing init file never locks the user in.
func (k *keyboard) switchVT(keycode C.uint32_t) bool {
	var syms *C.xkb_keysym_t
	n := C.xkb_state_key_get_syms(k.kb.xkb_state, keycode+8, &syms)
	for _, sym := range unsafe.Slice(syms, int(n)) {
		if sym < C.XKB_KEY_XF86Switch_VT_1 || sym > C.XKB_KEY_XF86Switch_VT_12 {
			continue
		}
		vt := C.uint(sym - C.XKB_KEY_XF86Switch_VT_1 + 1)
		// Nested sessions have no VTs; the parent handles the keys.
		if k.s.session != nil {
			debugf("switch to VT %d", vt)
			C.wlr_session_change_vt(k.s.session, vt)
		}
		return true
	}
	return false
}

// runBinding runs the binding for the key, if any, and reports whether it
// did.
func (k *keyboard) runBinding(keycode C.uint32_t) bool {
	// Ignore lock modifiers such as NumLock (Mod2) and CapsLock.
	held := uint32(C.wlr_keyboard_get_modifiers(k.kb)) & bindingMods

	// Try the keysyms the key produces now, then those of its first
	// level. The second step lets "mod+Shift+1" match although Shift
	// turns the 1 key into "exclam" on a US layout; sway matches the same
	// way. libinput keycodes are offset by 8 from xkb keycodes.
	code := keycode + 8
	var syms *C.xkb_keysym_t
	n := C.xkb_state_key_get_syms(k.kb.xkb_state, code, &syms)
	if k.runBindingFor(held, unsafe.Slice(syms, int(n))) {
		return true
	}
	layout := C.xkb_state_key_get_layout(k.kb.xkb_state, code)
	n = C.xkb_keymap_key_get_syms_by_level(k.kb.keymap, code, layout, 0, &syms)
	return k.runBindingFor(held, unsafe.Slice(syms, int(n)))
}

func (k *keyboard) runBindingFor(held uint32, syms []C.xkb_keysym_t) bool {
	inhibited := k.s.shortcuts.inhibited()
	for _, sym := range syms {
		sym = C.xkb_keysym_to_lower(sym)
		if b := k.s.findBinding(held, sym, inhibited); b != nil {
			debugf("binding: %s -> %q", b.keys, b.args)
			k.s.runBound(b.keys, b.args)
			return true
		}
	}
	return false
}
