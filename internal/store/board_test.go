package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
)

// boardRowByRow is the board as it was read before its set-based queries:
// the projects, then each project's workspaces, and per workspace its
// latest session and that session's open approvals. It stays here as what
// Board is compared against.
func boardRowByRow(s *Store) ([]BoardRow, error) {
	projects, err := s.Projects()
	if err != nil {
		return nil, err
	}
	proposals, err := s.PRProposals()
	if err != nil {
		return nil, err
	}
	var out []BoardRow
	for _, p := range projects {
		wss, err := s.Workspaces(p.ID)
		if err != nil {
			return nil, err
		}
		for _, w := range wss {
			row := BoardRow{Project: p, Workspace: w}
			if x, ok := proposals[w.ID]; ok {
				row.Proposal = &x
			}
			if x, err := s.LatestSession(w.ID); err == nil {
				row.Session = &x
				if row.Approvals, err = s.Approvals(true, x.ID); err != nil {
					return nil, err
				}
			} else if !errors.Is(err, ErrNotFound) {
				return nil, err
			}
			out = append(out, row)
		}
	}
	return out, nil
}

// TestBoardMatchesRowByRowReads: Board's set-based queries give the same
// rows, in the same order and with the same fields as the per-project and
// per-workspace reads they replaced.
func TestBoardMatchesRowByRowReads(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seedBoard(t, s, 3, 5)

	want, err := boardRowByRow(s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Board()
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 3*5 {
		t.Fatalf("the seed lists %d rows, want 15 (the archived project and workspace stay out)", len(want))
	}
	var withSession, withApprovals, withProposal, withoutSession int
	for _, r := range want {
		if r.Project.Archived || r.Workspace.ArchivedAt != 0 {
			t.Fatalf("board lists an archived row: %s/%s", r.Project.ID, r.Workspace.ID)
		}
		if r.Session == nil {
			withoutSession++
		} else {
			withSession++
		}
		if len(r.Approvals) > 0 {
			withApprovals++
		}
		if r.Proposal != nil {
			withProposal++
		}
	}
	if withSession == 0 || withApprovals == 0 || withProposal == 0 || withoutSession == 0 {
		t.Fatalf("the seed covers too little: %d with a session, %d with approvals, %d with a proposal, %d without a session",
			withSession, withApprovals, withProposal, withoutSession)
	}
	if len(got) != len(want) {
		t.Fatalf("board has %d rows, the row-by-row read %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(want[i], got[i]) {
			t.Fatalf("row %d (%s/%s) differs:\n want %+v\n  got %+v", i, want[i].Project.ID, want[i].Workspace.ID, want[i], got[i])
		}
	}
}

// seedBoard fills a store the way a working home looks: projects with two
// repos each, workspaces of both kinds, up to three sessions per workspace,
// approvals (open on the newest session, one decided, one open on an older
// session), pull request proposals and open pull requests on the repos.
// The last project and one workspace of the first are archived, so neither
// may reach the board. projects is how many active projects there are and
// per how many workspaces each gets.
func seedBoard(t testing.TB, s *Store, projects, per int) {
	t.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	port := 41000                    // unique among the active workspaces
	for p := 0; p <= projects; p++ { // the last one is the archived project
		pid := fmt.Sprintf("p%d", p)
		exec(`INSERT INTO project(id,name,harness,model,mode,created_at,archived) VALUES(?,?,?,?,?,?,?)`,
			pid, "Project "+pid, "claude", "claude-sonnet", "default", 1000+p, boolInt(p == projects))
		exec(`INSERT INTO repo(id,project_id,name,path,is_git,default_branch) VALUES(?,?,?,?,?,?)`,
			pid+"/a", pid, "a", "/repo/"+pid+"/a", 1, "main")
		exec(`INSERT INTO repo(id,project_id,name,path,is_git) VALUES(?,?,?,?,?)`,
			pid+"/b", pid, "b", "/repo/"+pid+"/b", 0)
		for w := 0; w < per; w++ {
			wid := fmt.Sprintf("%s/w%d", pid, w)
			kind := KindWorktree
			if w == 0 {
				kind = KindMain
			}
			// created_at repeats every two workspaces, so the order's
			// tie-breaks are exercised too.
			exec(`INSERT INTO workspace(id,project_id,name,kind,path,port_base,state,created_at) VALUES(?,?,?,?,?,?,?,?)`,
				wid, pid, fmt.Sprintf("w%d", w), kind, "/wt/"+wid, port, WSReady, 2000+w/2)
			port++
			exec(`INSERT INTO workspace_repo(workspace_id,repo_id,path,branch,base,is_worktree,created_branch) VALUES(?,?,?,?,?,?,?)`,
				wid, pid+"/a", "/wt/"+wid+"/a", "sulky/"+wid, "main", 1, 1)
			if w%3 == 0 {
				exec(`INSERT INTO workspace_repo(workspace_id,repo_id,path,is_worktree,pr_number,pr_url,pr_state,pr_checks,pr_mergeable,pr_since) VALUES(?,?,?,?,?,?,?,?,?,?)`,
					wid, pid+"/b", "/wt/"+wid+"/b", 0, 7, "https://forge.example/"+wid+"/7", "open", "pending", 1, 3000+w)
			}
			if w%4 == 1 {
				exec(`INSERT INTO pr_proposal(workspace_id,session_id,title,body,draft,created_at) VALUES(?,?,?,?,?,?)`,
					wid, wid+"/s0", "Proposal "+wid, "the body", 0, 6000+w)
			}
			if w == per-1 { // a workspace without a session
				continue
			}
			for n := 0; n <= w%3; n++ {
				// n/2 makes two of them share a created_at, so the
				// newest's tie-break (the insertion) is exercised too.
				exec(`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,model,cost,cost_currency) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
					fmt.Sprintf("%s/s%d", wid, n), wid, "claude", "subscription", "sulky", "running", 5000+n, 4000+n/2, "claude-sonnet", 0.25, "USD")
			}
			latest := fmt.Sprintf("%s/s%d", wid, w%3)
			exec(`INSERT INTO approval(id,session_id,request_seq,rpc_id,requested_at,tool_kind,title,detail) VALUES(?,?,?,?,?,?,?,?)`,
				latest+":1", latest, 1, "1", 7000+w, "execute", "Run a command", "echo hi")
			exec(`INSERT INTO approval(id,session_id,request_seq,rpc_id,requested_at,decision,decided_by,decided_at) VALUES(?,?,?,?,?,?,?,?)`,
				latest+":2", latest, 2, "2", 7001+w, "allow_once", "policy", 7002+w)
			if w%3 > 0 { // open, but on a session that is not the board's
				exec(`INSERT INTO approval(id,session_id,request_seq,rpc_id,requested_at) VALUES(?,?,?,?,?)`,
					wid+"/s0:9", wid+"/s0", 9, "9", 7003+w)
			}
		}
	}
	// An archived workspace of an active project, with a session of its own.
	exec(`INSERT INTO workspace(id,project_id,name,kind,path,created_at,archived_at) VALUES('p0/old','p0','old','worktree','/wt/p0/old',1000,2000)`)
	exec(`INSERT INTO workspace_repo(workspace_id,repo_id,path,is_worktree) VALUES('p0/old','p0/a','/wt/p0/old',1)`)
	exec(`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('p0/old/s','p0/old','claude','subscription','sulky','running',1,1)`)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// BenchmarkBoard times the board at the sizes the review measured: 64 and
// 225 workspaces. The row-by-row read is the board as it was before; both
// run against the same seeded store.
func BenchmarkBoard(b *testing.B) {
	benchBoard(b, 8, 8)  // 64 workspaces
	benchBoard(b, 25, 9) // 225 workspaces
}

func benchBoard(b *testing.B, projects, per int) {
	s, err := Open(filepath.Join(b.TempDir(), "s.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	seedBoard(b, s, projects, per)
	n := projects * per
	b.Run(fmt.Sprintf("row-by-row-%d", n), func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := boardRowByRow(s); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run(fmt.Sprintf("set-based-%d", n), func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := s.Board(); err != nil {
				b.Fatal(err)
			}
		}
	})
}
