package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// factsEnv runs a daemon with one project on the fake agent, copy_files
// .env (not ignored, so it shows as a change) and a fast git check.
func factsEnv(t *testing.T) *env { return factsEnvEvery(t, "200ms") }

func factsEnvEvery(t *testing.T, interval string) *env {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	os.WriteFile(filepath.Join(repo, ".env"), []byte("SECRET=1\n"), 0o600)
	e.writeConfig(fmt.Sprintf(`
[daemon]
conflict_check = %[3]q

[harness.fake]
command = [%[1]q]
auth    = "provider"

[harness.noimg]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_NOIMAGE = "1" }

# an adapter without child sessions, as every log before them
[harness.plain]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_NOSUBAGENTS = "1" }

[project.web]
harness    = "fake"
copy_files = [".env"]
[[project.web.repo]]
name = "site"
path = %[2]q
`, fakeBin, repo, interval))
	e.startDaemon()
	return e
}

// TestSubagentAfterTurn: without child sessions (an adapter that has none,
// a log from before them) a background subagent works after the turn
// ended, without a prompt. The session counts as running then, the
// subagent's approval says it comes from the subagent, and the run's end
// brings the session back to waiting (not stuck in running). The
// transcript hangs the subagent's calls under its start. Its end is never
// seen: the subagent reads unknown, never done, also after a restart.
func TestSubagentAfterTurn(t *testing.T) {
	e := factsEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Harness: "plain", Prompt: "SUBAGENT PERMIT"}, &s)
	a := e.waitApproval("web")
	if a.Subagent != "Survey files" || a.Title != "Write notes.md" {
		t.Fatalf("approval: %+v", a)
	}
	var inbox api.InboxResult
	e.must(api.MInboxList, nil, &inbox)
	if len(inbox.Entries) != 1 || len(inbox.Entries[0].Approvals) != 1 || inbox.Entries[0].Approvals[0].Subagent != "Survey files" {
		t.Fatalf("inbox: %+v", inbox.Entries)
	}
	// No prompt is open: the person may prompt meanwhile, and that turn's
	// end does not take the subagent's request along.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "hi"}, nil)
	e.eventually(5*time.Second, "reply while the subagent waits", func() bool {
		x := e.session("web")
		return x.LastSummary == "echo: hi" && x.State == attention.NeedsApproval
	})
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.waitSummary("web", "subagent done") // waiting again, not running for good

	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var got []string
	for _, x := range tr.Entries {
		if x.Kind == attention.KindToolCall && x.ToolKind != "execute" {
			t.Fatalf("tool kind missing: %+v", x)
		}
		if x.ToolCallID != "" || x.Parent != "" || x.Kind == attention.KindTurnEnd {
			got = append(got, x.Kind+":"+x.Text+":"+x.ToolCallID+"<"+x.Parent)
		}
	}
	want := []string{"subagent:Survey files:task1<", "turn_end:end_turn:<", "tool_call:ls:c1<task1", "permission:Write notes.md:c2<task1", "turn_end:end_turn:<", "decision:allow_once: Write notes.md:<task1", "turn_end:self-started:<"}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Fatalf("transcript:\n%s", strings.Join(got, "\n"))
	}
	for _, x := range tr.Entries {
		if x.Kind == attention.KindSubagent && (x.Spawns != "task1" || x.AgentStatus != attention.SubagentUnknown || x.ToolStatus != "completed") {
			t.Fatalf("the start completed at once, the subagent's end is unknown: %+v", x)
		}
	}
	check := func(when string) {
		var sa api.SessionSubagentsResult
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		if len(sa.Subagents) != 1 {
			t.Fatalf("%s: subagents %+v", when, sa.Subagents)
		}
		a := sa.Subagents[0]
		if a.ID != "task1" || a.Task != "Survey files" || a.Prompt != "list the files" || a.Status != attention.SubagentUnknown ||
			a.Tracked || a.Ended() || a.Tools != 1 || a.Waiting != "" || a.Depth != 1 {
			t.Fatalf("%s: subagent %+v", when, a)
		}
	}
	check("live")
	e.stopDaemon()
	e.startDaemon()
	check("after a restart")
}

// TestFakeKeywords: the fake agent's SUBAGENT:<n> starts n subagents, all
// but the last done at once; THINK sends thoughts before its answer.
func TestFakeKeywords(t *testing.T) {
	e := factsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "SUBAGENT:3"}, nil)
	e.waitSummary("web", "subagent done")
	e.eventually(5*time.Second, "three subagents done", func() bool {
		var sa api.SessionSubagentsResult
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		done := 0
		for _, a := range sa.Subagents {
			if a.Status == attention.SubagentDone {
				done++
			}
		}
		return len(sa.Subagents) == 3 && done == 3
	})
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "THINK"}, nil)
	e.waitSummary("web", "thought it through")
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	if !slices.ContainsFunc(tr.Entries, func(x attention.Entry) bool {
		return x.Kind == attention.KindThought && strings.Contains(x.Text, "Considering the request")
	}) {
		t.Fatalf("no thought: %+v", tr.Entries)
	}
}

// TestSubagentPaths: a subagent lists the files its own tool calls named,
// relative to the workspace (the agent names them with symlinks resolved,
// the workspace's path has them), with and without child sessions; the
// subagent filter of the transcript says the same, and so does a restart.
func TestSubagentPaths(t *testing.T) {
	e := factsEnv(t)
	paths := func(when string, want int) attention.Subagent {
		t.Helper()
		var sa api.SessionSubagentsResult
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		if len(sa.Subagents) != 1 {
			t.Fatalf("%s: subagents %+v", when, sa.Subagents)
		}
		a := sa.Subagents[0]
		if !slices.Equal(a.Paths, []string{"notes.md"}) || a.Tools != want || len(a.Files) != 0 {
			t.Fatalf("%s: paths %q tools %d files %q", when, a.Paths, a.Tools, a.Files)
		}
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Subagent: a.ID}, &tr)
		if tr.Subagent == nil || !slices.Equal(tr.Subagent.Paths, a.Paths) {
			t.Fatalf("%s: the transcript's subagent %+v", when, tr.Subagent)
		}
		return a
	}
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "SUBAGENT READ:notes.md"}, nil)
	e.waitSummary("web", "subagent done")
	e.eventually(5*time.Second, "the subagent done", func() bool {
		var sa api.SessionSubagentsResult
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		return len(sa.Subagents) == 1 && sa.Subagents[0].Status == attention.SubagentDone
	})
	a := paths("child session", 2) // ls and the read
	// session.files_read names the subagent that read the file (after
	// the turn that started it ended).
	subRead := func(when, sub string) {
		t.Helper()
		e.eventually(5*time.Second, when+": the subagent's read", func() bool {
			var r api.SessionFilesReadResult
			e.must(api.MSessionFilesRead, api.Target{Workspace: "web"}, &r)
			return slices.ContainsFunc(r.Files, func(f api.FileReadInfo) bool {
				return f.Subagent == sub && strings.HasSuffix(f.Path, "/notes.md") && f.Kind == "read"
			})
		})
	}
	subRead("child session", a.ID)
	e.stopDaemon()
	e.startDaemon()
	paths("after a restart", 2)
	subRead("after a restart", a.ID)

	e.must(api.MSessionStop, api.Target{Workspace: "web"}, nil)
	e.waitEnded("web")
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Harness: "plain", Prompt: "SUBAGENT READ:notes.md"}, nil)
	e.waitSummary("web", "subagent done")
	subRead("without child sessions", paths("without child sessions", 2).ID)
}

