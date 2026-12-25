package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// Drag and drop between windows. A client asks to start a drag when the
// user drags something (a file, a tab, selected text); ntw lets it if the
// pointer button that began it is still held on the client's surface,
// then draws the drag icon under the pointer until the drop. wlroots
// starts no drag on its own.
func (s *Server) initDragAndDrop() {
	s.signals.on(&s.seat.events.request_start_drag, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_seat_request_start_drag_event)(data)
		if C.wlr_seat_validate_pointer_grab_serial(s.seat, ev.origin, ev.serial) {
			C.wlr_seat_start_pointer_drag(s.seat, ev.drag, ev.serial)
			return
		}
		debugf("drag refused: no matching button press")
		if ev.drag.source != nil {
			C.wlr_data_source_destroy(ev.drag.source)
		}
	})
	s.signals.on(&s.seat.events.start_drag, func(data unsafe.Pointer) {
		drag := (*C.struct_wlr_drag)(data)
		// A drag that ended without moving afterwards left its target.
		s.hoverTarget = barTarget{}
		var end *listener
		end = listen(&drag.events.destroy, func(unsafe.Pointer) {
			end.remove()
			// No window gets the keyboard during a drag: give it to the
			// one that has the focus now, as the drag may have switched
			// tabs.
			if !s.shuttingDown {
				s.refocusKeyboard()
			}
		})
		if drag.icon == nil {
			return
		}
		// The scene tree goes away with the icon.
		s.dragIcon = C.wlr_scene_drag_icon_create(s.dragTree, drag.icon)
		s.moveDragIcon()
		var destroy *listener
		destroy = listen(&drag.icon.events.destroy, func(unsafe.Pointer) {
			destroy.remove()
			s.dragIcon = nil
		})
	})
}

// moveDragIcon puts the drag icon at the pointer.
func (s *Server) moveDragIcon() {
	if s.dragIcon == nil || s.cursor == nil {
		return
	}
	C.wlr_scene_node_set_position(&s.dragIcon.node, C.int(s.cursor.wlr.x), C.int(s.cursor.wlr.y))
}

// dragging says whether a drag and drop is in progress.
func (s *Server) dragging() bool { return s.seat != nil && s.seat.drag != nil }
