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

// Helpers for tests: wlroots owns real signals, so these are only used to
// emit signals from Go test code.
struct wl_signal *ntw_signal_new(void);
void ntw_signal_emit(struct wl_signal *sig, void *data);
void ntw_signal_free(struct wl_signal *sig);

#endif
