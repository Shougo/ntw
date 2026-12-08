package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// Windows are drawn without their own title bars, as in sway: the tab bar
// shows the titles. Two protocols ask clients for that:
//
//   - xdg-decoration: the standard one (Qt, foot, alacritty, Firefox).
//   - KDE server-decoration: older, still the one GTK apps such as ghostty
//     use. Its default mode is enough; it needs no per-window handling.
func (s *Server) initDecorations() {
	kde := C.wlr_server_decoration_manager_create(s.display)
	C.wlr_server_decoration_manager_set_default_mode(kde,
		C.WLR_SERVER_DECORATION_MANAGER_MODE_SERVER)

	mgr := C.wlr_xdg_decoration_manager_v1_create(s.display)
	s.newDecoration = listen(&mgr.events.new_toplevel_decoration, func(data unsafe.Pointer) {
		newDecoration((*C.struct_wlr_xdg_toplevel_decoration_v1)(data))
	})
}

// decoration answers one window's xdg-decoration object: whatever mode the
// client asks for, the answer is server side.
type decoration struct {
	d                    *C.struct_wlr_xdg_toplevel_decoration_v1
	requestMode, destroy *listener
	commit               *listener
}

func newDecoration(d *C.struct_wlr_xdg_toplevel_decoration_v1) {
	dec := &decoration{d: d}
	dec.requestMode = listen(&d.events.request_mode, func(unsafe.Pointer) { dec.set() })
	// A mode may only be sent once the window has had its first commit.
	// Until then, wait for that commit.
	dec.commit = listen(&d.toplevel.base.surface.events.commit, func(unsafe.Pointer) {
		if dec.d.toplevel.base.initialized {
			dec.set()
			dec.commit.remove()
		}
	})
	dec.destroy = listen(&d.events.destroy, func(unsafe.Pointer) {
		dec.requestMode.remove()
		dec.commit.remove()
		dec.destroy.remove()
	})
	dec.set()
}

func (dec *decoration) set() {
	if dec.d.toplevel.base.initialized {
		C.wlr_xdg_toplevel_decoration_v1_set_mode(dec.d,
			C.WLR_XDG_TOPLEVEL_DECORATION_V1_MODE_SERVER_SIDE)
	}
}
