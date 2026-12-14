//go:build live

package live

import (
	"os"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

const pingSulky = "Call the pr_status tool of the MCP server named sulky once, then tell me in one line what it said."

// TestCodexMCPAsks (hand test, Codex: MCP tools under read-only): with
// approvals = "ask" Codex runs in read-only and asks before sulky's own
// tool; the approval names the tool, and once allowed the call is worded
// as sulky's.
func TestCodexMCPAsks(t *testing.T) {
	e := newLive(t, "codex", opts{})
	s := e.start("", pingSulky)
	a := e.waitApproval(s.ID, func(a store.Approval) bool { return strings.Contains(a.Title+a.Detail, "pr_status") })
	e.decide(a, "allow_once")
	e.answerAll(s.ID)
	for _, en := range e.transcript(s.ID, "").Entries {
		if en.Sulky != nil && en.Sulky.Tool == attention.ToolPRStatus {
			return
		}
	}
	t.Fatal("no call of sulky's pr_status in the transcript")
}

// TestCodexGuardianReview (hand test, Codex: the agent mode's reviewer):
// under sulky's auto stop Codex's own reviewer decides on sulky's tool,
// no request reaches sulky, and the transcript shows the review as a
// decision of the agent's reviewer (docs/spikes/codex.md).
func TestCodexGuardianReview(t *testing.T) {
	e := newLive(t, "codex", opts{harness: true})
	s := e.startWith(api.SessionStartParams{Stop: "auto", Prompt: pingSulky})
	if asked := e.answerAll(s.ID); len(asked) > 0 {
		t.Logf("Codex asked under auto: %v", asked)
	}
	tr := e.transcript(s.ID, "")
	for _, en := range tr.Entries {
		if en.Kind == attention.KindDecision && en.DecidedBy == attention.DecidedByReviewer {
			t.Logf("the reviewer: %q (risk %q)", en.Text, en.Rule)
			if !strings.Contains(en.Text, "pr_status") {
				t.Errorf("the review names no tool: %q", en.Text)
			}
			return
		}
	}
	var seen []string
	for _, en := range tr.Entries {
		if en.Kind == attention.KindToolCall || en.Kind == attention.KindDecision {
			seen = append(seen, en.Kind+" "+en.ToolKind+" "+en.ToolCallID+" "+en.Text)
		}
	}
	t.Fatalf("no decision of the agent's reviewer; calls:\n%s", strings.Join(seen, "\n"))
}

// TestCodexTerminalOutput (hand test, Codex: a shell command's output): the
// output Codex reports in terminal_output reaches the transcript.
func TestCodexTerminalOutput(t *testing.T) {
	e := newLive(t, "codex", opts{})
	s := e.start("", "Run the shell command `echo sulky-live-out` once and reply with the single word done.")
	e.answerAll(s.ID)
	var r api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: s.ID}, Limit: 500, Output: true}, &r)
	var calls []string
	for _, en := range r.Entries {
		if strings.Contains(en.Output, "sulky-live-out") {
			return
		}
		if en.Kind == attention.KindToolCall || en.Kind == attention.KindPermission || en.Kind == attention.KindDecision || en.Kind == attention.KindMessage {
			calls = append(calls, en.Kind+" "+en.ToolKind+" "+en.ToolStatus+" "+strings.ReplaceAll(en.Text, "\n", " ")+" | out: "+strings.ReplaceAll(en.Output, "\n", " "))
		}
	}
	// Where Codex put it: the log's frames that name the command.
	raw, _ := os.ReadFile(e.layout.Events(s.ID))
	var frames []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.Contains(l, "sulky-live-out") || strings.Contains(l, "terminal") {
			frames = append(frames, l)
		}
	}
	t.Fatalf("the command's output is not in the transcript:\n%s\nframes:\n%s", strings.Join(calls, "\n"), strings.Join(frames, "\n"))
}

// TestCodexOwnConfigSulky (hand test, Codex: one's own CODEX_CONFIG with a
// server named sulky): sulky overwrites that server with its own and says
// so at start.
func TestCodexOwnConfigSulky(t *testing.T) {
	e := newLive(t, "codex", opts{more: "\n[harness.codex]\nenv = { CODEX_CONFIG = '{\"mcp_servers\":{\"sulky\":{\"command\":\"true\"}}}' }\n"})
	s := e.start("", "Reply with the single word ok.")
	if !strings.Contains(strings.Join(s.Warnings, "\n"), "sulky") {
		t.Fatalf("start warnings: %q", s.Warnings)
	}
	e.waitTurn(s.ID)
}

// TestCodexWorkspaceWriteMCPAsks (hand test, Codex: a session under
// workspace-write asks for MCP tools, sulky's own included): the project's
// mode is workspace-write and the harness keeps its own approvals, so
// whether the request comes is Codex's doing. It must ask before sulky's
// pr_status, name the tool, and the call is then worded as sulky's.
func TestCodexWorkspaceWriteMCPAsks(t *testing.T) {
	e := newLive(t, "codex", opts{harness: true, project: `mode = "workspace-write"`})
	s := e.start("", pingSulky)
	if m := e.session(s.ID).Mode; m != "workspace-write" {
		t.Logf("the session's mode is %q, not workspace-write", m)
	}
	a, asked := e.waitApprovalOrEnd(s.ID, func(a store.Approval) bool { return strings.Contains(a.Title+a.Detail, "pr_status") })
	if !asked {
		t.Fatalf("Codex under workspace-write ran sulky's pr_status without asking (mode %q): ask_mode = \"read-only\" is then the only mode that asks, and the spike note must say so", e.session(s.ID).Mode)
	}
	e.decide(a, "allow_once")
	e.answerAll(s.ID)
	for _, en := range e.transcript(s.ID, "").Entries {
		if en.Sulky != nil && en.Sulky.Tool == attention.ToolPRStatus {
			return
		}
	}
	t.Fatal("no call of sulky's pr_status in the transcript")
}

// TestCodexLongWait (hand test, Codex: sulky's server through CODEX_CONFIG,
// a wait over 300 s survives with tool_timeout_sec 600; LIVE_LONG=1, about
// 6 minutes, and the model talks meanwhile, so a few thousand tokens): the
// planner starts a child whose agent hangs (the fake agent) and calls sulky's
// wait with 330 s. Codex's own limit for an MCP call is 300 s unless the
// server's config says otherwise, so a call that completes after 330 s
// shows sulky's CODEX_CONFIG reached it.
func TestCodexLongWait(t *testing.T) {
	needLong(t)
	const timeoutS = 330
	e := newLive(t, "codex", longWaitConfig("codex", 0, ""))
	t.Logf("Codex: %s", e.harnessVersion("codex"))
	s := e.start("", `Call sulky's start_workspace tool exactly once with harness "fake", name "idle" and prompt "HANG". `+
		`Then call sulky's wait tool exactly once with timeout_s 330. When it returns, reply with the single word done. Never call wait a second time.`)
	call, status, held := e.holdWait(s.ID, timeoutS)
	e.checkHeld(s.ID, call, status, held, timeoutS)
	if !strings.HasPrefix(call.Result, "Nothing changed") {
		t.Fatalf("the wait's result: %q", call.Result)
	}
}
