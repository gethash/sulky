package attention

import (
	"bytes"
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/acp"
)

// Calls of sulky's own MCP server (`sulky mcp`, internal/agentmcp) are
// worded by the UIs ("Started workspace shop/tax-tests", "Waited for 2
// workspaces"), and a pending wait keeps the workspaces it waits for out
// of the inbox. So the fold reads, for these tools only, what each
// harness reports of a call: its tool, its arguments and the start of its
// answer. Other MCP servers' calls keep only their title.
//
// How the harnesses report an MCP tool call (docs/spikes/claude-code.md,
// spikes/opencode.md, spikes/codex.md, spikes/antigravity.md):
//   - Claude: name and _meta.claudeCode.toolName "mcp__sulky__<tool>",
//     title "sulky: <tool>", rawInput the arguments; the answer as content
//     text (and _meta.claudeCode.toolResponse).
//   - Codex: _meta.is_mcp_tool_call, rawInput {server, tool, arguments},
//     title "sulky: <tool>"; the answer in rawOutput.result.content.
//   - Antigravity: name call_mcp_tool, rawInput {ServerName, ToolName,
//     Arguments}, title "MCP Tool <tool>"; the answer as content text
//     (and rawOutput as a string).
//   - OpenCode 2.4 ("Code Mode"): a tool call "execute" whose
//     rawInput.code calls tools.sulky.<tool>({…}) in JavaScript; when it
//     completes, rawOutput.metadata.toolCalls names {tool: "sulky.<tool>",
//     input}. Older versions name the tool "sulky_<tool>".

// SulkyServer is the name of sulky's own MCP server in a session.
const SulkyServer = "sulky"

// The tools of sulky's MCP server.
const (
	ToolCommit         = "commit"
	ToolPullRequest    = "pull_request"
	ToolPRStatus       = "pr_status"
	ToolHarnesses      = "harnesses"
	ToolStartWorkspace = "start_workspace"
	ToolWorkspaces     = "workspaces"
	ToolSendPrompt     = "send_prompt"
	ToolWait           = "wait"
	ToolReadAnswer     = "read_answer"
	ToolReadTerminal   = "read_terminal"
)

// SulkyTools lists them all (agentmcp's tests check it against the server).
var SulkyTools = []string{ToolCommit, ToolPullRequest, ToolPRStatus, ToolHarnesses, ToolStartWorkspace, ToolWorkspaces,
	ToolSendPrompt, ToolWait, ToolReadAnswer, ToolReadTerminal}

// Bounds of what a SulkyCall keeps: the length of a text argument (a
// prompt, a message) and of the answer, the lines of the answer and the
// workspaces of a wait.
const (
	MaxSulkyText    = 500
	MaxSulkyResult  = 500
	maxResultLines  = 5
	maxSulkyNames   = 50
	maxSulkyCalls   = 64
	maxSulkyCode    = 16 << 10
	maxLiteralDepth = 16
)

// SulkyCall is a call of one of sulky's own MCP tools, from whichever
// harness: the tool, what the agent passed and the start of the answer.
type SulkyCall struct {
	// Tool is the tool's name in sulky's server (SulkyTools): wait,
	// start_workspace, send_prompt, …
	Tool string `json:"tool"`
	// Input is what the agent passed, as far as sulky's tools take it;
	// nil while the harness has not said (or said it in a form sulky
	// cannot read, such as a variable in OpenCode's code).
	Input *SulkyInput `json:"input,omitempty"`
	// Result is the start of the tool's answer once the call completed or
	// failed (the error then): its first paragraph, at most 5 lines and
	// MaxSulkyResult bytes.
	Result string `json:"result,omitempty"`
	// More are the further calls of sulky's tools the same tool call
	// made, in order, each with its tool and input (no result of its
	// own): OpenCode's Code Mode runs several from one piece of code.
	More []SulkyCall `json:"more,omitempty"`
}

// maxMoreCalls bounds SulkyCall.More.
const maxMoreCalls = 8

