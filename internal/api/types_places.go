package api

import (
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Where a workspace works (its place: a new branch, an existing branch,
// the project folder directly), its title, its earlier runs and its
// terminals' titles.
const (
	// MProjectBranches lists each git repo's branches, newest first, and
	// where each is checked out: the choices of workspace.create with
	// place branch.
	MProjectBranches = "project.branches" // params ProjectBranchesParams; result ProjectBranchesResult
	// MWorkspaceRename sets the title the person gives a workspace; an
	// empty title gives it back to the agent's.
	MWorkspaceRename = "workspace.rename" // params WorkspaceRenameParams; result store.Workspace
	// MWorkspaceSessions lists a workspace's sessions (its runs), newest
	// first, to page back through earlier ones; an archived workspace's
	// by its id, and a restored workspace's on into the archived one it
	// came from.
	MWorkspaceSessions = "workspace.sessions" // params WorkspaceSessionsParams; result WorkspaceSessionsResult
	// MWorkspaceRestore brings an archived workspace back as a new one:
	// on its old branches where they still exist, else on new ones from
	// their base, with a fresh agent only when a prompt is given. Its
	// earlier runs stay the archived workspace's (restored_from).
	MWorkspaceRestore = "workspace.restore" // params WorkspaceRestoreParams; result WorkspaceRestoreResult
	// MTerminalRename sets a terminal's title (Info.title); it outlives
	// the daemon. An empty title removes it.
	MTerminalRename = "terminal.rename" // params TerminalRenameParams; result terminal.Info
)

// Places of workspace.create (WorkspaceCreateParams.place).
const (
	PlaceNew    = workspace.PlaceNew
	PlaceBranch = workspace.PlaceBranch
	PlaceDirect = workspace.PlaceDirect
)

type ProjectBranchesParams struct {
	Project string `json:"project"`
	// Limit caps the branches per repo (0: 200).
	Limit int `json:"limit,omitempty"`
}

type ProjectBranchesResult struct {
	Project string `json:"project"`
	// Repos has one entry per git repo of the project.
	Repos []RepoBranches `json:"repos"`
}

// RepoBranches are one repo's branches: local ones and remote-tracking
// ones without a local branch of that name, the newest tip first.
type RepoBranches struct {
	Repo          string             `json:"repo"`
	DefaultBranch string             `json:"default_branch,omitempty"`
	Branches      []workspace.Branch `json:"branches"`
	Truncated     bool               `json:"truncated,omitempty"`
	Error         string             `json:"error,omitempty"`
	// NoCommits: the repo has no commit yet (git init, nothing
	// committed). Only a direct workspace works there until the first
	// commit; a new or branch one is refused with msg.RepoNoCommits.
	NoCommits bool `json:"no_commits,omitempty"`
}

type WorkspaceRenameParams struct {
	Workspace string `json:"workspace"`
	// Title: one line, at most 200 characters; "" follows the agent's
	// title again.
	Title string `json:"title"`
}

type WorkspaceSessionsParams struct {
	// Workspace: a ref (an active workspace, else the newest archived one
	// of that name) or a workspace id (archived ones too).
	Workspace string `json:"workspace"`
	// Before lists only sessions created before it (unix ms; 0: from the
	// newest), to page back.
	Before int64 `json:"before,omitempty"`
	// Limit caps the list (0: 50).
	Limit int `json:"limit,omitempty"`
}

// WorkspaceSessionsResult: the workspace's sessions, newest first; each
// has its harness, created_at (start) and ended_at (end, 0 while it
// runs). More: there are older ones before the last.
//
// A restored workspace's list goes on, once its own sessions run out,
// with those of the archived workspace it was restored from (and so on
// back): a session's workspace_id says whose it is. RestoredFrom has
// those archived workspaces that the page reaches, newest first, for the
// "restored from archive · archived <date>" line where workspace_id
// changes.
type WorkspaceSessionsResult struct {
	Workspace    string            `json:"workspace"`
	Sessions     []store.Session   `json:"sessions"`
	More         bool              `json:"more,omitempty"`
	RestoredFrom []store.Workspace `json:"restored_from,omitempty"`
}

type WorkspaceRestoreParams struct {
	// Workspace is the archived workspace: its id, or a ref (the newest
	// archived workspace of that name, also while an active workspace has
	// the name; restore it under another one).
	Workspace string `json:"workspace"`
	// Name of the restored workspace ("": the archived one's). A name an
	// active workspace has is refused; the error's data names a free one
	// (suggested_name).
	Name string `json:"name,omitempty"`
	// Prompt starts an agent in the restored workspace, as
	// workspace.create's does (after the setup); "": no agent.
	Prompt string `json:"prompt,omitempty"`
	// DryRun says what a restore would do, making nothing: the workspace
	// as it would be and each repo's plan.
	DryRun bool `json:"dry_run,omitempty"`
	// Place is where the restored workspace works, as workspace.create's
	// place: new (a worktree per git repo), branch (a worktree on the
	// existing branch named in branch), direct (the project folder; it
	// takes no branch, and a worktree's archived work stays on its
	// branch). "": where the archived one worked (a worktree workspace
	// new, a direct or main one direct, or new when branch is given), not
	// the project's branching.
	Place string `json:"place,omitempty"`
	// Branch is the branch every git repo works on instead of the
	// archived workspace's own (or sulky/<name>). In a repo of the
	// archived workspace it continues where it exists and holds that
	// repo's archived work, and is made new at the commit the archived
	// worktree had where it does not exist, so the work goes on from
	// there; with place branch it must exist. One that exists with other
	// work is refused (the error's data names a free one,
	// suggested_branch). A repo the archived workspace did not have (one
	// new in the project; every repo of a direct or main workspace) has no
	// archived work: with place new the branch starts from its default
	// branch and must not exist there, with place branch it is taken as
	// it is.
	Branch string `json:"branch,omitempty"`
}

// WorkspaceRestoreResult is the restored workspace (restored_from set) and
// what happened to each repo of the archived one.
type WorkspaceRestoreResult struct {
	Workspace store.Workspace `json:"workspace"`
	Repos     []RestoredRepo  `json:"repos"`
	// Place is where the restored workspace works (new, branch or
	// direct): the one asked for, else the archived one's.
	Place string `json:"place,omitempty"`
	// SuggestedName, in a refusal's data only: a free name to restore
	// under when the name is taken, or when the old branch sulky/<name>
	// holds other work since (re-created) and the name would continue it.
	SuggestedName string `json:"suggested_name,omitempty"`
	// SuggestedBranch, in a refusal's data only: a branch no repo has,
	// when the branch asked for holds other work.
	SuggestedBranch string `json:"suggested_branch,omitempty"`
}

// How a restore took up a repo (RestoredRepo.How).
const (
	RestoreContinued  = workspace.RestoredContinued  // on its old branch, which was still there
	RestoreFromRemote = workspace.RestoredFromRemote // the local branch was gone; made again from the remote's
	RestoreNew        = workspace.RestoredNew        // the branch was gone or no longer holds the work: a new one from base (or sulky/<name>, if that exists, continued)
	RestoreBranched   = workspace.RestoredBranched   // the branch asked for (branch) made new at the archived commit: the work goes on there
	RestoreDirect     = "direct"                     // a direct workspace: the project folder again
	RestoreLeftOut    = "left_out"                   // the project no longer has the repo
)

// RestoredRepo is one repo of a restore: how it came back (How), the
// branch it works on now, the archived workspace's branch, the base a new
// branch starts from, and the same in English (Note).
type RestoredRepo struct {
	Repo      string `json:"repo"`
	How       string `json:"how"`
	Branch    string `json:"branch,omitempty"`
	OldBranch string `json:"old_branch,omitempty"`
	// OldBranchDeleted (how direct): the archived worktree's branch is
	// gone, so its work is on no branch the project folder could check
	// out; a restore onto a branch (new) still goes on from it.
	OldBranchDeleted bool `json:"old_branch_deleted,omitempty"`
	// OldBranchUnknown (how direct): git could not check the old branch.
	OldBranchUnknown bool   `json:"old_branch_unknown,omitempty"`
	Base             string `json:"base,omitempty"`
	Note             string `json:"note"`
}

type TerminalRenameParams struct {
	ID string `json:"id"`
	// Title: one line, at most 80 characters; "" removes it.
	Title string `json:"title"`
}
