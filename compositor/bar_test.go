package compositor

import (
	"slices"
	"strings"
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

func TestParseBarFont(t *testing.T) {
	for _, c := range []struct {
		args []string
		fams []string
		size float64
	}{
		{[]string{"Droid", "Sans", "Mono,", "Noto", "Sans", "Mono", "CJK", "JP", "13"},
			[]string{"Droid Sans Mono", "Noto Sans Mono CJK JP"}, 13},
		// One quoted argument, as from the shell.
		{[]string{"Droid Sans Mono, DejaVu Sans 11.5"}, []string{"Droid Sans Mono", "DejaVu Sans"}, 11.5},
		// The line from a sway config.
		{[]string{"pango:Droid", "Sans", "Mono", "12"}, []string{"Droid Sans Mono"}, 12},
		{[]string{"pango:", "monospace"}, []string{"monospace"}, 0},
		{[]string{"14"}, nil, 14},
		{[]string{"monospace"}, []string{"monospace"}, 0},
		{[]string{",monospace,,"}, []string{"monospace"}, 0},
	} {
		fams, size, err := parseBarFont(c.args)
		if err != nil || !slices.Equal(fams, c.fams) || size != c.size {
			t.Errorf("%q: %q %g %v; want %q %g", c.args, fams, size, err, c.fams, c.size)
		}
	}
	for _, args := range [][]string{{}, {""}, {"pango:"}, {","}, {"mono", "2"}, {"mono", "1e9"}, {"NaN"}} {
		if fams, size, err := parseBarFont(args); err == nil {
			t.Errorf("%q: %q %g, want an error", args, fams, size)
		}
	}
}

func TestBarFontCommand(t *testing.T) {
	if _, err := bar.LoadFont([]string{"DejaVu Sans"}, 12, barDPI); err != nil {
		t.Skip("no font:", err)
	}
	b := &bars{}
	if got := b.barFontReport(); got != "no bar font loaded" {
		t.Errorf("report without font = %q", got)
	}
	// The first font enables bars that had none.
	if err := b.setFont([]string{"DejaVu Sans"}, 0); err != nil {
		t.Fatal(err)
	}
	if b.font == nil || b.font.SizePt() != barSizePt || b.height == 0 {
		t.Fatalf("font %v height %d", b.font, b.height)
	}
	h := b.height
	// Size only keeps the families.
	if err := b.setFont(nil, 24); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b.families(), []string{"DejaVu Sans"}) || b.font.SizePt() != 24 || b.height <= h {
		t.Errorf("families %q size %g height %d (was %d)", b.families(), b.font.SizePt(), b.height, h)
	}
	if r := b.barFontReport(); !strings.HasPrefix(r, "size 24\nDejaVu Sans: ") {
		t.Errorf("report = %q", r)
	}
}

// A family whose file Go cannot parse is left out instead of disabling
// the bars.
func TestBarFontUnreadableFallback(t *testing.T) {
	const wqy = "WenQuanYi Zen Hei Mono"
	f, err := bar.LoadFont([]string{"DejaVu Sans", wqy}, 12, barDPI)
	if err != nil {
		t.Skip("no font:", err)
	}
	if len(f.Matches) != 2 || f.Matches[1].Family != wqy {
		t.Skip(wqy, "not installed")
	}
	if f.Matches[1].Err == nil || !f.Matches[1].Problem() {
		t.Errorf("%v: no error", f.Matches[1])
	}
	if _, err := bar.LoadFont([]string{wqy}, 12, barDPI); err == nil {
		t.Errorf("only an unreadable font: no error")
	}
}
