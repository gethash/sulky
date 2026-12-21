package store

import (
	"errors"
	"path/filepath"
	"testing"
)

// SetWorkspaceTitle: the person's title wins until they hand it back; an
// empty title gives the workspace the title of its newest session that has
// one. Updating twice keeps the last.
func TestSetWorkspaceTitle(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES
			('w','p','feat','worktree','/w',1),('plain','p','plain','main','/a',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,title) VALUES
			('s1','w','claude','subscription','sulky','stopped',1,10,'agent one'),
			('s2','w','claude','subscription','sulky','stopped',1,20,'agent two'),
			('s3','w','claude','subscription','sulky','stopped',1,30,NULL)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// The person's title, updated twice, keeps the last.
	if err := s.SetWorkspaceTitle("w", "mine"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorkspaceTitle("w", "mine again"); err != nil {
		t.Fatal(err)
	}
	w, err := s.Workspace("w")
	if err != nil || w.Title != "mine again" || !w.TitleByPerson {
		t.Fatalf("person's title: %+v %v", w, err)
	}
	// An empty title hands it back to the agent: the newest session with
	// a title (s3, the newest, has none).
	if err := s.SetWorkspaceTitle("w", ""); err != nil {
		t.Fatal(err)
	}
	if w, err := s.Workspace("w"); err != nil || w.Title != "agent two" || w.TitleByPerson {
		t.Fatalf("handed back: %+v %v", w, err)
	}
	// A workspace without a titled session gets none back.
	if err := s.SetWorkspaceTitle("plain", ""); err != nil {
		t.Fatal(err)
	}
	if w, err := s.Workspace("plain"); err != nil || w.Title != "" || w.TitleByPerson {
		t.Fatalf("no session titles: %+v %v", w, err)
	}
	// A workspace that does not exist is not found.
	if err := s.SetWorkspaceTitle("nope", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing workspace: %v", err)
	}
}

// Terminal titles: set, updated in place (also to another workspace),
// removed by an empty title; the map is empty, not missing, without any.
func TestTerminalTitles(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Without any the map is empty.
	titles, err := s.TerminalTitles()
	if err != nil || len(titles) != 0 {
		t.Fatalf("empty: %v %v", titles, err)
	}
	if err := s.SetTerminalTitle("w:term1", "w", "Build"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTerminalTitle("w:term2", "w", "Test"); err != nil {
		t.Fatal(err)
	}
	titles, err = s.TerminalTitles()
	if err != nil || len(titles) != 2 || titles["w:term1"] != "Build" || titles["w:term2"] != "Test" {
		t.Fatalf("titles: %v %v", titles, err)
	}
	// Updated in place, also to another workspace.
	if err := s.SetTerminalTitle("w:term1", "w2", "Run"); err != nil {
		t.Fatal(err)
	}
	titles, err = s.TerminalTitles()
	if err != nil || len(titles) != 2 || titles["w:term1"] != "Run" || titles["w:term2"] != "Test" {
		t.Fatalf("updated: %v %v", titles, err)
	}
	var ws string
	if err := s.db.QueryRow(`SELECT workspace_id FROM terminal_title WHERE id='w:term1'`).Scan(&ws); err != nil || ws != "w2" {
		t.Fatalf("workspace of the title: %q %v", ws, err)
	}
	// An empty title removes it; removing a missing one is no error.
	if err := s.SetTerminalTitle("w:term1", "w", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTerminalTitle("gone", "w", ""); err != nil {
		t.Fatalf("removing a missing title: %v", err)
	}
	titles, err = s.TerminalTitles()
	if err != nil || len(titles) != 1 || titles["w:term2"] != "Test" {
		t.Fatalf("after removal: %v %v", titles, err)
	}
}
