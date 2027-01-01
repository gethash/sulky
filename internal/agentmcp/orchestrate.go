package agentmcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// The orchestration tools: a planning agent proposes or starts workspaces
// with other harnesses and models, prompts them, waits for them and reads
// their answers. Only for a workspace a person started (one level).

// Wait bounds of the tool wait, in seconds. A tool call blocks the agent's
// turn; harnesses give up on a call that takes too long, so the cap stays
// below the harness's timeout and below stalled_after, since OpenCode logs
// nothing during a call. The daemon passes each harness's cap
// (config.Config.WaitMax) as --max-wait; MaxWait is the cap without it (a
// session started by an older daemon), below Codex's 300 s without
// tool_timeout_sec (docs/spikes/codex.md "MCP tool duration").
const (
	DefaultWait = 120
	MaxWait     = 270
)

// maxWait is this server's cap of the tool wait.
func (s *Server) maxWait() int {
	if s.WaitCap > 0 {
		return s.WaitCap
	}
	return MaxWait
}

// pollEvery is how often wait looks at the workspaces; retryFor how long
// it goes on while the daemon does not answer, asking every retryEvery.
const (
	pollEvery  = 2 * time.Second
	retryFor   = 30 * time.Second
	retryEvery = 250 * time.Millisecond
)

const orchestrationNote = " You can also hand work to other agents: start_workspace proposes or starts a sulky workspace with " +
	"any harness and model (harnesses lists them) and a first prompt; workspaces, wait, send_prompt and read_answer follow and steer it."

func (s *Server) orchestrationTools() []tool {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	ws := str("The workspace, as workspaces lists it (project/name, or just its name).")
	// Without git a new workspace works in the project folder itself, on
	// the planner's own files: no branch, nothing to start from.
	where := "a git worktree on a new branch"
	start := map[string]any{
		"prompt":  str("The first prompt for the new workspace's agent: the whole task, self-contained."),
		"harness": str("Harness name from harnesses (default: the project's)."),
		"model":   str("Model value from harnesses (default: the harness's or the project's)."),
		"effort":  str("Effort value from harnesses, if the harness offers one."),
		"name":    str("Short name for the workspace and its branch: lower-case letters, digits, '-' (default: made from the prompt)."),
		"base": str("What the new branch starts from: \"parent\" for this workspace's branch (commit first, so your plan " +
			"is in it), a branch name, or empty for the default branch."),
	}
	stop := func(edits string) map[string]any {
		return str("The stop its agent starts in: plan (it reads and plans, changes nothing, and asks the person to approve " +
			"its plan), ask (every edit and command asks the person), edits (" + edits + ") or auto (it asks " +
			"nothing a policy leaves open); empty: the project's (harnesses shows it). A project that asks before edits " +
			"takes only plan and ask; edits or auto beyond the project's own stop wait for the person.")
	}
	start["stop"] = stop("edits in its worktree pass")
	if s.NoGit {
		where = "in this project's folder, which has no git: it works on the same files as you"
		start["stop"] = stop("edits in the project folder pass")
		start["name"] = str("Short name for the workspace: lower-case letters, digits, '-' (default: made from the prompt).")
		delete(start, "base")
	}
	return []tool{
		{Name: "harnesses",
			Description: "The coding-agent harnesses sulky can start (Claude Code, OpenCode, Codex, Antigravity CLI, …): whether each is installed, " +
				"the models and efforts it offered its last session, and the project's default. Use the exact names with start_workspace.",
			InputSchema: object(map[string]any{})},
		{Name: "start_workspace",
			Description: "Hand a task to another agent: a new sulky workspace (" + where + ") whose agent runs " +
				"the harness and model you name and starts with your prompt. Write the prompt so it stands on its own: that agent " +
				"does not see this conversation. Depending on the project the person first approves it in sulky's inbox " +
				"(the result says so; you are told when it starts or why not) or it starts at once. Follow it with workspaces " +
				"and wait, read its answer with read_answer, and give it more work with send_prompt.",
			InputSchema: object(start, "prompt")},
		{Name: "workspaces",
			Description: "The workspaces you (any agent of this workspace) started, with each agent's state (running, awaiting_input, " +
				"needs_approval, …), harness, model, branch, pull requests and the last line it said; and the proposals still " +
				"waiting for the person.",
			InputSchema: object(map[string]any{})},
		{Name: "send_prompt",
			Description: "Send a prompt to the agent of a workspace you started. While it works on a turn, the prompt waits and goes " +
				"out when the turn ends. Then use wait and read_answer.",
			InputSchema: object(map[string]any{"workspace": ws, "text": str("The prompt.")}, "workspace", "text")},
		{Name: "wait",
			Description: fmt.Sprintf("Wait until an agent of a workspace you started ends its turn, needs the person (an approval), "+
				"fails, or a proposal is started or declined; or until the timeout. Returns what changed and the state of all of them. "+
				"Call it again to keep waiting. Default %d s, at most %d s.", min(DefaultWait, s.maxWait()), s.maxWait()),
			InputSchema: object(map[string]any{
				"workspaces": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
					"description": "Only these workspaces (default: all you started)."},
				"timeout_s": map[string]any{"type": "integer", "description": fmt.Sprintf("Seconds to wait at most (default %d, at most %d).", min(DefaultWait, s.maxWait()), s.maxWait())},
			})},
		{Name: "read_answer",
			Description: "The last answer of the agent of a workspace you started, in full: what it said after its last prompt.",
			InputSchema: object(map[string]any{"workspace": ws}, "workspace")},
	}
}

