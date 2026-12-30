// Command m0 is a throwaway spike: it talks ACP to a harness adapter over
// stdio, prints what happens and logs every raw frame to a JSONL file.
//
//	go run ./spike/m0 -cwd /tmp/sk-spike -prompt "Create hello.txt" -approve allow_once
//	go run ./spike/m0 -cwd /tmp/sk-spike -load <sessionId> -prompt "What did you just do?"
//	go run ./spike/m0 -cwd /tmp/sk-spike -resume <sessionId> -prompt "Which word did I ask you to remember?"
//	go run ./spike/m0 -cwd /tmp/sk-spike -caps '{"elicitation":{"form":{}}}' -elicit first -prompt "Ask me which colour the button should be"
//	go run ./spike/m0 -cwd /tmp/sk-spike -cursors -prompts "say one|say two" -fork 1 -forkprompt "What did I say?"
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/acp"
)

func main() {
	var (
		cwd     = flag.String("cwd", "", "working directory for the session (absolute)")
		prompt  = flag.String("prompt", "", "prompt to send (empty: read prompts from stdin)")
		attach  = flag.String("attach", "", "comma-separated files sent with the first prompt: images as image blocks, other files as embedded resource blocks")
		links   = flag.String("link", "", "comma-separated files sent with the first prompt as resource_link blocks: path[#fragment][=name]")
		approve = flag.String("approve", "", "auto-answer permissions: allow_once|allow_always|reject_once|... (empty: ask on stdin)")
		load    = flag.String("load", "", "session id to load instead of creating a new one")
		resume  = flag.String("resume", "", "session id to resume (session/resume, no history replay expected) instead of creating a new one")
		elicit  = flag.String("elicit", "", "answer elicitation/create: first (first option of every choice field) | accept:<content json> | decline | cancel | stdin (empty: refuse with -32601)")
		killAt  = flag.Duration("kill-after", 0, "SIGKILL the harness's process group this long after the first prompt went out, then exit (a harness that dies mid-turn)")
		logPath = flag.String("log", "spike/m0/spike.jsonl", "raw frame log")
		agent   = flag.String("agent", "npx -y @agentclientprotocol/claude-agent-acp@0.113.0", "agent command")
		model   = flag.String("model", "", "model value to set via session/set_config_option")
		mode    = flag.String("mode", "", "mode value to set via session/set_config_option (e.g. default)")
		effort  = flag.String("effort", "", "effort value to set via session/set_config_option")
		midturn = flag.String("midturn", "", "set an option while the turn runs: <configId>=<value>@<delay>, e.g. mode=default@3s")
		mcpCmd  = flag.String("mcp", "", "stdio MCP server as name=/path/to/binary")
		prompts = flag.String("prompts", "", "several prompts separated by |, sent one after another")
		cursors = flag.Bool("cursors", false, "advertise clientCapabilities.session.cursors (cursor_update)")
		fork    = flag.String("fork", "", "after the prompts, session/fork: whole (no cursorId) or n (the n-th announced cursor, 1-based)")
		forkMsg = flag.String("forkprompt", "", "prompt sent to the forked session")
		setMode = flag.String("setmode", "", "mode id to set via session/set_mode")
		opts    = flag.String("opt", "", "other options via session/set_config_option: id=value[,id=value]")
		caps    = flag.String("caps", "", `extra clientCapabilities as a JSON object merged at the top level, e.g. {"plan":{}}`)
		cancelC = flag.Duration("cancelchild", 0, "with -caps '{\"subagents\":{}}': session/cancel for the first child session this long after its subagent_update running")
		linger  = flag.Duration("linger", 0, "keep listening this long after the last turn (child work after the turn)")
	)
	flag.Parse()
	if *cwd == "" {
		fatal("-cwd required")
	}
	abs, _ := filepath.Abs(*cwd)
	_ = os.MkdirAll(abs, 0o755)

	logf, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fatal(err.Error())
	}
	defer logf.Close()
	var logMu sync.Mutex
	logFrame := func(dir string, frame []byte) {
		logMu.Lock()
		defer logMu.Unlock()
		fmt.Fprintf(logf, `{"ts":%d,"dir":%q,"frame":%s}`+"\n", time.Now().UnixMilli(), dir, frame)
	}

	parts := strings.Fields(*agent)
	cmd := exec.Command(parts[0], parts[1:]...)
	cmd.Dir = abs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // npx starts the adapter as a child: kill the group
	cmd.Stderr, _ = os.Create("spike/m0/agent.stderr.log")
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		fatal(err.Error())
	}
	killGroup := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	defer killGroup()

	tr := &acp.StdioTransport{W: stdin, Tap: func(f []byte) { logFrame("out", f) }}
	conn := acp.NewConn(tr, fmt.Sprintf("spike%d", time.Now().Unix()))
	stdinReader := bufio.NewReader(os.Stdin)

	var cursorMu sync.Mutex
	var cursorIDs []string
	var cancelOnce sync.Once
	var updates atomic.Int64 // session/update frames seen, to tell a replay before a load or resume answer
	conn.OnNotification = func(m *acp.Message) {
		if m.Method == acp.MethodSessionUpdate {
			updates.Add(1)
		}
		if m.Method != acp.MethodSessionUpdate {
			fmt.Printf("\n[notify %s] %s\n", m.Method, trunc(string(m.Params), 300))
			return
		}
		var n acp.SessionNotification
		_ = json.Unmarshal(m.Params, &n)
		var u acp.SessionUpdate
		_ = json.Unmarshal(n.Update, &u)
		if u.SessionUpdate == "subagent_update" && *cancelC > 0 {
			var su struct {
				SessionID string `json:"sessionId"`
				State     struct {
					State string `json:"state"`
				} `json:"state"`
			}
			_ = json.Unmarshal(n.Update, &su)
			if su.State.State == "running" {
				cancelOnce.Do(func() {
					go func() {
						time.Sleep(*cancelC)
						fmt.Printf("\n[cancel child %s]\n", su.SessionID)
						_ = conn.Notify(acp.MethodSessionCancel, map[string]any{"sessionId": su.SessionID})
					}()
				})
			}
		}
		switch u.SessionUpdate {
		case "agent_message_chunk":
			fmt.Print(u.ContentText())
		case "agent_thought_chunk":
			// skip
		case "tool_call":
			fmt.Printf("\n[tool_call %s kind=%s status=%s] %s\n", u.ToolCallID, u.Kind, u.Status, u.Title)
		case "tool_call_update":
			fmt.Printf("[tool_update %s status=%s]\n", u.ToolCallID, u.Status)
		case "cursor_update":
			var c struct {
				CursorID string `json:"cursorId"`
			}
			_ = json.Unmarshal(n.Update, &c)
			cursorMu.Lock()
			cursorIDs = append(cursorIDs, c.CursorID)
			fmt.Printf("\n[cursor #%d] %s\n", len(cursorIDs), trunc(string(n.Update), 500))
			cursorMu.Unlock()
		default:
			fmt.Printf("\n[%s] %s\n", u.SessionUpdate, trunc(string(n.Update), 300))
		}
	}
	conn.OnRequest = func(m *acp.Message) bool {
		if m.Method == "elicitation/create" && *elicit != "" {
			fmt.Printf("\n[ELICITATION] %s\n", trunc(string(m.Params), 4000))
			go func() {
				res := elicitAnswer(*elicit, m.Params, stdinReader)
				b, _ := json.Marshal(res)
				fmt.Printf("  -> %s\n", b)
				_ = conn.Respond(m.ID, res)
			}()
			return true
		}
		if m.Method != acp.MethodRequestPermission {
			fmt.Printf("\n[agent request %s] %s\n", m.Method, trunc(string(m.Params), 300))
			return false
		}
		var p acp.RequestPermissionParams
		_ = json.Unmarshal(m.Params, &p)
		fmt.Printf("\n[PERMISSION] tool=%s kind=%s title=%q\n  rawInput=%s\n", p.ToolCall.ToolCallID, p.ToolCall.Kind, p.ToolCall.Title, trunc(string(p.ToolCall.RawInput), 300))
		for _, o := range p.Options {
			fmt.Printf("  option %s kind=%s name=%q\n", o.OptionID, o.Kind, o.Name)
		}
		go func() {
			decision := *approve
			if decision == "" {
				fmt.Print("decision (allow_once/allow_always/reject_once): ")
				line, _ := stdinReader.ReadString('\n')
				decision = strings.TrimSpace(line)
			}
			id := acp.PickOption(p.Options, decision)
			fmt.Printf("  -> %s (%s)\n", decision, id)
			if id == "" {
				_ = conn.Respond(m.ID, acp.Cancelled())
			} else {
				_ = conn.Respond(m.ID, acp.Selected(id))
			}
		}()
		return true
	}
	conn.OnUnmatchedResponse = func(m *acp.Message) {
		fmt.Printf("\n[unmatched response %s]\n", m.IDKey())
	}

	go func() {
		err := acp.ReadFrames(stdout, func(f []byte) {
			logFrame("in", f)
			if err := conn.Feed(f); err != nil {
				fmt.Println("feed:", err)
			}
		})
		fmt.Println("\n[agent stdout closed]", err)
		conn.Close()
	}()

	ctx := context.Background()
	var ini acp.InitializeResult
	clientCaps := map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}
	if *cursors {
		clientCaps["session"] = map[string]any{"cursors": map[string]any{}}
	}
	if *caps != "" {
		var extra map[string]any
		if err := json.Unmarshal([]byte(*caps), &extra); err != nil {
			fatal("-caps: " + err.Error())
		}
		for k, v := range extra {
			clientCaps[k] = v
		}
	}
	if err := conn.Call(ctx, acp.MethodInitialize, map[string]any{
		"protocolVersion":    acp.ProtocolVersion,
		"clientCapabilities": clientCaps,
		"clientInfo":         &acp.Implementation{Name: "sulky-spike", Version: "0"},
	}, &ini); err != nil {
		fatal("initialize: " + err.Error())
	}
	pretty("initialize", ini)

	var sessionID string
	if *resume != "" {
		var sc map[string]json.RawMessage
		_ = json.Unmarshal(ini.AgentCapabilities.SessionCapabilities, &sc)
		if _, ok := sc["resume"]; !ok {
			fmt.Println("agent does NOT advertise sessionCapabilities.resume")
		}
		start, before := time.Now(), updates.Load()
		var res json.RawMessage
		if err := conn.Call(ctx, "session/resume", acp.LoadSessionParams{SessionID: *resume, CWD: abs, MCPServers: []acp.MCPServer{}}, &res); err != nil {
			fatal("session/resume: " + err.Error())
		}
		fmt.Printf("\n[session/resume ok in %s, %d session/update frames before the answer] %s\n", time.Since(start), updates.Load()-before, trunc(string(res), 3000))
		sessionID = *resume
	} else if *load != "" {
		if !ini.AgentCapabilities.LoadSession {
			fmt.Println("agent does NOT advertise loadSession")
		}
		start, before := time.Now(), updates.Load()
		var res json.RawMessage
		if err := conn.Call(ctx, acp.MethodSessionLoad, acp.LoadSessionParams{SessionID: *load, CWD: abs, MCPServers: []acp.MCPServer{}}, &res); err != nil {
			fatal("session/load: " + err.Error())
		}
		fmt.Printf("\n[session/load ok in %s, %d session/update frames before the answer] %s\n", time.Since(start), updates.Load()-before, trunc(string(res), 1500))
		sessionID = *load
	} else {
		var ns acp.NewSessionResult
		servers := []acp.MCPServer{}
		if name, bin, ok := strings.Cut(*mcpCmd, "="); ok {
			servers = append(servers, acp.MCPServer{Name: name, Command: bin, Env: []acp.EnvVariable{{Name: "MCP_LOG", Value: "/tmp/sk-mcp.log"}}})
		}
		if err := conn.Call(ctx, acp.MethodSessionNew, acp.NewSessionParams{CWD: abs, MCPServers: servers}, &ns); err != nil {
			fatal("session/new: " + err.Error())
		}
		pretty("session/new", ns)
		sessionID = ns.SessionID
	}
	fmt.Println("SESSION ID:", sessionID)

	setOption := func(id, value string) {
		var res json.RawMessage
		start := time.Now()
		if err := conn.Call(ctx, acp.MethodSetConfigOption, acp.SetConfigOptionParams{SessionID: sessionID, ConfigID: id, Value: value}, &res); err != nil {
			fmt.Printf("\n[set %s=%s failed after %s] %v\n", id, value, time.Since(start).Round(time.Millisecond), err)
			return
		}
		fmt.Printf("\n[set %s=%s ok after %s] %s\n", id, value, time.Since(start).Round(time.Millisecond), trunc(string(res), 1500))
	}
	for id, v := range map[string]string{"model": *model, "mode": *mode, "effort": *effort} {
		if v != "" {
			setOption(id, v)
		}
	}
	for _, kv := range strings.Split(*opts, ",") {
		if id, v, ok := strings.Cut(kv, "="); ok {
			setOption(id, v)
		}
	}
	if *setMode != "" {
		var res json.RawMessage
		if err := conn.Call(ctx, acp.MethodSetMode, map[string]any{"sessionId": sessionID, "modeId": *setMode}, &res); err != nil {
			fmt.Printf("\n[set_mode %s failed] %v\n", *setMode, err)
		} else {
			fmt.Printf("\n[set_mode %s ok] %s\n", *setMode, trunc(string(res), 500))
		}
	}
	if *midturn != "" {
		spec, delay, _ := strings.Cut(*midturn, "@")
		id, value, _ := strings.Cut(spec, "=")
		d, _ := time.ParseDuration(delay)
		go func() { time.Sleep(d); setOption(id, value) }()
	}

	var killOnce sync.Once
	send := func(text string) {
		var pr acp.PromptResult
		start := time.Now()
		if *killAt > 0 {
			killOnce.Do(func() {
				go func() {
					time.Sleep(*killAt)
					fmt.Printf("\n[SIGKILL the harness after %s; session %s]\n", *killAt, sessionID)
					killGroup()
					time.Sleep(200 * time.Millisecond)
					os.Exit(0)
				}()
			})
		}
		blocks := []any{acp.TextBlock(text)}
		blocks = append(blocks, attachments(*attach, *links)...)
		*attach, *links = "", "" // only with the first prompt
		err := conn.Call(ctx, acp.MethodSessionPrompt, map[string]any{"sessionId": sessionID, "prompt": blocks}, &pr)
		if err != nil {
			var e *acp.Error
			if ok := asErr(err, &e); ok {
				fmt.Printf("\n[prompt error code=%d kind=%q] %s\n", e.Code, e.ErrorKind(), e.Message)
				return
			}
			fmt.Println("\n[prompt error]", err)
			return
		}
		fmt.Printf("\n[turn end: %s after %s]\n", pr.StopReason, time.Since(start).Round(time.Millisecond))
	}

	if *prompts != "" {
		for _, p := range strings.Split(*prompts, "|") {
			send(strings.TrimSpace(p))
		}
	}
	if *fork != "" {
		params := map[string]any{"sessionId": sessionID, "cwd": abs, "mcpServers": []any{}}
		// A fork starts with the harness's defaults, not the source's options:
		// pass them along (needs sessionCapabilities.options).
		var initial []map[string]any
		for _, kv := range [][2]string{{"model", *model}, {"mode", *mode}, {"effort", *effort}} {
			if kv[1] != "" {
				initial = append(initial, map[string]any{"configId": kv[0], "value": kv[1]})
			}
		}
		if len(initial) > 0 {
			params["configOptions"] = initial
		}
		if *fork != "whole" {
			var n int
			fmt.Sscanf(*fork, "%d", &n)
			cursorMu.Lock()
			if n < 1 || n > len(cursorIDs) {
				cursorMu.Unlock()
				fatal(fmt.Sprintf("no cursor #%s (%d announced)", *fork, len(cursorIDs)))
			}
			params["cursorId"] = cursorIDs[n-1]
			cursorMu.Unlock()
		}
		var res json.RawMessage
		start := time.Now()
		if err := conn.Call(ctx, "session/fork", params, &res); err != nil {
			fatal("session/fork: " + err.Error())
		}
		fmt.Printf("\n[session/fork ok in %s] %s\n", time.Since(start).Round(time.Millisecond), trunc(string(res), 1500))
		var fr struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(res, &fr)
		fmt.Println("FORKED SESSION ID:", fr.SessionID)
		sessionID = fr.SessionID
		if *forkMsg != "" {
			send(*forkMsg)
		}
		return
	}
	if *prompts != "" {
		time.Sleep(*linger)
		return
	}
	if *prompt != "" {
		send(*prompt)
		time.Sleep(*linger)
		return
	}
	for {
		fmt.Print("\n> ")
		line, err := stdinReader.ReadString('\n')
		if err != nil {
			return
		}
		if t := strings.TrimSpace(line); t != "" {
			send(t)
		}
	}
}

