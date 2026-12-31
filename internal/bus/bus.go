// Package bus is the daemon's in-process event bus. Every event carries a
// monotonic revision so UIs can take a snapshot (status → rev) and then
// apply deltas without gaps.
package bus

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
)

// Event types.
const (
	SessionStateChanged = "session.state_changed"
	SessionSummary      = "session.summary"
	SessionEvent        = "session.event" // raw-ish stream for attach / split view
	SessionStarted      = "session.started"
	// SessionOptionsChanged: model, mode, effort or another option of a
	// session changed, by sulky or by the agent.
	SessionOptionsChanged  = "session.options_changed"
	SessionCommandsChanged = "session.commands_changed"
	SessionReport          = "session.report" // context fill, cost, title
	// SessionTurn: a turn started or ended without a state change (data
	// supervisor.StateSnapshot; a state change carries the same in
	// session.state_changed).
	SessionTurn = "session.turn"
	// InboxChanged: an entry was put aside or came back (inbox.snooze,
	// inbox.acknowledge, a snooze that ran out); clients list the inbox
	// again.
	InboxChanged = "inbox.changed"
	// SessionHistory: new rows in session.context_history (a turn ended
	// and the index pass recorded it, or a later report changed the last).
	SessionHistory = "session.history"
	// SessionQueued: the session's held prompts changed: one was held
	// back, edited, moved, sent or dropped (data api.SessionQueued).
	SessionQueued = "session.queued"
	// SessionPlan: the agent sent a new plan (data supervisor.SessionPlan).
	SessionPlan = "session.plan"
	// SessionSubagent: a subagent started, changed or ended (data
	// attention.Subagent without prompt and report).
	SessionSubagent = "session.subagent"
	// SessionFiles: new rows in session.files_read (a read or edit tool
	// call completed, or a shell call's writes were recorded after it
	// ended; data {seq}); clients list the session's files again.
	SessionFiles     = "session.files"
	ApprovalOpened   = "approval.opened"
	ApprovalDecided  = "approval.decided"
	WorkspaceCreated = "workspace.created"
	WorkspaceChanged = "workspace.changed" // state, setup result, run script, archive
	ConflictsChanged = "workspace.conflicts"
	// WorkspaceGitChecked makes a new pass visible when its counts and conflicts stayed the same.
	WorkspaceGitChecked = "workspace.git_checked"
	ProjectChanged      = "project.changed"
	// ProjectCloneProgress and ProjectCloneDone report a project.clone
	// (data api.CloneProgress, api.CloneDone); topic all.
	ProjectCloneProgress = "project.clone_progress"
	ProjectCloneDone     = "project.clone_done"
	// AccountUsage: a harness reported new plan windows (account.usage);
	// clients fetch them again.
	AccountUsage = "account.usage"
	Warning      = "warning"
	// Notification is a notification the daemon decided to send. It
	// goes only to the topic "notify", for a client that shows it.
	Notification = "notification"
	// Resync tells a subscriber that it fell behind and lost events: take a
	// fresh snapshot. It goes to that subscriber only, whatever its topics.
	Resync = "resync"
)

type Event struct {
	Rev         int64  `json:"rev"`
	Type        string `json:"type"`
	ProjectID   string `json:"project_id,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	Data        any    `json:"data,omitempty"`

	// enc is shared by the copies of one published event that Publish
	// hands to its subscribers, so the event is encoded once for all.
	enc *encoding
}

type encoding struct {
	once sync.Once
	b    []byte
	err  error
}

// JSON returns e encoded with encoding/json. An event that Publish
// delivered is encoded once, by the first subscriber that asks, and every
// subscriber gets the same bytes: callers must not modify them. Data must
// not change after Publish (subscribers already share it).
func (e *Event) JSON() ([]byte, error) {
	if e.enc == nil {
		return json.Marshal(e)
	}
	e.enc.once.Do(func() { e.enc.b, e.enc.err = json.Marshal(e) })
	return e.enc.b, e.enc.err
}

// Matches reports whether e belongs to topic: "all" (everything except raw
// session.event and notifications), "project:<id>", "session:<id>"
// (everything of that session including session.event), "notify" (only
// notifications).
func (e *Event) Matches(topic string) bool {
	if e.Type == Notification || topic == "notify" {
		return e.Type == Notification && topic == "notify"
	}
	switch {
	case topic == "all":
		return e.Type != SessionEvent
	case strings.HasPrefix(topic, "project:"):
		return e.Type != SessionEvent && e.ProjectID == strings.TrimPrefix(topic, "project:")
	case strings.HasPrefix(topic, "session:"):
		return e.SessionID == strings.TrimPrefix(topic, "session:")
	}
	return false
}

type Bus struct {
	rev  atomic.Int64
	mu   sync.Mutex // held while publishing: revisions reach every subscriber in order
	subs map[*Sub]struct{}
}

type Sub struct {
	C      chan Event
	mu     sync.Mutex
	topics map[string]bool
	lost   bool // a resync already marks this run of drops (guarded by Bus.mu)
}

func New() *Bus { return &Bus{subs: map[*Sub]struct{}{}} }

// Rev returns the current revision.
func (b *Bus) Rev() int64 { return b.rev.Load() }

// Publish assigns a revision and delivers e to matching subscribers. Slow
// subscribers lose events rather than blocking the daemon. A reserved
// buffer slot holds a Resync even when the last published event is lost.
func (b *Bus) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e.Rev = b.rev.Add(1)
	// A fresh encoding for each publish: e may be a delivered event sent
	// again, whose bytes carry the earlier revision.
	e.enc = nil
	for s := range b.subs {
		if !s.match(&e) {
			continue
		}
		if e.enc == nil {
			e.enc = &encoding{}
		}
		// Publish is the only sender and the consumer can only free slots.
		if len(s.C) < cap(s.C)-1 {
			s.C <- e
			s.lost = false
		} else if !s.lost {
			s.C <- Event{Rev: e.Rev, Type: Resync}
			s.lost = true
		}
	}
}

func (b *Bus) Subscribe(topics ...string) *Sub {
	s := &Sub{C: make(chan Event, 1024+1), topics: map[string]bool{}}
	s.Add(topics...)
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	return s
}

func (b *Bus) Unsubscribe(s *Sub) {
	b.mu.Lock()
	delete(b.subs, s)
	b.mu.Unlock()
}

func (s *Sub) Add(topics ...string) {
	s.mu.Lock()
	for _, t := range topics {
		s.topics[t] = true
	}
	s.mu.Unlock()
}

func (s *Sub) Remove(topics ...string) {
	s.mu.Lock()
	for _, t := range topics {
		delete(s.topics, t)
	}
	s.mu.Unlock()
}

func (s *Sub) match(e *Event) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for t := range s.topics {
		if e.Matches(t) {
			return true
		}
	}
	return false
}
