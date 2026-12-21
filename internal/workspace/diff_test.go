package workspace

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/store"
)

// uncached runs f as if Diff had kept nothing between calls for the repo
// at path, and leaves what it kept for it as it was. Both caches are by
// repo path, so tests running at once keep theirs.
func uncached(path string, f func()) {
	refs.Lock()
	fm, fok := refs.m[path]
	delete(refs.m, path)
	refs.Unlock()
	filters.mu.Lock()
	gm, gok := filters.m[path]
	delete(filters.m, path)
	filters.mu.Unlock()
	f()
	refs.Lock()
	delete(refs.m, path)
	if fok {
		refs.m[path] = fm
	}
	refs.Unlock()
	filters.mu.Lock()
	delete(filters.m, path)
	if gok {
		filters.m[path] = gm
	}
	filters.mu.Unlock()
}

// Diff keeps the merge base, the position and the filter listing between
// calls, and takes the uncommitted marks and the summary from fewer git
// runs. After every step a cached Diff must equal a fresh one and what
// plain git says. The steps run twice at once, each in its own repo: once
// checking the worktree, once the main workspace.
func TestDiffCacheFollowsTheRepo(t *testing.T) {
	t.Parallel()
	for _, side := range []string{"worktree", "main"} {
		t.Run(side, func(t *testing.T) {
			t.Parallel()
			diffCacheSteps(t, side == "main")
		})
	}
}

func diffCacheSteps(t *testing.T, checkMain bool) {
	repo, wt := diffBenchRepo(t)
	main := store.WorkspaceRepo{RepoID: "p/main", Path: repo, Base: "trunk"}
	checked := wt
	if checkMain {
		checked = main
	}
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string, o DiffOptions) {
		t.Helper()
		for _, r := range []store.WorkspaceRepo{checked} {
			w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
			got := Diff(w, o)
			var want []RepoDiff
			uncached(r.Path, func() { want = Diff(w, o) })
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s, %s: cached\n%+v\nfresh\n%+v", step, r.Path, got, want)
			}
			if len(got) != 1 || got[0].Error != "" {
				t.Fatalf("%s, %s: %+v", step, r.Path, got)
			}
			d := got[0]
			if !o.NoStat {
				stat := run(t, r.Path, "diff", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", "--stat", d.MergeBase)
				if len(d.Untracked) > 0 {
					stat += strings.Join(prefix("?? ", d.Untracked), "\n") + "\n"
				}
				if d.Stat != stat {
					t.Fatalf("%s, %s: stat\n%q\ngit says\n%q", step, r.Path, d.Stat, stat)
				}
			}
			if r.Branch != "" {
				behind, ahead, _ := countPair(run(t, r.Path, "rev-list", "--left-right", "--count", r.Base+"..."+tip(r), "--"))
				behindOrigin := 0
				if strings.TrimSpace(run(t, r.Path, "for-each-ref", "refs/remotes/origin/"+r.Base)) != "" {
					behindOrigin, _ = strconv.Atoi(strings.TrimSpace(run(t, r.Path, "rev-list", "--count", tip(r)+"..refs/remotes/origin/"+r.Base, "--")))
				}
				if d.Ahead != ahead || d.Behind != behind || d.BehindOrigin != behindOrigin {
					t.Fatalf("%s: position %d/%d/%d, git says %d/%d/%d", step, d.Ahead, d.Behind, d.BehindOrigin, ahead, behind, behindOrigin)
				}
			}
			if o.Uncommitted {
				changed := map[string]bool{}
				for _, e := range parseStatusEntries(run(t, r.Path, "status", "--porcelain", "-z", "--untracked-files=all", "--ignore-submodules=dirty")) {
					changed[e.path] = true
					if e.old != "" {
						changed[e.old] = true
					}
				}
				for _, f := range d.Numstat {
					if want := changed[f.Path] || (f.OldPath != "" && changed[f.OldPath]); f.Uncommitted != want {
						t.Fatalf("%s, %s: %s uncommitted %v, git status says %v", step, r.Path, f.Path, f.Uncommitted, want)
					}
				}
			}
		}
	}
	o := DiffOptions{CopyFiles: []string{".env"}, Uncommitted: true}
	check("start", o)
	check("no summary", DiffOptions{NoStat: true, CopyFiles: []string{".env"}})

	write(wt.Path, "dir8/file008.go", "committed\n")
	run(t, wt.Path, "commit", "-qam", "more on the branch")
	check("a commit on the branch", o)

	write(repo, "dir9/file009.go", "on trunk\n")
	run(t, repo, "commit", "-qam", "trunk moves")
	check("the base moves", o)

	run(t, repo, "update-ref", "refs/remotes/origin/trunk", "trunk")
	check("origin moves", o)
	run(t, repo, "update-ref", "-d", "refs/remotes/origin/trunk")
	check("origin gone", o)

	// The main workspace compares with HEAD: its marks come without git
	// status, so every way a file can differ from HEAD is tried there.
	write(repo, "dir1/file011.go", "staged\n")
	run(t, repo, "add", "dir1/file011.go")
	check("staged", o)
	run(t, repo, "checkout", "HEAD", "--", "dir1/file011.go")
	write(repo, "dir1/file021.go", "staged, then back\n")
	run(t, repo, "add", "dir1/file021.go")
	data := run(t, repo, "show", "HEAD:dir1/file021.go")
	write(repo, "dir1/file021.go", data)
	check("staged, then changed back in the worktree", o)
	os.Chmod(filepath.Join(repo, "dir2/file012.go"), 0o755)
	check("mode", o)
	write(repo, "added.txt", "intent\n")
	run(t, repo, "add", "-N", "added.txt")
	check("intent to add", o)
	run(t, repo, "mv", "dir3/file013.go", "dir3/moved.go")
	os.Remove(filepath.Join(repo, "dir4/file014.go"))
	write(repo, "untracked.txt", "u\n")
	write(repo, ".env", "SECRET=1\n")
	check("rename, delete, untracked", o)

	run(t, wt.Path, "checkout", "-q", "--detach", "HEAD~1")
	check("detached HEAD", o)
	run(t, wt.Path, "checkout", "-q", "sulky/x")
	run(t, wt.Path, "commit", "-q", "--amend", "-m", "amended")
	check("amended", o)

	// The uncommitted changes (From = HEAD) of the worktree: marks without
	// git status too.
	heads := Heads(store.Workspace{Repos: []store.WorkspaceRepo{wt, main}})
	check("from HEAD", DiffOptions{CopyFiles: []string{".env"}, Uncommitted: true, From: heads})
}

