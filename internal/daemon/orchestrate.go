package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Agents that start workspaces: a planning agent proposes or starts
// workspaces with any harness and model (sulky's MCP tool start_workspace),
// prompts them, waits for them and reads their answers. One level only.

func wsProposalEntry(id string) string { return "wsproposal:" + id }

// spawnRequest is what an agent asked for; a proposal keeps it (params).
type spawnRequest struct {
	Name    string `json:"name,omitempty"`
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Prompt  string `json:"prompt"`
	Base    string `json:"base,omitempty"`
	// Stop is the stop the agent starts in; a proposal stored before it
	// existed has none and starts as before.
	Stop string `json:"stop,omitempty"`
}

func (d *Daemon) registerOrchestrate() {
	h := d.api.Handle
	h(api.MWorkspaceSpawn, d.spawnWorkspace)
	h(api.MWorkspaceAcceptProposal, d.acceptProposal)
	h(api.MWorkspaceAcceptProposals, d.acceptProposals)
	h(api.MWorkspaceChildren, d.workspaceChildren)
}

// planner finds the session that asks and its workspace, and refuses a
// session that may not start workspaces: one in a workspace an agent
// started, or in a project with agent_workspaces = "off".
func (d *Daemon) planner(session string) (store.Session, store.Workspace, config.Project, error) {
	if session == "" {
		return store.Session{}, store.Workspace{}, config.Project{}, invalid("session required")
	}
	s, err := d.resolveSession(api.Target{Session: session})
	if errors.Is(err, store.ErrNotFound) {
		return s, store.Workspace{}, config.Project{}, &api.Error{Code: api.CodeNotFound, Message: "no session " + session}
	}
	if err != nil {
		return s, store.Workspace{}, config.Project{}, err
	}
	w, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		return s, w, config.Project{}, err
	}
	p, err := d.project(w)
	if err != nil {
		return s, w, p, err
	}
	return s, w, p, nil
}

// mayStart refuses a planner that may not start workspaces.
func mayStart(w store.Workspace, p config.Project) error {
	if w.SpawnedBy != "" {
		return invalid("workspace %s was started by an agent, and such a workspace cannot start workspaces itself (one level only)", w.Ref())
	}
	if p.AgentWorkspacesOrDefault() == config.AgentWorkspacesOff {
		return invalid("project %s does not let agents start workspaces (agent_workspaces = \"off\")", w.ProjectID)
	}
	return nil
}

// spawnWorkspace is workspace.spawn: a proposal for the person, or the
// workspace at once, as the project says.
func (d *Daemon) spawnWorkspace(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceSpawnParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	s, planner, proj, err := d.planner(q.Session)
	if err != nil {
		return nil, err
	}
	if err := mayStart(planner, proj); err != nil {
		return nil, err
	}
	req := spawnRequest{Name: strings.TrimSpace(q.Name), Harness: strings.TrimSpace(q.Harness), Model: strings.TrimSpace(q.Model),
		Effort: strings.TrimSpace(q.Effort), Prompt: q.Prompt, Base: strings.TrimSpace(q.Base), Stop: strings.TrimSpace(q.Stop)}
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, invalid("a workspace an agent starts needs a prompt: the first task for its agent")
	}
	if req.Name != "" && (!ids.ValidSlug(req.Name) || req.Name == workspace.MainName) {
		return nil, invalid("invalid workspace name %q: lower-case letters, digits, '.', '_' and '-', not %q", req.Name, workspace.MainName)
	}
	if err := d.checkSpawn(ctx, planner, proj, req); err != nil {
		return nil, err
	}
	mu, _ := d.spawnMu.LoadOrStore(planner.ID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	cfg := d.config()
	propose := proj.AgentWorkspacesOrDefault() == config.AgentWorkspacesPropose ||
		(proj.Approvals == "ask" && cfg.Harness[s.Harness].SkipsMCP()) // the harness would not ask before this tool
	limit, raised := 0, ""
	if !propose && stopAboveProject(proj, req.Stop) {
		propose, raised = true, req.Stop
	}
	if n := proj.MaxAgentWorkspacesOrDefault(); !propose && n > 0 {
		kids, err := d.store.SpawnedWorkspaces(planner.ID)
		if err != nil {
			return nil, err
		}
		if len(kids) >= n {
			propose, limit = true, n
		}
	}
	if propose {
		params, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		pr, err := d.store.AddWorkspaceProposal(store.WorkspaceProposal{ID: ids.New(), ProjectID: planner.ProjectID, SourceSession: s.ID, Params: params})
		if err != nil {
			return nil, err
		}
		d.bus.Publish(bus.Event{Type: bus.InboxChanged, ProjectID: planner.ProjectID, WorkspaceID: planner.ID, SessionID: s.ID})
		note := "proposed: it waits in sulky's inbox until the person starts or declines it (you are told either way, after your turn); " +
			"the tools workspaces and wait show when it runs"
		switch {
		case raised != "":
			note = fmt.Sprintf("stop %s answers requests itself, more than this project's stop %s, so an agent cannot start it "+
				"without the person; it waits in the inbox as a proposal: ", raised, cmp.Or(proj.Stop, config.StopAsk)) + note
		case limit > 0:
			note = fmt.Sprintf("this project lets an agent start at most %d workspaces at once (max_agent_workspaces), and yours "+
				"that are not archived reach that; this one waits in the inbox as a proposal: ", limit) + note
		}
		return api.WorkspaceSpawnResult{Proposal: pr.ID, Note: note, Limit: limit, Stop: raised}, nil
	}
	w, err := d.startSpawned(s, planner, req)
	if err != nil {
		return nil, err
	}
	return api.WorkspaceSpawnResult{Workspace: w.Ref(), Started: true,
		Note: "started: its agent begins once the workspace is ready; follow it with the tools wait and read_answer"}, nil
}

