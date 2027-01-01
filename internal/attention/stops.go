package attention

import (
	"encoding/json"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
)

// Stop is one stop of the ring (plan, ask, edits, auto) as a session's
// harness resolves it: session.options lists all four in ring order.
type Stop struct {
	ID   string `json:"id"`   // plan | ask | edits | auto
	Name string `json:"name"` // Plan, Ask, Edits, Auto
	// Available: the agent offers every option value the stop sets.
	Available bool `json:"available"`
	// Locked: the project has approvals = "ask" and the stop answers
	// requests itself (edits, auto): switching to it needs confirm.
	Locked bool `json:"locked,omitempty"`
	// Mode is what the stop sets, as the harness's stops entry says
	// ("acceptEdits"; Codex's plan: "collaboration_mode=plan mode=read-only").
	Mode    string `json:"mode"`
	Current bool   `json:"current,omitempty"`
}

// StopNames are the stops' names for people.
var StopNames = map[string]string{config.StopPlan: "Plan", config.StopAsk: "Ask", config.StopEdits: "Edits", config.StopAuto: "Auto"}

// stopPreference is the order in which a stop is taken for the options in
// effect when the logged one no longer matches them: the one that asks
// most first, so a mode shared by several stops (OpenCode's build) never
// counts as one that answers by itself.
var stopPreference = []string{config.StopAsk, config.StopPlan, config.StopEdits, config.StopAuto}

// StopMatches reports whether the options in effect are what stop sets
// (every option it names has that value).
func StopMatches(h config.Harness, stop string, opts []acp.ConfigOption) bool {
	sets := h.StopSettings(stop)
	if len(sets) == 0 {
		return false
	}
	for _, st := range sets {
		o, ok := findOption(opts, st.Option)
		if !ok || o.Value() != st.Value {
			return false
		}
	}
	return true
}

// StopAvailable reports whether the agent offers every value stop sets.
func StopAvailable(h config.Harness, stop string, opts []acp.ConfigOption) bool {
	sets := h.StopSettings(stop)
	if len(sets) == 0 {
		return false
	}
	for _, st := range sets {
		o, ok := findOption(opts, st.Option)
		if !ok {
			return false
		}
		if vs := o.Values(); len(vs) > 0 && !hasValue(vs, st.Value) {
			return false
		}
	}
	return true
}

// FindStopOption returns the option a stop entry names: by id, else by
// category; "" is the mode option.
func FindStopOption(opts []acp.ConfigOption, name string) (acp.ConfigOption, bool) {
	return findOption(opts, name)
}

func findOption(opts []acp.ConfigOption, name string) (acp.ConfigOption, bool) {
	if name == "" {
		name = "mode"
		for _, o := range opts {
			if o.Category == name {
				return o, true
			}
		}
	}
	for _, o := range opts {
		if o.ID == name {
			return o, true
		}
	}
	for _, o := range opts {
		if o.Category == name {
			return o, true
		}
	}
	return acp.ConfigOption{}, false
}

func hasValue(vs []acp.ConfigOptionValue, v string) bool {
	for _, x := range vs {
		if x.Value == v {
			return true
		}
	}
	return false
}

// EffectiveStop is the stop a session is in: the one sulky last set
// (State.Stop) while the options still are what it sets, else the first
// stop the options match (ask before plan, edits and auto), else "" (a
// mode outside the ring, e.g. bypassPermissions: sulky asks as in ask).
func EffectiveStop(h config.Harness, logged string, opts []acp.ConfigOption) string {
	if logged != "" && StopMatches(h, logged, opts) {
		return logged
	}
	for _, id := range stopPreference {
		if StopMatches(h, id, opts) {
			return id
		}
	}
	return ""
}

// StopViews lists the four stops for clients. guarded: the project has
// approvals = "ask", so edits and auto are locked unless the session is in
// them.
func StopViews(h config.Harness, current string, opts []acp.ConfigOption, guarded bool) []Stop {
	if len(h.Stops) == 0 {
		return nil
	}
	out := make([]Stop, 0, len(config.StopIDs))
	for _, id := range config.StopIDs {
		v := Stop{ID: id, Name: StopNames[id], Available: StopAvailable(h, id, opts), Current: id == current}
		for i, st := range h.StopSettings(id) {
			if i > 0 {
				v.Mode += " "
			}
			if st.Option != "" {
				v.Mode += st.Option + "="
			}
			v.Mode += st.Value
		}
		v.Locked = guarded && !config.StopAsks(id) && !v.Current
		out = append(out, v)
	}
	return out
}

// TurnCursor is a prompt of the session (the envelope that sent it) and
// the session cursor the agent announced before it ("" for none: the
// first prompt, a slash command, an agent without cursors).
type TurnCursor struct {
	PromptSeq int64
	Cursor    string
}

// notePrompt records a prompt for its cursor.
func (s *State) notePrompt(seq int64) {
	s.Cursors = append(s.Cursors, TurnCursor{PromptSeq: seq})
}

// noteCursor gives the running prompt the first cursor announced during
// it. Cursors replayed by session/load anchor history already in the log
// and are left out.
func (s *State) noteCursor(u *acp.SessionUpdate) {
	if s.loading || s.promptID == "" || u.CursorID == "" || len(s.Cursors) == 0 {
		return
	}
	if last := &s.Cursors[len(s.Cursors)-1]; last.Cursor == "" {
		last.Cursor = u.CursorID
	}
}

// noteStop takes the stop a successful set_config_option was sent for.
func (s *State) noteStop(asked acp.SetConfigOptionParams, r *Result) {
	if stop := acp.StopOf(asked.Meta); stop != "" && stop != s.Stop {
		s.Stop = stop
		r.OptionsChanged = true
	}
}

// CursorAfter returns the fork point after the turn that ended at seq:
// the cursor before the next prompt. whole is true when no prompt follows
// (fork the whole session); ok is false when the next prompt has no
// cursor.
func (s *State) CursorAfter(seq int64) (cursor string, nextPrompt int64, whole, ok bool) {
	for _, c := range s.Cursors {
		if c.PromptSeq > seq {
			return c.Cursor, c.PromptSeq, false, c.Cursor != ""
		}
	}
	return "", 0, true, true
}

// foldForked ends the part of a log copied from the session it was forked
// from: what was open there stays there, and the next started record
// begins this session's own process.
func (s *State) foldForked(e eventlog.Envelope, sys eventlog.Sys, r *Result) {
	s.Ended = true
	s.ForkedFrom = sys.From
	s.Warnings = nil // copied warnings describe the source, not this run
	s.usable = sys.Usable
	s.endTurn(r)
	s.agentsGone(e.TS, r) // the copy keeps their frames, not their process
	s.promptID = ""
	s.selfRun = false
	for _, k := range s.approvalKeys() {
		s.closeApproval(k, "cancelled", r)
	}
	s.Unanswered = map[string]json.RawMessage{}
	s.Declines = map[string]json.RawMessage{}
	s.afterTurn, s.codexRun = false, false
	r.Index.Summary = "forked from session " + sys.From
	r.InfoChanged = true
}
