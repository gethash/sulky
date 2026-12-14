package store

import (
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/msg"
)

// A session the system took down turns from error to stopped once, keeps
// its end time and carries why; one that runs or was stopped stays as it is.
func TestSetEndedWithSystem(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','feat','worktree','/w1',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,ended_at,last_error) VALUES('err','w1','claude','subscription','sulky','error',5000,1,5001,'harness exited unexpectedly (code 0)')`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,ended_at) VALUES('late','w1','claude','subscription','sulky','error',9000,1,9001)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('open','w1','claude','subscription','sulky','error',5000,1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,ended_at) VALUES('stop','w1','claude','subscription','sulky','stopped',5000,1,5001)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.EndedErrorsBetween(4000, 6000)
	if err != nil || len(got) != 1 || got[0].ID != "err" {
		t.Fatalf("candidates: %+v %v", got, err)
	}
	m := msg.New(msg.EndedWithSystem, "event", "shutdown")
	for i, want := range []bool{true, false} {
		if ok, err := s.SetEndedWithSystem("err", 5000, "ended with the system (shutdown)", m); err != nil || ok != want {
			t.Fatalf("set %d: %v %v, want %v", i, ok, err, want)
		}
	}
	for _, id := range []string{"open", "stop"} {
		if ok, err := s.SetEndedWithSystem(id, 5000, "x", m); err != nil || ok {
			t.Fatalf("%s changed: %v %v", id, ok, err)
		}
	}
	sess, err := s.Session("err")
	if err != nil {
		t.Fatal(err)
	}
	if sess.State != "stopped" || sess.StateSince != 5000 || sess.EndedAt != 5001 ||
		sess.LastError != "ended with the system (shutdown)" || sess.LastErrorMessage == nil ||
		sess.LastErrorMessage.ID != msg.EndedWithSystem || sess.LastErrorMessage.Args["event"] != "shutdown" {
		t.Fatalf("after: %+v", sess)
	}
}
