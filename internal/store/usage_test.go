package store

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
	"time"
)

// Usage with an empty project sums every project's sessions and turns,
// archived workspaces included, in the same groups and order as for one.
func TestUsageAllProjects(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1),('q','Q','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at,archived_at) VALUES('w1','p','main','main','/w1',1,NULL),('w2','p','old','worktree','/w2',1,5),('w3','q','main','main','/w3',1,NULL)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,last_event_seq,model_name,cost,cost_currency) VALUES
			('s1','w1','claude','subscription','sulky','stopped',1,1,9,'Opus',NULL,NULL),
			('s2','w2','claude','subscription','sulky','stopped',1,1,9,'Opus',2,'USD'),
			('s3','w3','opencode','api_key','sulky','stopped',1,1,9,'M',0.5,'USD')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	today, yesterday := now.UnixMilli(), now.AddDate(0, 0, -1).UnixMilli()
	for id, turns := range map[string][]Turn{
		"s1": {{Seq: 1, TS: today, StartedAt: today - 2000, InputTokens: 10, OutputTokens: 1}},
		"s2": {{Seq: 1, TS: today, InputTokens: 20, OutputTokens: 2, CacheReadTokens: 200}},
		"s3": {{Seq: 1, TS: yesterday, InputTokens: 100, OutputTokens: 10}, {Seq: 2, TS: today, StartedAt: today - 3000, InputTokens: 1000, OutputTokens: 100, CacheWriteTokens: 5}},
	} {
		if err := s.AddTurns(id, turns, nil); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := s.Usage("", 0, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 ||
		rows[0].Harness != "claude" || rows[0].AuthMode != "subscription" || rows[0].Sessions != 2 || rows[0].Costed != 1 || rows[0].Cost != 2 ||
		rows[0].Turns != 2 || rows[0].InputTokens != 30 || rows[0].CacheReadTokens != 200 ||
		rows[1].Harness != "opencode" || rows[1].AuthMode != "api_key" || rows[1].Sessions != 1 || rows[1].Cost != 0.5 || rows[1].Currency != "USD" ||
		rows[1].Turns != 2 || rows[1].InputTokens != 1100 || rows[1].CacheWriteTokens != 5 {
		t.Fatalf("rows: %+v", rows)
	}
	if one, err := s.Usage("p", 0, UsageAccount{}); err != nil || len(one) != 1 || one[0].Sessions != 2 || one[0].Turns != 2 {
		t.Fatalf("rows of p: %+v %v", one, err)
	}

	models, err := s.UsageByModel("", 0, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].Model != "M" || models[0].Turns != 2 || models[0].InputTokens != 1100 ||
		models[1].Model != "Opus" || models[1].Turns != 2 || models[1].InputTokens != 30 {
		t.Fatalf("by model: %+v", models)
	}

	wss, err := s.UsageByWorkspace("", 0, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if len(wss) != 3 || wss[0].Workspace != "q/main" || wss[0].TurnSeconds != 3 ||
		wss[1].Workspace != "p/old" || wss[1].WorkspaceID != "w2" || wss[1].Turns != 1 ||
		wss[2].Workspace != "p/main" || wss[2].TurnSeconds != 2 {
		t.Fatalf("by workspace: %+v", wss)
	}
	// Since applies to every project alike.
	if wss, err := s.UsageByWorkspace("", now.Add(-time.Hour).UnixMilli(), UsageAccount{}); err != nil || len(wss) != 3 || wss[0].Turns != 1 || wss[0].InputTokens != 1000 {
		t.Fatalf("by workspace since an hour ago: %+v %v", wss, err)
	}

	days, err := s.UsageByDay("", now.AddDate(0, 0, -2), now, nil, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 3 || days[0].Turns != 0 ||
		days[1].Day != now.UTC().AddDate(0, 0, -1).Format(time.DateOnly) || days[1].Turns != 1 || days[1].InputTokens != 100 ||
		days[2].Day != now.UTC().Format(time.DateOnly) || days[2].Turns != 3 || days[2].InputTokens != 1030 || days[2].CacheReadTokens != 200 {
		t.Fatalf("by day: %+v", days)
	}
	if days, err := s.UsageByDay("q", now.AddDate(0, 0, -2), now, nil, UsageAccount{}); err != nil || len(days) != 3 || days[2].Turns != 1 || days[1].Turns != 1 {
		t.Fatalf("by day of q: %+v %v", days, err)
	}
}

func openForUsage(t *testing.T, queries ...string) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, q := range queries {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return s
}

// A cost the agent reported counts whatever its amount: 0 (an own
// provider) is reported, a missing currency is not, and a later report
// of 0 does not keep an older amount.
func TestReportedZeroCost(t *testing.T) {
	s := openForUsage(t,
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','opencode',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/w',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES
			('zero','w','opencode','provider','sulky','running',1,1),
			('none','w','opencode','provider','sulky','running',1,1),
			('paid','w','opencode','api_key','sulky','running',1,1)`)
	progress := func(id string, cost float64, currency string) {
		t.Helper()
		if err := s.Apply(Apply{SessionID: id, Progress: &SessionProgress{State: "running", Cost: cost, CostCurrency: currency}}); err != nil {
			t.Fatal(err)
		}
	}
	progress("zero", 0, "USD")
	progress("none", 0, "")
	progress("paid", 2, "USD")
	progress("paid", 0, "") // no report in this fold: what was reported stays
	rows, err := s.Usage("p", 0, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].AuthMode != "api_key" || rows[0].Costed != 1 || rows[0].Cost != 2 ||
		rows[1].AuthMode != "provider" || rows[1].Sessions != 2 || rows[1].Costed != 1 || rows[1].Cost != 0 || rows[1].Currency != "USD" {
		t.Fatalf("rows: %+v", rows)
	}
	progress("paid", 0, "USD") // reported again, now free
	if rows, err := s.Usage("p", 0, UsageAccount{}); err != nil || rows[0].Costed != 1 || rows[0].Cost != 0 {
		t.Fatalf("a later report of 0: %+v %v", rows, err)
	}
}

// Migration 037 gives a session whose reported 0 was lost the cost of its
// latest turn that has a currency; a session with a cost, or none
// reported, stays as it is. 038 adds the thought tokens column and keeps
// every turn, index row and progress as it was.
func TestMigrateZeroCostAndThoughtTokens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 36; i++ {
		names, _ := fs.Glob(migrations, fmt.Sprintf("migrations/%03d_*.sql", i))
		b, _ := migrations.ReadFile(names[0])
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatalf("%s: %v", names[0], err)
		}
	}
	for _, q := range []string{"PRAGMA user_version = 36",
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','opencode',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/w',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,cost,cost_currency) VALUES
			('lost','w','opencode','provider','sulky','stopped',1,1,NULL,'USD'),
			('lost2','w','opencode','provider','sulky','stopped',1,1,NULL,NULL),
			('unreported','w','opencode','provider','sulky','stopped',1,1,NULL,NULL),
			('paid','w','opencode','api_key','sulky','stopped',1,1,1.5,'USD'),
			('cl','w','claude','subscription','sulky','stopped',1,1,NULL,NULL)`,
		// cost: 0 in the turns of lost2's first report, then a report without a currency
		`INSERT INTO session_turn(session_id,seq,ts,started_at,cost,cost_currency) VALUES
			('lost',1,10,5,0,'USD'),('lost',2,20,15,0,'USD'),
			('lost2',1,10,5,0,'EUR'),('lost2',2,20,15,0,''),
			('unreported',1,10,5,0,''),
			('paid',1,10,5,3,'USD'),
			('cl',1,10,5,0,'')`,
		`INSERT INTO session_turn_state(session_id,closes_runs,status,root) VALUES('lost',1,'idle',''),('cl',1,'idle','')`,
		`INSERT INTO search_progress(session_id,seq,byte_offset) VALUES('lost',9,99),('cl',9,99)`,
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
	got := map[string]string{}
	rows, err := s.db.Query(`SELECT id, COALESCE(cost,-1), COALESCE(cost_currency,'') FROM session`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, cur string
		var cost float64
		if err := rows.Scan(&id, &cost, &cur); err != nil {
			t.Fatal(err)
		}
		got[id] = fmt.Sprintf("%g %s", cost, cur)
	}
	rows.Close()
	want := map[string]string{"lost": "0 USD", "lost2": "0 EUR", "unreported": "-1 ", "paid": "1.5 USD", "cl": "-1 "}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("session %s: cost %q, want %q", id, got[id], w)
		}
	}
	var turns, states, progress int
	s.db.QueryRow(`SELECT COUNT(*) FROM session_turn WHERE session_id IN ('lost','cl')`).Scan(&turns)
	s.db.QueryRow(`SELECT COUNT(*) FROM session_turn_state`).Scan(&states)
	s.db.QueryRow(`SELECT COUNT(*) FROM search_progress`).Scan(&progress)
	if turns != 3 || states != 2 || progress != 2 {
		t.Errorf("no turn or index row is dropped: %d turns, %d states, %d progress", turns, states, progress)
	}
	ts, err := s.Turns("lost")
	if err != nil || len(ts) != 2 || ts[0].ThoughtTokens != 0 {
		t.Fatalf("old turns carry no thought tokens: %+v %v", ts, err)
	}
	if err := s.AddTurns("lost", []Turn{{Seq: 5, TS: 50, ThoughtTokens: 7}}, nil); err != nil {
		t.Fatal(err)
	}
	if ts, err := s.Turns("lost"); err != nil || len(ts) != 3 || ts[2].ThoughtTokens != 7 {
		t.Fatalf("thought tokens: %+v %v", ts, err)
	}
}

// Throughput counts the turns that ran without a tool call, reported
// output tokens and whose start is known; the context peak is
// the largest context reported with the window it came with; models
// group per account.
func TestUsageSpeedContextAndAccounts(t *testing.T) {
	s := openForUsage(t,
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','opencode',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/w',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,model_name) VALUES
			('a','w','opencode','provider','sulky','stopped',1,1,'qwen'),
			('b','w','opencode','api_key','sulky','stopped',1,1,'qwen'),
			('c','w','claude','subscription','sulky','stopped',1,1,'')`)
	if err := s.AddTurns("a", []Turn{
		{Seq: 1, TS: 10000, StartedAt: 6000, OutputTokens: 160, ThoughtTokens: 60, ContextUsed: 5000, ContextSize: 32000, InputTokens: 10}, // counts: 160 (60 thinking) in 4 s
		{Seq: 2, TS: 20000, StartedAt: 16000, OutputTokens: 40, ContextUsed: 9000, ContextSize: 64000},                                     // counts: 40 in 4 s, the peak
		{Seq: 3, TS: 30000, StartedAt: 26000, OutputTokens: 500, Tools: 2, ContextUsed: 7000, ContextSize: 64000},                          // tool calls: no
		{Seq: 4, TS: 40000, OutputTokens: 500, ContextUsed: 1000, ContextSize: 64000},                                                      // start unknown: no
		{Seq: 5, TS: 50000, StartedAt: 50000, OutputTokens: 500},                                                                           // no duration: no
		{Seq: 6, TS: 60000, StartedAt: 55000},                                                                                              // a run that reported no tokens: no
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTurns("b", []Turn{{Seq: 1, TS: 10000, StartedAt: 9000, OutputTokens: 10, ContextUsed: 100, ContextSize: 8000}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTurns("c", []Turn{{Seq: 1, TS: 10000, StartedAt: 8000, OutputTokens: 70, CacheReadTokens: 5}}, nil); err != nil {
		t.Fatal(err)
	}
	models, err := s.UsageByModel("p", 0, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("by model: %+v", models)
	}
	byAccount := map[string]UsageModel{}
	for _, m := range models {
		byAccount[m.Harness+"/"+m.AuthMode+"/"+m.Model] = m
	}
	a, b, c := byAccount["opencode/provider/qwen"], byAccount["opencode/api_key/qwen"], byAccount["claude/subscription/"]
	if a.Turns != 6 || a.OutputTokens != 1700 || a.ThoughtTokens != 60 || a.GenTokens != 200 || a.GenMS != 8000 || a.ContextPeak != 9000 || a.ContextSize != 64000 {
		t.Errorf("provider: %+v", a)
	}
	if b.Turns != 1 || b.GenTokens != 10 || b.GenMS != 1000 || b.ContextPeak != 100 || b.ContextSize != 8000 {
		t.Errorf("api key: %+v", b)
	}
	if c.GenTokens != 70 || c.GenMS != 2000 || c.ContextPeak != 0 || c.ContextSize != 0 {
		t.Errorf("subscription: %+v", c)
	}
	if models[0].Harness != "opencode" || models[0].AuthMode != "provider" {
		t.Errorf("the most tokens first: %+v", models)
	}
	rows, err := s.Usage("p", 0, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	// Usage is per harness and billing mode.
	if len(rows) != 3 {
		t.Fatalf("rows: %+v", rows)
	}
	for _, r := range rows {
		if r.Harness == "opencode" && r.AuthMode == "provider" && (r.GenTokens != 200 || r.GenMS != 8000 || r.ContextPeak != 9000 || r.ContextSize != 64000 || r.ThoughtTokens != 60) {
			t.Errorf("provider row: %+v", r)
		}
	}
	// Turns that ended before since are left out of the peak as well.
	if m, err := s.UsageByModel("p", 15000, UsageAccount{}); err != nil || len(m) != 1 || m[0].ContextPeak != 9000 || m[0].GenMS != 4000 {
		t.Fatalf("since: %+v %v", m, err)
	}
}

// UsageByDay with a zone sums per local day, midnight to midnight: the day
// the clocks go forward has 23 hours, the day they go back 25, a turn
// shortly after local midnight belongs to the local day although its UTC
// day is the one before, and the window starts and ends at local
// midnights. Without a zone the same turns fall on UTC days.
func TestUsageByLocalDay(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := openForUsage(t,
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/w',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s','w','claude','subscription','sulky','stopped',1,1)`)
	local := func(mo time.Month, d, h, m int) int64 { return time.Date(2026, mo, d, h, m, 0, 0, berlin).UnixMilli() }
	var turns []Turn
	for i, ts := range []int64{
		local(3, 26, 23, 30),  // before the window (22:30 UTC on the 26th)
		local(3, 28, 23, 59),  // the 28th, CET
		local(3, 29, 0, 30),   // the 29th; UTC: 23:30 on the 28th
		local(3, 29, 23, 30),  // the 29th, CEST: the same local day, 23 hours long
		local(3, 30, 0, 15),   // the 30th; UTC: 22:15 on the 29th
		local(3, 31, 0, 10),   // after the window; UTC: 22:10 on the 30th
		local(10, 25, 0, 10),  // the 25th, CEST
		local(10, 25, 23, 50), // the 25th, CET: 25 hours later the same local day
	} {
		turns = append(turns, Turn{Seq: int64(i + 1), TS: ts, InputTokens: int64(1) << i})
	}
	if err := s.AddTurns("s", turns, nil); err != nil {
		t.Fatal(err)
	}
	str := func(days []UsageDay) string {
		var b []string
		for _, d := range days {
			b = append(b, fmt.Sprintf("%s %d %d", d.Day, d.Turns, d.InputTokens))
		}
		return fmt.Sprint(b)
	}
	from, to := time.Date(2026, 3, 27, 12, 0, 0, 0, berlin), time.Date(2026, 3, 30, 12, 0, 0, 0, berlin)
	days, err := s.UsageByDay("p", from, to, berlin, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := str(days), "[2026-03-27 0 0 2026-03-28 1 2 2026-03-29 2 12 2026-03-30 1 16]"; got != want {
		t.Errorf("local days around the spring change:\n got %s\nwant %s", got, want)
	}
	days, err = s.UsageByDay("p", from, to, nil, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := str(days), "[2026-03-27 0 0 2026-03-28 2 6 2026-03-29 2 24 2026-03-30 1 32]"; got != want {
		t.Errorf("UTC days of the same turns:\n got %s\nwant %s", got, want)
	}
	days, err = s.UsageByDay("p", time.Date(2026, 10, 24, 0, 0, 0, 0, berlin), time.Date(2026, 10, 26, 0, 0, 0, 0, berlin), berlin, UsageAccount{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := str(days), "[2026-10-24 0 0 2026-10-25 2 192 2026-10-26 0 0]"; got != want {
		t.Errorf("local days around the autumn change:\n got %s\nwant %s", got, want)
	}
	// A window of one day: today alone.
	if days, err := s.UsageByDay("p", to, to, berlin, UsageAccount{}); err != nil || str(days) != "[2026-03-30 1 16]" {
		t.Errorf("one day: %s %v", str(days), err)
	}
}

// An account (harness, billing mode or both) limits every usage sum:
// the sessions and costs of the rows, the models, the workspaces and the
// days; an empty field matches every value.
func TestUsageAccountFilter(t *testing.T) {
	s := openForUsage(t,
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','main','main','/w1',1),('w2','p','two','worktree','/w2',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,model_name,cost,cost_currency) VALUES
			('sub','w1','claude','subscription','sulky','stopped',1,1,'Opus',1,'USD'),
			('key','w2','claude','api_key','sulky','stopped',1,1,'Opus',2,'USD'),
			('oc','w2','opencode','api_key','sulky','stopped',1,1,'qwen',4,'USD')`)
	now := time.Now()
	for id, tokens := range map[string]int64{"sub": 1, "key": 10, "oc": 100} {
		if err := s.AddTurns(id, []Turn{{Seq: 1, TS: now.UnixMilli(), InputTokens: tokens}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		acct                     UsageAccount
		rows, models, workspaces string
		dayTurns                 int
		dayTokens                int64
	}{
		{UsageAccount{}, "claude/api_key 1 2 10 claude/subscription 1 1 1 opencode/api_key 1 4 100 ", "qwen Opus Opus ", "p/two p/main ", 3, 111},
		{UsageAccount{Harness: "claude"}, "claude/api_key 1 2 10 claude/subscription 1 1 1 ", "Opus Opus ", "p/two p/main ", 2, 11},
		{UsageAccount{AuthMode: "api_key"}, "claude/api_key 1 2 10 opencode/api_key 1 4 100 ", "qwen Opus ", "p/two ", 2, 110},
		{UsageAccount{Harness: "claude", AuthMode: "subscription"}, "claude/subscription 1 1 1 ", "Opus ", "p/main ", 1, 1},
		{UsageAccount{Harness: "codex"}, "", "", "", 0, 0},
	} {
		rows, err := s.Usage("p", 0, c.acct)
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, r := range rows {
			got += fmt.Sprintf("%s/%s %d %g %d ", r.Harness, r.AuthMode, r.Sessions, r.Cost, r.InputTokens)
		}
		if got != c.rows {
			t.Errorf("rows of %+v: %q, want %q", c.acct, got, c.rows)
		}
		models, err := s.UsageByModel("p", 0, c.acct)
		if err != nil {
			t.Fatal(err)
		}
		got = ""
		for _, m := range models {
			got += m.Model + " "
		}
		if got != c.models {
			t.Errorf("models of %+v: %q, want %q", c.acct, got, c.models)
		}
		wss, err := s.UsageByWorkspace("p", 0, c.acct)
		if err != nil {
			t.Fatal(err)
		}
		got = ""
		for _, w := range wss {
			got += w.Workspace + " "
		}
		if got != c.workspaces {
			t.Errorf("workspaces of %+v: %q, want %q", c.acct, got, c.workspaces)
		}
		days, err := s.UsageByDay("p", now, now, nil, c.acct)
		if err != nil {
			t.Fatal(err)
		}
		if len(days) != 1 || days[0].Turns != c.dayTurns || days[0].InputTokens != c.dayTokens {
			t.Errorf("days of %+v: %+v", c.acct, days)
		}
	}
}
