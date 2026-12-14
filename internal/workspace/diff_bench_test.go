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
