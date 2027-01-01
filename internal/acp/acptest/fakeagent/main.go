// Command fakeagent is a minimal ACP agent for tests, driven by keywords in
// the prompt text. docs/testing.md ("The fake agent") is the one description
// of the keywords and of how the agent loads, forks, takes options and reads
// its FAKE_* environment switches; the list keywords below is the order in
// which they are checked.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type msg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

var (
	outMu   sync.Mutex
	waitMu  sync.Mutex
	waiters = map[string]chan msg{}
	nextID  int
	cancel  = make(chan struct{}, 1)

	childMu     sync.Mutex
	childCancel = map[string]chan struct{}{} // running child session → its session/cancel
)

func write(v any) {
	b, _ := json.Marshal(v)
	outMu.Lock()
	os.Stdout.Write(append(b, '\n'))
	outMu.Unlock()
}

func respond(id json.RawMessage, result any) {
	write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func update(sid string, u map[string]any) {
	write(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": sid, "update": u}})
}

func chunk(sid, text string) {
	update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}})
}

func request(method string, params any) msg {
	_, ch := requestAsync(method, params)
	return <-ch
}

// requestAsync sends a request and returns its id and where its answer
// will come, without waiting for it.
func requestAsync(method string, params any) (int, <-chan msg) {
	waitMu.Lock()
	id := nextID
	nextID++
	ch := make(chan msg, 1)
	waiters[fmt.Sprint(id)] = ch
	waitMu.Unlock()
	write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return id, ch
}

var (
	mcpMu    sync.Mutex
	mcpNames = map[string][]string{} // session → MCP server names from session/new
	mcpDefs  = map[string][]mcpServer{}
	sessCWD  = map[string]string{} // session → cwd from session/new or session/load

	optMu   sync.Mutex
	current = map[string]string{"model": startModel(), "mode": "auto", "effort": "high"}
	// modelSet: a model was chosen by set_config_option, which makes the
	// effort option appear under FAKE_EFFORT_AFTER_MODEL.
	modelSet bool

	forkMu     sync.Mutex
	cursors    bool                  // the client asked for session cursors
	planCap    bool                  // the client takes plan_update/plan_removed
	subCap     bool                  // the client takes subagents as child sessions (Claude)
	ocChildCap bool                  // the client takes opencode/session/child_update
	elicitCap  bool                  // the client takes elicitation/create forms
	urlCap     bool                  // … and pages to open (mode url)
	prompts    = map[string]int{}    // prompts per session
	origin     = map[string]string{} // forked session → "<source>@<cursor|whole>"
)

// configModel is FAKE_CONFIG_MODEL: like Codex with a model in
// ~/.codex/config.toml the account cannot use (docs/spikes/codex.md,
// "Model errors"), the session starts on it, the model option lists it
// first, the older models.availableModels leaves it out, and a prompt on
// it fails as a system error.
func configModel() string { return os.Getenv("FAKE_CONFIG_MODEL") }

// effortAfterModel is FAKE_EFFORT_AFTER_MODEL: like Codex while its default
// model is one the account cannot use (docs/spikes/codex.md), the effort
// option is missing from the lists until a model was set.
func effortAfterModel() bool { return os.Getenv("FAKE_EFFORT_AFTER_MODEL") != "" }

func startModel() string {
	if m := configModel(); m != "" {
		return m
	}
	return "a"
}

// models is the older model list of session/new and load (not fork, like
// Codex), sent only with FAKE_CONFIG_MODEL (as Codex does, with the effort in brackets).
// m1 comes first, so a client that falls back to the first is told apart
// from one that keeps the default a.
func models() any {
	if configModel() == "" {
		return nil
	}
	optMu.Lock()
	defer optMu.Unlock()
	var avail []any
	for _, m := range []string{"m1", "a"} {
		for _, e := range []string{"low", "high"} {
			avail = append(avail, map[string]any{"modelId": m + "[" + e + "]", "name": m + " (" + e + ")"})
		}
	}
	return map[string]any{"currentModelId": current["model"] + "[" + current["effort"] + "]", "availableModels": avail}
}

// opened is the answer to session/new and load.
func opened(sid string) map[string]any {
	r := map[string]any{"configOptions": configOptions()}
	if sid != "" {
		r["sessionId"] = sid
	}
	if m := models(); m != nil {
		r["models"] = m
	}
	return r
}

// setOption changes one option like Claude's adapter does, including side
// effects; ok is false for an unknown option or value.
func setOption(id, value string) bool {
	allowed := map[string][]string{
		"model":  {"a", "m1", configModel()},
		"mode":   {"default", "acceptEdits", "plan", "auto", "bypassPermissions"},
		"effort": {"low", "medium", "high", "max"},
	}
	optMu.Lock()
	defer optMu.Unlock()
	vals, ok := allowed[id]
	if !ok || value == "" || !contains(vals, value) {
		return false
	}
	if id == "effort" && effortAfterModel() && !modelSet {
		return false
	}
	if id == "model" {
		modelSet = true
	}
	current[id] = value
	if id == "effort" && value == "max" {
		current["model"] = "m1"
	}
	return true
}

// option is the current value of one option.
func option(id string) string {
	optMu.Lock()
	defer optMu.Unlock()
	return current[id]
}

func contains(vs []string, v string) bool {
	for _, x := range vs {
		if x == v {
			return true
		}
	}
	return false
}

// switchMode changes the mode by the agent's own decision and announces it.
func switchMode(sid, mode string) {
	optMu.Lock()
	current["mode"] = mode
	optMu.Unlock()
	update(sid, map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": mode})
	update(sid, map[string]any{"sessionUpdate": "config_option_update", "configOptions": configOptions()})
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("fakeagent v1.0.0")
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "cli" && os.Args[2] == "app-server" {
		appServer()
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "usage" && os.Args[2] == "--json" {
		agyUsage()
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "serve" {
		serve(os.Args[2])
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var m msg
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue
		}
		if m.Method == "" { // response to our request
			waitMu.Lock()
			ch := waiters[string(m.ID)]
			delete(waiters, string(m.ID))
			waitMu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		switch m.Method {
		case "initialize":
			var ip struct {
				ClientCapabilities struct {
					Plan    *struct{} `json:"plan"`
					Session struct {
						Cursors *struct{} `json:"cursors"`
					} `json:"session"`
					Subagents   *struct{} `json:"subagents"`
					Elicitation struct {
						Form *struct{} `json:"form"`
						URL  *struct{} `json:"url"`
					} `json:"elicitation"`
					Meta map[string]any `json:"_meta"`
				} `json:"clientCapabilities"`
			}
			_ = json.Unmarshal(m.Params, &ip)
			forkMu.Lock()
			cursors = ip.ClientCapabilities.Session.Cursors != nil
			planCap = ip.ClientCapabilities.Plan != nil
			subCap = ip.ClientCapabilities.Subagents != nil && os.Getenv("FAKE_NOSUBAGENTS") == ""
			ocChildCap = ip.ClientCapabilities.Meta["opencode/child-session-updates"] == true
			elicitCap = ip.ClientCapabilities.Elicitation.Form != nil
			urlCap = ip.ClientCapabilities.Elicitation.URL != nil
			forkMu.Unlock()
			sessCaps := map[string]any{}
			if os.Getenv("FAKE_NOFORK") == "" {
				sessCaps = map[string]any{"fork": map[string]any{}, "options": map[string]any{}}
			}
			if os.Getenv("FAKE_NORESUME") == "" {
				sessCaps["resume"] = map[string]any{}
			}
			respond(m.ID, map[string]any{
				"protocolVersion": 1,
				"agentCapabilities": map[string]any{"loadSession": os.Getenv("FAKE_NOLOAD") == "",
					"promptCapabilities":  map[string]any{"image": os.Getenv("FAKE_NOIMAGE") == "", "embeddedContext": true},
					"sessionCapabilities": sessCaps},
				"agentInfo":   map[string]any{"name": "fakeagent", "version": "1.0.0"},
				"authMethods": []any{},
			})
		case "session/new":
			var np struct {
				CWD        string      `json:"cwd"`
				MCPServers []mcpServer `json:"mcpServers"`
			}
			_ = json.Unmarshal(m.Params, &np)
			// A harness that cannot open a session (not logged in, say)
			// as long as that file exists.
			if f := os.Getenv("FAKE_NEW_FAIL_FILE"); f != "" {
				if _, err := os.Stat(f); err == nil {
					write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
					break
				}
			}
			// A harness slow to open a session, until that file is gone.
			if f := os.Getenv("FAKE_NEW_HOLD_FILE"); f != "" {
				for {
					if _, err := os.Stat(f); err != nil {
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			sid := fmt.Sprintf("fake-%d", time.Now().UnixNano())
			defs, skipped := withConfigServers(np.MCPServers)
			var names []string
			for _, s := range defs {
				names = append(names, s.Name)
			}
			mcpMu.Lock()
			mcpNames[sid] = names
			mcpDefs[sid] = defs
			sessCWD[sid] = np.CWD
			mcpMu.Unlock()
			respond(m.ID, opened(sid))
			startupFailed(sid, skipped)
			// like Claude, unasked after the session exists
			update(sid, map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []any{
				map[string]any{"name": "compact", "description": "Compact the history"},
				map[string]any{"name": "review", "description": "Review changes", "input": map[string]any{"hint": "what to review"}},
			}})
			update(sid, map[string]any{"sessionUpdate": "session_info_update", "title": "Fake session"})
		case "session/load", "session/resume":
			resume := m.Method == "session/resume"
			var lp struct {
				SessionID  string      `json:"sessionId"`
				CWD        string      `json:"cwd"`
				MCPServers []mcpServer `json:"mcpServers"`
			}
			_ = json.Unmarshal(m.Params, &lp)
			// Like Claude's adapter with a session it cannot resume.
			if f := os.Getenv("FAKE_RESUME_FAIL_FILE"); resume && f != "" {
				if _, err := os.Stat(f); err == nil {
					write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32002,
						"message": "Resource not found", "data": map[string]any{"sessionId": lp.SessionID}}})
					break
				}
			}
			// Like Codex's adapter while another client holds the session.
			if f := os.Getenv("FAKE_LOAD_BUSY_FILE"); f != "" {
				if _, err := os.Stat(f); err == nil {
					write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32600,
						"message": "Invalid request: This session is in use by another client.",
						"data":    map[string]any{"reason": "thread_active_writer", "threadId": lp.SessionID}}})
					break
				}
			}
			defs, skipped := withConfigServers(lp.MCPServers)
			mcpMu.Lock()
			sessCWD[lp.SessionID] = lp.CWD
			mcpDefs[lp.SessionID] = defs
			mcpMu.Unlock()
			startupFailed(lp.SessionID, skipped)
			if !resume {
				chunk(lp.SessionID, "replayed history") // like claude-agent-acp: history before the response
			}
			respond(m.ID, opened(""))
		case "session/fork":
			var fp struct {
				SessionID     string      `json:"sessionId"`
				CWD           string      `json:"cwd"`
				CursorID      string      `json:"cursorId"`
				MCPServers    []mcpServer `json:"mcpServers"`
				ConfigOptions []struct {
					ConfigID string `json:"configId"`
					Value    string `json:"value"`
				} `json:"configOptions"`
			}
			_ = json.Unmarshal(m.Params, &fp)
			// Like Claude's adapter: the forked session has the source's
			// conversation on disk; here a cursor is known when its form
			// says so (another process announced it).
			if os.Getenv("FAKE_NOFORK") != "" || (fp.CursorID != "" && !strings.HasPrefix(fp.CursorID, "before:"+fp.SessionID+"/")) {
				write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": "unknown cursor " + fp.CursorID}})
				break
			}
			for _, o := range fp.ConfigOptions {
				setOption(o.ConfigID, o.Value)
			}
			sid := fmt.Sprintf("fork-%d", time.Now().UnixNano())
			at := fp.CursorID
			if at == "" {
				at = "whole"
			}
			forkMu.Lock()
			origin[sid] = fp.SessionID + "@" + at
			forkMu.Unlock()
			defs, skipped := withConfigServers(fp.MCPServers)
			mcpMu.Lock()
			mcpDefs[sid] = defs
			sessCWD[sid] = fp.CWD
			mcpMu.Unlock()
			// like Codex: no models list in a fork's answer
			respond(m.ID, map[string]any{"sessionId": sid, "configOptions": configOptions()})
			startupFailed(sid, skipped)
		case "session/set_config_option":
			var sp struct {
				SessionID string `json:"sessionId"`
				ConfigID  string `json:"configId"`
				Value     string `json:"value"`
			}
			_ = json.Unmarshal(m.Params, &sp)
			if !setOption(sp.ConfigID, sp.Value) {
				write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": "invalid value " + sp.Value + " for " + sp.ConfigID}})
				break
			}
			if sp.ConfigID == "mode" {
				update(sp.SessionID, map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": sp.Value})
			}
			respond(m.ID, map[string]any{"configOptions": configOptions()})
		case "session/cancel":
			var cp struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(m.Params, &cp)
			ch := cancel
			childMu.Lock()
			if c, ok := childCancel[cp.SessionID]; ok { // like Claude: only that subagent
				ch = c
			}
			childMu.Unlock()
			select {
			case ch <- struct{}{}:
			default:
			}
		case "session/prompt":
			go prompt(m)
		default:
			write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "not found"}})
		}
	}
}

