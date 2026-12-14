package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// REPLAY:<name> plays a scripted turn from replay/<name>.json: realistic
// transcripts (screenshots, demos) without a keyword per effect. A script
// may also name a "match" text; a prompt that contains it plays the script
// without the keyword, so the prompt the person reads stays natural.
// Every step maps onto what the keyword handlers send (docs/testing.md,
// "The fake agent").
//
//go:embed replay/*.json
var replays embed.FS

type replayScript struct {
	Match   string  `json:"match"`   // a prompt containing it plays this script
	Cost    float64 `json:"cost"`    // the turn's closing usage_update, USD (default 0.25)
	Context int     `json:"context"` // context tokens in use at the end (default 1200)
	Tokens  *struct {
		In, Out, CacheRead, CacheWrite int
	} `json:"tokens"` // replaces the usage the answer carries
	Steps []replayStep `json:"steps"`
}

// A replayStep sets exactly one of its fields.
type replayStep struct {
	Say       string          `json:"say"`       // an agent_message_chunk
	Think     string          `json:"think"`     // an agent_thought_chunk
	Read      string          `json:"read"`      // a read tool call of a path in the cwd
	Edit      *replayEdit     `json:"edit"`      // really edits a file in the cwd
	Run       *replayRun      `json:"run"`       // an execute tool call, optionally asking first
	Plan      []replayPlan    `json:"plan"`      // the whole plan, as PLAN does
	Subagent  *replaySubagent `json:"subagent"`  // a subagent that works and ends
	Title     string          `json:"title"`     // announced after the turn, as TITLE does
	RateLimit int             `json:"ratelimit"` // fails the turn with a rate limit resetting in n seconds
	Hang      bool            `json:"hang"`      // waits for session/cancel, as HANG does
	Limits    *replayLimits   `json:"limits"`    // the plan windows like Claude reports them (PLANLIMIT)
}

// replayLimits are the utilizations (0 to 1) of the 5-hour and 7-day windows.
type replayLimits struct {
	FiveHour float64 `json:"five_hour"`
	SevenDay float64 `json:"seven_day"`
}

// replayEdit replaces Old with New in Path (relative to the cwd); without
// Old, or when the file does not contain it, the file becomes New.
type replayEdit struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

// replayRun is a command like Claude's Bash tool. Ask makes it wait for
// the person (Options default to allow once, allow always, reject once); a
// rejected command fails, a cancelled request ends the turn cancelled.
type replayRun struct {
	Command string         `json:"command"`
	Title   string         `json:"title"`
	Output  string         `json:"output"`
	Ask     bool           `json:"ask"`
	Options []replayOption `json:"options"`
}

type replayOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type replayPlan struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
}

type replaySubagent struct {
	Title   string       `json:"title"`
	Task    string       `json:"task"`
	Tools   []replayTool `json:"tools"`
	Result  string       `json:"result"`
	Seconds float64      `json:"seconds"` // how long it works, spread over its tools; only with FAKE_REPLAY_PACE=1, so tests stay fast
}

type replayTool struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// replayFor is the script a prompt plays: the one REPLAY:<name> names, else
// the first whose "match" the prompt contains.
func replayFor(text string) *replayScript {
	if _, rest, ok := strings.Cut(text, "REPLAY:"); ok {
		name, _, _ := strings.Cut(rest, " ")
		if sc := loadReplay(name); sc != nil {
			return sc
		}
	}
	entries, _ := replays.ReadDir("replay")
	for _, e := range entries {
		if sc := loadReplay(strings.TrimSuffix(e.Name(), ".json")); sc != nil && sc.Match != "" && strings.Contains(text, sc.Match) {
			return sc
		}
	}
	return nil
}

func loadReplay(name string) *replayScript {
	b, err := replays.ReadFile("replay/" + name + ".json")
	if err != nil {
		return nil
	}
	var sc replayScript
	if err := json.Unmarshal(b, &sc); err != nil {
		fmt.Fprintf(os.Stderr, "fakeagent: replay %s: %v\n", name, err)
		return nil
	}
	return &sc
}

