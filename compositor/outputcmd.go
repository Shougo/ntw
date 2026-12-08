package compositor

import (
	"fmt"
	"strconv"
)

// "output" commands, like sway's:
//
//	output                       list the outputs
//	output NAME|* power on|off|toggle
//	output NAME|* scale FACTOR   e.g. 1, 1.25, 2
//
// NAME is an output name such as eDP-1; * is every output. A scale is
// remembered and applied again to an output plugged in later; power acts
// on the outputs there now, as swayidle wants.
type outputCommand struct {
	target string // name or "*"
	power  powerAction
	scale  float64 // 0 when the command sets no scale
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
	if len(args) != 3 {
		return outputCommand{}, fmt.Errorf("want NAME|* power on|off|toggle, or NAME|* scale FACTOR")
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
	default:
		return c, fmt.Errorf("unknown output setting %q (want power or scale)", args[1])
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
