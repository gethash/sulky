package api

import (
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// ---- subagents (board: subagent view) ----

// MSessionSubagents lists a session's subagents, folded from its log.
const MSessionSubagents = "session.subagents" // params Target; result SessionSubagentsResult

// Subagent is one subagent of a session (attention.Subagent): status
// running, waits, done, failed, cancelled or unknown. Without the
// child-session protocol (tracked false) its end is never seen: after the
// run that started it, it reads unknown, never done.
type Subagent = attention.Subagent

// SessionSubagentsResult: the subagents in the order they started, a
// nested one after the one that started it (parent, depth). Prompt and
// report are whole here (capped at 20000 bytes); session.subagent events
// leave them out.
type SessionSubagentsResult struct {
	Session   store.Session `json:"session"`
	Subagents []Subagent    `json:"subagents"`
}
