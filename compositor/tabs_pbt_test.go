package compositor

import (
	"fmt"
	"slices"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// tabsModel is what the stateful test expects of tabs[int]: a plain slice
// of tab ids and the current tab held by its id rather than its index, so
// that it does not repeat the index arithmetic of tabs.
type tabsModel struct {
	ids  []int
	cur  int // id of the current tab; noTab when ids is empty
	next int // id of the next tab to open
}

const noTab = -1

func (m tabsModel) clone() tabsModel {
	m.ids = slices.Clone(m.ids)
	return m
}

// open adds a tab right after the current one and makes it current.
func (m tabsModel) open() tabsModel {
	m = m.clone()
	id := m.next
	m.next++
	i := slices.Index(m.ids, m.cur) + 1 // 0 when there is no tab
	m.ids = slices.Insert(m.ids, i, id)
	m.cur = id
	return m
}

// close removes the tab id. Closing the current tab makes the tab before it
// current, or the new first tab when it was first.
func (m tabsModel) close(id int) tabsModel {
	m = m.clone()
	i := slices.Index(m.ids, id)
	m.ids = slices.Delete(m.ids, i, i+1)
	switch {
	case len(m.ids) == 0:
		m.cur = noTab
	case id != m.cur:
	case i > 0:
		m.cur = m.ids[i-1]
	default:
		m.cur = m.ids[0]
	}
	return m
}

// step makes the tab d places away current, wrapping around at the ends.
func (m tabsModel) step(d int) tabsModel {
	if len(m.ids) == 0 {
		return m
	}
	n := len(m.ids)
	i := slices.Index(m.ids, m.cur)
	m.cur = m.ids[((i+d)%n+n)%n]
	return m
}

// selectAt makes the i-th tab current; an index out of range changes
// nothing.
func (m tabsModel) selectAt(i int) tabsModel {
	if i >= 0 && i < len(m.ids) {
		m.cur = m.ids[i]
	}
	return m
}

// tabsSnapshot is what a command reads back from the system after running.
type tabsSnapshot struct {
	items []int
	cur   int // value of current(); noTab when it reports false
	ok    bool
	ret   bool // return value of remove or selectIndex
}

func snapshot(tb *tabs[int], ret bool) tabsSnapshot {
	s := tabsSnapshot{items: slices.Clone(tb.items), cur: noTab, ret: ret}
	if v, ok := tb.current(); ok {
		s.cur, s.ok = v, true
	}
	return s
}

// checkTabs compares a snapshot with the model the command should lead to.
// The first two checks are the invariants that hold whatever the model
// says: the number of tabs matches, and the current tab is valid (one of
// the tabs while there are tabs, none when there are none).
func checkTabs(got tabsSnapshot, want tabsModel) error {
	if len(got.items) != len(want.ids) {
		return fmt.Errorf("%d tabs, want %d", len(got.items), len(want.ids))
	}
	if len(got.items) == 0 {
		if got.ok {
			return fmt.Errorf("current() = %d with no tabs, want none", got.cur)
		}
	} else if !got.ok || !slices.Contains(got.items, got.cur) {
		return fmt.Errorf("current() = %d (ok=%v), not one of %v", got.cur, got.ok, got.items)
	}
	if !slices.Equal(got.items, want.ids) {
		return fmt.Errorf("tabs %v, want %v", got.items, want.ids)
	}
	if got.cur != want.cur {
		return fmt.Errorf("current tab %d, want %d", got.cur, want.cur)
	}
	return nil
}

// TestTabsStateful runs random sequences of open, close and switch on
// tabs[int] and checks the result after every step against tabsModel.
func TestTabsStateful(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		tb := &tabs[int]{}
		var m tabsModel
		closedLast, reopened := false, false

		// cmd builds a command whose Post checks the snapshot from run
		// against the model after next, and whose Next applies next.
		cmd := func(name string, args []any, pre func() bool, run func() bool, next func(tabsModel) tabsModel, wantRet func(tabsModel) bool) pbt.Command {
			return pbt.Command{
				Name: name, Args: args, Pre: pre,
				Run:  func(pbt.Env) any { return snapshot(tb, run()) },
				Next: func(pbt.Var) { m = next(m) },
				Post: func(_ pbt.Env, got any) error {
					s := got.(tabsSnapshot)
					if wantRet != nil && s.ret != wantRet(m) {
						return fmt.Errorf("returned %v, want %v", s.ret, wantRet(m))
					}
					return checkTabs(s, next(m))
				},
			}
		}
		yes := func(tabsModel) bool { return true }

		open := func() pbt.CommandGen {
			id := m.next
			return pbt.Just(cmd("open", []any{id}, nil,
				func() bool {
					if len(tb.items) == 0 && closedLast {
						reopened = true
					}
					tb.add(id)
					return false
				},
				tabsModel.open, nil))
		}
		closeTab := func(g pbt.Gen[int]) pbt.CommandGen {
			return pbt.Map(g, func(id int) pbt.Command {
				return cmd("close", []any{id},
					func() bool { return slices.Contains(m.ids, id) },
					func() bool {
						ok := tb.remove(id)
						if len(tb.items) == 0 {
							closedLast = true
						}
						return ok
					},
					func(m tabsModel) tabsModel { return m.close(id) }, yes)
			})
		}
		next := pbt.Just(cmd("next", nil, nil,
			func() bool { tb.next(); return false },
			func(m tabsModel) tabsModel { return m.step(1) }, nil))
		prev := pbt.Just(cmd("prev", nil, nil,
			func() bool { tb.prev(); return false },
			func(m tabsModel) tabsModel { return m.step(-1) }, nil))
		// selectIndex is also given one index out of range on each side.
		selectTab := func() pbt.CommandGen {
			return pbt.Map(pbt.IntRange(-1, len(m.ids)), func(i int) pbt.Command {
				valid := func(m tabsModel) bool { return i >= 0 && i < len(m.ids) }
				return cmd("select", []any{i}, nil,
					func() bool { return tb.selectIndex(i) },
					func(m tabsModel) tabsModel { return m.selectAt(i) }, valid)
			})
		}

		commands := func() pbt.CommandGen {
			if len(m.ids) == 0 {
				return pbt.Frequency(pbt.W(4, open()), pbt.W(1, next), pbt.W(1, prev), pbt.W(1, selectTab()))
			}
			return pbt.Frequency(
				pbt.W(4, open()),
				pbt.W(2, closeTab(pbt.Just(m.cur))),
				pbt.W(2, closeTab(pbt.SampledFrom(m.ids))),
				pbt.W(1, next),
				pbt.W(1, prev),
				pbt.W(2, selectTab()),
			)
		}
		init := func() { m = tabsModel{cur: noTab} }

		prog := pbt.Commands(init, commands,
			pbt.ModelState(func() any { return fmt.Sprintf("ids=%v cur=%d", m.ids, m.cur) }),
		).Draw(t, "cmds")
		prog.RunSequential(t)

		t.Cover(closedLast, 10, "closed the last tab")
		t.Cover(reopened, 5, "opened a tab after closing the last one")
	})
}
