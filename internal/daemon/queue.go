package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

// defaultResetGrace is how long after the limit's announced end a held
// prompt goes out: the agent's clock and ours need not agree to the second.
const defaultResetGrace = 10 * time.Second

// resetGrace is defaultResetGrace, or SULKY_TEST_RESET_GRACE in tests: a
// fake agent's clock is ours.
func resetGrace() time.Duration {
	if v, err := time.ParseDuration(os.Getenv("SULKY_TEST_RESET_GRACE")); err == nil && v > 0 {
		return v
	}
	return defaultResetGrace
}

// maxQueued bounds a session's held prompts: each lands in the store and,
// when sent, in the log.
const maxQueued = 50

// queuedParams is what a held prompt keeps of session.prompt.
type queuedParams struct {
	Text        string           `json:"text"`
	Attachments []api.Attachment `json:"attachments,omitempty"`
	// From is the agent that sent it (session.prompt from; nil: the
	// person), resolved when it was held.
	From *attention.EntryFrom `json:"from,omitempty"`
	// Notice marks sulky's own message to the agent (tellProposer): the
	// next one is appended to it while it is held (store.HoldNotice).
	Notice bool `json:"notice,omitempty"`
}

// queuePrompt holds a prompt back until the session's rate limit ends
// (session.prompt with after_reset). The store keeps it, so a restart
// does not lose it; queueLoop sends it. With prompts held already it
// goes behind them, also when no limit is left to wait for.
func (d *Daemon) queuePrompt(s store.Session, q api.SessionPromptParams, from *attention.EntryFrom) (store.Session, error) {
	if s.EndedAt != 0 {
		return s, &api.Error{Code: acp.CodeInvalidParams, Message: "the session has ended; reclaim it first"}
	}
	held := len(s.PromptsQueued) > 0
	if s.State == attention.RateLimited && s.RateLimitResetsAt == 0 {
		return s, &api.Error{Code: acp.CodeInvalidParams, Message: "the agent did not say when the limit ends, so the prompt cannot wait for it; send it later"}
	}
	var at time.Time
	if s.State == attention.RateLimited {
		at = time.Unix(s.RateLimitResetsAt, 0).Add(resetGrace())
	}
	if !at.After(time.Now()) { // nothing to wait for
		if !held {
			return s, d.sup.PromptFrom(s.ID, q.Text, q.Attachments, from)
		}
		return d.holdPrompt(s, q, true, time.Now().Unix(), from)
	}
	return d.holdPrompt(s, q, false, at.Unix(), from)
}

// queueAfterTurn sends a prompt, or holds it back while a turn runs
// (session.prompt with after_turn) until the turn ends; queueLoop sends
// it then. With prompts held already it goes behind them.
func (d *Daemon) queueAfterTurn(s store.Session, q api.SessionPromptParams, from *attention.EntryFrom) (store.Session, error) {
	if s.EndedAt != 0 {
		return s, &api.Error{Code: acp.CodeInvalidParams, Message: "the session has ended; reclaim it first"}
	}
	if len(s.PromptsQueued) == 0 {
		err := d.sup.PromptFrom(s.ID, q.Text, q.Attachments, from)
		var busy *supervisor.BusyError
		if !errors.As(err, &busy) {
			return s, err
		}
	}
	return d.holdPrompt(s, q, true, time.Now().Unix(), from)
}