// stopRank orders the stops by how much they answer themselves.
func stopRank(stop string) int { return slices.Index(config.StopIDs, stop) }

// stopAboveProject reports whether an agent asks for a stop that answers
// requests itself (edits, auto) beyond the project's stop (none counts as
// ask): an agent may not give another agent more than the person set, so
// such a start waits for the person.
func stopAboveProject(proj config.Project, stop string) bool {
	if stop == "" || config.StopAsks(stop) {
		return false
	}
	return stopRank(stop) > stopRank(cmp.Or(proj.Stop, config.StopAsk))
}

// checkSpawn checks what an agent asked for before anything is made, so
// a wrong harness, model or stop fails in the agent's tool call and not
// later in the inbox: the start's own preparation (harness installed,
// key), a stop the harness has and, in a project with approvals = "ask",
// one that asks, and the model and effort among those the harness offered
// its last session, or, before it ran one, a probe of it (probe.go;
// waited for at most probeWait: a probe that fails or takes longer leaves
// them unchecked, and the agent's refusal becomes a start warning).
func (d *Daemon) checkSpawn(ctx context.Context, planner store.Workspace, proj config.Project, req spawnRequest) error {
	if err := d.needCommits(planner.ProjectID); err != nil {
		return err
	}
	if req.Base == api.SpawnBaseParent {
		if _, err := plannerBranch(planner); err != nil {
			return err
		}
	}
	hname := cmp.Or(req.Harness, proj.Harness)
	h, ok := d.config().Harness[hname]
	if !ok {
		return invalid("unknown harness %q (the tool harnesses lists them)", hname)
	}
	if req.Stop != "" {
		if !slices.Contains(config.StopIDs, req.Stop) {
			return invalid("no stop %q (%s)", req.Stop, strings.Join(config.StopIDs, ", "))
		}
		if len(h.StopSettings(req.Stop)) == 0 {
			return invalid("harness %s has no stop %q", hname, req.Stop)
		}
		if proj.Approvals == "ask" && !config.StopAsks(req.Stop) {
			return invalid("project %s asks before edits and commands (approvals = \"ask\"): start in %s or %s",
				planner.ProjectID, config.StopPlan, config.StopAsk)
		}
	}
	if err := d.sup.CheckStart(planner, hname, req.Model, req.Effort); err != nil {
		return invalid("%v", err)
	}
	opts := d.harnessOptions(hname)
	if opts == nil && (req.Model != "" || req.Effort != "") {
		if _, err := d.store.LatestSessionOfHarness(hname); errors.Is(err, store.ErrNotFound) {
			opts = d.probedOptions(ctx, hname, probeWait)
		}
	}
	for _, want := range []struct{ kind, value string }{{attention.OptionModel, req.Model}, {attention.OptionEffort, req.Effort}} {
		if want.value == "" {
			continue
		}
		for _, o := range opts {
			if o.Kind != want.kind || len(o.Values) == 0 {
				continue
			}
			values := make([]string, 0, len(o.Values))
			for _, v := range o.Values {
				values = append(values, v.Value)
			}
			if !slices.Contains(values, want.value) {
				return invalid("harness %s offers no %s %q (it offers: %s)", hname, want.kind, want.value, strings.Join(values, ", "))
			}
		}
	}
	return nil
}

