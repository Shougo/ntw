package compositor

// #include "wlr.h"
// #include "bridge.h"
import "C"

import (
	"cmp"
	"fmt"
	"log"
	"slices"
	"unsafe"
)

// wlr-output-management lets kanshi, wdisplays and wlr-randr list the
// outputs and change their mode, position, scale and transform, or
// enable and disable them, as sway does. ntw sends each change of the
// outputs to these clients and applies what they ask for:
//
//   - "enabled" in the protocol means in use, as "output NAME
//     enable|disable": an output turned off by "output NAME power off"
//     or wlopm is still enabled, so that kanshi does not see it go.
//   - A change is refused when it would disable every output, as
//     "output NAME disable" refuses, and when a scale is outside the
//     range "output NAME scale" takes.
//   - The tabs follow the usual choice of primary output: "output NAME
//     primary", else the built-in screen, else the current one.
//   - A position set this way is kept while the output is plugged in,
//     also across "output NAME disable" and "enable". Outputs without
//     one are placed side by side, left to right.
func (s *Server) initOutputManagement() {
	s.outputMgr = C.wlr_output_manager_v1_create(s.display)
	s.signals.on(&s.outputMgr.events.apply, func(data unsafe.Pointer) {
		s.handleOutputConfig((*C.struct_wlr_output_configuration_v1)(data), false)
	})
	s.signals.on(&s.outputMgr.events.test, func(data unsafe.Pointer) {
		s.handleOutputConfig((*C.struct_wlr_output_configuration_v1)(data), true)
	})
}

// updateOutputManager sends the outputs as they are now to the clients
// of wlr-output-management. wlroots sends only what changed.
func (s *Server) updateOutputManager() {
	if s.outputMgr == nil || s.shuttingDown || s.movingOutputs {
		return
	}
	cfg := C.wlr_output_configuration_v1_create()
	for _, o := range s.outputs {
		head := C.wlr_output_configuration_head_v1_create(cfg, o.wlr)
		if head == nil {
			continue
		}
		lo := C.wlr_output_layout_get(s.layout, o.wlr)
		head.state.enabled = lo != nil
		if lo != nil {
			head.state.x = lo.x
			head.state.y = lo.y
		} else if o.pos != nil {
			// Where enabling it will put it back.
			head.state.x = C.int32_t(o.pos[0])
			head.state.y = C.int32_t(o.pos[1])
		}
	}
	C.wlr_output_manager_v1_set_configuration(s.outputMgr, cfg)
}

// handleOutputConfig tests or applies a configuration a client sent, and
// tells the client whether it worked. ntw owns cfg and destroys it.
func (s *Server) handleOutputConfig(cfg *C.struct_wlr_output_configuration_v1, testOnly bool) {
	err := s.applyOutputConfig(cfg, testOnly)
	if err != nil {
		log.Printf("ntw: output configuration: %v", err)
		C.wlr_output_configuration_v1_send_failed(cfg)
	} else {
		C.wlr_output_configuration_v1_send_succeeded(cfg)
	}
	C.wlr_output_configuration_v1_destroy(cfg)
	if !testOnly {
		// On failure too: the client then sees the outputs as they are.
		s.updateOutputManager()
	}
}

// headPlan is what a configuration, or "output NAME enable|disable",
// asks of one output: the part ntw checks itself before handing the rest
// to the backend.
type headPlan struct {
	name    string
	enabled bool
	scale   float64 // 0: left as it is
}

// checkOutputPlan refuses a plan that leaves no output in use, or sets a
// scale "output NAME scale" would refuse.
func checkOutputPlan(heads []headPlan) error {
	used := 0
	for _, h := range heads {
		if !h.enabled {
			continue
		}
		used++
		if h.scale != 0 && (h.scale < minScale || h.scale > maxScale) {
			return fmt.Errorf("output %s: scale %g is outside %g to %g",
				h.name, h.scale, minScale, maxScale)
		}
	}
	if used == 0 {
		return fmt.Errorf("refusing to disable every output")
	}
	return nil
}

// commitOrder returns the indexes of plans in the order their outputs are
// changed: the outputs in use afterwards first, then the ones to turn
// off, each in the order given.
func commitOrder(plans []headPlan) []int {
	order := make([]int, 0, len(plans))
	for _, enabled := range []bool{true, false} {
		for i, p := range plans {
			if p.enabled == enabled {
				order = append(order, i)
			}
		}
	}
	return order
}

// configHeads returns the heads of cfg.
func configHeads(cfg *C.struct_wlr_output_configuration_v1) []*C.struct_wlr_output_configuration_head_v1 {
	n := C.ntw_config_heads(cfg, nil, 0)
	if n == 0 {
		return nil
	}
	heads := make([]*C.struct_wlr_output_configuration_head_v1, n)
	C.ntw_config_heads(cfg, &heads[0], n)
	return heads
}

