package store

import (
	"path/filepath"
	"testing"
)

// SetSessionStop and SetForkedFrom record the stop a session folds to and
// the session it was forked from; an empty value clears the column, a
// missing session changes nothing.
func TestSessionStopAndForkedFrom(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/a',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES
			('s1','w','claude','subscription','sulky','running',1,1),
			('s2','w','claude','subscription','sulky','running',1,2)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// A stop, updated (the last keeps), then cleared.
	if err := s.SetSessionStop("s1", "plan"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionStop("s1", "ask"); err != nil {
		t.Fatal(err)
	}
	if x, err := s.Session("s1"); err != nil || x.Stop != "ask" {
		t.Fatalf("stop: %+v %v", x, err)
	}
	if err := s.SetSessionStop("s1", ""); err != nil {
		t.Fatal(err)
	}
	if x, err := s.Session("s1"); err != nil || x.Stop != "" {
		t.Fatalf("cleared stop: %+v %v", x, err)
	}
	// A fork records the session it was copied from.
	if err := s.SetForkedFrom("s2", "s1"); err != nil {
		t.Fatal(err)
	}
	if x, err := s.Session("s2"); err != nil || x.ForkedFrom != "s1" {
		t.Fatalf("forked from: %+v %v", x, err)
	}
	// A fork row pointing at a missing session: the column has no foreign
	// key (a purged source must not break the fork's row), so the store
	// keeps the reference as it is.
	if err := s.SetForkedFrom("s2", "ghost"); err != nil {
		t.Fatal(err)
	}
	if x, err := s.Session("s2"); err != nil || x.ForkedFrom != "ghost" {
		t.Fatalf("dangling fork: %+v %v", x, err)
	}
	// An empty value clears it.
	if err := s.SetForkedFrom("s2", ""); err != nil {
		t.Fatal(err)
	}
	if x, err := s.Session("s2"); err != nil || x.ForkedFrom != "" {
		t.Fatalf("cleared fork: %+v %v", x, err)
	}
	// A missing session changes nothing and is no error.
	if err := s.SetSessionStop("nope", "plan"); err != nil {
		t.Fatalf("missing session: %v", err)
	}
	if err := s.SetForkedFrom("nope", "s1"); err != nil {
		t.Fatalf("missing session: %v", err)
	}
}