// plannerBranch is the branch a child with base "parent" branches from:
// the one the planner's git repos are on.
func plannerBranch(w store.Workspace) (string, error) {
	liveBranches(&w)
	b := ""
	for _, r := range w.Repos {
		if !r.HasGit() || r.Branch == "" {
			continue
		}
		if b != "" && r.Branch != b {
			return "", invalid("the repos of %s are on different branches (%s, %s): name the base to branch from", w.Ref(), b, r.Branch)
		}
		b = r.Branch
	}
	if b == "" {
		return "", invalid("%s has no branch to branch from (no git repo, or a detached HEAD)", w.Ref())
	}
	return b, nil
}

// startSpawned creates the workspace an agent of session s asked for, on
// a new branch, and holds its first session's start until it is ready.
func (d *Daemon) startSpawned(s store.Session, planner store.Workspace, req spawnRequest) (store.Workspace, error) {
	base := req.Base
	if base == api.SpawnBaseParent {
		b, err := plannerBranch(planner)
		if err != nil {
			return store.Workspace{}, err
		}
		base = b
	}
	return d.createWorkspaceBy(api.WorkspaceCreateParams{Project: planner.ProjectID, Name: req.Name, Place: api.PlaceNew, Base: base,
		Prompt: req.Prompt, Harness: req.Harness, Model: req.Model, Effort: req.Effort, Stop: req.Stop}, s.ID)
}

// acceptProposal is workspace.accept_proposal.
func (d *Daemon) acceptProposal(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceAcceptProposalParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	a, err := d.acceptOne(ctx, q)
	if a.w.ID == "" {
		return nil, err
	}
	d.bus.Publish(bus.Event{Type: bus.InboxChanged, ProjectID: a.planner.ProjectID, WorkspaceID: a.planner.ID, SessionID: a.s.ID})
	text := fmt.Sprintf("The person started the workspace %s you proposed (harness %s). Follow it with sulky's tools workspaces, wait and read_answer.",
		a.w.Ref(), a.with)
	if terr := d.tellProposer(a.s, text); terr != nil {
		d.log.Info("tell the proposing agent", "session", a.s.ID, "err", terr)
	}
	return a.w, err
}

// accepted is a proposal acceptOne made a workspace for: the workspace,
// the session that proposed it and its workspace, and the harness words
// the proposer is told ("claude, model haiku, stop plan").
type accepted struct {
	w       store.Workspace
	s       store.Session
	planner store.Workspace
	with    string
}

