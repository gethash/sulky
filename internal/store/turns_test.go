package store

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// Turns come back oldest first (by seq, not insertion order), a repeated
// index pass writes the same rows again, and a report that came after the
// last turn updates that turn. The Shared flag follows the turn's end
// snapshot.
func TestTurnsOrderRepeatAndReport(t *testing.T) {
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
			('s1','w','claude','subscription','sulky','stopped',1,1),
			('empty','w','claude','subscription','sulky','stopped',1,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// Out of seq order on purpose: Turns sorts by seq.
	turns := []Turn{
		{Seq: 2, TS: 200, StartedAt: 190, Files: 2, Tools: 1, InputTokens: 10, OutputTokens: 5, ThoughtTokens: 2},
		{Seq: 1, TS: 100, StartedAt: 90, Files: 1, ContextUsed: 100, ContextSize: 32000},
	}
	if err := s.AddTurns("s1", turns, nil); err != nil {
		t.Fatal(err)
	}
	// A repeated pass writes the same rows again.
	if err := s.AddTurns("s1", turns, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.Turns("s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Seq != 1 || got[1].Seq != 2 {
		t.Fatalf("turns oldest first: %+v", got)
	}
	if got[0].TS != 100 || got[0].StartedAt != 90 || got[0].Files != 1 || got[0].ContextUsed != 100 || got[0].ContextSize != 32000 {
		t.Fatalf("first turn: %+v", got[0])
	}
	if got[1].Tools != 1 || got[1].InputTokens != 10 || got[1].OutputTokens != 5 || got[1].ThoughtTokens != 2 {
		t.Fatalf("second turn: %+v", got[1])
	}
	// A report that came after the last turn updates that turn, not the
	// earlier ones.
	report := &Turn{ContextUsed: 500, ContextSize: 64000, Cost: 0.5, CostCurrency: "USD"}
	if err := s.AddTurns("s1", nil, report); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Turns("s1"); err != nil || len(got) != 2 ||
		got[1].ContextUsed != 500 || got[1].ContextSize != 64000 || got[1].Cost != 0.5 || got[1].CostCurrency != "USD" ||
		got[0].ContextUsed != 100 || got[0].ContextSize != 32000 {
		t.Fatalf("reported turn: %+v %v", got, err)
	}
	// A report for a session without turns changes nothing.
	if err := s.AddTurns("empty", nil, report); err != nil {
		t.Fatal(err)
	}
	if ts, err := s.Turns("empty"); err != nil || len(ts) != 0 {
		t.Fatalf("session without turns: %+v %v", ts, err)
	}
	// The Shared flag follows the end snapshot of the turn's seq.
	if _, err := s.AddSnapshot(Snapshot{WorkspaceID: "w", SessionID: "s1", Kind: SnapshotEnd, Seq: 2, TS: 200, Shared: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Turns("s1"); err != nil || !got[1].Shared || got[0].Shared {
		t.Fatalf("shared flag: %+v %v", got, err)
	}
}

// TurnsSince counts the turns that ended at or after since per workspace,
// the cut-off including a turn that ended exactly at it.
func TestTurnsSince(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1),('q','Q','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','main','main','/a',1),('w2','q','main','main','/b',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES
			('s1','w1','claude','subscription','sulky','stopped',1,1),
			('s2','w2','claude','subscription','sulky','stopped',1,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddTurns("s1", []Turn{{Seq: 1, TS: 100, Files: 2}, {Seq: 2, TS: 200, Files: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTurns("s2", []Turn{{Seq: 1, TS: 150, Files: 3}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		since int64
		want  []TurnCount
	}{
		{"every turn", 0, []TurnCount{{WorkspaceID: "w1", Turns: 2, Files: 3}, {WorkspaceID: "w2", Turns: 1, Files: 3}}},
		{"cut-off at a turn's time", 150, []TurnCount{{WorkspaceID: "w1", Turns: 1, Files: 1}, {WorkspaceID: "w2", Turns: 1, Files: 3}}},
		{"after every turn", 201, nil},
	} {
		got, err := s.TurnsSince(tc.since)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %+v, want %+v (%v)", tc.name, got, tc.want, err)
		}
	}
}

// PolicyAnswersSince counts the approvals a policy answered at or after
// since per workspace; decisions by a person and open approvals stay out.
func TestPolicyAnswersSince(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1),('q','Q','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','main','main','/a',1),('w2','q','main','main','/b',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES
			('s1','w1','claude','subscription','sulky','stopped',1,1),
			('s2','w2','claude','subscription','sulky','stopped',1,1)`,
		`INSERT INTO approval(id,session_id,request_seq,rpc_id,requested_at,decision,decided_by,decided_at) VALUES
			('s1:1','s1',1,'1',1,'allow_once','policy',100),
			('s1:2','s1',2,'2',1,'allow_once','user',200),
			('s2:1','s2',1,'1',1,'allow_once','policy',150),
			('s2:2','s2',2,'2',1,NULL,NULL,NULL)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name  string
		since int64
		want  map[string]int
	}{
		{"every decision", 0, map[string]int{"w1": 1, "w2": 1}},
		{"cut-off at a decision", 150, map[string]int{"w2": 1}},
		{"after every decision", 201, map[string]int{}},
	} {
		got, err := s.PolicyAnswersSince(tc.since)
		if err != nil || !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v (%v)", tc.name, got, tc.want, err)
		}
	}
}

// A hold replaces what held the entry before; DropInboxHoldIf ends exactly
// the hold it names, not one set again meanwhile, and releasing a hold
// twice ends nothing the second time.
func TestInboxHolds(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Without holds the map is empty.
	holds, err := s.InboxHolds()
	if err != nil || len(holds) != 0 {
		t.Fatalf("no holds: %v %v", holds, err)
	}
	h := InboxHold{Entry: "session:s1", Kind: HoldSnooze, Since: 5, UntilKind: "time", UntilAt: 100}
	if err := s.SetInboxHold(h); err != nil {
		t.Fatal(err)
	}
	holds, err = s.InboxHolds()
	if err != nil || len(holds) != 1 {
		t.Fatalf("hold: %v %v", holds, err)
	}
	got := holds["session:s1"]
	if got.Kind != HoldSnooze || got.Since != 5 || got.UntilKind != "time" || got.UntilAt != 100 || got.CreatedAt <= 0 {
		t.Fatalf("hold fields: %+v", got)
	}
	// Setting the entry again replaces the hold.
	h2 := InboxHold{Entry: "session:s1", Kind: HoldAcknowledge, Since: 7}
	if err := s.SetInboxHold(h2); err != nil {
		t.Fatal(err)
	}
	holds, err = s.InboxHolds()
	if err != nil || len(holds) != 1 {
		t.Fatalf("holds after replacing: %v %v", holds, err)
	}
	got2 := holds["session:s1"]
	if got2.Kind != HoldAcknowledge || got2.Since != 7 || got2.UntilKind != "" || got2.UntilAt != 0 {
		t.Fatalf("replaced hold: %+v", got2)
	}
	// The replaced hold is gone; the new one ends.
	if ok, err := s.DropInboxHoldIf(got); err != nil || ok {
		t.Fatalf("dropping the replaced hold: %v %v", ok, err)
	}
	if ok, err := s.DropInboxHoldIf(got2); err != nil || !ok {
		t.Fatalf("dropping the hold: %v %v", ok, err)
	}
	// Released twice: the second finds nothing.
	if ok, err := s.DropInboxHoldIf(got2); err != nil || ok {
		t.Fatalf("released twice: %v %v", ok, err)
	}
	if holds, err := s.InboxHolds(); err != nil || len(holds) != 0 {
		t.Fatalf("holds after release: %v %v", holds, err)
	}
	// The same hold set again (same entry, kind and since, a newer
	// created_at) is not ended by the older one.
	h3 := InboxHold{Entry: "session:s2", Kind: HoldSnooze, Since: 9}
	if err := s.SetInboxHold(h3); err != nil {
		t.Fatal(err)
	}
	holds, err = s.InboxHolds()
	if err != nil {
		t.Fatal(err)
	}
	got3 := holds["session:s2"]
	// now() may land in the same millisecond twice; pin a newer created_at.
	if _, err := s.db.Exec(`UPDATE inbox_hold SET created_at=? WHERE entry=?`, got3.CreatedAt+1000, "session:s2"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.DropInboxHoldIf(got3); err != nil || ok {
		t.Fatalf("dropping the hold set again: %v %v", ok, err)
	}
	if holds, err := s.InboxHolds(); err != nil || len(holds) != 1 {
		t.Fatalf("hold kept: %v %v", holds, err)
	}
	got3.CreatedAt += 1000
	if ok, err := s.DropInboxHoldIf(got3); err != nil || !ok {
		t.Fatalf("dropping it by its created_at: %v %v", ok, err)
	}
}

// PRsSince lists the pull requests opened, or whose state or checks last
// changed, at or after since (unix ms), oldest change first; the cut-off
// includes a record whose pr_since is exactly it, and rows without a pull
// request stay out.
func TestPRsSince(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','main','main','/a',1),('w2','p','other','main','/b',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES('p/a','p','a','/a',1),('p/b','p','b','/b',1)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path,pr_number,pr_url,pr_state,pr_since,pr_opened_at) VALUES
			('w1','p/a','/a',1,'https://x/1','open',1000,1000),
			('w1','p/b','/b',2,'https://x/2','merged',2000,1500),
			('w2','p/a','/a',3,'https://x/3','open',500,500),
			('w2','p/b','/b',0,'','',NULL,NULL)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name  string
		since int64
		want  []PRChange
	}{
		{"every pull request", 0, []PRChange{
			{WorkspaceID: "w2", RepoID: "p/a", Number: 3, URL: "https://x/3", State: "open", Since: 500, OpenedAt: 500},
			{WorkspaceID: "w1", RepoID: "p/a", Number: 1, URL: "https://x/1", State: "open", Since: 1000, OpenedAt: 1000},
			{WorkspaceID: "w1", RepoID: "p/b", Number: 2, URL: "https://x/2", State: "merged", Since: 2000, OpenedAt: 1500},
		}},
		{"cut-off at a record's time", 1000, []PRChange{
			{WorkspaceID: "w1", RepoID: "p/a", Number: 1, URL: "https://x/1", State: "open", Since: 1000, OpenedAt: 1000},
			{WorkspaceID: "w1", RepoID: "p/b", Number: 2, URL: "https://x/2", State: "merged", Since: 2000, OpenedAt: 1500},
		}},
		{"after every change", 2001, nil},
	} {
		got, err := s.PRsSince(tc.since)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %+v, want %+v (%v)", tc.name, got, tc.want, err)
		}
	}
}

// SetPRChecks and UpdatePRState report whether they changed anything and
// keep what they do not set (a nil mergeable: the forge does not know
// right now); a pull request number the repo does not have is left alone.
func TestSetPRChecksUpdatePRState(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/a',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES('p/a','p','a','/a',1)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path,pr_number,pr_state) VALUES('w','p/a','/a',1,'open')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	mergeable := func(b bool) *bool { return &b }
	// New checks are a change; the same checks again are not.
	if ok, err := s.SetPRChecks("w", "p/a", 1, "pending", nil); err != nil || !ok {
		t.Fatalf("first checks: %v %v", ok, err)
	}
	if ok, err := s.SetPRChecks("w", "p/a", 1, "pending", nil); err != nil || ok {
		t.Fatalf("same checks: %v %v", ok, err)
	}
	// A nil mergeable keeps what the forge said before; a mergeable that
	// changed is a change.
	if ok, err := s.SetPRChecks("w", "p/a", 1, "success", mergeable(true)); err != nil || !ok {
		t.Fatalf("mergeable: %v %v", ok, err)
	}
	if ok, err := s.SetPRChecks("w", "p/a", 1, "success", nil); err != nil || ok {
		t.Fatalf("same checks, unknown mergeable: %v %v", ok, err)
	}
	w, err := s.Workspace("w")
	if err != nil || len(w.Repos) != 1 {
		t.Fatalf("workspace: %+v %v", w, err)
	}
	if r := w.Repos[0]; r.PRChecks != "success" || r.PRMergeable == nil || !*r.PRMergeable {
		t.Fatalf("kept mergeable: %+v", r)
	}
	if ok, err := s.SetPRChecks("w", "p/a", 1, "success", mergeable(false)); err != nil || !ok {
		t.Fatalf("mergeable changed: %v %v", ok, err)
	}
	// Another pull request of the repo is left alone.
	if ok, err := s.SetPRChecks("w", "p/a", 2, "pending", nil); err != nil || ok {
		t.Fatalf("another number: %v %v", ok, err)
	}
	// The state: a new one is a change, the same is not.
	if ok, err := s.UpdatePRState("w", "p/a", 1, "open"); err != nil || ok {
		t.Fatalf("same state: %v %v", ok, err)
	}
	if ok, err := s.UpdatePRState("w", "p/a", 1, "merged"); err != nil || !ok {
		t.Fatalf("new state: %v %v", ok, err)
	}
	if ok, err := s.UpdatePRState("w", "p/a", 1, "merged"); err != nil || ok {
		t.Fatalf("same state again: %v %v", ok, err)
	}
	if ok, err := s.UpdatePRState("w", "p/a", 9, "merged"); err != nil || ok {
		t.Fatalf("unknown number: %v %v", ok, err)
	}
}
