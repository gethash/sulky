package store

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The readings of a window are those of its current period: a report from
// the period before (it reset hours earlier) and one without a utilization
// stay out; a report folded again adds nothing.
func TestPlanReadings(t *testing.T) {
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
	u := func(f float64) *float64 { return &f }
	now := time.Now()
	reset := now.Add(time.Hour).Unix()
	at := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	reports := []PlanWindow{
		{Window: "five_hour", Status: "allowed", Utilization: u(0.9), ResetsAt: reset - 5*3600, TS: at(5 * time.Hour)}, // the period before
		{Window: "five_hour", Status: "allowed", Utilization: u(0.1), ResetsAt: reset, TS: at(3 * time.Hour)},
		{Window: "five_hour", Status: "allowed", ResetsAt: reset + 60, TS: at(2 * time.Hour)}, // no utilization
		{Window: "five_hour", Status: "allowed", Utilization: u(0.4), ResetsAt: reset + 1, TS: at(time.Hour)},
	}
	for range 2 {
		if err := s.Apply(Apply{SessionID: "s1", PlanWindows: reports}); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := s.PlanWindows()
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 1 || *ws[0].Utilization != 0.4 || ws[0].Harness != "claude" || ws[0].SessionID != "s1" {
		t.Fatalf("windows: %+v", ws)
	}
	r := ws[0].Readings
	if len(r) != 2 || r[0].Utilization != 0.1 || r[1].Utilization != 0.4 || r[0].TS != at(3*time.Hour) {
		t.Fatalf("readings: %+v", r)
	}
}

// Windows the daemon asked a harness for (Codex) carry no session, sit
// beside the reported ones of another harness, keep readings for the pace,
// and an older answer does not replace a newer one.
func TestHarnessPlanWindows(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u := func(f float64) *float64 { return &f }
	now := time.Now()
	reset := now.Add(time.Hour).Unix()
	ask := func(util float64, ago time.Duration) {
		t.Helper()
		if err := s.SetHarnessPlanWindows("codex", []PlanWindow{
			{Window: "five_hour", Status: "allowed", Utilization: u(util), ResetsAt: reset, TS: now.Add(-ago).UnixMilli()},
		}); err != nil {
			t.Fatal(err)
		}
	}
	ask(0.08, 2*time.Minute)
	ask(0.12, time.Minute)
	ask(0.05, 3*time.Minute) // older: stays out of the window
	if err := s.Apply(Apply{SessionID: "nosuch", PlanWindows: []PlanWindow{{Window: "five_hour", Status: "allowed", TS: now.UnixMilli()}}}); err != nil {
		t.Fatal(err) // a session that is gone writes nothing
	}
	ws, err := s.PlanWindows()
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 1 || ws[0].Harness != "codex" || ws[0].SessionID != "" || *ws[0].Utilization != 0.12 {
		t.Fatalf("windows: %+v", ws)
	}
	if r := ws[0].Readings; len(r) != 3 || r[0].Utilization != 0.05 || r[2].Utilization != 0.12 {
		t.Fatalf("readings: %+v", r)
	}
	if ws[0].WindowSecs != 18000 {
		t.Fatalf("a known window's length: %+v", ws[0])
	}
}

// An answer with several limits keeps each limit's windows and readings
// apart; a limit the next answer no longer names goes, an older answer
// removes nothing, and windows a session reported stay.
func TestHarnessPlanLimits(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','agy',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','feat','worktree','/w1',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,last_event_seq) VALUES('s1','w1','agy','subscription','sulky','stopped',1,1,9)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	u := func(f float64) *float64 { return &f }
	now := time.Now()
	reset := now.Add(72 * time.Hour).Unix()
	ts := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	gemini := func(util float64, ago time.Duration) PlanWindow {
		return PlanWindow{Limit: "gemini-models", LimitName: "Gemini Models", Window: "seven_day", Status: "allowed", Utilization: u(util), ResetsAt: reset, TS: ts(ago)}
	}
	claude := func(util float64, ago time.Duration) PlanWindow {
		return PlanWindow{Limit: "claude-models", LimitName: "Claude Models", Window: "seven_day", Status: "allowed", Utilization: u(util), ResetsAt: reset, TS: ts(ago)}
	}
	// A window a session reported, of the main limit.
	if err := s.Apply(Apply{SessionID: "s1", PlanWindows: []PlanWindow{{Window: "five_hour", Status: "allowed", Utilization: u(0.3), ResetsAt: now.Add(time.Hour).Unix(), TS: ts(time.Hour)}}}); err != nil {
		t.Fatal(err)
	}
	for _, answer := range [][]PlanWindow{
		{gemini(0.1, 3*time.Minute), claude(0.5, 3*time.Minute)},
		{gemini(0.2, 2*time.Minute), claude(0.6, 2*time.Minute)},
		{gemini(0.05, 4*time.Minute)}, // older: removes nothing
	} {
		if err := s.SetHarnessPlanWindows("agy", answer); err != nil {
			t.Fatal(err)
		}
	}
	got := func() string {
		t.Helper()
		ws, err := s.PlanWindows()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, w := range ws {
			out = append(out, fmt.Sprintf("%s/%s/%s %s %d %g r%d", w.Harness, w.Limit, w.LimitName, w.Window, w.WindowSecs, *w.Utilization, len(w.Readings)))
		}
		return strings.Join(out, "|")
	}
	if g, want := got(), "agy// five_hour 18000 0.3 r1|agy/gemini-models/Gemini Models seven_day 604800 0.2 r3|agy/claude-models/Claude Models seven_day 604800 0.6 r2"; g != want {
		t.Fatalf("windows:\n%s\nwant\n%s", g, want)
	}
	// Claude Models went away: its window goes, the session's stays.
	if err := s.SetHarnessPlanWindows("agy", []PlanWindow{gemini(0.25, time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if g, want := got(), "agy// five_hour 18000 0.3 r1|agy/gemini-models/Gemini Models seven_day 604800 0.25 r4"; g != want {
		t.Fatalf("after a group went:\n%s\nwant\n%s", g, want)
	}
}

// Binding: the window that stops work first, per the rule in its comment.
func TestBinding(t *testing.T) {
	now := time.Now()
	u := func(f float64) *float64 { return &f }
	hour := now.Add(time.Hour).Unix()
	// The week resets in a day: six days in, its share lasts (≤ 0.85) at
	// the pace since its start; the five hours reset in one (≤ 0.75).
	week := now.Add(24 * time.Hour).Unix()
	ms := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	five := func(util float64) PlanWindow {
		return PlanWindow{Window: "five_hour", WindowSecs: 18000, Status: "allowed", Utilization: u(util), ResetsAt: hour, TS: ms(0)}
	}
	seven := func(util float64) PlanWindow {
		return PlanWindow{Window: "seven_day", WindowSecs: 604800, Status: "allowed", Utilization: u(util), ResetsAt: week, TS: ms(0)}
	}
	opus := func(util float64) PlanWindow {
		w := seven(util)
		w.Limit, w.Window = "opus", "seven_day_opus"
		return w
	}
	with := func(w PlanWindow, f func(*PlanWindow)) PlanWindow { f(&w); return w }
	// Readings that run out before the reset: 0.3 → 0.6 in 12 hours.
	pacing := func(w PlanWindow) PlanWindow {
		w.Readings = []PlanReading{{TS: ms(12 * time.Hour), Utilization: 0.3}, {TS: ms(0), Utilization: 0.6}}
		return w
	}
	for _, c := range []struct {
		name string
		ws   []PlanWindow
		want string
	}{
		{"nothing", nil, "none"},
		{"far from every limit", []PlanWindow{with(five(0), func(w *PlanWindow) { w.Utilization = nil }), with(seven(0), func(w *PlanWindow) { w.Utilization = nil })}, "none"},
		{"the higher share", []PlanWindow{five(0.2), seven(0.4)}, "/seven_day"},
		{"a tie goes to the shorter", []PlanWindow{seven(0.4), five(0.4)}, "/five_hour"},
		{"a share beats none", []PlanWindow{with(five(0), func(w *PlanWindow) { w.Utilization = nil }), seven(0.1)}, "/seven_day"},
		{"reset since", []PlanWindow{with(five(0.9), func(w *PlanWindow) { w.ResetsAt = now.Add(-time.Minute).Unix() }), seven(0.1)}, "/seven_day"},
		{"rejected wins", []PlanWindow{five(0.95), with(seven(0.5), func(w *PlanWindow) { w.Status = "rejected" })}, "/seven_day"},
		{"rejected without a share", []PlanWindow{five(0.95), with(opus(0), func(w *PlanWindow) { w.Status, w.Utilization = "rejected", nil })}, "opus/seven_day_opus"},
		{"used up counts as reached", []PlanWindow{five(0.5), seven(1)}, "/seven_day"},
		{"of two reached, the earlier reset", []PlanWindow{with(seven(1), func(w *PlanWindow) { w.Status = "rejected" }), with(five(1), func(w *PlanWindow) { w.Status = "rejected" })}, "/five_hour"},
		{"runs out before its reset", []PlanWindow{five(0.7), pacing(seven(0.6))}, "/seven_day"},
		{"another limit runs out", []PlanWindow{five(0.7), seven(0.5), pacing(opus(0.6))}, "opus/seven_day_opus"},
		{"of two running out, the earlier", []PlanWindow{pacing(seven(0.6)), with(pacing(opus(0.6)), func(w *PlanWindow) { w.Readings[0].Utilization = 0.1 })}, "opus/seven_day_opus"},
		{"slow use lasts", []PlanWindow{five(0.7), with(pacing(seven(0.6)), func(w *PlanWindow) { w.Readings[0].Utilization = 0.59 })}, "/five_hour"},
		{"readings too close: the pace since the start", []PlanWindow{five(0.3), with(pacing(seven(0.6)), func(w *PlanWindow) { w.Readings[0].TS = ms(time.Minute) })}, "/seven_day"},
		// One reading: the line starts at the window's start. Four hours
		// in at 0.4 it lasts ten; one hour in, 2.5 (the reset is in 4).
		{"from the window's start", []PlanWindow{seven(0.5), with(five(0.4), func(w *PlanWindow) { w.Readings = []PlanReading{{TS: ms(0), Utilization: 0.4}} })}, "/seven_day"},
		{"from the window's start, running out", []PlanWindow{seven(0.5), with(five(0.4), func(w *PlanWindow) { w.ResetsAt = now.Add(4 * time.Hour).Unix() })}, "/five_hour"},
		{"a length from the name", []PlanWindow{with(seven(0.4), func(w *PlanWindow) { w.WindowSecs = 0 }), with(five(0.4), func(w *PlanWindow) { w.WindowSecs = 0 })}, "/five_hour"},
	} {
		got := "none"
		if r := Binding(c.ws, now); r != nil {
			got = r.Limit + "/" + r.Window
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// TestMigratePlanLimits: windows and readings from before limits had ids
// stay, as the main limit's with their length; Claude's weeks per model
// become their limits.
func TestMigratePlanLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 32; i++ {
		names, _ := fs.Glob(migrations, fmt.Sprintf("migrations/%03d_*.sql", i))
		b, _ := migrations.ReadFile(names[0])
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatalf("%s: %v", names[0], err)
		}
	}
	reset := time.Now().Add(time.Hour).Unix()
	ts := time.Now().UnixMilli()
	for _, q := range []string{"PRAGMA user_version = 32",
		fmt.Sprintf(`INSERT INTO plan_window(harness,window,status,utilization,resets_at,ts,session_id) VALUES('claude','five_hour','allowed',0.5,%d,%d,'s1')`, reset, ts),
		fmt.Sprintf(`INSERT INTO plan_window(harness,window,status,utilization,resets_at,ts,session_id) VALUES('claude','seven_day_opus','allowed',0.7,%d,%d,'s1')`, reset, ts),
		fmt.Sprintf(`INSERT INTO plan_window(harness,window,status,utilization,resets_at,ts,session_id) VALUES('codex','overage','allowed',0.1,%d,%d,'')`, reset, ts),
		fmt.Sprintf(`INSERT INTO plan_reading(harness,window,ts,utilization,resets_at,session_id) VALUES('claude','five_hour',%d,0.5,%d,'s1')`, ts, reset),
		fmt.Sprintf(`INSERT INTO plan_reading(harness,window,ts,utilization,resets_at,session_id) VALUES('claude','seven_day_opus',%d,0.7,%d,'s1')`, ts, reset),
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
	ws, err := s.PlanWindows()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, w := range ws {
		got = append(got, fmt.Sprintf("%s/%s/%s %s %d %g r%d", w.Harness, w.Limit, w.LimitName, w.Window, w.WindowSecs, *w.Utilization, len(w.Readings)))
	}
	if g, want := strings.Join(got, "|"), "claude// five_hour 18000 0.5 r1|claude/opus/Opus seven_day_opus 604800 0.7 r1|codex// overage 0 0.1 r0"; g != want {
		t.Fatalf("after the migration:\n%s\nwant\n%s", g, want)
	}
}

// Limits list as the harness reported them (the main one first), not by
// id; a report of one limit alone leaves the positions as they were.
func TestPlanLimitOrder(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UnixMilli()
	w := func(limit string) PlanWindow {
		return PlanWindow{Limit: limit, Window: "seven_day", Status: "allowed", TS: now}
	}
	order := func() string {
		t.Helper()
		ws, err := s.PlanWindows()
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, x := range ws {
			ids = append(ids, x.Limit+":"+strconv.Itoa(x.LimitPos))
		}
		return strings.Join(ids, ",")
	}
	if err := s.SetHarnessPlanWindows("h", []PlanWindow{w("zeta"), w(""), w("alpha"), w("mid")}); err != nil {
		t.Fatal(err)
	}
	if got, want := order(), ":1,zeta:0,alpha:2,mid:3"; got != want {
		t.Fatalf("order %s, want %s", got, want)
	}
	one := w("mid")
	if err := s.SetHarnessPlanWindows("h", []PlanWindow{one}); err != nil {
		t.Fatal(err)
	}
	if got, want := order(), ":1,zeta:0,alpha:2,mid:3"; got != want {
		t.Fatalf("after a lone report %s, want %s", got, want)
	}
}

// A limit whose error named no end (Codex, Antigravity) takes the end of
// its harness's used-up window, whichever comes first: the limit (the
// daemon reads the windows when the turn ends) or the window. A session
// of another harness, one whose error named a time, and a window that
// is not used up or already reset stay out.
func TestLimitResetsFromPlanWindow(t *testing.T) {
	s := openForUsage(t,
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','codex',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/w',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES
			('first','w','codex','subscription','sulky','running',1,1),
			('later','w','codex','subscription','sulky','running',1,1),
			('named','w','codex','subscription','sulky','running',1,1),
			('other','w','claude','subscription','sulky','running',1,1)`)
	u := func(f float64) *float64 { return &f }
	now := time.Now()
	reset := now.Add(time.Hour).Unix()
	limited := func(id string, at int64) {
		t.Helper()
		if err := s.Apply(Apply{SessionID: id, Progress: &SessionProgress{State: "rate_limited", RateLimitResetsAt: at}}); err != nil {
			t.Fatal(err)
		}
	}
	resets := func(id string) int64 {
		t.Helper()
		var at sql.NullInt64
		if err := s.db.QueryRow(`SELECT rate_limit_resets_at FROM session WHERE id=?`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at.Int64
	}

	limited("first", 0)
	limited("named", 42)
	limited("other", 0)
	if err := s.SetHarnessPlanWindows("codex", []PlanWindow{
		{Window: "five_hour", Status: "rejected", Utilization: u(1), ResetsAt: reset, TS: now.UnixMilli()},
		{Window: "seven_day", Status: "allowed", Utilization: u(0.2), ResetsAt: reset - 60, TS: now.UnixMilli()},
		{Limit: "old", Window: "five_hour", Status: "rejected", Utilization: u(1), ResetsAt: now.Add(-time.Minute).Unix(), TS: now.UnixMilli()},
	}); err != nil {
		t.Fatal(err)
	}
	if resets("first") != 0 {
		t.Fatal("filled before the daemon asked")
	}
	n, err := s.FillLimitResets("codex")
	if err != nil || n != 1 {
		t.Fatalf("filled %d, %v", n, err)
	}
	if resets("first") != reset || resets("named") != 42 || resets("other") != 0 {
		t.Fatalf("first %d named %d other %d", resets("first"), resets("named"), resets("other"))
	}
	// The window is there before the limit: the fold's progress gets it.
	limited("later", 0)
	if resets("later") != reset {
		t.Fatalf("later: %d", resets("later"))
	}
	// Folding again keeps it; the next prompt's progress clears it.
	limited("later", 0)
	if resets("later") != reset {
		t.Fatalf("folded again: %d", resets("later"))
	}
	if err := s.Apply(Apply{SessionID: "later", Progress: &SessionProgress{State: "running"}}); err != nil {
		t.Fatal(err)
	}
	if resets("later") != 0 {
		t.Fatalf("running: %d", resets("later"))
	}
}