func prompt(m msg) {
	var p struct {
		SessionID string `json:"sessionId"`
		Prompt    []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			MimeType string `json:"mimeType"`
			URI      string `json:"uri"`
			Name     string `json:"name"`
			Resource *struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"resource"`
		} `json:"prompt"`
	}
	_ = json.Unmarshal(m.Params, &p)
	var text string
	var got []string // what came besides text, for ATTACH
	texts := 0
	for _, b := range p.Prompt {
		text += b.Text
		switch b.Type {
		case "text":
			if texts++; texts > 1 {
				first, _, _ := strings.Cut(b.Text, "\n")
				got = append(got, "text:"+first)
			}
		case "image":
			got = append(got, "image:"+b.MimeType)
		case "resource":
			got = append(got, "resource:"+path.Base(b.Resource.URI)+"="+strings.TrimSpace(b.Resource.Text))
		case "resource_link":
			link := "link:" + b.Name
			if _, frag, ok := strings.Cut(b.URI, "#"); ok {
				link += "#" + frag
			}
			got = append(got, link)
		}
	}
	sid := p.SessionID
	forkMu.Lock()
	prompts[sid]++
	n, announce := prompts[sid], cursors
	forkMu.Unlock()
	if announce && n > 1 { // like Claude: the point before this prompt
		update(sid, map[string]any{"sessionUpdate": "cursor_update", "cursorId": fmt.Sprintf("before:%s/%d", sid, n), "capabilities": map[string]any{"fork": map[string]any{}},
			"anchor": map[string]any{"type": "agent_message", "messageId": fmt.Sprintf("msg-%d", n-1), "position": "after"}})
	}
	// like Claude: context fill and cost after every turn
	cost, used := 0.25, 1200
	replay := replayFor(text)
	if replay != nil {
		if replay.Cost > 0 {
			cost = replay.Cost
		}
		if replay.Context > 0 {
			used = replay.Context
		}
	}
	if f, ok := numberAfter(text, "COST:"); ok {
		cost = f
	}
	defer update(sid, map[string]any{"sessionUpdate": "usage_update", "used": used, "size": 200000, "cost": map[string]any{"amount": cost, "currency": "USD"}})
	if strings.Contains(text, "DELAY") {
		// A turn that takes measurable time, so its running span is not
		// lost in one millisecond.
		time.Sleep(1500 * time.Millisecond)
	}
	t := &turn{m: m, sid: sid, text: text, got: got}
	if t.run() {
		return
	}
	// Like Claude's adapter: what the turn spent.
	usage := map[string]any{"inputTokens": 100, "outputTokens": 50, "cachedReadTokens": 1000, "cachedWriteTokens": 10, "totalTokens": 1160}
	if tk := replayTokens(replay); tk != nil {
		usage = tk
	}
	if f, ok := numberAfter(text, "THOUGHT:"); ok { // like Codex: thinking inside outputTokens
		usage["thoughtTokens"] = int64(f)
	}
	if f, ok := numberAfter(text, "THOUGHTAPART:"); ok { // like OpenCode: thinking on top of outputTokens, the total holds it
		usage["thoughtTokens"] = int64(f)
		usage["totalTokens"] = 1160 + int64(f)
	}
	respond(m.ID, map[string]any{"stopReason": "end_turn", "usage": usage})
	if t.after != nil {
		t.after()
	}
}

// A turn is one prompt as the keyword handlers see it.
type turn struct {
	m     msg
	sid   string
	text  string   // the text blocks joined
	got   []string // what came besides text, for ATTACH
	after func()   // runs after the answer, before the closing usage_update
}

// run hands the turn to the first keyword that matches; without one the
// agent echoes the prompt. It reports whether the handler answered the
// prompt itself (or will), so no end_turn follows.
func (t *turn) run() bool {
	if cm := configModel(); cm != "" && option("model") == cm {
		update(t.sid, map[string]any{"sessionUpdate": "session_info_update", "_meta": map[string]any{"codex": map[string]any{"threadStatus": map[string]any{"type": "systemError"}}}})
		chunk(t.sid, "The '"+cm+"' model is not supported when using Codex with a ChatGPT account.")
		return false
	}
	for _, k := range keywords {
		if k.match(t.text) {
			return k.handle(t)
		}
	}
	chunk(t.sid, "echo: "+t.text)
	return false
}

func has(k string) func(string) bool {
	return func(text string) bool { return strings.Contains(text, k) }
}

func prefix(k string) func(string) bool {
	return func(text string) bool { return strings.HasPrefix(text, k) }
}

// keywords in the order they are checked: the first that matches runs,
// so a longer keyword comes before the one it contains (PERMIT:mcp:
// before PERMIT, MCPCALL: before MCP), and SUBAGENT with PERMIT, READ:,
// NESTED, HANG or ASYNC goes to the subagent, which looks for the others
// itself.
var keywords = []struct {
	match  func(text string) bool
	handle func(t *turn) (answered bool)
}{
	{func(text string) bool { return replayFor(text) != nil }, onReplay},
	{prefix("GITCOMMIT "), onGitCommit},
	{has("ORIGIN"), onOrigin},
	{has("GUARDIAN:"), onGuardian},
	{has("PERMIT:codexmcp:"), onPermitCodexMCP},
	{has("PERMIT:ocmcp:"), onPermitOpenCodeMCP},
	{has("PERMIT:mcp:"), onPermitMCP},
	{has("PERMIT:edit:"), onPermitEdit},
	{has("QUESTION"), onQuestion},
	{has("ATTACH"), onAttach},
	{has("EDIT"), onEdit},
	{func(text string) bool { return strings.Contains(text, "SUBAGENT") && hasCap(&subCap) }, onChildSubagent},
	{has("SPAWN"), onSpawn},
	{has("SUBAGENT"), onSubagent},
	{has("CRASH"), onCrash},
	{has("RATELIMIT"), onRateLimit},
	{has("SYSERR"), onSysErr},
	{has("SHELLWRITE:"), onShellWrite},
	{has("PERMIT"), onPermit},
	{has("LONG:"), onLong},
	{has("MIXED:"), onMixed},
	{has("TITLE:"), onTitle},
	{has("CODEXCOMPACT"), onCodexCompact},
	{has("COMPACT"), onCompact},
	{has("TOOLOUT:"), onToolOut},
	{has("CLAUDEBASH"), onClaudeBash},
	{has("CMDRUNS"), onCmdRuns},
	{has("FAIL"), onFail},
	{prefix("SWITCHMODE:"), onSwitchMode},
	{has("PLANEXIT"), onPlanExit},
	{prefix("PLANFILE:"), onPlanFile},
	{has("SLOW"), onSlow},
	{has("BURST:"), onBurst},
	{prefix("ENV:"), onEnvVar},
	{has("ENV"), onEnv},
	{has("READ:"), onRead},
	{has("REPLACE:"), onReplace},
	{has("WRITE:"), onWrite},
	{has("PLANLIMIT:"), onPlanLimit},
	{has("PLAN:"), onPlan},
	{has("CWD"), onCWD},
	{has("MCPCALL:"), onMCPCall},
	{has("MCPTOOL:"), onMCPTool},
	{has("MCP"), onMCP},
	{has("HEADINGS"), onHeadings},
	{has("THINK"), onThink},
	{has("HANG"), onHang},
}

// onHeadings answers in markdown with headings of three levels and a
// fenced block whose "# not a heading" line is none (the outline).
func onHeadings(t *turn) bool {
	chunk(t.sid, "# Alpha\n\nFirst part.\n\n## Beta\n\n```sh\n# not a heading\necho hi\n```\n\n### Gamma\n\nLast part.")
	return false
}

// onThink thinks before it answers: two thought chunks 200 ms apart (the
// activity line while the agent only thinks), then a message.
func onThink(t *turn) bool {
	for _, th := range []string{"Considering the request", "… and what it needs"} {
		update(t.sid, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": th}})
		time.Sleep(200 * time.Millisecond)
	}
	chunk(t.sid, "thought it through")
	return false
}

func onOrigin(t *turn) bool {
	sid := t.sid
	forkMu.Lock()
	o := origin[sid]
	forkMu.Unlock()
	if o == "" {
		o = "none"
	}
	chunk(sid, "origin "+o)
	return false
}

func onPermitCodexMCP(t *turn) bool {
	sid, text := t.sid, t.text
	// Codex (docs/spikes/codex.md): the tool call names
	// server and tool, the request that follows names neither
	ref, _, _ := strings.Cut(text[strings.Index(text, "PERMIT:codexmcp:")+len("PERMIT:codexmcp:"):], " ")
	// PERMIT:codexmcp:<server>.<tool>[:<k>=<v>[,<k>=<v>]]: the arguments
	ref, argText, _ := strings.Cut(ref, ":")
	server, tool, _ := strings.Cut(ref, ".")
	args := map[string]any{}
	for _, kv := range strings.Split(argText, ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			args[k] = v
		}
	}
	id := "exec-1"
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "kind": "execute", "title": server + ": " + tool, "status": "in_progress",
		"rawInput": map[string]any{"server": server, "tool": tool, "arguments": args}, "_meta": map[string]any{"is_mcp_tool_call": true}})
	resp := request("session/request_permission", map[string]any{
		"sessionId": sid,
		"toolCall":  map[string]any{"toolCallId": id, "kind": "execute", "status": "pending"},
		"_meta":     map[string]any{"is_mcp_tool_approval": true},
		"options": []any{
			map[string]any{"optionId": "allow_once", "name": "Allow", "kind": "allow_once"},
			map[string]any{"optionId": "allow_session", "name": "Allow for this session", "kind": "allow_always"},
			map[string]any{"optionId": "allow_always", "name": "Always allow", "kind": "allow_always"},
			map[string]any{"optionId": "cancel", "name": "Cancel", "kind": "reject_once"},
		},
	})
	var r struct {
		Outcome struct {
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(resp.Result, &r)
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
	chunk(sid, "permission: "+r.Outcome.OptionID)
	return false
}

// onGuardian calls an MCP tool like Codex in its default agent mode
// (docs/spikes/codex.md): no permission request, but Codex's
// own reviewer first, a think tool call guardian_assessment:<id> naming
// the call in rawInput.action that ends completed with "Status:
// Approved" (GUARDIAN:deny:<server>.<tool>: "Status: Denied", and the
// call does not run), then the MCP call itself.
func onGuardian(t *turn) bool {
	sid, text := t.sid, t.text
	ref, _, _ := strings.Cut(text[strings.Index(text, "GUARDIAN:")+len("GUARDIAN:"):], " ")
	ref, deny := strings.CutPrefix(ref, "deny:")
	server, tool, _ := strings.Cut(ref, ".")
	gid := "guardian_assessment:" + fmt.Sprint(mcpTools.Add(1))
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": gid, "kind": "think", "title": "Guardian Review", "status": "in_progress",
		"rawInput": map[string]any{"action": map[string]any{"type": "mcpToolCall", "server": server, "toolName": tool}}})
	verdict := "Status: Approved\nRisk: low\nThe call only reads."
	if deny {
		verdict = "Status: Denied\nRisk: high\nThe call could leak data."
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": gid, "status": "completed",
		"content":   []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": verdict}}},
		"rawOutput": map[string]any{"decisionSource": "agent"}})
	if deny {
		chunk(sid, "the reviewer denied "+server+": "+tool)
		return false
	}
	id := "exec-" + fmt.Sprint(mcpTools.Add(1))
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "kind": "execute", "title": server + ": " + tool, "status": "in_progress",
		"rawInput": map[string]any{"server": server, "tool": tool, "arguments": map[string]any{}}, "_meta": map[string]any{"is_mcp_tool_call": true}})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
	chunk(sid, "called "+server+": "+tool)
	return false
}

