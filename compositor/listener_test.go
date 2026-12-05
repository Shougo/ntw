package compositor

import (
	"testing"
	"unsafe"
)

func TestListenCallsFunc(t *testing.T) {
	sig := newTestSignal()
	defer sig.free()

	var got []unsafe.Pointer
	l := listen(sig.c, func(data unsafe.Pointer) { got = append(got, data) })
	defer l.remove()

	var x int
	marker := unsafe.Pointer(&x)
	sig.emit(marker)
	sig.emit(nil)

	if len(got) != 2 || got[0] != marker || got[1] != nil {
		t.Fatalf("got %v, want [%v <nil>]", got, marker)
	}
}

func TestRemoveStopsCalls(t *testing.T) {
	sig := newTestSignal()
	defer sig.free()

	n := 0
	l := listen(sig.c, func(unsafe.Pointer) { n++ })
	sig.emit(nil)
	l.remove()
	sig.emit(nil)
	l.remove() // second call must be safe

	if n != 1 {
		t.Fatalf("called %d times, want 1", n)
	}
}

func TestMultipleListeners(t *testing.T) {
	sig := newTestSignal()
	defer sig.free()

	var order []string
	a := listen(sig.c, func(unsafe.Pointer) { order = append(order, "a") })
	b := listen(sig.c, func(unsafe.Pointer) { order = append(order, "b") })
	sig.emit(nil)
	a.remove()
	sig.emit(nil)
	b.remove()

	want := []string{"a", "b", "b"}
	if len(order) != len(want) {
		t.Fatalf("got %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("got %v, want %v", order, want)
		}
	}
}
