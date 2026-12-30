package compositor

import "testing"

func mustRule(t *testing.T, args ...string) rule {
	t.Helper()
	r, err := parseRule(args)
	if err != nil {
		t.Fatalf("parseRule(%q): %v", args, err)
	}
	return r
}

func TestParseRuleErrors(t *testing.T) {
	for _, args := range [][]string{
		{"floating"},                         // no criterion
		{"app_id=foo"},                       // no action
		{"app_id=(", "floating"},             // bad regexp
		{"class=foo", "floating"},            // unknown criterion
		{"app_id=foo", "sideways"},           // unknown action
		{"app_id=foo", "workspace", "11"},    // bad workspace
		{"app_id=foo", "floating", "please"}, // extra words
		{"app_id=foo", "tearing"},            // on or off?
		{"app_id=foo", "tearing", "maybe"},
	} {
		if _, err := parseRule(args); err == nil {
			t.Errorf("parseRule(%q) succeeded", args)
		}
	}
}

func TestPlacementFor(t *testing.T) {
	rules := []rule{
		mustRule(t, "app_id=^zenity$", "floating"),
		mustRule(t, "app_id=^firefox$", "workspace", "2"),
		mustRule(t, "app_id=^firefox$", "title=Picture-in-Picture", "floating"),
		mustRule(t, "app_id=^mpv$", "fullscreen"),
		mustRule(t, "app_id=^$", "title=^$", "floating"),
		mustRule(t, "app_id=^zenity$", "title=^Big", "tab"), // later rule wins
	}
	p := placementFor(rules, "zenity", "Info")
	if p.floating == nil || !*p.floating || p.workspace != 0 || p.fullscreen {
		t.Errorf("zenity: %+v", p)
	}
	p = placementFor(rules, "zenity", "Big table")
	if p.floating == nil || *p.floating {
		t.Errorf("zenity Big: floating should be false")
	}
	p = placementFor(rules, "firefox", "Mozilla Firefox")
	if p.floating != nil || p.workspace != 2 {
		t.Errorf("firefox: %+v", p)
	}
	p = placementFor(rules, "firefox", "Picture-in-Picture")
	if p.floating == nil || !*p.floating || p.workspace != 2 {
		t.Errorf("firefox PiP: %+v", p)
	}
	if p = placementFor(rules, "mpv", "x"); !p.fullscreen {
		t.Errorf("mpv: %+v", p)
	}
	if p.tearing != nil {
		t.Errorf("mpv: tearing %v without a rule", *p.tearing)
	}
	tearing := []rule{
		mustRule(t, "app_id=^steam_app_", "tearing", "on"),
		mustRule(t, "app_id=^steam_app_7$", "tearing", "off"),
	}
	if p = placementFor(tearing, "steam_app_42", ""); p.tearing == nil || !*p.tearing {
		t.Error("steam_app_42: no tearing")
	}
	if p = placementFor(tearing, "steam_app_7", ""); p.tearing == nil || *p.tearing {
		t.Error("steam_app_7: tearing not turned off")
	}
	// Both criteria must match.
	if p = placementFor(rules, "", "splash"); p.floating != nil {
		t.Errorf("empty app_id with a title: %+v", p)
	}
	if p = placementFor(rules, "", ""); p.floating == nil || !*p.floating {
		t.Errorf("empty app_id and title: %+v", p)
	}
	// Unanchored expressions match anywhere, as in sway.
	if !mustRule(t, "title=fox", "tab").matches("x", "Firefox") {
		t.Error("unanchored match")
	}
}

func TestRuleCommandAndReloadState(t *testing.T) {
	s := &Server{}
	if _, err := s.runCommand([]string{"rule", "app_id=^zenity$", "floating"}); err != nil {
		t.Fatal(err)
	}
	out, err := s.runCommand([]string{"rules"})
	if err != nil || out != "app_id=^zenity$ floating" {
		t.Fatalf("rules = %q, %v", out, err)
	}
	if _, err := s.runCommand([]string{"rule", "zenity"}); err == nil {
		t.Error("rule without criteria succeeded")
	}
}

func TestWorkspaceNames(t *testing.T) {
	s := &Server{}
	if _, err := s.runCommand([]string{"workspace", "2", "name", "web", "dev"}); err != nil {
		t.Fatal(err)
	}
	if s.wsNames[1] != "web dev" || workspaceLabel(2, s.wsNames[1]) != "2:web dev" {
		t.Errorf("name = %q", s.wsNames[1])
	}
	s.runCommand([]string{"workspace", "2", "name"})
	if workspaceLabel(2, s.wsNames[1]) != "2" {
		t.Errorf("name not removed: %q", s.wsNames[1])
	}
	if _, err := s.runCommand([]string{"workspace", "11", "name", "x"}); err == nil {
		t.Error("workspace 11 name succeeded")
	}
}
