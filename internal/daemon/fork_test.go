package daemon_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// TestFork: session.fork after an earlier turn with the files – the agent
// forks at the cursor before the next turn, the new session's transcript
// holds the turns up to the chosen one (copied into its own log), the old
// session is stopped and kept, the files go back to the end of that turn
// and what they held stays in "<name>-before-rewind"; a fork of the whole
// session; an agent that cannot fork gets the transcript with its first
// prompt.
func TestFork(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	for _, r := range []string{"web", "plain"} {
		gitRepo(t, filepath.Join(dir, r))
	}
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%[1]q]
auth    = "provider"
stops   = { plan = ["plan"], ask = ["default"], edits = ["acceptEdits"], auto = ["auto"] }

[harness.nofork]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_NOFORK = "1" }

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %[2]q
[[project.web.mcp]]
name    = "sulkytest"
command = ["/bin/cat"]
env     = { TEST_TOKEN = "tok-not-in-the-log" }

[project.plain]
harness = "nofork"
[[project.plain.repo]]
name = "plain"
path = %[3]q
`, fakeBin, filepath.Join(dir, "web"), filepath.Join(dir, "plain")))
	e.startDaemon()

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	wt := w.Repos[0].Path
	turns := func(ref string, n int) []store.Turn {
		t.Helper()
		var h api.SessionContextHistoryResult
		e.eventually(10*time.Second, fmt.Sprintf("%d turns", n), func() bool {
			e.must(api.MSessionContextHistory, api.Target{Workspace: ref}, &h)
			return len(h.Turns) == n
		})
		return h.Turns
	}
	prompts := func(ref string) []string {
		t.Helper()
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ref}}, &tr)
		var out []string
		for _, en := range tr.Entries {
			if en.Kind == attention.KindPrompt {
				out = append(out, en.Text)
			}
		}
		return out
	}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "WRITE:a.txt"}, nil)
	e.waitSummary("web/feat", "wrote a.txt")
	for i, p := range []string{"WRITE:a.txt", "WRITE:b.txt"} {
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: p}, nil)
		// The summary of a repeated prompt is the one before: wait for its turn.
		turns("web/feat", i+2)
		e.waitSummary("web/feat", "wrote "+strings.TrimPrefix(p, "WRITE:"))
	}
	ts := turns("web/feat", 3)
	src := e.session("web/feat")
	// The end snapshot of turn 1 is taken right after it.
	e.eventually(10*time.Second, "snapshot of turn 1", func() bool {
		return e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffTurn, Turn: ts[0].Seq}, nil) == nil
	})

	fork := api.SessionForkParams{Target: api.Target{Workspace: "web/feat"}, AfterTurn: ts[0].Seq, Files: true}
	if err := e.call(api.MSessionFork, fork, nil); !confirmCode(err) {
		t.Fatalf("files without confirm: %v", err)
	}
	if err := e.call(api.MSessionFork, api.SessionForkParams{Target: fork.Target, AfterTurn: 999999}, nil); err == nil {
		t.Fatal("an unknown turn")
	}
	fork.Confirm = true
	var res api.SessionForkResult
	e.must(api.MSessionFork, fork, &res)
	if res.Session == nil || res.Session.ID == src.ID || res.Session.ForkedFrom != src.ID || res.Method != api.ForkMethodTurn {
		t.Fatalf("fork: %+v", res)
	}
	if res.Workspace == nil || res.Workspace.Name != "feat-before-rewind" || !slices.Contains(res.Restored[wt], "b.txt") || !slices.Contains(res.Restored[wt], "a.txt") {
		t.Fatalf("files: %+v %+v", res.Workspace, res.Restored)
	}
	// session/fork passes the MCP servers like session/new: the log keeps
	// their tokens out.
	if b, _ := os.ReadFile(e.layout.Events(res.Session.ID)); !strings.Contains(string(b), `"session/fork"`) || strings.Contains(string(b), "tok-not-in-the-log") || !strings.Contains(string(b), "TEST_TOKEN") {
		t.Fatal("the fork's events.jsonl has the MCP server's token, or lacks session/fork or the token's name")
	}
	if b, _ := os.ReadFile(filepath.Join(wt, "a.txt")); string(b) != "written 1\n" {
		t.Fatalf("a.txt after the rewind: %q", b)
	}
	if _, err := os.Stat(filepath.Join(wt, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt after the rewind: %v", err)
	}
	keep := res.Workspace.Repos[0].Path
	if b, _ := os.ReadFile(filepath.Join(keep, "a.txt")); string(b) != "written 1\nwritten 2\n" {
		t.Fatalf("a.txt kept: %q", b)
	}
	if out, _ := exec.Command("git", "-C", keep, "status", "--porcelain").Output(); !strings.Contains(string(out), "b.txt") {
		t.Fatalf("kept files are uncommitted: %s", out)
	}
	var old store.Session
	e.must(api.MSessionGet, api.Target{Session: src.ID}, &old)
	if old.State != attention.Stopped {
		t.Fatalf("source: %s", old.State)
	}
	e.waitState("web/feat", attention.AwaitingInput)
	if got := prompts("web/feat"); !slices.Equal(got, []string{"WRITE:a.txt"}) {
		t.Fatalf("the fork's transcript: %v", got)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "ORIGIN"}, nil)
	e.waitSummary("web/feat", fmt.Sprintf("origin %s@before:%s/2", src.ACPSessionID, src.ACPSessionID))

	// The whole session: no cursor, every turn.
	fork2 := e.session("web/feat")
	var whole api.SessionForkResult
	e.must(api.MSessionFork, api.SessionForkParams{Target: api.Target{Workspace: "web/feat"}}, &whole)
	if whole.Method != api.ForkMethodWhole || whole.Session.ForkedFrom != fork2.ID || whole.Workspace != nil {
		t.Fatalf("whole: %+v", whole)
	}
	e.waitState("web/feat", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "ORIGIN"}, nil)
	e.waitSummary("web/feat", fmt.Sprintf("origin %s@whole", fork2.ACPSessionID))
	if got := prompts("web/feat"); !slices.Equal(got, []string{"WRITE:a.txt", "ORIGIN", "ORIGIN"}) {
		t.Fatalf("the whole fork's transcript: %v", got)
	}

	// An agent that cannot fork: the transcript up to the turn goes with
	// the first prompt, once.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "plain", Prompt: "hello one"}, nil)
	e.waitSummary("plain", "echo: hello one")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "plain"}, Text: "hello two"}, nil)
	e.waitSummary("plain", "echo: hello two")
	pt := turns("plain", 2)
	var tr api.SessionForkResult
	e.must(api.MSessionFork, api.SessionForkParams{Target: api.Target{Workspace: "plain"}, AfterTurn: pt[0].Seq}, &tr)
	if tr.Method != api.ForkMethodTranscript || tr.Note == "" {
		t.Fatalf("no fork: %+v", tr)
	}
	e.waitState("plain", attention.AwaitingInput)
	// The reply lists what came besides the text (fake agent's ATTACH).
	replies := func() []string {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "plain"}}, &tr)
		var out []string
		for _, en := range tr.Entries {
			if en.Kind == attention.KindMessage && strings.HasPrefix(en.Text, "got") {
				out = append(out, en.Text)
			}
		}
		return out
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "plain"}, Text: "ATTACH"}, nil)
	e.eventually(5*time.Second, "the transcript went along", func() bool { return len(replies()) == 1 })
	if r := replies()[0]; !strings.Contains(r, "resource:transcript.md=This session continues an earlier conversation") ||
		!strings.Contains(r, "hello one") || strings.Contains(r, "hello two") {
		t.Fatalf("the transcript sent: %s", r)
	}
	e.waitState("plain", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "plain"}, Text: "ATTACH"}, nil)
	e.eventually(5*time.Second, "a second reply", func() bool { return len(replies()) == 2 })
	if r := replies()[1]; strings.TrimSpace(r) != "got" {
		t.Fatalf("the transcript went again: %s", r)
	}
}

// TestForkBeforeFirst: session.fork before_first – context_history offers
// it once a snapshot was taken before the first prompt; the files go back
// to that snapshot (with confirm, what they held stays in
// "<name>-before-rewind"), the conversation goes on in a new session
// without the old one's turns and without forked_from. A fork's copied
// turns began before its own snapshots, so a fork does not offer it.
func TestForkBeforeFirst(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	gitRepo(t, filepath.Join(dir, "web"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, filepath.Join(dir, "web")))
	e.startDaemon()

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	wt := w.Repos[0].Path
	history := func(n int) api.SessionContextHistoryResult {
		t.Helper()
		var h api.SessionContextHistoryResult
		e.eventually(10*time.Second, fmt.Sprintf("%d turns", n), func() bool {
			e.must(api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &h)
			return len(h.Turns) == n
		})
		return h
	}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat"}, nil)
	if h := history(0); h.BeforeFirst {
		t.Fatal("before_first without a prompt, so without a snapshot")
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "WRITE:a.txt"}, nil)
	e.waitSummary("web/feat", "wrote a.txt")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "WRITE:b.txt"}, nil)
	history(2)
	e.waitSummary("web/feat", "wrote b.txt")
	if h := history(2); !h.BeforeFirst {
		t.Fatal("no before_first after two turns")
	}
	src := e.session("web/feat")

	q := api.SessionForkParams{Target: api.Target{Workspace: "web/feat"}, BeforeFirst: true, Files: true}
	if err := e.call(api.MSessionFork, api.SessionForkParams{Target: q.Target, BeforeFirst: true, AfterTurn: 3}, nil); err == nil {
		t.Fatal("before_first with an after_turn")
	}
	if err := e.call(api.MSessionFork, q, nil); !confirmCode(err) || !strings.Contains(err.Error(), "before the first turn") {
		t.Fatalf("files without confirm: %v", err)
	}
	q.Confirm = true
	var res api.SessionForkResult
	e.must(api.MSessionFork, q, &res)
	if res.Method != api.ForkMethodNew || res.Session == nil || res.Session.ID == src.ID || res.Session.ForkedFrom != "" {
		t.Fatalf("before the first turn: %+v", res)
	}
	if res.Workspace == nil || res.Workspace.Name != "feat-before-rewind" || !slices.Contains(res.Restored[wt], "a.txt") || !slices.Contains(res.Restored[wt], "b.txt") {
		t.Fatalf("files: %+v %+v", res.Workspace, res.Restored)
	}
	for _, f := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(wt, f)); !os.IsNotExist(err) {
			t.Fatalf("%s after the rewind: %v", f, err)
		}
		if _, err := os.Stat(filepath.Join(res.Workspace.Repos[0].Path, f)); err != nil {
			t.Fatalf("%s kept: %v", f, err)
		}
	}
	var old store.Session
	e.must(api.MSessionGet, api.Target{Session: src.ID}, &old)
	if old.State != attention.Stopped {
		t.Fatalf("source: %s", old.State)
	}
	e.waitState("web/feat", attention.AwaitingInput)
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/feat"}}, &tr)
	for _, en := range tr.Entries {
		if en.Kind == attention.KindPrompt {
			t.Fatalf("the new session has the old conversation: %+v", en)
		}
	}
	if h := history(0); h.Session.ID != res.Session.ID || h.BeforeFirst {
		t.Fatalf("the new session before its first prompt: %+v", h)
	}

	// A fork's turns are copied: no snapshot before its first one.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "WRITE:c.txt"}, nil)
	e.waitSummary("web/feat", "wrote c.txt")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "hello"}, nil)
	e.waitSummary("web/feat", "echo: hello")
	if h := history(2); !h.BeforeFirst {
		t.Fatal("the new session after its first turns: no before_first")
	}
	turns := history(2).Turns
	var fork api.SessionForkResult
	e.must(api.MSessionFork, api.SessionForkParams{Target: api.Target{Workspace: "web/feat"}, AfterTurn: turns[0].Seq}, &fork)
	e.waitState("web/feat", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "hello again"}, nil)
	e.waitSummary("web/feat", "echo: hello again")
	if h := history(2); h.Session.ID != fork.Session.ID || h.BeforeFirst {
		t.Fatalf("a fork offers before_first: %+v", h)
	}
	if err := e.call(api.MSessionFork, api.SessionForkParams{Target: api.Target{Workspace: "web/feat"}, BeforeFirst: true, FilesOnly: true, Confirm: true}, nil); err == nil {
		t.Fatal("a fork's files went back to before its copied turns")
	}
}

// TestForkFilesOnlyWhileNewerSessionWorks: the files of an older session's
// turn do not go back while a newer session of the workspace is in a
// turn – it could write meanwhile – however the old one stands; the
// refusal is no confirm question (cancelling lifts it, confirm cannot),
// and nothing is written or kept aside.
func TestForkFilesOnlyWhileNewerSessionWorks(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	gitRepo(t, filepath.Join(dir, "web"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, filepath.Join(dir, "web")))
	e.startDaemon()

	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	wt := w.Repos[0].Path
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "WRITE:a.txt"}, nil)
	e.waitSummary("web/feat", "wrote a.txt")
	var h api.SessionContextHistoryResult
	e.eventually(10*time.Second, "one turn", func() bool {
		e.must(api.MSessionContextHistory, api.Target{Workspace: "web/feat"}, &h)
		return len(h.Turns) == 1
	})
	e.eventually(10*time.Second, "snapshot of turn 1", func() bool {
		return e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: api.DiffTurn, Turn: h.Turns[0].Seq}, nil) == nil
	})
	old := e.session("web/feat")
	// What going back would take away.
	if err := os.WriteFile(filepath.Join(wt, "b.txt"), []byte("later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.must(api.MSessionStop, api.Target{Session: old.ID}, nil)
	e.waitEnded("web/feat")
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "HANG"}, nil)
	works := e.waitState("web/feat", attention.Running)
	if works.ID == old.ID {
		t.Fatal("no newer session")
	}

	err := e.call(api.MSessionFork, api.SessionForkParams{Target: api.Target{Session: old.ID}, AfterTurn: h.Turns[0].Seq, FilesOnly: true, Confirm: true}, nil)
	if err == nil || confirmCode(err) || !strings.Contains(err.Error(), works.ID) {
		t.Fatalf("files-only rewind while the newer session works: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wt, "b.txt")); err != nil {
		t.Fatalf("the files went back: %v", err)
	}
	var wss []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &wss)
	for _, w := range wss {
		if strings.HasPrefix(w.Name, "feat-before-rewind") {
			t.Fatalf("a refused rewind kept the files aside in %s", w.Ref())
		}
	}
}
