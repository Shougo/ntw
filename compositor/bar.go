package compositor

// #include "wlr.h"
// #include "bridge.h"
// #include "pixbuf.h"
import "C"

import (
	"fmt"
	"image"
	"log"
	"math"
	"runtime/cgo"
	"slices"
	"strconv"
	"strings"

	"github.com/Shougo/ntw/bar"
)

// Default bar font: the system's monospace font, a monospace font that
// fontconfig picks for Japanese titles, and DejaVu Sans for the symbols
// i3status-rs prints. Generic names work wherever fontconfig is set up;
// without a Japanese font the second resolves to the first. "bar font"
// changes it.
var (
	barFonts  = []string{"monospace", "monospace:lang=ja", "DejaVu Sans"}
	barSizePt = 12.0
	barDPI    = 96.0
)

// bars are the tab bar at the top of the primary output and the status bar
// at its bottom, as in sway (titlebars of a tabbed container on top,
// swaybar at the bottom).
type bars struct {
	top, bottom *C.struct_wlr_scene_buffer
	font        *bar.Font
	height      int // of each bar; 0 when the font could not be loaded

	scale float64 // output scale the font and height are for

	mode barMode // of the bottom bar
	peek bool    // mod is held: a hidden bottom bar is shown

	// What the images now on top and bottom were drawn from. A bar is
	// drawn again only when this changes; otherwise it is only moved.
	topDrawn, bottomDrawn barContent
}

// barMode says how the bottom bar is shown, as sway's "bar mode" does.
type barMode int

const (
	// barDock: always shown; windows end above it.
	barDock barMode = iota
	// barHide: shown over the window only while mod is held, so a quick
	// look at the status does not resize the window.
	barHide
	// barInvisible: never shown.
	barInvisible
)

var barModeNames = map[string]barMode{
	"dock":      barDock,
	"hide":      barHide,
	"invisible": barInvisible,
}

// next returns the mode "bar mode NAME" sets when the current mode is
// m. "toggle" switches between dock and hide, as in sway; from invisible
// it goes to dock.
func (m barMode) next(name string) (barMode, error) {
	if name == "toggle" {
		if m == barDock {
			return barHide, nil
		}
		return barDock, nil
	}
	n, ok := barModeNames[name]
	if !ok {
		return m, fmt.Errorf("unknown bar mode %q (want dock, hide, invisible or toggle)", name)
	}
	return n, nil
}

// bottomShown says whether the bottom bar is on screen.
func (b *bars) bottomShown() bool {
	return b.mode == barDock || (b.mode == barHide && b.peek)
}

func newBars(s *Server) *bars {
	b := &bars{
		top:    C.wlr_scene_buffer_create(s.barTree, nil),
		bottom: C.wlr_scene_buffer_create(s.barTree, nil),
	}
	f, err := bar.LoadFont(barFonts, barSizePt, barDPI)
	if err != nil {
		log.Printf("ntw: bars disabled: %v", err)
		return b
	}
	b.useFont(f)
	return b
}

// useFont makes f, loaded at barDPI, the bars' font. The next
// syncBarScale makes it again for the output's scale. A family that is
// not installed or cannot be read is logged: the font fontconfig picks instead may lack the
// characters the bars need.
func (b *bars) useFont(f *bar.Font) {
	b.font = f
	b.scale = 1
	b.height = bar.Height(f)
	for _, m := range f.Matches {
		if m.Problem() {
			log.Printf("ntw: bar font %v", m)
		}
	}
}

// setScale prepares the bars for an output scale. They are drawn at the
// output's pixel density, with a font sized for it, and shown at their
// logical size, so they stay sharp at 1.25 or 2. height is the logical
// height.
func (b *bars) setScale(scale float64) {
	if b.font == nil || scale <= 0 || scale == b.scale {
		return
	}
	f, err := b.font.AtDPI(barDPI * scale)
	if err != nil {
		log.Printf("ntw: bar font at scale %g: %v", scale, err)
		return
	}
	b.font = f
	b.scale = scale
	b.height = int(math.Ceil(float64(bar.Height(f)) / scale))
}

// syncBarScale follows the primary output's scale.
func (s *Server) syncBarScale() {
	if s.bar != nil && s.primary != nil && s.primary.wlr != nil {
		s.bar.setScale(float64(s.primary.wlr.scale))
	}
}

