package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/testenv"
)

// Plan windows as the harness reports them (account.usage) and the tokens
// each turn spent (session.context_history, project.usage, for one project
// and for all); a restart folds the logs again without an older report
// replacing a newer one.
func TestPlanWindowsAndTokens(t *testing.T) {
	e := newEnv(t)
	repo, other := filepath.Join(t.TempDir(), "r"), filepath.Join(t.TempDir(), "o")
	gitRepo(t, repo)
	gitRepo(t, other)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "subscription"

[project.r]
harness = "fake"
[[project.r.repo]]
name = "r"
path = %q

[project.o]
harness = "fake"
[[project.o.repo]]
name = "o"
path = %q
`, fakeBin, repo, other))
	e.startDaemon()
	var u api.AccountUsageResult
	e.must(api.MAccountUsage, nil, &u)
	if len(u.Windows) != 0 {
		t.Fatalf("windows before any report: %+v", u)
	}
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r", Prompt: "PLANLIMIT:0.8"}, nil)
	e.waitSummary("r", "plan 0.8")
	for deadline, seen := time.After(5*time.Second), false; !seen; {
		select {
		case ev := <-c.Events:
			seen = ev.Type == bus.AccountUsage
		case <-deadline:
			t.Fatal("no account.usage event")
		}
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "r"}, Text: "PLANLIMIT:0.9"}, nil)
	e.waitSummary("r", "plan 0.9")
	check := func(when string) {
		t.Helper()
		e.must(api.MAccountUsage, nil, &u)
		// Sorted by window: five_hour (named at the top, numbers from
		// unifiedWindows), then seven_day (only in unifiedWindows).
		if len(u.Windows) != 2 || u.Windows[0].Harness != "fake" || u.Windows[0].Window != "five_hour" || u.Windows[0].Utilization == nil || *u.Windows[0].Utilization != 0.9 ||
			u.Windows[0].Status != "allowed_warning" || u.Windows[0].ResetsAt < time.Now().Unix() ||
			u.Windows[1].Window != "seven_day" || u.Windows[1].Utilization == nil || *u.Windows[1].Utilization != 0.2 {
			t.Fatalf("plan windows %s: %+v", when, u.Windows)
		}
		// Every report of the current window, oldest first, for its pace.
		r := u.Windows[0].Readings
		if len(r) != 2 || r[0].Utilization != 0.8 || r[1].Utilization != 0.9 || r[0].TS > r[1].TS || len(u.Windows[1].Readings) != 2 {
			t.Fatalf("readings %s: %+v / %+v", when, r, u.Windows[1].Readings)
		}
	}
	check("live")
	var h api.SessionContextHistoryResult
	e.eventually(10*time.Second, "two turns", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "r"}, &h)
		return len(h.Turns) == 2
	})
	if tr := h.Turns[1]; tr.InputTokens != 100 || tr.OutputTokens != 50 || tr.CacheReadTokens != 1000 || tr.CacheWriteTokens != 10 {
		t.Fatalf("turn tokens: %+v", tr)
	}
	var pu api.ProjectUsageResult
	e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "r"}, &pu)
	if len(pu.Rows) != 1 || pu.Rows[0].Turns != 2 || pu.Rows[0].InputTokens != 200 || pu.Rows[0].OutputTokens != 100 {
		t.Fatalf("project usage: %+v", pu.Rows)
	}
	// A second workspace whose session runs another model: one turn.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "r", Name: "w"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r/w", Model: "m1", Prompt: "DELAY hello"}, nil)
	e.waitSummary("r/w", "echo: DELAY hello")
	e.eventually(10*time.Second, "the second workspace's turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "r/w"}, &h)
		return len(h.Turns) == 1
	})
	// Another project's turn: in the sums over all projects only.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "o", Prompt: "hello"}, nil)
	e.waitSummary("o", "echo: hello")
	e.eventually(10*time.Second, "the other project's turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "o"}, &h)
		return len(h.Turns) == 1
	})
	breakdowns := func(when string) {
		t.Helper()
		e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "r"}, &pu)
		// The most tokens first; a turn counts for its session's model.
		if m := pu.ByModel; len(m) != 2 || m[0].Model != "Fake A" || m[0].Turns != 2 || m[0].InputTokens != 200 || m[0].OutputTokens != 100 || m[0].CacheReadTokens != 2000 ||
			m[1].Model != "Fake M1" || m[1].Turns != 1 || m[1].InputTokens != 100 || m[1].CacheWriteTokens != 10 {
			t.Fatalf("by model %s: %+v", when, m)
		}
		// The DELAY turn ran at least 1.5 s.
		if w := pu.ByWorkspace; len(w) != 2 || w[0].Workspace != "r/main" || w[0].WorkspaceID == "" || w[0].Turns != 2 || w[0].InputTokens != 200 ||
			w[1].Workspace != "r/w" || w[1].Turns != 1 || w[1].OutputTokens != 50 || w[1].TurnSeconds < 1 {
			t.Fatalf("by workspace %s: %+v", when, w)
		}
		d := pu.ByDay
		today := time.Now().UTC().Format(time.DateOnly)
		if len(d) != api.UsageDays || d[len(d)-1].Day != today || d[len(d)-1].Turns != 3 || d[len(d)-1].InputTokens != 300 ||
			d[0].Day != time.Now().UTC().AddDate(0, 0, 1-api.UsageDays).Format(time.DateOnly) || d[0].Turns != 0 {
			t.Fatalf("by day %s: first %+v, last %+v (%d days)", when, d[0], d[len(d)-1], len(d))
		}
		// Since limits the groups by model and workspace, not the days.
		e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "r", Since: time.Now().Add(time.Hour).UnixMilli()}, &pu)
		if len(pu.ByModel) != 0 || len(pu.ByWorkspace) != 0 || len(pu.ByDay) != api.UsageDays || pu.ByDay[len(pu.ByDay)-1].Turns != 3 {
			t.Fatalf("by model, workspace and day since later %s: %+v", when, pu)
		}
		// No project: every project's, in the same groups.
		var all api.ProjectUsageResult
		e.must(api.MProjectUsage, api.ProjectUsageParams{}, &all)
		if all.Project != "" || len(all.Rows) != 1 || all.Rows[0].Sessions != 3 || all.Rows[0].Turns != 4 || all.Rows[0].InputTokens != 400 {
			t.Fatalf("rows of all projects %s: %+v", when, all.Rows)
		}
		if m := all.ByModel; len(m) != 2 || m[0].Model != "Fake A" || m[0].Turns != 3 || m[1].Model != "Fake M1" || m[1].Turns != 1 {
			t.Fatalf("by model of all projects %s: %+v", when, m)
		}
		refs := map[string]int{}
		for _, w := range all.ByWorkspace {
			refs[w.Workspace] = w.Turns
		}
		if w := all.ByWorkspace; len(w) != 3 || w[0].Workspace != "r/main" || refs["r/w"] != 1 || refs["o/main"] != 1 {
			t.Fatalf("by workspace of all projects %s: %+v", when, w)
		}
		if d := all.ByDay; len(d) != api.UsageDays || d[len(d)-1].Turns != 4 || d[len(d)-1].InputTokens != 400 {
			t.Fatalf("by day of all projects %s: last %+v (%d days)", when, d[len(d)-1], len(d))
		}
	}
	breakdowns("live")
	e.killDaemon()
	e.startDaemon()
	check("after a restart")
	breakdowns("after a restart")
}

// project.usage for one account and in the person's zone: harness and
// auth_mode limit every part of the answer, tz makes the days local, days
// sets how many there are (capped at api.MaxUsageDays), and an unknown
// zone or a negative number of days is invalid params.
func TestProjectUsageAccountAndZone(t *testing.T) {
	e := newEnv(t)
	repo, other := filepath.Join(t.TempDir(), "r"), filepath.Join(t.TempDir(), "o")
	gitRepo(t, repo)
	gitRepo(t, other)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%[1]q]
auth    = "subscription"

[harness.fakeprov]
command = [%[1]q]
auth    = "provider"

[project.r]
harness = "fake"
[[project.r.repo]]
name = "r"
path = %[2]q

[project.o]
harness = "fakeprov"
[[project.o.repo]]
name = "o"
path = %[3]q
`, fakeBin, repo, other))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r", Prompt: "hello"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "o", Prompt: "hello"}, nil)
	var pu api.ProjectUsageResult
	e.eventually(10*time.Second, "both turns in the usage", func() bool {
		e.must(api.MProjectUsage, api.ProjectUsageParams{}, &pu)
		return len(pu.Rows) == 2 && pu.Rows[0].Turns == 1 && pu.Rows[1].Turns == 1
	})
	for _, c := range []struct {
		q    api.ProjectUsageParams
		want string // harness/auth_mode of every row, model and workspace
	}{
		{api.ProjectUsageParams{Harness: "fake"}, "fake/subscription fake/subscription r/main"},
		{api.ProjectUsageParams{AuthMode: "provider"}, "fakeprov/provider fakeprov/provider o/main"},
		{api.ProjectUsageParams{Harness: "fake", AuthMode: "provider"}, ""},
	} {
		e.must(api.MProjectUsage, c.q, &pu)
		var parts []string
		for _, r := range pu.Rows {
			parts = append(parts, r.Harness+"/"+r.AuthMode)
		}
		for _, m := range pu.ByModel {
			parts = append(parts, m.Harness+"/"+m.AuthMode)
		}
		for _, w := range pu.ByWorkspace {
			parts = append(parts, w.Workspace)
		}
		turns := 0
		for _, d := range pu.ByDay {
			turns += d.Turns
		}
		if got := strings.Join(parts, " "); got != c.want || turns != len(pu.ByWorkspace) {
			t.Errorf("project.usage %+v: %q with %d turns by day, want %q", c.q, got, turns, c.want)
		}
	}
	// Kiritimati is 14 hours ahead of UTC: its today is UTC's tomorrow
	// for most of the day.
	loc, err := time.LoadLocation("Pacific/Kiritimati")
	if err != nil {
		t.Fatal(err)
	}
	e.must(api.MProjectUsage, api.ProjectUsageParams{TZ: "Pacific/Kiritimati", Days: 30}, &pu)
	now := time.Now().In(loc)
	if d := pu.ByDay; len(d) != 30 || d[29].Day != now.Format(time.DateOnly) || d[29].Turns != 2 || d[0].Day != now.AddDate(0, 0, -29).Format(time.DateOnly) {
		t.Fatalf("30 local days: first %+v, last %+v (%d days)", d[0], d[len(d)-1], len(d))
	}
	e.must(api.MProjectUsage, api.ProjectUsageParams{Days: 1000}, &pu)
	if d := pu.ByDay; len(d) != api.MaxUsageDays || d[len(d)-1].Day != time.Now().UTC().Format(time.DateOnly) {
		t.Fatalf("days capped: %d days, last %+v", len(d), d[len(d)-1])
	}
	for _, bad := range []api.ProjectUsageParams{{TZ: "Mars/Olympus_Mons"}, {TZ: "Local"}, {Days: -1}} {
		var ae *api.Error
		if err := e.call(api.MProjectUsage, bad, nil); !errors.As(err, &ae) || ae.Code != acp.CodeInvalidParams {
			t.Errorf("project.usage %+v: %v, want invalid params", bad, err)
		}
	}
}

