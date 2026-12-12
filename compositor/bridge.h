#ifndef NTW_BRIDGE_H
#define NTW_BRIDGE_H

#include <stdint.h>
#include <wayland-server-core.h>

// A wl_listener that forwards notifications to Go.
// handle is a runtime/cgo.Handle that refers to a Go func(unsafe.Pointer).
struct ntw_listener {
	struct wl_listener l;
	uintptr_t handle;
};

void ntw_listener_add(struct wl_signal *sig, struct ntw_listener *nl);
void ntw_listener_remove(struct ntw_listener *nl);

// Watch fd on loop; when it is readable, call the Go func() behind handle.
struct wl_event_source *ntw_event_loop_add_fd(struct wl_event_loop *loop,
	int fd, uintptr_t handle);

// Add a timer to loop; when it fires, call the Go func() behind handle.
// Arm it with wl_event_source_timer_update.
struct wl_event_source *ntw_event_loop_add_timer(struct wl_event_loop *loop,
	uintptr_t handle);

struct wlr_output_configuration_v1;
struct wlr_output_configuration_head_v1;

// Fill heads with up to max heads of cfg; return how many cfg has.
size_t ntw_config_heads(struct wlr_output_configuration_v1 *cfg,
	struct wlr_output_configuration_head_v1 **heads, size_t max);

// Helpers for tests: wlroots owns real signals, so these are only used to
// emit signals from Go test code.
struct wl_signal *ntw_signal_new(void);
void ntw_signal_emit(struct wl_signal *sig, void *data);
void ntw_signal_free(struct wl_signal *sig);

#endif
