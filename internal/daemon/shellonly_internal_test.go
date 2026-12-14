package daemon

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

// shellOnly counts per turn the files only shell calls wrote: a file an
// edit tool call of the same turn named counts there already, also when
// the harness named it through the resolved path and the shell write is
// recorded under the configured one; rows after the last end count
// under 0.
func TestShellOnly(t *testing.T) {
	real := t.TempDir()
	os.MkdirAll(filepath.Join(real, "site"), 0o755)
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	real, _ = filepath.EvalSymlinks(real)
	w := store.Workspace{Repos: []store.WorkspaceRepo{{RepoID: "web/site", Path: filepath.Join(link, "site")}}}
	cfg, rsl := filepath.Join(link, "site"), filepath.Join(real, "site")
	edits := []store.TurnEdit{
		{Seq: 2, Path: rsl + "/a.txt"},                      // turn 5: an edit tool call, resolved
		{Seq: 3, Path: cfg + "/a.txt", Shell: true},         // the same file by the shell
		{Seq: 4, Path: cfg + "/b.txt", Shell: true},         // only the shell
		{Seq: 7, Path: cfg + "/c.txt", Shell: true},         // turn 9
		{Seq: 8, Path: "x", Repo: "web/site", Rel: "c.txt"}, // resolved by the daemon: the same file
		{Seq: 11, Path: cfg + "/d.txt", Shell: true},        // after the last end
		{Seq: 12, Path: cfg + "/d.txt", Shell: true},        // twice
	}
	got := shellOnly(w, edits, []int64{5, 9})
	if want := map[int64]int{5: 1, 0: 1}; !maps.Equal(got, want) {
		t.Fatalf("shell-only files %v, want %v", got, want)
	}
}
