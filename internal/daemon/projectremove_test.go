package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// projectConfig is a fake-harness config with the projects web and, when
// withWeb is false, only ops: the second form is web taken out by hand.
func projectConfig(repos string, withWeb bool) string {
	cfg := fmt.Sprintf(`
[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.ops]
harness = "fake"
[[project.ops.repo]]
name = "ops"
path = %q
`, fakeBin, filepath.Join(repos, "ops"))
	if withWeb {
		cfg += fmt.Sprintf(`
[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, filepath.Join(repos, "web"))
	}
	return cfg
}

// TestProjectRemoveRefusesOpenApproval: an open approval refuses
// project.remove even with confirm, as it refuses an archive; nothing is
// stopped and config.toml keeps the project.
func TestProjectRemoveRefusesOpenApproval(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	for _, r := range []string{"web", "ops"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	e.writeConfig(projectConfig(repos, true))
	e.startDaemon()

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "PERMIT"}, nil)
	e.waitState("web", attention.NeedsApproval)
	for _, confirm := range []bool{false, true} {
		err := e.call(api.MProjectRemove, api.ProjectRemoveParams{Project: "web", Confirm: confirm}, nil)
		if err == nil || !strings.Contains(err.Error(), "approval") || !strings.Contains(err.Error(), "not removed") {
			t.Fatalf("remove (confirm %v) with an open approval: %v", confirm, err)
		}
	}
	if s := e.session("web"); s.EndedAt != 0 {
		t.Fatal("a refused remove stopped the agent")
	}
	cfg, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml"))
	if !strings.Contains(string(cfg), "[project.web]") {
		t.Fatalf("a refused remove changed config.toml:\n%s", cfg)
	}
}

// TestLeftoverSessions: a session whose project left config.toml by hand
// keeps running, and system.check (sulky doctor) names it with the stop
// that ends it; after that stop the check is ok again.
func TestLeftoverSessions(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	for _, r := range []string{"web", "ops"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	e.writeConfig(projectConfig(repos, true))
	e.startDaemon()

	leftovers := func() api.CheckItem {
		t.Helper()
		var res api.SystemCheckResult
		e.must(api.MSystemCheck, nil, &res)
		for _, it := range res.Items {
			if it.ID == "leftovers" {
				return it
			}
		}
		t.Fatalf("no leftovers item in %+v", res.Items)
		return api.CheckItem{}
	}

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hello"}, nil)
	sess := e.waitState("web", attention.AwaitingInput)
	if it := leftovers(); it.Status != api.CheckOK {
		t.Fatalf("leftovers with every project in config: %+v", it)
	}

	e.writeConfig(projectConfig(repos, false))
	e.must(api.MConfigReload, nil, nil)
	it := leftovers()
	if it.Status != api.CheckWarn || !strings.Contains(it.Detail, sess.ID+" (web/main)") || it.Fix != "sulky s stop "+sess.ID {
		t.Fatalf("leftovers after web left config.toml: %+v", it)
	}
	var s store.Session
	e.must(api.MSessionGet, api.Target{Session: sess.ID}, &s)
	if s.EndedAt != 0 {
		t.Fatal("taking a project out by hand stopped its session")
	}

	e.must(api.MSessionStop, api.Target{Session: sess.ID}, nil)
	e.eventually(10*time.Second, "the leftover session did not end", func() bool {
		var s store.Session
		e.must(api.MSessionGet, api.Target{Session: sess.ID}, &s)
		return s.EndedAt != 0
	})
	if it := leftovers(); it.Status != api.CheckOK {
		t.Fatalf("leftovers after the stop: %+v", it)
	}
}

// TestProjectRemovePartial: a remove that fails after it stopped the
// project's agents – here config.toml holds the project as an inline
// table, which the edit cannot take out – says which it stopped in
// error.data (ProjectRemoveResult.Stopped), and the project stays.
func TestProjectRemovePartial(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`project.web = { harness = "fake", repo = [{ name = "web", path = %q }] }

[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"
`, repo, fakeBin))
	e.startDaemon()

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hello"}, nil)
	sess := e.waitState("web", attention.AwaitingInput)
	var res api.ProjectRemoveResult
	err := e.call(api.MProjectRemove, api.ProjectRemoveParams{Project: "web", Confirm: true}, &res)
	if err == nil || !strings.Contains(err.Error(), "not removed") {
		t.Fatalf("remove of an inline project: %v", err)
	}
	if res.Project != "web" || len(res.Stopped) != 1 || res.Stopped[0] != sess.ID {
		t.Fatalf("error data: %+v (%v)", res, err)
	}
	var s store.Session
	e.must(api.MSessionGet, api.Target{Session: sess.ID}, &s)
	if s.EndedAt == 0 {
		t.Fatal("the stopped session did not end")
	}
	e.must(api.MProjectConfig, api.ProjectRef{Project: "web"}, nil)
}
