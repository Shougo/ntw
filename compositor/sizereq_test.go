package compositor

import "testing"

func TestSizeRequest(t *testing.T) {
	var r sizeRequest
	for i, c := range []struct {
		w, h int
		need bool
	}{
		{0, 0, true},      // the first request is always sent, 0×0 included
		{0, 0, false},     // the same again is not
		{800, 600, true},  // a new size is
		{800, 600, false}, // arrange running again changes nothing
		{800, 601, true},  // one pixel is a change
		{400, 300, true},
		{800, 601, true}, // back to an earlier size is a change too
	} {
		if got := r.need(c.w, c.h); got != c.need {
			t.Errorf("step %d: need(%d, %d) = %v, want %v", i, c.w, c.h, got, c.need)
		}
	}
}
