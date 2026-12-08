package compositor

import (
	"slices"

	"github.com/Shougo/ntw/bar"
)

// barContent is what a bar image is drawn from: its width in pixels, the
// font (which changes with the output scale) and the items shown. The top
// bar uses tabs, the bottom bar wss and blocks.
type barContent struct {
	w      int
	font   *bar.Font
	tabs   []bar.Tab
	wss    []bar.Workspace
	blocks []bar.Block
}

// equal reports whether c and d draw the same image. The zero barContent,
// before anything is drawn, equals nothing that has a font.
func (c barContent) equal(d barContent) bool {
	return c.font != nil && c.w == d.w && c.font == d.font &&
		slices.Equal(c.tabs, d.tabs) &&
		slices.Equal(c.wss, d.wss) &&
		slices.Equal(c.blocks, d.blocks)
}
