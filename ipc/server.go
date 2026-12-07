package ipc

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"
	"syscall"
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

	// A non-blocking pipe used as a doorbell. Raw fds, not *os.File:
	// os.File.Fd would switch the fd to blocking mode.
	wakeR, wakeW int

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
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_NONBLOCK|syscall.O_CLOEXEC); err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{ln: ln, path: path, wakeR: p[0], wakeW: p[1]}
	go s.accept()
	return s, nil
}

// Path returns the socket path.
func (s *Server) Path() string { return s.path }

// WakeFD becomes readable when calls are pending.
func (s *Server) WakeFD() int { return s.wakeR }

// Pending empties the wake pipe and returns the calls received so far.
func (s *Server) Pending() []*Call {
	// The pipe is only a doorbell; empty it. A byte written after this
	// rings the bell again, so no call is missed.
	var buf [64]byte
	for {
		if n, err := syscall.Read(s.wakeR, buf[:]); n <= 0 || err != nil {
			break
		}
	}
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
	syscall.Close(s.wakeW)
	syscall.Close(s.wakeR)
	return err
}

func (s *Server) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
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
		// EAGAIN means the pipe is full: the bell is already ringing.
		syscall.Write(s.wakeW, []byte{0})
		if err := enc.Encode(<-call.reply); err != nil {
			return
		}
	}
}
