package compositor

import (
	"testing"

	"github.com/Shougo/ntw/bar"
)

func TestBarModeNext(t *testing.T) {
	for _, c := range []struct {
		from barMode
		name string
		want barMode
	}{
		{barDock, "toggle", barHide},
		{barHide, "toggle", barDock},
		{barInvisible, "toggle", barDock},
		{barDock, "invisible", barInvisible},
		{barInvisible, "hide", barHide},
		{barHide, "dock", barDock},
	} {
		got, err := c.from.next(c.name)
		if err != nil || got != c.want {
			t.Errorf("%v.next(%q) = %v, %v; want %v", c.from, c.name, got, err, c.want)
		}
	}
	if m, err := barHide.next("overlay"); err == nil || m != barHide {
		t.Errorf("unknown mode: %v, %v", m, err)
	}
}

func TestBarSpaceAndPeek(t *testing.T) {
	s := &Server{bar: &bars{height: 20}}
	check := func(wantBottom int, wantShown bool) {
		t.Helper()
		if top, bottom := s.barHeights(); top != 20 || bottom != wantBottom {
			t.Errorf("mode %v: heights %d %d, want 20 %d", s.bar.mode, top, bottom, wantBottom)
		}
		if got := s.bar.bottomShown(); got != wantShown {
			t.Errorf("mode %v peek %v: shown %v", s.bar.mode, s.bar.peek, got)
		}
	}
	check(20, true)

	// Hidden: no space, shown only while mod is held, over the window.
	s.bar.mode = barHide
	check(0, false)
	s.modHeld(true)
	check(0, true)
	s.modHeld(false)
	check(0, false)

	s.bar.mode = barInvisible
	s.modHeld(true)
	check(0, false)
}

func TestBarModeCommandErrors(t *testing.T) {
	s := &Server{}
	for _, args := range [][]string{
		{"bar", "mode"},
		{"bar", "mode", "overlay"},
		{"bar", "mode", "dock", "hide"},
	} {
		if _, err := s.runCommand(args); err == nil {
			t.Errorf("%q succeeded", args)
		}
	}
}

func TestBarsSetScale(t *testing.T) {
	f, err := bar.LoadFont(barFonts, barSizePt, barDPI)
	if err != nil {
		t.Skip("no font:", err)
	}
	b := &bars{font: f, scale: 1, height: bar.Height(f)}
	h1 := b.height
	b.setScale(2)
	// Drawn with twice the pixels, the bar keeps about its logical height.
	if b.height < h1-1 || b.height > h1+1 {
		t.Errorf("height at scale 2 = %d, at 1 = %d", b.height, h1)
	}
	if got := bar.Height(b.font); got < 2*h1-2 {
		t.Errorf("image height at scale 2 = %d, want about %d", got, 2*h1)
	}
	if b.px(100) != 200 {
		t.Errorf("px(100) = %d", b.px(100))
	}
	// No font: nothing to scale.
	(&bars{}).setScale(2)
}
