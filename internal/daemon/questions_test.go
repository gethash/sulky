package daemon_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// questionsEnv runs the fake agent in project web, and in project auto
// with the stop auto, which answers permission requests by itself.
func questionsEnv(t *testing.T) *env {
	e := newEnv(t)
	web, auto := filepath.Join(t.TempDir(), "web"), filepath.Join(t.TempDir(), "auto")
	gitRepo(t, web)
	gitRepo(t, auto)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
stops   = { ask = ["default"], auto = ["auto"] }

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q

[project.auto]
harness = "fake"
stop    = "auto"
[[project.auto.repo]]
name = "auto"
path = %q
`, fakeBin, web, auto))
	e.startDaemon()
	return e
}

// waitQuestion waits for an open question of the workspace's session.
func (e *env) waitQuestion(ref string) store.Approval {
	e.t.Helper()
	a := e.waitApproval(ref)
	if a.Question == nil || a.ToolKind != attention.ToolKindQuestion {
		e.t.Fatalf("%s: open approval is no question: %+v", ref, a)
	}
	return a
}

func (e *env) approval(id string) store.Approval {
	e.t.Helper()
	sess, _, _ := strings.Cut(id, ":")
	var all []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{All: true, Session: sess}, &all)
	for _, a := range all {
		if a.ID == id {
			return a
		}
	}
	e.t.Fatalf("no approval %s", id)
	return store.Approval{}
}

// TestQuestionLifecycle: a question (elicitation/create) is an approval
// the person answers: it holds the session in needs_approval and in the
// inbox, the answer reaches the agent as it sent its form (agy's numbers),
// a decline and a stopped turn answer it too, and the transcript keeps the
// answer in words.
func TestQuestionLifecycle(t *testing.T) {
	e := questionsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "QUESTION"}, nil)
	q := e.waitQuestion("web")
	if q.Title != "Which colour should the button be?" || len(q.Question.Fields) != 1 || len(q.Question.Fields[0].Options) != 3 ||
		q.Question.Fields[0].Other == nil {
		t.Fatalf("question: %+v %+v", q, q.Question)
	}
	if st := e.session("web").State; st != attention.NeedsApproval {
		t.Fatalf("state with a question open: %s", st)
	}
	found := false
	for _, x := range e.inbox() {
		for _, a := range x.Approvals {
			found = found || a.ID == q.ID && a.Question != nil
		}
	}
	if !found {
		t.Fatalf("question not in the inbox: %+v", e.inbox())
	}
	if err := e.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: q.ID, Decision: "allow_once"}, nil); err == nil {
		t.Error("approval.decide answered a question")
	}
	if err := e.call(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{"question_0": "Purple"}}, nil); err == nil {
		t.Error("an answer outside the options went through")
	}
	var got store.Approval
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept",
		Answers: map[string]any{"question_0": "Green", "question_0_custom": "a dark one"}}, &got)
	if got.Decision != attention.DecisionAnswered || got.Answer != "Green · “a dark one”" {
		t.Errorf("answered: %+v", got)
	}
	e.waitSummary("web", `answer: {"question_0":"Green","question_0_custom":"a dark one"}`)
	e.waitState("web", attention.AwaitingInput)
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var asked, answered bool
	for _, en := range tr.Entries {
		asked = asked || en.Kind == attention.KindPermission && en.ToolKind == attention.ToolKindQuestion && strings.Contains(en.Text, "Which colour")
		answered = answered || en.Kind == attention.KindDecision && en.ToolKind == attention.ToolKindQuestion && en.Text == "answered: Green · “a dark one”" && en.Approval == q.ID
	}
	if !asked || !answered {
		t.Errorf("transcript (asked %v, answered %v): %+v", asked, answered, tr.Entries)
	}

	// Declined.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION"}, nil)
	q = e.waitQuestion("web")
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "decline"}, nil)
	e.waitSummary("web", "declined")
	if a := e.approval(q.ID); a.Decision != attention.DecisionDeclined {
		t.Errorf("declined: %+v", a)
	}

	// A stopped turn cancels the question: the agent hears cancel.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION"}, nil)
	q = e.waitQuestion("web")
	e.must(api.MSessionCancel, api.Target{Workspace: "web"}, nil)
	e.waitState("web", attention.AwaitingInput)
	if a := e.approval(q.ID); a.Decision != attention.DecisionCancelled {
		t.Errorf("cancelled: %+v", a)
	}

	// agy numbers its options: the answer sends the number, the
	// approval keeps the label.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:agy"}, nil)
	q = e.waitQuestion("web")
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{"q1": "2"}}, &got)
	e.waitSummary("web", `answer: {"q1":"2"}`)
	if got.Answer != "green" {
		t.Errorf("agy answer in words: %q", got.Answer)
	}

	// Two questions, one of several choices.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:multi"}, nil)
	q = e.waitQuestion("web")
	if len(q.Question.Fields) != 2 || q.Question.Fields[1].Kind != "multi" {
		t.Fatalf("multi: %+v", q.Question)
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept",
		Answers: map[string]any{"question_0": "Red", "question_1": []any{"S", "L"}}}, &got)
	e.waitSummary("web", `answer: {"question_0":"Red","question_1":["S","L"]}`)
	if got.Answer != "Red; Small, Large" {
		t.Errorf("multi answer in words: %q", got.Answer)
	}

	// Codex' required field.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:codex"}, nil)
	q = e.waitQuestion("web")
	if err := e.call(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{}}, nil); err == nil {
		t.Error("a required field left out went through")
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept",
		Answers: map[string]any{"button_colour": "None of the above", "button_colour_note": "teal"}}, nil)
	e.waitSummary("web", `answer: {"button_colour":"None of the above","button_colour_note":"teal"}`)
}

// TestQuestionFromMCPServer: an MCP server's form, which Claude forwards
// without the server's name while the MCP tool call is open, carries who
// asks and the server through the store, the inbox and the approval list;
// Claude Code's own confirm dialog reads as the harness's.
func TestQuestionFromMCPServer(t *testing.T) {
	e := questionsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "QUESTION:mcp"}, nil)
	q := e.waitQuestion("web")
	if q.Question.From != acp.QuestionFromMCP || q.Question.Server != "echo" || q.Title != "mcpecho needs a region." {
		t.Fatalf("question: %+v %+v", q, q.Question)
	}
	found := false
	for _, x := range e.inbox() {
		for _, a := range x.Approvals {
			found = found || a.ID == q.ID && a.Question != nil && a.Question.Server == "echo"
		}
	}
	if !found {
		t.Fatalf("server not in the inbox: %+v", e.inbox())
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{"region": "eu"}}, nil)
	e.waitSummary("web", `mcp: accept {"region":"eu"}`)
	if a := e.approval(q.ID); a.Question == nil || a.Question.Server != "echo" || a.Decision != attention.DecisionAnswered {
		t.Errorf("stored: %+v", a)
	}

	// A form with no fields: a confirmation, accepted with no answers.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:mcpconfirm"}, nil)
	q = e.waitQuestion("web")
	if !q.Question.Confirmation() || q.Question.Server != "echo" || q.Title != "mcpecho is about to do something. Continue?" {
		t.Fatalf("confirmation: %+v %+v", q, q.Question)
	}
	var got store.Approval
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept"}, &got)
	if got.Decision != attention.DecisionAnswered {
		t.Errorf("confirmation answered: %+v", got)
	}
	e.waitSummary("web", "mcpconfirm: accept")

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:confirm"}, nil)
	q = e.waitQuestion("web")
	if q.Question.From != acp.QuestionFromHarness || q.Question.Server != "" {
		t.Fatalf("confirm dialog: %+v", q.Question)
	}
}

// TestQuestionLink: a page to open (elicitation/create mode url) is a
// question with its link; the daemon opens nothing, the person's accept
// goes to the agent, and the transcript waits for the page until
// elicitation/complete.
func TestQuestionLink(t *testing.T) {
	e := questionsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "QUESTION:url"}, nil)
	q := e.waitQuestion("web")
	if l := q.Question.Link; l == nil || l.URL != "https://example.com/login" || l.Host != "example.com" || q.Title != "Sign in to continue" {
		t.Fatalf("link: %+v %+v", q, q.Question.Link)
	}
	var got store.Approval
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept"}, &got)
	if got.Decision != attention.DecisionAnswered || got.Answer != "opened example.com" {
		t.Errorf("answered: %+v", got)
	}
	e.waitSummary("web", "url: accept")
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var waiting, done bool
	for _, en := range tr.Entries {
		waiting = waiting || en.Kind == attention.KindDecision && en.Text == "answered: opened example.com, waiting for the page"
		done = done || en.Kind == attention.KindSystem && en.Text == "example.com: the page is done"
	}
	if !waiting || !done {
		t.Errorf("transcript (waiting %v, done %v): %+v", waiting, done, tr.Entries)
	}
}

// TestQuestionsSulkyCannotShow: a form sulky cannot show (a plain http
// link, a nested field) is answered cancel at once, as the person never saw it,
// opens no approval and is named in the transcript with who asked; a
// question the agent withdraws ($/cancel_request) closes as withdrawn;
// OpenCode's decline ends its turn.
func TestQuestionsSulkyCannotShow(t *testing.T) {
	e := questionsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "QUESTION:urlhttp"}, nil)
	e.waitSummary("web", "urlhttp: cancel")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:mcpnested"}, nil)
	e.waitSummary("web", "mcpnested: cancel")
	s := e.session("web")
	var all []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{All: true, Session: s.ID}, &all)
	if len(all) != 0 {
		t.Errorf("a form sulky cannot show became an approval: %+v", all)
	}
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr)
	var notes []string
	for _, en := range tr.Entries {
		if en.Kind == attention.KindSystem && strings.Contains(en.Text, "cannot show") {
			notes = append(notes, en.Text)
		}
	}
	if want := []string{
		"an MCP server asked for something sulky cannot show (link of scheme http): Sign in to continue",
		"echo asked for something sulky cannot show (field address: type object): mcpecho needs an address.",
	}; !slices.Equal(notes, want) {
		t.Errorf("transcript notes %q, want %q", notes, want)
	}

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:withdraw"}, nil)
	e.waitSummary("web", "withdrawn")
	e.waitState("web", attention.AwaitingInput)
	e.must(api.MApprovalList, api.ApprovalListParams{All: true, Session: s.ID}, &all)
	if len(all) != 1 || all[0].Decision != attention.DecisionWithdrawn {
		t.Errorf("withdrawn: %+v", all)
	}

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "QUESTION:oc"}, nil)
	q := e.waitQuestion("web")
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "decline"}, nil)
	e.waitState("web", attention.AwaitingInput)
	if a := e.approval(q.ID); a.Decision != attention.DecisionDeclined {
		t.Errorf("OpenCode decline: %+v", a)
	}
	if h := e.harnessByName("fake"); h.SkipEndsTurn {
		t.Error("the fake harness says a skip ends its turn")
	}
}

// TestQuestionAfterDaemonRestart: a question open when the daemon dies is
// open again from the log, and its answer reaches the agent.
func TestQuestionAfterDaemonRestart(t *testing.T) {
	e := questionsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "QUESTION"}, nil)
	q := e.waitQuestion("web")
	e.killDaemon()
	e.startDaemon()
	if st := e.session("web").State; st != attention.NeedsApproval {
		t.Fatalf("state after the restart: %s", st)
	}
	again := e.waitQuestion("web")
	if again.ID != q.ID {
		t.Fatalf("question after the restart: %s, was %s", again.ID, q.ID)
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{"question_0": "Blue"}}, nil)
	e.waitSummary("web", `answer: {"question_0":"Blue"}`)
}

// TestQuestionNotAnsweredByStop: the stop auto allows permission requests
// by itself, never a question.
func TestQuestionNotAnsweredByStop(t *testing.T) {
	e := questionsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "auto", Prompt: "PERMIT"}, nil)
	e.waitSummary("auto", "permission: allow-once")
	e.waitState("auto", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "auto"}, Text: "QUESTION"}, nil)
	q := e.waitQuestion("auto")
	time.Sleep(300 * time.Millisecond) // a stop would have answered by now
	if a := e.approval(q.ID); a.Decision != "" {
		t.Fatalf("the stop answered the question: %+v", a)
	}
	if st := e.session("auto").State; st != attention.NeedsApproval {
		t.Fatalf("state: %s", st)
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "decline"}, nil)
	e.waitSummary("auto", "declined")
}

// TestQuestionAfterTurn: Codex' async question stays open after its turn
// ended; the answer starts a run of the agent's own (threadStatus active
// … idle), which ends waiting for input.
func TestQuestionAfterTurn(t *testing.T) {
	e := questionsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "QUESTION:codexasync"}, nil)
	q := e.waitQuestion("web")
	if !q.Question.AfterTurn {
		t.Fatalf("not after the turn: %+v", q.Question)
	}
	e.eventually(10*time.Second, "the turn ended", func() bool {
		var tr api.SessionTranscriptResult
		if e.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}}, &tr) != nil {
			return false
		}
		for _, en := range tr.Entries {
			if en.Kind == attention.KindTurnEnd {
				return true
			}
		}
		return false
	})
	if st := e.session("web").State; st != attention.NeedsApproval {
		t.Fatalf("state after the turn with the question open: %s", st)
	}
	if a := e.approval(q.ID); a.Decision != "" {
		t.Fatalf("the turn's end closed the question: %+v", a)
	}
	e.must(api.MApprovalAnswer, api.ApprovalAnswerParams{ID: q.ID, Action: "accept", Answers: map[string]any{"question_0": "Red"}}, nil)
	e.waitSummary("web", `answer: {"question_0":"Red"}`)
	e.waitState("web", attention.AwaitingInput)
}