// elicitAnswer builds the answer to an elicitation/create request as the
// -elicit flag says: first picks the first option of every choice field
// (a multiple choice as a one-element array) and leaves free text out.
func elicitAnswer(how string, params json.RawMessage, in *bufio.Reader) map[string]any {
	if how == "stdin" {
		fmt.Print("answer (first | decline | cancel | accept:<json>): ")
		line, _ := in.ReadString('\n')
		how = strings.TrimSpace(line)
	}
	switch {
	case how == "decline" || how == "cancel":
		return map[string]any{"action": how}
	case strings.HasPrefix(how, "accept:"):
		var content map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(how, "accept:")), &content); err != nil {
			fmt.Println("  accept: not a JSON object:", err)
		}
		return map[string]any{"action": "accept", "content": content}
	}
	type option struct {
		Const any `json:"const"`
	}
	var p struct {
		RequestedSchema struct {
			Properties map[string]struct {
				Type  string   `json:"type"`
				OneOf []option `json:"oneOf"`
				AnyOf []option `json:"anyOf"`
				Enum  []any    `json:"enum"`
				Items struct {
					AnyOf []option `json:"anyOf"`
					OneOf []option `json:"oneOf"`
					Enum  []any    `json:"enum"`
				} `json:"items"`
			} `json:"properties"`
		} `json:"requestedSchema"`
	}
	_ = json.Unmarshal(params, &p)
	first := func(opts []option, enum []any) any {
		if len(opts) > 0 {
			return opts[0].Const
		}
		if len(enum) > 0 {
			return enum[0]
		}
		return nil
	}
	content := map[string]any{}
	for name, f := range p.RequestedSchema.Properties {
		if f.Type == "array" {
			if v := first(append(f.Items.AnyOf, f.Items.OneOf...), f.Items.Enum); v != nil {
				content[name] = []any{v}
			}
			continue
		}
		if v := first(append(f.OneOf, f.AnyOf...), f.Enum); v != nil {
			content[name] = v
		}
	}
	return map[string]any{"action": "accept", "content": content}
}

