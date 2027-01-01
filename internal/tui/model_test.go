package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/workspace"
)

// A subagent's message must not run into the agent's, which arrives in the
// same stream with child sessions.
func TestAppendEntryKeepsSubagentMessages(t *testing.T) {
	tr := &transcript{}
	appendEntry(tr, attention.Entry{Seq: 1, Kind: attention.KindMessage, Text: "agent "}, "")
	appendEntry(tr, attention.Entry{Seq: 2, Kind: attention.KindMessage, Text: "child ", Subagent: "agent-1", Parent: "agent-1"}, "")
	appendEntry(tr, attention.Entry{Seq: 3, Kind: attention.KindMessage, Text: "more", Subagent: "agent-1", Parent: "agent-1"}, "")
	if len(tr.entries) != 2 || tr.entries[1].Text != "child more" || tr.entries[0].Text != "agent " {
		t.Fatalf("entries = %+v", tr.entries)
	}
}

// The agent's message stays one while a running subagent's entries come
// between its chunks, as long as they name the same message.
func TestAppendEntryJoinsInterleavedMessage(t *testing.T) {
	tr := &transcript{}
	msg := func(seq int64, sub, id, text string) {
		appendEntry(tr, attention.Entry{Seq: seq, Kind: attention.KindMessage, Text: text, Subagent: sub}, id)
	}
	msg(1, "", "m1", "| 1 | X-15 | 7.2")
	msg(2, "agent-1", "", "a")
	msg(3, "", "m1", "74 km/h |")
	appendEntry(tr, attention.Entry{Seq: 4, Kind: attention.KindToolCall, Text: "Run ls", Subagent: "agent-1"}, "")
	msg(5, "", "m1", " done")
	msg(6, "agent-1", "", "b")
	msg(7, "", "m2", "next")
	var got []string
	for _, e := range tr.entries {
		got = append(got, e.Subagent+"="+e.Text)
	}
	if want := []string{"=| 1 | X-15 | 7.274 km/h | done", "agent-1=a", "agent-1=Run ls", "agent-1=b", "=next"}; !slices.Equal(got, want) {
		t.Fatalf("entries = %q, want %q", got, want)
	}
}

type call struct {
	method string
	params string
}

type fakeConn struct {
	mu     sync.Mutex
	calls  []call
	events chan api.Event
	data   map[string]any // method → result
	fail   func(method, params string) error
}

func (f *fakeConn) Call(ctx context.Context, method string, params, result any) error {
	p, _ := json.Marshal(params)
	f.mu.Lock()
	f.calls = append(f.calls, call{method, string(p)})
	res := f.data[method]
	fail := f.fail
	f.mu.Unlock()
	if fail != nil {
		if err := fail(method, string(p)); err != nil {
			return err
		}
	}
	if result != nil && res != nil {
		b, _ := json.Marshal(res)
		return json.Unmarshal(b, result)
	}
	return nil
}
func (f *fakeConn) Events() <-chan api.Event { return f.events }
func (f *fakeConn) Close() error             { return nil }

func (f *fakeConn) find(method string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if c.method == method {
			out = append(out, c.params)
		}
	}
	return out
}

func fixture() *fakeConn {
	now := galleryNow.UnixMilli() // the test models' clock
	p := store.Project{ID: "shop", Name: "Shop"}
	main := store.Workspace{ID: "w1", ProjectID: "shop", Name: "main", Kind: "main", State: store.WSReady, PortBase: 20000,
		Repos: []store.WorkspaceRepo{{RepoID: "shop/site", IsGit: true, Branch: "main"}}}
	feat := store.Workspace{ID: "w2", ProjectID: "shop", Name: "feat", Title: "Add the header", Kind: "worktree", State: store.WSReady, PortBase: 20010,
		Repos: []store.WorkspaceRepo{{RepoID: "shop/site", IsWorktree: true, Branch: "sulky/feat", Base: "main", Ahead: 2, Added: 12, Deleted: 3}}}
	s1 := store.Session{ID: "s1", WorkspaceID: "w1", Harness: "claude", AuthMode: "subscription", State: attention.NeedsApproval, StateSince: now - 120000, LastSummary: "⏸ Run npm test"}
	s2 := store.Session{ID: "s2", WorkspaceID: "w2", Harness: "claude", AuthMode: "subscription", State: attention.Running, StateSince: now, LastSummary: "working"}
	ap := store.Approval{ID: "s1:9", SessionID: "s1", Title: "Run npm test", Detail: "npm test", ToolKind: "execute"}
	return &fakeConn{
		events: make(chan api.Event),
		data: map[string]any{
			api.MStatus: api.StatusResult{
				Projects: []api.ProjectSummary{{ID: "shop", Name: "Shop", State: attention.NeedsApproval, Label: "1 running · 1 approval",
					Counts: map[string]int{attention.Running: 1, attention.NeedsApproval: 1}}},
				Rows: []api.BoardRow{
					{Project: p, Workspace: main, Session: &s1, Approvals: []store.Approval{ap}},
					{Project: p, Workspace: feat, Session: &s2},
				},
			},
			api.MInboxList: api.InboxResult{Entries: []api.InboxEntry{{ProjectID: "shop", Workspace: "shop/main", SessionID: "s1", State: attention.NeedsApproval, Since: s1.StateSince, Approvals: []store.Approval{ap}}}},
			api.MSessionTranscript: api.SessionTranscriptResult{Entries: []attention.Entry{
				{Seq: 1, Kind: attention.KindPrompt, Text: "run the tests"},
				{Seq: 2, Kind: attention.KindMessage, Text: "I'll run them now."},
				{Seq: 3, Kind: attention.KindPermission, Text: "Run npm test"},
			}},
			api.MWorkspaceDiff: []workspace.RepoDiff{{Repo: "shop/site", Base: "main", Branch: "sulky/feat", Files: []string{"a.go"}, Stat: " a.go | 1 +\n 1 file changed, 1 insertion(+)\n", Patch: "diff --git a/a.go b/a.go\n+added line\n"}},
		},
	}
}

// Even an in-memory snapshot can take time under the race detector.
// Bound the wait for a stuck command without losing a slow reply.
const driveWait = 5 * time.Second

// blocks identifies the event wait (no test sends on the fake
// connection's channel) and the cursor blink. Neither drives the test.
// A tea.Cmd carries only its function, so identify them by their code.
func blocks(c tea.Cmd) bool {
	name := runtime.FuncForPC(reflect.ValueOf(c).Pointer()).Name()
	return strings.Contains(name, "waitEvent.func") || strings.Contains(name, "cursor.(*Model).Blink.func")
}

func TestDriveSkipsBlockingCommands(t *testing.T) {
	m := newTestModel(nil)
	for _, cmd := range []tea.Cmd{waitEvent(&fakeConn{}), m.input.Focus(), m.ta.Focus()} {
		if cmd != nil && !blocks(cmd) {
			t.Errorf("drive would wait for %s", runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name())
		}
	}
}

// testAfter stands in for tea.Tick: a timer shorter than 300 ms fires at
// once, a longer one never (a test never waits it out).
func testAfter(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	if d >= 300*time.Millisecond {
		return nil
	}
	return func() tea.Msg { return fn(time.Now()) }
}

// newTestModel is New with timers that drive need not wait for.
func newTestModel(dial Dialer) *Model {
	m := New(dial, nil)
	m.after = testAfter
	m.now = func() time.Time { return galleryNow } // the staged data's clock
	m.openURL = func(string) error { return errors.New("no browser in tests") }
	return m
}

// drive runs commands and feeds their messages back into the model, in
// order. Each batch runs concurrently and shares one deadline.
func drive(t *testing.T, m *Model, cmd tea.Cmd, depth int) {
	t.Helper()
	driveAll(t, m, []tea.Cmd{cmd}, depth)
}

func driveAll(t *testing.T, m *Model, cmds []tea.Cmd, depth int) {
	t.Helper()
	if depth > 6 {
		return
	}
	results := make([]chan tea.Msg, len(cmds))
	for i, c := range cmds {
		if c == nil || blocks(c) {
			continue
		}
		ch := make(chan tea.Msg, 1)
		results[i] = ch
		go func() { ch <- c() }()
	}
	expired := make(chan struct{})
	timer := time.AfterFunc(driveWait, func() { close(expired) })
	defer timer.Stop()
	for i, ch := range results {
		if ch == nil {
			continue
		}
		var msg tea.Msg
		select {
		case msg = <-ch:
		default:
			select {
			case msg = <-ch:
			case <-expired:
				name := runtime.FuncForPC(reflect.ValueOf(cmds[i]).Pointer()).Name()
				t.Fatalf("TUI command %s did not finish within %s", name, driveWait)
			}
		}
		switch msg := msg.(type) {
		case nil:
		case tea.BatchMsg:
			driveAll(t, m, msg, depth+1)
		default:
			_, next := m.Update(msg)
			driveAll(t, m, []tea.Cmd{next}, depth+1)
		}
	}
}

func key(t *testing.T, m *Model, keys ...string) {
	t.Helper()
	for _, k := range keys {
		_, cmd := m.Update(kp(k))
		drive(t, m, cmd, 0)
	}
}

func setup(t *testing.T) (*Model, *fakeConn) {
	f := fixture()
	m := newTestModel(func() (Conn, error) { return f, nil })
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drive(t, m, m.Init(), 0)
	return m, f
}

func TestOverviewAndApprove(t *testing.T) {
	m, f := setup(t)
	v := m.render()
	for _, want := range []string{"needs you 1", "Needs you (1)", "APPROVAL", "your folder · shop", "Projects", "▼ shop", "1 approval · 1 running", "Add the header", "run the tests", "I'll run them now.", "a allow · A always · x deny"} {
		if !strings.Contains(v, want) {
			t.Errorf("overview misses %q\n%s", want, v)
		}
	}
	key(t, m, "a")
	got := f.find(api.MApprovalDecide)
	if len(got) != 1 || !strings.Contains(got[0], `"id":"s1:9"`) || !strings.Contains(got[0], `"decision":"allow_once"`) {
		t.Fatalf("approve call: %v", got)
	}
	key(t, m, "x")
	if got := f.find(api.MApprovalDecide); len(got) != 2 || !strings.Contains(got[1], "reject_once") {
		t.Fatalf("deny call: %v", got)
	}
}

func TestPromptInput(t *testing.T) {
	m, f := setup(t)
	key(t, m, "p")
	if m.mode != inputPrompt {
		t.Fatal("prompt input not opened")
	}
	for _, r := range "hello there" {
		m.Update(kp(string(r)))
	}
	key(t, m, "enter")
	got := f.find(api.MSessionPrompt)
	if len(got) != 1 || !strings.Contains(got[0], `"text":"hello there"`) || !strings.Contains(got[0], `"session":"s1"`) {
		t.Fatalf("prompt call: %v", got)
	}
	// esc cancels input without sending
	key(t, m, "p", "x", "esc")
	if len(f.find(api.MSessionPrompt)) != 1 || m.mode != inputNone {
		t.Fatal("esc must cancel")
	}
}

