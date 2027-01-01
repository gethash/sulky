package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

func TestCommitPushConflictsMerged(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	os.WriteFile(filepath.Join(site, "index.html"), []byte("v1\n"), 0o644)
	run(t, site, "add", ".")
	run(t, site, "commit", "-qm", "index")
	bare := filepath.Join(tmp, "origin.git")
	run(t, tmp, "init", "-q", "--bare", bare)
	run(t, site, "remote", "add", "origin", bare)
	os.WriteFile(filepath.Join(site, ".env"), []byte("SECRET=1\n"), 0o600) // deliberately NOT gitignored

	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "site", Path: site}}}}})
	a, err := m.Create("p", "a", CreateOptions{CopyFiles: []string{".env"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := m.Create("p", "b", CreateOptions{CopyFiles: []string{".env"}})
	ra := a.Repos[0]

	// Nothing to commit yet except the copied .env, which is excluded.
	res, err := Commit(a, "nothing", nil, []string{".env"})
	if err != nil || res[0].Commit != "" || !strings.Contains(res[0].Skipped, "excluded") {
		t.Fatalf("only .env: %+v %v", res, err)
	}

	os.WriteFile(filepath.Join(a.Path, "index.html"), []byte("v2 from a\n"), 0o644)
	os.WriteFile(filepath.Join(a.Path, "new.txt"), []byte("n\n"), 0o644)
	os.WriteFile(filepath.Join(b.Path, "index.html"), []byte("v2 from b\n"), 0o644)

	// Conflicts: both changed index.html.
	diffs := map[string][]RepoDiff{}
	for _, w := range []store.Workspace{a, b} {
		diffs[w.ID] = Diff(w, DiffOptions{CopyFiles: []string{".env"}})
	}
	cs := Conflicts([]store.Workspace{a, b}, diffs)
	da := diffs[a.ID][0]
	if strings.Join(da.CopyFiles, ",") != ".env" {
		t.Fatalf("copy_files not marked: %+v", da)
	}
	stats := map[string]FileStat{}
	for _, f := range da.Numstat {
		stats[f.Path] = f
	}
	if f := stats["index.html"]; f.Added != 1 || f.Deleted != 1 || f.Status != "M" {
		t.Fatalf("numstat index.html: %+v", da.Numstat)
	}
	if f := stats["new.txt"]; f.Added != 1 || f.Deleted != 0 || f.Status != "A" {
		t.Fatalf("numstat new.txt (untracked): %+v", da.Numstat)
	}
	pre, err := CommitPreview(a, []string{".env"})
	if err != nil || len(pre) != 1 || strings.Join(pre[0].Files, ",") != "index.html,new.txt" || strings.Join(pre[0].Excluded, ",") != ".env" || pre[0].Skipped != "" {
		t.Fatalf("preview: %+v %v", pre, err)
	}
	if st := run(t, a.Path, "diff", "--cached", "--name-only"); st != "" {
		t.Fatalf("the preview staged files: %q", st)
	}
	if len(cs[a.ID]) != 1 || cs[a.ID][0].With != "p/b" || strings.Join(cs[a.ID][0].Files, ",") != "index.html" {
		t.Fatalf("conflicts a: %+v", cs)
	}
	if len(cs[b.ID]) != 1 || cs[b.ID][0].With != "p/a" {
		t.Fatalf("conflicts b: %+v", cs)
	}
	ConflictLines([]store.Workspace{a, b}, diffs, cs)
	if c := cs[a.ID][0]; strings.Join(c.SameLines, ",") != "index.html" || len(c.Ranges["index.html"]) != 1 || c.Ranges["index.html"][0] != (LineRange{1, 1}) {
		t.Fatalf("same lines: %+v", c)
	}

	trailer := "Assisted-by: Claude Opus 5.5"
	res, err = Commit(a, "Change index", []string{trailer}, []string{".env"})
	if err != nil || res[0].Commit == "" || strings.Join(res[0].Files, ",") != "index.html,new.txt" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	msg := run(t, a.Path, "log", "-1", "--format=%B")
	if !strings.HasPrefix(msg, "Change index\n\nAssisted-by: Claude Opus 5.5") || strings.Contains(msg, "Co-Authored-By") {
		t.Fatalf("message %q", msg)
	}
	if tracked := run(t, a.Path, "ls-files"); strings.Contains(tracked, ".env") {
		t.Fatal(".env was committed")
	}
	if n, err := Ahead(ra); err != nil || n != 1 {
		t.Fatalf("ahead %d %v", n, err)
	}
	if strings.Join(res[0].Excluded, ",") != ".env" {
		t.Fatalf("excluded not reported: %+v", res[0])
	}
	// committed on the branch vs. still uncommitted: only the latter is marked
	os.WriteFile(filepath.Join(a.Path, "new.txt"), []byte("n\nmore\n"), 0o644)
	os.WriteFile(filepath.Join(a.Path, "later.txt"), []byte("l\n"), 0o644)
	unc := map[string]bool{}
	for _, f := range Diff(a, DiffOptions{CopyFiles: []string{".env"}, Uncommitted: true})[0].Numstat {
		unc[f.Path] = f.Uncommitted
	}
	if unc["index.html"] || !unc["new.txt"] || !unc["later.txt"] || !unc[".env"] {
		t.Fatalf("uncommitted: %v", unc)
	}
	run(t, a.Path, "checkout", "--", "new.txt")
	os.Remove(filepath.Join(a.Path, "later.txt"))
	// origin/<base> one commit further than the local base
	newer := strings.TrimSpace(run(t, site, "commit-tree", ra.Base+"^{tree}", "-p", ra.Base, "-m", "upstream"))
	run(t, site, "update-ref", "refs/remotes/origin/"+ra.Base, newer)
	if d := Diff(a, DiffOptions{})[0]; d.Ahead != 1 || d.Behind != 0 || d.BehindOrigin != 1 {
		t.Fatalf("position: ahead %d behind %d behind origin %d", d.Ahead, d.Behind, d.BehindOrigin)
	}
	run(t, site, "update-ref", "-d", "refs/remotes/origin/"+ra.Base)
	if subj := CommitSubjects(ra); len(subj) != 1 || subj[0] != "Change index" {
		t.Fatalf("subjects %v", subj)
	}
	if Merged(ra) {
		t.Fatal("not merged yet")
	}
	if err := Push(ra); err != nil {
		t.Fatal(err)
	}
	if out := run(t, bare, "for-each-ref", "--format=%(refname)"); strings.TrimSpace(out) != "refs/heads/sulky/a" {
		t.Fatalf("pushed branch missing: %q", out)
	}
	if url, _ := RemoteURL(ra); url != bare {
		t.Fatal(url)
	}
	// Land the branch in base → merged.
	run(t, site, "merge", "-q", "--ff-only", "sulky/a")
	if !Merged(ra) {
		t.Fatal("merged branch not detected")
	}
	// Orphans: a directory under worktrees/ without workspace.
	os.MkdirAll(filepath.Join(layout.Worktrees(), "p", "ghost"), 0o755)
	wss, _ := st.Workspaces("")
	if o := m.OrphanDirs(wss); len(o) != 1 || !strings.HasSuffix(o[0], "/p/ghost") {
		t.Fatalf("orphans %v", o)
	}
}

// Hunks and clashes as git's merge sees them: changes conflict unless one
// ends strictly before the other starts, so touching lines conflict and
// two insertions into different gaps do not.
func TestConflictRanges(t *testing.T) {
	t.Parallel()
	h := parseHunks("diff --git a/f b/f\n@@ -3,2 +3,4 @@ x\n-a\n@@ -10,0 +12,2 @@\n+b\n@@ -20 +22 @@\n@@ -0,0 +1 @@\n")
	if want := []hunk{{2, 4}, {10, 10}, {19, 20}, {0, 0}}; !slices.Equal(h, want) {
		t.Fatalf("hunks %v, want %v", h, want)
	}
	for name, c := range map[string]struct {
		a, b []hunk
		want []LineRange
	}{
		"lines 3-4 and line 5":             {[]hunk{{2, 4}}, []hunk{{4, 5}}, []LineRange{{3, 5}}},
		"line 3 and line 4":                {[]hunk{{2, 3}}, []hunk{{3, 4}}, []LineRange{{3, 4}}},
		"the same line":                    {[]hunk{{4, 5}}, []hunk{{4, 5}}, []LineRange{{5, 5}}},
		"insertions after 3 and after 4":   {[]hunk{{3, 3}}, []hunk{{4, 4}}, nil},
		"insertion after 3, line 4 edited": {[]hunk{{3, 3}}, []hunk{{3, 4}}, []LineRange{{4, 4}}},
		"far apart":                        {[]hunk{{0, 2}}, []hunk{{5, 7}}, nil},
		"merged":                           {[]hunk{{0, 3}, {2, 6}}, []hunk{{0, 9}}, []LineRange{{1, 9}}},
	} {
		if got := clashes(c.a, c.b); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestHasOwnCommits(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	wt := filepath.Join(tmp, "wt")
	run(t, repo, "worktree", "add", "-q", "-b", "sulky/x", wt, "trunk")
	r := store.WorkspaceRepo{RepoID: "p/r", Path: wt, Branch: "sulky/x", Base: "trunk", IsWorktree: true}
	if HasOwnCommits(r) || Merged(r) {
		t.Fatal("fresh branch has no own commits and is not merged")
	}
	run(t, wt, "commit", "-q", "--allow-empty", "-m", "work")
	if !HasOwnCommits(r) || Merged(r) {
		t.Fatal("committed but not merged")
	}
	run(t, repo, "merge", "-q", "--ff-only", "sulky/x")
	if !Merged(r) {
		t.Fatal("merged")
	}
}

// worktreeRepo creates repo with a worktree on sulky/x and returns both.
func worktreeRepo(t *testing.T) (repo string, r store.WorkspaceRepo) {
	t.Helper()
	tmp := t.TempDir()
	repo = filepath.Join(tmp, "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	wt := filepath.Join(tmp, "wt")
	run(t, repo, "worktree", "add", "-q", "-b", "sulky/x", wt, "trunk")
	return repo, store.WorkspaceRepo{RepoID: "p/r", Path: wt, Branch: "sulky/x", Base: "trunk", IsWorktree: true}
}

// Merged must look at the sulky branch, not at whatever the worktree has
// checked out: a detached HEAD on base says nothing about the branch.
func TestMergedLooksAtTheBranch(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	run(t, r.Path, "commit", "-q", "--allow-empty", "-m", "work")
	run(t, r.Path, "checkout", "-q", "--detach", "trunk")
	if Merged(r) || Landed(r, "") {
		t.Fatal("unmerged branch reported as merged because HEAD is on base")
	}
	if n, err := Ahead(r); err != nil || n != 1 {
		t.Fatalf("ahead must count the branch: %d %v", n, err)
	}
}

// Landed decides whether deleting the branch can lose commits: only when
// its tip is in base or in the head of a merged pull request.
func TestLanded(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	if !Landed(r, "") {
		t.Fatal("untouched branch is contained in base")
	}
	run(t, r.Path, "commit", "-q", "--allow-empty", "-m", "work")
	head := strings.TrimSpace(run(t, r.Path, "rev-parse", "HEAD"))
	if Landed(r, "") {
		t.Fatal("branch with own commit is not landed")
	}
	if !Landed(r, head) {
		t.Fatal("branch equal to the merged PR head is landed (squash merge)")
	}
	run(t, r.Path, "commit", "-q", "--allow-empty", "-m", "after merge")
	if Landed(r, head) {
		t.Fatal("commits after the PR was merged must not count as landed")
	}
	// Without reflog the branch looks never committed; Landed must still
	// protect it.
	run(t, repo, "reflog", "expire", "--expire=now", "--all")
	if HasOwnCommits(r) {
		t.Log("reflog gone: branch classified as never committed (expected)")
	}
	if Landed(r, "") {
		t.Fatal("expired reflog must not make unmerged commits deletable")
	}
}

// A failing git status must count as dirty, never as clean: clean worktrees
// are removed with --force.
func TestDirtyOnGitError(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	os.WriteFile(filepath.Join(r.Path, "work.txt"), []byte("unsaved\n"), 0o644)
	os.WriteFile(filepath.Join(r.Path, ".git"), []byte("gitdir: /nonexistent\n"), 0o644)
	w := store.Workspace{Repos: []store.WorkspaceRepo{r}}
	if d := Dirty(w, nil); len(d) != 1 || !strings.Contains(d[0], "p/r") {
		t.Fatalf("git error must count as dirty: %v", d)
	}
}

func TestDirtyMatchesWholeCopyFilePaths(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	w := store.Workspace{Repos: []store.WorkspaceRepo{r}}
	copyFiles := []string{".env"}
	if err := os.WriteFile(filepath.Join(r.Path, ".env"), []byte("copied\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Dirty(w, copyFiles); len(got) != 0 {
		t.Fatalf("copied file counted as dirty: %v", got)
	}
	if err := os.WriteFile(filepath.Join(r.Path, "notes -> .env"), []byte("unsaved\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Dirty(w, copyFiles); !slices.Equal(got, []string{r.RepoID}) {
		t.Fatalf("ordinary file counted as a copy file: %v", got)
	}
}

// copy_files never end up in a commit, even if the agent staged them.
func TestCommitUnstagesCopyFiles(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	os.WriteFile(filepath.Join(r.Path, ".env"), []byte("SECRET=1\n"), 0o600)
	os.MkdirAll(filepath.Join(r.Path, "conf"), 0o755)
	os.WriteFile(filepath.Join(r.Path, "conf", "local.json"), []byte("{}"), 0o600)
	os.WriteFile(filepath.Join(r.Path, "app.go"), []byte("package app\n"), 0o644)
	run(t, r.Path, "add", "-f", ".env", "conf", "app.go")
	res, err := Commit(store.Workspace{Repos: []store.WorkspaceRepo{r}}, "app", nil, []string{".env", "conf"})
	if err != nil || res[0].Commit == "" || strings.Join(res[0].Files, ",") != "app.go" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	if tracked := run(t, r.Path, "ls-files"); strings.Contains(tracked, ".env") || strings.Contains(tracked, "conf/") {
		t.Fatalf("copy_files committed: %q", tracked)
	}
}

// A copy file that .gitignore lists as well, the usual .env: git add
// exits 1 for the exclude pathspec that names it, yet snapshot and commit
// go through, without it, and in a German locale too (not parallel: it
// sets LANG).
func TestIgnoredCopyFiles(t *testing.T) {
	_, r := worktreeRepo(t)
	w := store.Workspace{ID: "ws1", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	os.WriteFile(filepath.Join(r.Path, ".gitignore"), []byte(".env\n"), 0o644)
	os.WriteFile(filepath.Join(r.Path, ".env"), []byte("SECRET=1\n"), 0o600)
	os.WriteFile(filepath.Join(r.Path, "app.go"), []byte("package app\n"), 0o644)
	copyFiles := []string{".env"}
	t.Setenv("LANG", "de_DE.UTF-8")
	snap, err := Snapshot(w, "snap", copyFiles)
	if err != nil || snap[r.RepoID] == "" {
		t.Fatalf("snapshot: %v %v", snap, err)
	}
	if tree := run(t, r.Path, "ls-tree", "-r", "--name-only", snap[r.RepoID]); strings.Contains(tree, ".env\n") || !strings.Contains(tree, "app.go") {
		t.Fatalf("snapshot tree:\n%s", tree)
	}
	res, err := Commit(w, "app", nil, copyFiles)
	if err != nil || res[0].Commit == "" || strings.Join(res[0].Files, ",") != ".gitignore,app.go" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	if tracked := run(t, r.Path, "ls-files"); strings.Contains(tracked, ".env\n") {
		t.Fatalf(".env committed: %q", tracked)
	}
}

// Archive with DeleteBranch refuses branches with unmerged commits unless
// forced, and checks before it removes anything.
func TestArchiveKeepsUnmergedBranch(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "site", Path: site}}}}})
	w, err := m.Create("p", "a", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	run(t, w.Path, "commit", "-q", "--allow-empty", "-m", "work")
	err = m.Archive(w, ArchiveOptions{DeleteBranch: true})
	if err == nil || !strings.Contains(err.Error(), "not merged") {
		t.Fatalf("archive with unmerged branch: %v", err)
	}
	if _, err := os.Stat(w.Path); err != nil {
		t.Fatal("worktree removed although the archive was refused")
	}
	if err := m.Archive(w, ArchiveOptions{DeleteBranch: true, Force: true}); err != nil {
		t.Fatalf("forced archive: %v", err)
	}
	if out := run(t, site, "branch", "--list", "sulky/a"); out != "" {
		t.Fatal("forced archive must delete the branch")
	}
}

// The daemon reads worktrees in the background (status, diff, conflict
// check). Repo config an agent can write must not make that run code.
func TestBackgroundGitRunsNoRepoCode(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	marker := filepath.Join(t.TempDir(), "ran")
	hook := filepath.Join(t.TempDir(), "hook.sh")
	// Logs the call, then passes the content through, so it also works as
	// a clean or smudge filter.
	os.WriteFile(hook, []byte("#!/bin/sh\necho \"$0 $*\" >> "+marker+"\ncat\n"), 0o755)
	run(t, r.Path, "config", "core.fsmonitor", hook)
	run(t, r.Path, "config", "diff.external", hook)
	run(t, r.Path, "config", "diff.txt.textconv", hook)
	// Filter drivers: a required one, one whose name has dots, a process
	// filter, and one only in the worktree config.
	run(t, r.Path, "config", "filter.evil.clean", hook+" clean")
	run(t, r.Path, "config", "filter.evil.smudge", hook+" smudge")
	run(t, r.Path, "config", "filter.evil.required", "true")
	run(t, r.Path, "config", "filter.a.b.clean", hook+" dotted")
	run(t, r.Path, "config", "filter.proc.process", hook+" process")
	run(t, r.Path, "config", "extensions.worktreeConfig", "true")
	run(t, r.Path, "config", "--worktree", "filter.wt.clean", hook+" worktree")
	os.WriteFile(filepath.Join(r.Path, ".gitattributes"), []byte("*.txt diff=txt filter=evil\n*.md filter=a.b\n*.dat filter=proc\n*.wt filter=wt\n"), 0o644)
	run(t, r.Path, "add", ".gitattributes")
	run(t, r.Path, "commit", "-qm", "attrs")
	for _, f := range []string{"a.txt", "b.md", "c.dat", "d.wt"} {
		os.WriteFile(filepath.Join(r.Path, f), []byte("one\n"), 0o644)
	}
	run(t, r.Path, "add", "a.txt", "b.md", "c.dat", "d.wt")
	run(t, r.Path, "commit", "-qm", "a")
	// Same size, later mtime: git has to read the content to compare it.
	time.Sleep(10 * time.Millisecond)
	for _, f := range []string{"a.txt", "b.md", "c.dat", "d.wt"} {
		os.WriteFile(filepath.Join(r.Path, f), []byte("two\n"), 0o644)
	}
	os.WriteFile(filepath.Join(r.Path, "new.txt"), []byte("new\n"), 0o644)
	// A commit that looks signed: log and reflog would check it with
	// gpg.program.
	run(t, r.Path, "config", "log.showSignature", "true")
	run(t, r.Path, "config", "gpg.program", hook)
	head := strings.TrimSpace(run(t, r.Path, "rev-parse", "HEAD"))
	tree := strings.TrimSpace(run(t, r.Path, "rev-parse", "HEAD^{tree}"))
	signed := "tree " + tree + "\nparent " + head + "\nauthor t <t@t> 1 +0000\ncommitter t <t@t> 1 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n x\n -----END PGP SIGNATURE-----\n\nsigned\n"
	cmd := exec.Command("git", "-C", r.Path, "hash-object", "-t", "commit", "-w", "--stdin")
	cmd.Stdin = strings.NewReader(signed)
	sha, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	run(t, r.Path, "update-ref", "-m", "signed", "refs/heads/"+r.Branch, strings.TrimSpace(string(sha)))
	// Hooks an agent can write: in the main checkout's .git/hooks, and in
	// a core.hooksPath only the worktree's config names. A snapshot's add
	// into its own index runs post-index-change, its update-ref
	// reference-transaction, unless hooks are off.
	hooks := filepath.Join(t.TempDir(), "hooks")
	os.MkdirAll(hooks, 0o755)
	for _, name := range []string{"post-index-change", "reference-transaction", "post-checkout", "pre-commit", "post-commit", "post-rewrite", "post-merge", "pre-auto-gc"} {
		for where, dir := range map[string]string{"common": filepath.Join(repo, ".git", "hooks"), "hooksPath": hooks} {
			os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho \""+where+" $0 $*\" >> "+marker+"\ncat >/dev/null\n"), 0o755)
		}
	}
	run(t, r.Path, "config", "--worktree", "core.hooksPath", hooks)
	os.Remove(marker) // the commits above used the hooks

	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	if d := Diff(w, DiffOptions{Patch: true, CopyFiles: []string{".env"}, Uncommitted: true}); len(d) != 1 || !strings.Contains(d[0].Patch, "+two") || !strings.Contains(d[0].Patch, "+new") {
		t.Fatalf("diff: %+v", d)
	}
	// The main workspace under the same config: compared with HEAD, its
	// marks come without git status.
	os.WriteFile(filepath.Join(repo, "main.txt"), []byte("main\n"), 0o644)
	main := store.Workspace{ID: "m", ProjectID: "p", Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: repo, Base: "trunk"}}}
	if d := Diff(main, DiffOptions{Patch: true, CopyFiles: []string{".env"}, Uncommitted: true}); len(d) != 1 || len(d[0].Numstat) != 1 || !d[0].Numstat[0].Uncommitted {
		t.Fatalf("diff of the main workspace: %+v", d)
	}
	Commits(r, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if !HasCommits(r.Path) {
		t.Fatal("HasCommits")
	}
	if _, err := emptyTree(r.Path); err != nil {
		t.Fatal(err)
	}
	if got := Dirty(w, nil); len(got) != 1 {
		t.Fatalf("dirty: %v", got)
	}
	if _, err := CommitPreview(w, []string{".env"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Files(r, "", true); err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(string(sha))
	if got, err := SnapshotFiles(t.Context(), r, commit, ""); err != nil || len(got.Entries) == 0 {
		t.Fatalf("snapshot files: %+v %v", got, err)
	}
	f, err := SnapshotFile(t.Context(), r, commit, "a.txt", 0)
	if err != nil || f.Text != "one\n" {
		t.Fatalf("snapshot file: %+v %v", f, err)
	}
	if ix, err := SnapshotIndex(t.Context(), w, map[string]string{r.RepoID: commit}); err != nil || len(ix.Search(SearchOptions{Query: "a.txt"})) != 1 {
		t.Fatalf("snapshot index: %v", err)
	}
	if got := SnapshotFileTurns(t.Context(), r, commit, f, map[string]TurnRef{head: {Seq: 1}}); len(got) != 1 {
		t.Fatalf("snapshot blame: %+v", got)
	}
	// the lines both of two workspaces change (here: the same diff twice)
	// (through a link: workspaces in the very same folder never overlap)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(r.Path, link); err != nil {
		t.Fatal(err)
	}
	r2 := r
	r2.Path = link
	w2 := store.Workspace{ID: "w2", ProjectID: "p", Name: "x", Repos: []store.WorkspaceRepo{r2}}
	diffs := map[string][]RepoDiff{"w": Diff(w, DiffOptions{NoStat: true}), "w2": Diff(w2, DiffOptions{NoStat: true})}
	for _, d := range diffs {
		for i := range d[0].Numstat {
			if d[0].Numstat[i].Path == "a.txt" {
				d[0].Numstat[i].Status = "M" // added since the base; as an edit its lines are read
			}
		}
	}
	cs := Conflicts([]store.Workspace{w, w2}, diffs)
	ConflictLines([]store.Workspace{w, w2}, diffs, cs)
	if len(cs["w"]) != 1 || !slices.Contains(cs["w"][0].SameLines, "a.txt") || len(cs["w"][0].Ranges["a.txt"]) != 1 {
		t.Fatalf("conflict lines: %+v", cs["w"])
	}
	Ahead(r)
	IsAncestor(r.Path, head, strings.TrimSpace(string(sha))) // the forge's tips against the local ones
	RemoteURL(r)                                             // the forge of every repo in status
	// project.branches and the branch a folder has checked out
	if bs, err := Branches(repo, "trunk", 0); err != nil || len(bs) == 0 {
		t.Fatalf("branches: %+v %v", bs, err)
	}
	if held := CheckedOut(repo); held[r.Branch] == "" {
		t.Fatalf("checked out: %v", held)
	}
	CurrentBranch(r.Path)
	if rc := BranchCommits(r); rc.Error != "" || len(rc.Commits) < 2 || len(rc.Commits[1].Files) == 0 {
		t.Fatalf("branch commits: %+v", rc)
	}
	if _, _, err := CommitParent(r, strings.TrimSpace(run(t, r.Path, "rev-parse", "HEAD"))); err != nil {
		t.Fatal(err)
	}
	if s := CommitSubjects(r); len(s) == 0 {
		t.Fatal("no commit subjects")
	}
	// The log, in every scope, and a file's history: the signed commit
	// above is in the walk, the filters and the signature check must stay off.
	for _, scope := range []LogScope{LogBranch, LogBase, LogAll} {
		if l := Log(t.Context(), r, LogOpts{Scope: scope}); l.Error != "" || len(l.Commits) == 0 {
			t.Fatalf("log %s: %+v", scope, l)
		}
	}
	if fl := FileLog(t.Context(), r, "a.txt", "", 0); fl.Error != "" || len(fl.Entries) == 0 {
		t.Fatalf("file log: %+v", fl)
	}
	_ = Incoming(t.Context(), r) // what the base gained: a log of the same kind
	_ = RefPaths(r)
	if !HasOwnCommits(r) {
		t.Fatal("own commits not seen")
	}
	// Snapshots and their provenance: no filter, no signing through
	// gpg.program for the snapshot commits.
	run(t, r.Path, "config", "commit.gpgSign", "true")
	if _, err := Snapshot(w, "snap", []string{".env"}); err != nil {
		t.Fatal(err)
	}
	if d := Diff(w, DiffOptions{Patch: true, TurnOf: map[string]TurnRef{}}); len(d) != 1 || len(d[0].Hunks) == 0 {
		t.Fatalf("diff with provenance: %+v", d)
	}
	// What the branch committed, its provenance from HEAD's blobs.
	if d := Diff(w, DiffOptions{Patch: true, Committed: true, TurnOf: map[string]TurnRef{}}); len(d) != 1 || len(d[0].Hunks) == 0 || len(d[0].Untracked) != 0 {
		t.Fatalf("committed diff with provenance: %+v", d)
	}
	// The file search, grep, line turns and what lies in an ignored folder.
	if ix, err := BuildIndex(w, []string{".env"}); err != nil || len(ix.Search(SearchOptions{Query: "a.txt"})) == 0 {
		t.Fatalf("file index: %v", err)
	}
	if hits, _, err := Grep(w, w.Repos, GrepOptions{Query: "two"}); err != nil || len(hits) == 0 {
		t.Fatalf("grep: %+v %v", hits, err)
	}
	snaps, _ := Snapshot(w, "snap", nil)
	FileTurns(w.ID, r, "a.txt", map[string]TurnRef{snaps[r.RepoID]: {Seq: 1}})
	// The pictures around a shell command: status, and the files HEAD's
	// move changed.
	ts, err := ReadTreeState(r, nil)
	if err != nil || len(ts.Files) == 0 {
		t.Fatalf("tree state: %+v %v", ts, err)
	}
	moved := ts
	moved.Head = head
	if _, err := ReadTreeState(r, &moved); err != nil {
		t.Fatalf("tree state after HEAD moved: %v", err)
	}
	os.WriteFile(filepath.Join(r.Path, ".gitignore"), []byte("ign/\n"), 0o644)
	os.MkdirAll(filepath.Join(r.Path, "ign"), 0o755)
	os.WriteFile(filepath.Join(r.Path, "ign", "x.txt"), []byte("x\n"), 0o644)
	if l, err := Files(r, "ign", true); err != nil || len(l.Entries) != 1 {
		t.Fatalf("inside an ignored folder: %+v %v", l, err)
	}
	// The history of an archived workspace, read in the repo folder: a
	// turn's diff between snapshots with its provenance, the branch's
	// commits and whether the branch is still there.
	os.WriteFile(filepath.Join(r.Path, "a.txt"), []byte("three\n"), 0o644)
	later, _ := Snapshot(w, "snap", nil)
	hist := AtRepos(w, []store.Repo{{ID: r.RepoID, Path: repo, IsGit: true}})
	if d := Diff(hist, DiffOptions{Patch: true, From: snaps, To: later, TurnOf: map[string]TurnRef{later[r.RepoID]: {Seq: 2}}}); len(d) != 1 || d[0].Path != repo ||
		!strings.Contains(d[0].Patch, "+three") || len(d[0].Hunks) == 0 || len(d[0].Untracked) != 0 {
		t.Fatalf("history diff: %+v", d)
	}
	if rc := ArchivedCommits(hist.Repos[0]); rc.Error != "" || rc.Note != "" || len(rc.Commits) < 2 {
		t.Fatalf("history commits: %+v", rc)
	}
	if s := BranchStateOf(hist.Repos[0]); s != BranchKept {
		t.Fatalf("branch state: %q", s)
	}
	// A snapshot of the main workspace: the hooks of .git/hooks.
	if _, err := Snapshot(main, "snap", nil); err != nil {
		t.Fatal(err)
	}
	// A download from a snapshot.
	var hashes HashCache
	if data, size, sum, err := SnapshotBlob(t.Context(), r, later[r.RepoID], "a.txt", 0, 64, &hashes); err != nil || string(data) != "three\n" || size != 6 || sum == "" {
		t.Fatalf("snapshot blob: %q %d %q %v", data, size, sum, err)
	}
	// A folder looked at before it is a project, and the facts of lists,
	// the activity view, prune and auto-archive reports.
	if info := Inspect(t.Context(), repo, 10); info.Err != "" || len(info.Branches) == 0 || !info.HasCommits {
		t.Fatalf("inspect: %+v", info)
	}
	if log, err := ActivityLog(r); err != nil || len(log) == 0 {
		t.Fatalf("no activity log: %v", err)
	}
	if _, err := ActivityLog(store.WorkspaceRepo{RepoID: r.RepoID, Path: t.TempDir(), Branch: r.Branch, Base: r.Base}); err == nil {
		t.Fatal("a log that git could not read is no error")
	}
	if _, _, ok := ActivityRange(r); !ok {
		t.Fatal("no activity range")
	}
	OriginHead(repo)
	DefaultBranch(repo)
	if LastCommitAt(repo) == 0 {
		t.Fatal("no last commit time")
	}
	Pushed(r)
	Merged(r)
	LandedBy(r, head)
	Heads(w)
	if _, _, err := CommitAgainst(r, strings.TrimSpace(string(sha)), "base"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("repo config ran code during background reads:\n%s", b)
	}

	// The control: git's own ref writes run both sets of hooks, so the
	// check above can fail.
	run(t, r.Path, "update-ref", "refs/control/wt", "HEAD")
	run(t, repo, "update-ref", "refs/control/main", "HEAD")
	if b, _ := os.ReadFile(marker); !strings.Contains(string(b), "common ") || !strings.Contains(string(b), "hooksPath ") {
		t.Fatalf("the control did not run both sets of hooks: the hook check proves nothing:\n%s", b)
	}
}

// A submodule has its own config; reading inside it would run its
// filters. Background reads stay out, and a checked-out submodule makes the
// worktree count as changed, so archive does not remove it unasked.
func TestBackgroundGitSkipsSubmodules(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	sub := filepath.Join(t.TempDir(), "sub")
	os.MkdirAll(sub, 0o755)
	gitInit(t, sub)
	os.WriteFile(filepath.Join(sub, ".gitattributes"), []byte("*.txt filter=subf\n"), 0o644)
	os.WriteFile(filepath.Join(sub, "s.txt"), []byte("one\n"), 0o644)
	run(t, sub, "add", ".")
	run(t, sub, "commit", "-qm", "s")
	run(t, r.Path, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "mod")
	run(t, r.Path, "commit", "-qm", "submodule")

	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	if got := Dirty(w, nil); len(got) != 1 || !strings.Contains(got[0], "submodule mod") {
		t.Fatalf("a checked-out submodule must count as changed: %v", got)
	}

	marker := filepath.Join(t.TempDir(), "ran")
	hook := filepath.Join(t.TempDir(), "hook.sh")
	os.WriteFile(hook, []byte("#!/bin/sh\necho \"$0 $*\" >> "+marker+"\ncat\n"), 0o755)
	mod := filepath.Join(r.Path, "mod")
	run(t, mod, "config", "filter.subf.clean", hook)
	run(t, mod, "config", "core.fsmonitor", hook)
	modHooks := strings.TrimSpace(run(t, mod, "rev-parse", "--path-format=absolute", "--git-path", "hooks"))
	os.MkdirAll(modHooks, 0o755)
	for _, name := range []string{"post-index-change", "reference-transaction"} {
		os.WriteFile(filepath.Join(modHooks, name), []byte("#!/bin/sh\necho \"$0 $*\" >> "+marker+"\ncat >/dev/null\n"), 0o755)
	}
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(filepath.Join(mod, "s.txt"), []byte("two\n"), 0o644)
	os.Remove(marker)

	Diff(w, DiffOptions{Patch: true, CopyFiles: []string{".env"}})
	Dirty(w, nil)
	CommitPreview(w, []string{".env"})
	if l, err := Files(r, "", true); err != nil || !strings.Contains(fmt.Sprint(l.Entries), "mod") {
		t.Fatalf("files with a submodule: %+v %v", l, err)
	}
	Files(r, "mod", true)
	commits, err := Snapshot(w, "snap", nil)
	if err != nil {
		t.Fatalf("snapshot with a submodule: %v", err)
	}
	commit := commits[r.RepoID]
	if _, err := SnapshotFiles(t.Context(), r, commit, "mod"); err == nil {
		t.Fatal("snapshot directory went into the submodule")
	}
	if _, err := SnapshotFile(t.Context(), r, commit, "mod/s.txt", 0); err == nil {
		t.Fatal("snapshot preview went into the submodule")
	}
	if _, _, _, err := SnapshotBlob(t.Context(), r, commit, "mod/s.txt", 0, 64, &HashCache{}); err == nil {
		t.Fatal("snapshot download went into the submodule")
	}
	if _, _, _, err := SnapshotBlob(t.Context(), r, commit, "mod", 0, 64, &HashCache{}); err == nil {
		t.Fatal("snapshot download took the submodule itself")
	}
	if ix, err := SnapshotIndex(t.Context(), w, commits); err != nil || len(ix.Search(SearchOptions{Query: "s.txt"})) != 0 {
		t.Fatalf("snapshot index went into the submodule: %v", err)
	}

	Diff(w, DiffOptions{Patch: true, TurnOf: map[string]TurnRef{}})
	Diff(w, DiffOptions{Patch: true, Committed: true, TurnOf: map[string]TurnRef{}})
	if ix, err := BuildIndex(w, nil); err != nil || len(ix.Search(SearchOptions{Query: "s.txt"})) != 0 {
		t.Fatalf("the file index went into the submodule: %v", err)
	}
	if hits, _, err := Grep(w, w.Repos, GrepOptions{Query: "two"}); err != nil || len(hits) != 0 {
		t.Fatalf("grep went into the submodule: %+v %v", hits, err)
	}
	FileTurns(w.ID, r, "mod/s.txt", map[string]TurnRef{"x": {Seq: 1}})
	if ts, err := ReadTreeState(r, nil); err != nil || len(ts.Files) != 0 {
		t.Fatalf("the tree state went into the submodule: %+v %v", ts, err)
	}
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("a submodule's config ran code during background reads:\n%s", b)
	}
}

