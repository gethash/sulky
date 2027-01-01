package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/store"
)

// RepoCommit is the outcome of committing one repo of a workspace.
type RepoCommit struct {
	Repo   string   `json:"repo"`
	Commit string   `json:"commit,omitempty"` // short sha, empty if nothing was committed
	Files  []string `json:"files,omitempty"`
	// Excluded are changed files matching copy_files, left out of the commit.
	Excluded []string `json:"excluded,omitempty"`
	Skipped  string   `json:"skipped,omitempty"` // why nothing was committed
}

// copySpecs turns copy_files patterns into git pathspecs: a glob, or a
// directory and everything below it; exclude makes them exclusions.
func copySpecs(patterns []string, exclude bool) []string {
	magic := ":(glob)"
	if exclude {
		magic = ":(exclude,glob)"
	}
	var out []string
	for _, p := range patterns {
		out = append(out, magic+p, magic+strings.TrimSuffix(p, "/")+"/**")
	}
	return out
}

// pending lists what a commit of the worktree repo would take and what it
// would leave out (copy_files), from `git status` with the same pathspecs
// Commit stages with. It changes nothing and runs no repo filters.
func pending(path string, exclude []string) (files, excluded []string, err error) {
	status := func(specs ...string) ([]string, error) {
		args := append([]string{"status", "--porcelain", "-z", "--untracked-files=all", "--ignore-submodules=dirty", "--"}, specs...)
		o, e, err := gitRead(path, args...)
		if err != nil {
			return nil, fmt.Errorf("git status: %v: %s", err, strings.TrimSpace(e))
		}
		return parseStatus(o), nil
	}
	if files, err = status(append([]string{"."}, copySpecs(exclude, true)...)...); err != nil || len(exclude) == 0 {
		return files, nil, err
	}
	excluded, err = status(copySpecs(exclude, false)...)
	return files, excluded, err
}

// CommitPreview says what Commit would do, without staging or committing:
// per git repo (a worktree, or the project folder of a main or direct
// workspace) the files it would take, the copy_files it would leave out,
// or why it would skip the repo.
func CommitPreview(w store.Workspace, exclude []string) ([]RepoCommit, error) {
	var out []RepoCommit
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		rc := RepoCommit{Repo: r.RepoID}
		files, excluded, err := pending(r.Path, exclude)
		if err != nil {
			return out, fmt.Errorf("%s: %v", r.RepoID, err)
		}
		rc.Files, rc.Excluded = files, excluded
		switch {
		case len(files) == 0 && len(excluded) == 0:
			rc.Skipped = "no changes"
		case len(files) == 0:
			rc.Skipped = "only excluded files (copy_files) changed"
		}
		out = append(out, rc)
	}
	return out, nil
}

// Commit stages all changes of each git repo of the workspace (in a
// shared project folder also those of the other agents working there) and
// commits them with message plus trailers on the branch checked out.
// Paths matching exclude (the project's copy_files, e.g. .env) are never
// staged.
func Commit(w store.Workspace, message string, trailers, exclude []string) ([]RepoCommit, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return nil, fmt.Errorf("commit message is empty")
	}
	full := message
	var add []string
	for _, t := range trailers {
		if !strings.Contains(message, t) {
			add = append(add, t)
		}
	}
	if len(add) > 0 {
		full += "\n\n" + strings.Join(add, "\n")
	}
	var out []RepoCommit
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		rc, err := commitRepo(r, full, exclude)
		if err != nil {
			return out, err
		}
		out = append(out, rc)
	}
	return out, nil
}

// commitRepo is Commit in one repo. It holds the checkout's lock
// throughout: main and direct workspaces share a project folder, and two
// commits there must not interleave their add, reset and commit
// (index.lock).
func commitRepo(r store.WorkspaceRepo, full string, exclude []string) (RepoCommit, error) {
	defer lockCheckout(r.Path)()
	rc := RepoCommit{Repo: r.RepoID}
	st, err := gitOut(r.Path, "status", "--porcelain")
	if err != nil {
		return rc, fmt.Errorf("%s: git status: %v", r.RepoID, err)
	}
	if strings.TrimSpace(st) == "" {
		rc.Skipped = "no changes"
		return rc, nil
	}
	if len(exclude) > 0 {
		if _, rc.Excluded, err = pending(r.Path, exclude); err != nil {
			return rc, fmt.Errorf("%s: %v", r.RepoID, err)
		}
	}
	args := append([]string{"add", "-A", "--", "."}, copySpecs(exclude, true)...)
	if o, e, err := gitExec(r.Path, "", addEnv, args...); err != nil && !onlyIgnored(err, e) {
		return rc, fmt.Errorf("%s: git add: %v: %s", r.RepoID, err, strings.TrimSpace(o+e))
	}
	// The exclusions above only keep add from staging copy_files; take
	// back what was staged before (e.g. by the agent).
	if len(exclude) > 0 {
		unstage := append([]string{"reset", "-q", "--"}, copySpecs(exclude, false)...)
		if o, err := gitOut(r.Path, unstage...); err != nil {
			return rc, fmt.Errorf("%s: git reset: %v: %s", r.RepoID, err, strings.TrimSpace(o))
		}
	}
	names, err := gitOut(r.Path, "diff", "--cached", "--name-only")
	if err != nil {
		return rc, fmt.Errorf("%s: git diff --cached: %v: %s", r.RepoID, err, strings.TrimSpace(names))
	}
	rc.Files = lines(names)
	if len(rc.Files) == 0 {
		rc.Skipped = "only excluded files (copy_files) changed"
		return rc, nil
	}
	if o, e, err := gitRun(r.Path, full+"\n", "commit", "-q", "-F", "-"); err != nil {
		return rc, fmt.Errorf("%s: git commit: %v: %s", r.RepoID, err, strings.TrimSpace(o+e))
	}
	sha, err := gitOut(r.Path, "rev-parse", "--short", "HEAD")
	if err != nil {
		return rc, fmt.Errorf("%s: git rev-parse: %v: %s", r.RepoID, err, strings.TrimSpace(sha))
	}
	rc.Commit = strings.TrimSpace(sha)
	return rc, nil
}

