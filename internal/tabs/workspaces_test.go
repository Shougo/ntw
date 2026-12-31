package tabs

import (
	"slices"
	"testing"
)

func TestWorkspacesSwitchAndAdd(t *testing.T) {
	var w Workspaces[string]
	if w.Number() != 1 {
		t.Fatalf("start on %d, want 1", w.Number())
	}
	w.Add("a")
	if !w.SwitchTo(3) || w.Number() != 3 {
		t.Fatal("switch to 3 failed")
	}
	if _, ok := w.Current().Current(); ok {
		t.Fatal("workspace 3 is not empty")
	}
	w.Add("b")
	if w.SwitchTo(0) || w.SwitchTo(11) {
		t.Fatal("switched to a workspace out of range")
	}
	w.SwitchTo(1)
	check(t, w.Current(), []string{"a"}, "a")
}

func TestWorkspacesStepSkipsEmpty(t *testing.T) {
	var w Workspaces[string]
	w.Add("a") // 1
	w.SwitchTo(4)
	w.Add("b") // 4
	w.SwitchTo(9)
	w.Add("c") // 9
	w.SwitchTo(1)

	var got []int
	for range 3 {
		w.Step(1)
		got = append(got, w.Number())
	}
	if want := []int{4, 9, 1}; !slices.Equal(got, want) {
		t.Fatalf("next = %v, want %v", got, want)
	}
	w.Step(-1)
	if w.Number() != 9 {
		t.Fatalf("prev from 1 = %d, want 9", w.Number())
	}

	// An empty current workspace still finds the others.
	w.SwitchTo(6)
	w.Step(1)
	if w.Number() != 9 {
		t.Fatalf("next from empty 6 = %d, want 9", w.Number())
	}

	// Alone: nothing to step to.
	var lone Workspaces[string]
	lone.Add("x")
	if lone.Step(1) || lone.Number() != 1 {
		t.Fatal("stepped with a single non-empty workspace")
	}
}

func TestWorkspacesRemoveFromAnyWorkspace(t *testing.T) {
	var w Workspaces[string]
	w.Add("a")
	w.SwitchTo(2)
	w.Add("b")

	found, onCurrent := w.Remove("a")
	if !found || onCurrent {
		t.Fatalf("remove a = %v, %v; want found on another workspace", found, onCurrent)
	}
	found, onCurrent = w.Remove("b")
	if !found || !onCurrent {
		t.Fatalf("remove b = %v, %v; want found on the current workspace", found, onCurrent)
	}
	if found, _ := w.Remove("b"); found {
		t.Fatal("removed b twice")
	}
}

func TestWorkspacesMoveCurrentTo(t *testing.T) {
	var w Workspaces[string]
	w.Add("a")
	w.Add("b") // current: b
	if !w.MoveCurrentTo(5) {
		t.Fatal("move to 5 failed")
	}
	if w.Number() != 1 {
		t.Fatal("moving a tab switched the workspace")
	}
	check(t, w.Current(), []string{"a"}, "a")
	check(t, &w.list[4], []string{"b"}, "b")

	if w.MoveCurrentTo(1) {
		t.Fatal("moved to the same workspace")
	}
	w.SwitchTo(7)
	if w.MoveCurrentTo(1) {
		t.Fatal("moved from an empty workspace")
	}
}

func TestWorkspacesNonEmptyAndAll(t *testing.T) {
	var w Workspaces[string]
	w.Add("a")
	w.SwitchTo(3)
	w.Add("b")
	w.Add("c")
	w.SwitchTo(10)
	if got, want := w.NonEmpty(), []int{1, 3, 10}; !slices.Equal(got, want) {
		t.Fatalf("nonEmpty = %v, want %v", got, want)
	}
	var all []string
	w.All(func(v string) { all = append(all, v) })
	slices.Sort(all)
	if want := []string{"a", "b", "c"}; !slices.Equal(all, want) {
		t.Fatalf("all = %v, want %v", all, want)
	}
}

func TestFloats(t *testing.T) {
	var w Workspaces[string]
	w.Add("tab")
	w.AddFloat("dlg1")
	w.AddFloat("dlg2")
	if v, _ := w.Focused(); v != "dlg2" {
		t.Fatalf("focused = %q, want the newest float", v)
	}
	// Clicking the lower dialog raises it.
	w.FocusWindow("dlg1")
	if fs := w.CurrentFloats(); fs[len(fs)-1] != "dlg1" {
		t.Fatalf("floats = %q, want dlg1 on top", fs)
	}
	// Switching tabs moves the focus to the tab.
	w.FocusTab()
	if v, _ := w.Focused(); v != "tab" {
		t.Fatalf("focused = %q after focusTab", v)
	}
	w.FocusWindow("dlg2")
	w.Remove("dlg2")
	if v, _ := w.Focused(); v != "dlg1" {
		t.Fatalf("focused = %q after closing the top float", v)
	}
	w.Remove("dlg1")
	if v, _ := w.Focused(); v != "tab" {
		t.Fatalf("focused = %q with no floats", v)
	}
	if !w.Contains("tab") || w.Contains("dlg1") || w.IsFloat("tab") {
		t.Fatal("contains/isFloat wrong")
	}
}

