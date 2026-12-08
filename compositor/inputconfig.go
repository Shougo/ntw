package compositor

// #include "wlr.h"
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// newKeymap compiles a keymap from names. It returns an error when xkb
// rejects the names (for example an unknown layout), so ntwctl can report
// it instead of the keyboard silently keeping its old keymap.
func newKeymap(n xkbNames) (*C.struct_xkb_keymap, error) {
	var cn C.struct_xkb_rule_names
	var frees []unsafe.Pointer
	str := func(s string) *C.char {
		if s == "" {
			return nil // nil: the default for this field
		}
		p := C.CString(s)
		frees = append(frees, unsafe.Pointer(p))
		return p
	}
	cn.rules = str(n.rules)
	cn.model = str(n.model)
	cn.layout = str(n.layout)
	cn.variant = str(n.variant)
	cn.options = str(n.options)
	defer func() {
		for _, p := range frees {
			C.free(p)
		}
	}()

	ctx := C.xkb_context_new(C.XKB_CONTEXT_NO_FLAGS)
	defer C.xkb_context_unref(ctx)
	keymap := C.xkb_keymap_new_from_names(ctx, &cn, C.XKB_KEYMAP_COMPILE_NO_FLAGS)
	if keymap == nil {
		return nil, errors.New("xkb could not compile a keymap from these names")
	}
	return keymap, nil
}

// freeKeymap releases a keymap from newKeymap. Tests use it, since cgo
// cannot be used in _test.go files.
func freeKeymap(k *C.struct_xkb_keymap) { C.xkb_keymap_unref(k) }

// applyKeyboard gives kb the current keymap and repeat settings.
func (s *Server) applyKeyboard(kb *C.struct_wlr_keyboard) {
	keymap, err := newKeymap(s.xkb)
	if err != nil {
		// The names were checked when they were set; fall back to the
		// defaults rather than leave the keyboard without a keymap.
		keymap, _ = newKeymap(xkbNames{})
	}
	if keymap != nil {
		C.wlr_keyboard_set_keymap(kb, keymap)
		C.xkb_keymap_unref(keymap)
	}
	C.wlr_keyboard_set_repeat_info(kb, C.int32_t(s.repeat.rate), C.int32_t(s.repeat.delay))
}

// setXKB changes the keymap of every keyboard, now and later.
func (s *Server) setXKB(n xkbNames) error {
	keymap, err := newKeymap(n)
	if err != nil {
		return err
	}
	C.xkb_keymap_unref(keymap)
	s.xkb = n
	for kb, k := range s.keyboards {
		if !k.virtual {
			s.applyKeyboard(kb)
		}
	}
	return nil
}

func (s *Server) setRepeat(r repeat) {
	s.repeat = r
	for kb, k := range s.keyboards {
		if !k.virtual {
			C.wlr_keyboard_set_repeat_info(kb, C.int32_t(r.rate), C.int32_t(r.delay))
		}
	}
}

// addPointer keeps track of a pointer device so touchpad settings can be
// applied to it now and when they change.
func (s *Server) addPointer(dev *C.struct_wlr_input_device) {
	s.pointers[dev] = struct{}{}
	var destroy *listener
	destroy = listen(&dev.events.destroy, func(unsafe.Pointer) {
		destroy.remove()
		delete(s.pointers, dev)
	})
	s.applyTouchpad(dev)
}

// applyTouchpad applies the touchpad settings to dev if it is a libinput
// touchpad. Nested and headless backends have no libinput devices; the
// parent compositor configures those.
func (s *Server) applyTouchpad(dev *C.struct_wlr_input_device) {
	if !C.wlr_input_device_is_libinput(dev) {
		return
	}
	d := C.wlr_libinput_get_device_handle(dev)
	// Touchpads are the pointers that support tapping, as sway decides.
	if C.libinput_device_config_tap_get_finger_count(d) == 0 {
		return
	}
	t := s.touchpad
	if t.accel != nil && C.libinput_device_config_accel_is_available(d) != 0 {
		C.libinput_device_config_accel_set_speed(d, C.double(*t.accel))
	}
	if t.tap != nil {
		state := C.enum_libinput_config_tap_state(C.LIBINPUT_CONFIG_TAP_DISABLED)
		if *t.tap {
			state = C.LIBINPUT_CONFIG_TAP_ENABLED
		}
		C.libinput_device_config_tap_set_enabled(d, state)
	}
	if t.dwt != nil && C.libinput_device_config_dwt_is_available(d) != 0 {
		state := C.enum_libinput_config_dwt_state(C.LIBINPUT_CONFIG_DWT_DISABLED)
		if *t.dwt {
			state = C.LIBINPUT_CONFIG_DWT_ENABLED
		}
		C.libinput_device_config_dwt_set_enabled(d, state)
	}
	if t.naturalScroll != nil && C.libinput_device_config_scroll_has_natural_scroll(d) != 0 {
		v := C.int(0)
		if *t.naturalScroll {
			v = 1
		}
		C.libinput_device_config_scroll_set_natural_scroll_enabled(d, v)
	}
}

func (s *Server) setTouchpad(kv map[string]string) error {
	if err := s.touchpad.set(kv); err != nil {
		return err
	}
	for dev := range s.pointers {
		s.applyTouchpad(dev)
	}
	return nil
}

func cmdTouchpad(s *Server, args []string) (string, error) {
	kv, err := keyValues(args, "accel", "tap", "dwt", "natural-scroll")
	if err != nil {
		return "", err
	}
	return "", s.setTouchpad(kv)
}

func cmdKeyboard(s *Server, args []string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("want xkb or repeat")
	}
	switch args[0] {
	case "xkb":
		kv, err := keyValues(args[1:], "rules", "model", "layout", "variant", "options")
		if err != nil {
			return "", err
		}
		n := s.xkb
		n.set(kv)
		return "", s.setXKB(n)
	case "repeat":
		r, err := parseRepeat(args[1:])
		if err != nil {
			return "", err
		}
		s.setRepeat(r)
		return "", nil
	}
	return "", fmt.Errorf("want xkb or repeat, not %q", args[0])
}
