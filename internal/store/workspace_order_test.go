package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// Workspaces list main first, then the newest first; a main created after
// the others (recreated after an archive) still comes first, and workspaces
// created in the same millisecond come newest insertion first.
func TestWorkspacesNewestFirst(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.UpsertProject(Project{ID: "p", Name: "P", Harness: "claude"}, []Repo{{ID: "p/a", ProjectID: "p", Name: "a", Path: "/a", IsGit: true}}); err != nil {
		t.Fatal(err)
	}
	mk := func(id, name, kind string, at int64) {
		t.Helper()
		if err := s.CreateWorkspace(Workspace{ID: id, ProjectID: "p", Name: name, Kind: kind, Path: "/w/" + id, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	mk("w1", "zeta", KindWorktree, 100)
	mk("w2", "alpha", KindWorktree, 300)
	mk("w3", "mid", KindWorktree, 200)
	mk("w4", "same-1", KindWorktree, 400)
	mk("w5", "same-2", KindWorktree, 400)
	mk("w6", "main", KindMain, 500) // recreated: the newest, still first
	wss, err := s.Workspaces("p")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, w := range wss {
		names = append(names, w.Name)
	}
	if want := "main,same-2,same-1,alpha,mid,zeta"; strings.Join(names, ",") != want {
		t.Fatalf("order %s, want %s", strings.Join(names, ","), want)
	}
	rows, err := s.Board()
	if err != nil || len(rows) != 6 || rows[0].Workspace.Name != "main" || rows[1].Workspace.Name != "same-2" {
		t.Fatalf("board: %v %v", rows, err)
	}
}
