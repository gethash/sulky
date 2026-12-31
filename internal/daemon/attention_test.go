package daemon_test

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
)

type ntfyRecorder struct {
	mu   sync.Mutex
	msgs []string // "title | priority | body"
}

func (n *ntfyRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	title, _ := new(mime.WordDecoder).DecodeHeader(r.Header.Get("Title"))
	n.mu.Lock()
	n.msgs = append(n.msgs, title+" | "+r.Header.Get("Priority")+" | "+string(b))
	n.mu.Unlock()
}

func (n *ntfyRecorder) find(sub ...string) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
outer:
	for _, m := range n.msgs {
		for _, s := range sub {
			if !strings.Contains(m, s) {
				continue outer
			}
		}
		out = append(out, m)
	}
	return out
}

func (e *env) inbox() []api.InboxEntry {
	e.t.Helper()
	var res api.InboxResult
	e.must(api.MInboxList, nil, &res)
	return res.Entries
}

// inboxAll lists snoozed entries and pull requests ready to merge too.
func (e *env) inboxAll() []api.InboxEntry {
	e.t.Helper()
	var res api.InboxResult
	e.must(api.MInboxList, api.InboxListParams{All: true}, &res)
	return res.Entries
}

// TestAttention covers policies, stalled, inbox order and rollup,
// notifications (ntfy), handoff/reclaim and dismissing ended sessions.
func TestAttention(t *testing.T) {
	e := newEnv(t)
	rec := &ntfyRecorder{}
	srv := httptest.NewServer(rec)
	defer srv.Close()

	repos := t.TempDir()
	for _, r := range []string{"p", "q", "r"} {
		gitRepo(t, filepath.Join(repos, r))
	}
	cfg := fmt.Sprintf(`
[daemon]
stalled_after = "1s"

[notify]
macos        = false
ntfy_url     = %q
ntfy_details = true
min_interval = "0s"

[harness.fake]
command = [%q]
auth    = "provider"

[project.p]
harness = "fake"
[[project.p.policy]]
name    = "echo"
kind    = "execute"
command = "^echo "
action  = "allow"
[[project.p.repo]]
name = "p"
path = %q

[project.q]
harness = "fake"
[[project.q.policy]]
kind    = "execute"
command = "^echo"
action  = "deny"
[[project.q.repo]]
name = "q"
path = %q

[project.r]
harness = "fake"
[[project.r.policy]]
kind   = "execute"
action = "ask"
[[project.r.repo]]
name = "r"
path = %q
`, srv.URL, fakeBin, filepath.Join(repos, "p"), filepath.Join(repos, "q"), filepath.Join(repos, "r"))
	e.writeConfig(cfg)
	// A policy answers p's permission after it showed as needs_approval;
	// under -race and parallel daemons that took over 300 ms, and p
	// pinged. 1 s still lets the notifications below arrive in time.
	e.extraEnv = []string{"SULKY_TEST_NOTIFY_SETTLE=1s"}
	e.startDaemon()

	// --- policies ---
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "p", Prompt: "PERMIT"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "q", Prompt: "PERMIT"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "r", Prompt: "PERMIT"}, nil)
	if s := e.waitState("p", attention.AwaitingInput); s.LastSummary != "permission: allow-once" {
		t.Fatalf("p: policy allow not applied: %q", s.LastSummary)
	}
	if s := e.waitState("q", attention.AwaitingInput); s.LastSummary != "permission: reject" {
		t.Fatalf("q: policy deny not applied: %q", s.LastSummary)
	}
	e.waitState("r", attention.NeedsApproval)
	// The supervisor notes the ask rule on r's approval after it opened.
	rid := e.session("r").ID
	e.eventually(10*time.Second, "r's approval names its ask rule", func() bool {
		var open []store.Approval
		e.must(api.MApprovalList, api.ApprovalListParams{All: true}, &open)
		return slices.ContainsFunc(open, func(a store.Approval) bool { return strings.HasPrefix(a.ID, rid+":") && a.Rule != nil })
	})
	var all []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{All: true}, &all)
	by := map[string]string{}
	for _, a := range all {
		by[strings.Split(a.ID, ":")[0]] = a.DecidedBy + "/" + a.Decision
	}
	ps, qs, rs := e.session("p"), e.session("q"), e.session("r")
	if by[ps.ID] != "policy/allow_once" || by[qs.ID] != "policy/reject_once" || by[rs.ID] != "/" {
		t.Fatalf("approval log: %v", by)
	}
	// the deciding rule is kept, and its count follows it when it moves
	for _, a := range all {
		switch sid := strings.Split(a.ID, ":")[0]; {
		case sid == ps.ID && (a.Rule == nil || *a.Rule != 0 || a.RuleHash == ""):
			t.Fatalf("p's approval does not name its rule: %+v", a)
		case sid == rs.ID && (a.Rule == nil || *a.Rule != 0 || a.Decision != ""):
			t.Fatalf("r's approval does not name the ask rule that sent it to the inbox: %+v", a)
		}
	}
	// the transcript says who answered: a named rule by its name, an
	// unnamed one by its pattern
	for ws, want := range map[string]string{"p": "policy/echo", "q": "policy/^echo"} {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ws}}, &tr)
		got := ""
		for _, en := range tr.Entries {
			if en.Kind == attention.KindDecision {
				got = en.DecidedBy + "/" + en.Rule
				if en.Approval == "" {
					t.Fatalf("%s: decision without its request: %+v", ws, en)
				}
			}
		}
		if got != want {
			t.Fatalf("%s: decision says %q, want %q", ws, got, want)
		}
	}
	zero := 0
	var pl api.PolicyListResult
	e.must(api.MPolicyAdd, api.PolicyAddParams{Project: "p", Index: &zero, Rule: api.Policy{Kind: "fetch", Action: "ask"}}, &pl)
	if len(pl.Rules) != 2 || pl.Rules[0].Hits7d != 0 || pl.Rules[1].Hits7d != 1 {
		t.Fatalf("hits after a move: %+v", pl.Rules)
	}

	// --- stalled ---
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "p"}, Text: "HANG"}, nil)
	stalled := e.waitState("p", attention.Stalled)
	// The stall counts from the last output, so "no output for" says how
	// long the agent has been quiet: at least stalled_after (1s) by now.
	if quiet := time.Since(time.UnixMilli(stalled.StateSince)); quiet < time.Second {
		t.Fatalf("stalled since %v ago, want at least stalled_after", quiet)
	}

	// --- inbox order & rollup ---
	var order []string
	e.eventually(5*time.Second, "inbox order", func() bool {
		order = order[:0]
		for _, en := range e.inbox() {
			order = append(order, en.Workspace+"="+en.State)
		}
		return fmt.Sprint(order) == "[r/main=needs_approval p/main=stalled q/main=awaiting_input]"
	})
	var st api.StatusResult
	e.must(api.MStatus, nil, &st)
	if len(st.Projects) != 3 || st.Projects[2].State != attention.NeedsApproval || st.Projects[2].Label != "1 approval" || st.Projects[2].Inbox != 1 {
		t.Fatalf("rollup: %+v", st.Projects)
	}
	// A stall that persists past the settle time is notified.
	e.eventually(5*time.Second, "stalled notification missing", func() bool { return len(rec.find("p/main", "stalled")) > 0 })
	e.must(api.MSessionCancel, api.Target{Workspace: "p"}, nil)
	e.waitState("p", attention.AwaitingInput)

	// --- notifications ---
	e.eventually(5*time.Second, "approval notification missing", func() bool {
		return len(rec.find("r/main", "Approval needed: echo hi", "| high |")) > 0
	})
	if len(rec.find("r/main", "Approval needed: echo hi", "| high |")) != 1 {
		t.Fatalf("approval notification missing: %v", rec.find())
	}
	if n := rec.find("p/main", "Approval needed"); len(n) != 0 {
		t.Fatalf("policy-approved permission must not notify: %v", n)
	}

	// --- handoff / reclaim ---
	var open []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{}, &open)
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: open[0].ID, Decision: "allow"}, nil)
	e.waitState("r", attention.AwaitingInput)
	pid := e.session("r").PID
	var ho supervisor.HandoffResult
	e.must(api.MSessionHandoff, api.Target{Workspace: "r"}, &ho)
	if ho.Session.State != attention.External || ho.Session.Driver != "external" || ho.Session.EndedAt == 0 || ho.ResumeHint != "" {
		t.Fatalf("handoff: %+v", ho.Session)
	}
	e.eventually(2*time.Second, "harness alive after handoff", func() bool { return !alive(pid) })
	if err := e.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "r"}, Text: "x"}, nil); err == nil {
		t.Fatal("prompt to external session must fail")
	}
	for _, en := range e.inbox() {
		if en.Workspace == "r/main" {
			t.Fatal("external session must not be in the inbox")
		}
	}
	// A shim still lingering after the harness exit is told to go by the
	// reclaim itself.
	var rc supervisor.ReclaimResult
	e.must(api.MSessionReclaim, api.Target{Workspace: "r"}, &rc)
	if !rc.Restored || rc.Session.ID != ho.Session.ID {
		t.Fatalf("reclaim: %+v", rc)
	}
	s := e.waitState("r", attention.AwaitingInput)
	if s.Driver != "sulky" || s.EndedAt != 0 || s.LastSummary == "replayed history" {
		t.Fatalf("after reclaim: %+v", s)
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "r"}, Text: "again"}, nil)
	e.waitSummary("r", "echo: again")
	var evs api.SessionEventsResult
	e.must(api.MSessionEvents, api.SessionEventsParams{Target: api.Target{Workspace: "r"}}, &evs)
	replays := 0
	for _, ev := range evs.Events {
		if ev.Kind == attention.KindReplay {
			replays++
		}
	}
	// The reclaim resumed the session: no history came back
	// (TestReclaimHow covers session/load's replay).
	if replays != 0 {
		t.Fatalf("want no replay event after a resume, got %d", replays)
	}

	// --- crash → inbox → dismiss ---
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "q"}, Text: "CRASH"}, nil)
	e.waitState("q", attention.Error)
	found := false
	for _, en := range e.inbox() {
		if en.Workspace == "q/main" && en.Ended {
			found = true
			if m := en.LastErrorMessage; m == nil || m.ID != msg.HarnessExited || m.Args["code"] != "3" {
				t.Fatalf("crash message: %+v (%q)", m, en.LastError)
			}
		}
	}
	if !found {
		t.Fatal("crashed session must be in the inbox")
	}
	e.must(api.MSessionStop, api.Target{Workspace: "q"}, nil)
	e.waitState("q", attention.Stopped)
}

