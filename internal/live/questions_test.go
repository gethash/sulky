//go:build live

package live

import (
	"os"
	"os/exec"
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
