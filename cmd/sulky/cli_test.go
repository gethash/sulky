package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/testenv"
)

var update = flag.Bool("update", false, "rewrite testdata/cli.golden and docs/reference/cli.md")

// TestCLI runs the real binary against a daemon and compares what the
// commands print with testdata/cli.golden (go test ./cmd/sulky -update
// rewrites it; review the diff). Ids, times, paths and versions are
// replaced by placeholders first.
func TestCLI(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	bins, err := testenv.Build()
	if err != nil {
		t.Fatal(err)
	}
	defer bins.Remove()
	home := testenv.Home(t)
	testenv.GitIdentity(t)
	repo := filepath.Join(t.TempDir(), "site")
	os.MkdirAll(repo, 0o755)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	// A repo without commits (git init only), for a project added later.
	empty := filepath.Join(t.TempDir(), "empty")
	os.MkdirAll(empty, 0o755)
	if out, err := exec.Command("git", "-C", empty, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// The editor is a stand-in, so what the machine has installed does not
	// reach the output of `ws open --print`.
	fakeCode := filepath.Join(home, "fakecode")
	os.WriteFile(fakeCode, []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(home, "config.toml"), []byte(testenv.Config(fmt.Sprintf(`
[editor]
name    = "vscode"
command = %q

[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
name    = "Web shop"
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q

[project.ops]
harness = "fake"
setup   = "echo 'vault: token expired'; exit 7"
[[project.ops.repo]]
name = "infra"
path = %q
`, fakeCode, bins.Fake, repo, repo))), 0o600)
	d := exec.Command(bins.Sulky, "daemon")
	d.Env = bins.Env(home)
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	layout := paths.Layout{Home: home}
	defer func() {
		exec.Command(bins.Sulky, "s", "stop", "web/feat").Run()
		d.Process.Signal(os.Interrupt)
		d.Wait()
		if r := bins.TakeRaceReports(); r != "" {
			t.Errorf("data race:\n%s", r)
		}
	}()
	testenv.Eventually(t, 10*time.Second, "daemon up", func() bool {
		c, err := api.Dial(layout.APISocket())
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	session := func(ref string) store.Session {
		c, _ := api.Dial(layout.APISocket())
		defer c.Close()
		var s store.Session
		c.Call(context.Background(), api.MSessionGet, api.Target{Workspace: ref}, &s)
		return s
	}

	var transcript strings.Builder
	sulky := func(args ...string) {
		cmd := exec.Command(bins.Sulky, args...)
		cmd.Env = bins.Env(home, "NO_COLOR=1", "CI=1")
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		err := cmd.Run()
		fmt.Fprintf(&transcript, "$ sulky %s\n%s", strings.Join(args, " "), out.String())
		if err != nil {
			fmt.Fprintf(&transcript, "[exit %d]\n", cmd.ProcessState.ExitCode())
		}
		transcript.WriteString("\n")
	}
	sulky("status")
	sulky("log")             // this daemon runs without --log: nothing to read
	sulky("forge", "status") // no token: where one comes from and how to add one
	sulky("project", "ls")
	sulky("project", "fetch", "web") // its repo has no origin: skipped, nothing fetched
	sulky("project", "move", "web", "--before", "ops")
	sulky("project", "move", "ops", "--group", "Side")
	sulky("project", "ls")
	sulky("project", "group", "rename", "Side", "Other")
	sulky("project", "move", "web", "--before", "ops", "--no-group")
	sulky("project", "move", "web", "--after", "web")
	sulky("project", "move", "ghost", "--no-group")
	sulky("project", "move", "web")
	sulky("project", "group", "rm", "Other")
	sulky("project", "group", "rm", "Other")
	sulky("project", "ls")
	sulky("project", "move", "ops", "--before", "web")
	sulky("project", "ls")
	sulky("project", "show", "web")
	sulky("project", "set", "web", "effort=low", "copy_files=.env,config/local.yml", "notify=false")
	sulky("project", "set", "web", "effort=", "notify=true", "copy_files=")
	sulky("project", "set", "web", "approvals=sometimes")
	sulky("project", "set", "web", "colour=red")
	sulky("project", "repo", "rm", "web", "site")
	sulky("harness", "key", "rm", "nope")
	sulky("policy", "ls", "web")
	sulky("policy", "add", "web", "allow", "--kind", "execute", "--command", "^npm (test|run lint)")
	sulky("policy", "add", "web", "deny", "--command", `rm -rf`, "--at", "0")
	sulky("policy", "mv", "web", "0", "1")
	sulky("policy", "test", "web", "--kind", "execute", "--command", "npm test")
	sulky("policy", "test", "web", "--kind", "execute", "--command", "npm test && rm -rf /")
	sulky("policy", "add", "web", "allow", "--command", "^(oops")
	sulky("policy", "set", "web", "0", "allow")
	sulky("policy", "rm", "web", "7")
	sulky("policy", "rm", "web", "1")
	sulky("policy", "add", "web", "allow", "--tool", "sulky.commit")
	sulky("policy", "test", "web", "--kind", "other", "--tool", "sulky.pull_request")
	sulky("policy", "test", "web", "--kind", "edit", "--path", "src/app.go", "--stop", "edits")
	sulky("policy", "test", "web", "--kind", "edit", "--path", "/etc/hosts", "--stop", "edits")
	sulky("policy", "rm", "web", "1")
	sulky("notify", "test")
	sulky("ws", "new", "web", "feat", "--no-session")
	sulky("ws", "ls")
	sulky("s", "start", "web/feat", "PERMIT")
	testenv.Eventually(t, 10*time.Second, "approval", func() bool { return session("web/feat").State == "needs_approval" })
	sulky("inbox")
	sulky("status")
	sulky("deny")
	approvals := func() []store.Approval {
		c, _ := api.Dial(layout.APISocket())
		defer c.Close()
		var a []store.Approval
		c.Call(context.Background(), api.MApprovalList, api.ApprovalListParams{}, &a)
		return a
	}
	sulky("approve", approvals()[0].ID)
	testenv.Eventually(t, 10*time.Second, "turn end", func() bool { return session("web/feat").State == "awaiting_input" })
	sulky("s", "prompt", "web/feat", "QUESTION")
	testenv.Eventually(t, 10*time.Second, "question", func() bool { return session("web/feat").State == "needs_approval" })
	sulky("answer")
	sulky("inbox") // a question points at sulky answer, not approve
	sulky("answer", approvals()[0].ID, "2", "--other", "darker")
	testenv.Eventually(t, 10*time.Second, "answer", func() bool { return strings.HasPrefix(session("web/feat").LastSummary, "answer: ") })
	testenv.Eventually(t, 10*time.Second, "turn end", func() bool { return session("web/feat").State == "awaiting_input" })
	sulky("s", "prompt", "web/feat", "hello")
	testenv.Eventually(t, 10*time.Second, "reply", func() bool { return session("web/feat").LastSummary == "echo: hello" })
	testenv.Eventually(t, 10*time.Second, "search index", func() bool {
		c, _ := api.Dial(layout.APISocket())
		defer c.Close()
		var r api.SessionSearchResult
		c.Call(context.Background(), api.MSessionSearch, api.SessionSearchParams{Query: "hello"}, &r)
		return len(r.Hits) == 2
	})
	sulky("search", "hello")
	sulky("s", "unqueue", "web/feat")
	sulky("s", "queue", "web/feat")
	sulky("search", "nothing-like-this")
	sulky("search", "--project", "nope", "hello")
	sulky("search", "hello", "--workspace", "web/feat")
	sulky("search", "hello", "--ws", "web/feat") // the old spelling, hidden
	sulky("ws", "prune", "--project", "web")
	sulky("ws", "prune", "-p", "web") // the old short form: works, with a note
	sulky("s", "options", "web/feat")
	sulky("s", "commands", "web/feat")
	sulky("s", "set", "web/feat", "--mode", "plan", "--effort", "max")
	sulky("s", "set", "web/feat", "--mode", "warp")
	sulky("s", "set", "web/feat")
	sulky("s", "fork", "web/feat", "--files")
	var turns api.SessionContextHistoryResult
	testenv.Eventually(t, 10*time.Second, "finished turns", func() bool {
		c, _ := api.Dial(layout.APISocket())
		defer c.Close()
		c.Call(context.Background(), api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &turns)
		return len(turns.Turns) == 3 // PERMIT, QUESTION, hello
	})
	firstTurn := fmt.Sprint(turns.Turns[0].Seq)
	sulky("s", "fork", "web/feat", "--files", "--turn", firstTurn) // says what it replaces, wants --yes
	sulky("s", "fork", "web/feat", "--before-first", "--turn", firstTurn)
	sulky("s", "fork", "web/feat", "--files", "--before-first") // before the first prompt, wants --yes
	ws := func() store.Workspace {
		c, _ := api.Dial(layout.APISocket())
		defer c.Close()
		var w store.Workspace
		var all []store.Workspace
		c.Call(context.Background(), api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &all)
		for _, x := range all {
			if x.Name == "feat" {
				w = x
			}
		}
		return w
	}()
	os.WriteFile(filepath.Join(ws.Path, "page.html"), []byte("<h1>hi</h1>\n"), 0o644)
	sulky("ws", "diff", "web/feat", "--stat")
	sulky("ws", "diff", "web/feat", "--stat", "--scope", "uncommitted")
	sulky("ws", "diff", "web/feat", "--scope", "week")
	sulky("ws", "diff", "web/feat", "--path", "page.html", "-w", "-U", "1")
	sulky("ws", "diff", "web/feat", "-U", "-1")
	sulky("ws", "diff", "web/feat", "--path", "../x")
	sulky("ws", "files", "web/feat")
	sulky("ws", "cat", "web/feat", "page.html")
	sulky("ws", "cat", "web/feat", "../outside")
	sulky("ws", "get", "web/feat", "page.html", "-o", "-")
	sulky("ws", "get", "web/feat", "../outside", "-o", "-")
	sulky("ws", "get", "web/feat", ".git/HEAD", "-o", "-")
	sulky("project", "usage", "web")
	sulky("project", "usage")
	sulky("harness", "limits")
	sulky("project", "usage", "web", "--since", "soon")
	sulky("project", "activity", "nope")
	sulky("ws", "open", "web/feat", "page.html:1", "--print")
	sulky("ws", "open", "web/feat", "../outside", "--print")
	sulky("ws", "open", "web/feat", "--editor", "nope", "--print")
	sulky("ws", "commit", "web/feat", "--dry-run")
	sulky("ws", "commit", "web/feat", "-m", "Add page")
	sulky("ws", "push", "web/feat") // one commit ahead, but the repo has no origin: git push fails
	sulky("ws", "pr", "web/feat")
	sulky("ws", "archive", "web")
	sulky("ws", "archive", "web/feat")
	sulky("s", "stop", "web/feat")
	testenv.Eventually(t, 10*time.Second, "stopped", func() bool { return session("web/feat").EndedAt != 0 })
	sulky("ws", "archive", "web/feat", "--delete-branch", "--dry-run")
	sulky("ws", "archive", "web/feat", "--delete-branch")
	sulky("ws", "archive", "web/feat", "--delete-branch", "--force", "--dry-run")
	sulky("ws", "archive", "web/feat", "--delete-branch", "--force")
	sulky("ws", "ls")
	archivedCLI(t, sulky, layout, repo)
	conceptCLI(t, sulky, layout, repo, empty)
	agentWorkspacesCLI(t, sulky, layout)
	sulky("ws", "new", "ops", "vpn", "--no-session") // the setup fails and waits in the inbox
	sulky("inbox")
	// The id the list shows is the one inbox ack takes; read it from the
	// API instead of spawning the CLI in a loop.
	var shown string
	testenv.Eventually(t, 10*time.Second, "the failed setup's id in the inbox", func() bool {
		c, err := api.Dial(layout.APISocket())
		if err != nil {
			return false
		}
		defer c.Close()
		var res api.InboxResult
		if err := c.Call(context.Background(), api.MInboxList, api.InboxListParams{All: true}, &res); err != nil {
			return false
		}
		for _, e := range res.Entries {
			if strings.HasPrefix(e.ID, "setup:") {
				shown = e.ID
				return true
			}
		}
		return false
	})
	sulky("inbox", "ack", shown)
	sulky("inbox")
	sulky("status")
	sulky("project", "rm", "ops") // a workspace not archived: asks, here without a terminal
	sulky("project", "rm", "ops", "--yes")
	sulky("project", "ls")
	sulky("nosuchcommand")
	sulky("ws", "archiv", "web/feat") // a typo in a group's command fails, as at the top
	sulky("status", "extra")
	sulky("ws", "archive", "web/feat", "-y") // -y answers questions; overriding a check stays --force
	// Folders on the daemon's machine: what one is, and a clone that adds a project.
	sulky("project", "inspect", repo)
	sulky("project", "inspect", empty)
	sulky("project", "inspect", filepath.Join(home, "missing"))
	sulky("project", "clone", "ftp://example.org/x.git")
	sulky("project", "clone", repo, filepath.Join(home, "clones", "site"), "--name", "Site clone")
	sulky("project", "clone", repo, filepath.Join(home, "clones", "again"), "--id", "site")
	sulky("project", "inspect", filepath.Join(home, "clones", "site"))
	sulky("project", "ls")
	sulky("project", "rm", "site", "--yes")
	// The help of the commands the transcript had not covered: pure, no
	// daemon, no network, no keychain.
	sulky("ws", "push", "--help")
	sulky("project", "fetch", "--help")
	sulky("forge", "login", "--help")
	sulky("forge", "logout", "--help")
	sulky("forge", "status", "--help")

	out := strings.NewReplacer("--turn "+firstTurn+"\n", "--turn <seq>\n", "turn "+firstTurn+";", "turn <seq>;").Replace(transcript.String())
	got := normalize(out, map[string]string{home: "$SULKY_HOME", repo: "$REPO", empty: "$EMPTY", bins.Dir: "$BIN"})
	golden := filepath.Join("testdata", "cli.golden")
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("CLI output differs from %s (run with -update and review the diff):\n%s", golden, lineDiff(string(want), got))
	}
}

var (
	idRe      = regexp.MustCompile(`\b[a-z2-7]{12}\b`)
	approvRe  = regexp.MustCompile(`<id>:\d+`)
	shaRe     = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	ageRe     = regexp.MustCompile(`\b\d+(s|m|h\d\dm|d)\b`)
	portRe    = regexp.MustCompile(`\b(2|3|4)\d{4}\b`)
	spacesRe  = regexp.MustCompile(` {2,}`)
	privateRe = regexp.MustCompile(`/private(/var|/tmp)`)
	clockRe   = regexp.MustCompile(`\b\d\d-\d\d \d\d:\d\d\b`)
	agentRe   = regexp.MustCompile(`\bagent-\d+`)
	msRe      = regexp.MustCompile(`--before \d{13}`)
	harnessRe = regexp.MustCompile(`harness (started \(pid \d+\)|exited \(-?\d+\))`)
)

// normalize replaces what changes from run to run.
func normalize(s string, paths map[string]string) string {
	s = privateRe.ReplaceAllString(s, "$1")
	for p, name := range paths {
		s = strings.ReplaceAll(s, strings.TrimPrefix(p, "/private"), name)
	}
	s = clockRe.ReplaceAllString(s, "<when>")
	s = agentRe.ReplaceAllString(s, "agent-<n>")
	s = msRe.ReplaceAllString(s, "--before <ms>")
	s = harnessRe.ReplaceAllString(s, "harness <started or exited>") // a pid, or how it ended
	s = idRe.ReplaceAllString(s, "<id>")
	s = approvRe.ReplaceAllString(s, "<id>:<n>")
	s = shaRe.ReplaceAllString(s, "<sha>")
	s = ageRe.ReplaceAllString(s, "<age>")
	s = portRe.ReplaceAllString(s, "<port>")
	s = spacesRe.ReplaceAllString(s, "  ") // tabwriter widths follow the replaced values
	return s
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var b strings.Builder
	for i := 0; i < max(len(w), len(g)); i++ {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			fmt.Fprintf(&b, "line %d\n- %s\n+ %s\n", i+1, wl, gl)
		}
	}
	return b.String()
}

// conceptCLI covers the workspace concept: places, a name from the prompt,
// titles, earlier sessions, branches, terminal titles and subagents. It
// leaves nothing behind that the later steps of TestCLI would show.
func conceptCLI(t *testing.T, sulky func(args ...string), layout paths.Layout, repo, empty string) {
	rpc := func(method string, params, out any) error {
		c, err := api.Dial(layout.APISocket())
		if err != nil {
			return err
		}
		defer c.Close()
		return c.Call(context.Background(), method, params, out)
	}
	const ref = "web/fix-the-login-form"
	sulky("project", "branches", "web")
	sulky("ws", "new", "web") // neither name nor prompt
	sulky("ws", "new", "web", "--no-session")
	sulky("ws", "new", "web", "x", "some", "words", "-p", "twice") // a prompt twice
	sulky("ws", "new", "web", "-p", "go", "--place", "sideways")
	sulky("ws", "new", "web", "-p", "go", "--place", "new", "--branch", "main")
	sulky("ws", "new", "web", "-p", "go", "--place", "branch")
	sulky("ws", "new", "web", "-p", "go", "--place", "direct", "--base", "main")
	sulky("ws", "new", "web", "-p", "fix the login form", "--dry-run")
	sulky("ws", "new", "web", "-p", "fix the login form", "--model", "m1", "--effort", "low", "--dry-run")
	sulky("ws", "new", "web", "-p", "fix the login form", "--branch", "main", "--dry-run") // checked out in the project folder
	sulky("project", "set", "web", "branching=pick")
	sulky("ws", "new", "web", "-p", "fix the login form", "--dry-run")
	sulky("project", "set", "web", "branching=")
	sulky("ws", "new", "web", "-p", "fix the login form") // named after the prompt, started by the daemon
	titleOf := func(wsRef string) string {
		var all []store.Workspace
		rpc(api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &all)
		for _, w := range all {
			if w.Ref() == wsRef {
				return w.Title
			}
		}
		return ""
	}
	testenv.Eventually(t, 10*time.Second, "the agent's title", func() bool { return titleOf(ref) == "Fake session" })
	testenv.Eventually(t, 10*time.Second, "the first turn", func() bool {
		var s store.Session
		rpc(api.MSessionGet, api.Target{Workspace: ref}, &s)
		return s.LastSummary == "echo: fix the login form"
	})
	sulky("ws", "ls", "web")
	sulky("status")
	sulky("ws", "rename", ref, "Login form")
	sulky("ws", "ls", "web")
	sulky("ws", "rename", ref)
	sulky("ws", "rename", ref, "--reset")

	var term terminal.Info
	if err := rpc(api.MTerminalOpen, api.TerminalOpenParams{Workspace: ref, Name: "dev", Command: "sleep 300"}, &term); err != nil {
		t.Fatal(err)
	}
	sulky("ws", "term", "rename", ref, "dev", "Dev server")
	sulky("ws", "term", "rename", ref, "dev", "--reset")
	sulky("ws", "term", "rename", ref, "nope", "x")
	sulky("ws", "term", "rename", ref, "dev")
	rpc(api.MTerminalKill, api.TerminalID{ID: term.ID}, nil)

	sulky("ws", "new", "web", "-p", "fix the login form", "--place", "direct") // the project folder itself, a second name
	sulky("ws", "new", "web", "-p", "wire the footer", "--no-session")
	for _, w := range []string{ref, ref + "-2"} {
		testenv.Eventually(t, 10*time.Second, "title and turn of "+w, func() bool {
			var s store.Session
			rpc(api.MSessionGet, api.Target{Workspace: w}, &s)
			return s.Title == "Fake session" && s.State == attention.AwaitingInput && titleOf(w) == "Fake session"
		})
	}
	sulky("ws", "ls", "web")

	sulky("s", "prompt", ref, "SUBAGENT NESTED")
	var subs api.SessionSubagentsResult
	testenv.Eventually(t, 10*time.Second, "subagents done", func() bool {
		subs = api.SessionSubagentsResult{}
		rpc(api.MSessionSubagents, api.Target{Workspace: ref}, &subs)
		return len(subs.Subagents) == 2 && subs.Subagents[0].Status == attention.SubagentDone && subs.Subagents[1].Status == attention.SubagentDone
	})
	sulky("s", "subagents", ref)
	sulky("s", "attach", ref, "--subagent", subs.Subagents[0].ID)
	sulky("s", "attach", ref, "--subagent", "nope")
	sulky("s", "cancel", ref, "--subagent", subs.Subagents[0].ID) // it has ended
	sulky("s", "cancel", ref, "--subagent", "nope")

	sulky("s", "stop", ref)
	testenv.Eventually(t, 10*time.Second, "stopped", func() bool {
		var s store.Session
		rpc(api.MSessionGet, api.Target{Workspace: ref}, &s)
		return s.EndedAt != 0
	})
	sulky("s", "start", ref, "again")
	testenv.Eventually(t, 10*time.Second, "second session", func() bool {
		var res api.WorkspaceSessionsResult
		rpc(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: ref}, &res)
		return len(res.Sessions) == 2 && res.Sessions[0].EndedAt == 0 && res.Sessions[0].State == attention.AwaitingInput &&
			res.Sessions[0].Title == "Fake session" && res.Sessions[1].Title == "Fake session" && res.Sessions[1].EndedAt != 0
	})
	sulky("ws", "sessions", ref)
	sulky("ws", "sessions", ref, "--limit", "1")
	sulky("ws", "sessions", "web/wire-the-footer")

	// A prompt goes to workspace.create only when a setup runs; the session
	// then starts after it, or waits for the next run when it fails.
	sulky("project", "add", "ci", "--repo", "app="+repo)
	sulky("project", "set", "ci", "harness=fake", "setup=echo ready")
	sulky("ws", "new", "ci", "-p", "run the checks")
	sulky("ws", "new", "ci", "-p", "check the build", "--harness", "nowhere")          // held, then refused: start_failed
	sulky("ws", "new", "ci", "-p", "pick a model", "--model", "m1", "--effort", "low") // held with them
	sulky("ws", "new", "ci", "-p", "odd model", "--model", "nowhere")                  // not offered: said
	sulky("ws", "setup", "ci/check-the-build")                                         // the held start, refused again
	sulky("project", "set", "ci", "setup=echo broken; exit 3")
	sulky("ws", "new", "ci", "-p", "run more checks")
	sulky("project", "set", "ci", "setup=sleep 0.5; echo ready") // still running when workspace.setup answers
	sulky("ws", "setup", "ci/run-more-checks")                   // the held start runs after it
	for _, w := range []string{"ci/run-the-checks", "ci/check-the-build", "ci/pick-a-model", "ci/odd-model", "ci/run-more-checks"} {
		rpc(api.MSessionStop, api.Target{Workspace: w}, nil)
		testenv.Eventually(t, 10*time.Second, "stopped "+w, func() bool {
			var s store.Session
			err := rpc(api.MSessionGet, api.Target{Workspace: w}, &s)
			var ae *api.Error
			return errors.As(err, &ae) && ae.Code == api.CodeNotFound || err == nil && s.EndedAt != 0
		})
		if err := rpc(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: w, Force: true}, nil); err != nil {
			t.Fatalf("archive %s: %v", w, err)
		}
	}
	sulky("project", "rm", "ci", "--yes")

	sulky("project", "add", "docs", "--repo", "notes="+repo, "--branching", "direct", "--commit-trailer=false")
	sulky("project", "show", "docs")
	sulky("project", "set", "docs", "branching=sideways")
	sulky("project", "rm", "docs", "--yes")

	// A repo without commits: project add says so at once, a new workspace
	// is refused with the reason, a direct one works.
	sulky("project", "add", "fresh", "--repo", "e="+empty)
	sulky("ws", "new", "fresh", "first", "--no-session")
	sulky("ws", "new", "fresh", "first", "--place", "direct", "--no-session")
	sulky("project", "rm", "fresh", "--yes")

	// Back to how the later steps expect it: no session, no new workspace.
	for _, name := range []string{"fix-the-login-form-2", "wire-the-footer", "fix-the-login-form"} {
		w := "web/" + name
		rpc(api.MSessionStop, api.Target{Workspace: w}, nil)
		testenv.Eventually(t, 10*time.Second, "stopped "+w, func() bool {
			var s store.Session
			err := rpc(api.MSessionGet, api.Target{Workspace: w}, &s)
			var ae *api.Error
			return errors.As(err, &ae) && ae.Code == api.CodeNotFound || err == nil && s.EndedAt != 0
		})
		if err := rpc(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: w, Force: true}, nil); err != nil {
			t.Fatalf("archive %s: %v", w, err)
		}
	}
}