// tip is the workspace branch. Checks look at the branch, not at HEAD: an
// agent or person may have checked out something else in the worktree.
func tip(r store.WorkspaceRepo) string {
	if r.Branch == "" {
		return "HEAD"
	}
	return "refs/heads/" + r.Branch
}

// Pushed reports whether the branch has a remote-tracking ref on origin:
// someone pushed it (sulky, git, gh or glab), so it may have a pull
// request sulky did not open.
func Pushed(r store.WorkspaceRepo) bool {
	if r.Branch == "" {
		return false
	}
	_, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+r.Branch)
	return err == nil
}

// Ahead counts the commits of a worktree branch that are not in its base.
func Ahead(r store.WorkspaceRepo) (int, error) {
	o, err := gitOut(r.Path, "rev-list", "--count", r.Base+".."+tip(r), "--")
	if err != nil {
		return 0, fmt.Errorf("%s: %s", r.RepoID, strings.TrimSpace(o))
	}
	return strconv.Atoi(strings.TrimSpace(o))
}

// CommitSubjects lists the subjects of the branch's commits since base, oldest first.
func CommitSubjects(r store.WorkspaceRepo) []string {
	o, err := gitOut(r.Path, "log", "--reverse", "--format=%s", r.Base+".."+tip(r), "--")
	if err != nil {
		return nil
	}
	return lines(o)
}

// CommitInfo is one commit, for the activity view.
type CommitInfo struct {
	Repo    string `json:"repo"`
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Time    int64  `json:"time"` // committer time, unix ms
}

// maxActivityCommits caps the commits of one repo looked at for a window:
// the newest ones.
const maxActivityCommits = 500

// ActivityLog lists the workspace branch's own commits (since base; in the
// main workspace: HEAD's), newest first, at most maxActivityCommits of
// them, without a time window. It is the log Commits reads; the daemon's
// activity cache keeps it per repo and applies the window itself, so a
// repeated request whose refs did not move reads no git log. A log that
// could not be read is an error, never an empty log, so the cache does not
// keep it.
func ActivityLog(r store.WorkspaceRepo) ([]CommitInfo, error) {
	rng := "HEAD"
	if r.Branch != "" {
		rng = r.Base + ".." + tip(r)
	}
	o, err := gitOut(r.Path, "log", "--format=%H%x00%ct%x00%s", fmt.Sprintf("--max-count=%d", maxActivityCommits), rng, "--")
	if err != nil {
		return nil, fmt.Errorf("%s: git log: %v: %s", r.RepoID, err, strings.TrimSpace(o))
	}
	var out []CommitInfo
	for _, l := range lines(o) {
		f := strings.SplitN(l, "\x00", 3)
		if len(f) != 3 {
			continue
		}
		ct, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		out = append(out, CommitInfo{Repo: r.RepoID, SHA: f[0], Subject: f[2], Time: ct * 1000})
	}
	return out, nil
}

// ActivityIn keeps the commits of a log in [from, to), newest first: the
// window Commits applies, and the activity cache applies to the log it
// cached.
func ActivityIn(log []CommitInfo, from, to time.Time) []CommitInfo {
	var out []CommitInfo
	for _, c := range log {
		if t := time.Unix(c.Time/1000, 0); !t.Before(from) && t.Before(to) {
			out = append(out, c)
		}
	}
	return out
}

// ActivityRange resolves the ends of the range Commits logs for a repo: the
// base and the tip of base..tip, or HEAD alone in a main workspace (its
// base is empty). The daemon's activity cache keys on them, so a repeated
// request whose refs did not move reads no git log. ok is false when a ref
// does not resolve: the log would fail, and the cache is left alone.
func ActivityRange(r store.WorkspaceRepo) (base, tipSHA string, ok bool) {
	if r.Branch == "" {
		o, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", "HEAD")
		if err != nil {
			return "", "", false
		}
		return "", strings.TrimSpace(o), true
	}
	o, err := gitOut(r.Path, "rev-parse", "--quiet", r.Base, tip(r))
	if err != nil {
		return "", "", false
	}
	ls := lines(o)
	if len(ls) != 2 {
		return "", "", false
	}
	return ls[0], ls[1], true
}

// Commits lists the workspace branch's own commits (since base; in the
// main workspace: HEAD's) committed in [from, to), newest first. The
// window is applied here, not with git's --since, which stops at the
// first older commit it meets. A branch merged into its local base has
// no own commits left.
func Commits(r store.WorkspaceRepo, from, to time.Time) []CommitInfo {
	log, _ := ActivityLog(r) // a log that cannot be read shows no commits
	return ActivityIn(log, from, to)
}