// Codex names its plan windows only to its app-server: the daemon asks
// the harness's limits_args command after a turn and while a session is
// open, keeps the windows from before when the answer fails, and asks no
// harness with limits_args = [].
func TestCodexPlanWindows(t *testing.T) {
	e := newEnv(t)
	e.extraEnv = []string{"SULKY_TEST_LIMITS_INTERVAL=300ms"}
	dir := t.TempDir()
	answer, asked, off := filepath.Join(dir, "answer"), filepath.Join(dir, "asked"), filepath.Join(dir, "off")
	if err := os.WriteFile(answer, []byte("8,2"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, other := filepath.Join(t.TempDir(), "r"), filepath.Join(t.TempDir(), "o")
	gitRepo(t, repo)
	gitRepo(t, other)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fakecodex]
command     = [%q]
auth        = "subscription"
limits_args = ["cli", "app-server"]
env         = { FAKE_CODEX_LIMITS = "@%s", FAKE_CODEX_LIMITS_LOG = %q }

[harness.fakeoff]
command     = [%q]
auth        = "subscription"
limits_args = []
env         = { FAKE_CODEX_LIMITS = "1,1", FAKE_CODEX_LIMITS_LOG = %q }

[project.r]
harness = "fakecodex"
[[project.r.repo]]
name = "r"
path = %q

[project.o]
harness = "fakeoff"
[[project.o.repo]]
name = "o"
path = %q
`, fakeBin, answer, asked, fakeBin, off, repo, other))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r", Prompt: "hello there"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "o", Prompt: "hello there"}, nil)
	usage := func(want string) {
		t.Helper()
		var got string
		testenv.Eventually(t, 10*time.Second, "codex plan windows "+want, func() bool {
			var u api.AccountUsageResult
			e.must(api.MAccountUsage, nil, &u)
			got = ""
			for _, w := range u.Windows {
				if w.Utilization == nil || w.SessionID != "" || w.ResetsAt < time.Now().Unix() {
					got += "?"
					continue
				}
				got += fmt.Sprintf("%s %s %s %g|", w.Harness, w.Window, w.Status, *w.Utilization)
			}
			return got == want
		})
	}
	usage("fakecodex five_hour allowed 0.08|fakecodex seven_day allowed 0.02|")

	// A failed answer keeps what was there; the next one replaces it.
	if err := os.WriteFile(answer, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	n := lines(t, asked)
	testenv.Eventually(t, 10*time.Second, "asked again", func() bool { return lines(t, asked) >= n+2 })
	usage("fakecodex five_hour allowed 0.08|fakecodex seven_day allowed 0.02|")
	if err := os.WriteFile(answer, []byte("100,40"), 0o600); err != nil {
		t.Fatal(err)
	}
	usage("fakecodex five_hour rejected 1|fakecodex seven_day allowed 0.4|")
	if _, err := os.Stat(off); !os.IsNotExist(err) {
		t.Errorf("limits_args = [] asked: %v", err)
	}
}

func lines(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

// Antigravity names its weekly window only to `agy usage --json`: the
// daemon runs the harness's limits_command like Codex' app-server and
// keeps the window from before when the command fails.
func TestAntigravityPlanWindows(t *testing.T) {
	e := newEnv(t)
	e.extraEnv = []string{"SULKY_TEST_LIMITS_INTERVAL=300ms"}
	dir := t.TempDir()
	answer, asked := filepath.Join(dir, "answer"), filepath.Join(dir, "asked")
	if err := os.WriteFile(answer, []byte("0.75"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "r")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.antigravity]
command        = [%q]
limits_command = [%q, "usage", "--json"]
env            = { FAKE_AGY_USAGE = "@%s", FAKE_AGY_USAGE_LOG = %q }

[project.r]
harness = "antigravity"
[[project.r.repo]]
name = "r"
path = %q
`, fakeBin, fakeBin, answer, asked, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r", Prompt: "hello there"}, nil)
	usage := func(want string) {
		t.Helper()
		var got string
		testenv.Eventually(t, 10*time.Second, "antigravity plan window "+want, func() bool {
			var u api.AccountUsageResult
			e.must(api.MAccountUsage, nil, &u)
			got = ""
			for _, w := range u.Windows {
				if w.Utilization == nil || w.ResetsAt < time.Now().Unix() {
					got += "?"
					continue
				}
				got += fmt.Sprintf("%s %s %s %g|", w.Harness, w.Window, w.Status, *w.Utilization)
			}
			return got == want
		})
	}
	usage("antigravity seven_day allowed 0.25|")
	if err := os.WriteFile(answer, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	n := lines(t, asked)
	testenv.Eventually(t, 10*time.Second, "asked again", func() bool { return lines(t, asked) >= n+2 })
	usage("antigravity seven_day allowed 0.25|")
	if err := os.WriteFile(answer, []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}
	usage("antigravity seven_day rejected 1|")
}

// account.usage over several accounts with several limits each: Codex'
// model-specific limit beside its main one, two Antigravity groups from a
// limits_command, and a harness that reports over ACP. The accounts come
// in a fixed order (claude, codex, antigravity, then by name), each with
// the window that binds; a harness that cannot report is silent; a group
// that goes away is gone at the next answer. Limits keep the order the
// harness reported them in (Gemini before Claude here).
func TestPlanAccounts(t *testing.T) {
	e := newEnv(t)
	e.extraEnv = []string{"SULKY_TEST_LIMITS_INTERVAL=300ms"}
	dir := t.TempDir()
	answer := filepath.Join(dir, "agy.json")
	group := func(name string, left float64) string {
		return fmt.Sprintf(`{"name":%q,"buckets":[{"window":"weekly","remaining_fraction":%g,"reset_time":"2099-01-01T00:00:00Z"}]}`, name, left)
	}
	write := func(groups ...string) {
		t.Helper()
		if err := os.WriteFile(answer, []byte(`{"status":"SUCCESS","command":{"data":{"groups":[`+strings.Join(groups, ",")+`]}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(group("Gemini Models", 0.75), group("Claude Models", 0))
	var repos []string
	for _, n := range []string{"a", "c", "g", "o"} {
		r := filepath.Join(t.TempDir(), n)
		gitRepo(t, r)
		repos = append(repos, r)
	}
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.aaa]
command = [%[1]q]
auth    = "subscription"

[harness.codex]
command = [%[1]q]
env     = { FAKE_CODEX_LIMITS = "8,2", FAKE_CODEX_LIMITS_BY_ID = "codex_spark,GPT-5.3-Codex-Spark,50,20" }

[harness.antigravity]
command        = [%[1]q]
limits_command = ["/bin/cat", %[2]q]

[harness.oc]
command = [%[1]q]
auth    = "provider"

[project.a]
harness = "aaa"
[[project.a.repo]]
name = "a"
path = %[3]q

[project.c]
harness = "codex"
[[project.c.repo]]
name = "c"
path = %[4]q

[project.g]
harness = "antigravity"
[[project.g.repo]]
name = "g"
path = %[5]q

[project.o]
harness = "oc"
[[project.o.repo]]
name = "o"
path = %[6]q
`, fakeBin, answer, repos[0], repos[1], repos[2], repos[3]))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "a", Prompt: "PLANLIMIT:0.5"}, nil)
	for _, w := range []string{"c", "g", "o"} {
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: w, Prompt: "hello there"}, nil)
	}
	usage := func(want string) {
		t.Helper()
		var got string
		testenv.Eventually(t, 15*time.Second, "plan accounts", func() bool {
			var u api.AccountUsageResult
			e.must(api.MAccountUsage, nil, &u)
			var parts []string
			for _, a := range u.Accounts {
				b := "-"
				if a.Binding != nil {
					b = a.Binding.Limit + "/" + a.Binding.Window
				}
				parts = append(parts, "account "+a.Harness+" "+b)
			}
			for _, w := range u.Windows {
				parts = append(parts, fmt.Sprintf("%s %s(%s) %s %d %s", w.Harness, w.Limit, w.LimitName, w.Window, w.WindowSecs, w.Status))
			}
			parts = append(parts, "silent "+strings.Join(u.Silent, ","))
			got = strings.Join(parts, "\n")
			return got == want
		})
	}
	usage(`account codex codex_spark/five_hour
account antigravity claude-models/seven_day
account aaa /five_hour
codex () five_hour 18000 allowed
codex () seven_day 604800 allowed
codex codex_spark(GPT-5.3-Codex-Spark) five_hour 18000 allowed
codex codex_spark(GPT-5.3-Codex-Spark) seven_day 604800 allowed
antigravity gemini-models(Gemini Models) seven_day 604800 allowed
antigravity claude-models(Claude Models) seven_day 604800 rejected
aaa () five_hour 18000 allowed_warning
aaa () seven_day 604800 allowed
silent oc`)
	// The group whose limit was reached goes away: so does its window.
	write(group("Gemini Models", 0.5))
	usage(`account codex codex_spark/five_hour
account antigravity gemini-models/seven_day
account aaa /five_hour
codex () five_hour 18000 allowed
codex () seven_day 604800 allowed
codex codex_spark(GPT-5.3-Codex-Spark) five_hour 18000 allowed
codex codex_spark(GPT-5.3-Codex-Spark) seven_day 604800 allowed
antigravity gemini-models(Gemini Models) seven_day 604800 allowed
aaa () five_hour 18000 allowed_warning
aaa () seven_day 604800 allowed
silent oc`)
}

