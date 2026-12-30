package compositor

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// "output" commands, like sway's:
//
//	output                       list the outputs
//	output NAME|* power on|off|toggle
//	output NAME|* scale FACTOR   e.g. 1, 1.25, 2
//	output NAME|* tearing on|off let fullscreen games tear (tearing.go)
//	output NAME primary          show the tabs and bars on NAME
//	output NAME|* enable|disable use an output or not
//
// NAME is an output name such as eDP-1; * is every output. A scale,
// tearing and the primary output are remembered and applied again to an output
// plugged in later; power, enable and disable act on the outputs there
// now. power is for swayidle: windows stay where they are. disable stops
// using the output: windows move to another one.
type outputCommand struct {
	target  string // name or "*"
	power   powerAction
	scale   float64 // 0 when the command sets no scale
	primary bool
	enable  *bool // nil when the command neither enables nor disables
	tearing *bool // nil when the command says nothing about tearing
}

type powerAction int

const (
	powerNone powerAction = iota
	powerOn
	powerOff
	powerToggle
)

// Scales outside this range are refused: below, text gets unreadable;
// above, a laptop screen holds almost nothing.
const (
	minScale = 0.5
	maxScale = 4.0
)

func parseOutputCommand(args []string) (outputCommand, error) {
	if len(args) == 2 {
		c := outputCommand{target: args[0]}
		switch args[1] {
		case "primary":
			if c.target == "*" {
				return c, fmt.Errorf("primary: name one output")
			}
			c.primary = true
		case "enable", "disable":
			on := args[1] == "enable"
			c.enable = &on
		default:
			return c, fmt.Errorf("unknown output setting %q (want primary, enable or disable)", args[1])
		}
		return c, nil
	}
	if len(args) != 3 {
		return outputCommand{}, fmt.Errorf("want NAME|* power on|off|toggle, NAME|* scale FACTOR, NAME|* tearing on|off, NAME primary or NAME|* enable|disable")
	}
	c := outputCommand{target: args[0]}
	switch args[1] {
	case "power":
		switch args[2] {
		case "on":
			c.power = powerOn
		case "off":
			c.power = powerOff
		case "toggle":
			c.power = powerToggle
		default:
			return c, fmt.Errorf("power: want on, off or toggle, not %q", args[2])
		}
	case "scale":
		f, err := strconv.ParseFloat(args[2], 64)
		if err != nil || f < minScale || f > maxScale {
			return c, fmt.Errorf("scale: want a number from %g to %g, not %q", minScale, maxScale, args[2])
		}
		c.scale = f
	case "tearing":
		on, err := parseOnOff(args[2])
		if err != nil {
			return c, fmt.Errorf("tearing: %v", err)
		}
		c.tearing = &on
	default:
		return c, fmt.Errorf("unknown output setting %q (want power, scale or tearing)", args[1])
	}
	return c, nil
}

// matches says whether the command is for the output named name.
func (c outputCommand) matches(name string) bool {
	return c.target == "*" || c.target == name
}

// powerState returns whether an output that is on (cur) should be on
// after the command.
func (c outputCommand) powerState(cur bool) bool {
	switch c.power {
	case powerOn:
		return true
	case powerOff:
		return false
	case powerToggle:
		return !cur
	}
	return cur
}

// scaleFor returns the scale remembered for the output named name: its
// own, or else the one for "*"; 0 when none.
func scaleFor(scales map[string]float64, name string) float64 {
	if f, ok := scales[name]; ok {
		return f
	}
	return scales["*"]
}

// pickPrimary returns the name of the output to show the tabs and bars
// on, among the usable ones (on and not disabled): the preferred one,
// else a laptop's built-in screen, else the current one, else the first
// by name, so the choice does not depend on the order outputs were found
// in. "" when none is usable. The built-in screen comes before the
// current output so that the tabs come back to it when it is enabled
// again (the lid is opened); and by name alone, HDMI-A-1 would come
// before eDP-1 and take the tabs when the session starts with a monitor
// plugged in.
func pickPrimary(usable []string, preferred, current string) string {
	if slices.Contains(usable, preferred) {
		return preferred
	}
	if len(usable) == 0 {
		return ""
	}
	// The order outputs are placed in, left to right: built-in screens
	// first, then by name.
	first := autoOrder(usable)[0]
	if !isBuiltIn(first) && slices.Contains(usable, current) {
		return current
	}
	return first
}

// autoOrder returns names in the order outputs are placed left to
// right: the built-in screens first, as they come first for the tabs,
// then the others, each by name.
func autoOrder(names []string) []string {
	out := slices.Clone(names)
	slices.SortStableFunc(out, func(a, b string) int {
		if ba, bb := isBuiltIn(a), isBuiltIn(b); ba != bb {
			if ba {
				return -1
			}
			return 1
		}
		return cmp.Compare(a, b)
	})
	return out
}

// isBuiltIn says whether the output named name is a laptop's own screen,
// by its DRM connector type (eDP, LVDS or DSI), as sway and wlroots tell
// them apart.
func isBuiltIn(name string) bool {
	for _, p := range []string{"eDP-", "LVDS-", "DSI-"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