// BranchCommit is one of a workspace branch's own commits with the files
// it changed.
type BranchCommit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Time    int64  `json:"time"` // committer time, unix ms
	// Merge: the commit has more than one parent; Files are its changes
	// against the first, as its patch (workspace.diff scope commit) shows.
	Merge bool `json:"merge,omitempty"`
	// Files are the commit's changes with their line counts (Uncommitted is
	// never set); renames are detected whatever the repo's diff.renames.
	Files []FileStat `json:"files"`
}

// RepoCommits are the own commits of one repo of a workspace.
type RepoCommits struct {
	Repo string `json:"repo"`
	// Branch is the workspace branch; in a main or direct workspace the
	// branch the folder has checked out now ("": detached).
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base"` // what the commits are counted from, as in RepoDiff
	// Commits are newest first, at most maxBranchCommits of them.
	Commits   []BranchCommit `json:"commits"`
	Truncated bool           `json:"truncated,omitempty"` // there are older ones
	Error     string         `json:"error,omitempty"`
	// Note says why an archived workspace's repo lists no commits: its
	// branch was deleted, or it had none of its own (ArchivedCommits).
	Note string `json:"note,omitempty"`
}

// maxBranchCommits caps the commits BranchCommits lists: the newest.
const maxBranchCommits = 500

// commitMark starts each commit's header in BranchCommits' log: no path or
// line count record begins with it, so it tells a new commit from the
// previous one's files.
const commitMark = "\x01"

// BranchCommits lists the branch's own commits, newest first, with the
// files each changed: those of base..branch, the commits workspace.diff
// scope base counts in (in the main and direct workspaces base..HEAD, the
// folder's checkout; a repo without base compares HEAD with itself: none).
// Unlike Commits it has no time window and does not fall back to all of
// HEAD's history. A merge commit's files are its changes against its first
// parent (the side the branch was on), the same as its patch; the commits
// it brought in are listed on their own. One git log reads the objects
// only: no working tree, no filter, no external diff or textconv.
func BranchCommits(r store.WorkspaceRepo) RepoCommits {
	rc := RepoCommits{Repo: r.RepoID, Branch: r.Branch, Base: cmp.Or(r.Base, "HEAD"), Commits: []BranchCommit{}}
	if r.Branch == "" {
		rc.Branch = CurrentBranch(r.Path)
	}
	o, err := gitOut(r.Path, "log", "-z", "--format="+commitMark+"%H%x00%ct%x00%P%x00%s",
		"--raw", "--numstat", "-M", "--no-ext-diff", "--no-textconv", "--diff-merges=first-parent",
		fmt.Sprintf("--max-count=%d", maxBranchCommits+1), rc.Base+".."+tip(r), "--")
	if err != nil {
		rc.Error = "git log: " + strings.TrimSpace(o)
		return rc
	}
	rc.Commits = parseCommitLog(o)
	if len(rc.Commits) > maxBranchCommits {
		rc.Commits, rc.Truncated = rc.Commits[:maxBranchCommits], true
	}
	return rc
}

// parseCommitLog reads BranchCommits' log: per commit a header,
// commitMark sha\0time\0parents\0subject\0, then, on a new line, the raw
// and numstat records of its changes as parseNumstat reads them. Records
// are taken by their number of fields, never by what a path or subject
// holds.
func parseCommitLog(s string) []BranchCommit {
	tok := strings.Split(s, "\x00")
	out := []BranchCommit{}
	var diff []string // the records of the last commit in out
	flush := func() {
		if len(out) > 0 {
			out[len(out)-1].Files = append([]FileStat{}, parseNumstat(strings.Join(diff, "\x00"))...)
		}
		diff = nil
	}
	for i := 0; i < len(tok); i++ {
		t := strings.TrimPrefix(tok[i], "\n")
		switch {
		case strings.HasPrefix(t, commitMark):
			flush()
			if i+3 >= len(tok) {
				return out
			}
			c := BranchCommit{SHA: t[len(commitMark):], Merge: strings.Contains(strings.TrimSpace(tok[i+2]), " "), Subject: tok[i+3]}
			if ct, err := strconv.ParseInt(tok[i+1], 10, 64); err == nil {
				c.Time = ct * 1000
			}
			out = append(out, c)
			i += 3
		case strings.HasPrefix(t, ":"):
			n := 1 // paths that follow: two for a rename or copy
			if f := strings.Fields(t); len(f) > 0 && (f[len(f)-1][0] == 'R' || f[len(f)-1][0] == 'C') {
				n = 2
			}
			end := min(i+1+n, len(tok))
			diff = append(append(diff, t), tok[i+1:end]...)
			i = end - 1
		default:
			f := strings.SplitN(t, "\t", 3)
			if len(f) != 3 {
				continue
			}
			end := i + 1
			if f[2] == "" { // rename: old, new follow
				end = min(i+3, len(tok))
			}
			diff = append(append(diff, t), tok[i+1:end]...)
			i = end - 1
		}
	}
	flush()
	return out
}

