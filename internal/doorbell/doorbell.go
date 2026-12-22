// Package doorbell wakes an event loop from other goroutines.
//
// wlroots must only be called on the thread of its event loop. A goroutine
// with something for that thread (an ntwctl request, a new status line)
// stores it and rings the bell; the event loop watches FD, and once it is
// readable calls Quiet and takes what was stored.
package doorbell

import (
	"sync"
	"syscall"
)

// Bell is a non-blocking pipe. Raw fds, not *os.File: os.File.Fd would
// switch the fd to blocking mode.
type Bell struct {
	mu     sync.Mutex // guards closed, and the fds against use after Close
	r, w   int
	closed bool
}

// New makes a bell. Close frees it.
func New() (*Bell, error) {
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_NONBLOCK|syscall.O_CLOEXEC); err != nil {
		return nil, err
	}
	return &Bell{r: p[0], w: p[1]}, nil
}

// FD is readable from Ring until Quiet.
func (b *Bell) FD() int { return b.r }

// Ring makes FD readable. Any goroutine may call it, also after Close, when
// it does nothing: a write to the closed fd could reach another file that
// got the same number since.
func (b *Bell) Ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		// EAGAIN means the pipe is full: the bell is already ringing.
		syscall.Write(b.w, []byte{0})
	}
}

// Quiet makes FD unreadable until the next Ring. Call it before taking what
// was stored: a Ring after it is then never missed.
func (b *Bell) Quiet() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	var buf [64]byte
	for {
		if n, err := syscall.Read(b.r, buf[:]); n <= 0 || err != nil {
			return
		}
	}
}

// Close closes the pipe. Stop watching FD first. Calling it twice is a
// no-op.
func (b *Bell) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	syscall.Close(b.w)
	syscall.Close(b.r)
}
