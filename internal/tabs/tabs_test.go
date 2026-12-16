package tabs

import (
	"slices"
	"testing"
)

func check(t *testing.T, tb *List[string], items []string, cur string) {
	t.Helper()
	if !slices.Equal(tb.items, items) {
		t.Fatalf("items = %v, want %v", tb.items, items)
	}
	got, ok := tb.Current()
	if cur == "" {
		if ok {
			t.Fatalf("current = %q, want none", got)
		}
		return
	}
	if !ok || got != cur {
		t.Fatalf("current = %q (%v), want %q", got, ok, cur)
	}
}

func TestTabsAddInsertsAfterCurrent(t *testing.T) {
	var tb List[string]
	check(t, &tb, nil, "")
	tb.Add("a")
	tb.Add("b")
	check(t, &tb, []string{"a", "b"}, "b")
	tb.Prev()
	tb.Add("c")
	check(t, &tb, []string{"a", "c", "b"}, "c")
}

func TestTabsNextPrevWrap(t *testing.T) {
	var tb List[string]
	tb.Next() // empty: no panic
	tb.Add("a")
	tb.Add("b")
	tb.Add("c")
	tb.Next()
	check(t, &tb, []string{"a", "b", "c"}, "a")
	tb.Prev()
	check(t, &tb, []string{"a", "b", "c"}, "c")
}

func TestTabsRemove(t *testing.T) {
	var tb List[string]
	tb.Add("a")
	tb.Add("b")
	tb.Add("c")

	// Removing the current item selects the one before it.
	tb.Remove("c")
	check(t, &tb, []string{"a", "b"}, "b")

	// Removing an item before the current keeps the current item.
	tb.Remove("a")
	check(t, &tb, []string{"b"}, "b")

	if tb.Remove("x") {
		t.Fatal("remove of a missing item reported true")
	}

	tb.Remove("b")
	check(t, &tb, []string{}, "")
}

func TestTabsRemoveFirstWhenCurrent(t *testing.T) {
	var tb List[string]
	tb.Add("a")
	tb.Add("b")
	tb.Next() // current: a
	tb.Remove("a")
	check(t, &tb, []string{"b"}, "b")
}

func TestTabsMoveCurrent(t *testing.T) {
	var tb List[string]
	if tb.MoveCurrent(1) {
		t.Fatal("moved in an empty list")
	}
	tb.Add("a")
	tb.Add("b")
	tb.Add("c") // a b [c]

	tb.Prev() // a [b] c
	if !tb.MoveCurrent(-1) {
		t.Fatal("move left failed")
	}
	check(t, &tb, []string{"b", "a", "c"}, "b")

	// At the left edge nothing happens.
	if tb.MoveCurrent(-1) {
		t.Fatal("moved past the left edge")
	}
	check(t, &tb, []string{"b", "a", "c"}, "b")

	tb.MoveCurrent(1)
	tb.MoveCurrent(1)
	check(t, &tb, []string{"a", "c", "b"}, "b")
	if tb.MoveCurrent(1) {
		t.Fatal("moved past the right edge")
	}
}

func TestSelectIndex(t *testing.T) {
	var tb List[string]
	tb.Add("a")
	tb.Add("b")
	if !tb.SelectIndex(0) {
		t.Fatal("selectIndex(0) failed")
	}
	if v, _ := tb.Current(); v != "a" {
		t.Errorf("current = %q", v)
	}
	if tb.SelectIndex(2) || tb.SelectIndex(-1) {
		t.Error("out of range accepted")
	}
}