func TestLiveEventsAndRefresh(t *testing.T) {
	m, f := setup(t)
	ev := func(seq int64, kind, text, method string) api.Event {
		return api.Event{Type: bus.SessionEvent, SessionID: "s1", Data: supervisor.SessionEventData{Seq: seq, Kind: kind, Text: text, Summary: text, Method: method}}
	}
	m.Update(eventMsg{ev(4, attention.KindMessage, "Tests ", "agent_message_chunk")})
	m.Update(eventMsg{ev(5, attention.KindMessage, "passed.", "agent_message_chunk")})
	m.Update(eventMsg{ev(5, attention.KindMessage, "dup", "agent_message_chunk")}) // already seen
	if !strings.Contains(m.render(), "Tests passed.") || strings.Contains(m.render(), "dup") {
		t.Fatalf("live chunks not merged:\n%s", m.render())
	}
	before := len(f.find(api.MStatus))
	_, cmd := m.Update(eventMsg{api.Event{Type: bus.SessionStateChanged, SessionID: "s1"}})
	drive(t, m, cmd, 0)
	if len(f.find(api.MStatus)) != before+1 {
		t.Fatal("state change must trigger a snapshot refresh")
	}
}

func TestDetailAndDiff(t *testing.T) {
	m, f := setup(t)
	key(t, m, "enter")
	if m.view != viewBoard || m.scope != "shop" {
		t.Fatal("enter should narrow to the project and open its Board")
	}
	v := m.render()
	for _, want := range []string{"│ shop", "▶ your folder", "Add the header  running", "direct main", "sulky/feat ↑2 +12 −3"} {
		if !strings.Contains(v, want) {
			t.Errorf("detail misses %q\n%s", want, v)
		}
	}
	key(t, m, "l")
	if it, _ := m.selected(); it.ref != "shop/feat" {
		t.Fatalf("pane switch: %s", it.ref)
	}
	key(t, m, "d")
	if m.view != viewDiff || !strings.Contains(m.render(), "+added line") {
		t.Fatalf("diff view:\n%s", m.render())
	}
	if p := f.find(api.MWorkspaceDiff); !strings.Contains(p[len(p)-1], `"workspace":"shop/feat"`) || !strings.Contains(p[len(p)-1], `"patch":true`) {
		t.Fatalf("diff call %v", p)
	}
	key(t, m, "esc")
	if m.view != viewBoard {
		t.Fatal("esc from diff returns to the Board")
	}
	key(t, m, "esc")
	if m.view != viewBoard || m.scope != "" {
		t.Fatal("esc widens the Board to every project")
	}
	key(t, m, "esc")
	if m.view != viewOverview {
		t.Fatal("esc on every project returns to the Inbox")
	}
}

func TestConfirmStopAndNarrow(t *testing.T) {
	m, f := setup(t)
	key(t, m, "s")
	if m.mode != inputConfirm || !strings.Contains(m.render(), "stop the agent in your folder?") {
		t.Fatal("stop must ask for confirmation")
	}
	key(t, m, "n")
	if len(f.find(api.MSessionStop)) != 0 {
		t.Fatal("declined stop must not call the API")
	}
	key(t, m, "s", "y")
	if len(f.find(api.MSessionStop)) != 1 {
		t.Fatal("confirmed stop must call the API")
	}
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	for i, l := range strings.Split(m.render(), "\n") {
		if w := len([]rune(stripANSI(l))); w > 70 {
			t.Fatalf("line %d too wide (%d): %q", i, w, l)
		}
	}
}

func TestDisconnected(t *testing.T) {
	m := newTestModel(func() (Conn, error) { return nil, context.DeadlineExceeded })
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	drive(t, m, m.Init(), 0)
	if !strings.Contains(m.render(), "daemon not reachable") {
		t.Fatalf("view:\n%s", m.render())
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	esc := false
	for _, r := range s {
		switch {
		case r == '\x1b':
			esc = true
		case esc && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'):
			esc = false
		case !esc:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func TestNoDuplicateAfterMergedHistory(t *testing.T) {
	m, _ := setup(t)
	// History reported up to seq 10 (a merged message may have started at 2).
	m.Update(transcriptMsg{sessionID: "s1", entries: []attention.Entry{{Seq: 2, Kind: attention.KindMessage, Text: "Hello world"}}, lastSeq: 10})
	m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "s1", Data: supervisor.SessionEventData{Seq: 7, Kind: attention.KindMessage, Text: " world"}}})
	m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "s1", Data: supervisor.SessionEventData{Seq: 11, Kind: attention.KindMessage, Text: "!"}}})
	if txt := m.transcripts["s1"].entries[0].Text; txt != "Hello world!" {
		t.Fatalf("got %q", txt)
	}
}

// p on an idle workspace starts its agent; @harness picks another.
func TestStartWithHarnessPrefixAndBadges(t *testing.T) {
	m, f := setup(t)
	idle(f, "s2")
	drive(t, m, m.fetchSnapshot(), 0)
	pick(m, "board", "shop/feat")
	if v := stripANSI(m.render()); !strings.Contains(v, "idle – p") {
		t.Fatalf("an idle workspace must say p starts it:\n%s", v)
	}
	f.data[api.MSessionStart] = store.Session{ID: "s9", Harness: "opencode", AuthMode: "provider", Warnings: []string{"careful"}}
	key(t, m, "p")
	if m.mode != inputStart || !strings.Contains(m.composeLabel, "starts the agent") {
		t.Fatalf("p on an idle workspace: mode %v, label %q", m.mode, m.composeLabel)
	}
	typeText(m, "@opencode fix it")
	key(t, m, "enter")
	got := f.find(api.MSessionStart)
	if len(got) != 1 || !strings.Contains(got[0], `"harness":"opencode"`) || !strings.Contains(got[0], `"prompt":"fix it"`) || !strings.Contains(got[0], `"workspace":"shop/feat"`) {
		t.Fatalf("start call: %v", got)
	}
	if !m.flashErr || !strings.Contains(m.flash, "careful") {
		t.Fatalf("warning not shown: %q", m.flash)
	}
	s := store.Session{Harness: "claude", AdapterVersion: "@agentclientprotocol/claude-agent-acp@0.113.0", AuthMode: "api_key"}
	if b := stripANSI(metaLine(s)); b != "claude 0.113.0 · API key $" {
		t.Fatalf("meta line %q", b)
	}
}

// idle ends session id in the fixture's status.
func idle(f *fakeConn, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.data[api.MStatus].(api.StatusResult)
	rows := append([]api.BoardRow(nil), st.Rows...)
	for i, r := range rows {
		if r.Session != nil && r.Session.ID == id {
			s := *r.Session
			s.State, s.EndedAt = attention.Stopped, galleryNow.UnixMilli()
			rows[i].Session = &s
		}
	}
	st.Rows = rows
	f.data[api.MStatus] = st
}

func TestCommitAndPRKeys(t *testing.T) {
	m, f := setup(t)
	f.data[api.MWorkspaceCommit] = api.WorkspaceCommitResult{Commits: []workspace.RepoCommit{{Repo: "shop/site", Commit: "abc123", Files: []string{"a.go"}}}}
	f.data[api.MWorkspacePR] = api.WorkspacePRResult{PRs: []api.RepoPR{{Repo: "shop/site", Number: 7, URL: "https://github.com/acme/site/pull/7", Created: true}}}
	key(t, m, "enter", "l") // detail view, pane shop/feat (worktree)
	if it, _ := m.selected(); it.ref != "shop/feat" {
		t.Fatalf("selected %s", it.ref)
	}
	f.data[api.MWorkspaceCommitCheck] = api.WorkspaceCommitResult{DryRun: true, Trailers: []string{"Assisted-by: fake m1"}, Commits: []workspace.RepoCommit{{Repo: "shop/site", Files: []string{"a.go"}, Excluded: []string{".env"}}}}
	key(t, m, "C")
	if got := f.find(api.MWorkspaceCommitCheck); len(got) != 1 || len(f.find(api.MWorkspaceCommit)) != 0 {
		t.Fatalf("the composer must ask for a dry run (commit_check), never commit: %v", got)
	}
	if m.composeNote != "1 file · leaves out .env (copy_files) · Assisted-by: fake m1" || !strings.Contains(m.render(), "leaves out .env") {
		t.Fatalf("commit preview: %q", m.composeNote)
	}
	f.data[api.MWorkspaceCommit] = api.WorkspaceCommitResult{Commits: []workspace.RepoCommit{{Repo: "shop/site", Commit: "abc123", Files: []string{"a.go"}}}}
	for _, r := range "Add header" {
		m.Update(kp(string(r)))
	}
	key(t, m, "enter")
	if got := f.find(api.MWorkspaceCommit); len(got) != 1 || !strings.Contains(got[0], `"message":"Add header"`) || !strings.Contains(got[0], `"workspace":"shop/feat"`) || strings.Contains(got[0], "dry_run") {
		t.Fatalf("commit call %v", got)
	}
	if !strings.Contains(m.flash, "abc123") {
		t.Fatalf("flash %q", m.flash)
	}
	key(t, m, "P", "y")
	if got := f.find(api.MWorkspacePR); len(got) != 1 || !strings.Contains(m.flash, "pull/7") {
		t.Fatalf("pr call %v flash %q", got, m.flash)
	}
	// A workspace without git has nothing to commit.
	f.mu.Lock()
	st := f.data[api.MStatus].(api.StatusResult)
	rows := append([]api.BoardRow(nil), st.Rows...)
	rows[0].Workspace.Repos = []store.WorkspaceRepo{{RepoID: "shop/site"}}
	st.Rows = rows
	f.data[api.MStatus] = st
	f.mu.Unlock()
	drive(t, m, m.fetchSnapshot(), 0)
	key(t, m, "h", "C")
	if !m.flashErr || !strings.Contains(m.flash, "no git repo") {
		t.Fatalf("a commit without git must be refused in the UI: %q", m.flash)
	}
}

type partialPRConn struct{ *fakeConn }

func (c partialPRConn) Call(ctx context.Context, method string, params, result any) error {
	if method == api.MWorkspacePR {
		*result.(*api.WorkspacePRResult) = api.WorkspacePRResult{
			PRs: []api.RepoPR{{Repo: "shop/site", Number: 7, URL: "https://github.com/acme/site/pull/7", Created: true}},
		}
		return errors.New("shop/api: forge unavailable")
	}
	return c.fakeConn.Call(ctx, method, params, result)
}

func TestPRKeyShowsPartialResult(t *testing.T) {
	m, f := setup(t)
	m.setConn(partialPRConn{f})
	key(t, m, "enter", "l", "P", "y")
	if !m.flashErr || !strings.Contains(m.flash, "pull/7") || !strings.Contains(m.flash, "forge unavailable") {
		t.Fatalf("want both the open PR and the error, got %q", m.flash)
	}
}

// gatedPRConn holds workspace.pr until release is closed, so a test can
// press keys while the request is in flight.
type gatedPRConn struct {
	*fakeConn
	release chan struct{}
}

func (c gatedPRConn) Call(ctx context.Context, method string, params, result any) error {
	if method == api.MWorkspacePR {
		<-c.release
	}
	return c.fakeConn.Call(ctx, method, params, result)
}

// pressY answers the open confirmation with y and returns what the request
// will answer, without waiting for it.
func pressY(m *Model) <-chan tea.Msg {
	_, cmd := m.Update(kp("y"))
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	return done
}