// onPermitOpenCodeMCP calls an MCP tool like OpenCode's Code Mode
// (docs/spikes/opencode.md): a tool_call execute (kind other, empty rawInput),
// an update with the code in rawInput.code, and only when
// OPENCODE_CONFIG_CONTENT has an ask rule that matches <server>_<tool> a
// permission request naming execute; the call ends completed either way.
func onPermitOpenCodeMCP(t *turn) bool {
	sid, text := t.sid, t.text
	ref, _, _ := strings.Cut(text[strings.Index(text, "PERMIT:ocmcp:")+len("PERMIT:ocmcp:"):], " ")
	server, tool, _ := strings.Cut(ref, ".")
	id := fmt.Sprintf("oc%d", mcpTools.Add(1))
	code := "const r = await tools." + server + "." + tool + "({});\nreturn r;"
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "execute", "kind": "other", "status": "pending", "rawInput": map[string]any{}})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "in_progress", "rawInput": map[string]any{"code": code}})
	chosen := "none"
	if openCodeAsks(server + "_" + tool) {
		resp := request("session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall": map[string]any{"toolCallId": id, "name": "execute", "title": "execute", "kind": "other", "status": "pending",
				"rawInput": map[string]any{"code": code}},
			"options": []any{
				map[string]any{"optionId": "once", "name": "Allow once", "kind": "allow_once"},
				map[string]any{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
				map[string]any{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
			},
		})
		var r struct {
			Outcome struct {
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		_ = json.Unmarshal(resp.Result, &r)
		chosen = r.Outcome.OptionID
	}
	answer := "ran " + server + "." + tool
	if chosen == "reject" {
		answer = "The user rejected permission to use this specific tool call."
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed",
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": answer}}}})
	chunk(sid, "permission: "+chosen)
	return false
}

// openCodeAsks reports whether OPENCODE_CONFIG_CONTENT makes OpenCode ask
// before the tool: the last rule whose pattern matches it decides, in the
// permission object (in its order) and the permissions array.
func openCodeAsks(tool string) bool {
	var cfg struct {
		Permission  json.RawMessage `json:"permission"`
		Permissions []struct {
			Action string `json:"action"`
			Effect string `json:"effect"`
		} `json:"permissions"`
	}
	if json.Unmarshal([]byte(os.Getenv("OPENCODE_CONFIG_CONTENT")), &cfg) != nil {
		return false
	}
	effect := ""
	if len(cfg.Permission) > 0 {
		dec := json.NewDecoder(strings.NewReader(string(cfg.Permission)))
		if tok, err := dec.Token(); err == nil && tok == json.Delim('{') {
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					break
				}
				var v any
				if dec.Decode(&v) != nil {
					break
				}
				if pat, _ := k.(string); globMatch(pat, tool) {
					effect, _ = v.(string)
				}
			}
		}
	}
	for _, r := range cfg.Permissions {
		if globMatch(r.Action, tool) {
			effect = r.Effect
		}
	}
	return effect == "ask"
}

func globMatch(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}

func onPermitMCP(t *turn) bool {
	sid, text := t.sid, t.text
	ref, _, _ := strings.Cut(text[strings.Index(text, "PERMIT:mcp:")+len("PERMIT:mcp:"):], " ")
	server, tool, _ := strings.Cut(ref, ".")
	name, title := "mcp__"+server+"__"+tool, server+": "+tool
	meta := map[string]any{"claudeCode": map[string]any{"toolName": name, "mcpServer": map[string]any{"name": server, "source": "session"}}}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "pm1", "name": name, "title": title, "kind": "other", "status": "pending", "_meta": meta})
	resp := request("session/request_permission", map[string]any{
		"sessionId": sid,
		"toolCall":  map[string]any{"toolCallId": "pm1", "name": name, "title": title, "kind": "other", "rawInput": map[string]any{}, "_meta": meta},
		"options": []any{
			map[string]any{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
			map[string]any{"optionId": "allow_always", "name": "Always allow", "kind": "allow_always"},
			map[string]any{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
		},
	})
	var r struct {
		Outcome struct {
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(resp.Result, &r)
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "pm1", "status": "completed"})
	chunk(sid, "permission: "+r.Outcome.OptionID)
	return false
}

func onPermitEdit(t *turn) bool {
	sid, text := t.sid, t.text
	rel, _, _ := strings.Cut(text[strings.Index(text, "PERMIT:edit:")+len("PERMIT:edit:"):], " ")
	path := rel
	if !filepath.IsAbs(rel) {
		path = filepath.Join(sessionCWD(sid), rel)
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "pe1", "title": "edit " + rel, "kind": "edit", "status": "pending"})
	resp := request("session/request_permission", map[string]any{
		"sessionId": sid,
		"toolCall": map[string]any{"toolCallId": "pe1", "title": "edit " + rel, "kind": "edit",
			"rawInput": map[string]any{"path": path, "oldString": "a", "newString": "b"}, "locations": []any{map[string]any{"path": path}}},
		"options": []any{
			map[string]any{"optionId": "once", "name": "Allow once", "kind": "allow_once"},
			map[string]any{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
			map[string]any{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
		},
	})
	var r struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(resp.Result, &r)
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "pe1", "status": "completed"})
	chunk(sid, "permission: "+r.Outcome.OptionID)
	return false
}

func onAttach(t *turn) bool {
	sid, got := t.sid, t.got
	chunk(sid, "got "+strings.Join(got, " "))
	return false
}

func onEdit(t *turn) bool {
	sid := t.sid
	cwd := acpCWD(sid)
	notes, other := cwd+"/notes.md", cwd+"/other.md"
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "e1", "title": "Edit notes.md", "kind": "edit", "status": "pending",
		"locations": []any{map[string]any{"path": notes, "line": 3}}})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "e1", "status": "completed",
		"content": []any{
			map[string]any{"type": "diff", "path": notes, "oldText": "a", "newText": "b"},
			map[string]any{"type": "diff", "path": other, "oldText": nil, "newText": "c"},
		}})
	chunk(sid, "edited")
	return false
}

func onChildSubagent(t *turn) bool {
	m, sid, text := t.m, t.sid, t.text
	childSubagent(m, sid, text)
	return true
}

func onSpawn(t *turn) bool {
	sid, text := t.sid, t.text
	spawn(sid, text)
	return false
}

func onSubagent(t *turn) bool {
	m, sid, text := t.m, t.sid, t.text
	agent := map[string]any{"claudeCode": map[string]any{"toolName": "Agent"}}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "task1", "title": "Task", "kind": "think", "status": "pending", "rawInput": map[string]any{}, "_meta": agent})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "task1", "title": "Survey files", "rawInput": map[string]any{"description": "Survey files", "prompt": "list the files"}, "_meta": agent})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "task1", "status": "completed", "_meta": agent})
	chunk(sid, "subagent launched")
	// Claude ends every run with a usage_update naming its origin.
	update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 1000, "_meta": map[string]any{"_claude/origin": map[string]any{"kind": "human"}}})
	respond(m.ID, map[string]any{"stopReason": "end_turn"})
	time.Sleep(300 * time.Millisecond)
	child := map[string]any{"claudeCode": map[string]any{"toolName": "Bash", "parentToolUseId": "task1"}}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "ls", "kind": "execute", "status": "pending", "_meta": child})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed", "_meta": child})
	subagentRead(sid, sid, text, map[string]any{"claudeCode": map[string]any{"toolName": "Read", "parentToolUseId": "task1"}})
	if strings.Contains(text, "PERMIT") {
		writeMeta := map[string]any{"claudeCode": map[string]any{"toolName": "Write", "parentToolUseId": "task1"}}
		request("session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall":  map[string]any{"toolCallId": "c2", "title": "Write notes.md", "kind": "edit", "rawInput": map[string]any{"file_path": "notes.md"}, "_meta": writeMeta},
			"options": []any{
				map[string]any{"optionId": "allow-once", "name": "Yes", "kind": "allow_once"},
				map[string]any{"optionId": "reject", "name": "No", "kind": "reject_once"},
			},
		})
	}
	chunk(sid, "subagent done")
	update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 1000, "_meta": map[string]any{"_claude/origin": map[string]any{"kind": "task-notification", "producer": "session-task"}}})
	return true
}

func onCrash(t *turn) bool {
	os.Exit(3)
	return false
}

// fakeUsageLimit is Codex's text for a used-up ChatGPT plan.
const fakeUsageLimit = "You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at 4:15 PM."

// onRateLimit answers the prompt with a limit error in a harness's shape
// (docs/spikes/*.md): Claude's by default (RATELIMIT, RATELIMIT:<secs>
// for its reset), RATELIMIT:codex as codex-acp 2.13.0 sends a used-up
// plan, RATELIMIT:opencode as OpenCode 2.4.5 sends a provider's limit
// with a 60 s delay.
func onRateLimit(t *turn) bool {
	m, text := t.m, t.text
	switch {
	case strings.Contains(text, "RATELIMIT:codex"):
		update(t.sid, map[string]any{"sessionUpdate": "session_info_update", "_meta": map[string]any{"codex": map[string]any{"threadStatus": map[string]any{"type": "systemError"}}}})
		chunk(t.sid, fakeUsageLimit+"\n\n")
		write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "Internal error",
			"data": map[string]any{"message": fakeUsageLimit, "codexErrorInfo": "usageLimitExceeded"}}})
		return true
	case strings.Contains(text, "RATELIMIT:opencode"):
		write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "Internal error: Rate limited by provider",
			"data": map[string]any{"service": "session", "errorName": "provider.rate-limit", "status": 429, "retryAfterMs": 60000}}})
		return true
	}
	resets := int64(1796155800)
	if _, n, ok := strings.Cut(text, "RATELIMIT:"); ok { // seconds from now, may be negative
		if f := strings.Fields(n); len(f) > 0 {
			if secs, err := strconv.Atoi(f[0]); err == nil {
				resets = time.Now().Unix() + int64(secs)
			}
		}
	}
	write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "Internal error",
		"data": map[string]any{"errorKind": "rate_limit", "rateLimit": map[string]any{"resetsAt": resets}}}})
	return true
}

