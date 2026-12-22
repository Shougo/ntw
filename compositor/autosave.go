package compositor

// #include "wlr.h"
// #include "bridge.h"
import "C"

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime/cgo"
)

// autosave keeps what "session" prints in a file while ntw runs, and
// removes the file when ntw exits as it should. A file that is there at
// startup therefore means that ntw or the machine crashed, and has the
// windows of that moment.
//
// The methods do nothing on a nil *autosave.
type autosave struct {
	s      *Server
	path   string
	saved  string // what the file has
	armed  bool   // the timer runs
	failed bool   // the last save failed, and that was logged
	timer  *C.struct_wl_event_source
	handle cgo.Handle
}

// autosaveDelay is how long after a change, in milliseconds, the file is
// written: changes often come several at a time.
const autosaveDelay = 2000

func newAutosave(s *Server, path string) *autosave {
	a := &autosave{s: s, path: path}
	a.handle = cgo.NewHandle(func() {
		a.armed = false
		err := a.save()
		if err != nil && !a.failed {
			log.Printf("ntw: session autosave: %v", err)
		}
		a.failed = err != nil
	})
	a.timer = C.ntw_event_loop_add_timer(C.wl_display_get_event_loop(s.display),
		C.uintptr_t(a.handle))
	return a
}

// changed says that a window came, went or moved, or that another tab or
// workspace is shown. New titles are not worth a save.
func (a *autosave) changed() {
	if a == nil || a.armed {
		return
	}
	a.armed = true
	C.wl_event_source_timer_update(a.timer, autosaveDelay)
}

// save writes the file if its contents changed. While launched programs
// have yet to open their windows, it waits: half of a session is not worth
// keeping.
func (a *autosave) save() error {
	if a.s.launches.pending() {
		a.changed()
		return nil
	}
	text := a.s.sessionScript() + "\n"
	if text == a.saved {
		return nil
	}
	if err := writeFile(a.path, text); err != nil {
		return err
	}
	a.saved = text
	return nil
}

// stop ends the saving and removes the file.
func (a *autosave) stop() {
	if a == nil {
		return
	}
	C.wl_event_source_remove(a.timer)
	a.handle.Delete()
	if err := os.Remove(a.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("ntw: session autosave: %v", err)
	}
}

// writeFile replaces the file at path at once, so that a crash leaves the
// old or the new contents. The titles in it are the user's own business:
// only the user can read it.
func writeFile(path, text string) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