// CommitParent resolves commit (a full or abbreviated id) in the repo and
// returns its full id and what its patch is taken against: its first
// parent, or the empty tree for a root commit.
func CommitParent(r store.WorkspaceRepo, commit string) (sha, parent string, err error) {
	if !IsCommitID(commit) {
		return "", "", fmt.Errorf("%q is not a commit id", commit)
	}
	o, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", commit+"^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("%s: no commit %s", r.RepoID, commit)
	}
	sha = strings.TrimSpace(o)
	if p, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", sha+"^1"); err == nil {
		return sha, strings.TrimSpace(p), nil
	}
	// A root commit: against the empty tree of the repo's hash function.
	o, err = gitOut(r.Path, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return "", "", fmt.Errorf("%s: empty tree: %s", r.RepoID, strings.TrimSpace(o))
	}
	return sha, strings.TrimSpace(o), nil
}

// CommitAgainst resolves commit like CommitParent and returns what to
// compare it with instead of its parent: "base" is the merge-base of the
// repo's base and the commit, "upstream" the tip of the branch's upstream
// (r.Branch, or the branch checked out), anything else a commit id. Only
// refs and commits are read, never the working tree.
func CommitAgainst(r store.WorkspaceRepo, commit, against string) (sha, from string, err error) {
	if !IsCommitID(commit) {
		return "", "", fmt.Errorf("%q is not a commit id", commit)
	}
	o, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", commit+"^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("%s: no commit %s", r.RepoID, commit)
	}
	sha = strings.TrimSpace(o)
	var rev string
	switch against {
	case "base":
		// A base is a branch name from the config or the workspace record;
		// one that starts with "-" would be read as an option.
		if r.Base == "" || strings.HasPrefix(r.Base, "-") {
			return "", "", fmt.Errorf("%s has no base", r.RepoID)
		}
		mb, err := gitOut(r.Path, "merge-base", r.Base, sha)
		if err != nil {
			return "", "", fmt.Errorf("%s: no merge-base of %s and %s", r.RepoID, r.Base, sha[:min(7, len(sha))])
		}
		return sha, strings.TrimSpace(mb), nil
	case "upstream":
		branch := cmp.Or(r.Branch, CurrentBranch(r.Path))
		if branch == "" || strings.HasPrefix(branch, "-") {
			return "", "", fmt.Errorf("%s: HEAD is not on a branch: no upstream", r.RepoID)
		}
		rev = branch + "@{upstream}"
	default:
		if !IsCommitID(against) {
			return "", "", fmt.Errorf("against %q: want base, upstream or a commit id", against)
		}
		rev = against
	}
	o, err = gitOut(r.Path, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		if against == "upstream" {
			return "", "", fmt.Errorf("%s: no upstream", r.RepoID)
		}
		return "", "", fmt.Errorf("%s: no commit %s", r.RepoID, against)
	}
	return sha, strings.TrimSpace(o), nil
}

// IsCommitID reports whether s looks like a full or abbreviated commit id
// (4 to 64 hex digits), so it can go to git as a revision and never as an
// option.
func IsCommitID(s string) bool {
	if len(s) < 4 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// RemoteURL returns the fetch URL of origin.
func RemoteURL(r store.WorkspaceRepo) (string, error) {
	o, err := gitOut(r.Path, "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("%s has no remote \"origin\"", r.RepoID)
	}
	return strings.TrimSpace(o), nil
}

// PushRejected is a push origin refused because its branch holds commits
// the local one does not: someone else pushed, or the local branch was
// rebased or amended after an earlier push. A push never forces, so the
// person (or the agent) has to bring the two together first. Test for it
// with errors.As; Error says what git said.
type PushRejected struct {
	Repo, Branch string
	Detail       string // git's own words
	err          error
}

func (e *PushRejected) Error() string {
	return e.Repo + ": git push: " + e.err.Error() + ": " + e.Detail
}
func (e *PushRejected) Unwrap() error { return e.err }

// pushRejected tells whether git's report of a failed push is the
// divergence refusal ("! [rejected] ... (non-fast-forward)" or "(fetch
// first)"; the push ran with LC_ALL=C), not another refusal of the remote
// (a hook, a protected branch).
func pushRejected(out string) bool {
	return strings.Contains(out, "[rejected]") && (strings.Contains(out, "non-fast-forward") || strings.Contains(out, "fetch first"))
}

// Push publishes the worktree branch to origin and sets the upstream. It
// never forces: a rejected push is a *PushRejected, any other failure a
// plain error. The refspec names the branch in full on both sides: a bare
// branch name is the refspec itself, and "+main", a valid branch name,
// would force-push main.
func Push(r store.WorkspaceRepo) error {
	if r.Branch == "" {
		return fmt.Errorf("%s: no branch", r.RepoID)
	}
	ref := "refs/heads/" + r.Branch
	// remoteEnv reports in English, so pushRejected can read it.
	o, e, err := gitExec(r.Path, "", remoteEnv(r.Path), "push", "-u", "origin", ref+":"+ref)
	if err != nil {
		detail := strings.TrimSpace(o + e)
		if pushRejected(detail) {
			return &PushRejected{Repo: r.RepoID, Branch: r.Branch, Detail: detail, err: err}
		}
		return fmt.Errorf("%s: git push: %v: %s%s", r.RepoID, err, detail, credentialHint(detail, err, r.Path))
	}
	return nil
}

