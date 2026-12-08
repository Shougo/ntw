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

func TestListenersRemoveAll(t *testing.T) {
	sig := newTestSignal()
	defer sig.free()

	var ls listeners
	n := 0
	ls.on(sig.c, func(unsafe.Pointer) { n++ })
	early := ls.on(sig.c, func(unsafe.Pointer) { n += 10 })
	ls.on(sig.c, func(unsafe.Pointer) { n += 100 })
	sig.emit(nil)
	if n != 111 {
		t.Fatalf("after one emit n = %d, want 111", n)
	}

	// One taken out early, then the rest together: none is called again,
	// and removing the early one twice is safe.
	early.remove()
	ls.removeAll()
	sig.emit(nil)
	if n != 111 {
		t.Fatalf("after removeAll n = %d, want 111", n)
	}
	if len(ls) != 0 {
		t.Fatalf("set still holds %d listeners", len(ls))
	}
	ls.removeAll() // an empty set too
}

// A listener may empty its own set from its callback, as a destroy
// handler does.
func TestListenersRemoveAllFromCallback(t *testing.T) {
	sig := newTestSignal()
	defer sig.free()

	var ls listeners
	n := 0
	ls.on(sig.c, func(unsafe.Pointer) { n++ })
	ls.on(sig.c, func(unsafe.Pointer) {
		n++
		ls.removeAll()
	})
	sig.emit(nil)
	sig.emit(nil)
	if n != 2 {
		t.Fatalf("n = %d, want 2", n)
	}
}