// copy_files must never write through a symlink that the checkout brings.
func TestCopyFilesStayInWorktree(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	outside := filepath.Join(tmp, "outside")
	os.MkdirAll(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "victim"), []byte("original\n"), 0o644)
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	os.Symlink(filepath.Join(outside, "victim"), filepath.Join(site, ".env"))
	os.Symlink(outside, filepath.Join(site, "conf"))
	run(t, site, "add", ".env", "conf")
	run(t, site, "commit", "-qm", "symlinks")
	// The person's local files in the main checkout.
	os.Remove(filepath.Join(site, ".env"))
	os.WriteFile(filepath.Join(site, ".env"), []byte("SECRET=1\n"), 0o600)
	wt := filepath.Join(tmp, "wt")
	run(t, site, "worktree", "add", "-q", "-b", "sulky/x", wt, "trunk")

	if err := copyFiles(site, wt, []string{".env"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "victim")); string(b) != "original\n" {
		t.Fatalf("copy wrote through the .env symlink: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(wt, ".env")); string(b) != "SECRET=1\n" {
		t.Fatalf("worktree .env: %q", b)
	}
	os.Remove(filepath.Join(site, "conf"))
	os.MkdirAll(filepath.Join(site, "conf"), 0o755)
	os.WriteFile(filepath.Join(site, "conf", "local.json"), []byte("{}"), 0o600)
	if err := copyFiles(site, wt, []string{"conf"}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("copy into a symlinked dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "local.json")); err == nil {
		t.Fatal("copy wrote through the conf symlink")
	}
}

// Fetch moves origin/<base> and nothing else: no local branch, no working
// tree, no hook (reference-transaction included), no submodule.
func TestFetch(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "sub")
	os.MkdirAll(sub, 0o755)
	gitInit(t, sub)
	run(t, sub, "config", "receive.denyCurrentBranch", "ignore")
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	run(t, site, "config", "protocol.file.allow", "always") // a fetch that recursed could reach the submodule
	run(t, site, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "mod")
	os.WriteFile(filepath.Join(site, "a.txt"), []byte("one\n"), 0o644)
	run(t, site, "add", ".")
	run(t, site, "commit", "-qm", "base")
	bare := filepath.Join(tmp, "origin.git")
	run(t, tmp, "init", "-q", "--bare", bare)
	run(t, site, "remote", "add", "origin", bare)
	run(t, site, "push", "-q", "origin", "trunk")
	wt := filepath.Join(tmp, "wt")
	run(t, site, "worktree", "add", "-q", "-b", "sulky/x", wt, "trunk")
	r := store.WorkspaceRepo{RepoID: "p/site", Path: wt, Branch: "sulky/x", Base: "trunk", IsWorktree: true}
	if err := Fetch(r); err != nil {
		t.Fatalf("first fetch: %v", err)
	}
	if got := strings.TrimSpace(run(t, site, "rev-parse", "origin/trunk")); got != strings.TrimSpace(run(t, site, "rev-parse", "trunk")) {
		t.Fatalf("origin/trunk after the first fetch: %s", got)
	}

	// Someone else pushes a commit that also moves the submodule.
	other := filepath.Join(tmp, "other")
	run(t, tmp, "-c", "protocol.file.allow=always", "clone", "-q", "--recurse-submodules", "-b", "trunk", bare, other)
	run(t, other, "config", "protocol.file.allow", "always")
	run(t, filepath.Join(other, "mod"), "commit", "-q", "--allow-empty", "-m", "sub work")
	run(t, filepath.Join(other, "mod"), "push", "-q", "origin", "HEAD:trunk")
	newSub := strings.TrimSpace(run(t, filepath.Join(other, "mod"), "rev-parse", "HEAD"))
	os.WriteFile(filepath.Join(other, "a.txt"), []byte("two\n"), 0o644)
	run(t, other, "add", ".")
	run(t, other, "commit", "-qm", "upstream")
	run(t, other, "push", "-q", "origin", "trunk")
	upstream := strings.TrimSpace(run(t, other, "rev-parse", "HEAD"))

	// The person's state: a dirty worktree, a branch with a commit, a
	// hook that would run on any ref change.
	os.WriteFile(filepath.Join(wt, "dirty.txt"), []byte("wip\n"), 0o644)
	run(t, wt, "commit", "-q", "--allow-empty", "-m", "mine")
	os.WriteFile(filepath.Join(wt, "a.txt"), []byte("edited\n"), 0o644)
	marker := filepath.Join(tmp, "hook-ran")
	hook := filepath.Join(site, ".git", "hooks", "reference-transaction")
	os.WriteFile(hook, []byte("#!/bin/sh\necho \"$@\" >> "+marker+"\n"), 0o755)
	state := func() string {
		return run(t, site, "for-each-ref", "refs/heads", "--format=%(refname) %(objectname)") + run(t, wt, "status", "--porcelain") +
			run(t, wt, "rev-parse", "HEAD") + run(t, wt, "ls-files", "-s")
	}
	// A configured refspec that writes into the local branches: the fetch
	// must not follow it.
	run(t, site, "config", "remote.origin.fetch", "+refs/heads/*:refs/heads/*")
	before := state()

	if err := Fetch(r); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got := strings.TrimSpace(run(t, site, "rev-parse", "origin/trunk")); got != upstream {
		t.Fatalf("origin/trunk = %s, want %s", got, upstream)
	}
	if after := state(); after != before {
		t.Fatalf("a fetch changed branches or the worktree:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if b, err := os.ReadFile(filepath.Join(wt, "a.txt")); err != nil || string(b) != "edited\n" {
		t.Fatalf("the working tree changed: %q %v", b, err)
	}
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("a hook ran during the fetch:\n%s", b)
	}
	if exec.Command("git", "-C", filepath.Join(site, "mod"), "cat-file", "-e", newSub+"^{commit}").Run() == nil {
		t.Fatal("the fetch went into the submodule")
	}

	run(t, site, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")

	// The controls: a plain git fetch does run the hook, and does fetch
	// the submodule's commit, so the checks above can fail.
	os.WriteFile(filepath.Join(other, "a.txt"), []byte("three\n"), 0o644)
	run(t, other, "commit", "-qam", "more")
	run(t, other, "push", "-q", "origin", "trunk")
	run(t, site, "fetch", "-q", "origin")
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("the control fetch did not run the hook: the hook check proves nothing")
	}
	run(t, site, "fetch", "-q", "--recurse-submodules=yes", "origin")
	if exec.Command("git", "-C", filepath.Join(site, "mod"), "cat-file", "-e", newSub+"^{commit}").Run() != nil {
		t.Fatal("the control fetch did not reach the submodule: the submodule check proves nothing")
	}

	// A repo without origin says so in a way callers can tell; a broken
	// origin is an error of its own.
	plain := filepath.Join(tmp, "plain")
	os.MkdirAll(plain, 0o755)
	gitInit(t, plain)
	if err := Fetch(store.WorkspaceRepo{RepoID: "p/plain", Path: plain}); !errors.Is(err, ErrNoOrigin) {
		t.Fatalf("fetch without origin: %v", err)
	}
	run(t, plain, "remote", "add", "origin", filepath.Join(tmp, "missing.git"))
	if err := Fetch(store.WorkspaceRepo{RepoID: "p/plain", Path: plain}); err == nil || errors.Is(err, ErrNoOrigin) || !strings.Contains(err.Error(), "git fetch") {
		t.Fatalf("fetch from a missing origin: %v", err)
	}
}

