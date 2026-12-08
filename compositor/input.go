package compositor

// #include "wlr.h"
import "C"

import (
	"log"
	"unsafe"
)

type keyboard struct {
	s                       *Server
	kb                      *C.struct_wlr_keyboard
	modifiers, key, destroy *listener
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
	}

	// Always advertise a pointer, as tinywl does: clients cope with a
	// pointer that never moves, and a mouse plugged in later then works
	// without a capability change.
	var caps C.uint32_t = C.WL_SEAT_CAPABILITY_POINTER
	if len(s.keyboards) > 0 {
		caps |= C.WL_SEAT_CAPABILITY_KEYBOARD
	}
	debugf("seat capabilities: %#x", caps)
	C.wlr_seat_set_capabilities(s.seat, caps)

	// A keyboard can appear after a window got the focus (the nested
	// backend creates its keyboard late). Enter the focused surface again
	// so the client learns the keyboard focus with the new keyboard.
	if dev._type == C.WLR_INPUT_DEVICE_KEYBOARD {
		s.refocusKeyboard()
	}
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

	k.modifiers = listen(&kb.events.modifiers, func(unsafe.Pointer) {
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
	k.key = listen(&kb.events.key, func(data unsafe.Pointer) {
		k.handleKey((*C.struct_wlr_keyboard_key_event)(data))
	})
	k.destroy = listen(&dev.events.destroy, func(unsafe.Pointer) {
		k.modifiers.remove()
		k.key.remove()
		k.destroy.remove()
		delete(s.keyboards, k.kb)
	})
	s.keyboards[kb] = k

	C.wlr_seat_set_keyboard(s.seat, kb)
}

func (k *keyboard) handleKey(ev *C.struct_wlr_keyboard_key_event) {
	s := k.s
	// While locked only the VT switch runs; every other key goes to the
	// locker.
	if ev.state == C.WL_KEYBOARD_KEY_STATE_PRESSED &&
		(k.switchVT(ev.keycode) || (!s.locked && k.runBinding(ev.keycode))) {
		return
	}
	// Bindings come first; other keys go to the input method while it
	// grabs the keyboard, as in sway.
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
	for _, sym := range syms {
		sym = C.xkb_keysym_to_lower(sym)
		if b := k.s.findBinding(held, sym); b != nil {
			debugf("binding: %s -> %q", b.keys, b.args)
			if _, err := k.s.runCommand(b.args); err != nil {
				log.Printf("ntw: %s: %v", b.keys, err)
			}
			return true
		}
	}
	return false
}
