package bar

import (
	"image"
	"image/color"
	"image/draw"

	"golang.org/x/image/math/fixed"
)

// StatusStyle holds the colors of the bottom bar. The defaults are swaybar's
// own defaults, which the sway config does not override:
//
//	background         #000000
//	focused_workspace  #4c7899 #285577 #ffffff
//	inactive_workspace #333333 #222222 #888888
type StatusStyle struct {
	Background color.Color
	Focused    WorkspaceColors
	Inactive   WorkspaceColors
}

// WorkspaceColors are the colors of one workspace button.
type WorkspaceColors struct {
	Border, Background, Text color.Color
}

var DefaultStatusStyle = StatusStyle{
	Background: color.RGBA{0x00, 0x00, 0x00, 0xff},
	Focused: WorkspaceColors{
		Border:     color.RGBA{0x4c, 0x78, 0x99, 0xff},
		Background: color.RGBA{0x28, 0x55, 0x77, 0xff},
		Text:       color.RGBA{0xff, 0xff, 0xff, 0xff},
	},
	Inactive: WorkspaceColors{
		Border:     color.RGBA{0x33, 0x33, 0x33, 0xff},
		Background: color.RGBA{0x22, 0x22, 0x22, 0xff},
		Text:       color.RGBA{0x88, 0x88, 0x88, 0xff},
	},
}

// Workspace is one button on the bottom bar.
type Workspace struct {
	Name    string
	Focused bool
}

// buttonPadding is the space left and right of a workspace name, inside its
// border.
const buttonPadding = 5

// RenderStatus draws the bottom bar: workspace buttons from the left, as
// swaybar does. The status text on the right is added later.
func RenderStatus(width int, wss []Workspace, f *Font, st StatusStyle) *image.RGBA {
	h := Height(f)
	img := image.NewRGBA(image.Rect(0, 0, max(width, 0), h))
	draw.Draw(img, img.Bounds(), image.NewUniform(st.Background), image.Point{}, draw.Src)

	x := 0
	for _, ws := range wss {
		c := st.Inactive
		if ws.Focused {
			c = st.Focused
		}
		w := TextWidth(ws.Name, f) + 2*buttonPadding + 2 // 2: the border
		r := image.Rect(x, 0, x+w, h).Intersect(img.Bounds())
		if r.Empty() {
			break
		}
		draw.Draw(img, r, image.NewUniform(c.Border), image.Point{}, draw.Src)
		draw.Draw(img, r.Inset(1), image.NewUniform(c.Background), image.Point{}, draw.Src)
		dst := img.SubImage(r.Inset(1)).(*image.RGBA)
		drawText(dst, x+1+buttonPadding, padding+f.metrics().Ascent.Ceil(), ws.Name, f, c.Text)
		x += w + 1 // 1: a gap between buttons
	}
	return img
}

// TextWidth returns the width of s in pixels, with each character measured
// in the face that draws it.
func TextWidth(s string, f *Font) int {
	var w fixed.Int26_6
	for _, r := range s {
		adv, ok := f.faceFor(r).GlyphAdvance(r)
		if ok {
			w += adv
		}
	}
	return w.Ceil()
}