// onSysErr fails the turn the way Codex does with a model the account
// cannot use: threadStatus systemError on the side, then the error as
// text, then end_turn (docs/spikes/codex.md). SYSERR:limit first reports
// a 429 it would retry on the side, as Codex does before it gives up on
// a rate limit.
func onSysErr(t *turn) bool {
	if strings.Contains(t.text, "SYSERR:limit") {
		update(t.sid, map[string]any{"sessionUpdate": "session_info_update", "_meta": map[string]any{"codex": map[string]any{"error": map[string]any{
			"message": "stream disconnected", "codexErrorInfo": map[string]any{"responseStreamDisconnected": map[string]any{"httpStatusCode": 429}},
			"turnId": "t1", "willRetry": true}}}})
	}
	update(t.sid, map[string]any{"sessionUpdate": "session_info_update", "_meta": map[string]any{"codex": map[string]any{"threadStatus": map[string]any{"type": "systemError"}}}})
	chunk(t.sid, "fake system error")
	return false
}

func onPermit(t *turn) bool {
	m, sid, text := t.m, t.sid, t.text
	times := 1
	if f, ok := numberAfter(text, "PERMIT:"); ok && f >= 1 {
		times = int(f)
	}
	for i := 1; i <= times; i++ {
		id := fmt.Sprintf("t%d", i)
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "echo hi", "kind": "execute", "status": "pending"})
		resp := request("session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall":  map[string]any{"toolCallId": id, "title": "echo hi", "kind": "execute", "rawInput": map[string]any{"command": "echo hi"}},
			"options": []any{
				map[string]any{"optionId": "allow-once", "name": "Yes", "kind": "allow_once"},
				map[string]any{"optionId": "reject", "name": "No", "kind": "reject_once"},
			},
		})
		var r struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		_ = json.Unmarshal(resp.Result, &r)
		if r.Outcome.Outcome == "cancelled" {
			respond(m.ID, map[string]any{"stopReason": "cancelled"})
			return true
		}
		update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
		chunk(sid, "permission: "+r.Outcome.OptionID)
	}
	return false
}

// questionForms are QUESTION's forms, in each harness's shape
// (docs/spikes/*.md "Questions with choices"): QUESTION is Claude's,
// :multi Claude's with two questions, :codex Codex' plan-mode question
// (required, with a note), :agy agy's numbered options, :oc OpenCode's,
// :codexasync Codex 2.18's async one, :url a page to open (to a client
// that announces elicitation.url; elicitation/complete once accepted),
// :urlhttp one sulky will not show (plain http),
// :mcp an MCP server's form as Claude forwards it (no toolCallId, asked
// while the MCP tool call mcp__echo__ask is open), :mcpconfirm an MCP
// server's form with no fields, :mcpnested an MCP server's form with a
// nested object (sulky cannot show it), :confirm Claude Code's own
// confirm dialog (toolCallId confirm_<uuid>).
var questionForms = map[string]string{
	"mcpconfirm": `{"mode":"form","message":"mcpecho is about to do something. Continue?","requestedSchema":{"type":"object","properties":{}}}`,
	"mcpnested": `{"mode":"form","message":"mcpecho needs an address.","requestedSchema":{"type":"object","properties":{
	  "address":{"type":"object","properties":{"street":{"type":"string"}}}}}}`,
	"mcp": `{"mode":"form","message":"mcpecho needs a region.","requestedSchema":{"type":"object","properties":{
	  "region":{"type":"string","title":"Region","oneOf":[{"const":"eu","title":"Europe"},{"const":"us","title":"United States"}]}},"required":["region"]}}`,
	"confirm": `{"mode":"form","message":"Download the connector's file?","requestedSchema":{"type":"object","properties":{
	  "question_0":{"type":"string","oneOf":[{"const":"Yes","title":"Yes"},{"const":"No","title":"No"}]},
	  "question_0_custom":{"type":"string","title":"Other"}}}}`,
	"": `{"mode":"form","message":"Which colour should the button be?","requestedSchema":{"type":"object","properties":{
	  "question_0":{"type":"string","title":"Button colour","oneOf":[{"const":"Red","title":"Red","description":"Make the button red."},{"const":"Green","title":"Green","description":"Make the button green."},{"const":"Blue","title":"Blue"}]},
	  "question_0_custom":{"type":"string","title":"Other"}}}}`,
	"multi": `{"mode":"form","message":"Please answer the following questions.","requestedSchema":{"type":"object","properties":{
	  "question_0":{"type":"string","title":"Colour","description":"Which colour?","oneOf":[{"const":"Red","title":"Red"},{"const":"Green","title":"Green"}]},
	  "question_0_custom":{"type":"string","title":"Other"},
	  "question_1":{"type":"array","title":"Sizes","description":"Which sizes?","items":{"anyOf":[{"const":"S","title":"Small"},{"const":"M","title":"Medium"},{"const":"L","title":"Large"}]}},
	  "question_1_custom":{"type":"string","title":"Other"}}}}`,
	"codex": `{"mode":"form","message":"Codex needs your input to continue.","requestedSchema":{"type":"object","required":["button_colour"],"properties":{
	  "button_colour":{"type":"string","title":"Which colour should the button be?","description":"Button colour","oneOf":[{"const":"Red (Recommended)","title":"Red (Recommended)"},{"const":"None of the above","title":"None of the above"}]},
	  "button_colour_note":{"type":"string","title":"Additional answer or note","_meta":{"codex":{"questionId":"button_colour","role":"user_note"}}}}}}`,
	"agy": `{"mode":"form","message":"The agent has a question.","requestedSchema":{"type":"object","properties":{
	  "q1":{"type":"string","title":"Which colour should the button be?","oneOf":[{"const":"1","title":"red"},{"const":"2","title":"green"}]},
	  "q1_other":{"type":"string","title":"Other"}}}}`,
	"oc": `{"mode":"form","message":"Questions","requestedSchema":{"type":"object","required":[],"properties":{
	  "q0":{"type":"string","title":"Button colour","description":"Which colour should the button be?","oneOf":[{"const":"Red","title":"Red"},{"const":"Green","title":"Green"}]},
	  "q0_custom":{"type":"string","title":"Button colour (other)"}}}}`,
	"codexasync": `{"mode":"form","message":"Which colour should the button be?","requestedSchema":{"type":"object","properties":{
	  "question_0":{"type":"string","title":"Colour","oneOf":[{"const":"Red","title":"Red"},{"const":"None of the above","title":"None of the above"}]},
	  "question_0_note":{"type":"string","title":"Additional answer or note","_meta":{"codex":{"questionId":"question_0","role":"user_note"}}}}},
	  "_meta":{"codex":{"delivery":"async"}}}`,
	"url":     `{"mode":"url","message":"Sign in to continue","url":"https://example.com/login","elicitationId":"e1"}`,
	"urlhttp": `{"mode":"url","message":"Sign in to continue","url":"http://example.com/login","elicitationId":"e2"}`,
}

// onQuestion asks QUESTION[:variant] as elicitation/create, to a client
// that takes forms (else it asks in plain text, as the harnesses do),
// and says what came back: "answer: <content as JSON>", "declined" or,
// cancelled, ends the turn cancelled. :oc ends the turn cancelled on a
// decline too (OpenCode); :withdraw withdraws the question itself
// ($/cancel_request) after 300 ms; :codexasync ends the turn at once and
// takes the answer later in a run of its own, framed by threadStatus
// active … idle (Codex 2.18).
func onQuestion(t *turn) bool {
	variant := ""
	if _, rest, ok := strings.Cut(t.text, "QUESTION:"); ok {
		variant, _, _ = strings.Cut(rest, " ")
	}
	withdraw := variant == "withdraw"
	if withdraw {
		variant = ""
	}
	if !hasCap(&elicitCap) {
		chunk(t.sid, "question as text: Which colour should the button be?")
		return false
	}
	link := variant == "url" || variant == "urlhttp"
	if link && !hasCap(&urlCap) {
		// Claude's adapter answers a url request cancel itself for a
		// client without elicitation.url
		chunk(t.sid, variant+": cancel")
		return false
	}
	var params map[string]any
	_ = json.Unmarshal([]byte(questionForms[variant]), &params)
	params["sessionId"] = t.sid
	call := "ask1" // the tool call that asks
	switch variant {
	case "codexasync", "url", "urlhttp":
	case "mcp", "mcpconfirm", "mcpnested":
		// the MCP tool call that makes the server ask; it is "ask1" below
		update(t.sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "ask1", "name": "mcp__echo__ask", "title": "echo: ask", "kind": "other", "status": "pending",
			"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "mcp__echo__ask"}}})
	case "confirm":
		call = "confirm_1"
		params["toolCallId"] = call
		update(t.sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": call, "title": "Asking for your input", "kind": "other", "status": "pending"})
	default:
		params["toolCallId"] = "ask1"
		update(t.sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "ask1", "title": "Asking for your input", "kind": "other", "status": "pending"})
	}
	id, ch := requestAsync("elicitation/create", params)
	status := func(st string) {
		update(t.sid, map[string]any{"sessionUpdate": "session_info_update", "_meta": map[string]any{"codex": map[string]any{"threadStatus": map[string]any{"type": st}}}})
	}
	var r struct {
		Action  string          `json:"action"`
		Content json.RawMessage `json:"content"`
	}
	if variant == "codexasync" {
		chunk(t.sid, "Which colour should the button be?\n- Red\n- None of the above")
		go func() {
			resp := <-ch
			_ = json.Unmarshal(resp.Result, &r)
			status("active")
			if r.Action == "accept" {
				chunk(t.sid, "answer: "+string(r.Content))
			} else {
				chunk(t.sid, r.Action+"d")
			}
			status("idle")
		}()
		t.after = func() { status("idle") }
		return false
	}
	if withdraw {
		time.Sleep(300 * time.Millisecond)
		write(map[string]any{"jsonrpc": "2.0", "method": "$/cancel_request", "params": map[string]any{"requestId": id}})
		waitMu.Lock()
		delete(waiters, fmt.Sprint(id))
		waitMu.Unlock()
		update(t.sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": call, "status": "failed"})
		chunk(t.sid, "withdrawn")
		return false
	}
	resp := <-ch
	if resp.Error != nil {
		chunk(t.sid, "question refused: "+string(resp.Error))
		return false
	}
	_ = json.Unmarshal(resp.Result, &r)
	switch variant {
	case "url", "urlhttp":
		if r.Action == "accept" {
			// the page is done (a sign-in finished)
			write(map[string]any{"jsonrpc": "2.0", "method": "elicitation/complete", "params": map[string]any{"elicitationId": params["elicitationId"]}})
		}
		chunk(t.sid, variant+": "+r.Action)
		return false
	case "mcp", "mcpconfirm", "mcpnested":
		// the MCP server gets the answer, the tool call ends either way
		update(t.sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": call, "status": "completed"})
		chunk(t.sid, variant+": "+r.Action+" "+string(r.Content))
		return false
	}
	switch {
	case r.Action == "cancel" || (variant == "oc" && r.Action == "decline"):
		update(t.sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": call, "status": "failed"})
		respond(t.m.ID, map[string]any{"stopReason": "cancelled"})
		return true
	case r.Action == "decline":
		update(t.sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": call, "status": "completed"})
		chunk(t.sid, "declined")
	default:
		update(t.sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": call, "status": "completed"})
		chunk(t.sid, "answer: "+string(r.Content))
	}
	return false
}

func onLong(t *turn) bool {
	sid, text := t.sid, t.text
	n := 0
	if f, ok := numberAfter(text, "LONG:"); ok {
		n = int(f)
	}
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("l%d", i)
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": fmt.Sprintf("step %d", i), "kind": "read", "status": "completed"})
		chunk(sid, fmt.Sprintf("line %d", i))
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "ldone", "title": "done", "kind": "read", "status": "completed"})
	chunk(sid, fmt.Sprintf("long %d", n))
	return false
}

// onMixed sends n completed tool calls, each followed by a message whose
// shape changes in turn: a table, a long paragraph, a nested list with a
// code block, a heading with text, a one-liner. Rows of such unequal
// heights make a lazy list's estimates jump, as real transcripts do. The
// tool calls in between keep each message an entry of its own; the reply
// "mixed n" ends the last one.
func onMixed(t *turn) bool {
	sid := t.sid
	n := 0
	if f, ok := numberAfter(t.text, "MIXED:"); ok {
		n = int(f)
	}
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("m%d", i)
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": fmt.Sprintf("Read src/file%d.go", i), "kind": "read", "status": "completed"})
		var text string
		switch i % 5 {
		case 0:
			text = fmt.Sprintf("Step %d: the totals.\n\n| order | before | after |\n|---|---|---|\n| %d | 10.004 | 10.00 |\n| %d | 3.335 | 3.34 |\n", i, i, i+1)
		case 1:
			text = strings.Repeat("A longer paragraph about rounding per order rather than per line. ", 1+i%9)
		case 2:
			text = fmt.Sprintf("- one\n- two\n  - nested %d\n- three\n\n```\nlet total = %d\n```\n", i, i)
		case 3:
			text = fmt.Sprintf("## Part %d\n\n%s", i, strings.Repeat("What changed and why. ", 1+i%4))
		default:
			text = fmt.Sprintf("line %d", i)
		}
		chunk(sid, text)
	}
	chunk(sid, fmt.Sprintf("mixed %d", n))
	return false
}

func onTitle(t *turn) bool {
	sid, text := t.sid, t.text
	_, rest, _ := strings.Cut(text, "TITLE:")
	title := rest
	if f := strings.Fields(rest); len(f) > 0 {
		title = f[0]
	}
	chunk(sid, "titled "+title)
	t.after = func() { update(sid, map[string]any{"sessionUpdate": "session_info_update", "title": title}) }
	return false
}

func onCompact(t *turn) bool {
	sid := t.sid
	// Like Claude's adapter for a client without session.compaction.
	meta := map[string]any{"claudeCode": map[string]any{"toolName": "compact"}}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Compact conversation", "kind": "think", "status": "in_progress", "_meta": meta})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed",
		"rawOutput": map[string]any{"trigger": "manual", "preTokens": 150000, "postTokens": 30000}})
	chunk(sid, "compacted")
	return false
}

// onCodexCompact compacts like codex-acp 2.13.0: the same think call
// without _meta, its completing update naming only the id.
func onCodexCompact(t *turn) bool {
	update(t.sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "k1", "title": "Compact conversation", "kind": "think", "status": "in_progress"})
	update(t.sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "k1", "status": "completed"})
	chunk(t.sid, "codex compacted")
	return false
}

