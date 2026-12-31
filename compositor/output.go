package compositor

// #include "wlr.h"
// #include <stdlib.h>
import "C"

import (
	"errors"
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
	if c.tearing != nil {
		s.setTearing(c.target, *c.tearing)
		return "", nil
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
		name := o.name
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
// position in the layout ("at X,Y", left out for an output that is not in
// the layout, such as a disabled one), scale, power, whether windows are
// shown on it, and, where tearing is allowed, whether it happens.
func (s *Server) listOutputs() string {
	var lines []string
	for _, o := range s.outputs {
		power := "off"
		if o.wlr.enabled {
			power = "on"
		}
		at := ""
		if lo := C.wlr_output_layout_get(s.layout, o.wlr); lo != nil {
			at = fmt.Sprintf(" at %d,%d", int(lo.x), int(lo.y))
		}
		line := fmt.Sprintf("%s %dx%d%s scale %g power %s", o.name,
			int(o.wlr.width), int(o.wlr.height), at, float64(o.wlr.scale), power)
		if o.disabled {
			line += " disabled"
		}
		if o == s.primary {
			line += " primary"
		}
		line += o.describeTearing()
		lines = append(lines, line)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// applyOutput turns o on or off and, when scale is not 0, sets its scale.
func (s *Server) applyOutput(o *output, on bool, scale float64) error {
	setOn := on != bool(o.wlr.enabled)
	setScale := scale > 0 && C.float(scale) != o.wlr.scale
	if !setOn && !setScale {
		return nil
	}
	ok := s.commitOutputState(o.wlr, func(state *C.struct_wlr_output_state) {
		if setOn {
			C.wlr_output_state_set_enabled(state, C.bool(on))
		}
		if setScale {
			C.wlr_output_state_set_scale(state, C.float(scale))
		}
	})
	if !ok {
		return fmt.Errorf("output %s: the change was refused", o.name)
	}
	log.Printf("ntw: output %s: power %v scale %g", o.name, on, float64(o.wlr.scale))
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
	s.updateOutputManager()
}

// updatePrimary chooses the output the tabs and bars are shown on, after
// outputs come, go, or are enabled or disabled, or "output NAME primary".
func (s *Server) updatePrimary() {
	byName := map[string]*output{}
	var usable []string
	for _, o := range s.outputs {
		if !o.disabled {
			name := o.name
			byName[name] = o
			usable = append(usable, name)
		}
	}
	// While the backend is still finding the outputs at startup, the one
	// found first is not kept just for being first: the choice then
	// follows the names. Later, a new output does not take the tabs away
	// from the current one unless it is the preferred one.
	cur := ""
	if s.primary != nil && s.started {
		cur = s.primary.name
	}
	p := byName[pickPrimary(usable, s.preferredPrimary, cur)]
	if p == s.primary {
		return
	}
	if p != nil {
		log.Printf("ntw: windows now on output %s", p.name)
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
	var plans []headPlan
	for _, o := range s.outputs {
		p := headPlan{name: o.name, enabled: !o.disabled}
		if c.matches(o.name) {
			targets = append(targets, o)
			p.enabled = on
		}
		plans = append(plans, p)
	}
	if len(targets) == 0 {
		return fmt.Errorf("no output named %q", c.target)
	}
	if err := checkOutputPlan(plans); err != nil {
		return err
	}
	var errs []error
	for _, o := range targets {
		if o.disabled == !on {
			continue
		}
		if on {
			// An output that does not turn on stays out of use:
			// otherwise the tabs could move to it, out of sight.
			if err := s.applyOutput(o, true, 0); err != nil {
				errs = append(errs, err)
				continue
			}
			o.disabled = false
			s.addToLayout(o)
			s.outputChanged(o)
		} else {
			o.disabled = true
			s.removeFromLayout(o)
			if err := s.applyOutput(o, false, 0); err != nil {
				errs = append(errs, err)
			}
		}
	}
	// Whatever failed, the tabs must be on an output in use.
	s.updatePrimary()
	return errors.Join(errs...)
}

// layoutChanged follows outputs moving in the layout: one was added,
// removed, disabled or enabled, or changed size or scale. An output that
// moves keeps its background, layer surfaces, usable area and lock screen
// where it is now, and the windows are placed again. Before, an output
// left of another one going away left the other's windows and background
// where it used to be: off its screen, which went black.
func (s *Server) layoutChanged() {
	if s.shuttingDown || s.movingOutputs {
		return
	}
	for _, o := range s.outputs {
		if o.disabled {
			continue
		}
		o.resizeBackground()
		s.arrangeLayers(o)
		s.relayoutLock(o)
	}
	s.arrange()
	s.updateOutputManager()
}

// Tools such as wlopm turn outputs off and on through
// wlr-output-power-management, as "output NAME power" does.
func (s *Server) initOutputPower() {
	mgr := C.wlr_output_power_manager_v1_create(s.display)
	s.signals.on(&mgr.events.set_mode, func(data unsafe.Pointer) {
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

// background is the color shown where no window is drawn: black. A
// wallpaper program such as swaybg draws over it.
var background = [4]C.float{0, 0, 0, 1}

type output struct {
	s    *Server
	wlr  *C.struct_wlr_output
	name string // wlr.name, such as eDP-1; fixed once the output is announced
	bg   *C.struct_wlr_scene_rect
	lo   *C.struct_wlr_output_layout_output
	sigs listeners

	layers []*layerSurface
	// scene is the output's scene output, kept to put it back in the
	// layout after "output NAME disable".
	scene *C.struct_wlr_scene_output
	// disabled: "output NAME disable" or a client of
	// wlr-output-management took it out of use.
	disabled bool
	// pos is where a client of wlr-output-management placed the
	// output; nil: placed automatically, right of the others.
	pos *[2]int
	// pinned is a window shown fullscreen on this output, apart from the
	// tabs on the primary output (wl-mirror's --fullscreen-output).
	pinned View
	// lockBg covers the output while the session is locked.
	lockBg *C.struct_wlr_scene_rect
	// usable is the area layer surfaces with an exclusive zone (a panel)
	// leave free; zero until the layers are first arranged.
	usable box
	// canTear: the GPU driver can show a frame at once; tear is what
	// became of the last one (tearing.go).
	canTear bool
	tear    tearState
}

// box is a rectangle in layout coordinates.
type box struct{ x, y, w, h int }

// wlr returns b as the struct wlroots takes.
func (b box) wlr() C.struct_wlr_box {
	return C.struct_wlr_box{x: C.int(b.x), y: C.int(b.y), width: C.int(b.w), height: C.int(b.h)}
}

// boxOf converts a box from wlroots.
func boxOf(b C.struct_wlr_box) box {
	return box{int(b.x), int(b.y), int(b.width), int(b.height)}
}

// placeRect moves and resizes a scene rect to cover b.
func placeRect(r *C.struct_wlr_scene_rect, b box) {
	C.wlr_scene_node_set_position(&r.node, C.int(b.x), C.int(b.y))
	C.wlr_scene_rect_set_size(r, C.int(b.w), C.int(b.h))
}

// commitOutputState commits the changes set makes to a new output state.
//
// Turning an output on or off or changing its mode (a modeset) can stop
// ntw for a few hundred milliseconds. Applications repeat a held key by
// themselves until they hear it was released, so the Enter that ran
// "ntwctl output eDP-1 disable" in a terminal came out three or four
// times: blank lines and repeated prompts. During a modeset the window
// with the keyboard is told it lost it, which stops the repeat, and gets
// it back afterwards; keys still held then are not repeated.
func (s *Server) commitOutputState(o *C.struct_wlr_output, set func(*C.struct_wlr_output_state)) bool {
	ok := false
	withOutputState(func(state *C.struct_wlr_output_state) {
		set(state)
		modeset := state.committed&(C.WLR_OUTPUT_STATE_ENABLED|C.WLR_OUTPUT_STATE_MODE) != 0
		if modeset && s.seat != nil && s.seat.keyboard_state.focused_surface != nil {
			C.wlr_seat_keyboard_notify_clear_focus(s.seat)
			// Events wait in ntw until the event loop runs again:
			// send the leave now, before the commit stops ntw.
			C.wl_display_flush_clients(s.display)
			defer s.refocusKeyboard()
		}
		ok = bool(C.wlr_output_commit_state(o, state))
	})
	return ok
}

// withOutputState calls f with a new, empty output state. The state is
// passed by pointer and filled in by wlroots, so it lives in C memory;
// it is freed when f returns.
func withOutputState(f func(*C.struct_wlr_output_state)) {
	state := (*C.struct_wlr_output_state)(C.calloc(1, C.sizeof_struct_wlr_output_state))
	defer C.free(unsafe.Pointer(state))
	C.wlr_output_state_init(state)
	defer C.wlr_output_state_finish(state)
	f(state)
}

func (s *Server) handleNewOutput(wlrOutput *C.struct_wlr_output) {
	C.wlr_output_init_render(wlrOutput, s.allocator, s.renderer)
	name := C.GoString(wlrOutput.name)

	ok := s.commitOutputState(wlrOutput, func(state *C.struct_wlr_output_state) {
		C.wlr_output_state_set_enabled(state, true)
		if mode := C.wlr_output_preferred_mode(wlrOutput); mode != nil {
			C.wlr_output_state_set_mode(state, mode)
		}
		// A scale set by "output" before this output was plugged in.
		if f := scaleFor(s.outputScales, name); f > 0 {
			C.wlr_output_state_set_scale(state, C.float(f))
		}
	})
	if !ok {
		log.Printf("ntw: failed to enable output %s", name)
	}

	o := &output{s: s, wlr: wlrOutput, name: name, canTear: canTear(wlrOutput)}
	o.sigs.on(&wlrOutput.events.frame, func(unsafe.Pointer) { o.handleFrame() })
	o.sigs.on(&wlrOutput.events.present, func(data unsafe.Pointer) {
		if s.lat != nil {
			ev := (*C.struct_wlr_output_event_present)(data)
			s.lat.present(uint32(ev.commit_seq), bool(ev.presented))
		}
	})
	o.sigs.on(&wlrOutput.events.request_state, func(data unsafe.Pointer) {
		// The nested backend asks for a new size when its window is
		// resized. It does not stop ntw as a modeset on DRM does, so
		// the keyboard stays where it is (commitOutputState would
		// take it away for every step of the resize).
		ev := (*C.struct_wlr_output_event_request_state)(data)
		if !C.wlr_output_commit_state(o.wlr, ev.state) {
			log.Printf("ntw: output %s: the requested state was refused", o.name)
			return
		}
		s.outputChanged(o)
	})
	o.sigs.on(&wlrOutput.events.destroy, func(unsafe.Pointer) { o.handleDestroy() })
	s.outputs[wlrOutput] = o

	o.scene = C.wlr_scene_output_create(s.scene, wlrOutput)
	s.addToLayout(o)

	o.bg = C.wlr_scene_rect_create(&s.scene.tree, 0, 0, &background[0])
	// Keep the background below the windows created before this output.
	C.wlr_scene_node_lower_to_bottom(&o.bg.node)
	o.resizeBackground()
	s.arrangeLayers(o)
	o.lockBg = C.wlr_scene_rect_create(s.lockTree, 0, 0, &lockColor[0])
	C.wlr_scene_node_lower_to_bottom(&o.lockBg.node)
	s.paintLock()
	if s.cursor != nil {
		C.wlr_xcursor_manager_load(s.cursor.xcmgr, wlrOutput.scale)
	}

	log.Printf("ntw: output %s added", name)
	// The new output may be the one chosen for the tabs.
	s.updatePrimary()
}

// usableBox is the part of the output that layer surfaces with an
// exclusive zone leave free: the space for the bars and windows.
func (o *output) usableBox() box {
	if u := o.usable; u.w > 0 && u.h > 0 {
		return u
	}
	return o.box()
}

// box returns the output's position in the layout and its size.
func (o *output) box() box {
	// Read the position from the layout each time: it moves when another
	// output is added, removed or disabled.
	lo := C.wlr_output_layout_get(o.s.layout, o.wlr)
	if lo == nil { // disabled: not in the layout
		return box{}
	}
	var cw, ch C.int
	C.wlr_output_effective_resolution(o.wlr, &cw, &ch)
	return box{int(lo.x), int(lo.y), int(cw), int(ch)}
}

func (o *output) resizeBackground() {
	if o.bg == nil {
		return
	}
	placeRect(o.bg, o.box())
}

func (o *output) handleFrame() {
	if o.scene == nil {
		return
	}
	seq := o.wlr.commit_seq
	o.commitScene()
	if o.s.lat != nil && o.wlr.commit_seq != seq {
		o.s.lat.outputCommitted(uint32(o.wlr.commit_seq))
	}

	var now C.struct_timespec
	C.clock_gettime(C.CLOCK_MONOTONIC, &now)
	C.wlr_scene_output_send_frame_done(o.scene, &now)
}

func (o *output) handleDestroy() {
	s := o.s
	log.Printf("ntw: output %s removed", o.name)
	o.sigs.removeAll()
	o.destroyLayers()
	if o.lockBg != nil {
		C.wlr_scene_node_destroy(&o.lockBg.node)
		o.lockBg = nil
	}
	if o.bg != nil {
		C.wlr_scene_node_destroy(&o.bg.node)
		o.bg = nil
	}
	delete(s.outputs, o.wlr)
	if s.shuttingDown {
		// The scene is gone already; choosing another output for the
		// tabs would lay out freed nodes.
		return
	}
	s.unpinBehind(o)
	if s.primary == o {
		s.primary = nil
	}
	s.updatePrimary()

	// In a nested session, closing the window destroys the only output.
	// Quit then, so the window's close button works.
	if len(s.outputs) == 0 && C.wlr_output_is_wl(o.wlr) {
		s.Terminate()
	}
}