// px converts a logical length to pixels of the bars' images.
func (b *bars) px(n int) int { return int(math.Round(float64(n) * b.scale)) }

// updateBar redraws both bars. Call it whenever a tab is added, removed,
// selected or renamed, the workspace changes, or the primary output
// changes.
func (s *Server) updateBar() {
	b := s.bar
	if b == nil || b.font == nil {
		return
	}
	// A fullscreen view hides both bars, as in sway.
	if s.primary == nil || s.currentFullscreen() {
		C.wlr_scene_node_set_enabled(&b.top.node, false)
		C.wlr_scene_node_set_enabled(&b.bottom.node, false)
		return
	}
	s.syncBarScale()
	// The bars sit inside the area layer surfaces leave free.
	a := s.primary.usableBox()

	cur, _ := s.ws.Current().Current()
	tabs := make([]bar.Tab, s.ws.Current().Len())
	for i, v := range s.ws.Current().Items() {
		title := v.Title()
		if title == "" {
			title = v.AppID()
		}
		tabs[i] = bar.Tab{Title: title, Focused: v == cur, Urgent: v.Urgent()}
	}
	// No tabs, no tab bar: an empty workspace shows the wallpaper, as in
	// sway.
	if len(tabs) == 0 {
		C.wlr_scene_node_set_enabled(&b.top.node, false)
	} else {
		c := barContent{w: b.px(a.w), font: b.font, tabs: tabs}
		if !b.topDrawn.equal(c) && setImage(b.top, bar.Render(c.w, tabs, b.font, bar.DefaultStyle)) {
			b.topDrawn = c
		}
		placeImage(b.top, a.x, a.y, a.w, b.height)
	}

	if !b.bottomShown() {
		C.wlr_scene_node_set_enabled(&b.bottom.node, false)
		return
	}
	wss, _ := s.barWorkspaces()
	c := barContent{w: b.px(a.w), font: b.font, wss: wss, blocks: slices.Clone(s.statusBlocks)}
	if !b.bottomDrawn.equal(c) &&
		setImage(b.bottom, bar.RenderStatus(c.w, wss, c.blocks, b.font, bar.DefaultStatusStyle)) {
		b.bottomDrawn = c
	}
	placeImage(b.bottom, a.x, a.y+a.h-b.height, a.w, b.height)
}

// setBarMode applies "bar mode NAME". Windows are resized when the bottom
// bar starts or stops taking space.
func (s *Server) setBarMode(name string) error {
	b := s.bar
	cur := barDock
	if b != nil {
		cur = b.mode
	}
	m, err := cur.next(name)
	if err != nil || b == nil {
		return err
	}
	if m == b.mode {
		return nil
	}
	b.mode = m
	s.arrange() // also redraws the bars
	return nil
}

// modHeld is called when the modifiers of a keyboard change. In hide mode
// the bottom bar is shown over the window while mod is held.
func (s *Server) modHeld(held bool) {
	b := s.bar
	if b == nil || b.peek == held {
		return
	}
	b.peek = held
	if b.mode == barHide {
		s.updateBar()
	}
}

// barWorkspaces returns the buttons of the bottom bar and the workspace
// number of each.
func (s *Server) barWorkspaces() ([]bar.Workspace, []int) {
	var wss []bar.Workspace
	ns := s.ws.NonEmpty()
	for _, n := range ns {
		wss = append(wss, bar.Workspace{Name: workspaceLabel(n, s.wsNames[n-1]),
			Focused: n == s.ws.Number(), Urgent: s.ws.AnyOn(n, View.Urgent)})
	}
	return wss, ns
}

// barClick handles a press at (lx, ly) on a bar: a tab is selected, a
// workspace button switches to its workspace, as in sway and swaybar. It
// reports whether the press was on a bar.
func (s *Server) barClick(lx, ly int) bool {
	t, onBar := s.barTargetAt(lx, ly)
	s.activateBarTarget(t)
	return onBar
}

// barTarget is what is under the pointer on a bar: a tab (by index) or a
// workspace (by number). The zero value is nothing.
type barTarget struct {
	tab       int // 1-based index of the tab; 0 for none
	workspace int // workspace number; 0 for none
}