// RemoteOnly says how origin's copy of the branch differs from the local
// one after a rejected push: commits is how many commits origin has that
// the branch does not, rewritten whether they are earlier versions of the
// branch's own commits (it was rebased or amended after an earlier push:
// each has a patch-equivalent here, or origin's tip was once the branch's
// tip) rather than someone else's work. With commits 0 nothing could be
// told. It fetches the one branch into refs/remotes/origin/<branch> (like
// Fetch: no hook, no submodules, no other ref), so it belongs only where
// the person's own push or pull request open just failed: sulky fetches
// only on the person's action. A failed fetch is returned; the caller says
// the rejection without a cause.
func RemoteOnly(r store.WorkspaceRepo) (commits int, rewritten bool, err error) {
	if r.Branch == "" {
		return 0, false, fmt.Errorf("%s: no branch", r.RepoID)
	}
	remote := "refs/remotes/origin/" + r.Branch
	if err := func() error {
		defer lockRepo(r.Path)()
		if o, err := gitRemoteOut(r.Path, fetchArgs("+refs/heads/"+r.Branch+":"+remote)...); err != nil {
			return fmt.Errorf("%s: git fetch: %v: %s%s", r.RepoID, err, strings.TrimSpace(o), credentialHint(o, err, r.Path))
		}
		return nil
	}(); err != nil {
		return 0, false, err
	}
	forgetMissing(r.Path)
	o, err := gitOut(r.Path, "rev-list", "--count", tip(r)+".."+remote, "--")
	if err != nil {
		return 0, false, fmt.Errorf("%s: %s", r.RepoID, strings.TrimSpace(o))
	}
	if commits, err = strconv.Atoi(strings.TrimSpace(o)); err != nil || commits == 0 {
		return 0, false, err
	}
	// Origin's tip was this branch's tip once (the reflog keeps it for a
	// while): everything origin has was ours.
	if tipID := tipOf(r.Path, remote); tipID != "" {
		if log, err := gitOut(r.Path, "reflog", "show", "--format=%H", tip(r), "--"); err == nil && slices.Contains(strings.Fields(log), tipID) {
			return commits, true, nil
		}
	}
	rest, err := gitOut(r.Path, "rev-list", "--right-only", "--cherry-pick", "--no-merges", tip(r)+"..."+remote, "--")
	if err != nil {
		return commits, false, nil
	}
	return commits, strings.TrimSpace(rest) == "", nil
}

// fetchArgs is the git call of both of sulky's fetches (Fetch, RemoteOnly)
// for one refspec: no hook, no submodule, the configured refspec switched
// off, and no pruning even where fetch.prune or remote.origin.prune is set.
func fetchArgs(refspec string) []string {
	return append(slices.Clip(hooksOff), "fetch", "--no-recurse-submodules", "--no-prune", "--no-prune-tags", "--refmap=", "origin", refspec)
}

// gitRemoteOut is gitOut for a call that talks to a remote: with remoteEnv,
// so nothing prompts.
func gitRemoteOut(dir string, args ...string) (string, error) {
	out, errOut, err := gitExec(dir, "", remoteEnv(dir), args...)
	if err != nil {
		return out + errOut, err
	}
	return out, nil
}

// ErrNoOrigin is what Fetch returns for a repo without a remote "origin"
// (wrapped: test it with errors.Is).
var ErrNoOrigin = errors.New(`no remote "origin"`)

// Fetch brings refs/remotes/origin/* up to date and nothing else: it never
// moves a local branch, never touches the index or a working tree, runs no
// hook (core.hooksPath is switched off, so not reference-transaction
// either), does not descend into submodules and never prunes, whatever
// fetch.prune or remote.origin.prune say. The refspec
// is fixed (heads into refs/remotes/origin/*, the configured mapping
// switched off with an empty --refmap), so a remote.origin.fetch that
// points at refs/heads changes nothing. Tags follow as git's default has
// it. It is the only fetch sulky does, and only when
// the person asks. Like a push it may run the repo's credential helper and
// ssh command. One fetch runs at a time per repository (its common git
// directory, which the worktrees share).
func Fetch(r store.WorkspaceRepo) error {
	if _, err := gitOut(r.Path, "remote", "get-url", "origin"); err != nil {
		return fmt.Errorf("%s: %w", r.RepoID, ErrNoOrigin)
	}
	defer lockRepo(r.Path)()
	if o, err := gitRemoteOut(r.Path, fetchArgs("+refs/heads/*:refs/remotes/origin/*")...); err != nil {
		return fmt.Errorf("%s: git fetch: %v: %s%s", r.RepoID, err, strings.TrimSpace(o), credentialHint(o, err, r.Path))
	}
	forgetMissing(r.Path) // commits it brought are no longer missing
	return nil
}

// ---- conflicts (§10.3) ----

// Conflict is an overlap of changed files with another workspace.
type Conflict struct {
	With  string   `json:"with"` // workspace ref
	Repo  string   `json:"repo"`
	Files []string `json:"files"`
	// SameLines are the files of Files whose changes in the two
	// workspaces would conflict in git's merge – the same lines of the
	// base, or touching ones –, or where one adds, deletes, renames or
	// changes a binary file, or where the lines cannot be compared (the
	// file differs between the two bases). A file only in Files is changed
	// in both apart from each other: usually a clean merge. Filled by
	// ConflictLines.
	SameLines []string `json:"same_lines,omitempty"`
	// Ranges gives, for files of SameLines that were compared, the base
	// lines the conflicting changes span (1-based, inclusive).
	Ranges map[string][]LineRange `json:"ranges,omitempty"`
}

