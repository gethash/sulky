package attention

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/eventlog"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/equivalence.golden")

// equivalenceLogs are the inputs of TestFoldEquivalence: the fake agent's
// REPLAY scripts as the daemon logged them (testdata/replay), the bench
// logs and the bench's large tool output.
func equivalenceLogs(t *testing.T) map[string][]eventlog.Envelope {
	t.Helper()
	logs := map[string][]eventlog.Envelope{
		"bench-chat":   benchEnvs(256<<10, false),
		"bench-tools":  benchEnvs(1<<20, true),
		"large-output": largeOutputEnvs(),
	}
	paths, _ := filepath.Glob(filepath.Join("testdata", "replay", "*.log"))
	if len(paths) == 0 {
		t.Fatal("no replay logs in testdata/replay")
	}
	for _, p := range paths {
		var envs []eventlog.Envelope
		if err := eventlog.Read(p, 0, func(e eventlog.Envelope) error {
			e.Frame = slices.Clone(e.Frame)
			envs = append(envs, e)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		logs["replay-"+strings.TrimSuffix(filepath.Base(p), ".log")] = envs
	}
	return logs
}

// equivalenceDump is everything the fold, the transcript and the live
// path make of envs, as JSON: per envelope the Result and what the
// supervisor publishes with it, then the transcript and the final state.
func equivalenceDump(envs []eventlog.Envelope) []byte {
	var out []byte
	line := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		out = append(append(out, b...), '\n')
	}
	s, cmds, tr := New("s", 0), NewCommandFacts(), NewTranscript("s")
	for _, e := range envs {
		r := s.Fold(e)
		line(r)
		live := map[string]any{}
		for _, id := range cmds.Add(e, r) {
			info, ok := cmds.Info(id)
			live["cmd:"+id] = []any{info, ok}
		}
		f := r.Frame
		text, msgID := f.Chunk()
		output, appendTo, hasOutput := f.Output()
		live["chunk"] = []string{text, msgID}
		live["files"] = f.Files()
		live["output"] = []any{output, appendTo, hasOutput}
		if e.Dir == eventlog.DirOut {
			live["prompt"] = f.Prompt()
		}
		line(live)
		tr.Add(e)
		line([]any{tr.LastSeq, tr.AtRest, len(tr.Entries)})
	}
	line(tr.Entries)
	line(tr.States)
	line(tr.Turns)
	line(tr.Report)
	line(tr.Subagents())
	line(s)
	return out
}

// TestFoldEquivalence: the fold, the transcript and the live path make
// exactly what they made before they shared the frames the fold decodes
// (testdata/equivalence.golden holds a hash of equivalenceDump per log).
// Rewrite the hashes with -update only for a change that is meant to
// change what they make.
func TestFoldEquivalence(t *testing.T) {
	golden := filepath.Join("testdata", "equivalence.golden")
	logs := equivalenceLogs(t)
	var names []string
	for name := range logs {
		names = append(names, name)
	}
	slices.Sort(names)
	var got strings.Builder
	for _, name := range names {
		fmt.Fprintf(&got, "%s %x\n", name, sha256.Sum256(equivalenceDump(logs[name])))
	}
	if *updateGolden {
		if err := os.WriteFile(golden, []byte(got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Fatalf("fold outputs changed:\ngot\n%swant\n%s", got.String(), want)
	}
}

// The decoders as they were before Frame, each decoding the raw frame
// again: what the frame the fold hands on must give.

func legacyUpdate(frame json.RawMessage) (*acp.Message, acp.SessionUpdate, bool, error) {
	m, err := acp.Parse(frame)
	if err != nil {
		return nil, acp.SessionUpdate{}, false, err
	}
	var u acp.SessionUpdate
	switch m.Method {
	case acp.MethodSessionUpdate, acp.MethodChildUpdate:
	default:
		return m, u, false, nil
	}
	var n struct {
		Update json.RawMessage `json:"update"`
	}
	if json.Unmarshal(m.Params, &n) != nil || json.Unmarshal(n.Update, &u) != nil {
		return m, u, false, nil
	}
	return m, u, true, nil
}

func legacyChunkOf(frame json.RawMessage) (string, string) {
	_, u, _, err := legacyUpdate(frame)
	if err != nil {
		return "", ""
	}
	return u.ContentText(), u.MessageID
}

func legacyFrameFiles(frame json.RawMessage) []acp.Location {
	m, u, ok, err := legacyUpdate(frame)
	if err != nil {
		return nil
	}
	var content, locations json.RawMessage
	switch m.Method {
	case acp.MethodRequestPermission:
		var p acp.RequestPermissionParams
		if json.Unmarshal(m.Params, &p) != nil {
			return nil
		}
		content, locations = p.ToolCall.Content, p.ToolCall.Locations
	case acp.MethodSessionUpdate, acp.MethodChildUpdate:
		if !ok {
			return nil
		}
		content, locations = u.Content, u.Locations
	}
	if len(content) == 0 && len(locations) == 0 {
		return nil
	}
	return acp.ToolLocations(content, locations)
}

func legacyRawOutputText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str, str != ""
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(raw, &o) != nil {
		return "", false
	}
	field := func(k string) string {
		var v string
		_ = json.Unmarshal(o[k], &v)
		return v
	}
	if t := cmp.Or(field("output"), field("formatted_output"), field("aggregated_output")); t != "" {
		return t, true
	}
	t := strings.Trim(field("stdout")+"\n"+field("stderr"), "\n")
	return t, t != ""
}

func legacyToolOutput(frame json.RawMessage) (string, bool, bool) {
	_, u, ok, err := legacyUpdate(frame)
	if err != nil || !ok {
		return "", false, false
	}
	switch u.SessionUpdate {
	case "tool_call":
		if u.Status != "completed" && u.Status != "failed" {
			return "", false, false
		}
	case "tool_call_update":
	default:
		return "", false, false
	}
	if t, ok := contentText(u.Content); ok && !describes(u.RawInput, t) {
		return dropCwdReset(unfence(t)), false, true
	}
	if t, ok := legacyRawOutputText(u.RawOutput); ok {
		return dropCwdReset(unfence(t)), false, true
	}
	var meta struct {
		Out *struct {
			Data string `json:"data"`
		} `json:"terminal_output"`
		Delta *struct {
			Data string `json:"data"`
		} `json:"terminal_output_delta"`
	}
	if json.Unmarshal(u.Meta, &meta) == nil {
		for _, o := range []*struct {
			Data string `json:"data"`
		}{meta.Out, meta.Delta} {
			if o != nil && o.Data != "" {
				return o.Data, true, true
			}
		}
	}
	return "", false, false
}

func legacyPromptText(frame json.RawMessage) string {
	m, err := acp.Parse(frame)
	if err != nil {
		return ""
	}
	var p acp.PromptRef
	_ = json.Unmarshal(m.Params, &p)
	var parts []string
	for _, b := range p.Prompt {
		if b.Type == "text" && !b.AgentOnly() {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func legacyExitOf(u acp.SessionUpdate) (*int, bool) {
	var meta struct {
		Exit *struct {
			Code *int `json:"exit_code"`
		} `json:"terminal_exit"`
	}
	_ = json.Unmarshal(u.Meta, &meta)
	final := u.Status == "completed" || u.Status == "failed" || meta.Exit != nil
	if !final {
		return nil, false
	}
	if meta.Exit != nil && meta.Exit.Code != nil {
		return meta.Exit.Code, true
	}
	var str string
	if json.Unmarshal(u.RawOutput, &str) == nil {
		if m := exitFirstLine.FindStringSubmatch(str); m != nil && u.Status == "failed" {
			if n, err := strconv.Atoi(m[1]); err == nil {
				return &n, true
			}
		}
		return nil, true
	}
	var out struct {
		Metadata struct {
			Status string `json:"status"`
			Exit   *int   `json:"exit"`
		} `json:"metadata"`
		ExitCode *int `json:"exit_code"`
	}
	if json.Unmarshal(u.RawOutput, &out) != nil || out.Metadata.Status == "running" {
		return nil, true
	}
	if out.Metadata.Exit != nil {
		return out.Metadata.Exit, true
	}
	return out.ExitCode, true
}

func legacyOneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

// edgeFrames are frames the logs do not hold: broken ones, odd shapes of
// rawOutput, a call the person rejected that the agent then completes
// (the fold counts it failed), OpenCode's child_update.
func edgeFrames() []eventlog.Envelope {
	upd := func(u string) string {
		return `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":` + u + `}}`
	}
	frames := []struct{ dir, frame string }{
		{"out", `{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/repo","mcpServers":[]}}`},
		{"in", `{"jsonrpc":"2.0","id":1,"result":{"sessionId":"acp-1"}}`},
		{"out", `{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"acp-1","prompt":[{"type":"text","text":"look"},{"type":"image","mimeType":"image/png","data":"iVBORw0KGgo="},{"type":"text","text":"for the agent","annotations":{"audience":["assistant"]}},{"type":"text","text":"again","uri":5}]}}`},
		{"in", `{"jsonrpc":"2.0","id":7,"method":"session/request_permission","params":{"sessionId":"acp-1","toolCall":{"toolCallId":"r1","title":"rm -rf build","kind":"execute","rawInput":{"command":"rm -rf build"},"locations":[{"path":"/repo/build"}]},"options":[{"optionId":"no","name":"No","kind":"reject_once"}]}}`},
		{"out", `{"jsonrpc":"2.0","id":7,"result":{"outcome":{"outcome":"selected","optionId":"no"}}}`},
		{"in", upd(`{"sessionUpdate":"tool_call","toolCallId":"r1","title":"rm -rf build","kind":"execute","status":"in_progress","rawInput":{"command":"rm -rf build"}}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"r1","status":"completed","rawOutput":"Exit code 1\nrefused"}`)},
		{"in", upd(`{"sessionUpdate":"tool_call","toolCallId":"x1","title":"make","kind":"execute","status":"in_progress","rawInput":{"command":"make"}}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"failed","rawOutput":"Exit code 2\nmake: *** no rule"}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","rawOutput":null}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","rawOutput":5}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","rawOutput":{"Output":"case","stdout":"out","stderr":"err"}}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","rawOutput":{"output":7,"formatted_output":"","aggregated_output":"agg"}}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","rawOutput":  "  spaced"}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","rawOutput":{"metadata":{"status":"running","exit":3}}}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","_meta":{"terminal_output_delta":{"data":"more\n"}}}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"x1","status":"completed","_meta":{"terminal_exit":{"exit_code":4}}}`)},
		{"in", upd(`{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit","kind":"edit","status":"pending","locations":[{"path":"/repo/a.go","line":-2},{"path":"/repo/a.go","line":9}],"content":[{"type":"diff","path":"/repo/b.go","oldText":"x","newText":"y"},{"type":"diff","path":""}]}`)},
		{"in", upd(`{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"completed","content":[{"type":"diff","path":"/repo/c.go","newText":"z"}],"locations":"broken"}`)},
		{"in", upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"  two\twords\n\n"},"messageId":"m1"}`)},
		{"in", upd(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":5},"messageId":"m1"}`)},
		{"in", upd(`{"sessionUpdate":"agent_message_chunk","content":"plain","messageId":7}`)},
		{"in", upd(`"not an object"`)},
		{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":5,"update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hm"}}}}`},
		{"in", `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"first"}},"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"second"}}}}`},
		{"in", `{"jsonrpc":"2.0","method":"opencode/session/child_update","params":{"childSessionId":"c1","parentSessionId":"acp-1","rootSessionId":"acp-1","title":"look","update":{"sessionUpdate":"tool_call","toolCallId":"c-t1","title":"Read","kind":"read","status":"completed","locations":[{"path":"/repo/r.go"}]}}}`},
		{"in", `{not json`},
		{"in", `{"jsonrpc":"2.0","id":2,"result":{"stopReason":"end_turn"}}`},
	}
	sys, _ := json.Marshal(eventlog.Sys{Event: eventlog.SysStarted, PID: 1})
	envs := []eventlog.Envelope{{Seq: 1, TS: benchEpoch, Dir: eventlog.DirSys, Frame: sys}}
	for i, f := range frames {
		envs = append(envs, eventlog.Envelope{Seq: int64(i + 2), TS: benchEpoch + int64(i+1), Dir: f.dir, Frame: json.RawMessage(f.frame)})
	}
	return envs
}

// TestFrameMatchesLegacy: what the frame the fold hands on gives (and a
// frame decoded on its own) equals what the decoders that parsed the
// raw frame again gave, for every envelope of the equivalence logs and
// the edge frames; and so do oneLine and exitOf on what they read.
func TestFrameMatchesLegacy(t *testing.T) {
	logs := equivalenceLogs(t)
	logs["edge"] = edgeFrames()
	for name, envs := range logs {
		s := New("s", 0)
		for _, e := range envs {
			r := s.Fold(e)
			for _, f := range []*Frame{r.Frame, NewFrame(e.Frame)} {
				where := fmt.Sprintf("%s seq %d", name, e.Seq)
				gt, gm := f.Chunk()
				wt, wm := legacyChunkOf(e.Frame)
				if gt != wt || gm != wm {
					t.Fatalf("%s: chunk %q %q, want %q %q", where, gt, gm, wt, wm)
				}
				if g, w := f.Files(), legacyFrameFiles(e.Frame); !reflect.DeepEqual(g, w) {
					t.Fatalf("%s: files %v, want %v", where, g, w)
				}
				go1, ga, gok := f.Output()
				wo, wa, wok := legacyToolOutput(e.Frame)
				if go1 != wo || ga != wa || gok != wok {
					t.Fatalf("%s: output %q %v %v, want %q %v %v", where, go1, ga, gok, wo, wa, wok)
				}
				if g, w := f.Prompt(), legacyPromptText(e.Frame); g != w {
					t.Fatalf("%s: prompt %q, want %q", where, g, w)
				}
				m, err := f.Message()
				lm, _, _, lerr := legacyUpdate(e.Frame)
				if (err == nil) != (lerr == nil) || err == nil && !reflect.DeepEqual(m, lm) {
					t.Fatalf("%s: message %+v %v, want %+v %v", where, m, err, lm, lerr)
				}
				u, ok := f.Update()
				_, lu, lok, _ := legacyUpdate(e.Frame)
				if ok != lok || !reflect.DeepEqual(u, lu) {
					t.Fatalf("%s: update %+v %v, want %+v %v", where, u, ok, lu, lok)
				}
				ge, gf := exitOf(u)
				we, wf := legacyExitOf(u)
				if gf != wf || (ge == nil) != (we == nil) || ge != nil && *ge != *we {
					t.Fatalf("%s: exit %v %v, want %v %v", where, ge, gf, we, wf)
				}
				if g, w := oneLine(r.Index.Summary+" "+gt, 200), legacyOneLine(r.Index.Summary+" "+gt, 200); g != w {
					t.Fatalf("%s: oneLine %q, want %q", where, g, w)
				}
			}
		}
	}
}

// TestGrowingText: a message that streams in many chunks reads as
// cutText over the chunks joined, also across the cap, and keeps reading
// so after the entry closed.
func TestGrowingText(t *testing.T) {
	for _, chunk := range []string{"words and more words ", strings.Repeat("é", 50), "x" + strings.Repeat("€", 33), strings.Repeat("x", 3000)} {
		b := NewTranscript("s")
		var want string
		s := 1
		add := func(e eventlog.Envelope) { b.Add(e); s++ }
		add(eventlog.Envelope{Seq: int64(s), TS: 1, Dir: eventlog.DirOut, Frame: json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"session/prompt","params":{"sessionId":"a","prompt":[{"type":"text","text":"go"}]}}`)})
		text, _ := json.Marshal(chunk)
		for i := 0; i < 3*MaxEntryText/len(chunk)+3; i++ {
			add(eventlog.Envelope{Seq: int64(s), TS: 2, Dir: eventlog.DirIn, Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"a","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":` + string(text) + `}}}}`)})
			if len(want) < MaxEntryText {
				want = cutText(want + chunk)
			}
			if got := b.Entries[len(b.Entries)-1].Text; got != want {
				t.Fatalf("chunk %q #%d: %d bytes, want %d", chunk, i, len(got), len(want))
			}
		}
		add(eventlog.Envelope{Seq: int64(s), TS: 3, Dir: eventlog.DirIn, Frame: json.RawMessage(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"a","update":{"sessionUpdate":"tool_call","toolCallId":"t","title":"ls","kind":"read","status":"pending"}}}`)})
		if got := b.Entries[len(b.Entries)-2].Text; got != want {
			t.Fatalf("chunk %q: closed entry has %d bytes, want %d", chunk, len(got), len(want))
		}
	}
}
