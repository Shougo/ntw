package compositor

import "testing"

func TestBindSwitch(t *testing.T) {
	s := &Server{}
	if _, err := s.runCommand([]string{"bindswitch", "lid:on", "output", "eDP-1", "disable"}); err != nil {
		t.Fatal(err)
	}
	if got := s.switchBindings["lid:on"]; len(got) != 3 || got[0] != "output" {
		t.Errorf("lid:on = %q", got)
	}
	for _, args := range [][]string{
		{"bindswitch", "lid", "exit"},
		{"bindswitch", "lid:closed", "exit"},
		{"bindswitch", "keypad:on", "exit"},
		{"bindswitch", "lid:on", "frobnicate"},
		{"bindswitch", "lid:on"},
	} {
		if _, err := s.runCommand(args); err == nil {
			t.Errorf("%q succeeded", args)
		}
	}
}