// LineRange is a run of lines, From to To inclusive, 1-based.
type LineRange struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// maxRangeFiles caps the files of one pair whose lines are compared; the
// rest count as the same lines.
const maxRangeFiles = 50

// wholeFile reports whether a file's lines cannot be compared because its
// change in d is no plain modification: added, deleted, renamed, binary or
// unreadable. A rename's lines have no counterpart under its new name.
func wholeFile(d RepoDiff, file string) bool {
	for _, f := range d.Numstat {
		if f.Path == file && (f.Binary || f.Status != "M") {
			return true
		}
	}
	return false
}

// ConflictLines fills SameLines and Ranges of the conflicts from
// Conflicts: for each file both change, the base lines each changes
// (git diff -U0 against its merge base, read like Diff: no filters, no
// repo code), compared the way git's merge does. Line numbers of two
// workspaces compare only if the file is the same in both merge bases;
// otherwise the file counts as the same lines. Each pair is compared once
// (the other side gets the mirror), each file's hunks and each pair of
// bases read once per call. The hunks of a workspace's shared files come
// from one whole-tree diff per workspace and repo, split by file here, so
// a conflict check costs one git diff per workspace, not one per file.
func ConflictLines(wss []store.Workspace, diffs map[string][]RepoDiff, cs map[string][]Conflict) {
	byRef := map[string]store.Workspace{}
	for _, w := range wss {
		byRef[w.Ref()] = w
	}
	repoDiff := func(wsID, repo string) (RepoDiff, bool) {
		for _, d := range diffs[wsID] {
			if d.Repo == repo {
				return d, true
			}
		}
		return RepoDiff{}, false
	}
	envs := map[string][]string{} // filtersOff per repo path
	envFor := func(path string) ([]string, bool) {
		if e, ok := envs[path]; ok {
			return e, e != nil
		}
		e, err := filtersOff(path)
		if err != nil {
			e = nil
		} else {
			e = append(e, "GIT_LITERAL_PATHSPECS=1")
		}
		envs[path] = e
		return e, e != nil
	}
	type hk struct{ ws, repo, file string }
	hunks := map[hk][]hunk{}
	whole := map[hk]bool{} // added, deleted, renamed, binary or unreadable: the whole file
	type bk struct{ path, a, b, file string }
	sameBase := map[bk]bool{}
	basesAgree := func(path, a, b, file string) bool {
		if a == b {
			return true
		}
		if a > b {
			a, b = b, a
		}
		k := bk{path, a, b, file}
		if v, ok := sameBase[k]; ok {
			return v
		}
		env, ok := envFor(path)
		v := ok
		if ok {
			_, _, err := gitExec(path, "", env, "diff", "--quiet", "--no-ext-diff", "--no-textconv", a, b, "--", file)
			v = err == nil
		}
		sameBase[k] = v
		return v
	}

	// The files a comparison reads hunks for, per workspace and repo, with
	// the same guards the comparison applies: one whole-tree diff per group
	// then replaces a git diff per file. A file whose lines cannot be
	// compared is marked whole at once. The comparison below reads a subset
	// of these (a mirrored pair is compared once), so every file it looks
	// at is either whole or has its hunks here.
	type gk struct{ ws, repo string }
	type group struct {
		d     RepoDiff
		files []string
	}
	groups := map[gk]*group{}
	inGroup := map[hk]bool{}
	for wsID, list := range cs {
		for i := range list {
			c := &list[i]
			other, ok := byRef[c.With]
			da, okA := repoDiff(wsID, c.Repo)
			db, okB := repoDiff(other.ID, c.Repo)
			for n, f := range c.Files {
				if !ok || !okA || !okB || n >= maxRangeFiles || !basesAgree(da.Path, da.MergeBase, db.MergeBase, f) {
					continue
				}
				for _, side := range []struct {
					id string
					d  RepoDiff
				}{{wsID, da}, {other.ID, db}} {
					k := hk{side.id, side.d.Repo, f}
					if whole[k] || inGroup[k] {
						continue
					}
					if wholeFile(side.d, f) {
						whole[k] = true
						continue
					}
					inGroup[k] = true
					g := groups[gk{side.id, side.d.Repo}]
					if g == nil {
						g = &group{d: side.d}
						groups[gk{side.id, side.d.Repo}] = g
					}
					g.files = append(g.files, f)
				}
			}
		}
	}
	// One whole-tree diff per workspace and repo, limited to the shared
	// paths, split by file: the hunks it gives each file are the ones a
	// per-file diff gave. A diff that fails leaves its files whole, as a
	// failed per-file diff did.
	for gk, g := range groups {
		env, ok := envFor(g.d.Path)
		if !ok {
			for _, f := range g.files {
				whole[hk{gk.ws, gk.repo, f}] = true
			}
			continue
		}
		slices.Sort(g.files)
		args := append([]string{"-c", "core.quotePath=false", "diff", "-U0", "--inter-hunk-context=0", "--no-ext-diff", "--no-textconv",
			"--ignore-submodules=dirty", "--no-color", g.d.MergeBase, "--"}, g.files...)
		out, _, err := gitExec(g.d.Path, "", env, args...)
		if err != nil {
			for _, f := range g.files {
				whole[hk{gk.ws, gk.repo, f}] = true
			}
			continue
		}
		byFile := splitDiffByFile(out, g.files)
		for _, f := range g.files {
			// Every file here changed (a plain modification in numstat),
			// so a missing section means its header did not match: git
			// still C-quotes a name with a quote, a backslash or a control
			// character. Its lines cannot be compared, as when a per-file
			// diff failed.
			if h, ok := byFile[f]; ok {
				hunks[hk{gk.ws, gk.repo, f}] = h
			} else {
				whole[hk{gk.ws, gk.repo, f}] = true
			}
		}
	}

	type pk struct{ a, b, repo string }
	done := map[pk][]Conflict{} // a's result for the pair, mirrored for b
	for wsID, list := range cs {
		for i := range list {
			c := &list[i]
			other, ok := byRef[c.With]
			if prev, seen := done[pk{other.ID, wsID, c.Repo}]; ok && seen && len(prev) == 1 {
				c.SameLines, c.Ranges = prev[0].SameLines, prev[0].Ranges
				continue
			}
			da, okA := repoDiff(wsID, c.Repo)
			db, okB := repoDiff(other.ID, c.Repo)
			c.SameLines, c.Ranges = nil, nil
			for n, f := range c.Files {
				if !ok || !okA || !okB || n >= maxRangeFiles || !basesAgree(da.Path, da.MergeBase, db.MergeBase, f) {
					c.SameLines = append(c.SameLines, f)
					continue
				}
				ka, kb := hk{wsID, c.Repo, f}, hk{other.ID, c.Repo, f}
				if whole[ka] || whole[kb] {
					c.SameLines = append(c.SameLines, f)
					continue
				}
				if r := clashes(hunks[ka], hunks[kb]); len(r) > 0 {
					c.SameLines = append(c.SameLines, f)
					if c.Ranges == nil {
						c.Ranges = map[string][]LineRange{}
					}
					c.Ranges[f] = r
				}
			}
			if ok {
				done[pk{wsID, other.ID, c.Repo}] = []Conflict{*c}
			}
		}
	}
}

