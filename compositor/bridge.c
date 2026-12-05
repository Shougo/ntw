#include <stdlib.h>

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
