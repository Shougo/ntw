package compositor

// #cgo CFLAGS: -DWLR_USE_UNSTABLE -I${SRCDIR}/protocol
// #cgo pkg-config: wlroots-0.20 wayland-server xkbcommon libinput
// #include "wlr.h"
// #include "bridge.h"
import "C"

import (
	"errors"
	"log"
	"os"
	"runtime"
	"runtime/cgo"
	"slices"
	"unsafe"

	"github.com/Shougo/ntw/bar"
	"github.com/Shougo/ntw/ipc"
)

func init() {
	// wlroots and libwayland are not thread-safe: every call must come from
	// the thread that runs the event loop. init runs on the main goroutine,
	// so this pins the main goroutine to the main OS thread.
	runtime.LockOSThread()
}

// background is the color shown where no window is drawn (#16404B).
var background = [4]C.float{0x16 / 255.0, 0x40 / 255.0, 0x4b / 255.0, 1}

// Server owns the Wayland display and every wlroots object.
// All methods must be called from the main goroutine.
type Server struct {
	display     *C.struct_wl_display
	backend     *C.struct_wlr_backend
	session     *C.struct_wlr_session // nil when nested
	renderer    *C.struct_wlr_renderer
	allocator   *C.struct_wlr_allocator
	layout      *C.struct_wlr_output_layout
	scene       *C.struct_wlr_scene
	sceneLayout *C.struct_wlr_scene_output_layout
	xdgShell    *C.struct_wlr_xdg_shell
	seat        *C.struct_wlr_seat
	cursor      *cursor
	bar         *bars

	// Scene trees, from the bottom: layer shell background and bottom,
	// windows, bars, layer shell top and overlay. Output backgrounds are
	// below all of them.
	layers    [numLayers]*C.struct_wlr_scene_tree
	viewTree  *C.struct_wlr_scene_tree
	floatTree *C.struct_wlr_scene_tree
	barTree   *C.struct_wlr_scene_tree
	imeTree   *C.struct_wlr_scene_tree // the input method's candidate window
	dragTree  *C.struct_wlr_scene_tree // the drag and drop icon
	lockTree  *C.struct_wlr_scene_tree // the screen lock, above everything
	dragIcon  *C.struct_wlr_scene_tree // nil when no drag shows an icon

	// The bar target the pointer rests on during drag and drop, and the
	// timer that switches to it (dragHover).
	hoverTarget barTarget
	hoverTimer  *C.struct_wl_event_source
	hoverHandle cgo.Handle

	// lock is the locker holding the session lock. locked stays set
	// after it dies without unlocking (lockAbandoned), until a new
	// locker unlocks.
	lock          *sessionLock
	locked        bool
	lockAbandoned bool

	ime *imeRelay
	// shuttingDown is set by Destroy: nothing is laid out any more.
	shuttingDown bool
	idle         *idle
	constraints  *pointerConstraints
	shortcuts    *shortcutsInhibit

	// outputScales are the scales "output NAME scale" set, by output
	// name or "*", applied again to outputs plugged in later.
	outputScales map[string]float64
	// preferredPrimary is the output "output NAME primary" chose.
	preferredPrimary string
	setOutputPower   *listener

	views map[*C.struct_wlr_xdg_toplevel]*xdgView

	status       *statusCommand // nil without "bar status-command"
	statusBlocks []bar.Block

	outputs   map[*C.struct_wlr_output]*output
	primary   *output // the output windows are shown on
	keyboards map[*C.struct_wlr_keyboard]*keyboard
	pointers  map[*C.struct_wlr_input_device]struct{}

	// Input settings from the "keyboard" and "touchpad" commands. They
	// apply to devices present now and to devices added later.
	xkb      xkbNames
	repeat   repeat
	touchpad touchpadConfig

	ws      workspaces[View]
	focused View
	// layerFocus is a layer surface that has the keyboard instead of
	// focused, such as a launcher.
	layerFocus *layerSurface

	mod       uint32 // the modifier "mod" stands for in key bindings
	modLocked bool   // set by -mod; "set mod" is then ignored
	bindings  []binding
	rules     []rule
	// switchBindings are the commands "bindswitch" set, by "lid:on" etc.
	switchBindings map[string][]string
	// wsNames are the names "workspace N name NAME" gave; "" for none.
	wsNames  [numWorkspaces]string
	initPath string

	ipc       *ipc.Server
	ipcSource *C.struct_wl_event_source
	ipcHandle cgo.Handle

	newOutput    *listener
	newToplevel  *listener
	newPopup     *listener
	newInput     *listener
	reqSelection *listener
	reqPrimary   *listener

	newDecoration *listener
	newLayer      *listener
	reqActivate   *listener

	ringBell           *listener
	newLock            *listener
	reqCursorShape     *listener
	reqStartDrag       *listener
	startDrag          *listener
	newVirtualKeyboard *listener
	newVirtualPointer  *listener

	socket string
}

