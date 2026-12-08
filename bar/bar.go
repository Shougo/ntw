package bar

import (
	"image"
	"image/color"
	"image/draw"

	"golang.org/x/image/math/fixed"
)

// padding is the space above and below the text, and before it in a tab.
const padding = 3

// Colors of one kind of tab, like "client.focused" in the sway config.
type Colors struct {
	Background color.Color
	Text       color.Color
}

// Style holds the colors of the bar.
type Style struct {
	Focused   Colors
	Unfocused Colors
	Urgent    Colors
}

// DefaultStyle is taken from the sway config:
//
//	client.focused   #444444 #444444 #CCCCCC #2ECC71
//	client.unfocused #16404B #16404B #2ECC71 #222222
var DefaultStyle = Style{
	Focused: Colors{
		Background: color.RGBA{0x44, 0x44, 0x44, 0xff},
		Text:       color.RGBA{0xcc, 0xcc, 0xcc, 0xff},
	},
	Unfocused: Colors{
		Background: color.RGBA{0x16, 0x40, 0x4b, 0xff},
		Text:       color.RGBA{0x2e, 0xcc, 0x71, 0xff},
	},
	// The sway config does not set client.urgent; this is sway's default
	// (#900000 #900000 #ffffff).
	Urgent: Colors{
		Background: color.RGBA{0x90, 0x00, 0x00, 0xff},
		Text:       color.RGBA{0xff, 0xff, 0xff, 0xff},
	},
}

// Tab is one entry of the bar.
type Tab struct {
	Title   string
	Focused bool
	Urgent  bool // the window wants attention
}

// Height returns the bar height in pixels for f.
func Height(f *Font) int {
	m := f.metrics()
	return (m.Ascent + m.Descent).Ceil() + 2*f.px(padding)
}

// Render draws tabs side by side, each with an equal share of width, as
// sway draws a tabbed container. Titles that do not fit are cut off.
func Render(width int, tabs []Tab, f *Font, st Style) *image.RGBA {
	h := Height(f)
	img := image.NewRGBA(image.Rect(0, 0, width, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(st.Unfocused.Background), image.Point{}, draw.Src)
	if len(tabs) == 0 || width <= 0 {
		return img
	}

	for i, t := range tabs {
		// Spread the remainder over the first tabs so the last tab ends
		// exactly at the right edge.
		x0 := width * i / len(tabs)
		x1 := width * (i + 1) / len(tabs)
		r := image.Rect(x0, 0, x1, h)
		c := st.Unfocused
		switch {
		case t.Focused:
			c = st.Focused
		case t.Urgent:
			c = st.Urgent
		}
		draw.Draw(img, r, image.NewUniform(c.Background), image.Point{}, draw.Src)
		// Drawing into a sub-image clips the text to the tab.
		dst := img.SubImage(r.Inset(1)).(*image.RGBA)
		drawText(dst, x0+f.px(padding), f.px(padding)+f.metrics().Ascent.Ceil(), t.Title, f, c.Text)
	}
	return img
}

// drawText draws s with its baseline at (x, y), choosing a face for each
// character.
func drawText(dst *image.RGBA, x, y int, s string, f *Font, c color.Color) {
	src := image.NewUniform(c)
	dot := fixed.P(x, y)
	limit := fixed.I(dst.Rect.Max.X)
	for _, r := range s {
		if dot.X >= limit {
			return
		}
		fc := f.faceFor(r)
		dr, mask, mp, adv, ok := fc.Glyph(dot, r)
		if ok {
			draw.DrawMask(dst, dr.Intersect(dst.Rect), src, image.Point{}, mask, mp.Add(dr.Intersect(dst.Rect).Min.Sub(dr.Min)), draw.Over)
		}
		dot.X += adv
	}
}

// TabAt returns the index of the tab at x in a bar width pixels wide with
// n tabs, laid out as Render lays them out, or -1 outside the bar.
func TabAt(width, n, x int) int {
	if n <= 0 || x < 0 || x >= width {
		return -1
	}
	for i := range n {
		if x < width*(i+1)/n {
			return i
		}
	}
	return n - 1
}
