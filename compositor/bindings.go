package compositor

// #include "wlr.h"
import "C"

import (
	"fmt"
	"slices"
	"strings"
	"unsafe"
)

// bindingMods are the modifiers that take part in matching a binding.
const bindingMods = C.WLR_MODIFIER_SHIFT | C.WLR_MODIFIER_CTRL |
	C.WLR_MODIFIER_ALT | C.WLR_MODIFIER_LOGO

// modNames are the names "set mod" accepts.
var modNames = map[string]uint32{
	"super": C.WLR_MODIFIER_LOGO,
	"alt":   C.WLR_MODIFIER_ALT,
}

// keyModNames are the modifier names allowed in a key spec. "mod" is not
// here: it stands for the current mod and is resolved when a key is
// pressed, so "set mod" also changes bindings made before it.
var keyModNames = map[string]uint32{
	"super":   C.WLR_MODIFIER_LOGO,
	"logo":    C.WLR_MODIFIER_LOGO,
	"mod4":    C.WLR_MODIFIER_LOGO,
	"alt":     C.WLR_MODIFIER_ALT,
	"mod1":    C.WLR_MODIFIER_ALT,
	"ctrl":    C.WLR_MODIFIER_CTRL,
	"control": C.WLR_MODIFIER_CTRL,
	"shift":   C.WLR_MODIFIER_SHIFT,
}

// binding runs args (an ntwctl command) when its keys are pressed.
type binding struct {
	keys   string // as written, for messages
	mods   uint32 // modifiers other than "mod"
	useMod bool   // the spec contains "mod"
	sym    C.xkb_keysym_t
	args   []string
	// inhibited: runs even while a window inhibits shortcuts
	// ("bind --inhibited").
	inhibited bool
}

// effectiveMods is the set of modifiers that must be held.
func (s *Server) effectiveMods(b *binding) uint32 {
	if b.useMod {
		return b.mods | s.mod
	}
	return b.mods
}

// sameKeys says whether b is pressed with the given keys (from parseKeys).
func (b *binding) sameKeys(mods uint32, useMod bool, sym C.xkb_keysym_t) bool {
	return b.mods == mods && b.useMod == useMod && b.sym == sym
}

// parseKeys parses a key spec such as "mod+Shift+Return" or
// "XF86AudioMute". Modifier names are case-insensitive; the key is an
// xkb keysym name, also case-insensitive.
func parseKeys(spec string) (mods uint32, useMod bool, sym C.xkb_keysym_t, err error) {
	parts := strings.Split(spec, "+")
	for _, p := range parts[:len(parts)-1] {
		name := strings.ToLower(p)
		if name == "mod" {
			useMod = true
			continue
		}
		m, ok := keyModNames[name]
		if !ok {
			return 0, false, 0, fmt.Errorf("unknown modifier %q in %q", p, spec)
		}
		mods |= m
	}
	key := parts[len(parts)-1]
	if key == "" {
		return 0, false, 0, fmt.Errorf("no key in %q", spec)
	}
	ckey := C.CString(key)
	defer C.free(unsafe.Pointer(ckey))
	sym = C.xkb_keysym_from_name(ckey, C.XKB_KEYSYM_CASE_INSENSITIVE)
	if sym == C.XKB_KEY_NoSymbol {
		return 0, false, 0, fmt.Errorf("unknown key %q in %q", key, spec)
	}
	return mods, useMod, C.xkb_keysym_to_lower(sym), nil
}

// bind adds a binding, replacing one with the same keys.
func (s *Server) bind(spec string, args []string) error {
	return s.bindWith(spec, args, false)
}

func (s *Server) bindWith(spec string, args []string, inhibited bool) error {
	mods, useMod, sym, err := parseKeys(spec)
	if err != nil {
		return err
	}
	if _, ok := commands[args[0]]; !ok {
		return fmt.Errorf("unknown command %q", args[0])
	}
	b := binding{keys: spec, mods: mods, useMod: useMod, sym: sym, args: args, inhibited: inhibited}
	for i := range s.bindings {
		if s.bindings[i].sameKeys(mods, useMod, sym) {
			s.bindings[i] = b
			return nil
		}
	}
	s.bindings = append(s.bindings, b)
	return nil
}

// unbind removes the binding for spec.
func (s *Server) unbind(spec string) error {
	mods, useMod, sym, err := parseKeys(spec)
	if err != nil {
		return err
	}
	for i := range s.bindings {
		if s.bindings[i].sameKeys(mods, useMod, sym) {
			s.bindings = slices.Delete(s.bindings, i, i+1)
			return nil
		}
	}
	return fmt.Errorf("no binding for %q", spec)
}

// findBinding returns the binding for the held modifiers and a lower-case
// keysym, or nil. While shortcuts are inhibited only bindings made with
// --inhibited count.
func (s *Server) findBinding(held uint32, sym C.xkb_keysym_t, inhibited bool) *binding {
	for i := range s.bindings {
		b := &s.bindings[i]
		if b.sym == sym && s.effectiveMods(b) == held && (!inhibited || b.inhibited) {
			return b
		}
	}
	return nil
}

// cmdBindings lists the bindings, one per line: keys, a tab, the command.
func cmdBindings(s *Server, _ []string) (string, error) {
	var lines []string
	for _, b := range s.bindings {
		keys := b.keys
		if b.inhibited {
			keys = "--inhibited " + keys
		}
		lines = append(lines, keys+"\t"+strings.Join(b.args, " "))
	}
	return strings.Join(lines, "\n"), nil
}

func cmdBind(s *Server, args []string) (string, error) {
	inhibited := len(args) > 0 && args[0] == "--inhibited"
	if inhibited {
		args = args[1:]
	}
	if len(args) < 2 {
		return "", fmt.Errorf("want keys and a command")
	}
	return "", s.bindWith(args[0], args[1:], inhibited)
}

func cmdUnbind(s *Server, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("want keys")
	}
	return "", s.unbind(args[0])
}

func cmdSet(s *Server, args []string) (string, error) {
	if len(args) != 2 || args[0] != "mod" {
		return "", fmt.Errorf("unknown setting")
	}
	m, ok := modNames[args[1]]
	if !ok {
		return "", fmt.Errorf("unknown modifier %q", args[1])
	}
	if s.modLocked {
		debugf("set mod %s ignored: -mod was given", args[1])
		return "", nil
	}
	s.mod = m
	return "", nil
}

// SetMod sets the binding modifier from the -mod flag. It wins over
// "set mod" in the init file, so a nested test session can use another
// modifier than the real session without editing the init file.
func (s *Server) SetMod(name string) error {
	m, ok := modNames[name]
	if !ok {
		return fmt.Errorf("unknown modifier %q (want super or alt)", name)
	}
	s.mod = m
	s.modLocked = true
	return nil
}
