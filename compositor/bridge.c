#include <stdlib.h>

#include <wlr/types/wlr_output_management_v1.h>

#include "bridge.h"
#include "_cgo_export.h"

static void ntw_notify(struct wl_listener *l, void *data) {
	struct ntw_listener *nl = wl_container_of(l, nl, l);
	ntwNotify(nl->handle, data);
}

void ntw_listener_add(struct wl_signal *sig, struct ntw_listener *nl) {
	nl->l.notify = ntw_notify;
	wl_signal_add(sig, &nl->l);
}

void ntw_listener_remove(struct ntw_listener *nl) {
	wl_list_remove(&nl->l.link);
}

static int ntw_fd_ready(int fd, uint32_t mask, void *data) {
	ntwFdReady((uintptr_t)data);
	return 0;
}

static int ntw_timer_fired(void *data) {
	ntwFdReady((uintptr_t)data);
	return 0;
}

struct wl_event_source *ntw_event_loop_add_timer(struct wl_event_loop *loop,
		uintptr_t handle) {
	return wl_event_loop_add_timer(loop, ntw_timer_fired, (void *)handle);
}

struct wl_event_source *ntw_event_loop_add_fd(struct wl_event_loop *loop,
		int fd, uintptr_t handle) {
	return wl_event_loop_add_fd(loop, fd, WL_EVENT_READABLE, ntw_fd_ready,
		(void *)handle);
}

struct wl_signal *ntw_signal_new(void) {
	struct wl_signal *sig = calloc(1, sizeof(*sig));
	if (sig != NULL) {
		wl_signal_init(sig);
	}
	return sig;
}

void ntw_signal_emit(struct wl_signal *sig, void *data) {
	wl_signal_emit(sig, data);
}

void ntw_signal_free(struct wl_signal *sig) {
	free(sig);
}

size_t ntw_config_heads(struct wlr_output_configuration_v1 *cfg,
		struct wlr_output_configuration_head_v1 **heads, size_t max) {
	size_t n = 0;
	struct wlr_output_configuration_head_v1 *head;
	wl_list_for_each(head, &cfg->heads, link) {
		if (n < max) {
			heads[n] = head;
		}
		n++;
	}
	return n;
}
