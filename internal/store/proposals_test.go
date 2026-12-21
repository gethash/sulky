package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestSpawnedWorkspaces returns only the active workspaces the agents of
// the planner workspace's sessions started, oldest first: workspaces a
// person started, ones a session of another workspace started and
// archived ones stay out.
func TestSpawnedWorkspaces(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.UpsertProject(Project{ID: "p", Name: "P", Harness: "claude"}, nil); err != nil {
		t.Fatal(err)
	}
	mk := func(id, name, spawnedBy string, at int64) {
		t.Helper()
		if err := s.CreateWorkspace(Workspace{ID: id, ProjectID: "p", Name: name, Kind: KindWorktree, Path: "/w/" + id, SpawnedBy: spawnedBy, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	mk("planner", "planner", "", 10)
	mk("other", "other", "", 20)
	mkSession := func(id, wsID string) {
		t.Helper()
		if err := s.CreateSession(Session{ID: id, WorkspaceID: wsID, Harness: "claude", AuthMode: "subscription", Driver: "sulky", State: "stopped"}); err != nil {
			t.Fatal(err)
		}
	}
	mkSession("s-planner", "planner")
	mkSession("s-other", "other")
	mk("kid-late", "kid-late", "s-planner", 300)
	mk("kid-early", "kid-early", "s-planner", 100)
	mk("kid-other-session", "kid-other-session", "s-other", 200) // a session of another workspace
	mk("kid-person", "kid-person", "", 50)                       // a person started it
	mk("kid-archived", "kid-archived", "s-planner", 400)
	if err := s.ArchiveWorkspace("kid-archived", ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.SpawnedWorkspaces("planner")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, w := range got {
		names = append(names, w.Name)
	}
	if want := "kid-early,kid-late"; strings.Join(names, ",") != want {
		t.Fatalf("spawned %s, want %s", strings.Join(names, ","), want)
	}
	// A workspace without sessions starts nothing.
	if got, err := s.SpawnedWorkspaces("nobody"); err != nil || len(got) != 0 {
		t.Fatalf("planner without sessions: %v %v", got, err)
	}
}
