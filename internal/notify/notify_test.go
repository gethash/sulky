package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	say "github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testenv"
)

// recorder is a Sender that keeps what it was asked to send.
type recorder struct {
	name string // default "rec"; "macos" stands in for Notification Center
	mu   sync.Mutex
	sent []Notification
}

func (r *recorder) Name() string {
	if r.name == "" {
		return "rec"
	}
	return r.name
}
func (r *recorder) Send(_ context.Context, n Notification) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, n)
	return nil
}
func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

type fixture struct {
	st      *store.Store
	bus     *bus.Bus
	cfg     *config.Config
	rec     *recorder
	senders []Sender    // default: rec alone
	held    atomic.Bool // a planner's wait holds the session (Notifier.Held)
	stop    context.CancelFunc
}

func newFixture(t *testing.T, minInterval string, projectNotify *bool) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "sulky.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.UpsertProject(store.Project{ID: "p", Name: "P", Harness: "h"}, nil)
	st.CreateWorkspace(store.Workspace{ID: "w", ProjectID: "p", Name: "main", Kind: "main", Path: "/tmp"})
	st.CreateSession(store.Session{ID: "s", WorkspaceID: "w", Harness: "h", AuthMode: "provider", Driver: "sulky", State: attention.Running})
	f := &fixture{st: st, bus: bus.New(), rec: &recorder{},
		cfg: &config.Config{Notify: config.Notify{MinInterval: minInterval}, Project: map[string]config.Project{"p": {Notify: projectNotify}}}}
	f.start()
	return f
}