// agentWorkspacesCLI covers a planning agent's workspace proposals: the
// inbox lines, starting one with another model, declining one with a reason
// and the mark a started workspace carries in ws ls. It leaves nothing behind.
func agentWorkspacesCLI(t *testing.T, sulky func(args ...string), layout paths.Layout) {
	rpc := func(method string, params, out any) error {
		c, err := api.Dial(layout.APISocket())
		if err != nil {
			return err
		}
		defer c.Close()
		return c.Call(context.Background(), method, params, out)
	}
	summary := func(ref string) string {
		var s store.Session
		rpc(api.MSessionGet, api.Target{Workspace: ref}, &s)
		return s.LastSummary
	}
	proposals := func() []string {
		var res api.InboxResult
		rpc(api.MInboxList, api.InboxListParams{All: true}, &res)
		var ids []string
		for _, e := range res.Entries {
			if e.Review != nil && e.Review.Kind == api.ReviewWorkspaceProposed {
				ids = append(ids, e.ID)
			}
		}
		return ids
	}
	sulky("project", "set", "web", "agent_workspaces=sometimes")
	sulky("project", "set", "web", "agent_workspaces=start")
	sulky("project", "set", "web", "max_agent_workspaces=-1")
	sulky("project", "set", "web", "max_agent_workspaces=0")
	sulky("project", "set", "web", "agent_workspaces=", "max_agent_workspaces=")
	sulky("ws", "new", "web", "planner", "--no-session")
	sulky("s", "start", "web/planner", `MCPCALL:sulky.start_workspace {"name":"cart","model":"m1","prompt":"fix the cart rounding"}`)
	testenv.Eventually(t, 10*time.Second, "the proposal and the planner's turn end", func() bool {
		return len(proposals()) == 1 && strings.HasPrefix(summary("web/planner"), "mcp ok: Proposed")
	})
	var planner store.Session
	rpc(api.MSessionGet, api.Target{Workspace: "web/planner"}, &planner)
	sulky("inbox", "ack", "session:"+planner.ID) // the planner's own entry: one line stays, not two ordered by a tie
	sulky("inbox")
	sulky("inbox", "start", "wsproposal:nothere")
	sulky("inbox", "start", proposals()[0], "--model", "a")
	testenv.Eventually(t, 10*time.Second, "the started workspace and the planner told", func() bool {
		return summary("web/cart") == "echo: fix the cart rounding" && strings.HasPrefix(summary("web/planner"), "echo: The person started")
	})
	testenv.Eventually(t, 10*time.Second, "its title", func() bool {
		var all []store.Workspace
		rpc(api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &all)
		for _, w := range all {
			if w.Name == "cart" {
				return w.Title == "Fake session"
			}
		}
		return false
	})
	sulky("ws", "ls", "web")
	sulky("s", "prompt", "web/planner", `MCPCALL:sulky.start_workspace {"prompt":"also the footer"}`)
	testenv.Eventually(t, 10*time.Second, "the second proposal", func() bool { return len(proposals()) == 1 })
	sulky("inbox", "ack", proposals()[0], "--reason", "do the cart first")
	testenv.Eventually(t, 10*time.Second, "the planner told", func() bool { return strings.HasPrefix(summary("web/planner"), "echo: I declined") })
	sulky("inbox", "ack", "wsproposal:nothere")
	if left := proposals(); len(left) != 0 {
		t.Fatalf("proposals left: %v", left)
	}
	testenv.Eventually(t, 10*time.Second, "the planner idle", func() bool { return strings.HasPrefix(summary("web/planner"), "echo: I declined") })
	sulky("s", "prompt", "web/planner", `MCPCALL:sulky.send_prompt {"workspace":"cart","text":"and the footer"}`)
	testenv.Eventually(t, 10*time.Second, "the planner's prompt answered", func() bool { return summary("web/cart") == "echo: and the footer" })
	// Several proposals of one planner start together.
	for _, name := range []string{"hdr", "nav"} {
		sulky("s", "prompt", "web/planner", `MCPCALL:sulky.start_workspace {"name":"`+name+`","prompt":"fix the `+name+`"}`)
		testenv.Eventually(t, 10*time.Second, "the proposal "+name, func() bool { return strings.HasPrefix(summary("web/planner"), "mcp ok: Proposed") })
	}
	testenv.Eventually(t, 10*time.Second, "two proposals", func() bool { return len(proposals()) == 2 })
	sulky("inbox", "start", "--all-from", "web/planner", "--model", "a")
	sulky("inbox", "start", "--all-from", "web/planner")
	testenv.Eventually(t, 10*time.Second, "both started", func() bool {
		return summary("web/hdr") == "echo: fix the hdr" && summary("web/nav") == "echo: fix the nav"
	})
	sulky("inbox", "start", "--all-from", "web/planner")
	// One workspace in several projects: what a dry run says, a name
	// taken in one of them, an unknown group.
	sulky("ws", "new", "web,ops", "follow-up", "--dry-run", "-p", "bump the builder")
	sulky("ws", "new", "web,ops", "planner", "--dry-run", "-p", "bump the builder")
	sulky("ws", "new", "--group", "nope", "follow-up", "-p", "bump the builder")
	for _, w := range []string{"web/cart", "web/hdr", "web/nav", "web/planner"} {
		rpc(api.MSessionStop, api.Target{Workspace: w}, nil)
		testenv.Eventually(t, 10*time.Second, "stopped "+w, func() bool {
			var s store.Session
			return rpc(api.MSessionGet, api.Target{Workspace: w}, &s) == nil && s.EndedAt != 0
		})
		if w == "web/cart" {
			sulky("s", "attach", w, "--history", "20") // the planner's prompt says who sent it
		}
		if err := rpc(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: w, Force: true, DeleteBranch: true}, nil); err != nil {
			t.Fatalf("archive %s: %v", w, err)
		}
	}
}

