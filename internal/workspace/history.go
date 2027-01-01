package workspace

import (
	"github.com/gethash/sulky/internal/store"
)

// The history of an archived workspace: its worktrees are gone, but its
// branches (unless deleted), its snapshot ref and every commit they reach
// stay in the repos' shared object store. Reads of that history run in the
// project's repo folder and compare commits only, never a working tree.

// Branch states of an archived workspace's repo (WorkspaceRepo.BranchState).
const (
	BranchKept    = "kept"
	BranchDeleted = "deleted"
	BranchUnknown = "unknown"
)

// AtRepos returns w with each git repo's path set to the project's repo
// folder (repos, by id), where git still has the archived workspace's
// commits; a repo the project no longer knows is left out. Plain folders
// keep their path.
func AtRepos(w store.Workspace, repos []store.Repo) store.Workspace {
	path := map[string]string{}
	for _, r := range repos {
		path[r.ID] = r.Path
	}
	out := w
	out.Repos = nil
	for _, r := range w.Repos {
		if r.HasGit() {
			p, ok := path[r.RepoID]
			if !ok {
				continue
			}
			r.Path = p
		}
		out.Repos = append(out.Repos, r)
	}
	return out
}

// BranchStateOf says whether an archived workspace's own branch is still
// in the repo (r.Path the project's repo folder, as AtRepos sets it):
// unknown when git cannot check, "" without a branch of its own. A branch
// of that name that no longer holds the commit the workspace had when it
// was archived (deleted and made again since, for another workspace) is
// not the workspace's: it counts as deleted.
func BranchStateOf(r store.WorkspaceRepo) string {
	state, _ := branchState(r)
	return state
}

// branchState is BranchStateOf, and whether a deleted branch of the name
// exists again as someone else's.
func branchState(r store.WorkspaceRepo) (state string, recreated bool) {
	if !r.IsWorktree || r.Branch == "" {
		return "", false
	}
	if r.Path == "" {
		return BranchUnknown, false
	}
	ref := "refs/heads/" + r.Branch
	_, stderr, err := gitRun(r.Path, "", "show-ref", "--verify", "--quiet", ref)
	switch {
	case err == nil:
		// Without a recorded head (archived before sulky kept it) the name
		// is all there is to go by.
		if r.Head != "" && !isAncestor(r.Path, r.Head, ref) {
			return BranchDeleted, true
		}
		return BranchKept, false
	case exitCode(err) == 1 && stderr == "":
		return BranchDeleted, false
	default:
		return BranchUnknown, false
	}
}

// ArchivedBranchNote explains why history cannot list the archived
// branch's commits. An empty note means the branch can be read.
func ArchivedBranchNote(r store.WorkspaceRepo) string {
	state, recreated := branchState(r)
	switch state {
	case BranchKept:
		return ""
	case BranchDeleted:
		if recreated {
			return "branch " + r.Branch + " was deleted and made again since: its commits are no longer listed"
		}
		return "branch " + r.Branch + " was deleted: its commits are no longer listed"
	case BranchUnknown:
		return "could not check branch " + r.Branch + ": its commits are unavailable"
	default:
		return "the workspace worked in the project folder: it had no branch of its own"
	}
}

// ArchivedCommits is BranchCommits for an archived workspace's repo.
func ArchivedCommits(r store.WorkspaceRepo) RepoCommits {
	if note := ArchivedBranchNote(r); note != "" {
		res := RepoCommits{Repo: r.RepoID, Base: r.Base, Commits: []BranchCommit{}, Note: note}
		if r.IsWorktree {
			res.Branch = r.Branch
		}
		return res
	}
	return BranchCommits(r)
}
