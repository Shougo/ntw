package bar

import (
	"image/color"
	"strings"
	"testing"
)

func readAll(t *testing.T, input string) ([][]Block, error) {
	t.Helper()
	var got [][]Block
	err := ReadStatus(strings.NewReader(input), func(b []Block) { got = append(got, b) })
	return got, err
}

// What i3status-rs writes: a header, "[", then one array per update, the
// later ones after a comma.
const i3statusRS = `{"version":1,"click_events":true}
[
[{"full_text":" 42% ","color":"#2ECC71","separator":false,"separator_block_width":0},{"full_text":"a &amp; <b>b</b>","markup":"pango","background":"#E74C3C80"}]
,[{"full_text":"x"}]
`

func TestReadStatusI3bar(t *testing.T) {
	got, err := readAll(t, i3statusRS)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d updates, want 2: %+v", len(got), got)
	}
	a, b := got[0][0], got[0][1]
	if a.FullText != " 42% " || a.Color != (color.NRGBA{0x2e, 0xcc, 0x71, 0xff}) ||
		a.Separator || a.SeparatorWidth != 0 || a.Background != nil {
		t.Errorf("first block = %+v", a)
	}
	if b.FullText != "a & b" || b.Background != (color.NRGBA{0xe7, 0x4c, 0x3c, 0x80}) ||
		b.Color != nil || !b.Separator || b.SeparatorWidth != 9 {
		t.Errorf("second block = %+v", b)
	}
	if got[1][0].FullText != "x" {
		t.Errorf("second update = %+v", got[1])
	}
}

func TestReadStatusPlain(t *testing.T) {
	got, err := readAll(t, "one\ntwo\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0][0].FullText != "one" || got[1][0].FullText != "two" {
		t.Fatalf("got %+v", got)
	}
}

func TestReadStatusBroken(t *testing.T) {
	got, err := readAll(t, `{"version":1}`+"\n[\n[{\"full_text\":\"ok\"}],\n[{oops\n")
	if err == nil {
		t.Fatal("want an error for broken JSON")
	}
	if len(got) != 1 {
		t.Fatalf("the update before the error should arrive: %+v", got)
	}
}

func TestParseColor(t *testing.T) {
	for _, s := range []string{"", "red", "#12345", "#gggggg"} {
		if c := parseColor(s); c != nil {
			t.Errorf("parseColor(%q) = %v, want nil", s, c)
		}
	}
}

func TestRenderStatusBlocks(t *testing.T) {
	f := testFont(t)
	red := color.NRGBA{0xff, 0, 0, 0xff}
	blocks := []Block{
		{FullText: "AAAA", Background: red, Separator: true, SeparatorWidth: 9},
		{FullText: "BB", Separator: true, SeparatorWidth: 9},
	}
	img := RenderStatus(300, nil, blocks, f, DefaultStatusStyle)
	h := Height(f)
	wb := TextWidth("BB", f)
	// The separator line sits in the middle of the 9 pixels before "BB".
	sepX := 300 - edgePadding - wb - 9 + 4
	if got, want := img.RGBAAt(sepX, h/2), rgba(DefaultStatusStyle.Separator); got != want {
		t.Errorf("separator = %v, want %v", got, want)
	}
	// The first block's background, at its top-left corner.
	ax := 300 - edgePadding - wb - 9 - TextWidth("AAAA", f)
	if got, want := img.RGBAAt(ax, 0), rgba(red); got != want {
		t.Errorf("block background = %v, want %v", got, want)
	}
	if got, want := img.RGBAAt(ax-1, 0), rgba(DefaultStatusStyle.Background); got != want {
		t.Errorf("left of the blocks = %v, want %v", got, want)
	}
	// Edge padding stays bar background.
	if got, want := img.RGBAAt(299, 0), rgba(DefaultStatusStyle.Background); got != want {
		t.Errorf("edge = %v, want %v", got, want)
	}
}
