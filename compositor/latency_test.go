package compositor

import (
	"strings"
	"testing"
	"time"
	"unsafe"
)

type nopCloser struct{ strings.Builder }

func (*nopCloser) Close() error { return nil }

// fakeClock returns a clock that advances only when told to.
func fakeClock() (now func() time.Time, advance func(ms int)) {
	t := time.Unix(1000, 0)
	return func() time.Time { return t }, func(ms int) { t = t.Add(time.Duration(ms) * time.Millisecond) }
}

func lines(b *nopCloser) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		if !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

func TestLatencyOnePress(t *testing.T) {
	var b nopCloser
	l := newLatencyLog(&b)
	now, advance := fakeClock()
	l.now = now
	a, other := unsafe.Pointer(new(int)), unsafe.Pointer(new(int))

	l.key(a, "direct")
	advance(3)
	l.commit(other, "other") // another window: not the answer
	advance(2)
	l.commit(a, "dtty")
	advance(4)
	l.outputCommitted(7)
	advance(1)
	l.present(6, true) // an older frame
	advance(9)
	l.present(7, true)
	got := lines(&b)
	want := "dtty\tdirect\t5.000\t9.000\t19.000"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLatencyPresentBeforeCommitReturns(t *testing.T) {
	var b nopCloser
	l := newLatencyLog(&b)
	now, advance := fakeClock()
	l.now = now
	a := unsafe.Pointer(new(int))
	l.key(a, "ime")
	advance(2)
	l.commit(a, "foot")
	advance(1)
	l.present(3, true) // sent from within the output commit
	l.outputCommitted(3)
	got := lines(&b)
	if len(got) != 1 || got[0] != "foot\time\t2.000\t3.000\t3.000" {
		t.Fatalf("got %q", got)
	}
}

func TestLatencyDropsUnanswered(t *testing.T) {
	var b nopCloser
	l := newLatencyLog(&b)
	now, advance := fakeClock()
	l.now = now
	a := unsafe.Pointer(new(int))
	l.key(a, "direct")
	advance(1500)
	l.key(a, "direct") // expires the first
	advance(1)
	l.commit(a, "x")
	l.outputCommitted(1)
	l.present(1, false) // dropped frame
	if msg, _ := l.close(); msg != "0 presses measured, 2 without an answer" {
		t.Fatalf("close: %q", msg)
	}
}