// While workspace.pr runs, the status line says so, and P or x on the same
// workspace only say it again: nothing goes to the daemon twice.
func TestPRKeyWhileItRuns(t *testing.T) {
	for _, tc := range []struct {
		name, running string
		proposal      bool
	}{
		{"push", "pushing Add the header…", false},
		{"proposal", "opening pull request “Round the tax per order”…", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f := setup(t)
			gate := gatedPRConn{f, make(chan struct{})}
			m.setConn(gate)
			f.data[api.MWorkspacePR] = api.WorkspacePRResult{PRs: []api.RepoPR{{Repo: "shop/site", Number: 7, URL: "https://github.com/acme/site/pull/7", Created: true}}}
			key(t, m, "enter", "l")
			if tc.proposal {
				m.inbox = append(m.inbox, api.InboxEntry{ID: "proposal:feat", Workspace: "shop/feat", Review: &api.InboxReview{Kind: api.ReviewPRProposed, Title: "Round the tax per order"}})
				m.rebuild()
			}
			key(t, m, "P")
			done := pressY(m)
			if m.flash != tc.running || !m.flashBusy || m.flashErr || !m.openingPR["shop/feat"] {
				t.Fatalf("while it runs: flash %q busy %v err %v opening %v", m.flash, m.flashBusy, m.flashErr, m.openingPR)
			}
			if !strings.Contains(m.footer(), tc.running) {
				t.Fatalf("footer %q", m.footer())
			}
			word := "pushing"
			if tc.proposal {
				word = "opening"
			}
			// A second P asks nothing and sends nothing; x on a proposal too.
			for _, k := range []string{"P", "x"} {
				if k == "x" && !tc.proposal {
					continue
				}
				m.flash = ""
				key(t, m, k)
				if m.mode != inputNone || m.flash != "already "+word+"…" || !m.flashBusy || m.flashErr {
					t.Fatalf("%s meanwhile: mode %v flash %q busy %v err %v", k, m.mode, m.flash, m.flashBusy, m.flashErr)
				}
			}
			close(gate.release)
			msg := <-done
			if _, cmd := m.Update(msg); cmd != nil {
				drive(t, m, cmd, 0)
			}
			if got := f.find(api.MWorkspacePR); len(got) != 1 {
				t.Fatalf("pr calls %v", got)
			}
			if len(m.openingPR) != 0 || m.flashBusy || m.flashErr || !strings.Contains(m.flash, "pull/7") {
				t.Fatalf("after: flash %q busy %v err %v opening %v", m.flash, m.flashBusy, m.flashErr, m.openingPR)
			}
		})
	}
}

// A failed open clears the in-flight mark too, and the next P asks again.
func TestPRKeyFailureAllowsRetry(t *testing.T) {
	m, f := setup(t)
	f.fail = func(method, _ string) error {
		if method == api.MWorkspacePR {
			return errors.New("push failed in web: rejected")
		}
		return nil
	}
	key(t, m, "enter", "l", "P", "y")
	if !m.flashErr || m.flash != "push failed in web: rejected" || len(m.openingPR) != 0 {
		t.Fatalf("flash %q err %v opening %v", m.flash, m.flashErr, m.openingPR)
	}
	key(t, m, "P")
	if m.mode != inputConfirm {
		t.Fatalf("a second P after the failure must ask again, mode %v", m.mode)
	}
}

// After a resync (the daemon dropped events for this client) the board and
// every loaded transcript are fetched again.
func TestResyncReloads(t *testing.T) {
	m, f := setup(t)
	if len(f.find(api.MSessionTranscript)) == 0 {
		t.Fatal("setup should have loaded a transcript")
	}
	status, transcripts := len(f.find(api.MStatus)), len(f.find(api.MSessionTranscript))
	_, cmd := m.Update(eventMsg{api.Event{Type: bus.Resync}})
	drive(t, m, cmd, 0)
	if len(f.find(api.MStatus)) <= status || len(f.find(api.MSessionTranscript)) <= transcripts {
		t.Fatalf("resync: status %d→%d, transcript %d→%d", status, len(f.find(api.MStatus)), transcripts, len(f.find(api.MSessionTranscript)))
	}
	if !strings.Contains(m.render(), "shop") {
		t.Fatalf("view after resync:\n%s", m.render())
	}
}

// A failed session subscribe must not leave the pane marked as subscribed:
// the command reports it and Update drops the mark, so the next rebuild
// subscribes again.
func TestSubscribeFailedClearsSubscribed(t *testing.T) {
	m, f := setup(t)
	// A subscribe that fails: the command reports it instead of loading a
	// transcript.
	delete(m.subscribed, "s2")
	delete(m.transcripts, "s2")
	f.fail = func(method, _ string) error {
		if method == api.MSubscribe {
			return errors.New("subscribe failed")
		}
		return nil
	}
	msg := m.loadTranscript("s2")()
	failed, ok := msg.(subscribeFailedMsg)
	if !ok || failed.id != "s2" {
		t.Fatalf("failed subscribe: %+v", msg)
	}
	if !m.subscribed["s2"] {
		t.Fatal("loadTranscript marks the session subscribed before trying")
	}
	// Update drops the mark: the next rebuild subscribes again.
	m.Update(msg)
	if m.subscribed["s2"] {
		t.Fatal("subscribeFailedMsg must drop the subscribed mark")
	}
	// The same for a mark set by hand.
	m.subscribed["s1"] = true
	m.Update(subscribeFailedMsg{id: "s1"})
	if m.subscribed["s1"] {
		t.Fatal("subscribeFailedMsg must drop the subscribed mark")
	}
}

// typeText sends text to an open input.
func typeText(m *Model, s string) {
	for _, r := range s {
		m.Update(kp(string(r)))
	}
}

// selectRef moves the selection to the board row of ref.
func selectRef(t *testing.T, m *Model, ref string) {
	t.Helper()
	for range len(m.items) + 1 {
		if it, ok := m.selected(); ok && it.ref == ref && it.section != "inbox" {
			return
		}
		key(t, m, "j")
	}
	t.Fatalf("no board row %s", ref)
}

func lastCall(f *fakeConn, method string) string {
	c := f.find(method)
	if len(c) == 0 {
		return ""
	}
	return c[len(c)-1]
}

// The keys TestOverviewAndApprove and friends leave out.
func TestMoreKeys(t *testing.T) {
	m, f := setup(t)

	key(t, m, "A") // allow always (inbox entry of shop/main is selected)
	if c := lastCall(f, api.MApprovalDecide); !strings.Contains(c, `"decision":"allow_always"`) || !strings.Contains(c, `"s1:9"`) {
		t.Fatalf("A: %q", c)
	}

	key(t, m, "?")
	if m.view != viewHelp || !strings.Contains(m.render(), "move the selection") {
		t.Fatalf("help view:\n%s", m.render())
	}
	key(t, m, "x") // any key but the scroll keys closes help, and is not a decision
	if m.view != viewOverview || strings.Contains(lastCall(f, api.MApprovalDecide), "reject") {
		t.Fatal("key in help must only close it")
	}

	// On a short terminal help scrolls, and its footer says how it closes.
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	key(t, m, "?", "j", "j")
	if v := m.render(); m.view != viewHelp || m.helpScroll != 2 || !strings.Contains(v, "? or esc closes") || !strings.Contains(v, "lines 3–19 of") {
		t.Fatalf("j must scroll help (at %d):\n%s", m.helpScroll, v)
	}
	key(t, m, "G", "j")
	if lines, rows := m.helpPage(); m.helpScroll != len(lines)-rows {
		t.Fatalf("G, j: help at %d, want the end %d", m.helpScroll, len(lines)-rows)
	}
	key(t, m, "q")
	if m.view != viewOverview {
		t.Fatal("q must close help")
	}
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	before := len(f.find(api.MStatus))
	key(t, m, "g")
	if len(f.find(api.MStatus)) != before+1 {
		t.Fatal("g must refresh")
	}

	selectRef(t, m, "shop/feat") // running session s2
	key(t, m, "c")
	if c := lastCall(f, api.MSessionCancel); !strings.Contains(c, `"session":"s2"`) {
		t.Fatalf("c: %q", c)
	}
	key(t, m, "R")
	if !m.flashErr || !strings.Contains(m.flash, "nothing to reclaim") {
		t.Fatalf("R on an active session: %q", m.flash)
	}
	key(t, m, "H", "y")
	if c := lastCall(f, api.MSessionHandoff); !strings.Contains(c, `"session":"s2"`) {
		t.Fatalf("H: %q", c)
	}
	key(t, m, "o")
	if c := lastCall(f, api.MWorkspaceOpen); !strings.Contains(c, `"workspace":"shop/feat"`) {
		t.Fatalf("o: %q", c)
	}

	key(t, m, "N")
	if m.mode != inputNewForm || m.form == nil || m.form.project() != "shop" {
		t.Fatal("N must open the form in the selection's project")
	}
	typeText(m, "fix the header")
	key(t, m, "enter")
	if c := lastCall(f, api.MWorkspaceCreate); !strings.Contains(c, `"project":"shop"`) || !strings.Contains(c, `"prompt":"fix the header"`) || strings.Contains(c, `"name"`) || strings.Contains(c, `"dry_run"`) {
		t.Fatalf("N: %q", c)
	}

	key(t, m, "n") // back to what waits
	if it, _ := m.selected(); it.section != "inbox" {
		t.Fatalf("n selects the inbox entry, got %+v", it.ref)
	}
	key(t, m, "tab")
	if it, _ := m.selected(); it.section == "inbox" {
		t.Fatal("tab jumps to the next section")
	}

	key(t, m, "enter", "l") // the Board, second workspace
	if m.view != viewBoard || m.boardSel != 1 {
		t.Fatalf("board selection %d", m.boardSel)
	}
	key(t, m, "q")
	if m.view != viewOverview {
		t.Fatal("q leaves the Board")
	}
}

func TestDiffScrolling(t *testing.T) {
	m, f := setup(t)
	var patch strings.Builder
	for i := range 50 {
		fmt.Fprintf(&patch, "+line %d\n", i)
	}
	f.mu.Lock()
	f.data[api.MWorkspaceDiff] = []workspace.RepoDiff{{Repo: "shop/site", Base: "main", Branch: "sulky/feat", Files: []string{"a.go"}, Patch: patch.String()}}
	f.mu.Unlock()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	selectRef(t, m, "shop/feat")
	key(t, m, "d")
	if m.view != viewDiff {
		t.Fatal("d opens the diff")
	}
	key(t, m, "j", "j")
	if m.diffScroll != 2 {
		t.Fatalf("j: %d", m.diffScroll)
	}
	key(t, m, "G")
	end := m.diffScroll
	if end == 0 || end != len(m.diffLines)-(m.height-4) {
		t.Fatalf("G: %d of %d", end, len(m.diffLines))
	}
	key(t, m, "j")
	if m.diffScroll != end {
		t.Fatal("scrolling past the end")
	}
	key(t, m, "g")
	if m.diffScroll != 0 {
		t.Fatal("g goes to the top")
	}
	key(t, m, "k")
	if m.diffScroll != 0 {
		t.Fatal("scrolling before the top")
	}
	key(t, m, "esc")
	if m.view == viewDiff {
		t.Fatal("esc closes the diff")
	}
}

// A paste is its own message in Bubble Tea v2: it goes into the field that
// has the focus, line breaks included, and outside one it does nothing (a
// pasted q does not quit).
func TestPaste(t *testing.T) {
	m, f := setup(t)
	selectRef(t, m, "shop/feat")
	before := m.render()
	if _, cmd := m.Update(tea.PasteMsg{Content: "q"}); cmd != nil || m.render() != before {
		t.Fatal("a paste outside a field did something")
	}
	key(t, m, "p")
	m.Update(tea.PasteMsg{Content: "first line\nsecond"})
	key(t, m, "enter")
	if c := lastCall(f, api.MSessionPrompt); !strings.Contains(c, `"text":"first line\nsecond"`) {
		t.Fatalf("prompt: %q", c)
	}
}

