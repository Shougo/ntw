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
	"github.com/Shougo/ntw/internal/doorbell"
)

// statusCommand runs a status line program such as i3status-rs, as
// swaybar's status_command does, and shows its output on the right of the
// bottom bar.
//
// A goroutine reads the program's output. wlroots must only be called on
// the event loop thread, so the goroutine stores the latest blocks and
// rings a bell the event loop watches, like the IPC server does.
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

	bell   *doorbell.Bell // rung when blocks changes
	source *C.struct_wl_event_source
	handle cgo.Handle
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
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	bell, err := doorbell.New()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		bell.Close()
		return err
	}

	st := &statusCommand{command: command, cmd: cmd, stdin: stdin, bell: bell}
	st.handle = cgo.NewHandle(func() {
		if blocks, ok := st.take(); ok && s.status == st {
			s.statusBlocks = blocks
			s.updateBar()
		}
	})
	st.source = C.ntw_event_loop_add_fd(C.wl_display_get_event_loop(s.display),
		C.int(bell.FD()), C.uintptr_t(st.handle))
	s.status = st

	go func() {
		err := bar.ReadStatus(stdout, st.post)
		if err != nil {
			log.Printf("ntw: status command: %v", err)
			// Nobody reads its output any more: end it, or it would
			// wait for that forever, and "reload" would take it for
			// running.
			stdout.Close()
			st.kill()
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
	}()
	return nil
}

// post stores blocks for the event loop. It runs on the reader goroutine.
func (st *statusCommand) post(blocks []bar.Block) {
	st.mu.Lock()
	st.blocks = blocks
	st.changed = true
	st.mu.Unlock()
	st.bell.Ring()
}

func (st *statusCommand) hasExited() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.exited
}

// kill ends the program, unless it has exited: its process ID may belong
// to another program by now.
func (st *statusCommand) kill() {
	if !st.hasExited() {
		syscall.Kill(-st.cmd.Process.Pid, syscall.SIGTERM)
	}
}

// take quiets the bell and returns the latest blocks, if any arrived.
// Updates in between are skipped: only the newest is drawn.
func (st *statusCommand) take() ([]bar.Block, bool) {
	st.bell.Quiet()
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
	st.kill()
	st.stdin.Close()
	// The reader goroutine may still post until the program is gone; a
	// closed bell ignores it.
	st.bell.Close()
}
