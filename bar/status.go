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
//	statusline         #ffffff
//	separator          #666666
//	focused_workspace  #4c7899 #285577 #ffffff
//	inactive_workspace #333333 #222222 #888888
//	urgent_workspace   #2f343a #900000 #ffffff
type StatusStyle struct {
	Background color.Color
	Statusline color.Color // status text without a color of its own
	Separator  color.Color
	Focused    WorkspaceColors
	Inactive   WorkspaceColors
	Urgent     WorkspaceColors
}

// WorkspaceColors are the colors of one workspace button.
type WorkspaceColors struct {
	Border, Background, Text color.Color
}

var DefaultStatusStyle = StatusStyle{
	Background: color.RGBA{0x00, 0x00, 0x00, 0xff},
	Statusline: color.RGBA{0xff, 0xff, 0xff, 0xff},
	Separator:  color.RGBA{0x66, 0x66, 0x66, 0xff},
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
	Urgent: WorkspaceColors{
		Border:     color.RGBA{0x2f, 0x34, 0x3a, 0xff},
		Background: color.RGBA{0x90, 0x00, 0x00, 0xff},
		Text:       color.RGBA{0xff, 0xff, 0xff, 0xff},
	},
}

// Workspace is one button on the bottom bar.
type Workspace struct {
	Name    string
	Focused bool
	Urgent  bool // a window on it wants attention
}

// buttonPadding is the space left and right of a workspace name, inside its
// border.
const buttonPadding = 5

// edgePadding is the space between the last status block and the right
// edge (swaybar's status_edge_padding).
const edgePadding = 3

// RenderStatus draws the bottom bar as swaybar does: workspace buttons
// from the left and the status blocks from the right. Where the two meet
// on a narrow output, the workspace buttons are drawn over the status.
func RenderStatus(width int, wss []Workspace, blocks []Block, f *Font, st StatusStyle) *image.RGBA {
	h := Height(f)
	img := image.NewRGBA(image.Rect(0, 0, max(width, 0), h))
	draw.Draw(img, img.Bounds(), image.NewUniform(st.Background), image.Point{}, draw.Src)

	drawBlocks(img, blocks, f, st)

	x := 0
	for _, ws := range wss {
		c := st.Inactive
		switch {
		case ws.Focused:
			c = st.Focused
		case ws.Urgent:
			c = st.Urgent
		}
		w := buttonWidth(ws.Name, f)
		r := image.Rect(x, 0, x+w, h).Intersect(img.Bounds())
		if r.Empty() {
			break
		}
		draw.Draw(img, r, image.NewUniform(c.Border), image.Point{}, draw.Src)
		border := f.px(1)
		draw.Draw(img, r.Inset(border), image.NewUniform(c.Background), image.Point{}, draw.Src)
		dst := img.SubImage(r.Inset(border)).(*image.RGBA)
		drawText(dst, x+border+f.px(buttonPadding), f.px(padding)+f.metrics().Ascent.Ceil(), ws.Name, f, c.Text)
		x += w + f.px(1) // a gap between buttons
	}
	return img
}

// drawBlocks draws the status blocks right-aligned, the last block at the
// right edge. Each block is its text, then SeparatorWidth pixels with a
// line in the middle when Separator is set; the last block has no
// separator, as nothing follows it.
func drawBlocks(img *image.RGBA, blocks []Block, f *Font, st StatusStyle) {
	h := img.Bounds().Dy()
	baseline := f.px(padding) + f.metrics().Ascent.Ceil()
	x := img.Bounds().Dx() - f.px(edgePadding)
	for i := len(blocks) - 1; i >= 0 && x > 0; i-- {
		b := blocks[i]
		if b.FullText == "" {
			continue // i3bar skips empty blocks, separator included
		}
		if i != len(blocks)-1 {
			sw := f.px(b.SeparatorWidth)
			if b.Separator && sw > 0 {
				lx := x - sw + sw/2
				draw.Draw(img, image.Rect(lx, f.px(padding), lx+f.px(1), h-f.px(padding)),
					image.NewUniform(st.Separator), image.Point{}, draw.Src)
			}
			x -= sw
		}
		w := TextWidth(b.FullText, f)
		r := image.Rect(x-w, 0, x, h).Intersect(img.Bounds())
		if b.Background != nil {
			draw.Draw(img, r, image.NewUniform(b.Background), image.Point{}, draw.Over)
		}
		c := b.Color
		if c == nil {
			c = st.Statusline
		}
		drawText(img.SubImage(r).(*image.RGBA), x-w, baseline, b.FullText, f, c)
		x -= w
	}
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

// WorkspaceAt returns the index of the workspace button at x, laid out as
// RenderStatus lays them out, or -1 when x is on no button.
func WorkspaceAt(x int, wss []Workspace, f *Font) int {
	x0 := 0
	for i, ws := range wss {
		w := buttonWidth(ws.Name, f)
		if x >= x0 && x < x0+w {
			return i
		}
		x0 += w + f.px(1)
	}
	return -1
}

// buttonWidth is the width of a workspace button: the name, padding on
// both sides, and a border on both sides.
func buttonWidth(name string, f *Font) int {
	return TextWidth(name, f) + 2*f.px(buttonPadding) + 2*f.px(1)
}
