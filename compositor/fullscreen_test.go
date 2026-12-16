package compositor

import "testing"

func TestFullscreenArg(t *testing.T) {
	for _, c := range []struct {
		cur  bool
		args []string
		want bool
	}{
		{false, nil, true},
		{true, nil, false},
		{false, []string{"toggle"}, true},
		{true, []string{"enable"}, true},
		{false, []string{"enable"}, true},
		{true, []string{"disable"}, false},
	} {
		got, err := toggleArg(c.cur, c.args)
		if err != nil || got != c.want {
			t.Errorf("toggleArg(%v, %q) = %v, %v; want %v", c.cur, c.args, got, err, c.want)
		}
	}
	for _, args := range [][]string{{"on"}, {"enable", "now"}} {
		if _, err := toggleArg(false, args); err == nil {
			t.Errorf("toggleArg(%q) succeeded", args)
		}
	}
}

func TestFullscreenCommandWithoutWindow(t *testing.T) {
	s := &Server{}
	if _, err := s.runCommand([]string{"fullscreen"}); err != nil {
		t.Errorf("fullscreen with no window: %v", err)
	}
	if _, err := s.runCommand([]string{"fullscreen", "sideways"}); err == nil {
		t.Error("fullscreen sideways succeeded")
	}
	if _, err := s.runCommand([]string{"floating"}); err != nil {
		t.Errorf("floating with no window: %v", err)
	}
	if _, err := s.runCommand([]string{"floating", "up"}); err == nil {
		t.Error("floating up succeeded")
	}
}