// start runs a notifier, as a (re)started daemon would.
func (f *fixture) start() {
	if f.stop != nil {
		f.stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.stop = cancel
	n := &Notifier{Store: f.st, Bus: f.bus, Config: func() *config.Config { return f.cfg }, Settle: 20 * time.Millisecond,
		Held: func(string) bool { return f.held.Load() },
		Senders: func(*config.Config) []Sender {
			if f.senders != nil {
				return f.senders
			}
			return []Sender{f.rec}
		}}
	go n.Run(ctx)
	time.Sleep(20 * time.Millisecond) // subscribed
}

// enter moves the session into state (a new state entry) and tells the bus.
func (f *fixture) enter(t *testing.T, state string) {
	t.Helper()
	f.st.Apply(store.Apply{SessionID: "s", Progress: &store.SessionProgress{State: state, StateSince: time.Now().UnixNano()}})
	f.bus.Publish(bus.Event{Type: bus.SessionStateChanged, ProjectID: "p", WorkspaceID: "w", SessionID: "s"})
}

func TestOncePerStateEntryAlsoAfterRestart(t *testing.T) {
	f := newFixture(t, "0s", nil)
	defer f.stop()
	f.enter(t, attention.AwaitingInput)
	testenv.Eventually(t, 2*time.Second, "first notification", func() bool { return f.rec.count() == 1 })
	f.bus.Publish(bus.Event{Type: bus.SessionStateChanged, SessionID: "s"}) // same state entry
	f.start()                                                               // daemon restart
	f.bus.Publish(bus.Event{Type: bus.SessionStateChanged, SessionID: "s"})
	time.Sleep(150 * time.Millisecond)
	if n := f.rec.count(); n != 1 {
		t.Fatalf("same state entry notified %d times", n)
	}
	f.enter(t, attention.Error)
	testenv.Eventually(t, 2*time.Second, "new state entry", func() bool { return f.rec.count() == 2 })
}

// Within min_interval a new state is held back and sent once the interval
// is over, if the session still waits.
func TestDebounceRechecks(t *testing.T) {
	f := newFixture(t, "300ms", nil)
	defer f.stop()
	f.enter(t, attention.AwaitingInput)
	testenv.Eventually(t, 2*time.Second, "first", func() bool { return f.rec.count() == 1 })
	f.enter(t, attention.Error)
	time.Sleep(50 * time.Millisecond)
	if f.rec.count() != 1 {
		t.Fatal("second notification inside min_interval")
	}
	testenv.Eventually(t, 2*time.Second, "re-check after the interval", func() bool { return f.rec.count() == 2 })
}

// An approval inside min_interval reaches the machine at once (the bus event
// and Notification Center); ntfy still waits for the interval and gets it
// then, once.
func TestApprovalSkipsDebounceLocally(t *testing.T) {
	f := newFixture(t, "300ms", nil)
	defer f.stop()
	mac := &recorder{name: (MacOS{}).Name()}
	f.senders = []Sender{mac, f.rec}
	f.start()
	sub := f.bus.Subscribe("notify")
	defer f.bus.Unsubscribe(sub)
	events := func() (n int) {
		for {
			select {
			case <-sub.C:
				n++
			default:
				return n
			}
		}
	}
	f.enter(t, attention.AwaitingInput)
	testenv.Eventually(t, 2*time.Second, "first on both", func() bool { return mac.count() == 1 && f.rec.count() == 1 })
	f.enter(t, attention.NeedsApproval)
	testenv.Eventually(t, 300*time.Millisecond, "approval on this machine inside the interval", func() bool { return mac.count() == 2 })
	if f.rec.count() != 1 {
		t.Fatal("ntfy got the approval inside min_interval")
	}
	testenv.Eventually(t, 2*time.Second, "ntfy after the interval", func() bool { return f.rec.count() == 2 })
	time.Sleep(50 * time.Millisecond)
	if mac.count() != 2 {
		t.Fatalf("Notification Center got the approval %d times", mac.count()-1)
	}
	if n := events(); n != 2 {
		t.Fatalf("%d notify events, want 2 (one per state entry)", n)
	}
}

// A session a planner's wait holds back is not told while it waits for
// input, and nothing is recorded; an approval of it still is.
func TestHeldByWait(t *testing.T) {
	f := newFixture(t, "0s", nil)
	defer f.stop()
	f.held.Store(true)
	f.enter(t, attention.AwaitingInput)
	time.Sleep(150 * time.Millisecond)
	if f.rec.count() != 0 {
		t.Fatal("a held session was notified")
	}
	if s, _ := f.st.Session("s"); s.NotifiedSince != 0 {
		t.Fatalf("a held session was recorded as notified: %d", s.NotifiedSince)
	}
	f.enter(t, attention.NeedsApproval)
	testenv.Eventually(t, 2*time.Second, "the approval of a held session", func() bool { return f.rec.count() == 1 })
	f.held.Store(false)
	f.enter(t, attention.AwaitingInput)
	testenv.Eventually(t, 2*time.Second, "waiting once nothing holds it", func() bool { return f.rec.count() == 2 })
}

func TestProjectNotifyOff(t *testing.T) {
	off := false
	f := newFixture(t, "0s", &off)
	defer f.stop()
	f.enter(t, attention.NeedsApproval)
	f.st.SetWorkspaceState("w", store.WSError, "setup failed (exit 1)")
	f.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: "p", WorkspaceID: "w"})
	time.Sleep(150 * time.Millisecond)
	if f.rec.count() != 0 {
		t.Fatal("notify = false still notified")
	}
}

