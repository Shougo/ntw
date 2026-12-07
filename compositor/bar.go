package compositor

// #include "wlr.h"
// #include "pixbuf.h"
import "C"

import (
	"log"

	"github.com/Shougo/ntw/bar"
)

// Bar font, from the sway config ("font pango:Droid Sans Mono 12"), with
// fallbacks for Japanese titles and the symbols i3status-rs prints.
var (
	barFonts  = []string{"Droid Sans Mono", "Noto Sans Mono CJK JP", "DejaVu Sans"}
	barSizePt = 12.0
	barDPI    = 96.0
)

// tabBar is the bar at the top of the primary output.
type tabBar struct {
	node   *C.struct_wlr_scene_buffer
	font   *bar.Font
	height int // 0 when the font could not be loaded
}

func newTabBar(s *Server) *tabBar {
	b := &tabBar{node: C.wlr_scene_buffer_create(&s.scene.tree, nil)}
	f, err := bar.LoadFont(barFonts, barSizePt, barDPI)
	if err != nil {
		log.Printf("ntw: bar disabled: %v", err)
		return b
	}
	b.font = f
	b.height = bar.Height(f)
	return b
}

// updateBar redraws the bar from the current tabs. Call it whenever a tab
// is added, removed, selected or renamed, or the primary output changes.
func (s *Server) updateBar() {
	b := s.bar
	if b == nil || b.font == nil {
		return
	}
	if s.primary == nil {
		C.wlr_scene_node_set_enabled(&b.node.node, false)
		return
	}

	x, y, w, _ := s.primary.box()
	cur, _ := s.ws.current().current()
	tabs := make([]bar.Tab, len(s.ws.current().items))
	for i, v := range s.ws.current().items {
		title := v.Title()
		if title == "" {
			title = v.AppID()
		}
		tabs[i] = bar.Tab{Title: title, Focused: v == cur}
	}
	img := bar.Render(w, tabs, b.font, bar.DefaultStyle)

	// The buffer owns a C copy of the pixels; the scene takes its own
	// reference, so drop ours right away.
	size := img.Bounds().Size()
	buf := C.ntw_pixbuf_create(C.int(size.X), C.int(size.Y), C.size_t(img.Stride),
		C.CBytes(img.Pix))
	if buf == nil {
		return
	}
	C.wlr_scene_buffer_set_buffer(b.node, buf)
	C.wlr_buffer_drop(buf)

	C.wlr_scene_node_set_position(&b.node.node, C.int(x), C.int(y))
	C.wlr_scene_node_set_enabled(&b.node.node, true)
	// Views created later are stacked above the bar; keep it on top.
	C.wlr_scene_node_raise_to_top(&b.node.node)
}

// barHeight is the space the bar takes at the top of the primary output.
func (s *Server) barHeight() int {
	if s.bar == nil {
		return 0
	}
	return s.bar.height
}
