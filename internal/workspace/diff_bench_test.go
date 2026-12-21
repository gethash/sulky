package workspace

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

// BenchmarkDiff measures workspace.diff as the app calls it on every
// refresh (the default scope: Uncommitted, copy_files) over a repo of 200
// files with a few changes, in a worktree ahead of and behind its base and
// in the main workspace. git/op is the number of git processes one warm
// call starts.
//
// SULKY_BENCH_REPO=<path> benchmarks the main workspace of a real repo
// instead (base SULKY_BENCH_BASE, default main); Diff only reads it.
func BenchmarkDiff(b *testing.B) {
	type bench struct {
		name string
		r    store.WorkspaceRepo
	}
	var cases []bench
	if p := os.Getenv("SULKY_BENCH_REPO"); p != "" {
		cases = []bench{{"repo", store.WorkspaceRepo{RepoID: "p/r", Path: p, Base: cmp.Or(os.Getenv("SULKY_BENCH_BASE"), "main")}}}
	} else {
		repo, wt := diffBenchRepo(b)
		cases = []bench{{"worktree", wt}, {"main", store.WorkspaceRepo{RepoID: "p/r", Path: repo, Base: "trunk"}}}
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{c.r}}
			o := DiffOptions{CopyFiles: []string{".env"}, Uncommitted: true}
			Diff(w, o) // warm whatever Diff keeps between calls
			calls := countGit(b, func() { Diff(w, o) })
			b.Logf("%d git processes:\n%s", len(calls), strings.Join(calls, "\n"))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				Diff(w, o)
			}
			b.ReportMetric(float64(len(calls)), "git/op") // after ResetTimer, which drops it
		})
	}
}

// diffBenchRepo builds a repo of 200 files and a worktree on sulky/x:
// one commit ahead of trunk, trunk one ahead of it and origin/trunk one
// more; in the worktree three files changed (one staged), one deleted, one
// renamed, an untracked file and an untracked .env.
func diffBenchRepo(tb testing.TB) (repo string, r store.WorkspaceRepo) {
	tb.Helper()
	tmp := tb.TempDir()
	repo = filepath.Join(tmp, "r")
	git := func(dir string, args ...string) {
		tb.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			tb.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(dir, name, text string) {
		tb.Helper()
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	os.MkdirAll(repo, 0o755)
	git(repo, "init", "-q", "-b", "trunk")
	for i := range 200 {
		write(repo, fmt.Sprintf("dir%d/file%03d.go", i%10, i), strings.Repeat(fmt.Sprintf("line of file %d\n", i), 40))
	}
	git(repo, "add", ".")
	git(repo, "commit", "-qm", "base")
	wtPath := filepath.Join(tmp, "wt")
	git(repo, "worktree", "add", "-q", "-b", "sulky/x", wtPath, "trunk")
	write(repo, "dir0/file000.go", "trunk moved on\n")
	git(repo, "commit", "-qam", "trunk")
	git(repo, "update-ref", "refs/remotes/origin/trunk", "trunk")
	write(repo, "dir1/file001.go", "origin moved on\n")
	git(repo, "commit", "-qam", "origin")
	git(repo, "update-ref", "refs/remotes/origin/trunk", "trunk")
	git(repo, "reset", "-q", "--hard", "trunk~1")
	write(wtPath, "dir2/file002.go", "committed on the branch\n")
	git(wtPath, "commit", "-qam", "branch")
	write(wtPath, "dir3/file003.go", "changed\n")
	write(wtPath, "dir4/file004.go", "staged\n")
	git(wtPath, "add", "dir4/file004.go")
	write(wtPath, "dir5/file005.go", strings.Repeat("line of file 5\n", 40)+"one more\n")
	os.Remove(filepath.Join(wtPath, "dir6/file006.go"))
	git(wtPath, "mv", "dir7/file007.go", "dir7/moved.go")
	write(wtPath, "new.txt", "new\n")
	write(wtPath, ".env", "SECRET=1\n")
	return repo, store.WorkspaceRepo{RepoID: "p/r", Path: wtPath, Branch: "sulky/x", Base: "trunk", IsWorktree: true}
}

// countGit runs f with a git on PATH that logs its arguments, and returns
// one line per git process f started.
func countGit(tb testing.TB, f func()) []string {
	tb.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		tb.Fatal(err)
	}
	dir := tb.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		tb.Fatal(err)
	}
	old := os.Getenv("PATH")
	os.Setenv("PATH", dir+string(os.PathListSeparator)+old)
	defer os.Setenv("PATH", old)
	f()
	b, _ := os.ReadFile(log)
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// benchGit runs git in dir and fails the benchmark or test on error; the
// benchmarks build their repositories with it.
func benchGit(tb testing.TB, dir string, args ...string) {
	tb.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		tb.Fatalf("git %v: %v %s", args, err, out)
	}
}