// acceptOne starts one proposal. A zero accepted.w means nothing was made
// and the proposal is back in the inbox; a workspace made by a start that
// failed later comes back with the error. Telling the proposer and the
// inbox event are the caller's, so several accepts tell it once.
func (d *Daemon) acceptOne(ctx context.Context, q api.WorkspaceAcceptProposalParams) (accepted, error) {
	// Taken first, so of two who accept at once only one starts it.
	pr, err := d.store.TakeWorkspaceProposal(q.Proposal)
	if errors.Is(err, store.ErrNotFound) {
		return accepted{}, &api.Error{Code: api.CodeNotFound, Message: "no workspace proposal " + q.Proposal}
	}
	if err != nil {
		return accepted{}, err
	}
	putBack := func() {
		if _, err := d.store.AddWorkspaceProposal(pr); err != nil {
			d.log.Warn("keep workspace proposal", "proposal", pr.ID, "err", err)
		}
	}
	var req spawnRequest
	if err := json.Unmarshal(pr.Params, &req); err != nil {
		putBack()
		return accepted{}, err
	}
	if h := strings.TrimSpace(q.Harness); h != "" && h != req.Harness {
		// The proposal's model and effort name the proposed harness's.
		req.Harness, req.Model, req.Effort = h, "", ""
	}
	req.Model = cmp.Or(strings.TrimSpace(q.Model), req.Model)
	req.Effort = cmp.Or(strings.TrimSpace(q.Effort), req.Effort)
	req.Name = cmp.Or(strings.TrimSpace(q.Name), req.Name)
	req.Stop = cmp.Or(strings.TrimSpace(q.Stop), req.Stop)
	s, err := d.store.Session(pr.SourceSession)
	if err != nil {
		putBack()
		return accepted{}, err
	}
	planner, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		putBack()
		return accepted{}, err
	}
	if planner.ArchivedAt != 0 {
		// The person decided: what an archived workspace proposed is
		// declined only, so nothing starts that nobody plans for.
		putBack()
		return accepted{}, &api.Error{Code: acp.CodeInvalidParams,
			Message: fmt.Sprintf("%s, which proposed this workspace, was archived: the proposal can only be declined", planner.Ref()),
			Msg:     msg.New(msg.PlannerArchived, "workspace", planner.Ref())}
	}
	proj, err := d.project(planner)
	if err == nil {
		err = d.checkSpawn(ctx, planner, proj, req)
	}
	if err != nil {
		putBack()
		return accepted{}, err
	}
	w, err := d.startSpawned(s, planner, req)
	if err != nil {
		if _, e := d.store.Workspace(w.ID); w.ID == "" || e != nil { // nothing was made: the proposal stays
			putBack()
			return accepted{}, err
		}
	}
	with := cmp.Or(req.Harness, proj.Harness)
	if req.Model != "" {
		with += ", model " + req.Model
	}
	if req.Stop != "" {
		with += ", stop " + req.Stop
	}
	return accepted{w: w, s: s, planner: planner, with: with}, err
}

// acceptProposals starts the proposals one after the other, as
// acceptProposal does each; one that fails stays and does not stop the
// rest. Each proposing session hears once about everything it got, so an
// idle planner is not prompted for the first start and again for the
// rest.
func (d *Daemon) acceptProposals(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceAcceptProposalsParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	ids := q.Proposals
	switch {
	case len(ids) > 0 && q.From != "":
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "give proposals or from, not both"}
	case q.From != "":
		planner, err := d.resolveWS(q.From)
		if err != nil {
			return nil, err
		}
		props, err := d.store.WorkspaceProposals(planner.ID)
		if err != nil {
			return nil, err
		}
		for _, pr := range props {
			ids = append(ids, pr.ID)
		}
		if len(ids) == 0 {
			return nil, &api.Error{Code: api.CodeNotFound, Message: planner.Ref() + " has no open workspace proposals"}
		}
	case len(ids) == 0:
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "give the proposals to start, or from: a planner workspace"}
	}
	res := api.WorkspaceAcceptProposalsResult{Items: []api.WorkspaceAcceptProposalsItem{}}
	var order []string // proposing sessions, in the order they first got a workspace
	got := map[string][]accepted{}
	for _, id := range ids {
		id = strings.TrimPrefix(id, "wsproposal:")
		a, err := d.acceptOne(ctx, api.WorkspaceAcceptProposalParams{Proposal: id})
		item := api.WorkspaceAcceptProposalsItem{Proposal: id, Done: err == nil}
		if err != nil {
			item.Error = err.Error()
			var ae *api.Error
			if errors.As(err, &ae) {
				item.ErrorMsg = ae.Msg
			}
		}
		if a.w.ID != "" {
			item.Workspace = a.w.Ref()
			if _, ok := got[a.s.ID]; !ok {
				order = append(order, a.s.ID)
			}
			got[a.s.ID] = append(got[a.s.ID], a)
		}
		res.Items = append(res.Items, item)
	}
	for _, sid := range order {
		as := got[sid]
		d.bus.Publish(bus.Event{Type: bus.InboxChanged, ProjectID: as[0].planner.ProjectID, WorkspaceID: as[0].planner.ID, SessionID: sid})
		var text string
		if len(as) == 1 {
			text = fmt.Sprintf("The person started the workspace %s you proposed (harness %s). Follow it with sulky's tools workspaces, wait and read_answer.",
				as[0].w.Ref(), as[0].with)
		} else {
			var each []string
			for _, a := range as {
				each = append(each, fmt.Sprintf("%s (harness %s)", a.w.Ref(), a.with))
			}
			text = fmt.Sprintf("The person started %d workspaces you proposed: %s. Follow them with sulky's tools workspaces, wait and read_answer.",
				len(as), strings.Join(each, ", "))
		}
		if terr := d.tellProposer(as[0].s, text); terr != nil {
			d.log.Info("tell the proposing agent", "session", sid, "err", terr)
		}
	}
	return res, nil
}