type output struct {
	s     *Server
	wlr   *C.struct_wlr_output
	bg    *C.struct_wlr_scene_rect
	lo    *C.struct_wlr_output_layout_output
	frame *listener
	state *listener
	dtor  *listener

	layers []*layerSurface
	// scene is the output's scene output, kept to put it back in the
	// layout after "output NAME disable".
	scene *C.struct_wlr_scene_output
	// disabled: "output NAME disable" took it out of use.
	disabled bool
	// pinned is a window shown fullscreen on this output, apart from the
	// tabs on the primary output (wl-mirror's --fullscreen-output).
	pinned View
	// lockBg covers the output while the session is locked.
	lockBg *C.struct_wlr_scene_rect
	// usable is the area layer surfaces with an exclusive zone (a panel)
	// leave free; zero until the layers are first arranged.
	usable box
}

// box is a rectangle in layout coordinates.
type box struct{ x, y, w, h int }

// debug enables ntw's own debug log (debugf) as well as wlroots'.
var debug bool

func debugf(format string, args ...any) {
	if debug {
		log.Printf("ntw: "+format, args...)
	}
}

// SetDebug enables debug logging for ntw and wlroots.
func SetDebug(on bool) {
	debug = on
	level := C.enum_wlr_log_importance(C.WLR_ERROR)
	if on {
		level = C.WLR_DEBUG
	}
	C.wlr_log_init(level, nil)
}

