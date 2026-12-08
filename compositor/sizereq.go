package compositor

// sizeRequest remembers the size a window was last asked for, so the
// same request is not sent again. The zero value has sent nothing.
type sizeRequest struct {
	sent bool
	w, h int
}

// need reports whether a request for w×h has to be sent, and records it.
func (r *sizeRequest) need(w, h int) bool {
	if r.sent && r.w == w && r.h == h {
		return false
	}
	*r = sizeRequest{true, w, h}
	return true
}