// TestSubagentChildSessions: with child sessions (Claude's and Codex'
// protocol, the fake agent's SUBAGENT) a subagent is listed with its task,
// prompt, model, nesting and a real end; its permission request comes
// with its own session and is answered as the session's; the transcript
// shows it alone; the session's own model and turns stay the agent's; and
// a restart folds the same list from the log.
func TestSubagentChildSessions(t *testing.T) {
	e := factsEnv(t)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "SUBAGENT NESTED PERMIT"}, &s)
	a := e.waitApproval("web")
	if a.Subagent != "Survey files" || a.Title != "Write notes.md" {
		t.Fatalf("approval: %+v", a)
	}
	if st := e.session("web"); st.State != attention.NeedsApproval || st.TurnStartedAt != 0 {
		t.Fatalf("the subagent asks after the turn, no run of the agent's: %+v", st)
	}
	var sa api.SessionSubagentsResult
	e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
	if len(sa.Subagents) != 2 || sa.Subagents[0].Status != attention.SubagentWaits || sa.Subagents[0].Waiting != a.ID ||
		sa.Subagents[1].Status != attention.SubagentDone || sa.Subagents[1].Parent != sa.Subagents[0].ID || sa.Subagents[1].Depth != 2 {
		t.Fatalf("while it asks: %+v", sa.Subagents)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.waitSummary("web", "subagent done")
	e.waitState("web", attention.AwaitingInput)
	e.eventually(5*time.Second, "the subagent done", func() bool {
		sa = api.SessionSubagentsResult{} // decoding into a used one keeps fields the answer leaves out
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		return len(sa.Subagents) == 2 && sa.Subagents[0].Status == attention.SubagentDone
	})
	top, nested := sa.Subagents[0], sa.Subagents[1]
	if !strings.HasPrefix(top.ID, "agent-") || top.Session != top.ID || top.Task != "Survey files" || top.Type != "general-purpose" ||
		top.Prompt != "list the files" || top.Report != "3 files" || top.Model != "m1" || top.ModelName != "Fake M1" || top.Tools != 1 || !top.Tracked ||
		top.EndedAt < top.StartedAt || top.Waiting != "" || top.Tokens != nil || top.Depth != 1 || top.Parent != "" {
		t.Fatalf("subagent: %+v", top)
	}
	if nested.ID != top.ID+"-b" || nested.Task != "Count lines" || nested.Prompt != "count the lines" || nested.Report != "12 lines" || nested.Tools != 1 {
		t.Fatalf("nested: %+v", nested)
	}
	if st := e.session("web"); st.Model != "a" {
		t.Fatalf("the subagent's model reached the session: %q", st.Model)
	}

	// its transcript: its own entries and those of the one it started
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Subagent: top.ID}, &tr)
	var got []string
	for _, x := range tr.Entries {
		got = append(got, x.Kind+":"+x.Text+"@"+strings.TrimPrefix(x.Subagent, top.ID))
	}
	want := []string{"tool_call:ls@", "message:found notes.md@", "subagent:Count lines@", "tool_call:wc -l@-b", "message:12 lines@-b", "permission:Write notes.md@", "decision:allow_once: Write notes.md@"}
	if strings.Join(got, " | ") != strings.Join(want, " | ") || tr.Subagent == nil || tr.Subagent.Report != "3 files" || tr.Subagent.Prompt != "list the files" {
		t.Fatalf("the subagent's transcript:\n%s\n%+v", strings.Join(got, "\n"), tr.Subagent)
	}
	tr = api.SessionTranscriptResult{}
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Subagent: nested.ID}, &tr)
	if len(tr.Entries) != 2 || tr.Subagent.ID != nested.ID {
		t.Fatalf("the nested one's transcript: %+v", tr.Entries)
	}
	if err := e.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Subagent: "nope"}, nil); err == nil {
		t.Fatal("an unknown subagent was accepted")
	}

	// the session's transcript: the start sulky shows, done; the turn and
	// the agent's own run after the subagent
	tr = api.SessionTranscriptResult{}
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	got = nil
	for _, x := range tr.Entries {
		if x.Subagent == "" && x.Kind != attention.KindSystem {
			got = append(got, x.Kind+":"+x.Text+":"+x.Spawns+"/"+x.AgentStatus+"/"+x.ToolStatus)
		}
	}
	want = []string{"prompt:SUBAGENT NESTED PERMIT://", "subagent:Survey files:" + top.ID + "/done/completed", "message:subagent launched://",
		"turn_end:end_turn://", "tool_call:Read agent output://completed", "message:subagent done://", "turn_end:self-started://"}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Fatalf("the session's transcript:\n%s", strings.Join(got, "\n"))
	}

	// live: the subagent's changes as session.subagent, its end among them
	timeout := time.After(5 * time.Second)
	for ended := false; !ended; {
		select {
		case ev := <-c.Events:
			var x attention.Subagent
			if ev.Type == bus.SessionSubagent && decode(ev.Data, &x) == nil && x.ID == top.ID && x.Status == attention.SubagentDone {
				ended = x.Prompt == "" && x.Report == "" && ev.SessionID == s.ID
			}
		case <-timeout:
			t.Fatal("no session.subagent event for the end")
		}
	}

	// a restart folds the same list from the log
	e.stopDaemon()
	e.startDaemon()
	var again api.SessionSubagentsResult
	e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &again)
	if fmt.Sprintf("%+v", again.Subagents) != fmt.Sprintf("%+v", sa.Subagents) {
		t.Fatalf("after a restart:\n%+v\n%+v", again.Subagents, sa.Subagents)
	}
}

// TestBackgroundSubagentReport: a subagent in the background whose launch
// reply is Claude Code's launch acknowledgement (adapter 0.117.0, the fake
// agent's SUBAGENT ASYNC): its report is the answer its child session
// sends later, also after a restart refolds the log.
func TestBackgroundSubagentReport(t *testing.T) {
	e := factsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "SUBAGENT ASYNC READ:notes.md"}, nil)
	e.waitSummary("web", "subagent done")
	subagent := func(when string) attention.Subagent {
		t.Helper()
		var sa api.SessionSubagentsResult
		e.eventually(5*time.Second, when+": the subagent done", func() bool {
			sa = api.SessionSubagentsResult{}
			e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
			return len(sa.Subagents) == 1 && sa.Subagents[0].Status == attention.SubagentDone
		})
		a := sa.Subagents[0]
		if a.Report != "3 files" || a.Prompt != "list the files" || !slices.Equal(a.Paths, []string{"notes.md"}) {
			t.Fatalf("%s: subagent %+v", when, a)
		}
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Subagent: a.ID}, &tr)
		if tr.Subagent == nil || tr.Subagent.Report != "3 files" {
			t.Fatalf("%s: the transcript's subagent %+v", when, tr.Subagent)
		}
		return a
	}
	subagent("live")
	e.stopDaemon()
	e.startDaemon()
	subagent("after a restart")
}

// TestCancelSubagent: with child sessions (Claude's protocol, the fake
// agent's SUBAGENT) one subagent can be cancelled alone while the agent
// offers it (capabilities.cancel). Its own approval is answered
// cancelled; the agent goes on. A foreground subagent's cancel leaves the
// turn running until the agent ends it itself (docs/spikes/claude-code.md).
func TestCancelSubagent(t *testing.T) {
	e := factsEnv(t)
	cancelSub := func(id string) error {
		return e.call(api.MSessionCancelSubagent, api.SessionCancelSubagentParams{Target: api.Target{Workspace: "web"}, Subagent: id}, nil)
	}
	subagents := func() []attention.Subagent {
		var sa api.SessionSubagentsResult
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		return sa.Subagents
	}

	// a background subagent that asks: cancelled while it waits
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "SUBAGENT PERMIT"}, nil)
	a := e.waitApproval("web")
	sa := subagents()
	if len(sa) != 1 || !sa[0].Cancellable || sa[0].Waiting != a.ID {
		t.Fatalf("while it asks: %+v", sa)
	}
	if err := cancelSub("nope"); err == nil || !strings.Contains(err.Error(), "no subagent nope") {
		t.Fatalf("an unknown subagent: %v", err)
	}
	if err := cancelSub(sa[0].ID); err != nil {
		t.Fatal(err)
	}
	e.waitSummary("web", "subagent cancelled")
	sa = subagents()
	if len(sa) != 1 || sa[0].Status != attention.SubagentCancelled || sa[0].Cancellable || sa[0].Waiting != "" {
		t.Fatalf("after the cancel: %+v", sa)
	}
	var aps []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: e.session("web").ID, All: true}, &aps)
	if len(aps) != 1 || aps[0].Decision != "cancelled" {
		t.Fatalf("the subagent's approval: %+v", aps)
	}
	if err := cancelSub(sa[0].ID); err == nil || !strings.Contains(err.Error(), "has ended") {
		t.Fatalf("an ended subagent: %v", err)
	}

	// a foreground one: the turn waits for it and goes on after its cancel
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "SUBAGENT HANG"}, nil)
	var fg attention.Subagent
	e.eventually(10*time.Second, "the foreground subagent runs", func() bool {
		sa = subagents()
		fg = sa[len(sa)-1]
		return len(sa) == 2 && fg.Status == attention.SubagentRunning && fg.Cancellable
	})
	if s := e.session("web"); s.State != attention.Running {
		t.Fatalf("the turn while its subagent runs: %s", s.State)
	}
	if err := cancelSub(fg.ID); err != nil {
		t.Fatal(err)
	}
	e.waitSummary("web", "subagent cancelled")
	if sa = subagents(); sa[1].Status != attention.SubagentCancelled {
		t.Fatalf("the foreground subagent: %+v", sa[1])
	}
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	last := tr.Entries[len(tr.Entries)-1]
	if last.Kind != attention.KindTurnEnd || last.Text != "end_turn" {
		t.Fatalf("the turn ends as the agent ends it: %+v", last)
	}
}

