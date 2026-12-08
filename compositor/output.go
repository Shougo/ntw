package compositor

// #include "wlr.h"
// #include <stdlib.h>
import "C"

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"unsafe"
)

func cmdOutput(s *Server, args []string) (string, error) {
	if len(args) == 0 {
		return s.listOutputs(), nil
	}
	c, err := parseOutputCommand(args)
	if err != nil {
		return "", err
	}
	if c.primary {
		s.preferredPrimary = c.target
		s.updatePrimary()
		return "", nil
	}
	if c.enable != nil {
		return "", s.enableOutputs(c)
	}
	if c.scale > 0 {
		if s.outputScales == nil {
			s.outputScales = map[string]float64{}
		}
		s.outputScales[c.target] = c.scale
	}
	found := false
	var errs []string
	for _, o := range s.outputs {
		name := C.GoString(o.wlr.name)
		if !c.matches(name) {
			continue
		}
		found = true
		if o.disabled && c.power != powerNone {
			continue // "output NAME enable" brings it back
		}
		on := c.powerState(bool(o.wlr.enabled))
		if err := s.applyOutput(o, on, c.scale); err != nil {
			errs = append(errs, err.Error())
		}
	}
	// A scale for an output not plugged in yet is kept for later.
	if !found && c.target != "*" && c.scale == 0 {
		return "", fmt.Errorf("no output named %q", c.target)
	}
	if len(errs) > 0 {
		return "", fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return "", nil
}

// listOutputs describes each output on a line: name, size in pixels,
// scale, power, and whether windows are shown on it.
func (s *Server) listOutputs() string {
	var lines []string
	for _, o := range s.outputs {
		power := "off"
		if o.wlr.enabled {
			power = "on"
		}
		line := fmt.Sprintf("%s %dx%d scale %g power %s", C.GoString(o.wlr.name),
			int(o.wlr.width), int(o.wlr.height), float64(o.wlr.scale), power)
		if o.disabled {
			line += " disabled"
		}
		if o == s.primary {
			line += " primary"
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// applyOutput turns o on or off and, when scale is not 0, sets its scale.
func (s *Server) applyOutput(o *output, on bool, scale float64) error {
	state := (*C.struct_wlr_output_state)(C.calloc(1, C.sizeof_struct_wlr_output_state))
	defer C.free(unsafe.Pointer(state))
	C.wlr_output_state_init(state)
	defer C.wlr_output_state_finish(state)
	changed := false
	if on != bool(o.wlr.enabled) {
		C.wlr_output_state_set_enabled(state, C.bool(on))
		changed = true
	}
	if scale > 0 && C.float(scale) != o.wlr.scale {
		C.wlr_output_state_set_scale(state, C.float(scale))
		changed = true
	}
	if !changed {
		return nil
	}
	if !C.wlr_output_commit_state(o.wlr, state) {
		return fmt.Errorf("output %s: the change was refused", C.GoString(o.wlr.name))
	}
	log.Printf("ntw: output %s: power %v scale %g", C.GoString(o.wlr.name), on, float64(o.wlr.scale))
	s.outputChanged(o)
	return nil
}

// outputChanged follows a change of an output's size, scale or power:
// everything placed by the output's size is placed again.
func (s *Server) outputChanged(o *output) {
	o.resizeBackground()
	s.arrangeLayers(o)
	s.relayoutLock(o)
	if s.cursor != nil {
		// Cursor images for this scale, so the cursor is sharp.
		C.wlr_xcursor_manager_load(s.cursor.xcmgr, o.wlr.scale)
		s.cursor.image = ""
		s.cursor.pointerMoved(nowMsec())
	}
	if o == s.primary {
		s.arrange()
	}
	if o.wlr.enabled {
		C.wlr_output_schedule_frame(o.wlr)
	}
}

// updatePrimary chooses the output the tabs and bars are shown on, after
// outputs come, go, or are enabled or disabled, or "output NAME primary".
func (s *Server) updatePrimary() {
	byName := map[string]*output{}
	var usable []string
	for _, o := range s.outputs {
		if !o.disabled {
			name := C.GoString(o.wlr.name)
			byName[name] = o
			usable = append(usable, name)
		}
	}
	cur := ""
	if s.primary != nil {
		cur = C.GoString(s.primary.wlr.name)
	}
	p := byName[pickPrimary(usable, s.preferredPrimary, cur)]
	if p == s.primary {
		return
	}
	if p != nil {
		log.Printf("ntw: windows now on output %s", C.GoString(p.wlr.name))
		// A window pinned there joins the tabs.
		s.unpin(p)
	}
	s.primary = p
	s.arrange()
}

// enableOutputs applies "output NAME|* enable|disable". A disabled
// output is turned off and taken out of the layout, so the pointer does
// not wander onto it. Disabling every usable output is refused: the
// screen would go dark with no way back but a VT switch.
func (s *Server) enableOutputs(c outputCommand) error {
	on := *c.enable
	var targets []*output
	usable := 0
	for _, o := range s.outputs {
		if c.matches(C.GoString(o.wlr.name)) {
			targets = append(targets, o)
		} else if !o.disabled {
			usable++
		}
	}
	if len(targets) == 0 {
		return fmt.Errorf("no output named %q", c.target)
	}
	if !on && usable == 0 {
		return fmt.Errorf("refusing to disable every output")
	}
	for _, o := range targets {
		if o.disabled == !on {
			continue
		}
		o.disabled = !on
		if on {
			if err := s.applyOutput(o, true, 0); err != nil {
				return err
			}
			o.lo = C.wlr_output_layout_add_auto(s.layout, o.wlr)
			C.wlr_scene_output_layout_add_output(s.sceneLayout, o.lo, o.scene)
			s.outputChanged(o)
		} else {
			s.unpin(o)
			C.wlr_output_layout_remove(s.layout, o.wlr)
			o.lo = nil
			if err := s.applyOutput(o, false, 0); err != nil {
				return err
			}
		}
	}
	s.updatePrimary()
	return nil
}

// Tools such as wlopm turn outputs off and on through
// wlr-output-power-management, as "output NAME power" does.
func (s *Server) initOutputPower() {
	mgr := C.wlr_output_power_manager_v1_create(s.display)
	s.setOutputPower = listen(&mgr.events.set_mode, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_output_power_v1_set_mode_event)(data)
		o := s.outputs[ev.output]
		if o == nil {
			return
		}
		on := ev.mode == C.ZWLR_OUTPUT_POWER_V1_MODE_ON
		if err := s.applyOutput(o, on, 0); err != nil {
			log.Printf("ntw: %v", err)
		}
	})
}