// A failed setup is told once per failure: also after a restart (the
// notifier looks at failed workspaces when it starts), again after the
// next failure.
func TestSetupFailure(t *testing.T) {
	f := newFixture(t, "0s", nil)
	defer f.stop()
	f.st.SetWorkspaceState("w", store.WSError, "setup failed (exit 7)")
	f.start() // a restart finds it
	testenv.Eventually(t, 2*time.Second, "notification at start", func() bool { return f.rec.count() == 1 })
	f.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: "p", WorkspaceID: "w"})
	f.start()
	time.Sleep(150 * time.Millisecond)
	if n := f.rec.count(); n != 1 {
		t.Fatalf("one failure notified %d times", n)
	}
	f.st.SetWorkspaceState("w", store.WSSettingUp, "")
	time.Sleep(2 * time.Millisecond) // a new state_since
	f.st.SetWorkspaceState("w", store.WSError, "setup failed (exit 8)")
	f.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: "p", WorkspaceID: "w"})
	testenv.Eventually(t, 2*time.Second, "next failure", func() bool { return f.rec.count() == 2 })
	f.rec.mu.Lock()
	last := f.rec.sent[1]
	f.rec.mu.Unlock()
	if last.Body != "Setup failed: setup failed (exit 8)" || last.Priority != "high" {
		t.Fatalf("notification: %+v", last)
	}
}

// Without ntfy_details only the state goes to the ntfy server, never agent
// text or commands (§13).
func TestNtfyWithoutDetails(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}))
	defer srv.Close()
	n := Notification{Title: "sulky · p/main", Body: "Approval needed: rm -rf build", Short: "needs approval", Priority: "high"}
	if err := (&Ntfy{URL: srv.URL}).Send(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	if body != "needs approval" {
		t.Fatalf("ntfy body without details: %q", body)
	}
	if err := (&Ntfy{URL: srv.URL, Details: true}).Send(context.Background(), n); err != nil || !strings.Contains(body, "rm -rf") {
		t.Fatalf("with details: %q %v", body, err)
	}
	got := DefaultSenders(&config.Config{Notify: config.Notify{NtfyURL: srv.URL}}, "", nil)
	want := 1 // ntfy; plus Notification Center on macOS
	if runtime.GOOS == "darwin" {
		want = 2
	}
	if len(got) != want || got[len(got)-1].(*Ntfy).Details {
		t.Fatalf("default senders: %+v", got)
	}
}

// An agent's proposals are told once each, workspaces apart from a pull
// request, debounced per workspace; a restart does not tell them again.
func TestProposals(t *testing.T) {
	f := newFixture(t, "300ms", nil)
	defer f.stop()
	sub := f.bus.Subscribe("notify")
	defer f.bus.Unsubscribe(sub)
	changed := func() {
		f.bus.Publish(bus.Event{Type: bus.InboxChanged, ProjectID: "p", WorkspaceID: "w", SessionID: "s"})
	}
	propose := func(id, params string) {
		t.Helper()
		if _, err := f.st.AddWorkspaceProposal(store.WorkspaceProposal{ID: id, ProjectID: "p", SourceSession: "s", Params: json.RawMessage(params)}); err != nil {
			t.Fatal(err)
		}
		changed()
	}
	sent := func(i int) Notification {
		f.rec.mu.Lock()
		defer f.rec.mu.Unlock()
		return f.rec.sent[i]
	}

	propose("a", `{"name":"kid","prompt":"x"}`)
	testenv.Eventually(t, 2*time.Second, "workspace proposal", func() bool { return f.rec.count() == 1 })
	if n := sent(0); n.Body != "Workspace proposed: kid" || n.Short != "workspace proposed" || n.Title != "sulky · p/main" ||
		len(n.Lines) != 1 || n.Lines[0].ID != say.WorkspaceProposed || n.Lines[0].Args["title"] != "kid" {
		t.Fatalf("workspace proposal: %+v", n)
	}
	select {
	case e := <-sub.C:
		if ev, _ := e.Data.(api.Notification); ev.Review != api.ReviewWorkspaceProposed || ev.Workspace != "p/main" || ev.SessionID != "" || ev.State != "" {
			t.Fatalf("bus event: %+v", e.Data)
		}
	case <-time.After(time.Second):
		t.Fatal("no bus event")
	}

	// A pull request proposal is its own, also inside the interval.
	if err := f.st.SetPRProposal(store.PRProposal{WorkspaceID: "w", SessionID: "s", Title: "agent pr"}); err != nil {
		t.Fatal(err)
	}
	changed()
	testenv.Eventually(t, 2*time.Second, "pull request proposal", func() bool { return f.rec.count() == 2 })
	if n := sent(1); n.Body != "Pull request proposed: agent pr" || n.Short != "pull request proposed" {
		t.Fatalf("pull request proposal: %+v", n)
	}

	// Two more inside the interval: one notification once it is over.
	propose("b", `{"prompt":"write the   tests\nfor coupons"}`)
	propose("c", `{"name":"third","prompt":"y"}`)
	time.Sleep(50 * time.Millisecond)
	if f.rec.count() != 2 {
		t.Fatal("a proposal inside min_interval was told at once")
	}
	testenv.Eventually(t, 2*time.Second, "after the interval", func() bool { return f.rec.count() == 3 })
	if n := sent(2); n.Body != "Workspace proposed: write the tests for coupons (and 1 more)" || n.Lines[0].Args["more"] != "1" {
		t.Fatalf("two proposals: %+v", n)
	}

	// After a restart the waiting ones are not told again; a new one is.
	f.start()
	changed()
	time.Sleep(50 * time.Millisecond)
	if f.rec.count() != 3 {
		t.Fatalf("a restart told the proposals again: %+v", sent(3))
	}
	propose("d", `{"name":"after","prompt":"z"}`)
	testenv.Eventually(t, 2*time.Second, "after the restart", func() bool { return f.rec.count() == 4 })
	if n := sent(3); n.Body != "Workspace proposed: after" {
		t.Fatalf("after the restart: %+v", n)
	}
}