// TestOpenCodeChildApproval: OpenCode's subagent asks after the turn with
// the agent's own session and its child in _meta (the fake agent's SPAWN
// PERMIT): the approval is the subagent's, the agent does not run, and
// the answer lets the subagent finish.
func TestOpenCodeChildApproval(t *testing.T) {
	e := factsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "SPAWN PERMIT"}, nil)
	a := e.waitApproval("web")
	if a.Subagent != "Run ls" || a.Title != "ls" || a.ToolKind != "execute" {
		t.Fatalf("approval: %+v", a)
	}
	if s := e.session("web"); s.State != attention.NeedsApproval || s.TurnStartedAt != 0 {
		t.Fatalf("the subagent asks after the turn, no run of the agent's: %+v", s)
	}
	var sa api.SessionSubagentsResult
	e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
	if len(sa.Subagents) != 1 || sa.Subagents[0].Waiting != a.ID || sa.Subagents[0].Cancellable {
		t.Fatalf("while it asks: %+v", sa.Subagents)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.eventually(10*time.Second, "the subagent done", func() bool {
		sa = api.SessionSubagentsResult{}
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		return len(sa.Subagents) == 1 && sa.Subagents[0].Status == attention.SubagentDone && sa.Subagents[0].Tools == 2
	})
	e.waitState("web", attention.AwaitingInput)
}

// TestCodexMCPRule: Codex asks for an MCP tool without naming it (the fake
// agent's PERMIT:codexmcp); sulky takes the name from the tool call before
// the request, so a tool rule allows it and another tool still asks.
func TestCodexMCPRule(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
# names MCP tools like the built-in codex
[harness.cx]
command       = [%q]
auth          = "provider"
mcp_tool_name = "{server}.{tool}"

[project.web]
harness = "cx"
[[project.web.repo]]
name = "site"
path = %q
[[project.web.policy]]
tool   = "echo.whoami"
action = "allow"
`, fakeBin, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "PERMIT:codexmcp:echo.whoami"}, nil)
	e.waitSummary("web", "permission: allow_once")
	var aps []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: e.session("web").ID, All: true}, &aps)
	if len(aps) != 1 || aps[0].DecidedBy != "policy" || aps[0].Title != "echo: whoami" {
		t.Fatalf("allowed by the rule: %+v", aps)
	}
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + e.session("web").ID}}, nil); err != nil {
		t.Fatal(err)
	}
	// liveEvent waits for the next live session.event of this kind.
	liveEvent := func(kind string) supervisor.SessionEventData {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for {
			select {
			case m := <-c.Events:
				var d supervisor.SessionEventData
				if m.Type == bus.SessionEvent && decode(m.Data, &d) == nil && d.Kind == kind {
					return d
				}
			case <-timeout:
				t.Fatalf("no live %s event", kind)
			}
		}
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "PERMIT:codexmcp:echo.other:pr=7,q=x"}, nil)
	a := e.waitApproval("web")
	// the title and kind stay the harness's (rules on kind keep matching);
	// the detail is the arguments, the tool its own field
	if a.Title != "echo: other" || a.MCP != "echo.other" || a.Detail != `{"pr":"7","q":"x"}` || a.ToolKind != "execute" {
		t.Fatalf("another tool: %+v", a)
	}
	// live, the request and its decision name the call as the transcript
	// does, so a client words them before it fetches the transcript
	if d := liveEvent(attention.KindPermission); d.MCP != "echo.other" || d.Text != "echo: other\n"+`{"pr":"7","q":"x"}` {
		t.Fatalf("live request: %+v", d)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "reject_once"}, nil)
	if d := liveEvent(attention.KindDecision); d.MCP != "echo.other" {
		t.Fatalf("live decision: %+v", d)
	}
	e.waitSummary("web", "permission: cancel")
}

// TestCodexGuardianReview: under Codex's agent mode its own reviewer
// decides on an MCP call (the fake agent's GUARDIAN); no request reaches
// sulky, and the transcript shows the review as a decision of the
// agent's reviewer with its risk, not as a step of its own: approved, the
// call runs after it; denied, it does not. The turn counts the MCP call
// only.
func TestCodexGuardianReview(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.cx]
command = [%q]
auth    = "provider"

[project.web]
harness = "cx"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "GUARDIAN:echo.whoami"}, nil)
	e.waitSummary("web", "called echo: whoami")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "GUARDIAN:deny:echo.leak"}, nil)
	e.waitSummary("web", "the reviewer denied echo: leak")
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var got []string
	for _, x := range tr.Entries {
		switch x.Kind {
		case attention.KindDecision, attention.KindToolCall, attention.KindPermission:
			got = append(got, x.Kind+" "+x.Text+" "+x.DecidedBy+" "+x.Rule)
		}
	}
	want := []string{
		"decision allow_once: echo: whoami reviewer low",
		"tool_call echo: whoami  ",
		"decision reject_once: echo: leak reviewer high",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("transcript:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var aps []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: e.session("web").ID, All: true}, &aps)
	if len(aps) != 0 {
		t.Fatalf("requests: %+v", aps)
	}
	var h api.SessionContextHistoryResult
	e.must(api.MSessionContextHistory, api.Target{Workspace: "web"}, &h)
	if len(h.Turns) != 2 || h.Turns[0].Tools != 1 || h.Turns[1].Tools != 0 {
		t.Fatalf("turns: %+v", h.Turns)
	}
}

// TestOpenCodeMCPAsks: under approvals = "ask" OpenCode asks for an MCP
// tool only with a rule per server (ask_mcp_env, as the built-in has it;
// the fake agent's PERMIT:ocmcp reads OPENCODE_CONFIG_CONTENT like
// OpenCode). The request names only Code Mode's execute: the approval
// names the tool, a tool rule decides on it, and a rejected call that
// ends completed is a failed one. An ask_env of one's own without the
// rule asks for nothing.
func TestOpenCodeMCPAsks(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
# OpenCode's way of asking, on the fake agent
[harness.oc]
command       = [%[1]q]
auth          = "provider"
ask_env       = { OPENCODE_CONFIG_CONTENT = '{"permission":{"edit":"ask"}}' }
ask_mcp_env   = { OPENCODE_CONFIG_CONTENT = '{"permission":{"{server}_*":"ask"}}' }
ask_skips_mcp = true
mcp_tool_name = "{server}_{tool}"

# the same without the rule
[harness.ocraw]
command       = [%[1]q]
auth          = "provider"
ask_env       = { OPENCODE_CONFIG_CONTENT = '{"permission":{"edit":"ask"}}' }
ask_skips_mcp = true
mcp_tool_name = "{server}_{tool}"

[project.web]
harness   = "oc"
approvals = "ask"
[[project.web.repo]]
name = "site"
path = %[2]q
[[project.web.mcp]]
name    = "mcpecho"
command = ["/bin/echo"]
[[project.web.policy]]
tool   = "mcpecho.allowed"
action = "allow"

[project.raw]
harness   = "ocraw"
approvals = "ask"
[[project.raw.repo]]
name = "site"
path = %[2]q
[[project.raw.mcp]]
name    = "mcpecho"
command = ["/bin/echo"]
`, fakeBin, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "ENV:OPENCODE_CONFIG_CONTENT"}, nil)
	e.eventually(10*time.Second, "the ask env", func() bool {
		return strings.Contains(answerOf(e, "web"), `{"permission":{"edit":"ask","mcpecho_*":"ask","sulky_*":"ask"}}`)
	})
	e.waitState("web", attention.AwaitingInput)

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "PERMIT:ocmcp:mcpecho.whoami"}, nil)
	a := e.waitApproval("web")
	if a.Title != "mcpecho: whoami" || !strings.Contains(a.Detail, "tools.mcpecho.whoami(") {
		t.Fatalf("approval: %+v", a)
	}
	var inbox api.InboxResult
	e.must(api.MInboxList, nil, &inbox)
	if len(inbox.Entries) != 1 || !strings.Contains(fmt.Sprintf("%+v", inbox.Entries[0]), "mcpecho: whoami") {
		t.Fatalf("inbox: %+v", inbox.Entries)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "reject_once"}, nil)
	e.waitSummary("web", "permission: reject")
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Limit: 50}, &tr)
	if !slices.ContainsFunc(tr.Entries, func(x attention.Entry) bool { return x.Kind == attention.EntryToolFailed }) {
		t.Fatalf("the rejected call did not fail: %+v", tr.Entries)
	}

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "PERMIT:ocmcp:mcpecho.allowed"}, nil)
	e.waitSummary("web", "permission: once")
	var aps []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: e.session("web").ID, All: true}, &aps)
	if !slices.ContainsFunc(aps, func(x store.Approval) bool { return x.Title == "mcpecho: allowed" && x.DecidedBy == "policy" }) {
		t.Fatalf("allowed by the rule: %+v", aps)
	}

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "raw", Prompt: "PERMIT:ocmcp:mcpecho.whoami"}, nil)
	e.waitSummary("raw", "permission: none")
}