// callOrchestration runs an orchestration tool; ok false: not one of them.
func (s *Server) callOrchestration(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if !s.Orchestrate {
		return "", false, nil
	}
	switch name {
	case "harnesses":
		out, err := s.harnesses()
		return out, true, err
	case "start_workspace":
		var a struct {
			Prompt, Harness, Model, Effort, Name, Base, Stop string
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "", true, err
		}
		out, err := s.startWorkspace(api.WorkspaceSpawnParams{Session: s.Session, Prompt: a.Prompt, Harness: a.Harness, Model: a.Model,
			Effort: a.Effort, Name: a.Name, Base: a.Base, Stop: a.Stop})
		return out, true, err
	case "workspaces":
		res, err := s.children()
		if err != nil {
			return "", true, err
		}
		return describe(res), true, nil
	case "send_prompt":
		var a struct{ Workspace, Text string }
		if err := json.Unmarshal(args, &a); err != nil {
			return "", true, err
		}
		out, err := s.sendPrompt(ctx, a.Workspace, a.Text)
		return out, true, err
	case "wait":
		var a struct {
			Workspaces []string `json:"workspaces"`
			TimeoutS   *int     `json:"timeout_s"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "", true, err
		}
		timeout := min(DefaultWait, s.maxWait())
		if a.TimeoutS != nil {
			timeout = *a.TimeoutS
		}
		if timeout < 0 {
			return "", true, fmt.Errorf("timeout_s must not be negative")
		}
		out, err := s.wait(ctx, a.Workspaces, time.Duration(min(timeout, s.maxWait()))*time.Second)
		return out, true, err
	case "read_answer":
		var a struct{ Workspace string }
		if err := json.Unmarshal(args, &a); err != nil {
			return "", true, err
		}
		out, err := s.readAnswer(a.Workspace)
		return out, true, err
	}
	return "", false, nil
}

func (s *Server) harnesses() (string, error) {
	var hs []api.HarnessInfo
	if err := s.Call(api.MHarnessList, nil, &hs); err != nil {
		return "", err
	}
	var b strings.Builder
	if w, err := s.workspace(); err == nil {
		var pc api.ProjectConfig
		if s.Call(api.MProjectConfig, api.ProjectRef{Project: w.ProjectID}, &pc) == nil {
			fmt.Fprintf(&b, "project default: %s", pc.Harness)
			if pc.Model != "" {
				fmt.Fprintf(&b, ", model %s", pc.Model)
			}
			fmt.Fprintf(&b, ", stop %s", cmp.Or(pc.DefaultStop, "none (the harness's mode)"))
			if pc.Approvals == "ask" {
				b.WriteString("; the project asks before edits: start_workspace takes stop plan or ask only")
			}
			b.WriteString("\n")
		}
	}
	for _, h := range hs {
		if !h.Installed {
			fmt.Fprintf(&b, "%s: not installed (%s)\n", h.Name, h.Error)
			continue
		}
		fmt.Fprintf(&b, "%s: installed", h.Name)
		if h.Version != "" {
			fmt.Fprintf(&b, " %s", h.Version)
		}
		b.WriteString("\n")
		known := false
		for _, o := range h.Options {
			if (o.Kind != attention.OptionModel && o.Kind != attention.OptionEffort) || len(o.Values) == 0 {
				continue
			}
			known = true
			var vals []string
			for _, v := range o.Values {
				x := v.Value
				if v.Name != "" && v.Name != v.Value {
					x += " (" + v.Name + ")"
				}
				vals = append(vals, x)
			}
			fmt.Fprintf(&b, "  %ss: %s; current %s\n", o.Kind, strings.Join(vals, ", "), o.Current)
		}
		if !known {
			b.WriteString("  models: not known before its first session; leave model empty for its default\n")
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func (s *Server) startWorkspace(q api.WorkspaceSpawnParams) (string, error) {
	var res api.WorkspaceSpawnResult
	if err := s.Call(api.MWorkspaceSpawn, q, &res); err != nil {
		return "", err
	}
	if !res.Started && res.Stop != "" {
		return fmt.Sprintf("Proposed, not started (proposal %s): stop %s answers requests itself, more than this project lets an "+
			"agent start without the person. It waits in sulky's inbox until the person starts or declines it; you are told "+
			"after your turn. Do not start it another way. workspaces shows the proposal, wait returns when it is started or "+
			"declined.", res.Proposal, res.Stop), nil
	}
	if !res.Started && res.Limit > 0 {
		return fmt.Sprintf("Proposed, not started (proposal %s): this project lets an agent start at most %d workspaces at once "+
			"(max_agent_workspaces), and that many you started are not archived yet. It waits in sulky's inbox until the person "+
			"starts or declines it; you are told after your turn. Do not start it another way. workspaces shows the proposal, wait "+
			"returns when it is started or declined.", res.Proposal, res.Limit), nil
	}
	if !res.Started {
		return fmt.Sprintf("Proposed (proposal %s). The person decides in sulky's inbox whether it starts; you are told after "+
			"your turn when it starts or why not. Do not start it another way. workspaces shows the proposal, wait returns "+
			"when it is started or declined.", res.Proposal), nil
	}
	return fmt.Sprintf("Started workspace %s. Its agent begins once the workspace is ready; use wait to follow it and "+
		"read_answer for what it says.", res.Workspace), nil
}

func (s *Server) children() (api.WorkspaceChildrenResult, error) {
	var res api.WorkspaceChildrenResult
	err := s.Call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: s.Session}, &res)
	return res, err
}

// find picks one of the workspaces the planner started by ref or name.
func find(res api.WorkspaceChildrenResult, ref string) (api.WorkspaceChild, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return api.WorkspaceChild{}, fmt.Errorf("name the workspace (workspaces lists them)")
	}
	for _, c := range res.Children {
		if c.Workspace == ref || strings.HasSuffix(c.Workspace, "/"+ref) {
			return c, nil
		}
	}
	var refs []string
	for _, c := range res.Children {
		refs = append(refs, c.Workspace)
	}
	if len(refs) == 0 {
		return api.WorkspaceChild{}, fmt.Errorf("%s is not a workspace you started; you started none yet (or none is active)", ref)
	}
	return api.WorkspaceChild{}, fmt.Errorf("%s is not a workspace you started (yours: %s)", ref, strings.Join(refs, ", "))
}

func (s *Server) sendPrompt(ctx context.Context, ref, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("a prompt needs text")
	}
	res, err := s.children()
	if err != nil {
		return "", err
	}
	c, err := find(res, ref)
	if err != nil {
		return "", err
	}
	if c.SessionID == "" {
		return "", fmt.Errorf("the agent of %s has not started yet (workspace %s); wait for it first", c.Workspace, c.State)
	}
	if c.SessionState == attention.Stopped {
		return "", fmt.Errorf("the agent of %s has stopped; the person can start it again in sulky", c.Workspace)
	}
	var sess struct {
		PromptsQueued []json.RawMessage `json:"prompts_queued"`
	}
	if err := s.Call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: c.SessionID}, Text: text, AfterTurn: true, From: s.Session}, &sess); err != nil {
		return "", err
	}
	// Until the session's state moves, wait would still see the turn
	// before this prompt as the last one: give it a moment to.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		now, err := s.children()
		if err != nil {
			break
		}
		if x, err := find(now, c.Workspace); err != nil || x.SessionSince != c.SessionSince || x.SessionState != c.SessionState {
			break
		}
		sleep(ctx, 100*time.Millisecond)
	}
	if len(sess.PromptsQueued) > 0 {
		return fmt.Sprintf("Queued for %s: it goes out when its agent's current turn ends. Use wait, then read_answer.", c.Workspace), nil
	}
	return fmt.Sprintf("Sent to %s. Use wait, then read_answer.", c.Workspace), nil
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// busy: the workspace's agent works (or is about to), so a wait for it
// has something to wait for.
func busy(c api.WorkspaceChild) bool {
	if c.StartPending || c.State == store.WSSettingUp || c.PromptsQueued > 0 {
		return true
	}
	switch c.SessionState {
	case attention.Starting, attention.Running, attention.Stalled:
		return true
	}
	return false
}

// look asks the daemon for the workspaces the planner started. While the
// daemon does not answer (it restarts), it asks again until it does, for
// at most retryFor and not past until: the wait goes on, its planner's
// session keeps it and the new daemon finds it in the log. An answer of
// the daemon's, an error too, counts at once.
func (s *Server) look(ctx context.Context, until time.Time) (api.WorkspaceChildrenResult, error) {
	if limit := time.Now().Add(retryFor); limit.Before(until) {
		until = limit
	}
	for {
		res, err := s.children()
		var ae *api.Error
		if err == nil || errors.As(err, &ae) || ctx.Err() != nil || !time.Now().Before(until) {
			return res, err
		}
		sleep(ctx, min(cmp.Or(s.PollEvery, retryEvery), time.Until(until)))
	}
}

func (s *Server) wait(ctx context.Context, only []string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	start, err := s.look(ctx, deadline)
	if err != nil {
		return "", err
	}
	watched := func(c api.WorkspaceChild) bool {
		if len(only) == 0 {
			return true
		}
		return slices.ContainsFunc(only, func(r string) bool {
			r = strings.TrimSpace(r)
			return c.Workspace == r || strings.HasSuffix(c.Workspace, "/"+r)
		})
	}
	for _, r := range only {
		if _, err := find(start, r); err != nil {
			return "", err
		}
	}
	before := map[string]api.WorkspaceChild{}
	anyBusy := false
	for _, c := range start.Children {
		if watched(c) {
			before[c.Workspace] = c
			anyBusy = anyBusy || busy(c)
		}
	}
	proposals := map[string]bool{}
	if len(only) == 0 {
		for _, p := range start.Proposals {
			proposals[p.ID] = true
		}
	}
	if !anyBusy && len(proposals) == 0 {
		return "Nothing to wait for: no agent you started is working.\n\n" + describe(start), nil
	}
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		wait := min(pollEvery, time.Until(deadline))
		if s.PollEvery > 0 {
			wait = min(s.PollEvery, time.Until(deadline))
		}
		if wait > 0 {
			sleep(ctx, wait)
		}
		now, err := s.look(ctx, deadline)
		if err != nil {
			return "", err
		}
		var changes []string
		for _, c := range now.Children {
			if !watched(c) {
				continue
			}
			b, seen := before[c.Workspace]
			moved := !seen || b.SessionID != c.SessionID || b.SessionState != c.SessionState || b.SessionSince != c.SessionSince
			if moved && !busy(c) {
				changes = append(changes, fmt.Sprintf("%s: %s", c.Workspace, stateWords(c)))
			}
		}
		left := map[string]bool{}
		for _, p := range now.Proposals {
			left[p.ID] = true
		}
		for id := range proposals {
			if !left[id] {
				changes = append(changes, fmt.Sprintf("proposal %s: started or declined by the person", id))
			}
		}
		if len(changes) > 0 {
			return "Changed:\n" + strings.Join(changes, "\n") + "\n\n" + describe(now), nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Sprintf("Nothing changed within %s. Call wait again to keep waiting.\n\n", timeout) + describe(now), nil
		}
	}
}

// stateWords says what a workspace's agent does, for the agent reading it.
func stateWords(c api.WorkspaceChild) string {
	switch {
	case c.SessionID == "" && c.State == store.WSError:
		return "did not start: " + c.StateDetail
	case c.SessionID == "" && (c.StartPending || c.State == store.WSSettingUp):
		return "setting up; its agent starts when the workspace is ready"
	case c.SessionID == "":
		return "no agent running"
	}
	switch c.SessionState {
	case attention.AwaitingInput:
		return "turn ended, waiting for a prompt (read_answer has its answer)"
	case attention.NeedsApproval:
		return "waiting for the person to approve a tool call"
	case attention.Running, attention.Starting:
		return "working"
	case attention.Stalled:
		return "working, silent for a while"
	case attention.RateLimited:
		return "rate limited"
	case attention.Error:
		return "error: " + c.LastError
	case attention.Stopped:
		return "stopped"
	}
	return c.SessionState
}

// describe lists proposals and workspaces for the agent.
func describe(res api.WorkspaceChildrenResult) string {
	if len(res.Children) == 0 && len(res.Proposals) == 0 {
		return "You started no workspaces yet (or none is active), and no proposal waits."
	}
	var b strings.Builder
	for _, c := range res.Children {
		fmt.Fprintf(&b, "%s", c.Workspace)
		if c.Title != "" && !strings.HasSuffix(c.Workspace, "/"+c.Title) {
			fmt.Fprintf(&b, " %q", c.Title)
		}
		if c.Harness != "" {
			fmt.Fprintf(&b, " · %s", c.Harness)
			if c.Model != "" {
				fmt.Fprintf(&b, "/%s", c.Model)
			}
		}
		if w := stopWords(c.Stop); w != "" {
			b.WriteString(w)
		}
		if c.Branch != "" {
			fmt.Fprintf(&b, " · branch %s", c.Branch)
		}
		fmt.Fprintf(&b, " · %s", stateWords(c))
		if c.PromptsQueued > 0 {
			fmt.Fprintf(&b, " · %d prompt(s) queued", c.PromptsQueued)
		}
		for _, p := range c.PRs {
			fmt.Fprintf(&b, " · PR #%d %s (%s)", p.Number, p.URL, p.State)
		}
		b.WriteString("\n")
		if c.LastAnswer != "" {
			fmt.Fprintf(&b, "  last said: %s\n", oneLine(c.LastAnswer))
		}
	}
	for _, p := range res.Proposals {
		name := p.Name
		if name == "" {
			name = "(named from its prompt)"
		}
		fmt.Fprintf(&b, "proposal %s: %s", p.ID, name)
		if p.Harness != "" {
			fmt.Fprintf(&b, " · %s", p.Harness)
			if p.Model != "" {
				fmt.Fprintf(&b, "/%s", p.Model)
			}
		}
		if w := stopWords(p.Stop); w != "" {
			b.WriteString(w)
		}
		fmt.Fprintf(&b, " · waiting for the person: %s\n", oneLine(cutText(p.Prompt, 120)))
	}
	return strings.TrimSpace(b.String())
}

// stopWords names a stop other than ask (" · stop plan"), as the UIs
// name a stop only when it is not Ask.
func stopWords(stop string) string {
	if stop == "" || stop == "ask" {
		return ""
	}
	return " · stop " + stop
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func cutText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func (s *Server) readAnswer(ref string) (string, error) {
	res, err := s.children()
	if err != nil {
		return "", err
	}
	c, err := find(res, ref)
	if err != nil {
		return "", err
	}
	if c.SessionID == "" {
		return "", fmt.Errorf("the agent of %s has not started yet: %s", c.Workspace, stateWords(c))
	}
	var tr api.SessionTranscriptResult
	if err := s.Call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: c.SessionID}, Limit: 200}, &tr); err != nil {
		return "", err
	}
	text := lastAnswer(tr.Entries)
	head := fmt.Sprintf("%s (%s):", c.Workspace, stateWords(c))
	if text == "" {
		return head + "\nno answer yet", nil
	}
	return head + "\n" + text, nil
}

// lastAnswer is what the agent itself (not a subagent) said after the
// last prompt in the entries.
func lastAnswer(entries []attention.Entry) string {
	from := 0
	for i, e := range entries {
		if e.Kind == attention.KindPrompt {
			from = i + 1
		}
	}
	var parts []string
	for _, e := range entries[from:] {
		if e.Kind == attention.KindMessage && e.Subagent == "" && e.Parent == "" && strings.TrimSpace(e.Text) != "" {
			parts = append(parts, strings.TrimSpace(e.Text))
		}
	}
	return strings.Join(parts, "\n\n")
}
