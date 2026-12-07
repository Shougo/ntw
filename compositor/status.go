package compositor

// #include "wlr.h"
// #include "bridge.h"
import "C"

import (
	"io"
	"log"
	"os"
	"os/exec"
	"runtime/cgo"
	"sync"
	"syscall"

	"github.com/Shougo/ntw/bar"
)

// statusCommand runs a status line program such as i3status-rs, as
// swaybar's status_command does, and shows its output on the right of the
// bottom bar.
//
// A goroutine reads the program's output. wlroots must only be called on
// the event loop thread, so the goroutine stores the latest blocks and
// rings a pipe the event loop watches, like the IPC server does.
type statusCommand struct {
	command string
	cmd     *exec.Cmd
	// stdin is kept open and never written: programs that asked for click
	// events read it, and some exit when it is closed.
	stdin io.WriteCloser

	mu      sync.Mutex
	blocks  []bar.Block
	changed bool
	exited  bool

	done chan struct{} // closed when the program has been waited for

	wakeR, wakeW int
	source       *C.struct_wl_event_source
	handle       cgo.Handle
}

// setStatusCommand starts command (run with sh -c) in place of the
// current one. The same command keeps running, so "reload" does not
// restart it, unless it has exited. An empty command stops it.
func (s *Server) setStatusCommand(command string) error {
	if st := s.status; st != nil {
		if st.command == command && !st.hasExited() {
			return nil
		}
		st.stop()
		s.status = nil
		s.statusBlocks = nil
		s.updateBar()
	}
	if command == "" {
		return nil
	}

	st := &statusCommand{command: command, done: make(chan struct{})}
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_NONBLOCK|syscall.O_CLOEXEC); err != nil {
		return err
	}
	st.wakeR, st.wakeW = p[0], p[1]

	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		// A process group of its own, so stop can end sh and the
		// program it started together.
		Setpgid: true,
		// End it if ntw dies without stopping it. The signal is tied to
		// the thread that started it, which is the locked main thread.
		Pdeathsig: syscall.SIGTERM,
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		st.closePipe()
		return err
	}
	if st.stdin, err = cmd.StdinPipe(); err != nil {
		st.closePipe()
		return err
	}
	if err := cmd.Start(); err != nil {
		st.closePipe()
		return err
	}
	st.cmd = cmd

	st.handle = cgo.NewHandle(func() {
		if blocks, ok := st.take(); ok && s.status == st {
			s.statusBlocks = blocks
			s.updateBar()
		}
	})
	st.source = C.ntw_event_loop_add_fd(C.wl_display_get_event_loop(s.display),
		C.int(st.wakeR), C.uintptr_t(st.handle))
	s.status = st

	go func() {
		err := bar.ReadStatus(stdout, st.post)
		if err != nil {
			log.Printf("ntw: status command: %v", err)
		}
		// Clear the status when the program ends or writes nonsense,
		// so stale text does not stay on the bar.
		st.post(nil)
		if err := cmd.Wait(); err != nil {
			log.Printf("ntw: status command %q: %v", command, err)
		}
		st.mu.Lock()
		st.exited = true
		st.mu.Unlock()
		close(st.done)
	}()
	return nil
}

// post stores blocks for the event loop. It runs on the reader goroutine.
func (st *statusCommand) post(blocks []bar.Block) {
	st.mu.Lock()
	st.blocks = blocks
	st.changed = true
	st.mu.Unlock()
	syscall.Write(st.wakeW, []byte{0}) // a full pipe is rung already
}

func (st *statusCommand) hasExited() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.exited
}

// take empties the pipe and returns the latest blocks, if any arrived.
// Updates in between are skipped: only the newest is drawn.
func (st *statusCommand) take() ([]bar.Block, bool) {
	var buf [64]byte
	for {
		if n, err := syscall.Read(st.wakeR, buf[:]); n <= 0 || err != nil {
			break
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.changed {
		return nil, false
	}
	st.changed = false
	return st.blocks, true
}

// stop ends the program and stops watching it. It runs on the event loop
// thread.
func (st *statusCommand) stop() {
	C.wl_event_source_remove(st.source)
	st.handle.Delete()
	if st.cmd.Process != nil {
		syscall.Kill(-st.cmd.Process.Pid, syscall.SIGTERM)
	}
	st.stdin.Close()
	// The reader goroutine may still post until the program is gone;
	// close the pipe after that. Neither end is watched any more.
	go func() {
		<-st.done
		st.closePipe()
	}()
}

func (st *statusCommand) closePipe() {
	syscall.Close(st.wakeR)
	syscall.Close(st.wakeW)
}