// TestRateLimitResetsAt: the reset time of a rate limit reaches the session
// and the inbox, and goes when the session leaves the state; a turn the
// agent reports as failed on the side (Codex' threadStatus systemError) but
// answers with end_turn reaches them as an error with the agent's text, not
// as a turn to review, and the next prompt clears it; and a limit in
// another harness's shape reaches the session as a rate limit with the
// harness's words: OpenCode's error name with its delay, and Codex' 429
// reported on the side before a turn that ends normally. Each error or
// limit puts one entry in the inbox.
func TestRateLimitResetsAt(t *testing.T) {
	e := factsEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "RATELIMIT"}, &s)
	s = e.waitState("web", attention.RateLimited)
	e.eventually(5*time.Second, "reset time stored", func() bool { return e.session("web").RateLimitResetsAt == 1796155800 })
	var inbox api.InboxResult
	e.must(api.MInboxList, nil, &inbox)
	if len(inbox.Entries) != 1 || inbox.Entries[0].RateLimitResetsAt != 1796155800 {
		t.Fatalf("inbox: %+v", inbox.Entries)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "hi"}, nil)
	e.waitSummary("web", "echo: hi")
	if x := e.session("web"); x.RateLimitResetsAt != 0 {
		t.Fatalf("reset time must go with the state: %+v", x)
	}

	// A turn the agent reports as failed on the side but answers with
	// end_turn: an error with the agent's text, not a turn to review; the
	// next prompt clears it.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "SYSERR"}, nil)
	s = e.waitState("web", attention.Error)
	if s.LastError != "fake system error" {
		t.Fatalf("last error: %q", s.LastError)
	}
	e.must(api.MInboxList, nil, &inbox)
	if len(inbox.Entries) != 1 || inbox.Entries[0].State != attention.Error || inbox.Entries[0].LastError != "fake system error" || inbox.Entries[0].Review != nil {
		t.Fatalf("inbox: %+v", inbox.Entries)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "hi"}, nil)
	e.waitSummary("web", "echo: hi")
	if x := e.waitState("web", attention.AwaitingInput); x.LastError != "" {
		t.Fatalf("the next prompt clears it: %q", x.LastError)
	}

	// A limit in another harness's shape: OpenCode's error name with its
	// delay, then Codex' 429 reported on the side before a turn that ends
	// normally.
	before := time.Now().Unix()
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "RATELIMIT:opencode"}, nil)
	s = e.waitState("web", attention.RateLimited)
	if s.LastError != "Rate limited by provider" {
		t.Fatalf("opencode: %q", s.LastError)
	}
	e.eventually(5*time.Second, "opencode reset time", func() bool {
		at := e.session("web").RateLimitResetsAt
		return at >= before+60 && at <= time.Now().Unix()+61
	})
	e.must(api.MInboxList, nil, &inbox)
	if len(inbox.Entries) != 1 || inbox.Entries[0].State != attention.RateLimited || inbox.Entries[0].LastError != "Rate limited by provider" {
		t.Fatalf("inbox: %+v", inbox.Entries)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "SYSERR:limit"}, nil)
	e.eventually(5*time.Second, "codex 429", func() bool {
		x := e.session("web")
		return x.State == attention.RateLimited && x.LastError == "fake system error" && x.RateLimitResetsAt == 0
	})
	e.must(api.MInboxList, nil, &inbox)
	if len(inbox.Entries) != 1 || inbox.Entries[0].State != attention.RateLimited || inbox.Entries[0].LastError != "fake system error" {
		t.Fatalf("inbox: %+v", inbox.Entries)
	}
}

// TestGitFacts: status carries each repo's change size and branch
// position from the git check, and each workspace's terminals; a commit
// dry run says what a commit would take and leave out, and changes
// nothing; workspace.diff has +/− per file and marks copy_files.
func TestGitFacts(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	wt := w.Repos[0].Path
	os.WriteFile(filepath.Join(wt, "page.html"), []byte("<h1>hi</h1>\n<p>x</p>\n"), 0o644)

	row := func() api.BoardRow {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, r := range st.Rows {
			if r.Workspace.Ref() == "web/feat" {
				return r
			}
		}
		return api.BoardRow{}
	}
	e.eventually(5*time.Second, "git facts in status", func() bool {
		r := row()
		return len(r.Workspace.Repos) == 1 && r.Workspace.Repos[0].Changed == 1 && r.Workspace.Repos[0].Added == 2
	})

	var diffs []workspace.RepoDiff
	e.must(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat"}, &diffs)
	if len(diffs) != 1 || strings.Join(diffs[0].CopyFiles, ",") != ".env" || len(diffs[0].Numstat) != 2 {
		t.Fatalf("diff: %+v", diffs)
	}

	var res api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommitCheck, api.WorkspaceCommitParams{Workspace: "web/feat"}, &res)
	if !res.DryRun || len(res.Commits) != 1 || strings.Join(res.Commits[0].Files, ",") != "page.html" || strings.Join(res.Commits[0].Excluded, ",") != ".env" || res.Commits[0].Commit != "" {
		t.Fatalf("dry run: %+v", res)
	}
	// the older flag on workspace.commit still previews
	var old api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/feat", DryRun: true}, &old)
	if !old.DryRun || old.Commits[0].Commit != "" {
		t.Fatalf("dry_run flag: %+v", old)
	}
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/feat", Message: "Add page"}, &res)
	if res.Commits[0].Commit == "" || strings.Join(res.Commits[0].Excluded, ",") != ".env" {
		t.Fatalf("commit: %+v", res)
	}
	e.eventually(5*time.Second, "ahead after the commit", func() bool {
		r := row().Workspace.Repos[0]
		return r.Ahead == 1 && r.Changed == 1 // page.html, now committed on the branch
	})

	var ti terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web/feat"}, &ti)
	e.eventually(5*time.Second, "terminal on the board", func() bool {
		ts := row().Terminals
		return len(ts) == 1 && ts[0].Running
	})
	e.must(api.MTerminalKill, api.TerminalID{ID: ti.ID}, nil)
}

