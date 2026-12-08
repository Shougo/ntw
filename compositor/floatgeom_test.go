package compositor

import "testing"

func TestEdgesAt(t *testing.T) {
	win := box{100, 100, 400, 300} // right edge at 500, bottom at 400
	for _, c := range []struct {
		name  string
		x, y  int
		edges uint32
	}{
		{"inside", 300, 250, 0},
		{"far outside", 50, 250, 0},
		{"top border, middle", 300, 99, edgeTop},
		{"top margin, middle", 300, 96, edgeTop},
		{"just beyond the margin", 300, 94, 0},
		{"bottom border", 300, 401, edgeBottom},
		{"left border", 98, 250, edgeLeft},
		{"right border", 501, 250, edgeRight},
		{"top border near the left end", 105, 99, edgeTop | edgeLeft},
		{"left border near the top", 98, 105, edgeTop | edgeLeft},
		{"outer corner", 97, 97, edgeTop | edgeLeft},
		{"bottom border near the right end", 495, 401, edgeBottom | edgeRight},
		{"right border near the bottom", 501, 395, edgeBottom | edgeRight},
	} {
		if got := edgesAt(win, c.x, c.y); got != c.edges {
			t.Errorf("%s (%d, %d): edges %d, want %d", c.name, c.x, c.y, got, c.edges)
		}
	}
}

func TestQuadrantEdges(t *testing.T) {
	win := box{0, 0, 100, 100}
	if e := quadrantEdges(win, 10, 10); e != edgeTop|edgeLeft {
		t.Errorf("top-left quadrant: %d", e)
	}
	if e := quadrantEdges(win, 90, 90); e != edgeBottom|edgeRight {
		t.Errorf("bottom-right quadrant: %d", e)
	}
}

func TestResizeBox(t *testing.T) {
	start := box{100, 100, 400, 300}
	// Dragging the right edge right widens; the left edge stays.
	if got := resizeBox(start, edgeRight, 50, 20, sizeLimits{}); got != (box{100, 100, 450, 300}) {
		t.Errorf("right: %v", got)
	}
	// Dragging the top-left corner up and left grows; the bottom-right
	// corner stays at (500, 400).
	if got := resizeBox(start, edgeTop|edgeLeft, -30, -40, sizeLimits{}); got != (box{70, 60, 430, 340}) {
		t.Errorf("top-left: %v", got)
	}
	// Limits: not smaller than the window's minimum, nor than
	// minFloatSize, nor larger than its maximum.
	if got := resizeBox(start, edgeLeft, 1000, 0, sizeLimits{minW: 120}); got != (box{380, 100, 120, 300}) {
		t.Errorf("min width: %v", got)
	}
	if got := resizeBox(start, edgeBottom, 0, -1000, sizeLimits{}); got.h != minFloatSize {
		t.Errorf("default minimum: %v", got)
	}
	if got := resizeBox(start, edgeRight, 1000, 0, sizeLimits{maxW: 600}); got.w != 600 {
		t.Errorf("max width: %v", got)
	}
}

func TestAnchorBox(t *testing.T) {
	start := box{100, 100, 400, 300}
	// The client chose another size than asked: the dragged corner moves,
	// the opposite one stays.
	if got := anchorBox(start, edgeTop|edgeLeft, 380, 290); got != (box{120, 110, 380, 290}) {
		t.Errorf("anchor: %v", got)
	}
}

func TestResizeCursor(t *testing.T) {
	if resizeCursor(edgeBottom|edgeRight) != "se-resize" || resizeCursor(0) != "default" {
		t.Error("cursor names")
	}
}