// A workspace whose setup failed waits for a person like a crashed
// session: it is in the inbox with the error, its setup output can be read
// without attaching, and it leaves the inbox once setup runs through.
func TestSetupFailureInInbox(t *testing.T) {
	e := newEnv(t)
	rec := &ntfyRecorder{}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "tf"))
	flag := filepath.Join(t.TempDir(), "token")
	e.writeConfig(fmt.Sprintf(`
[notify]
macos        = false
ntfy_url     = %q
ntfy_details = true

[harness.fake]
command = [%q]
auth    = "provider"

[project.infra]
harness = "fake"
setup   = "test -e %s || { echo 'vault: token expired'; exit 7; }"
[[project.infra.repo]]
name = "tf"
path = %q
`, srv.URL, fakeBin, flag, filepath.Join(repos, "tf")))
	e.extraEnv = []string{"SULKY_TEST_NOTIFY_SETTLE=300ms"}
	e.startDaemon()

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "infra", Name: "vpn"}, nil)
	e.waitWS("infra/vpn", store.WSError)
	// One notification per failure, also across a restart.
	e.eventually(5*time.Second, "setup notification", func() bool {
		return len(rec.find("infra/vpn", "high", "Setup failed: setup failed (exit 7)")) == 1
	})
	var entry *api.InboxEntry
	for _, in := range e.inbox() {
		if in.Workspace == "infra/vpn" {
			entry = &in
		}
	}
	if entry == nil || entry.State != attention.SetupFailed || entry.SessionID != "" || entry.Since == 0 || !strings.Contains(entry.LastError, "exit 7") {
		t.Fatalf("setup failure not in the inbox: %+v", entry)
	}
	if m := entry.LastErrorMessage; m == nil || m.ID != msg.SetupFailed || m.Args["exit"] != "7" || !strings.HasPrefix(m.Args["command"], "test -e ") {
		t.Fatalf("setup failure message: %+v", m)
	}

	var terms []terminal.Info
	e.must(api.MTerminalList, api.WorkspaceRef{Workspace: "infra/vpn"}, &terms)
	var out api.TerminalReadResult
	for _, ti := range terms {
		if ti.Name == "setup" {
			e.must(api.MTerminalRead, api.TerminalID{ID: ti.ID}, &out)
		}
	}
	if !strings.Contains(string(out.Output), "vault: token expired") {
		t.Fatalf("setup output: %q (terminals %+v)", out.Output, terms)
	}
	if err := e.call(api.MTerminalRead, api.TerminalID{ID: "nope:setup"}, nil); err == nil {
		t.Fatal("output of an unknown terminal must fail")
	}

	e.stopDaemon()
	e.startDaemon()
	// Nothing new may come: the check at start runs at once, one after a
	// workspace change a settle time (300 ms here) later.
	time.Sleep(time.Second)
	if n := len(rec.find("infra/vpn")); n != 1 {
		t.Fatalf("%d notifications after a restart: %v", n, rec.find(""))
	}
	// The setup terminal died with the daemon; the failure's time did not.
	entry = nil
	for _, in := range e.inbox() {
		if in.Workspace == "infra/vpn" {
			entry = &in
		}
	}
	if entry == nil || entry.Since == 0 {
		t.Fatalf("since lost in a restart: %+v", entry)
	}

	e.must(api.MWorkspaceSetup, api.WorkspaceRef{Workspace: "infra/vpn"}, nil)
	e.eventually(5*time.Second, "second failure notified", func() bool { return len(rec.find("infra/vpn")) == 2 })

	os.WriteFile(flag, nil, 0o600)
	e.must(api.MWorkspaceSetup, api.WorkspaceRef{Workspace: "infra/vpn"}, nil)
	e.waitWS("infra/vpn", store.WSReady)
	for _, in := range e.inbox() {
		if in.Workspace == "infra/vpn" {
			t.Fatalf("still in the inbox after a good setup: %+v", in)
		}
	}
}

// TestApprovalsInSequence: PERMIT:<n> asks n times, each after the
// previous answer, so a session needs approval again right after one was
// given, with one open approval at a time.
func TestApprovalsInSequence(t *testing.T) {
	e := turnsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "PERMIT:2"}, nil)
	first := e.waitApproval("web")
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: first.ID, Decision: "allow_once"}, nil)
	var second store.Approval
	e.eventually(10*time.Second, "the second approval", func() bool {
		var open []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: first.SessionID}, &open) != nil || len(open) != 1 {
			return false
		}
		second = open[0]
		return second.ID != first.ID
	})
	if e.session("web").State != attention.NeedsApproval {
		t.Fatalf("state with the second approval open: %s", e.session("web").State)
	}
	e.must(api.MApprovalDecide, api.ApprovalDecideParams{ID: second.ID, Decision: "reject_once"}, nil)
	e.waitSummary("web", "permission: reject")
	var all []store.Approval
	e.must(api.MApprovalList, api.ApprovalListParams{All: true, Session: first.SessionID}, &all)
	if len(all) != 2 || all[0].Decision == "" || all[1].Decision == "" {
		t.Fatalf("approvals after the turn: %+v", all)
	}
}
