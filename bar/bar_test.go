package bar

import (
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func testFont(t *testing.T) *Font {
	t.Helper()
	f, err := NewFont([][]byte{gomono.TTF, goregular.TTF}, []int{0, 0}, 12, 96)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func rgba(c color.Color) color.RGBA {
	return color.RGBAModel.Convert(c).(color.RGBA)
}

func TestRenderSize(t *testing.T) {
	f := testFont(t)
	img := Render(300, nil, f, DefaultStyle)
	if got, want := img.Bounds(), image.Rect(0, 0, 300, Height(f)); got != want {
		t.Fatalf("bounds = %v, want %v", got, want)
	}
	if h := Height(f); h < 16 || h > 30 {
		t.Fatalf("height = %d for a 12pt font at 96 dpi", h)
	}
}

func TestRenderTabColors(t *testing.T) {
	f := testFont(t)
	tabs := []Tab{{Title: "a"}, {Title: "b", Focused: true}, {Title: "c"}}
	img := Render(300, tabs, f, DefaultStyle)

	// The bottom-right pixel of each tab is background, never text.
	y := img.Bounds().Max.Y - 1
	for i, want := range []color.Color{
		DefaultStyle.Unfocused.Background,
		DefaultStyle.Focused.Background,
		DefaultStyle.Unfocused.Background,
	} {
		x := 300*(i+1)/3 - 1
		if got := img.RGBAAt(x, y); got != rgba(want) {
			t.Errorf("tab %d at (%d,%d) = %v, want %v", i, x, y, got, rgba(want))
		}
	}
}

func TestRenderDrawsTextInsideItsTab(t *testing.T) {
	f := testFont(t)
	tabs := []Tab{{Title: "WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW", Focused: true}, {Title: ""}}
	img := Render(200, tabs, f, DefaultStyle)

	textColor := rgba(DefaultStyle.Focused.Text)
	bg2 := rgba(DefaultStyle.Unfocused.Background)
	found := false
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < 100; x++ {
			if img.RGBAAt(x, y) == textColor {
				found = true
			}
		}
		// The long title must not spill into the second, empty tab.
		for x := 100; x < 200; x++ {
			if got := img.RGBAAt(x, y); got != bg2 {
				t.Fatalf("second tab pixel (%d,%d) = %v, want background %v", x, y, got, bg2)
			}
		}
	}
	if !found {
		t.Fatal("no text pixels in the first tab")
	}
}

func TestFaceForFallsBack(t *testing.T) {
	f := testFont(t)
	// Neither Go font has this CJK character: the first face is used and
	// drawing must not panic.
	if f.faceFor('あ') != f.faces[0].Face {
		t.Fatal("missing glyph should use the first face")
	}
	Render(100, []Tab{{Title: "端末 ☻ ⚡"}}, f, DefaultStyle)
}

func TestRenderStatusButtons(t *testing.T) {
	f := testFont(t)
	wss := []Workspace{{Name: "1", Focused: true}, {Name: "2"}}
	img := RenderStatus(400, wss, nil, f, DefaultStatusStyle)
	if got, want := img.Bounds(), image.Rect(0, 0, 400, Height(f)); got != want {
		t.Fatalf("bounds = %v, want %v", got, want)
	}

	w1 := TextWidth("1", f) + 2*buttonPadding + 2
	mid := Height(f) / 2
	// Border pixel at the left edge of the first (focused) button.
	if got, want := img.RGBAAt(0, mid), rgba(DefaultStatusStyle.Focused.Border); got != want {
		t.Errorf("first button border = %v, want %v", got, want)
	}
	// Inside the second (inactive) button, next to its left border.
	if got, want := img.RGBAAt(w1+1+1, 1), rgba(DefaultStatusStyle.Inactive.Background); got != want {
		t.Errorf("second button background = %v, want %v", got, want)
	}
	// Far right: bar background.
	if got, want := img.RGBAAt(399, mid), rgba(DefaultStatusStyle.Background); got != want {
		t.Errorf("bar background = %v, want %v", got, want)
	}
}

func TestTextWidthGrows(t *testing.T) {
	f := testFont(t)
	if a, b := TextWidth("1", f), TextWidth("10", f); a <= 0 || b <= a {
		t.Fatalf("widths 1=%d 10=%d", a, b)
	}
}

func TestUrgentColors(t *testing.T) {
	f := testFont(t)
	img := Render(300, []Tab{{Title: "a", Focused: true}, {Title: "b", Urgent: true}}, f, DefaultStyle)
	if got, want := img.RGBAAt(299, 1), rgba(DefaultStyle.Urgent.Background); got != want {
		t.Errorf("urgent tab = %v, want %v", got, want)
	}
	// Focused wins over urgent.
	img = Render(300, []Tab{{Title: "a", Focused: true, Urgent: true}}, f, DefaultStyle)
	if got, want := img.RGBAAt(299, 1), rgba(DefaultStyle.Focused.Background); got != want {
		t.Errorf("focused urgent tab = %v, want %v", got, want)
	}

	st := RenderStatus(400, []Workspace{{Name: "1", Focused: true}, {Name: "2", Urgent: true}}, nil, f, DefaultStatusStyle)
	w1 := TextWidth("1", f) + 2*buttonPadding + 2
	if got, want := st.RGBAAt(w1+1+1, 1), rgba(DefaultStatusStyle.Urgent.Background); got != want {
		t.Errorf("urgent workspace = %v, want %v", got, want)
	}
}

func TestTabAt(t *testing.T) {
	// 10 pixels, 3 tabs: Render draws them at 0-2, 3-5, 6-9.
	for x, want := range []int{0, 0, 0, 1, 1, 1, 2, 2, 2, 2} {
		if got := TabAt(10, 3, x); got != want {
			t.Errorf("TabAt(10, 3, %d) = %d, want %d", x, got, want)
		}
	}
	if TabAt(10, 3, 10) != -1 || TabAt(10, 0, 1) != -1 || TabAt(10, 3, -1) != -1 {
		t.Error("outside the bar")
	}
}

func TestWorkspaceAt(t *testing.T) {
	f := testFont(t)
	wss := []Workspace{{Name: "1"}, {Name: "2:web"}}
	w1 := TextWidth("1", f) + 2*buttonPadding + 2
	if WorkspaceAt(0, wss, f) != 0 || WorkspaceAt(w1-1, wss, f) != 0 {
		t.Error("first button")
	}
	if WorkspaceAt(w1, wss, f) != -1 { // the gap between buttons
		t.Error("gap")
	}
	if WorkspaceAt(w1+1, wss, f) != 1 {
		t.Error("second button")
	}
	if WorkspaceAt(1000, wss, f) != -1 {
		t.Error("past the buttons")
	}
}

func TestAtDPI(t *testing.T) {
	f := testFont(t)
	g, err := f.AtDPI(192)
	if err != nil {
		t.Fatal(err)
	}
	if h1, h2 := Height(f), Height(g); h2 < 2*h1-2 || h2 > 2*h1+2 {
		t.Errorf("height at 192 DPI = %d, want about twice %d", h2, h1)
	}
	if g.px(10) != 20 {
		t.Errorf("px(10) at 192 DPI = %d, want 20", g.px(10))
	}
	// The original is left as it was.
	if f.px(10) != 10 {
		t.Errorf("px(10) at 96 DPI = %d, want 10", f.px(10))
	}
}

func TestParseFcMatch(t *testing.T) {
	m, index, err := parseFcMatch("Droid Sans Mono", "/usr/share/fonts/a:b/Inter.otf\n2\nInter")
	if err != nil || index != 2 || m.File != "/usr/share/fonts/a:b/Inter.otf" || m.Family != "Inter" {
		t.Fatalf("got %+v %d %v", m, index, err)
	}
	if !m.Substituted() {
		t.Errorf("Droid Sans Mono -> Inter not substituted")
	}
	for _, out := range []string{"", "/f.ttf\nx\nF", "/f.ttf\n0"} {
		if _, _, err := parseFcMatch("F", out); err == nil {
			t.Errorf("%q parsed", out)
		}
	}
}

func TestMatchSubstituted(t *testing.T) {
	for _, c := range []struct {
		req, fam string
		want     bool
	}{
		{"DejaVu Sans", "DejaVu Sans", false},
		{"dejavu sans", "DejaVu Sans", false},
		{"Droid Sans Mono", "DejaVu Sans", true},
		{"monospace", "DejaVu Sans Mono", false},
		{"Sans-Serif", "DejaVu Sans", false},
		{"monospace:lang=ja", "IPAGothic", false},
		{"Droid Sans Mono:lang=ja", "DejaVu Sans", true},
	} {
		if got := (Match{Requested: c.req, Family: c.fam}).Substituted(); got != c.want {
			t.Errorf("%q -> %q: %v", c.req, c.fam, got)
		}
	}
}
