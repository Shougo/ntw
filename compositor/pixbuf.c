#include <stdlib.h>

#include <drm_fourcc.h>
#include <wlr/interfaces/wlr_buffer.h>

#include "pixbuf.h"

struct ntw_pixbuf {
	struct wlr_buffer base;
	void *data;
	size_t stride;
};

static void pixbuf_destroy(struct wlr_buffer *wlr_buffer) {
	struct ntw_pixbuf *buf = wl_container_of(wlr_buffer, buf, base);
	wlr_buffer_finish(wlr_buffer);
	free(buf->data);
	free(buf);
}

static bool pixbuf_begin_data_ptr_access(struct wlr_buffer *wlr_buffer,
		uint32_t flags, void **data, uint32_t *format, size_t *stride) {
	struct ntw_pixbuf *buf = wl_container_of(wlr_buffer, buf, base);
	if (flags & WLR_BUFFER_DATA_PTR_ACCESS_WRITE) {
		return false; // read-only: the renderer only uploads it
	}
	*data = buf->data;
	*format = DRM_FORMAT_ABGR8888;
	*stride = buf->stride;
	return true;
}

static void pixbuf_end_data_ptr_access(struct wlr_buffer *wlr_buffer) {
	// Nothing to do: the pixels live in plain memory.
}

static const struct wlr_buffer_impl pixbuf_impl = {
	.destroy = pixbuf_destroy,
	.begin_data_ptr_access = pixbuf_begin_data_ptr_access,
	.end_data_ptr_access = pixbuf_end_data_ptr_access,
};

struct wlr_buffer *ntw_pixbuf_create(int width, int height, size_t stride,
		void *data) {
	struct ntw_pixbuf *buf = calloc(1, sizeof(*buf));
	if (buf == NULL) {
		free(data);
		return NULL;
	}
	wlr_buffer_init(&buf->base, &pixbuf_impl, width, height);
	buf->data = data;
	buf->stride = stride;
	return &buf->base;
}