// TestLandedInStatus: the git check says in status whether a worktree's
// branch landed in its base and had commits of its own, without the
// forge and without git calls per status request.
func TestLandedInStatus(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "ship"}, &w)
	wt, branch := w.Repos[0].Path, w.Repos[0].Branch
	repo := func(ref string) store.WorkspaceRepo {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, r := range st.Rows {
			if r.Workspace.Ref() == ref && len(r.Workspace.Repos) == 1 {
				return r.Workspace.Repos[0]
			}
		}
		return store.WorkspaceRepo{}
	}
	// A fresh branch is its base, but nothing of its own landed.
	e.eventually(5*time.Second, "a fresh branch checked", func() bool {
		r := repo("web/ship")
		return r.Landed && r.LandedBy == "base" && !r.OwnCommits
	})
	os.WriteFile(filepath.Join(wt, "ship.txt"), []byte("ship\n"), 0o644)
	var res api.WorkspaceCommitResult
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/ship", Message: "Ship it"}, &res)
	e.eventually(5*time.Second, "a commit of its own, not landed", func() bool {
		r := repo("web/ship")
		return !r.Landed && r.OwnCommits && r.Ahead == 1
	})
	main := repo("web/main").Path
	if main == "" {
		t.Fatal("no main workspace")
	}
	if out, err := exec.Command("git", "-C", main, "-c", "user.email=t@t", "-c", "user.name=t", "merge", "-q", "--no-ff", "-m", "Merge", branch).CombinedOutput(); err != nil {
		t.Fatalf("merge: %v %s", err, out)
	}
	e.eventually(5*time.Second, "landed in its base after the merge", func() bool {
		r := repo("web/ship")
		return r.Landed && r.LandedBy == "base" && r.OwnCommits
	})
	// The main workspace never lands.
	if r := repo("web/main"); r.Landed || r.OwnCommits {
		t.Fatalf("main: %+v", r)
	}
}

// TestGitFactsAfterTurn: with a long interval, the end of a turn alone
// brings a workspace's git facts up to date.
func TestGitFactsAfterTurn(t *testing.T) {
	e := factsEnvEvery(t, "1h")
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "hi"}, &s)
	e.waitSummary("web/feat", "echo: hi")
	// Wait until the checks the start and the first turn asked for are
	// done: no new check for 300ms.
	last := int64(-1)
	e.eventually(5*time.Second, "the git check to settle", func() bool {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		quiet := st.GitCheckedAt == last
		last = st.GitCheckedAt
		time.Sleep(300 * time.Millisecond)
		return quiet
	})
	os.WriteFile(filepath.Join(w.Repos[0].Path, "page.html"), []byte("<h1>hi</h1>\n"), 0o644)
	changed := func() int {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, r := range st.Rows {
			if r.Workspace.Ref() == "web/feat" && len(r.Workspace.Repos) == 1 {
				return r.Workspace.Repos[0].Changed
			}
		}
		return -1
	}
	// Nothing may bring the write in before a turn ends; a check already
	// under way would be done in this time.
	time.Sleep(300 * time.Millisecond)
	if n := changed(); n != 0 {
		t.Fatalf("no turn ended since the write, yet the facts changed: %d", n)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "again"}, nil)
	e.waitSummary("web/feat", "echo: again")
	e.eventually(5*time.Second, "facts after the turn", func() bool { return changed() == 1 })
}

// TestGitFactsAfterPush: with a long interval, a push through sulky alone
// brings a git check: the push moves origin/<branch>, and the kick re-diffs
// the workspace at once instead of waiting for the interval.
func TestGitFactsAfterPush(t *testing.T) {
	e := factsEnvEvery(t, "1h")
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	bare := filepath.Join(t.TempDir(), "origin.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v %s", err, out)
	}
	r := w.Repos[0]
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", r.Path, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	git("remote", "add", "origin", bare)

	// The commit's kick brings the facts up (one commit ahead of the base).
	os.WriteFile(filepath.Join(r.Path, "page.html"), []byte("<h1>push</h1>\n"), 0o644)
	e.must(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: "web/feat", Message: "Push it"}, nil)
	facts := func() (int, int64) {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, row := range st.Rows {
			if row.Workspace.Ref() == "web/feat" && len(row.Workspace.Repos) == 1 {
				return row.Workspace.Repos[0].Ahead, st.GitCheckedAt
			}
		}
		return -1, 0
	}
	e.eventually(5*time.Second, "facts after the commit", func() bool { a, _ := facts(); return a == 1 })
	// Wait until the checks asked for are done: no new check for 300ms.
	last := int64(-1)
	e.eventually(5*time.Second, "the git check to settle", func() bool {
		_, at := facts()
		quiet := at == last
		last = at
		time.Sleep(300 * time.Millisecond)
		return quiet
	})
	before := last
	e.must(api.MWorkspacePush, api.WorkspaceRef{Workspace: "web/feat"}, nil)
	// The push moved origin/<branch>; its kick runs a check at once, so the
	// check time moves on without waiting for the (hourly) interval.
	e.eventually(5*time.Second, "a git check after the push", func() bool {
		a, at := facts()
		return a == 1 && at > before
	})
}

// TestAttachmentsAndReports: attachments reach the agent as the right ACP
// blocks and show in the transcript; the agent's commands, context fill,
// cost and title reach the API.
func TestAttachmentsAndReports(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	page := filepath.Join(w.Repos[0].Path, "page.html")
	os.WriteFile(page, []byte("<h1>hi</h1>\n"), 0o644)
	out := t.TempDir()
	img, note := filepath.Join(out, "shot.png"), filepath.Join(out, "note.txt")
	os.WriteFile(img, []byte("\x89PNG fake"), 0o644)
	os.WriteFile(note, []byte("hello\n"), 0o644)

	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "ATTACH", Attachments: []api.Attachment{{Path: img}, {Path: note}, {Path: page}}}, &s)
	e.waitSummary("web/feat", "got image:image/png resource:note.txt=hello link:page.html")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "ATTACH",
		Attachments: []api.Attachment{{Data: []byte("pasted"), MimeType: "text/plain", Name: "clip.txt"}}}, nil)
	e.waitSummary("web/feat", "got resource:clip.txt=pasted")
	if err := e.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "x",
		Attachments: []api.Attachment{{Path: "relative.txt"}}}, nil); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("a relative path must be refused: %v", err)
	}

	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/feat"}}, &tr)
	var prompts []string
	for _, x := range tr.Entries {
		if x.Kind == attention.KindPrompt {
			prompts = append(prompts, x.Text+"+"+strings.Join(x.Attachments, ","))
		}
	}
	if strings.Join(prompts, " | ") != "ATTACH+shot.png,note.txt,page.html | ATTACH+clip.txt" {
		t.Fatalf("prompts in the transcript: %q", prompts)
	}

	// A bad attachment on start is refused before a session exists; an
	// image for an agent without images starts the session and says so.
	if err := e.call(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "x", Attachments: []api.Attachment{{Path: filepath.Join(out, "nope.png")}}}, nil); err == nil {
		t.Fatal("a missing attachment must fail the start")
	}
	var st api.StatusResult
	e.must(api.MStatus, nil, &st)
	for _, r := range st.Rows {
		if r.Workspace.Ref() == "web/main" && r.Session != nil {
			t.Fatalf("a refused start left a session: %+v", r.Session)
		}
	}
	var started store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Harness: "noimg", Prompt: "ATTACH", Attachments: []api.Attachment{{Path: img}}}, &started)
	if len(started.Warnings) == 0 || !strings.Contains(strings.Join(started.Warnings, " "), "first prompt not sent") || !strings.Contains(strings.Join(started.Warnings, " "), "does not take images") {
		t.Fatalf("warnings: %v", started.Warnings)
	}
	// Its first prompt withdrawn, the session waits for the person's.
	e.waitState("web", attention.AwaitingInput)

	var cmds api.SessionCommandsResult
	e.must(api.MSessionCommands, api.Target{Workspace: "web/feat"}, &cmds)
	if len(cmds.Commands) != 2 || cmds.Commands[1].Name != "review" || cmds.Commands[1].Hint != "what to review" {
		t.Fatalf("commands: %+v", cmds)
	}
	e.eventually(5*time.Second, "usage and title", func() bool {
		x := e.session("web/feat")
		return x.ContextUsed == 1200 && x.ContextSize == 200000 && x.Cost == 0.25 && x.CostCurrency == "USD" && x.Title == "Fake session"
	})
	// a title the agent announces later replaces the first
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "TITLE:renamed"}, nil)
	e.waitSummary("web/feat", "titled renamed")
	e.eventually(5*time.Second, "the new title", func() bool { return e.session("web/feat").Title == "renamed" })

	// A compaction the agent reports (Claude's "compact" tool call), kept
	// across a restart that folds the log again.
	if c := e.session("web/feat").CompactedAt; c != 0 {
		t.Fatalf("compacted before any compaction: %d", c)
	}
	before := time.Now().UnixMilli()
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "COMPACT"}, nil)
	e.waitSummary("web/feat", "compacted")
	e.eventually(5*time.Second, "compacted_at", func() bool { return e.session("web/feat").CompactedAt >= before })
	at := e.session("web/feat").CompactedAt
	e.killDaemon()
	e.startDaemon()
	if c := e.session("web/feat").CompactedAt; c != at {
		t.Fatalf("compacted_at after a restart: %d, want %d", c, at)
	}

	// Codex reports it without Claude's mark; a harness that reports
	// nothing has compacted when its /compact prompt ends normally.
	for _, c := range []struct{ text, reply string }{{"CODEXCOMPACT", "codex compacted"}, {"/compact", "echo: /compact"}} {
		before := e.session("web/feat").CompactedAt
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: c.text}, nil)
		e.waitSummary("web/feat", c.reply)
		e.eventually(5*time.Second, c.text+" compacted_at", func() bool { return e.session("web/feat").CompactedAt > before })
	}
}

