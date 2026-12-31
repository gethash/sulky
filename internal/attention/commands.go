package attention

import (
	"bytes"
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/eventlog"
)

// cmdCall is what the frames of one execute call say about the command it
// ran, kept by CommandFacts. Everything in it comes from the call's frames
// and the approval answer in the log, so a rebuilt fold reads the same.
type cmdCall struct {
	command string
	// cwd is a directory the harness names for the call (Codex, OpenCode),
	// cd the one of a leading `cd <dir> &&` of the first command seen
	// (Claude, Antigravity: they name none); cwd wins.
	cwd, cd string
	exit    *int
	// cmdTS is the first frame that carried the command (Claude streams the
	// arguments after the call's first frame), start the second in_progress
	// frame of Antigravity (the first one precedes the approval), ended
	// the frame that completed or failed the call.
	cmdTS, start, ended int64
	// agy: the command came as CommandLine; pending: a pending frame was seen.
	agy, pending bool
}

// CommandFacts is what the frames of a session say about the commands its
// execute calls ran: the command, its folder, exit status and times (the
// fields of Entry from Command on). The transcript builder and the live
// fold each feed one the same envelopes and results, so a transcript and
// the live events of a session agree, and a session reclaimed after a
// restart rebuilds it by replaying its log.
type CommandFacts struct {
	cmds map[string]*cmdCall
	// root is the session's working directory a command's folder is worded
	// against, kinds the tool kind of each call (updates rarely repeat it),
	// askedFor the call of each open permission request and answered when
	// its request was answered, by call.
	root     string
	kinds    map[string]string
	askedFor map[string]string
	answered map[string]int64
}

// CommandInfo is what is known of one command call (see Entry.Command).
type CommandInfo struct {
	Command   string
	Cwd       string
	ExitCode  *int
	StartedTS int64
	EndedTS   int64
}

func NewCommandFacts() *CommandFacts {
	return &CommandFacts{cmds: map[string]*cmdCall{}, kinds: map[string]string{}, askedFor: map[string]string{}, answered: map[string]int64{}}
}

// Add takes in one envelope and the result of folding it, and returns the
// calls whose facts it may have changed (see Info). Feed it every envelope
// in log order.
func (f *CommandFacts) Add(e eventlog.Envelope, r Result) []string {
	fr := FrameOf(e, r)
	f.noteRoot(e, fr)
	if r.ToolCallID != "" && r.ToolKind != "" {
		f.kinds[r.ToolCallID] = r.ToolKind
	}
	switch r.Index.Kind {
	case KindToolCall, KindToolUpdate:
		if f.noteCommand(e, fr, r) {
			return []string{r.ToolCallID}
		}
	case KindPermission:
		f.notePermission(r)
	case KindDecision:
		return f.noteAnswer(e, r)
	}
	return nil
}

// Info returns what is known of a command call, false for a call that is
// no command (not an execute call, an MCP call).
func (f *CommandFacts) Info(id string) (CommandInfo, bool) {
	c := f.cmds[id]
	if c == nil {
		return CommandInfo{}, false
	}
	started := max(c.cmdTS, c.start, f.answered[id])
	if c.ended > 0 && started > c.ended {
		started = c.ended // refused: it never ran
	}
	return CommandInfo{Command: c.command, Cwd: f.relativeDir(cmp.Or(c.cwd, c.cd)), ExitCode: c.exit, StartedTS: started, EndedTS: c.ended}, true
}

// noteRoot reads the working directory of the session a request of sulky's
// opens (session/new, load, fork): a command's folder is worded against it.
func (f *CommandFacts) noteRoot(e eventlog.Envelope, fr *Frame) {
	if e.Dir != eventlog.DirOut || !bytes.Contains(e.Frame, []byte(`"cwd"`)) {
		return
	}
	m, err := fr.Message()
	if err != nil {
		return
	}
	switch m.Method {
	case acp.MethodSessionNew, acp.MethodSessionLoad, acp.MethodSessionResume, acp.MethodSessionFork:
		var p struct {
			CWD string `json:"cwd"`
		}
		if json.Unmarshal(m.Params, &p) == nil && p.CWD != "" {
			f.root = filepath.Clean(p.CWD)
		}
	}
}

