package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gethash/sulky/internal/editor"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// PortRange describes where port blocks are allocated (§10.1).
type PortRange struct {
	From, To int // inclusive
	Block    int
}

// AllocatePort returns the lowest free block base: not used by another
// active workspace and with the base port currently bindable.
func (m *Manager) AllocatePort(r PortRange) (int, error) {
	if r.Block <= 0 || r.From <= 0 || r.To < r.From {
		return 0, nil // ports disabled
	}
	used, err := m.Store.UsedPorts()
	if err != nil {
		return 0, err
	}
	for base := r.From; base+r.Block-1 <= r.To; base += r.Block {
		if used[base] || !bindable(base) {
			continue
		}
		return base, nil
	}
	return 0, fmt.Errorf("no free port block of %d in %d–%d", r.Block, r.From, r.To)
}

func bindable(port int) bool {
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

// Env returns the variables every process in a workspace gets
// (agent, scripts, terminals).
func Env(w store.Workspace, blockSize int) []string {
	env := []string{
		"SULKY_PROJECT=" + w.ProjectID,
		"SULKY_WORKSPACE=" + w.Ref(),
		"SULKY_WORKSPACE_PATH=" + w.Path,
	}
	if w.PortBase > 0 {
		env = append(env,
			"PORT="+strconv.Itoa(w.PortBase),
			"SULKY_PORT_BASE="+strconv.Itoa(w.PortBase),
			"SULKY_PORT_COUNT="+strconv.Itoa(blockSize),
		)
	}
	return env
}

// copyFiles copies files/directories matching the globs (relative to the
// main checkout) into the worktree. Missing matches are ignored.
func copyFiles(src, dst string, patterns []string) error {
	for _, pat := range patterns {
		if filepath.IsAbs(pat) || strings.Contains(pat, "..") {
			return fmt.Errorf("copy_files entry %q must be relative to the repo", pat)
		}
		matches, err := filepath.Glob(filepath.Join(src, pat))
		if err != nil {
			return err
		}
		for _, m := range matches {
			rel, _ := filepath.Rel(src, m)
			if err := copyTree(dst, m, filepath.Join(dst, rel)); err != nil {
				return err
			}
		}
	}
	return nil
}

// copyTree copies src to dst, which must stay inside root: a symlink that
// the checkout brings along (e.g. a tracked conf -> /elsewhere) must not
// make sulky write the person's files outside the worktree.
func copyTree(root, src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if !within(root, filepath.Dir(target)) {
			return fmt.Errorf("copy_files: %s would be written outside the worktree (through a symlink)", target)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(link, target)
		case info.Mode().IsRegular():
			return copyFile(p, target, info.Mode().Perm())
		}
		return nil
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	// Replace, never write through, whatever is at dst (it may be a symlink).
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ---- editor ----

// OpenTarget says what an editor opens for a workspace: its folder, the
// worktree of each repo, and, with codeWorkspace, a generated multi-root
// .code-workspace file for several repos (the VS Code family reads it; no
// other editor does, so it is written only when asked).
func (m *Manager) OpenTarget(w store.Workspace, codeWorkspace bool) (editor.Target, error) {
	t := editor.Target{Dir: w.Path}
	for _, r := range w.Repos {
		t.Folders = append(t.Folders, r.Path)
	}
	if len(t.Folders) == 0 {
		t.Folders = []string{w.Path}
	}
	if len(w.Repos) <= 1 || !codeWorkspace {
		return t, nil
	}
	type folder struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	var doc struct {
		Folders  []folder       `json:"folders"`
		Settings map[string]any `json:"settings"`
	}
	for _, r := range w.Repos {
		doc.Folders = append(doc.Folders, folder{Name: strings.TrimPrefix(r.RepoID, w.ProjectID+"/"), Path: r.Path})
	}
	doc.Settings = map[string]any{"window.title": "${rootName} · " + w.Ref()}
	b, _ := json.MarshalIndent(doc, "", "  ")
	dir := m.Layout.WorkspaceDir(w.ProjectID, w.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return t, err
	}
	t.CodeWorkspace = filepath.Join(dir, w.ProjectID+"-"+w.Name+".code-workspace")
	return t, os.WriteFile(t.CodeWorkspace, append(b, '\n'), 0o644)
}

// ---- archive ----

// ArchiveOptions control Archive.
type ArchiveOptions struct {
	// Force removes worktrees with uncommitted changes and, with
	// DeleteBranch, deletes a branch sulky created that has not landed. It
	// never deletes a branch sulky did not create.
	Force        bool
	DeleteBranch bool     // also delete the branches sulky created for the workspace
	Ignore       []string // copy_files: sulky's own copies (e.g. .env) don't count as changes
	// MergedHeads maps repo id to the head commit of a merged pull request;
	// a branch contained in it counts as landed (squash merges).
	MergedHeads map[string]string
	// Stop: the daemon stops the workspace's agent first (see
	// api.WorkspaceArchiveParams.Stop); Archive itself never sees one.
	Stop bool
	// By says who archives: "" the person, store.ArchivedByAuto the
	// daemon's sweep.
	By string
}

// Dirty lists repos of the workspace with uncommitted or untracked changes.
// Paths matching ignore (the project's copy_files) are not counted. A repo
// whose status cannot be read counts as dirty: a clean verdict allows
// removing the worktree with --force. sulky does not look inside
// submodules (that would run git under their own config), so a repo with a
// checked-out submodule counts as changed too.
func Dirty(w store.Workspace, ignore []string) []string {
	var out []string
	for _, r := range w.Repos {
		if label, dirty := dirtyRepo(r, ignore); dirty {
			out = append(out, label)
		}
	}
	return out
}

// dirtyRepo is Dirty for one repo: whether it counts as changed, and a
// label (the repo id, with the reason when its status could not be read).
func dirtyRepo(r store.WorkspaceRepo, ignore []string) (string, bool) {
	if !r.IsWorktree || gone(r.Path) {
		return "", false // a removed worktree holds nothing that could be lost
	}
	st, errOut, err := gitRead(r.Path, "status", "--porcelain", "-z", "--untracked-files=all", "--ignore-submodules=dirty")
	if err != nil {
		return fmt.Sprintf("%s (git status failed: %s)", r.RepoID, firstLine(errOut, err)), true
	}
	if sub, err := checkedOutSubmodule(r.Path); err != nil || sub != "" {
		return fmt.Sprintf("%s (submodule %s not checked)", r.RepoID, firstLine(sub, err)), true
	}
	for _, e := range parseStatusEntries(st) {
		if !matchesAny(e.path, ignore) || (strings.Contains(e.xy, "R") && e.old != "" && !matchesAny(e.old, ignore)) {
			return r.RepoID, true
		}
	}
	return "", false
}

// checkedOutSubmodule returns the first submodule (gitlink) of the
// worktree at path that has its own checkout, or "".
func checkedOutSubmodule(path string) (string, error) {
	out, errOut, err := gitRun(path, "", "ls-files", "--stage", "-z")
	if err != nil {
		return "", fmt.Errorf("git ls-files: %v: %s", err, strings.TrimSpace(errOut))
	}
	for _, e := range strings.Split(out, "\x00") {
		// <mode> <object> <stage>\t<path>
		meta, file, ok := strings.Cut(e, "\t")
		if !ok || !strings.HasPrefix(meta, "160000 ") {
			continue
		}
		if _, err := os.Lstat(filepath.Join(path, file, ".git")); err == nil {
			return file, nil
		}
	}
	return "", nil
}

// ArchiveCheck is one finding of ArchiveChecks: a repo that passes (OK, no
// kind), or a reason archive refuses. OK with a kind means Force overrides
// it.
type ArchiveCheck struct {
	Repo string `json:"repo,omitempty"` // empty: the workspace as a whole
	OK   bool   `json:"ok"`
	// Kind is "changes" (uncommitted, or a status that cannot be read),
	// "branch" (not landed, with DeleteBranch), "branch_kept" (OK: with
	// DeleteBranch, a branch sulky did not create, which archive keeps),
	// and, added by the daemon, "stop" (an active agent archive can stop:
	// OK with Stop) or "session" (an active agent it cannot: an open
	// approval, a handoff).
	Kind   string `json:"kind,omitempty"`
	Reason string `json:"reason,omitempty"`
	// MidTurn, on a "stop": the agent is working, and its turn ends
	// unfinished.
	MidTurn bool `json:"mid_turn,omitempty"`
	// Message says Reason in a form clients translate.
	Message *msg.Message `json:"message,omitempty"`
}

// ArchiveChecks runs every check Archive makes, without changing anything,
// and lists one entry per worktree repo that passes and one per problem.
// Main archives like a direct workspace: its folders stay as they are,
// so it has nothing to check; the daemon starts a fresh main after it.
func (m *Manager) ArchiveChecks(w store.Workspace, opt ArchiveOptions) ([]ArchiveCheck, error) {
	repos, err := m.Store.AllRepos(w.ProjectID) // incl. repos since removed from config
	if err != nil {
		return nil, err
	}
	mainPath := map[string]string{}
	for _, r := range repos {
		mainPath[r.ID] = r.Path
	}
	var out []ArchiveCheck
	for _, r := range w.Repos {
		if !r.IsWorktree {
			continue
		}
		n := len(out)
		if label, dirty := dirtyRepo(r, opt.Ignore); dirty {
			m := msg.New(msg.UncommittedChanges, "repo", r.RepoID)
			if label != r.RepoID { // "web (git status failed: …)"
				m = msg.New(msg.StatusUnreadable, "repo", r.RepoID, "error", strings.TrimSuffix(strings.TrimPrefix(label, r.RepoID+" ("), ")"))
			}
			out = append(out, ArchiveCheck{Repo: r.RepoID, OK: opt.Force, Kind: "changes", Reason: "uncommitted changes in " + label, Message: m})
		}
		if opt.DeleteBranch && r.Branch != "" && !r.CreatedBranch {
			out = append(out, ArchiveCheck{Repo: r.RepoID, OK: true, Kind: "branch_kept", Reason: fmt.Sprintf("%s (%s) was not created by sulky: it stays", r.Branch, r.RepoID),
				Message: msg.New(msg.BranchKept, "repo", r.RepoID, "branch", r.Branch)})
		} else if opt.DeleteBranch && r.Branch != "" {
			// Checked in the main repo: a broken worktree must not make a
			// branch look deletable.
			mr := r
			mr.Path = mainPath[r.RepoID]
			if !Landed(mr, opt.MergedHeads[r.RepoID]) {
				out = append(out, ArchiveCheck{Repo: r.RepoID, OK: opt.Force, Kind: "branch", Reason: fmt.Sprintf("%s (%s) not merged into its base", r.Branch, r.RepoID),
					Message: msg.New(msg.BranchNotLanded, "repo", r.RepoID, "branch", r.Branch)})
			}
		}
		if len(out) == n {
			out = append(out, ArchiveCheck{Repo: r.RepoID, OK: true})
		}
	}
	return out, nil
}

// ArchiveRefusal turns failed checks into the error archive returns, or nil.
func ArchiveRefusal(checks []ArchiveCheck) error {
	var changes, branches, other []string
	for _, c := range checks {
		if c.OK {
			continue
		}
		switch c.Kind {
		case "changes":
			changes = append(changes, strings.TrimPrefix(c.Reason, "uncommitted changes in "))
		case "branch":
			branches = append(branches, strings.TrimSuffix(c.Reason, " not merged into its base"))
		default:
			other = append(other, c.Reason)
		}
	}
	switch {
	case len(other) > 0:
		return errors.New(strings.Join(other, "; "))
	case len(changes) > 0:
		return fmt.Errorf("uncommitted changes in %s – commit them or use --force", strings.Join(changes, ", "))
	case len(branches) > 0:
		return fmt.Errorf("%s not merged into its base – keep the branch, or use --force to delete it anyway", strings.Join(branches, ", "))
	}
	return nil
}

// Archive removes the worktrees (branches are kept unless DeleteBranch),
// frees the port block and marks the workspace archived. The session
// history stays in the store and the snapshot ref in each repo
// (SnapshotRef), so the turn and run diffs stay readable by the
// workspace's id; its objects stay alive with it. It refuses what
// ArchiveChecks finds, unless Force.
func (m *Manager) Archive(w store.Workspace, opt ArchiveOptions) error {
	checks, err := m.ArchiveChecks(w, opt)
	if err != nil {
		return err
	}
	if err := ArchiveRefusal(checks); err != nil {
		return err
	}
	clean := true
	for _, c := range checks {
		if c.Kind == "changes" {
			clean = false
		}
	}
	repos, err := m.Store.AllRepos(w.ProjectID)
	if err != nil {
		return err
	}
	mainPath := map[string]string{}
	for _, r := range repos {
		mainPath[r.ID] = r.Path
	}
	var errs []error
	for _, r := range w.Repos {
		if !r.IsWorktree { // the folder stays, and so do the snapshots
			continue
		}
		// What the worktree had checked out (its branch's tip once the
		// worktree is gone): a restore continues the branch only while
		// it still holds this commit (planRepo).
		head, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
		if err != nil && r.Branch != "" {
			head, err = gitOut(mainPath[r.RepoID], "rev-parse", "--verify", "--quiet", "refs/heads/"+r.Branch+"^{commit}")
		}
		if err == nil {
			_ = m.Store.SetRepoHead(w.ID, r.RepoID, strings.TrimSpace(head))
		}
		if gone(r.Path) { // removed by an earlier, interrupted archive
			_ = PruneStale(mainPath[r.RepoID])
		} else if err := m.removeWorktree(mainPath[r.RepoID], r.Path, opt.Force || clean); err != nil {
			errs = append(errs, fmt.Errorf("%s: %v", r.RepoID, err))
			continue
		}
		// Only a branch sulky created goes; whether it landed was checked
		// above (or forced).
		if opt.DeleteBranch && r.CreatedBranch && r.Branch != "" && git(mainPath[r.RepoID], "show-ref", "--verify", "--quiet", "refs/heads/"+r.Branch) == nil {
			if out, err := gitOut(mainPath[r.RepoID], "branch", "-D", "--end-of-options", r.Branch); err != nil {
				errs = append(errs, fmt.Errorf("%s: delete branch: %v: %s", r.RepoID, err, strings.TrimSpace(out)))
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	if w.Kind == store.KindWorktree {
		_ = os.RemoveAll(m.Layout.WorkspaceDir(w.ProjectID, w.Name))
	}
	return m.Store.ArchiveWorkspace(w.ID, opt.By)
}

// removeWorktree removes one worktree; force also takes untracked files
// (only copy_files are left when the dirty check passed, or the person
// forced it).
func (m *Manager) removeWorktree(repo, path string, force bool) error {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	if out, err := gitOut(repo, append(args, path)...); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func gone(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

// firstLine is the first line of git's output, or the error if it printed
// nothing.
func firstLine(out string, err error) string {
	if l, _, _ := strings.Cut(strings.TrimSpace(out), "\n"); l != "" {
		return l
	}
	return err.Error()
}

// within reports whether path, with symlinks in its existing part resolved,
// lies inside root.
func within(root, path string) bool {
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	rest := ""
	for p := path; ; {
		if rp, err := filepath.EvalSymlinks(p); err == nil {
			rel, err := filepath.Rel(r, filepath.Join(rp, rest))
			return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}
