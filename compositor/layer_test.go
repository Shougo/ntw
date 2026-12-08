package compositor

import (
	"slices"
	"testing"
)

func TestLayerOrder(t *testing.T) {
	ls := []layerInfo{
		0: {layer: 0, ready: true},                   // wallpaper
		1: {layer: 2, exclusive: true, ready: true},  // panel in top
		2: {layer: 3, ready: true},                   // notification
		3: {layer: 3, exclusive: true, ready: false}, // not committed yet
		4: {layer: 1, exclusive: true, ready: true},  // panel in bottom
		5: {layer: 2, ready: true},                   // launcher
	}
	got := layerOrder(ls)
	// Exclusive ones from overlay down, then the rest from overlay down;
	// the uncommitted surface is left out.
	want := []int{1, 4, 2, 5, 0}
	if !slices.Equal(got, want) {
		t.Fatalf("layerOrder = %v, want %v", got, want)
	}
}
