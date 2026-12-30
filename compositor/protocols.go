package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// Small protocols applications expect, with nothing for ntw to decide:
//
//   - viewporter: scale and crop a surface (video players, browsers);
//   - fractional-scale: on an output scaled by 1.25, applications draw at
//     that scale instead of 2 scaled down, so text stays sharp;
//   - single-pixel-buffer: a one-color buffer, for backgrounds;
//   - xdg-foreign: a dialog of another process, such as the file chooser
//     the desktop portal opens, gets its parent; it then floats like any
//     dialog.
//
// gamma-control lets wlsunset and gammastep change the color temperature;
// the scene applies their ramps when it draws each output, and reports
// failure to the client where the output cannot take one (a nested ntw).
//
// cursor-shape lets applications set the cursor by name (GTK 4, Qt);
// ntw draws it from the cursor theme, so all applications share one
// theme and size.
func (s *Server) initProtocols() {
	C.wlr_viewporter_create(s.display)
	// The scene tells each surface the scale of the outputs it is on.
	C.wlr_fractional_scale_manager_v1_create(s.display, 1)
	C.wlr_single_pixel_buffer_manager_v1_create(s.display)
	reg := C.wlr_xdg_foreign_registry_create(s.display)
	C.wlr_xdg_foreign_v1_create(s.display, reg)
	C.wlr_xdg_foreign_v2_create(s.display, reg)
	C.wlr_scene_set_gamma_control_manager_v1(s.scene,
		C.wlr_gamma_control_manager_v1_create(s.display))

	shapes := C.wlr_cursor_shape_manager_v1_create(s.display, 1)
	s.signals.on(&shapes.events.request_set_shape, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_cursor_shape_manager_v1_request_set_shape_event)(data)
		c := s.cursor
		// As with a cursor surface: only the client under the pointer,
		// and not while ntw shows its own cursor for a move or resize.
		if c == nil || ev.device_type != C.WLR_CURSOR_SHAPE_MANAGER_V1_DEVICE_TYPE_POINTER ||
			s.seat.pointer_state.focused_client != ev.seat_client || c.mode != grabNone {
			return
		}
		C.wlr_cursor_set_xcursor(c.wlr, c.xcmgr, C.wlr_cursor_shape_v1_name(ev.shape))
		c.image = ""
	})

	s.tearingMgr = C.wlr_tearing_control_manager_v1_create(s.display, 1)

	s.toplevelMgr = C.wlr_foreign_toplevel_manager_v1_create(s.display)
	s.toplevelList = C.wlr_ext_foreign_toplevel_list_v1_create(s.display, 1)
}