// noteCommand takes the command facts a tool call frame carries into the
// call's record, and reports whether the call is a command. Only execute
// calls with a command count; MCP calls (also kind execute in Codex) do not.
func (f *CommandFacts) noteCommand(e eventlog.Envelope, fr *Frame, r Result) bool {
	id := r.ToolCallID
	if id == "" || f.kinds[id] != "execute" {
		return false
	}
	u, ok := fr.Update()
	if !ok || (u.SessionUpdate != "tool_call" && u.SessionUpdate != "tool_call_update") {
		return false
	}
	in, hasCommand := commandInput(u)
	c := f.cmds[id]
	if c == nil {
		if !hasCommand {
			return false
		}
		if _, _, _, mcp := (acp.ToolCallInfo{Name: u.Name, RawInput: u.RawInput, Meta: u.Meta}).MCPTool(); mcp {
			return false
		}
		c = &cmdCall{}
		f.cmds[id] = c
	}
	if u.Status == "pending" {
		c.pending = true
	}
	if hasCommand {
		c.agy = c.agy || in.agy
		if c.cmdTS == 0 {
			c.cmdTS = e.TS
		}
		command := in.command
		if in.cwd == "" {
			if dir, rest, ok := splitCd(command); ok {
				command = rest
				c.cd = cmp.Or(c.cd, dir)
			}
		}
		c.command = cutText(command)
		c.cwd = cmp.Or(in.cwd, c.cwd)
	}
	if c.agy && u.Status == "in_progress" && c.pending && c.start == 0 {
		c.start = e.TS
	}
	if exit, final := exitOf(u); final {
		// A later final frame without a status (Codex can send its exit
		// before the completing update) keeps the one already read.
		c.ended, c.exit = e.TS, cmp.Or(exit, c.exit)
	}
	return true
}

// relativeDir words a command's folder against the session's: empty for
// the session's own, relative to it when inside, else as given.
func (f *CommandFacts) relativeDir(dir string) string {
	if dir == "" {
		return ""
	}
	if !filepath.IsAbs(dir) {
		if strings.HasPrefix(dir, "~") {
			return dir
		}
		if dir = filepath.Clean(dir); dir == "." {
			return ""
		}
		return dir
	}
	dir = filepath.Clean(dir)
	if f.root == "" {
		return dir
	}
	rel, err := filepath.Rel(f.root, dir)
	switch {
	case err != nil || rel == ".." || strings.HasPrefix(rel, "../"):
		return dir
	case rel == ".":
		return ""
	}
	return rel
}

// notePermission remembers which call a permission request is about, so
// its answer can move the call's start.
func (f *CommandFacts) notePermission(r Result) {
	if r.Opened != nil && r.ToolCallID != "" {
		f.askedFor[r.Opened.ID] = r.ToolCallID
	}
}

// noteAnswer takes the time a permission request was answered as the time
// its call began to run, and returns the calls it moved.
func (f *CommandFacts) noteAnswer(e eventlog.Envelope, r Result) []string {
	var moved []string
	for approval := range r.Closed {
		if call, ok := f.askedFor[approval]; ok {
			delete(f.askedFor, approval)
			f.answered[call] = e.TS
			moved = append(moved, call)
		}
	}
	return moved
}

// commandIn is the command a tool call frame's rawInput names.
type commandIn struct {
	command string
	cwd     string // the harness's own, absolute or not
	agy     bool
}

// commandInput reads a command from a frame's rawInput: Claude, Codex and
// OpenCode `command` (Codex also as an argv array, and wrapped in a shell:
// `/bin/zsh -lc "<script>"`), Antigravity `CommandLine`; with `cwd` where
// the harness names one.
func commandInput(u acp.SessionUpdate) (commandIn, bool) {
	var raw struct {
		Command     json.RawMessage `json:"command"`
		CommandLine string          `json:"CommandLine"`
		CWD         string          `json:"cwd"`
	}
	if len(u.RawInput) == 0 || json.Unmarshal(u.RawInput, &raw) != nil {
		return commandIn{}, false
	}
	var meta struct {
		Info *struct {
			CWD string `json:"cwd"`
		} `json:"terminal_info"`
	}
	_ = json.Unmarshal(u.Meta, &meta)
	codex := u.Name == "exec_command" || meta.Info != nil
	in := commandIn{cwd: raw.CWD}
	if meta.Info != nil && in.cwd == "" {
		in.cwd = meta.Info.CWD
	}
	var argv []string
	switch {
	case raw.CommandLine != "":
		in.command, in.agy = raw.CommandLine, true
	case json.Unmarshal(raw.Command, &in.command) == nil && in.command != "":
		if codex {
			if words := shellWords(in.command); len(words) == 3 && shellScript(words[0], words[1]) {
				in.command = words[2]
			}
		}
	case json.Unmarshal(raw.Command, &argv) == nil && len(argv) > 0:
		if len(argv) == 3 && shellScript(argv[0], argv[1]) {
			in.command = argv[2]
		} else {
			quoted := make([]string, len(argv))
			for i, a := range argv {
				quoted[i] = quoteWord(a)
			}
			in.command = strings.Join(quoted, " ")
		}
	default:
		return commandIn{}, false
	}
	return in, strings.TrimSpace(in.command) != ""
}