func asErr(err error, target **acp.Error) bool {
	e, ok := err.(*acp.Error)
	if ok {
		*target = e
	}
	return ok
}

func pretty(label string, v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Printf("== %s ==\n%s\n", label, trunc(string(b), 4000))
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "spike:", msg)
	os.Exit(1)
}

// attachments builds prompt content blocks for files: images as image
// blocks (base64), other files as embedded resources, links as
// resource_link blocks.
func attachments(attach, links string) []any {
	var out []any
	for _, p := range strings.Split(attach, ",") {
		if p == "" {
			continue
		}
		abs, _ := filepath.Abs(p)
		b, err := os.ReadFile(abs)
		if err != nil {
			log.Fatal(err)
		}
		mime := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}[strings.ToLower(filepath.Ext(abs))]
		if mime != "" {
			out = append(out, map[string]any{"type": "image", "mimeType": mime, "data": base64.StdEncoding.EncodeToString(b), "uri": "file://" + abs})
			continue
		}
		out = append(out, map[string]any{"type": "resource", "resource": map[string]any{"uri": "file://" + abs, "mimeType": "text/plain", "text": string(b)}})
	}
	for _, p := range strings.Split(links, ",") {
		if p == "" {
			continue
		}
		// path[?query][#fragment][=name]: query and fragment (such as
		// #L15-L24) go into the uri, a name replaces the base name.
		var name string
		if i := strings.LastIndex(p, "="); i >= 0 {
			p, name = p[:i], p[i+1:]
		}
		p, frag, _ := strings.Cut(p, "#")
		abs, _ := filepath.Abs(p)
		if name == "" {
			name = filepath.Base(abs)
		}
		uri := "file://" + abs
		if frag != "" {
			uri += "#" + frag
		}
		out = append(out, map[string]any{"type": "resource_link", "uri": uri, "name": name})
	}
	return out
}
