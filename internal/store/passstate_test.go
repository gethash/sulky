package store

import (
	"path/filepath"
	"testing"
)

// The index pass keeps the agent's own ACP session as folded where it
// stopped, so the next pass reads on in the same process epoch, not with
// the session's current id (which a later reclaim may have changed).
func TestIndexPassStateRoot(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','feat','worktree','/w1',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,last_event_seq) VALUES('s1','w1','claude','subscription','sulky','stopped',1,1,9)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := s.IndexPassState("s1"); err != nil || p != (PassState{}) {
		t.Fatalf("before a pass: %+v %v", p, err)
	}
	for _, want := range []PassState{{ClosesRuns: true, Status: "awaiting_input", Root: "acp-1"}, {Status: "running", Root: "acp-2"}} {
		if err := s.AddSearchPass("s1", nil, nil, want, 1, 1); err != nil {
			t.Fatal(err)
		}
		if p, err := s.IndexPassState("s1"); err != nil || p != want {
			t.Fatalf("pass state: %+v %v, want %+v", p, err, want)
		}
	}
}
