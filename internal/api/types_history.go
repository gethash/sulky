package api

import (
	"github.com/gethash/sulky/internal/workspace"
)

// ---- git history of a workspace ----

const (
	// MWorkspaceHistory reads the commit log of each git repo of a
	// workspace, with a lane graph, ref chips and the sulky session behind
	// each commit. Archived workspaces can be read, too.
	MWorkspaceHistory = "workspace.history" // params WorkspaceHistoryParams; result WorkspaceHistoryResult
	// MWorkspaceWatch holds or releases a lease on a workspace's refs: while
	// a connection holds one, the daemon watches the refs of the workspace's
	// repos and publishes a workspace.changed event {"refs": ref} when they
	// move (a commit, a checkout, a fetch, a push). A lease ends when the
	// connection closes or after WatchLeaseSeconds without being renewed,
	// so a client calls it again about every WatchRenewSeconds while it
	// shows a history.
	MWorkspaceWatch = "workspace.watch" // params WorkspaceWatchParams; result {}
	// MCancel ends the in-flight request of this connection with the given
	// id. It is sent as a notification (no id, no answer). The request then
	// fails with its context's error; what it already did stays done. A
	// daemon that does not know the method ignores it, as it ignores every
	// unknown notification.
	MCancel = "cancel" // params CancelParams; no result
)

// Lease timing of workspace.watch, in seconds.
const (
	WatchLeaseSeconds = 120
	WatchRenewSeconds = 60
)

// CancelParams names the request to cancel: the number the client sent as
// its id. Cancelling an id that is no longer in flight does nothing.
type CancelParams struct {
	ID int64 `json:"id"`
}

// Values of WorkspaceHistoryParams.Scope.
const (
	HistoryBranch = string(workspace.LogBranch) // the branch's own commits since its base (the default)
	HistoryBase   = string(workspace.LogBase)   // the branch's and the base's, with what the base has that the branch lacks marked incoming
	HistoryAll    = string(workspace.LogAll)    // every local branch, incoming marked as in HistoryBase
)

// WorkspaceHistoryParams asks for one page of each git repo's log. Repo
// (an id or short name) keeps it to that repo, and a Cursor needs it:
// cursors belong to one repo. Cursor is RepoHistory.next_cursor of an
// earlier call with the same workspace, repo and scope; Limit is the page
// size (default 50, at most 200).
type WorkspaceHistoryParams struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// WorkspaceHistoryResult has one entry per git repo, in the workspace's
// order (repos without git are left out); a repo git could not read has
// its error in it.
type WorkspaceHistoryResult = []RepoHistory

// Attribution says which sulky session made a commit. The daemon reads it
// from the commit's Sulky-Session and Sulky-Turn trailers and looks the
// session up; it never infers one from authorship or time. A session id the
// daemon does not know (another machine's, a purged workspace's) comes back
// with only Session and Turn set and Unknown true.
type Attribution struct {
	Session string `json:"session"`
	// Turn is the number n of the commit's Sulky-Turn trailer: the n-th turn
	// of the session, counted from 1 in the order turns ended, the numbering
	// clients show. 0: the commit names no turn.
	Turn int `json:"turn,omitempty"`
	// Seq is the seq that ended that turn (session.context_history, the
	// anchor clients reveal in the transcript) and StartSeq the envelope
	// that began it (0 if not recorded). Both are 0 when the turn has not
	// ended yet (the commit came from the running turn) or Turn is 0.
	Seq      int64 `json:"seq,omitempty"`
	StartSeq int64 `json:"start_seq,omitempty"`
	// Workspace is the id of the session's workspace, WorkspaceRef its
	// "project/name" and WorkspaceTitle what it is shown as.
	Workspace      string `json:"workspace,omitempty"`
	WorkspaceRef   string `json:"workspace_ref,omitempty"`
	WorkspaceTitle string `json:"workspace_title,omitempty"`
	SessionTitle   string `json:"session_title,omitempty"`
	Harness        string `json:"harness,omitempty"`
	Model          string `json:"model,omitempty"`
	// Archived: the session's workspace is archived.
	Archived bool `json:"archived,omitempty"`
	// Unknown: no such session in this daemon's store; only Session and
	// Turn are set.
	Unknown bool `json:"unknown,omitempty"`
}

// HistoryCommit is a workspace.LogCommit with its attribution (nil: the
// commit has no Sulky-Session trailer).
type HistoryCommit struct {
	workspace.LogCommit
	Attribution *Attribution `json:"attribution,omitempty"`
}

