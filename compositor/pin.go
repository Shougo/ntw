package compositor

// #include "wlr.h"
import "C"

// A window can ask to go fullscreen on a given output, as
// "wl-mirror --fullscreen-output HDMI-A-1" does to mirror the laptop
// screen on a projector. On an output other than the primary one, ntw
// pins it there: it leaves the tabs and covers that output. It joins the
// tabs again, as the current tab, when it leaves fullscreen, or when its
// output goes away, is disabled or becomes the primary one.

// pinTarget returns the output a fullscreen request for wlrOut pins a
// window to, or nil when the window should go fullscreen among the tabs.
func (s *Server) pinTarget(wlrOut *C.struct_wlr_output) *output {
	if wlrOut == nil {
		return nil
	}
	o := s.outputs[wlrOut]
	if o == nil || o == s.primary || o.disabled {
		return nil
	}
	return o
}

// pin shows v fullscreen on o, apart from the tabs.
func (s *Server) pin(v View, o *output) {
	if p := s.pinnedOutput(v); p == o {
		return
	} else if p != nil {
		p.pinned = nil
	}
	s.unpin(o) // one window per output
	if v.Floating() {
		v.SetFloating(false, 0, 0)
	}
	s.ws.remove(v)
	o.pinned = v
	debugf("pin: app_id=%q on %s", v.AppID(), C.GoString(o.wlr.name))
	v.SetFullscreen(true)
	s.placePinned(o)
	s.showCurrent()
}

// unpin returns the window pinned to o, if any, to the tabs: the current
// tab of the workspace shown, no longer fullscreen.
func (s *Server) unpin(o *output) {
	v := o.pinned
	if v == nil {
		return
	}
	o.pinned = nil
	debugf("unpin: app_id=%q", v.AppID())
	v.SetFullscreen(false)
	s.ws.add(v)
	s.arrange()
}

// pinnedOutput returns the output v is pinned to, or nil.
func (s *Server) pinnedOutput(v View) *output {
	for _, o := range s.outputs {
		if o.pinned == v {
			return o
		}
	}
	return nil
}

// placePinned sizes o's pinned window to the output and shows it.
func (s *Server) placePinned(o *output) {
	v := o.pinned
	if v == nil {
		return
	}
	x, y, w, h := o.box()
	v.Configure(x, y, w, h)
	v.SetVisible(true)
}
