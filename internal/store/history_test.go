package store

import (
	"errors"
	"path/filepath"
	"testing"
)

// Archived workspaces: newest archived first, paged by archived_at, the
// newest of a name, and restored_from kept with a workspace.
func TestArchivedWorkspaces(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.UpsertProject(Project{ID: "p", Name: "P", Harness: "claude"}, []Repo{{ID: "p/a", ProjectID: "p", Name: "a", Path: "/a", IsGit: true}}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertProject(Project{ID: "q", Name: "Q", Harness: "claude"}, nil); err != nil {
		t.Fatal(err)
	}
	mk := func(id, project, name string, archivedAt int64) {
		t.Helper()
		w := Workspace{ID: id, ProjectID: project, Name: name, Kind: KindWorktree, Path: "/w/" + id,
			Repos: []WorkspaceRepo{{RepoID: "p/a", Path: "/w/" + id + "/a", Branch: "sulky/" + name, IsWorktree: true, CreatedBranch: true}}}
		if err := s.CreateWorkspace(w); err != nil {
			t.Fatal(err)
		}
		if archivedAt > 0 {
			if _, err := s.db.Exec(`UPDATE workspace SET archived_at=?, state='archived' WHERE id=?`, archivedAt, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("w1", "p", "feat", 100)
	mk("w2", "p", "feat", 200)
	mk("w3", "p", "other", 300)
	mk("w4", "q", "feat", 400)
	mk("w5", "p", "feat", 0) // active, the name again
	if err := s.CreateWorkspace(Workspace{ID: "w6", ProjectID: "p", Name: "back", Kind: KindWorktree, Path: "/w/w6", RestoredFrom: "w3"}); err != nil {
		t.Fatal(err)
	}

	ids := func(ws []Workspace) (out []string) {
		for _, w := range ws {
			out = append(out, w.ID)
		}
		return out
	}
	all, err := s.ArchivedWorkspaces("", 0, 0)
	if err != nil || len(all) != 4 || all[0].ID != "w4" || all[3].ID != "w1" || all[0].ArchivedAt != 400 || len(all[1].Repos) != 1 {
		t.Fatalf("all archived: %v %v", ids(all), err)
	}
	page, _ := s.ArchivedWorkspaces("p", 0, 2)
	if got := ids(page); len(got) != 2 || got[0] != "w3" || got[1] != "w2" {
		t.Fatalf("first page: %v", got)
	}
	page, _ = s.ArchivedWorkspaces("p", page[1].ArchivedAt, 2)
	if got := ids(page); len(got) != 1 || got[0] != "w1" {
		t.Fatalf("second page: %v", got)
	}
	if w, err := s.ArchivedByName("p", "feat"); err != nil || w.ID != "w2" || len(w.Repos) != 1 {
		t.Fatalf("newest archived feat: %+v %v", w, err)
	}
	if _, err := s.ArchivedByName("p", "back"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an active name is no archived one: %v", err)
	}
	if w, err := s.Workspace("w6"); err != nil || w.RestoredFrom != "w3" {
		t.Fatalf("restored_from: %+v %v", w, err)
	}
	if active, _ := s.Workspaces("p"); len(active) != 2 {
		t.Fatalf("active: %v", ids(active))
	}

	if err := s.SetPendingStart("w6", []byte(`{"prompt":"start"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveWorkspace("w6", ArchivedByAuto); err != nil {
		t.Fatal(err)
	}
	if w, err := s.Workspace("w6"); err != nil || w.ArchivedBy != ArchivedByAuto {
		t.Fatalf("archived by the sweep: %+v %v", w, err)
	}
	if w, err := s.Workspace("w1"); err != nil || w.ArchivedBy != "" {
		t.Fatalf("archived by the person: %+v %v", w, err)
	}
	if err := s.SetPendingStart("w6", []byte(`{"prompt":"late start"}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived workspace accepted a pending start: %v", err)
	}
	if err := s.SetWorkspaceState("w6", WSReady, ""); err != nil {
		t.Fatal(err)
	}
	if w, err := s.Workspace("w6"); err != nil || w.State != WSArchived || w.StartPending {
		t.Fatalf("late setup writes changed archived workspace: %+v %v", w, err)
	}
}
