package workspace

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/store"
)

func TestFiles(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	write := func(p, body string) {
		full := filepath.Join(r.Path, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte(body), 0o644)
	}
	write(".gitignore", "node_modules/\n*.log\n")
	write("a.txt", "a\n")
	write("gone.txt", "g\n")
	write("removed.txt", "r\n")
	write("src/b.go", "package b\n")
	write("src/deep/c.go", "package c\n")
	write("*", "star\n")
	run(t, r.Path, "add", ".")
	run(t, r.Path, "commit", "-q", "-m", "files")
	write("src/b.go", "package b // changed\n")
	write("src/new/x.txt", "x\n") // untracked directory
	write("node_modules/m/index.js", "m\n")
	write("src/deep/build.log", "ignored deep in a tracked dir\n")
	write("fresh.txt", "f\n")
	os.Remove(filepath.Join(r.Path, "gone.txt"))
	run(t, r.Path, "rm", "-q", "removed.txt")

	show := func(l FileList) string {
		var parts []string
		for _, e := range l.Entries {
			s := e.Name
			if e.Dir {
				s += "/"
			}
			if e.Status != "" {
				s += ":" + e.Status
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, " ")
	}
	top, err := Files(r, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := show(top), "src/:M * .gitignore a.txt fresh.txt:? gone.txt:D removed.txt:D"; got != want {
		t.Fatalf("top:\n%s\nwant\n%s", got, want)
	}
	for _, e := range top.Entries {
		if e.Name == "a.txt" && (e.Size != 2 || e.Path != "a.txt") {
			t.Fatalf("a.txt: %+v", e)
		}
	}
	src, err := Files(r, "src/", false)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := show(src), "deep/ new/:? b.go:M"; got != want {
		t.Fatalf("src:\n%s\nwant\n%s", got, want)
	}
	if src.Entries[0].Path != "src/deep" || src.Dir != "src" {
		t.Fatalf("paths: %+v", src)
	}
	withIgnored, err := Files(r, "", true)
	if err != nil || !strings.Contains(show(withIgnored), "node_modules/:!") {
		t.Fatalf("ignored: %s %v", show(withIgnored), err)
	}
	// an ignored file deep in a tracked directory changes nothing there
	if l, err := Files(r, "src", true); err != nil || !strings.HasPrefix(show(l), "deep/ new/:?") {
		t.Fatalf("ignored below src: %s %v", show(l), err)
	}
	if l, err := Files(r, "src/deep", true); err != nil || show(l) != "build.log:! c.go" {
		t.Fatalf("ignored in src/deep: %s %v", show(l), err)
	}
	// "*" is a name, not a pattern
	if l, err := Files(r, "*", false); err != nil || len(l.Entries) != 0 {
		t.Fatalf("literal: %+v %v", l, err)
	}
	for _, bad := range []string{"..", "../x", "/etc", "src/../../x"} {
		if _, err := Files(r, bad, false); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}

	w := store.Workspace{ProjectID: "p", Name: "x", Repos: []store.WorkspaceRepo{r}}
	if p, err := FilePath(w, "r", "src/b.go"); err != nil || p != filepath.Join(r.Path, "src", "b.go") {
		t.Fatalf("file path: %s %v", p, err)
	}
	link := filepath.Join(t.TempDir(), "link")
	os.Symlink(r.Path, link)
	if p, err := FilePath(w, "", filepath.Join(link, "src", "b.go")); err != nil || p != filepath.Join(r.Path, "src", "b.go") {
		t.Fatalf("absolute path through a symlink: %s %v", p, err)
	}
	if _, err := FilePath(w, "", filepath.Join(r.Path, "..", "outside")); err == nil {
		t.Fatal("an absolute path out of the repo was accepted")
	}
	if _, err := FilePath(w, "", "../outside"); err == nil {
		t.Fatal("a path out of the repo was accepted")
	}
	if _, err := FilePath(w, "", "nope.txt"); err == nil {
		t.Fatal("a missing file was accepted")
	}
	if _, err := FilePath(w, "other", "a.txt"); err == nil {
		t.Fatal("an unknown repo was accepted")
	}
}

func TestFilesLimit(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	for i := range MaxFileEntries + 5 {
		os.WriteFile(filepath.Join(r.Path, fmt.Sprintf("f%05d", i)), nil, 0o644)
	}
	l, err := Files(r, "", false)
	if err != nil || len(l.Entries) != MaxFileEntries || !l.Truncated {
		t.Fatalf("%d entries, truncated %v, %v", len(l.Entries), l.Truncated, err)
	}
}

// Background reads must not rewrite the index (GIT_OPTIONAL_LOCKS=0): a
// status that refreshes it takes index.lock, and an agent's git add or
// commit at that moment fails.
func TestBackgroundReadsLeaveTheIndex(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	os.WriteFile(filepath.Join(r.Path, "a.txt"), []byte("a\n"), 0o644)
	run(t, r.Path, "add", "a.txt")
	run(t, r.Path, "commit", "-q", "-m", "a")
	index := strings.TrimSpace(run(t, r.Path, "rev-parse", "--git-path", "index"))
	if !filepath.IsAbs(index) {
		index = filepath.Join(r.Path, index)
	}
	// Same content, newer mtime: a status would refresh the stat data.
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(filepath.Join(r.Path, "a.txt"), later, later)
	before, _ := os.Stat(index)
	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	Diff(w, DiffOptions{})
	Dirty(w, nil)
	CommitPreview(w, nil)
	Files(r, "", true)
	after, _ := os.Stat(index)
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatalf("a background read rewrote the index (%s → %s)", before.ModTime(), after.ModTime())
	}
	run(t, r.Path, "status", "--porcelain") // plain git does refresh it: the test can see it
	if again, _ := os.Stat(index); again.ModTime().Equal(before.ModTime()) {
		t.Skip("git did not refresh the index here; nothing to compare")
	}
}

// Renames and merge conflicts in the tree: the old path shows as gone, a
// conflicted file as U.
func TestFilesRenameAndConflict(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	os.WriteFile(filepath.Join(r.Path, "a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(r.Path, "c.txt"), []byte("base\n"), 0o644)
	run(t, r.Path, "add", ".")
	run(t, r.Path, "commit", "-q", "-m", "base")
	run(t, r.Path, "checkout", "-q", "-b", "other")
	os.WriteFile(filepath.Join(r.Path, "c.txt"), []byte("theirs\n"), 0o644)
	run(t, r.Path, "commit", "-q", "-am", "theirs")
	run(t, r.Path, "checkout", "-q", r.Branch)
	os.WriteFile(filepath.Join(r.Path, "c.txt"), []byte("ours\n"), 0o644)
	run(t, r.Path, "commit", "-q", "-am", "ours")
	exec.Command("git", "-C", r.Path, "merge", "-q", "other").Run() // conflicts on purpose
	run(t, r.Path, "mv", "a.txt", "b.txt")

	l, err := Files(r, "", false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range l.Entries {
		got[e.Name] = e.Status
	}
	if got["a.txt"] != "D" || got["b.txt"] != "R" || got["c.txt"] != "U" {
		t.Fatalf("entries: %v", got)
	}
}

// Before the first commit there is no tree: the index stands in for it.
func TestFilesWithoutCommit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src", "a.go"), []byte("package a\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "top.txt"), []byte("t\n"), 0o644)
	run(t, dir, "add", "src")
	l, err := Files(store.WorkspaceRepo{RepoID: "p/r", Path: dir}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range l.Entries {
		got = append(got, e.Name+":"+e.Status)
	}
	if strings.Join(got, " ") != "src:M top.txt:?" {
		t.Fatalf("entries: %v", got)
	}
}

// ReadFile previews text, says binary or link instead of following or
// dumping it, cuts at a character, and never leaves the repo.
func TestReadFile(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	outside := t.TempDir()
	run(t, repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("hällo\nwelt\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "img.bin"), []byte{0x89, 'P', 'N', 'G', 0, 1}, 0o644)
	os.WriteFile(filepath.Join(outside, "secret"), []byte("s3cret"), 0o600)
	os.Symlink(filepath.Join(outside, "secret"), filepath.Join(repo, "link"))
	os.Symlink(outside, filepath.Join(repo, "out"))
	os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
	w := store.Workspace{ProjectID: "p", Name: "w", Repos: []store.WorkspaceRepo{{RepoID: "p/site", Path: repo}}}

	f, err := ReadFile(w, "", "a.txt", 0)
	if err != nil || f.Text != "hällo\nwelt\n" || f.Size != 12 || f.Truncated || f.Binary || f.Repo != "site" || f.Path != "a.txt" {
		t.Fatalf("text: %+v %v", f, err)
	}
	// cut after "hä" would split the ä (2 bytes): it goes whole
	if f, _ := ReadFile(w, "site", "a.txt", 2); f.Text != "h" || !f.Truncated {
		t.Fatalf("cut: %+v", f)
	}
	if f, _ := ReadFile(w, "", "a.txt", 3); f.Text != "hä" || !f.Truncated {
		t.Fatalf("cut after a whole character: %+v", f)
	}
	if f, _ := ReadFile(w, "", filepath.Join(repo, "img.bin"), 0); !f.Binary || f.Text != "" || f.Path != "img.bin" {
		t.Fatalf("binary by absolute path: %+v", f)
	}
	if f, err := ReadFile(w, "", "link", 0); err != nil || f.Link == "" || strings.Contains(f.Text, "s3cret") {
		t.Fatalf("link: %+v %v", f, err)
	}
	os.Link(filepath.Join(outside, "secret"), filepath.Join(repo, "hard"))
	syscall.Mkfifo(filepath.Join(repo, "fifo"), 0o600)
	for name, p := range map[string]string{
		"a hard link":               "hard",
		"a FIFO":                    "fifo",
		"git's directory, any case": ".GIT/config",
		"through a linked dir":      "out/secret",
		"leaving":                   "../x",
		"git's directory":           ".git/config",
		"a directory":               "sub",
		"missing":                   "nope.txt",
		"absolute elsewhere":        filepath.Join(outside, "secret"),
	} {
		if f, err := ReadFile(w, "", p, 0); err == nil || strings.Contains(f.Text, "s3cret") {
			t.Errorf("%s: %+v %v", name, f, err)
		}
	}
}