func TestAppleQuote(t *testing.T) {
	for in, want := range map[string]string{
		`say "hi"`:  `"say \"hi\""`,
		`a\b`:       `"a\\b"`,
		"plain":     `"plain"`,
		"line\none": "\"line\none\"",
	} {
		if got := appleQuote(in); got != want {
			t.Errorf("appleQuote(%q) = %s, want %s", in, got, want)
		}
	}
	if got := []rune(appleQuote(strings.Repeat("x", 500))); len(got) != 242 || got[240] != '…' {
		t.Errorf("long text not cut: %d runes", len(got))
	}
}

// A notification offers what can be done right in it. For leaving plan
// mode in a guarded project it leaves out allow_always (auto, bypass):
// that needs a confirmation a notification button cannot give.
// The error first, then the reset; a waiting session with a
// nearly full context says the next turn may compact.
func TestComposeRateLimitAndFullContext(t *testing.T) {
	f := newFixture(t, "0s", nil)
	n := &Notifier{Store: f.st, Config: func() *config.Config { return f.cfg }}
	ws := store.Workspace{ID: "w", ProjectID: "p", Name: "main"}
	resets := time.Date(2026, 12, 5, 14, 20, 0, 0, time.Local).Unix()
	msg := n.compose(ws, store.Session{ID: "s", State: attention.RateLimited, LastError: "Rate limit reached for claude-opus-5-5", RateLimitResetsAt: resets})
	if msg.Body != "Rate limited: Rate limit reached for claude-opus-5-5 – resets at 14:20" {
		t.Errorf("rate limit: %q", msg.Body)
	}
	// each line also as a message a client translates
	if got := fmt.Sprint(msg.Lines); got != fmt.Sprintf("[{rate_limited map[error:Rate limit reached for claude-opus-5-5 resets_at:%d]}]", resets) {
		t.Errorf("rate limit lines: %s", got)
	}
	msg = n.compose(ws, store.Session{ID: "s", State: attention.AwaitingInput, LastSummary: "Should I?", ContextUsed: 184_000, ContextSize: 200_000})
	if !strings.HasSuffix(msg.Body, "\nContext 92 % – the next turn may compact. Answer or start fresh.") {
		t.Errorf("full context: %q", msg.Body)
	}
	if got := fmt.Sprint(msg.Lines); got != "[{waiting_for_input map[summary:Should I?]} {context_full map[percent:92]}]" {
		t.Errorf("full context lines: %s", got)
	}
	// sulky's own error by its id, an agent's as text
	msg = n.compose(ws, store.Session{ID: "s", State: attention.Error, LastError: "harness exited unexpectedly (code 3)", LastErrorMessage: say.New(say.HarnessExited, "code", "3")})
	if got := fmt.Sprint(msg.Lines); got != "[{harness_exited map[code:3]}]" {
		t.Errorf("error lines: %s", got)
	}
	msg = n.compose(ws, store.Session{ID: "s", State: attention.Error, LastError: "prompt: overloaded"})
	if got := fmt.Sprint(msg.Lines); got != "[{error map[error:prompt: overloaded]}]" {
		t.Errorf("agent error lines: %s", got)
	}
	msg = n.compose(ws, store.Session{ID: "s", State: attention.AwaitingInput, ContextUsed: 150_000, ContextSize: 200_000})
	if strings.Contains(msg.Body, "Context") {
		t.Errorf("75 %% says nothing about the context: %q", msg.Body)
	}
	msg = n.compose(ws, store.Session{ID: "s", State: attention.Running, ContextUsed: 190_000, ContextSize: 200_000})
	if strings.Contains(msg.Body, "Context") {
		t.Errorf("only a waiting session hears about its context: %q", msg.Body)
	}
}

