package api

import (
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// The composer's queue: a session holds prompts back in a list
// (store.Session.PromptsQueued). session.prompt with after_turn or
// after_reset appends to it; the daemon sends the first when its turn
// ends or its limit resets, the next at the end of the turn after.
const (
	// MSessionRequeue edits a held prompt in place: its text, its place,
	// or both.
	MSessionRequeue = "session.requeue" // params SessionRequeueParams; result store.Session
)

// SessionUnqueueParams names the held prompt session.unqueue drops; an
// empty ID drops the first (what older clients send: a Target alone).
type SessionUnqueueParams struct {
	Target
	ID string `json:"id,omitempty"`
}

// SessionRequeueParams: ID is a held prompt of the session
// (QueuedPrompt.id). Text, if set, replaces its text; Before, if set,
// moves it before that held prompt, or to the end when it is empty.
type SessionRequeueParams struct {
	Target
	ID     string  `json:"id"`
	Text   *string `json:"text,omitempty"`
	Before *string `json:"before,omitempty"`
}

// QueuedPrompt re-exports store.QueuedPrompt for clients.
type QueuedPrompt = store.QueuedPrompt

// QueuedPrompt.After values.
const (
	QueueAfterTurn  = store.QueueAfterTurn
	QueueAfterReset = store.QueueAfterReset
)

// AttachmentRange and AttachmentTerminal re-export the parts of an
// Attachment for clients: a line range of a file, a terminal's last
// lines.
type (
	AttachmentRange    = attention.AttachmentRange
	AttachmentTerminal = attention.AttachmentTerminal
)
