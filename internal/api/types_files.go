package api

import (
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// ---- files: search, grep, what the agent has seen ----

const (
	MWorkspaceGrep    = "workspace.grep"     // params WorkspaceGrepParams; result WorkspaceGrepResult
	MSessionFilesRead = "session.files_read" // params Target; result SessionFilesReadResult

	// MWorkspaceBlob reads one chunk of a workspace's file, whole and
	// byte-exact, for a client on another machine; MSessionImage reads an
	// image a message of a session names.
	MWorkspaceBlob = "workspace.blob" // params WorkspaceBlobParams; result WorkspaceBlobResult
	MSessionImage  = "session.image"  // params SessionImageParams; result SessionImageResult
)

// MaxBlobChunk is the most bytes one workspace.blob call returns, and
// MaxSessionImage the largest image session.image sends.
const (
	MaxBlobChunk    = workspace.MaxBlobChunk
	MaxSessionImage = 10 << 20
)

// WorkspaceBlobParams reads Length bytes (default and at most
// MaxBlobChunk; a larger value is cut to it, Result.Length says how many
// came) from Offset of a file, named as workspace.file names it (Path
// relative to Repo, which may be left out in a workspace with one repo,
// or absolute). Only what workspace.file may show: a file in a repo of
// the workspace or in its .sulky/uploads folder, never git's own
// directory, a link or a file with other names (a hard link). Without
// Commit, Turn and Session the file is read as it is on disk.
//
// Commit (a commit id of the workspace's repo) and, in an archived
// workspace, Turn and Session (as workspace.file takes them; none: the
// newest snapshot) read the file from that tree, as git stores it.
type WorkspaceBlobParams struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo,omitempty"`
	Path      string `json:"path"`
	Offset    int64  `json:"offset,omitempty"`
	Length    int    `json:"length,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Turn      int64  `json:"turn,omitempty"`
	Session   string `json:"session,omitempty"`
}

// WorkspaceBlobResult is one chunk: Data (base64 on the wire) holds
// Length bytes from Offset of the file, Size its whole size, MTime its
// modification time (unix ms; 0 for a file of a snapshot) and SHA256 the
// hash of the whole file in hex, the same on every chunk of one state of
// the file. A client downloads by asking at Offset+Length until it has
// Size bytes, then compares the hash of what it wrote; a file that changed
// in between (another Size, MTime or SHA256 than the first chunk) is read
// again from the start. Repo and Path are the file as workspace.file
// names it; an upload outside the repos has no Repo and Path
// ".sulky/uploads/<name>".
type WorkspaceBlobResult struct {
	Repo   string `json:"repo,omitempty"`
	Path   string `json:"path"`
	Offset int64  `json:"offset"`
	Length int    `json:"length"`
	Data   []byte `json:"data"`
	Size   int64  `json:"size"`
	MTime  int64  `json:"mtime,omitempty"`
	SHA256 string `json:"sha256"`
}

// SessionImageParams asks for an image a message of the session names:
// Seq is the Entry.seq of the message (session.transcript) and Src the
// image's source as the message writes it, a Markdown image's
// destination or a path or file:// URL in its text. The daemon sends
// nothing the message does not name: Src must stand in the text of the
// message at Seq. It need not lie in the workspace (agents save
// screenshots in /tmp): a Src starting with ~/ is the daemon's home, a
// relative one the session's working directory. The file must be a PNG,
// JPEG, GIF or WebP image (by extension and by its first bytes), at most
// MaxSessionImage; a final link is not followed (links in the
// directories on the way are, as macOS's /tmp is one). SVG is refused:
// it can carry script and references to other files.
type SessionImageParams struct {
	Target
	Seq int64  `json:"seq"`
	Src string `json:"src"`
}

// SessionImageResult is the image: its bytes (base64 on the wire), MIME
// type (from its first bytes), size and SHA-256 in hex.
type SessionImageResult struct {
	Data   []byte `json:"data"`
	Mime   string `json:"mime"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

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
