package tabs

import "slices"

// NumWorkspaces is the number of workspaces, 1 to 10 as in the sway config
// (mod+1 .. mod+9, and mod+0 for 10).
const NumWorkspaces = 10

// Workspaces holds one tab list per workspace and which one is shown.
//
// A workspace also has floating windows (dialogs), drawn above its tab in
// stacking order: the last one is on top. floatFocus says whether the
// keyboard is on that top floating window rather than on the tab.
type Workspaces[T comparable] struct {
	list       [NumWorkspaces]List[T]
	floats     [NumWorkspaces][]T
	floatFocus [NumWorkspaces]bool
	cur        int // index into list
}

// Current returns the tabs of the workspace on screen.
func (w *Workspaces[T]) Current() *List[T] { return &w.list[w.cur] }

// Number returns the 1-based number of the current workspace.
func (w *Workspaces[T]) Number() int { return w.cur + 1 }

// SwitchTo shows workspace n (1-based). It reports whether n is valid.
func (w *Workspaces[T]) SwitchTo(n int) bool {
	if n < 1 || n > NumWorkspaces {
		return false
	}
	w.cur = n - 1
	return true
}

// Step switches to the next (d = 1) or previous (d = -1) workspace that has
// windows, wrapping around, like sway's "workspace next" and "workspace
// prev". Empty workspaces are skipped; with no other non-empty workspace it
// stays put. It reports whether the workspace changed.
func (w *Workspaces[T]) Step(d int) bool {
	for i := 1; i < NumWorkspaces; i++ {
		j := ((w.cur+d*i)%NumWorkspaces + NumWorkspaces) % NumWorkspaces
		if w.hasWindows(j) {
			w.cur = j
			return true
		}
	}
	return false
}

// Add puts v in the current workspace, after its current tab.
func (w *Workspaces[T]) Add(v T) { w.Current().Add(v) }

// AddBehind puts v where it does not come on screen: after the current tab
// of the current workspace, which stays the current tab, or, when that
// workspace has no tab, on the next workspace.
func (w *Workspaces[T]) AddBehind(v T) {
	l := w.Current()
	if l.Len() == 0 {
		l = &w.list[(w.cur+1)%len(w.list)]
	}
	l.Insert(l.AfterCurrent(), v, false)
}

// AddTo puts v in workspace n (1-based) as its current tab; 0 or an
// invalid n means the current workspace.
func (w *Workspaces[T]) AddTo(n int, v T) {
	w.list[w.index(n)].Add(v)
}

// Tabs returns the tabs of workspace n (1-based); 0 or an invalid n means
// the current workspace.
func (w *Workspaces[T]) Tabs(n int) *List[T] { return &w.list[w.index(n)] }

// Floats returns the floating windows of workspace n, as Tabs, from the
// bottom to the top.
func (w *Workspaces[T]) Floats(n int) []T { return w.floats[w.index(n)] }

// index is the index of workspace n (1-based); 0 or an invalid n means the
// current workspace.
func (w *Workspaces[T]) index(n int) int {
	if n < 1 || n > NumWorkspaces {
		return w.cur
	}
	return n - 1
}

// pushFloat puts v on top of the floating windows of workspace index i,
// focused there.
func (w *Workspaces[T]) pushFloat(i int, v T) {
	w.floats[i] = append(w.floats[i], v)
	w.floatFocus[i] = true
}

// AddFloatTo puts v on top of workspace n's floating windows, focused
// there; 0 or an invalid n means the current workspace.
func (w *Workspaces[T]) AddFloatTo(n int, v T) { w.pushFloat(w.index(n), v) }

// AddFloat puts v on top of the current workspace's floating windows and
// gives it the focus.
func (w *Workspaces[T]) AddFloat(v T) { w.pushFloat(w.cur, v) }

// Remove deletes v from whichever workspace has it, as a tab or a floating
// window. It reports whether v was found, and whether it was on the
// current workspace.
func (w *Workspaces[T]) Remove(v T) (found, onCurrent bool) {
	for i := range w.list {
		if w.list[i].Remove(v) || w.removeFloat(i, v) {
			return true, i == w.cur
		}
	}
	return false, false
}

func (w *Workspaces[T]) removeFloat(i int, v T) bool {
	j := slices.Index(w.floats[i], v)
	if j < 0 {
		return false
	}
	w.floats[i] = slices.Delete(w.floats[i], j, j+1)
	if len(w.floats[i]) == 0 {
		w.floatFocus[i] = false
	}
	return true
}

