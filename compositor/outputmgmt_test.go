package compositor

import "testing"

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
