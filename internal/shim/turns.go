package shim

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/eventlog"
)

// turnFile keeps the file SULKY_TURN_FILE names at the number of the
// session's latest turn, for sulky's git hooks (Sulky-Turn). The number is
// the one the store gives the turn: n when n-1 turns ended before it in the
// whole log, earlier processes of the session included. It comes from the
// same fold, so a run the agent starts itself counts as a turn too. The
// file is written when a turn starts, before its prompt reaches the
// harness, and stays after it ended.
//
// Without the variable (a session of an older daemon) there is no file,
// and the hooks leave Sulky-Turn out. A fold that fails takes the file
// away rather than leave a number that may be wrong.
type turnFile struct {
	path    string
	log     *log.Logger
	st      *attention.State
	ended   int  // turns that ended so far
	written int  // the number in the file (0: none)
	off     bool // the fold failed
}

// newTurnFile folds the session's log so far; nil without a path.
func newTurnFile(path, id, events string, logger *log.Logger) *turnFile {
	if path == "" {
		return nil
	}
	t := &turnFile{path: path, log: logger, st: attention.New(id, 0)}
	// What an earlier process left may be stale; the fold below and the
	// envelopes after it say what holds.
	t.remove()
	if err := eventlog.Read(events, 0, func(e eventlog.Envelope) error {
		t.add(e, false)
		return nil
	}); err != nil && !os.IsNotExist(err) {
		t.fail(fmt.Sprintf("read log: %v", err))
	}
	return t
}

// add folds one envelope; write: a turn that runs after it has its number
// in the file (a turn that started with it, or one a killed shim left
// running, which the next prompt continues).
func (t *turnFile) add(e eventlog.Envelope, write bool) {
	if t == nil || t.off {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			t.fail(fmt.Sprintf("fold: %v", r))
		}
	}()
	r := t.st.Fold(e)
	if r.Turn != nil {
		t.ended++
	}
	if n := t.ended + 1; write && t.st.TurnStartedAt != 0 && n != t.written {
		t.write(n)
	}
}

func (t *turnFile) write(n int) {
	tmp, err := os.CreateTemp(filepath.Dir(t.path), ".turn.*")
	if err != nil {
		t.log.Printf("turn file: %v", err)
		t.remove()
		return
	}
	_, err = tmp.WriteString(strconv.Itoa(n) + "\n")
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), t.path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		t.log.Printf("turn file: %v", err)
		t.remove()
		return
	}
	t.written = n
}

func (t *turnFile) fail(why string) {
	t.log.Printf("turn file off: %s", why)
	t.off = true
	t.remove()
}

// remove takes the file away (the harness ended, or its number is not
// known).
func (t *turnFile) remove() {
	if t != nil {
		t.written = 0
		_ = os.Remove(t.path)
	}
}

// close ends the file with the harness: no turn runs any more.
func (t *turnFile) close() {
	if t != nil {
		t.off = true
		t.remove()
	}
}
