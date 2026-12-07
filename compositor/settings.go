package compositor

import (
	"fmt"
	"strconv"
)

// Parsing for the "keyboard" and "touchpad" commands. Everything here is
// plain Go, so it is tested without wlroots.

// keyValues parses "key value key value ..." and checks every key against
// allowed. A key given twice keeps the last value.
func keyValues(args []string, allowed ...string) (map[string]string, error) {
	if len(args) == 0 || len(args)%2 != 0 {
		return nil, fmt.Errorf("want pairs of setting and value")
	}
	ok := map[string]bool{}
	for _, k := range allowed {
		ok[k] = true
	}
	kv := map[string]string{}
	for i := 0; i < len(args); i += 2 {
		if !ok[args[i]] {
			return nil, fmt.Errorf("unknown setting %q", args[i])
		}
		kv[args[i]] = args[i+1]
	}
	return kv, nil
}

func parseOnOff(s string) (bool, error) {
	switch s {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("want on or off, not %q", s)
}

// xkbNames are the xkb rule names of the keymap. Empty fields mean the
// xkbcommon default (or the XKB_DEFAULT_* environment variables).
type xkbNames struct {
	rules, model, layout, variant, options string
}

func (n *xkbNames) set(kv map[string]string) {
	for k, v := range kv {
		switch k {
		case "rules":
			n.rules = v
		case "model":
			n.model = v
		case "layout":
			n.layout = v
		case "variant":
			n.variant = v
		case "options":
			n.options = v
		}
	}
}

// repeat is the key repeat rate (keys per second) and delay (ms). The
// default is what sway and most compositors use.
type repeat struct {
	rate, delay int
}

var defaultRepeat = repeat{rate: 25, delay: 600}

func parseRepeat(args []string) (repeat, error) {
	if len(args) != 2 {
		return repeat{}, fmt.Errorf("want rate and delay")
	}
	rate, err := strconv.Atoi(args[0])
	if err != nil || rate < 0 {
		return repeat{}, fmt.Errorf("bad rate %q", args[0])
	}
	delay, err := strconv.Atoi(args[1])
	if err != nil || delay < 0 {
		return repeat{}, fmt.Errorf("bad delay %q", args[1])
	}
	return repeat{rate: rate, delay: delay}, nil
}

// touchpadConfig holds the touchpad settings given so far. A nil field was
// never set and is left at the libinput default.
type touchpadConfig struct {
	accel                   *float64
	tap, dwt, naturalScroll *bool
}

func (t *touchpadConfig) set(kv map[string]string) error {
	// Parse everything first, so a bad value changes nothing.
	next := *t
	for k, v := range kv {
		switch k {
		case "accel":
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || f < -1 || f > 1 {
				return fmt.Errorf("accel wants a number from -1 to 1, not %q", v)
			}
			next.accel = &f
		case "tap", "dwt", "natural-scroll":
			b, err := parseOnOff(v)
			if err != nil {
				return fmt.Errorf("%s: %v", k, err)
			}
			switch k {
			case "tap":
				next.tap = &b
			case "dwt":
				next.dwt = &b
			case "natural-scroll":
				next.naturalScroll = &b
			}
		}
	}
	*t = next
	return nil
}