// The composer: alt+enter starts a new line, enter sends the whole text and
// closes it, so the keys work again.
func TestComposerSendsLines(t *testing.T) {
	m, f := setup(t)
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	typeText(m, "first line")
	m.Update(kp("alt+enter"))
	m.Update(kp("ctrl+j"))
	typeText(m, "third")
	if !strings.Contains(m.render(), "message → Add the header") {
		t.Fatalf("composer label:\n%s", m.render())
	}
	key(t, m, "enter")
	if c := lastCall(f, api.MSessionPrompt); !strings.Contains(c, `"text":"first line\n\nthird"`) {
		t.Fatalf("prompt: %q", c)
	}
	if m.mode != inputNone {
		t.Fatal("the composer stays open after sending")
	}

	key(t, m, "C")
	typeText(m, "Subject")
	m.Update(kp("alt+enter"))
	typeText(m, "Body")
	key(t, m, "enter")
	if c := lastCall(f, api.MWorkspaceCommit); !strings.Contains(c, `"message":"Subject\nBody"`) {
		t.Fatalf("commit: %q", c)
	}
}

// Confirmations fade and give the footer back; errors stay until the next
// key. Decisions read as words, not option kinds.
func TestMessagesFade(t *testing.T) {
	m, _ := setup(t)
	key(t, m, "a")
	if m.flash != "allowed once: Run npm test (your folder)" || m.flashErr {
		t.Fatalf("flash %q", m.flash)
	}
	if !strings.Contains(m.footer(), "✓ allowed once") {
		t.Fatalf("footer %q", m.footer())
	}
	m.Update(flashExpireMsg{m.flashAt})
	if m.flash != "" || !strings.Contains(m.footer(), "? help") {
		t.Fatalf("after 5 s: %q / %q", m.flash, m.footer())
	}

	m.Update(flashMsg{"boom", true})
	m.Update(flashExpireMsg{m.flashAt})
	if m.flash != "boom" {
		t.Fatal("an error must not fade")
	}
	key(t, m, "j")
	if m.flash != "" {
		t.Fatal("the next key must clear the message")
	}
	if got := decisionText("reject_once: rm -rf build"); got != "denied: rm -rf build" {
		t.Fatalf("decisionText: %q", got)
	}
}

// u runs the setup of the selected workspace again; N selects the new
// workspace; the push question names the repos.
func TestSetupNewWorkspaceAndPushQuestion(t *testing.T) {
	m, f := setup(t)
	selectRef(t, m, "shop/feat")
	key(t, m, "u")
	if c := lastCall(f, api.MWorkspaceSetup); !strings.Contains(c, `"workspace":"shop/feat"`) {
		t.Fatalf("u: %q", c)
	}

	f.mu.Lock()
	st := f.data[api.MStatus].(api.StatusResult)
	newWS := store.Workspace{ID: "w3", ProjectID: "shop", Name: "pricing", Kind: "worktree", State: store.WSSettingUp,
		Repos: []store.WorkspaceRepo{{RepoID: "shop/site", IsWorktree: true}, {RepoID: "shop/api", IsWorktree: true}}}
	st.Rows = append(st.Rows, api.BoardRow{BoardRow: store.BoardRow{Project: store.Project{ID: "shop"}, Workspace: newWS}})
	f.data[api.MStatus] = st
	f.data[api.MWorkspaceCreate] = newWS
	f.mu.Unlock()
	key(t, m, "N")
	typeText(m, "pricing")
	key(t, m, "enter")
	if it, ok := m.selected(); !ok || it.ref != "shop/pricing" {
		t.Fatalf("new workspace not selected: %+v", it)
	}
	if !strings.Contains(m.flash, "setup is running") {
		t.Fatalf("flash %q", m.flash)
	}
	key(t, m, "P")
	if m.confirmText != "push site, api of pricing and open pull requests?" {
		t.Fatalf("confirm %q", m.confirmText)
	}
}

// A new line must not scroll the first line out of the growing composer.
func TestComposerKeepsTheFirstLine(t *testing.T) {
	m, _ := setup(t)
	key(t, m, "p")
	// Render after every key like the program does: the text area only
	// scrolls once its view has been drawn.
	typeText(m, "first")
	m.render()
	m.Update(kp("alt+enter"))
	m.render()
	typeText(m, "second")
	m.render()
	v := stripANSI(m.footer())
	if !strings.Contains(v, "┃ first") || !strings.Contains(v, "┃ second") {
		t.Fatalf("composer:\n%s", v)
	}
}

// m opens the session options: ←/→ choose a value, enter applies them in
// one session.configure; a mode that turns approvals off asks first. The
// header shows "approvals off" while such a mode runs, and A on "Approve
// Plan" asks before it switches to auto.
func TestSessionOptionsPicker(t *testing.T) {
	m, f := setup(t)
	opts := api.SessionOptionsResult{SessionID: "s2", Guarded: true, Options: []attention.SessionOption{
		{ID: "model", Name: "Model", Kind: attention.OptionModel, Current: "opus", Values: []attention.OptionValue{{Value: "opus", Name: "Opus 5.5"}, {Value: "haiku", Name: "Haiku 5.5"}}},
		{ID: "mode", Name: "Mode", Kind: attention.OptionMode, Current: "default", Values: []attention.OptionValue{{Value: "default", Asks: true}, {Value: "plan", Asks: true}, {Value: "auto"}}},
		{ID: "effort", Name: "Effort", Kind: attention.OptionEffort, Current: "high", Values: []attention.OptionValue{{Value: "low"}, {Value: "high"}}},
		{ID: "fast", Name: "Fast", Kind: attention.OptionOther, Current: "off", Values: []attention.OptionValue{{Value: "off"}, {Value: "on"}}},
	}}
	f.mu.Lock()
	f.data[api.MSessionOptions] = opts
	f.mu.Unlock()

	selectRef(t, m, "shop/feat") // running session s2
	key(t, m, "m")
	if m.view != viewOptions || !strings.Contains(stripANSI(m.render()), "Agent options · Add the header") {
		t.Fatalf("picker not open:\n%s", m.render())
	}
	key(t, m, "j", "l", "l") // mode: default → plan → auto
	if v := stripANSI(m.render()); !strings.Contains(v, "‹ auto ›") || !strings.Contains(v, "approvals off in this mode") {
		t.Fatalf("picker after choosing auto:\n%s", v)
	}
	key(t, m, "enter")
	if m.mode != inputConfirm || len(f.find(api.MSessionConfigure)) != 0 {
		t.Fatalf("auto must ask first (mode %v, calls %v)", m.mode, f.find(api.MSessionConfigure))
	}
	if v := stripANSI(m.render()); !strings.Contains(v, "y switch   esc cancel · enter does not confirm") {
		t.Fatalf("approvals off is y only:\n%s", v)
	}
	key(t, m, "y")
	if c := lastCall(f, api.MSessionConfigure); !strings.Contains(c, `"mode":"auto"`) || !strings.Contains(c, `"confirm":true`) || strings.Contains(c, "effort") {
		t.Fatalf("configure after confirm: %q", c)
	}

	// effort and another option, no confirmation needed
	key(t, m, "m", "j", "j", "h", "j", "l", "enter")
	if c := lastCall(f, api.MSessionConfigure); !strings.Contains(c, `"effort":"low"`) || !strings.Contains(c, `"options":{"fast":"on"}`) || strings.Contains(c, "confirm") || strings.Contains(c, `"mode"`) {
		t.Fatalf("configure effort and fast: %q", c)
	}
	n := len(f.find(api.MSessionConfigure))
	key(t, m, "m", "esc")
	if m.view == viewOptions || len(f.find(api.MSessionConfigure)) != n {
		t.Fatal("esc must close the picker without a change")
	}

	// the header says when approvals are off
	off := opts
	off.ApprovalsOff = true
	m.Update(optionsMsg{sessionID: "s2", view: off})
	if !strings.Contains(stripANSI(m.render()), "approvals off") {
		t.Fatalf("header without approvals off:\n%s", m.render())
	}

	// A on "Approve Plan": the daemon asks for a confirmation
	f.mu.Lock()
	f.fail = func(method, params string) error {
		if method == api.MApprovalDecide && !strings.Contains(params, `"confirm":true`) {
			return &api.Error{Code: api.CodeConfirm, Message: "this answer switches to auto"}
		}
		return nil
	}
	f.mu.Unlock()
	key(t, m, "k", "k", "k", "k", "k") // up to the inbox entry of shop/main
	key(t, m, "A")
	if m.mode != inputConfirm || !strings.Contains(m.confirmText, "switches to auto") {
		t.Fatalf("A must ask for a confirmation: mode %v %q", m.mode, m.confirmText)
	}
	key(t, m, "y")
	if c := lastCall(f, api.MApprovalDecide); !strings.Contains(c, `"confirm":true`) || !strings.Contains(c, `"allow_always"`) {
		t.Fatalf("decide after confirm: %q", c)
	}
}

// m: the picker's list scrolls to the selection when there are more
// options than the screen shows; the header and the note stay.
func TestOptionsScrollToSelection(t *testing.T) {
	m, r := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	v := r.options["r1"] // shop/round-tax's session: Claude, guarded
	for i := range 4 {
		v.Options = append(v.Options, attention.SessionOption{
			ID: fmt.Sprintf("extra-%d", i), Name: fmt.Sprintf("Extra %d", i), Kind: attention.OptionOther,
			Current: "off", Values: []attention.OptionValue{{Value: "off", Name: "Off"}, {Value: "on", Name: "On"}},
		})
	}
	r.options["r1"] = v
	pick(m, "board", "shop/round-tax")
	key(t, m, "m")
	if m.view != viewOptions || len(m.picker.rows) != 8 {
		t.Fatalf("picker: %v %+v", m.view, m.picker)
	}
	for range 7 { // down to the last option
		key(t, m, "j")
	}
	out := plain(m)
	if !strings.Contains(out, "Extra 3") {
		t.Fatalf("the selected option is off-screen:\n%s", out)
	}
	if strings.Contains(out, "Model") {
		t.Fatalf("the list did not scroll:\n%s", out)
	}
	if !strings.Contains(out, "Agent options · Round tax per order") {
		t.Fatalf("the header went with the list:\n%s", out)
	}
}

// TestComposerAttachAndComplete: ctrl+o adds a file through the path line,
// the prompt carries it; "/" plus a start suggests the agent's commands and
// tab completes the first.
func TestComposerAttachAndComplete(t *testing.T) {
	m, f := setup(t)
	f.data[api.MSessionCommands] = api.SessionCommandsResult{SessionID: "s1", Commands: []acp.Command{{Name: "compact", Description: "Compact the history"}, {Name: "context"}}}
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	if !strings.Contains(m.render(), "ctrl+o file") {
		t.Fatal("the composer must show how to attach")
	}
	_, cmd := m.Update(kp("ctrl+o"))
	drive(t, m, cmd, 0)
	typeText(m, "/tmp/shot.png")
	key(t, m, "enter")
	if !strings.Contains(m.render(), "attached shot.png") || m.attaching {
		t.Fatalf("attachment not listed:\n%s", m.render())
	}

	typeText(m, "/co")
	if v := m.render(); !strings.Contains(v, "/compact") || !strings.Contains(v, "/context") || !strings.Contains(v, "tab completes") {
		t.Fatalf("no suggestions:\n%s", v)
	}
	key(t, m, "tab")
	if m.ta.Value() != "/compact " {
		t.Fatalf("completion: %q", m.ta.Value())
	}
	key(t, m, "enter")
	c := lastCall(f, api.MSessionPrompt)
	if !strings.Contains(c, `"text":"/compact"`) || !strings.Contains(c, `"attachments":[{"path":"/tmp/shot.png"}]`) {
		t.Fatalf("prompt: %s", c)
	}
}