func onReplay(t *turn) bool {
	sc := replayFor(t.text)
	sid := t.sid
	for i, st := range sc.Steps {
		id := fmt.Sprintf("rp%d", i+1)
		switch {
		case st.Say != "":
			chunk(sid, st.Say)
		case st.Think != "":
			update(sid, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": st.Think}})
		case st.Read != "":
			path := filepath.Join(acpCWD(sid), st.Read)
			update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Read " + st.Read, "kind": "read", "status": "pending",
				"locations": []any{map[string]any{"path": path}}})
			update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
		case st.Edit != nil:
			replayEditFile(sid, id, st.Edit)
		case st.Run != nil:
			if replayRunCommand(t, id, st.Run) {
				return true
			}
		case st.Plan != nil:
			entries := make([]map[string]any, len(st.Plan))
			for j, p := range st.Plan {
				entries[j] = map[string]any{"content": p.Content, "status": p.Status, "priority": p.Priority}
			}
			sendPlan(sid, entries)
		case st.Subagent != nil:
			replaySubagentRun(sid, id, st.Subagent)
		case st.Title != "":
			title := st.Title
			t.after = func() { update(sid, map[string]any{"sessionUpdate": "session_info_update", "title": title}) }
		case st.RateLimit > 0:
			write(map[string]any{"jsonrpc": "2.0", "id": t.m.ID, "error": map[string]any{"code": -32603, "message": "Internal error",
				"data": map[string]any{"errorKind": "rate_limit", "rateLimit": map[string]any{"resetsAt": time.Now().Unix() + int64(st.RateLimit)}}}})
			return true
		case st.Hang:
			return onHang(t)
		case st.Limits != nil:
			update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1200, "size": 200000, "_meta": map[string]any{"_claude/rateLimit": map[string]any{
				"status": "allowed", "rateLimitType": "five_hour", "resetsAt": time.Now().Add(2 * time.Hour).Unix(),
				"unifiedWindows": map[string]any{
					"five_hour": map[string]any{"utilization": st.Limits.FiveHour, "resetsAt": time.Now().Add(2 * time.Hour).Unix(), "status": "allowed"},
					"seven_day": map[string]any{"utilization": st.Limits.SevenDay, "resetsAt": time.Now().Add(72 * time.Hour).Unix(), "status": "allowed"},
				}}}})
		}
	}
	return false
}

// replayEditFile writes the edit into the worktree, so the Diff window and
// the file lists show it, and reports it the way an edit tool does: a
// diff of the replaced text (of the whole file when it is new or Old is
// not in it).
func replayEditFile(sid, id string, e *replayEdit) {
	path := filepath.Join(acpCWD(sid), e.Path)
	before, err := os.ReadFile(path)
	after := e.New
	var diffOld any // nil: a new file
	diffNew := e.New
	if err == nil {
		diffOld = string(before)
		if e.Old != "" && strings.Contains(string(before), e.Old) {
			after = strings.Replace(string(before), e.Old, e.New, 1)
			diffOld = e.Old
		}
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Edit " + e.Path, "kind": "edit", "status": "in_progress",
		"locations": []any{map[string]any{"path": path, "line": max(e.Line, 1)}}})
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(after), 0o644)
	update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed",
		"content": []any{map[string]any{"type": "diff", "path": path, "oldText": diffOld, "newText": diffNew}}})
}

