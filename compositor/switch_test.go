package compositor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBindSwitch(t *testing.T) {
	lidStateFiles = filepath.Join(t.TempDir(), "none")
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

func TestParseLidState(t *testing.T) {
	for in, want := range map[string]string{
		"state:      closed\n": "on",
		"state:      open\n":   "off",
		"":                     "",
		"state: ajar\n":        "",
	} {
		if got := parseLidState(in); got != want {
			t.Errorf("parseLidState(%q) = %q, want %q", in, got, want)
		}
	}
}

// A lid already closed when "bindswitch lid:on" is set runs the command
// then; a lid that is open does not.
func TestBindSwitchCurrentState(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "LID"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "LID", "state")
	lidStateFiles = filepath.Join(dir, "*", "state")
	t.Cleanup(func() { lidStateFiles = "/proc/acpi/button/lid/*/state" })
	const name = "NTW_TEST_LID"
	t.Setenv(name, "")
	for _, c := range []struct {
		state, want string
	}{
		{"state:      open\n", ""},
		{"state:      closed\n", "closed"},
	} {
		os.Unsetenv(name)
		if err := os.WriteFile(file, []byte(c.state), 0o644); err != nil {
			t.Fatal(err)
		}
		s := &Server{}
		if _, err := s.runCommand([]string{"bindswitch", "lid:on", "setenv", name, "closed"}); err != nil {
			t.Fatal(err)
		}
		if got := os.Getenv(name); got != c.want {
			t.Errorf("lid %q: %s = %q, want %q", c.state, name, got, c.want)
		}
	}
	// A toggle seen since wins over the file.
	s := &Server{switchStates: map[string]string{"lid": "off"}}
	os.Unsetenv(name)
	if _, err := s.runCommand([]string{"bindswitch", "lid:on", "setenv", name, "closed"}); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(name); got != "" {
		t.Errorf("after an open toggle: %s = %q", name, got)
	}
}