// SulkyInput is the arguments of a call of sulky's tools; each tool uses
// some of them. Texts are cut to MaxSulkyText bytes.
type SulkyInput struct {
	// start_workspace: the first prompt and the agent it goes to; Name
	// also read_terminal's terminal.
	Prompt  string `json:"prompt,omitempty"`
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Name    string `json:"name,omitempty"`
	Base    string `json:"base,omitempty"`
	Stop    string `json:"stop,omitempty"`
	// send_prompt, read_answer: the workspace (as the agent names it:
	// project/name or name); send_prompt's Text.
	Workspace string `json:"workspace,omitempty"`
	Text      string `json:"text,omitempty"`
	// wait: the workspaces it waits for (none: every one the planner
	// started) and its timeout in seconds (0: the default).
	Workspaces []string `json:"workspaces,omitempty"`
	TimeoutS   int      `json:"timeout_s,omitempty"`
	// commit: the message; pull_request: title, description, draft.
	Message string `json:"message,omitempty"`
	Title   string `json:"title,omitempty"`
	Body    string `json:"body,omitempty"`
	Draft   bool   `json:"draft,omitempty"`
}

// WaitCover is what a pending call of sulky's wait waits for: every
// workspace the planner started (All), or those named.
type WaitCover struct {
	All        bool
	Workspaces []string
}

// Covers reports whether the wait waits for the workspace ref
// (project/name). A name matches as wait matches it: the whole ref, or
// its name after the project.
func (w WaitCover) Covers(ref string) bool {
	if w.All {
		return true
	}
	return slices.ContainsFunc(w.Workspaces, func(r string) bool {
		r = strings.TrimSpace(r)
		return r != "" && (ref == r || strings.HasSuffix(ref, "/"+r))
	})
}

// sulkyTool reports whether name is one of sulky's tools.
func sulkyTool(name string) bool { return slices.Contains(SulkyTools, name) }

// sulkyToolNamed reads a harness's name of an MCP tool: Claude's
// mcp__sulky__<tool>, OpenCode's sulky_<tool>, the neutral sulky.<tool>.
func sulkyToolNamed(name string) (string, bool) {
	for _, p := range []string{"mcp__" + SulkyServer + "__", SulkyServer + "_", SulkyServer + "."} {
		if t, ok := strings.CutPrefix(name, p); ok && sulkyTool(t) {
			return t, true
		}
	}
	return "", false
}

// sulkyCallOf tells whether a tool call frame is a call of sulky's own
// tools, which tool, and the input the frame names (nil: none); more are
// the further calls of sulky's tools the frame names (OpenCode).
func sulkyCallOf(u *acp.SessionUpdate) (string, *SulkyInput, []SulkyCall, bool) {
	var meta struct {
		Claude struct {
			ToolName string `json:"toolName"`
		} `json:"claudeCode"`
	}
	_ = json.Unmarshal(u.Meta, &meta)
	for _, n := range []string{u.Name, meta.Claude.ToolName} {
		if t, ok := sulkyToolNamed(n); ok {
			return t, inputOf(u.RawInput), nil, true
		}
	}
	if server, tool, _, ok := (acp.ToolCallInfo{Name: u.Name, RawInput: u.RawInput, Meta: u.Meta}).MCPTool(); ok {
		if server != SulkyServer || !sulkyTool(tool) {
			return "", nil, nil, false
		}
		return tool, mcpArgs(u.RawInput), nil, true
	}
	if t, in, more, ok := openCodeCall(u); ok {
		return t, in, more, true
	}
	// Claude and Codex title a call "<server>: <tool>".
	if server, tool, ok := strings.Cut(u.Title, ": "); ok && server == SulkyServer && sulkyTool(tool) {
		if in := mcpArgs(u.RawInput); in != nil {
			return tool, in, nil, true
		}
		return tool, inputOf(u.RawInput), nil, true
	}
	return "", nil, nil, false
}

// mcpArgs reads the arguments of an input that names server and tool:
// Codex' {server, tool, arguments} or Antigravity's {ServerName, ToolName,
// Arguments}; nil when it is of neither form.
func mcpArgs(raw json.RawMessage) *SulkyInput {
	var in struct {
		Server     string          `json:"server"`
		Tool       string          `json:"tool"`
		ServerName string          `json:"ServerName"`
		ToolName   string          `json:"ToolName"`
		Arguments  json.RawMessage `json:"arguments"` // also Arguments: field names match without case
	}
	if json.Unmarshal(raw, &in) != nil || cmp.Or(in.Server, in.ServerName) == "" || cmp.Or(in.Tool, in.ToolName) == "" {
		return nil
	}
	if len(in.Arguments) == 0 || string(in.Arguments) == "null" {
		return &SulkyInput{}
	}
	return inputOf(in.Arguments)
}