// NewServer creates the display, backend, renderer and the protocols. It
// does not start the backend; call Start for that.
func NewServer() (*Server, error) {
	s := &Server{
		outputs:      map[*C.struct_wlr_output]*output{},
		keyboards:    map[*C.struct_wlr_keyboard]*keyboard{},
		pointers:     map[*C.struct_wlr_input_device]struct{}{},
		views:        map[*C.struct_wlr_xdg_toplevel]*xdgView{},
		outputScales: map[string]float64{},
		repeat:       defaultRepeat,
		mod:          C.WLR_MODIFIER_LOGO,
	}

	s.display = C.wl_display_create()
	if s.display == nil {
		return nil, errors.New("wl_display_create failed")
	}

	s.backend = C.wlr_backend_autocreate(C.wl_display_get_event_loop(s.display), &s.session)
	if s.backend == nil {
		s.destroyPartial()
		return nil, errors.New("wlr_backend_autocreate failed")
	}

	s.renderer = C.wlr_renderer_autocreate(s.backend)
	if s.renderer == nil {
		s.destroyPartial()
		return nil, errors.New("wlr_renderer_autocreate failed")
	}
	C.wlr_renderer_init_wl_display(s.renderer, s.display)

	s.allocator = C.wlr_allocator_autocreate(s.backend, s.renderer)
	if s.allocator == nil {
		s.destroyPartial()
		return nil, errors.New("wlr_allocator_autocreate failed")
	}

	C.wlr_compositor_create(s.display, 5, s.renderer)
	C.wlr_subcompositor_create(s.display)
	C.wlr_data_device_manager_create(s.display)

	// presentation-time tells clients when frames were shown and at what
	// refresh rate; the scene sends the feedback. Without it GTK 4 derives
	// the frame interval from wl_output's refresh, which is 0 on nested
	// outputs (the Wayland backend rejects any other value), and ghostty
	// crashed with SIGFPE in its frame callback.
	C.wlr_presentation_create(s.display, s.backend, 2)

	s.layout = C.wlr_output_layout_create(s.display)
	s.scene = C.wlr_scene_create()
	s.sceneLayout = C.wlr_scene_attach_output_layout(s.scene, s.layout)
	newTree := func() *C.struct_wlr_scene_tree { return C.wlr_scene_tree_create(&s.scene.tree) }
	s.layers[C.ZWLR_LAYER_SHELL_V1_LAYER_BACKGROUND] = newTree()
	s.layers[C.ZWLR_LAYER_SHELL_V1_LAYER_BOTTOM] = newTree()
	s.viewTree = newTree()
	s.floatTree = newTree()
	s.barTree = newTree()
	s.layers[C.ZWLR_LAYER_SHELL_V1_LAYER_TOP] = newTree()
	s.layers[C.ZWLR_LAYER_SHELL_V1_LAYER_OVERLAY] = newTree()
	s.imeTree = newTree()
	s.dragTree = newTree()
	s.lockTree = newTree()
	C.wlr_scene_node_set_enabled(&s.lockTree.node, false)
	s.bar = newBars(s)

	s.newOutput = listen(&s.backend.events.new_output, func(data unsafe.Pointer) {
		s.handleNewOutput((*C.struct_wlr_output)(data))
	})

	s.xdgShell = C.wlr_xdg_shell_create(s.display, 3)
	s.newToplevel = listen(&s.xdgShell.events.new_toplevel, func(data unsafe.Pointer) {
		newXDGView(s, (*C.struct_wlr_xdg_toplevel)(data))
	})
	s.newPopup = listen(&s.xdgShell.events.new_popup, func(data unsafe.Pointer) {
		newXDGPopup(s, (*C.struct_wlr_xdg_popup)(data))
	})

	seatName := C.CString("seat0")
	s.seat = C.wlr_seat_create(s.display, seatName)
	C.free(unsafe.Pointer(seatName))
	s.reqSelection = listen(&s.seat.events.request_set_selection, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_request_set_selection_event)(data)
		C.wlr_seat_set_selection(s.seat, ev.source, ev.serial)
	})

	// Primary selection: select to copy, middle click to paste.
	C.wlr_primary_selection_v1_device_manager_create(s.display)
	s.reqPrimary = listen(&s.seat.events.request_set_primary_selection, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_request_set_primary_selection_event)(data)
		C.wlr_seat_set_primary_selection(s.seat, ev.source, ev.serial)
	})

	// Data control lets clipboard tools (wl-copy, wl-paste --watch,
	// clipboard managers) read and set both selections without a window.
	// Offer the current protocol and its deprecated wlr predecessor, which
	// older tools still use.
	C.wlr_ext_data_control_manager_v1_create(s.display, 1)
	C.wlr_data_control_manager_v1_create(s.display)
	s.cursor = newCursor(s)

	// The rest needs the seat and the cursor: the input method follows
	// the seat's keyboard focus, drag and drop starts from the seat.
	s.initDecorations()
	s.initLayerShell()
	s.initActivation()
	s.initVirtualInput()
	s.initCapture()
	s.initIME()
	s.initBell()
	s.initSessionLock()
	s.initProtocols()
	s.initDragAndDrop()
	s.initDragHover()
	s.initIdle()
	s.initOutputPower()
	s.initPointerConstraints()
	s.initShortcutsInhibit()
	s.newInput = listen(&s.backend.events.new_input, func(data unsafe.Pointer) {
		s.handleNewInput((*C.struct_wlr_input_device)(data))
	})

	return s, nil
}

// Start opens the Wayland socket and starts the backend. It returns the
// socket name to put in WAYLAND_DISPLAY.
func (s *Server) Start() (string, error) {
	sock := C.wl_display_add_socket_auto(s.display)
	if sock == nil {
		return "", errors.New("wl_display_add_socket_auto failed")
	}
	s.socket = C.GoString(sock)

	if !C.wlr_backend_start(s.backend) {
		return "", errors.New("wlr_backend_start failed")
	}
	return s.socket, nil
}

// Run runs the event loop until Terminate is called.
func (s *Server) Run() {
	C.wl_display_run(s.display)
}

// Terminate makes Run return. Unlike the other methods it may be called from
// any goroutine: wl_display_terminate only sets a flag and writes to an
// eventfd.
func (s *Server) Terminate() {
	C.wl_display_terminate(s.display)
}