// TestEditFiles: the files an edit names reach the transcript entry as the
// agent reports them (absolute, in the workspace), ready to open with
// workspace.open.
func TestEditFiles(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat"}, &s)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: "EDIT"}, nil)
	e.waitSummary("web/feat", "edited")
	// The live events carry what each frame names.
	var live []string
	timeout := time.After(5 * time.Second)
	for len(live) < 3 {
		select {
		case ev := <-c.Events:
			var d supervisor.SessionEventData
			if ev.Type == bus.SessionEvent && decode(ev.Data, &d) == nil && d.ToolCallID == "e1" {
				for _, f := range d.Files {
					live = append(live, filepath.Base(f.Path))
				}
			}
		case <-timeout:
			t.Fatalf("live files: %v", live)
		}
	}
	if strings.Join(live, " ") != "notes.md notes.md other.md" {
		t.Fatalf("live files: %v", live)
	}
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/feat"}}, &tr)
	var files []acp.Location
	for _, x := range tr.Entries {
		if x.ToolCallID == "e1" {
			files = x.Files
		}
	}
	root, _ := filepath.EvalSymlinks(w.Repos[0].Path) // the agent's cwd, as getcwd reports it
	if len(files) != 2 || files[0] != (acp.Location{Path: root + "/notes.md", Line: 3}) || files[1].Path != root+"/other.md" {
		t.Fatalf("files: %+v (root %s)", files, root)
	}
	// What the agent names opens as it is: absolute, through the symlink
	// the workspace path does not have.
	os.WriteFile(filepath.Join(w.Repos[0].Path, "notes.md"), []byte("n\n"), 0o644)
	var open api.WorkspaceOpenResult
	e.must(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/feat", Path: files[0].Path, Line: files[0].Line}, &open)
	if open.File != filepath.Join(w.Repos[0].Path, "notes.md") || open.Line != 3 {
		t.Fatalf("open the agent's path: %+v", open)
	}
	if err := e.call(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: "web/feat", Path: "/etc/hosts"}, nil); err == nil {
		t.Fatal("an absolute path outside the workspace opened")
	}
}

// TestComposerAttachments: a line range of a workspace file goes as a
// link to those lines; a terminal of the workspace goes as its last lines,
// read when the prompt is sent, under a line with its name and exit code.
func TestComposerAttachments(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	src := filepath.Join(w.Repos[0].Path, "main.go")
	os.WriteFile(src, []byte("package main\n\nfunc main() {}\n"), 0o644)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat"}, nil)
	e.waitState("web/feat", attention.AwaitingInput)
	target := api.Target{Workspace: "web/feat"}

	// A range goes as just its lines, embedded, after a text for the agent
	// alone that names it; the transcript shows neither the lines nor that
	// text, only the attachment.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "ATTACH",
		Attachments: []api.Attachment{{Path: src, Range: &api.AttachmentRange{From: 2, To: 3}}}}, nil)
	e.waitSummary("web/feat", "got text:main.go lines 2-3 resource:main.go#L2-L3=func main() {}")
	var rtr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: target}, &rtr)
	for _, x := range rtr.Entries {
		if x.Kind == attention.KindPrompt && (x.Text != "ATTACH" || strings.Join(x.Attachments, ",") != "main.go:2-3") {
			t.Fatalf("the range's prompt in the transcript: %+v", x)
		}
	}

	var sh terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web/feat"}, &sh)
	// Typed before the prompt, the line is echoed first and the prompt
	// lands on the output's line ("$ marker-out"): wait for sh's prompt.
	e.eventually(10*time.Second, "the shell's prompt", func() bool {
		var r api.TerminalReadResult
		e.must(api.MTerminalRead, api.TerminalID{ID: sh.ID}, &r)
		out := string(r.Output)
		return strings.HasSuffix(out, "$ ") || strings.HasSuffix(out, "# ")
	})
	e.must(api.MTerminalWrite, api.TerminalWriteParams{ID: sh.ID, Data: []byte("printf 'mark%s\\n' er-out; exit 3\n")}, nil)
	e.eventually(10*time.Second, "the shell ended", func() bool {
		var ts []terminal.Info
		e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "web/feat"}, &ts)
		for _, x := range ts {
			if x.ID == sh.ID {
				return !x.Running
			}
		}
		return false
	})
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "ATTACH",
		Attachments: []api.Attachment{{Terminal: &api.AttachmentTerminal{ID: sh.ID, Lines: 2}}}}, nil)
	var tr api.SessionTranscriptResult
	var reply, prompt attention.Entry
	e.eventually(10*time.Second, "the reply", func() bool {
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: target}, &tr)
		for _, x := range tr.Entries {
			switch x.Kind {
			case attention.KindMessage:
				reply = x
			case attention.KindPrompt:
				prompt = x
			}
		}
		return e.session("web/feat").State == attention.AwaitingInput && strings.HasPrefix(reply.Text, "got resource:")
	})
	// Two lines, as every sh has them: dash ends with the output line
	// ("$ printf …", "marker-out"), a login bash adds "logout" after it.
	if !strings.HasPrefix(reply.Text, "got resource:shell=shell · exit 3 · last 2 lines\n") || !strings.Contains(reply.Text, "\nmarker-out") {
		t.Fatalf("terminal attachment: %q", reply.Text)
	}
	if prompt.Text != "ATTACH" || strings.Join(prompt.Attachments, ",") != "shell" {
		t.Fatalf("the prompt in the transcript: %+v", prompt)
	}

	// a terminal of another workspace, and one that is gone, are refused
	var other terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web"}, &other)
	for _, id := range []string{other.ID, w.ID + ":nope"} {
		if err := e.call(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "x",
			Attachments: []api.Attachment{{Terminal: &api.AttachmentTerminal{ID: id}}}}, nil); err == nil {
			t.Errorf("terminal %s attached", id)
		}
	}
	e.must(api.MTerminalKill, api.TerminalID{ID: other.ID}, nil)
}

// TestSessionPlan: the agent's plan (ACP plan_update of type items, as
// Claude sends it to a client that announces clientCapabilities.plan)
// shows in the session as its last update listed it, with an event on
// each change; a later turn without a plan keeps it, a restart folds it
// again, plan_removed clears it.
func TestSessionPlan(t *testing.T) {
	e := factsEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web"}, &s)
	e.waitState("web", attention.AwaitingInput)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "PLAN:3"}, nil)
	e.waitSummary("web", "planned 3")
	var done []int
	timeout := time.After(5 * time.Second)
	for len(done) < 4 {
		select {
		case ev := <-c.Events:
			var p supervisor.SessionPlan
			if ev.Type == bus.SessionPlan && decode(ev.Data, &p) == nil {
				n := 0
				for _, x := range p.Plan {
					if x.Status == "completed" {
						n++
					}
				}
				done = append(done, n)
			}
		case <-timeout:
			t.Fatalf("plan events: %v", done)
		}
	}
	if fmt.Sprint(done) != "[0 1 2 3]" {
		t.Fatalf("plan events, completed steps: %v", done)
	}
	want := []store.PlanEntry{{Content: "step 1", Priority: "high", Status: "completed"}, {Content: "step 2", Priority: "medium", Status: "completed"}, {Content: "step 3", Priority: "low", Status: "completed"}}
	e.eventually(5*time.Second, "the plan in the session", func() bool { return fmt.Sprint(e.session("web").Plan) == fmt.Sprint(want) })

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "no plan this time"}, nil)
	e.waitSummary("web", "echo: no plan this time")
	e.killDaemon()
	e.startDaemon()
	if got := e.session("web").Plan; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("plan after a turn without one and a restart: %+v", got)
	}

	// Like Claude with clientCapabilities.plan: an empty list comes as
	// plan_removed, which clears the plan.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "PLAN:0"}, nil)
	e.waitSummary("web", "planned 0")
	e.eventually(5*time.Second, "the plan cleared", func() bool { return len(e.session("web").Plan) == 0 })
}

