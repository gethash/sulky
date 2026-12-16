package agentmcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

func toolNames(t *testing.T, s *Server) string {
	t.Helper()
	got := serve(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{}}`)
	var names []string
	for _, x := range got["1"]["result"].(map[string]any)["tools"].([]any) {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	instr := got["2"]["result"].(map[string]any)["instructions"].(string)
	if strings.Contains(instr, "start_workspace") != s.Orchestrate {
		t.Errorf("instructions with orchestrate=%v: %q", s.Orchestrate, instr)
	}
	return strings.Join(names, ",")
}

func TestOrchestrationTools(t *testing.T) {
	refuse := func(string, any, any) error { t.Error("no call expected"); return nil }
	if got := toolNames(t, &Server{Session: "s1", Call: refuse}); got != "commit,pull_request,pr_status,read_terminal" {
		t.Fatalf("without orchestrate: %s", got)
	}
	if got := toolNames(t, &Server{Session: "s1", Orchestrate: true, Call: refuse}); got !=
		"commit,pull_request,pr_status,read_terminal,harnesses,start_workspace,workspaces,send_prompt,wait,read_answer" {
		t.Fatalf("with orchestrate: %s", got)
	}
	// Without the flag the tools do not exist.
	if _, err := (&Server{Session: "s1", Call: refuse}).call(context.Background(), "start_workspace", json.RawMessage(`{"prompt":"x"}`)); err == nil ||
		!strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("start_workspace without orchestrate: %v", err)
	}
}

// fakeDaemon answers workspace.children from a list a test changes.
type fakeDaemon struct {
	mu       sync.Mutex
	children api.WorkspaceChildrenResult
	calls    []string
	prompts  []api.SessionPromptParams
	spawns   []api.WorkspaceSpawnParams
	spawned  *api.WorkspaceSpawnResult // what workspace.spawn answers; nil: proposal p1
	entries  []attention.Entry
}

func (f *fakeDaemon) set(fn func(*api.WorkspaceChildrenResult)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.children)
}

func (f *fakeDaemon) call(method string, params, result any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)
	switch method {
	case api.MWorkspaceChildren:
		b, _ := json.Marshal(f.children)
		return json.Unmarshal(b, result)
	case api.MSessionPrompt:
		p := params.(api.SessionPromptParams)
		f.prompts = append(f.prompts, p)
		for i := range f.children.Children { // the turn starts
			if c := &f.children.Children[i]; c.SessionID == p.Session {
				c.SessionState, c.SessionSince = attention.Running, c.SessionSince+1
			}
		}
		return nil
	case api.MWorkspaceSpawn:
		p := params.(api.WorkspaceSpawnParams)
		f.spawns = append(f.spawns, p)
		*result.(*api.WorkspaceSpawnResult) = api.WorkspaceSpawnResult{Proposal: "p1"}
		if f.spawned != nil {
			*result.(*api.WorkspaceSpawnResult) = *f.spawned
		}
		return nil
	case api.MSessionTranscript:
		*result.(*api.SessionTranscriptResult) = api.SessionTranscriptResult{Entries: f.entries}
		return nil
	}
	return &api.Error{Message: "unexpected " + method}
}

func TestOrchestrationArgs(t *testing.T) {
	f := &fakeDaemon{children: api.WorkspaceChildrenResult{Children: []api.WorkspaceChild{
		{Workspace: "web/a", State: "ready", SessionID: "c1", SessionState: attention.AwaitingInput, SessionSince: 1},
		{Workspace: "web/b", State: "setting_up", StartPending: true},
	}}}
	s := &Server{Session: "s1", Orchestrate: true, Call: f.call, PollEvery: time.Millisecond}
	ctx := context.Background()
	for _, c := range []struct{ tool, args, want string }{
		{"send_prompt", `{"workspace":"web/a","text":"  "}`, "a prompt needs text"},
		{"send_prompt", `{"workspace":"web/zzz","text":"go"}`, "web/zzz is not a workspace you started (yours: web/a, web/b)"},
		{"send_prompt", `{"workspace":"b","text":"go"}`, "has not started yet"},
		{"read_answer", `{}`, "name the workspace"},
		{"wait", `{"timeout_s":-1}`, "must not be negative"},
		{"wait", `{"workspaces":["nope"]}`, "nope is not a workspace you started"},
		{"start_workspace", `{"prompt":7}`, "cannot unmarshal"},
	} {
		if _, err := s.call(ctx, c.tool, json.RawMessage(c.args)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v, want %q", c.tool, c.args, err, c.want)
		}
	}
	// A short name finds the workspace; the prompt waits for the turn.
	if out, err := s.call(ctx, "send_prompt", json.RawMessage(`{"workspace":"a","text":"go on"}`)); err != nil || !strings.Contains(out, "Sent to web/a") {
		t.Fatalf("send_prompt: %q %v", out, err)
	}
	if p := f.prompts[0]; p.Session != "c1" || p.Text != "go on" || !p.AfterTurn || p.From != "s1" {
		t.Fatalf("prompt %+v", p)
	}
	out, err := s.call(ctx, "start_workspace", json.RawMessage(`{"prompt":"do it","harness":"opencode","model":"m","base":"parent","stop":"plan"}`))
	if err != nil || !strings.Contains(out, "Proposed (proposal p1)") {
		t.Fatalf("start_workspace: %q %v", out, err)
	}
	if p := f.spawns[0]; p.Session != "s1" || p.Prompt != "do it" || p.Harness != "opencode" || p.Model != "m" || p.Base != "parent" || p.Stop != "plan" {
		t.Fatalf("spawn %+v", p)
	}
}

// TestStartWorkspaceStop: the tool offers the stops, says why a start
// waits for the person because of its stop, and the planner's list names
// stops other than ask.
func TestStartWorkspaceStop(t *testing.T) {
	var start tool
	for _, x := range (&Server{Orchestrate: true}).orchestrationTools() {
		if x.Name == "start_workspace" {
			start = x
		}
	}
	stop, ok := start.InputSchema["properties"].(map[string]any)["stop"].(map[string]any)
	if !ok {
		t.Fatalf("start_workspace has no stop: %+v", start.InputSchema)
	}
	for _, w := range []string{"plan", "ask", "edits", "auto"} {
		if !strings.Contains(stop["description"].(string), w) {
			t.Errorf("stop's description does not name %s: %q", w, stop["description"])
		}
	}

	f := &fakeDaemon{spawned: &api.WorkspaceSpawnResult{Proposal: "p2", Stop: "auto"}}
	s := &Server{Session: "s1", Orchestrate: true, Call: f.call}
	out, err := s.call(context.Background(), "start_workspace", json.RawMessage(`{"prompt":"go","stop":"auto"}`))
	if err != nil || !strings.Contains(out, "Proposed, not started (proposal p2): stop auto answers requests itself") {
		t.Fatalf("start_workspace held back by its stop: %q %v", out, err)
	}

	got := describe(api.WorkspaceChildrenResult{
		Children:  []api.WorkspaceChild{{Workspace: "web/a", Harness: "fake", Stop: "plan", State: "ready"}, {Workspace: "web/b", Harness: "fake", Stop: "ask", State: "ready"}},
		Proposals: []api.WorkspaceProposalInfo{{ID: "p2", Name: "c", Harness: "fake", Stop: "auto", Prompt: "go"}},
	})
	for _, want := range []string{"web/a · fake · stop plan ·", "web/b · fake · ", "proposal p2: c · fake · stop auto · waiting"} {
		if !strings.Contains(got, want) {
			t.Errorf("describe: no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "stop ask") {
		t.Errorf("describe names ask:\n%s", got)
	}
}

func TestWait(t *testing.T) {
	f := &fakeDaemon{children: api.WorkspaceChildrenResult{Children: []api.WorkspaceChild{
		{Workspace: "web/a", State: "ready", SessionID: "c1", SessionState: attention.AwaitingInput, SessionSince: 1},
	}}}
	s := &Server{Session: "s1", Orchestrate: true, Call: f.call, PollEvery: time.Millisecond}
	ctx := context.Background()
	if out, _ := s.call(ctx, "wait", nil); !strings.HasPrefix(out, "Nothing to wait for") {
		t.Fatalf("idle: %q", out)
	}
	// Through the protocol a wait answers from its own goroutine.
	got := serve(t, s, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"wait","arguments":{}}}`)
	if r, ok := got["7"]["result"].(map[string]any); !ok || !strings.HasPrefix(r["content"].([]any)[0].(map[string]any)["text"].(string), "Nothing to wait for") {
		t.Fatalf("wait over the protocol: %v", got)
	}
	f.set(func(r *api.WorkspaceChildrenResult) {
		r.Children[0].SessionState, r.Children[0].SessionSince = attention.Running, 2
	})
	if out, _ := s.call(ctx, "wait", json.RawMessage(`{"timeout_s":0}`)); !strings.HasPrefix(out, "Nothing changed within 0s") {
		t.Fatalf("timeout: %q", out)
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		f.set(func(r *api.WorkspaceChildrenResult) {
			r.Children[0].SessionState, r.Children[0].SessionSince = attention.AwaitingInput, 3
		})
	}()
	out, err := s.call(ctx, "wait", json.RawMessage(`{"workspaces":["a"],"timeout_s":5}`))
	if err != nil || !strings.Contains(out, "Changed:\nweb/a: turn ended") {
		t.Fatalf("turn end: %q %v", out, err)
	}
	// A proposal the person decides on ends a wait too.
	f.set(func(r *api.WorkspaceChildrenResult) {
		r.Proposals = []api.WorkspaceProposalInfo{{ID: "p1", Name: "x", Prompt: "do"}}
	})
	go func() {
		time.Sleep(20 * time.Millisecond)
		f.set(func(r *api.WorkspaceChildrenResult) { r.Proposals = nil })
	}()
	if out, _ := s.call(ctx, "wait", json.RawMessage(`{"timeout_s":5}`)); !strings.Contains(out, "proposal p1: started or declined") {
		t.Fatalf("proposal: %q", out)
	}
	// Cancelled (the client's notifications/cancelled): it ends at once.
	f.set(func(r *api.WorkspaceChildrenResult) { r.Children[0].SessionState = attention.Running })
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.call(cctx, "wait", nil); err == nil {
		t.Fatal("a cancelled wait returned no error")
	}
}