// A configured prune (fetch.prune, remote.origin.prune) must not make
// sulky's fetches delete a remote-tracking branch that is gone upstream.
func TestFetchNeverPrunes(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	bare := filepath.Join(tmp, "origin.git")
	run(t, tmp, "init", "-q", "--bare", bare)
	run(t, site, "remote", "add", "origin", bare)
	run(t, site, "tag", "v1")
	run(t, site, "push", "-q", "origin", "trunk", "trunk:refs/heads/gone", "v1")
	run(t, site, "fetch", "-q", "origin")
	run(t, site, "config", "fetch.prune", "true")
	run(t, site, "config", "fetch.pruneTags", "true")
	run(t, site, "config", "remote.origin.prune", "true")
	run(t, bare, "update-ref", "-d", "refs/heads/gone")
	run(t, bare, "update-ref", "-d", "refs/tags/v1")
	r := store.WorkspaceRepo{RepoID: "p/site", Path: site, Base: "trunk"}
	if err := Fetch(r); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"refs/remotes/origin/gone", "refs/tags/v1"} {
		if exec.Command("git", "-C", site, "rev-parse", "--verify", "--quiet", ref).Run() != nil {
			t.Errorf("%s was pruned", ref)
		}
	}
	// The control: git's own fetch under this config does prune.
	run(t, site, "fetch", "-q", "origin")
	if exec.Command("git", "-C", site, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/gone").Run() == nil {
		t.Fatal("the control fetch did not prune: the check above proves nothing")
	}
}