// releaseHeld sends despite a rate limit (session.prompt with
// release_held): the prompts held for the limit's end go first, in their
// order. The first goes out now, here, since queueLoop would hold it for
// the limit again; the others, and then this one, follow turn by turn.
func (d *Daemon) releaseHeld(s store.Session, q api.SessionPromptParams, from *attention.EntryFrom) (store.Session, error) {
	if s.EndedAt != 0 {
		return s, &api.Error{Code: acp.CodeInvalidParams, Message: "the session has ended; reclaim it first"}
	}
	if err := d.sup.CheckAttachments(s.ID, q.Attachments); err != nil {
		return s, &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
	}
	waiting, err := d.store.SessionHeldPrompts(s.ID)
	if err != nil {
		return s, err
	}
	if len(waiting) == 0 {
		return s, d.sup.PromptFrom(s.ID, q.Text, q.Attachments, from)
	}
	now := time.Now().Unix()
	if err := d.store.ReleaseHeldPrompts(s.ID, now); err != nil {
		return s, err
	}
	first := waiting[0]
	var p queuedParams
	if err := json.Unmarshal(first.Params, &p); err == nil {
		if ok, err := d.store.TakeHeldPrompt(first.ID); err == nil && ok {
			err := d.sup.PromptFrom(s.ID, p.Text, p.Attachments, p.From)
			var busy *supervisor.BusyError
			switch {
			case errors.As(err, &busy):
				// a turn runs after all: it goes when that ends
				first.AfterTurn = true
				if err := d.store.PutBackPrompt(first, now); err != nil {
					d.log.Warn("held prompt: put back", "session", s.ID, "err", err)
				}
			case err != nil:
				d.queueWarning(s, fmt.Sprintf("%s failed: %v", held(first), err))
			}
		}
	}
	return d.holdPrompt(s, q, true, now, from)
}

// queueNotice sends one of sulky's own messages to the agent like
// queueAfterTurn, but while a turn runs it joins the message sulky holds
// for the session already: four workspaces started one after the other
// cost the agent one more turn, not four.
func (d *Daemon) queueNotice(s store.Session, text string) error {
	if s.EndedAt != 0 {
		return &api.Error{Code: acp.CodeInvalidParams, Message: "the session has ended; reclaim it first"}
	}
	if len(s.PromptsQueued) == 0 {
		err := d.sup.PromptFrom(s.ID, text, nil, nil)
		var busy *supervisor.BusyError
		if !errors.As(err, &busy) {
			return err
		}
	}
	params, err := json.Marshal(queuedParams{Text: text, Notice: true})
	if err != nil {
		return err
	}
	_, err = d.store.HoldNotice(store.HeldPrompt{ID: ids.New(), SessionID: s.ID, Params: params, NotBefore: time.Now().Unix(), AfterTurn: true}, text, maxQueued)
	if errors.Is(err, store.ErrQueueFull) {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("the session holds %d prompts already; drop one first", maxQueued)}
	}
	if err != nil {
		return err
	}
	d.announceQueued(s)
	d.kickQueue() // the turn may have ended meanwhile
	return nil
}

// holdPrompt appends a prompt to the session's held prompts.
func (d *Daemon) holdPrompt(s store.Session, q api.SessionPromptParams, afterTurn bool, notBefore int64, from *attention.EntryFrom) (store.Session, error) {
	// Refused now rather than hours later, when nobody watches: the files
	// are read again when the prompt goes out.
	if err := d.sup.CheckAttachments(s.ID, q.Attachments); err != nil {
		return s, &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
	}
	params, err := json.Marshal(queuedParams{Text: q.Text, Attachments: q.Attachments, From: from})
	if err != nil {
		return s, err
	}
	err = d.store.HoldPrompt(store.HeldPrompt{ID: ids.New(), SessionID: s.ID, Params: params, NotBefore: notBefore, AfterTurn: afterTurn}, maxQueued)
	if errors.Is(err, store.ErrQueueFull) {
		return s, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("the session holds %d prompts already; drop one first", maxQueued)}
	}
	if err != nil {
		return s, err
	}
	d.announceQueued(s)
	d.kickQueue() // the turn may have ended meanwhile
	return d.store.Session(s.ID)
}

func (d *Daemon) kickQueue() {
	select {
	case d.queueKick <- struct{}{}:
	default:
	}
}

