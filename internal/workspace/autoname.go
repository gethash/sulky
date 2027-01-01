package workspace

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/store"
)

// Words name a workspace created with nothing typed (board 501): the
// folder keeps its word for good, the branch sulky/<word> only until the
// first prompt names it (RenameAutoBranch). Trees: short, plain ASCII,
// none of them a name a repo's own branches commonly have.
var Words = []string{
	"linden", "rowan", "alder", "birch", "hazel", "aspen", "larch", "cedar",
	"willow", "maple", "beech", "holly", "juniper", "spruce", "poplar", "walnut",
	"chestnut", "cypress", "laurel", "magnolia", "olive", "acacia", "baobab", "sequoia",
	"redwood", "hemlock", "sycamore", "hawthorn", "elder", "myrtle", "cherry", "plum",
	"almond", "ginkgo", "catalpa", "hornbeam", "buckeye", "mulberry", "sassafras", "tupelo",
	"teak", "ebony", "kauri", "rimu", "totara", "tamarack", "yew", "oak",
	"elm", "fir", "pine", "ash", "lime", "box", "carob", "jacaranda",
}

// FreeWord is the first word of Words that is free as FreeName means it;
// once all are taken, the first one numbered (linden-2, …).
func (m *Manager) FreeWord(projectID string) (string, error) {
	repos, err := m.Store.Repos(projectID)
	if err != nil {
		return "", err
	}
	for _, w := range Words {
		if m.nameFree(projectID, repos, w) {
			return w, nil
		}
	}
	return m.FreeName(projectID, Words[0])
}

// ErrNotAutoBranch: the workspace's branch is no longer only sulky's
// word, so RenameAutoBranch leaves it as it is.
var ErrNotAutoBranch = errors.New("branch is not sulky's own word any more")

// RenameAutoBranch renames the branch sulky/<word> of a workspace created
// with nothing typed to sulky/<base> (or base-2, … where that branch
// exists) in each of its worktrees, and records the new name. Only a
// branch sulky made for this workspace is renamed, and only while no
// pull request was opened from it and nothing was pushed (no upstream, no
// remote-tracking branch of that name): a pushed branch or an open pull
// request would lose its link. Any repo that does not hold leaves all as
// they are (ErrNotAutoBranch). The folder keeps the word.
func (m *Manager) RenameAutoBranch(w store.Workspace, base string) (store.Workspace, error) {
	if w.Kind != store.KindWorktree || base == "" || base == w.Name {
		return w, ErrNotAutoBranch
	}
	old := "sulky/" + w.Name
	var wts []store.WorkspaceRepo
	for _, r := range w.Repos {
		if !r.IsWorktree || !r.IsGit {
			continue
		}
		if r.Branch != old || !r.CreatedBranch || r.PRNumber != 0 || pushed(r.Path, old) {
			return w, ErrNotAutoBranch
		}
		wts = append(wts, r)
	}
	if len(wts) == 0 {
		return w, ErrNotAutoBranch
	}
	repos, err := m.Store.Repos(w.ProjectID)
	if err != nil {
		return w, err
	}
	name := ""
	for i := 1; i <= 100 && name == ""; i++ {
		n := base
		if i > 1 {
			n = fmt.Sprintf("%s-%d", base, i)
		}
		if n != w.Name && !branchExists(repos, n) {
			name = n
		}
	}
	if name == "" {
		return w, fmt.Errorf("no free branch name for %q in project %s", base, w.ProjectID)
	}
	branch := "sulky/" + name
	var done []store.WorkspaceRepo
	for _, r := range wts {
		// In the worktree the branch is the one checked out: -m renames it
		// together with its reflog and the worktree's HEAD.
		if out, err := gitOut(r.Path, append(slices.Clip(hooksOff), "branch", "-m", old, branch)...); err != nil {
			for _, d := range done {
				_ = git(d.Path, append(slices.Clip(hooksOff), "branch", "-m", branch, old)...)
			}
			return w, fmt.Errorf("git branch -m in %s: %v: %s", r.Path, err, strings.TrimSpace(out))
		}
		done = append(done, r)
	}
	for i, r := range w.Repos {
		if r.IsWorktree && r.IsGit {
			if err := m.Store.SetRepoBranch(w.ID, r.RepoID, branch); err != nil {
				return w, err
			}
			w.Repos[i].Branch = branch
		}
	}
	return w, nil
}

// pushed reports whether branch has left the machine: an upstream is set,
// or a remote-tracking branch of that name exists on any remote.
func pushed(path, branch string) bool {
	if out, err := gitOut(path, "config", "--get", "branch."+branch+".remote"); err == nil && strings.TrimSpace(out) != "" {
		return true
	}
	out, err := gitOut(path, "for-each-ref", "--format=%(refname)", "refs/remotes/")
	if err != nil {
		return true // unknown: leave the branch alone
	}
	for _, ref := range strings.Fields(out) {
		if strings.HasSuffix(ref, "/"+branch) {
			return true
		}
	}
	return false
}