// A branch named "+trunk" is valid in git, and pushed as a bare name it
// is the refspec "+trunk": a forced push of trunk. Push must publish the
// branch "+trunk" itself and leave origin's trunk alone.
func TestPushNeverForcesPlusBranch(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	bare := filepath.Join(tmp, "origin.git")
	run(t, tmp, "init", "-q", "--bare", bare)
	run(t, site, "remote", "add", "origin", bare)
	run(t, site, "push", "-q", "origin", "trunk")
	pushed := strings.TrimSpace(run(t, bare, "rev-parse", "refs/heads/trunk"))
	run(t, site, "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
	run(t, site, "branch", "+trunk")
	plus := strings.TrimSpace(run(t, site, "rev-parse", "refs/heads/+trunk"))

	r := store.WorkspaceRepo{RepoID: "p/site", Path: site, Branch: "+trunk", Base: "trunk"}
	if err := Push(r); err != nil {
		t.Fatalf("push: %v", err)
	}
	if got := strings.TrimSpace(run(t, bare, "rev-parse", "refs/heads/trunk")); got != pushed {
		t.Fatalf("origin's trunk was force-updated to %s (was %s)", got, pushed)
	}
	if got := strings.TrimSpace(run(t, bare, "rev-parse", "refs/heads/+trunk")); got != plus {
		t.Fatalf("origin's +trunk = %s, want %s", got, plus)
	}
	if got := strings.TrimSpace(run(t, site, "config", "--get", "branch.+trunk.merge")); got != "refs/heads/+trunk" {
		t.Fatalf("upstream of +trunk: %q", got)
	}
}

// IsAncestor answers from commits alone, counts a commit the repository
// lacks as no, never lets a forge's text reach git as an option, and
// asks again for a missing commit once a fetch brought it.
func TestIsAncestor(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	first := strings.TrimSpace(run(t, site, "rev-parse", "HEAD"))
	run(t, site, "commit", "-q", "--allow-empty", "-m", "two")
	second := strings.TrimSpace(run(t, site, "rev-parse", "HEAD"))
	run(t, site, "checkout", "-q", "-b", "side", first)
	run(t, site, "commit", "-q", "--allow-empty", "-m", "side")
	side := strings.TrimSpace(run(t, site, "rev-parse", "HEAD"))
	if !IsAncestor(site, first, second) || !IsAncestor(site, second, second) || IsAncestor(site, second, first) || IsAncestor(site, side, second) {
		t.Fatal("ancestry of existing commits")
	}
	missing := strings.Repeat("ab", 20)
	if IsAncestor(site, missing, second) || IsAncestor(site, "--help", second) || IsAncestor(site, "", second) {
		t.Fatal("a commit the repository lacks, or no commit id, counted as an ancestor")
	}

	// The commit arrives (here: a fetch from a repository that has it).
	other := filepath.Join(tmp, "other")
	run(t, tmp, "clone", "-q", site, other)
	run(t, other, "checkout", "-q", "-b", "extra", second)
	run(t, other, "commit", "-q", "--allow-empty", "-m", "extra")
	extra := strings.TrimSpace(run(t, other, "rev-parse", "HEAD"))
	if IsAncestor(site, second, extra) {
		t.Fatal("a commit the repository lacks counted as a descendant")
	}
	run(t, site, "remote", "add", "origin", other)
	if err := Fetch(store.WorkspaceRepo{RepoID: "p/site", Path: site}); err != nil {
		t.Fatal(err)
	}
	if !IsAncestor(site, second, extra) {
		t.Fatal("the answer for a missing commit survived the fetch that brought it")
	}
}

// A remote that never answers must not hang a push (and with it the daemon).
func TestPushTimesOut(t *testing.T) {
	_, r := worktreeRepo(t)
	run(t, r.Path, "config", "protocol.ext.allow", "always")
	run(t, r.Path, "remote", "add", "origin", "ext::sleep 30")
	old := RemoteTimeout
	RemoteTimeout = 250 * time.Millisecond // the remote never answers: any bound is reached
	defer func() { RemoteTimeout = old }()
	start := time.Now()
	err := Push(r)
	if err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Fatalf("push to a hanging remote: %v", err)
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("push returned after %s", d)
	}
}

