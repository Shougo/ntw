package compositor

// #include "wlr.h"
//
// static void grab_enter(struct wlr_seat_keyboard_grab *g, struct wlr_surface *s,
// 	const uint32_t *k, size_t n, const struct wlr_keyboard_modifiers *m) {}
// static void grab_clear(struct wlr_seat_keyboard_grab *g) {}
// static void grab_key(struct wlr_seat_keyboard_grab *g, uint32_t t, uint32_t k, uint32_t st) {}
// static void grab_mods(struct wlr_seat_keyboard_grab *g, const struct wlr_keyboard_modifiers *m) {}
// static const struct wlr_keyboard_grab_interface grab_impl = {
// 	.enter = grab_enter, .clear_focus = grab_clear, .key = grab_key, .modifiers = grab_mods,
// };
// static struct wlr_seat_keyboard_grab test_grab = {.interface = &grab_impl};
// static void start_test_grab(struct wlr_seat *seat) {
// 	wlr_seat_keyboard_start_grab(seat, &test_grab);
// }
import "C"

// Helpers for tests, which cannot use cgo themselves.

// startTestGrab grabs the keyboard as an open menu does.
func (s *Server) startTestGrab() { C.start_test_grab(s.seat) }

// keyboardGrabbed says whether a menu or the like has the keyboard.
func (s *Server) keyboardGrabbed() bool { return bool(C.wlr_seat_keyboard_has_grab(s.seat)) }