func TestFloatsOnlyWorkspaceCounts(t *testing.T) {
	var w Workspaces[string]
	w.SwitchTo(3)
	w.AddFloat("dlg")
	w.SwitchTo(1)
	if got := w.NonEmpty(); !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("nonEmpty = %v", got)
	}
	if !w.Step(1) || w.Number() != 3 {
		t.Fatalf("step did not reach the workspace with only a float: %d", w.Number())
	}
	n := 0
	w.All(func(string) { n++ })
	if n != 1 {
		t.Fatalf("all visited %d windows", n)
	}
}

func TestSetFloatingAndMove(t *testing.T) {
	var w Workspaces[string]
	w.Add("a")
	w.Add("b")
	if !w.SetFloating("b", true) || !w.IsFloat("b") || w.Current().Index("b") >= 0 {
		t.Fatal("b did not become floating")
	}
	if v, _ := w.Focused(); v != "b" {
		t.Fatalf("focused = %q", v)
	}
	if w.SetFloating("b", true) {
		t.Fatal("setting the same state reported a change")
	}
	// Moving the focused float takes it, not the tab.
	w.MoveCurrentTo(2)
	if w.IsFloat("b") && slices.Contains(w.CurrentFloats(), "b") {
		t.Fatal("b still on workspace 1")
	}
	w.SwitchTo(2)
	if !slices.Equal(w.CurrentFloats(), []string{"b"}) {
		t.Fatalf("workspace 2 floats = %q", w.CurrentFloats())
	}
	if !w.SetFloating("b", false) || w.IsFloat("b") {
		t.Fatal("b did not become a tab")
	}
	if v, _ := w.Focused(); v != "b" {
		t.Fatalf("focused = %q, want b as the current tab", v)
	}
	// FocusWindow switches to the window's workspace.
	if !w.FocusWindow("a") || w.Number() != 1 {
		t.Fatalf("focusWindow(a): workspace %d", w.Number())
	}
}

func TestAnyOn(t *testing.T) {
	var w Workspaces[string]
	w.Add("tab")
	w.SwitchTo(2)
	w.AddFloat("bell")
	is := func(name string) func(string) bool { return func(v string) bool { return v == name } }
	if !w.AnyOn(1, is("tab")) || !w.AnyOn(2, is("bell")) || w.AnyOn(1, is("bell")) || w.AnyOn(11, is("tab")) {
		t.Error("anyOn")
	}
}

func TestAddTo(t *testing.T) {
	var w Workspaces[string]
	w.Add("here")
	w.AddTo(3, "there")
	w.AddFloatTo(3, "dlg")
	w.AddTo(0, "also here")
	if w.Number() != 1 {
		t.Fatalf("addTo switched to workspace %d", w.Number())
	}
	if !slices.Equal(w.Current().items, []string{"here", "also here"}) {
		t.Errorf("workspace 1 = %q", w.Current().items)
	}
	w.SwitchTo(3)
	if v, _ := w.Focused(); v != "dlg" || !slices.Equal(w.Current().items, []string{"there"}) {
		t.Errorf("workspace 3: focused %q, tabs %q", v, w.Current().items)
	}
}

func TestWorkspacesContains(t *testing.T) {
	var w Workspaces[int]
	w.Add(1)
	w.SwitchTo(3)
	w.Add(2)
	if !w.Contains(1) || !w.Contains(2) || w.Contains(3) {
		t.Errorf("contains: 1=%v 2=%v 3=%v", w.Contains(1), w.Contains(2), w.Contains(3))
	}
	w.Remove(1)
	if w.Contains(1) {
		t.Error("removed view still contained")
	}
}

// With no tab left, the keyboard goes to the top floating window: there is
// nothing else on screen.
func TestFocusFloatWithoutTabs(t *testing.T) {
	var w Workspaces[string]
	w.Add("tab")
	w.AddFloat("dlg")
	w.FocusTab()
	w.Remove("tab")
	if v, _ := w.Focused(); v != "dlg" {
		t.Errorf("focused %q after the last tab closed, want dlg", v)
	}
	w.MoveCurrentTo(2)
	w.SwitchTo(2)
	if v, _ := w.Focused(); v != "dlg" {
		t.Errorf("focused %q on workspace 2, want dlg", v)
	}
}

func TestAddBehind(t *testing.T) {
	var w Workspaces[string]
	w.SwitchTo(NumWorkspaces)
	// No tab to stay behind: on the next workspace, here the first.
	w.AddBehind("a")
	check(t, w.Current(), nil, "")
	check(t, w.Tabs(1), []string{"a"}, "a")
	// The current tab stays current, on screen or not.
	w.AddBehind("b")
	check(t, w.Tabs(1), []string{"a", "b"}, "a")
	w.SwitchTo(1)
	w.AddBehind("c")
	check(t, w.Current(), []string{"a", "c", "b"}, "a")
}
