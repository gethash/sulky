package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// RestoreTree makes the working tree hold what `to` holds, where `from` is
// what it has now: files that differ are written, files only in `from` are
// removed, files in neither stay. The index is reset to HEAD, so the
// restored state shows as uncommitted changes and HEAD stays put.
func TestRestoreTree(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// commit A: a.txt v1, b.txt
	write("a.txt", "v1\n")
	write("b.txt", "b\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "A")
	a := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD"))
	// commit B: a.txt v2, c.txt added, b.txt deleted
	write("a.txt", "v2\n")
	run(t, repo, "rm", "-q", "b.txt")
	write("c.txt", "c\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "B")
	b := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD"))
	// a file in neither commit stays
	write("untracked.txt", "keep\n")

	changed, err := RestoreTree(repo, b, a)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(changed)
	if want := []string{"a.txt", "b.txt", "c.txt"}; !slices.Equal(changed, want) {
		t.Fatalf("changed = %v, want %v", changed, want)
	}
	if got, err := os.ReadFile(filepath.Join(repo, "a.txt")); err != nil || string(got) != "v1\n" {
		t.Errorf("a.txt = %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(repo, "b.txt")); err != nil || string(got) != "b\n" {
		t.Errorf("b.txt = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "c.txt")); !os.IsNotExist(err) {
		t.Errorf("c.txt should be gone: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(repo, "untracked.txt")); err != nil || string(got) != "keep\n" {
		t.Errorf("untracked.txt = %q, %v", got, err)
	}
	// HEAD stays at B; the restored state shows as uncommitted changes
	if head := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD")); head != b {
		t.Errorf("HEAD = %s, want %s", head, b)
	}
	st := run(t, repo, "status", "--porcelain")
	for _, want := range []string{" M a.txt", " D c.txt", "?? b.txt"} {
		if !strings.Contains(st, want) {
			t.Errorf("status lacks %q:\n%s", want, st)
		}
	}

	// from == to: nothing changes
	if changed, err := RestoreTree(repo, a, a); err != nil || changed != nil {
		t.Fatalf("no-op restore: %v %v", changed, err)
	}
	// a commit that is not there fails
	if _, err := RestoreTree(repo, "no-such-commit", a); err == nil {
		t.Fatal("RestoreTree with a missing commit did not fail")
	}
}

// CheckoutAt points a fresh worktree at a commit: HEAD and the working tree
// move to it; a commit that is not there fails.
func TestCheckoutAt(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "A")
	a := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "commit", "-qam", "B")

	if err := CheckoutAt(repo, a); err != nil {
		t.Fatal(err)
	}
	if head := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD")); head != a {
		t.Errorf("HEAD = %s, want %s", head, a)
	}
	if got, err := os.ReadFile(filepath.Join(repo, "a.txt")); err != nil || string(got) != "v1\n" {
		t.Errorf("a.txt = %q, %v", got, err)
	}
	if err := CheckoutAt(repo, "no-such-commit"); err == nil {
		t.Fatal("CheckoutAt with a missing commit did not fail")
	}
}
