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

func TestWorkspacesContains(t *testing.T) {
	var w workspaces[int]
	w.add(1)
	w.switchTo(3)
	w.add(2)
	if !w.contains(1) || !w.contains(2) || w.contains(3) {
		t.Errorf("contains: 1=%v 2=%v 3=%v", w.contains(1), w.contains(2), w.contains(3))
	}
	w.remove(1)
	if w.contains(1) {
		t.Error("removed view still contained")
	}
}