// ListenIPC opens the ntwctl socket and sets NTW_SOCK for the processes
// ntw starts. Requests are run on the event loop, between Wayland events.
func (s *Server) ListenIPC() error {
	path, err := ipc.SocketPath(s.socket)
	if err != nil {
		return err
	}
	srv, err := ipc.Listen(path)
	if err != nil {
		return err
	}
	s.ipc = srv
	s.ipcHandle = cgo.NewHandle(func() {
		for _, call := range srv.Pending() {
			out, err := s.runCommand(call.Args)
			if err != nil {
				call.Reply(ipc.Response{Output: out, Error: err.Error()})
				continue
			}
			call.Reply(ipc.Response{OK: true, Output: out})
		}
	})
	s.ipcSource = C.ntw_event_loop_add_fd(C.wl_display_get_event_loop(s.display),
		C.int(srv.WakeFD()), C.uintptr_t(s.ipcHandle))
	os.Setenv(ipc.SocketEnv, path)
	log.Printf("ntw: %s=%s", ipc.SocketEnv, path)
	return nil
}

// Destroy shuts everything down in the reverse order of creation.
func (s *Server) Destroy() {
	// From here on, objects are freed in an order that suits wlroots,
	// not ntw's bookkeeping: the scene goes before the outputs, whose
	// destroy handlers then must not lay anything out.
	s.shuttingDown = true
	if s.ipc != nil {
		C.wl_event_source_remove(s.ipcSource)
		s.ipcHandle.Delete()
		s.ipc.Close()
		s.ipc = nil
	}
	if s.status != nil {
		s.status.stop()
		s.status = nil
	}

	// Destroys the toplevels, which runs their unmap and destroy handlers
	// while the seat still exists.
	C.wl_display_destroy_clients(s.display)

	s.newOutput.remove()
	s.newToplevel.remove()
	s.newPopup.remove()
	s.newInput.remove()
	s.reqSelection.remove()
	s.reqPrimary.remove()
	s.newDecoration.remove()
	s.newLayer.remove()
	s.reqActivate.remove()
	s.newVirtualKeyboard.remove()
	s.newVirtualPointer.remove()
	s.ime.destroy()
	s.ringBell.remove()
	s.newLock.remove()
	s.reqCursorShape.remove()
	s.reqStartDrag.remove()
	s.destroyDragHover()
	s.idle.destroy()
	s.setOutputPower.remove()
	s.constraints.destroy()
	s.shortcuts.destroy()
	s.startDrag.remove()
	if s.lock != nil {
		s.lock.finish()
	}
	s.cursor.destroy()
	// Output destroy handlers run later (from wlr_backend_destroy) and
	// call arrange; it must not touch the destroyed cursor.
	s.cursor = nil
	s.destroyPartial()
}

// destroyPartial frees whatever has been created so far.
func (s *Server) destroyPartial() {
	if s.scene != nil {
		// Destroying the scene frees every node in it, including the
		// output backgrounds; forget them so output destroy handlers that
		// run later (from wlr_backend_destroy) do not free them again.
		for _, o := range s.outputs {
			o.bg = nil
			o.lockBg = nil
		}
		s.bar = nil // its node is freed with the scene
		C.wlr_scene_node_destroy(&s.scene.tree.node)
		s.scene = nil
	}
	if s.allocator != nil {
		C.wlr_allocator_destroy(s.allocator)
		s.allocator = nil
	}
	if s.renderer != nil {
		C.wlr_renderer_destroy(s.renderer)
		s.renderer = nil
	}
	if s.backend != nil {
		// Destroys the outputs and input devices too, which runs their
		// destroy handlers.
		C.wlr_backend_destroy(s.backend)
		s.backend = nil
	}
	if s.display != nil {
		C.wl_display_destroy(s.display)
		s.display = nil
	}
}

