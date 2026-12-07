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
