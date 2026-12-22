package attention

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/eventlog"
)

var prompt = step{"out", `{"jsonrpc":"2.0","id":"b-3","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"plan"}]}}`}

func turnEnd(id string) step {
	return step{"in", `{"jsonrpc":"2.0","id":"` + id + `","result":{"stopReason":"end_turn"}}`}
}

// sulkyEntries folds the steps after the handshake and a prompt and
// returns the transcript's tool call entries.
func sulkyEntries(t *testing.T, steps ...step) []Entry {
	t.Helper()
	b := NewTranscript("s")
	all := append(append(append([]step{}, handshake...), prompt), steps...)
	for i, st := range all {
		b.Add(eventlog.Envelope{Seq: int64(i + 1), TS: int64(100 + i), Dir: st.dir, Frame: json.RawMessage(st.frame)})
	}
	var out []Entry
	for _, e := range b.Entries {
		if e.Kind == KindToolCall {
			out = append(out, e)
		}
	}
	return out
}

func sulkyJSON(c *SulkyCall) string {
	if c == nil {
		return "nil"
	}
	b, _ := json.Marshal(c)
	return string(b)
}

// Each harness reports a call of sulky's tools its own way; the entry
// carries the tool, its input and the start of its answer either way, and
// other servers' calls carry nothing.
func TestSulkyCallPerHarness(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
		want  string
	}{
		{"claude", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"c1","name":"mcp__sulky__start_workspace","title":"sulky: start_workspace","kind":"other","status":"pending",
				"rawInput":{"prompt":"Write the tax tests","harness":"opencode","model":"sonnet-5.5","name":"tax-tests","stop":"plan"},"_meta":{"claudeCode":{"toolName":"mcp__sulky__start_workspace"}}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"c1","_meta":{"claudeCode":{"toolName":"mcp__sulky__start_workspace","toolResponse":[{"type":"text","text":"Proposed (proposal p1). The person decides."}]}}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Proposed (proposal p1). The person decides."}}]}`),
		}, `{"tool":"start_workspace","input":{"prompt":"Write the tax tests","harness":"opencode","model":"sonnet-5.5","name":"tax-tests","stop":"plan"},"result":"Proposed (proposal p1). The person decides."}`},
		{"codex", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"exec-1","kind":"execute","title":"sulky: send_prompt","status":"in_progress",
				"rawInput":{"server":"sulky","tool":"send_prompt","arguments":{"workspace":"tax-tests","text":"Run them again"}},"_meta":{"is_mcp_tool_call":true}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"exec-1","status":"completed","rawOutput":{"result":{"content":[{"type":"text","text":"Sent to shop/tax-tests. Use wait, then read_answer."}]},"error":null}}`),
		}, `{"tool":"send_prompt","input":{"workspace":"tax-tests","text":"Run them again"},"result":"Sent to shop/tax-tests. Use wait, then read_answer."}`},
		{"codex error", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"exec-2","kind":"execute","title":"sulky: read_answer","status":"in_progress",
				"rawInput":{"server":"sulky","tool":"read_answer","arguments":{"workspace":"nope"}},"_meta":{"is_mcp_tool_call":true}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"exec-2","status":"failed","rawOutput":{"result":null,"error":{"message":"nope is not a workspace you started"}}}`),
		}, `{"tool":"read_answer","input":{"workspace":"nope"},"result":"nope is not a workspace you started"}`},
		{"antigravity", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"call_1","name":"call_mcp_tool","kind":"execute","title":"MCP Tool commit","status":"in_progress",
				"args":{"Arguments":{"message":"Add the tax tests"},"ServerName":"sulky","ToolName":"commit"},"rawInput":{"Arguments":{"message":"Add the tax tests"},"ServerName":"sulky","ToolName":"commit"}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"call_1","name":"call_mcp_tool","status":"completed","kind":"execute","title":"MCP Tool commit",
				"rawInput":{"Arguments":{"message":"Add the tax tests"},"ServerName":"sulky","ToolName":"commit"},"rawOutput":"shop/site: committed 3f2a1c9 (2 files)","content":[{"type":"content","content":{"type":"text","text":"shop/site: committed 3f2a1c9 (2 files)"}}]}`),
		}, `{"tool":"commit","input":{"message":"Add the tax tests"},"result":"shop/site: committed 3f2a1c9 (2 files)"}`},
		{"opencode code mode", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"oc1","name":"execute","title":"execute","kind":"other","status":"pending","locations":[],"rawInput":{}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"oc1","status":"in_progress","kind":"other","title":"execute","rawInput":{"code":"const r = await tools.sulky.wait({ workspaces: [\"tax-tests\", 'docs',], timeout_s: 60 });\nreturn r;"}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"oc1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Changed:\nshop/tax-tests: turn ended\n\nshop/tax-tests · opencode"}}],
				"rawOutput":{"metadata":{"toolCalls":[{"tool":"sulky.wait","status":"completed","input":{"workspaces":["tax-tests","docs"],"timeout_s":60}}],"truncated":false}}}`),
		}, `{"tool":"wait","input":{"workspaces":["tax-tests","docs"],"timeout_s":60},"result":"Changed:\nshop/tax-tests: turn ended"}`},
		{"opencode code mode, tool name escaped", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"oc4","name":"execute","title":"execute","kind":"other","status":"pending","rawInput":{}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"oc4","status":"completed",
				"rawOutput":{"metadata":{"toolCalls":[{"tool":"s\u0075lky.wait","status":"completed","input":{"workspaces":["docs"]}}]}}}`),
		}, `{"tool":"wait","input":{"workspaces":["docs"]}}`},
		{"opencode code mode, several calls", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"oc3","name":"execute","title":"execute","kind":"other","status":"pending","rawInput":{}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"oc3","status":"in_progress","rawInput":{"code":"await tools.sulky.send_prompt({workspace: 'docs', text: 'go'});\nawait tools.github.list({});\nreturn tools.sulky.wait({workspaces: ['docs']});"}}`),
		}, `{"tool":"send_prompt","input":{"workspace":"docs","text":"go"},"more":[{"tool":"wait","input":{"workspaces":["docs"]}}]}`},
		{"opencode without code mode", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"oc2","name":"sulky_commit","title":"sulky_commit","kind":"other","status":"pending","rawInput":{"message":"Add the tax tests"}}`),
			upd(`{"sessionUpdate":"tool_call_update","toolCallId":"oc2","status":"completed","rawOutput":{"output":"shop/site: committed 3f2a1c9 (2 files)","metadata":{}}}`),
		}, `{"tool":"commit","input":{"message":"Add the tax tests"},"result":"shop/site: committed 3f2a1c9 (2 files)"}`},
		{"title only, tolerant input", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"sulky: wait","kind":"other","status":"pending","rawInput":{"workspaces":"tax-tests","timeout_s":"90"}}`),
		}, `{"tool":"wait","input":{"workspaces":["tax-tests"],"timeout_s":90}}`},
		{"another server", []step{
			upd(`{"sessionUpdate":"tool_call","toolCallId":"x1","name":"mcp__github__wait","title":"github: wait","kind":"other","status":"pending","rawInput":{"workspaces":["a"]},"_meta":{"claudeCode":{"toolName":"mcp__github__wait"}}}`),
			upd(`{"sessionUpdate":"tool_call","toolCallId":"x2","kind":"execute","title":"echo: whoami","status":"in_progress","rawInput":{"server":"echo","tool":"whoami","arguments":{}},"_meta":{"is_mcp_tool_call":true}}`),
			upd(`{"sessionUpdate":"tool_call","toolCallId":"x3","name":"mcp__sulky__rm_rf","title":"sulky: rm_rf","kind":"other","status":"pending","rawInput":{}}`),
			upd(`{"sessionUpdate":"tool_call","toolCallId":"x4","name":"call_mcp_tool","kind":"execute","title":"MCP Tool wait","status":"in_progress","rawInput":{"Arguments":{"workspaces":["a"]},"ServerName":"echo","ToolName":"wait"}}`),
		}, `nil`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			es := sulkyEntries(t, c.steps...)
			if len(es) == 0 {
				t.Fatal("no tool call entry")
			}
			if got := sulkyJSON(es[0].Sulky); got != c.want {
				t.Fatalf("got  %s\nwant %s", got, c.want)
			}
			for _, e := range es[1:] {
				if e.Sulky != nil {
					t.Fatalf("another server's call worded: %s", sulkyJSON(e.Sulky))
				}
			}
		})
	}
}

