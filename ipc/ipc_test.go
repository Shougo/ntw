package ipc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeCompositor answers calls like ntw would: it waits for WakeFD and
// runs Pending, all on one goroutine.
func fakeCompositor(t *testing.T, s *Server, stop chan struct{}) {
	t.Helper()
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			// Polling with a short sleep keeps the test simple; ntw
			// itself waits on WakeFD in its event loop.
			for _, c := range s.Pending() {
				switch c.Args[0] {
				case "version":
					if c.Args[1] != fmt.Sprint(Version) {
						c.Reply(Response{Error: "version mismatch"})
						continue
					}
					c.Reply(Response{OK: true})
				case "echo":
					c.Reply(Response{OK: true, Output: strings.Join(c.Args[1:], " ")})
				default:
					c.Reply(Response{Error: "unknown command " + c.Args[0]})
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ntw.sock")
	s, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stop := make(chan struct{})
	defer close(stop)
	fakeCompositor(t, s, stop)

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("socket permissions = %o, want 600", perm)
	}

	c, err := Dial(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	resp, err := c.Do([]string{"echo", "a b", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.OK || resp.Output != "a b c" {
		t.Fatalf("echo = %+v", resp)
	}

	resp, err = c.Do([]string{"nope"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.OK || resp.Error == "" {
		t.Fatalf("unknown command = %+v, want an error", resp)
	}
}

func TestListenRemovesStaleSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ntw.sock")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("socket not removed on Close: %v", err)
	}
}
