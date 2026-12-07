package compositor

// #include "wlr.h"
import "C"

import (
	"log"
	"unsafe"
)

// Key repeat, from the sway config (repeat_rate 50, repeat_delay 180).
const (
	repeatRate  = 50
	repeatDelay = 180
)

type keyboard struct {
	s                       *Server
	kb                      *C.struct_wlr_keyboard
	modifiers, key, destroy *listener
}

func (s *Server) handleNewInput(dev *C.struct_wlr_input_device) {
	debugf("new input: type=%d name=%q", dev._type, C.GoString(dev.name))
	switch dev._type {
	case C.WLR_INPUT_DEVICE_KEYBOARD:
		s.addKeyboard(dev)
	case C.WLR_INPUT_DEVICE_POINTER:
		s.cursor.attach(dev)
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
	if dev._type == C.WLR_INPUT_DEVICE_KEYBOARD && s.focused != nil {
		s.enterKeyboard(s.focused)
	}
}

func (s *Server) addKeyboard(dev *C.struct_wlr_input_device) {
	kb := C.wlr_keyboard_from_input_device(dev)

	// NULL names: rules, layout and options come from the XKB_DEFAULT_*
	// environment variables, or the system defaults.
	ctx := C.xkb_context_new(C.XKB_CONTEXT_NO_FLAGS)
	keymap := C.xkb_keymap_new_from_names(ctx, nil, C.XKB_KEYMAP_COMPILE_NO_FLAGS)
	C.wlr_keyboard_set_keymap(kb, keymap)
	C.xkb_keymap_unref(keymap)
	C.xkb_context_unref(ctx)
	C.wlr_keyboard_set_repeat_info(kb, repeatRate, repeatDelay)

	k := &keyboard{s: s, kb: kb}
	k.modifiers = listen(&kb.events.modifiers, func(unsafe.Pointer) {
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
	if ev.state == C.WL_KEYBOARD_KEY_STATE_PRESSED &&
		(k.switchVT(ev.keycode) || k.runBinding(ev.keycode)) {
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

	// libinput keycodes are offset by 8 from xkb keycodes.
	var syms *C.xkb_keysym_t
	n := C.xkb_state_key_get_syms(k.kb.xkb_state, keycode+8, &syms)
	for _, sym := range unsafe.Slice(syms, int(n)) {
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