// A long text argument and a long answer are cut: an entry stays small.
func TestSulkyCallIsSmall(t *testing.T) {
	long := strings.Repeat("word ", 1000)
	answer := strings.Repeat("line\n", 20)
	es := sulkyEntries(t,
		upd(`{"sessionUpdate":"tool_call","toolCallId":"c1","name":"mcp__sulky__start_workspace","title":"sulky: start_workspace","status":"pending","rawInput":{"prompt":"`+long+`"}}`),
		upd(`{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","content":[{"type":"content","content":{"type":"text","text":`+mustJSON(answer)+`}}]}`),
	)
	c := es[0].Sulky
	if c == nil || len(c.Input.Prompt) > MaxSulkyText+len("…") || strings.Count(c.Result, "\n") != maxResultLines {
		t.Fatalf("not cut: %d bytes of prompt, result %q", len(c.Input.Prompt), c.Result)
	}
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// A call of wait waits for the workspaces it names, or for all with none,
// while it is pending and, once it completed, for the rest of the turn (the
// agent answers what it returned for); a failed call ends it, and so do its
// run and its process. A fold of the same log knows it again (a daemon
// restart).
func TestSulkyWaits(t *testing.T) {
	wait := func(id, input string) step {
		return upd(`{"sessionUpdate":"tool_call","toolCallId":"` + id + `","name":"mcp__sulky__wait","title":"sulky: wait","kind":"other","status":"pending","rawInput":` + input + `}`)
	}
	done := func(id string) step {
		return upd(`{"sessionUpdate":"tool_call_update","toolCallId":"` + id + `","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Changed"}}]}`)
	}
	covers := func(s *State) string {
		var out []string
		for _, w := range s.Waits() {
			if w.All {
				out = append(out, "all")
				continue
			}
			out = append(out, strings.Join(w.Workspaces, "+"))
		}
		return strings.Join(out, ",")
	}
	cases := []struct {
		name    string
		steps   []step
		want    string
		changed []int // results (after handshake and prompt) that change the waits
	}{
		{"named", []step{wait("w1", `{"workspaces":["tax-tests","shop/docs"]}`)}, "tax-tests+shop/docs", []int{0}},
		{"all", []step{wait("w1", `{}`)}, "all", []int{0}},
		{"input comes later", []step{wait("w1", `{}`), upd(`{"sessionUpdate":"tool_call_update","toolCallId":"w1","rawInput":{"workspaces":["docs"]}}`)}, "docs", []int{0, 1}},
		{"completed", []step{wait("w1", `{}`), done("w1")}, "all", []int{0}},
		{"completed, then the turn ended", []step{wait("w1", `{}`), done("w1"), turnEnd("b-3")}, "", []int{0, 2}},
		{"completed, then the process ended", []step{wait("w1", `{}`), done("w1"), {"sys", `{"event":"harness_exit","code":1}`}}, "", []int{0, 2}},
		{"completed twice", []step{wait("w1", `{}`), done("w1"), wait("w2", `{}`), done("w2")}, "all", []int{0, 2, 3}},
		{"failed", []step{wait("w1", `{}`), upd(`{"sessionUpdate":"tool_call_update","toolCallId":"w1","status":"failed"}`)}, "", []int{0, 1}},
		{"turn ended", []step{wait("w1", `{}`), turnEnd("b-3")}, "", []int{0, 1}},
		{"process ended", []step{wait("w1", `{}`), {"sys", `{"event":"harness_exit","code":1}`}}, "", []int{0, 1}},
		{"another tool", []step{upd(`{"sessionUpdate":"tool_call","toolCallId":"c1","name":"mcp__sulky__workspaces","title":"sulky: workspaces","status":"pending","rawInput":{}}`)}, "", nil},
		{"unreadable code", []step{upd(`{"sessionUpdate":"tool_call","toolCallId":"oc1","name":"execute","title":"execute","status":"in_progress","rawInput":{"code":"return await tools.sulky.wait({workspaces: names});"}}`)}, "", nil},
		{"two waits", []step{wait("w1", `{"workspaces":["a"]}`), wait("w2", `{"workspaces":["b"]}`), done("w1")}, "b,a", []int{0, 1, 2}},
		{"code mode: every wait of the code", []step{upd(`{"sessionUpdate":"tool_call","toolCallId":"oc1","name":"execute","title":"execute","status":"in_progress","rawInput":{"code":"await tools.sulky.wait({workspaces: ['a']}); await tools.sulky.send_prompt({workspace: 'b', text: 'x'}); await tools.sulky.wait({});"}}`)}, "a,all", []int{0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			steps := append(append(append([]step{}, handshake...), prompt), c.steps...)
			s, rs := run(t, steps)
			if got := covers(s); got != c.want {
				t.Fatalf("waits %q, want %q", got, c.want)
			}
			var changed []int
			for i, r := range rs[len(handshake)+1:] {
				if r.WaitsChanged {
					changed = append(changed, i)
				}
			}
			if fmt.Sprint(changed) != fmt.Sprint(c.changed) {
				t.Fatalf("waits changed at %v, want %v", changed, c.changed)
			}
			again, _ := run(t, steps)
			if covers(again) != c.want {
				t.Fatal("a fold of the same log differs")
			}
		})
	}
	// A turn that starts after a call nobody finished does not wait.
	s, _ := run(t, append(append(append([]step{}, handshake...), prompt), wait("w1", `{}`),
		step{"out", `{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"acp-1"}}`},
		step{"in", `{"jsonrpc":"2.0","id":"b-3","result":{"stopReason":"cancelled"}}`},
		step{"out", `{"jsonrpc":"2.0","id":"b-4","method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"go on"}]}}`}))
	if len(s.Waits()) != 0 {
		t.Fatalf("a cancelled turn's wait still waits: %+v", s.Waits())
	}
}

func TestWaitCovers(t *testing.T) {
	w := WaitCover{Workspaces: []string{"tax-tests", " shop/docs ", ""}}
	for ref, want := range map[string]bool{"shop/tax-tests": true, "shop/docs": true, "web/tax-tests": true, "shop/tax": false, "shop/my-tax-tests": false, "shop/x": false} {
		if w.Covers(ref) != want {
			t.Errorf("%s: %v", ref, !want)
		}
	}
	if !(WaitCover{All: true}).Covers("any/thing") {
		t.Error("all covers nothing")
	}
}

// OpenCode's code is JavaScript: plain literals are read, anything that
// computes a value is not.
func TestJSArgs(t *testing.T) {
	for in, want := range map[string]string{
		`)`: `{}`,
		` { workspaces: ["a", 'b',], timeout_s: 5 })`:                            `{"workspaces":["a","b"],"timeout_s":5}`,
		`{"prompt": "say \"hi\"\n", draft: true, x: null, y: undefined}, other)`: `{"prompt":"say \"hi\"\n","draft":true,"x":null,"y":null}`,
		"{text: `two\nlines`})":                                                  `{"text":"two\nlines"}`,
		`{name: 'café', n: -1.5e2})`:                                             `{"name":"café","n":-150}`,
		`{workspaces: names})`:                                                   ``,
		`{names})`:                                                               ``,
		"{text: `a ${b}`})":                                                      ``,
		`{a: 1 + 2})`:                                                            ``,
		`{a: "open`:                                                              ``,
		`[[[[[[[[[[[[[[[[[[[[1]]]]]]]]]]]]]]]]]]])`:                              ``,
	} {
		v, ok := jsArgs(in)
		if want == "" {
			if ok {
				t.Errorf("%s: read as %s", in, v)
			}
			continue
		}
		if !ok || string(v) != want {
			t.Errorf("%s: %s %v, want %s", in, v, ok, want)
		}
	}
}
