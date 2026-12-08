package compositor

import (
	"slices"
	"testing"
)

func TestWorkspacesSwitchAndAdd(t *testing.T) {
	var w workspaces[string]
	if w.number() != 1 {
		t.Fatalf("start on %d, want 1", w.number())
	}
	w.add("a")
	if !w.switchTo(3) || w.number() != 3 {
		t.Fatal("switch to 3 failed")
	}
	if _, ok := w.current().current(); ok {
		t.Fatal("workspace 3 is not empty")
	}
	w.add("b")
	if w.switchTo(0) || w.switchTo(11) {
		t.Fatal("switched to a workspace out of range")
	}
	w.switchTo(1)
	check(t, w.current(), []string{"a"}, "a")
}

func TestWorkspacesStepSkipsEmpty(t *testing.T) {
	var w workspaces[string]
	w.add("a") // 1
	w.switchTo(4)
	w.add("b") // 4
	w.switchTo(9)
	w.add("c") // 9
	w.switchTo(1)

	var got []int
	for range 3 {
		w.step(1)
		got = append(got, w.number())
	}
	if want := []int{4, 9, 1}; !slices.Equal(got, want) {
		t.Fatalf("next = %v, want %v", got, want)
	}
	w.step(-1)
	if w.number() != 9 {
		t.Fatalf("prev from 1 = %d, want 9", w.number())
	}

	// An empty current workspace still finds the others.
	w.switchTo(6)
	w.step(1)
	if w.number() != 9 {
		t.Fatalf("next from empty 6 = %d, want 9", w.number())
	}

	// Alone: nothing to step to.
	var lone workspaces[string]
	lone.add("x")
	if lone.step(1) || lone.number() != 1 {
		t.Fatal("stepped with a single non-empty workspace")
	}
}

func TestWorkspacesRemoveFromAnyWorkspace(t *testing.T) {
	var w workspaces[string]
	w.add("a")
	w.switchTo(2)
	w.add("b")

	found, onCurrent := w.remove("a")
	if !found || onCurrent {
		t.Fatalf("remove a = %v, %v; want found on another workspace", found, onCurrent)
	}
	found, onCurrent = w.remove("b")
	if !found || !onCurrent {
		t.Fatalf("remove b = %v, %v; want found on the current workspace", found, onCurrent)
	}
	if found, _ := w.remove("b"); found {
		t.Fatal("removed b twice")
	}
}

func TestWorkspacesMoveCurrentTo(t *testing.T) {
	var w workspaces[string]
	w.add("a")
	w.add("b") // current: b
	if !w.moveCurrentTo(5) {
		t.Fatal("move to 5 failed")
	}
	if w.number() != 1 {
		t.Fatal("moving a tab switched the workspace")
	}
	check(t, w.current(), []string{"a"}, "a")
	check(t, &w.list[4], []string{"b"}, "b")

	if w.moveCurrentTo(1) {
		t.Fatal("moved to the same workspace")
	}
	w.switchTo(7)
	if w.moveCurrentTo(1) {
		t.Fatal("moved from an empty workspace")
	}
}

func TestWorkspacesNonEmptyAndAll(t *testing.T) {
	var w workspaces[string]
	w.add("a")
	w.switchTo(3)
	w.add("b")
	w.add("c")
	w.switchTo(10)
	if got, want := w.nonEmpty(), []int{1, 3, 10}; !slices.Equal(got, want) {
		t.Fatalf("nonEmpty = %v, want %v", got, want)
	}
	var all []string
	w.all(func(v string) { all = append(all, v) })
	slices.Sort(all)
	if want := []string{"a", "b", "c"}; !slices.Equal(all, want) {
		t.Fatalf("all = %v, want %v", all, want)
	}
}

