package compositor

import (
	"slices"
	"testing"
)

func check(t *testing.T, tb *tabs[string], items []string, cur string) {
	t.Helper()
	if !slices.Equal(tb.items, items) {
		t.Fatalf("items = %v, want %v", tb.items, items)
	}
	got, ok := tb.current()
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
	var tb tabs[string]
	check(t, &tb, nil, "")
	tb.add("a")
	tb.add("b")
	check(t, &tb, []string{"a", "b"}, "b")
	tb.prev()
	tb.add("c")
	check(t, &tb, []string{"a", "c", "b"}, "c")
}

func TestTabsNextPrevWrap(t *testing.T) {
	var tb tabs[string]
	tb.next() // empty: no panic
	tb.add("a")
	tb.add("b")
	tb.add("c")
	tb.next()
	check(t, &tb, []string{"a", "b", "c"}, "a")
	tb.prev()
	check(t, &tb, []string{"a", "b", "c"}, "c")
}

func TestTabsRemove(t *testing.T) {
	var tb tabs[string]
	tb.add("a")
	tb.add("b")
	tb.add("c")

	// Removing the current item selects the one before it.
	tb.remove("c")
	check(t, &tb, []string{"a", "b"}, "b")

	// Removing an item before the current keeps the current item.
	tb.remove("a")
	check(t, &tb, []string{"b"}, "b")

	if tb.remove("x") {
		t.Fatal("remove of a missing item reported true")
	}

	tb.remove("b")
	check(t, &tb, []string{}, "")
}

func TestTabsRemoveFirstWhenCurrent(t *testing.T) {
	var tb tabs[string]
	tb.add("a")
	tb.add("b")
	tb.next() // current: a
	tb.remove("a")
	check(t, &tb, []string{"b"}, "b")
}
