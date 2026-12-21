package shim

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"sync"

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
	ended   int                    // turns that ended so far
	written int                    // the number in the file (0: none)
	off     bool                   // the fold failed
	wrote   func(seq int64, n int) // turnWritten at start
}

// turnWritten, when set (tests), runs whenever the file gets a number,
// with the seq of the envelope that brought it.
var turnWritten func(seq int64, n int)

// newTurnFile takes away what an earlier process left; nil without a
// path. load folds the log so far.
func newTurnFile(path, id string, logger *log.Logger) *turnFile {
	if path == "" {
		return nil
	}
	t := &turnFile{path: path, log: logger, st: attention.New(id, 0), wrote: turnWritten}
	// What an earlier process left may be stale; the fold of the log and
	// the envelopes after it say what holds.
	t.remove()
	return t
}

// errLoaded stops load at the envelope the shim appends next.
var errLoaded = errors.New("loaded")

// load folds the log's envelopes up to seq upto (all with upto < 0).
func (t *turnFile) load(events string, upto int64) {
	if t == nil {
		return
	}
	err := eventlog.Read(events, 0, func(e eventlog.Envelope) error {
		if upto >= 0 && e.Seq > upto {
			return errLoaded
		}
		t.add(e, false)
		return nil
	})
	if err != nil && !errors.Is(err, errLoaded) && !os.IsNotExist(err) {
		t.fail(fmt.Sprintf("read log: %v", err))
	}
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
		if t.write(n) && t.wrote != nil {
			t.wrote(e.Seq, n)
		}
	}
}

func (t *turnFile) write(n int) bool {
	tmp, err := os.CreateTemp(filepath.Dir(t.path), ".turn.*")
	if err != nil {
		t.log.Printf("turn file: %v", err)
		t.remove()
		return false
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
		return false
	}
	t.written = n
	return true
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

// turnFeed runs a turnFile on a goroutine of its own. The fold is a full
// attention.State.Fold per envelope, which keeps the number the store's
// (both fold the same log with the same code); the shim only queues each
// envelope under its lock, so neither the harness's output nor the
// daemon's sends wait on the fold. Envelopes are folded in log order,
// and a prompt goes to the harness only once the fold is through it, so
// the file holds the turn's number before the agent can commit.
type turnFeed struct {
	t    *turnFile
	wake chan struct{}
	done chan struct{} // closed when the goroutine ended (close)

	mu     sync.Mutex
	q      []turnItem
	closed bool
}

type turnItem struct {
	env  *eventlog.Envelope
	fed  chan struct{} // closed once env is folded; nil: nobody waits
	stop bool          // close: end the file
}

// startTurnFeed folds the log up to seq upto, the shim's last before it
// appends, and then what add queues; nil without a turn file.
func startTurnFeed(t *turnFile, events string, upto int64) *turnFeed {
	if t == nil {
		return nil
	}
	f := &turnFeed{t: t, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go f.run(events, upto)
	return f
}

func (f *turnFeed) run(events string, upto int64) {
	defer close(f.done)
	f.t.load(events, upto)
	for {
		f.mu.Lock()
		batch := f.q
		f.q = nil
		f.mu.Unlock()
		for _, it := range batch {
			if it.stop {
				f.t.close()
				return
			}
			f.t.add(*it.env, true)
			if it.fed != nil {
				close(it.fed)
			}
		}
		if len(batch) == 0 {
			<-f.wake
		}
	}
}

// add queues env, which was just appended to the log; the caller holds
// the shim's lock, so the queue is in log order. With wait, it returns a
// channel closed once env is folded and the file says what holds after
// it; nil otherwise, and after close.
func (f *turnFeed) add(env *eventlog.Envelope, wait bool) <-chan struct{} {
	if f == nil {
		return nil
	}
	var fed chan struct{}
	if wait {
		fed = make(chan struct{})
	}
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	f.q = append(f.q, turnItem{env: env, fed: fed})
	f.mu.Unlock()
	f.poke()
	return fed
}

// close ends the file once everything queued is folded, and returns when
// it is gone.
func (f *turnFeed) close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	if !f.closed {
		f.closed = true
		f.q = append(f.q, turnItem{stop: true})
	}
	f.mu.Unlock()
	f.poke()
	<-f.done
}

func (f *turnFeed) poke() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}
