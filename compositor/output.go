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