// openCodeCall reads OpenCode's Code Mode: the tools the completed call
// ran (rawOutput.metadata.toolCalls), else the calls of
// tools.sulky.<tool>(…) in its code, in order: the first as tool and
// input, the others as more. A call whose arguments are not plain
// literals has no input.
func openCodeCall(u *acp.SessionUpdate) (string, *SulkyInput, []SulkyCall, bool) {
	var calls []SulkyCall
	add := func(tool string, in *SulkyInput) {
		if len(calls) <= maxMoreCalls {
			calls = append(calls, SulkyCall{Tool: tool, Input: in})
		}
	}
	var out struct {
		Metadata struct {
			ToolCalls []struct {
				Tool  string          `json:"tool"`
				Input json.RawMessage `json:"input"`
			} `json:"toolCalls"`
		} `json:"metadata"`
	}
	if len(u.RawOutput) > 0 && mayHold(u.RawOutput, SulkyServer) && json.Unmarshal(u.RawOutput, &out) == nil {
		for _, c := range out.Metadata.ToolCalls {
			if t, ok := sulkyToolNamed(c.Tool); ok {
				in := &SulkyInput{}
				if len(c.Input) > 0 {
					in = inputOf(c.Input)
				}
				add(t, in)
			}
		}
	}
	if len(calls) == 0 {
		var in struct {
			Code string `json:"code"`
		}
		if len(u.RawInput) == 0 || json.Unmarshal(u.RawInput, &in) != nil || in.Code == "" {
			return "", nil, nil, false
		}
		code := in.Code
		if len(code) > maxSulkyCode {
			code = code[:maxSulkyCode]
		}
		for _, m := range codeCall.FindAllStringSubmatchIndex(code, -1) {
			tool := code[m[2]:m[3]]
			if !sulkyTool(tool) {
				continue
			}
			var in *SulkyInput
			if args, ok := jsArgs(code[m[1]:]); ok {
				in = inputOf(args)
			}
			add(tool, in)
		}
	}
	if len(calls) == 0 {
		return "", nil, nil, false
	}
	return calls[0].Tool, calls[0].Input, slices.Clip(calls[1:]), true
}

// mayHold reports whether a JSON text can hold s (plain letters) in one of
// its strings: s is in it as it stands, or a \u escape could spell it.
// Every command's last frame carries its output, often megabytes, which a
// decode reads whole before it finds no call of sulky's in it.
func mayHold(raw json.RawMessage, s string) bool {
	return bytes.Contains(raw, []byte(s)) || bytes.Contains(raw, []byte(`\u`))
}

// codeCall finds tools.sulky.<tool>( in OpenCode's code.
var codeCall = regexp.MustCompile(`\btools\s*\.\s*` + SulkyServer + `\s*\.\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(`)

// CodeModeTool is the name of OpenCode's Code Mode wrapper: the tool call
// (and the permission request) of an MCP tool call, its code in
// rawInput.code (docs/spikes/opencode.md).
const CodeModeTool = "execute"

