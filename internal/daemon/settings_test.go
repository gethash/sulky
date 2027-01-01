package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/forge/forgetest"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// TestProjectSettings: project.config shows a project with defaults
// resolved and MCP secrets as names only; project.update, add_repo and
// remove_repo change config.toml as text (comments survive), refuse what
// would not load, announce project.changed and leave running sessions as
// they are.
func TestProjectSettings(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	for _, r := range []string{"site", "api", "docs"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	e.writeConfig(fmt.Sprintf(`
# my projects
[harness.fake]
command = [%q]
auth    = "provider"
ask_mode = "default"
stops   = { plan = ["plan"], ask = ["default"], edits = ["acceptEdits"], auto = ["auto"] }

[harness.plain]
command = [%q]
auth    = "provider"

[project.web]
name    = "Web shop"  # shown in the board
harness = "fake"
model   = "m1"
copy_files = [
  ".env",   # secrets
]

# the main repo
[[project.web.repo]]
name = "site"
path = %q

[[project.web.repo]]
name = "api"
path = %q

[[project.web.mcp]]
name    = "tracker"
command = ["tracker-mcp", "--token", "s3cret-arg", "--api-key=s3cret-flag", "ghp_s3cretABCDEFGHIJKLMNOPQRSTUV", "--verbose"]
env     = { TRACKER_TOKEN = "s3cret-value" }

[[project.web.mcp]]
name = "docs"
type = "http"
url  = "https://bot:s3cret-pass@mcp.example/v1?token=s3cret-query&team=a"
headers = { Authorization = "Bearer s3cret-header" }
`, fakeBin, fakeBin, filepath.Join(repos, "site"), filepath.Join(repos, "api")))
	e.startDaemon()

	var pc api.ProjectConfig
	e.must(api.MProjectConfig, api.ProjectRef{Project: "web"}, &pc)
	if pc.Name != "Web shop" || pc.Model != "m1" || !pc.Notify || !pc.CommitTrailer || !pc.SulkyTools || pc.AgentPRs != "propose" || len(pc.Repos) != 2 || pc.CopyFiles[0] != ".env" {
		t.Fatalf("config: %+v", pc)
	}
	if len(pc.MCP) != 2 || strings.Join(pc.MCP[0].EnvKeys, ",") != "TRACKER_TOKEN" || strings.Join(pc.MCP[1].HeaderKeys, ",") != "Authorization" {
		t.Fatalf("mcp: %+v", pc.MCP)
	}
	if b, _ := json.Marshal(pc); strings.Contains(string(b), "s3cret") || !strings.Contains(pc.MCP[1].URL, "mcp.example/v1") {
		t.Fatalf("an MCP secret reached the API: %s", b)
	}
	if c := pc.MCP[0].Command; len(c) != 6 || c[0] != "tracker-mcp" || c[1] != "--token" || c[5] != "--verbose" {
		t.Fatalf("mcp command lost its shape: %q", c)
	}
	if err := e.call(api.MProjectConfig, api.ProjectRef{Project: "nope"}, nil); err == nil {
		t.Fatal("config of an unknown project")
	}

	// a session runs on the old settings meanwhile
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	e.waitSummary("web", "echo: hi")

	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	off := false
	files := []string{".env", "config/local.yml"}
	pc = api.ProjectConfig{} // a field left out (omitempty) must not keep its old value
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", Model: str(""), Effort: str("low"), CopyFiles: &files, Notify: &off,
		Setup: str("npm ci\nnpm run build\n"), SulkyTools: &off, AgentPRs: str("open")}, &pc)
	if pc.SulkyTools || pc.AgentPRs != "open" {
		t.Fatalf("sulky_tools and agent_prs: %+v", pc)
	}
	if err := e.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", AgentPRs: str("always")}, nil); err == nil {
		t.Fatal("agent_prs = always accepted")
	}
	if pc.Model != "" || pc.Effort != "low" || pc.Notify || len(pc.CopyFiles) != 2 || pc.Setup != "npm ci\nnpm run build\n" || !strings.Contains(pc.Note, "running sessions keep") {
		t.Fatalf("after update: %+v", pc)
	}
	changed := false
	for deadline := time.After(5 * time.Second); !changed; {
		select {
		case ev := <-c.Events:
			changed = ev.Type == bus.ProjectChanged
		case <-deadline:
			t.Fatal("no project.changed")
		}
	}
	cfg, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml"))
	for _, keep := range []string{"# my projects", "# shown in the board", "# the main repo"} {
		if !strings.Contains(string(cfg), keep) {
			t.Errorf("comment %q lost:\n%s", keep, cfg)
		}
	}
	if strings.Contains(string(cfg), `model   = "m1"`) || strings.Contains(string(cfg), "# secrets") {
		t.Fatalf("old values left behind:\n%s", cfg)
	}
	if s := e.session("web"); s.EndedAt != 0 || s.State != attention.AwaitingInput {
		t.Fatalf("the running session was touched: %+v", s)
	}

	// refusals leave the file as it was
	for name, q := range map[string]api.ProjectUpdateParams{
		"approvals value":    {Project: "web", Approvals: str("sometimes")},
		"unknown harness":    {Project: "web", Harness: str("nope")},
		"ask without a mode": {Project: "web", Harness: str("plain"), Approvals: str("ask")},
		"unknown project":    {Project: "nope", Model: str("x")},
		"copy_files outside": {Project: "web", CopyFiles: &[]string{"../secrets"}},
	} {
		if err := e.call(api.MProjectUpdate, q, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if again, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml")); string(again) != string(cfg) {
		t.Fatalf("a refused update changed the file:\n%s", again)
	}

	// repos
	pc = api.ProjectConfig{}
	e.must(api.MProjectAddRepo, api.ProjectAddRepoParams{Project: "web", Repo: api.ProjectRepo{Name: "docs", Path: filepath.Join(repos, "docs"), DefaultBranch: "main"}}, &pc)
	if len(pc.Repos) != 3 || pc.Repos[2].Name != "docs" || pc.Repos[2].DefaultBranch != "main" {
		t.Fatalf("add repo: %+v", pc.Repos)
	}
	e.eventually(5*time.Second, "main workspace has the new repo", func() bool { return len(e.workspace("web/main").Repos) == 3 })
	for name, q := range map[string]api.ProjectAddRepoParams{
		"duplicate": {Project: "web", Repo: api.ProjectRepo{Name: "docs", Path: filepath.Join(repos, "docs")}},
		"no dir":    {Project: "web", Repo: api.ProjectRepo{Name: "x", Path: filepath.Join(repos, "nope")}},
		"bad name":  {Project: "web", Repo: api.ProjectRepo{Name: "Bad Name", Path: filepath.Join(repos, "docs")}},
	} {
		if err := e.call(api.MProjectAddRepo, q, nil); err == nil {
			t.Errorf("add repo %s: accepted", name)
		}
	}
	pc = api.ProjectConfig{}
	e.must(api.MProjectRemoveRepo, api.ProjectRemoveRepoParams{Project: "web", Name: "site"}, &pc)
	if len(pc.Repos) != 2 || pc.Repos[0].Name != "api" {
		t.Fatalf("remove repo: %+v", pc.Repos)
	}
	main := e.workspace("web/main")
	if _, err := os.Lstat(filepath.Join(main.Path, "site")); !os.IsNotExist(err) || len(main.Repos) != 2 {
		t.Fatalf("main workspace after removing site: %+v (link: %v)", main, err)
	}
	e.must(api.MProjectRemoveRepo, api.ProjectRemoveRepoParams{Project: "web", Name: "docs"}, nil)
	if err := e.call(api.MProjectRemoveRepo, api.ProjectRemoveRepoParams{Project: "web", Name: "api"}, nil); err == nil || !strings.Contains(err.Error(), "last repo") {
		t.Fatalf("removing the last repo: %v", err)
	}
	if err := e.call(api.MProjectRemoveRepo, api.ProjectRemoveRepoParams{Project: "web", Name: "nope"}, nil); err == nil {
		t.Fatal("removing an unknown repo")
	}
	cfg, _ = os.ReadFile(filepath.Join(e.layout.Home, "config.toml"))
	if !strings.Contains(string(cfg), "# my projects") || strings.Contains(string(cfg), `name = "site"`) {
		t.Fatalf("after the repo changes:\n%s", cfg)
	}

	// The approvals guard: a guarded project cannot default to a mode that
	// does not ask, ending the guard needs confirm, and a start never
	// leaves the asking modes.
	pc = api.ProjectConfig{}
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", Approvals: str("ask")}, &pc)
	if !pc.Guarded {
		t.Fatalf("not guarded: %+v", pc)
	}
	if err := e.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", Mode: str("bypassPermissions")}, nil); err == nil || !strings.Contains(err.Error(), "does not ask") {
		t.Fatalf("a non-asking default mode: %v", err)
	}
	// The same for the default stop: edits and auto answer by themselves.
	if err := e.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", DefaultStop: str("auto")}, nil); err == nil || !strings.Contains(err.Error(), "answers permission requests itself") {
		t.Fatalf("a default stop that does not ask: %v", err)
	}
	pc = api.ProjectConfig{}
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", DefaultStop: str("plan")}, &pc)
	if cfg, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml")); pc.DefaultStop != "plan" || !strings.Contains(string(cfg), `stop = 'plan'`) {
		t.Fatalf("default stop: %+v\n%s", pc, cfg)
	}
	pc = api.ProjectConfig{}
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", DefaultStop: str("")}, &pc)
	if pc.DefaultStop != "" {
		t.Fatalf("default stop not removed: %+v", pc)
	}
	var ae *api.Error
	if err := e.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", Approvals: str("")}, nil); !errors.As(err, &ae) || ae.Code != api.CodeConfirm {
		t.Fatalf("ending the guard without confirm: %v", err)
	}
	if err := e.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", Harness: str("plain"), Approvals: str("ask")}, nil); err == nil {
		t.Fatal("a harness that cannot ask")
	}
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", Name: str("Web")}, nil) // unrelated changes still work
	e.must(api.MSessionStop, api.Target{Workspace: "web"}, nil)
	e.waitEnded("web")
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Mode: "bypassPermissions"}, nil)
	e.eventually(5*time.Second, "started in the asking mode", func() bool { return e.session("web").Mode == "default" })
	e.must(api.MSessionStop, api.Target{Workspace: "web"}, nil)
	e.waitEnded("web")
	pc = api.ProjectConfig{}
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", Approvals: str(""), Confirm: true}, &pc)
	if pc.Guarded || pc.Approvals != "" {
		t.Fatalf("guard not ended: %+v", pc)
	}

	// project.add takes a stop, with the same guard: edits and auto not
	// together with approvals = "ask", no stop the harness lacks.
	newRepo := filepath.Join(t.TempDir(), "new")
	gitRepo(t, newRepo)
	add := func(id, stop, approvals, harness string) error {
		return e.call(api.MProjectAdd, api.ProjectAddParams{ID: id, Harness: harness, Stop: stop, Approvals: approvals,
			Repos: []api.ProjectRepo{{Name: "new", Path: newRepo}}}, nil)
	}
	if err := add("guarded", "auto", "ask", "fake"); err == nil || !strings.Contains(err.Error(), "answers permission requests itself") {
		t.Fatalf("project.add with auto under approvals = ask: %v", err)
	}
	if err := add("plainstop", "plan", "", "plain"); err == nil || !strings.Contains(err.Error(), "has no stop") {
		t.Fatalf("project.add with a stop the harness lacks: %v", err)
	}
	if err := add("plainask", "", "ask", "plain"); err == nil || !strings.Contains(err.Error(), "cannot be enforced") {
		t.Fatalf("project.add with approvals = ask on a harness that cannot ask: %v", err)
	}
	if err := add("asks", "plan", "ask", "fake"); err != nil {
		t.Fatal(err)
	}
	pc = api.ProjectConfig{}
	e.must(api.MProjectConfig, api.ProjectRef{Project: "asks"}, &pc)
	if cfg, _ := os.ReadFile(e.layout.Config()); pc.DefaultStop != "plan" || !pc.Guarded || !strings.Contains(string(cfg), "stop    = 'plan'") {
		t.Fatalf("project.add with a stop: %+v\n%s", pc, cfg)
	}
}

