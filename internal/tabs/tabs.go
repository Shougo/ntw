// Package tabs keeps the tabs and workspaces of ntw: which windows are
// open where, in what order, and which one is current. It holds no C types
// and does not use cgo, so it is built and tested without wlroots.
package tabs

import "slices"

// List is an ordered list with one current item, like the tabs of a
// workspace.
type List[T comparable] struct {
	items []T
	cur   int // index into items; 0 when items is empty
}

// Current returns the current item and true, or the zero value and false
// when the list is empty.
func (t *List[T]) Current() (T, bool) {
	if len(t.items) == 0 {
		var zero T
		return zero, false
	}
	return t.items[t.cur], true
}

// SelectIndex makes the i-th item current. It reports whether i is valid.
func (t *List[T]) SelectIndex(i int) bool {
	if i < 0 || i >= len(t.items) {
		return false
	}
	t.cur = i
	return true
}

// Add inserts v right after the current item and makes it current, as sway
// does for new windows in a tabbed container.
func (t *List[T]) Add(v T) {
	t.Insert(t.AfterCurrent(), v, true)
}

// AfterCurrent is the position where Add puts a new item.
func (t *List[T]) AfterCurrent() int { return min(t.cur+1, len(t.items)) }

// Insert puts v at position i, 0 to Len. It becomes current when sel is
// set or when the list was empty; otherwise the current item stays.
func (t *List[T]) Insert(i int, v T, sel bool) {
	if sel || len(t.items) == 0 {
		t.cur = i
	} else if i <= t.cur {
		t.cur++
	}
	t.items = slices.Insert(t.items, i, v)
}

// Remove deletes v. If v was current, the item before it becomes current
// (or the new first item when v was first). It reports whether v was found.
func (t *List[T]) Remove(v T) bool {
	i := t.Index(v)
	if i < 0 {
		return false
	}
	t.items = slices.Delete(t.items, i, i+1)
	if i <= t.cur && t.cur > 0 {
		t.cur--
	}
	return true
}

// Next and Prev select the next or previous item, wrapping around at the
// ends.
func (t *List[T]) Next() { t.step(1) }
func (t *List[T]) Prev() { t.step(-1) }

func (t *List[T]) step(d int) {
	n := len(t.items)
	if n == 0 {
		return
	}
	t.cur = ((t.cur+d)%n + n) % n
}

// MoveCurrent moves the current item d places (-1: left, 1: right) and
// keeps it current. It stops at the ends instead of wrapping around, so
// pressing the key once more at the edge does nothing, like moving a
// window into the edge of a sway tabbed container. It reports whether the
// item moved.
func (t *List[T]) MoveCurrent(d int) bool {
	to := t.cur + d
	if len(t.items) == 0 || to < 0 || to >= len(t.items) {
		return false
	}
	t.items[t.cur], t.items[to] = t.items[to], t.items[t.cur]
	t.cur = to
	return true
}

// Items returns the items in order. The slice belongs to the list: read
// it, but do not change it.
func (t *List[T]) Items() []T { return t.items }

// Len returns the number of items.
func (t *List[T]) Len() int { return len(t.items) }

// Index returns the position of v, or -1 when v is not in the list.
func (t *List[T]) Index(v T) int { return slices.Index(t.items, v) }
