package agentmcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
)

// serve runs the server over the requests and returns its answers by id.
func serve(t *testing.T, s *Server, reqs ...string) map[string]map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := s.Serve(strings.NewReader(strings.Join(reqs, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		got[string(must(json.Marshal(m["id"])))] = m
	}
	return got
}

func must(b []byte, _ error) []byte { return b }

func TestProtocol(t *testing.T) {
	var calls []string
	s := &Server{Session: "s1", Version: "test", NoCommit: true, Call: func(method string, params, result any) error {
		calls = append(calls, method)
		if method == api.MWorkspaceProposePR {
			p := params.(api.WorkspaceProposePRParams)
			if p.Session != "s1" || p.Title != "T" || !p.Draft {
				t.Errorf("propose params %+v", p)
			}
			*result.(*api.WorkspaceProposePRResult) = api.WorkspaceProposePRResult{Workspace: "web/a"}
			return nil
		}
		return errors.New("refused")
	}}
	got := serve(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"pull_request","arguments":{"title":"T","draft":true}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"commit","arguments":{"message":"m"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"pr_status"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/list"}`,
	)
	if r := got["1"]["result"].(map[string]any); r["protocolVersion"] != "2025-03-26" || r["serverInfo"].(map[string]any)["name"] != "sulky" {
		t.Fatalf("initialize: %v", r)
	}
	var names []string
	for _, x := range got["2"]["result"].(map[string]any)["tools"].([]any) {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "pull_request,pr_status,read_terminal" {
		t.Fatalf("tools without commit: %v", names)
	}
	text := func(id string) (string, bool) {
		r := got[id]["result"].(map[string]any)
		return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
	}
	if txt, isErr := text("3"); isErr || !strings.Contains(txt, `Proposed the pull request "T" for web/a`) {
		t.Fatalf("pull_request: %q %v", txt, isErr)
	}
	if txt, isErr := text("4"); !isErr || !strings.Contains(txt, `unknown tool "commit"`) {
		t.Fatalf("commit with --no-commit: %q %v", txt, isErr)
	}
	if txt, isErr := text("5"); !isErr || txt != "refused" {
		t.Fatalf("an API error is the tool's error: %q %v", txt, isErr)
	}
	if got["6"]["error"] == nil {
		t.Fatal("unknown method answered")
	}
	if strings.Join(calls, ",") != "workspace.propose_pr,session.get" {
		t.Fatalf("calls %v", calls)
	}
}

// The fold words sulky's tools by name (attention.SulkyTools): it knows
// every tool the server offers, and none it does not.
func TestToolsKnownToTheFold(t *testing.T) {
	var names []string
	for _, x := range (&Server{Orchestrate: true}).tools() {
		names = append(names, x.Name)
	}
	slices.Sort(names)
	known := slices.Sorted(slices.Values(attention.SulkyTools))
	if !slices.Equal(names, known) {
		t.Fatalf("server's tools %v, the fold's %v", names, known)
	}
}

// Without git (--no-git) the server offers no git tools and answers a call
// to one without asking the daemon; read_terminal and the orchestration
// tools stay, and start_workspace takes no base.
func TestNoGit(t *testing.T) {
	var calls []string
	s := &Server{Session: "s1", NoGit: true, Orchestrate: true, Call: func(method string, params, result any) error {
		calls = append(calls, method)
		return errors.New("refused")
	}}
	got := serve(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"commit","arguments":{"message":"m"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"pull_request","arguments":{"title":"T"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"pr_status"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"read_terminal"}}`,
	)
	instr := got["1"]["result"].(map[string]any)["instructions"].(string)
	if strings.Contains(instr, "git") || strings.Contains(instr, "commit") || !strings.Contains(instr, "read_terminal") {
		t.Fatalf("instructions: %q", instr)
	}
	var names []string
	for _, x := range got["2"]["result"].(map[string]any)["tools"].([]any) {
		tl := x.(map[string]any)
		names = append(names, tl["name"].(string))
		if tl["name"] == "start_workspace" {
			props := tl["inputSchema"].(map[string]any)["properties"].(map[string]any)
			if _, ok := props["base"]; ok || strings.Contains(tl["description"].(string), "worktree") {
				t.Fatalf("start_workspace without git: %v", tl)
			}
		}
	}
	if want := "read_terminal,harnesses,start_workspace,workspaces,send_prompt,wait,read_answer"; strings.Join(names, ",") != want {
		t.Fatalf("tools %v, want %s", names, want)
	}
	for _, id := range []string{"3", "4", "5"} {
		r := got[id]["result"].(map[string]any)
		if txt := r["content"].([]any)[0].(map[string]any)["text"].(string); !r["isError"].(bool) || !strings.Contains(txt, "no git repo") {
			t.Fatalf("call %s: %q", id, txt)
		}
	}
	if !slices.Equal(calls, []string{api.MSessionReadTerminal}) {
		t.Fatalf("calls %v: only read_terminal goes to the daemon", calls)
	}
}
