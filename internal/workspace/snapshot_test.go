package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

// Snapshots chain the working tree at turn boundaries: a diff between two
// is exactly what happened in between, and blame over the chain says which
// turn wrote a line of the workspace's diff.
func TestSnapshotsAndProvenance(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	w := store.Workspace{ID: "ws1", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.Path, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snap := func() string {
		t.Helper()
		c, err := Snapshot(w, "snap", []string{".env"})
		if err != nil || c[r.RepoID] == "" {
			t.Fatalf("snapshot: %v %v", c, err)
		}
		return c[r.RepoID]
	}
	write("a.txt", "one\n")
	write(".env", "SECRET=1\n")
	big := make([]byte, MaxSnapshotFile+1)
	os.WriteFile(filepath.Join(r.Path, "dump.bin"), big, 0o644)
	os.MkdirAll(filepath.Join(r.Path, "out"), 0o755)
	os.WriteFile(filepath.Join(r.Path, "out", "big.bin"), big, 0o644) // in a new directory too
	start := snap()                                                   // the person wrote line one before the prompt
	if again := snap(); again != start {
		t.Fatal("an unchanged tree must reuse the last snapshot")
	}
	tree := run(t, r.Path, "ls-tree", "-r", "--name-only", start)
	if strings.Contains(tree, ".env") || strings.Contains(tree, "dump.bin") || strings.Contains(tree, "big.bin") || !strings.Contains(tree, "a.txt") {
		t.Fatalf("snapshot tree:\n%s", tree)
	}
	write("a.txt", "one\ntwo\n") // the turn
	end := snap()
	write("a.txt", "one\ntwo\nthree\n") // the person again, after the turn

	// The turn alone: from its start to its end snapshot.
	d := Diff(w, DiffOptions{Patch: true, From: map[string]string{r.RepoID: start}, To: map[string]string{r.RepoID: end}})
	if len(d) != 1 || !strings.Contains(d[0].Patch, "+two") || strings.Contains(d[0].Patch, "+one") || strings.Contains(d[0].Patch, "three") || len(d[0].Untracked) != 0 {
		t.Fatalf("turn diff: %+v", d)
	}
	// The whole branch, with who wrote what: 42 is the turn's seq.
	d = Diff(w, DiffOptions{Patch: true, TurnOf: map[string]TurnRef{end: {Seq: 42, Session: "s"}}})
	var hunk *Hunk
	for i := range d[0].Hunks {
		if d[0].Hunks[i].Path == "a.txt" {
			hunk = &d[0].Hunks[i]
		}
	}
	if hunk == nil || !slices.Equal(hunk.Turns, []int64{0, 42}) || !slices.Equal(hunk.TurnRefs, []TurnRef{{Seq: 42, Session: "s"}}) || hunk.NewStart != 1 || hunk.NewLines != 3 {
		t.Fatalf("provenance: %+v", d[0].Hunks)
	}
	// Uncommitted, against HEAD: the same file, all lines new.
	head := strings.TrimSpace(run(t, r.Path, "rev-parse", "HEAD"))
	if d := Diff(w, DiffOptions{From: map[string]string{r.RepoID: head}}); len(d) != 1 || !slices.Contains(d[0].Files, "a.txt") {
		t.Fatalf("uncommitted: %+v", d)
	}
	// What the branch committed (scope commits): HEAD against the base,
	// without what is uncommitted or untracked; its provenance blames the
	// committed lines over the snapshot chain.
	run(t, r.Path, "add", "a.txt")
	run(t, r.Path, "commit", "-qm", "three lines")
	write("a.txt", "one\ntwo\nthree\nfour\n")
	write("loose.txt", "x\n")
	d = Diff(w, DiffOptions{Patch: true, Committed: true, Uncommitted: true, TurnOf: map[string]TurnRef{end: {Seq: 42, Session: "s"}}})
	if len(d) != 1 || d[0].Error != "" || !slices.Equal(d[0].Files, []string{"a.txt"}) || len(d[0].Untracked) != 0 ||
		!strings.Contains(d[0].Patch, "+three") || strings.Contains(d[0].Patch, "four") || d[0].Numstat[0].Uncommitted || d[0].Numstat[0].Added != 3 {
		t.Fatalf("committed: %+v", d)
	}
	if h := d[0].Hunks; len(h) != 1 || !slices.Equal(h[0].Turns, []int64{0, 42}) || !slices.Equal(h[0].TurnRefs, []TurnRef{{Seq: 42, Session: "s"}}) {
		t.Fatalf("committed provenance: %+v", h)
	}
	os.Remove(filepath.Join(r.Path, "loose.txt"))
	if err := DropSnapshots(r.Path, w.ID); err != nil {
		t.Fatal(err)
	}
	if out, _ := gitOut(r.Path, "rev-parse", "--verify", "--quiet", SnapshotRef(w.ID)); strings.TrimSpace(out) != "" {
		t.Fatal("snapshot ref still there")
	}
}

func TestParseHunks(t *testing.T) {
	t.Parallel()
	patch := "diff --git a/x.go b/x.go\nindex 1..2 100644\n--- a/x.go\n+++ b/x.go\n@@ -1,2 +1,3 @@ func\n a\n+b\n c\n@@ -10 +11,0 @@\n-gone\n" +
		"diff --git a/new file.txt b/new file.txt\nnew file mode 100644\n--- /dev/null\n+++ b/new file.txt\n@@ -0,0 +1,2 @@\n+x\n+y\n"
	h := ParseHunks(patch)
	if len(h) != 3 || h[0].Path != "x.go" || !slices.Equal(h[0].added, []int{2}) || h[1].NewLines != 0 || len(h[1].added) != 0 ||
		h[2].Path != "new file.txt" || !slices.Equal(h[2].added, []int{1, 2}) || h[1].OldStart != 10 || h[1].OldLines != 1 ||
		len(h[0].removed) != 0 || !slices.Equal(h[1].removed, []int{10}) || h[1].oldPath != "x.go" || h[2].oldPath != "" {
		t.Fatalf("hunks: %+v", h)
	}
}

// TurnLines count per file and finished turn the lines that turn added
// and removed: blame over the snapshot chain for the + lines, blame
// --reverse for the - lines. What the person did between turns, and what
// the running turn did, count for no turn.
func TestTurnLines(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	w := store.Workspace{ID: "ws1", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.Path, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snap := func() string {
		t.Helper()
		c, err := Snapshot(w, "snap", nil)
		if err != nil || c[r.RepoID] == "" {
			t.Fatalf("snapshot: %v %v", c, err)
		}
		return c[r.RepoID]
	}
	write("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\n")
	write("b.txt", "keep\ngone\n")
	s0 := snap()                               // the session's first turn begins
	write("a.txt", "1\nx\n3\n4\n5\n6\n7\n8\n") // turn 10: 2 becomes x
	write("b.txt", "keep\n")                   // and drops a line
	e10 := snap()
	write("a.txt", "1\nx\n3\n4\n5\n6\n7\n") // the person, between turns: 8 goes
	s20 := snap()
	write("a.txt", "1\nx\n3\ny\nz\n5\n6\n7\n") // turn 20: 4 becomes y and z
	e20 := snap()
	write("a.txt", "1\nx\n3\ny\nz\n5\n6\n7\nw\n") // the running turn
	turnOf := map[string]TurnRef{e10: {Seq: 10, Session: "s"}, e20: {Seq: 20, Session: "s"}}

	// The session up to now (the working tree).
	d := Diff(w, DiffOptions{Patch: true, From: map[string]string{r.RepoID: s0}, TurnOf: turnOf})
	want := []TurnLines{
		{Path: "a.txt", Turn: 10, Session: "s", Added: 1, Deleted: 1},
		{Path: "a.txt", Turn: 20, Session: "s", Added: 2, Deleted: 1},
		{Path: "b.txt", Turn: 10, Session: "s", Deleted: 1},
	}
	if len(d) != 1 || !reflect.DeepEqual(d[0].TurnLines, want) {
		t.Fatalf("session: %+v\n%s", d, d[0].Patch)
	}
	// One turn: from the snapshot before it to its end.
	d = Diff(w, DiffOptions{Patch: true, From: map[string]string{r.RepoID: s20}, To: map[string]string{r.RepoID: e20}, TurnOf: turnOf})
	if want := []TurnLines{{Path: "a.txt", Turn: 20, Session: "s", Added: 2, Deleted: 1}}; len(d) != 1 || !reflect.DeepEqual(d[0].TurnLines, want) {
		t.Fatalf("turn: %+v", d)
	}
	// Without provenance, no counts.
	if d := Diff(w, DiffOptions{Patch: true, From: map[string]string{r.RepoID: s0}}); len(d) != 1 || d[0].TurnLines != nil {
		t.Fatalf("without provenance: %+v", d[0].TurnLines)
	}
	// From a commit off the chain, who removed a line cannot be known: a
	// file with removed lines gets no counts, one with only added lines
	// keeps them.
	run(t, r.Path, "add", "-A")
	run(t, r.Path, "commit", "-qm", "off the chain")
	write("a.txt", "1\nx\n3\ny\n5\n6\n7\nw\n") // z goes again
	write("b.txt", "keep\nnew\n")
	e30 := snap()
	turnOf[e30] = TurnRef{Seq: 30, Session: "s"}
	head := strings.TrimSpace(run(t, r.Path, "rev-parse", "HEAD"))
	d = Diff(w, DiffOptions{Patch: true, From: map[string]string{r.RepoID: head}, TurnOf: turnOf})
	if want := []TurnLines{{Path: "b.txt", Turn: 30, Session: "s", Added: 1}}; len(d) != 1 || !reflect.DeepEqual(d[0].TurnLines, want) {
		t.Fatalf("off the chain: %+v\n%s", d[0].TurnLines, d[0].Patch)
	}
}

// The per-file blames run a few at a time (maxBlameParallel). With more
// files than that, several batches run at once; the result must be the
// serial one: every file's added lines count for the turn that wrote them,
// and no file's counts leak into another's.
func TestProvenanceParallelManyFiles(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	w := store.Workspace{ID: "ws1", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.Path, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snap := func() string {
		t.Helper()
		c, err := Snapshot(w, "snap", nil)
		if err != nil || c[r.RepoID] == "" {
			t.Fatalf("snapshot: %v %v", c, err)
		}
		return c[r.RepoID]
	}
	const n = 10 // more than maxBlameParallel: the blames run in several batches
	for i := range n {
		write(fmt.Sprintf("f%02d.txt", i), "1\n2\n3\n")
	}
	s0 := snap()
	for i := range n {
		write(fmt.Sprintf("f%02d.txt", i), "1\nTURN10\n2\n3\n")
	}
	e10 := snap()
	for i := range n {
		write(fmt.Sprintf("f%02d.txt", i), "1\nTURN10\nTURN20\n2\n3\n")
	}
	e20 := snap()
	turnOf := map[string]TurnRef{e10: {Seq: 10, Session: "s"}, e20: {Seq: 20, Session: "s"}}

	d := Diff(w, DiffOptions{Patch: true, From: map[string]string{r.RepoID: s0}, TurnOf: turnOf})
	if len(d) != 1 || d[0].Error != "" {
		t.Fatalf("diff: %+v", d)
	}
	// Each file gained exactly one line in turn 10 and one in turn 20.
	got := map[string][2]int{}
	for _, tl := range d[0].TurnLines {
		v := got[tl.Path]
		switch tl.Turn {
		case 10:
			v[0] += tl.Added
		case 20:
			v[1] += tl.Added
		default:
			t.Errorf("%s: unexpected turn %d", tl.Path, tl.Turn)
		}
		got[tl.Path] = v
	}
	for i := range n {
		p := fmt.Sprintf("f%02d.txt", i)
		if got[p] != [2]int{1, 1} {
			t.Fatalf("%s: turn lines %v, want [1 1]\nall: %+v", p, got[p], d[0].TurnLines)
		}
	}
	// Every file's hunks together carry both turns (however git splits them).
	seen := map[string][2]bool{}
	for _, h := range d[0].Hunks {
		v := seen[h.Path]
		for _, t := range h.Turns {
			switch t {
			case 10:
				v[0] = true
			case 20:
				v[1] = true
			}
		}
		seen[h.Path] = v
	}
	for i := range n {
		p := fmt.Sprintf("f%02d.txt", i)
		if seen[p] != [2]bool{true, true} {
			t.Fatalf("%s: hunk turns %v, want both 10 and 20", p, seen[p])
		}
	}
}

func TestSnapshotFiles(t *testing.T) {
	t.Parallel()
	repo, r := worktreeRepo(t)
	dir := filepath.Join(r.Path, "folder")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "[old].txt"), []byte("aécd"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	w := store.Workspace{ID: "files", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	commits, err := Snapshot(w, "files", nil)
	if err != nil {
		t.Fatal(err)
	}
	commit := commits[r.RepoID]
	r.Path = repo
	files, err := SnapshotFiles(t.Context(), r, commit, "folder")
	if err != nil || len(files.Entries) != 2 || files.Entries[0].Path != "folder/[old].txt" {
		t.Fatalf("snapshot directory: %+v, %v", files, err)
	}
	file, err := SnapshotFile(t.Context(), r, commit, "folder/[old].txt", 2)
	if err != nil || !file.Truncated || file.Text != "a" || file.Size != 5 {
		t.Fatalf("snapshot preview: %+v, %v", file, err)
	}
	link, err := SnapshotFile(t.Context(), r, commit, "folder/link", 0)
	if err != nil || link.Link != "/etc/hosts" || link.Text != "" {
		t.Fatalf("snapshot link: %+v, %v", link, err)
	}
}