// A harness on an own provider reports a cost of 0 and no plan: the cost
// still counts as reported, and what was measured shows per account and
// model: the thinking tokens, whether the agent counts them apart from the
// output (OpenCode: they are added to it) or inside it (Codex), the speed of
// a turn without tool calls and the context it filled.
func TestUsageProviderMeasurements(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "r")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.r]
harness = "fake"
[[project.r.repo]]
name = "r"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	// DELAY: the turn takes 1.5 s, so its speed can be measured.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r", Model: "m1", Prompt: "DELAY COST:0 THOUGHTAPART:30 hi"}, nil)
	e.waitSummary("r", "echo: DELAY COST:0 THOUGHTAPART:30 hi")
	var pu api.ProjectUsageResult
	e.eventually(10*time.Second, "the turn's report in the usage", func() bool {
		e.must(api.MProjectUsage, api.ProjectUsageParams{Project: "r"}, &pu)
		return len(pu.Rows) == 1 && pu.Rows[0].ContextPeak > 0
	})
	r := pu.Rows[0]
	if r.AuthMode != "provider" || r.Sessions != 1 || r.Costed != 1 || r.Cost != 0 || r.Currency != "USD" {
		t.Fatalf("a reported cost of 0: %+v", r)
	}
	if r.Turns != 1 || r.OutputTokens != 80 || r.ThoughtTokens != 30 || r.InputTokens != 100 {
		t.Fatalf("tokens: %+v", r)
	}
	if r.GenTokens != 80 || r.GenMS < 1400 || r.GenMS > 60000 || r.ContextPeak != 1200 || r.ContextSize != 200000 {
		t.Fatalf("speed and context: %+v", r)
	}
	if len(pu.ByModel) != 1 {
		t.Fatalf("by model: %+v", pu.ByModel)
	}
	if m := pu.ByModel[0]; m.Model != "Fake M1" || m.Harness != "fake" || m.AuthMode != "provider" || m.ThoughtTokens != 30 || m.GenTokens != 80 || m.GenMS != r.GenMS ||
		m.ContextPeak != 1200 || m.ContextSize != 200000 {
		t.Fatalf("model of the account: %+v", m)
	}
	var h api.SessionContextHistoryResult
	e.must(api.MSessionContextHistory, api.Target{Workspace: "r"}, &h)
	if len(h.Turns) != 1 || h.Turns[0].ThoughtTokens != 30 || h.Turns[0].OutputTokens != 80 {
		t.Fatalf("turn: %+v", h.Turns)
	}
	// Thinking inside the output tokens (Codex): the output stays 50.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "r"}, Text: "THOUGHT:20 again"}, nil)
	e.eventually(10*time.Second, "the second turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "r"}, &h)
		return len(h.Turns) == 2
	})
	if tr := h.Turns[1]; tr.ThoughtTokens != 20 || tr.OutputTokens != 50 {
		t.Fatalf("thinking inside the output: %+v", tr)
	}
}