// RepoHistory is workspace.RepoLog (see it for each field) with the
// attributed commits, who landed what the base gained, and the pull request.
type RepoHistory struct {
	Repo           string `json:"repo"`
	Branch         string `json:"branch,omitempty"`
	Base           string `json:"base,omitempty"`
	Upstream       string `json:"upstream,omitempty"`
	State          string `json:"state"`
	Shallow        bool   `json:"shallow,omitempty"`
	MergeBase      string `json:"merge_base,omitempty"`
	AheadBase      int    `json:"ahead_base"`
	BehindBase     int    `json:"behind_base"`
	AheadUpstream  *int   `json:"ahead_upstream,omitempty"`
	BehindUpstream *int   `json:"behind_upstream,omitempty"`
	// Commits is one page, newest first, in the order of the lane graph.
	Commits []HistoryCommit `json:"commits"`
	// NextCursor is the cursor of the following page, "" at the end.
	NextCursor string `json:"next_cursor,omitempty"`
	Error      string `json:"error,omitempty"`
	// PR is the number of the branch's pull request (0: none known): the
	// client puts it on the head chip.
	PR int `json:"pr,omitempty"`
	// LandedBy are the distinct sessions known to this daemon behind the
	// BehindBase commits the base has that the branch lacks, newest first,
	// whatever the scope and page: read from the newest 50 of those
	// commits, only the ones that carry a Sulky-Session trailer (a squash
	// merge on a forge usually drops it). They name the session, not a
	// turn (turn, seq and start_seq are 0). Empty when none do.
	LandedBy []Attribution `json:"landed_by,omitempty"`
	// CommitURL is the web address of a commit of this repo on the forge
	// that serves its origin, without the commit: a client appends a full
	// commit id ("https://github.com/o/n/commit/"). Empty without an origin
	// sulky can read or on a host it knows no forge for.
	CommitURL string `json:"commit_url,omitempty"`
	// Note says why a repo of an archived workspace has no commits to show
	// (its branch was deleted, it worked in the project folder).
	Note string `json:"note,omitempty"`
}

// WorkspaceWatchParams: On true takes or renews this connection's lease on
// the workspace, false releases it.
type WorkspaceWatchParams struct {
	Workspace string `json:"workspace"`
	On        bool   `json:"on"`
}

// ---- the history of one file ----

// MWorkspaceFileHistory reads one file's timeline in a workspace: the
// commits of the workspace branch that changed it, following renames, mixed
// by time with the turns of the workspace's sessions that edited it.
const MWorkspaceFileHistory = "workspace.file_history" // params WorkspaceFileHistoryParams; result FileHistory

// WorkspaceFileHistoryParams asks for one page of a file's timeline. Path
// is relative to its repo (with Repo, an id or short name) or absolute
// inside one of the workspace's repos. Cursor is FileHistory.next_cursor of
// an earlier call with the same workspace and path; Limit is the number of
// commits on a page (default 50, at most 200).
type WorkspaceFileHistoryParams struct {
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	Repo      string `json:"repo,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// Values of FileHistoryEntry.Kind.
const (
	FileEntryCommit = "commit" // a commit of the branch that changed the file
	FileEntryEdit   = "edit"   // a turn whose agent edited the file
)

// FileHistoryEntry is one point in a file's timeline.
//
// A commit has SHA, Subject, Body (see workspace.LogCommit), Author,
// Status ("A", "M", "D" or "R") and, for a rename, OldPath; Attribution
// when it carries a Sulky-Session trailer. An edit is one turn of one session that edited the file (any
// number of edits in that turn count once): Attribution names the session
// and turn, with Seq the seq that ended the turn (0 while it runs) – the
// value workspace.diff takes for scope turn with Session and Path, which is
// the entry's "diff with previous". Time is the commit's author time or the
// turn's last edit, unix ms. Path is the file's path at that point.
type FileHistoryEntry struct {
	Kind        string       `json:"kind"`
	Time        int64        `json:"time"`
	Path        string       `json:"path"`
	SHA         string       `json:"sha,omitempty"`
	Subject     string       `json:"subject,omitempty"`
	Body        string       `json:"body,omitempty"`
	Author      string       `json:"author,omitempty"`
	Status      string       `json:"status,omitempty"`
	OldPath     string       `json:"old_path,omitempty"`
	Attribution *Attribution `json:"attribution,omitempty"`
}

// FileHistory is one page of a file's timeline, newest first. A page holds
// one page of commits and the edits newer than its oldest commit that no
// earlier page held; the last page holds every edit left. NextCursor is ""
// at the end. A repo without git has only edits; Error says why git could
// not be read, Note why there is nothing to show (a file outside every
// repo, an archived workspace whose branch is gone).
type FileHistory struct {
	Repo       string             `json:"repo,omitempty"`
	Path       string             `json:"path"`
	Entries    []FileHistoryEntry `json:"entries"`
	NextCursor string             `json:"next_cursor,omitempty"`
	Error      string             `json:"error,omitempty"`
	Note       string             `json:"note,omitempty"`
	// CommitURL: as RepoHistory.commit_url, for Open on GitHub.
	CommitURL string `json:"commit_url,omitempty"`
}
