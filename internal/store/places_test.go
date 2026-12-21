package store

import (
	"path/filepath"
	"slices"
	"testing"
)

// SharedWith lists the other active workspaces with a live session that
// work in a folder of the workspace: main and direct ones share the
// project folder; ended sessions and archived workspaces are out, and a
// worktree workspace's plain folder rows do not count.
func TestSharedWith(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES('p/a','p','a','/a',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at,archived_at) VALUES
			('w-main','p','main','main','/a',1,NULL),
			('w-d1','p','d1','direct','/a',1,NULL),
			('w-d2','p','d2','direct','/a',1,NULL),
			('w-arch','p','arch','direct','/a',1,5),
			('w-wt','p','wt','worktree','/w/wt',1,NULL),
			('w-norepo','p','norepo','direct','/a',1,NULL)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path,is_worktree) VALUES
			('w-main','p/a','/a',0),('w-d1','p/a','/a',0),('w-d2','p/a','/a',0),('w-arch','p/a','/a',0),('w-wt','p/a','/a',0)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,ended_at) VALUES
			('s-main','w-main','claude','subscription','sulky','running',1,1,NULL),
			('s-d1','w-d1','claude','subscription','sulky','running',1,1,NULL),
			('s-d2','w-d2','claude','subscription','sulky','stopped',1,1,2),
			('s-arch','w-arch','claude','subscription','sulky','running',1,1,NULL),
			('s-wt','w-wt','claude','subscription','sulky','running',1,1,NULL),
			('s-norepo','w-norepo','claude','subscription','sulky','running',1,1,NULL)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// The main workspace sees the direct one with a live session; the
	// ended session, the archived workspace and the worktree's plain
	// folder row stay out. (Refs are project/name, not workspace ids.)
	if shared, err := s.SharedWith("w-main"); err != nil || !slices.Equal(shared, []string{"p/d1"}) {
		t.Fatalf("shared with the main: %v %v", shared, err)
	}
	// Both directions, and the set holds for a workspace whose session
	// ended (it still works in the folder).
	if shared, err := s.SharedWith("w-d1"); err != nil || !slices.Equal(shared, []string{"p/main"}) {
		t.Fatalf("shared with d1: %v %v", shared, err)
	}
	shared, err := s.SharedWith("w-d2")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(shared) // the order of json_group_array is not fixed
	if !slices.Equal(shared, []string{"p/d1", "p/main"}) {
		t.Fatalf("shared with d2: %v", shared)
	}
	// A worktree workspace shares through its plain folder rows only,
	// which do not count; a workspace without repo rows shares nothing.
	for _, ws := range []string{"w-wt", "w-norepo"} {
		if shared, err := s.SharedWith(ws); err != nil || len(shared) != 0 {
			t.Fatalf("%s shares nothing: %v %v", ws, shared, err)
		}
	}
}

// FolderSessions lists the sessions of every workspace (archived ones too)
// that works directly in a folder of the workspace, its own included,
// oldest first; worktree rows, other folders and non-git repos are out.
func TestFolderSessions(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES
			('p/a','p','a','/a',1),('p/b','p','b','/b',1),('p/c','p','c','/c',0)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at,archived_at) VALUES
			('w-main','p','main','main','/a',1,NULL),
			('w-d1','p','d1','direct','/a',1,5),
			('w-wt','p','wt','worktree','/w/wt',1,NULL),
			('w-other','p','other','direct','/b',1,NULL),
			('w-nogit','p','nogit','direct','/c',1,NULL)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path,is_worktree) VALUES
			('w-main','p/a','/a',0),('w-d1','p/a','/a',0),('w-wt','p/a','/a',1),
			('w-other','p/b','/b',0),('w-nogit','p/c','/c',0)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES
			('s1','w-main','claude','subscription','sulky','stopped',1,10),
			('s2','w-main','claude','subscription','sulky','stopped',1,20),
			('s3','w-d1','claude','subscription','sulky','stopped',1,15),
			('s4','w-wt','claude','subscription','sulky','stopped',1,25),
			('s5','w-other','claude','subscription','sulky','stopped',1,30),
			('s6','w-nogit','claude','subscription','sulky','stopped',1,35)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	sessions, err := s.FolderSessions("w-main")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, x := range sessions {
		ids = append(ids, x.ID)
	}
	// Oldest first, the archived direct workspace included; the worktree
	// row, the other folder and the non-git repo stay out.
	if want := []string{"s1", "s3", "s2"}; !slices.Equal(ids, want) {
		t.Fatalf("folder sessions: %v, want %v", ids, want)
	}
	// A workspace of another folder lists its own sessions only.
	if sessions, err := s.FolderSessions("w-other"); err != nil || len(sessions) != 1 || sessions[0].ID != "s5" {
		t.Fatalf("own sessions: %+v %v", sessions, err)
	}
	// A workspace without sessions lists nothing.
	if sessions, err := s.FolderSessions("w-none"); err != nil || len(sessions) != 0 {
		t.Fatalf("empty: %+v %v", sessions, err)
	}
}

// BranchCreatedBefore: a branch sulky created for a repo (also one of an
// archived workspace's rows) is remembered; a branch it did not create,
// another repo's or none is not.
func TestBranchCreatedBefore(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES('p/a','p','a','/a',1),('p/b','p','b','/b',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at,archived_at) VALUES
			('w1','p','feat','worktree','/w1',1,5),('w2','p','other','worktree','/w2',1,NULL)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path,branch,created_branch) VALUES
			('w1','p/a','/w1/a','sulky/feat',1),
			('w2','p/a','/w2/a','sulky/kept',0),
			('w2','p/b','/w2/b','sulky/feat',1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		repo, branch string
		want         bool
	}{
		{"p/a", "sulky/feat", true},     // created in an archived workspace
		{"p/a", "sulky/kept", false},    // sulky did not create it
		{"p/b", "sulky/feat", true},     // another repo, created
		{"p/a", "main", false},          // a branch no row names
		{"p/none", "sulky/feat", false}, // an unknown repo
	} {
		got, err := s.BranchCreatedBefore(tc.repo, tc.branch)
		if err != nil || got != tc.want {
			t.Errorf("BranchCreatedBefore(%q, %q) = %v, want %v (%v)", tc.repo, tc.branch, got, tc.want, err)
		}
	}
}
