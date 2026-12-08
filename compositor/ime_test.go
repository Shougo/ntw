package compositor

import "testing"

func TestPopupPosition(t *testing.T) {
	area := box{0, 0, 1000, 800}
	for _, c := range []struct {
		name   string
		cursor box
		w, h   int
		x, y   int
	}{
		{"below the cursor", box{100, 200, 2, 20}, 300, 150, 100, 220},
		{"above when no room below", box{100, 700, 2, 20}, 300, 150, 100, 550},
		{"kept inside on the right", box{900, 200, 2, 20}, 300, 150, 700, 220},
		{"kept inside on the left", box{-50, 200, 2, 20}, 300, 150, 0, 220},
		{"clamped when no room either way", box{100, 100, 2, 20}, 300, 790, 100, 10},
	} {
		x, y := popupPosition(c.cursor, c.w, c.h, area)
		if x != c.x || y != c.y {
			t.Errorf("%s: (%d, %d), want (%d, %d)", c.name, x, y, c.x, c.y)
		}
	}
	// Without an output the position is not clamped.
	if x, y := popupPosition(box{-5, 10, 2, 20}, 300, 150, box{}); x != -5 || y != 30 {
		t.Errorf("no area: (%d, %d)", x, y)
	}
}

func TestGrabForWithoutInputMethod(t *testing.T) {
	var r *imeRelay
	if r.grabFor(&keyboard{}) != nil {
		t.Fatal("nil relay returned a grab")
	}
	if (&imeRelay{}).grabFor(&keyboard{}) != nil {
		t.Fatal("relay without input method returned a grab")
	}
}