// barTargetAt returns the tab or workspace button at (lx, ly), and
// whether (lx, ly) is on a bar at all.
func (s *Server) barTargetAt(lx, ly int) (barTarget, bool) {
	b := s.bar
	if b == nil || b.font == nil || s.primary == nil || s.locked || s.currentFullscreen() {
		return barTarget{}, false
	}
	a := s.primary.usableBox()
	if lx < a.x || lx >= a.x+a.w {
		return barTarget{}, false
	}
	switch {
	case ly >= a.y && ly < a.y+b.height && s.ws.Current().Len() > 0:
		// The bars are laid out in image pixels.
		if i := bar.TabAt(b.px(a.w), s.ws.Current().Len(), b.px(lx-a.x)); i >= 0 {
			return barTarget{tab: i + 1}, true
		}
		return barTarget{}, true
	case b.bottomShown() && ly >= a.y+a.h-b.height && ly < a.y+a.h:
		wss, ns := s.barWorkspaces()
		if i := bar.WorkspaceAt(b.px(lx-a.x), wss, b.font); i >= 0 {
			return barTarget{workspace: ns[i]}, true
		}
		return barTarget{}, true
	}
	return barTarget{}, false
}

func (s *Server) activateBarTarget(t barTarget) {
	switch {
	case t.tab > 0:
		s.selectTab(t.tab - 1)
	case t.workspace > 0:
		s.switchWorkspace(t.workspace)
	}
}

// dragHoverDelay is how long the pointer must rest on a tab or workspace
// button during drag and drop before it switches there, so that a drag
// can reach a window on another tab or workspace.
const dragHoverDelay = 500 // milliseconds

// dragHover follows the pointer during drag and drop: resting on a tab or
// a workspace button for dragHoverDelay switches to it. Moving to another
// target starts the wait again; leaving the bars cancels it.
func (s *Server) dragHover(lx, ly int) {
	if s.hoverTimer == nil {
		return
	}
	t := barTarget{}
	if s.dragging() {
		t, _ = s.barTargetAt(lx, ly)
	}
	if t == s.hoverTarget {
		return
	}
	s.hoverTarget = t
	ms := 0 // disarm
	if t != (barTarget{}) {
		ms = dragHoverDelay
	}
	C.wl_event_source_timer_update(s.hoverTimer, C.int(ms))
}

// initDragHover creates the timer dragHover arms.
func (s *Server) initDragHover() {
	s.hoverHandle = cgo.NewHandle(func() {
		if s.dragging() {
			s.activateBarTarget(s.hoverTarget)
			// The window under the pointer changed; let the drag know.
			if s.cursor != nil {
				s.cursor.pointerMoved(nowMsec())
			}
		}
	})
	s.hoverTimer = C.ntw_event_loop_add_timer(C.wl_display_get_event_loop(s.display),
		C.uintptr_t(s.hoverHandle))
}

func (s *Server) destroyDragHover() {
	if s.hoverTimer != nil {
		C.wl_event_source_remove(s.hoverTimer)
		s.hoverTimer = nil
		s.hoverHandle.Delete()
	}
}

// workspaceLabel is the text of workspace n's button: its number, or
// "N:NAME" once named, as sway shows a workspace named "2:web".
func workspaceLabel(n int, name string) string {
	if name == "" {
		return strconv.Itoa(n)
	}
	return strconv.Itoa(n) + ":" + name
}

// setImage gives node a copy of img's pixels. It reports whether the
// buffer could be made.
func setImage(node *C.struct_wlr_scene_buffer, img *image.RGBA) bool {
	// The buffer owns a C copy of the pixels; the scene takes its own
	// reference, so drop ours right away.
	size := img.Bounds().Size()
	buf := C.ntw_pixbuf_create(C.int(size.X), C.int(size.Y), C.size_t(img.Stride),
		C.CBytes(img.Pix))
	if buf == nil {
		return false
	}
	C.wlr_scene_buffer_set_buffer(node, buf)
	C.wlr_buffer_drop(buf)
	return true
}

// placeImage shows node with its top-left corner at (x, y) in the layout,
// w×h logical pixels large (the image may have more pixels on a scaled
// output).
func placeImage(node *C.struct_wlr_scene_buffer, x, y, w, h int) {
	C.wlr_scene_buffer_set_dest_size(node, C.int(w), C.int(h))
	C.wlr_scene_node_set_position(&node.node, C.int(x), C.int(y))
	C.wlr_scene_node_set_enabled(&node.node, true)
}

