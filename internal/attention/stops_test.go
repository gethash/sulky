package attention

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
)

func TestEvaluateStop(t *testing.T) {
	tmp := t.TempDir()
	wt := filepath.Join(tmp, "wt")
	outside := filepath.Join(tmp, "outside")
	for _, d := range []string{filepath.Join(wt, "src"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The worktree as the agent names it through a symlink, and a link
	// inside it that leads out.
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(wt, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wt, "escape")); err != nil {
		t.Fatal(err)
	}
	rules := []config.Policy{
		{Kind: "edit", Path: `\.env$`, Action: "deny"},
		{Kind: "execute", Command: "^git push", Action: "ask"},
		{Kind: "execute", Command: "rm -rf", Action: "deny"},
	}
	edit := func(paths ...string) PolicyInput { return PolicyInput{Kind: "edit", Paths: paths} }
	cases := []struct {
		name string
		stop string
		in   PolicyInput
		want string
		rule int
		by   string
	}{
		{"edits: inside", config.StopEdits, edit(filepath.Join(wt, "src", "a.go")), "allow", -1, "edits"},
		{"edits: new file inside", config.StopEdits, edit(filepath.Join(wt, "new", "b.go")), "allow", -1, "edits"},
		{"edits: through a symlinked worktree", config.StopEdits, edit(filepath.Join(link, "src", "a.go")), "allow", -1, "edits"},
		{"edits: link inside leads out", config.StopEdits, edit(filepath.Join(wt, "escape", "x")), "ask", -1, ""},
		{"edits: outside", config.StopEdits, edit(filepath.Join(outside, "x")), "ask", -1, ""},
		{"edits: dot-dot out", config.StopEdits, edit(filepath.Join(wt, "..", "outside", "x")), "ask", -1, ""},
		{"edits: one path outside", config.StopEdits, edit(filepath.Join(wt, "a"), filepath.Join(outside, "b")), "ask", -1, ""},
		{"edits: relative path", config.StopEdits, edit("src/a.go"), "ask", -1, ""},
		{"edits: no path", config.StopEdits, edit(), "ask", -1, ""},
		{"edits: a command", config.StopEdits, PolicyInput{Kind: "execute", Command: "printf ok > a"}, "ask", -1, ""},
		{"edits: deny rule first", config.StopEdits, edit(filepath.Join(wt, ".env")), "deny", 0, ""},
		{"ask: inside", config.StopAsk, edit(filepath.Join(wt, "a")), "ask", -1, ""},
		{"plan: inside", config.StopPlan, edit(filepath.Join(wt, "a")), "ask", -1, ""},
		{"none: inside", "", edit(filepath.Join(wt, "a")), "ask", -1, ""},
		{"auto: anything", config.StopAuto, PolicyInput{Kind: "execute", Command: "curl x"}, "allow", -1, "auto"},
		{"auto: deny holds", config.StopAuto, PolicyInput{Kind: "execute", Command: "rm -rf /"}, "deny", 2, ""},
		{"auto: ask rule holds", config.StopAuto, PolicyInput{Kind: "execute", Command: "git push"}, "ask", 1, ""},
		{"auto: a plan to approve goes to the person", config.StopAuto, PolicyInput{Kind: "switch_mode"}, "ask", -1, ""},
	}
	for _, c := range cases {
		sc := StopContext{Stop: c.stop, Roots: []string{wt}}
		got := EvaluateStop(rules, c.in, sc)
		if got.Action != c.want || got.Rule != c.rule || got.Stop != c.by {
			t.Errorf("%s: got %+v, want %s rule %d stop %q", c.name, got, c.want, c.rule, c.by)
		}
		traced, _ := TraceStop(rules, c.in, sc)
		if traced != got {
			t.Errorf("%s: TraceStop %+v differs from EvaluateStop %+v", c.name, traced, got)
		}
	}
}

func opts(mode, collab string) []acp.ConfigOption {
	sel := func(id, cat, cur string, vals ...string) acp.ConfigOption {
		var vs []acp.ConfigOptionValue
		for _, v := range vals {
			vs = append(vs, acp.ConfigOptionValue{Value: v})
		}
		b, _ := json.Marshal(vs)
		c, _ := json.Marshal(cur)
		return acp.ConfigOption{ID: id, Category: cat, Type: "select", CurrentValue: c, Options: b}
	}
	out := []acp.ConfigOption{sel("mode", "mode", mode, "read-only", "workspace-write", "agent", "agent-full-access")}
	if collab != "" {
		out = append(out, sel("collaboration_mode", "other", collab, "default", "plan"))
	}
	return out
}

// agyOpts are Antigravity's mode option and the thinking level beside it
// (docs/spikes/antigravity.md).
func agyOpts(mode string) []acp.ConfigOption {
	o := opts(mode, "")[0]
	vs, _ := json.Marshal([]acp.ConfigOptionValue{{Value: "default"}, {Value: "accept-edits"}, {Value: "auto"}, {Value: "plan"}})
	o.Options = vs
	return []acp.ConfigOption{o, {ID: "thought_level", Category: "thought_level", Type: "select", CurrentValue: json.RawMessage(`"low"`)}}
}

func TestStops(t *testing.T) {
	cfg, err := config.Parse([]byte(""))
	if err != nil {
		t.Fatal(err)
	}
	codex, opencode, agy := cfg.Harness["codex"], cfg.Harness["opencode"], cfg.Harness["antigravity"]
	cases := []struct {
		name   string
		h      config.Harness
		logged string
		opts   []acp.ConfigOption
		want   string
	}{
		{"codex plan", codex, config.StopPlan, opts("read-only", "plan"), config.StopPlan},
		{"codex edits logged", codex, config.StopEdits, opts("read-only", "default"), config.StopEdits},
		{"codex nothing logged: ask before edits", codex, "", opts("read-only", "default"), config.StopAsk},
		{"codex auto", codex, "", opts("agent", "default"), config.StopAuto},
		{"codex logged plan, agent left it", codex, config.StopPlan, opts("read-only", "default"), config.StopAsk},
		{"codex outside the ring", codex, "", opts("agent-full-access", "default"), ""},
		{"codex without collaboration mode", codex, "", opts("read-only", ""), ""},
		{"antigravity plan", agy, "", agyOpts("plan"), config.StopPlan},
		{"antigravity ask", agy, "", agyOpts("default"), config.StopAsk},
		{"antigravity edits", agy, "", agyOpts("accept-edits"), config.StopEdits},
		{"antigravity auto", agy, "", agyOpts("auto"), config.StopAuto},
	}
	for _, c := range cases {
		if got := EffectiveStop(c.h, c.logged, c.opts); got != c.want {
			t.Errorf("%s: EffectiveStop = %q, want %q", c.name, got, c.want)
		}
	}
	views := StopViews(codex, config.StopAsk, opts("read-only", "default"), true)
	if len(views) != 4 {
		t.Fatalf("views: %+v", views)
	}
	for _, v := range views {
		locked := v.ID == config.StopEdits || v.ID == config.StopAuto
		if !v.Available || v.Locked != locked || v.Current != (v.ID == config.StopAsk) {
			t.Errorf("view %+v", v)
		}
	}
	if views[0].Mode != "collaboration_mode=plan mode=read-only" {
		t.Errorf("plan's mode: %q", views[0].Mode)
	}
	// Without the collaboration mode Codex's plan is not available.
	if v := StopViews(codex, "", opts("read-only", ""), false); v[0].Available || v[0].ID != config.StopPlan {
		t.Errorf("plan without collaboration_mode: %+v", v[0])
	}
	if StopViews(config.Harness{}, "", nil, false) != nil {
		t.Error("a harness without stops lists none")
	}
	if len(opencode.Stops) != 4 {
		t.Errorf("opencode stops: %v", opencode.Stops)
	}
}

func TestFoldStopAndCursors(t *testing.T) {
	s := New("s1", 0)
	seq := int64(0)
	env := func(dir, frame string) eventlog.Envelope {
		seq++
		return eventlog.Envelope{Seq: seq, TS: seq, Dir: dir, Frame: json.RawMessage(frame)}
	}
	fold := func(dir, frame string) Result { return s.Fold(env(dir, frame)) }
	fold(eventlog.DirSys, `{"event":"started","pid":1}`)
	fold(eventlog.DirOut, `{"jsonrpc":"2.0","id":"a.1","method":"session/new","params":{"cwd":"/w","mcpServers":[]}}`)
	fold(eventlog.DirIn, `{"jsonrpc":"2.0","id":"a.1","result":{"sessionId":"x","configOptions":[{"id":"mode","category":"mode","currentValue":"default","options":[{"value":"default"},{"value":"acceptEdits"}]}]}}`)
	fold(eventlog.DirOut, `{"jsonrpc":"2.0","id":"a.2","method":"session/set_config_option","params":{"sessionId":"x","configId":"mode","value":"acceptEdits","_meta":{"sulky/stop":"edits"}}}`)
	if s.Stop != "" {
		t.Fatal("stop taken before the agent answered")
	}
	if r := fold(eventlog.DirIn, `{"jsonrpc":"2.0","id":"a.2","result":{"configOptions":[{"id":"mode","category":"mode","currentValue":"acceptEdits"}]}}`); !r.OptionsChanged || s.Stop != config.StopEdits {
		t.Fatalf("stop %q", s.Stop)
	}
	// A failed set does not change the stop.
	fold(eventlog.DirOut, `{"jsonrpc":"2.0","id":"a.3","method":"session/set_config_option","params":{"sessionId":"x","configId":"mode","value":"auto","_meta":{"sulky/stop":"auto"}}}`)
	fold(eventlog.DirIn, `{"jsonrpc":"2.0","id":"a.3","error":{"code":-32602,"message":"no"}}`)
	if s.Stop != config.StopEdits {
		t.Fatalf("stop after a failed set: %q", s.Stop)
	}
	// Two turns; the second has a cursor, announced right after its prompt.
	fold(eventlog.DirOut, `{"jsonrpc":"2.0","id":"a.4","method":"session/prompt","params":{"sessionId":"x","prompt":[{"type":"text","text":"one"}]}}`)
	p1 := seq
	fold(eventlog.DirIn, `{"jsonrpc":"2.0","id":"a.4","result":{"stopReason":"end_turn"}}`)
	end1 := seq
	fold(eventlog.DirOut, `{"jsonrpc":"2.0","id":"a.5","method":"session/prompt","params":{"sessionId":"x","prompt":[{"type":"text","text":"two"}]}}`)
	p2 := seq
	fold(eventlog.DirIn, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"x","update":{"sessionUpdate":"cursor_update","cursorId":"before:2"}}}`)
	fold(eventlog.DirIn, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"x","update":{"sessionUpdate":"cursor_update","cursorId":"later"}}}`)
	fold(eventlog.DirIn, `{"jsonrpc":"2.0","id":"a.5","result":{"stopReason":"end_turn"}}`)
	end2 := seq
	if len(s.Cursors) != 2 || s.Cursors[0] != (TurnCursor{p1, ""}) || s.Cursors[1] != (TurnCursor{p2, "before:2"}) {
		t.Fatalf("cursors %+v", s.Cursors)
	}
	if c, next, whole, ok := s.CursorAfter(end1); c != "before:2" || next != p2 || whole || !ok {
		t.Errorf("after turn 1: %q %d %v %v", c, next, whole, ok)
	}
	if _, _, whole, _ := s.CursorAfter(end2); !whole {
		t.Error("after the last turn: the whole session")
	}
	// A forked record ends the copied part; the next start is a new epoch
	// without the stop.
	fold(eventlog.DirSys, `{"event":"forked","from":"src"}`)
	if !s.Ended || s.ForkedFrom != "src" {
		t.Fatalf("forked: ended %v from %q", s.Ended, s.ForkedFrom)
	}
	fold(eventlog.DirSys, `{"event":"started","pid":2}`)
	if s.Ended || s.Stop != "" || s.Status != Starting {
		t.Fatalf("after start: ended %v stop %q status %s", s.Ended, s.Stop, s.Status)
	}
	fold(eventlog.DirOut, `{"jsonrpc":"2.0","id":"b.1","method":"session/fork","params":{"sessionId":"x","cwd":"/w","mcpServers":[]}}`)
	fold(eventlog.DirIn, `{"jsonrpc":"2.0","id":"b.1","result":{"sessionId":"y"}}`)
	if s.ACPSessionID != "y" || s.Status != AwaitingInput {
		t.Fatalf("after session/fork: %q %s", s.ACPSessionID, s.Status)
	}
}
