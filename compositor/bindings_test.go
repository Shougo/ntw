package compositor

import (
	"strings"
	"testing"
)

// modsOf returns the modifier bits of spec, which must not use "mod".
func modsOf(t *testing.T, spec string) uint32 {
	t.Helper()
	m, useMod, _, err := parseKeys(spec)
	if err != nil || useMod {
		t.Fatalf("parseKeys(%q) = %v, %v, %v", spec, m, useMod, err)
	}
	return m
}

func TestParseKeysAliasesAndCase(t *testing.T) {
	a, _, symA, err := parseKeys("Super+Shift+Return")
	if err != nil {
		t.Fatal(err)
	}
	b, _, symB, err := parseKeys("mod4+shift+return")
	if err != nil {
		t.Fatal(err)
	}
	if a != b || symA != symB {
		t.Fatalf("Super+Shift+Return = (%#x, %#x), mod4+shift+return = (%#x, %#x)", a, symA, b, symB)
	}

	// Keys are stored in lower case, as runBinding looks them up.
	_, _, upper, _ := parseKeys("super+E")
	_, _, lower, _ := parseKeys("super+e")
	if upper != lower {
		t.Fatalf("E = %#x, e = %#x", upper, lower)
	}

	m, useMod, _, err := parseKeys("XF86AudioMute")
	if err != nil || m != 0 || useMod {
		t.Fatalf("XF86AudioMute = %#x, %v, %v", m, useMod, err)
	}
}

func TestParseKeysErrors(t *testing.T) {
	for _, spec := range []string{"hyper+a", "mod+", "super+NoSuchKey"} {
		if _, _, _, err := parseKeys(spec); err == nil {
			t.Errorf("parseKeys(%q) succeeded", spec)
		}
	}
}

func TestBindFindAndMod(t *testing.T) {
	s := &Server{mod: modsOf(t, "super+a")}
	if err := s.bind("mod+j", []string{"tab", "next"}); err != nil {
		t.Fatal(err)
	}
	_, _, j, _ := parseKeys("j")

	super := modsOf(t, "super+a")
	alt := modsOf(t, "alt+a")
	if b := s.findBinding(super, j, false); b == nil || strings.Join(b.args, " ") != "tab next" {
		t.Fatalf("super+j = %+v", b)
	}
	if b := s.findBinding(alt, j, false); b != nil {
		t.Fatalf("alt+j matched %+v while mod is super", b)
	}

	// "mod" is resolved at key press time: changing it moves the binding.
	s.mod = alt
	if b := s.findBinding(alt, j, false); b == nil {
		t.Fatal("alt+j did not match after mod became alt")
	}
}

func TestBindReplacesAndUnbind(t *testing.T) {
	s := &Server{mod: modsOf(t, "super+a")}
	s.bind("mod+q", []string{"close"})
	s.bind("Mod+Q", []string{"exit"})
	if len(s.bindings) != 1 || s.bindings[0].args[0] != "exit" {
		t.Fatalf("bindings = %+v, want one binding to exit", s.bindings)
	}
	if err := s.unbind("mod+q"); err != nil {
		t.Fatal(err)
	}
	if len(s.bindings) != 0 {
		t.Fatalf("bindings = %+v after unbind", s.bindings)
	}
	if err := s.unbind("mod+q"); err == nil {
		t.Fatal("unbind of a missing binding succeeded")
	}
}

func TestBindRejectsUnknownCommand(t *testing.T) {
	s := &Server{}
	if err := s.bind("super+x", []string{"frobnicate"}); err == nil {
		t.Fatal("bind accepted an unknown command")
	}
}

func TestRunCommandErrors(t *testing.T) {
	s := &Server{}
	if _, err := s.runCommand(nil); err == nil {
		t.Error("empty command succeeded")
	}
	if _, err := s.runCommand([]string{"nope"}); err == nil {
		t.Error("unknown command succeeded")
	}
	_, err := s.runCommand([]string{"tab", "sideways"})
	if err == nil || !strings.Contains(err.Error(), "usage: tab next|prev|move left|move right") {
		t.Errorf("tab sideways error = %v, want the usage", err)
	}
	if _, err := s.runCommand([]string{"version", "999"}); err == nil {
		t.Error("version mismatch succeeded")
	}
	if _, err := s.runCommand([]string{"set", "mod", "hyper"}); err == nil {
		t.Error("set mod hyper succeeded")
	}
}

func TestWorkspaceCommandErrors(t *testing.T) {
	s := &Server{}
	for _, args := range [][]string{
		{"workspace"},
		{"workspace", "0"},
		{"workspace", "11"},
		{"workspace", "sideways"},
		{"tab", "move", "workspace", "x"},
	} {
		if _, err := s.runCommand(args); err == nil {
			t.Errorf("%q succeeded", args)
		}
	}
	if n, err := workspaceNumber("10"); err != nil || n != 10 {
		t.Errorf("workspaceNumber(10) = %d, %v", n, err)
	}
}

func TestInhibitedBindings(t *testing.T) {
	s := &Server{mod: modsOf(t, "super+a")}
	if _, err := s.runCommand([]string{"bind", "--inhibited", "mod+Escape", "shortcuts-inhibitor", "toggle"}); err != nil {
		t.Fatal(err)
	}
	s.bind("mod+j", []string{"tab", "next"})
	_, _, esc, _ := parseKeys("Escape")
	_, _, j, _ := parseKeys("j")
	super := modsOf(t, "super+a")
	// While shortcuts are inhibited only --inhibited bindings run.
	if s.findBinding(super, j, true) != nil {
		t.Error("plain binding ran while inhibited")
	}
	if s.findBinding(super, esc, true) == nil || s.findBinding(super, esc, false) == nil {
		t.Error("--inhibited binding did not run")
	}
	out, _ := s.runCommand([]string{"bindings"})
	if !strings.Contains(out, "--inhibited mod+Escape\tshortcuts-inhibitor toggle") {
		t.Errorf("bindings = %q", out)
	}
	if _, err := s.runCommand([]string{"bind", "--inhibited", "mod+x"}); err == nil {
		t.Error("bind --inhibited without a command succeeded")
	}
	// No window asked: the command does nothing and does not fail.
	if _, err := s.runCommand([]string{"shortcuts-inhibitor", "toggle"}); err != nil {
		t.Error(err)
	}
	if _, err := s.runCommand([]string{"shortcuts-inhibitor", "maybe"}); err == nil {
		t.Error("shortcuts-inhibitor maybe succeeded")
	}
}