func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{
		`/Users/me/Desktop/Screenshot\ 2026-12-03\ at\ 10.00.00.png `: "/Users/me/Desktop/Screenshot 2026-12-03 at 10.00.00.png",
		`'/tmp/a b.png'`: "/tmp/a b.png",
		`"/tmp/a b.png"`: "/tmp/a b.png",
		`docs/spec.md`:   "docs/spec.md",
		`/tmp/x\(1\).md`: "/tmp/x(1).md",
	} {
		if got := cleanPath(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// TestAttachLineKeys: esc leaves the path line without adding, ctrl+x
// removes the attachments, the commit composer takes none.
func TestAttachLineKeys(t *testing.T) {
	m, _ := setup(t)
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	m.Update(kp("ctrl+o"))
	typeText(m, "/tmp/a.png")
	key(t, m, "esc")
	if m.attaching || len(m.attachments) != 0 || m.mode != inputPrompt {
		t.Fatalf("esc in the path line: attaching=%v %v mode=%v", m.attaching, m.attachments, m.mode)
	}
	m.Update(kp("ctrl+o"))
	typeText(m, "/tmp/a.png")
	key(t, m, "enter")
	m.Update(kp("ctrl+x"))
	if len(m.attachments) != 0 {
		t.Fatalf("ctrl+x: %v", m.attachments)
	}
	key(t, m, "esc")
	key(t, m, "C")
	m.Update(kp("ctrl+o"))
	if m.attaching {
		t.Fatal("the commit composer takes no files")
	}
}

// A held first prompt the daemon could not start (start_failed): the row
// says START FAILED, the pane says the agent did not start and why, and u
// starts it again (workspace.setup) instead of rerunning the setup.
func TestStartFailed(t *testing.T) {
	f := fixture()
	ws := store.Workspace{ID: "w4", ProjectID: "shop", Name: "notes", Title: "Tidy the notes", Kind: "direct", State: store.WSError, StartPending: true,
		StateDetail: `the agent did not start: unknown harness "later"`, StateSince: galleryNow.UnixMilli(),
		StateMessage: msg.New(msg.StartFailed, "error", `unknown harness "later"`)}
	st := f.data[api.MStatus].(api.StatusResult)
	st.Rows = append(st.Rows, api.BoardRow{Project: store.Project{ID: "shop", Name: "Shop"}, Workspace: ws})
	f.data[api.MStatus] = st
	in := f.data[api.MInboxList].(api.InboxResult)
	in.Entries = append(in.Entries, api.InboxEntry{ProjectID: "shop", Workspace: "shop/notes", State: attention.SetupFailed, Since: ws.StateSince,
		LastError: ws.StateDetail, LastErrorMessage: ws.StateMessage})
	f.data[api.MInboxList] = in
	m := newTestModel(func() (Conn, error) { return f, nil })
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drive(t, m, m.Init(), 0)
	selectRef(t, m, "shop/notes")
	v := plain(m)
	for _, want := range []string{"START FAILED", "agent did not start: unknown harness \"later\"", "u start the agent again"} {
		if !strings.Contains(v, want) {
			t.Fatalf("misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "setup output") && strings.Contains(v, "SETUP FAILED") {
		t.Fatalf("reads as a failed setup:\n%s", v)
	}
	key(t, m, "u")
	if c := lastCall(f, api.MWorkspaceSetup); !strings.Contains(c, `"workspace":"shop/notes"`) {
		t.Fatalf("u: %q", c)
	}
	if !strings.Contains(m.flash, "starting the agent again") {
		t.Fatalf("flash %q", m.flash)
	}
}

// recConn is the gallery's staged daemon that also records the calls.
type recConn struct {
	*galleryConn
	mu    sync.Mutex
	calls []call
	fail  func(method, params string) error
}

func (r *recConn) Call(ctx context.Context, method string, params, result any) error {
	p, _ := json.Marshal(params)
	r.mu.Lock()
	r.calls = append(r.calls, call{method, string(p)})
	fail := r.fail
	r.mu.Unlock()
	if fail != nil {
		if err := fail(method, string(p)); err != nil {
			return err
		}
	}
	return r.galleryConn.Call(ctx, method, params, result)
}

func (r *recConn) failWith(fn func(method, params string) error) {
	r.mu.Lock()
	r.fail = fn
	r.mu.Unlock()
}

func (r *recConn) find(method string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.calls {
		if c.method == method {
			out = append(out, c.params)
		}
	}
	return out
}

// conceptModel builds a 140 × 40 test view using the sample projects or
// the supplied project list.
func conceptModel(t *testing.T, ps []projSpec) (*Model, *recConn) {
	t.Helper()
	g := &galleryConn{events: make(chan api.Event)}
	if ps == nil {
		ps = conceptDay()
	}
	g.load(ps)
	g.loadConcept()
	r := &recConn{galleryConn: g}
	m := newTestModel(func() (Conn, error) { return r, nil })
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drive(t, m, m.Init(), 0)
	return m, r
}

func plain(m *Model) string { return ansi.Strip(m.render()) }

// space folds a project to its rollup line and back; enter on it opens
// the detail.
func TestFoldProjects(t *testing.T) {
	m, _ := conceptModel(t, nil)
	pickHeader(m, "blog")
	key(t, m, "space")
	v := plain(m)
	if !strings.Contains(v, "► blog") || strings.Contains(v, "Fix RSS feed dates      rate limit") {
		t.Fatalf("blog not folded:\n%s", v)
	}
	if it, _ := m.selectedAny(); !it.header || it.projectID != "blog" {
		t.Fatalf("the selection leaves the folded project's line: %+v", it)
	}
	if !strings.Contains(v, "RATE LIMIT   Fix RSS feed dates") {
		t.Fatal("a folded project's entries stay in Needs you")
	}
	key(t, m, "space")
	if v := plain(m); !strings.Contains(v, "▼ blog") || !strings.Contains(v, "Fix RSS feed dates      rate limit") {
		t.Fatalf("blog not unfolded:\n%s", v)
	}
	key(t, m, "enter")
	if m.view != viewBoard || m.scope != "blog" {
		t.Fatal("enter on a project narrows to it: its Board")
	}
}

// enter in the Inbox narrows to the row's project and opens its Board on
// that workspace; 1–4 switch the view and keep the scope; [ ] step
// through the projects and back to every project; esc widens, then goes
// to the Inbox; q goes to the Inbox, and quits there.
func TestViewsAndScope(t *testing.T) {
	m, _ := conceptModel(t, nil)
	line1 := func() string { return strings.Split(plain(m), "\n")[0] }
	if l := line1(); !strings.Contains(l, "1 Inbox  2 Board  3 Git  4 Activity   │ every project") {
		t.Fatalf("line 1 of the Inbox: %q", l)
	}
	pick(m, "board", "blog/rss-dates")
	key(t, m, "enter")
	if it, _ := m.selected(); m.view != viewBoard || m.scope != "blog" || it.ref != "blog/rss-dates" {
		t.Fatalf("enter: view %v scope %q pane %q", m.view, m.scope, it.ref)
	}
	if l := line1(); !strings.HasSuffix(strings.TrimSpace(l), "│ blog") {
		t.Fatalf("line 1 of the narrowed Board: %q", l)
	}
	for _, c := range []struct {
		key  string
		want view
	}{{"3", viewGit}, {"4", viewActivity}, {"2", viewBoard}, {"1", viewOverview}, {"3", viewGit}} {
		key(t, m, c.key)
		if m.view != c.want || m.scope != "blog" {
			t.Fatalf("%s: view %v scope %q", c.key, m.view, m.scope)
		}
	}
	if m.git == nil || m.git.project != "blog" {
		t.Fatal("Git has no state for blog")
	}
	for _, want := range []string{"infra", "", "shop", "blog"} {
		key(t, m, "]")
		if m.scope != want || m.view != viewGit || m.git.project != want {
			t.Fatalf("]: scope %q, want %q", m.scope, want)
		}
	}
	key(t, m, "[", "[")
	if m.scope != "" {
		t.Fatalf("[ twice from blog: scope %q", m.scope)
	}
	key(t, m, "[")
	if m.scope != "infra" {
		t.Fatalf("[ from every project: scope %q", m.scope)
	}
	key(t, m, "4")
	if l := line1(); !strings.Contains(l, "│ infra · last 4 hours") {
		t.Fatalf("line 1 of Activity: %q", l)
	}
	// The range picked with t outlives a change of scope.
	key(t, m, "t", "t")
	key(t, m, "esc")
	if m.view != viewActivity || m.scope != "" {
		t.Fatalf("esc narrowed: view %v scope %q", m.view, m.scope)
	}
	if l := line1(); !strings.Contains(l, "│ all projects · last hour") {
		t.Fatalf("line 1 of Activity after esc: %q", l)
	}
	key(t, m, "esc")
	if m.view != viewOverview {
		t.Fatalf("esc on every project: view %v", m.view)
	}
	key(t, m, "2", "]")
	if m.view != viewBoard || m.scope != "shop" {
		t.Fatalf("2 ]: view %v scope %q", m.view, m.scope)
	}
	if quit := press(t, m, kp("q")); quit || m.view != viewOverview {
		t.Fatalf("q in the Board: quit %v view %v", quit, m.view)
	}
	if quit := press(t, m, kp("q")); !quit {
		t.Fatal("q in the Inbox must quit")
	}
}

// The Board across every project: the most urgent workspaces of all
// projects, each chip line starting with its project; the rule counts the
// rest and where they are.
func TestBoardEveryProject(t *testing.T) {
	m, _ := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 34})
	key(t, m, "2")
	if m.view != viewBoard || m.scope != "" {
		t.Fatalf("2: view %v scope %q", m.view, m.scope)
	}
	its := m.boardItems()
	projects := map[string]bool{}
	for _, it := range its[:4] {
		projects[it.projectID] = true
	}
	if len(projects) < 2 || rowState(its[0]) != attention.NeedsApproval {
		t.Fatalf("the first panes come from one project or not by urgency: %v, %s first", projects, rowState(its[0]))
	}
	v := plain(m)
	if !strings.Contains(v, its[0].projectID+" · ") {
		t.Errorf("the chip line does not start with the project:\n%s", v)
	}
	if !strings.Contains(v, fmt.Sprintf("+%d more workspaces in ", len(its)-4)) || !strings.Contains(v, "] narrows to shop") {
		t.Errorf("the rule does not count the rest:\n%s", v)
	}
	if !strings.Contains(v, "esc Inbox · q Inbox") {
		t.Errorf("the footer's esc on every project:\n%s", v)
	}
	key(t, m, "]")
	if v := plain(m); !strings.Contains(v, "esc all projects") || !strings.Contains(v, "in the Inbox under shop") {
		t.Errorf("narrowed to shop:\n%s", v)
	}
}

// Below 100 columns line 1 shows the views' keys only, and drops the
// scope before what needs you.
func TestViewLineNarrow(t *testing.T) {
	m, _ := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	key(t, m, "3")
	if l := strings.Split(plain(m), "\n")[0]; !strings.Contains(l, "needs you 5   1 2 3 4   │ all projects") {
		t.Fatalf("line 1 at 80 columns: %q", l)
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if l := strings.Split(plain(m), "\n")[0]; strings.Contains(l, "│") || !strings.Contains(l, "1 2 3 4") {
		t.Fatalf("line 1 at 40 columns: %q", l)
	}
}

func TestUsageText(t *testing.T) {
	now := time.Now()
	f := func(v float64) *float64 { return &v }
	later := now.Add(time.Hour).Unix()
	claude := []store.PlanWindow{
		{Harness: "claude", Window: "five_hour", Utilization: f(0.62), ResetsAt: later},
		{Harness: "claude", Window: "seven_day", Utilization: f(0.31), ResetsAt: later},
	}
	codex := []store.PlanWindow{
		{Harness: "codex", Window: "five_hour", Utilization: f(0.34), ResetsAt: later},
		{Harness: "codex", Window: "seven_day", Utilization: f(0.12), ResetsAt: later},
	}
	both := append(append([]store.PlanWindow(nil), claude...), codex...)
	cat := func(wss ...[]store.PlanWindow) []store.PlanWindow { return slices.Concat(wss...) }
	// Antigravity: only weeks, one per group (docs/spikes/antigravity.md).
	agy := func(group string, util float64) store.PlanWindow {
		return store.PlanWindow{Harness: "antigravity", Limit: strings.ToLower(strings.ReplaceAll(group, " ", "-")), LimitName: group,
			Window: "seven_day", WindowSecs: 604800, Utilization: f(util), ResetsAt: later}
	}
	opus := store.PlanWindow{Harness: "claude", Limit: "opus", LimitName: "Opus", Window: "seven_day_opus", Utilization: f(0.81), ResetsAt: later}
	three := cat(both, []store.PlanWindow{agy("Gemini Models", 0.13)})
	for _, c := range []struct {
		name  string
		ws    []store.PlanWindow
		width int
		want  string
	}{
		{"nothing", nil, 100, ""},
		{"one account, unnamed", claude, 100, "5h 62% · 7d 31%"},
		{"one account, its week dropped", claude, 14, "5h 62%"},
		{"one account, no room", claude, 5, ""},
		{"far from the limit", []store.PlanWindow{{Window: "five_hour", ResetsAt: later}, {Window: "seven_day", Utilization: f(0.9), ResetsAt: later}}, 100, "7d 90% · 5h not near the limit"},
		{"reset since", []store.PlanWindow{{Window: "five_hour", Utilization: f(0.99), ResetsAt: now.Add(-time.Minute).Unix()}}, 100, ""},
		{"two accounts", both, 100, "Claude 5h 62% · 7d 31%  Codex 5h 34% · 7d 12%"},
		{"two accounts, weeks dropped", both, 40, "Claude 5h 62%  Codex 5h 34%"},
		{"two accounts, the more loaded", both, 20, "Claude 5h 62%"},
		{"the more loaded, wherever it stands", append(append([]store.PlanWindow(nil), codex[0]), store.PlanWindow{Harness: "opencode", Window: "five_hour", Utilization: f(0.8), ResetsAt: later}), 20, "OpenCode 5h 80%"},
		{"two accounts, no room", both, 12, ""},
		// Antigravity reports only its week (docs/spikes/antigravity.md).
		{"antigravity's week", append(append([]store.PlanWindow(nil), claude...), store.PlanWindow{Harness: "antigravity", Window: "seven_day", Utilization: f(0.1), ResetsAt: later}), 100, "Claude 5h 62% · 7d 31%  Antigravity 7d 10%"},
		{"a harness without windows", append(append([]store.PlanWindow(nil), claude...), store.PlanWindow{Harness: "mine", Window: "overage", Utilization: f(0.5), ResetsAt: later}), 100, "5h 62% · 7d 31%"},
		{"a user's harness by its id", append(append([]store.PlanWindow(nil), claude[0]), store.PlanWindow{Harness: "mine", Window: "five_hour", Utilization: f(0.1), ResetsAt: later}), 100, "Claude 5h 62%  mine 5h 10%"},
		{"limit reached on one account", append(append([]store.PlanWindow(nil), claude...), store.PlanWindow{Harness: "codex", Window: "five_hour", Status: "rejected", ResetsAt: later}, codex[1]), 100, "Claude 5h 62% · 7d 31%  Codex 5h 100% · 7d 12%"},
		{"limit reached is the more loaded", append(append([]store.PlanWindow(nil), claude...), store.PlanWindow{Harness: "codex", Window: "five_hour", Status: "rejected", ResetsAt: later}, codex[1]), 20, "Codex 5h 100%"},
		// Three accounts, one with only a week: its week binds, so it
		// stays when the weeks go; then the most reserve goes first.
		{"three accounts", three, 200, "Claude 5h 62% · 7d 31%  Codex 5h 34% · 7d 12%  Antigravity 7d 13%"},
		{"three accounts, weeks dropped", three, 60, "Claude 5h 62%  Codex 5h 34%  Antigravity 7d 13%"},
		{"three accounts, the most reserve goes", three, 40, "Claude 5h 62%  Codex 5h 34%"},
		{"three accounts, the alphabet does not order them", cat([]store.PlanWindow{agy("Gemini Models", 0.13)}, codex[:1], claude[:1]), 100, "Claude 5h 62%  Codex 5h 34%  Antigravity 7d 13%"},
		// A reached limit stays, whatever else must go.
		{"a reached week stays", cat(both, []store.PlanWindow{agy("Gemini Models", 1)}), 40, "Claude 5h 62%  Antigravity 7d 100%"},
		{"only the reached one", cat(both, []store.PlanWindow{agy("Gemini Models", 1)}), 20, "Antigravity 7d 100%"},
		// Another limit's window shows when it binds, named.
		{"a binding week of another limit", cat(claude, []store.PlanWindow{opus}), 100, "5h 62% · 7d 31% · Opus 7d 81%"},
		{"a binding week of another limit stays", cat(claude, []store.PlanWindow{opus}), 26, "5h 62% · Opus 7d 81%"},
		{"another limit that does not bind", cat(claude, []store.PlanWindow{{Harness: "claude", Limit: "opus", LimitName: "Opus", Window: "seven_day_opus", Utilization: f(0.1), ResetsAt: later}}), 100, "5h 62% · 7d 31%"},
		// A model-specific limit of the same harness: its five_hour binds
		// harder than the main one, so it stands beside the main windows.
		{"a binding five_hour of another limit", cat(codex, []store.PlanWindow{{Harness: "codex", Limit: "codex_spark", LimitName: "GPT-5.3-Codex-Spark", Window: "five_hour", Utilization: f(0.5), ResetsAt: later}, {Harness: "codex", Limit: "codex_spark", LimitName: "GPT-5.3-Codex-Spark", Window: "seven_day", Utilization: f(0.2), ResetsAt: later}}), 100, "5h 34% · 7d 12% · GPT-5.3-Codex-Spark 5h 50%"},
		// Antigravity has no main limit: the binding group's, named when
		// there are several.
		{"two groups", cat(claude[:1], []store.PlanWindow{agy("Gemini Models", 0.3), agy("Claude Models", 0.5)}), 100, "Claude 5h 62%  Antigravity Claude Models 7d 50%"},
	} {
		if got := usageText(api.AccountUsageResult{Windows: c.ws}, now, c.width); got != c.want {
			t.Errorf("%s: usageText(…, %d) = %q, want %q", c.name, c.width, got, c.want)
		}
	}
	// The daemon's order and binding win over the client's.
	u := api.AccountUsageResult{Windows: three, Accounts: []api.PlanAccountSummary{
		{Harness: "antigravity", Binding: &store.PlanWindowRef{Limit: "gemini-models", Window: "seven_day"}},
		{Harness: "codex", Binding: &store.PlanWindowRef{Window: "seven_day"}},
		{Harness: "claude", Binding: &store.PlanWindowRef{Window: "five_hour"}},
	}}
	for width, want := range map[int]string{
		200: "Antigravity 7d 13%  Codex 5h 34% · 7d 12%  Claude 5h 62% · 7d 31%",
		60:  "Antigravity 7d 13%  Codex 5h 34% · 7d 12%  Claude 5h 62%",
		50:  "Antigravity 7d 13%  Claude 5h 62%", // Codex binds at 12 %: the most reserve
		20:  "Claude 5h 62%",
	} {
		if got := usageText(u, now, width); got != want {
			t.Errorf("by the daemon's accounts: usageText(…, %d) = %q, want %q", width, got, want)
		}
	}
}

// p on a crashed agent brings it back and sends the prompt once it can
// take it.
func TestPromptAfterCrash(t *testing.T) {
	m, f := setup(t)
	f.mu.Lock()
	st := f.data[api.MStatus].(api.StatusResult)
	rows := append([]api.BoardRow(nil), st.Rows...)
	s := *rows[1].Session
	s.State, s.EndedAt, s.LastError = attention.Error, galleryNow.UnixMilli(), "adapter exited with code 3"
	rows[1].Session = &s
	st.Rows = rows
	f.data[api.MStatus] = st
	f.mu.Unlock()
	drive(t, m, m.fetchSnapshot(), 0)
	pick(m, "board", "shop/feat")
	key(t, m, "p")
	if !strings.Contains(m.composeLabel, "brings the agent back") {
		t.Fatalf("label %q", m.composeLabel)
	}
	typeText(m, "go on")
	key(t, m, "enter")
	if p := f.find(api.MSessionReclaim); len(p) != 1 || !strings.Contains(p[0], `"session":"s2"`) {
		t.Fatalf("reclaim: %v", p)
	}
	if p := f.find(api.MSessionPrompt); len(p) != 1 || !strings.Contains(p[0], `"after_turn":true`) || !strings.Contains(p[0], `"text":"go on"`) {
		t.Fatalf("prompt: %v", p)
	}
	if len(f.find(api.MSessionStart)) != 0 {
		t.Fatal("a crashed agent is brought back, not started anew")
	}
}

// e renames the workspace; an empty title follows the agent's again.
func TestRenameWorkspace(t *testing.T) {
	m, f := setup(t)
	pick(m, "board", "shop/feat")
	key(t, m, "e")
	if m.mode != inputRename || m.input.Value() != "Add the header" {
		t.Fatalf("rename: %v %q", m.mode, m.input.Value())
	}
	m.input.SetValue("")
	typeText(m, "Header v2")
	key(t, m, "enter")
	if p := f.find(api.MWorkspaceRename); len(p) != 1 || !strings.Contains(p[0], `"workspace":"shop/feat"`) || !strings.Contains(p[0], `"title":"Header v2"`) {
		t.Fatalf("rename call: %v", p)
	}
}

func TestCtrlCQuitsFromOverlays(t *testing.T) {
	for _, keys := range [][]string{{"t"}, {"v"}, {"v", "enter"}} {
		m, _ := conceptModel(t, nil)
		pick(m, "inbox", "shop/round-tax")
		drive(t, m, m.afterSelection(), 0)
		key(t, m, keys...)
		_, cmd := m.Update(kp("ctrl+c"))
		if cmd == nil {
			t.Fatalf("%v: ctrl+c does nothing", keys)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%v: ctrl+c does not quit", keys)
		}
	}
}

// A setup rerun that failed does not hide an agent that works.
func TestLiveAgentOutranksFailedSetup(t *testing.T) {
	m, f := setup(t)
	f.mu.Lock()
	st := f.data[api.MStatus].(api.StatusResult)
	rows := append([]api.BoardRow(nil), st.Rows...)
	rows[1].Workspace.State, rows[1].Workspace.StateDetail = store.WSError, "setup failed: exit 1"
	st.Rows = rows
	f.data[api.MStatus] = st
	f.mu.Unlock()
	drive(t, m, m.fetchSnapshot(), 0)
	pick(m, "board", "shop/feat")
	it, _ := m.selected()
	if rowState(it) != attention.Running {
		t.Fatalf("row state %q", rowState(it))
	}
	if v := plain(m); !strings.Contains(v, "Add the header  running") || strings.Contains(v, "u run setup again") {
		t.Fatalf("pane:\n%s", v)
	}
	key(t, m, "p")
	if m.mode != inputPrompt {
		t.Fatalf("p on a live agent: mode %v, flash %q", m.mode, m.flash)
	}
}

// p while the first prompt from N waits for the setup: refused, never
// replaced.
func TestPromptHeldForSetupIsKept(t *testing.T) {
	m, f := setup(t)
	f.mu.Lock()
	st := f.data[api.MStatus].(api.StatusResult)
	rows := append([]api.BoardRow(nil), st.Rows...)
	rows[1].Session = nil
	rows[1].Workspace.State, rows[1].Workspace.StartPending = store.WSSettingUp, true
	st.Rows = rows
	f.data[api.MStatus] = st
	f.mu.Unlock()
	drive(t, m, m.fetchSnapshot(), 0)
	pick(m, "board", "shop/feat")
	key(t, m, "p")
	if m.mode != inputNone || !m.flashErr || !strings.Contains(m.flash, "first prompt of Add the header waits for its setup") {
		t.Fatalf("p: mode %v, flash %q", m.mode, m.flash)
	}
	if len(f.find(api.MSessionStart)) != 0 {
		t.Fatal("no start while the first prompt waits")
	}
}

// A prompt to a busy agent waits for the turn's end; a prompt that fails
// comes back into the composer.
func TestPromptToBusyAgentAndFailure(t *testing.T) {
	m, f := setup(t)
	pick(m, "board", "shop/feat") // running
	key(t, m, "p")
	typeText(m, "after this")
	key(t, m, "enter")
	if p := f.find(api.MSessionPrompt); len(p) != 1 || !strings.Contains(p[0], `"after_turn":true`) {
		t.Fatalf("prompt: %v", p)
	}
	if !strings.Contains(m.flash, "queued for after the turn in Add the header") {
		t.Fatalf("flash %q", m.flash)
	}
	f.mu.Lock()
	f.fail = func(method, _ string) error {
		if method == api.MSessionPrompt {
			return fmt.Errorf("session s2 is busy")
		}
		return nil
	}
	f.mu.Unlock()
	key(t, m, "p")
	typeText(m, "keep me")
	key(t, m, "enter")
	if m.mode != inputPrompt || m.ta.Value() != "keep me" {
		t.Fatalf("the text is lost: mode %v, %q", m.mode, m.ta.Value())
	}
	if v := plain(m); !strings.Contains(v, "session s2 is busy") || !strings.Contains(v, "message → Add the header") {
		t.Fatalf("composer after a failed send:\n%s", v)
	}
}

// tab reaches Projects even when every project is folded.
func TestTabReachesFoldedProjects(t *testing.T) {
	m, _ := conceptModel(t, nil)
	for _, p := range []string{"shop", "blog", "infra"} {
		pickHeader(m, p)
		key(t, m, "space")
	}
	pick(m, "inbox", "shop/round-tax")
	key(t, m, "tab")
	if it, _ := m.selectedAny(); !it.header || it.section != "board" {
		t.Fatalf("tab: %+v", it)
	}
	key(t, m, "tab")
	if it, _ := m.selectedAny(); it.section != "inbox" {
		t.Fatalf("tab back: %+v", it)
	}
}

// A worktree whose work landed reads landed in its row and offers w in its
// pane; w shows the dry run, archives it with its branch after y and says
// what the daemon says. An open approval refuses w; main archives like any.
func TestLandedCleanUp(t *testing.T) {
	m, r := conceptModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	if !regexp.MustCompile(`Coupon endpoint +landed +3h  `).MatchString(plain(m)) {
		t.Fatalf("row does not read landed:\n%s", plain(m))
	}
	openBoard(m, "shop", "shop/coupon-api")
	drive(t, m, m.afterSelection(), 0)
	if v := plain(m); !strings.Contains(v, "landed in main – clean up with w") || !strings.Contains(m.footer(), "w clean up") {
		t.Fatalf("pane:\n%s\nfooter %q", v, m.footer())
	}
	key(t, m, "w")
	if p := r.find(api.MWorkspaceArchiveCheck); len(p) != 1 || !strings.Contains(p[0], `"delete_branch":true`) {
		t.Fatalf("dry run %v", p)
	}
	foot := ansi.Strip(m.footer())
	for _, want := range []string{"archive Coupon endpoint?  dry run, nothing changed yet:", "✓ agent idle   ✓ site clean",
		"site: sulky/coupon-api landed in PR #41, sulky deletes it", "archive?", "y/enter archive   esc cancel"} {
		if m.mode != inputConfirm || !strings.Contains(foot, want) {
			t.Fatalf("confirm misses %q:\n%s", want, foot)
		}
	}
	key(t, m, "n")
	if len(r.find(api.MWorkspaceArchive)) != 0 || m.confirmLines != nil {
		t.Fatal("declined archive archived")
	}
	key(t, m, "w", "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || !strings.Contains(p[0], `"workspace":"shop/coupon-api"`) || !strings.Contains(p[0], `"delete_branch":true`) || strings.Contains(p[0], "force") {
		t.Fatalf("archive call %v", p)
	}
	if m.flash != "archived Coupon endpoint – its history stays under archived · teardown ok" || m.flashErr {
		t.Fatalf("flash %q", m.flash)
	}
	r.failWith(func(method, _ string) error {
		if method == api.MWorkspaceArchive {
			return fmt.Errorf("branch sulky/coupon-api has commits not in main")
		}
		return nil
	})
	key(t, m, "w", "y")
	if m.flash != "not archived: branch sulky/coupon-api has commits not in main" || !m.flashErr {
		t.Fatalf("refusal flash %q", m.flash)
	}
	r.failWith(nil)

	calls := len(r.find(api.MWorkspaceArchive))
	openBoard(m, "shop", "shop/round-tax")
	key(t, m, "w")
	if foot := ansi.Strip(m.footer()); m.mode != inputConfirm || m.confirmFn != nil || !strings.Contains(foot, "can't archive Round tax per order:") ||
		!strings.Contains(foot, "✕ an approval waits – answer it first, then w again") || !strings.Contains(foot, "any key closes") {
		t.Fatalf("w with an active agent:\n%s", foot)
	}
	key(t, m, "y") // any key closes it; y archives nothing
	if m.mode != inputNone || m.flash != "" {
		t.Fatalf("the refusal did not just close: mode %v flash %q", m.mode, m.flash)
	}
	if len(r.find(api.MWorkspaceArchive)) != calls {
		t.Fatal("w archived a workspace it should not")
	}

	// While an agent runs in it, a landed workspace offers no clean-up.
	ps := conceptDay()
	for i := range ps[0].ws {
		if w := &ps[0].ws[i]; w.name == "coupon-api" {
			s := *w.sess
			s.EndedAt = 0
			w.sess = &s
		}
	}
	m, r = conceptModel(t, ps)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	openBoard(m, "shop", "shop/coupon-api")
	drive(t, m, m.afterSelection(), 0)
	if v := plain(m); strings.Contains(v, "clean up with w") || strings.Contains(m.footer(), "w clean up") {
		t.Fatalf("clean-up offered while the agent runs:\n%s\nfooter %q", v, m.footer())
	}
	// An agent that waits for you does not refuse: the dry run says w stops
	// it, and y archives with stop.
	key(t, m, "w")
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "✓ agent waits – w stops it") || !strings.Contains(foot, "y/enter archive   esc cancel") || len(r.find(api.MWorkspaceArchive)) != 0 {
		t.Fatalf("w while the agent waits:\n%s", foot)
	}
	key(t, m, "y")
	if p := r.find(api.MWorkspaceArchive); len(p) != 1 || !strings.Contains(p[0], `"stop":true`) {
		t.Fatalf("archive call %v", p)
	}
}

// The app's workspaceLanded: every git repo has nothing left, one landed
// work of its own; main and direct never.
func TestWorkspaceLanded(t *testing.T) {
	done := store.WorkspaceRepo{IsWorktree: true, Branch: "sulky/x", Base: "main", Landed: true, LandedBy: "base", OwnCommits: true}
	fresh := store.WorkspaceRepo{IsWorktree: true, Branch: "sulky/x", Base: "main", Landed: true}
	merged := store.WorkspaceRepo{IsWorktree: true, Branch: "sulky/x", Base: "main", Landed: true, LandedBy: "pr", PRNumber: 41, PRState: "merged"}
	dirty := done
	dirty.Added = 3
	noGit := store.WorkspaceRepo{RepoID: "docs"}
	for _, c := range []struct {
		kind  string
		repos []store.WorkspaceRepo
		want  string
	}{
		{store.KindWorktree, []store.WorkspaceRepo{done}, "landed in main"},
		{store.KindWorktree, []store.WorkspaceRepo{fresh, merged, noGit}, "landed in PR #41"},
		{store.KindWorktree, []store.WorkspaceRepo{fresh}, ""},
		{store.KindWorktree, []store.WorkspaceRepo{done, dirty}, ""},
		{store.KindWorktree, []store.WorkspaceRepo{noGit}, ""},
		{store.KindDirect, []store.WorkspaceRepo{done}, ""},
	} {
		if got := landedText(store.Workspace{Kind: c.kind, Repos: c.repos}); got != c.want {
			t.Fatalf("%s %+v: %q, want %q", c.kind, c.repos, got, c.want)
		}
	}
}

// In a folder shared with another workspace, a turn whose
// snapshot holds the other's edits says so; worktrees never ask.
func TestSharedTurnNote(t *testing.T) {
	m, r := conceptModel(t, directDay())
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	pick(m, "inbox", "shop/invoice")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	if !strings.Contains(v, "  the folder is shared: these changes may include Fix login") {
		t.Fatalf("no note under the turn:\n%s", v)
	}
	if p := r.find(api.MSessionContextHistory); len(p) != 1 || !strings.Contains(p[0], `"d2"`) {
		t.Fatalf("context history calls %v", p)
	}
	// A turn ends: the turns are asked for again after a second and once
	// more when a slow end snapshot is in (it has no event of its own).
	var timers []time.Duration
	var fire []func(time.Time) tea.Msg
	m.after = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		timers, fire = append(timers, d), append(fire, fn)
		return nil
	}
	last := m.transcripts["d2"].lastSeq
	m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "d2", Data: supervisor.SessionEventData{Seq: last + 1, Kind: attention.KindTurnEnd, Text: "end_turn"}}})
	if !slices.Equal(timers, []time.Duration{time.Second, turnsLate}) {
		t.Fatalf("reloads after a turn end: %v", timers)
	}
	for i, fn := range fire {
		_, cmd := m.Update(fn(time.Now()))
		drive(t, m, cmd, 0)
		if p := r.find(api.MSessionContextHistory); len(p) != 2+i {
			t.Fatalf("reload %d: context history calls %v", i+1, p)
		}
	}

	m, r = conceptModel(t, nil)
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	if p := r.find(api.MSessionContextHistory); len(p) != 0 {
		t.Fatalf("a worktree asked for its turns: %v", p)
	}
}

