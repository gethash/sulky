//go:build live

package live

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

// askColour makes the agent ask with its own question tool; every harness
// turns that into elicitation/create once sulky announces elicitation.form
// (docs/spikes, "Questions with choices").
const askColour = "Use your tool for asking the user a question (not plain text) to ask me which colour the button should be, " +
	"with exactly the choices red, green and blue. When I have answered, reply with only the colour I chose, in one word."

// TestClaudeQuestion, TestCodexQuestion, TestOpenCodeQuestion and
// TestAntigravityQuestion (hand test: a question card with a real
// harness): the question arrives as a question in the inbox, the answer
// by the option's value reaches the agent, and a skipped second question
// closes and lets the turn end.
func TestClaudeQuestion(t *testing.T)      { liveQuestion(t, "claude", "") }
func TestCodexQuestion(t *testing.T)       { liveQuestion(t, "codex", "plan") } // request_user_input only in plan mode
func TestOpenCodeQuestion(t *testing.T)    { liveQuestion(t, "opencode", "") }
func TestAntigravityQuestion(t *testing.T) { liveQuestion(t, "antigravity", "") }

func liveQuestion(t *testing.T, harness, stop string) {
	e := newLive(t, harness, opts{})
	s := e.startWith(api.SessionStartParams{Stop: stop, Prompt: askColour})
	q := e.waitQuestion(s.ID)
	f := q.Question.Fields[0]
	t.Logf("question %q: kind %s, options %+v, other %v", f.Question, f.Kind, f.Options, f.Other != nil)
	var green string
	for _, o := range f.Options {
		if strings.Contains(strings.ToLower(o.Label), "green") {
			green = o.Value
		}
	}
	if green == "" {
		t.Fatalf("no option green: %+v", f.Options)
	}
	var ans any = green
	if f.Kind == acp.FieldMulti {
		ans = []string{green}
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{f.ID: ans}}, nil)
	e.endTurn(s.ID)
	// The last thing the agent said, not all of it: the options name green
	// too when the agent repeats its question as text.
	last := ""
	for _, en := range e.transcript(s.ID, "").Entries {
		if os.Getenv("LIVE_DUMP") != "" {
			t.Logf("%s %s %q", en.Kind, en.ToolKind, en.Text)
		}
		if en.Kind == attention.KindMessage {
			last = en.Text
		}
	}
	if !strings.Contains(strings.ToLower(last), "green") {
		t.Fatalf("the agent did not hear the answer; its last words: %q", last)
	}
	t.Log("answered; now the question to skip")

	e.prompt(s.ID, askColour)
	q = e.waitQuestion(s.ID)
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "decline"}, nil)
	e.endTurn(s.ID)
	var aps []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{Session: s.ID}, &aps)
	for _, a := range aps {
		if a.ID == q.ID {
			t.Fatalf("the skipped question is still open: %+v", a)
		}
	}
}

// askEcho makes the agent call the echo server's ask tool once with the
// variant, so that mcpecho asks its client with MCP elicitation/create.
func askEcho(variant string) string {
	return `Call the tool "ask" of the MCP server "echo" exactly once, with variant "` + variant + `". Then reply with only the tool's result.`
}

// newEchoLive is a Claude daemon whose project has the repo's mcpecho as
// the MCP server "echo"; it returns the server's log file.
func newEchoLive(t *testing.T) (*liveEnv, string) {
	mcp := buildMCPEcho(t)
	log := filepath.Join(t.TempDir(), "mcp.log")
	return newLive(t, "claude", opts{more: fmt.Sprintf("\n[[project.p.mcp]]\nname = \"echo\"\ncommand = [%q]\nenv = { MCP_LOG = %q }\n", mcp, log)}), log
}

// waitLog waits until the MCP server's log has the line.
func (e *liveEnv) waitLog(log, line string) {
	e.t.Helper()
	e.eventually(turnTimeout, "mcpecho log: no "+line, func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), line)
	})
}

// TestClaudeMCPQuestion (issue #86, board 319): an MCP server's form reaches
// sulky as a question from "echo" with the server's message, and its
// answer reaches the server; a form with only a message is a yes/no whose
// accept carries no fields.
func TestClaudeMCPQuestion(t *testing.T) {
	e, log := newEchoLive(t)
	s := e.start("", askEcho("flat"))
	q := e.waitQuestion(s.ID)
	t.Logf("question: from %q server %q message %q fields %d", q.Question.From, q.Question.Server, q.Question.Message, len(q.Question.Fields))
	if q.Question.From != acp.QuestionFromMCP || q.Question.Server != "echo" || !strings.Contains(q.Question.Message, "mcpecho needs") {
		t.Fatalf("not echo's form: %+v", q.Question)
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{"region": "eu", "name": "Ada"}}, nil)
	e.waitLog(log, "answer ask flat result=")
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "accept") || !strings.Contains(string(b), `"eu"`) {
		t.Fatalf("echo did not get the answer: %s", b)
	}
	e.endTurn(s.ID)

	e.prompt(s.ID, askEcho("empty"))
	q = e.waitQuestion(s.ID)
	if !q.Question.Confirm || q.Question.Server != "echo" {
		t.Fatalf("not a yes/no from echo: %+v", q.Question)
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{}}, nil)
	e.waitLog(log, "answer ask empty result=")
	e.endTurn(s.ID)
}