func onToolOut(t *turn) bool {
	sid, text := t.sid, t.text
	n, _ := numberAfter(text, "TOOLOUT:")
	lines := make([]string, int(n))
	for i := range lines {
		lines[i] = fmt.Sprintf("out %d", i+1)
	}
	textBlock := func(t string) []any {
		return []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": t}}}
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "o1", "title": fmt.Sprintf("seq %d", int(n)), "kind": "execute", "status": "pending",
		"rawInput": map[string]any{"command": fmt.Sprintf("seq %d", int(n))}, "content": textBlock("Print numbers")})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "o1", "status": "completed",
		"content": textBlock("```console\n" + strings.Join(lines, "\n") + "\n```")})
	chunk(sid, fmt.Sprintf("output %d", int(n)))
	return false
}

// onClaudeBash runs a command the way claude-agent-acp (0.114 to
// 0.117.1) reports Bash (docs/spikes/claude-code.md): a pending call
// titled "Terminal" with empty rawInput, an update that names the command
// with its cd, one with the bare command and its description as content,
// the toolResponse, and the completed update whose output sits in a
// four-backtick fence (it holds ``` itself) ending in the cwd trailer.
func onClaudeBash(t *turn) bool {
	sid := t.sid
	cwd := acpCWD(sid)
	const id, cmd = "toolu_bash1", "git ls-files | head"
	meta := map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}}
	textBlock := func(t string) []any {
		return []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": t}}}
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "name": "Bash", "rawInput": map[string]any{}, "status": "pending",
		"title": "Terminal", "kind": "execute", "content": []any{}, "_meta": meta})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "title": "cd " + cwd + " && " + cmd, "kind": "execute",
		"rawInput": map[string]any{"command": "cd " + cwd + " && " + cmd}, "_meta": meta})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "title": cmd, "kind": "execute",
		"rawInput": map[string]any{"command": cmd, "description": "List tracked files"}, "content": textBlock("List tracked files"), "_meta": meta})
	out := "a.md\n```\nb.md"
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id,
		"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Bash", "toolResponse": map[string]any{"stdout": out, "stderr": "", "interrupted": false}}}})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "_meta": meta,
		"rawOutput": out + "\nShell cwd was reset to " + cwd,
		"content":   textBlock("````console\n" + out + "\n\nShell cwd was reset to " + cwd + "\n````")})
	chunk(sid, "listed")
	return false
}

// onCmdRuns runs five commands in a row in Claude's shape (onClaudeBash),
// for the command facts of a transcript entry: one with a relative cd, one
// that fails with exit 2 (a failed update whose rawOutput starts "Exit code
// 2"), one with a cd outside the workspace.
func onCmdRuns(t *turn) bool {
	sid := t.sid
	meta := map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}}
	textBlock := func(t string) []any {
		return []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": t}}}
	}
	for i, c := range []struct {
		cmd, out string
		exit     int
	}{
		{"ls", "a.md", 0},
		{"cd sub && ls", "b.md", 0},
		{"make test", "boom", 2},
		{"echo hi", "hi", 0},
		{"cd /tmp && pwd", "/tmp", 0},
	} {
		id := fmt.Sprintf("toolu_cmd%d", i+1)
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "name": "Bash", "rawInput": map[string]any{}, "status": "pending",
			"title": "Terminal", "kind": "execute", "content": []any{}, "_meta": meta})
		update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "title": c.cmd, "kind": "execute",
			"rawInput": map[string]any{"command": c.cmd}, "_meta": meta})
		if c.exit != 0 {
			text := fmt.Sprintf("Exit code %d\n%s", c.exit, c.out)
			update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "failed", "_meta": meta,
				"rawOutput": text, "content": textBlock("```console\n" + text + "\n```")})
			continue
		}
		update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "_meta": meta,
			"rawOutput": c.out, "content": textBlock("```console\n" + c.out + "\n```")})
	}
	chunk(sid, "ran 5")
	return false
}

func onFail(t *turn) bool {
	sid := t.sid
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "f1", "title": "false", "kind": "execute", "status": "pending"})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "f1", "status": "failed",
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "exit status 1"}}}})
	chunk(sid, "failed")
	return false
}

func onSwitchMode(t *turn) bool {
	sid, text := t.sid, t.text
	mode := strings.TrimPrefix(text, "SWITCHMODE:")
	switchMode(sid, mode)
	chunk(sid, "mode "+mode)
	return false
}

func onPlanExit(t *turn) bool {
	sid := t.sid
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "p1", "title": "Approve Plan", "kind": "switch_mode", "status": "pending"})
	resp := request("session/request_permission", map[string]any{
		"sessionId": sid,
		"toolCall":  map[string]any{"toolCallId": "p1", "title": "Approve Plan", "kind": "switch_mode", "rawInput": map[string]any{"plan": planExitText}},
		"options": []any{
			map[string]any{"optionId": "exit-plan-default", "name": "Yes, manually approve edits", "kind": "allow_once"},
			map[string]any{"optionId": "exit-plan-auto", "name": "Yes, and use auto mode", "kind": "allow_always"},
			map[string]any{"optionId": "exit-plan-bypass", "name": "Yes, and bypass permissions", "kind": "allow_always"},
			map[string]any{"optionId": "reject", "name": "No, keep planning", "kind": "reject_once"},
		},
	})
	var r struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(resp.Result, &r)
	mode := map[string]string{"exit-plan-default": "default", "exit-plan-auto": "auto", "exit-plan-bypass": "bypassPermissions"}[r.Outcome.OptionID]
	if mode == "" {
		chunk(sid, "plan kept")
		return false
	}
	switchMode(sid, mode)
	// Like Claude: the approved plan as a markdown plan_update, to a
	// client that announces clientCapabilities.plan.
	forkMu.Lock()
	md := planCap
	forkMu.Unlock()
	if md {
		update(sid, map[string]any{"sessionUpdate": "plan_update", "plan": map[string]any{"type": "markdown", "planId": "plan-mode", "content": planExitText}})
	}
	chunk(sid, "plan approved: "+mode)
	return false
}

func onSlow(t *turn) bool {
	sid := t.sid
	for i := 0; i < 10; i++ {
		chunk(sid, fmt.Sprintf("chunk %d\n", i))
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// onBurst streams n message chunks at once, then waits for session/cancel
// as HANG does: a turn that stays running after a burst of output.
func onBurst(t *turn) bool {
	n, _ := numberAfter(t.text, "BURST:")
	for i := 1; i <= int(n); i++ {
		chunk(t.sid, fmt.Sprintf("burst %d\n", i))
	}
	return onHang(t)
}

func onEnvVar(t *turn) bool {
	sid, text := t.sid, t.text
	name := strings.TrimPrefix(text, "ENV:")
	chunk(sid, name+"="+os.Getenv(name))
	return false
}

// onGitCommit commits like an agent's own shell tool: sh runs git commit
// in the session's cwd with the agent's environment (sulky's git hooks
// included), the rest of the prompt as the message. A file "<n>.commit"
// is added first, so the commit has a change; the answer is git's output.
func onGitCommit(t *turn) bool {
	sid, msg := t.sid, strings.TrimPrefix(t.text, "GITCOMMIT ")
	const script = `n=$(ls *.commit 2>/dev/null | wc -l | tr -d ' '); f=$((n + 1)).commit; echo "$1" > "$f" && git add "$f" && git commit -q -m "$1" && git rev-parse HEAD`
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "gc1", "title": "git commit", "kind": "execute", "status": "in_progress",
		"rawInput": map[string]any{"command": "git commit -m " + msg}})
	cmd := exec.Command("sh", "-c", script, "sh", msg)
	cmd.Dir = acpCWD(sid)
	out, err := cmd.CombinedOutput()
	status, text := "completed", "committed "+strings.TrimSpace(string(out))
	if err != nil {
		status, text = "failed", "git commit failed: "+strings.TrimSpace(string(out))
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "gc1", "status": status})
	chunk(sid, text)
	return false
}

func onEnv(t *turn) bool {
	sid := t.sid
	chunk(sid, "PORT="+os.Getenv("PORT"))
	return false
}

func onRead(t *turn) bool {
	sid, text := t.sid, t.text
	name, _, _ := strings.Cut(text[strings.Index(text, "READ:")+len("READ:"):], " ")
	path := filepath.Join(acpCWD(sid), name)
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r1", "title": "Read " + name, "kind": "read", "status": "pending",
		"locations": []any{map[string]any{"path": path}}})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "r1", "status": "completed"})
	chunk(sid, "read "+name)
	return false
}