// d asks for provenance and names the turns that wrote each hunk.
func TestDiffProvenance(t *testing.T) {
	m, r := conceptModel(t, busyDay())
	pick(m, "board", "shop/checkout-v2")
	key(t, m, "d", "T") // the branch against main, the rail's last row
	if m.view != viewDiff {
		t.Fatalf("view %v, flash %q", m.view, m.flash)
	}
	if p := r.find(api.MWorkspaceDiff); len(p) != 2 || !strings.Contains(p[0], `"scope":"session"`) || !strings.Contains(p[1], `"scope":"base"`) ||
		!strings.Contains(p[0], `"provenance":true`) || !strings.Contains(p[1], `"provenance":true`) {
		t.Fatalf("diff calls %v", p)
	}
	v := ansi.Strip(strings.Join(m.diffLines, "\n"))
	// shipping.go's hunk is an earlier run's seq 10, which is not this
	// run's turn 1 although the seqs are equal.
	for _, want := range []string{"@@ -1,9 +1,12 @@  turn 2", "export async function submit(cart: Cart) {  turns 2, 3", "@@ -0,0 +1,48 @@  turn 3", "@@ -0,0 +1,37 @@  earlier run"} {
		if !strings.Contains(v, want) {
			t.Fatalf("diff misses %q:\n%s", want, v)
		}
	}
	names := turnNames{session: "s2", number: map[int64]int{10: 1, 20: 2}}
	got := hunkTurns([]workspace.Hunk{
		{Path: "a", Turns: []int64{10}}, // an old daemon: no sessions, no names
		{Path: "b", Turns: []int64{0, 10}, TurnRefs: []workspace.TurnRef{{Seq: 10, Session: "s1"}, {Seq: 20, Session: "s2"}}},
		{Path: "c", TurnRefs: []workspace.TurnRef{{Seq: 99, Session: "s2"}}}, // a turn not in the history
	}, names)
	if want := map[hunkKey]string{{path: "b"}: "turn 2 · earlier run"}; !maps.Equal(got, want) {
		t.Fatalf("hunk turns %v, want %v", got, want)
	}
}