// A warm Diff starts at most this many git processes per repo; it started
// 12 in a worktree and 6 in the main workspace before the cache.
func TestDiffGitCalls(t *testing.T) {
	defer func(d time.Duration) { filterTTL = d }(filterTTL)
	filterTTL = time.Hour // a slow run must not count the listing again
	repo, wt := diffBenchRepo(t)
	for _, c := range []struct {
		name string
		r    store.WorkspaceRepo
		max  int
	}{
		// refs, numstat+stat, untracked, status, copy_files tracked and untracked
		{"worktree", wt, 6},
		// refs, numstat+stat, untracked
		{"main", store.WorkspaceRepo{RepoID: "p/r", Path: repo, Base: "trunk"}, 3},
	} {
		w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{c.r}}
		o := DiffOptions{CopyFiles: []string{".env"}, Uncommitted: true}
		Diff(w, o)
		if calls := countGit(t, func() { Diff(w, o) }); len(calls) > c.max {
			t.Errorf("%s: %d git processes, want at most %d:\n%s", c.name, len(calls), c.max, strings.Join(calls, "\n"))
		}
	}
}

// The filter listing is kept, but a filter driver configured after it was
// taken, in the repo, its worktree config or the global config, is
// switched off at the next read all the same.
func TestFilterCacheSeesNewDrivers(t *testing.T) {
	defer func(d time.Duration) { filterTTL = d }(filterTTL)
	filterTTL = time.Hour
	_, r := worktreeRepo(t)
	global := filepath.Join(t.TempDir(), "gitconfig")
	os.WriteFile(global, nil, 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	marker := filepath.Join(t.TempDir(), "ran")
	hook := filepath.Join(t.TempDir(), "hook.sh")
	os.WriteFile(hook, []byte("#!/bin/sh\necho \"$0 $*\" >> "+marker+"\ncat\n"), 0o755)
	os.WriteFile(filepath.Join(r.Path, ".gitattributes"), []byte("*.a filter=local\n*.b filter=wt\n*.c filter=global\n"), 0o644)
	for _, f := range []string{"x.a", "x.b", "x.c"} {
		os.WriteFile(filepath.Join(r.Path, f), []byte("one\n"), 0o644)
	}
	run(t, r.Path, "add", ".")
	run(t, r.Path, "commit", "-qm", "files")
	run(t, r.Path, "config", "extensions.worktreeConfig", "true")
	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	n := 0
	for _, set := range [][]string{
		{"config", "filter.local.clean", hook + " local"},
		{"config", "--worktree", "filter.wt.clean", hook + " worktree"},
		{"config", "--file", global, "filter.global.clean", hook + " global"},
	} {
		Diff(w, DiffOptions{Uncommitted: true}) // the listing before the driver
		run(t, r.Path, set...)
		// Same size, later mtime: git has to read the content to compare it.
		n++
		time.Sleep(10 * time.Millisecond)
		for _, f := range []string{"x.a", "x.b", "x.c"} {
			os.WriteFile(filepath.Join(r.Path, f), fmt.Appendf(nil, "%03d\n", n), 0o644)
		}
		Diff(w, DiffOptions{Uncommitted: true})
		Dirty(w, nil)
		if b, err := os.ReadFile(marker); err == nil {
			t.Fatalf("after git %v a background read ran the driver:\n%s", set, b)
		}
	}
}

// diffOptsRepo is a main workspace with committed files, then changed in
// the working tree: ws.txt only in whitespace, mixed.txt in whitespace
// (line 2) and for real (line 18), ctx.txt at line 15 of 30, dir/a.txt,
// old.txt renamed to renamed.txt, and new.txt untracked.
func diffOptsRepo(t *testing.T) store.Workspace {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(filepath.Join(repo, "dir"), 0o755)
	gitInit(t, repo)
	numbered := func(n int, edit map[int]string) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			l, ok := edit[i]
			if !ok {
				l = "line " + strconv.Itoa(i)
			}
			b.WriteString(l + "\n")
		}
		return b.String()
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ws.txt", numbered(20, nil))
	write("mixed.txt", numbered(20, nil))
	write("ctx.txt", numbered(30, nil))
	write("dir/a.txt", "a\n")
	write("old.txt", numbered(10, nil))
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "files")
	write("ws.txt", numbered(20, map[int]string{5: "line 5   ", 12: "\tline 12"}))
	write("mixed.txt", numbered(20, map[int]string{2: "line  2", 18: "changed"}))
	write("ctx.txt", numbered(30, map[int]string{15: "fifteen"}))
	write("dir/a.txt", "b\n")
	run(t, repo, "mv", "old.txt", "renamed.txt")
	write("new.txt", "  new\n")
	return store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: repo, Base: "trunk"}}}
}