// TestSessionPlanSteps: Antigravity keeps its checklist with update_steps
// tool calls, not plan updates; they become the session's plan, with an
// event on each change, and no transcript row of their own.
func TestSessionPlanSteps(t *testing.T) {
	e := factsEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web"}, &s)
	e.waitState("web", attention.AwaitingInput)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "PLAN:3:agy"}, nil)
	e.waitSummary("web", "planned 3")
	var done []int
	timeout := time.After(5 * time.Second)
	for len(done) < 4 {
		select {
		case ev := <-c.Events:
			var p supervisor.SessionPlan
			if ev.Type == bus.SessionPlan && decode(ev.Data, &p) == nil {
				n := 0
				for _, x := range p.Plan {
					if x.Status == "completed" {
						n++
					}
				}
				done = append(done, n)
			}
		case <-timeout:
			t.Fatalf("plan events: %v", done)
		}
	}
	if fmt.Sprint(done) != "[0 1 2 3]" {
		t.Fatalf("plan events, completed steps: %v", done)
	}
	want := []store.PlanEntry{{Content: "step 1", Status: "completed"}, {Content: "step 2", Status: "completed"}, {Content: "step 3", Status: "completed"}}
	e.eventually(5*time.Second, "the plan in the session", func() bool { return fmt.Sprint(e.session("web").Plan) == fmt.Sprint(want) })
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	for _, en := range tr.Entries {
		if strings.Contains(en.Text, "update_steps") || strings.HasPrefix(en.ToolCallID, "steps") {
			t.Fatalf("update_steps has a transcript row: %+v", en)
		}
	}
	e.killDaemon()
	e.startDaemon()
	if got := e.session("web").Plan; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("plan after a restart: %+v", got)
	}
}

// TestToolOutput: a command's output reaches its transcript entry (only
// when asked for, so pages stay small), its last 200 lines with the count
// of those cut.
func TestToolOutput(t *testing.T) {
	e := factsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "TOOLOUT:3"}, nil)
	e.waitSummary("web", "output 3")
	entry := func(output bool) attention.Entry {
		t.Helper()
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Output: output}, &tr)
		var found attention.Entry
		for _, x := range tr.Entries {
			if x.Kind == attention.KindToolCall && x.ToolCallID == "o1" {
				found = x
			}
		}
		if found.Seq == 0 {
			t.Fatalf("no tool call entry: %+v", tr.Entries)
		}
		return found
	}
	if x := entry(false); x.Output != "" {
		t.Fatalf("output not asked for: %+v", x)
	}
	if x := entry(true); x.Output != "out 1\nout 2\nout 3" || x.OutputCut != 0 || x.ToolStatus != "completed" {
		t.Fatalf("output: %+v", x)
	}
	e.waitState("web", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "TOOLOUT:250"}, nil)
	e.waitSummary("web", "output 250")
	if x := entry(true); !strings.HasPrefix(x.Output, "out 51\n") || !strings.HasSuffix(x.Output, "\nout 250") || x.OutputCut != 50 {
		t.Fatalf("long output: cut %d, %.20q", x.OutputCut, x.Output)
	}
}

// TestClaudeBashTitle: a Bash call as Claude's adapter reports it (opened
// as "Terminal", the command named in later updates, the output fenced
// with four backticks and followed by the cwd trailer) reads as its last
// title, and session.tool_output gives its output without fence and
// trailer; an unknown call is not found.
func TestClaudeBashTitle(t *testing.T) {
	e := factsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "CLAUDEBASH"}, nil)
	e.waitSummary("web", "listed")
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var call *attention.Entry
	for i, x := range tr.Entries {
		if x.Kind == attention.KindToolCall && x.ToolCallID == "toolu_bash1" {
			call = &tr.Entries[i]
		}
	}
	if call == nil || call.Text != "git ls-files | head" || call.ToolStatus != "completed" || call.Output != "" || !call.HasOutput {
		t.Fatalf("the call's entry: %+v", call)
	}
	var out api.SessionToolOutputResult
	e.must(api.MSessionToolOutput, api.SessionToolOutputParams{Target: api.Target{Workspace: "web"}, ToolCallID: "toolu_bash1"}, &out)
	if out.Output != "a.md\n```\nb.md" || out.OutputCut != 0 {
		t.Fatalf("tool output: %+v", out)
	}
	var ae *api.Error
	if err := e.call(api.MSessionToolOutput, api.SessionToolOutputParams{Target: api.Target{Workspace: "web"}, ToolCallID: "toolu_none"}, nil); !errors.As(err, &ae) || ae.Code != api.CodeNotFound {
		t.Fatalf("unknown call: %v", err)
	}
}

// TestCommandFacts: five Bash calls in a row (CMDRUNS) come with their
// command facts in session.transcript: the command apart from the cd the
// model put in front (a folder inside the workspace relative, one outside
// absolute), the exit status of the one that failed, and when each ran;
// the live events of the calls carry the same facts, so a UI that appends
// them live shows the command, folder, exit status and times without a
// reload; the same after a restart, which rebuilds them from the log.
func TestCommandFacts(t *testing.T) {
	e := factsEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web"}, &s)
	e.waitState("web", attention.AwaitingInput)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "CMDRUNS"}, nil)
	e.waitSummary("web", "ran 5")
	// The live events of the calls carry the same command facts as the
	// transcript, so a UI that appends them live shows the command, folder,
	// exit status and times without a reload.
	last := map[string]supervisor.SessionEventData{} // the latest event of each call that names its command
	timeout := time.After(10 * time.Second)
	for ended := 0; ended < 5; {
		select {
		case m := <-c.Events:
			var d supervisor.SessionEventData
			if m.Type != bus.SessionEvent || decode(m.Data, &d) != nil || d.Command == "" {
				continue
			}
			if d.Kind != attention.KindToolCall && d.Kind != attention.KindToolUpdate {
				t.Fatalf("command facts on a %s event: %+v", d.Kind, d)
			}
			if d.EndedTS > 0 && last[d.ToolCallID].EndedTS == 0 {
				ended++
			}
			last[d.ToolCallID] = d
		case <-timeout:
			t.Fatalf("live events: %+v", last)
		}
	}
	type facts struct {
		command, cwd string
		exit         *int
		status       string
	}
	two := 2
	want := map[string]facts{
		"toolu_cmd1": {"ls", "", nil, "completed"},
		"toolu_cmd2": {"ls", "sub", nil, "completed"},
		"toolu_cmd3": {"make test", "", &two, "failed"},
		"toolu_cmd4": {"echo hi", "", nil, "completed"},
		"toolu_cmd5": {"pwd", "/tmp", nil, "completed"},
	}
	for id, w := range want {
		d := last[id]
		if d.Command != w.command || d.Cwd != w.cwd || !reflect.DeepEqual(d.ExitCode, w.exit) {
			t.Errorf("%s: %+v", id, d)
		}
		if d.StartedTS == 0 || d.EndedTS < d.StartedTS {
			t.Errorf("%s ran from %d to %d", id, d.StartedTS, d.EndedTS)
		}
	}
	check := func(when string) {
		t.Helper()
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
		seen := 0
		for _, x := range tr.Entries {
			w, ok := want[x.ToolCallID]
			if x.Kind != attention.KindToolCall || !ok {
				continue
			}
			seen++
			if x.Command != w.command || x.Cwd != w.cwd || !reflect.DeepEqual(x.ExitCode, w.exit) || x.ToolStatus != w.status {
				t.Errorf("%s: %s: %+v", when, x.ToolCallID, x)
			}
			if x.StartedTS == 0 || x.EndedTS < x.StartedTS {
				t.Errorf("%s: %s ran from %d to %d", when, x.ToolCallID, x.StartedTS, x.EndedTS)
			}
		}
		if seen != len(want) {
			t.Fatalf("%s: %d of %d calls in %+v", when, seen, len(want), tr.Entries)
		}
	}
	check("live")
	e.killDaemon()
	e.startDaemon()
	check("after a restart")
}

