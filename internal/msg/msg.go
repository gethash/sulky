// Package msg names the texts sulky puts in front of people, so that a
// client can say them in its own language: a stable id and the values the
// text puts in. The English text stays beside it for the CLI, the TUI,
// ntfy and clients that do not know an id.
package msg

// Message is one such text. Args are strings, named per id below; a
// client that does not know the id shows the English text instead.
type Message struct {
	ID   string            `json:"id"`
	Args map[string]string `json:"args,omitempty"`
}

// New builds a Message from alternating names and values; empty values
// are left out.
func New(id string, kv ...string) *Message {
	m := &Message{ID: id}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			continue
		}
		if m.Args == nil {
			m.Args = map[string]string{}
		}
		m.Args[kv[i]] = kv[i+1]
	}
	return m
}

// The ids, with the args each carries. Ids only grow; an id keeps its
// meaning (like api.Version).
const (
	// A session's harness ended without being asked to: code (its exit
	// code, "?" if unknown), error (what the shim saw, may be absent).
	HarnessExited = "harness_exited"
	// A session's harness ended with the system, not by itself: event
	// (shutdown or logout). The session is stopped, not in error.
	EndedWithSystem = "ended_with_system"
	// A workspace's setup script: command (its first line), exit.
	SetupFailed   = "setup_failed"
	SetupTimedOut = "setup_timed_out" // command
	// A start held for a workspace (workspace.create with a prompt, a
	// start after setup) was refused when it was due: error. The start
	// stays held; workspace.setup tries it again.
	StartFailed = "start_failed"
	// A reclaim the harness refused because another of its clients still
	// holds the session open: harness, fix (the command that frees it,
	// may be absent).
	SessionInUse = "session_in_use"
	// Push and pull requests: repo; branch for NoCommits.
	NothingToPush = "nothing_to_push"
	NoCommits     = "no_commits"
	PushFailed    = "push_failed" // repo, detail (git's own words)
	NoToken       = "no_token"    // forge ("GitHub")
	// A push origin refused because its branch has commits the local one
	// does not (sulky never forces): repo, branch; commits (how many,
	// absent when unknown) and cause ("rewritten": the branch was rebased
	// or amended after an earlier push; "moved": someone else pushed; both
	// absent when sulky could not ask origin).
	PushRejected = "push_rejected"
	// workspace.pr while that workspace's pull requests are already being
	// opened: workspace (its ref).
	PRInProgress = "pr_in_progress"
	// project.fetch: repo; detail (git's own words) for FetchFailed.
	FetchFailed   = "fetch_failed"
	FetchNoOrigin = "fetch_no_origin"
	// Archive checks: repo; error for StatusUnreadable, branch for
	// BranchNotLanded.
	UncommittedChanges = "uncommitted_changes"
	StatusUnreadable   = "status_unreadable"
	BranchNotLanded    = "branch_not_landed"
	SessionActive      = "session_active"
	// Archive with stop: session, the agent that archive stops first;
	// AgentStopsMidTurn for one mid-turn, whose turn ends unfinished.
	AgentStops        = "agent_stops"
	AgentStopsMidTurn = "agent_stops_mid_turn"
	// What archive refuses even with stop: session.
	ApprovalOpen = "approval_open"
	HandedOff    = "handed_off"
	// Archive keeps a branch sulky did not create: repo, branch.
	BranchKept = "branch_kept"
	// Push in a main or direct workspace whose folder has the default
	// branch checked out (sulky never pushes it): repo, branch.
	OnDefaultBranch = "on_default_branch"
	// Push or pull request in a main or direct workspace whose repo has
	// no refs/remotes/origin/HEAD and no forge to ask: sulky cannot tell
	// its default branch, so it neither pushes nor opens one: repo, path.
	DefaultBranchUnknown = "default_branch_unknown"
	// A proposal (a pull request or a workspace) declined with a reason,
	// but the session that proposed it has ended and its workspace has no
	// live session to tell: session.
	ProposerEnded = "proposer_ended"
	// A workspace proposal whose proposing workspace was archived can
	// only be declined: workspace (its ref).
	PlannerArchived = "planner_archived"
	// A new worktree (place new, a restore, a proposal) in a repo without
	// any commit, which has nothing to branch from: repo. A direct
	// workspace works there until the first commit.
	RepoNoCommits = "repo_no_commits"
	// workspace.restore, or workspace.create (and its dry run) with a name
	// given, under a name an active workspace has: name, suggestion (a
	// free one).
	WorkspaceNameTaken = "workspace_name_taken"
	// A change, or a read of the working tree, asked of an archived
	// workspace: workspace (its ref), id.
	WorkspaceArchived = "workspace_archived"
	// workspace.open found no editor to open the workspace in: editor
	// (the id that was asked for, absent when any would do).
	NoEditor = "no_editor"
	// upload.begin refused a file: UploadTooLarge: name, size and limit
	// (bytes; the daemon's upload_max, or what the quota holds in all);
	// UploadQuota: workspace, free (bytes the workspace still has) and
	// limit (its quota). upload.put, commit or abort named an upload the
	// daemon does not have (never begun, dropped after 10 minutes without
	// a put, or its workspace is gone): UploadGone. upload.commit found
	// the bytes do not hash to what begin said: UploadMismatch (the upload
	// is dropped; send the file again).
	UploadTooLarge = "upload_too_large"
	UploadQuota    = "upload_quota"
	UploadGone     = "upload_gone"
	UploadMismatch = "upload_mismatch"
	// upload.begin found no folder for the workspace: workspace, path.
	// UploadsBusy: the workspace has open (how many) uploads begun and
	// not committed or aborted, as many as a folder takes at once.
	UploadNoFolder = "upload_no_folder"
	UploadsBusy    = "uploads_busy"
	// workspace.diff does not know the scope asked for: scope. A client
	// asking for a scope newer than the daemon falls back on it.
	UnknownScope = "unknown_scope"
	// A start an agent asked for (or the person accepts) in a stop that
	// answers requests itself, in a project with approvals = "ask":
	// project.
	ProjectAsks = "project_asks"
	// system.log of a daemon that writes no log file (started without
	// --log). No args.
	NoLogFile = "no_log_file"
	// project.arrange refused a layout: project (the id no project has, or
	// the one given twice); name (the group name used twice, or longer than
	// max characters); an empty group name has no args.
	ArrangeUnknownProject = "arrange_unknown_project"
	ArrangeProjectTwice   = "arrange_project_twice"
	ArrangeGroupEmpty     = "arrange_group_empty"
	ArrangeGroupTooLong   = "arrange_group_too_long"
	ArrangeGroupTwice     = "arrange_group_twice"
	// Notifications, one Message per line of the body.
	ApprovalNeeded  = "approval_needed"   // title, detail
	QuestionAsked   = "question_asked"    // question: what the agent asks; who: the MCP server or harness that asks, absent for the agent
	QuestionConfirm = "question_confirm"  // message: what to go on with; who: who asks
	QuestionLink    = "question_link"     // host: the page's host; message: what the server says; who: who asks
	WaitingForInput = "waiting_for_input" // summary
	RateLimited     = "rate_limited"      // error, resets_at (unix seconds)
	Stalled         = "stalled"
	Error           = "error"        // error: the session's last error as text
	ContextFull     = "context_full" // percent
	Test            = "test"
	// An agent proposed workspaces or a pull request: title (the
	// workspace's name or the pull request's title), more (how many other
	// workspaces it proposed with it, absent for none).
	WorkspaceProposed = "workspace_proposed"
	PRProposed        = "pr_proposed" // title
)
