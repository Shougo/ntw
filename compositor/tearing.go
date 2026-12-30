package compositor

// #include "wlr.h"
// #include <fcntl.h>
// #include <sys/ioctl.h>
// #include <drm/drm.h>
// #include <wlr/backend/drm.h>
//
// #ifndef DRM_CAP_ATOMIC_ASYNC_PAGE_FLIP
// #define DRM_CAP_ATOMIC_ASYNC_PAGE_FLIP 0x15
// #endif
//
// // surface_wants_tearing says whether surface or a subsurface of it, on
// // screen, asked for tearing. Wine draws the game in a subsurface.
// static bool surface_wants_tearing(struct wlr_tearing_control_manager_v1 *mgr,
// 		struct wlr_surface *surface) {
// 	struct wlr_tearing_control_v1 *hint;
// 	wl_list_for_each(hint, &mgr->surface_hints, link) {
// 		if (hint->current == WP_TEARING_CONTROL_V1_PRESENTATION_HINT_ASYNC &&
// 				hint->surface->mapped &&
// 				wlr_surface_get_root_surface(hint->surface) == surface) {
// 			return true;
// 		}
// 	}
// 	return false;
// }
//
// static bool drm_cap(int fd, uint64_t cap) {
// 	struct drm_get_cap c = {.capability = cap};
// 	return ioctl(fd, DRM_IOCTL_GET_CAP, &c) == 0 && c.value == 1;
// }
import "C"

import "os"

// Tearing: a fullscreen game may show a new frame at once, in the middle
// of a screen refresh, instead of waiting for the next one. The picture
// shows a seam where the two frames meet, and the game answers sooner.
//
// It takes three things, as in sway:
//
//   - "output NAME tearing on" allows it on the output (off by default);
//   - the window covers that output: the fullscreen current tab, or a
//     window pinned there;
//   - the window asks for it through wp_tearing_control (a Vulkan game
//     with vsync off), or a rule says "tearing on". The rule is for X11
//     games: xwayland-satellite does not pass on what they ask for.
//     "tearing off" in a rule turns it off whatever the window asks for.
//
// The GPU driver may still refuse a frame, for example while the mouse
// cursor moves, as the cursor cannot change in such a frame. That one
// frame then waits for the refresh, and the next one is tried again.

// tearState is what became of tearing in an output's last frame.
type tearState int

const (
	tearIdle    tearState = iota // not wanted
	tearActive                   // shown at once
	tearRefused                  // wanted, but the driver refused
)

// tearingAllowed says whether "output NAME|* tearing" allows tearing on
// the output named name: its own setting, or else the one for "*".
func tearingAllowed(settings map[string]bool, name string) bool {
	if on, ok := settings[name]; ok {
		return on
	}
	return settings["*"]
}

// setTearing remembers "output target tearing on|off". "*" replaces what
// was set for single outputs.
func (s *Server) setTearing(target string, on bool) {
	if target == "*" || s.outputTearing == nil {
		s.outputTearing = map[string]bool{}
	}
	s.outputTearing[target] = on
}

// covering returns the window that covers o, or nil: one pinned there, or
// the current tab when it is fullscreen.
func (s *Server) covering(o *output) View {
	switch {
	case s.locked:
		return nil
	case o.pinned != nil:
		return o.pinned
	case o == s.primary && s.currentFullscreen():
		v, _ := s.ws.Current().Current()
		return v
	}
	return nil
}

// wantsTearing says whether o's next frame should be shown at once.
func (o *output) wantsTearing() bool {
	if !tearingAllowed(o.s.outputTearing, o.name) || !o.canTear {
		return false
	}
	v := o.s.covering(o)
	return v != nil && v.WantsTearing()
}

// WantsTearing says whether a rule or, without one, the window itself asks
// for tearing.
func (v *xdgView) WantsTearing() bool {
	if v.tearing != nil {
		return *v.tearing
	}
	return bool(C.surface_wants_tearing(v.s.tearingMgr, v.tl.base.surface))
}

// canTear asks the kernel whether the GPU driver can show a frame at
// once. wlroots knows but does not tell, and logs an error for every
// frame that tries in vain. Outputs that are not DRM ones (nested,
// headless) accept such frames and show them as any other.
func canTear(o *C.struct_wlr_output) bool {
	if !C.wlr_output_is_drm(o) {
		return true
	}
	// The same choice as wlroots makes between the two kernel
	// interfaces.
	capability := C.uint64_t(C.DRM_CAP_ATOMIC_ASYNC_PAGE_FLIP)
	if os.Getenv("WLR_DRM_NO_ATOMIC") == "1" {
		capability = C.DRM_CAP_ASYNC_PAGE_FLIP
	}
	return bool(C.drm_cap(C.wlr_backend_get_drm_fd(o.backend), capability))
}

// commitScene draws o's next frame, if anything on it changed.
func (o *output) commitScene() {
	if !o.wantsTearing() {
		o.setTear(tearIdle)
		C.wlr_scene_output_commit(o.scene, nil)
		return
	}
	if !C.wlr_scene_output_needs_frame(o.scene) {
		return
	}
	// wlr_scene_output_commit, with the tearing in between.
	withOutputState(func(state *C.struct_wlr_output_state) {
		if !C.wlr_scene_output_build_state(o.scene, state, nil) {
			return
		}
		state.tearing_page_flip = true
		if C.wlr_output_test_state(o.wlr, state) && C.wlr_output_commit_state(o.wlr, state) {
			o.setTear(tearActive)
			return
		}
		// Refused, in the test or, rarely, only for real: this frame
		// is shown the usual way.
		state.tearing_page_flip = false
		o.setTear(tearRefused)
		C.wlr_output_commit_state(o.wlr, state)
	})
}

func (o *output) setTear(t tearState) {
	if o.tear != t {
		debugf("output %s: tearing %s", o.name, t)
		o.tear = t
	}
}

func (t tearState) String() string {
	return [...]string{"idle", "active", "refused"}[t]
}

// describeTearing is the end of o's line in the list of outputs; "" where
// tearing is not allowed.
func (o *output) describeTearing() string {
	switch {
	case !tearingAllowed(o.s.outputTearing, o.name):
		return ""
	case !o.canTear:
		return " tearing unsupported"
	}
	return " tearing " + o.tear.String()
}