// splitDiffByFile splits a whole-tree `git diff -U0` into the base-side
// hunks of each of the given paths. A file's section starts at its
// "diff --git" header, matched whole against the paths asked for (so a path
// holding a space or " b/" stays its own, and the diff runs with
// core.quotePath=false so names stay raw); the hunks belong to the section
// they follow. A path whose section is missing has no entry: its header
// did not match (a name git quotes anyway) or the diff did not show it.
func splitDiffByFile(out string, paths []string) map[string][]hunk {
	byHeader := make(map[string]string, len(paths))
	for _, p := range paths {
		byHeader["diff --git a/"+p+" b/"+p] = p
	}
	res := map[string][]hunk{}
	var section strings.Builder
	cur := ""
	flush := func() {
		if cur != "" {
			res[cur] = parseHunks(section.String())
		}
		section.Reset()
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "diff --git ") {
			flush()
			cur = byHeader[l] // "" for a path not asked for: its hunks are dropped
			continue
		}
		section.WriteString(l)
		section.WriteByte('\n')
	}
	flush()
	return res
}

// hunk is the base side of a change as git's merge sees it: lines
// [start, end) counted from 0; an insertion has start == end, at the gap
// before line start.
type hunk struct{ start, end int }

// parseHunks reads the base side of `git diff -U0` hunk headers
// ("@@ -a,b +c,d @@"): b lines from line a, or an insertion after line a
// when b is 0.
func parseHunks(diff string) []hunk {
	var out []hunk
	for _, l := range strings.Split(diff, "\n") {
		rest, ok := strings.CutPrefix(l, "@@ -")
		if !ok {
			continue
		}
		spec, _, _ := strings.Cut(rest, " ")
		a, b := spec, "1"
		if x, y, ok := strings.Cut(spec, ","); ok {
			a, b = x, y
		}
		start, err1 := strconv.Atoi(a)
		n, err2 := strconv.Atoi(b)
		if err1 != nil || err2 != nil || start < 0 || n < 0 {
			continue
		}
		if n > 0 {
			start-- // a changed run starts at line a; an insertion goes after it
		}
		out = append(out, hunk{start, start + n})
	}
	return out
}

