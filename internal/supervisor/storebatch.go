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
	// storeFlushAfter is how long a deferred event waits for others.
	storeFlushAfter = 50 * time.Millisecond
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
	failed bool        // the last write failed: the batch holds its rows still
}

func newStoreBatch(l *liveSession) *storeBatch {
	return &storeBatch{l: l, apply: store.Apply{SessionID: l.id, Closed: map[string]string{}}}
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
	}
	if b.apply.Progress == nil && b.size() == 0 {
		return
	}
	if err := l.sup.Store.Apply(b.apply); err != nil {
		l.sup.Log.Error("store apply", "session", l.id, "err", err)
		if !b.failed && !b.closed {
			// Kept for one more try: a later write's last_event_seq
			// would pass these rows, and recovery would not add them.
			b.failed, b.apply.Progress = true, nil
			b.timer = time.AfterFunc(storeFlushAfter, b.due)
			return
		}
	} else if len(b.apply.PlanWindows) > 0 {
		l.sup.Bus.Publish(bus.Event{Type: bus.AccountUsage, ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id})
	}
	b.failed = false
	b.apply = store.Apply{SessionID: l.id, Closed: map[string]string{}}
}

// replayed decides after an envelope of the replay: a flush every
// storeFlushEvery rows, with the progress only once the replay is past
// what the store had. Caller holds b.mu.
func (b *storeBatch) replayed() {
	if b.size() >= storeFlushEvery {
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
// wait (deferrable), then at the latest storeFlushAfter later. Caller
// holds b.mu.
func (b *storeBatch) added(env eventlog.Envelope, res attention.Result) {
	if !deferrable(env, res) || b.size() >= storeFlushEvery {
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
	b.flushLocked(true)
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
