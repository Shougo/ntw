package compositor

import (
	"slices"
	"testing"
)

func TestCheckOutputPlan(t *testing.T) {
	for _, tc := range []struct {
		name  string
		heads []headPlan
		ok    bool
	}{
		{"both on", []headPlan{{"eDP-1", true, 1}, {"HDMI-A-1", true, 1.5}}, true},
		{"laptop closed", []headPlan{{"eDP-1", false, 1}, {"HDMI-A-1", true, 1}}, true},
		{"a disabled output's scale is not checked", []headPlan{{"eDP-1", true, 1}, {"HDMI-A-1", false, 0}}, true},
		{"every output off", []headPlan{{"eDP-1", false, 1}, {"HDMI-A-1", false, 1}}, false},
		{"no output", nil, false},
		{"scale too small", []headPlan{{"eDP-1", true, 0.25}}, false},
		{"scale too large", []headPlan{{"eDP-1", true, 5}}, false},
		{"scale left as it is (output NAME enable)", []headPlan{{"eDP-1", true, 0}}, true},
	} {
		if err := checkOutputPlan(tc.heads); (err == nil) != tc.ok {
			t.Errorf("%s: checkOutputPlan = %v", tc.name, err)
		}
	}
}

func TestBoxOverlaps(t *testing.T) {
	edp := box{0, 0, 1920, 1080}
	for _, tc := range []struct {
		b    box
		want bool
	}{
		{box{0, 0, 2160, 1350}, true},     // HDMI-A-1 enabled at 0,0
		{box{1920, 0, 2160, 1350}, false}, // right of eDP-1
		{box{1919, 0, 2160, 1350}, true},
		{box{0, 1080, 1920, 1080}, false}, // below
		{box{0, 0, 0, 0}, false},          // not in the layout
	} {
		if got := edp.overlaps(tc.b); got != tc.want {
			t.Errorf("%v.overlaps(%v) = %v", edp, tc.b, got)
		}
		if got := tc.b.overlaps(edp); got != tc.want {
			t.Errorf("%v.overlaps(%v) = %v", tc.b, edp, got)
		}
	}
}

func TestAutoOrder(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		// The lid was closed and opened: eDP-1 was added again last.
		{[]string{"HDMI-A-1", "eDP-1"}, []string{"eDP-1", "HDMI-A-1"}},
		{[]string{"eDP-1", "HDMI-A-1"}, []string{"eDP-1", "HDMI-A-1"}},
		{[]string{"HDMI-A-2", "DP-1", "HDMI-A-1"}, []string{"DP-1", "HDMI-A-1", "HDMI-A-2"}},
		{[]string{"HEADLESS-2", "HEADLESS-1"}, []string{"HEADLESS-1", "HEADLESS-2"}},
		{nil, nil},
	} {
		if got := autoOrder(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("autoOrder(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCommitOrder(t *testing.T) {
	plans := []headPlan{
		{"eDP-1", false, 1}, // the lid closes
		{"HDMI-A-1", true, 1},
		{"DP-1", false, 1},
		{"DP-2", true, 2},
	}
	// The outputs in use afterwards first: should a commit fail, the
	// outputs in use before stay on.
	if got, want := commitOrder(plans), []int{1, 3, 0, 2}; !slices.Equal(got, want) {
		t.Errorf("commitOrder = %v, want %v", got, want)
	}
	if got := commitOrder(nil); len(got) != 0 {
		t.Errorf("commitOrder(nil) = %v", got)
	}
}