// TestCodexLimitResets: Codex' used-up plan answers with a bare "Internal
// error"; the session is rate limited with Codex' words, and the end of
// the limit comes from the five-hour window the daemon reads from the
// app-server after the turn.
func TestCodexLimitResets(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "r")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

[harness.fakecodex]
command     = [%q]
auth        = "subscription"
limits_args = ["cli", "app-server"]
env         = { FAKE_CODEX_LIMITS = "100,10", FAKE_CODEX_RESETS = "1800,86400" }

[project.r]
harness = "fakecodex"
[[project.r.repo]]
name = "r"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	before := time.Now().Unix()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r", Prompt: "RATELIMIT:codex"}, nil)
	s := e.waitState("r", attention.RateLimited)
	if !strings.HasPrefix(s.LastError, "You’ve hit your usage limit.") {
		t.Fatalf("last error: %q", s.LastError)
	}
	var at int64
	testenv.Eventually(t, 10*time.Second, "reset time from the plan window", func() bool {
		at = e.session("r").RateLimitResetsAt
		return at >= before+1800 && at <= time.Now().Unix()+1800
	})
	var inbox api.InboxResult
	e.must(api.MInboxList, nil, &inbox)
	if len(inbox.Entries) != 1 || inbox.Entries[0].RateLimitResetsAt != at || inbox.Entries[0].LastError != s.LastError {
		t.Fatalf("inbox: %+v", inbox.Entries)
	}
}
