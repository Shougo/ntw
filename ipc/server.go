package ipc

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/Shougo/ntw/internal/doorbell"
)

// Call is a request waiting to be run on the compositor's thread.
type Call struct {
	Args  []string
	reply chan Response
}

// Reply sends the response back to the client. Call it exactly once.
func (c *Call) Reply(r Response) { c.reply <- r }

// Server accepts connections in goroutines and hands the requests to the
// compositor, which must run them on its own thread (wlroots is not
// thread-safe).
//
// The compositor watches WakeFD in its event loop; when it becomes
// readable, it calls Pending and runs the returned calls. This keeps all
// wlroots calls on the event loop thread without the event loop having to
// poll a channel.
type Server struct {
	ln   net.Listener
	path string

	bell *doorbell.Bell // rung when pending gets a call

	mu      sync.Mutex
	pending []*Call
}

// Listen creates the socket at path. A stale socket left by a crashed ntw
// is removed first.
func Listen(path string) (*Server, error) {
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	// Only the user may connect: the socket controls the session.
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	bell, err := doorbell.New()
	if err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{ln: ln, path: path, bell: bell}
	go s.accept()
	return s, nil
}

// Path returns the socket path.
func (s *Server) Path() string { return s.path }

// WakeFD becomes readable when calls are pending.
func (s *Server) WakeFD() int { return s.bell.FD() }

// Pending returns the calls received since the last time.
func (s *Server) Pending() []*Call {
	s.bell.Quiet()
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := s.pending
	s.pending = nil
	return calls
}

// Close stops accepting connections and removes the socket.
func (s *Server) Close() error {
	err := s.ln.Close()
	os.Remove(s.path)
	s.bell.Close()
	return err
}

func (s *Server) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Such as too many open files: it lasts, so do not spin.
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go s.serve(c)
	}
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	r := newScanner(c)
	enc := json.NewEncoder(c)
	for r.Scan() {
		var req Request
		if err := json.Unmarshal(r.Bytes(), &req); err != nil {
			enc.Encode(Response{Error: "bad request: " + err.Error()})
			continue
		}
		call := &Call{Args: req.Args, reply: make(chan Response, 1)}
		s.mu.Lock()
		s.pending = append(s.pending, call)
		s.mu.Unlock()
		s.bell.Ring()
		if err := enc.Encode(<-call.reply); err != nil {
			return
		}
	}
}
