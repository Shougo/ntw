package compositor

// #cgo pkg-config: wayland-server
// #include <stdlib.h>
// #include "bridge.h"
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

// listener connects a wl_signal to a Go function.
//
// The C struct is allocated with C.calloc because the signal keeps a pointer
// to it; cgo forbids C from retaining pointers to Go memory.
type listener struct {
	c *C.struct_ntw_listener
}

//export ntwNotify
func ntwNotify(h C.uintptr_t, data unsafe.Pointer) {
	cgo.Handle(h).Value().(func(unsafe.Pointer))(data)
}

//export ntwFdReady
func ntwFdReady(h C.uintptr_t) {
	cgo.Handle(h).Value().(func())()
}

// listen calls fn every time sig is emitted, until remove is called.
func listen(sig *C.struct_wl_signal, fn func(data unsafe.Pointer)) *listener {
	nl := (*C.struct_ntw_listener)(C.calloc(1, C.sizeof_struct_ntw_listener))
	nl.handle = C.uintptr_t(cgo.NewHandle(fn))
	C.ntw_listener_add(sig, nl)
	return &listener{c: nl}
}

// remove disconnects the listener and frees it. Calling it twice is a no-op.
//
// Every listener must be removed before the object owning the signal is
// destroyed; otherwise the signal list points to freed memory.
func (l *listener) remove() {
	if l == nil || l.c == nil {
		return
	}
	C.ntw_listener_remove(l.c)
	cgo.Handle(l.c.handle).Delete()
	C.free(unsafe.Pointer(l.c))
	l.c = nil
}

// listeners is a set of listeners removed together, for an object whose
// signals it follows: register with on, remove them all with removeAll.
// A listener taken out of the set early with its own remove is skipped,
// as remove is a no-op the second time.
type listeners []*listener

// on is listen, with the listener added to the set.
func (ls *listeners) on(sig *C.struct_wl_signal, fn func(data unsafe.Pointer)) *listener {
	l := listen(sig, fn)
	*ls = append(*ls, l)
	return l
}

// removeAll removes every listener of the set, newest first.
func (ls *listeners) removeAll() {
	for i := len(*ls) - 1; i >= 0; i-- {
		(*ls)[i].remove()
	}
	*ls = nil
}