// CurrentFloats returns the floating windows of the current workspace,
// from the bottom to the top.
func (w *Workspaces[T]) CurrentFloats() []T { return w.floats[w.cur] }

// IsFloat says whether v is a floating window on any workspace.
func (w *Workspaces[T]) IsFloat(v T) bool {
	for i := range w.floats {
		if slices.Contains(w.floats[i], v) {
			return true
		}
	}
	return false
}

// Focused returns the window with the keyboard on the current workspace:
// the top floating window when it has the focus or there is no tab, the
// current tab otherwise.
func (w *Workspaces[T]) Focused() (T, bool) {
	if fs := w.floats[w.cur]; len(fs) > 0 && (w.floatFocus[w.cur] || w.Current().Len() == 0) {
		return fs[len(fs)-1], true
	}
	return w.Current().Current()
}

// FocusTab moves the focus of the current workspace to its tab, as
// switching tabs does.
func (w *Workspaces[T]) FocusTab() { w.floatFocus[w.cur] = false }

// FocusWindow makes v the focused window: a floating window is raised to
// the top, a tab becomes the current tab. The workspace on screen changes
// to v's. It reports whether v was found.
func (w *Workspaces[T]) FocusWindow(v T) bool {
	for i := range w.list {
		if j := slices.Index(w.floats[i], v); j >= 0 {
			w.floats[i] = append(slices.Delete(w.floats[i], j, j+1), v)
			w.floatFocus[i] = true
			w.cur = i
			return true
		}
		if j := w.list[i].Index(v); j >= 0 {
			w.list[i].SelectIndex(j)
			w.floatFocus[i] = false
			w.cur = i
			return true
		}
	}
	return false
}

// SetFloating makes v a floating window (on) or a tab (off) on its
// workspace, focused either way. It reports whether anything changed.
func (w *Workspaces[T]) SetFloating(v T, on bool) bool {
	for i := range w.list {
		switch {
		case on && w.list[i].Remove(v):
			w.pushFloat(i, v)
			return true
		case !on && w.removeFloat(i, v):
			w.list[i].Add(v)
			w.floatFocus[i] = false
			return true
		}
	}
	return false
}

// MoveCurrentTo moves the focused window of the current workspace to
// workspace n (1-based): a tab becomes the current tab there, a floating
// window goes on top of the floating windows there. The workspace on
// screen does not change. It reports whether a window moved.
func (w *Workspaces[T]) MoveCurrentTo(n int) bool {
	if n < 1 || n > NumWorkspaces || n-1 == w.cur {
		return false
	}
	v, ok := w.Focused()
	if !ok {
		return false
	}
	if w.removeFloat(w.cur, v) {
		w.floats[n-1] = append(w.floats[n-1], v)
		return true
	}
	w.Current().Remove(v)
	w.list[n-1].Add(v)
	return true
}

// hasWindows says whether workspace index i has a tab or a floating
// window.
func (w *Workspaces[T]) hasWindows(i int) bool {
	return len(w.list[i].items) > 0 || len(w.floats[i]) > 0
}

// NonEmpty returns the 1-based numbers of the workspaces with windows, plus
// the current one even when it is empty, as a bar shows them.
func (w *Workspaces[T]) NonEmpty() []int {
	var ns []int
	for i := range w.list {
		if i == w.cur || w.hasWindows(i) {
			ns = append(ns, i+1)
		}
	}
	return ns
}

// All calls f for every window on every workspace, tabs and floating
// windows.
func (w *Workspaces[T]) All(f func(T)) {
	for i := range w.list {
		for _, v := range w.list[i].items {
			f(v)
		}
		for _, v := range w.floats[i] {
			f(v)
		}
	}
}

// AnyOn says whether f holds for a window, tab or floating, on workspace
// n (1-based).
func (w *Workspaces[T]) AnyOn(n int, f func(T) bool) bool {
	if n < 1 || n > NumWorkspaces {
		return false
	}
	return slices.ContainsFunc(w.list[n-1].items, f) || slices.ContainsFunc(w.floats[n-1], f)
}

// Contains says whether v is on any workspace.
func (w *Workspaces[T]) Contains(v T) bool {
	for i := range w.list {
		if slices.Contains(w.list[i].items, v) || slices.Contains(w.floats[i], v) {
			return true
		}
	}
	return false
}