// Where a person reads, the TUI says agent and run and names workspaces by
// their titles.
func TestAgentWords(t *testing.T) {
	m, _ := conceptModel(t, nil)
	pick(m, "board", "shop/coupon-api")
	for _, c := range [][2]string{{"m", "the agent's options need a running agent"}, {"shift+tab", "the stop needs a running agent"}} {
		key(t, m, c[0])
		if !strings.HasPrefix(m.flash, c[1]) {
			t.Fatalf("%s: %q", c[0], m.flash)
		}
	}
	key(t, m, "s")
	if m.confirmText != "dismiss the ended run in Coupon endpoint?" {
		t.Fatalf("confirm %q", m.confirmText)
	}
	key(t, m, "n")
	pick(m, "board", "shop/cart-tax")
	key(t, m, "s")
	if m.confirmText != "stop the agent in Tax on discounted items?" {
		t.Fatalf("confirm %q", m.confirmText)
	}
}

// The Board's focus follows its workspace across re-sorts: when a snapshot
// re-orders the panes, boardSel stays on the focused workspace instead of
// sliding to whichever workspace lands at its old index.
func TestBoardFocusFollowsWorkspace(t *testing.T) {
	m, _ := setup(t)
	row := func(id, name, state string) api.BoardRow {
		return api.BoardRow{
			Project:   store.Project{ID: "shop", Name: "Shop"},
			Workspace: store.Workspace{ID: id, ProjectID: "shop", Name: name, Kind: store.KindWorktree, State: store.WSReady, PortBase: 20000, Repos: []store.WorkspaceRepo{{RepoID: "shop/site", IsGit: true, Branch: "main"}}},
			Session:   &store.Session{ID: id, WorkspaceID: id, Harness: "claude", AuthMode: "subscription", State: state, StateSince: galleryNow.UnixMilli(), LastSummary: "working"},
		}
	}
	snapshot := func(gamma string) {
		st := api.StatusResult{
			Projects: []api.ProjectSummary{{ID: "shop", Name: "Shop"}},
			Rows: []api.BoardRow{
				row("w1", "alpha", attention.NeedsApproval), // rank 0
				row("w2", "beta", attention.Stalled),        // rank 4
				row("w3", "gamma", gamma),                   // rank 6, then 1
			},
		}
		m.Update(snapshotMsg{status: st, inbox: m.inbox, usage: m.usage, editor: m.editor})
	}
	snapshot(attention.Running) // the Board orders them alpha, beta, gamma
	key(t, m, "2")              // the Board
	key(t, m, "l")              // focus beta, the second pane
	if it, ok := m.selected(); !ok || it.ref != "shop/beta" {
		t.Fatalf("focus before the re-sort: %v %q", ok, it.ref)
	}
	// gamma starts waiting: it jumps ahead of beta, which slides back a pane.
	snapshot(attention.Error)
	if it, ok := m.selected(); !ok || it.ref != "shop/beta" {
		t.Fatalf("focus after the re-sort: %v %q", ok, it.ref)
	}
	if m.boardSel != 2 || m.boardSelRef != "shop/beta" {
		t.Fatalf("boardSel %d, ref %q", m.boardSel, m.boardSelRef)
	}
}