func TestFloats(t *testing.T) {
	var w workspaces[string]
	w.add("tab")
	w.addFloat("dlg1")
	w.addFloat("dlg2")
	if v, _ := w.focused(); v != "dlg2" {
		t.Fatalf("focused = %q, want the newest float", v)
	}
	// Clicking the lower dialog raises it.
	w.focusWindow("dlg1")
	if fs := w.currentFloats(); fs[len(fs)-1] != "dlg1" {
		t.Fatalf("floats = %q, want dlg1 on top", fs)
	}
	// Switching tabs moves the focus to the tab.
	w.focusTab()
	if v, _ := w.focused(); v != "tab" {
		t.Fatalf("focused = %q after focusTab", v)
	}
	w.focusWindow("dlg2")
	w.remove("dlg2")
	if v, _ := w.focused(); v != "dlg1" {
		t.Fatalf("focused = %q after closing the top float", v)
	}
	w.remove("dlg1")
	if v, _ := w.focused(); v != "tab" {
		t.Fatalf("focused = %q with no floats", v)
	}
	if !w.contains("tab") || w.contains("dlg1") || w.isFloat("tab") {
		t.Fatal("contains/isFloat wrong")
	}
}

func TestFloatsOnlyWorkspaceCounts(t *testing.T) {
	var w workspaces[string]
	w.switchTo(3)
	w.addFloat("dlg")
	w.switchTo(1)
	if got := w.nonEmpty(); !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("nonEmpty = %v", got)
	}
	if !w.step(1) || w.number() != 3 {
		t.Fatalf("step did not reach the workspace with only a float: %d", w.number())
	}
	n := 0
	w.all(func(string) { n++ })
	if n != 1 {
		t.Fatalf("all visited %d windows", n)
	}
}

func TestSetFloatingAndMove(t *testing.T) {
	var w workspaces[string]
	w.add("a")
	w.add("b")
	if !w.setFloating("b", true) || !w.isFloat("b") || w.current().index("b") >= 0 {
		t.Fatal("b did not become floating")
	}
	if v, _ := w.focused(); v != "b" {
		t.Fatalf("focused = %q", v)
	}
	if w.setFloating("b", true) {
		t.Fatal("setting the same state reported a change")
	}
	// Moving the focused float takes it, not the tab.
	w.moveCurrentTo(2)
	if w.isFloat("b") && slices.Contains(w.currentFloats(), "b") {
		t.Fatal("b still on workspace 1")
	}
	w.switchTo(2)
	if !slices.Equal(w.currentFloats(), []string{"b"}) {
		t.Fatalf("workspace 2 floats = %q", w.currentFloats())
	}
	if !w.setFloating("b", false) || w.isFloat("b") {
		t.Fatal("b did not become a tab")
	}
	if v, _ := w.focused(); v != "b" {
		t.Fatalf("focused = %q, want b as the current tab", v)
	}
	// focusWindow switches to the window's workspace.
	if !w.focusWindow("a") || w.number() != 1 {
		t.Fatalf("focusWindow(a): workspace %d", w.number())
	}
}

func TestAnyOn(t *testing.T) {
	var w workspaces[string]
	w.add("tab")
	w.switchTo(2)
	w.addFloat("bell")
	is := func(name string) func(string) bool { return func(v string) bool { return v == name } }
	if !w.anyOn(1, is("tab")) || !w.anyOn(2, is("bell")) || w.anyOn(1, is("bell")) || w.anyOn(11, is("tab")) {
		t.Error("anyOn")
	}
}

func TestAddTo(t *testing.T) {
	var w workspaces[string]
	w.add("here")
	w.addTo(3, "there")
	w.addFloatTo(3, "dlg")
	w.addTo(0, "also here")
	if w.number() != 1 {
		t.Fatalf("addTo switched to workspace %d", w.number())
	}
	if !slices.Equal(w.current().items, []string{"here", "also here"}) {
		t.Errorf("workspace 1 = %q", w.current().items)
	}
	w.switchTo(3)
	if v, _ := w.focused(); v != "dlg" || !slices.Equal(w.current().items, []string{"there"}) {
		t.Errorf("workspace 3: focused %q, tabs %q", v, w.current().items)
	}
}
