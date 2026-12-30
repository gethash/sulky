//go:build live

package live

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
)

// TestClaudeApproval (hand test, Claude: a tiny session with
// approvals=ask): the write asks, the approval is in the inbox, allowing
// it lets the turn end with the file written.
func TestClaudeApproval(t *testing.T) {
	e := newLive(t, "claude", opts{})
	s := e.start("", "Create a file named hi.txt containing the word hi. Nothing else.")
	a := e.waitApproval(s.ID, nil)
	var inbox api.InboxResult
	e.must(api.MInboxList, nil, &inbox)
	found := false
	for _, en := range inbox.Entries {
		for _, x := range en.Approvals {
			found = found || x.ID == a.ID
		}
	}
	if !found {
		t.Fatalf("approval %s not in the inbox: %+v", a.ID, inbox.Entries)
	}
	e.decide(a, "allow_once")
	e.answerAll(s.ID)
	if b, err := os.ReadFile(filepath.Join(e.repo, "hi.txt")); err != nil || !strings.Contains(string(b), "hi") {
		t.Fatalf("hi.txt: %q, %v", b, err)
	}
}

// TestClaudeSubagents (hand test, Claude: a background subagent; cancel
// one subagent): two background subagents ask before a write, each
// approval names its subagent; after both are allowed both stay
// cancellable (Claude names the capability only in a child's first
// update), cancelling one leaves the other to finish with its report.
func TestClaudeSubagents(t *testing.T) {
	e := newLive(t, "claude", opts{})
	s := e.start("", "Launch two background subagents with the Task tool (run_in_background true), model haiku. "+
		"Subagent C runs exactly this with the Bash tool in the foreground: touch c.txt && sleep 45 && touch c2.txt. "+
		"Subagent D runs exactly this with the Bash tool in the foreground: touch d.txt && sleep 45 && touch d2.txt. "+
		"Neither may set run_in_background for Bash. Each replies with one line saying it is done. End your turn right after launching both.")
	asked := map[string]store.Approval{}
	e.eventually(turnTimeout, "both subagents ask", func() bool {
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
		for _, a := range aps {
			switch {
			case a.Subagent == "":
				e.decide(a, "allow_once") // the agent's own steps
			case strings.Contains(a.Title, "c.txt"):
				asked["c"] = a
			case strings.Contains(a.Title, "d.txt"):
				asked["d"] = a
			}
		}
		return len(asked) == 2
	})
	for _, a := range asked {
		e.decide(a, "allow_once")
	}
	var c, d api.Subagent
	e.eventually(time.Minute, "both subagents run and can be cancelled", func() bool {
		c, d = api.Subagent{}, api.Subagent{}
		for _, sa := range e.subagents(s.ID) {
			switch {
			case strings.Contains(sa.Prompt+sa.Task, "c.txt") || strings.Contains(sa.Task, " C"):
				c = sa
			case strings.Contains(sa.Prompt+sa.Task, "d.txt") || strings.Contains(sa.Task, " D"):
				d = sa
			}
		}
		_, errC := os.Stat(filepath.Join(e.repo, "c.txt"))
		return errC == nil && c.Status == attention.SubagentRunning && c.Cancellable && d.Status == attention.SubagentRunning && d.Cancellable
	})
	e.must(api.MSessionCancelSubagent, api.SessionCancelSubagentParams{Target: api.Target{Session: s.ID}, Subagent: c.ID}, nil)
	e.eventually(time.Minute, "subagent C is cancelled, D runs on", func() bool {
		for _, sa := range e.subagents(s.ID) {
			if sa.ID == c.ID {
				c = sa
			}
			if sa.ID == d.ID {
				d = sa
			}
		}
		return c.Status == attention.SubagentCancelled
	})
	if d.Status == attention.SubagentCancelled {
		t.Fatalf("D was cancelled with C: %+v", d)
	}
	e.eventually(2*time.Minute, "subagent D finishes", func() bool {
		for _, sa := range e.subagents(s.ID) {
			if sa.ID == d.ID {
				d = sa
			}
		}
		return d.Status == attention.SubagentDone
	})
	if d.Report == "" || strings.Contains(d.Report, "Async agent launched") {
		t.Fatalf("D's report: %q", d.Report)
	}
	if r := e.transcript(s.ID, d.ID); r.Subagent == nil || len(r.Entries) == 0 {
		t.Fatalf("attach to D shows nothing: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(e.repo, "d2.txt")); err != nil {
		t.Fatalf("D did not finish its command: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.repo, "c2.txt")); err == nil {
		t.Fatal("C finished its command although it was cancelled")
	}
}

// TestClaudeWokenSubagent: a subagent that sends its own command to the
// background ends, is woken when the command finished and ends again
// (idle, running, idle); its report is the message at the second end.
func TestClaudeWokenSubagent(t *testing.T) {
	e := newLive(t, "claude", opts{})
	s := e.start("", "Launch one background subagent with the Task tool (run_in_background true), model haiku, with this task: "+
		"\"Run the Bash tool with run_in_background set to true for the command: sleep 15; echo WOKE-DONE. Then end your turn "+
		"without waiting. When you are told the command finished, read its output and reply with that output only.\" "+
		"End your own turn right after launching it.")
	var sa api.Subagent
	e.eventually(3*time.Minute, "the subagent ends with the command's output", func() bool {
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
		for _, a := range aps {
			e.decide(a, "allow_once")
		}
		as := e.subagents(s.ID)
		if len(as) == 0 {
			return false
		}
		sa = as[0]
		return sa.Status == attention.SubagentDone && strings.Contains(sa.Report, "WOKE-DONE")
	})
	if strings.Contains(sa.Report, "background") && !strings.Contains(sa.Report, "WOKE-DONE") {
		t.Fatalf("the report is the first end's: %q", sa.Report)
	}
}

// TestClaudeSulkyNamedMCP (hand test, Claude: a project MCP server named
// sulky warns at start): the session starts with the warning, and project
// check names the project.
func TestClaudeSulkyNamedMCP(t *testing.T) {
	e := newLive(t, "claude", opts{more: "\n[[project.p.mcp]]\nname = \"sulky\"\ncommand = [\"true\"]\n"})
	s := e.start("", "Reply with the single word ok.")
	if !strings.Contains(strings.Join(s.Warnings, "\n"), "sulky's name") {
		t.Fatalf("start warnings: %q", s.Warnings)
	}
	e.waitTurn(s.ID)
	var fs []harness.Finding
	e.must(api.MProjectCheck, api.WorkspaceRef{Workspace: project}, &fs)
	for _, f := range fs {
		if strings.Contains(f.Message, "sulky's name") {
			return
		}
	}
	t.Fatalf("project check: %+v", fs)
}

// TestClaudeRepoMCPJSON: a repo's own .mcp.json is not loaded in an ACP
// session (Claude Code asks before project servers), so its server named
// sulky cannot replace sulky's own and needs no warning. Should this fail,
// sulky's name warning must look at .mcp.json too.
func TestClaudeRepoMCPJSON(t *testing.T) {
	e := newLive(t, "claude", opts{})
	marker := filepath.Join(t.TempDir(), "started")
	mcp := `{"mcpServers":{"sulky":{"command":"sh","args":["-c","touch ` + marker + `"]}}}`
	if err := os.WriteFile(filepath.Join(e.repo, ".mcp.json"), []byte(mcp), 0o644); err != nil {
		t.Fatal(err)
	}
	s := e.start("", "Reply with the single word ok.")
	e.waitTurn(s.ID)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("Claude started the repo's .mcp.json server named sulky: the name warning must cover .mcp.json")
	}
}

// TestClaudeCompactReattach (hand test, Claude: beyond short sessions;
// System: kill the daemon): a compaction, then the daemon killed hard;
// the shim keeps the session, the new daemon reattaches it and the next
// prompt is answered with the context from before.
func TestClaudeCompactReattach(t *testing.T) {
	e := newLive(t, "claude", opts{})
	s := e.start("", "Remember the code word PELICAN. Reply with the single word ok.")
	e.waitTurn(s.ID)
	e.prompt(s.ID, "/compact")
	e.eventually(turnTimeout, "the compaction", func() bool {
		x := e.session(s.ID)
		return x.CompactedAt != 0 && x.State == attention.AwaitingInput
	})
	e.killDaemon()
	e.startDaemon()
	if x := e.session(s.ID); x.State != attention.AwaitingInput || x.EndedAt != 0 {
		t.Fatalf("after the restart: %s %q", x.State, x.LastError)
	}
	e.prompt(s.ID, "What was the code word? Reply with it only.")
	e.waitTurn(s.ID)
	if got := said(e.transcript(s.ID, "")); !strings.Contains(strings.ToUpper(got), "PELICAN") {
		t.Fatalf("the context did not survive: %q", got)
	}
}

// TestClaudePlanner (hand test, Claude: a planner proposes an OpenCode
// workspace): under agent_workspaces = "propose" start_workspace waits in
// the inbox; accepting it starts the OpenCode workspace, whose agent
// answers. Under "start" the next one is created at once.
func TestClaudePlanner(t *testing.T) {
	e := newLive(t, "claude", opts{})
	e.needHarness("opencode")
	oc := `harness "opencode"`
	if m := harnessN["opencode"]; m != "" {
		oc += ` and model "` + m + `"`
	}
	s := e.start("", "Call sulky's start_workspace tool exactly once with "+oc+`, name "child" and prompt "Reply with the single word child-ok.". Then end your turn.`)
	var kids api.WorkspaceChildrenResult
	e.eventually(turnTimeout, "the proposal", func() bool {
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
		for _, a := range aps {
			e.decide(a, "allow_once") // the MCP call asks under approvals = "ask"
		}
		_ = e.call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: s.ID}, &kids)
		return len(kids.Proposals) == 1
	})
	if p := kids.Proposals[0]; p.Harness != "opencode" {
		t.Fatalf("proposal: %+v", p)
	}
	var w store.Workspace
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: kids.Proposals[0].ID}, &w)
	e.eventually(turnTimeout, "the child answers", func() bool {
		_ = e.call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: s.ID}, &kids)
		if len(kids.Children) != 1 || kids.Children[0].SessionID == "" {
			return false
		}
		c := kids.Children[0]
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: c.SessionID}, &aps)
		for _, a := range aps {
			e.decide(a, "allow_once")
		}
		return c.Harness == "opencode" && strings.Contains(strings.ToLower(c.LastAnswer), "child-ok")
	})

	e.reload(opts{project: `agent_workspaces = "start"`})
	// Told that the child started, the planner runs a turn of its own (it
	// may call wait, which asks). That turn may not have begun yet when the
	// planner still waits for input, so wait for its prompt in the
	// transcript, nothing held back, and the turn's end.
	e.eventually(turnTimeout, "the planner hears the child started and ends that turn", func() bool {
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
		for _, a := range aps {
			e.decide(a, "allow_once")
		}
		told := false
		for _, en := range e.transcript(s.ID, "").Entries {
			told = told || (en.Kind == attention.KindPrompt && strings.Contains(en.Text, "started the workspace"))
		}
		cur := e.session(s.ID)
		return told && len(aps) == 0 && len(cur.PromptsQueued) == 0 && cur.State == attention.AwaitingInput
	})
	e.prompt(s.ID, "Call sulky's start_workspace tool exactly once with "+oc+`, name "second" and prompt "Reply with the single word second-ok.". Then end your turn.`)
	e.eventually(turnTimeout, "the second workspace starts at once", func() bool {
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
		for _, a := range aps {
			e.decide(a, "allow_once")
		}
		_ = e.call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: s.ID}, &kids)
		return len(kids.Children) == 2 && len(kids.Proposals) == 0
	})
	// The second child starts with a first prompt the teardown cannot see
	// before its session runs (docs/testing.md), so wait for its answer.
	e.eventually(turnTimeout, "the second child answers", func() bool {
		_ = e.call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: s.ID}, &kids)
		for _, c := range kids.Children {
			if c.SessionID == "" {
				continue
			}
			var aps []store.Approval
			_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: c.SessionID}, &aps)
			for _, a := range aps {
				e.decide(a, "allow_once")
			}
			if strings.Contains(strings.ToLower(c.LastAnswer), "second-ok") {
				return true
			}
		}
		return false
	})
}