// clashes returns where two sides' changes conflict as in git's merge:
// unless one ends strictly before the other starts (so touching changes
// conflict, two insertions into different gaps do not). Each clash is
// given as the base lines both changes span (1-based, inclusive; at
// least the line after an insertion), merged.
func clashes(a, b []hunk) []LineRange {
	var out []LineRange
	for _, x := range a {
		for _, y := range b {
			if x.end < y.start || y.end < x.start {
				continue
			}
			from, to := min(x.start, y.start)+1, max(x.end, y.end)
			out = append(out, LineRange{from, max(from, to)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].From < out[j].From })
	var merged []LineRange
	for _, r := range out {
		if n := len(merged); n > 0 && r.From <= merged[n-1].To+1 {
			merged[n-1].To = max(merged[n-1].To, r.To)
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// Conflicts finds files changed in more than one of the given workspaces of
// a project (same repo, same path), from each workspace's Diff (keyed by
// workspace id). Files Diff marked as copy_files are ignored: every
// worktree has its own copy of them. The result is keyed by workspace id.
func Conflicts(wss []store.Workspace, diffs map[string][]RepoDiff) map[string][]Conflict {
	type key struct{ repo, file string }
	changed := map[string]map[key]bool{}
	paths := map[string]map[string]string{} // workspace id → repo → path
	for _, w := range wss {
		set := map[key]bool{}
		paths[w.ID] = map[string]string{}
		for _, d := range diffs[w.ID] {
			paths[w.ID][d.Repo] = d.Path
			for _, f := range d.Files {
				if !slices.Contains(d.CopyFiles, f) {
					set[key{d.Repo, f}] = true
				}
			}
			// A rename touches its old path too: an edit of that path in
			// another workspace collides with it.
			for _, f := range d.Numstat {
				if f.OldPath != "" {
					set[key{d.Repo, f.OldPath}] = true
				}
			}
		}
		changed[w.ID] = set
	}
	out := map[string][]Conflict{}
	for i, a := range wss {
		for j, b := range wss {
			if i == j || a.ProjectID != b.ProjectID {
				continue
			}
			byRepo := map[string][]string{}
			for k := range changed[a.ID] {
				// Workspaces in the same folder (main and direct ones)
				// see the same changes: no overlap between them.
				if pa := paths[a.ID][k.repo]; changed[b.ID][k] && (pa == "" || pa != paths[b.ID][k.repo]) {
					byRepo[k.repo] = append(byRepo[k.repo], k.file)
				}
			}
			repos := make([]string, 0, len(byRepo))
			for r := range byRepo {
				repos = append(repos, r)
			}
			sort.Strings(repos)
			for _, r := range repos {
				files := byRepo[r]
				sort.Strings(files)
				out[a.ID] = append(out[a.ID], Conflict{With: b.Ref(), Repo: r, Files: files})
			}
		}
	}
	return out
}

// matchesAny reports whether a repo-relative path matches one of the
// copy_files patterns (a glob, or a directory prefix).
func matchesAny(file string, patterns []string) bool {
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, file); ok {
			return true
		}
		if strings.HasPrefix(file, strings.TrimSuffix(p, "/")+"/") {
			return true
		}
	}
	return false
}

// ---- cleanup ----

// Merged reports whether work was committed on the worktree branch and has
// landed in its base (locally or in origin's copy of it).
func Merged(r store.WorkspaceRepo) bool {
	if r.Branch == "" || r.Base == "" {
		return false
	}
	if !HasOwnCommits(r) {
		return false // nothing was ever committed: not "merged", just empty
	}
	return Landed(r, "")
}

// Landed reports whether deleting the workspace branch loses no commit: its
// tip is contained in base, in origin's base, or in mergedHead (the head of
// a merged pull request, which covers squash merges). This is the one check
// that guards every branch deletion; it does not rely on the reflog, which
// git expires. Any doubt (git error) means not landed.
func Landed(r store.WorkspaceRepo, mergedHead string) bool {
	return LandedBy(r, mergedHead) != ""
}

// LandedBy is Landed with the reason: "base", "origin" (origin/<base>),
// "pr" (the merged pull request's head), "gone" (the branch no longer
// exists, so there is nothing to lose), or "" when not landed.
func LandedBy(r store.WorkspaceRepo, mergedHead string) string {
	if r.Branch == "" {
		return ""
	}
	switch err := git(r.Path, "show-ref", "--verify", "--quiet", tip(r)); {
	case exitCode(err) == 1:
		return "gone"
	case err != nil:
		return ""
	}
	type target struct{ ref, by string }
	var into []target
	if r.Base != "" {
		into = append(into, target{r.Base, "base"}, target{"origin/" + r.Base, "origin"})
	}
	if mergedHead != "" {
		into = append(into, target{mergedHead, "pr"})
	}
	for _, c := range into {
		if git(r.Path, "merge-base", "--is-ancestor", tip(r), c.ref) == nil {
			return c.by
		}
	}
	return ""
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// HasOwnCommits reports whether anything was ever committed on the worktree
// branch. "0 commits ahead of base" alone cannot tell an untouched branch
// from a merged one, so this looks at the branch's reflog: its first entry
// is the creation, every further one a commit, merge or reset on it. It only
// classifies (for prune's reason); git may expire the reflog, so deleting a
// branch is guarded by Landed, never by this.
func HasOwnCommits(r store.WorkspaceRepo) bool {
	if r.Branch == "" {
		return false
	}
	o, err := gitOut(r.Path, "reflog", "show", "--format=%gs", "refs/heads/"+r.Branch, "--")
	if err != nil {
		return true // no reflog: assume work happened (safe side for cleanup)
	}
	return len(lines(o)) > 1
}

// PruneStale removes git's records of worktrees whose directories are gone.
func PruneStale(repoPath string) error { return git(repoPath, "worktree", "prune") }

// OrphanDirs lists workspace directories under worktrees/ that belong to no
// active workspace (left over from crashes or manual deletions).
func (m *Manager) OrphanDirs(active []store.Workspace) []string {
	known := map[string]bool{}
	for _, w := range active {
		known[m.Layout.WorkspaceDir(w.ProjectID, w.Name)] = true
	}
	var out []string
	projects, _ := os.ReadDir(m.Layout.Worktrees())
	for _, p := range projects {
		if !p.IsDir() {
			continue
		}
		wss, _ := os.ReadDir(filepath.Join(m.Layout.Worktrees(), p.Name()))
		for _, w := range wss {
			dir := filepath.Join(m.Layout.Worktrees(), p.Name(), w.Name())
			if w.IsDir() && !known[dir] {
				out = append(out, dir)
			}
		}
	}
	sort.Strings(out)
	return out
}