func (s *Server) handleNewOutput(wlrOutput *C.struct_wlr_output) {
	C.wlr_output_init_render(wlrOutput, s.allocator, s.renderer)

	// The state is passed by pointer and filled in by wlroots, so allocate it
	// in C memory.
	state := (*C.struct_wlr_output_state)(C.calloc(1, C.sizeof_struct_wlr_output_state))
	defer C.free(unsafe.Pointer(state))
	C.wlr_output_state_init(state)
	C.wlr_output_state_set_enabled(state, true)
	if mode := C.wlr_output_preferred_mode(wlrOutput); mode != nil {
		C.wlr_output_state_set_mode(state, mode)
	}
	// A scale set by "output" before this output was plugged in.
	if f := scaleFor(s.outputScales, C.GoString(wlrOutput.name)); f > 0 {
		C.wlr_output_state_set_scale(state, C.float(f))
	}
	ok := C.wlr_output_commit_state(wlrOutput, state)
	C.wlr_output_state_finish(state)
	if !ok {
		log.Printf("ntw: failed to enable output %s", C.GoString(wlrOutput.name))
	}

	o := &output{s: s, wlr: wlrOutput}
	o.frame = listen(&wlrOutput.events.frame, func(unsafe.Pointer) { o.handleFrame() })
	o.state = listen(&wlrOutput.events.request_state, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_output_event_request_state)(data)
		C.wlr_output_commit_state(o.wlr, ev.state)
		s.outputChanged(o)
	})
	o.dtor = listen(&wlrOutput.events.destroy, func(unsafe.Pointer) { o.handleDestroy() })
	s.outputs[wlrOutput] = o

	o.lo = C.wlr_output_layout_add_auto(s.layout, wlrOutput)
	o.scene = C.wlr_scene_output_create(s.scene, wlrOutput)
	C.wlr_scene_output_layout_add_output(s.sceneLayout, o.lo, o.scene)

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

	log.Printf("ntw: output %s added", C.GoString(wlrOutput.name))
	// The new output may be the one chosen for the tabs.
	s.updatePrimary()
}

// usableBox is the part of the output that layer surfaces with an
// exclusive zone leave free: the space for the bars and windows.
func (o *output) usableBox() (x, y, w, h int) {
	if u := o.usable; u.w > 0 && u.h > 0 {
		return u.x, u.y, u.w, u.h
	}
	return o.box()
}

// box returns the output's position in the layout and its size.
func (o *output) box() (x, y, w, h int) {
	if o.lo == nil { // disabled: not in the layout
		return 0, 0, 0, 0
	}
	var cw, ch C.int
	C.wlr_output_effective_resolution(o.wlr, &cw, &ch)
	return int(o.lo.x), int(o.lo.y), int(cw), int(ch)
}

func (o *output) resizeBackground() {
	if o.bg == nil {
		return
	}
	x, y, w, h := o.box()
	C.wlr_scene_node_set_position(&o.bg.node, C.int(x), C.int(y))
	C.wlr_scene_rect_set_size(o.bg, C.int(w), C.int(h))
}

func (o *output) handleFrame() {
	sceneOutput := C.wlr_scene_get_scene_output(o.s.scene, o.wlr)
	if sceneOutput == nil {
		return
	}
	C.wlr_scene_output_commit(sceneOutput, nil)

	var now C.struct_timespec
	C.clock_gettime(C.CLOCK_MONOTONIC, &now)
	C.wlr_scene_output_send_frame_done(sceneOutput, &now)
}