func TestNotificationActions(t *testing.T) {
	for _, guarded := range []bool{false, true} {
		f := newFixture(t, "0s", nil)
		if guarded {
			f.cfg.Project["p"] = config.Project{Approvals: "ask"}
			f.cfg.Harness = map[string]config.Harness{"h": {AskMode: "default", AskModes: []string{"default", "plan"}}}
		}
		sub := f.bus.Subscribe("notify")
		f.st.Apply(store.Apply{SessionID: "s", Opened: []store.Approval{{ID: "s:7", SessionID: "s", RequestSeq: 7, RPCID: "0", ToolKind: "switch_mode", Title: "Approve Plan",
			Options: `[{"optionId":"exit-plan-default","name":"Exit Plan, Keep Asking","kind":"allow_once"},{"optionId":"exit-plan-auto","name":"Exit Plan, Auto","kind":"allow_always"},{"optionId":"exit-plan-bypass","name":"Bypass","kind":"allow_always"},{"optionId":"reject","name":"Keep Planning","kind":"reject_once"}]`}}})
		f.enter(t, attention.NeedsApproval)
		var n api.Notification
		select {
		case ev := <-sub.C:
			n = ev.Data.(api.Notification)
		case <-time.After(2 * time.Second):
			t.Fatal("no notification event")
		}
		want := []string{"allow_once", "allow_always", "reject_once"}
		if guarded {
			want = []string{"allow_once", "reject_once"}
		}
		if n.ApprovalID != "s:7" || !slices.Equal(n.Actions, want) {
			t.Errorf("guarded=%v: %+v, want actions %v", guarded, n, want)
		}
		// Approve Plan names its buttons by the agent's options.
		if n.ActionTitles["allow_once"] != "Exit Plan, Keep Asking" || n.ActionTitles["reject_once"] != "Keep Planning" {
			t.Errorf("guarded=%v: action titles %v", guarded, n.ActionTitles)
		}
		if !guarded && n.ActionTitles["allow_always"] != "Exit Plan, Auto" {
			t.Errorf("the first allow_always option names the button: %v", n.ActionTitles)
		}
		if guarded && n.ActionTitles["allow_always"] != "" {
			t.Errorf("a guarded project offers no allow_always button: %v", n.ActionTitles)
		}
		f.stop()
	}
}