// shellScript: a shell and its -c flag (-c, -lc, -ic …), whose next word is
// the script.
func shellScript(shell, flag string) bool {
	switch filepath.Base(shell) {
	case "sh", "bash", "zsh":
	default:
		return false
	}
	return len(flag) >= 2 && flag[0] == '-' && strings.HasSuffix(flag, "c") &&
		!strings.ContainsFunc(flag[1:], func(r rune) bool { return r < 'a' || r > 'z' })
}

// shellWords splits s into words as a POSIX shell would for quotes and
// backslashes (no expansion); nil when a quote is left open.
func shellWords(s string) []string {
	var words []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil
			}
			cur.WriteString(s[i+1 : i+1+j])
			i += j + 1
			in = true
		case ch == '"':
			in = true
			for i++; ; i++ {
				if i >= len(s) {
					return nil
				}
				if s[i] == '"' {
					break
				}
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`\n", s[i+1]) >= 0 {
					i++
				}
				cur.WriteByte(s[i])
			}
		case ch == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			in = true
		case ch == ' ' || ch == '\t' || ch == '\n':
			if in {
				words, in = append(words, cur.String()), false
				cur.Reset()
			}
		default:
			cur.WriteByte(ch)
			in = true
		}
	}
	if in {
		words = append(words, cur.String())
	}
	return words
}

// quoteWord quotes an argv word so that a shell reads it back as one word.
func quoteWord(a string) string {
	plain := a != "" && !strings.ContainsFunc(a, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:,@%+", r))
	})
	if plain {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

// cdPrefix is a command's leading `cd <dir> &&`, the dir bare or quoted.
var cdPrefix = regexp.MustCompile(`^cd\s+(?:"([^"]+)"|'([^']+)'|([^\s;&|"']+))\s*&&\s*`)

// splitCd takes a leading `cd <dir> &&` off a command.
func splitCd(command string) (dir, rest string, ok bool) {
	m := cdPrefix.FindStringSubmatch(command)
	if m == nil || len(command) == len(m[0]) {
		return "", command, false
	}
	return cmp.Or(m[1], m[2], m[3]), command[len(m[0]):], true
}

// exitFirstLine is the first line of the output of a failed Claude Bash
// call that did run.
var exitFirstLine = regexp.MustCompile(`^Exit code (-?\d+)(?:\n|$)`)

// exitOf reads how a call ended: final says the frame completes or fails
// the call (or carries Codex' exit), exit the command's status where the
// frame has one:
//   - Claude: the first line of a failed call's rawOutput ("Exit code N");
//     a completed one names none.
//   - Codex: _meta.terminal_exit.exit_code.
//   - OpenCode: rawOutput.metadata.exit, none while metadata.status is
//     running (moved to the background).
//   - Antigravity: rawOutput.exit_code.
func exitOf(u acp.SessionUpdate) (exit *int, final bool) {
	var meta struct {
		Exit *struct {
			Code *int `json:"exit_code"`
		} `json:"terminal_exit"`
	}
	_ = json.Unmarshal(u.Meta, &meta)
	final = u.Status == "completed" || u.Status == "failed" || meta.Exit != nil
	if !final {
		return nil, false
	}
	if meta.Exit != nil && meta.Exit.Code != nil {
		return meta.Exit.Code, true
	}
	var str string
	if isJSONString(u.RawOutput) && json.Unmarshal(u.RawOutput, &str) == nil {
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
