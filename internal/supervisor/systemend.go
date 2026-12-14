package supervisor

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/service"
	"github.com/gethash/sulky/internal/store"
)

// The reasons finalizeFromLog gives a session whose shim went away without
// a harness_exit.
const (
	reasonShimNotRunning = "shim not running"
	reasonShimGone       = "shim disappeared"
)

// A shutdown or logout takes every harness down before the shim notices it
// was asked to stop, so the log shows an exit nobody requested. Such an
// end, within service.EndWindow before a system end, is no error: the
// session is stopped and says why (msg.EndedWithSystem). The fold stays as
// it is; this correction comes from the system's own records, which are as
// durable as the log.

// endedWithSystem says, for a session that ended in error at endMS (unix
// ms), whether the system took it down, and the stopped state's texts.
func (s *Supervisor) endedWithSystem(endMS int64) (lastError string, m *msg.Message, ok bool) {
	e, ok := service.EndedWith(endMS, s.SystemEnds)
	if !ok {
		return "", nil, false
	}
	return "ended with the system (" + e.Kind + ")", msg.New(msg.EndedWithSystem, "event", e.Kind), true
}

// errorOfOurs: the session's error is sulky's word for an end it did not
// ask for (the harness exited, the shim went away), not the agent's.
func errorOfOurs(sess store.Session) bool {
	if m := sess.LastErrorMessage; m != nil {
		return m.ID == msg.HarnessExited
	}
	if strings.Contains(sess.LastError, "unreadable") {
		return false
	}
	return strings.HasPrefix(sess.LastError, reasonShimNotRunning) || strings.HasPrefix(sess.LastError, reasonShimGone)
}

// SettleSystemEnds turns the ended sessions in error that the system took
// down into stopped ones. The daemon runs it at start, before the API
// serves and the notifier runs, so none of them shows or is announced as
// an error. A daemon that watched the shutdown stored these errors before
// the system wrote its record; this is the first moment it can tell. Open
// sessions are Recover's (finalizeFromLog applies the same rule).
func (s *Supervisor) SettleSystemEnds() {
	if len(s.SystemEnds) == 0 {
		return
	}
	byTime := func(a, b service.SystemEnd) int { return cmp.Compare(a.At, b.At) }
	first, last := slices.MinFunc(s.SystemEnds, byTime), slices.MaxFunc(s.SystemEnds, byTime)
	cands, err := s.Store.EndedErrorsBetween(first.At-service.EndWindow.Milliseconds(), last.At+service.EndSlack.Milliseconds())
	if err != nil {
		s.Log.Error("system ends", "err", err)
		return
	}
	for _, sess := range cands {
		if !errorOfOurs(sess) {
			continue
		}
		lastError, m, ok := s.endedWithSystem(sess.StateSince)
		if !ok {
			continue
		}
		s.settleEnded(sess, lastError, m)
	}
}

func (s *Supervisor) settleEnded(sess store.Session, lastError string, m *msg.Message) {
	unlock, _ := s.LockWorkspace(context.Background(), sess.WorkspaceID)
	defer unlock()
	changed, err := s.Store.SetEndedWithSystem(sess.ID, sess.StateSince, lastError, m)
	if err != nil {
		s.Log.Error("system ends", "session", sess.ID, "err", err)
		return
	}
	if !changed {
		return // reclaimed or dismissed meanwhile
	}
	s.Log.Info("session ended with the system", "session", sess.ID, "event", m.Args["event"])
	ws, err := s.Store.Workspace(sess.WorkspaceID)
	if err != nil {
		return
	}
	s.Bus.Publish(bus.Event{Type: bus.SessionStateChanged, ProjectID: ws.ProjectID, WorkspaceID: ws.ID, SessionID: sess.ID,
		Data: StateSnapshot{State: attention.Stopped, Since: sess.StateSince, Summary: sess.LastSummary, LastError: lastError, Ended: true,
			TurnStartedAt: sess.TurnStartedAt, TurnTools: sess.TurnTools, TurnFiles: sess.TurnFiles}})
}