// archivedCLI covers an archived workspace's history and its restore:
// web/feat was archived with its branch deleted just before. It leaves
// only archived workspaces behind.
func archivedCLI(t *testing.T, sulky func(args ...string), layout paths.Layout, repo string) {
	rpc := func(method string, params, out any) error {
		c, err := api.Dial(layout.APISocket())
		if err != nil {
			return err
		}
		defer c.Close()
		return c.Call(context.Background(), method, params, out)
	}
	var ss api.WorkspaceSessionsResult
	if err := rpc(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/feat"}, &ss); err != nil || len(ss.Sessions) == 0 {
		t.Fatalf("sessions of the archived web/feat: %+v %v", ss, err)
	}
	archivedID := ss.Sessions[0].WorkspaceID
	sulky("ws", "ls", "--archived", "web")
	sulky("ws", "sessions", "web/feat")
	sulky("ws", "diff", "web/feat")
	sulky("ws", "diff", archivedID, "--stat", "--scope", "session")
	sulky("search", "hello")
	sulky("s", "attach", ss.Sessions[0].ID, "--history", "3") // ended: prints and exits
	sulky("ws", "rename", archivedID, "nope")
	sulky("ws", "restore", "web/feat", "--dry-run")
	sulky("ws", "restore", "web/feat", "--branch", "feat-redo", "--dry-run")
	sulky("ws", "restore", "web/feat", "--place", "direct", "--dry-run")
	sulky("ws", "restore", "web/feat", "--place", "direct", "--branch", "x")
	sulky("ws", "restore", "web/feat", "--name", "feat-again")
	sulky("ws", "sessions", "web/feat-again")
	sulky("ws", "restore", archivedID, "--name", "feat-again")
	sulky("ws", "restore", "web/feat-again")
	sulky("ws", "archive", "web/feat-again", "--delete-branch")
	sulky("ws", "purge", "web/feat-again")
	sulky("ws", "purge", "web/feat-again", "--yes")
	// Invalid ages must leave even a confirmed purge unable to touch history.
	snapshot := func() string {
		t.Helper()
		out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/sulky/snapshots/"+archivedID).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := snapshot()
	sulky("ws", "purge", "--archived-before", "0.5d")
	sulky("ws", "purge", "--archived-before", "0oopsd", "--yes")
	sulky("ws", "purge", "--archived-before", "106752d", "--yes")
	sulky("ws", "purge", "--archived-before=", "--all", "--yes")
	var after api.WorkspaceSessionsResult
	if err := rpc(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: archivedID}, &after); err != nil ||
		len(after.Sessions) != len(ss.Sessions) || after.Sessions[0].ID != ss.Sessions[0].ID || snapshot() != before {
		t.Fatalf("invalid age changed archived history: %+v %v", after, err)
	}
	// By filter: a report without --yes, then the purge.
	sulky("ws", "purge")
	sulky("ws", "purge", "web/feat", "--all")
	sulky("ws", "purge", "--all", "--archived-before", "1d")
	sulky("ws", "purge", "--archived-before", "1d", "--project", "web")
	sulky("ws", "purge", "--all", "--project", "nope")
	sulky("ws", "purge", "--all", "--project", "web")
	sulky("ws", "purge", "--all", "--project", "web", "--yes")
	sulky("ws", "ls", "--archived", "web")
}
