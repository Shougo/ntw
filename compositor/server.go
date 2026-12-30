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
	"unsafe"

	"github.com/Shougo/ntw/bar"
	"github.com/Shougo/ntw/internal/tabs"
	"github.com/Shougo/ntw/ipc"
)

func init() {
	// wlroots and libwayland are not thread-safe: every call must come from
	// the thread that runs the event loop. init runs on the main goroutine,
	// so this pins the main goroutine to the main OS thread.
	runtime.LockOSThread()
}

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
	// lat measures input latency while "ntwctl latency start" runs.
	lat *latencyLog
	// started is set once the backend has found the outputs there at
	// startup.
	started bool
	// shuttingDown is set by Destroy: nothing is laid out any more.
	shuttingDown bool
	idle         *idle
	constraints  *pointerConstraints
	shortcuts    *shortcutsInhibit

	// outputScales are the scales "output NAME scale" set, by output
	// name or "*", applied again to outputs plugged in later.
	outputScales map[string]float64
	// outputTearing says which outputs may tear, by output name or "*".
	outputTearing map[string]bool
	tearingMgr    *C.struct_wlr_tearing_control_manager_v1
	// preferredPrimary is the output "output NAME primary" chose.
	preferredPrimary string
	// outputMgr serves wlr-output-management (kanshi, wdisplays).
	outputMgr *C.struct_wlr_output_manager_v1
	// movingOutputs is set while outputs are moved one by one (a
	// configuration from outputMgr, the order of the outputs): the
	// windows are placed and outputMgr's clients hear of it once, after
	// the last move.
	movingOutputs bool

	views map[*C.struct_wlr_xdg_toplevel]*xdgView

	// Window lists for other programs (rofi -show window, taskbars).
	toplevelMgr  *C.struct_wlr_foreign_toplevel_manager_v1
	toplevelList *C.struct_wlr_ext_foreign_toplevel_list_v1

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

	ws      tabs.Workspaces[View]
	focused View
	// launches are the programs whose windows "spawn" places.
	launches launches
	// autosave is nil without "session autosave".
	autosave *autosave
	// layerFocus is a layer surface that has the keyboard instead of
	// focused, such as a launcher.
	layerFocus *layerSurface

	mod       uint32 // the modifier "mod" stands for in key bindings
	modLocked bool   // set by -mod; "set mod" is then ignored
	bindings  []binding
	rules     []rule
	// switchBindings are the commands "bindswitch" set, by "lid:on" etc.
	switchBindings map[string][]string
	// switchStates are the switches' states, "on" or "off", by name
	// ("lid"), as last toggled.
	switchStates map[string]string
	// wsNames are the names "workspace N name NAME" gave; "" for none.
	wsNames  [tabs.NumWorkspaces]string
	initPath string

	ipc       *ipc.Server
	ipcSource *C.struct_wl_event_source
	ipcHandle cgo.Handle

	// signals are the listeners on wlroots objects that live as long as
	// the server; Destroy removes them together.
	signals listeners

	socket string
}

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
	// linux-drm-syncobj (explicit sync): a client says which signal of the
	// GPU ends the drawing of a buffer, instead of leaving it to the
	// driver to wait, which NVIDIA's does not do reliably. Both the
	// renderer and the screens must be able to wait for such a signal.
	if fd := C.wlr_renderer_get_drm_fd(s.renderer); fd >= 0 &&
		bool(s.renderer.features.timeline) && bool(s.backend.features.timeline) {
		C.wlr_linux_drm_syncobj_manager_v1_create(s.display, 1, fd)
	}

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

	s.signals.on(&s.backend.events.new_output, func(data unsafe.Pointer) {
		s.handleNewOutput((*C.struct_wlr_output)(data))
	})

	s.xdgShell = C.wlr_xdg_shell_create(s.display, 3)
	s.signals.on(&s.xdgShell.events.new_toplevel, func(data unsafe.Pointer) {
		newXDGView(s, (*C.struct_wlr_xdg_toplevel)(data))
	})
	s.signals.on(&s.xdgShell.events.new_popup, func(data unsafe.Pointer) {
		newXDGPopup(s, (*C.struct_wlr_xdg_popup)(data))
	})

	seatName := C.CString("seat0")
	s.seat = C.wlr_seat_create(s.display, seatName)
	C.free(unsafe.Pointer(seatName))
	s.signals.on(&s.seat.events.request_set_selection, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_request_set_selection_event)(data)
		C.wlr_seat_set_selection(s.seat, ev.source, ev.serial)
	})

	// Primary selection: select to copy, middle click to paste.
	C.wlr_primary_selection_v1_device_manager_create(s.display)
	s.signals.on(&s.seat.events.request_set_primary_selection, func(data unsafe.Pointer) {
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
	s.signals.on(&s.layout.events.change, func(unsafe.Pointer) { s.layoutChanged() })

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
	s.initOutputManagement()
	s.initPointerConstraints()
	s.initShortcutsInhibit()
	s.signals.on(&s.backend.events.new_input, func(data unsafe.Pointer) {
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
	// The backend has found the outputs there at startup; choose among
	// them all, by name, then keep the choice.
	s.started = true
	s.updatePrimary()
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
	s.autosave.stop()
	s.autosave = nil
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

	s.signals.removeAll()

	s.ime.destroy()
	s.destroyDragHover()
	s.idle.destroy()
	s.constraints.destroy()
	s.shortcuts.destroy()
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
			o.scene = nil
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
