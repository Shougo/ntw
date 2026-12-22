package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// Other programs list the windows through two protocols:
//
//   - wlr-foreign-toplevel-management: rofi -show window, waybar's
//     taskbar. A client may also ask to activate, close or fullscreen a
//     window; ntw does so as if the user had asked.
//   - ext-foreign-toplevel-list: the newer, read-only list.
//
// A window is listed while it is mapped.

// listedToplevel is one window's entries in the two lists. The zero
// value is a window that is not listed.
type listedToplevel struct {
	wlr  *C.struct_wlr_foreign_toplevel_handle_v1
	ext  *C.struct_wlr_ext_foreign_toplevel_handle_v1
	sigs listeners
}

// add lists v. It does nothing when v is already listed.
func (l *listedToplevel) add(v *xdgView) {
	s := v.s
	if l.wlr != nil || l.ext != nil {
		return
	}
	if s.toplevelMgr != nil {
		h := C.wlr_foreign_toplevel_handle_v1_create(s.toplevelMgr)
		if h != nil {
			l.wlr = h
			l.sigs.on(&h.events.request_activate, func(unsafe.Pointer) {
				// As xdg-activation: only a window in a tab or
				// floating on a workspace (not one pinned to an
				// output) is brought to the front.
				if s.ws.Contains(v) {
					s.focusView(v)
				}
			})
			l.sigs.on(&h.events.request_close, func(unsafe.Pointer) {
				v.Close()
			})
			l.sigs.on(&h.events.request_fullscreen, func(data unsafe.Pointer) {
				ev := (*C.struct_wlr_foreign_toplevel_handle_v1_fullscreen_event)(data)
				if bool(ev.fullscreen) != v.Fullscreen() {
					s.requestFullscreen(v, bool(ev.fullscreen), nil)
				}
			})
			C.wlr_foreign_toplevel_handle_v1_set_activated(h, C.bool(v.active))
			C.wlr_foreign_toplevel_handle_v1_set_fullscreen(h, C.bool(v.fullscreen))
		}
	}
	if s.toplevelList != nil {
		var st C.struct_wlr_ext_foreign_toplevel_handle_v1_state
		l.ext = C.wlr_ext_foreign_toplevel_handle_v1_create(s.toplevelList, &st)
	}
	l.update(v)
}

// update sends v's title and app_id.
func (l *listedToplevel) update(v *xdgView) {
	title, appID := v.tl.title, v.tl.app_id
	if l.wlr != nil {
		if title != nil {
			C.wlr_foreign_toplevel_handle_v1_set_title(l.wlr, title)
		}
		if appID != nil {
			C.wlr_foreign_toplevel_handle_v1_set_app_id(l.wlr, appID)
		}
	}
	if l.ext != nil {
		// wlroots copies the strings.
		st := C.struct_wlr_ext_foreign_toplevel_handle_v1_state{title: title, app_id: appID}
		C.wlr_ext_foreign_toplevel_handle_v1_update_state(l.ext, &st)
	}
}

func (l *listedToplevel) setActivated(on bool) {
	if l.wlr != nil {
		C.wlr_foreign_toplevel_handle_v1_set_activated(l.wlr, C.bool(on))
	}
}

func (l *listedToplevel) setFullscreen(on bool) {
	if l.wlr != nil {
		C.wlr_foreign_toplevel_handle_v1_set_fullscreen(l.wlr, C.bool(on))
	}
}

// remove takes the window off both lists; clients are told it closed.
func (l *listedToplevel) remove() {
	// wlroots requires the listeners gone before the handle is destroyed.
	l.sigs.removeAll()
	if l.wlr != nil {
		C.wlr_foreign_toplevel_handle_v1_destroy(l.wlr)
		l.wlr = nil
	}
	if l.ext != nil {
		C.wlr_ext_foreign_toplevel_handle_v1_destroy(l.ext)
		l.ext = nil
	}
}
