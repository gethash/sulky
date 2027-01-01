// Package workspace manages projects' repos and workspaces (git worktrees).
package workspace

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
)

// MainName is the name of the automatically created main-checkout workspace.
const MainName = "main"

type Manager struct {
	Layout paths.Layout
	Store  *store.Store
	// Ports is used for main workspaces created during sync.
	Ports PortRange
}

// SyncProjects writes all projects from cfg into the store, archives removed
// ones and ensures every project has a main workspace. The per-repo git reads
// run with bounded parallelism (syncParallel); the store writes stay serial
// and in project order. Nothing is cached between syncs: origin/HEAD and HEAD
// can move, so every read runs again.
func (m *Manager) SyncProjects(cfg *config.Config) error {
	ids := cfg.ProjectIDs()
	facts := readRepoFactsAll(cfg, ids)
	var errs []error
	for i, id := range ids {
		if err := m.syncProject(id, cfg.Project[id], facts[i]); err != nil {
			errs = append(errs, fmt.Errorf("project %s: %w", id, err))
		}
	}
	errs = append(errs, m.Store.ArchiveProjectsExcept(ids))
	return errors.Join(errs...)
}

// SyncProject upserts one project and its repos.
func (m *Manager) SyncProject(id string, p config.Project) error {
	facts := make([]repoFacts, len(p.Repo))
	for j, r := range p.Repo {
		facts[j] = readRepoFacts(r)
	}
	return m.syncProject(id, p, facts)
}

// syncProject writes one project's repos and its main workspace from the
// facts readRepoFacts read for them, in the repos' config order.
func (m *Manager) syncProject(id string, p config.Project, facts []repoFacts) error {
	var repos []store.Repo
	for j, r := range p.Repo {
		f := facts[j]
		if f.err != nil {
			return f.err
		}
		repos = append(repos, store.Repo{ID: id + "/" + r.Name, ProjectID: id, Name: r.Name, Path: f.path, IsGit: f.isGit, DefaultBranch: f.branch})
	}
	if err := m.Store.UpsertProject(store.Project{ID: id, Name: p.Name, Harness: p.Harness, Model: p.Model, Mode: p.Mode}, repos); err != nil {
		return err
	}
	_, err := m.EnsureMain(id)
	return err
}

// syncParallel bounds how many of SyncProjects' per-repo git reads run at
// once. Each read is a git process with its own GitTimeout; the reads are
// independent of one another, the store writes are not.
const syncParallel = 8

// repoFacts is what SyncProjects reads from one repo's folder before it
// writes the project: the repo's absolute path, whether it is a git repo
// (its top level is the folder itself), and its default branch.
type repoFacts struct {
	path   string
	isGit  bool
	branch string
	err    error
}

// readRepoFacts reads one repo's facts. Every call is read-only (stat,
// rev-parse, symbolic-ref), so the reads may run side by side.
func readRepoFacts(r config.Repo) repoFacts {
	path, err := filepath.Abs(r.Path)
	if err != nil {
		return repoFacts{err: err}
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return repoFacts{err: fmt.Errorf("repo %s: %s is not a directory", r.Name, path)}
	}
	isGit := gitTopLevel(path) == canonical(path)
	branch := r.DefaultBranch
	if isGit && branch == "" {
		branch = DefaultBranch(path)
	}
	return repoFacts{path: path, isGit: isGit, branch: branch}
}

// readRepoFactsAll reads every repo of every project, at most syncParallel
// git reads at a time, into one slice per project in the order of ids.
func readRepoFactsAll(cfg *config.Config, ids []string) [][]repoFacts {
	facts := make([][]repoFacts, len(ids))
	type job struct{ pi, ri int }
	var jobs []job
	for i, id := range ids {
		repos := cfg.Project[id].Repo
		facts[i] = make([]repoFacts, len(repos))
		for j := range repos {
			jobs = append(jobs, job{pi: i, ri: j})
		}
	}
	if len(jobs) == 0 {
		return facts
	}
	work := make(chan job)
	var wg sync.WaitGroup
	for range min(syncParallel, len(jobs)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for jb := range work {
				id := ids[jb.pi]
				facts[jb.pi][jb.ri] = readRepoFacts(cfg.Project[id].Repo[jb.ri])
			}
		}()
	}
	for _, jb := range jobs {
		work <- jb
	}
	close(work)
	wg.Wait()
	return facts
}

// EnsureMain creates the "main" workspace (main checkouts) if missing.
// With one repo its cwd is the repo itself; with several, a directory of
// symlinks under worktrees/<project>/main.
func (m *Manager) EnsureMain(projectID string) (store.Workspace, error) {
	repos, err := m.Store.Repos(projectID)
	if err != nil {
		return store.Workspace{}, err
	}
	// Your checkout is the base a worktree starts from: its repos name
	// that branch as Base, so clients can say "from main" (and "no git"
	// where there is none) without a git check.
	var wantRepos []store.WorkspaceRepo
	for _, r := range repos {
		wantRepos = append(wantRepos, store.WorkspaceRepo{RepoID: r.ID, Path: r.Path, Base: r.DefaultBranch})
	}
	wantPath := m.Layout.WorkspaceDir(projectID, MainName)
	if len(repos) == 1 {
		wantPath = repos[0].Path
	}
	if w, err := m.Store.WorkspaceByName(projectID, MainName); err == nil {
		if w.PortBase == 0 && m.Ports.Block > 0 {
			if port, err := m.AllocatePort(m.Ports); err == nil {
				w.PortBase = port
				_ = m.Store.SetWorkspacePort(w.ID, port)
			}
		}
		// Repos added to or removed from config.toml show up here.
		if w.Path != wantPath || !sameRepos(w.Repos, wantRepos) {
			w.Path, w.Repos = wantPath, wantRepos
			if err := m.Store.SetWorkspaceRepos(w); err != nil {
				return w, err
			}
		}
		return w, m.refreshMainLinks(projectID)
	} else if !errors.Is(err, store.ErrNotFound) {
		return w, err
	}
	w := store.Workspace{ID: ids.New(), ProjectID: projectID, Name: MainName, Kind: "main", Path: wantPath, Repos: wantRepos}
	if err := m.refreshMainLinks(projectID); err != nil {
		return w, err
	}
	if m.Ports.Block > 0 {
		if port, err := m.AllocatePort(m.Ports); err == nil {
			w.PortBase = port
		}
	}
	return w, m.Store.CreateWorkspace(w)
}