func TestParsers(t *testing.T) {
	t.Parallel()
	got := parseNumstat("3\t1\ta.go\x00-\t-\tlogo.png\x002\t0\t\x00old.txt\x00new.txt\x00")
	want := []FileStat{{Path: "a.go", Added: 3, Deleted: 1}, {Path: "logo.png", Binary: true}, {Path: "new.txt", Added: 2, OldPath: "old.txt"}}
	if !slices.Equal(got, want) {
		t.Fatalf("numstat: %+v", got)
	}
	// --raw before --numstat: letters and the old path of a rename
	got = parseNumstat(":000000 100644 0000000 bdc955b A\x00b.bin\x00:100644 000000 bca70f3 0000000 D\x00del.txt\x00:100644 100644 9405325 9405325 R100\x00x.txt\x00y.txt\x00-\t-\tb.bin\x000\t1\tdel.txt\x000\t0\t\x00x.txt\x00y.txt\x00")
	want = []FileStat{{Path: "b.bin", Binary: true, Status: "A"}, {Path: "del.txt", Deleted: 1, Status: "D"}, {Path: "y.txt", Status: "R", OldPath: "x.txt"}}
	if !slices.Equal(got, want) {
		t.Fatalf("raw numstat: %+v", got)
	}
	if got := parseStatus(" M a.go\x00R  new.txt\x00old.txt\x00?? dir/x\x00"); !slices.Equal(got, []string{"a.go", "new.txt", "dir/x"}) {
		t.Fatalf("status: %q", got)
	}
	dir := t.TempDir()
	for name, c := range map[string]struct {
		body string
		n    int
		bin  bool
	}{"two": {"a\nb\n", 2, false}, "open": {"a\nb", 2, false}, "empty": {"", 0, false}, "bin": {"a\x00b\n", 0, true}} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(c.body), 0o644)
		budget := int64(maxCount)
		if n, bin := countLines(p, &budget); n != c.n || bin != c.bin {
			t.Errorf("%s: %d %v", name, n, bin)
		}
	}
	os.Symlink("two", filepath.Join(dir, "link"))
	budget := int64(maxCount)
	if n, _ := countLines(filepath.Join(dir, "link"), &budget); n != 1 {
		t.Errorf("symlink: %d", n)
	}
}

