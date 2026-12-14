//go:build live

package live

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
)

// TestOpenCodeAsks (hand test, OpenCode: under approvals=ask the session
// asks before edit, bash, webfetch and MCP tools, sulky's own included;
// rawOutput.output reaches the transcript). The web fetch is denied, so
// nothing leaves the machine.
func TestOpenCodeAsks(t *testing.T) { openCodeAsks(t, newLive(t, "opencode", opts{})) }

// openCodeAsks is TestOpenCodeAsks's body, for the variants that run it on
// another binary or beside the service.
func openCodeAsks(t *testing.T, e *liveEnv) {
	t.Helper()
	t.Logf("OpenCode: %s", e.harnessVersion("opencode"))
	kindOf := func(a store.Approval) string { return a.ToolKind + " " + a.Title }

	s := e.start("", "Create a file named a.txt containing the word a, with your write tool. Do nothing else.")
	a := e.waitApproval(s.ID, nil)
	t.Logf("write asked: %s", kindOf(a))
	e.decide(a, "allow_once")
	e.answerAll(s.ID)
	if _, err := os.Stat(filepath.Join(e.repo, "a.txt")); err != nil {
		t.Fatalf("a.txt: %v", err)
	}

	e.prompt(s.ID, "Run this shell command with your bash tool: echo LIVE-OUT-42. Do nothing else.")
	a = e.waitApproval(s.ID, func(a store.Approval) bool { return a.ToolKind == "execute" || strings.Contains(a.Title, "echo") })
	e.decide(a, "allow_once")
	e.answerAll(s.ID)
	if !strings.Contains(outputs(e, s.ID), "LIVE-OUT-42") {
		t.Fatal("the shell command's output is not in the transcript")
	}

	e.prompt(s.ID, "Fetch https://example.com with your webfetch tool and tell me its title.")
	a = e.waitApproval(s.ID, func(a store.Approval) bool { return strings.Contains(a.Title+a.Detail, "example.com") })
	t.Logf("fetch asked: %s", kindOf(a))
	e.decide(a, "reject_once")
	e.waitTurn(s.ID)

	e.prompt(s.ID, "Call the pr_status tool of the MCP server named sulky once, then tell me in one line what it said.")
	a = e.waitApproval(s.ID, func(a store.Approval) bool { return strings.Contains(a.Title+a.Detail, "sulky") })
	t.Logf("sulky's tool asked: %s", kindOf(a))
	e.decide(a, "allow_once")
	e.answerAll(s.ID)
}

// outputs is the tool output of every entry of the session's transcript.
func outputs(e *liveEnv, id string) string {
	e.t.Helper()
	var r api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: id}, Limit: 500, Output: true}, &r)
	var b strings.Builder
	for _, en := range r.Entries {
		b.WriteString(en.Output + "\n")
	}
	return b.String()
}

// TestOpenCodeOwnAskEnv (hand test, OpenCode: an ask_env of one's own
// leaves out the MCP rule and sulky warns): project check says so for a
// project with an MCP server of its own.
func TestOpenCodeOwnAskEnv(t *testing.T) {
	e := newLive(t, "opencode", opts{more: "\n[[project.p.mcp]]\nname = \"docs\"\ncommand = [\"true\"]\n\n[harness.opencode]\nask_env = { OPENCODE_CONFIG_CONTENT = '{\"permission\":{\"edit\":\"ask\",\"bash\":\"ask\"}}' }\n"})
	var fs []harness.Finding
	e.must(api.MProjectCheck, api.WorkspaceRef{Workspace: project}, &fs)
	for _, f := range fs {
		if f.Level == "warn" && strings.Contains(f.Message, "MCP") {
			return
		}
	}
	t.Fatalf("no MCP warning: %+v", fs)
}

// TestOpenCodePlannerProbesClaude (hand test, Claude: the probe of its
// models before its first session leaves no empty session in
// ~/.claude/projects): an OpenCode planner proposes a Claude workspace
// with a model while Claude never ran here, so the daemon probes Claude
// to check the model. The proposal is declined afterwards.
func TestOpenCodePlannerProbesClaude(t *testing.T) {
	e := newLive(t, "opencode", opts{})
	e.needHarness("claude")
	s := e.start("", `Call the start_workspace tool of the MCP server named sulky exactly once with harness "claude", model "haiku", `+
		`name "child" and prompt "Reply with the single word ok.". Then end your turn.`)
	var kids api.WorkspaceChildrenResult
	e.eventually(turnTimeout, "the proposal", func() bool {
		var aps []store.Approval
		_ = e.call(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
		for _, a := range aps {
			e.decide(a, "allow_once")
		}
		_ = e.call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: s.ID}, &kids)
		return len(kids.Proposals) == 1
	})
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	probed := false
	for _, h := range hs {
		probed = probed || h.Name == "claude" && len(h.Options) > 0
	}
	if !probed {
		t.Fatal("Claude was not probed: harness.list has no options for it")
	}
	home, _ := os.UserHomeDir()
	dirs, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*"+filepath.Base(e.layout.Home)+"-run-probe-*"))
	for _, d := range dirs {
		if logs, _ := filepath.Glob(filepath.Join(d, "*.jsonl")); len(logs) > 0 {
			t.Errorf("the probe left a session in Claude's history: %v", logs)
		}
	}
	e.must(api.MInboxAcknowledge, api.InboxEntryParams{Entry: "wsproposal:" + kids.Proposals[0].ID}, nil)
	e.waitTurn(s.ID)
	if st := e.session(s.ID).State; st == attention.Error {
		t.Fatalf("the planner failed: %s", e.session(s.ID).LastError)
	}
}

// TestOpenCodeCodeModeSulky (hand test, OpenCode: Code Mode wording): one
// execute whose code calls two of sulky's tools is read as both, the
// second in SulkyCall.more. Should the model split them into two
// executes, each is still worded; the test says which it saw.
func TestOpenCodeCodeModeSulky(t *testing.T) {
	e := newLive(t, "opencode", opts{})
	s := e.start("", "Use your execute tool exactly once. In that one piece of code, call tools.sulky.pr_status({}) and then tools.sulky.harnesses({}), and return both results. Then reply with the single word done.")
	e.answerAll(s.ID) // both tools only read
	var worded []string
	more := false
	for _, en := range e.transcript(s.ID, "").Entries {
		if en.Sulky == nil {
			continue
		}
		worded = append(worded, en.Sulky.Tool)
		for _, m := range en.Sulky.More {
			worded = append(worded, m.Tool)
			more = true
		}
	}
	t.Logf("sulky calls worded: %v (several in one execute: %v)", worded, more)
	if !slices.Contains(worded, attention.ToolPRStatus) || !slices.Contains(worded, attention.ToolHarnesses) {
		t.Fatalf("not both of sulky's calls are read: %v", worded)
	}
}