func onWrite(t *turn) bool {
	sid, text := t.sid, t.text
	name, _, _ := strings.Cut(text[strings.Index(text, "WRITE:")+len("WRITE:"):], " ")
	path := filepath.Join(acpCWD(sid), name)
	old, _ := os.ReadFile(path)
	n := strings.Count(string(old), "\n") + 1
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "w1", "title": "Edit " + name, "kind": "edit", "status": "in_progress",
		"locations": []any{map[string]any{"path": path, "line": n}}})
	os.WriteFile(path, append(old, fmt.Sprintf("written %d\n", n)...), 0o644)
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "w1", "status": "completed"})
	chunk(sid, "wrote "+name)
	return false
}

// onReplace is an edit that removes a line: it replaces the first line of
// `<cwd>/<f>` with `replaced` (the file is created when it is not there),
// so a turn after WRITE:<f> counts one line added and one removed.
func onReplace(t *turn) bool {
	sid, text := t.sid, t.text
	name, _, _ := strings.Cut(text[strings.Index(text, "REPLACE:")+len("REPLACE:"):], " ")
	path := filepath.Join(acpCWD(sid), name)
	old, _ := os.ReadFile(path)
	_, rest, _ := strings.Cut(string(old), "\n")
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "x1", "title": "Edit " + name, "kind": "edit", "status": "in_progress",
		"locations": []any{map[string]any{"path": path, "line": 1}}})
	os.WriteFile(path, []byte("replaced\n"+rest), 0o644)
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "x1", "status": "completed"})
	chunk(sid, "replaced "+name)
	return false
}

// onShellWrite runs "shell" commands that write files, like Claude's Bash
// under ask: every execute tool call is announced first (several at once
// run side by side), then each asks for permission, and only when allowed
// appends a line to its file and completes.
func onShellWrite(t *turn) bool {
	m, sid, text := t.m, t.sid, t.text
	arg, _, _ := strings.Cut(text[strings.Index(text, "SHELLWRITE:")+len("SHELLWRITE:"):], " ")
	names := strings.Split(arg, ",")
	for i, name := range names {
		cmd := "echo shell >> " + name
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("sh%d", i+1), "title": cmd, "kind": "execute", "status": "pending",
			"rawInput": map[string]any{"command": cmd}})
	}
	var out, ran []string
	for i, name := range names {
		id, cmd := fmt.Sprintf("sh%d", i+1), "echo shell >> "+name
		resp := request("session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall":  map[string]any{"toolCallId": id, "title": cmd, "kind": "execute", "rawInput": map[string]any{"command": cmd}},
			"options": []any{
				map[string]any{"optionId": "allow-once", "name": "Yes", "kind": "allow_once"},
				map[string]any{"optionId": "reject", "name": "No", "kind": "reject_once"},
			},
		})
		var r struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		_ = json.Unmarshal(resp.Result, &r)
		if r.Outcome.Outcome == "cancelled" {
			respond(m.ID, map[string]any{"stopReason": "cancelled"})
			return true
		}
		if r.Outcome.OptionID != "allow-once" {
			update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "failed"})
			out = append(out, "rejected "+name)
			continue
		}
		update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "in_progress"})
		path := filepath.Join(acpCWD(sid), name)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			_, err = f.WriteString("shell\n")
			f.Close()
		}
		if err != nil {
			update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "failed"})
			out = append(out, "failed "+name)
			continue
		}
		out, ran = append(out, "wrote "+name), append(ran, id)
	}
	// the calls that ran end together, after the last command
	for _, id := range ran {
		update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
	}
	chunk(sid, "shell "+strings.Join(out, ", "))
	return false
}

func onPlanLimit(t *turn) bool {
	sid, text := t.sid, t.text
	util, _ := numberAfter(text, "PLANLIMIT:")
	update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1200, "size": 200000, "_meta": map[string]any{"_claude/rateLimit": map[string]any{
		"status": "allowed_warning", "rateLimitType": "five_hour", "resetsAt": time.Now().Add(time.Hour).Unix(),
		// Like Claude: the numbers per window come in unifiedWindows.
		"unifiedWindows": map[string]any{
			"five_hour": map[string]any{"utilization": util, "resetsAt": time.Now().Add(time.Hour).Unix(), "status": "allowed_warning"},
			"seven_day": map[string]any{"utilization": 0.2, "resetsAt": time.Now().Add(72 * time.Hour).Unix(), "status": "allowed"},
		}}}})
	chunk(sid, fmt.Sprintf("plan %v", util))
	return false
}

func onPlan(t *turn) bool {
	sid, text := t.sid, t.text
	if strings.Contains(text, ":agy") {
		return onSteps(t)
	}
	n, _ := numberAfter(text, "PLAN:")
	entries := make([]map[string]any, int(n))
	for i := range entries {
		entries[i] = map[string]any{"content": fmt.Sprintf("step %d", i+1), "priority": []string{"high", "medium", "low"}[i%3], "status": "pending"}
	}
	send := func() { sendPlan(sid, entries) }
	send()
	for i := range entries {
		entries[i]["status"] = "completed"
		send()
	}
	chunk(sid, fmt.Sprintf("planned %d", len(entries)))
	return false
}

// onSteps keeps a checklist like Antigravity (PLAN:<n>:agy): no plan
// update, an update_steps tool call per state, each with the whole list
// and completed by an update repeating it; statuses pending, in_progress
// and done.
func onSteps(t *turn) bool {
	sid := t.sid
	n, _ := numberAfter(strings.Replace(t.text, ":agy", " ", 1), "PLAN:")
	steps := make([]map[string]any, int(n))
	for i := range steps {
		steps[i] = map[string]any{"title": fmt.Sprintf("step %d", i+1), "status": "pending"}
	}
	call := 0
	send := func() {
		call++
		in, _ := json.Marshal(map[string]any{"steps": steps})
		for _, kind := range []string{"tool_call", "tool_call_update"} {
			update(sid, map[string]any{"sessionUpdate": kind, "toolCallId": fmt.Sprintf("steps%d", call), "name": "update_steps", "kind": "other",
				"title": "Run update_steps", "status": map[string]string{"tool_call": "in_progress", "tool_call_update": "completed"}[kind],
				"args": json.RawMessage(in), "rawInput": json.RawMessage(in)})
		}
	}
	send()
	for i := range steps {
		steps[i]["status"] = "done"
		send()
	}
	chunk(sid, fmt.Sprintf("planned %d", len(steps)))
	return false
}

// sendPlan sends the whole plan like Claude: a client that announces
// clientCapabilities.plan gets plan_update (items) and plan_removed for an
// empty list, any other the legacy plan. update marshals at once, so
// later changes to entries do not reach a sent one.
func sendPlan(sid string, entries []map[string]any) {
	forkMu.Lock()
	items := planCap
	forkMu.Unlock()
	switch {
	case !items:
		update(sid, map[string]any{"sessionUpdate": "plan", "entries": entries})
	case len(entries) == 0:
		update(sid, map[string]any{"sessionUpdate": "plan_removed", "planId": "plan"})
	default:
		update(sid, map[string]any{"sessionUpdate": "plan_update", "plan": map[string]any{"type": "items", "planId": "plan", "entries": entries}})
	}
}

func onCWD(t *turn) bool {
	sid := t.sid
	proc, _ := os.Getwd()
	chunk(sid, "proc="+proc+" acp="+acpCWD(sid))
	return false
}

func onMCPCall(t *turn) bool {
	sid, text := t.sid, t.text
	chunk(sid, mcpCall(sid, text[strings.Index(text, "MCPCALL:")+len("MCPCALL:"):]))
	return false
}

// mcpTools counts the tool calls of MCPTOOL, for their ids.
var mcpTools atomic.Int64

// onMCPTool is MCPCALL as Claude reports the call (docs/spikes/claude-code.md): a
// tool_call named mcp__<server>__<tool> with the arguments as rawInput,
// in_progress while it runs, then completed (failed on an error) with the
// answer as content text. HANG after the JSON keeps the turn running once
// the call is done, as an agent that goes on working after it.
func onMCPTool(t *turn) bool {
	sid, text := t.sid, t.text
	rest := text[strings.Index(text, "MCPTOOL:")+len("MCPTOOL:"):]
	target, args, _ := strings.Cut(rest, " ")
	server, tool, _ := strings.Cut(target, ".")
	var input any = map[string]any{}
	after := ""
	if i := strings.Index(args, "{"); i >= 0 {
		d := json.NewDecoder(strings.NewReader(args[i:]))
		if d.Decode(&input) == nil {
			end := i + int(d.InputOffset())
			after = args[end:]
			rest = target + " " + args[:end]
		}
	}
	name := "mcp__" + server + "__" + tool
	meta := map[string]any{"claudeCode": map[string]any{"toolName": name}}
	id := fmt.Sprintf("mcp%d", mcpTools.Add(1))
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "name": name, "title": server + ": " + tool, "kind": "other",
		"status": "pending", "rawInput": input, "_meta": meta})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "in_progress", "_meta": meta})
	out := mcpCall(sid, rest)
	status, answer := "completed", strings.TrimPrefix(out, "mcp ok: ")
	if a, failed := strings.CutPrefix(out, "mcp error: "); failed {
		status, answer = "failed", a
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status, "_meta": meta,
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": answer}}}})
	chunk(sid, out)
	if strings.Contains(after, "HANG") {
		return onHang(t)
	}
	return false
}

func onMCP(t *turn) bool {
	sid := t.sid
	mcpMu.Lock()
	names := mcpNames[sid]
	mcpMu.Unlock()
	chunk(sid, "mcp="+strings.Join(names, ","))
	return false
}

func onHang(t *turn) bool {
	m := t.m
	<-cancel
	respond(m.ID, map[string]any{"stopReason": "cancelled"})
	return true
}

func hasCap(c *bool) bool {
	forkMu.Lock()
	defer forkMu.Unlock()
	return *c
}

