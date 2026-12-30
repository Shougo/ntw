package compositor

import "testing"

func TestParseOutputCommand(t *testing.T) {
	c, err := parseOutputCommand([]string{"eDP-1", "scale", "1.25"})
	if err != nil || c.scale != 1.25 || c.target != "eDP-1" || c.power != powerNone {
		t.Fatalf("scale: %+v, %v", c, err)
	}
	c, err = parseOutputCommand([]string{"*", "power", "toggle"})
	if err != nil || c.power != powerToggle || !c.matches("HDMI-A-1") {
		t.Fatalf("power: %+v, %v", c, err)
	}
	c, err = parseOutputCommand([]string{"eDP-1", "tearing", "on"})
	if err != nil || c.tearing == nil || !*c.tearing || c.scale != 0 || c.power != powerNone {
		t.Fatalf("tearing: %+v, %v", c, err)
	}
	for _, args := range [][]string{
		{"eDP-1"},
		{"eDP-1", "tearing", "maybe"},
		{"eDP-1", "scale", "0.1"},
		{"eDP-1", "scale", "big"},
		{"eDP-1", "power", "maybe"},
		{"eDP-1", "mode", "1920x1080"},
	} {
		if _, err := parseOutputCommand(args); err == nil {
			t.Errorf("parseOutputCommand(%q) succeeded", args)
		}
	}
}

func TestPowerState(t *testing.T) {
	on := outputCommand{power: powerOn}
	off := outputCommand{power: powerOff}
	tog := outputCommand{power: powerToggle}
	if !on.powerState(false) || off.powerState(true) || tog.powerState(true) || !tog.powerState(false) {
		t.Error("powerState")
	}
	if (outputCommand{}).powerState(true) != true {
		t.Error("no power change")
	}
}

func TestScaleFor(t *testing.T) {
	scales := map[string]float64{"*": 1.5, "eDP-1": 1.25}
	if scaleFor(scales, "eDP-1") != 1.25 || scaleFor(scales, "HDMI-A-1") != 1.5 {
		t.Error("scaleFor")
	}
	if scaleFor(map[string]float64{}, "x") != 0 {
		t.Error("no scale")
	}
}

func TestOutputCommandWithoutOutputs(t *testing.T) {
	s := &Server{}
	if out, err := s.runCommand([]string{"output"}); err != nil || out != "" {
		t.Errorf("output list: %q, %v", out, err)
	}
	// A scale for an output not plugged in is kept for later.
	if _, err := s.runCommand([]string{"output", "HDMI-A-1", "scale", "2"}); err != nil {
		t.Fatal(err)
	}
	if scaleFor(s.outputScales, "HDMI-A-1") != 2 {
		t.Error("scale not kept")
	}
	// Power needs the output to be there.
	if _, err := s.runCommand([]string{"output", "HDMI-A-1", "power", "off"}); err == nil {
		t.Error("power on a missing output succeeded")
	}
	// "*" with no outputs is fine.
	if _, err := s.runCommand([]string{"output", "*", "power", "off"}); err != nil {
		t.Error(err)
	}
}

func TestParseOutputPrimaryEnable(t *testing.T) {
	c, err := parseOutputCommand([]string{"HDMI-A-1", "primary"})
	if err != nil || !c.primary {
		t.Fatalf("primary: %+v, %v", c, err)
	}
	c, err = parseOutputCommand([]string{"eDP-1", "disable"})
	if err != nil || c.enable == nil || *c.enable {
		t.Fatalf("disable: %+v, %v", c, err)
	}
	c, err = parseOutputCommand([]string{"*", "enable"})
	if err != nil || c.enable == nil || !*c.enable {
		t.Fatalf("enable: %+v, %v", c, err)
	}
	for _, args := range [][]string{{"*", "primary"}, {"eDP-1", "off"}} {
		if _, err := parseOutputCommand(args); err == nil {
			t.Errorf("parseOutputCommand(%q) succeeded", args)
		}
	}
}

func TestPickPrimary(t *testing.T) {
	both := []string{"eDP-1", "HDMI-A-1"}
	for _, c := range []struct {
		usable             []string
		preferred, current string
		want               string
	}{
		{both, "HDMI-A-1", "eDP-1", "HDMI-A-1"},                    // the preferred one, once plugged in
		{[]string{"eDP-1"}, "HDMI-A-1", "eDP-1", "eDP-1"},          // preferred not plugged in
		{both, "", "eDP-1", "eDP-1"},                               // no preference: stay
		{[]string{"HDMI-A-1"}, "", "eDP-1", "HDMI-A-1"},            // current disabled: move
		{both, "", "HDMI-A-1", "eDP-1"},                            // built-in enabled again: back
		{[]string{"HDMI-A-1", "DP-1"}, "", "HDMI-A-1", "HDMI-A-1"}, // no built-in: stay
		{both, "", "", "eDP-1"},                                    // built-in screen first
		{[]string{"HDMI-A-1", "DP-1"}, "", "", "DP-1"},             // else first by name
		{[]string{"DP-1", "LVDS-1"}, "", "", "LVDS-1"},
		{nil, "eDP-1", "eDP-1", ""},
	} {
		if got := pickPrimary(c.usable, c.preferred, c.current); got != c.want {
			t.Errorf("pickPrimary(%q, %q, %q) = %q, want %q", c.usable, c.preferred, c.current, got, c.want)
		}
	}
}