func (d *Daemon) unqueue(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var t api.SessionUnqueueParams
	if err := api.Decode(p, &t); err != nil {
		return nil, err
	}
	s, err := d.resolveSession(t.Target)
	if err != nil {
		return nil, err
	}
	ok, err := d.store.DropHeldPrompt(s.ID, t.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		if t.ID != "" {
			return nil, &api.Error{Code: api.CodeNotFound, Message: "the session holds no prompt " + t.ID}
		}
		return nil, &api.Error{Code: api.CodeNotFound, Message: "the session holds no prompt back"}
	}
	d.announceQueued(s)
	d.kickQueue() // a prompt behind it may be due now
	return d.store.Session(s.ID)
}

func (d *Daemon) requeue(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.SessionRequeueParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if q.ID == "" {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "name the held prompt (id)"}
	}
	s, err := d.resolveSession(q.Target)
	if err != nil {
		return nil, err
	}
	if q.Text != nil && *q.Text == "" {
		for _, h := range s.PromptsQueued {
			if h.ID == q.ID && h.Attachments == 0 {
				return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "the prompt would have nothing to send; drop it instead"}
			}
		}
	}
	err = d.store.EditHeldPrompt(s.ID, q.ID, q.Text, q.Before != nil, deref(q.Before))
	if errors.Is(err, store.ErrNotFound) {
		return nil, &api.Error{Code: api.CodeNotFound, Message: "the session holds no such prompt"}
	}
	if err != nil {
		return nil, err
	}
	d.announceQueued(s)
	d.kickQueue() // a new first may be due
	return d.store.Session(s.ID)
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// announceQueued publishes the session's held prompts as they are now.
func (d *Daemon) announceQueued(s store.Session) {
	var q api.SessionQueued
	if fresh, err := d.store.Session(s.ID); err == nil {
		s = fresh
		q = api.SessionQueued{QueuedFor: s.PromptQueuedFor, AfterTurn: s.PromptQueuedAfterTurn, Text: s.PromptQueued, Prompts: s.PromptsQueued}
	}
	d.bus.Publish(bus.Event{Type: bus.SessionQueued, ProjectID: d.projectOf(s), WorkspaceID: s.WorkspaceID, SessionID: s.ID, Data: q})
}

// dropQueued drops all of a session's held prompts (it stopped or ended)
// and says so; why empty: no warning (the person stopped it).
func (d *Daemon) dropQueued(s store.Session, why string) {
	n, err := d.store.DropHeldPrompts(s.ID)
	if err != nil || n == 0 {
		return
	}
	d.announceQueued(s)
	if why == "" {
		return
	}
	what := "the held prompt was"
	if n > 1 {
		what = fmt.Sprintf("%d held prompts were", n)
	}
	d.queueWarning(s, what+" not sent: "+why)
	d.log.Warn("held prompts dropped", "session", s.ID, "n", n, "why", why)
}

// held names what a held prompt waits for, for warnings.
func held(q store.HeldPrompt) string {
	if q.AfterTurn {
		return "the prompt held back until the turn ended"
	}
	return "the prompt held back until the rate limit reset"
}

func (d *Daemon) queueWarning(s store.Session, msg string) {
	d.bus.Publish(bus.Event{Type: bus.Warning, ProjectID: d.projectOf(s), WorkspaceID: s.WorkspaceID, SessionID: s.ID, Data: msg})
}

func (d *Daemon) projectOf(s store.Session) string {
	if w, err := d.store.Workspace(s.WorkspaceID); err == nil {
		return w.ProjectID
	}
	return ""
}