// A question's notification (board 318) says the question; one single
// choice of at most three options gets a button per option, by its label.
func TestComposeQuestion(t *testing.T) {
	f := newFixture(t, "0s", nil)
	n := &Notifier{Store: f.st, Config: func() *config.Config { return f.cfg }}
	ws := store.Workspace{ID: "w", ProjectID: "p", Name: "main"}
	opts := []acp.QuestionOption{{Value: "1", Label: "red"}, {Value: "2", Label: "green"}}
	f.st.Apply(store.Apply{SessionID: "s", Opened: []store.Approval{{ID: "s:7", SessionID: "s", RequestSeq: 7, RPCID: "0", ToolKind: "question",
		Title: "Which colour?", Question: &acp.Question{Fields: []acp.QuestionField{{ID: "q1", Kind: acp.FieldChoice, Question: "Which colour?", Options: opts}}}}}})
	msg := n.compose(ws, store.Session{ID: "s", State: attention.NeedsApproval})
	if msg.Short != "choose" || msg.Body != "Choose: Which colour?\nsulky answer s:7" || msg.ApprovalID != "s:7" ||
		len(msg.Lines) != 1 || msg.Lines[0].ID != say.QuestionAsked {
		t.Errorf("question: %+v", msg)
	}
	if !slices.Equal(msg.Actions, []string{"answer:0", "answer:1"}) || msg.ActionTitles["answer:1"] != "green" {
		t.Errorf("actions %v titles %v", msg.Actions, msg.ActionTitles)
	}

	if err := f.st.CreateSession(store.Session{ID: "t", WorkspaceID: "w", Harness: "h", AuthMode: "provider", Driver: "sulky", State: attention.NeedsApproval}); err != nil {
		t.Fatal(err)
	}
	if err := f.st.Apply(store.Apply{SessionID: "t", Opened: []store.Approval{{ID: "t:3", SessionID: "t", RequestSeq: 3, RPCID: "0", ToolKind: "question",
		Title: "Which colour? (+1)", Question: &acp.Question{Fields: []acp.QuestionField{{ID: "a", Kind: acp.FieldChoice, Options: opts}, {ID: "b", Kind: acp.FieldText}}}}}}); err != nil {
		t.Fatal(err)
	}
	if msg := n.compose(ws, store.Session{ID: "t", State: attention.NeedsApproval}); len(msg.Actions) != 0 || msg.Short != "choose" {
		t.Errorf("two questions get buttons: %v", msg.Actions)
	}

	// A page to open: its host in the body, no button that would accept
	// without opening it.
	if err := f.st.CreateSession(store.Session{ID: "u", WorkspaceID: "w", Harness: "h", AuthMode: "provider", Driver: "sulky", State: attention.NeedsApproval}); err != nil {
		t.Fatal(err)
	}
	link, _ := acp.ParseQuestion(acp.ElicitationParams{Mode: "url", Message: "Sign in to mcpecho to continue.", URL: "https://example.com/login"})
	if err := f.st.Apply(store.Apply{SessionID: "u", Opened: []store.Approval{{ID: "u:4", SessionID: "u", RequestSeq: 4, RPCID: "0", ToolKind: "question",
		Title: "Sign in to mcpecho to continue.", Question: link}}}); err != nil {
		t.Fatal(err)
	}
	if msg := n.compose(ws, store.Session{ID: "u", State: attention.NeedsApproval}); len(msg.Actions) != 0 ||
		msg.Body != "an MCP server asks you to open example.com: Sign in to mcpecho to continue.\nsulky answer u:4" || msg.Short != "open a page" ||
		len(msg.Lines) != 1 || msg.Lines[0].ID != say.QuestionLink || msg.Lines[0].Args["host"] != "example.com" ||
		msg.Lines[0].Args["message"] != "Sign in to mcpecho to continue." || msg.Lines[0].Args["who"] != "an MCP server" {
		t.Errorf("link: %q actions %v lines %+v", msg.Body, msg.Actions, msg.Lines)
	}

	// Somebody else asks: the body and the line name who; a confirmation
	// gets a Continue button, a page none.
	ask := func(id string, q *acp.Question, harness string) Notification {
		t.Helper()
		if err := f.st.CreateSession(store.Session{ID: id, WorkspaceID: "w", Harness: harness, AuthMode: "provider", Driver: "sulky", State: attention.NeedsApproval}); err != nil {
			t.Fatal(err)
		}
		if err := f.st.Apply(store.Apply{SessionID: id, Opened: []store.Approval{{ID: id + ":1", SessionID: id, RequestSeq: 1, RPCID: "0", ToolKind: "question",
			Title: q.Text(), Question: q}}}); err != nil {
			t.Fatal(err)
		}
		return n.compose(ws, store.Session{ID: id, Harness: harness, State: attention.NeedsApproval})
	}
	mcp := ask("m1", &acp.Question{From: acp.QuestionFromMCP, Server: "linear", Message: "Which team?", Fields: []acp.QuestionField{{ID: "team", Kind: acp.FieldChoice, Options: opts}}}, "claude")
	if mcp.Short != "choose" || mcp.Body != "linear asks: Which team?\nsulky answer m1:1" || len(mcp.Lines) != 1 ||
		mcp.Lines[0].ID != say.QuestionAsked || mcp.Lines[0].Args["who"] != "linear" || mcp.Lines[0].Args["question"] != "Which team?" ||
		!slices.Equal(mcp.Actions, []string{"answer:0", "answer:1"}) {
		t.Errorf("mcp choice: %+v", mcp)
	}
	conf, _ := acp.ParseQuestion(acp.ElicitationParams{Message: "Create the issue?", RequestedSchema: []byte(`{"type":"object","properties":{}}`)})
	conf.From, conf.Server = acp.QuestionFromMCP, "linear"
	c := ask("m2", conf, "claude")
	if c.Short != "confirm" || c.Body != "linear asks: Create the issue?\nsulky answer m2:1" || len(c.Lines) != 1 ||
		c.Lines[0].ID != say.QuestionConfirm || c.Lines[0].Args["message"] != "Create the issue?" || c.Lines[0].Args["who"] != "linear" ||
		!slices.Equal(c.Actions, []string{"answer:0"}) || c.ActionTitles["answer:0"] != "Continue" {
		t.Errorf("confirm: %+v", c)
	}
	conf2, _ := acp.ParseQuestion(acp.ElicitationParams{Message: "Continue?", RequestedSchema: []byte(`{"type":"object","properties":{}}`)})
	conf2.From = acp.QuestionFromHarness
	if c := ask("m3", conf2, "claude"); c.Body != "Claude Code asks: Continue?\nsulky answer m3:1" || c.Lines[0].Args["who"] != "Claude Code" {
		t.Errorf("harness confirm: %+v", c)
	}
	page, _ := acp.ParseQuestion(acp.ElicitationParams{Mode: "url", Message: "Sign in to linear.", URL: "https://linear.app/oauth"})
	page.From, page.Server = acp.QuestionFromMCP, "linear"
	if l := ask("m4", page, "claude"); len(l.Actions) != 0 || l.Short != "open a page" ||
		l.Body != "linear asks you to open linear.app: Sign in to linear.\nsulky answer m4:1" ||
		l.Lines[0].ID != say.QuestionLink || l.Lines[0].Args["who"] != "linear" {
		t.Errorf("mcp link: %+v", l)
	}
}