// codeTool finds tools.<server>.<tool>( in OpenCode's code, codeTools any
// mention of tools.
var (
	codeTool  = regexp.MustCompile(`\btools\s*\.\s*([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)
	codeTools = regexp.MustCompile(`\btools\b`)
)

// CodeModeTools reads which MCP tools a tool call of OpenCode's Code
// Mode calls (name or title execute, rawInput.code): each as
// <server>.<tool> once, in the order the code calls them. complete is
// false when the code may reach a tool the list misses (tools named
// other than in a plain call, or code too long to read whole); then no
// tool rule may decide on the list.
func CodeModeTools(tc acp.ToolCallInfo) (tools []string, complete bool) {
	if tc.Name != CodeModeTool && (tc.Name != "" || tc.Title != CodeModeTool) {
		return nil, false
	}
	var in struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(tc.RawInput, &in) != nil || in.Code == "" {
		return nil, false
	}
	code := in.Code
	if len(code) > maxSulkyCode {
		code = code[:maxSulkyCode]
	}
	calls := codeTool.FindAllStringSubmatch(code, -1)
	for _, m := range calls {
		if t := m[1] + "." + m[2]; !slices.Contains(tools, t) {
			tools = append(tools, t)
		}
	}
	return tools, len(in.Code) <= maxSulkyCode && len(calls) == len(codeTools.FindAllStringIndex(code, -1))
}

// inputOf reads the arguments of a call of sulky's tools from a JSON
// object, tolerant of how a model wrote them (a number as a string, one
// workspace as a string instead of a list); nil when it is no object.
func inputOf(raw json.RawMessage) *SulkyInput {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil
	}
	str := func(k string) string {
		var s string
		if json.Unmarshal(m[k], &s) == nil {
			return cutBytes(strings.TrimSpace(s), MaxSulkyText)
		}
		var n json.Number
		if json.Unmarshal(m[k], &n) == nil {
			return n.String()
		}
		return ""
	}
	in := &SulkyInput{Prompt: str("prompt"), Harness: str("harness"), Model: str("model"), Effort: str("effort"), Name: str("name"),
		Base: str("base"), Stop: str("stop"), Workspace: str("workspace"), Text: str("text"), Message: str("message"), Title: str("title"), Body: str("body")}
	var list []json.RawMessage
	if json.Unmarshal(m["workspaces"], &list) == nil {
		for _, x := range list {
			var s string
			if json.Unmarshal(x, &s) == nil && strings.TrimSpace(s) != "" && len(in.Workspaces) < maxSulkyNames {
				in.Workspaces = append(in.Workspaces, cutBytes(strings.TrimSpace(s), MaxSulkyText))
			}
		}
	} else if s := str("workspaces"); s != "" {
		in.Workspaces = []string{s}
	}
	if t, err := strconv.ParseFloat(str("timeout_s"), 64); err == nil && t > 0 && t < 1e6 {
		in.TimeoutS = int(t)
	}
	var draft bool
	if json.Unmarshal(m["draft"], &draft) == nil {
		in.Draft = draft
	} else {
		in.Draft = str("draft") == "true"
	}
	return in
}

// sulkyResult is the start of the answer a completed or failed call of
// sulky's tools carries: content text (Claude, OpenCode), Codex' MCP
// result or error, Claude's toolResponse, or a plain rawOutput.
func sulkyResult(u *acp.SessionUpdate) (string, bool) {
	if t, ok := contentText(u.Content); ok {
		return summarizeResult(t), true
	}
	var codex struct {
		Result *struct {
			Content json.RawMessage `json:"content"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if len(u.RawOutput) > 0 && json.Unmarshal(u.RawOutput, &codex) == nil {
		if codex.Result != nil {
			if t, ok := textBlocks(codex.Result.Content); ok {
				return summarizeResult(t), true
			}
		}
		var e struct {
			Message string `json:"message"`
		}
		var s string
		switch {
		case json.Unmarshal(codex.Error, &s) == nil && s != "":
			return summarizeResult(s), true
		case json.Unmarshal(codex.Error, &e) == nil && e.Message != "":
			return summarizeResult(e.Message), true
		}
	}
	var meta struct {
		Claude struct {
			ToolResponse json.RawMessage `json:"toolResponse"`
		} `json:"claudeCode"`
	}
	if json.Unmarshal(u.Meta, &meta) == nil {
		if t, ok := textBlocks(meta.Claude.ToolResponse); ok {
			return summarizeResult(t), true
		}
	}
	if t, ok := textBlocks(u.RawOutput); ok {
		return summarizeResult(t), true
	}
	if t, ok := rawOutputText(u.RawOutput); ok {
		return summarizeResult(t), true
	}
	return "", false
}

// textBlocks joins the text of MCP content blocks ([{type: text, text}]).
func textBlocks(raw json.RawMessage) (string, bool) {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &blocks) != nil {
		return "", false
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// summarizeResult keeps the first paragraph of an answer, at most
// maxResultLines lines and MaxSulkyResult bytes.
func summarizeResult(t string) string {
	t = strings.TrimSpace(strings.ReplaceAll(t, "\r\n", "\n"))
	if i := strings.Index(t, "\n\n"); i >= 0 {
		t = t[:i]
	}
	if ls := strings.Split(t, "\n"); len(ls) > maxResultLines {
		t = strings.Join(ls[:maxResultLines], "\n") + "\n…"
	}
	return cutBytes(t, MaxSulkyResult)
}

// noteSulky follows the calls of sulky's own tools: Result.Sulky says
// what is known of the call a frame is about, and the open ones stay until
// they complete or fail, or their run ends (a call of wait waits for
// workspaces then).
func (s *State) noteSulky(u *acp.SessionUpdate, r *Result) {
	if u.ToolCallID == "" {
		return
	}
	c, open := s.sulky[u.ToolCallID]
	tool, in, more, ok := sulkyCallOf(u)
	switch {
	case !open && !ok:
		return
	case !open:
		c = &SulkyCall{Tool: tool, More: more}
	case ok:
		c.Tool = tool
		if len(more) > 0 || len(c.More) == 0 {
			c.More = more
		}
	default:
		// a later frame of the call that does not name the tool again
		// (Claude fills rawInput as it streams)
		in = laterInput(u.RawInput)
	}
	if in != nil {
		c.Input = in
	}
	done := u.Status == "completed" || u.Status == "failed"
	if done {
		if t, ok := sulkyResult(u); ok {
			c.Result = t
		}
		if u.Status == "completed" {
			s.noteWaited(c)
		}
		delete(s.sulky, u.ToolCallID)
	} else if !open {
		if len(s.sulky) >= maxSulkyCalls {
			clear(s.sulky) // calls nobody finished
		}
		s.sulky[u.ToolCallID] = c
	}
	x := *c
	r.Sulky = &x
}

// laterInput reads the input a later frame of a known call carries: the
// arguments as an object, or the arguments in Codex' or Antigravity's
// input (mcpArgs); nil for none, or for OpenCode's code that names no
// call of sulky's.
func laterInput(raw json.RawMessage) *SulkyInput {
	if in := mcpArgs(raw); in != nil {
		return in
	}
	var code struct {
		Code *string `json:"code"`
	}
	if json.Unmarshal(raw, &code) == nil && code.Code != nil {
		return nil
	}
	return inputOf(raw)
}

// noteWaited keeps what a completed call of sulky's wait waited for, for
// the rest of the turn.
func (s *State) noteWaited(c *SulkyCall) {
	add := func(in *SulkyInput) {
		w := WaitCover{All: len(in.Workspaces) == 0, Workspaces: slices.Clone(in.Workspaces)}
		if len(s.waited) >= maxSulkyCalls || slices.ContainsFunc(s.waited, func(x WaitCover) bool {
			return x.All == w.All && slices.Equal(x.Workspaces, w.Workspaces)
		}) {
			return
		}
		s.waited = append(s.waited, w)
	}
	if c.Tool == ToolWait && c.Input != nil {
		add(c.Input)
	}
	for _, m := range c.More {
		if m.Tool == ToolWait && m.Input != nil {
			add(m.Input)
		}
	}
}

// dropSulky forgets the open calls of sulky's tools and what the turn's
// waits waited for: their run or process ended.
func (s *State) dropSulky() {
	clear(s.sulky)
	s.waited = nil
}

// Waits returns what the agent's calls of sulky's wait in the running turn
// wait for: the pending ones in the order of their tool call ids, then
// those that completed in this turn (the agent answers what they returned
// for after the call); none outside a run or once its process ended. A
// call whose input sulky cannot read waits for nothing it knows.
func (s *State) Waits() []WaitCover {
	if s.Ended || !s.Busy() || len(s.sulky)+len(s.waited) == 0 {
		return nil
	}
	ids := make([]string, 0, len(s.sulky))
	var moreIDs []string
	for id, c := range s.sulky {
		if c.Tool == ToolWait && c.Input != nil {
			ids = append(ids, id)
		}
		if len(c.More) > 0 {
			moreIDs = append(moreIDs, id)
		}
	}
	sort.Strings(ids)
	sort.Strings(moreIDs)
	var out []WaitCover
	for _, id := range ids {
		in := s.sulky[id].Input
		out = append(out, WaitCover{All: len(in.Workspaces) == 0, Workspaces: slices.Clone(in.Workspaces)})
	}
	// The further waits of one call (OpenCode's code: several waits, or a
	// wait after another tool), in the order of their calls.
	for _, id := range moreIDs {
		for _, m := range s.sulky[id].More {
			if m.Tool == ToolWait && m.Input != nil {
				out = append(out, WaitCover{All: len(m.Input.Workspaces) == 0, Workspaces: slices.Clone(m.Input.Workspaces)})
			}
		}
	}
	for _, w := range s.waited {
		out = append(out, WaitCover{All: w.All, Workspaces: slices.Clone(w.Workspaces)})
	}
	return out
}

// waitKey says what the open waits cover, to see whether a frame changed it.
func (s *State) waitKey() string {
	var b strings.Builder
	for _, w := range s.Waits() {
		b.WriteString(strconv.FormatBool(w.All))
		for _, n := range w.Workspaces {
			b.WriteString("\x00" + n)
		}
		b.WriteString("\x01")
	}
	return b.String()
}

// jsArgs reads the first argument of a JavaScript call, the text after
// its "(", when it is a literal (an object of strings, numbers, booleans,
// lists): as JSON, "{}" for none.
func jsArgs(s string) (json.RawMessage, bool) {
	p := &jsParser{s: s}
	p.space()
	if p.peek() == ')' {
		return json.RawMessage("{}"), true
	}
	v, ok := p.value(0)
	if !ok {
		return nil, false
	}
	p.space()
	if c := p.peek(); c != ')' && c != ',' {
		return nil, false
	}
	return v, true
}

// jsParser reads JavaScript literals as JSON.
type jsParser struct {
	s string
	i int
}

func (p *jsParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *jsParser) space() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *jsParser) value(depth int) (json.RawMessage, bool) {
	if depth > maxLiteralDepth {
		return nil, false
	}
	p.space()
	switch c := p.peek(); {
	case c == '{':
		return p.object(depth)
	case c == '[':
		return p.list(depth)
	case c == '"' || c == '\'' || c == '`':
		s, ok := p.str()
		if !ok {
			return nil, false
		}
		b, _ := json.Marshal(s)
		return b, true
	case c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9'):
		start := p.i
		for p.i < len(p.s) && strings.IndexByte("+-.eE0123456789", p.s[p.i]) >= 0 {
			p.i++
		}
		f, err := strconv.ParseFloat(p.s[start:p.i], 64)
		if err != nil {
			return nil, false
		}
		b, err := json.Marshal(f)
		return b, err == nil
	}
	switch w := p.ident(); w {
	case "true", "false", "null":
		return json.RawMessage(w), true
	case "undefined":
		return json.RawMessage("null"), true
	}
	return nil, false
}

func (p *jsParser) ident() string {
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (p.i > start && c >= '0' && c <= '9') {
			p.i++
			continue
		}
		break
	}
	return p.s[start:p.i]
}

