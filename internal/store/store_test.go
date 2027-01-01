package store

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/gethash/sulky/internal/msg"
)

// TestMigrateKeepsData applies 001, inserts rows, then migrates to the
// latest version (002 rebuilds the workspace table).
func TestMigrateKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := migrations.ReadFile("migrations/001_init.sql")
	for _, q := range []string{string(b), "PRAGMA user_version = 1",
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES('p/a','p','a','/a',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,port_base,created_at,archived_at) VALUES('w1','p','feat','worktree','/w',20000,1,5)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w2','p','main','main','/a',1)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path) VALUES('w2','p/a','/a')`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s1','w2','claude','subscription','sulky','stopped',1,1)`,
		`INSERT INTO approval(id,session_id,request_seq,rpc_id,requested_at,decision,decided_by,decided_at) VALUES('s1:4','s1',4,'1',1,'allow_once','policy',2)`,
		`INSERT INTO approval(id,session_id,request_seq,rpc_id,requested_at) VALUES('s1:9','s1',9,'2',3)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	all, _ := migrations.ReadDir("migrations")
	if v, _ := s.Version(); v != len(all) {
		t.Fatalf("version %d, want %d", v, len(all))
	}
	// an approval decided before rules were recorded names none; a new
	// policy decision is counted by its rule's hash
	if a, err := s.Approval("s1:4"); err != nil || a.Rule != nil || a.RuleHash != "" || a.DecidedBy != "policy" {
		t.Fatalf("old approval: %+v %v", a, err)
	}
	if err := s.DecideApproval("s1:9", "allow_once", "", "policy", &DecidedRule{Index: 0, Hash: "abc"}); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Approval("s1:9"); a.Rule == nil || *a.Rule != 0 || a.RuleHash != "abc" {
		t.Fatalf("policy decision: %+v", a)
	}
	if hits, err := s.RuleHits("p", 0); err != nil || len(hits) != 1 || hits["abc"] != 1 {
		t.Fatalf("hits: %v %v", hits, err)
	}
	if hits, _ := s.RuleHits("p", now()+1000); len(hits) != 0 {
		t.Fatalf("hits after the window: %v", hits)
	}
	w, err := s.Workspace("w1")
	if err != nil || w.State != WSArchived || w.PortBase != 20000 {
		t.Fatalf("w1: %+v %v", w, err)
	}
	if x, err := s.Session("s1"); err != nil || x.WorkspaceID != "w2" || x.ShimVersion != "" || x.LastErrorMessage != nil {
		t.Fatalf("session: %+v %v", x, err)
	}
	// a state detail keeps its message (016); a plain one has none
	if err := s.SetWorkspaceStateMessage("w2", WSError, "setup failed (exit 1)", msg.New(msg.SetupFailed, "command", "npm ci", "exit", "1")); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.Workspace("w2"); w.StateMessage == nil || w.StateMessage.ID != msg.SetupFailed || w.StateMessage.Args["command"] != "npm ci" {
		t.Fatalf("state message: %+v", w.StateMessage)
	}
	if err := s.SetWorkspaceState("w2", WSReady, ""); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.Workspace("w2"); w.StateMessage != nil {
		t.Fatalf("state message after ready: %+v", w.StateMessage)
	}
	if err := s.SetSessionInfo("s1", SessionInfo{ShimVersion: "v1.2.0"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionInfo("s1", SessionInfo{PID: 9}); err != nil { // keeps what it does not set
		t.Fatal(err)
	}
	if x, _ := s.Session("s1"); x.ShimVersion != "v1.2.0" || x.PID != 9 {
		t.Fatalf("session info: %+v", x)
	}
	// Name reusable after archive; active duplicates refused.
	if err := s.CreateWorkspace(Workspace{ID: "w3", ProjectID: "p", Name: "feat", Kind: "worktree", Path: "/w3"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateWorkspace(Workspace{ID: "w4", ProjectID: "p", Name: "feat", Kind: "worktree", Path: "/w4"}); err == nil {
		t.Fatal("duplicate active name must fail")
	}
	var fk int
	s.db.QueryRow("PRAGMA foreign_keys").Scan(&fk)
	if fk != 1 {
		t.Fatal("foreign keys must be back on")
	}
}

// TestMigrateHeldPrompt: the one prompt a session held before the queue
// became a list (023) stays, as the first of the list, with an id.
func TestMigrateHeldPrompt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 22; i++ {
		names, _ := fs.Glob(migrations, fmt.Sprintf("migrations/%03d_*.sql", i))
		b, _ := migrations.ReadFile(names[0])
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatalf("%s: %v", names[0], err)
		}
	}
	for _, q := range []string{"PRAGMA user_version = 22",
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/a',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s1','w','claude','subscription','sulky','running',1,1)`,
		`INSERT INTO queued_prompt(session_id,params,not_before,created_at,after_turn) VALUES('s1','{"text":"later","attachments":[{"path":"/a/x"}]}',5,7,1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	x, err := s.Session("s1")
	if err != nil || len(x.PromptsQueued) != 1 || x.PromptQueued != "later" || !x.PromptQueuedAfterTurn {
		t.Fatalf("session: %+v %v", x, err)
	}
	if q := x.PromptsQueued[0]; q.ID == "" || q.After != QueueAfterTurn || q.Attachments != 1 || q.QueuedAt != 7 {
		t.Fatalf("held prompt: %+v", q)
	}
	// a new one goes behind it
	if err := s.HoldPrompt(HeldPrompt{ID: "n2", SessionID: "s1", Params: []byte(`{"text":"after that"}`), NotBefore: 9}, 0); err != nil {
		t.Fatal(err)
	}
	if x, _ := s.Session("s1"); len(x.PromptsQueued) != 2 || x.PromptsQueued[1].Text != "after that" || x.PromptsQueued[1].After != QueueAfterReset || x.PromptsQueued[1].QueuedFor != 9 {
		t.Fatalf("after holding another: %+v", x.PromptsQueued)
	}
	// New words are the person's: an edit drops the agent that sent it.
	if err := s.HoldPrompt(HeldPrompt{ID: "n3", SessionID: "s1", Params: []byte(`{"text":"from a plan","from":{"session":"s0","workspace":"p/plan"}}`), NotBefore: 9}, 0); err != nil {
		t.Fatal(err)
	}
	text := "mine now"
	if err := s.EditHeldPrompt("s1", "n3", &text, false, ""); err != nil {
		t.Fatal(err)
	}
	qs, _ := s.HeldPrompts()
	if q := qs[len(qs)-1]; q.ID != "n3" || string(q.Params) != `{"text":"mine now"}` {
		t.Fatalf("edited: %s %s", q.ID, q.Params)
	}
}

func TestPurgeWorkspace(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','fake',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at,archived_at,restored_from)
		  VALUES('older','p','feat','direct','/older',1,2,NULL),('old','p','feat','direct','/old',2,3,'older'),
		        ('new','p','feat','direct','/new',3,NULL,'old')`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at)
		  VALUES('s1','old','fake','provider','sulky','stopped',1,1),('s2','new','fake','provider','sulky','idle',1,2)`,
		`INSERT INTO snapshot(workspace_id,session_id,kind,ts) VALUES('old','s1','start',1)`,
		`INSERT INTO snapshot_repo(snapshot_id,repo_id,commit_sha) VALUES(1,'p/repo','sha')`,
		`INSERT INTO search_doc(text,session_id,seq,kind,ts) VALUES('remove','s1',1,'prompt',1),('stay','s2',1,'prompt',1)`,
		`INSERT INTO workspace_proposal(id,project_id,source_session,params,created_at)
		  VALUES('p1','p','s1','{}',1),('p2','p','s2','{}',2)`,
		`INSERT INTO inbox_hold(entry,kind,since,created_at)
		  VALUES('wsproposal:p1','snooze',1,1),('wsproposal:p2','snooze',1,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PurgeWorkspace("new"); err == nil {
		t.Fatal("purged active workspace")
	}
	if err := s.PurgeWorkspace("old"); err != nil {
		t.Fatal(err)
	}
	newer, err := s.Workspace("new")
	if err != nil || newer.RestoredFrom != "older" {
		t.Fatalf("restored workspace: %+v, %v", newer, err)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM session`:            1,
		`SELECT count(*) FROM snapshot_repo`:      0,
		`SELECT count(*) FROM search_doc`:         1,
		`SELECT count(*) FROM workspace_proposal`: 1,
		`SELECT count(*) FROM inbox_hold`:         1,
	} {
		var n int
		if err := s.db.QueryRow(q).Scan(&n); err != nil || n != want {
			t.Fatalf("%s: %d, want %d, err=%v", q, n, want, err)
		}
	}
}

// TestApprovalDetailFollowsFold: a log folded again by a newer daemon
// brings a new detail for an approval already stored (issue #8: a plan's
// heading instead of its request's JSON); its decision stays.
func TestApprovalDetailFollowsFold(t *testing.T) {
	s := openForUsage(t,
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/a',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s1','w','claude','subscription','sulky','running',1,1)`)
	open := func(id, detail string) Approval {
		return Approval{ID: id, SessionID: "s1", RequestSeq: 7, RPCID: "7", RequestedAt: 1, ToolKind: "switch_mode", Title: "Approve Plan", Detail: detail}
	}
	old := `{"plan":"# Write hi\n\n1. write"}`
	if err := s.Apply(Apply{SessionID: "s1", Opened: []Approval{open("s1:7", old), open("s1:9", old)}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DecideApproval("s1:9", "allow_once", "y", "user", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(Apply{SessionID: "s1", Opened: []Approval{open("s1:7", "Write hi · 3 lines"), open("s1:9", "Write hi · 3 lines")}}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.Approval("s1:7"); err != nil || a.Detail != "Write hi · 3 lines" || a.Decision != "" {
		t.Fatalf("open approval: %+v %v", a, err)
	}
	if a, err := s.Approval("s1:9"); err != nil || a.Detail != "Write hi · 3 lines" || a.Decision != "allow_once" || a.OptionID != "y" {
		t.Fatalf("decided approval: %+v %v", a, err)
	}
}

// The schema version is a migration's position, so the NNN_ prefixes must
// be exactly 1..n.
func TestMigrationNamesAreContiguous(t *testing.T) {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if err := checkMigrationNames(names); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{
		{"001_a.sql", "003_c.sql"},
		{"001_a.sql", "002_b.sql", "002_c.sql"},
		{"002_a.sql"},
	} {
		if checkMigrationNames(bad) == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
}
