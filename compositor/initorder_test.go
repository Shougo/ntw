package compositor

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Linked against a stub wlroots, the tests cannot run NewServer (the
// headless tests do only with a real one). This checks its order in the
// source instead. Every init* helper registers
// listeners on objects NewServer creates earlier; one called before the
// seat existed (initIME, initDragAndDrop) crashed ntw at startup.
func TestNewServerInitOrder(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	start := strings.Index(body, "func NewServer()")
	if start < 0 {
		t.Fatal("NewServer not found")
	}
	body = body[start:]
	body = body[:strings.Index(body, "\n}\n")]

	after := func(needle string) int {
		i := strings.Index(body, needle)
		if i < 0 {
			t.Fatalf("%q not found in NewServer", needle)
		}
		return i
	}
	seat := after("s.seat = C.wlr_seat_create")
	cursor := after("s.cursor = newCursor(s)")
	for _, m := range regexp.MustCompile(`s\.init\w+\(\)`).FindAllStringIndex(body, -1) {
		call := body[m[0]:m[1]]
		if m[0] < seat || m[0] < cursor {
			t.Errorf("%s is called before the seat and the cursor exist", call)
		}
	}
}
