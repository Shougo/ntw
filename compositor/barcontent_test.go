package compositor

import (
	"image/color"
	"testing"

	"github.com/Shougo/ntw/bar"
)

func TestBarContentEqual(t *testing.T) {
	f1, f2 := &bar.Font{}, &bar.Font{}
	base := func() barContent {
		return barContent{
			w:      800,
			font:   f1,
			tabs:   []bar.Tab{{Title: "a", Focused: true}},
			wss:    []bar.Workspace{{Name: "1"}},
			blocks: []bar.Block{{FullText: "12:00", Color: color.NRGBA{1, 2, 3, 255}}},
		}
	}
	if !base().equal(base()) {
		t.Error("same content: not equal")
	}
	if (barContent{}).equal(barContent{}) {
		t.Error("nothing drawn yet: equal")
	}
	for name, change := range map[string]func(*barContent){
		"width":       func(c *barContent) { c.w = 801 },
		"font":        func(c *barContent) { c.font = f2 },
		"title":       func(c *barContent) { c.tabs[0].Title = "b" },
		"focus":       func(c *barContent) { c.tabs[0].Focused = false },
		"urgent":      func(c *barContent) { c.wss[0].Urgent = true },
		"block text":  func(c *barContent) { c.blocks[0].FullText = "12:01" },
		"block color": func(c *barContent) { c.blocks[0].Color = color.NRGBA{1, 2, 4, 255} },
		"more tabs":   func(c *barContent) { c.tabs = append(c.tabs, bar.Tab{Title: "c"}) },
	} {
		c := base()
		change(&c)
		if base().equal(c) {
			t.Errorf("%s changed: still equal", name)
		}
	}
}