// patchFiles lists the files a patch has a diff for, in order.
func patchFiles(patch string) []string {
	var out []string
	for _, l := range strings.Split(patch, "\n") {
		if i := strings.LastIndex(l, " b/"); strings.HasPrefix(l, "diff --git ") && i >= 0 {
			out = append(out, l[i+3:])
		}
	}
	return out
}

func diffOne(t *testing.T, w store.Workspace, o DiffOptions) RepoDiff {
	t.Helper()
	ds := Diff(w, o)
	if len(ds) != 1 || ds[0].Error != "" {
		t.Fatalf("diff %+v: %+v", o, ds)
	}
	return ds[0]
}

// With IgnoreWhitespace the patch (and the hunks read from it) leaves out
// what changed only in whitespace, untracked files included; the file list
// and the counts do not.
func TestDiffIgnoreWhitespace(t *testing.T) {
	t.Parallel()
	w := diffOptsRepo(t)
	all := []string{"ctx.txt", "dir/a.txt", "mixed.txt", "renamed.txt", "ws.txt", "new.txt"}
	for _, c := range []struct {
		ignore bool
		files  []string // in the patch
		added  []int    // mixed.txt's added lines, by the hunks
	}{
		{false, all, []int{2, 18}},
		{true, []string{"ctx.txt", "dir/a.txt", "mixed.txt", "renamed.txt", "new.txt"}, []int{18}},
	} {
		d := diffOne(t, w, DiffOptions{Patch: true, IgnoreWhitespace: c.ignore, TurnOf: map[string]TurnRef{}})
		if !reflect.DeepEqual(d.Files, all) {
			t.Errorf("ignore %v: files %v, want %v", c.ignore, d.Files, all)
		}
		for _, f := range d.Numstat {
			if f.Path == "ws.txt" && (f.Added != 2 || f.Deleted != 2) {
				t.Errorf("ignore %v: ws.txt counts %+v, want 2/2", c.ignore, f)
			}
		}
		if got := patchFiles(d.Patch); !reflect.DeepEqual(got, c.files) {
			t.Errorf("ignore %v: patch has %v, want %v\n%s", c.ignore, got, c.files, d.Patch)
		}
		// Provenance's hunks are the patch's own.
		if want := ParseHunks(d.Patch); !reflect.DeepEqual(d.Hunks, want) {
			t.Errorf("ignore %v: hunks\n%+v\npatch's\n%+v", c.ignore, d.Hunks, want)
		}
		var added []int
		for _, h := range d.Hunks {
			if h.Path == "mixed.txt" {
				added = append(added, h.added...)
			}
		}
		if !reflect.DeepEqual(added, c.added) {
			t.Errorf("ignore %v: mixed.txt added lines %v, want %v", c.ignore, added, c.added)
		}
	}
}