// barHeights are the space the top and bottom bars take on the primary
// output. Only a docked bottom bar takes space; in hide mode it is drawn
// over the window.
func (s *Server) barHeights() (top, bottom int) {
	if s.bar == nil {
		return 0, 0
	}
	s.syncBarScale()
	if s.bar.mode == barDock {
		bottom = s.bar.height
	}
	return s.bar.height, bottom
}

// setBarFont applies "bar font" and resizes windows to the new bar
// height.
func (s *Server) setBarFont(families []string, size float64) error {
	if s.bar == nil {
		return fmt.Errorf("no bars")
	}
	if err := s.bar.setFont(families, size); err != nil {
		return err
	}
	s.arrange() // also redraws the bars
	return nil
}

// setFont loads the bars' font again: families replaces the font list
// unless it is empty, and size the size unless it is 0. On an error the
// old font stays.
func (b *bars) setFont(families []string, size float64) error {
	if len(families) == 0 {
		families = b.families()
	}
	if size == 0 {
		size = barSizePt
		if b.font != nil {
			size = b.font.SizePt()
		}
	}
	f, err := bar.LoadFont(families, size, barDPI)
	if err != nil {
		return err
	}
	b.useFont(f)
	return nil
}

// families returns the families the bars' font was loaded from.
func (b *bars) families() []string {
	if b.font == nil || len(b.font.Matches) == 0 {
		return barFonts
	}
	fams := make([]string, len(b.font.Matches))
	for i, m := range b.font.Matches {
		fams[i] = m.Requested
	}
	return fams
}

// barFontReport is what "bar font" prints: the size and the file each
// family resolved to.
func (b *bars) barFontReport() string {
	if b == nil || b.font == nil {
		return "no bar font loaded"
	}
	lines := []string{fmt.Sprintf("size %g", b.font.SizePt())}
	for _, m := range b.font.Matches {
		lines = append(lines, m.String())
	}
	return strings.Join(lines, "\n")
}

// parseBarFont parses the arguments of "bar font": a comma-separated
// list of font families and a size in points, written as in sway's font
// command ("Droid Sans Mono, Noto Sans Mono CJK JP 12", with an optional
// "pango:" in front). Either may be left out: no families keeps the
// families, no size keeps the size.
func parseBarFont(args []string) (families []string, size float64, err error) {
	words := strings.Fields(strings.Join(args, " "))
	if len(words) > 0 {
		words[0] = strings.TrimPrefix(words[0], "pango:")
		if words[0] == "" {
			words = words[1:]
		}
	}
	if n := len(words); n > 0 {
		if v, err := strconv.ParseFloat(words[n-1], 64); err == nil {
			if v < 4 || v > 200 || math.IsNaN(v) {
				return nil, 0, fmt.Errorf("font size %g out of range 4..200", v)
			}
			size = v
			words = words[:n-1]
		}
	}
	for _, fam := range strings.Split(strings.Join(words, " "), ",") {
		if fam = strings.TrimSpace(fam); fam != "" {
			families = append(families, fam)
		}
	}
	if len(families) == 0 && size == 0 {
		return nil, 0, fmt.Errorf("want font families, a size or both")
	}
	return families, size, nil
}

func cmdBar(s *Server, args []string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("want status-command, mode or font")
	}
	switch args[0] {
	case "font":
		// Without arguments, print what the bars use.
		if len(args) == 1 {
			return s.bar.barFontReport(), nil
		}
		fams, size, err := parseBarFont(args[1:])
		if err != nil {
			return "", err
		}
		if err := s.setBarFont(fams, size); err != nil {
			return "", err
		}
		// Quiet when every font was found, so that the init file does
		// not log on every start; otherwise say what was used instead.
		for _, m := range s.bar.font.Matches {
			if m.Problem() {
				return s.bar.barFontReport(), nil
			}
		}
		return "", nil
	case "mode":
		if len(args) != 2 {
			return "", fmt.Errorf("want one mode")
		}
		return "", s.setBarMode(args[1])
	case "status-command":
		// Without a command, the status program is stopped.
		return "", s.setStatusCommand(strings.Join(args[1:], " "))
	}
	return "", fmt.Errorf("unknown bar command %q", args[0])
}