func (s *Server) applyOutputConfig(cfg *C.struct_wlr_output_configuration_v1, testOnly bool) error {
	heads := configHeads(cfg)
	plans := make([]headPlan, len(heads))
	for i, h := range heads {
		o := s.outputs[h.state.output]
		if o == nil {
			return fmt.Errorf("an output in the configuration is gone")
		}
		plans[i] = headPlan{
			name:    o.name,
			enabled: bool(h.state.enabled),
			scale:   float64(h.state.scale),
		}
	}
	if err := checkOutputPlan(plans); err != nil {
		return err
	}

	// Mode, scale, transform and power: each output is tested first, so
	// that a mode an output cannot take changes nothing. The commits are
	// one output at a time, not one atomic commit for all as sway does:
	// that needs a new buffer drawn for each output first, which wlroots
	// draws by itself, black, for a commit of one output. Outputs to
	// turn off go last: should a commit fail anyway, the outputs in use
	// before stay on.
	order := commitOrder(plans)
	for _, i := range order {
		if !testHeadState(heads[i]) {
			return fmt.Errorf("output %s: the configuration was refused", plans[i].name)
		}
	}
	if testOnly {
		return nil
	}
	var err error
	done := order[:0:0]
	for _, i := range order {
		if !s.commitOutputState(heads[i].state.output, func(state *C.struct_wlr_output_state) {
			C.wlr_output_head_v1_state_apply(&heads[i].state, state)
		}) {
			err = fmt.Errorf("output %s: the configuration was refused", plans[i].name)
			break
		}
		done = append(done, i)
	}

	// Then the layout, for the outputs changed: positions, and the
	// outputs taken into or out of use. The clients hear of it once,
	// after the last change.
	s.movingOutputs = true
	var unplaced []*output
	for _, i := range done {
		h := heads[i]
		o := s.outputs[h.state.output]
		if !plans[i].enabled {
			if !o.disabled {
				o.disabled = true
				s.removeFromLayout(o)
			}
			continue
		}
		pos := [2]int{int(h.state.x), int(h.state.y)}
		// An output enabled with the position ntw sent for it while
		// it was out of use, 0,0, was not placed by the client
		// ("wlr-randr --output HDMI-A-1 --on"): it goes where "output
		// NAME enable" puts it, unless 0,0 is free.
		if o.lo == nil && o.pos == nil && pos == [2]int{} {
			unplaced = append(unplaced, o)
		}
		o.pos = &pos
		o.disabled = false
		s.addToLayout(o)
	}
	for _, o := range unplaced {
		if s.overlapsOthers(o) {
			o.pos = nil
			C.wlr_output_layout_remove(s.layout, o.wlr)
			o.lo = nil
			s.addToLayout(o)
		}
	}
	s.movingOutputs = false
	s.layoutChanged()
	for _, i := range done {
		o := s.outputs[heads[i].state.output]
		if o.disabled {
			log.Printf("ntw: output %s: disabled (wlr-output-management)", plans[i].name)
			continue
		}
		b := o.box()
		log.Printf("ntw: output %s: %dx%d at %d,%d scale %g (wlr-output-management)",
			plans[i].name, b.w, b.h, b.x, b.y, plans[i].scale)
		s.outputChanged(o)
	}
	s.updatePrimary()
	return err
}

// addToLayout puts o in the layout: where a client placed it, else to
// the right of the others. An output already there moves.
func (s *Server) addToLayout(o *output) {
	inLayout := o.lo != nil
	if o.pos != nil {
		o.lo = C.wlr_output_layout_add(s.layout, o.wlr, C.int(o.pos[0]), C.int(o.pos[1]))
	} else if !inLayout {
		o.lo = C.wlr_output_layout_add_auto(s.layout, o.wlr)
	}
	if !inLayout && o.lo != nil {
		C.wlr_scene_output_layout_add_output(s.sceneLayout, o.lo, o.scene)
	}
	if o.pos == nil {
		s.orderAutoOutputs()
	}
}

// orderAutoOutputs puts the outputs placed automatically in the order
// autoOrder gives, left to right. wlroots places them in the order they
// were added: a laptop screen enabled again (the lid opened) went right
// of the monitor, and at the next login too, as the order the backend
// finds the outputs in varies.
func (s *Server) orderAutoOutputs() {
	var auto []*output
	for _, o := range s.outputs {
		if o.lo != nil && o.pos == nil {
			auto = append(auto, o)
		}
	}
	// The order now, by position.
	slices.SortFunc(auto, func(a, b *output) int {
		if c := cmp.Compare(int(a.lo.x), int(b.lo.x)); c != 0 {
			return c
		}
		return cmp.Compare(int(a.lo.y), int(b.lo.y))
	})
	names := make([]string, len(auto))
	byName := map[string]*output{}
	for i, o := range auto {
		names[i] = o.name
		byName[names[i]] = o
	}
	want := autoOrder(names)
	if slices.Equal(names, want) {
		return
	}
	// Taken out and added again, each goes to the end of the row.
	moving := s.movingOutputs
	s.movingOutputs = true
	for _, name := range want {
		o := byName[name]
		C.wlr_output_layout_remove(s.layout, o.wlr)
		o.lo = C.wlr_output_layout_add_auto(s.layout, o.wlr)
		C.wlr_scene_output_layout_add_output(s.sceneLayout, o.lo, o.scene)
	}
	s.movingOutputs = moving
	if !moving {
		s.layoutChanged()
	}
}

// removeFromLayout takes o out of the layout, so the pointer does not
// wander onto it; a window pinned there goes back to the tabs.
func (s *Server) removeFromLayout(o *output) {
	s.unpinBehind(o)
	C.wlr_output_layout_remove(s.layout, o.wlr)
	o.lo = nil
}

// overlapsOthers says whether o covers part of another output in the
// layout.
func (s *Server) overlapsOthers(o *output) bool {
	a := o.box()
	for _, p := range s.outputs {
		if p == o || p.lo == nil {
			continue
		}
		if a.overlaps(p.box()) {
			return true
		}
	}
	return false
}

// overlaps says whether a and b share any pixel.
func (a box) overlaps(b box) bool {
	return a.w > 0 && a.h > 0 && b.w > 0 && b.h > 0 &&
		a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h
}

// testHeadState says whether the output of head can take head's state.
func testHeadState(head *C.struct_wlr_output_configuration_head_v1) bool {
	ok := false
	withOutputState(func(state *C.struct_wlr_output_state) {
		C.wlr_output_head_v1_state_apply(&head.state, state)
		ok = bool(C.wlr_output_test_state(head.state.output, state))
	})
	return ok
}
