package compositor

import (
	"fmt"
	"io"
	"time"
	"unsafe"
)

// latencyLog measures input latency, for comparing terminals and other
// programs (dtty's scripts/bench/latency.sh reads the file). For each key
// press sent to a client it records three times, all from the press:
//
//   - commit: the focused surface committed a new buffer (the client
//     has drawn its answer);
//   - submit: an output commit included it (ntw has drawn the frame);
//   - present: that frame reached the screen (the output's present
//     event; with DRM this is the page flip).
//
// A commit is taken as the answer to every press still waiting on that
// surface, so the numbers are only right when nothing else redraws it
// (a blinking cursor can answer early; turn blinking off to be sure).
// "ntwctl latency start FILE" turns it on; it is nil when off, and every
// hook checks that first.
type latencyLog struct {
	w   io.WriteCloser
	now func() time.Time

	pending   []*latencySample // waiting for the client's commit
	committed []*latencySample // waiting for an output commit
	submitted []*latencySample // waiting for the present event
	// lastSeq and lastAt are the latest present event: a backend that
	// presents within the commit (headless, some nested ones) sends it
	// before outputCommitted knows the sequence number.
	lastSeq uint32
	lastAt  time.Time

	written, dropped int
}

// latencySample is one key press. surf identifies the surface only; it
// is never dereferenced, so a surface destroyed meanwhile is harmless.
type latencySample struct {
	surf                unsafe.Pointer
	path, app           string
	key, commit, submit time.Time
	seq                 uint32
}

// latencyTimeout drops a press that got no answer, for example a key the
// client ignores.
const latencyTimeout = time.Second

func newLatencyLog(w io.WriteCloser) *latencyLog {
	fmt.Fprintln(w, "# app\tpath\tcommit_ms\tsubmit_ms\tpresent_ms")
	return &latencyLog{w: w, now: time.Now}
}

// key records a press sent to surf, directly ("direct") or through the
// input method ("ime").
func (l *latencyLog) key(surf unsafe.Pointer, path string) {
	if surf == nil {
		return
	}
	now := l.now()
	l.expire(now)
	l.pending = append(l.pending, &latencySample{surf: surf, path: path, key: now})
}

// expire drops presses older than latencyTimeout.
func (l *latencyLog) expire(now time.Time) {
	keep := func(list []*latencySample) []*latencySample {
		out := list[:0]
		for _, s := range list {
			if now.Sub(s.key) < latencyTimeout {
				out = append(out, s)
			} else {
				l.dropped++
			}
		}
		return out
	}
	l.pending = keep(l.pending)
	l.committed = keep(l.committed)
	l.submitted = keep(l.submitted)
}

// commit records that surf (of the program app) committed a new buffer.
func (l *latencyLog) commit(surf unsafe.Pointer, app string) {
	now := l.now()
	out := l.pending[:0]
	for _, s := range l.pending {
		if s.surf == surf {
			s.commit, s.app = now, app
			l.committed = append(l.committed, s)
		} else {
			out = append(out, s)
		}
	}
	l.pending = out
}

// outputCommitted records an output commit with sequence number seq,
// which holds every buffer committed so far.
func (l *latencyLog) outputCommitted(seq uint32) {
	if len(l.committed) == 0 {
		return
	}
	now := l.now()
	for _, s := range l.committed {
		s.submit, s.seq = now, seq
		l.submitted = append(l.submitted, s)
	}
	l.committed = l.committed[:0]
	if seq == l.lastSeq && !l.lastAt.IsZero() {
		l.present(seq, true)
	}
}

// present records the present event of the output commit seq; presented
// is false when the frame was dropped.
func (l *latencyLog) present(seq uint32, presented bool) {
	now := l.now()
	if presented {
		if seq != l.lastSeq || l.lastAt.IsZero() {
			l.lastSeq, l.lastAt = seq, now
		}
		now = l.lastAt
	}
	out := l.submitted[:0]
	for _, s := range l.submitted {
		if s.seq != seq {
			out = append(out, s)
			continue
		}
		if !presented {
			l.dropped++
			continue
		}
		ms := func(t time.Time) string { return fmt.Sprintf("%.3f", float64(t.Sub(s.key).Microseconds())/1000) }
		fmt.Fprintf(l.w, "%s\t%s\t%s\t%s\t%s\n", s.app, s.path, ms(s.commit), ms(s.submit), ms(now))
		l.written++
	}
	l.submitted = out
}

// close ends the log and says how many presses were measured.
func (l *latencyLog) close() (string, error) {
	msg := fmt.Sprintf("%d presses measured, %d without an answer", l.written, l.dropped)
	return msg, l.w.Close()
}