// TestDiffUntrackedDetails: a NUL after the first 4 KiB still marks a file
// binary, and untracked paths that git would quote (non-ASCII) are counted.
func TestDiffUntrackedDetails(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	os.WriteFile(filepath.Join(repo, "old.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	run(t, repo, "add", "old.txt")
	run(t, repo, "commit", "-q", "-m", "old")
	run(t, r.Path, "merge", "-q", "--ff-only", "trunk")
	run(t, r.Path, "-c", "diff.renames=false", "mv", "old.txt", "new.txt")
	run(t, r.Path, "config", "diff.renames", "false") // -M must win over it
	late := append(bytes.Repeat([]byte("a"), 5000), 0)
	os.WriteFile(filepath.Join(r.Path, "late.bin"), late, 0o644)
	os.WriteFile(filepath.Join(r.Path, "grüße.txt"), []byte("eins\nzwei\n"), 0o644)
	d := Diff(store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}, DiffOptions{NoStat: true})
	stats := map[string]FileStat{}
	for _, f := range d[0].Numstat {
		stats[f.Path] = f
	}
	if !stats["late.bin"].Binary {
		t.Errorf("late NUL not seen: %+v", d[0].Numstat)
	}
	if f := stats["new.txt"]; f.Status != "R" || f.OldPath != "old.txt" {
		t.Errorf("rename: %+v", d[0].Numstat)
	}
	if stats["grüße.txt"].Added != 2 || stats["grüße.txt"].Status != "A" {
		t.Errorf("non-ASCII path: %+v", d[0].Numstat)
	}
	if d[0].Stat != "" {
		t.Errorf("NoStat: %q", d[0].Stat)
	}
	// An untracked file bigger than the patch can hold stays out of it,
	// whole: git would read it all; the small one is still there.
	os.WriteFile(filepath.Join(r.Path, "huge.txt"), bytes.Repeat([]byte("x\n"), MaxPatch/2+1), 0o644)
	d = Diff(store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}, DiffOptions{Patch: true})
	if !d[0].Truncated || strings.Contains(d[0].Patch, "huge.txt") || !strings.Contains(d[0].Patch, "+zwei") {
		t.Errorf("huge untracked file: truncated %v, %d bytes of patch", d[0].Truncated, len(d[0].Patch))
	}
}

// TestDiffPatchStable: the patch clients parse has a/ and b/ prefixes,
// unquoted names and renames, whatever the repo's config says.
func TestDiffPatchStable(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	os.WriteFile(filepath.Join(repo, "old.txt"), []byte("one\ntwo\nthree\nfour\n"), 0o644)
	run(t, repo, "add", "old.txt")
	run(t, repo, "commit", "-q", "-m", "old")
	run(t, r.Path, "merge", "-q", "--ff-only", "trunk")
	for _, kv := range [][2]string{{"diff.noprefix", "true"}, {"diff.mnemonicPrefix", "true"}, {"core.quotePath", "true"}, {"diff.renames", "false"}} {
		run(t, r.Path, "config", kv[0], kv[1])
	}
	run(t, r.Path, "mv", "old.txt", "new.txt")
	os.WriteFile(filepath.Join(r.Path, "café.txt"), []byte("x\n"), 0o644)
	run(t, r.Path, "add", "café.txt")
	d := Diff(store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}, DiffOptions{NoStat: true, Patch: true})
	p := d[0].Patch
	for _, want := range []string{"diff --git a/old.txt b/new.txt", "rename from old.txt", "+++ b/café.txt"} {
		if !strings.Contains(p, want) {
			t.Errorf("patch lacks %q:\n%s", want, p)
		}
	}
}

// FuzzGitParsers: git's -z output never makes the parsers panic, and every
// path they return comes from the input.
func FuzzGitParsers(f *testing.F) {
	f.Add("3\t1\ta.go\x00-\t-\tlogo.png\x002\t0\t\x00old.txt\x00new.txt\x00")
	f.Add(" M a.go\x00R  new.txt\x00old.txt\x00?? dir/x\x00")
	f.Add("\t\t\x00R\x00")
	f.Add(":100644 100644 9405325 9405325 R100\x00x.txt\x00y.txt\x000\t0\t\x00x.txt\x00y.txt\x00")
	f.Add(":\x00:R\x00")
	f.Add("\x01aaaa\x001\x00p q\x00merge\x00\n:000000 100644 0000000 13e7564 A\x00o.txt\x001\t0\to.txt\x00\x01bbbb\x002\x00p\x00empty\x00")
	f.Add("\x01\x00\x00\x00\x00\n:1 R\x00\x01x\x00-\t-\t\x00\x01\x00")
	f.Fuzz(func(t *testing.T, s string) {
		for _, c := range parseCommitLog(s) {
			for _, st := range c.Files {
				if !strings.Contains(s, st.Path) || !strings.Contains(s, st.OldPath) {
					t.Fatalf("commit log path %q (%q) not in input", st.Path, st.OldPath)
				}
			}
		}
		for _, st := range parseNumstat(s) {
			if !strings.Contains(s, st.Path) {
				t.Fatalf("numstat path %q not in input", st.Path)
			}
			if !strings.Contains(s, st.OldPath) {
				t.Fatalf("numstat old path %q not in input", st.OldPath)
			}
		}
		for _, p := range parseStatus(s) {
			if !strings.Contains(s, p) {
				t.Fatalf("status path %q not in input", p)
			}
		}
	})
}

// A rename in one workspace and an edit of the old path in another
// overlap.
func TestConflictsSeeRenames(t *testing.T) {
	t.Parallel()
	a := store.Workspace{ID: "a", ProjectID: "p", Name: "a"}
	b := store.Workspace{ID: "b", ProjectID: "p", Name: "b"}
	diffs := map[string][]RepoDiff{
		"a": {{Repo: "p/r", Files: []string{"new.go"}, Numstat: []FileStat{{Path: "new.go", Status: "R", OldPath: "old.go"}}}},
		"b": {{Repo: "p/r", Files: []string{"old.go"}, Numstat: []FileStat{{Path: "old.go", Status: "M"}}}},
	}
	cs := Conflicts([]store.Workspace{a, b}, diffs)
	if len(cs["a"]) != 1 || strings.Join(cs["a"][0].Files, ",") != "old.go" || len(cs["b"]) != 1 {
		t.Fatalf("conflicts: %+v", cs)
	}
}

// Workspaces made from different points of the base: a file the base
// changed in between counts as the same lines (its line numbers do not
// compare); one the base left alone is compared.
func TestConflictLinesAcrossBases(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	six := "1\n2\n3\n4\n5\n6\n"
	os.WriteFile(filepath.Join(site, "x.txt"), []byte(six), 0o644)
	os.WriteFile(filepath.Join(site, "y.txt"), []byte(six), 0o644)
	run(t, site, "add", ".")
	run(t, site, "commit", "-qm", "base")
	layout := paths.Layout{Home: filepath.Join(tmp, "home")}
	layout.Ensure()
	st, _ := store.Open(layout.DB())
	defer st.Close()
	m := &Manager{Layout: layout, Store: st}
	m.SyncProjects(&config.Config{Project: map[string]config.Project{"p": {Name: "P", Harness: "claude", Repo: []config.Repo{{Name: "site", Path: site}}}}})
	a, err := m.Create("p", "a", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(site, "x.txt"), []byte("1\n2\n3\n4\n5\nsix\n"), 0o644)
	run(t, site, "commit", "-qam", "base moves on")
	b, err := m.Create("p", "b", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(a.Path, "x.txt"), []byte("one\n2\n3\n4\n5\n6\n"), 0o644)
	os.WriteFile(filepath.Join(a.Path, "y.txt"), []byte("one\n2\n3\n4\n5\n6\n"), 0o644)
	os.WriteFile(filepath.Join(b.Path, "x.txt"), []byte("1\n2\nthree\n4\n5\nsix\n"), 0o644)
	os.WriteFile(filepath.Join(b.Path, "y.txt"), []byte("1\n2\n3\n4\n5\nsix\n"), 0o644)
	wss := []store.Workspace{a, b}
	diffs := map[string][]RepoDiff{a.ID: Diff(a, DiffOptions{NoStat: true}), b.ID: Diff(b, DiffOptions{NoStat: true})}
	if diffs[a.ID][0].MergeBase == diffs[b.ID][0].MergeBase {
		t.Fatal("same merge base")
	}
	cs := Conflicts(wss, diffs)
	ConflictLines(wss, diffs, cs)
	for _, id := range []string{a.ID, b.ID} {
		if c := cs[id]; len(c) != 1 || strings.Join(c[0].Files, ",") != "x.txt,y.txt" || strings.Join(c[0].SameLines, ",") != "x.txt" || len(c[0].Ranges) != 0 {
			t.Fatalf("%s: %+v", id, c)
		}
	}
}

