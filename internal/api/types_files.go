package api

import (
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// ---- files: search, grep, what the agent has seen ----

const (
	MWorkspaceGrep    = "workspace.grep"     // params WorkspaceGrepParams; result WorkspaceGrepResult
	MSessionFilesRead = "session.files_read" // params Target; result SessionFilesReadResult
)

// WorkspaceGrepParams searches the files of a workspace's repos (Repo:
// one of them, by id or short name) for Query: a fixed string unless
// Regex (extended regular expression), case ignored unless MatchCase.
// ChangedOnly limits it to the files the workspace's diff changes. Limit
// defaults to 200, at most 500 hits.
type WorkspaceGrepParams struct {
	Workspace   string `json:"workspace"`
	Repo        string `json:"repo,omitempty"`
	Query       string `json:"query"`
	Regex       bool   `json:"regex,omitempty"`
	MatchCase   bool   `json:"match_case,omitempty"`
	ChangedOnly bool   `json:"changed_only,omitempty"`
	Limit       int    `json:"limit,omitempty"`
}

// WorkspaceGrepResult: tracked and untracked files, ignored and binary
// ones skipped; Truncated when more hits were found than returned.
type WorkspaceGrepResult struct {
	Hits      []workspace.GrepHit `json:"hits"`
	Truncated bool                `json:"truncated,omitempty"`
}

// SessionFilesReadResult lists the files a session's agent and its
// subagents read or edited (completed read and edit tool calls), the
// latest call per file and subagent (FileRead.subagent; a file the agent
// and a subagent both read comes once for each), newest first. Stale: the file differs now from what it held right after that
// call (unknown hashes – a file over 8 MiB, or a row from before the
// daemon saw it – count as not stale).
type SessionFilesReadResult struct {
	Session string         `json:"session"`
	Files   []FileReadInfo `json:"files"`
}

// FileReadInfo is a store.FileRead with whether the file changed since
// (Stale) and, when it did, when (ChangedAt: its modification time, unix
// ms) and who: ChangedBy is the sulky session (or its subagent), in this
// workspace or one on the same folder, whose edit or shell write after
// the call left the file as it is now (same size and time, or same
// content). nil when sulky cannot tell: a terminal, the person or
// another program changed it, or something did after the last recorded
// edit; clients say "changed outside sulky".
type FileReadInfo struct {
	store.FileRead
	Stale     bool              `json:"stale,omitempty"`
	ChangedAt int64             `json:"changed_at,omitempty"`
	ChangedBy *store.FileWriter `json:"changed_by,omitempty"`
}

// ---- terminals in a drawer ----

// TerminalAttachParams: with Offset (a byte offset from an earlier
// snapshot's next_offset or an output chunk's), the snapshot starts there
// instead of at the start of the replay buffer, so a view that reattaches
// reads only what it missed.
type TerminalAttachParams struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset,omitempty"`
}

// TerminalResizeResult is the size the PTY has now: the smallest rows and
// columns any connection attached to the terminal asked for.
type TerminalResizeResult struct {
	Rows uint16 `json:"rows"`
	Cols uint16 `json:"cols"`
}
