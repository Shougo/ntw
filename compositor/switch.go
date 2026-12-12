package compositor

// #include "wlr.h"
import "C"

import (
	"fmt"
	"log"
	"strings"
	"unsafe"
)

// Switch bindings, like sway's bindswitch: run a command when a laptop's
// lid closes or opens, or it folds into tablet mode.
//
//	bindswitch lid:on  output eDP-1 disable   # lid closed
//	bindswitch lid:off output eDP-1 enable    # lid opened
//
// They are cleared by "reload", like key bindings.

// switchNames are the switch names of "bindswitch", by wlroots type.
var switchNames = map[string]C.enum_wlr_switch_type{
	"lid":    C.WLR_SWITCH_TYPE_LID,
	"tablet": C.WLR_SWITCH_TYPE_TABLET_MODE,
}

// parseSwitch checks a switch spec: NAME:on or NAME:off, NAME one of
// switchNames.
func parseSwitch(spec string) error {
	name, state, ok := strings.Cut(spec, ":")
	if _, known := switchNames[name]; !ok || !known || (state != "on" && state != "off") {
		return fmt.Errorf("want lid:on, lid:off, tablet:on or tablet:off, not %q", spec)
	}
	return nil
}

func cmdBindSwitch(s *Server, args []string) (string, error) {
	if len(args) < 2 {
		return "", fmt.Errorf("want a switch and a command")
	}
	if err := parseSwitch(args[0]); err != nil {
		return "", err
	}
	if _, ok := commands[args[1]]; !ok {
		return "", fmt.Errorf("unknown command %q", args[1])
	}
	if s.switchBindings == nil {
		s.switchBindings = map[string][]string{}
	}
	s.switchBindings[args[0]] = args[1:]
	// A switch already in the bound state runs the command now: no toggle
	// will come for it. Without this, a session started with the lid
	// closed kept the laptop screen, and the tabs went there, out of
	// sight. On a reload the command runs again; "output" commands that
	// change nothing do nothing.
	name, state, _ := strings.Cut(args[0], ":")
	if s.switchState(name) == state {
		if _, err := s.runCommand(args[1:]); err != nil {
			log.Printf("ntw: %s: %v", args[0], err)
		}
	}
	return "", nil
}

// switchDevice is a lid or tablet-mode switch.
type switchDevice struct {
	sigs listeners
}

func (s *Server) addSwitch(dev *C.struct_wlr_input_device) {
	sw := C.wlr_switch_from_input_device(dev)
	d := &switchDevice{}
	d.sigs.on(&sw.events.toggle, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_switch_toggle_event)(data)
		s.activity()
		for name, typ := range switchNames {
			if typ != ev.switch_type {
				continue
			}
			state := "off"
			if ev.switch_state == C.WLR_SWITCH_STATE_ON {
				state = "on"
			}
			if s.switchStates == nil {
				s.switchStates = map[string]string{}
			}
			s.switchStates[name] = state
			key := name + ":" + state
			args, ok := s.switchBindings[key]
			debugf("switch %s (bound: %v)", key, ok)
			if ok {
				if _, err := s.runCommand(args); err != nil {
					log.Printf("ntw: %s: %v", key, err)
				}
			}
		}
	})
	d.sigs.on(&dev.events.destroy, func(unsafe.Pointer) {
		d.sigs.removeAll()
	})
}
