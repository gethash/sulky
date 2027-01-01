package supervisor

import (
	"sync"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/store"
)

// How a session's store rows follow its log. One store.Apply per event
// costs a transaction on the store's single connection, which every
// session shares; a batch of events costs little more than one. The log
// stays the truth: the rows of a live session trail it by up to
// storeFlushAfter (plus the write), and only for streamed updates that no
// reader of the store waits for (deferrable).
const (
	// storeFlushEvery bounds a batch, so one write never holds the
	// connection long while other sessions wait for theirs.
	storeFlushEvery = 500
	// storeFlushAfter is how long a deferred event waits for others, and
	// how long a batch the store refused waits for its next try.
	storeFlushAfter = 50 * time.Millisecond
	// storeKeepMax bounds the rows a batch keeps while the store refuses
	// its writes (a full disk, a locked database). Past it the batch drops
	// them, and no progress it writes later names a seq from the first
	// dropped event on: the next replay writes them from the log.
	storeKeepMax = 100 * storeFlushEvery
)

// storeBatch is what a session's read loop folded and has not written to
// the store yet. The read loop holds mu from folding an envelope until it
// is in the batch, and a flush computes the progress under mu, so the
// progress written is always the fold's state after the batch's last
// event: last_event_seq never names an event whose row is not written.
// Recovery relies on that when it skips the rows up to it.
type storeBatch struct {
	l      *liveSession
	mu     sync.Mutex
	apply  store.Apply
	timer  *time.Timer // a flush is due (deferred events wait)
	closed bool        // the read loop is done: the timer and flush write nothing
	failed bool        // the last write failed: the timer tries again, a full batch waits for it
	// keepMax is storeKeepMax (a test lowers it).
	keepMax int
	// lost is the seq of the first event whose row the batch dropped, 0
	// while it dropped none: last_event_seq stays below it.
	lost int64
}

func newStoreBatch(l *liveSession) *storeBatch {
	return &storeBatch{l: l, apply: store.Apply{SessionID: l.id, Closed: map[string]string{}}, keepMax: storeKeepMax}
}

// size counts the rows the batch would write.
func (b *storeBatch) size() int {
	a := &b.apply
	return len(a.Events) + len(a.Opened) + len(a.Closed) + len(a.FilesSeen) + len(a.PlanWindows)
}

// flushLocked writes the batch. With progress, the fold's state goes with
// it; a replay leaves it out while it is still inside what the store has
// (the row holds a later state than the replay's). Caller holds b.mu.
func (b *storeBatch) flushLocked(progress bool) {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	l := b.l
	if progress {
		l.mu.Lock()
		b.apply.Progress = l.progress()
		l.mu.Unlock()
		if b.lost > 0 {
			b.apply.Progress.LastEventSeq = min(b.apply.Progress.LastEventSeq, b.lost-1)
		}
	}
	if b.apply.Progress == nil && b.size() == 0 {
		return
	}
	if err := l.sup.Store.Apply(b.apply); err != nil {
		l.sup.Log.Error("store apply", "session", l.id, "err", err)
		// The rows stay for the next try, however often the store refuses
		// them: a later write's last_event_seq would pass them, and no
		// replay would add them. The progress goes with that write.
		b.failed, b.apply.Progress = true, nil
		if b.closed || b.size() > b.keepMax {
			b.drop() // nothing tries again, or too many to keep
		}
		if !b.closed {
			b.timer = time.AfterFunc(storeFlushAfter, b.due)
		}
		return
	}
	if len(b.apply.PlanWindows) > 0 {
		l.sup.Bus.Publish(bus.Event{Type: bus.AccountUsage, ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id})
	}
	b.failed = false
	b.apply = store.Apply{SessionID: l.id, Closed: map[string]string{}}
}

// drop forgets the batch's rows. Only its event rows depend on
// last_event_seq (a replay collects approvals, decisions, files seen and
// plan windows again whatever the store holds), so lost keeps that below
// the first of them. Caller holds b.mu.
func (b *storeBatch) drop() {
	for _, e := range b.apply.Events {
		if b.lost == 0 || e.Seq < b.lost {
			b.lost = e.Seq
		}
	}
	b.apply = store.Apply{SessionID: b.l.id, Closed: map[string]string{}}
}

// replayed decides after an envelope of the replay: a flush every
// storeFlushEvery rows, with the progress only once the replay is past
// what the store had. After a failed write the timer's retry writes it
// (one try per envelope would hold up the replay). Caller holds b.mu.
func (b *storeBatch) replayed() {
	if b.size() >= storeFlushEvery && !b.failed {
		b.flushLocked(b.ahead())
	}
}

// ahead reports whether the fold's state is newer than the session's row:
// it is live, or its replay is past what the store had.
func (b *storeBatch) ahead() bool {
	b.l.mu.Lock()
	defer b.l.mu.Unlock()
	return b.l.live || b.l.state.LastSeq > b.l.indexed
}

// added decides after a live envelope: written at once unless it can
// wait (deferrable), then at the latest storeFlushAfter later. A full
// batch the store refused waits for the timer's retry. Caller holds b.mu.
func (b *storeBatch) added(env eventlog.Envelope, res attention.Result) {
	if !deferrable(env, res) || (b.size() >= storeFlushEvery && !b.failed) {
		b.flushLocked(true)
		return
	}
	if b.timer == nil {
		b.timer = time.AfterFunc(storeFlushAfter, b.due)
	}
}

// due is the timer's flush.
func (b *storeBatch) due() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.size() == 0 {
		return
	}
	b.flushLocked(b.ahead()) // a retry in a replay still inside the store's state
}

// flush writes what is pending with the fold's state now (a stall the
// overlay just set); nothing once the read loop is done.
func (b *storeBatch) flush() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		b.flushLocked(true)
	}
}

// close writes what is left when the read loop ends; later flushes write
// nothing (onDisconnect may finalise the session from its log).
func (b *storeBatch) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	if b.size() > 0 {
		b.flushLocked(b.ahead())
	} else if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
}

// deferrable reports whether a live envelope's rows may wait for the next
// flush: a notification of the agent (message and thought chunks, tool
// call progress, plans) that changes nothing the inbox, the notifier, a
// policy, a held prompt or a handler reads from the store (clients get
// the rest with the event itself). Requests,
// responses, sulky's own frames and the shim's records are written at
// once, as is every envelope that opens or decides an approval, changes
// the state, starts or ends a turn, names files seen, reports limits, or
// reports context, cost or title (session.report: the search pass and
// project.usage read those rows when it comes).
func deferrable(env eventlog.Envelope, res attention.Result) bool {
	if env.Dir != eventlog.DirIn {
		return false
	}
	switch res.Index.Kind {
	case attention.KindMessage, attention.KindThought, attention.KindToolCall, attention.KindToolUpdate,
		attention.KindPlan, attention.KindSubagent, attention.KindInfo, attention.KindReplay: // notifications
	default:
		return false
	}
	return !res.StatusChanged && res.Opened == nil && len(res.Closed) == 0 &&
		!res.InfoChanged && !res.OptionsChanged && !res.WaitsChanged && !res.ReportChanged &&
		!res.TurnChanged && res.Turn == nil && !res.RunEnded &&
		len(res.FilesSeen) == 0 && res.RateLimit == nil
}
