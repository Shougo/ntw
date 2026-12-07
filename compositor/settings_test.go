package compositor

import "testing"

func TestKeyValues(t *testing.T) {
	kv, err := keyValues([]string{"layout", "us", "options", "ctrl:nocaps"}, "layout", "options")
	if err != nil || kv["layout"] != "us" || kv["options"] != "ctrl:nocaps" {
		t.Fatalf("kv = %v, %v", kv, err)
	}
	if _, err := keyValues([]string{"layout"}, "layout"); err == nil {
		t.Error("odd number of words accepted")
	}
	if _, err := keyValues(nil, "layout"); err == nil {
		t.Error("no words accepted")
	}
	if _, err := keyValues([]string{"colour", "red"}, "layout"); err == nil {
		t.Error("unknown key accepted")
	}
}

func TestXKBNamesSetKeepsOthers(t *testing.T) {
	n := xkbNames{layout: "us"}
	n.set(map[string]string{"options": "ctrl:nocaps"})
	if n.layout != "us" || n.options != "ctrl:nocaps" {
		t.Fatalf("names = %+v", n)
	}
}

func TestParseRepeat(t *testing.T) {
	r, err := parseRepeat([]string{"50", "180"})
	if err != nil || r != (repeat{rate: 50, delay: 180}) {
		t.Fatalf("repeat = %+v, %v", r, err)
	}
	for _, args := range [][]string{{"50"}, {"x", "180"}, {"50", "-1"}} {
		if _, err := parseRepeat(args); err == nil {
			t.Errorf("parseRepeat(%q) succeeded", args)
		}
	}
}

func TestTouchpadSet(t *testing.T) {
	var tp touchpadConfig
	err := tp.set(map[string]string{"accel": "0.5", "tap": "on", "natural-scroll": "off"})
	if err != nil {
		t.Fatal(err)
	}
	if tp.accel == nil || *tp.accel != 0.5 || tp.tap == nil || !*tp.tap ||
		tp.naturalScroll == nil || *tp.naturalScroll || tp.dwt != nil {
		t.Fatalf("touchpad = %+v", tp)
	}

	// A bad value leaves the previous settings untouched.
	if err := tp.set(map[string]string{"tap": "off", "accel": "2"}); err == nil {
		t.Fatal("accel 2 accepted")
	}
	if !*tp.tap {
		t.Fatal("tap changed although the command failed")
	}
	if err := tp.set(map[string]string{"dwt": "maybe"}); err == nil {
		t.Fatal("dwt maybe accepted")
	}
}

func TestNewKeymap(t *testing.T) {
	keymap, err := newKeymap(xkbNames{layout: "us", options: "ctrl:nocaps,altwin:swap_lalt_lwin"})
	if err != nil {
		t.Skipf("no usable xkb data here: %v", err)
	}
	freeKeymap(keymap)

	if _, err := newKeymap(xkbNames{layout: "no-such-layout"}); err == nil {
		t.Fatal("an unknown layout compiled")
	}
}