// Context sets the lines around each change; 0 is git's 3, beyond
// MaxContext is MaxContext (here: the whole file).
func TestDiffContext(t *testing.T) {
	t.Parallel()
	w := diffOptsRepo(t)
	for _, c := range []struct {
		context            int
		oldStart, oldLines int
	}{
		{0, 12, 7},
		{1, 14, 3},
		{5, 10, 11},
		{MaxContext * 2, 1, 30},
	} {
		d := diffOne(t, w, DiffOptions{Patch: true, Context: c.context, Path: "ctx.txt"})
		hs := ParseHunks(d.Patch)
		if len(hs) != 1 || hs[0].OldStart != c.oldStart || hs[0].OldLines != c.oldLines {
			t.Errorf("context %d: hunks %+v, want -%d,%d\n%s", c.context, hs, c.oldStart, c.oldLines, d.Patch)
		}
	}
	// Changes 16 lines apart: two hunks with 1 line of context, one with 10.
	for ctx, want := range map[int]int{1: 2, 10: 1} {
		if d := diffOne(t, w, DiffOptions{Patch: true, Context: ctx, Path: "mixed.txt"}); len(ParseHunks(d.Patch)) != want {
			t.Errorf("context %d: mixed.txt not in %d hunks:\n%s", ctx, want, d.Patch)
		}
	}
}

