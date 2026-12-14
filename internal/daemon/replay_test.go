package daemon_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// TestReplay: a scripted turn (fakeagent/replay/round-tax.json) reaches
// the transcript as its steps say, really edits the worktree, asks for the
// command it names and goes on after the answer; a second script plays by
// its keyword, asks twice and ends waiting with its question.
func TestReplay(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "round-tax"}, &w)
	// The script's own text, not its keyword, selects it.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/round-tax", Prompt: "Round VAT per order instead of per line item, and add a test."}, nil)

	a := e.waitApproval("web/round-tax")
	if a.ToolKind != "execute" || a.Title != "npm test -- --watch=false" || !strings.Contains(a.Detail, "npm test -- --watch=false") {
		t.Fatalf("approval: %+v", a)
	}
	for _, kind := range []string{"allow_once", "allow_always", "reject_once"} {
		if !strings.Contains(a.Options, kind) {
			t.Fatalf("approval options lack %s: %s", kind, a.Options)
		}
	}
	if got, err := os.ReadFile(filepath.Join(w.Repos[0].Path, "src/cart/round.test.ts")); err != nil || !strings.Contains(string(got), "roundVat") {
		t.Fatalf("the script's edit did not reach the worktree: %v %q", err, got)
	}
	if st := e.session("web/round-tax"); st.State != attention.NeedsApproval || len(st.Plan) != 3 {
		t.Fatalf("session: %s, plan %+v", st.State, st.Plan)
	}

	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	e.eventually(10*time.Second, "the turn's closing message", func() bool {
		st := e.session("web/round-tax")
		return st.State == attention.AwaitingInput && strings.HasPrefix(st.LastSummary, "VAT is now rounded once per order")
	})

	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/round-tax"}, Output: true}, &tr)
	var got []string
	for _, x := range tr.Entries {
		if x.Subagent != "" || x.Kind == attention.KindSystem {
			continue
		}
		got = append(got, x.Kind+":"+x.Text)
	}
	for _, want := range []string{
		"tool_call:Read src/cart/tax.ts",
		"subagent:Find VAT rounding call sites",
		"tool_call:Edit src/cart/round.ts",
		"tool_call:Edit src/cart/round.test.ts",
		"tool_call:npm test -- --watch=false",
	} {
		if !slices.Contains(got, want) {
			t.Fatalf("transcript lacks %q:\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, x := range tr.Entries {
		if x.Kind == attention.KindToolCall && x.Text == "npm test -- --watch=false" && (x.ToolStatus != "completed" || !strings.Contains(x.Output, "7 passed")) {
			t.Fatalf("the command: %+v", x)
		}
	}

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "coupons"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/coupons", Prompt: "REPLAY:coupon-endpoint"}, nil)
	// Its lint and typecheck ask; web has no rules for them, so the test answers.
	for _, cmd := range []string{"npm run lint -- src/routes", "make typecheck"} {
		a := e.waitApproval("web/coupons")
		if a.Title != cmd {
			t.Fatalf("coupons asks for %q, want %q", a.Title, cmd)
		}
		e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: "allow_once"}, nil)
	}
	e.eventually(10*time.Second, "the question", func() bool {
		st := e.session("web/coupons")
		return st.State == attention.AwaitingInput && strings.HasSuffix(st.LastSummary, "Should coupons stack with sale prices?")
	})
}
