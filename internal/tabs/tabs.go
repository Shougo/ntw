// Package tabs keeps the tabs and workspaces of ntw: which windows are
// open where, in what order, and which one is current. It holds no C types
// and does not use cgo, so it is built and tested without wlroots.
package tabs

// List is an ordered list with one current item, like the tabs of a
// workspace.
type List[T comparable] struct {
	items []T
	cur   int // index into items; meaningless when items is empty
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
	if len(t.items) == 0 {
		t.items = []T{v}
		t.cur = 0
		return
	}
	i := t.cur + 1
	t.items = append(t.items, v)
	copy(t.items[i+1:], t.items[i:])
	t.items[i] = v
	t.cur = i
}

// Remove deletes v. If v was current, the item before it becomes current
// (or the new first item when v was first). It reports whether v was found.
func (t *List[T]) Remove(v T) bool {
	i := t.Index(v)
	if i < 0 {
		return false
	}
	t.items = append(t.items[:i], t.items[i+1:]...)
	switch {
	case len(t.items) == 0:
		t.cur = 0
	case i < t.cur:
		t.cur--
	case i == t.cur && t.cur > 0:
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
func (t *List[T]) Index(v T) int {
	for i, x := range t.items {
		if x == v {
			return i
		}
	}
	return -1
}
