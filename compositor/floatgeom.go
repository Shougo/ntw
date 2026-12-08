package compositor

// Geometry of moving and resizing floating windows. It holds no C types,
// so it is tested without cgo.

// Edges of a window, the same bits as wlroots' enum wlr_edges.
const (
	edgeTop    = 1
	edgeBottom = 2
	edgeLeft   = 4
	edgeRight  = 8
)

// grabMargin is how far outside the border the pointer still grabs it. The
// border alone is 2 pixels wide, a hard target to hit.
const grabMargin = 3

// cornerSize is how far from a corner, along an edge, the pointer resizes
// both edges at once.
const cornerSize = 16

// edgesAt returns the edges a press at (px, py) would resize: the pointer
// is on the border of win or within grabMargin outside it. It returns 0
// inside the window and farther out.
func edgesAt(win box, px, py int) uint32 {
	out := borderWidth + grabMargin
	if px < win.x-out || px >= win.x+win.w+out || py < win.y-out || py >= win.y+win.h+out {
		return 0
	}
	if px >= win.x && px < win.x+win.w && py >= win.y && py < win.y+win.h {
		return 0
	}
	var e uint32
	if py < win.y+cornerSize {
		e |= edgeTop
	} else if py >= win.y+win.h-cornerSize {
		e |= edgeBottom
	}
	if px < win.x+cornerSize {
		e |= edgeLeft
	} else if px >= win.x+win.w-cornerSize {
		e |= edgeRight
	}
	// Keep only what the side the pointer is on allows: on the top
	// border, near the left end, that is top and left; in the middle of
	// it, top alone.
	switch {
	case py < win.y:
		e &= edgeTop | edgeLeft | edgeRight
		e |= edgeTop
	case py >= win.y+win.h:
		e &= edgeBottom | edgeLeft | edgeRight
		e |= edgeBottom
	case px < win.x:
		e &= edgeLeft | edgeTop | edgeBottom
		e |= edgeLeft
	default: // right of the window
		e &= edgeRight | edgeTop | edgeBottom
		e |= edgeRight
	}
	return e
}

// quadrantEdges returns the edges mod+right-drag resizes: those nearest
// the pointer, as in sway.
func quadrantEdges(win box, px, py int) uint32 {
	var e uint32
	if py < win.y+win.h/2 {
		e |= edgeTop
	} else {
		e |= edgeBottom
	}
	if px < win.x+win.w/2 {
		e |= edgeLeft
	} else {
		e |= edgeRight
	}
	return e
}

// sizeLimits are a window's size limits; 0 means none.
type sizeLimits struct{ minW, minH, maxW, maxH int }

// minFloatSize is the smallest a window is resized to when it states no
// minimum.
const minFloatSize = 50

// resizeBox returns the box of a window that was start when the drag
// began, after the pointer moved by (dx, dy) while resizing edges. The
// opposite edges stay where they were.
func resizeBox(start box, edges uint32, dx, dy int, lim sizeLimits) box {
	w, h := start.w, start.h
	switch {
	case edges&edgeLeft != 0:
		w -= dx
	case edges&edgeRight != 0:
		w += dx
	}
	switch {
	case edges&edgeTop != 0:
		h -= dy
	case edges&edgeBottom != 0:
		h += dy
	}
	w = clampSize(w, lim.minW, lim.maxW)
	h = clampSize(h, lim.minH, lim.maxH)
	return anchorBox(start, edges, w, h)
}

func clampSize(v, lo, hi int) int {
	lo = max(lo, minFloatSize)
	if hi > 0 && v > hi {
		v = hi
	}
	return max(v, lo)
}

// anchorBox places a w×h window so that the edges opposite those being
// resized stay where they were in start.
func anchorBox(start box, edges uint32, w, h int) box {
	x, y := start.x, start.y
	if edges&edgeLeft != 0 {
		x = start.x + start.w - w
	}
	if edges&edgeTop != 0 {
		y = start.y + start.h - h
	}
	return box{x, y, w, h}
}

// resizeCursor returns the xcursor name for resizing edges.
func resizeCursor(edges uint32) string {
	switch edges {
	case edgeTop:
		return "n-resize"
	case edgeBottom:
		return "s-resize"
	case edgeLeft:
		return "w-resize"
	case edgeRight:
		return "e-resize"
	case edgeTop | edgeLeft:
		return "nw-resize"
	case edgeTop | edgeRight:
		return "ne-resize"
	case edgeBottom | edgeLeft:
		return "sw-resize"
	case edgeBottom | edgeRight:
		return "se-resize"
	}
	return "default"
}