// replayRunCommand reports whether the turn ended (the request was cancelled).
func replayRunCommand(t *turn, id string, r *replayRun) bool {
	sid := t.sid
	title := r.Title
	if title == "" {
		title = r.Command
	}
	text := func(s string) []any {
		return []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": s}}}
	}
	update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": title, "kind": "execute", "status": "pending",
		"rawInput": map[string]any{"command": r.Command}})
	if r.Ask {
		opts := r.Options
		if len(opts) == 0 {
			opts = []replayOption{{"allow-once", "Allow", "allow_once"}, {"allow-always", "Always allow", "allow_always"}, {"reject", "Reject", "reject_once"}}
		}
		wire := make([]any, len(opts))
		for i, o := range opts {
			wire[i] = map[string]any{"optionId": o.ID, "name": o.Name, "kind": o.Kind}
		}
		resp := request("session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall":  map[string]any{"toolCallId": id, "title": title, "kind": "execute", "rawInput": map[string]any{"command": r.Command}},
			"options":   wire,
		})
		var res struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		_ = json.Unmarshal(resp.Result, &res)
		if res.Outcome.Outcome == "cancelled" {
			respond(t.m.ID, map[string]any{"stopReason": "cancelled"})
			return true
		}
		for _, o := range opts {
			if o.ID == res.Outcome.OptionID && strings.HasPrefix(o.Kind, "reject") {
				update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "failed", "content": text("The user doesn't want to proceed with this tool use.")})
				return false
			}
		}
	}
	u := map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"}
	if r.Output != "" {
		u["content"] = text("```console\n" + r.Output + "\n```")
	}
	update(sid, u)
	return false
}

// replaySubagentRun is a subagent like Claude with the protocol: a child
// session that starts, does its tool calls, reports and ends idle, all
// inside the turn. A client without the protocol gets the agent's own tool
// call instead.
func replaySubagentRun(sid, id string, s *replaySubagent) {
	agent := map[string]any{"claudeCode": map[string]any{"toolName": "Agent"}}
	if !hasCap(&subCap) {
		update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": s.Title, "kind": "think", "status": "pending",
			"rawInput": map[string]any{"description": s.Title, "prompt": s.Task}, "_meta": agent})
		update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "_meta": agent})
		return
	}
	child := fmt.Sprintf("agent-%d", time.Now().UnixNano())
	task := id + "-task"
	parent := map[string]any{"claudeCode": map[string]any{"parentToolUseId": task}}
	state := func(st, reason string, first bool) {
		sub := map[string]any{"state": st}
		if reason != "" {
			sub["stopReason"] = reason
		}
		u := map[string]any{"sessionUpdate": "subagent_update", "sessionId": child, "state": sub}
		if first {
			u["title"], u["description"], u["capabilities"] = s.Title, "general-purpose", map[string]any{"cancel": map[string]any{}}
		}
		update(sid, u)
	}
	message := func(mid, from, to, text string, on ...string) {
		for _, s := range on {
			update(s, map[string]any{"sessionUpdate": "session_message", "messageId": mid, "senderSessionId": from, "recipientSessionId": to,
				"content": []any{map[string]any{"type": "text", "text": text}}})
		}
	}
	state("running", "", true)
	message(task, sid, child, s.Task, sid, child)
	var pace time.Duration
	if os.Getenv("FAKE_REPLAY_PACE") == "1" {
		pace = time.Duration(s.Seconds * float64(time.Second) / float64(max(len(s.Tools), 1)))
	}
	for i, tl := range s.Tools {
		time.Sleep(pace)
		update(child, map[string]any{"sessionUpdate": "tool_call", "toolCallId": strconv.Itoa(i + 1), "title": tl.Title, "kind": tl.Kind, "status": "completed", "_meta": parent})
	}
	update(child, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": s.Result}, "_meta": parent})
	state("idle", "end_turn", false)
	message(task+":reply", child, sid, s.Result, sid)
}

// replayTokens is the usage a script reports in place of the default.
func replayTokens(sc *replayScript) map[string]any {
	if sc == nil || sc.Tokens == nil {
		return nil
	}
	tk := sc.Tokens
	return map[string]any{"inputTokens": tk.In, "outputTokens": tk.Out, "cachedReadTokens": tk.CacheRead, "cachedWriteTokens": tk.CacheWrite,
		"totalTokens": tk.In + tk.Out + tk.CacheRead + tk.CacheWrite}
}