// TestClaudeMCPURL (issue #86, board 319): an MCP server's page to open
// reaches sulky as a link from "echo"; accepting it (the person opened the
// page) lets the server finish with elicitation/complete, which the
// transcript says.
func TestClaudeMCPURL(t *testing.T) {
	e, log := newEchoLive(t)
	s := e.start("", askEcho("url"))
	q := e.waitQuestion(s.ID)
	l := q.Question.Link
	if l == nil || l.Host != "example.com" || q.Question.Server != "echo" {
		t.Fatalf("not echo's link: %+v", q.Question)
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{}}, nil)
	e.waitLog(log, "complete ask url")
	e.endTurn(s.ID)
	var waiting, done bool
	for _, en := range e.transcript(s.ID, "").Entries {
		waiting = waiting || strings.Contains(en.Text, "opened example.com, waiting for the page")
		done = done || strings.Contains(en.Text, "echo: the page is done")
	}
	if !waiting || !done {
		t.Fatalf("transcript: waiting %v, done %v: %q", waiting, done, said(e.transcript(s.ID, "")))
	}
}

// waitQuestion allows the session's other approvals until a question is
// open, and returns it.
func (e *liveEnv) waitQuestion(id string) store.Approval {
	e.t.Helper()
	var q store.Approval
	e.eventually(turnTimeout, id+": no question", func() bool {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: id}, &aps) != nil {
			return false
		}
		for _, a := range aps {
			if a.Question != nil {
				q = a
				return true
			}
			e.decide(a, "allow_once")
		}
		if s := e.session(id); s.State == attention.AwaitingInput || s.State == attention.Error {
			e.t.Fatalf("%s: the turn ended without a question: %s %q", id, s.State, said(e.transcript(id, "")))
		}
		return false
	})
	if q.ToolKind != attention.ToolKindQuestion || len(q.Question.Fields) == 0 {
		e.t.Fatalf("question: %+v", q)
	}
	return q
}

// endTurn lets the session's turn end: it allows every approval and skips
// every further question (Codex in plan mode may ask a follow-up, which an
// approval's decision cannot answer).
func (e *liveEnv) endTurn(id string) {
	e.t.Helper()
	e.eventually(turnTimeout, id+": the turn did not end", func() bool {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: id}, &aps) == nil {
			for _, a := range aps {
				if a.Question != nil {
					e.t.Logf("a further question, skipped: %q", a.Title)
					e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: a.ID, Action: "decline"}, nil)
				} else {
					e.decide(a, "allow_once")
				}
			}
		}
		s := e.session(id)
		if s.State == attention.Error {
			e.t.Fatalf("%s: %s", id, s.LastError)
		}
		return s.State == attention.AwaitingInput && len(aps) == 0
	})
}

// TestClaudeReclaimResume, TestCodexReclaimResume, TestOpenCodeReclaimResume
// and TestAntigravityReclaimResume (hand test: a reclaim with
// session/resume after kill -9): the daemon, the shim and the harness die
// hard; the reclaim reopens the agent's session with session/resume, and
// the next prompt still knows the conversation.
func TestClaudeReclaimResume(t *testing.T)      { liveReclaimResume(t, "claude") }
func TestCodexReclaimResume(t *testing.T)       { liveReclaimResume(t, "codex") }
func TestOpenCodeReclaimResume(t *testing.T)    { liveReclaimResume(t, "opencode") }
func TestAntigravityReclaimResume(t *testing.T) { liveReclaimResume(t, "antigravity") }

func liveReclaimResume(t *testing.T, harness string) {
	e := newLive(t, harness, opts{})
	s := e.start("", "Remember the code word PELICAN. Reply with the single word ok.")
	e.answerAll(s.ID)
	s = e.session(s.ID)

	out, _ := exec.Command("pgrep", "-f", bins.Sulky+" shim "+s.ID).Output()
	shims := strings.Fields(string(out))
	if len(shims) == 0 {
		t.Fatalf("no shim process for %s", s.ID)
	}
	e.killDaemon()
	for _, p := range shims {
		if pid, err := strconv.Atoi(p); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	_ = syscall.Kill(s.PID, syscall.SIGKILL)
	e.startDaemon()
	e.eventually(30*time.Second, "the session ended with its shim", func() bool { return e.session(s.ID).EndedAt != 0 })

	var rc supervisor.ReclaimResult
	e.must(api.MSessionReclaim, api.Target{Session: s.ID}, &rc)
	if !rc.Restored || rc.How != supervisor.ReclaimResume {
		t.Fatalf("reclaim: %+v", rc)
	}
	e.prompt(s.ID, "Which code word did I give you? Reply with it only.")
	if got := answerTo(e, s.ID, "Which code word"); !strings.Contains(strings.ToUpper(got), "PELICAN") {
		t.Fatalf("the conversation did not survive: %q", got)
	}
}
