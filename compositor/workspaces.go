package compositor

import "slices"

// numWorkspaces is the number of workspaces, 1 to 10 as in the sway config
// (mod+1 .. mod+9, and mod+0 for 10).
const numWorkspaces = 10

// workspaces holds one tab list per workspace and which one is shown. Like
// tabs, it holds no C types, so it is tested without cgo.
type workspaces[T comparable] struct {
	list [numWorkspaces]tabs[T]
	cur  int // index into list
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
		if len(w.list[j].items) > 0 {
			w.cur = j
			return true
		}
	}
	return false
}

// add puts v in the current workspace, after its current tab.
func (w *workspaces[T]) add(v T) { w.current().add(v) }

// remove deletes v from whichever workspace has it. It reports whether v
// was found, and whether it was on the current workspace.
func (w *workspaces[T]) remove(v T) (found, onCurrent bool) {
	for i := range w.list {
		if w.list[i].remove(v) {
			return true, i == w.cur
		}
	}
	return false, false
}

// moveCurrentTo moves the current tab of the current workspace to
// workspace n (1-based), where it becomes the current tab. The workspace on
// screen does not change. It reports whether a tab moved.
func (w *workspaces[T]) moveCurrentTo(n int) bool {
	if n < 1 || n > numWorkspaces || n-1 == w.cur {
		return false
	}
	v, ok := w.current().current()
	if !ok {
		return false
	}
	w.current().remove(v)
	w.list[n-1].add(v)
	return true
}

// nonEmpty returns the 1-based numbers of the workspaces with windows, plus
// the current one even when it is empty, as a bar shows them.
func (w *workspaces[T]) nonEmpty() []int {
	var ns []int
	for i := range w.list {
		if i == w.cur || len(w.list[i].items) > 0 {
			ns = append(ns, i+1)
		}
	}
	return ns
}

// all calls f for every window on every workspace.
func (w *workspaces[T]) all(f func(T)) {
	for i := range w.list {
		for _, v := range w.list[i].items {
			f(v)
		}
	}
}

// contains says whether v is on any workspace.
func (w *workspaces[T]) contains(v T) bool {
	for i := range w.list {
		if slices.Contains(w.list[i].items, v) {
			return true
		}
	}
	return false
}
