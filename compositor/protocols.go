package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// Small protocols applications expect, with nothing for ntw to decide:
//
//   - viewporter: scale and crop a surface (video players, browsers);
//   - single-pixel-buffer: a one-color buffer, for backgrounds;
//   - xdg-foreign: a dialog of another process, such as the file chooser
//     the desktop portal opens, gets its parent; it then floats like any
//     dialog.
//
// cursor-shape lets applications set the cursor by name (GTK 4, Qt);
// ntw draws it from the cursor theme, so all applications share one
// theme and size.
func (s *Server) initProtocols() {
	C.wlr_viewporter_create(s.display)
	C.wlr_single_pixel_buffer_manager_v1_create(s.display)
	reg := C.wlr_xdg_foreign_registry_create(s.display)
	C.wlr_xdg_foreign_v1_create(s.display, reg)
	C.wlr_xdg_foreign_v2_create(s.display, reg)

	shapes := C.wlr_cursor_shape_manager_v1_create(s.display, 1)
	s.reqCursorShape = listen(&shapes.events.request_set_shape, func(data unsafe.Pointer) {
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
}