// tellProposer sends the agent that proposed something a prompt after its
// running turn; what it is told meanwhile joins that prompt (queueNotice).
// When that session has ended, the newest session of its workspace hears
// it if it runs.
func (d *Daemon) tellProposer(s store.Session, text string) error {
	if s.EndedAt != 0 {
		latest, err := d.store.LatestSession(s.WorkspaceID)
		if err != nil || latest.EndedAt != 0 {
			return &api.Error{Code: acp.CodeInvalidParams,
				Message: fmt.Sprintf("the session that proposed it (%s) has ended: decline without a reason, or reclaim it first", s.ID),
				Msg:     msg.New(msg.ProposerEnded, "session", s.ID)}
		}
		s = latest
	}
	return d.queueNotice(s, text)
}

// declineWorkspace drops a proposed workspace; with a reason the agent
// that proposed it is told first (it stays when that fails).
func (d *Daemon) declineWorkspace(id, reason string) error {
	pr, err := d.store.WorkspaceProposal(id)
	if err != nil {
		return err
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		var req spawnRequest
		_ = json.Unmarshal(pr.Params, &req)
		s, err := d.store.Session(pr.SourceSession)
		if err != nil {
			return err
		}
		text := fmt.Sprintf("I declined your proposal to start the workspace %q. Reason: %s", proposalTitle(req), reason)
		if err := d.tellProposer(s, text); err != nil {
			return err
		}
	}
	_, err = d.store.DeleteWorkspaceProposal(id)
	return err
}

// proposalTitle is what a proposal is shown as: its name, or the one its
// prompt would give.
func proposalTitle(req spawnRequest) string {
	if req.Name != "" {
		return req.Name
	}
	return workspace.Slug(req.Prompt)
}

// wsProposalEntries are the inbox entries of the proposed workspaces:
// each under the proposing agent's workspace and session.
func (d *Daemon) wsProposalEntries(rows []store.BoardRow) []api.InboxEntry {
	props, err := d.store.WorkspaceProposals("")
	if err != nil || len(props) == 0 {
		return nil
	}
	var out []api.InboxEntry
	for _, p := range props {
		var req spawnRequest
		if json.Unmarshal(p.Params, &req) != nil {
			continue
		}
		e := api.InboxEntry{ID: wsProposalEntry(p.ID), ProjectID: p.ProjectID, ProjectName: p.ProjectID, SessionID: p.SourceSession, Since: p.CreatedAt,
			Review: &api.InboxReview{Kind: api.ReviewWorkspaceProposed, Proposal: p.ID, Title: proposalTitle(req), Body: req.Prompt,
				Harness: req.Harness, Model: req.Model, Effort: req.Effort, Place: api.PlaceNew, Base: req.Base, Stop: req.Stop}}
		if !d.projectHasGit(p.ProjectID) {
			e.Review.Place, e.Review.Base = api.PlaceDirect, ""
		}
		if s, err := d.store.Session(p.SourceSession); err == nil {
			e.State, e.Harness, e.Ended = s.State, s.Harness, s.EndedAt != 0
			for _, r := range rows {
				if r.Workspace.ID == s.WorkspaceID {
					e.Workspace, e.ProjectName = r.Workspace.Ref(), r.Project.Name
				}
			}
			// Live from the store: an archived planner's proposal is
			// declined only.
			if w, err := d.store.Workspace(s.WorkspaceID); err == nil {
				e.Workspace = cmp.Or(e.Workspace, w.Ref())
				e.Review.PlannerArchived = w.ArchivedAt != 0
			}
		}
		out = append(out, e)
	}
	return out
}

