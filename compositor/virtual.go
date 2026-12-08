package compositor

// #include "wlr.h"
import "C"

import "unsafe"

// Virtual keyboards and pointers are input devices made by clients: wtype
// and ydotool-like tools, remote desktop servers, on-screen keyboards, and
// input methods such as fcitx5, which sends back the keys it does not
// use. They are added like real devices, so key bindings apply to them as
// in sway. A virtual keyboard keeps the keymap its client gives it.
func (s *Server) initVirtualInput() {
	kbm := C.wlr_virtual_keyboard_manager_v1_create(s.display)
	s.newVirtualKeyboard = listen(&kbm.events.new_virtual_keyboard, func(data unsafe.Pointer) {
		vk := (*C.struct_wlr_virtual_keyboard_v1)(data)
		s.handleNewInput(&vk.keyboard.base)
	})
	pm := C.wlr_virtual_pointer_manager_v1_create(s.display)
	s.newVirtualPointer = listen(&pm.events.new_virtual_pointer, func(data unsafe.Pointer) {
		ev := (*C.struct_wlr_virtual_pointer_v1_new_pointer_event)(data)
		s.handleNewInput(&ev.new_pointer.pointer.base)
	})
}
