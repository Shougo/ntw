package compositor

// #include "wlr.h"
import "C"

import (
	"log"
	"os"
	"os/exec"
	"unsafe"
)

const (
	// mod is the modifier of every key binding (Mod4, the Super key), like
	// "set $mod Mod4" in the sway config.
	mod = C.WLR_MODIFIER_LOGO

	// Key repeat, from the sway config (repeat_rate 50, repeat_delay 180).
	repeatRate  = 50
	repeatDelay = 180

	// terminal is started by mod+Return. --gtk-single-instance=false makes
	// it open its window in ntw even when another ghostty is already
	// running (in the parent session, when ntw is nested).
	terminal = "ghostty --gtk-single-instance=false"
)

// bindingMods are the modifiers that take part in matching a binding.
const bindingMods = C.WLR_MODIFIER_SHIFT | C.WLR_MODIFIER_CTRL |
	C.WLR_MODIFIER_ALT | C.WLR_MODIFIER_LOGO

type binding struct {
	mods   uint32
	sym    C.xkb_keysym_t // lower case
	action func(s *Server)
}

// bindings are fixed for now; they will come from the config file later.
var bindings = []binding{
	{mod, C.XKB_KEY_Return, func(s *Server) { spawn(terminal) }},
	{mod, C.XKB_KEY_j, (*Server).nextView},
	{mod, C.XKB_KEY_k, (*Server).prevView},
	{mod, C.XKB_KEY_q, (*Server).closeView},
	{mod | C.WLR_MODIFIER_SHIFT, C.XKB_KEY_e, (*Server).Terminate},
}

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
	}

	var caps C.uint32_t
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
	if ev.state == C.WL_KEYBOARD_KEY_STATE_PRESSED && k.runBinding(ev.keycode) {
		return
	}
	debugf("key: code=%d state=%d focused surface=%v",
		ev.keycode, ev.state, s.seat.keyboard_state.focused_surface != nil)
	C.wlr_seat_set_keyboard(s.seat, k.kb)
	C.wlr_seat_keyboard_notify_key(s.seat, ev.time_msec, ev.keycode, C.uint32_t(ev.state))
}

// runBinding runs the binding for the key, if any, and reports whether it
// did.
func (k *keyboard) runBinding(keycode C.uint32_t) bool {
	// Ignore lock modifiers such as NumLock (Mod2) and CapsLock.
	mods := uint32(C.wlr_keyboard_get_modifiers(k.kb)) & bindingMods
	if mods&mod == 0 {
		return false
	}

	// libinput keycodes are offset by 8 from xkb keycodes.
	var syms *C.xkb_keysym_t
	n := C.xkb_state_key_get_syms(k.kb.xkb_state, keycode+8, &syms)
	for _, sym := range unsafe.Slice(syms, int(n)) {
		sym = C.xkb_keysym_to_lower(sym)
		for _, b := range bindings {
			if b.mods == mods && b.sym == sym {
				debugf("binding: mods=%#x sym=%#x", mods, uint32(sym))
				b.action(k.s)
				return true
			}
		}
	}
	return false
}

// spawn runs cmd with sh -c and does not wait for it.
func spawn(cmd string) {
	c := exec.Command("/bin/sh", "-c", cmd)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		log.Printf("ntw: %s: %v", cmd, err)
		return
	}
	go c.Wait() // reap the child
}