// workspaceChildren is workspace.children.
func (d *Daemon) workspaceChildren(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceChildrenParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	s, planner, _, err := d.planner(q.Session)
	if err != nil {
		return nil, err
	}
	res := api.WorkspaceChildrenResult{Proposals: []api.WorkspaceProposalInfo{}, Children: []api.WorkspaceChild{}}
	props, err := d.store.WorkspaceProposals(s.WorkspaceID)
	if err != nil {
		return nil, err
	}
	for _, p := range props {
		var req spawnRequest
		if json.Unmarshal(p.Params, &req) != nil {
			continue
		}
		res.Proposals = append(res.Proposals, api.WorkspaceProposalInfo{ID: p.ID, SourceSession: p.SourceSession, Name: req.Name, Harness: req.Harness,
			Model: req.Model, Effort: req.Effort, Prompt: req.Prompt, Base: req.Base, Stop: req.Stop, CreatedAt: p.CreatedAt, PlannerArchived: planner.ArchivedAt != 0})
	}
	kids, err := d.store.SpawnedWorkspaces(s.WorkspaceID)
	if err != nil {
		return nil, err
	}
	for _, w := range kids {
		res.Children = append(res.Children, d.child(w))
	}
	return res, nil
}

// child describes a workspace an agent started, with its newest session.
func (d *Daemon) child(w store.Workspace) api.WorkspaceChild {
	c := api.WorkspaceChild{Workspace: w.Ref(), Title: w.Title, SpawnedBy: w.SpawnedBy, State: w.State, StateDetail: w.StateDetail, StartPending: w.StartPending}
	liveBranches(&w)
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		if c.Branch == "" {
			c.Branch = r.Branch
		}
		if r.PRNumber > 0 {
			c.PRs = append(c.PRs, api.RepoPR{Repo: r.RepoID, Number: r.PRNumber, URL: r.PRURL, State: r.PRState})
		}
	}
	s, err := d.store.LatestSession(w.ID)
	if err != nil {
		return c
	}
	c.SessionID, c.SessionState, c.SessionSince = s.ID, s.State, s.StateSince
	if s.EndedAt != 0 {
		c.SessionState = attention.Stopped
	}
	c.Harness, c.Model, c.Stop, c.PromptsQueued = s.Harness, s.Model, s.Stop, len(s.PromptsQueued)
	c.LastAnswer, c.LastError = cut(s.LastSummary, 300), s.LastError
	return c
}

// cut shortens s to at most n bytes, at a rune boundary, marked with "…".
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// sender is how a prompt names the agent of session id that sent it: the
// session, its workspace and that workspace's title now.
func (d *Daemon) sender(id string) (*attention.EntryFrom, error) {
	s, err := d.store.Session(id)
	if err != nil {
		return nil, err
	}
	w, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		return nil, err
	}
	return &attention.EntryFrom{Session: s.ID, Workspace: w.Ref(), Title: w.Title}, nil
}

// promptSender checks session.prompt's from (sulky's tool send_prompt):
// a prompt goes out as an agent's only from an agent of the workspace
// that started the target's workspace, so a client cannot put a prompt in
// any agent's mouth. Empty: the person's.
func (d *Daemon) promptSender(target store.Session, from string) (*attention.EntryFrom, error) {
	if from == "" {
		return nil, nil
	}
	f, err := d.resolveSession(api.Target{Session: from})
	if errors.Is(err, store.ErrNotFound) {
		return nil, invalid("no session %s to send the prompt as", from)
	}
	if err != nil {
		return nil, err
	}
	w, err := d.store.Workspace(target.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if w.SpawnedBy == "" {
		return nil, invalid("%s was not started by an agent, so no agent sends it prompts as itself", w.Ref())
	}
	planner, err := d.store.Session(w.SpawnedBy)
	if err != nil {
		return nil, err
	}
	if planner.WorkspaceID != f.WorkspaceID {
		return nil, invalid("session %s is not in the workspace that started %s", f.ID, w.Ref())
	}
	return d.sender(f.ID)
}