// queueLoop sends held prompts when they are due, the first of each
// session only: the rest wait until it went out and its turn ended. A
// session that is busy then (a turn the person started meanwhile, also a
// stalled one; for after_turn the turn it waits for) is looked at again
// when a session's state changes, and shortly anyway; one limited again
// waits for the new end; one that ended, or a prompt the supervisor
// refuses otherwise, is dropped with a warning, so nothing goes out later
// than the person expects.
func (d *Daemon) queueLoop(ctx context.Context) {
	sub := d.bus.Subscribe("all")
	defer d.bus.Unsubscribe(sub)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-sub.C:
				if ev.Type == bus.SessionStateChanged || ev.Type == bus.Resync {
					d.kickQueue()
				}
			}
		}
	}()
	for {
		wait := time.Minute
		qs, err := d.store.HeldPrompts()
		if err != nil {
			d.log.Warn("held prompts", "err", err)
		}
		now := time.Now()
		for i, q := range qs {
			if i > 0 && qs[i-1].SessionID == q.SessionID {
				continue // not the first of its session
			}
			if due := time.Unix(q.NotBefore, 0); due.After(now) {
				wait = min(wait, due.Sub(now))
				continue
			}
			if retry := d.sendQueued(q); retry {
				wait = min(wait, 2*time.Second)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-d.queueKick:
		}
	}
}

// sendQueued sends a session's first held prompt when it is due; true if
// it must be looked at again soon.
func (d *Daemon) sendQueued(q store.HeldPrompt) (retry bool) {
	s, err := d.store.Session(q.SessionID)
	if errors.Is(err, store.ErrNotFound) {
		d.store.DropHeldPrompts(q.SessionID)
		return false
	}
	if err != nil {
		d.log.Warn("held prompt: read the session", "session", q.SessionID, "err", err)
		return true
	}
	drop := func(why string) {
		if ok, err := d.store.TakeHeldPrompt(q.ID); err != nil || !ok {
			return // dropped meanwhile
		}
		d.announceQueued(s)
		d.queueWarning(s, held(q)+" was not sent: "+why)
		d.log.Warn("held prompt dropped", "session", s.ID, "why", why)
	}
	switch {
	case s.EndedAt != 0:
		d.dropQueued(s, "the session has ended")
		return false
	case s.State == attention.Running || s.State == attention.Starting || s.State == attention.NeedsApproval || s.State == attention.Stalled,
		d.sup.Busy(s.ID): // a prompt just sent (releaseHeld) before the store shows its turn
		return true
	case q.AfterTurn && s.State == attention.RateLimited && s.RateLimitResetsAt == 0:
		// the turn ended in a limit nobody knows the end of: sending now
		// would only hit it again
		drop("the turn ended in a rate limit without an end time; send it again later")
		return true // the next one is looked at on its own
	case s.State == attention.RateLimited && s.RateLimitResetsAt > 0 && time.Unix(s.RateLimitResetsAt, 0).Add(resetGrace()).After(time.Now()):
		// limited again (a prompt sent meanwhile): wait for the new end
		at := time.Unix(s.RateLimitResetsAt, 0).Add(resetGrace()).Unix()
		if err := d.store.RescheduleHeldPrompt(q.ID, at); err == nil {
			d.announceQueued(s)
		}
		return false
	}
	var p queuedParams
	if err := json.Unmarshal(q.Params, &p); err != nil {
		drop("it could not be read")
		return true
	}
	// Taken off the queue first, so a crash while sending does not send it
	// twice.
	if ok, err := d.store.TakeHeldPrompt(q.ID); err != nil {
		return true
	} else if !ok {
		return false
	}
	err = d.sup.PromptFrom(s.ID, p.Text, p.Attachments, p.From)
	var busy *supervisor.BusyError
	switch {
	case errors.As(err, &busy):
		// the person got in first: back in its place
		if err := d.store.PutBackPrompt(q, time.Now().Unix()); err != nil {
			d.log.Warn("held prompt: put back", "session", s.ID, "err", err)
		}
		return true
	case err != nil:
		d.announceQueued(s)
		d.queueWarning(s, fmt.Sprintf("%s failed: %v", held(q), err))
		return true // the next one is looked at on its own
	}
	d.announceQueued(s)
	d.log.Info("held prompt sent", "session", s.ID)
	return false
}
