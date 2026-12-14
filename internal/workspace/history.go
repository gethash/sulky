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
// kept or deleted; "" for a repo without a branch of its own (a direct
// workspace's, a plain folder). One ref lookup, no repo code.
func BranchStateOf(r store.WorkspaceRepo) string {
	if !r.IsWorktree || r.Branch == "" {
		return ""
	}
	if git(r.Path, "rev-parse", "--verify", "--quiet", "refs/heads/"+r.Branch) == nil {
		return BranchKept
	}
	return BranchDeleted
}

// ArchivedCommits is BranchCommits for an archived workspace's repo (r.Path
// the project's repo folder): the commits of its branch while the branch
// exists. A deleted branch, or a direct workspace that had none of its
// own, gives no commits and says why in Note.
func ArchivedCommits(r store.WorkspaceRepo) RepoCommits {
	switch BranchStateOf(r) {
	case BranchKept:
		return BranchCommits(r)
	case BranchDeleted:
		return RepoCommits{Repo: r.RepoID, Branch: r.Branch, Base: r.Base, Commits: []BranchCommit{},
			Note: "branch " + r.Branch + " was deleted: its commits are no longer listed"}
	}
	return RepoCommits{Repo: r.RepoID, Base: r.Base, Commits: []BranchCommit{},
		Note: "the workspace worked in the project folder: it had no branch of its own"}
}
