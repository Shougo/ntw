package compositor

import (
	"testing"

	"github.com/Shougo/ntw/bar"
	"github.com/Shougo/ntw/internal/doorbell"
)

// The reader goroutine posts; the event loop takes only the newest
// blocks, once.
func TestStatusPostTake(t *testing.T) {
	bell, err := doorbell.New()
	if err != nil {
		t.Fatal(err)
	}
	st := &statusCommand{bell: bell}
	defer bell.Close()

	if _, ok := st.take(); ok {
		t.Fatal("take before any post")
	}
	st.post([]bar.Block{{FullText: "old"}})
	st.post([]bar.Block{{FullText: "new"}})
	blocks, ok := st.take()
	if !ok || len(blocks) != 1 || blocks[0].FullText != "new" {
		t.Fatalf("take = %+v, %v", blocks, ok)
	}
	if _, ok := st.take(); ok {
		t.Fatal("the same update taken twice")
	}
	// The program ended: the status is cleared.
	st.post(nil)
	if blocks, ok := st.take(); !ok || blocks != nil {
		t.Fatalf("take after end = %+v, %v", blocks, ok)
	}
}

func TestBarCommandErrors(t *testing.T) {
	s := &Server{}
	for _, args := range [][]string{{"bar"}, {"bar", "sideways"}} {
		if _, err := s.runCommand(args); err == nil {
			t.Errorf("%q succeeded", args)
		}
	}
	// Stopping when nothing runs is fine.
	if _, err := s.runCommand([]string{"bar", "status-command"}); err != nil {
		t.Errorf("bar status-command without a program: %v", err)
	}
}
