package compositor

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestSetenvUnsetenv(t *testing.T) {
	const name = "NTW_TEST_SETENV"
	t.Setenv(name, "") // restored after the test
	os.Unsetenv(name)

	if _, err := cmdSetenv(nil, []string{name, "a b"}); err != nil {
		t.Fatal(err)
	}
	if v := os.Getenv(name); v != "a b" {
		t.Fatalf("%s = %q", name, v)
	}
	// A spawned program sees it: spawn does not set cmd.Env.
	out, err := exec.Command("/bin/sh", "-c", "printf %s \"$"+name+"\"").Output()
	if err != nil || string(out) != "a b" {
		t.Fatalf("child sees %q, %v", out, err)
	}
	if _, err := cmdUnsetenv(nil, []string{name}); err != nil {
		t.Fatal(err)
	}
	if _, ok := os.LookupEnv(name); ok {
		t.Fatalf("%s still set", name)
	}
}

func TestSetenvRejects(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"A"},
		{"A", "b", "c"},
		{"", "b"},
		{"A=B", "c"},
		{"A", "b\x00"},
		{"WAYLAND_DISPLAY", "wayland-9"},
		{"NTW_SOCK", "/tmp/x"},
	} {
		if _, err := cmdSetenv(nil, args); err == nil {
			t.Errorf("setenv %q accepted", args)
		}
	}
	for _, args := range [][]string{nil, {"A", "B"}, {"A=B"}, {"WAYLAND_DISPLAY"}, {"NTW_SOCK"}} {
		if _, err := cmdUnsetenv(nil, args); err == nil {
			t.Errorf("unsetenv %q accepted", args)
		}
	}
}

func TestEnvCommandsRegistered(t *testing.T) {
	for _, name := range []string{"setenv", "unsetenv"} {
		c, ok := commands[name]
		if !ok || !strings.HasPrefix(c.usage, name+" ") {
			t.Errorf("%s: %+v, %v", name, c, ok)
		}
	}
}