// Path keeps everything to one file or folder, tracked or untracked,
// literally (no glob); a rename stays a rename by either of its names.
func TestDiffPath(t *testing.T) {
	t.Parallel()
	w := diffOptsRepo(t)
	for _, c := range []struct {
		path      string
		files     []string
		untracked []string
		inPatch   string
	}{
		{"ctx.txt", []string{"ctx.txt"}, nil, "+fifteen"},
		{"new.txt", []string{"new.txt"}, []string{"new.txt"}, "+  new"},
		{"dir", []string{"dir/a.txt"}, nil, "+b"},
		{"renamed.txt", []string{"renamed.txt"}, nil, "rename from old.txt"},
		{"old.txt", []string{"renamed.txt"}, nil, "rename to renamed.txt"},
		{"*.txt", nil, nil, ""},
		{"missing.txt", nil, nil, ""},
	} {
		d := diffOne(t, w, DiffOptions{Patch: true, Path: c.path, Uncommitted: true, CopyFiles: []string{"*.txt", "dir"}})
		if !reflect.DeepEqual(d.Files, c.files) || !reflect.DeepEqual(d.Untracked, c.untracked) {
			t.Errorf("%s: files %v untracked %v, want %v %v", c.path, d.Files, d.Untracked, c.files, c.untracked)
		}
		if got := patchFiles(d.Patch); !reflect.DeepEqual(got, c.files) {
			t.Errorf("%s: patch has %v, want %v\n%s", c.path, got, c.files, d.Patch)
		}
		if !strings.Contains(d.Patch, c.inPatch) {
			t.Errorf("%s: patch without %q:\n%s", c.path, c.inPatch, d.Patch)
		}
		if !slices.Equal(d.CopyFiles, c.files) { // every file is one
			t.Errorf("%s: copy files %v, want %v", c.path, d.CopyFiles, c.files)
		}
		statFiles := 0
		for _, l := range strings.Split(d.Stat, "\n") {
			if strings.Contains(l, "|") || strings.HasPrefix(l, "?? ") {
				statFiles++
				if !strings.Contains(l, path.Base(c.files[0])) {
					t.Errorf("%s: stat line %q", c.path, l)
				}
			}
		}
		if statFiles != len(c.files) {
			t.Errorf("%s: stat\n%s", c.path, d.Stat)
		}
	}
}

func TestCleanDiffPath(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"a.txt":     "a.txt",
		"./dir/a":   "dir/a",
		"dir/../b":  "b",
		"dir/":      "dir",
		"..":        "",
		"../x":      "",
		"a/../../x": "",
		"/etc/x":    "",
		"":          "",
		".":         "",
	} {
		got, err := CleanDiffPath(in)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("CleanDiffPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// A repo configured through a symlink gets its resolved path as RealPath
// (harnesses name files under it); one without a symlink gets none.
func TestDiffRealPath(t *testing.T) {
	t.Parallel()
	w := diffOptsRepo(t)
	real, err := filepath.EvalSymlinks(w.Repos[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if d := diffOne(t, store.Workspace{ID: "w", Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: real, Base: "trunk"}}}, DiffOptions{}); d.RealPath != "" {
		t.Fatalf("real path without a symlink: %q", d.RealPath)
	}
	d := diffOne(t, store.Workspace{ID: "w", Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: link, Base: "trunk"}}}, DiffOptions{})
	if d.Path != link || d.RealPath != real {
		t.Fatalf("path %q real %q, want %q and %q", d.Path, d.RealPath, link, real)
	}
}

// A git read that fails must surface in the repo diff's Error instead of
// being dropped: a corrupt index makes `git diff` fail while the refs and
// the merge base still resolve, so Diff reaches its reads and has to
// report the failure rather than a clean repo with no error.
func TestDiffReportsGitReadFailure(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	if err := os.WriteFile(filepath.Join(repo, ".git", "index"), []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: repo, Base: "trunk", IsGit: true}}}
	ds := Diff(w, DiffOptions{})
	if len(ds) != 1 || !strings.HasPrefix(ds[0].Error, "git diff:") {
		t.Fatalf("diff: %+v", ds)
	}
}

// `git diff --no-index` exits 1 when the files differ — the normal case
// for an untracked file's patch — so that status must not end up in the
// repo diff's Error, and the patch must still carry the file.
func TestDiffNoIndexExitIsNoError(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "a")
	if err := os.WriteFile(filepath.Join(repo, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{{RepoID: "p/r", Path: repo, Base: "trunk", IsGit: true}}}
	d := diffOne(t, w, DiffOptions{Patch: true}) // fails on any Error
	if !strings.Contains(d.Patch, "new.txt") {
		t.Fatalf("untracked file not in the patch:\n%s", d.Patch)
	}
}