// Opening a workspace that is not among the Board's four most urgent does
// not switch to the Board and does not move its focus; it flashes instead.
func TestEnterLowRankKeepsBoardFocus(t *testing.T) {
	m, _ := setup(t)
	row := func(id, name, state string) api.BoardRow {
		return api.BoardRow{
			Project:   store.Project{ID: "shop", Name: "Shop"},
			Workspace: store.Workspace{ID: id, ProjectID: "shop", Name: name, Kind: store.KindWorktree, State: store.WSReady, PortBase: 20000, Repos: []store.WorkspaceRepo{{RepoID: "shop/site", IsGit: true, Branch: "main"}}},
			Session:   &store.Session{ID: id, WorkspaceID: id, Harness: "claude", AuthMode: "subscription", State: state, StateSince: galleryNow.UnixMilli(), LastSummary: "working"},
		}
	}
	st := api.StatusResult{
		Projects: []api.ProjectSummary{{ID: "shop", Name: "Shop"}},
		Rows: []api.BoardRow{
			row("w1", "one", attention.NeedsApproval), // rank 0
			row("w2", "two", attention.Error),         // rank 1
			row("w3", "three", attention.RateLimited), // rank 3
			row("w4", "four", attention.Stalled),      // rank 4
			row("w5", "five", attention.Running),      // rank 6: fifth, not shown
		},
	}
	m.Update(snapshotMsg{status: st, inbox: m.inbox, usage: m.usage, editor: m.editor})
	key(t, m, "2") // the Board
	key(t, m, "l") // focus the second pane, two
	if m.boardSelRef != "shop/two" {
		t.Fatalf("focus before: %q", m.boardSelRef)
	}
	key(t, m, "q") // back to the Inbox
	pick(m, "board", "shop/five")
	key(t, m, "enter")
	if m.view != viewOverview {
		t.Fatalf("enter on a low-ranked workspace switched to the Board: view %v", m.view)
	}
	if m.boardSel != 1 || m.boardSelRef != "shop/two" {
		t.Fatalf("the Board's focus moved: boardSel %d, ref %q", m.boardSel, m.boardSelRef)
	}
	if m.scope != "" {
		t.Fatalf("the scope changed: %q", m.scope)
	}
	if !strings.Contains(m.flash, "not among the 4 most urgent") {
		t.Fatalf("flash %q", m.flash)
	}
}

// compactSetup is the fixture with shop/feat's agent idle at 61 % context
// and the commands it offers.
func compactSetup(t *testing.T, commands ...string) (*Model, *fakeConn) {
	t.Helper()
	f := fixture()
	st := f.data[api.MStatus].(api.StatusResult)
	s := st.Rows[1].Session
	s.State, s.ContextUsed, s.ContextSize = attention.AwaitingInput, 61000, 100000
	var cmds []acp.Command
	for _, c := range commands {
		cmds = append(cmds, acp.Command{Name: c})
	}
	f.data[api.MSessionCommands] = api.SessionCommandsResult{SessionID: "s2", Commands: cmds}
	m := newTestModel(func() (Conn, error) { return f, nil })
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drive(t, m, m.Init(), 0)
	selectRef(t, m, "shop/feat")
	drive(t, m, m.afterSelection(), 0)
	return m, f
}

// Z sends /compact as a prompt to an idle agent that offers it, and the
// footer offers the key only then: while a turn runs Z waits, and an agent
// without the command gets nothing.
func TestCompactKey(t *testing.T) {
	for _, c := range []struct {
		name    string
		cmds    []string
		running bool
		offer   bool
		flash   string
	}{
		{"idle and offered", []string{"compact", "context"}, false, true, "compacting"},
		{"a turn runs", []string{"compact"}, true, false, "Z waits until the turn ends"},
		{"no command", []string{"context"}, false, false, "this agent offers no /compact"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, f := compactSetup(t, c.cmds...)
			if c.running {
				m.status.Rows[1].Session.State = attention.Running
				m.rebuild()
			}
			if got := strings.Contains(plain(m), "Z compact"); got != c.offer {
				t.Fatalf("the footer offers Z compact: %v, want %v:\n%s", got, c.offer, plain(m))
			}
			key(t, m, "Z")
			calls := f.find(api.MSessionPrompt)
			if c.offer {
				if len(calls) != 1 || !strings.Contains(calls[0], `"text":"/compact"`) || !strings.Contains(calls[0], `"session":"s2"`) || strings.Contains(calls[0], "attachments") {
					t.Fatalf("prompt calls: %q", calls)
				}
			} else if len(calls) != 0 {
				t.Fatalf("%d prompts sent: %q", len(calls), calls)
			}
			if !strings.Contains(m.flash, c.flash) {
				t.Fatalf("flash = %q", m.flash)
			}
		})
	}
}

// The composer's first line names the context of the session it writes
// to; the rule shrinks first, then the context goes.
func TestComposerRuleContext(t *testing.T) {
	m, _ := compactSetup(t, "compact")
	first := func() string {
		for _, l := range strings.Split(plain(m), "\n") {
			if strings.Contains(l, "answer → Add the header") {
				return l
			}
		}
		t.Fatalf("no composer rule:\n%s", plain(m))
		return ""
	}
	key(t, m, "p")
	if l := first(); !strings.Contains(l, "answer → Add the header context 61%  ──") || !strings.Contains(l, "enter send") {
		t.Fatalf("rule: %q", l)
	}
	s := m.status.Rows[1].Session
	s.ContextUsed = 93000
	if l := first(); !strings.Contains(l, "context 93% · next turn may compact") {
		t.Fatalf("rule at 93 %%: %q", l)
	}
	s.ContextUsed, s.CompactedAt = 21000, galleryNow.UnixMilli()
	m.rebuild()
	want := "context 21% · compacted " + galleryNow.Format("15:04")
	if l := first(); !strings.Contains(l, want) {
		t.Fatalf("rule after a compaction: %q, want %q", l, want)
	}
	m.Update(tea.WindowSizeMsg{Width: 85, Height: 40})
	if l := first(); strings.Contains(l, "context") || !strings.Contains(l, "enter send") {
		t.Fatalf("narrow rule: %q", l)
	}
}

// No context line on the commit composer.
func TestComposerRuleContextNotInCommit(t *testing.T) {
	m, _ := compactSetup(t, "compact")
	key(t, m, "C")
	if strings.Contains(plain(m), "context 61%  ─") { // the pane's chip says "context 61%" too
		t.Fatalf("the commit composer shows a context:\n%s", plain(m))
	}
}