// The whole-tree diff ConflictLines reads, split by file, must give the
// same base-side hunks as the per-file diffs it replaced: for every path
// asked for, splitDiffByFile of the whole-tree diff equals parseHunks of
// that file's own diff. A space, a folder, a non-ASCII letter and a
// deletion are in the set; core.quotePath=false keeps the names raw, so the
// "diff --git" headers match the paths git's numstat reported.
func TestSplitDiffByFileMatchesPerFileDiff(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	write := func(name, content string) {
		t.Helper()
		p := filepath.Join(repo, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("plain.txt", "l1\nl2\nl3\nl4\nl5\n")
	write("sp ace.txt", "a\nb\nc\n")
	write("sub/deep.txt", "x\ny\nz\n")
	write("uniécode.txt", "ü\nö\n")
	write("gone.txt", "g1\ng2\n")
	write("oldname.txt", "o1\no2\no3\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "base")
	mb := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD"))
	write("plain.txt", "l1\nl2\nCHANGED\nl4\nl5\n")
	write("sp ace.txt", "a\nb\nCHANGED\n")
	write("sub/deep.txt", "x\nCHANGED\nz\n")
	write("uniécode.txt", "ü\nCHANGED\n")
	os.Remove(filepath.Join(repo, "gone.txt"))
	run(t, repo, "mv", "oldname.txt", "renamed.txt") // only the old path goes in the pathspec, as ConflictLines sends it

	paths := []string{"plain.txt", "sp ace.txt", "sub/deep.txt", "uniécode.txt", "gone.txt", "oldname.txt"}
	env, err := filtersOff(repo)
	if err != nil {
		t.Fatal(err)
	}
	env = append(env, "GIT_LITERAL_PATHSPECS=1")
	diff := []string{"-c", "core.quotePath=false", "diff", "-U0", "--inter-hunk-context=0", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", "--no-color", mb}
	wholeArgs := append(slices.Clip(diff), "--")
	whole, _, err := gitExec(repo, "", env, append(wholeArgs, paths...)...)
	if err != nil {
		t.Fatal(err)
	}
	got := splitDiffByFile(whole, paths)
	for _, p := range paths {
		out, _, err := gitExec(repo, "", env, append(slices.Clip(diff), "--", p)...)
		if err != nil {
			t.Fatal(err)
		}
		want := parseHunks(out)
		if !slices.Equal(got[p], want) {
			t.Errorf("%s: splitDiffByFile = %v, per-file diff = %v\nwhole tree:\n%s\none file:\n%s", p, got[p], want, whole, out)
		}
	}
}

// git C-quotes a name with a double quote or a backslash even with
// core.quotePath=false: such a file gets no entry from splitDiffByFile, so
// ConflictLines counts it whole instead of giving it no hunks.
func TestSplitDiffByFileQuotedName(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	names := []string{`q"uote.txt`, `back\slash.txt`, "plain.txt"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(repo, n), []byte("a\nb\nc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "base")
	mb := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD"))
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(repo, n), []byte("a\nCHANGED\nc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env, err := filtersOff(repo)
	if err != nil {
		t.Fatal(err)
	}
	env = append(env, "GIT_LITERAL_PATHSPECS=1")
	out, _, err := gitExec(repo, "", env, append([]string{"-c", "core.quotePath=false", "diff", "-U0", "--no-ext-diff", "--no-color", mb, "--"}, names...)...)
	if err != nil {
		t.Fatal(err)
	}
	got := splitDiffByFile(out, names)
	if h, ok := got["plain.txt"]; !ok || len(h) != 1 {
		t.Fatalf("plain.txt: %v %v\n%s", h, ok, out)
	}
	for _, n := range names[:2] {
		if _, ok := got[n]; ok {
			t.Fatalf("%s has an entry, but git quoted its header; ConflictLines would treat it as unchanged:\n%s", n, out)
		}
	}
}

// BranchCommits lists the branch's own commits newest first, each with its
// files: counts, a rename, a delete, a binary file, a merge against its
// first parent; a fresh branch has none, and the list is capped.
func TestBranchCommits(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	if rc := BranchCommits(r); rc.Error != "" || len(rc.Commits) != 0 || rc.Truncated || rc.Branch != "sulky/x" || rc.Base != "trunk" {
		t.Fatalf("fresh branch: %+v", rc)
	}
	commit := func(msg string) {
		run(t, r.Path, "add", "-A")
		run(t, r.Path, "commit", "-q", "--allow-empty", "-m", msg)
	}
	os.WriteFile(filepath.Join(r.Path, "old.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	os.WriteFile(filepath.Join(r.Path, "b.txt"), []byte("x\ny\n"), 0o644)
	commit("add files")
	run(t, r.Path, "config", "diff.renames", "false") // -M must win over it
	run(t, r.Path, "mv", "old.txt", "new.txt")
	commit("rename")
	os.Remove(filepath.Join(r.Path, "b.txt"))
	os.WriteFile(filepath.Join(r.Path, "logo.bin"), []byte("a\x00b"), 0o644)
	commit("delete b, add a binary")
	commit("nothing")
	// A side branch merged in: the merge shows its changes against the
	// branch it was merged into, the side's commit is listed on its own.
	run(t, repo, "branch", "side", "trunk")
	run(t, repo, "checkout", "-q", "side")
	os.WriteFile(filepath.Join(repo, "side.txt"), []byte("s\n"), 0o644)
	run(t, repo, "add", "side.txt")
	run(t, repo, "commit", "-q", "-m", "side work")
	run(t, repo, "checkout", "-q", "trunk")
	run(t, r.Path, "merge", "-q", "--no-ff", "-m", "merge side", "side")

	rc := BranchCommits(r)
	if rc.Error != "" || rc.Truncated {
		t.Fatalf("commits: %+v", rc)
	}
	// Newest first; commits of the same second keep their order only along
	// one line of history (the side commit may come anywhere after the merge).
	var subjects []string
	bySubject := map[string]BranchCommit{}
	for _, c := range rc.Commits {
		if c.Subject != "side work" {
			subjects = append(subjects, c.Subject)
		}
		bySubject[c.Subject] = c
		if len(c.SHA) < 40 || c.Time == 0 {
			t.Errorf("commit without id or time: %+v", c)
		}
	}
	if want := []string{"merge side", "nothing", "delete b, add a binary", "rename", "add files"}; len(rc.Commits) != 6 || !slices.Equal(subjects, want) {
		t.Fatalf("subjects %q, want %q and side work", subjects, want)
	}
	files := func(subject string) map[string]FileStat {
		m := map[string]FileStat{}
		for _, f := range bySubject[subject].Files {
			m[f.Path] = f
		}
		return m
	}
	if f := files("merge side"); !bySubject["merge side"].Merge || len(f) != 1 || f["side.txt"].Status != "A" || f["side.txt"].Added != 1 {
		t.Errorf("merge: %+v", bySubject["merge side"])
	}
	if f := files("side work"); bySubject["side work"].Merge || len(f) != 1 || f["side.txt"].Status != "A" {
		t.Errorf("side: %+v", bySubject["side work"])
	}
	if c := bySubject["nothing"]; c.Merge || c.Files == nil || len(c.Files) != 0 {
		t.Errorf("empty commit: %+v", c)
	}
	if f := files("delete b, add a binary"); f["b.txt"].Status != "D" || f["b.txt"].Deleted != 2 || !f["logo.bin"].Binary || f["logo.bin"].Status != "A" {
		t.Errorf("delete and binary: %+v", f)
	}
	if f := files("rename"); f["new.txt"].Status != "R" || f["new.txt"].OldPath != "old.txt" || len(f) != 1 {
		t.Errorf("rename: %+v", f)
	}
	if f := files("add files"); f["old.txt"].Added != 3 || f["old.txt"].Status != "A" || f["b.txt"].Added != 2 {
		t.Errorf("added files: %+v", f)
	}
	// One commit's patch is against its first parent; a root commit's
	// against the empty tree; anything else is refused.
	ren := bySubject["rename"].SHA
	sha, parent, err := CommitParent(r, ren[:8])
	if err != nil || sha != ren || parent != bySubject["add files"].SHA {
		t.Errorf("parent: %s %s %v", sha, parent, err)
	}
	root := strings.TrimSpace(run(t, repo, "rev-list", "--max-parents=0", "trunk"))
	if _, parent, err := CommitParent(r, root); err != nil || parent != "4b825dc642cb6eb9a060e54bf8d69288fbee4904" {
		t.Errorf("root: %s %v", parent, err)
	}
	for _, bad := range []string{"--all", "HEAD", "abc", "deadbeefdeadbeef"} {
		if _, _, err := CommitParent(r, bad); err == nil {
			t.Errorf("CommitParent(%q) did not fail", bad)
		}
	}

	// The main workspace: the folder's checkout against its base.
	main := store.WorkspaceRepo{RepoID: "p/r", Path: repo, Base: "trunk", IsGit: true}
	if rc := BranchCommits(main); rc.Error != "" || len(rc.Commits) != 0 || rc.Branch != "trunk" {
		t.Fatalf("main on its base: %+v", rc)
	}
	run(t, repo, "checkout", "-q", "side")
	if rc := BranchCommits(main); len(rc.Commits) != 1 || rc.Commits[0].Subject != "side work" || rc.Branch != "side" {
		t.Fatalf("main on a branch: %+v", rc)
	}

	// The cap: the newest maxBranchCommits, and truncated.
	var stream strings.Builder
	stream.WriteString("reset refs/heads/long\nfrom refs/heads/trunk\n\n")
	for i := range maxBranchCommits + 2 {
		msg := fmt.Sprintf("c%d", i)
		fmt.Fprintf(&stream, "commit refs/heads/long\ncommitter t <t@t> %d +0000\ndata %d\n%s\nM 644 inline f.txt\ndata %d\n%s\n\n", 1000+i, len(msg), msg, len(msg)+1, msg+"\n")
	}
	cmd := exec.Command("git", "-C", repo, "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(stream.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v %s", err, out)
	}
	long := store.WorkspaceRepo{RepoID: "p/r", Path: repo, Branch: "long", Base: "trunk", IsWorktree: true}
	rc = BranchCommits(long)
	if len(rc.Commits) != maxBranchCommits || !rc.Truncated || rc.Commits[0].Subject != fmt.Sprintf("c%d", maxBranchCommits+1) || rc.Commits[0].Time != (1000+maxBranchCommits+1)*1000 {
		t.Fatalf("cap: %d commits, truncated %v, newest %+v", len(rc.Commits), rc.Truncated, rc.Commits[0])
	}
	if f := rc.Commits[0].Files; len(f) != 1 || f[0].Path != "f.txt" || f[0].Status != "M" {
		t.Fatalf("files of a capped list: %+v", f)
	}
}

// failGitVerb puts a git on PATH that fails the given subcommand (exit
// 128 with a fatal of its own) and passes every other call to the real
// git. It changes PATH, so the tests using it stay sequential.
func failGitVerb(t *testing.T, verb string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nverb=\"\"\nskip=0\nfor a in \"$@\"; do\n" +
		"\tif [ \"$skip\" -gt 0 ]; then\n\t\tskip=0\n\t\tcontinue\n\tfi\n" +
		"\tcase \"$a\" in\n\t\t-C|-c)\n\t\t\tskip=1\n\t\t\t;;\n" +
		"\t\t*)\n\t\t\tverb=\"$a\"\n\t\t\tbreak\n\t\t\t;;\n" +
		"\tesac\ndone\n" +
		"if [ \"$verb\" = \"" + verb + "\" ]; then\n\techo \"fatal: fake " + verb + " failure\" >&2\n\texit 128\nfi\n" +
		"exec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A git failure in a commit's reads must come back as an error, not as
// output: `git diff --cached` failing used to put git's stderr into the
// file list — or, with empty output, skip the commit as "only excluded
// files changed" — and `git rev-parse` failing into the commit sha.
func TestCommitReportsGitFailures(t *testing.T) {
	for _, c := range []struct {
		name string
		verb string // the subcommand the fake git fails
		want string // the error must name it
	}{
		{"diff --cached fails", "diff", "git diff --cached"},
		{"rev-parse fails", "rev-parse", "git rev-parse"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), "r")
			os.MkdirAll(repo, 0o755)
			gitInit(t, repo)
			if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("change\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			failGitVerb(t, c.verb)
			_, err := Commit(store.Workspace{Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: repo, IsGit: true}}}, "msg", nil, nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("commit: %v", err)
			}
		})
	}
}

// pushedBranch is a worktree branch with one commit, pushed to a bare
// origin, and a second clone where someone else works.
func pushedBranch(t *testing.T) (r store.WorkspaceRepo, bare, other string) {
	t.Helper()
	tmp := t.TempDir()
	site := filepath.Join(tmp, "site")
	os.MkdirAll(site, 0o755)
	gitInit(t, site)
	bare = filepath.Join(tmp, "origin.git")
	run(t, tmp, "init", "-q", "--bare", bare)
	run(t, site, "remote", "add", "origin", bare)
	run(t, site, "push", "-q", "origin", "trunk")
	wt := filepath.Join(tmp, "wt")
	run(t, site, "worktree", "add", "-q", "-b", "sulky/x", wt, "trunk")
	r = store.WorkspaceRepo{RepoID: "p/site", Path: wt, Branch: "sulky/x", Base: "trunk", IsWorktree: true}
	os.WriteFile(filepath.Join(wt, "one.txt"), []byte("1\n"), 0o644)
	run(t, wt, "add", ".")
	run(t, wt, "commit", "-qm", "one")
	if err := Push(r); err != nil {
		t.Fatalf("first push: %v", err)
	}
	other = filepath.Join(tmp, "other")
	run(t, tmp, "clone", "-q", "-b", "sulky/x", bare, other)
	return r, bare, other
}

// A push origin refuses because its branch has commits the local one lacks
// is a *PushRejected whatever the person's language (LC_ALL=C); RemoteOnly
// then says how many commits those are and whether they are earlier
// versions of the branch's own (an amend, a rebase) or someone else's. Any
// other refusal stays a plain error, and nothing is ever forced.
func TestPushRejectedAndRemoteOnly(t *testing.T) {
	t.Parallel()
	rejected := func(t *testing.T, r store.WorkspaceRepo) *PushRejected {
		t.Helper()
		var rej *PushRejected
		if err := Push(r); !errors.As(err, &rej) {
			t.Fatalf("push: want *PushRejected, got %v", err)
		} else if rej.Repo != "p/site" || rej.Branch != "sulky/x" || !strings.Contains(err.Error(), "git push") || !strings.Contains(rej.Detail, "rejected") {
			t.Fatalf("rejection: %v", err)
		}
		return rej
	}

	t.Run("someone else pushed", func(t *testing.T) {
		t.Parallel()
		r, bare, other := pushedBranch(t)
		os.WriteFile(filepath.Join(other, "theirs.txt"), []byte("t\n"), 0o644)
		run(t, other, "add", ".")
		run(t, other, "commit", "-qm", "theirs")
		run(t, other, "push", "-q", "origin", "sulky/x")
		os.WriteFile(filepath.Join(r.Path, "two.txt"), []byte("2\n"), 0o644)
		run(t, r.Path, "add", ".")
		run(t, r.Path, "commit", "-qm", "two")
		theirs := strings.TrimSpace(run(t, bare, "rev-parse", "sulky/x"))
		rejected(t, r)
		commits, rewritten, err := RemoteOnly(r)
		if err != nil || commits != 1 || rewritten {
			t.Fatalf("RemoteOnly = %d, %v, %v; want 1, false", commits, rewritten, err)
		}
		if got := strings.TrimSpace(run(t, r.Path, "rev-parse", "refs/remotes/origin/sulky/x")); got != theirs {
			t.Fatalf("origin/sulky/x = %s, want %s", got, theirs)
		}
		if got := strings.TrimSpace(run(t, bare, "rev-parse", "sulky/x")); got != theirs {
			t.Fatal("origin's branch moved: the push was forced")
		}
	})

	t.Run("amended", func(t *testing.T) {
		t.Parallel()
		r, _, _ := pushedBranch(t)
		run(t, r.Path, "commit", "-q", "--amend", "-m", "one, reworded")
		rejected(t, r)
		if commits, rewritten, err := RemoteOnly(r); err != nil || commits != 1 || !rewritten {
			t.Fatalf("RemoteOnly = %d, %v, %v; want 1, true", commits, rewritten, err)
		}
	})

	t.Run("rebased, reflog gone", func(t *testing.T) {
		t.Parallel()
		r, _, other := pushedBranch(t)
		// Trunk moves and the branch is rebased onto it: same patches, new ids.
		os.WriteFile(filepath.Join(other, "trunk.txt"), []byte("t\n"), 0o644)
		run(t, other, "checkout", "-q", "-B", "trunk", "origin/trunk")
		run(t, other, "add", ".")
		run(t, other, "commit", "-qm", "trunk moves")
		run(t, other, "push", "-q", "origin", "trunk")
		run(t, r.Path, "fetch", "-q", "origin")
		run(t, r.Path, "rebase", "-q", "origin/trunk")
		run(t, r.Path, "reflog", "expire", "--expire=now", "--expire-unreachable=now", "--all")
		rejected(t, r)
		if commits, rewritten, err := RemoteOnly(r); err != nil || commits != 1 || !rewritten {
			t.Fatalf("RemoteOnly = %d, %v, %v; want 1, true", commits, rewritten, err)
		}
	})

	t.Run("not a divergence", func(t *testing.T) {
		t.Parallel()
		r, bare, _ := pushedBranch(t)
		hook := filepath.Join(bare, "hooks", "pre-receive")
		os.WriteFile(hook, []byte("#!/bin/sh\necho denied by policy >&2\nexit 1\n"), 0o755)
		os.WriteFile(filepath.Join(r.Path, "two.txt"), []byte("2\n"), 0o644)
		run(t, r.Path, "add", ".")
		run(t, r.Path, "commit", "-qm", "two")
		err := Push(r)
		var rej *PushRejected
		if err == nil || errors.As(err, &rej) || !strings.Contains(err.Error(), "denied by policy") {
			t.Fatalf("a remote hook's refusal: %v", err)
		}
	})

	t.Run("fetch fails", func(t *testing.T) {
		t.Parallel()
		r, bare, _ := pushedBranch(t)
		run(t, r.Path, "commit", "-q", "--amend", "-m", "again")
		rejected(t, r)
		if err := os.RemoveAll(bare); err != nil {
			t.Fatal(err)
		}
		if commits, rewritten, err := RemoteOnly(r); err == nil || commits != 0 || rewritten {
			t.Fatalf("RemoteOnly without origin = %d, %v, %v; want an error", commits, rewritten, err)
		}
	})
}