// Inside sulky.app, Notification Center posts go through the app's poster
// (as sulky, not Script Editor): the event as JSON on stdin. osascript
// stays for "not asked yet" and a failing poster; a no from macOS posts
// nothing.
func TestMacOSThroughApp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	dir := t.TempDir()
	stdin, osa, code := filepath.Join(dir, "stdin.json"), filepath.Join(dir, "osascript.log"), filepath.Join(dir, "code")
	poster := filepath.Join(dir, "Sulky")
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(poster, "#!/bin/sh\n[ \"$1\" = --post-notification ] || exit 9\ncat > "+stdin+"\nexit $(cat "+code+")\n", 0o755)
	fakeOsa := filepath.Join(dir, "osascript")
	write(fakeOsa, "#!/bin/sh\necho \"$2\" >> "+osa+"\n", 0o755)

	m := MacOS{Command: fakeOsa, App: poster}
	ev := api.Notification{Workspace: "p/main", ProjectID: "p", State: "needs_approval", Title: "sulky · p/main", Body: "Approval needed"}
	n := Notification{Title: ev.Title, Body: ev.Body, Event: &ev}
	for _, c := range []struct {
		code    string
		err     error
		viaOsa  bool
		comment string
	}{
		{"0", nil, false, "posted as sulky"},
		{"3", nil, true, "macOS has not asked yet"},
		{"4", ErrDenied, false, "off for sulky in macOS"},
		{"1", nil, true, "poster failed"},
	} {
		os.Remove(stdin)
		os.Remove(osa)
		write(code, c.code, 0o644)
		if err := m.Send(context.Background(), n); !errors.Is(err, c.err) {
			t.Fatalf("%s: err %v, want %v", c.comment, err, c.err)
		}
		var got api.Notification
		if data, err := os.ReadFile(stdin); err != nil || json.Unmarshal(data, &got) != nil || got.Workspace != "p/main" || got.State != "needs_approval" {
			t.Fatalf("%s: poster's stdin %+v %v", c.comment, got, err)
		}
		if _, err := os.Stat(osa); (err == nil) != c.viaOsa {
			t.Fatalf("%s: osascript ran = %v, want %v", c.comment, err == nil, c.viaOsa)
		}
	}
	// Without the app, or without an event, osascript as before.
	os.Remove(osa)
	if err := (MacOS{Command: fakeOsa}).Send(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(osa); err != nil {
		t.Fatal("no app: osascript did not run")
	}
}