// benchWrite writes text to dir/name, creating the folders it needs.
func benchWrite(tb testing.TB, dir, name, text string) {
	tb.Helper()
	p := filepath.Join(dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		tb.Fatal(err)
	}
}

// BenchmarkConflictLines measures the conflict check as the daemon runs it
// (Diff, Conflicts, then ConflictLines) over two workspaces that change the
// same n files. git/op is the number of git processes one ConflictLines
// call starts: one whole-tree diff per workspace and repo, not one per file
// (which is what it replaced).
func BenchmarkConflictLines(b *testing.B) {
	wss, diffs, cs := conflictBench(b, 20)
	ConflictLines(wss, diffs, cs) // warm the filter cache
	calls := countGit(b, func() { ConflictLines(wss, diffs, cs) })
	b.Logf("%d git processes:\n%s", len(calls), strings.Join(calls, "\n"))
	b.ReportMetric(float64(len(calls)), "git/op")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ConflictLines(wss, diffs, cs)
	}
}

// conflictBench builds a repo of n files and two worktrees that each change
// all of them, with their diffs and the conflicts between them.
func conflictBench(b *testing.B, n int) ([]store.Workspace, map[string][]RepoDiff, map[string][]Conflict) {
	b.Helper()
	tmp := b.TempDir()
	repo := filepath.Join(tmp, "r")
	os.MkdirAll(repo, 0o755)
	benchGit(b, repo, "init", "-q", "-b", "trunk")
	benchGit(b, repo, "commit", "-q", "--allow-empty", "-m", "init")
	for i := range n {
		benchWrite(b, repo, fmt.Sprintf("dir%d/file%03d.go", i%5, i), strings.Repeat(fmt.Sprintf("line of file %d\n", i), 20))
	}
	benchGit(b, repo, "add", ".")
	benchGit(b, repo, "commit", "-qm", "base")
	var wss []store.Workspace
	for _, name := range []string{"a", "b"} {
		wt := filepath.Join(tmp, name)
		benchGit(b, repo, "worktree", "add", "-q", "-b", "sulky/"+name, wt, "trunk")
		for i := range n {
			benchWrite(b, wt, fmt.Sprintf("dir%d/file%03d.go", i%5, i), strings.Repeat(fmt.Sprintf("changed by %s, file %d\n", name, i), 20))
		}
		wss = append(wss, store.Workspace{ID: name, ProjectID: "p", Name: name,
			Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: wt, Branch: "sulky/" + name, Base: "trunk", IsWorktree: true}}})
	}
	diffs := map[string][]RepoDiff{}
	for _, w := range wss {
		diffs[w.ID] = Diff(w, DiffOptions{})
	}
	return wss, diffs, Conflicts(wss, diffs)
}

// BenchmarkLogPages measures paginating a workspace's commit log: every
// page used to re-read the preamble (the shallow flag, the position against
// the base, the upstream, the ref chips), which follows from the refs alone
// and is now cached, so only the first page reads it. git/op is the number
// of git processes one full pagination (cache cleared first) starts.
func BenchmarkLogPages(b *testing.B) {
	r := logBenchRepo(b)
	paginate := func() {
		forgetLogFacts(r.Path) // a cold pagination reads the preamble once
		cursor := ""
		for {
			l := Log(b.Context(), r, LogOpts{Limit: 20, Cursor: cursor})
			if l.Error != "" {
				b.Fatal(l.Error)
			}
			if cursor = l.Next; cursor == "" {
				return
			}
		}
	}
	calls := countGit(b, paginate)
	b.Logf("%d git processes for a full pagination:\n%s", len(calls), strings.Join(calls, "\n"))
	b.ReportMetric(float64(len(calls)), "git/op")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		paginate()
	}
}

