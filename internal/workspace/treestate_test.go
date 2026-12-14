package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/store"
)

// TestParseStatusV2: ordinary, renamed, unmerged and untracked records;
// a rename's source; ignored files, headers and submodules left out.
func TestParseStatusV2(t *testing.T) {
	h := "0123456789012345678901234567890123456789"
	in := "# branch.oid " + h + "\x00" +
		"1 .M N... 100644 100644 100644 " + h + " " + h + " a b.txt\x00" +
		"2 R. N... 100644 100644 100644 " + h + " " + h + " R100 new.txt\x00old.txt\x00" +
		"u UU N... 100644 100644 100644 100644 " + h + " " + h + " " + h + " c.txt\x00" +
		"1 .M S.M. 160000 160000 160000 " + h + " " + h + " mod\x00" +
		"? dir/d.txt\x00" +
		"! build/x\x00"
	got := parseStatusV2(in)
	var paths []string
	for _, e := range got {
		paths = append(paths, e.path+"<"+e.old)
	}
	if !slices.Equal(paths, []string{"a b.txt<", "new.txt<old.txt", "c.txt<", "dir/d.txt<"}) {
		t.Fatalf("paths: %v", paths)
	}
	if got[0].status != "1 .M N... 100644 100644 100644 "+h+" "+h || got[3].status != "?" {
		t.Fatalf("status: %+v", got)
	}
}

// TestChangedFiles: what counts as changed between two pictures.
func TestChangedFiles(t *testing.T) {
	const from, to = 100, 200
	before := TreeState{Files: map[string]TreeFile{
		"same.txt":    {Status: "?", Size: 3, MTime: 50, CTime: 50},
		"written.txt": {Status: "?", Size: 3, MTime: 50, CTime: 50},
		"rewrite.txt": {Status: "1", Size: 3, MTime: 50, CTime: 50, Hash: "h"},
		"deleted.txt": {Status: "?", Size: 3, MTime: 50, CTime: 50},
		"gone.txt":    {Status: "1", Gone: true},
		"staged.txt":  {Status: "?", Size: 3, MTime: 50, CTime: 50},
		"late.txt":    {Status: "?", Size: 3, MTime: 50, CTime: 50},
	}}
	after := TreeState{Files: map[string]TreeFile{
		"same.txt":    {Status: "?", Size: 3, MTime: 50, CTime: 50},
		"written.txt": {Status: "?", Size: 4, MTime: 150, CTime: 150},
		"rewrite.txt": {Status: "1", Size: 3, MTime: 150, CTime: 150, Hash: "h"}, // the same bytes again
		"deleted.txt": {Gone: true},
		"gone.txt":    {Status: "1", Gone: true},
		"staged.txt":  {Status: "1", Size: 3, MTime: 50, CTime: 50}, // git add: only its status
		"late.txt":    {Status: "?", Size: 9, MTime: 250, CTime: 250},
		"new.txt":     {Status: "?", Size: 1, MTime: 120, CTime: 120},
		"moved.txt":   {Status: "2", Size: 1, MTime: 10, CTime: 130}, // a rename keeps the modification time
		"removed.txt": {Status: "1", Gone: true},                     // clean before: HEAD's
		"old.txt":     {Status: "1", Size: 1, MTime: 10, CTime: 10},  // dirty only now, not written in between
	}}
	got := ChangedFiles(before, after, from, to)
	if !slices.Equal(got, []string{"deleted.txt", "moved.txt", "new.txt", "removed.txt", "written.txt"}) {
		t.Fatalf("changed: %v", got)
	}
	if before.WrittenSince(from) || !after.WrittenSince(from) {
		t.Fatal("written since")
	}
}

// TestTreeStateAroundACommand pictures a real repo before and after what
// a shell command does: new, changed, deleted and renamed files count;
// staging, a commit and rewriting the same bytes do not; a checkout
// counts the files it changed.
//
// Linux stamps a file with a coarse clock that can lag time.Now() by a
// tick, so a file written right after from may carry an older ctime: the
// windows widen by slack, as shellFiles widens them by shellSlack.
func TestTreeStateAroundACommand(t *testing.T) {
	t.Parallel()
	const slack = int64(20 * time.Millisecond)
	dir := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(dir, 0o755)
	gitInit(t, dir)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"clean.txt", "dirty.txt", "same.txt", "mv.txt"} {
		write(f, f+"\n")
	}
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-qm", "files")
	write("dirty.txt", "changed\n")
	write("same.txt", "rewritten\n")
	write("untracked.txt", "u\n")
	r := store.WorkspaceRepo{RepoID: "p/r", Path: dir, IsGit: true}

	snap := func(prev *TreeState) TreeState {
		t.Helper()
		s, err := ReadTreeState(r, prev)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snap(nil)
	from := time.Now().UnixNano()
	if before.WrittenSince(from) {
		t.Fatal("before written since its own start")
	}
	write("clean.txt", "now dirty\n")
	write("same.txt", "rewritten\n") // the same bytes
	write("new.txt", "n\n")
	os.Remove(filepath.Join(dir, "untracked.txt"))
	run(t, dir, "add", "dirty.txt")
	run(t, dir, "mv", "mv.txt", "moved.txt")
	after := snap(&before)
	to := time.Now().UnixNano()
	if got := ChangedFiles(before, after, from-slack, to+slack); !slices.Equal(got, []string{"clean.txt", "moved.txt", "mv.txt", "new.txt", "untracked.txt"}) {
		t.Fatalf("changed by the command: %v", got)
	}

	// A commit of all of it changes no file.
	before = snap(nil)
	from = time.Now().UnixNano()
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "all")
	after = snap(&before)
	if got := ChangedFiles(before, after, from-slack, time.Now().UnixNano()+slack); len(got) != 0 {
		t.Fatalf("changed by a commit: %v", got)
	}

	// A checkout: clean before and after, yet changed.
	run(t, dir, "checkout", "-q", "-b", "other")
	write("clean.txt", "other\n")
	run(t, dir, "commit", "-qam", "other")
	run(t, dir, "checkout", "-q", "trunk")
	before = snap(nil)
	from = time.Now().UnixNano()
	run(t, dir, "checkout", "-q", "other")
	after = snap(&before)
	if got := ChangedFiles(before, after, from-slack, time.Now().UnixNano()+slack); !slices.Equal(got, []string{"clean.txt"}) {
		t.Fatalf("changed by a checkout: %v", got)
	}
}