// A daemon that restarts during a wait does not end it: the wait asks
// again until the daemon answers.
func TestWaitOutlivesARestart(t *testing.T) {
	f := &fakeDaemon{children: api.WorkspaceChildrenResult{Children: []api.WorkspaceChild{
		{Workspace: "web/a", State: "ready", SessionID: "c1", SessionState: attention.Running, SessionSince: 1},
	}}}
	var mu sync.Mutex
	down := 0
	s := &Server{Session: "s1", Orchestrate: true, PollEvery: time.Millisecond, Call: func(method string, params, result any) error {
		mu.Lock()
		defer mu.Unlock()
		if down > 0 {
			down--
			if down == 0 {
				f.set(func(r *api.WorkspaceChildrenResult) {
					r.Children[0].SessionState, r.Children[0].SessionSince = attention.AwaitingInput, 2
				})
			}
			return errors.New("daemon not reachable")
		}
		return f.call(method, params, result)
	}}
	go func() {
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		down = 5
		mu.Unlock()
	}()
	out, err := s.call(context.Background(), "wait", json.RawMessage(`{"timeout_s":5}`))
	if err != nil || !strings.Contains(out, "Changed:\nweb/a: turn ended") {
		t.Fatalf("wait across a restart: %q %v", out, err)
	}
}

