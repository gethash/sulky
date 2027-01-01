package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
)

// apiMethods reads the method names from internal/api/types*.go (types.go
// and the files beside it): every string constant whose name starts with
// "M" followed by an upper-case letter.
func apiMethods(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "api", "types*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no types*.go: %v", err)
	}
	var out []string
	for _, file := range files {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, methodsIn(f)...)
	}
	slices.Sort(out)
	return out
}

func methodsIn(f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range vs.Names {
			if len(name.Name) > 1 && name.Name[0] == 'M' && name.Name[1] >= 'A' && name.Name[1] <= 'Z' && i < len(vs.Values) {
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					out = append(out, v)
				}
			}
		}
		return true
	})
	slices.Sort(out)
	return out
}

// apiProject writes a config with one project "web" and the given
// top-level tables before it.
func apiProject(t *testing.T, e *env, top string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`%s
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, top, fakeBin, repo))
}

// The API contract: every method in internal/api/types.go is served, and
// nothing else is.
func TestAPIContract(t *testing.T) {
	e := newEnv(t)
	apiProject(t, e, "")
	e.startDaemon()
	var v api.VersionResult
	e.must(api.MVersion, nil, &v)
	slices.Sort(v.Methods)
	if want := apiMethods(t); !slices.Equal(v.Methods, want) {
		t.Fatalf("served methods differ from types.go\nserved: %v\nwant:   %v", v.Methods, want)
	}
	if v.API != api.Version || v.APIMin != api.MinClientVersion {
		t.Fatalf("api version %d, api_min %d", v.API, v.APIMin)
	}
}

// Methods no other test calls, with their edge cases.
func TestAPIMethods(t *testing.T) {
	e := newEnv(t)
	apiProject(t, e, "[daemon]\nconflict_check = \"100ms\"\n")
	e.startDaemon()
	projects := func() []string {
		var ps []store.Project
		e.must(api.MProjectList, nil, &ps)
		var ids []string
		for _, p := range ps {
			ids = append(ids, p.ID)
		}
		return ids
	}

	// project.add writes config.toml and syncs.
	extra := filepath.Join(t.TempDir(), "extra")
	gitRepo(t, extra)
	e.must(api.MProjectAdd, api.ProjectAddParams{ID: "extra", Harness: "fake", Repos: []api.ProjectRepo{{Name: "extra", Path: extra}}}, nil)
	if got := projects(); fmt.Sprint(got) != "[extra web]" {
		t.Fatalf("after project.add: %v", got)
	}
	if err := e.call(api.MProjectAdd, api.ProjectAddParams{ID: "extra", Harness: "fake", Repos: []api.ProjectRepo{{Name: "extra", Path: extra}}}, nil); err == nil {
		t.Fatal("adding an existing project must fail")
	}
	// A dot would turn [project.a.b] into a table inside project a.
	err := e.call(api.MProjectAdd, api.ProjectAddParams{ID: "site.example", Harness: "fake", Repos: []api.ProjectRepo{{Name: "extra", Path: extra}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "no dots") {
		t.Fatalf("a dotted project id must be refused with a reason, got %v", err)
	}
	if got := projects(); fmt.Sprint(got) != "[extra web]" {
		t.Fatalf("after the refused project.add: %v", got)
	}

	// config.reload and SIGHUP pick up edits; a removed project disappears.
	cfg, _ := os.ReadFile(e.layout.Config())
	os.WriteFile(e.layout.Config(), []byte(strings.ReplaceAll(string(cfg), "project.extra", "project.other")), 0o600)
	e.must(api.MConfigReload, nil, nil)
	if got := projects(); fmt.Sprint(got) != "[other web]" {
		t.Fatalf("after config.reload: %v", got)
	}
	os.WriteFile(e.layout.Config(), cfg, 0o600)
	e.daemon.Process.Signal(syscall.SIGHUP)
	e.eventually(5*time.Second, "SIGHUP reload", func() bool { return fmt.Sprint(projects()) == "[extra web]" })
	os.WriteFile(e.layout.Config(), []byte("this is = = not toml"), 0o600)
	if err := e.call(api.MConfigReload, nil, nil); err == nil {
		t.Fatal("reloading a broken config must fail")
	}
	if got := projects(); fmt.Sprint(got) != "[extra web]" {
		t.Fatalf("a broken config must keep the last good one: %v", got)
	}
	os.WriteFile(e.layout.Config(), cfg, 0o600)
	e.must(api.MConfigReload, nil, nil)

	// session.events paging and approval list/decide variants.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "PERMIT"}, nil)
	s := e.waitState("web", attention.NeedsApproval)
	var evs api.SessionEventsResult
	e.must(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Workspace: "web"}, AfterSeq: 2, Limit: 3}, &evs)
	if len(evs.Events) == 0 || len(evs.Events) > 3 || evs.Events[0].Seq != 3 {
		t.Fatalf("events after 2, limit 3: %+v", evs.Events)
	}
	var mine, other []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &mine)
	e.must(api.MApprovalList, api.ApprovalListParams{Session: "nobody"}, &other)
	if len(mine) != 1 || len(other) != 0 {
		t.Fatalf("approval filter: %d %d", len(mine), len(other))
	}
	// An empty list is [], not null: the app decodes an array and kept a
	// stale approval card when the last one was answered.
	var raw json.RawMessage
	e.must(api.MApprovalList, api.ApprovalListParams{Session: "nobody"}, &raw)
	if string(raw) != "[]" {
		t.Fatalf("empty approval list: %s", raw)
	}
	if err := e.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: mine[0].ID, Decision: "maybe"}, nil); err == nil {
		t.Fatal("unknown decision must fail")
	}
	// Options are picked by kind: the fake agent offers no "always".
	if err := e.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: mine[0].ID, Decision: "allow_always"}, nil); err == nil || !strings.Contains(err.Error(), "no option") {
		t.Fatalf("allow_always without such an option: %v", err)
	}
	var dec store.Approval
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: mine[0].ID, Decision: "allow"}, &dec)
	if dec.Decision != "allow_once" || dec.DecidedBy != "user" {
		t.Fatalf("allow: %+v", dec)
	}
	if err := e.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: mine[0].ID, Decision: "allow_once"}, nil); err == nil || !strings.Contains(err.Error(), "already decided") {
		t.Fatalf("second decision: %v", err)
	}
	e.waitState("web", attention.AwaitingInput)
	if err := e.call(api.MSessionGet, api.Target{Session: s.ID}, nil); err != nil {
		t.Fatalf("session.get by id: %v", err)
	}
	if err := e.call(api.MSessionGet, api.Target{Session: "nosuchsession"}, nil); err == nil {
		t.Fatal("unknown session must fail")
	}

	// Terminals: open, list, resize, attach/detach, kill.
	var ti terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Rows: 20, Cols: 60}, &ti)
	if err := e.call(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Name: "run"}, nil); err == nil {
		t.Fatal("opening a script's terminal that does not exist must fail")
	}
	var list []terminal.Info
	e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "web"}, &list)
	if len(list) != 1 || list[0].ID != ti.ID || !list[0].Running {
		t.Fatalf("terminal list: %+v", list)
	}
	e.must(api.MTerminalResize, api.TerminalResizeParams{ID: ti.ID, Rows: 30, Cols: 100}, nil)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	if err := c.Call(ctx, api.MTerminalAttach, api.TerminalID{ID: ti.ID}, nil); err != nil {
		t.Fatal(err)
	}
	c.Call(ctx, api.MTerminalWrite, api.TerminalWriteParams{ID: ti.ID, Data: []byte("stty size\n")}, nil)
	var out strings.Builder
	e.eventually(5*time.Second, "resized terminal output", func() bool {
		for len(c.Notifications) > 0 {
			m := <-c.Notifications
			if m.Method == api.NTerminalOutput {
				var o api.TerminalOutput
				_ = json.Unmarshal(m.Params, &o)
				out.Write(o.Data)
			}
		}
		return strings.Contains(out.String(), "30 100")
	})
	if err := c.Call(ctx, api.MTerminalDetach, api.TerminalID{ID: ti.ID}, nil); err != nil {
		t.Fatal(err)
	}
	e.must(api.MTerminalKill, api.TerminalID{ID: ti.ID}, nil)
	e.eventually(5*time.Second, "terminal killed", func() bool {
		e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "web"}, &list)
		return len(list) == 1 && !list[0].Running
	})

	// workspace.conflicts: the monitor has run (no overlaps here).
	var cr api.ConflictsResult
	e.eventually(5*time.Second, "conflict check ran", func() bool {
		e.must(api.MWorkspaceConflicts, nil, &cr)
		return cr.CheckedAt > 0
	})
}

// Acceptance tests from the spec that span a daemon restart or a turn.
func TestAcceptance(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	for _, r := range []string{"pol", "ho", "su"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.pol]
harness = "fake"
[[project.pol.policy]]
kind    = "execute"
command = "^echo "
action  = "allow"
[[project.pol.repo]]
name = "pol"
path = %q

[project.ho]
harness = "fake"
[[project.ho.repo]]
name = "ho"
path = %q

[project.su]
harness = "fake"
setup   = "sleep 30"
[[project.su.repo]]
name = "su"
path = %q
`, fakeBin, filepath.Join(repos, "pol"), filepath.Join(repos, "ho"), filepath.Join(repos, "su")))
	e.startDaemon()

	// §12: a policy also answers a permission that arrived while the daemon
	// was down.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "pol"}, nil)
	pol := e.waitState("pol", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "pol"}, Text: "DELAY PERMIT"}, nil)
	e.waitState("pol", attention.Running)
	e.killDaemon()
	e.eventually(5*time.Second, "permission request while down", func() bool {
		b, _ := os.ReadFile(e.layout.Events(pol.ID))
		return strings.Contains(string(b), "session/request_permission")
	})
	e.startDaemon()
	if s := e.waitState("pol", attention.AwaitingInput); s.LastSummary != "permission: allow-once" {
		t.Fatalf("queued permission not answered by the policy: %+v", s)
	}
	var aps []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{All: true, Session: pol.ID}, &aps)
	if len(aps) != 1 || aps[0].DecidedBy != "policy" || aps[0].Decision != "allow_once" {
		t.Fatalf("decided by: %+v", aps)
	}

	// §11: handoff refuses while an approval is open, and waits for a
	// running turn to end.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "ho", Prompt: "PERMIT"}, nil)
	e.waitState("ho", attention.NeedsApproval)
	if err := e.call(api.MSessionHandoff, api.Target{Workspace: "ho"}, nil); err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("handoff with open approval: %v", err)
	}
	if s := e.session("ho"); s.Driver != "sulky" {
		t.Fatalf("refused handoff must leave the session with sulky: %+v", s)
	}
	var open []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{}, &open)
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: open[0].ID, Decision: "allow_once"}, nil)
	e.waitState("ho", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "ho"}, Text: "SLOW"}, nil)
	e.waitState("ho", attention.Running)
	var ho supervisor.HandoffResult
	e.must(api.MSessionHandoff, api.Target{Workspace: "ho"}, &ho)
	if ho.Session.Driver != "external" || ho.Session.LastSummary != "chunk 9" { // the whole SLOW turn ran first
		t.Fatalf("handoff after the turn: %+v", ho.Session)
	}

	// §10.2: a setup runs in its terminal shim, so a daemon restart does not
	// interrupt it; the new daemon follows it.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "su", Name: "x"}, nil)
	if w := e.workspace("su/x"); w.State != store.WSSettingUp {
		t.Fatalf("setup state: %s", w.State)
	}
	e.killDaemon()
	e.startDaemon()
	if w := e.workspace("su/x"); w.State != store.WSSettingUp {
		t.Fatalf("after restart: %s %q", w.State, w.StateDetail)
	}

	// §3, §14.1: no network port; sockets only for the person.
	if _, err := exec.LookPath("lsof"); err == nil {
		out, _ := exec.Command("lsof", "-nP", "-a", "-p", strconv.Itoa(e.daemon.Process.Pid), "-i").Output()
		if strings.TrimSpace(string(out)) != "" {
			t.Fatalf("daemon has network sockets:\n%s", out)
		}
	}
	for _, p := range []string{e.layout.APISocket(), e.layout.RunDir(), e.layout.SessionsDir()} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0o700)
		if p == e.layout.APISocket() {
			want = 0o600
		}
		if st.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want %v", p, st.Mode().Perm(), want)
		}
	}
}
