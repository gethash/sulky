package tui

import (
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

func questionModel(t *testing.T, data func() []projSpec) (*Model, *recConn) {
	t.Helper()
	m, r := conceptModel(t, data())
	pick(m, "board", "shop/round-tax")
	pick(m, "inbox", "shop/round-tax") // while it waits
	drive(t, m, m.afterSelection(), 0)
	return m, r
}

// The pane and the Inbox say a question as board 931 draws it.
func TestQuestionPaneAndInbox(t *testing.T) {
	m, _ := questionModel(t, questionDay)
	v := plain(m)
	for _, want := range []string{
		"CHOOSE",
		"Where should tax be rounded? · 3 options",
		"⏸ Choose Where should tax be rounded?",
		"1 Per order · 2 Per line item · 3 Per tax group · other",
		"a answer · x skip · p prompt",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	m, _ = questionModel(t, questionsDay)
	if v := plain(m); !strings.Contains(v, "3 questions · Where should tax be rounded?") {
		t.Errorf("several questions: no count in the Inbox:\n%s", v)
	}
}

// a opens the form, a digit picks, ↩ sends the option's value.
func TestQuestionFormSends(t *testing.T) {
	m, r := questionModel(t, questionDay)
	key(t, m, "a")
	if m.view != viewQuestion {
		t.Fatalf("a did not open the form: view %v", m.view)
	}
	if v := plain(m); !strings.Contains(v, "Claude Code asks · nothing is required") || !strings.Contains(v, "Round once on the order total") {
		t.Errorf("the form misses its head or a description:\n%s", v)
	}
	key(t, m, "2", "enter")
	got := r.find(api.MApprovalAnswer)
	if len(got) != 1 || !strings.Contains(got[0], `"action":"accept"`) || !strings.Contains(got[0], `"where":"line"`) {
		t.Fatalf("answer call: %v", got)
	}
	if m.qf != nil || m.view == viewQuestion {
		t.Errorf("the form stays open after the answer")
	}
	if !strings.Contains(m.flash, "chose Per line item") {
		t.Errorf("flash %q", m.flash)
	}
}

// ↩ on the cursor line picks it when nothing is picked yet.
func TestQuestionEnterPicksCursor(t *testing.T) {
	m, r := questionModel(t, questionDay)
	key(t, m, "a", "down", "down", "enter")
	if got := r.find(api.MApprovalAnswer); len(got) != 1 || !strings.Contains(got[0], `"where":"group"`) {
		t.Fatalf("answer call: %v", got)
	}
}

// o types into the agent's “Other”; ↩ ends typing, the next ↩ sends.
func TestQuestionOther(t *testing.T) {
	m, r := questionModel(t, questionDay)
	key(t, m, "a", "o", "a", "t", " ", "c", "h", "e", "c", "k", "o", "u", "t", "x", "backspace")
	if !m.qf.editing || m.qf.texts["where_other"] != "at checkout" {
		t.Fatalf("typing: editing %v, text %q", m.qf.editing, m.qf.texts["where_other"])
	}
	if got := r.find(api.MApprovalAnswer); len(got) != 0 {
		t.Fatalf("x while typing skipped the question: %v", got)
	}
	key(t, m, "enter")
	if m.qf.editing {
		t.Fatal("↩ did not end typing")
	}
	key(t, m, "enter")
	got := r.find(api.MApprovalAnswer)
	if len(got) != 1 || !strings.Contains(got[0], `"where_other":"at checkout"`) || strings.Contains(got[0], `"where":`) {
		t.Fatalf("answer call: %v", got)
	}
}

// Several questions: ↩ goes on, ← goes back, a multiple choice toggles,
// the last ↩ sends them all.
func TestQuestionSteps(t *testing.T) {
	m, r := questionModel(t, questionsDay)
	key(t, m, "a", "enter")
	if m.qf.step != 1 {
		t.Fatalf("↩ did not go to the second question: step %d", m.qf.step)
	}
	if v := plain(m); !strings.Contains(v, "question 2 of 3 · ✓ Rounding Regions Shipping") || !strings.Contains(v, "Which regions first? pick any") {
		t.Errorf("the second question:\n%s", v)
	}
	key(t, m, "1", "3", "4", "4", "left")
	if m.qf.step != 0 {
		t.Fatalf("← did not go back: step %d", m.qf.step)
	}
	key(t, m, "right", "right", "1", "enter")
	got := r.find(api.MApprovalAnswer)
	if len(got) != 1 {
		t.Fatalf("answer calls: %v", got)
	}
	for _, want := range []string{`"where":"order"`, `"regions":["de","ch"]`, `"shipping":true`} {
		if !strings.Contains(got[0], want) {
			t.Errorf("answer misses %s: %s", want, got[0])
		}
	}
}

// A required question waits for its pick; with Codex the line says what
// x means to it, and x declines.
func TestQuestionRequired(t *testing.T) {
	m, r := questionModel(t, questionCodexDay)
	key(t, m, "a", "o", "esc", "enter")
	if got := r.find(api.MApprovalAnswer); len(got) != 0 {
		t.Fatalf("sent without the required pick: %v", got)
	}
	v := plain(m)
	for _, want := range []string{"Codex asks · answer needed", "↩ needs a pick first · x skips: Codex reads it as no answer"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	key(t, m, "x")
	if got := r.find(api.MApprovalAnswer); len(got) != 1 || !strings.Contains(got[0], `"action":"decline"`) {
		t.Fatalf("x: %v", got)
	}
	if m.qf != nil {
		t.Error("the form stays open after x")
	}
}

// esc closes the form and the question stays open; A has no always.
func TestQuestionEscAndAlways(t *testing.T) {
	m, r := questionModel(t, questionDay)
	key(t, m, "a", "1", "esc")
	if m.qf != nil || m.view == viewQuestion {
		t.Fatal("esc did not close the form")
	}
	key(t, m, "A")
	if !strings.Contains(m.flash, "no always") {
		t.Errorf("A: flash %q", m.flash)
	}
	if got := r.find(api.MApprovalAnswer); len(got) != 0 {
		t.Fatalf("esc or A answered: %v", got)
	}
	if got := r.find(api.MApprovalDecide); len(got) != 0 {
		t.Fatalf("A decided a question: %v", got)
	}
}

// x on the row skips; for an agent whose skip ends the turn the line says so.
func TestQuestionSkipRow(t *testing.T) {
	m, r := questionModel(t, questionDayWith("opencode", roundWhere))
	key(t, m, "x")
	if got := r.find(api.MApprovalAnswer); len(got) != 1 || !strings.Contains(got[0], `"action":"decline"`) {
		t.Fatalf("x: %v", got)
	}
	if !strings.Contains(m.flash, "OpenCode ends its turn") {
		t.Errorf("flash %q", m.flash)
	}
}

// A question the agent took back while the form was open: the form says
// so and answers nothing.
func TestQuestionGone(t *testing.T) {
	m, r := questionModel(t, questionDay)
	key(t, m, "a")
	m.qf.approvalID = "r1:99"
	key(t, m, "1", "enter")
	if got := r.find(api.MApprovalAnswer); len(got) != 0 {
		t.Fatalf("answered a closed question: %v", got)
	}
	if v := plain(m); !strings.Contains(v, "this question is no longer open – esc closes") {
		t.Errorf("no word that it closed:\n%s", v)
	}
	key(t, m, "esc")
	if m.qf != nil {
		t.Error("esc did not close the form")
	}
}

// The trail says how a question closed.
func TestQuestionTrail(t *testing.T) {
	for _, c := range []struct {
		decision, answer, want string
	}{
		{attention.DecisionAnswered, "Per order", "Chose Per order · Where should tax be rounded?"},
		{attention.DecisionDeclined, "", "Skipped · Where should tax be rounded?"},
		{attention.DecisionWithdrawn, "", "Withdrawn · Where should tax be rounded?"},
	} {
		m, _ := questionModel(t, questionClosedDay(c.decision, c.answer))
		if v := plain(m); !strings.Contains(v, c.want) {
			t.Errorf("%s: missing %q:\n%s", c.decision, c.want, v)
		}
	}
	m, _ := questionModel(t, questionDay)
	if v := plain(m); !strings.Contains(v, "⏸ Choose Where should tax be rounded?") {
		t.Errorf("an open question in the trail:\n%s", v)
	}
}
