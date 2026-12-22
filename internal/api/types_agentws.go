package api

import "github.com/gethash/sulky/internal/msg"

// ---- agents that start workspaces (sulky's orchestration tools) ----

// A planning agent proposes or starts workspaces with any harness, model
// and first prompt, prompts them, waits for them and reads their answers.
// One level only: a workspace an agent started (store.Workspace.SpawnedBy)
// cannot start workspaces itself. The project's agent_workspaces decides
// whether a start waits for the person (propose, the default) or runs at
// once (start); off refuses it. In a project with approvals = "ask" whose
// planner runs on a harness that runs MCP tools without asking
// (ask_skips_mcp), start counts as propose.
const (
	// MWorkspaceSpawn is what sulky's MCP tool start_workspace calls.
	// Proposed: it waits in the inbox (entry "wsproposal:<id>", review
	// workspace_proposed) until workspace.accept_proposal starts it or
	// inbox.acknowledge declines it. Started: the workspace exists and its
	// first session starts once it is ready (a held start, like
	// workspace.create with a prompt).
	MWorkspaceSpawn = "workspace.spawn" // params WorkspaceSpawnParams; result WorkspaceSpawnResult
	// MWorkspaceAcceptProposal starts a proposed workspace, with another
	// harness, model or name when the person picks one; the agent that
	// proposed it is told after its turn.
	MWorkspaceAcceptProposal = "workspace.accept_proposal" // params WorkspaceAcceptProposalParams; result store.Workspace
	// MWorkspaceAcceptProposals starts several proposed workspaces as the
	// agents proposed them, one after the other: those given, or every
	// open proposal of one planner workspace. One that fails is reported
	// and stays; it does not stop the others. Each proposer is told once,
	// about all it got.
	MWorkspaceAcceptProposals = "workspace.accept_proposals" // params WorkspaceAcceptProposalsParams; result WorkspaceAcceptProposalsResult
	// MWorkspaceChildren lists what the agents of a session's workspace
	// proposed and started: proposals waiting for the person and the
	// active workspaces with their newest session.
	MWorkspaceChildren = "workspace.children" // params WorkspaceChildrenParams; result WorkspaceChildrenResult
)

// SpawnBaseParent as WorkspaceSpawnParams.base: the new workspace branches
// from the branch of the planner's workspace (what it committed is there),
// resolved when the workspace is created.
const SpawnBaseParent = "parent"

// WorkspaceSpawnParams: the session whose agent asks, and the workspace
// it wants. Harness empty: the project's; model and effort empty: the
// project's with the project's harness, else the harness's own. Name
// empty: one made from the prompt. Base empty: each repo's default
// branch; "parent" (SpawnBaseParent): the planner's branch; else a branch
// to branch from. Stop is the stop the new agent starts in (plan, ask,
// edits, auto); empty: as a start by the person, the project's stop with
// the project's harness, else the harness's own mode. In a project with
// approvals = "ask" edits and auto are refused; under agent_workspaces =
// "start" edits or auto above the project's stop (none counts as ask)
// waits for the person as a proposal.
type WorkspaceSpawnParams struct {
	Session string `json:"session"`
	Name    string `json:"name,omitempty"`
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Prompt  string `json:"prompt"`
	Base    string `json:"base,omitempty"`
	Stop    string `json:"stop,omitempty"`
}

// WorkspaceSpawnResult: Proposal is the proposal's id when it waits for
// the person (Started false); Workspace the new workspace's ref when it
// was created (Started true). Note says what happens next, for the agent.
// Limit is set when agent_workspaces = start proposed it anyway, because
// the planner already has that many started workspaces that are not
// archived (max_agent_workspaces). Stop is set when agent_workspaces =
// start proposed it anyway because the stop asked for (edits, auto)
// answers more by itself than the project's stop: it names that stop.
type WorkspaceSpawnResult struct {
	Proposal  string `json:"proposal,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Started   bool   `json:"started"`
	Note      string `json:"note,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Stop      string `json:"stop,omitempty"`
}

