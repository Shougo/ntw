package compositor

import (
	"strings"
	"testing"
)

func TestTearingAllowed(t *testing.T) {
	s := &Server{}
	if tearingAllowed(s.outputTearing, "eDP-1") {
		t.Error("allowed by default")
	}
	s.setTearing("*", true)
	s.setTearing("eDP-1", false)
	if tearingAllowed(s.outputTearing, "eDP-1") || !tearingAllowed(s.outputTearing, "HDMI-A-1") {
		t.Errorf("eDP-1 off, the others on: %v", s.outputTearing)
	}
	// "*" is every output, also one set before.
	s.setTearing("*", true)
	if !tearingAllowed(s.outputTearing, "eDP-1") {
		t.Error("* did not reach eDP-1")
	}
}

func TestHeadlessTearing(t *testing.T) {
	s, out := newHeadlessServer(t, 2)
	left, right := outputNamed(t, s, out[0]), outputNamed(t, s, out[1])
	want := func(when string, l, r bool) {
		t.Helper()
		if left.wantsTearing() != l || right.wantsTearing() != r {
			t.Errorf("%s: tearing %v, %v; want %v, %v", when,
				left.wantsTearing(), right.wantsTearing(), l, r)
		}
	}
	game := &testView{title: "game", tearing: true}
	s.addView(game, 0)
	run(t, s, "fullscreen", "enable")
	want("not allowed", false, false)
	if l := run(t, s, "output"); strings.Contains(l, "tearing") {
		t.Errorf("listed though not allowed:\n%s", l)
	}

	run(t, s, "output", "*", "tearing", "on")
	want("allowed", true, false)
	left.commitScene()
	right.commitScene()
	if left.tear != tearActive || right.tear != tearIdle {
		t.Errorf("after a frame: %s, %s", left.tear, right.tear)
	}
	if l := run(t, s, "output"); !strings.Contains(l, "primary tearing active") {
		t.Errorf("not listed as active:\n%s", l)
	}

	s.setLocked(true)
	want("locked", false, false)
	s.setLocked(false)

	run(t, s, "fullscreen", "disable")
	want("not fullscreen", false, false)
	left.commitScene()
	if left.tear != tearIdle {
		t.Errorf("not fullscreen, after a frame: %s", left.tear)
	}

	// Pinned to the other output: that one tears.
	s.pin(game, right)
	want("pinned", false, true)
	run(t, s, "output", right.name, "tearing", "off")
	want("turned off there", false, false)

	// A window that does not ask for it.
	s.unpin(right)
	game.tearing = false
	run(t, s, "fullscreen", "enable")
	want("not asked for", false, false)
}
