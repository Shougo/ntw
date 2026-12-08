package compositor

import "slices"

// numWorkspaces is the number of workspaces, 1 to 10 as in the sway config
// (mod+1 .. mod+9, and mod+0 for 10).
const numWorkspaces = 10

// workspaces holds one tab list per workspace and which one is shown. Like
// tabs, it holds no C types, so it is tested without cgo.
//
// A workspace also has floating windows (dialogs), drawn above its tab in
// stacking order: the last one is on top. floatFocus says whether the
// keyboard is on that top floating window rather than on the tab.
type workspaces[T comparable] struct {
	list       [numWorkspaces]tabs[T]
	floats     [numWorkspaces][]T
	floatFocus [numWorkspaces]bool
	cur        int // index into list
}

// current returns the tabs of the workspace on screen.
func (w *workspaces[T]) current() *tabs[T] { return &w.list[w.cur] }

// number returns the 1-based number of the current workspace.
func (w *workspaces[T]) number() int { return w.cur + 1 }

// switchTo shows workspace n (1-based). It reports whether n is valid.
func (w *workspaces[T]) switchTo(n int) bool {
	if n < 1 || n > numWorkspaces {
		return false
	}
	w.cur = n - 1
	return true
}

// step switches to the next (d = 1) or previous (d = -1) workspace that has
// windows, wrapping around, like sway's "workspace next" and "workspace
// prev". Empty workspaces are skipped; with no other non-empty workspace it
// stays put. It reports whether the workspace changed.
func (w *workspaces[T]) step(d int) bool {
	for i := 1; i < numWorkspaces; i++ {
		j := ((w.cur+d*i)%numWorkspaces + numWorkspaces) % numWorkspaces
		if w.hasWindows(j) {
			w.cur = j
			return true
		}
	}
	return false
}

// add puts v in the current workspace, after its current tab.
func (w *workspaces[T]) add(v T) { w.current().add(v) }

// addTo puts v in workspace n (1-based) as its current tab; 0 or an
// invalid n means the current workspace.
func (w *workspaces[T]) addTo(n int, v T) {
	if n < 1 || n > numWorkspaces {
		n = w.cur + 1
	}
	w.list[n-1].add(v)
}

// addFloatTo puts v on top of workspace n's floating windows, focused
// there; 0 or an invalid n means the current workspace.
func (w *workspaces[T]) addFloatTo(n int, v T) {
	if n < 1 || n > numWorkspaces {
		n = w.cur + 1
	}
	w.floats[n-1] = append(w.floats[n-1], v)
	w.floatFocus[n-1] = true
}

// addFloat puts v on top of the current workspace's floating windows and
// gives it the focus.
func (w *workspaces[T]) addFloat(v T) {
	w.floats[w.cur] = append(w.floats[w.cur], v)
	w.floatFocus[w.cur] = true
}

// remove deletes v from whichever workspace has it, as a tab or a floating
// window. It reports whether v was found, and whether it was on the
// current workspace.
func (w *workspaces[T]) remove(v T) (found, onCurrent bool) {
	for i := range w.list {
		if w.list[i].remove(v) || w.removeFloat(i, v) {
			return true, i == w.cur
		}
	}
	return false, false
}

func (w *workspaces[T]) removeFloat(i int, v T) bool {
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

// currentFloats returns the floating windows of the current workspace,
// from the bottom to the top.
func (w *workspaces[T]) currentFloats() []T { return w.floats[w.cur] }

// isFloat says whether v is a floating window on any workspace.
func (w *workspaces[T]) isFloat(v T) bool {
	for i := range w.floats {
		if slices.Contains(w.floats[i], v) {
			return true
		}
	}
	return false
}

// focused returns the window with the keyboard on the current workspace:
// the top floating window when it has the focus, the current tab
// otherwise.
func (w *workspaces[T]) focused() (T, bool) {
	if fs := w.floats[w.cur]; w.floatFocus[w.cur] && len(fs) > 0 {
		return fs[len(fs)-1], true
	}
	return w.current().current()
}

// focusTab moves the focus of the current workspace to its tab, as
// switching tabs does.
func (w *workspaces[T]) focusTab() { w.floatFocus[w.cur] = false }

// focusWindow makes v the focused window: a floating window is raised to
// the top, a tab becomes the current tab. The workspace on screen changes
// to v's. It reports whether v was found.
func (w *workspaces[T]) focusWindow(v T) bool {
	for i := range w.list {
		if j := slices.Index(w.floats[i], v); j >= 0 {
			w.floats[i] = append(slices.Delete(w.floats[i], j, j+1), v)
			w.floatFocus[i] = true
			w.cur = i
			return true
		}
		if j := w.list[i].index(v); j >= 0 {
			w.list[i].cur = j
			w.floatFocus[i] = false
			w.cur = i
			return true
		}
	}
	return false
}

// setFloating makes v a floating window (on) or a tab (off) on its
// workspace, focused either way. It reports whether anything changed.
func (w *workspaces[T]) setFloating(v T, on bool) bool {
	for i := range w.list {
		switch {
		case on && w.list[i].index(v) >= 0:
			w.list[i].remove(v)
			w.floats[i] = append(w.floats[i], v)
			w.floatFocus[i] = true
			return true
		case !on && slices.Contains(w.floats[i], v):
			w.removeFloat(i, v)
			w.list[i].add(v)
			w.floatFocus[i] = false
			return true
		}
	}
	return false
}

// moveCurrentTo moves the focused window of the current workspace to
// workspace n (1-based): a tab becomes the current tab there, a floating
// window goes on top of the floating windows there. The workspace on
// screen does not change. It reports whether a window moved.
func (w *workspaces[T]) moveCurrentTo(n int) bool {
	if n < 1 || n > numWorkspaces || n-1 == w.cur {
		return false
	}
	v, ok := w.focused()
	if !ok {
		return false
	}
	if w.removeFloat(w.cur, v) {
		w.floats[n-1] = append(w.floats[n-1], v)
		return true
	}
	w.current().remove(v)
	w.list[n-1].add(v)
	return true
}

// hasWindows says whether workspace index i has a tab or a floating
// window.
func (w *workspaces[T]) hasWindows(i int) bool {
	return len(w.list[i].items) > 0 || len(w.floats[i]) > 0
}

// nonEmpty returns the 1-based numbers of the workspaces with windows, plus
// the current one even when it is empty, as a bar shows them.
func (w *workspaces[T]) nonEmpty() []int {
	var ns []int
	for i := range w.list {
		if i == w.cur || w.hasWindows(i) {
			ns = append(ns, i+1)
		}
	}
	return ns
}

// all calls f for every window on every workspace, tabs and floating
// windows.
func (w *workspaces[T]) all(f func(T)) {
	for i := range w.list {
		for _, v := range w.list[i].items {
			f(v)
		}
		for _, v := range w.floats[i] {
			f(v)
		}
	}
}

// anyOn says whether f holds for a window, tab or floating, on workspace
// n (1-based).
func (w *workspaces[T]) anyOn(n int, f func(T) bool) bool {
	if n < 1 || n > numWorkspaces {
		return false
	}
	return slices.ContainsFunc(w.list[n-1].items, f) || slices.ContainsFunc(w.floats[n-1], f)
}

// contains says whether v is on any workspace.
func (w *workspaces[T]) contains(v T) bool {
	for i := range w.list {
		if slices.Contains(w.list[i].items, v) || slices.Contains(w.floats[i], v) {
			return true
		}
	}
	return false
}