func (m *Manager) refreshMainLinks(projectID string) error {
	repos, err := m.Store.Repos(projectID)
	if err != nil || len(repos) < 2 {
		return err
	}
	dir := m.Layout.WorkspaceDir(projectID, MainName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, r := range repos {
		link := filepath.Join(dir, r.Name)
		if cur, err := os.Readlink(link); err == nil && cur == r.Path {
			continue
		}
		_ = os.Remove(link)
		if err := os.Symlink(r.Path, link); err != nil {
			return err
		}
	}
	// A repo removed from the project leaves its link: only links go, never
	// a file or folder someone put there.
	want := map[string]bool{}
	for _, r := range repos {
		want[r.Name] = true
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Type()&os.ModeSymlink != 0 && !want[e.Name()] {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// Places a new workspace can work in (workspace.create place).
const (
	// PlaceNew: a worktree per git repo on a new branch sulky/<name>.
	PlaceNew = "new"
	// PlaceBranch: a worktree per git repo on an existing branch.
	PlaceBranch = "branch"
	// PlaceDirect: the project folder itself, no worktree (kind direct).
	PlaceDirect = "direct"
)

// CreateOptions carries the project runtime settings for a new workspace
// and where it works.
type CreateOptions struct {
	CopyFiles []string // files/globs copied from each main checkout (§10.1)
	Setup     bool     // a setup script will run: state starts as setting_up
	Ports     PortRange
	// Place is PlaceNew (also ""), PlaceBranch or PlaceDirect. A project
	// without git repos always works directly.
	Place string
	// Branch is the existing branch of PlaceBranch, Base what PlaceNew
	// branches from ("": each repo's default branch).
	Branch string
	Base   string
	// SpawnedBy is the session whose agent starts the workspace
	// (store.Workspace.SpawnedBy).
	SpawnedBy string
	// Restore, per repo id, says how a restored workspace takes up a repo
	// of the archived one: on its old branch, or on a new sulky/<name>
	// from that repo's base once the branch is gone. Repos it does not
	// name follow Place. RestoredFrom, Title and TitleByPerson are stored
	// with the new workspace (store.Workspace).
	Restore map[string]RestoreRepo
	// RestoreBranch is the branch a restore was asked to work on instead
	// of the archived workspace's (or sulky/<name>), the same in every git
	// repo: a repo of the archived workspace continues it where it holds
	// that repo's archived work, else starts it new at the archived head
	// (ErrBranchHoldsOther when it exists with other work); a repo the
	// archived workspace did not have starts it new from its base (place
	// new) or takes it as it is (place branch).
	RestoreBranch string
	RestoredFrom  string
	Title         string
	TitleByPerson bool
	// BranchAuto: name is a word from Words because nothing was typed; a
	// workspace whose new branch sulky/<name> is made now records it
	// (store.Workspace.BranchAuto), so the first prompt can rename it.
	BranchAuto bool
}

// RestoreRepo is how workspace.restore takes up one repo: continue Branch
// if it still exists (locally or on exactly one remote) and holds the
// archived work, else a new sulky/<name> from Base ("": the repo's default
// branch). Head is the commit the archived worktree had ("": unknown, the
// branch counts as holding the work); otherWork says when it does not.
type RestoreRepo struct {
	Branch string
	Base   string
	Head   string
}

// How a restore took up a repo (store.WorkspaceRepo.Restored).
const (
	RestoredContinued  = "continued"
	RestoredFromRemote = "from_remote"
	RestoredNew        = "new"
	// RestoredBranched: a new branch the person chose, made now at the
	// commit the archived worktree had, so the work goes on there.
	RestoredBranched = "branched"
)

// Why a restore started a new branch though the old one still exists
// (store.WorkspaceRepo.RestoredWhy).
const (
	RestoredRecreated = "recreated" // the branch no longer has the archived head
	RestoredLanded    = "landed"    // the archived head is in the base already
)

// ErrNameTaken: an active workspace of the project, a folder on disk or a
// concurrent create has the name already.
var ErrNameTaken = errors.New("name taken")

// checkNew refuses a name a new workspace cannot have and returns the
// project's repos.
func (m *Manager) checkNew(projectID, name string) ([]store.Repo, error) {
	if !ids.ValidSlug(name) || name == MainName {
		return nil, fmt.Errorf("invalid workspace name %q", name)
	}
	if _, err := m.Store.Project(projectID); err != nil {
		return nil, err
	}
	if _, err := m.Store.WorkspaceByName(projectID, name); err == nil {
		return nil, fmt.Errorf("workspace %s/%s already exists: %w", projectID, name, ErrNameTaken)
	}
	return m.Store.Repos(projectID)
}

// anyGit reports whether one of repos is a git repo.
func anyGit(repos []store.Repo) bool {
	return slices.ContainsFunc(repos, func(r store.Repo) bool { return r.IsGit })
}

// place resolves where a new workspace works: a project without git repos
// always directly, and an existing branch needs its name.
func place(repos []store.Repo, opt CreateOptions) (string, error) {
	p := cmp.Or(opt.Place, PlaceNew)
	switch p {
	case PlaceNew, PlaceDirect, PlaceBranch:
	default:
		return "", fmt.Errorf("place %q: new, branch or direct", opt.Place)
	}
	// Without git every workspace works in the folder, whatever the
	// project's branching says (pick included); only a branch named
	// outright cannot be had.
	if !anyGit(repos) {
		if opt.Branch != "" {
			return "", errors.New("the project has no git repo, so no branch " + opt.Branch + ": a workspace works in its folder directly (place direct)")
		}
		return PlaceDirect, nil
	}
	if p == PlaceBranch {
		if err := checkBranchName(opt.Branch); err != nil {
			return "", err
		}
	}
	if opt.Base != "" && p == PlaceNew {
		if err := checkBranchName(opt.Base); err != nil {
			return "", fmt.Errorf("base: %w", err)
		}
	}
	if opt.RestoreBranch != "" {
		if p == PlaceDirect {
			return "", errors.New("a direct workspace works on what the project folder has checked out: it takes no branch (choose place new or branch)")
		}
		if err := checkBranchName(opt.RestoreBranch); err != nil {
			return "", err
		}
	}
	return p, nil
}

// checkBranchName refuses what git would not take as a branch (git
// check-ref-format --branch: refs/heads/<b> is a valid ref, <b> is not
// "HEAD" and starts with no "-"), "@" (HEAD as a revision), and a name
// that starts with "+": git takes it, but as a push refspec it means a
// forced update of the branch without the "+" (the default branch, for
// "+main").
func checkBranchName(b string) error {
	if b == "" {
		return errors.New("an existing branch needs its name (branch)")
	}
	invalid := fmt.Errorf("%q is not a valid branch name", b)
	if strings.HasPrefix(b, "-") || strings.HasPrefix(b, "+") || b == "HEAD" || b == "@" || strings.ContainsRune(b, 0) {
		return invalid
	}
	// Without --branch check-ref-format looks at no repository (so no
	// repo config applies), and the argument starts with "refs/", never
	// an option.
	if _, _, err := gitExec(string(filepath.Separator), "", nil, "check-ref-format", "refs/heads/"+b); err != nil {
		return invalid
	}
	return nil
}

// branchPlan is what a new worktree of r starts from: the base (base, or
// the default branch, or the commit of a detached main checkout) and
// whether sulky/<name> exists already (from an archived workspace of that
// name), so the work continues where it was.
func branchPlan(r store.Repo, branch, base string) (string, bool, error) {
	if base == "" {
		base = r.DefaultBranch
	}
	if base == "" { // detached main checkout: pin the commit
		out, err := gitOut(r.Path, "rev-parse", "HEAD")
		if err != nil {
			if !HasCommits(r.Path) {
				return "", false, &NoCommitsError{Repo: r.ID, Name: r.Name}
			}
			return "", false, fmt.Errorf("%s: no commit to branch from", r.Path)
		}
		base = strings.TrimSpace(out)
	} else if git(r.Path, "rev-parse", "--verify", "--quiet", base+"^{commit}") != nil {
		if !HasCommits(r.Path) {
			return "", false, &NoCommitsError{Repo: r.ID, Name: r.Name}
		}
		return "", false, fmt.Errorf("%s: no branch or commit %q to branch from", r.Name, base)
	}
	reuse := git(r.Path, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch) == nil
	return base, reuse, nil
}

// existingBranch checks that branch can be checked out in a worktree of r:
// a local branch (local true), or exactly one remote's branch of that name
// (git then creates the local branch tracking it). Refs are matched
// exactly, refs/heads/<branch> and refs/remotes/<remote>/<branch>: a
// pattern would let "x" find origin/feature/x.
func existingBranch(r store.Repo, branch string) (local bool, err error) {
	_, local, err = branchRef(r, branch)
	return local, err
}

// branchRef is existingBranch with the ref it found: refs/heads/<branch>,
// or the one remote's refs/remotes/<remote>/<branch>.
func branchRef(r store.Repo, branch string) (ref string, local bool, err error) {
	if git(r.Path, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch) == nil {
		return "refs/heads/" + branch, true, nil
	}
	out, _ := gitOut(r.Path, "remote")
	var on []string
	for _, remote := range lines(out) {
		if git(r.Path, "rev-parse", "--verify", "--quiet", "refs/remotes/"+remote+"/"+branch) == nil {
			on = append(on, remote)
		}
	}
	switch len(on) {
	case 1:
		return "refs/remotes/" + on[0] + "/" + branch, false, nil
	case 0:
		return "", false, fmt.Errorf("%s has no branch %q", r.Name, branch)
	}
	return "", false, fmt.Errorf("%s: several remotes have a branch %q (%s): check out the one you mean in the project folder first", r.Name, branch, strings.Join(on, ", "))
}

// Holder says where path, a worktree of a repo of the project, belongs:
// the workspace working there (a worktree one before main and direct
// ones, which share the project folder), or just the path.
func (m *Manager) Holder(projectID, path string) *store.BranchHolder {
	h := &store.BranchHolder{Path: path}
	wss, err := m.Store.Workspaces(projectID)
	if err != nil {
		return h
	}
	want := canonical(path)
	for _, w := range wss {
		for _, r := range w.Repos {
			if canonical(r.Path) != want || (w.Kind == store.KindWorktree && !r.IsWorktree) {
				continue
			}
			if h.WorkspaceID != "" && w.Kind != store.KindMain {
				continue // the project folder: main speaks for it
			}
			h.WorkspaceID, h.Workspace, h.Title, h.Main = w.ID, w.Ref(), w.Title, w.Kind != store.KindWorktree
			if w.Kind == store.KindWorktree {
				return h
			}
		}
	}
	return h
}

// holderOf is where branch is checked out among the worktrees of repo r,
// nil if nowhere.
func (m *Manager) holderOf(r store.Repo, branch string) *store.BranchHolder {
	if path, ok := CheckedOut(r.Path)[branch]; ok {
		return m.Holder(r.ProjectID, path)
	}
	return nil
}

// Preview is what Create would make, without making it: repos with branch,
// base and whether the branch is reused (with place branch: where it is
// checked out already), the port block it would get (the next free one
// now; a create may find it taken meanwhile), and the state it would start
// in.
func (m *Manager) Preview(projectID, name string, opt CreateOptions) (store.Workspace, error) {
	repos, err := m.checkNew(projectID, name)
	if err != nil {
		return store.Workspace{}, err
	}
	where, err := place(repos, opt)
	if err != nil {
		return store.Workspace{}, err
	}
	if where == PlaceDirect {
		w, err := m.directWorkspace(projectID, name, repos, false)
		if err != nil {
			return w, err
		}
		w.PortBase, err = m.AllocatePort(opt.Ports)
		return w, err
	}
	root := m.Layout.WorkspaceDir(projectID, name)
	if _, err := os.Stat(root); err == nil {
		return store.Workspace{}, fmt.Errorf("%s already exists on disk: %w", root, ErrNameTaken)
	}
	w := store.Workspace{ProjectID: projectID, Name: name, Kind: store.KindWorktree, Path: root, State: store.WSReady}
	for _, r := range repos {
		if !r.IsGit {
			w.Repos = append(w.Repos, store.WorkspaceRepo{RepoID: r.ID, Path: r.Path})
			continue
		}
		wr, _, err := m.planRepo(r, name, where, opt)
		if err != nil {
			return w, err
		}
		if where == PlaceBranch {
			wr.CheckedOut = m.holderOf(r, opt.Branch)
		}
		if _, ok := opt.Restore[r.ID]; ok || opt.RestoreBranch != "" {
			if h := m.holderOf(r, wr.Branch); h != nil { // Create refuses it too
				return w, checkedOutError(wr.Branch, h)
			}
		}
		w.Repos = append(w.Repos, wr)
	}
	if len(repos) == 1 && repos[0].IsGit {
		w.Path = filepath.Join(root, repos[0].Name)
	}
	if opt.Setup {
		w.State = store.WSSettingUp
	}
	w.PortBase, err = m.AllocatePort(opt.Ports)
	return w, err
}

// planRepo is the worktree of git repo r in a new workspace name, before
// it exists: its path, branch, base and whose branch it is; start, when
// not "", says the branch is made now, at that commit or branch.
func (m *Manager) planRepo(r store.Repo, name, where string, opt CreateOptions) (store.WorkspaceRepo, string, error) {
	dst := filepath.Join(m.Layout.WorkspaceDir(r.ProjectID, name), r.Name)
	restored := "" // how a restore takes the repo up, when it does
	why := ""      // why a restore starts a new branch though the old one exists
	rr, ok := opt.Restore[r.ID]
	if opt.RestoreBranch != "" && (ok || where == PlaceNew) {
		return m.planChosen(r, dst, where, rr, ok, opt.RestoreBranch)
	}
	if ok {
		if rr.Branch != "" {
			if ref, local, err := branchRef(r, rr.Branch); err == nil {
				why = otherWork(r, rr, ref)
				if why != "" && rr.Branch == "sulky/"+name {
					// The new branch would be the old one again. Only one
					// still exactly where the workspace left it continues;
					// one that moved on holds another's work.
					if tip, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil || strings.TrimSpace(tip) != rr.Head {
						return store.WorkspaceRepo{}, "", branchHoldsOther(rr.Branch, why, name)
					}
					why = ""
				}
				if why == "" {
					// The archived workspace's branch again: sulky's own when
					// sulky made it for that workspace (or an earlier one),
					// as with a reused sulky/<name>; a branch only a remote
					// still has gets its local branch now, which is sulky's.
					created := !local
					if local {
						created, _ = m.Store.BranchCreatedBefore(r.ID, rr.Branch)
					}
					how := RestoredContinued
					if !local {
						how = RestoredFromRemote
					}
					return store.WorkspaceRepo{RepoID: r.ID, Path: dst, Branch: rr.Branch, Base: cmp.Or(rr.Base, r.DefaultBranch), IsWorktree: true, IsGit: true,
						Reused: local, CreatedBranch: created, Restored: how}, "", nil
				}
			}
		}
		// The branch is gone, or no longer the archived work: a new one
		// from the old base, if that is still there, else from the repo's
		// default branch.
		base := rr.Base
		if base != "" && git(r.Path, "rev-parse", "--verify", "--quiet", base+"^{commit}") != nil {
			base = ""
		}
		opt.Base, where, restored = base, PlaceNew, RestoredNew
	}
	if where == PlaceBranch {
		local, err := existingBranch(r, opt.Branch)
		if err != nil {
			return store.WorkspaceRepo{}, "", err
		}
		// Its base is what it lands in: the repo's default branch. A branch
		// only a remote has gets its local branch from git now: that local
		// ref is sulky's (a rollback removes it, archive only once landed);
		// the remote's branch is never touched.
		return store.WorkspaceRepo{RepoID: r.ID, Path: dst, Branch: opt.Branch, Base: r.DefaultBranch, IsWorktree: true, IsGit: true, Reused: local, CreatedBranch: !local}, "", nil
	}
	branch := "sulky/" + name
	base, reuse, err := branchPlan(r, branch, opt.Base)
	if err != nil {
		return store.WorkspaceRepo{}, "", err
	}
	created := !reuse
	if reuse { // sulky's own when an earlier workspace of that name made it
		created, _ = m.Store.BranchCreatedBefore(r.ID, branch)
	}
	start := base
	if reuse {
		start = ""
	}
	return store.WorkspaceRepo{RepoID: r.ID, Path: dst, Branch: branch, Base: base, IsWorktree: true, IsGit: true, Reused: reuse, CreatedBranch: created,
		Restored: restored, RestoredWhy: why}, start, nil
}

// planChosen is planRepo for a restore onto the branch b the person chose.
// For a repo of the archived workspace (known, rr): b continues where it
// exists and holds the repo's archived work (the commit its worktree had,
// or for workspaces archived before that was recorded, its old branch's
// tip), and is made new at that commit where it does not exist, so the
// work goes on from where it was; a b with other work is refused
// (ErrBranchHoldsOther), never moved. A repo the archived workspace did
// not have starts b new from its default branch, and refuses one that
// exists (place branch takes it as it is). Place branch needs b to exist.
func (m *Manager) planChosen(r store.Repo, dst, where string, rr RestoreRepo, known bool, b string) (store.WorkspaceRepo, string, error) {
	base := rr.Base
	if base != "" && !hasCommit(r.Path, base) {
		base = ""
	}
	head := rr.Head
	if head == "" && rr.Branch != "" {
		if ref, _, err := branchRef(r, rr.Branch); err == nil {
			head = tipOf(r.Path, ref)
		}
	}
	if head != "" && !hasCommit(r.Path, head) {
		head = "" // gone from the object store: only the base is left
	}
	if ref, local, err := branchRef(r, b); err == nil {
		why := "exists" // nothing known of the archived work: another's
		switch {
		case head != "":
			why = otherWork(r, RestoreRepo{Base: base, Head: head}, ref)
			if why != "" && tipOf(r.Path, ref) == head {
				why = "" // exactly where the workspace left it
			}
		case known && b == rr.Branch:
			why = "" // the old branch, as an unchosen restore takes it
		}
		if why != "" {
			return store.WorkspaceRepo{}, "", holdsOtherError{branch: b, why: why, repo: r.Name}
		}
		created := !local
		if local {
			created, _ = m.Store.BranchCreatedBefore(r.ID, b)
		}
		how := RestoredContinued
		if !local {
			how = RestoredFromRemote
		}
		if !known {
			how = ""
		}
		return store.WorkspaceRepo{RepoID: r.ID, Path: dst, Branch: b, Base: cmp.Or(base, r.DefaultBranch), IsWorktree: true, IsGit: true,
			Reused: local, CreatedBranch: created, Restored: how}, "", nil
	}
	if where == PlaceBranch {
		_, err := existingBranch(r, b)
		return store.WorkspaceRepo{}, "", err
	}
	landing, _, err := branchPlan(r, b, base)
	if err != nil {
		return store.WorkspaceRepo{}, "", err
	}
	start, how := head, RestoredBranched
	if start == "" {
		start, how = landing, RestoredNew
	}
	if !known {
		how = ""
	}
	return store.WorkspaceRepo{RepoID: r.ID, Path: dst, Branch: b, Base: landing, IsWorktree: true, IsGit: true, CreatedBranch: true, Restored: how}, start, nil
}

// NoCommitsError is a new worktree refused because its repo has no commit
// yet (git init, nothing committed: HEAD names an unborn branch). Such a
// repo has nothing a branch could start from; only a direct workspace,
// which works in the folder itself, can run there until the first commit.
type NoCommitsError struct {
	Repo string // the repo's id, project/name
	Name string // the repo's name
}

func (e *NoCommitsError) Error() string {
	return e.Name + " has no commits yet – make a first commit, or start a direct workspace"
}

// Message is the error as a text clients say in their own language.
func (e *NoCommitsError) Message() *msg.Message {
	return msg.New(msg.RepoNoCommits, "repo", e.Repo)
}

// HasCommits reports whether the repo at dir has any commit: HEAD resolves,
// or some local or remote-tracking branch exists (an orphan branch checked
// out in a repo with history still counts). A read that fails says true:
// only a repo known to be empty is refused for it.
func HasCommits(dir string) bool {
	if hasCommit(dir, "HEAD") {
		return true
	}
	out, err := gitOut(dir, "for-each-ref", "--count=1", "--format=%(objectname)", "refs/heads", "refs/remotes")
	return err != nil || strings.TrimSpace(out) != ""
}

// hasCommit reports whether rev names a commit r has.
func hasCommit(dir, rev string) bool {
	return git(dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}") == nil
}

// tipOf is the commit ref points at, "" when it cannot be read.
func tipOf(dir, ref string) string {
	out, err := gitOut(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// FreeBranch is a branch name like b that no git repo of the project has,
// locally or on a remote: b itself, else b-2, b-3, … (a restore's
// suggestion when b holds other work).
func (m *Manager) FreeBranch(projectID, b string) (string, error) {
	repos, err := m.Store.Repos(projectID)
	if err != nil {
		return "", err
	}
	taken := func(c string) bool {
		for _, r := range repos {
			if !r.IsGit {
				continue
			}
			if _, _, err := branchRef(r, c); err == nil {
				return true
			}
		}
		return false
	}
	for i := 1; i < 1000; i++ {
		c := b
		if i > 1 {
			c = fmt.Sprintf("%s-%d", b, i)
		}
		if !taken(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("no free branch like %s", b)
}

// otherWork says whether the archived workspace's branch (ref, in r) no
// longer holds its work, and why: RestoredRecreated when the commit its
// worktree had when archived (rr.Head) is not in the branch's history (the
// branch was deleted and made again since, or reset), RestoredLanded when
// that commit is in the base already, so the branch has nothing of the
// workspace's own (a branch made again from the base after the work
// landed cannot be told apart from the old one by its history). "" when
// the branch holds the work, or nothing is known (no recorded head).
func otherWork(r store.Repo, rr RestoreRepo, ref string) string {
	if rr.Head == "" {
		return ""
	}
	if !isAncestor(r.Path, rr.Head, ref) {
		return RestoredRecreated
	}
	if base := cmp.Or(rr.Base, r.DefaultBranch); base != "" && isAncestor(r.Path, rr.Head, base) {
		return RestoredLanded
	}
	return ""
}

// isAncestor reports whether commit a is in the history of b; a commit git
// no longer has is in none.
func isAncestor(dir, a, b string) bool {
	return git(dir, "merge-base", "--is-ancestor", a, b) == nil
}

// ErrBranchHoldsOther: a restore under the archived workspace's name would
// continue its branch, which holds other work since (errors.Is matches
// what branchHoldsOther returns).
var ErrBranchHoldsOther = errors.New("branch holds other work")

// holdsOtherError: name is the workspace name that would continue the
// old branch; a branch the person chose (name "") names its repo instead.
type holdsOtherError struct{ branch, why, name, repo string }

// ChosenBranch says the refusal is of a branch the person chose (rather
// than of the archived workspace's own under its old name).
func (e holdsOtherError) ChosenBranch() bool { return e.name == "" }

func (e holdsOtherError) Error() string {
	if e.name == "" {
		switch e.why {
		case RestoredLanded:
			return fmt.Sprintf("%s: branch %s moved on from the archived work, which is in its base already: continuing it would continue another's work – choose another branch (branch)", e.repo, e.branch)
		case RestoredRecreated:
			return fmt.Sprintf("%s: branch %s exists and holds other work than the archived workspace's – choose another branch (branch)", e.repo, e.branch)
		}
		return fmt.Sprintf("%s: branch %s exists and sulky cannot tell it holds the archived work – choose another branch (branch)", e.repo, e.branch)
	}
	if e.why == RestoredLanded {
		return fmt.Sprintf("the work of %s is in its base already and the branch moved on since: restoring as %s would continue another's work – restore under another name (name)", e.branch, e.name)
	}
	return fmt.Sprintf("branch %s was re-created since and holds other work: restoring as %s would continue it – restore under another name (name)", e.branch, e.name)
}

func (e holdsOtherError) Unwrap() error { return ErrBranchHoldsOther }

func branchHoldsOther(branch, why, name string) error {
	return holdsOtherError{branch: branch, why: why, name: name}
}

// directWorkspace is a new direct workspace on the project folder: the
// repos' own paths, its cwd the one repo or, with several, the folder of
// links the main workspace has, brought up to date only when write (a
// dry run writes nothing).
func (m *Manager) directWorkspace(projectID, name string, repos []store.Repo, write bool) (store.Workspace, error) {
	w := store.Workspace{ProjectID: projectID, Name: name, Kind: store.KindDirect, State: store.WSReady}
	for _, r := range repos {
		w.Repos = append(w.Repos, store.WorkspaceRepo{RepoID: r.ID, Path: r.Path, Base: r.DefaultBranch, IsGit: r.IsGit})
	}
	switch len(repos) {
	case 0:
		return w, fmt.Errorf("project %s has no repo", projectID)
	case 1:
		w.Path = repos[0].Path
	default:
		w.Path = m.Layout.WorkspaceDir(projectID, MainName)
		if write {
			if err := m.refreshMainLinks(projectID); err != nil {
				return w, err
			}
		}
	}
	return w, nil
}

// Create makes a new workspace. In a worktree workspace (place new or
// branch) each git repo gets a worktree, on branch sulky/<name> or the
// existing branch, and plain folders a symlink; on failure everything
// created so far is removed again. A direct workspace only gets its row
// and port block: it works in the project folder, without setup and
// copy_files.
func (m *Manager) Create(projectID, name string, opt CreateOptions) (store.Workspace, error) {
	repos, err := m.checkNew(projectID, name)
	if err != nil {
		return store.Workspace{}, err
	}
	where, err := place(repos, opt)
	if err != nil {
		return store.Workspace{}, err
	}
	if where == PlaceDirect {
		w, err := m.directWorkspace(projectID, name, repos, true)
		if err != nil {
			return w, err
		}
		w.ID, w.SpawnedBy, w.RestoredFrom, w.Title, w.TitleByPerson = ids.New(), opt.SpawnedBy, opt.RestoredFrom, opt.Title, opt.TitleByPerson
		return w, m.insert(&w, opt.Ports, func() {})
	}
	for _, r := range repos {
		if !r.IsGit {
			continue
		}
		branch := ""
		if _, ok := opt.Restore[r.ID]; ok || opt.RestoreBranch != "" {
			// The branch the restore takes: the old one while it holds
			// the archived work, else a new one; a chosen one is refused
			// here, before anything is made, when it holds other work.
			wr, _, err := m.planRepo(r, name, where, opt)
			if err != nil {
				return store.Workspace{}, err
			}
			branch = wr.Branch
		} else if where == PlaceBranch {
			branch = opt.Branch
		}
		if branch == "" {
			continue
		}
		if h := m.holderOf(r, branch); h != nil {
			return store.Workspace{}, checkedOutError(branch, h)
		}
	}
	root := m.Layout.WorkspaceDir(projectID, name)
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		return store.Workspace{}, err
	}
	// Creating the directory is the claim on the name: exactly one of
	// several concurrent creates gets it, and only that one may roll back.
	if err := os.Mkdir(root, 0o755); err != nil {
		if os.IsExist(err) {
			return store.Workspace{}, fmt.Errorf("%s already exists on disk: %w", root, ErrNameTaken)
		}
		return store.Workspace{}, err
	}
	w := store.Workspace{ID: ids.New(), ProjectID: projectID, Name: name, Kind: store.KindWorktree, Path: root, SpawnedBy: opt.SpawnedBy,
		RestoredFrom: opt.RestoredFrom, Title: opt.Title, TitleByPerson: opt.TitleByPerson}
	var created []store.WorkspaceRepo
	rollback := func() {
		for _, r := range created {
			main := mainPathOf(repos, r.RepoID)
			_ = git(main, "worktree", "remove", "--force", r.Path)
			// Only a branch made just now goes; one continued from an
			// archived workspace, or the person's own, stays.
			if r.CreatedBranch && !r.Reused {
				_ = git(main, "branch", "-D", "--end-of-options", r.Branch)
			}
		}
		_ = os.RemoveAll(root)
	}
	for _, r := range repos {
		if !r.IsGit {
			if err := os.Symlink(r.Path, filepath.Join(root, r.Name)); err != nil {
				rollback()
				return w, err
			}
			w.Repos = append(w.Repos, store.WorkspaceRepo{RepoID: r.ID, Path: r.Path})
			continue
		}
		wr, start, err := m.planRepo(r, name, where, opt)
		if err != nil {
			rollback()
			return w, err
		}
		// --end-of-options: a branch or start point from a record or the
		// live checkout is never read as an option.
		args := []string{"worktree", "add", "--end-of-options", wr.Path, wr.Branch}
		if start != "" {
			args = []string{"worktree", "add", "-b", wr.Branch, "--end-of-options", wr.Path, start}
		}
		// git makes the branch and the worktree first and reports a failing
		// post-checkout hook, or a checkout that breaks, with a non-zero
		// exit while both stay. So the repo counts as created before the
		// call: rollback removes a worktree that is not there or not
		// registered without harm, and deletes a branch only when this
		// call was to make it (`-b` refuses one that exists).
		created = append(created, wr)
		if out, err := gitOut(r.Path, args...); err != nil {
			rollback()
			return w, fmt.Errorf("git worktree add in %s: %v: %s", r.Path, err, strings.TrimSpace(out))
		}
		if err := copyFiles(r.Path, wr.Path, opt.CopyFiles); err != nil {
			rollback()
			return w, fmt.Errorf("copy_files for %s: %w", r.Name, err)
		}
		w.Repos = append(w.Repos, wr)
	}
	if len(repos) == 1 && repos[0].IsGit {
		w.Path = filepath.Join(root, repos[0].Name)
	}
	if opt.Setup {
		w.State = store.WSSettingUp
	}
	if opt.BranchAuto {
		w.BranchAuto = slices.ContainsFunc(w.Repos, func(r store.WorkspaceRepo) bool {
			return r.IsWorktree && r.CreatedBranch && !r.Reused && r.Branch == "sulky/"+name
		})
	}
	return w, m.insert(&w, opt.Ports, rollback)
}

// insert stores a new workspace with the next free port block, trying
// again when a concurrent create took that block; rollback undoes what
// was made on disk when it fails.
func (m *Manager) insert(w *store.Workspace, ports PortRange, rollback func()) error {
	for attempt := 0; ; attempt++ {
		port, err := m.AllocatePort(ports)
		if err != nil {
			rollback()
			return err
		}
		w.PortBase = port
		err = m.Store.CreateWorkspace(*w)
		if err == nil {
			return nil
		}
		if strings.Contains(err.Error(), "workspace.name") { // a concurrent create of the name won
			rollback()
			return fmt.Errorf("workspace %s/%s already exists: %w", w.ProjectID, w.Name, ErrNameTaken)
		}
		if attempt > 3 || !strings.Contains(err.Error(), "UNIQUE") { // port race with a concurrent create
			rollback()
			return err
		}
	}
}

func mainPathOf(repos []store.Repo, id string) string {
	for _, r := range repos {
		if r.ID == id {
			return r.Path
		}
	}
	return ""
}

// checkedOutError says where a branch is checked out already.
func checkedOutError(branch string, h *store.BranchHolder) error {
	switch {
	case h.Main:
		return fmt.Errorf("branch %s is checked out in the project folder: work there directly (place direct) or check out another branch there", branch)
	case h.Workspace != "":
		return fmt.Errorf("branch %s is checked out in workspace %s already: continue there", branch, h.Workspace)
	}
	return fmt.Errorf("branch %s is checked out in %s already", branch, h.Path)
}

// ResolveAny finds a workspace for reading its history, archived ones
// included: by its id, then by ref as Resolve does (active), then the
// newest archived workspace of that ref. Only reads may use it; whatever
// changes a workspace resolves with Resolve, which finds active ones only.
func (m *Manager) ResolveAny(ref string) (store.Workspace, error) {
	if ref != "" && !strings.Contains(ref, "/") {
		if w, err := m.Store.Workspace(ref); err == nil {
			return w, nil
		}
	}
	w, err := m.Resolve(ref)
	if !errors.Is(err, store.ErrNotFound) {
		return w, err
	}
	if p, n, ok := strings.Cut(ref, "/"); ok {
		if a, aerr := m.Store.ArchivedByName(p, n); aerr == nil {
			return a, nil
		}
	}
	return w, err
}

// Resolve finds a workspace by "project/name" or by "project" (main).
func (m *Manager) Resolve(ref string) (store.Workspace, error) {
	p, n, ok := strings.Cut(ref, "/")
	if !ok {
		n = MainName
	}
	return m.Store.WorkspaceByName(p, n)
}

// DefaultBranch guesses the base branch of a git repo: origin/HEAD's branch
// if it exists locally, else the current branch, else HEAD.
func DefaultBranch(path string) string {
	if out, err := gitOut(path, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		b := strings.TrimPrefix(strings.TrimSpace(out), "origin/")
		if git(path, "rev-parse", "--verify", "--quiet", "refs/heads/"+b) == nil {
			return b
		}
	}
	if out, err := gitOut(path, "symbolic-ref", "--short", "HEAD"); err == nil {
		return strings.TrimSpace(out)
	}
	return ""
}

func gitTopLevel(path string) string {
	out, err := gitOut(path, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return canonical(strings.TrimSpace(out))
}

func canonical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func git(dir string, args ...string) error {
	_, err := gitOut(dir, args...)
	return err
}

// safeConfig keeps sulky's own git calls, which also run unattended in
// the background (status, diff, conflict check), from running code that an
// agent could configure in a repo: no fsmonitor hook, no signature check
// through gpg.program in log and reflog, no credential prompt. External
// diff drivers and textconv are switched off per diff call, clean, smudge
// and process filters per read (gitRead).
var safeConfig = []string{"-c", "core.fsmonitor=false", "-c", "log.showSignature=false"}

// hooksOff goes before the subcommand of the git calls that write refs or
// an index on sulky's own account (turn snapshots, the fetch, the rename
// of an automatic branch): the repo's hooks, which an agent can write,
// must not run in the daemon, outside the agent's process and sandbox.
var hooksOff = []string{"-c", "core.hooksPath=" + os.DevNull}

// GitTimeout bounds git calls on the local repository, RemoteTimeout
// those that talk to a remote (push, fetch): a hook, a credential helper or
// a remote that hangs must not hang the daemon.
var (
	GitTimeout    = time.Minute
	RemoteTimeout = 2 * time.Minute
)

// repoLocks serialises the commands that change a repository's worktrees
// and refs: worktree add, remove and prune, branch, sulky's fetches and
// the removal of a snapshot ref. git's bookkeeping under .git/worktrees is
// not safe for concurrent `worktree add` (two can pick the same internal
// name and one fails), and branch and fetch write the same packed-refs.
// The lock is keyed by the repository's common git directory (repoKey), so
// a call from the main checkout and one from a linked worktree of the same
// repository take the same lock ("one at a time per repository").
var repoLocks sync.Map

// checkoutLocks serialises a sequence of commands in one checkout that
// must not interleave with another's there: a commit's add, reset and
// commit (main and direct workspaces share a project folder; the index
// and index.lock belong to the checkout, not the repository). A commit
// does not take its repository's lock, so a slow pre-commit hook does not
// hold up worktree changes elsewhere in the repository.
var checkoutLocks sync.Map

// repoKeys caches each folder's repoKey: the common git directory does not
// change while the checkout exists.
var repoKeys sync.Map

// repoKey is the key of dir's repository in repoLocks: its common git
// directory with symlinks resolved (a linked worktree's .git file names
// the real path, the main checkout may be reached through a symlink). A
// folder that is not a checkout keys by itself and is not cached.
func repoKey(dir string) string {
	dir = filepath.Clean(dir)
	if k, ok := repoKeys.Load(dir); ok {
		return k.(string)
	}
	_, common, ok := gitDirs(dir)
	if !ok {
		return dir
	}
	if real, err := filepath.EvalSymlinks(common); err == nil {
		common = real
	}
	repoKeys.Store(dir, common)
	return common
}

// lockRepo takes the lock of dir's repository (repoLocks) until the
// returned function is called. gitExec takes it itself for worktree
// (except list) and branch, so the commands inside must not be those.
func lockRepo(dir string) func() {
	return lockIn(&repoLocks, repoKey(dir))
}

// lockCheckout takes the lock of the checkout at dir (checkoutLocks).
func lockCheckout(dir string) func() {
	return lockIn(&checkoutLocks, filepath.Clean(dir))
}

func lockIn(locks *sync.Map, key string) func() {
	m, _ := locks.LoadOrStore(key, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// changesRepo reports whether a git call changes the repository's
// worktrees or branches (and so takes lockRepo in gitExec): worktree and
// branch, but not `worktree list`, a read.
func changesRepo(args []string) bool {
	for len(args) >= 2 && args[0] == "-c" {
		args = args[2:]
	}
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "branch":
		return true
	case "worktree":
		return len(args) < 2 || args[1] != "list"
	}
	return false
}

// gitRun runs git in dir with stdin and returns standard output and error
// separately.
func gitRun(dir, stdin string, args ...string) (stdout, stderr string, err error) {
	return gitExec(dir, stdin, nil, args...)
}

// gitRead runs one of the daemon's own reads of a worktree (status, diff)
// with every filter driver configured for the repo switched off. git has no
// switch for all filters, and an agent may name its own, so the drivers are
// listed first and each is overridden; a driver added between the two calls
// is not caught. Files that need a filter to compare (Git LFS) may then
// show up as changed, which errs on the safe side.
func gitRead(dir string, args ...string) (stdout, stderr string, err error) {
	env, err := filtersOff(dir)
	if err != nil {
		return "", "", err
	}
	return gitExec(dir, "", env, args...)
}

// filtersOff returns the environment for a background read of dir: git
// config that disables the clean, smudge and process commands of every
// filter driver configured there (all scopes, worktree config included;
// the environment, unlike -c, takes any driver name, and child gits
// inherit it), and GIT_OPTIONAL_LOCKS=0, so a status does not refresh the
// index and take index.lock while an agent runs git add or commit. The
// listing is kept for a few seconds while the config files stay as they
// were (filterCache).
func filtersOff(dir string) ([]string, error) {
	return filters.get(dir, listFiltersOff)
}

// listFiltersOff is filtersOff without the cache: one git config call.
func listFiltersOff(dir string) ([]string, error) {
	const noLocks = "GIT_OPTIONAL_LOCKS=0"
	out, errOut, err := gitExec(dir, "", nil, "config", "-z", "--name-only", "--get-regexp", `^filter\.`)
	if err != nil {
		if exitCode(err) == 1 && strings.TrimSpace(errOut) == "" {
			return []string{noLocks}, nil // no filter configured
		}
		return nil, fmt.Errorf("git config: %v: %s", err, strings.TrimSpace(errOut))
	}
	env := []string{noLocks}
	n := 0
	set := func(key, value string) {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n, key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, value))
		n++
	}
	seen := map[string]bool{}
	for _, key := range strings.Split(out, "\x00") {
		// filter.<driver>.<variable>; the driver name may contain dots.
		i, j := strings.Index(key, "."), strings.LastIndex(key, ".")
		if i < 0 || j <= i || seen[key[i+1:j]] {
			continue
		}
		drv := key[i+1 : j]
		seen[drv] = true
		for _, v := range []string{"clean", "smudge", "process"} {
			set("filter."+drv+"."+v, "")
		}
		set("filter."+drv+".required", "false")
	}
	if n == 0 {
		return env, nil
	}
	return append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n)), nil
}

func gitExec(dir, stdin string, env []string, args ...string) (stdout, stderr string, err error) {
	return gitExecCtx(context.Background(), dir, stdin, env, args...)
}

// gitExecCtx is gitExec for a caller that can be cancelled (an API
// handler whose client went away): cancelling ctx kills git's process
// group the way the timeout does. GitTimeout stays the upper bound.
func gitExecCtx(ctx context.Context, dir, stdin string, env []string, args ...string) (stdout, stderr string, err error) {
	var out bytes.Buffer
	stderr, err = gitExecTo(ctx, &out, dir, stdin, env, args...)
	return out.String(), stderr, err
}

// gitVerb is the subcommand of args, after any leading "-c key=value"
// pairs.
func gitVerb(args []string) string {
	for len(args) >= 2 && args[0] == "-c" {
		args = args[2:]
	}
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func gitExecTo(ctx context.Context, out io.Writer, dir, stdin string, env []string, args ...string) (stderr string, err error) {
	verb := gitVerb(args)
	if changesRepo(args) {
		defer lockRepo(dir)()
	}
	timeout := GitTimeout
	if verb == "push" || verb == "fetch" {
		timeout = RemoteTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(append([]string{"-C", dir}, safeConfig...), args...)...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	// On timeout the whole process group goes, hooks and ssh included.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = out, &errb
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("git %s gave no answer within %s", verb, timeout)
	}
	return errb.String(), err
}

// gitOut returns git's standard output. On failure it returns standard
// output and error together, for the message; on success warnings on
// standard error stay out of what callers parse.
// addEnv makes git add report in English, so onlyIgnored can read it.
var addEnv = []string{"LC_ALL=C"}

// onlyIgnored tells whether a failed `git add` (run with addEnv) failed
// only because a pathspec matched ignored paths. An exclude pathspec
// counts too: copy_files ".env", which .gitignore lists as well, makes
// `add -A -- . ':(exclude).env'` exit 1. git prints that report before it
// stages and still stages every other path and writes the index; nothing
// ignored is staged.
func onlyIgnored(err error, stderr string) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return false
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if lines[0] != "The following paths are ignored by one of your .gitignore files:" {
		return false
	}
	for _, l := range lines[1:] {
		if strings.HasPrefix(l, "error:") || strings.HasPrefix(l, "fatal:") || strings.HasPrefix(l, "warning:") {
			return false
		}
	}
	return true
}

func gitOut(dir string, args ...string) (string, error) {
	out, errOut, err := gitRun(dir, "", args...)
	if err != nil {
		return out + errOut, err
	}
	return out, nil
}

func sameRepos(a, b []store.WorkspaceRepo) bool {
	if len(a) != len(b) {
		return false
	}
	have := map[string]string{}
	for _, r := range a {
		have[r.RepoID] = r.Path + "\x00" + r.Base
	}
	for _, r := range b {
		if p, ok := have[r.RepoID]; !ok || p != r.Path+"\x00"+r.Base {
			return false
		}
	}
	return true
}