// WorkspaceAcceptProposalParams: Harness, Model, Effort, Name and Stop
// replace the proposal's when set. Another harness drops the proposal's
// model and effort (they name the proposed harness's), unless given here
// too; the stop stays, since every harness has the same stops. In a
// project with approvals = "ask" edits and auto are refused, also when the
// agent proposed them.
type WorkspaceAcceptProposalParams struct {
	Proposal string `json:"proposal"`
	Harness  string `json:"harness,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
	Name     string `json:"name,omitempty"`
	Stop     string `json:"stop,omitempty"`
}

// WorkspaceAcceptProposalsParams names the proposals to start: Proposals
// (ids as in WorkspaceProposalInfo, without "wsproposal:"), or From, a
// planner workspace ref whose open proposals all start, oldest first.
// Exactly one of the two.
type WorkspaceAcceptProposalsParams struct {
	Proposals []string `json:"proposals,omitempty"`
	From      string   `json:"from,omitempty"`
}

// WorkspaceAcceptProposalsResult has one item per proposal, in the order
// they were started.
type WorkspaceAcceptProposalsResult struct {
	Items []WorkspaceAcceptProposalsItem `json:"items"`
}

// WorkspaceAcceptProposalsItem is one proposal of workspace.accept_proposals. Done: its
// workspace was made and its first prompt waits for it to be ready.
// Error says why not; a proposal that made nothing stays in the inbox.
// Workspace is set whenever a workspace was made, also when a later step
// failed.
type WorkspaceAcceptProposalsItem struct {
	Proposal  string       `json:"proposal"`
	Workspace string       `json:"workspace,omitempty"`
	Done      bool         `json:"done,omitempty"`
	Error     string       `json:"error,omitempty"`
	ErrorMsg  *msg.Message `json:"error_message,omitempty"`
}

type WorkspaceChildrenParams struct {
	Session string `json:"session"`
}

// WorkspaceChildrenResult: the proposals of the session's workspace that
// wait for the person, and the active workspaces its agents started,
// oldest first. Both count every session of the planner's workspace, so a
// new session there keeps steering what an earlier one started.
type WorkspaceChildrenResult struct {
	Proposals []WorkspaceProposalInfo `json:"proposals"`
	Children  []WorkspaceChild        `json:"children"`
}

// WorkspaceProposalInfo is a proposed workspace as the agent asked for it
// (Name may be empty: made from the prompt when it starts).
type WorkspaceProposalInfo struct {
	ID            string `json:"id"`
	SourceSession string `json:"source_session"`
	Name          string `json:"name,omitempty"`
	Harness       string `json:"harness,omitempty"`
	Model         string `json:"model,omitempty"`
	Effort        string `json:"effort,omitempty"`
	Prompt        string `json:"prompt"`
	Base          string `json:"base,omitempty"`
	Stop          string `json:"stop,omitempty"`
	CreatedAt     int64  `json:"created_at"`
	// PlannerArchived: the proposing workspace is archived; the proposal
	// can only be declined (InboxReview.PlannerArchived).
	PlannerArchived bool `json:"planner_archived,omitempty"`
}

// WorkspaceChild is a workspace an agent started, with its newest session
// (none yet while its setup runs or its start is held). LastAnswer is the
// last line the agent said (store.Session.LastSummary), cut to 300 bytes;
// session.transcript has it whole.
type WorkspaceChild struct {
	Workspace    string `json:"workspace"` // ref
	Title        string `json:"title,omitempty"`
	SpawnedBy    string `json:"spawned_by"`
	State        string `json:"state"` // the workspace's
	StateDetail  string `json:"state_detail,omitempty"`
	StartPending bool   `json:"start_pending,omitempty"`
	Branch       string `json:"branch,omitempty"` // of its first git repo
	// Session is the newest session: its id, state (a session state;
	// "stopped" once it ended) and when it entered it (unix ms).
	SessionID     string   `json:"session_id,omitempty"`
	SessionState  string   `json:"session_state,omitempty"`
	SessionSince  int64    `json:"session_since,omitempty"`
	Harness       string   `json:"harness,omitempty"`
	Model         string   `json:"model,omitempty"`
	Stop          string   `json:"stop,omitempty"` // the newest session's stop
	PromptsQueued int      `json:"prompts_queued,omitempty"`
	LastAnswer    string   `json:"last_answer,omitempty"`
	LastError     string   `json:"last_error,omitempty"`
	PRs           []RepoPR `json:"prs,omitempty"`
}