// TestPlanMarkdown: Claude's plan mode leaves its plan as markdown (the
// switch_mode request's rawInput.plan, then a markdown plan_update):
// Session.plan_markdown and the session.plan event carry it, across a
// restart; a later turn's checklist replaces it. A markdown plan is an
// entry of the transcript, one per turn, before the request that carried
// it (they share a seq), and a live event of kind plan with the turn it
// came in; a plan of a later turn (Antigravity's plan file) is another
// entry, and the transcript after a restart has the same entries.
// Session.last_plan keeps the newest markdown plan whatever clears the
// plan line: Claude's (a switch_mode request with the plan, its answer)
// outlives a later turn's checklist and a daemon restart, and Antigravity's
// plan file (a write of implementation_plan.md, no request) replaces it as
// a newer plan, revised in place by the next write.
func TestPlanMarkdown(t *testing.T) {
	e := factsEnv(t)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web"}, &s)
	e.waitState("web", attention.AwaitingInput)
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	defer func() { c.Close() }()
	const plan = "# Write hi.txt\n\n1. Write hi.txt with one line.\n2. Check that it reads hi."
	last := func() *store.LastPlan { return e.session("web").LastPlan }
	if last() != nil {
		t.Fatalf("a plan before any: %+v", last())
	}
	prompt := func(text string) {
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: text}, nil)
	}
	plans := func() (plans []attention.Entry, permSeq int64, planBeforePerm bool) {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
		for _, en := range tr.Entries {
			switch en.Kind {
			case attention.KindPlan:
				plans = append(plans, en)
			case attention.KindPermission:
				permSeq = en.Seq
				planBeforePerm = len(plans) == 1 && plans[0].Seq == en.Seq
			}
		}
		return
	}

	// Claude asks to leave plan mode with the plan; the approval names the
	// plan, never the request's JSON (issue #8).
	prompt("PLANEXIT")
	a := e.waitApproval("web")
	if a.Detail != "Write hi.txt · 4 lines" {
		t.Fatalf("the approval's detail: %q", a.Detail)
	}
	// Live: the plan event before its request (they share a seq), and the
	// session.plan event with the markdown plan and the last plan.
	var ev []supervisor.SessionEventData // plan and permission events, in order
	var sp supervisor.SessionPlan
	timeout := time.After(5 * time.Second)
	for len(ev) < 2 || sp.PlanMarkdown != plan || sp.LastPlan == nil || sp.LastPlan.Markdown != plan {
		select {
		case m := <-c.Events:
			switch m.Type {
			case bus.SessionEvent:
				var d supervisor.SessionEventData
				if decode(m.Data, &d) == nil && (d.Kind == attention.KindPlan && d.Text != "" || d.Kind == attention.KindPermission) {
					ev = append(ev, d)
				}
			case bus.SessionPlan:
				var p supervisor.SessionPlan
				if decode(m.Data, &p) == nil {
					sp = p
				}
			}
		case <-timeout:
			t.Fatalf("live events: %+v, session.plan %+v", ev, sp)
		}
	}
	if ev[0].Kind != attention.KindPlan || ev[0].Text != plan || ev[0].Turn == 0 || ev[1].Kind != attention.KindPermission || ev[0].Seq != ev[1].Seq {
		t.Fatalf("plan event before its request: %+v", ev)
	}
	turn := ev[0].Turn
	got, permSeq, before := plans()
	if len(got) != 1 || got[0].Text != plan || !before || got[0].Seq != permSeq {
		t.Fatalf("transcript: plans %+v, request at %d, plan before it: %v", got, permSeq, before)
	}
	if x := last(); x == nil || x.Markdown != plan || x.Decided != nil || x.At == 0 || x.Turn == 0 {
		t.Fatalf("asked: %+v", x)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.waitSummary("web", "plan approved: default")
	// The markdown update after the answer repeats the plan: still one entry.
	if got, _, _ := plans(); len(got) != 1 {
		t.Fatalf("after the answer: %+v", got)
	}
	e.eventually(5*time.Second, "the answer to the plan", func() bool {
		x := last()
		return x != nil && x.Decided != nil && x.Decided.Kind == "allow_once" && x.Decided.Name == "Yes, manually approve edits" && x.Decided.At >= x.At
	})
	e.eventually(5*time.Second, "the markdown plan in the session", func() bool { return e.session("web").PlanMarkdown == plan })
	askedAt := last().At

	// A restart rebuilds the markdown plan from the log.
	e.killDaemon()
	e.startDaemon()
	if got := e.session("web").PlanMarkdown; got != plan {
		t.Fatalf("after a restart: %q", got)
	}

	// A later turn's checklist clears the plan line, not the last plan; a
	// restart rebuilds the last plan from the log.
	prompt("PLAN:2")
	e.waitSummary("web", "planned 2")
	e.eventually(5*time.Second, "the checklist in the plan line's place", func() bool {
		x := e.session("web")
		return x.PlanMarkdown == "" && len(x.Plan) == 2
	})
	e.killDaemon()
	e.startDaemon()
	if x := last(); x == nil || x.Markdown != plan || x.At != askedAt || x.Turn != turn || x.Decided == nil {
		t.Fatalf("last plan after a restart: %+v", x)
	}

	// Antigravity: the written plan file is a newer plan; its revision
	// replaces it, with no answer to wait for. The subscription died with
	// the daemon, so dial again.
	c.Close()
	c, err = api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	prompt("PLANFILE:1")
	e.waitSummary("web", "Review it with `/artifact` and reply to approve.")
	e.eventually(5*time.Second, "the plan file as the last plan", func() bool {
		x := last()
		return x != nil && x.Markdown != plan && strings.Contains(x.Markdown, "Revision 1.") && x.Decided == nil && x.Turn > turn &&
			strings.HasSuffix(x.Path, "/brain/"+e.session("web").ACPSessionID+"/implementation_plan.md") && e.session("web").PlanMarkdown == x.Markdown
	})
	path := last().Path
	e.eventually(5*time.Second, "a second plan entry", func() bool { got, _, _ := plans(); return len(got) == 2 })
	// The live plan event of the second turn, then a restart folds the same
	// entries from the log.
	found := false
	for !found {
		select {
		case m := <-c.Events:
			var d supervisor.SessionEventData
			if m.Type == bus.SessionEvent && decode(m.Data, &d) == nil && d.Kind == attention.KindPlan && d.Text != "" && d.Turn != turn {
				if !strings.Contains(d.Text, "Revision 1.") {
					t.Fatalf("second plan event: %+v", d)
				}
				e.killDaemon()
				e.startDaemon()
				got, _, _ := plans()
				if len(got) != 2 || got[0].Text != plan || !strings.Contains(got[1].Text, "Revision 1.") {
					t.Fatalf("after a restart: %+v", got)
				}
				found = true
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no live plan event of the second turn")
		}
	}

	prompt("PLANFILE:2")
	e.eventually(5*time.Second, "the revised plan file", func() bool {
		x := last()
		return x != nil && strings.Contains(x.Markdown, "Revision 2.") && x.Path == path
	})
}

// TestSubagentPolicy: a subagent's request from its own child session
// goes through the project's rules like the agent's: an allow rule answers
// it, the approval names the subagent, and the subagent goes on to its end.
func TestSubagentPolicy(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.policy]]
name   = "edits"
kind   = "edit"
action = "allow"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "SUBAGENT PERMIT"}, nil)
	e.waitSummary("web", "subagent done")
	var all []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{All: true}, &all)
	if len(all) != 1 || all[0].Subagent != "Survey files" || all[0].DecidedBy != "policy" || all[0].Decision != "allow_once" {
		t.Fatalf("approvals: %+v", all)
	}
	e.eventually(5*time.Second, "the subagent done", func() bool {
		var sa api.SessionSubagentsResult
		e.must(api.MSessionSubagents, api.Target{Workspace: "web"}, &sa)
		return len(sa.Subagents) == 1 && sa.Subagents[0].Status == attention.SubagentDone && sa.Subagents[0].Waiting == ""
	})
}