func (p *jsParser) object(depth int) (json.RawMessage, bool) {
	p.i++ // {
	var b strings.Builder
	b.WriteByte('{')
	for n := 0; ; n++ {
		p.space()
		if p.peek() == '}' {
			p.i++
			break
		}
		var key string
		switch c := p.peek(); c {
		case '"', '\'', '`':
			k, ok := p.str()
			if !ok {
				return nil, false
			}
			key = k
		default:
			if key = p.ident(); key == "" {
				return nil, false
			}
		}
		p.space()
		if p.peek() != ':' {
			return nil, false // a shorthand {names} names a variable
		}
		p.i++
		v, ok := p.value(depth + 1)
		if !ok {
			return nil, false
		}
		if n > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
		p.space()
		switch p.peek() {
		case ',':
			p.i++
		case '}':
		default:
			return nil, false
		}
	}
	b.WriteByte('}')
	return json.RawMessage(b.String()), true
}

func (p *jsParser) list(depth int) (json.RawMessage, bool) {
	p.i++ // [
	var b strings.Builder
	b.WriteByte('[')
	for n := 0; ; n++ {
		p.space()
		if p.peek() == ']' {
			p.i++
			break
		}
		v, ok := p.value(depth + 1)
		if !ok {
			return nil, false
		}
		if n > 0 {
			b.WriteByte(',')
		}
		b.Write(v)
		p.space()
		switch p.peek() {
		case ',':
			p.i++
		case ']':
		default:
			return nil, false
		}
	}
	b.WriteByte(']')
	return json.RawMessage(b.String()), true
}

// str reads a quoted string: "…", '…' or a template `…` without ${}.
func (p *jsParser) str() (string, bool) {
	q := p.s[p.i]
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == q:
			p.i++
			return b.String(), true
		case q == '`' && c == '$' && p.i+1 < len(p.s) && p.s[p.i+1] == '{':
			return "", false // a template that computes its text
		case c == '\n' && q != '`':
			return "", false
		case c == '\\' && p.i+1 < len(p.s):
			p.i++
			e := p.s[p.i]
			switch e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'u':
				if p.i+4 < len(p.s) {
					if n, err := strconv.ParseUint(p.s[p.i+1:p.i+5], 16, 32); err == nil {
						b.WriteRune(rune(n))
						p.i += 4
						break
					}
				}
				return "", false
			default:
				b.WriteByte(e)
			}
			p.i++
		default:
			_, size := utf8.DecodeRuneInString(p.s[p.i:])
			b.WriteString(p.s[p.i : p.i+size])
			p.i += size
		}
	}
	return "", false
}