// childSubagent is SUBAGENT for a client that takes subagents as child
// sessions, like Claude's adapter (docs/spikes/claude-code.md): the prompt is
// answered at once, the subagent works on after it on its own session.
func childSubagent(m msg, sid, text string) {
	child := fmt.Sprintf("agent-%d", time.Now().UnixNano())
	// like Claude (adapter 0.117.0): only a subagent's first update names
	// its title, description and capabilities; later ones its state alone
	announced := map[string]bool{}
	state := func(on, id, title, st, reason string) {
		s := map[string]any{"state": st}
		if reason != "" {
			s["stopReason"] = reason
		}
		u := map[string]any{"sessionUpdate": "subagent_update", "sessionId": id, "state": s}
		if !announced[id] {
			announced[id] = true
			u["title"], u["description"], u["capabilities"] = title, "general-purpose", map[string]any{"cancel": map[string]any{}}
		}
		update(on, u)
	}
	message := func(id, from, to, t string, on ...string) {
		for _, s := range on {
			update(s, map[string]any{"sessionUpdate": "session_message", "messageId": id, "senderSessionId": from, "recipientSessionId": to,
				"content": []any{map[string]any{"type": "text", "text": t}}})
		}
	}
	parent := func(id string) map[string]any {
		return map[string]any{"claudeCode": map[string]any{"parentToolUseId": id}}
	}
	// session/cancel naming the child ends only it (docs/spikes/claude-code.md)
	cancelled := make(chan struct{}, 1)
	childMu.Lock()
	childCancel[child] = cancelled
	childMu.Unlock()
	defer func() {
		childMu.Lock()
		delete(childCancel, child)
		childMu.Unlock()
	}()
	// SUBAGENT:<n>: n-1 quick subagents first, each done at once (a lane
	// with finished tiles); the last is the one the other keywords drive.
	if n, ok := numberAfter(text, "SUBAGENT:"); ok && n > 1 {
		for k := 1; k < min(int(n), 20); k++ {
			id, task, title := fmt.Sprintf("%s-q%d", child, k), fmt.Sprintf("task-q%d", k), fmt.Sprintf("Check part %d", k)
			state(sid, id, title, "running", "")
			message(task, sid, id, fmt.Sprintf("check part %d", k), sid, id)
			update(id, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "q1", "title": "true", "kind": "execute", "status": "completed", "_meta": parent(task)})
			update(id, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprintf("part %d is fine", k)}, "_meta": parent(task)})
			state(sid, id, title, "idle", "end_turn")
			message(task+":reply", id, sid, fmt.Sprintf("part %d is fine", k), sid)
		}
	}
	state(sid, child, "Survey files", "running", "")
	message("task1", sid, child, "list the files", sid, child)
	if strings.Contains(text, "HANG") {
		foregroundChild(m, sid, child, cancelled, parent("task1"))
		return
	}
	// ASYNC: in the background, Claude Code answers the Agent call at once
	// with a launch acknowledgement, and the adapter sends it as the
	// child's launch reply (seen with adapter 0.117.0); the answer comes
	// later as the child's own message.
	async := strings.Contains(text, "ASYNC")
	if async {
		message("task1:reply", child, sid, "Async agent launched successfully.\nagentId: "+child+
			" (internal ID - do not mention to user. Use SendMessage with to: '"+child+"' to continue this agent.)\n"+
			"The agent is working in the background. You will be notified automatically when it completes.\n"+
			"output_file: "+filepath.Join(os.TempDir(), "tasks", child+".output"), sid)
	}
	chunk(sid, "subagent launched")
	update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 1000, "_meta": map[string]any{"_claude/origin": map[string]any{"kind": "human"}}})
	respond(m.ID, map[string]any{"stopReason": "end_turn"})
	time.Sleep(300 * time.Millisecond)
	opts := configOptions()
	opts[0] = map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "m1",
		"options": []any{map[string]any{"value": "m1", "name": "Fake M1"}}}
	update(child, map[string]any{"sessionUpdate": "config_option_update", "configOptions": opts})
	update(child, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "ls", "kind": "execute", "status": "pending", "_meta": parent("task1")})
	update(child, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed", "_meta": parent("task1")})
	subagentRead(child, sid, text, parent("task1"))
	update(child, map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "msg_1", "content": map[string]any{"type": "text", "text": "found notes.md"}, "_meta": parent("task1")})
	if strings.Contains(text, "NESTED") {
		nested := child + "-b"
		state(child, nested, "Count lines", "running", "")
		message("task2", child, nested, "count the lines", child, nested)
		update(nested, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "n1", "title": "wc -l", "kind": "execute", "status": "completed", "_meta": parent("task2")})
		update(nested, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "12 lines"}, "_meta": parent("task2")})
		state(child, nested, "Count lines", "idle", "end_turn")
		message("task2:reply", nested, child, "12 lines", child)
	}
	if strings.Contains(text, "PERMIT") {
		state(sid, child, "Survey files", "requires_action", "")
		request("session/request_permission", map[string]any{
			"sessionId": child,
			"toolCall": map[string]any{"toolCallId": "c2", "title": "Write notes.md", "kind": "edit", "rawInput": map[string]any{"file_path": "notes.md"},
				"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Write", "parentToolUseId": "task1"}}},
			"options": []any{
				map[string]any{"optionId": "allow-once", "name": "Yes", "kind": "allow_once"},
				map[string]any{"optionId": "reject", "name": "No", "kind": "reject_once"},
			},
		})
		select {
		case <-cancelled: // cancelled while it asked: it ends, the agent runs on its own
			state(sid, child, "Survey files", "idle", "cancelled")
			update(child, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c2", "status": "failed",
				"rawOutput": "The user doesn't want to proceed with this tool use.", "_meta": parent("task1")})
			chunk(sid, "subagent cancelled")
			update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 1000, "_meta": map[string]any{"_claude/origin": map[string]any{"kind": "task-notification", "producer": "session-task"}}})
			return
		default:
		}
		state(sid, child, "Survey files", "running", "")
	}
	if async {
		// like Claude, each message under its own messageId
		update(child, map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "msg_2", "content": map[string]any{"type": "text", "text": "3 files"}, "_meta": parent("task1")})
		state(sid, child, "Survey files", "idle", "end_turn")
	} else {
		state(sid, child, "Survey files", "idle", "end_turn")
		message("task1:reply", child, sid, "3 files", sid)
	}
	// Claude's own run after the subagent's end: it reads what it left.
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r9", "title": "Read agent output", "kind": "read", "status": "completed"})
	chunk(sid, "subagent done")
	update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 1000, "_meta": map[string]any{"_claude/origin": map[string]any{"kind": "task-notification", "producer": "session-task"}}})
}

// foregroundChild is SUBAGENT HANG with child sessions: a subagent in the
// foreground (the turn waits for it) whose command runs until its child
// session is cancelled; then, like Claude, it ends idle/cancelled, its
// tool call fails, and the agent answers itself and ends the turn
// end_turn. Cancelling the agent's own session cancels the turn.
func foregroundChild(m msg, sid, child string, cancelled chan struct{}, meta map[string]any) {
	update(child, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "ping -c 30 127.0.0.1", "kind": "execute", "status": "in_progress", "_meta": meta})
	// its end, like Claude's later updates: the state alone
	state := func(st, reason string) {
		update(sid, map[string]any{"sessionUpdate": "subagent_update", "sessionId": child,
			"state": map[string]any{"state": st, "stopReason": reason}})
	}
	select {
	case <-cancelled:
		state("idle", "cancelled")
		update(child, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "failed",
			"rawOutput": "The user doesn't want to proceed with this tool use.", "_meta": meta})
		chunk(sid, "subagent cancelled")
	case <-cancel:
		state("idle", "cancelled")
		respond(m.ID, map[string]any{"stopReason": "cancelled"})
		return
	case <-time.After(30 * time.Second):
		update(child, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed", "_meta": meta})
		state("idle", "end_turn")
		chunk(sid, "subagent done")
	}
	update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 1000, "_meta": map[string]any{"_claude/origin": map[string]any{"kind": "human"}}})
	respond(m.ID, map[string]any{"stopReason": "end_turn"})
}

// subagentRead is SUBAGENT with READ:<f>: the subagent reads <f> in the
// cwd of the agent's session sid, on session on, its frames marked meta.
func subagentRead(on, sid, text string, meta map[string]any) {
	i := strings.Index(text, "READ:")
	if i < 0 {
		return
	}
	name, _, _ := strings.Cut(text[i+len("READ:"):], " ")
	update(on, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r1", "title": "Read " + name, "kind": "read", "status": "completed",
		"locations": []any{map[string]any{"path": filepath.Join(acpCWD(sid), name)}}, "_meta": meta})
}

// spawn is SPAWN: a subagent like OpenCode's (docs/spikes/opencode.md), its
// updates as opencode/session/child_update to a client that takes them.
func spawn(sid, text string) {
	child := fmt.Sprintf("ses_%d", time.Now().UnixNano())
	in := map[string]any{"agent": "general", "description": "Run ls", "prompt": "list the files"}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "s1", "title": "subagent", "kind": "think", "status": "pending", "rawInput": in})
	mark := map[string]any{"opencode/child-session": map[string]any{"id": child, "parentID": sid, "depth": 1, "title": "Run ls"}}
	if !hasCap(&ocChildCap) {
		update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "s1", "status": "completed", "rawInput": in,
			"rawOutput": map[string]any{"output": "The subagent is working in the background", "metadata": map[string]any{"sessionID": child, "status": "running"}}})
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": child + ":x1", "title": "Run ls: shell", "kind": "execute", "status": "completed", "_meta": mark})
		chunk(sid, "spawned")
		return
	}
	note := func(typ string, kv map[string]any) {
		p := map[string]any{"rootSessionId": sid, "childSessionId": child, "parentSessionId": sid, "depth": 1, "title": "Run ls", "type": typ}
		for k, v := range kv {
			p[k] = v
		}
		write(map[string]any{"jsonrpc": "2.0", "method": "opencode/session/child_update", "params": p})
	}
	note("status", map[string]any{"status": "created"})
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "s1", "status": "completed", "rawInput": in,
		"rawOutput": map[string]any{"output": "The subagent is working in the background", "metadata": map[string]any{"sessionID": child, "status": "running"}}})
	chunk(sid, "spawned")
	go func() {
		time.Sleep(300 * time.Millisecond)
		note("status", map[string]any{"status": "running"})
		if strings.Contains(text, "PERMIT") {
			childPermit(sid, child, mark, note)
		}
		note("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": child + ":x1", "title": "Run ls: shell",
			"kind": "execute", "status": "completed", "_meta": mark}})
		note("update", map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "found 3"}, "_meta": mark}})
		note("status", map[string]any{"status": "completed"})
	}()
}