// logBenchRepo is a worktree 100 commits ahead of trunk: several pages at
// the default limit.
func logBenchRepo(b *testing.B) store.WorkspaceRepo {
	b.Helper()
	tmp := b.TempDir()
	repo := filepath.Join(tmp, "r")
	os.MkdirAll(repo, 0o755)
	benchGit(b, repo, "init", "-q", "-b", "trunk")
	benchGit(b, repo, "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(tmp, "wt")
	benchGit(b, repo, "worktree", "add", "-q", "-b", "sulky/x", wt, "trunk")
	for i := range 100 {
		benchWrite(b, wt, "f.txt", fmt.Sprint(i, "\n"))
		benchGit(b, wt, "add", "-A")
		benchGit(b, wt, "commit", "-qm", fmt.Sprint("c", i))
	}
	return store.WorkspaceRepo{RepoID: "p/r", Path: wt, Branch: "sulky/x", Base: "trunk", IsWorktree: true}
}

// forgetLogFacts drops a repo's cached Log preamble, so a benchmark can
// measure a pagination that reads it again.
func forgetLogFacts(dir string) {
	logFactsCache.Lock()
	delete(logFactsCache.m, dir)
	logFactsCache.Unlock()
}

// BenchmarkProvenance measures workspace.diff with provenance over n changed
// files: the per-file blames run maxBlameParallel at a time, so the wall
// time drops even though the git/op count (one blame per file) does not.
func BenchmarkProvenance(b *testing.B) {
	w, r, s0, turnOf := provBench(b, 20)
	o := DiffOptions{Patch: true, From: map[string]string{r.RepoID: s0}, TurnOf: turnOf}
	Diff(w, o) // warm the filter cache
	calls := countGit(b, func() { Diff(w, o) })
	b.Logf("%d git processes:\n%s", len(calls), strings.Join(calls, "\n"))
	b.ReportMetric(float64(len(calls)), "git/op")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Diff(w, o)
	}
}

// provBench is a worktree of n files committed on the branch, snapshotted
// before and after one turn that adds a line to each: the diff from the
// first snapshot carries the turns' provenance. The files are committed so
// the diff has no untracked files to patch separately.
func provBench(b *testing.B, n int) (store.Workspace, store.WorkspaceRepo, string, map[string]TurnRef) {
	b.Helper()
	tmp := b.TempDir()
	repo := filepath.Join(tmp, "r")
	os.MkdirAll(repo, 0o755)
	benchGit(b, repo, "init", "-q", "-b", "trunk")
	benchGit(b, repo, "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(tmp, "wt")
	benchGit(b, repo, "worktree", "add", "-q", "-b", "sulky/x", wt, "trunk")
	w := store.Workspace{ID: "ws", ProjectID: "p", Repos: []store.WorkspaceRepo{
		{RepoID: "p/r", Path: wt, Branch: "sulky/x", Base: "trunk", IsWorktree: true}}}
	r := w.Repos[0]
	snap := func() string {
		c, err := Snapshot(w, "snap", nil)
		if err != nil || c[r.RepoID] == "" {
			b.Fatalf("snapshot: %v %v", c, err)
		}
		return c[r.RepoID]
	}
	for i := range n {
		benchWrite(b, wt, fmt.Sprintf("f%02d.txt", i), "1\n2\n3\n")
	}
	benchGit(b, wt, "add", "-A")
	benchGit(b, wt, "commit", "-qm", "base files")
	s0 := snap()
	for i := range n {
		benchWrite(b, wt, fmt.Sprintf("f%02d.txt", i), "1\nTURN\n2\n3\n")
	}
	e1 := snap()
	return w, r, s0, map[string]TurnRef{e1: {Seq: 1, Session: "s"}}
}