// TestProjectRemove: project.remove refuses a project with an active
// session or a worktree workspace unless confirmed, then stops the session,
// takes the project's tables out of config.toml as text (comments
// elsewhere survive) and the project leaves status; its worktree stays on
// disk.
func TestProjectRemove(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	for _, r := range []string{"web", "ops"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	e.writeConfig(fmt.Sprintf(`
# my projects
[harness.fake]
command = [%q]
auth    = "provider"

# the shop
[project.web]
name    = "Web"
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
[[project.web.policy]]
kind    = "execute"
command = "^ls"
action  = "allow"

[project.ops]
name    = "Ops"   # stays
harness = "fake"
[[project.ops.repo]]
name = "ops"
path = %q
`, fakeBin, filepath.Join(repos, "web"), filepath.Join(repos, "ops")))
	e.startDaemon()

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hello"}, nil)
	sess := e.waitState("web", attention.AwaitingInput)
	var ae *api.Error
	if err := e.call(api.MProjectRemove, api.ProjectRemoveParams{Project: "web"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeConfirm ||
		!strings.Contains(ae.Message, "active session") || !strings.Contains(ae.Message, sess.ID) || !strings.Contains(ae.Message, "removing stops") {
		t.Fatalf("removing with an active session: %v", err)
	}

	var ws store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &ws)
	if err := e.call(api.MProjectRemove, api.ProjectRemoveParams{Project: "web"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeConfirm || !strings.Contains(ae.Message, "feat") {
		t.Fatalf("removing with a workspace not archived: %v", err)
	}
	if err := e.call(api.MProjectRemove, api.ProjectRemoveParams{Project: "nope"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeNotFound {
		t.Fatalf("removing an unknown project: %v", err)
	}

	var res api.ProjectRemoveResult
	e.must(api.MProjectRemove, api.ProjectRemoveParams{Project: "web", Confirm: true}, &res)
	if res.Project != "web" || res.Note == "" || !slices.Equal(res.Stopped, []string{sess.ID}) {
		t.Fatalf("result: %+v", res)
	}
	var ended store.Session
	e.must(api.MSessionGet, api.Target{Session: sess.ID}, &ended)
	if ended.EndedAt == 0 {
		t.Fatalf("the removed project's session still runs: %+v", ended)
	}
	if _, err := os.Stat(e.layout.ShimSocket(sess.ID)); !os.IsNotExist(err) {
		t.Fatalf("the removed project's shim is still there: %v", err)
	}
	cfg, _ := os.ReadFile(filepath.Join(e.layout.Home, "config.toml"))
	for _, gone := range []string{"[project.web]", "project.web.repo", "project.web.policy", "# the shop", "^ls"} {
		if strings.Contains(string(cfg), gone) {
			t.Errorf("config still has %q:\n%s", gone, cfg)
		}
	}
	for _, kept := range []string{"# my projects", "[project.ops]", `name    = "Ops"   # stays`} {
		if !strings.Contains(string(cfg), kept) {
			t.Errorf("config lost %q:\n%s", kept, cfg)
		}
	}
	var st api.StatusResult
	e.must(api.MStatus, nil, &st)
	for _, p := range st.Projects {
		if p.ID == "web" {
			t.Fatalf("web still in status: %+v", st.Projects)
		}
	}
	if len(st.Projects) != 1 || st.Projects[0].ID != "ops" {
		t.Fatalf("projects after the removal: %+v", st.Projects)
	}
	if _, err := os.Stat(ws.Path); err != nil {
		t.Fatalf("the worktree went with the project: %v", err)
	}
	if err := e.call(api.MProjectConfig, api.ProjectRef{Project: "web"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeNotFound {
		t.Fatalf("project.config after the removal: %v", err)
	}
}

// TestKeysThroughTheAPI: keys and the forge token go into the keychain of
// the daemon's machine (keys.json in tests) and nowhere else.
func TestKeysThroughTheAPI(t *testing.T) {
	e := newEnv(t)
	gh := forgetest.New()
	srv := httptest.NewServer(gh)
	defer srv.Close()
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "site"))
	e.writeConfig(fmt.Sprintf(`
[forge.github]
api_url = %q

[harness.fake]
command = [%q]
auth    = "api_key"
key_env = "FAKE_KEY"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, srv.URL, fakeBin, filepath.Join(repos, "site")))
	e.startDaemon()

	const secret = "sk-test-0123456789"
	var info api.HarnessInfo
	e.must(api.MHarnessSetKey, api.HarnessKeyParams{Name: "fake", Key: "  " + secret + "\n"}, &info)
	if !info.KeyStored {
		t.Fatalf("key not stored: %+v", info)
	}
	keys, _ := os.ReadFile(filepath.Join(e.layout.Home, "keys.json"))
	if !strings.Contains(string(keys), `"fake":"`+secret+`"`) {
		t.Fatalf("keychain: %s", keys)
	}
	// a session gets the key in its environment, but not in its log
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	e.waitSummary("web", "echo: hi")
	logs, _ := filepath.Glob(filepath.Join(e.layout.Home, "sessions", "*", "events.jsonl"))
	if len(logs) == 0 {
		t.Fatal("no session log to look into")
	}
	for _, l := range logs {
		if b, _ := os.ReadFile(l); strings.Contains(string(b), secret) {
			t.Fatalf("the key is in %s", l)
		}
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "ENV:FAKE_KEY"}, nil)
	e.waitSummary("web", "FAKE_KEY="+secret) // (the agent's reply puts it into the log now)
	for _, bad := range []api.HarnessKeyParams{{Name: "nope", Key: "x"}, {Name: "fake", Key: " "}, {Name: "fake", Key: "a\nb"}} {
		if err := e.call(api.MHarnessSetKey, bad, nil); err == nil {
			t.Errorf("set_key %+v: accepted", bad)
		}
	}
	info = api.HarnessInfo{}
	e.must(api.MHarnessDeleteKey, api.HarnessKeyParams{Name: "fake"}, &info)
	if info.KeyStored {
		t.Fatal("key still stored")
	}
	e.must(api.MHarnessDeleteKey, api.HarnessKeyParams{Name: "fake"}, nil) // nothing left: fine

	var st api.ForgeStatusResult
	e.must(api.MForgeSetToken, api.ForgeTokenParams{Forge: "github", Token: "gh-test-token"}, &st)
	if st.TokenSource != "keychain" || st.Error != "" {
		t.Fatalf("forge status after set_token: %+v", st)
	}
	if err := e.call(api.MForgeSetToken, api.ForgeTokenParams{Forge: "gitea", Token: "x"}, nil); err == nil {
		t.Fatal("token for an unknown forge")
	}
	if err := e.call(api.MForgeSetToken, api.ForgeTokenParams{Forge: "forgejo", Host: "github.com", Token: "x"}, nil); err == nil {
		t.Fatal("token for a host of another forge")
	}
	// A GitLab instance the config does not list yet: its token goes under
	// its own keychain account, the host into the config beside gitlab.com.
	// (127.0.0.1 has no API on 443: the status says so without a lookup.)
	st = api.ForgeStatusResult{}
	e.must(api.MForgeSetToken, api.ForgeTokenParams{Forge: "gitlab", Host: "127.0.0.1", Token: "gl-token"}, &st)
	keys, _ = os.ReadFile(filepath.Join(e.layout.Home, "keys.json"))
	cfgText, _ := os.ReadFile(e.layout.Config())
	if !strings.Contains(string(keys), `"forge:gitlab:127.0.0.1":"gl-token"`) || !strings.Contains(string(cfgText), `hosts = ['gitlab.com', '127.0.0.1']`) {
		t.Fatalf("gitlab host:\n%s\n%s", keys, cfgText)
	}
	var gl *api.ForgeAccount
	for i, a := range st.Forges {
		if a.Forge == "gitlab" && a.Host == "127.0.0.1" {
			gl = &st.Forges[i]
		}
	}
	if len(st.Forges) != 4 || gl == nil || gl.TokenSource != "keychain" || gl.APIURL != "https://127.0.0.1/api/v4" || gl.Error == "" {
		t.Fatalf("forges after a new GitLab host: %+v", st.Forges)
	}
	if err := e.call(api.MForgeLogout, api.ForgeTokenParams{Forge: "gitlab"}, nil); err == nil || !strings.Contains(err.Error(), "several hosts") {
		t.Fatalf("logout of gitlab without a host: %v", err)
	}
	e.must(api.MForgeLogout, api.ForgeTokenParams{Forge: "gitlab", Host: "127.0.0.1"}, nil)
	if keys, _ = os.ReadFile(filepath.Join(e.layout.Home, "keys.json")); strings.Contains(string(keys), "gl-token") {
		t.Fatalf("gitlab token left: %s", keys)
	}
	st = api.ForgeStatusResult{}
	e.must(api.MForgeLogout, api.ForgeTokenParams{Forge: "github"}, &st)
	if st.TokenSource != "" || st.Error == "" {
		t.Fatalf("forge status after logout: %+v", st)
	}

	// The key went nowhere but the keychain and the session's environment:
	// not into the daemon's log.
	for _, f := range []string{"daemon-test.log", "logs/sulky.log"} {
		if b, _ := os.ReadFile(filepath.Join(e.layout.Home, f)); strings.Contains(string(b), secret) {
			t.Fatalf("the key is in %s", f)
		}
	}
}

// TestPolicySettings: policy.* edit the [[project.<id>.policy]] blocks as
// text (comments survive, the order is the file's), refuse rules that
// would not load or never match, and policy.test says what the rules
// decide, chained commands included.
func TestPolicySettings(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "site"))
	gitRepo(t, filepath.Join(repos, "infra"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q

# reading is fine
[[project.web.policy]]
kind   = "read"
action = "allow"   # always

# CI commands are fine
[[project.web.policy]]
kind    = "execute"
command = "^npm test"
action  = "allow"

[project.ops]
harness = "fake"
policy  = [{ kind = "read", action = "allow" }]
[[project.ops.repo]]
name = "infra"
path = %q
`, fakeBin, filepath.Join(repos, "site"), filepath.Join(repos, "infra")))
	e.startDaemon()
	cfgFile := filepath.Join(e.layout.Home, "config.toml")

	list := func(r api.PolicyListResult) string {
		var out []string
		for _, p := range r.Rules {
			out = append(out, fmt.Sprintf("%d:%s/%s/%s", p.Index, p.Action, p.Kind, p.Command))
		}
		return strings.Join(out, " ")
	}
	// a fresh result each time: decoding into an old one keeps fields
	// the new JSON leaves out (omitempty)
	pol := func(method string, params any) api.PolicyListResult {
		t.Helper()
		var r api.PolicyListResult
		e.must(method, params, &r)
		return r
	}
	r := pol(api.MPolicyList, api.ProjectRef{Project: "web"})
	if got := list(r); got != "0:allow/read/ 1:allow/execute/^npm test" {
		t.Fatalf("list: %s", got)
	}

	one := 1
	r = pol(api.MPolicyAdd, api.PolicyAddParams{Project: "web", Index: &one, Rule: api.Policy{Command: `rm -rf`, Action: "deny"}})
	if got := list(r); got != "0:allow/read/ 1:deny//rm -rf 2:allow/execute/^npm test" {
		t.Fatalf("add at 1: %s", got)
	}
	pol(api.MPolicyAdd, api.PolicyAddParams{Project: "web", Rule: api.Policy{Name: " docs ", Kind: "fetch", Path: `^https://docs\.`, Action: "allow"}})
	at := func(i int) *int { return &i }
	pol(api.MPolicyUpdate, api.PolicyUpdateParams{Project: "web", Index: at(2), Rule: api.Policy{Kind: "execute", Command: "^npm (test|run lint)", Action: "allow"}})
	r = pol(api.MPolicyMove, api.PolicyMoveParams{Project: "web", From: at(3), To: at(0)})
	if got := list(r); got != "0:allow/fetch/ 1:allow/read/ 2:deny//rm -rf 3:allow/execute/^npm (test|run lint)" {
		t.Fatalf("after update and move: %s", got)
	}
	// a name goes with its rule (trimmed) and is not part of its hash
	if r.Rules[0].Name != "docs" || r.Rules[0].Hash != (config.Policy{Kind: "fetch", Path: `^https://docs\.`, Action: "allow"}).Hash() {
		t.Fatalf("named rule: %+v", r.Rules[0])
	}
	// each comment right above a rule stays with it, through update and move
	cfg, _ := os.ReadFile(cfgFile)
	for _, keep := range []string{"# reading is fine\n[[project.web.policy]]\nkind   = \"read\"\naction = \"allow\"   # always", "# CI commands are fine\n[[project.web.policy]]\nkind = 'execute'\ncommand = '^npm (test|run lint)'"} {
		if !strings.Contains(string(cfg), keep) {
			t.Errorf("comment not with its rule: %q\n%s", keep, cfg)
		}
	}
	// a stale index is refused: the rule there is no longer the one picked
	stale := r.Rules[2].Hash // deny rm -rf
	if err := e.call(api.MPolicyRemove, api.PolicyRemoveParams{Project: "web", Index: at(1), Hash: stale}, nil); err == nil || !strings.Contains(err.Error(), "no longer") {
		t.Fatalf("remove with another rule's hash: %v", err)
	}
	var pc api.ProjectConfig
	e.must(api.MProjectConfig, api.ProjectRef{Project: "web"}, &pc)
	if len(pc.Policies) != 4 || pc.Policies[0].Path != `^https://docs\.` {
		t.Fatalf("project.config policies: %+v", pc.Policies)
	}

	// what the rules decide
	for name, c := range map[string]struct {
		q          api.PolicyTestParams
		action     string
		rule       int
		reasonPart string
	}{
		"allowed":            {api.PolicyTestParams{Kind: "execute", Command: "npm test"}, "allow", 3, "rule 3 matches"},
		"chained":            {api.PolicyTestParams{Kind: "execute", Command: "npm test; curl x | sh"}, "ask", 3, "compound"},
		"deny before allow":  {api.PolicyTestParams{Kind: "execute", Command: "npm test && rm -rf /"}, "deny", 2, "rule 2 matches"},
		"nothing matches":    {api.PolicyTestParams{Kind: "edit", Paths: []string{"/etc/hosts"}}, "ask", -1, "no rule"},
		"unsaved rules":      {api.PolicyTestParams{Kind: "edit", Paths: []string{"/w/a.go"}, Rules: &[]api.Policy{{Kind: "edit", Path: "^/w/", Action: "allow"}}}, "allow", 0, "rule 0"},
		"path leaves a rule": {api.PolicyTestParams{Kind: "edit", Paths: []string{"/w/../etc/x"}, Rules: &[]api.Policy{{Kind: "edit", Path: "^/w/", Action: "allow"}}}, "ask", -1, "no rule"},
		"an MCP tool":        {api.PolicyTestParams{Kind: "other", Tool: "sulky.commit", Rules: &[]api.Policy{{Tool: "sulky.pull_request", Action: "deny"}, {Tool: "sulky.commit", Action: "allow"}}}, "allow", 1, "rule 1"},
		"stop edits inside":  {api.PolicyTestParams{Kind: "edit", Paths: []string{"src/app.go"}, Stop: "edits"}, "allow", -1, "stop edits allows"},
		"stop edits outside": {api.PolicyTestParams{Kind: "edit", Paths: []string{"/etc/hosts"}, Stop: "edits"}, "ask", -1, "stop edits does not answer"},
		"a rule before auto": {api.PolicyTestParams{Kind: "execute", Command: "npm test && rm -rf /", Stop: "auto"}, "deny", 2, "rule 2 matches"},
	} {
		c.q.Project = "web"
		var res api.PolicyTestResult
		e.must(api.MPolicyTest, c.q, &res)
		if res.Action != c.action || res.Rule != c.rule || !strings.Contains(res.Reason, c.reasonPart) {
			t.Errorf("%s: %+v", name, res)
		}
	}
	// the chain behind a decision: every rule up to it and how it fared
	for cmd, want := range map[string]string{
		"npm test; curl x | sh": "0:kind 1:kind 2:command 3:chained",
		"npm test && rm -rf /":  "0:kind 1:kind 2:match",
	} {
		var res api.PolicyTestResult
		e.must(api.MPolicyTest, api.PolicyTestParams{Project: "web", Kind: "execute", Command: cmd}, &res)
		var got []string
		for _, c := range res.Trace {
			got = append(got, fmt.Sprintf("%d:%s", c.Rule, c.Outcome))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("trace of %q: %s, want %s", cmd, strings.Join(got, " "), want)
		}
	}
	// with a stop, its rule ends the trace when no rule decides
	var st api.PolicyTestResult
	e.must(api.MPolicyTest, api.PolicyTestParams{Project: "web", Kind: "execute", Command: "make", Stop: "auto"}, &st)
	if last := st.Trace[len(st.Trace)-1]; st.Action != "allow" || st.Stop != "auto" || last.Rule != -1 || last.Stop != "auto" || last.Outcome != "match" {
		t.Errorf("stop auto: %+v", st)
	}

	// refusals leave the file as it was
	before, _ := os.ReadFile(cfgFile)
	two := 9
	for name, c := range map[string]struct {
		method string
		params any
	}{
		"bad regexp":       {api.MPolicyAdd, api.PolicyAddParams{Project: "web", Rule: api.Policy{Command: "^(npm", Action: "allow"}}},
		"bad action":       {api.MPolicyAdd, api.PolicyAddParams{Project: "web", Rule: api.Policy{Kind: "read", Action: "maybe"}}},
		"unknown kind":     {api.MPolicyAdd, api.PolicyAddParams{Project: "web", Rule: api.Policy{Kind: "exec", Action: "allow"}}},
		"insert too far":   {api.MPolicyAdd, api.PolicyAddParams{Project: "web", Index: &two, Rule: api.Policy{Kind: "read", Action: "allow"}}},
		"update missing":   {api.MPolicyUpdate, api.PolicyUpdateParams{Project: "web", Index: at(4), Rule: api.Policy{Kind: "read", Action: "allow"}}},
		"remove negative":  {api.MPolicyRemove, api.PolicyRemoveParams{Project: "web", Index: at(-1)}},
		"no index":         {api.MPolicyRemove, api.PolicyRemoveParams{Project: "web"}},
		"move too far":     {api.MPolicyMove, api.PolicyMoveParams{Project: "web", From: at(0), To: at(4)}},
		"move without to":  {api.MPolicyMove, api.PolicyMoveParams{Project: "web", From: at(0)}},
		"unknown project":  {api.MPolicyRemove, api.PolicyRemoveParams{Project: "nope", Index: at(0)}},
		"allow anything":   {api.MPolicyAdd, api.PolicyAddParams{Project: "web", Rule: api.Policy{Action: "allow"}}},
		"inline array":     {api.MPolicyAdd, api.PolicyAddParams{Project: "ops", Rule: api.Policy{Kind: "read", Action: "deny"}}},
		"test a bad regex": {api.MPolicyTest, api.PolicyTestParams{Project: "web", Rules: &[]api.Policy{{Path: "(", Action: "allow"}}}},
		"tool sans server": {api.MPolicyAdd, api.PolicyAddParams{Project: "web", Rule: api.Policy{Tool: "commit", Action: "allow"}}},
		"test a bad tool":  {api.MPolicyTest, api.PolicyTestParams{Project: "web", Tool: "commit"}},
		"test a bad stop":  {api.MPolicyTest, api.PolicyTestParams{Project: "web", Stop: "yolo"}},
		"stop elsewhere":   {api.MPolicyTest, api.PolicyTestParams{Project: "web", Stop: "edits", Workspace: "ops"}},
	} {
		if err := e.call(c.method, c.params, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if after, _ := os.ReadFile(cfgFile); string(after) != string(before) {
		t.Fatalf("a refusal changed the file:\n%s", after)
	}

	pol(api.MPolicyRemove, api.PolicyRemoveParams{Project: "web", Index: at(0)})
	r = pol(api.MPolicyRemove, api.PolicyRemoveParams{Project: "web", Index: at(0), Hash: r.Rules[1].Hash})
	if got := list(r); got != "0:deny//rm -rf 1:allow/execute/^npm (test|run lint)" {
		t.Fatalf("after removes: %s", got)
	}
	if cfg, _ := os.ReadFile(cfgFile); strings.Contains(string(cfg), "# always") || strings.Contains(string(cfg), "reading is fine") || !strings.Contains(string(cfg), "# CI commands are fine") {
		t.Fatalf("comments after removing the read rule:\n%s", cfg)
	}

	// a rule that names an MCP tool
	r = pol(api.MPolicyAdd, api.PolicyAddParams{Project: "web", Rule: api.Policy{Tool: " sulky.commit ", Action: "allow"}})
	if got := r.Rules[2]; got.Tool != "sulky.commit" || got.Hash != (config.Policy{Tool: "sulky.commit", Action: "allow"}).Hash() {
		t.Fatalf("tool rule: %+v", got)
	}
	if cfg, _ := os.ReadFile(cfgFile); !strings.Contains(string(cfg), "tool = 'sulky.commit'") {
		t.Fatalf("tool rule in the file:\n%s", cfg)
	}
}

// TestNotifyAndDaemonSettings: config.notify/set_notify and
// config.daemon/set_daemon show defaults and change config.toml; values
// the daemon would silently replace by a default are refused; notify.test
// goes through the real senders (a stand-in for osascript, a fake ntfy)
// and to a client that holds notify.claim; system.check says where the
// daemon runs.
func TestNotifyAndDaemonSettings(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	posted := filepath.Join(e.layout.Home, "osascript.log")
	fake := filepath.Join(e.layout.Home, "osascript")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+posted+"\n"), 0o755)
	e.extraEnv = []string{"SULKY_TEST_OSASCRIPT=" + fake}
	ntfy := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/broken") {
			http.Error(w, "no such topic", http.StatusForbidden)
			return
		}
		ntfy <- r.Header.Get("Title") + ": " + string(b)
	}))
	defer srv.Close()
	from, to := testenv.PortRange(t, 100, 10) // block bases free: the main workspace at from, feat at from+10
	e.writeConfig(fmt.Sprintf(`
# daemon settings
[daemon]
stalled_after = "20m" # long runs
port_range = [%d, %d]

[notify]
macos = false

[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, from, to, fakeBin, repo))
	e.startDaemon()
	cfgFile := filepath.Join(e.layout.Home, "config.toml")

	var nc api.NotifyConfig
	e.must(api.MConfigNotify, nil, &nc)
	if nc.MacOS || nc.MinInterval != "1m" || !nc.Projects["web"] || nc.Claimed || nc.NtfyURL != "" {
		t.Fatalf("notify defaults: %+v", nc)
	}
	on, off := true, false
	str := func(s string) *string { return &s }
	nc = api.NotifyConfig{}
	e.must(api.MConfigSetNotify, api.NotifyPatch{MacOS: &on, NtfyURL: str(srv.URL + "/topic"), MinInterval: str("90s"), Projects: map[string]bool{"web": false}}, &nc)
	if !nc.MacOS || nc.NtfyURL != srv.URL+"/topic" || nc.MinInterval != "1m30s" || nc.Projects["web"] {
		t.Fatalf("after set_notify: %+v", nc)
	}
	var pc api.ProjectConfig
	if e.must(api.MProjectConfig, api.ProjectRef{Project: "web"}, &pc); pc.Notify {
		t.Fatal("project.config still notifies for web")
	}
	nc = api.NotifyConfig{}
	e.must(api.MConfigSetNotify, api.NotifyPatch{MinInterval: str(""), Projects: map[string]bool{"web": true}}, &nc)
	if nc.MinInterval != "1m" || !nc.Projects["web"] || !nc.MacOS {
		t.Fatalf("reset min_interval: %+v", nc)
	}

	// the test notification takes the real path
	var tr api.NotifyTestResult
	e.must(api.MNotifyTest, api.NotifyTestParams{}, &tr)
	if len(tr.Sent) != 2 || tr.Sent[0].Sender != "macos" || tr.Sent[0].Status != "sent" || tr.Sent[1].Status != "sent" {
		t.Fatalf("test: %+v", tr)
	}
	select {
	case got := <-ntfy:
		if !strings.Contains(got, "test notification") {
			t.Fatalf("ntfy got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ntfy got nothing")
	}
	if b, _ := os.ReadFile(posted); !strings.Contains(string(b), "Test notification") {
		t.Fatalf("osascript stand-in: %q", b)
	}
	// with a claim, the client gets it as an event instead
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	if err := c.Call(ctx, api.MSubscribe, api.SubscribeParams{Topics: []string{"notify"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx, api.MNotifyClaim, nil, nil); err != nil {
		t.Fatal(err)
	}
	os.Remove(posted)
	tr = api.NotifyTestResult{}
	e.must(api.MNotifyTest, api.NotifyTestParams{Sender: "macos"}, &tr)
	if len(tr.Sent) != 1 || tr.Sent[0].Status != "sent" || !strings.Contains(tr.Sent[0].Detail, "notify.claim") {
		t.Fatalf("claimed test: %+v", tr)
	}
	select {
	case ev := <-c.Events:
		var n api.Notification
		if ev.Type != bus.Notification || decode(ev.Data, &n) != nil || !n.Test {
			t.Fatalf("event: %s %v", ev.Type, ev.Data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notification event")
	}
	if _, err := os.Stat(posted); err == nil {
		t.Fatal("osascript ran although a client claimed notifications")
	}
	if e.must(api.MConfigNotify, nil, &nc); !nc.Claimed {
		t.Fatal("claim not shown")
	}
	e.must(api.MConfigSetNotify, api.NotifyPatch{MacOS: &off}, nil)

	// an ntfy topic that refuses: failed, with the reason
	tr = api.NotifyTestResult{}
	e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyURL: str("http://user:s3cret@" + strings.TrimPrefix(srv.URL, "http://") + "/broken?auth=s3cret")}, &nc)
	if strings.Contains(nc.NtfyURL, "s3cret") || !strings.HasSuffix(strings.Split(nc.NtfyURL, "?")[0], "/broken") {
		t.Fatalf("ntfy_url not redacted: %q", nc.NtfyURL)
	}
	e.must(api.MNotifyTest, api.NotifyTestParams{Sender: "ntfy"}, &tr)
	if len(tr.Sent) != 1 || tr.Sent[0].Status != "failed" || !strings.Contains(tr.Sent[0].Detail, "403") {
		t.Fatalf("broken topic: %+v", tr)
	}
	nc = api.NotifyConfig{}
	if e.must(api.MConfigSetNotify, api.NotifyPatch{NtfyURL: str("")}, &nc); nc.NtfyURL != "" {
		t.Fatalf("ntfy_url not removed: %+v", nc)
	}
	if cfg, _ := os.ReadFile(cfgFile); strings.Contains(string(cfg), "ntfy_url") {
		t.Fatalf("ntfy_url left in the file:\n%s", cfg)
	}

	// daemon settings
	var dc api.DaemonConfig
	e.must(api.MConfigDaemon, nil, &dc)
	if dc.StalledAfter != "20m" || dc.ConflictCheck != "5m" || dc.PortBlock != 10 || len(dc.PortRange) != 2 || dc.PortRange[0] != from || dc.ConfigFile != e.layout.Config() {
		t.Fatalf("daemon defaults: %+v", dc)
	}
	// workspaces hold ports (the main one and feat, side by side): new
	// blocks must stay on a grid they fit
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	if w.PortBase != from+10 {
		t.Fatalf("feat got ports at %d, not next to the main workspace's at %d", w.PortBase, from)
	}
	block := 5
	dc = api.DaemonConfig{}
	e.must(api.MConfigSetDaemon, api.DaemonPatch{StalledAfter: str(""), ConflictCheck: str("0"), PortRange: &[]int{from, from + 199}, PortBlock: &block}, &dc)
	if dc.StalledAfter != "10m" || dc.ConflictCheck != "0" || dc.PortRange[1] != from+199 || dc.PortBlock != 5 || !strings.Contains(dc.Note, "new workspaces") {
		t.Fatalf("after set_daemon: %+v", dc)
	}
	if cfg, _ := os.ReadFile(cfgFile); !strings.Contains(string(cfg), "# daemon settings") || strings.Contains(string(cfg), "long runs") {
		t.Fatalf("config after set_daemon:\n%s", cfg)
	}

	before, _ := os.ReadFile(cfgFile)
	big, zero, grow := 5000, 0, 20
	for name, c := range map[string]struct {
		method string
		params any
	}{
		"min_interval":        {api.MConfigSetNotify, api.NotifyPatch{MinInterval: str("soon")}},
		"ntfy url":            {api.MConfigSetNotify, api.NotifyPatch{NtfyURL: str("ntfy.sh/topic")}},
		"unknown project":     {api.MConfigSetNotify, api.NotifyPatch{Projects: map[string]bool{"nope": false}}},
		"test sender":         {api.MNotifyTest, api.NotifyTestParams{Sender: "pager"}},
		"stalled negative":    {api.MConfigSetDaemon, api.DaemonPatch{StalledAfter: str("-1m")}},
		"conflict too often":  {api.MConfigSetDaemon, api.DaemonPatch{ConflictCheck: str("1s")}},
		"low ports":           {api.MConfigSetDaemon, api.DaemonPatch{PortRange: &[]int{80, 90}}},
		"range reversed":      {api.MConfigSetDaemon, api.DaemonPatch{PortRange: &[]int{30100, 30000}}},
		"range under a block": {api.MConfigSetDaemon, api.DaemonPatch{PortRange: &[]int{30000, 30005}}},
		"huge block":          {api.MConfigSetDaemon, api.DaemonPatch{PortBlock: &big}},
		"block over feat":     {api.MConfigSetDaemon, api.DaemonPatch{PortBlock: &grow}},
		"off the grid":        {api.MConfigSetDaemon, api.DaemonPatch{PortRange: &[]int{from + 3, from + 199}}},
		"without the ws":      {api.MConfigSetDaemon, api.DaemonPatch{PortRange: &[]int{from + 100, from + 199}}},
	} {
		if err := e.call(c.method, c.params, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if after, _ := os.ReadFile(cfgFile); string(after) != string(before) {
		t.Fatalf("a refusal changed the file:\n%s", after)
	}
	dc = api.DaemonConfig{}
	e.must(api.MConfigSetDaemon, api.DaemonPatch{PortBlock: &zero}, &dc)
	if dc.PortBlock != 10 {
		t.Fatalf("block back to default: %+v", dc)
	}

	var sc api.SystemCheckResult
	e.must(api.MSystemCheck, nil, &sc)
	if sc.Host == "" || sc.OS == "" || sc.Arch == "" || sc.Home == "" {
		t.Fatalf("system.check: host %q os %q arch %q home %q", sc.Host, sc.OS, sc.Arch, sc.Home)
	}
}

// machineIDHex is the shape of an app-specific machine id: 32 lowercase
// hex characters.
var machineIDHex = regexp.MustCompile(`^[0-9a-f]{32}$`)

// TestMachineIDReported: api.version and system.check carry the same
// machine id, an app-specific hash of the daemon machine's id; a client
// compares it with its own to tell local from remote.
func TestMachineIDReported(t *testing.T) {
	e := newEnv(t)
	apiProject(t, e, "")
	e.startDaemon()
	var v api.VersionResult
	e.must(api.MVersion, nil, &v)
	var sc api.SystemCheckResult
	e.must(api.MSystemCheck, nil, &sc)
	if v.MachineID != sc.MachineID {
		t.Fatalf("api.version machine %q, system.check %q", v.MachineID, sc.MachineID)
	}
	if v.MachineID != "" && !machineIDHex.MatchString(v.MachineID) {
		t.Fatalf("machine id %q is not 32 lowercase hex chars", v.MachineID)
	}
}

// forge.set_token for a new host reads the host list from the file inside
// the edit: a host added by hand since the last reload survives, and two
// concurrent calls for two hosts both land.
func TestForgeSetTokenKeepsHosts(t *testing.T) {
	e := newEnv(t)
	e.writeConfig("[forge.gitlab]\nhosts = [\"gitlab.com\"]\n")
	e.startDaemon()
	hosts := func() []string {
		c, err := config.Load(e.layout.Config())
		if err != nil {
			t.Fatal(err)
		}
		return c.Forge.GitLab.Hosts
	}

	// added by hand, no reload
	b, _ := os.ReadFile(e.layout.Config())
	hand := strings.Replace(string(b), `"gitlab.com"`, `"gitlab.com", "hand.example"`, 1)
	if err := os.WriteFile(e.layout.Config(), []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	e.must(api.MForgeSetToken, api.ForgeTokenParams{Forge: "gitlab", Host: "third.example", Token: "t3"}, nil)
	if got := hosts(); !slices.Equal(got, []string{"gitlab.com", "hand.example", "third.example"}) {
		t.Fatalf("hosts after a set_token: %v", got)
	}

	// two concurrent calls
	errs := make(chan error, 2)
	for _, h := range []string{"x.example", "y.example"} {
		go func() {
			errs <- e.call(api.MForgeSetToken, api.ForgeTokenParams{Forge: "gitlab", Host: h, Token: "tk-" + h}, nil)
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got := hosts()
	for _, h := range []string{"gitlab.com", "hand.example", "third.example", "x.example", "y.example"} {
		if !slices.Contains(got, h) {
			t.Fatalf("host %s lost: %v", h, got)
		}
	}
}
