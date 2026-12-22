package doorbell

import (
	"syscall"
	"testing"
)

// ringing says whether an event loop watching b would wake up.
func ringing(t *testing.T, b *Bell) bool {
	t.Helper()
	var set syscall.FdSet
	fd := b.FD()
	set.Bits[fd/64] |= 1 << (fd % 64)
	n, err := syscall.Select(fd+1, &set, nil, nil, &syscall.Timeval{})
	if err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestBell(t *testing.T) {
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if ringing(t, b) {
		t.Error("a new bell rings")
	}
	// More rings than the pipe holds must not block.
	for range 100_000 {
		b.Ring()
	}
	if !ringing(t, b) {
		t.Error("silent after Ring")
	}
	b.Quiet()
	if ringing(t, b) {
		t.Error("still rings after Quiet")
	}
	b.Ring()
	if !ringing(t, b) {
		t.Error("silent after the second Ring")
	}
}

// A goroutine may ring after Close; the byte must not end up in a file that
// got the fd's number since.
func TestRingAfterClose(t *testing.T) {
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	b.Close()
	// The kernel hands out the lowest free numbers: the same two.
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.w != b.w {
		t.Skipf("fd %d was not reused (got %d)", b.w, c.w)
	}
	b.Ring()
	if ringing(t, c) {
		t.Error("the closed bell rang another one")
	}
}