func TestReadAnswer(t *testing.T) {
	f := &fakeDaemon{children: api.WorkspaceChildrenResult{Children: []api.WorkspaceChild{
		{Workspace: "web/a", State: "ready", SessionID: "c1", SessionState: attention.AwaitingInput},
	}}, entries: []attention.Entry{
		{Kind: "prompt", Text: "first"}, {Kind: "message", Text: "old"},
		{Kind: "prompt", Text: "second"}, {Kind: "message", Text: "part one"}, {Kind: "tool_call", Text: "ls"},
		{Kind: "message", Text: "a subagent's", Subagent: "x"}, {Kind: "message", Text: "part two"},
	}}
	s := &Server{Session: "s1", Orchestrate: true, Call: f.call}
	out, err := s.call(context.Background(), "read_answer", json.RawMessage(`{"workspace":"web/a"}`))
	if err != nil || !strings.HasSuffix(out, "\npart one\n\npart two") {
		t.Fatalf("read_answer: %q %v", out, err)
	}
}

// TestWaitCap: the daemon passes each harness's cap (--max-wait); the tool
// says it and holds to it. Without one, MaxWait.
func TestWaitCap(t *testing.T) {
	desc := func(s *Server) string {
		for _, x := range s.orchestrationTools() {
			if x.Name == "wait" {
				b, _ := json.Marshal(x)
				return string(b)
			}
		}
		return ""
	}
	if d := desc(&Server{Orchestrate: true}); !strings.Contains(d, "Default 120 s, at most 270 s.") || !strings.Contains(d, "(default 120, at most 270)") {
		t.Fatalf("without a cap: %s", d)
	}
	if d := desc(&Server{Orchestrate: true, WaitCap: 480}); !strings.Contains(d, "Default 120 s, at most 480 s.") || !strings.Contains(d, "(default 120, at most 480)") {
		t.Fatalf("cap 480: %s", d)
	}
	if d := desc(&Server{Orchestrate: true, WaitCap: 60}); !strings.Contains(d, "Default 60 s, at most 60 s.") {
		t.Fatalf("cap 60: %s", d)
	}
	f := &fakeDaemon{children: api.WorkspaceChildrenResult{Children: []api.WorkspaceChild{
		{Workspace: "web/a", State: "ready", SessionID: "c1", SessionState: attention.Running, SessionSince: 1},
	}}}
	s := &Server{Session: "s1", Orchestrate: true, WaitCap: 1, Call: f.call, PollEvery: time.Millisecond}
	start := time.Now()
	if out, _ := s.call(context.Background(), "wait", json.RawMessage(`{"timeout_s":200}`)); !strings.HasPrefix(out, "Nothing changed within 1s") {
		t.Fatalf("capped wait: %q", out)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("capped wait took %s", d)
	}
}