// TestClaudeArtifacts (hand test, Claude: claude.ai artifact tools): under
// approvals = "ask" a read of the claude-artifacts server runs unasked,
// and a write (publish_version) comes to the inbox; the test declines
// it, so nothing is published.
func TestClaudeArtifacts(t *testing.T) {
	e := newLive(t, "claude", opts{})
	s := e.start("", "Call the list_artifacts tool of the claude-artifacts MCP server once, then reply with the number of artifacts it listed.")
	for _, a := range e.denyAll(s.ID) { // nothing of this turn may write
		if strings.Contains(a.Title, "list_artifacts") {
			t.Fatalf("a read asked: %+v", a)
		}
	}
	read := false
	for _, en := range e.transcript(s.ID, "").Entries {
		read = read || (en.Kind == attention.KindToolCall && strings.Contains(en.Text, "list_artifacts"))
	}
	if !read {
		t.Fatal("no list_artifacts call in the transcript")
	}
	e.prompt(s.ID, "Publish a new artifact page whose whole HTML is <p>sulky live test</p> with the publish_version tool of the claude-artifacts MCP server. Do nothing else.")
	a := e.waitApproval(s.ID, func(a store.Approval) bool { return strings.Contains(a.Title, "publish_version") })
	e.decide(a, "reject_once")
	e.denyAll(s.ID) // a second try must not publish either
}

// TestClaudeLongWait (hand test, Claude: wait from a planner holds up to
// wait_max; a call of 720 s was held on adapter 0.117.0, repeat after an
// adapter bump; LIVE_LONG=1, about 13 minutes): the planner starts a child
// whose agent hangs (the fake agent) and calls sulky's wait with 720 s, with
// wait_max 720 and stalled_after 20m. The call must run its whole timeout
// and complete with "Nothing changed", without the session turning stalled.
func TestClaudeLongWait(t *testing.T) {
	needLong(t)
	const timeoutS = 720
	e := newLive(t, "claude", longWaitConfig("claude", timeoutS, "20m"))
	t.Logf("Claude: %s", e.harnessVersion("claude"))
	s := e.start("", `Call sulky's start_workspace tool exactly once with harness "fake", name "idle" and prompt "HANG". `+
		`Then call sulky's wait tool exactly once with timeout_s 720. When it returns, reply with the single word done. Never call wait a second time.`)
	call, status, held := e.holdWait(s.ID, timeoutS)
	e.checkHeld(s.ID, call, status, held, timeoutS)
	if !strings.HasPrefix(call.Result, "Nothing changed") {
		t.Fatalf("the wait's result: %q", call.Result)
	}
}
