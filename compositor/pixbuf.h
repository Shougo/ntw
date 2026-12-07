#ifndef NTW_PIXBUF_H
#define NTW_PIXBUF_H

#include <stddef.h>
#include <stdint.h>

struct wlr_buffer;

// ntw_pixbuf_create wraps CPU pixels in a wlr_buffer, so an image drawn in
// Go can be shown with wlr_scene_buffer. data must be in
// DRM_FORMAT_ABGR8888, which is the byte order of Go's image.RGBA
// (R, G, B, A), with premultiplied alpha, which image.RGBA also uses.
// The buffer takes ownership of data and frees it with free().
struct wlr_buffer *ntw_pixbuf_create(int width, int height, size_t stride,
	void *data);

#endif