func (o *output) handleDestroy() {
	s := o.s
	log.Printf("ntw: output %s removed", C.GoString(o.wlr.name))
	o.frame.remove()
	o.state.remove()
	o.dtor.remove()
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
	s.unpin(o)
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

// viewBox is the area of the primary output left for windows: everything
// between the top and bottom bars.
func (s *Server) viewBox() (x, y, w, h int, ok bool) {
	if s.primary == nil {
		return 0, 0, 0, 0, false
	}
	x, y, w, h = s.primary.usableBox()
	top, bottom := s.barHeights()
	return x, y + top, w, max(h-top-bottom, 1), true
}

// boxFor is the area for v: the whole primary output when v is
// fullscreen, the area between the bars otherwise.
func (s *Server) boxFor(v View) (x, y, w, h int, ok bool) {
	if v.Fullscreen() && s.primary != nil {
		x, y, w, h = s.primary.box()
		return x, y, w, h, true
	}
	return s.viewBox()
}

// arrange gives every view its area and shows only the current one.
// Floating views keep their size and are centered between the bars.
func (s *Server) arrange() {
	if s.shuttingDown {
		return
	}
	// Views on other workspaces get their size too, so switching
	// workspaces shows them at the right size at once.
	s.ws.all(func(v View) {
		if v.Floating() {
			if x, y, w, h, ok := s.viewBox(); ok {
				v.PlaceFloating(box{x, y, w, h})
			}
			return
		}
		if x, y, w, h, ok := s.boxFor(v); ok {
			v.Configure(x, y, w, h)
		}
	})
	for _, o := range s.outputs {
		s.placePinned(o)
	}
	s.showCurrent()
}

// setFullscreen sets v's fullscreen state, as "fullscreen" and client
// requests do. A fullscreen view covers the whole output and the bars are
// hidden while it is the current view.
func (s *Server) setFullscreen(v View, on bool) {
	v.SetFullscreen(on)
	s.arrange()
}

// currentFullscreen says whether the view on screen is fullscreen.
func (s *Server) currentFullscreen() bool {
	v, ok := s.ws.current().current()
	return ok && v.Fullscreen()
}

// showCurrent shows the current view of the current workspace, hides every
// other view and moves the keyboard focus to the current view.
func (s *Server) showCurrent() {
	if s.shuttingDown {
		return
	}
	cur, _ := s.ws.current().current()
	floats := s.ws.currentFloats()
	s.ws.all(func(v View) { v.SetVisible(v == cur || slices.Contains(floats, v)) })
	// Stack the floating views in their order, the focused one on top.
	for _, v := range floats {
		v.Raise()
	}
	if v, ok := s.ws.focused(); ok {
		s.focus(v)
	} else {
		s.focus(nil)
	}
	s.updateBar()
	// A fullscreen window covers the top layer (panels), as in sway;
	// overlay surfaces such as notifications stay above it.
	if t := s.layers[C.ZWLR_LAYER_SHELL_V1_LAYER_TOP]; t != nil {
		C.wlr_scene_node_set_enabled(&t.node, C.bool(!s.currentFullscreen() && !s.locked))
	}
	// What is on screen changed: an inhibitor may have come into view or
	// gone out of it.
	s.idle.update()
	// The surface under the pointer changed even though the pointer did
	// not move.
	if s.cursor != nil {
		s.cursor.pointerMoved(nowMsec())
	}
}

// nowMsec returns CLOCK_MONOTONIC in milliseconds, the clock of input
// event timestamps.
func nowMsec() C.uint32_t {
	var ts C.struct_timespec
	C.clock_gettime(C.CLOCK_MONOTONIC, &ts)
	return C.uint32_t(int64(ts.tv_sec)*1000 + int64(ts.tv_nsec)/1000000)
}

func (s *Server) focus(v View) {
	if s.focused == v {
		return
	}
	if s.focused != nil {
		s.focused.Activate(false)
	}
	s.focused = v
	if v == nil {
		debugf("focus: none")
		s.refocusKeyboard()
		return
	}
	v.Activate(true)
	// Attention given.
	v.SetUrgent(false)
	s.refocusKeyboard()
}

// refocusKeyboard gives the keyboard to the layer surface that asked for
// it, or else to the focused view.
func (s *Server) refocusKeyboard() {
	var surf *C.struct_wlr_surface
	switch {
	case s.locked:
		// Only the locker gets keys while locked.
		if surf = s.lockSurfaceFocus(); surf == nil {
			C.wlr_seat_keyboard_notify_clear_focus(s.seat)
			return
		}
	case s.layerFocus != nil:
		surf = s.layerFocus.ls.surface
	case s.focused != nil:
		surf = s.focused.Surface()
	default:
		C.wlr_seat_keyboard_notify_clear_focus(s.seat)
		return
	}
	kb := C.wlr_seat_get_keyboard(s.seat)
	debugf("keyboard enter: layer=%v seat keyboard=%v", s.layerFocus != nil, kb != nil)
	if kb != nil {
		C.wlr_seat_keyboard_notify_enter(s.seat, surf,
			&kb.keycodes[0], kb.num_keycodes, &kb.modifiers)
	} else {
		C.wlr_seat_keyboard_notify_enter(s.seat, surf, nil, 0, nil)
	}
}

// addView is called when a view is mapped. It opens on the workspace on
// screen.
// addView is called when a tab view is mapped. It opens on the workspace
// on screen, or on workspace n (1-based) when a rule says so; the screen
// then stays where it is, as with sway's assign.
func (s *Server) addView(v View, n int) {
	s.ws.addTo(n, v)
	s.arrange()
}

// floatAt returns the floating view on screen at (lx, ly), border and
// grab margin included, and the edges a press there would resize (0 on
// the window itself). The topmost view wins.
func (s *Server) floatAt(lx, ly int) (View, uint32) {
	if s.locked {
		return nil, 0
	}
	floats := s.ws.currentFloats()
	for i := len(floats) - 1; i >= 0; i-- {
		v := floats[i]
		g := v.Geometry()
		if lx >= g.x && lx < g.x+g.w && ly >= g.y && ly < g.y+g.h {
			return v, 0
		}
		if e := edgesAt(g, lx, ly); e != 0 {
			return v, e
		}
	}
	return nil, 0
}

// markUrgent marks v as wanting attention, unless it has the focus
// already, as sway does.
func (s *Server) markUrgent(v View) {
	if v == s.focused || v.Urgent() {
		return
	}
	debugf("urgent: app_id=%q", v.AppID())
	v.SetUrgent(true)
	s.updateBar()
}

// modPressed says whether mod is held on the keyboard last used.
func (s *Server) modPressed() bool {
	kb := C.wlr_seat_get_keyboard(s.seat)
	return kb != nil && uint32(C.wlr_keyboard_get_modifiers(kb))&s.mod != 0
}

// addFloatView is called when a floating view is mapped. It floats on the
// workspace on screen, or on workspace n, on top and focused.
func (s *Server) addFloatView(v View, n int) {
	s.ws.addFloatTo(n, v)
	s.arrange()
}

// setFloating makes v float above the tab or turns it into a tab, as the
// "floating" command does. A tab that starts floating gets half the width
// and height of the window area, as it has no smaller size of its own.
func (s *Server) setFloating(v View, on bool) {
	if !s.ws.setFloating(v, on) {
		return
	}
	w, h := 0, 0
	if _, _, aw, ah, ok := s.viewBox(); ok && on {
		w, h = aw/2, ah/2
	}
	v.SetFloating(on, w, h)
	s.arrange()
}

// focusView gives v the focus, as a click or an activation request does:
// its workspace comes on screen, a floating view is raised, a tab becomes
// the current tab.
func (s *Server) focusView(v View) {
	if s.ws.focusWindow(v) {
		s.showCurrent()
	}
}

// removeView is called when a view is unmapped.
func (s *Server) removeView(v View) {
	if o := s.pinnedOutput(v); o != nil {
		o.pinned = nil
		if s.cursor != nil {
			s.cursor.cancelGrab(v)
		}
		return
	}
	found, onCurrent := s.ws.remove(v)
	if !found {
		return
	}
	if s.cursor != nil {
		s.cursor.cancelGrab(v)
	}
	if s.focused == v {
		s.focused = nil
	}
	if onCurrent {
		s.showCurrent()
	} else {
		s.updateBar() // the workspace list may have lost an entry
	}
}

// selectTab shows the i-th tab of the current workspace and focuses it.
func (s *Server) selectTab(i int) {
	if s.ws.current().selectIndex(i) {
		s.ws.focusTab()
		s.showCurrent()
	}
}

func (s *Server) nextView() {
	s.ws.focusTab()
	s.ws.current().next()
	s.showCurrent()
}

func (s *Server) prevView() {
	s.ws.focusTab()
	s.ws.current().prev()
	s.showCurrent()
}

// moveView moves the current tab d places in the bar (-1: left, 1: right).
func (s *Server) moveView(d int) {
	if s.ws.current().moveCurrent(d) {
		s.updateBar()
	}
}

// switchWorkspace shows workspace n (1-based).
func (s *Server) switchWorkspace(n int) {
	if s.ws.switchTo(n) {
		s.showCurrent()
	}
}

// stepWorkspace shows the next (1) or previous (-1) workspace with windows.
func (s *Server) stepWorkspace(d int) {
	if s.ws.step(d) {
		s.showCurrent()
	}
}

// moveViewToWorkspace sends the focused view, tab or floating, to
// workspace n (1-based). The workspace on screen stays, as with sway's
// "move container to workspace".
func (s *Server) moveViewToWorkspace(n int) {
	if s.ws.moveCurrentTo(n) {
		s.showCurrent()
	}
}

// closeView closes the focused view, floating or not.
func (s *Server) closeView() {
	if v, ok := s.ws.focused(); ok {
		v.Close()
	}
}
