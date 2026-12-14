package api

import (
	"github.com/gethash/sulky/internal/store"
)

// MSessionFork rewinds a session: a new session continues the
// conversation after an earlier turn (the old one is stopped and kept),
// and with Files the worktree goes back to the snapshot after that turn.
const MSessionFork = "session.fork" // params SessionForkParams; result SessionForkResult; error CodeConfirm without confirm (files)

// SessionForkParams: AfterTurn is the turn the fork keeps last, named by
// the seq that ended it (store.Turn.seq of session.context_history, as
// workspace.diff's turn); 0: the whole session. Files also restores the
// working tree to the snapshot taken when that turn ended: the state
// before stays as a new workspace "<name>-before-rewind" (a worktree on
// a branch from the current HEAD with the current files, uncommitted;
// archivable); destructive, so it needs Confirm. FilesOnly restores the
// files and leaves the conversation alone (implies Files).
//
// BeforeFirst goes back to before the session's first turn (AfterTurn
// stays 0): the conversation goes on in a new session of the workspace
// with the source's agent, model, mode and effort (nothing to fork, so no
// forked_from), and Files go back to the snapshot taken before the first
// prompt went out (session.context_history's before_first says whether
// there is one).
type SessionForkParams struct {
	Target
	AfterTurn   int64 `json:"after_turn,omitempty"`
	BeforeFirst bool  `json:"before_first,omitempty"`
	Files       bool  `json:"files,omitempty"`
	FilesOnly   bool  `json:"files_only,omitempty"`
	Confirm     bool  `json:"confirm,omitempty"`
}

// SessionForkResult: Session is the new session (empty with files_only),
// now the workspace's current one (store.Session.forked_from names the
// source). Method says how the agent got the conversation: fork (ACP
// session/fork at the cursor before the next turn), whole (session/fork of
// the whole session: no turn follows, or the agent forks only whole
// sessions, as OpenCode) or transcript (the agent cannot fork: a new
// session whose first prompt carries the transcript up to the turn) or
// new (before_first: a new session, without the conversation).
// Note says what differs from what was asked. Workspace is the
// "before rewind" workspace (files); Restored the files the working tree
// got back, per repo path (git's paths, at most 200 each).
type SessionForkResult struct {
	Session   *store.Session      `json:"session,omitempty"`
	Method    string              `json:"method,omitempty"` // ForkMethod*
	Note      string              `json:"note,omitempty"`
	Workspace *store.Workspace    `json:"workspace,omitempty"`
	Restored  map[string][]string `json:"restored,omitempty"`
}

// Values of SessionForkResult.Method.
const (
	ForkMethodTurn       = "fork"
	ForkMethodWhole      = "whole"
	ForkMethodTranscript = "transcript"
	ForkMethodNew        = "new"
)