// A failed post names the topic URL without its credentials: Go's error
// keeps the query (ntfy's ?auth=) and the user name, and it reaches the
// log and notify.test's result.
func TestNtfyErrorRedactsURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close() // nothing listens: the post fails with a *url.Error
	u := strings.Replace(srv.URL, "http://", "http://usersecret:pwsecret@", 1) + "/t?auth=QmFzaWNzZWNyZXQ"
	err := (&Ntfy{URL: u}).Send(context.Background(), Notification{Title: "t", Short: "s", Priority: "default"})
	if err == nil {
		t.Fatal("a post to a closed server succeeded")
	}
	if s := err.Error(); strings.Contains(s, "secret") || strings.Contains(s, "QmFz") || !strings.Contains(s, "auth=***") {
		t.Fatalf("error keeps credentials: %s", s)
	}
}

// A token is sent as a bearer token and wins over user info in the URL.
func TestNtfyBearer(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header.Get("Authorization") }))
	defer srv.Close()
	n := Notification{Title: "t", Short: "s", Priority: "default"}
	withInfo := strings.Replace(srv.URL, "http://", "http://u:p@", 1)
	if err := (&Ntfy{URL: srv.URL, Token: "tk"}).Send(context.Background(), n); err != nil || got != "Bearer tk" {
		t.Fatalf("bearer: %q %v", got, err)
	}
	if err := (&Ntfy{URL: withInfo, Token: "tk"}).Send(context.Background(), n); err != nil || got != "Bearer tk" {
		t.Fatalf("bearer over user info: %q %v", got, err)
	}
	if err := (&Ntfy{URL: withInfo}).Send(context.Background(), n); err != nil || !strings.HasPrefix(got, "Basic ") {
		t.Fatalf("user info alone: %q %v", got, err)
	}
	if err := (&Ntfy{URL: srv.URL}).Send(context.Background(), n); err != nil || got != "" {
		t.Fatalf("no auth: %q %v", got, err)
	}
}
