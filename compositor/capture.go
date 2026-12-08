package compositor

// #include "wlr.h"
import "C"

// Screen capture, for grim (screenshots), wl-mirror (mirroring an output
// to another window), wf-recorder and the like:
//
//   - ext-image-copy-capture with output capture sources: the current
//     protocol, which newer grim prefers;
//   - wlr-screencopy: the older one most tools still use;
//   - wlr-export-dmabuf: zero-copy frames, used by wl-mirror;
//   - xdg-output: output names and logical sizes, which these tools need
//     to pick an output.
//
// Any client can capture the screen, as in sway; ntw has no permission
// prompt.
func (s *Server) initCapture() {
	C.wlr_ext_image_copy_capture_manager_v1_create(s.display, 1)
	C.wlr_ext_output_image_capture_source_manager_v1_create(s.display, 1)
	C.wlr_screencopy_manager_v1_create(s.display)
	C.wlr_export_dmabuf_manager_v1_create(s.display)
	C.wlr_xdg_output_manager_v1_create(s.display, s.layout)
}
