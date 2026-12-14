package store

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
)

// TestFilesReadPerSubagent: a row from before 030 keeps its hash and has
// no subagent until the log is folded again; FilesRead gives the newest
// row per path and subagent, so the agent's and a subagent's read of one
// file both come back.
func TestFilesReadPerSubagent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 29; i++ {
		names, _ := fs.Glob(migrations, fmt.Sprintf("migrations/%03d_*.sql", i))
		b, _ := migrations.ReadFile(names[0])
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatalf("%s: %v", names[0], err)
		}
	}
	for _, q := range []string{"PRAGMA user_version = 29",
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/a',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s1','w','claude','subscription','sulky','stopped',1,1)`,
		`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash) VALUES('s1',5,'/a/x.go','read',1,'p/a','x.go',3,4,'h5')`,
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
	rows, err := s.FilesRead("s1")
	if err != nil || len(rows) != 1 || rows[0].Subagent != "" || rows[0].Hash != "h5" || !rows[0].Hashed() {
		t.Fatalf("old row: %+v %v", rows, err)
	}

	// The log folded again: the old row learns its subagent, keeps its hash.
	seen := []FileSeen{
		{Seq: 5, TS: 1, Path: "/a/x.go", Kind: "read", Subagent: "task1"},
		{Seq: 7, TS: 2, Path: "/a/x.go", Kind: "read"},
		{Seq: 8, TS: 3, Path: "/a/y.go", Kind: "edit", Subagent: "task1"},
		{Seq: 9, TS: 4, Path: "/a/x.go", Kind: "edit"},
	}
	for range 2 {
		if err := s.Apply(Apply{SessionID: "s1", FilesSeen: seen}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err = s.FilesRead("s1")
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		seq             int64
		path, sub, kind string
	}
	var got []row
	for _, r := range rows {
		got = append(got, row{r.Seq, r.Path, r.Subagent, r.Kind})
	}
	want := []row{{9, "/a/x.go", "", "edit"}, {8, "/a/y.go", "task1", "edit"}, {5, "/a/x.go", "task1", "read"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
	if r := rows[2]; r.Hash != "h5" || r.Rel != "x.go" {
		t.Fatalf("the folded-again row lost its hash: %+v", r)
	}
	if x, _ := s.Session("s1"); x.FilesRead != 2 {
		t.Fatalf("Session.files_read counts paths: %d", x.FilesRead)
	}
}

// TestLastEditAfter: the newest resolved edit of a file in a folder after
// a call, by any session on that folder (another workspace's included),
// or by the same session later; reads, unresolved rows, other folders
// and earlier edits do not count.
func TestLastEditAfter(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES('p/a','p','a','/f',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','main','main','/f',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w2','p','fix','direct','/f',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w3','p','wt','worktree','/wt',1)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path) VALUES('w1','p/a','/f'),('w2','p/a','/f'),('w3','p/a','/wt')`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s1','w1','claude','subscription','sulky','idle',1,1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s2','w2','codex','subscription','sulky','idle',1,1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s3','w3','claude','subscription','sulky','idle',1,1)`,
		// s1 reads x.go at ts 100; s2 edits it at 50 (before) and 200.
		`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash) VALUES('s1',5,'/f/x.go','read',100,'p/a','x.go',1,1,'h1')`,
		`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash) VALUES('s2',3,'/f/x.go','edit',50,'p/a','x.go',1,1,'h0')`,
		`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash,subagent) VALUES('s2',9,'/f/x.go','edit',200,'p/a','x.go',2,2,'h2','task1')`,
		// Later, but not counted: a read, an unresolved edit, another folder.
		`INSERT INTO file_read(session_id,seq,path,kind,ts) VALUES('s2',12,'/f/x.go','edit',400)`,
		`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash) VALUES('s2',11,'/f/x.go','read',300,'p/a','x.go',2,2,'h2')`,
		`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash) VALUES('s3',4,'/wt/x.go','edit',500,'p/a','x.go',3,3,'h3')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	e, ok, err := s.LastEditAfter("/f", "x.go", "s1", 5, 100)
	if err != nil || !ok || e.FileWriter != (FileWriter{Session: "s2", Workspace: "p/fix", Harness: "codex", Subagent: "task1"}) || e.Seq != 9 || e.Hash != "h2" || e.Size != 2 {
		t.Fatalf("last edit: %+v %v %v", e, ok, err)
	}
	if _, ok, _ := s.LastEditAfter("/f", "x.go", "s2", 9, 200); ok {
		t.Fatal("an edit after the newest one")
	}
	// The same session's later call counts even within the same ms.
	if _, err := s.db.Exec(`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash) VALUES('s1',7,'x.go','edit',100,'p/a','x.go',4,4,'h4')`); err != nil {
		t.Fatal(err)
	}
	if e, ok, _ := s.LastEditAfter("/f", "x.go", "s1", 5, 100); !ok || e.Session != "s2" {
		t.Fatalf("the newer edit by time: %+v", e)
	}
	if e, ok, _ := s.LastEditAfter("/f", "x.go", "s1", 5, 99); !ok || e.Session != "s2" {
		t.Fatalf("by time: %+v", e)
	}
	if _, err := s.db.Exec(`DELETE FROM file_read WHERE session_id='s2'`); err != nil {
		t.Fatal(err)
	}
	if e, ok, _ := s.LastEditAfter("/f", "x.go", "s1", 5, 100); !ok || e.Session != "s1" || e.Workspace != "p/main" || e.Seq != 7 {
		t.Fatalf("the same session's later call: %+v %v", e, ok)
	}
}
