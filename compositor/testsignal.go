package compositor

// #include "bridge.h"
import "C"

import "unsafe"

// testSignal is a wl_signal owned by Go code. cgo cannot be used in _test.go
// files, so tests reach C through these helpers.
type testSignal struct {
	c *C.struct_wl_signal
}

func newTestSignal() *testSignal {
	return &testSignal{c: C.ntw_signal_new()}
}

func (s *testSignal) emit(data unsafe.Pointer) {
	C.ntw_signal_emit(s.c, data)
}

func (s *testSignal) free() {
	C.ntw_signal_free(s.c)
	s.c = nil
}