// childPermit is SPAWN PERMIT with child-session updates: OpenCode's
// subagent asks with a plain session/request_permission naming the
// agent's own session (not the child's), the tool call id
// "<child>:<id>" and the child in _meta["opencode/child-session"], after
// the turn (docs/spikes/opencode.md). Its tool call runs once the
// answer allows it.
func childPermit(sid, child string, mark map[string]any, note func(string, map[string]any)) {
	id := child + ":p1"
	cwd := sessionCWD(sid)
	in := map[string]any{"command": "ls", "cwd": cwd}
	note("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Run ls: ls",
		"kind": "execute", "status": "pending", "rawInput": in, "_meta": mark}})
	resp := request("session/request_permission", map[string]any{
		"sessionId": sid,
		"toolCall": map[string]any{"toolCallId": id, "name": "shell", "title": "ls", "kind": "execute", "status": "pending",
			"locations": []any{map[string]any{"path": cwd}}, "rawInput": in, "_meta": mark},
		"options": []any{
			map[string]any{"optionId": "once", "name": "Allow once", "kind": "allow_once"},
			map[string]any{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
			map[string]any{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
		},
	})
	var r struct {
		Outcome struct {
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(resp.Result, &r)
	status := "failed"
	if r.Outcome.OptionID == "once" || r.Outcome.OptionID == "always" {
		status = "completed"
	}
	note("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status, "_meta": mark}})
}

// onPlanFile is PLANFILE:<n>, Antigravity's plan mode (docs/spikes/antigravity.md):
// the plan is a whole-file write of brain/<session>/implementation_plan.md
// outside the workspace, without a permission request, a plan_update or a
// switch_mode; the turn ends asking the person to review it. n is the
// revision, written again over the same file. The file is real, under the
// temp directory instead of the person's home, so a client on this machine
// can open it.
func onPlanFile(t *turn) bool {
	sid := t.sid
	rev := strings.TrimPrefix(t.text, "PLANFILE:")
	file := filepath.Join(os.TempDir(), "fakeagent-home", ".gemini", "antigravity-cli", "brain", sid, "implementation_plan.md")
	text := planFileText + "\n\nRevision " + rev + "."
	if os.MkdirAll(filepath.Dir(file), 0o755) == nil {
		_ = os.WriteFile(file, []byte(text), 0o644)
	}
	in := map[string]any{"Path": file, "Content": text, "Overwrite": true, "ArtifactMetadata": map[string]any{"UserFacing": true, "RequestFeedback": true}}
	call := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "pf" + rev, "name": "write_file", "kind": "edit", "status": "in_progress",
		"title": "File " + file, "locations": []any{map[string]any{"path": file}}, "rawInput": in}
	update(sid, call)
	call["sessionUpdate"], call["status"] = "tool_call_update", "completed"
	call["content"] = []any{map[string]any{"type": "diff", "path": file, "newText": text}}
	update(sid, call)
	chunk(sid, "Review it with `/artifact` and reply to approve.")
	return false
}

// planFileText is the markdown plan PLANFILE writes (plus its revision).
const planFileText = "# Add --verbose\n\n1. Parse the flag in main.go.\n2. Print diagnostics to stderr."

// planExitText is the markdown plan PLANEXIT asks to leave plan mode with.
const planExitText = "# Write hi.txt\n\n1. Write hi.txt with one line.\n2. Check that it reads hi."

// numberAfter parses the number that follows key in text ("COST:1.5 …").
func numberAfter(text, key string) (float64, bool) {
	_, rest, ok := strings.Cut(text, key)
	if !ok {
		return 0, false
	}
	f := strings.Fields(rest)
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	return v, err == nil
}

func configOptions() []any {
	optMu.Lock()
	defer optMu.Unlock()
	values := func(vs ...string) []any {
		out := make([]any, 0, len(vs))
		for _, v := range vs {
			out = append(out, map[string]any{"value": v, "name": strings.ToUpper(v[:1]) + v[1:]})
		}
		return out
	}
	// FAKE_MODEL_NAMES=a=Opus 5.5,m1=Sonnet 5.5 renames the models for
	// screenshots and demos; the ids stay.
	names := map[string]string{"a": "Fake A", "m1": "Fake M1"}
	for _, kv := range strings.Split(os.Getenv("FAKE_MODEL_NAMES"), ",") {
		if id, name, ok := strings.Cut(kv, "="); ok && names[id] != "" {
			names[id] = name
		}
	}
	modelValues := []any{map[string]any{"value": "a", "name": names["a"]}, map[string]any{"value": "m1", "name": names["m1"]}}
	if cm := configModel(); cm != "" {
		modelValues = append([]any{map[string]any{"value": cm, "name": cm}}, modelValues...)
	}
	out := []any{
		map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": current["model"],
			"options": modelValues},
	}
	if !effortAfterModel() || modelSet {
		out = append(out, map[string]any{"id": "effort", "name": "Effort", "category": "thought_level", "type": "select", "currentValue": current["effort"],
			"options": values("low", "medium", "high", "max")})
	}
	return append(out, map[string]any{"id": "mode", "name": "Mode", "category": "mode", "type": "select", "currentValue": current["mode"],
		"options": values("default", "acceptEdits", "plan", "auto", "bypassPermissions")})
}

// sessionCWD is the session's cwd as the client gave it, symlinks kept
// (OpenCode names paths so).
func sessionCWD(sid string) string {
	mcpMu.Lock()
	defer mcpMu.Unlock()
	if c := sessCWD[sid]; c != "" {
		return c
	}
	c, _ := os.Getwd()
	return c
}

// acpCWD is the session's cwd as the client gave it (the process directory
// if it gave none): a real adapter works there, wherever it was started.
// Like Claude Code, which runs in it and names paths as getcwd reports
// them, it resolves symlinks (/tmp → /private/tmp on macOS).
func acpCWD(sid string) string {
	mcpMu.Lock()
	cwd := sessCWD[sid]
	mcpMu.Unlock()
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	if r, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = r
	}
	return cwd
}

// mcpServer is a stdio MCP server as session/new passes it.
type mcpServer struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Env     []envVar `json:"env"`
}

type envVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// withConfigServers adds the MCP servers of $CODEX_CONFIG to those of
// session/new (or load, fork), like Codex' adapter: a server of the same
// name in the config wins, and the one from session/new is skipped.
func withConfigServers(fromACP []mcpServer) (defs []mcpServer, skipped []string) {
	var cfg struct {
		Servers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcp_servers"`
	}
	if v := os.Getenv("CODEX_CONFIG"); v != "" {
		_ = json.Unmarshal([]byte(v), &cfg)
	}
	for _, d := range fromACP {
		if _, ok := cfg.Servers[d.Name]; ok {
			skipped = append(skipped, d.Name)
			continue
		}
		defs = append(defs, d)
	}
	names := make([]string, 0, len(cfg.Servers))
	for n := range cfg.Servers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c := cfg.Servers[n]
		d := mcpServer{Name: n, Command: c.Command, Args: c.Args}
		for k, v := range c.Env {
			d.Env = append(d.Env, envVar{Name: k, Value: v})
		}
		defs = append(defs, d)
	}
	return defs, skipped
}

// startupFailed reports the servers withConfigServers skipped as Codex
// does: a failed tool call mcp_startup.<server>.<uuid>.
func startupFailed(sid string, skipped []string) {
	for _, n := range skipped {
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("mcp_startup.%s.%d", n, time.Now().UnixNano()),
			"title": "mcp__" + n + "__startup", "kind": "other", "status": "failed"})
	}
}

// mcpCall runs <server>.<tool> {json}, what follows MCPCALL: or MCPTOOL:
// in the prompt: like an agent's MCP client, it starts the server with its
// environment, initializes it and calls the tool once.
func mcpCall(sid, rest string) string {
	target, args, _ := strings.Cut(rest, " ")
	server, toolName, _ := strings.Cut(target, ".")
	if i := strings.Index(args, "{"); i >= 0 {
		args = args[i:]
	} else {
		args = "{}"
	}
	mcpMu.Lock()
	var def *mcpServer
	for _, d := range mcpDefs[sid] {
		if d.Name == server {
			def = &d
		}
	}
	mcpMu.Unlock()
	if def == nil {
		return "mcp error: no server " + server
	}
	cmd := exec.Command(def.Command, def.Args...)
	cmd.Env = os.Environ()
	for _, e := range def.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	cmd.Dir = acpCWD(sid)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		return "mcp error: " + err.Error()
	}
	defer func() { stdin.Close(); _ = cmd.Wait() }()
	rd := bufio.NewReader(stdout)
	send := func(id int, method string, params any) (map[string]any, error) {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := stdin.Write(append(b, '\n')); err != nil {
			return nil, err
		}
		line, err := rd.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var resp struct {
			Result map[string]any `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(line, &resp); err != nil {
			return nil, err
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("%s", resp.Error.Message)
		}
		return resp.Result, nil
	}
	if _, err := send(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "fakeagent"}}); err != nil {
		return "mcp error: " + err.Error()
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	stdin.Write(append(b, '\n'))
	var a map[string]any
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "mcp error: arguments: " + err.Error()
	}
	res, err := send(2, "tools/call", map[string]any{"name": toolName, "arguments": a})
	if err != nil {
		return "mcp error: " + err.Error()
	}
	var out []string
	if content, ok := res["content"].([]any); ok {
		for _, c := range content {
			if m, ok := c.(map[string]any); ok {
				out = append(out, fmt.Sprint(m["text"]))
			}
		}
	}
	if res["isError"] == true {
		return "mcp error: " + strings.Join(out, " ")
	}
	return "mcp ok: " + strings.Join(out, " ")
}

// agyUsage stands in for `agy usage --json`, which the daemon runs for
// Antigravity's plan windows. FAKE_AGY_USAGE is the weekly share remaining
// (0–1), or "@<file>" to read it from a file at each question; empty or
// not a number exits 1. FAKE_AGY_USAGE_LOG names a file that gets one line
// per question.
func agyUsage() {
	if f := os.Getenv("FAKE_AGY_USAGE_LOG"); f != "" {
		if lf, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintln(lf, "asked")
			lf.Close()
		}
	}
	spec := os.Getenv("FAKE_AGY_USAGE")
	if f, ok := strings.CutPrefix(spec, "@"); ok {
		b, _ := os.ReadFile(f)
		spec = strings.TrimSpace(string(b))
	}
	left, err := strconv.ParseFloat(spec, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake: no usage")
		os.Exit(1)
	}
	reset := time.Now().Add(3 * 24 * time.Hour).UTC().Format(time.RFC3339)
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"conversation_id": "", "status": "SUCCESS",
		"command": map[string]any{"name": "usage", "data": map[string]any{"groups": []any{
			map[string]any{"name": "Gemini Models", "buckets": []any{
				map[string]any{"id": "gemini-weekly", "name": "Weekly Limit Remaining", "window": "weekly",
					"remaining_fraction": left, "reset_time": reset}}}}}}})
}

// appServer stands in for `codex-acp cli app-server`, which the daemon asks
// for Codex' plan windows (account/rateLimits/read). FAKE_CODEX_LIMITS is
// "<5-hour %>,<week %>[,reached]", or "@<file>" to read that from a file at
// each question; empty answers with an error. FAKE_CODEX_LIMITS_BY_ID adds
// a model-specific limit (rateLimitsByLimitId). FAKE_CODEX_RESETS is
// "<5-hour secs>,<week secs>", when the windows reset (default 1 h, 3 d).
// FAKE_CODEX_LIMITS_LOG names a file that gets one line per question.
func appServer() {
	out := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var m msg
		if json.Unmarshal(sc.Bytes(), &m) != nil || len(m.ID) == 0 {
			continue // initialized and other notifications
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": m.ID}
		switch m.Method {
		case "initialize":
			reply["result"] = map[string]any{"userAgent": "fakeagent/1.0.0", "codexHome": os.Getenv("HOME") + "/.codex"}
		case "account/rateLimits/read":
			if f := os.Getenv("FAKE_CODEX_LIMITS_LOG"); f != "" {
				if lf, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
					fmt.Fprintln(lf, "asked")
					lf.Close()
				}
			}
			spec := os.Getenv("FAKE_CODEX_LIMITS")
			if f, ok := strings.CutPrefix(spec, "@"); ok {
				b, _ := os.ReadFile(f)
				spec = strings.TrimSpace(string(b))
			}
			parts := strings.Split(spec, ",")
			five, err1 := strconv.ParseFloat(parts[0], 64)
			week, err2 := 0.0, error(nil)
			if len(parts) > 1 {
				week, err2 = strconv.ParseFloat(parts[1], 64)
			}
			if spec == "" || err1 != nil || err2 != nil {
				reply["error"] = map[string]any{"code": -32603, "message": "fake: no rate limits"}
				break
			}
			var reached any
			if len(parts) > 2 && parts[2] == "reached" {
				reached = "rate_limit_reached"
			}
			now := time.Now().Unix()
			fiveIn, weekIn := int64(3600), int64(3*86400)
			if x := strings.Split(os.Getenv("FAKE_CODEX_RESETS"), ","); len(x) == 2 {
				if v, err := strconv.ParseInt(x[0], 10, 64); err == nil {
					fiveIn = v
				}
				if v, err := strconv.ParseInt(x[1], 10, 64); err == nil {
					weekIn = v
				}
			}
			rl := map[string]any{"limitId": "codex",
				"primary":   map[string]any{"usedPercent": five, "windowDurationMins": 300, "resetsAt": now + fiveIn},
				"secondary": map[string]any{"usedPercent": week, "windowDurationMins": 10080, "resetsAt": now + weekIn},
				"planType":  "plus", "rateLimitReachedType": reached}
			byID := map[string]any{"codex": rl}
			// A model-specific limit: "<limitId>,<limitName>,<5-hour %>,<week %>".
			if x := strings.Split(os.Getenv("FAKE_CODEX_LIMITS_BY_ID"), ","); len(x) == 4 {
				f, _ := strconv.ParseFloat(x[2], 64)
				w, _ := strconv.ParseFloat(x[3], 64)
				byID[x[0]] = map[string]any{"limitId": x[0], "limitName": x[1],
					"primary":   map[string]any{"usedPercent": f, "windowDurationMins": 300, "resetsAt": now + 3600},
					"secondary": map[string]any{"usedPercent": w, "windowDurationMins": 10080, "resetsAt": now + 3*86400}}
			}
			reply["result"] = map[string]any{"rateLimits": rl, "rateLimitsByLimitId": byID}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "method not found"}
		}
		_ = out.Encode(reply)
	}
}
