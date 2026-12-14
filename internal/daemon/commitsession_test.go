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

// commitEnv is a project "web" with one repo on the fake agent, whose
// environment brings a git identity as GIT_CONFIG_* entries of its own:
// sulky's hooks must come after them. before runs on the repo before the
// daemon starts.
func commitEnv(t *testing.T, before func(repo string)) (*env, string) {
	t.Helper()
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	plain := filepath.Join(t.TempDir(), "plain")
	gitRepo(t, plain)
	if before != nil {
		before(repo)
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
env     = { GIT_CONFIG_COUNT = "2", GIT_CONFIG_KEY_0 = "user.name", GIT_CONFIG_VALUE_0 = "agent", GIT_CONFIG_KEY_1 = "user.email", GIT_CONFIG_VALUE_1 = "agent@sulky.invalid" }

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q

[project.plain]
harness = "fake"
commit_trailer = false
[[project.plain.repo]]
name = "plain"
path = %q
`, fakeBin, repo, plain))
	e.startDaemon()
	return e, repo
}

// prompt sends text to the workspace's agent and waits until the turn
// ended with an answer that starts with want.
func (e *env) prompt(ref, text, want string) store.Session {
	e.t.Helper()
	before := e.session(ref).StateSince
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: text}, nil)
	var s store.Session
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if s = e.session(ref); s.State == attention.AwaitingInput && s.StateSince != before && strings.HasPrefix(s.LastSummary, want) {
			return s
		}
	}
	e.t.Fatalf("%s: want an answer starting with %q, have %q (%s)", ref, want, s.LastSummary, s.State)
	return s
}

// lastMessage is the message of the last commit in dir.
func lastMessage(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(gitIn(t, dir, "log", "-1", "--format=%B"))
}

// TestAgentCommitNamesSession: an agent's own git commit, run by its shell
// tool, names the agent and its model (Assisted-by, as sulky's commits do)
// and its session and turn (sulky's hooks, through the harness's
// environment), after the GIT_CONFIG_* entries of the harness's own, and
// workspace.history resolves them to the workspace, harness and turn.
func TestAgentCommitNamesSession(t *testing.T) {
	e, _ := commitEnv(t, nil)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "hi"}, &w)
	e.waitSession("web/feat")
	e.waitSummary("web/feat", "echo: hi")
	s := e.prompt("web/feat", "GITCOMMIT by the agent", "committed ")

	dir := w.Repos[0].Path
	want := "by the agent\n\nAssisted-by: fake Fake A\nSulky-Session: " + s.ID + "\nSulky-Turn: 2"
	if got := lastMessage(t, dir); got != want {
		t.Fatalf("message %q, want %q", got, want)
	}
	if got := strings.TrimSpace(gitIn(t, dir, "log", "-1", "--format=%an <%ae>")); got != "agent <agent@sulky.invalid>" {
		t.Fatalf("author %q: the harness's own GIT_CONFIG_* entries were lost", got)
	}

	var ctxh api.SessionContextHistoryResult
	e.eventually(10*time.Second, "both turns are recorded", func() bool {
		ctxh = api.SessionContextHistoryResult{}
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &ctxh)
		return len(ctxh.Turns) == 2
	})
	h := e.history(api.WorkspaceHistoryParams{Workspace: "web/feat"})
	if len(h) != 1 || len(h[0].Commits) == 0 {
		t.Fatalf("history: %+v", h)
	}
	ws := e.workspace("web/feat")
	title := ws.Title
	if title == "" {
		title = ws.Name
	}
	a := h[0].Commits[0].Attribution
	if a == nil || a.Unknown || a.Session != s.ID || a.Turn != 2 || a.Harness != "fake" || a.WorkspaceRef != "web/feat" || a.Workspace != w.ID ||
		a.WorkspaceTitle != title || a.Seq != ctxh.Turns[1].Seq || a.StartSeq != ctxh.Turns[1].StartSeq {
		t.Fatalf("attribution %+v, turns %+v", a, ctxh.Turns)
	}

	// A model switch mid-session shows in the agent's next commit.
	e.must(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Workspace: "web/feat"}, Model: "m1"}, nil)
	e.eventually(10*time.Second, "the store has the new model", func() bool {
		return e.session("web/feat").ModelName == "Fake M1"
	})
	e.prompt("web/feat", "GITCOMMIT after the switch", "committed ")
	if got := lastMessage(t, dir); !strings.HasPrefix(got, "after the switch\n\nAssisted-by: fake Fake M1\nSulky-Session: "+s.ID) {
		t.Fatalf("after a model switch: %q", got)
	}

	// A project without trailers gets no hooks: the harness's environment
	// is its own.
	var pw store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "plain", Name: "feat", Prompt: "ENV:GIT_CONFIG_COUNT"}, &pw)
	e.waitSession("plain/feat")
	e.waitSummary("plain/feat", "GIT_CONFIG_COUNT=2")
	e.prompt("plain/feat", "GITCOMMIT no trailers", "committed ")
	if got := lastMessage(t, pw.Repos[0].Path); got != "no trailers" {
		t.Fatalf("commit_trailer = false: %q", got)
	}
}

// TestAgentCommitRunsRepoHooks: under sulky's hooks the repository's own
// still run as git would run them, from .git/hooks or from the core.hooksPath
// the repository configures, and one that fails still fails the commit.
func TestAgentCommitRunsRepoHooks(t *testing.T) {
	e, repo := commitEnv(t, func(repo string) {
		write := func(path, body string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		write(filepath.Join(repo, ".git", "hooks", "commit-msg"), `echo "Checked-By: git-dir" >> "$1"`)
		write(filepath.Join(repo, ".githooks", "commit-msg"), `echo "Checked-By: hooks-path" >> "$1"`)
		write(filepath.Join(repo, ".githooks", "pre-commit"), `[ ! -e STOP ] || { echo "stopped by the repo" >&2; exit 3; }`)
		gitIn(t, repo, "add", ".githooks")
		gitIn(t, repo, "commit", "-qm", "repo hooks")
	})
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "GITCOMMIT one"}, &w)
	e.waitSession("web/feat")
	dir := w.Repos[0].Path
	e.eventually(20*time.Second, "the first commit", func() bool {
		return strings.HasPrefix(e.session("web/feat").LastSummary, "committed ")
	})
	s := e.session("web/feat")
	if got, want := lastMessage(t, dir), "one\n\nAssisted-by: fake Fake A\nSulky-Session: "+s.ID+"\nSulky-Turn: 1\nChecked-By: git-dir"; got != want {
		t.Fatalf("with .git/hooks: %q, want %q", got, want)
	}

	gitIn(t, repo, "config", "core.hooksPath", ".githooks") // relative: the worktree's own folder
	e.prompt("web/feat", "GITCOMMIT two", "committed ")
	if got, want := lastMessage(t, dir), "two\n\nAssisted-by: fake Fake A\nSulky-Session: "+s.ID+"\nSulky-Turn: 2\nChecked-By: hooks-path"; got != want {
		t.Fatalf("with core.hooksPath: %q, want %q", got, want)
	}

	if err := os.WriteFile(filepath.Join(dir, "STOP"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	head := gitIn(t, dir, "rev-parse", "HEAD")
	s = e.prompt("web/feat", "GITCOMMIT three", "git commit failed")
	if !strings.Contains(s.LastSummary, "stopped by the repo") && !strings.Contains(e.answerText("web/feat"), "stopped by the repo") {
		t.Fatalf("the repo's pre-commit did not say why: %q", s.LastSummary)
	}
	if gitIn(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("a commit the repo's pre-commit refused went in")
	}
}

// answerText is the agent's last message in full.
func (e *env) answerText(ref string) string {
	e.t.Helper()
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ref}, Limit: 20}, &tr)
	for i := len(tr.Entries) - 1; i >= 0; i-- {
		if tr.Entries[i].Kind == "message" {
			return tr.Entries[i].Text
		}
	}
	return ""
}

// TestCommitToolNamesSession: sulky's commit tool adds the session and its
// turn next to Assisted-by; the person's Commit… adds Assisted-by alone.
func TestCommitToolNamesSession(t *testing.T) {
	e, _ := commitEnv(t, nil)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat", Prompt: "hi"}, &w)
	e.waitSession("web/feat")
	e.waitSummary("web/feat", "echo: hi")
	dir := w.Repos[0].Path
	change := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	change("a.txt")
	s := e.prompt("web/feat", `MCPCALL:sulky.commit {"message":"by the tool"}`, "web/site: committed ")
	msg := lastMessage(t, dir)
	if !strings.HasPrefix(msg, "by the tool\n\nAssisted-by: fake") || !strings.HasSuffix(msg, "\nSulky-Session: "+s.ID+"\nSulky-Turn: 2") {
		t.Fatalf("commit tool: %q", msg)
	}

	change("b.txt")
	var res api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/feat", Message: "by the person"}, &res)
	msg = lastMessage(t, dir)
	if !strings.HasPrefix(msg, "by the person\n\nAssisted-by: fake") || strings.Contains(msg, "Sulky-") {
		t.Fatalf("the person's commit: %q", msg)
	}
	for _, tr := range res.Trailers {
		if strings.HasPrefix(tr, "Sulky-") {
			t.Fatalf("the person's commit reports %q", tr)
		}
	}

	// A session that does not work in the workspace names nothing.
	change("c.txt")
	if err := e.call(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/feat", Message: "x", Session: "no-such-session"}, nil); err == nil {
		t.Fatal("a commit for an unknown session went in")
	}
}
