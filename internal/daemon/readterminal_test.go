package daemon_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
)

// TestReadTerminal: sulky's tool read_terminal lists the terminals of the
// session's own workspace and reads one as plain text (escape sequences
// dropped), through session.read_terminal; another workspace's terminal is
// not there for it, and lines are bounded.
func TestReadTerminal(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat"}, nil)
	e.waitState("web/feat", attention.AwaitingInput)
	sid := e.session("web/feat").ID

	var dev, other terminal.Info
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web/feat", Name: "dev",
		Command: `printf '\033[32mready\033[0m on :3000\r\n'; printf 'GET / 200\n'`}, &dev)
	e.must(api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web", Name: "secret", Command: "echo main-only; sleep 30"}, &other)
	defer e.must(api.MTerminalKill, api.TerminalID{ID: other.ID}, nil)
	e.eventually(10*time.Second, "the dev terminal ended", func() bool {
		var ts []terminal.Info
		e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "web/feat"}, &ts)
		return len(ts) == 1 && !ts[0].Running
	})

	var res api.SessionReadTerminalResult
	e.must(api.MSessionReadTerminal, api.SessionReadTerminalParams{Session: sid}, &res)
	if res.Workspace != "web/feat" || len(res.Terminals) != 1 || res.Terminals[0].Name != "dev" || res.Text != "" {
		t.Fatalf("list: %+v", res)
	}
	res = api.SessionReadTerminalResult{}
	e.must(api.MSessionReadTerminal, api.SessionReadTerminalParams{Session: sid, Name: "dev", Lines: 5}, &res)
	if res.Text != "ready on :3000\nGET / 200\n" || res.Lines != 2 || res.Truncated {
		t.Fatalf("read: %+v", res)
	}
	for _, q := range []api.SessionReadTerminalParams{
		{Session: sid, Name: "secret"},                                   // the main workspace's
		{Session: sid, Name: other.ID},                                   // not by id either
		{Session: sid, Name: "dev", Lines: api.MaxReadTerminalLines + 1}, // too many lines
		{Session: "nope", Name: "dev"},
	} {
		if err := e.call(api.MSessionReadTerminal, q, nil); err == nil {
			t.Errorf("read %+v", q)
		}
	}

	// Through the agent's tool.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/feat"}, Text: `MCPCALL:sulky.read_terminal {"name":"dev"}`}, nil)
	var reply string
	e.eventually(10*time.Second, "the tool's answer", func() bool {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/feat"}}, &tr)
		for _, x := range tr.Entries {
			if x.Kind == attention.KindMessage {
				reply = x.Text
			}
		}
		return strings.HasPrefix(reply, "mcp ")
	})
	if reply != "mcp ok: dev · exit 0 · last 2 lines\nready on :3000\nGET / 200" {
		t.Fatalf("tool answer: %q", reply)
	}
}
