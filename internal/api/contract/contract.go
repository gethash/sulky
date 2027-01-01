// Package contract describes the daemon API for clients in other languages
// (the macOS app): every method with its parameter and result type, the
// notifications, the event types with their data, and the constants a
// client compares against. From it, `make api` generates api/schema.json
// (JSON Schema) and api/swift/SulkyAPI.swift (Codable types); a test fails
// when they no longer match the Go types.
//
// internal/api/types.go stays the source of truth: this package only adds
// what Go's types do not say – which types belong to which method.
package contract

import (
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// Empty is a result without content ({}), or the parameters of a method
// that takes none.
type Empty struct{}

// Method is one API method. Params nil: the method takes none.
type Method struct {
	Name   string
	Params any
	Result any
}

// Methods lists every method of internal/api/types.go. A method that fails
// part-way sends what it got done as error.data, in the shape of Result.
var Methods = []Method{
	{api.MVersion, nil, api.VersionResult{}},
	{api.MStatus, nil, api.StatusResult{}},
	{api.MInboxList, api.InboxListParams{}, api.InboxResult{}},
	{api.MInboxSnooze, api.InboxSnoozeParams{}, api.InboxResult{}},
	{api.MInboxAcknowledge, api.InboxEntryParams{}, api.InboxResult{}},
	{api.MInboxSendBack, api.InboxSendBackParams{}, api.InboxResult{}},
	{api.MDigest, api.DigestParams{}, api.DigestResult{}},
	{api.MAccountUsage, nil, api.AccountUsageResult{}},
	{api.MSystemCheck, api.SystemCheckParams{}, api.SystemCheckResult{}},
	{api.MSystemLog, api.SystemLogParams{}, api.SystemLogResult{}},
	{api.MSystemLogStop, api.SystemLogStopParams{}, Empty{}},
	{api.MConfigPath, nil, api.ConfigPathResult{}},
	{api.MConfigSetPath, api.ConfigSetPathParams{}, api.ConfigPathResult{}},
	{api.MConfigReload, nil, Empty{}},
	{api.MNotifyClaim, nil, api.NotifyClaimResult{}},
	{api.MSubscribe, api.SubscribeParams{}, api.SubscribeResult{}},
	{api.MUnsubscribe, api.SubscribeParams{}, Empty{}},

	{api.MProjectList, nil, []store.Project{}},
	{api.MProjectAdd, api.ProjectAddParams{}, store.Project{}},
	{api.MProjectConfig, api.ProjectRef{}, api.ProjectConfig{}},
	{api.MProjectUpdate, api.ProjectUpdateParams{}, api.ProjectConfig{}},
	{api.MProjectAddRepo, api.ProjectAddRepoParams{}, api.ProjectConfig{}},
	{api.MProjectRemoveRepo, api.ProjectRemoveRepoParams{}, api.ProjectConfig{}},
	{api.MProjectRemove, api.ProjectRemoveParams{}, api.ProjectRemoveResult{}},
	{api.MProjectLayout, nil, api.ProjectLayout{}},
	{api.MProjectArrange, api.ProjectArrangeParams{}, api.ProjectLayout{}},
	{api.MProjectCheck, api.WorkspaceRef{}, []harness.Finding{}},
	{api.MProjectUsage, api.ProjectUsageParams{}, api.ProjectUsageResult{}},
	{api.MProjectActivity, api.ProjectActivityParams{}, api.ProjectActivityResult{}},
	{api.MFSDirs, api.FSDirsParams{}, api.FSDirsResult{}},
	{api.MProjectInspect, api.ProjectInspectParams{}, api.ProjectInspectResult{}},
	{api.MProjectClone, api.ProjectCloneParams{}, api.ProjectCloneResult{}},
	{api.MProjectCloneCancel, api.ProjectCloneRef{}, Empty{}},

	{api.MWorkspaceList, api.WorkspaceListParams{}, []store.Workspace{}},
	{api.MWorkspaceCreate, api.WorkspaceCreateParams{}, store.Workspace{}},
	{api.MWorkspaceCreateMany, api.WorkspaceCreateManyParams{}, api.WorkspaceCreateManyResult{}},
	{api.MWorkspaceSetup, api.WorkspaceRef{}, store.Workspace{}},
	{api.MWorkspaceRun, api.WorkspaceRunParams{}, terminal.Info{}},
	{api.MWorkspaceOpen, api.WorkspaceOpenParams{}, api.WorkspaceOpenResult{}},
	{api.MWorkspaceDiff, api.WorkspaceDiffParams{}, []workspace.RepoDiff{}},
	{api.MWorkspaceCommits, api.WorkspaceCommitsParams{}, api.WorkspaceCommitsResult{}},
	{api.MWorkspaceFiles, api.WorkspaceFilesParams{}, api.WorkspaceFilesResult{}},
	{api.MWorkspaceFile, api.WorkspaceFileParams{}, workspace.FileContent{}},
	{api.MWorkspaceBlob, api.WorkspaceBlobParams{}, api.WorkspaceBlobResult{}},
	{api.MWorkspaceArchive, api.WorkspaceArchiveParams{}, api.WorkspaceArchiveResult{}},
	{api.MWorkspacePurge, api.WorkspacePurgeParams{}, api.WorkspacePurgeResult{}},
	{api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{}, api.WorkspaceArchiveCheckResult{}},
	{api.MWorkspaceCommit, api.WorkspaceCommitParams{}, api.WorkspaceCommitResult{}},
	{api.MWorkspaceCommitCheck, api.WorkspaceCommitParams{}, api.WorkspaceCommitResult{}},
	{api.MWorkspacePush, api.WorkspaceRef{}, api.WorkspacePushResult{}},
	{api.MProjectFetch, api.ProjectFetchParams{}, api.ProjectFetchResult{}},
	{api.MWorkspacePR, api.WorkspacePRParams{}, api.WorkspacePRResult{}},
	{api.MWorkspaceConflicts, nil, api.ConflictsResult{}},
	{api.MWorkspacePrune, api.WorkspacePruneParams{}, api.WorkspacePruneResult{}},

	{api.MSessionStart, api.SessionStartParams{}, store.Session{}},
	{api.MSessionGet, api.Target{}, store.Session{}},
	{api.MSessionPrompt, api.SessionPromptParams{}, store.Session{}},
	{api.MSessionCancel, api.Target{}, store.Session{}},
	{api.MSessionCancelSubagent, api.SessionCancelSubagentParams{}, store.Session{}},
	{api.MSessionStop, api.Target{}, store.Session{}},
	{api.MSessionEvents, api.SessionEventsParams{}, api.SessionEventsResult{}},
	{api.MSessionTranscript, api.SessionTranscriptParams{}, api.SessionTranscriptResult{}},
	{api.MSessionToolOutput, api.SessionToolOutputParams{}, api.SessionToolOutputResult{}},
	{api.MSessionImage, api.SessionImageParams{}, api.SessionImageResult{}},
	{api.MSessionOutline, api.SessionOutlineParams{}, api.SessionOutlineResult{}},
	{api.MSessionHandoff, api.Target{}, supervisor.HandoffResult{}},
	{api.MSessionReclaim, api.Target{}, supervisor.ReclaimResult{}},
	{api.MSessionOptions, api.Target{}, api.SessionOptionsResult{}},
	{api.MSessionConfigure, api.SessionConfigureParams{}, api.SessionConfigureResult{}},
	{api.MSessionCommands, api.Target{}, api.SessionCommandsResult{}},
	{api.MSessionSearch, api.SessionSearchParams{}, api.SessionSearchResult{}},
	{api.MSessionUnqueue, api.SessionUnqueueParams{}, store.Session{}},
	{api.MSessionContextHistory, api.Target{}, api.SessionContextHistoryResult{}},

	{api.MApprovalList, api.ApprovalListParams{}, []store.Approval{}},
	{api.MApprovalDecide, api.ApprovalDecideParams{}, store.Approval{}},
	{api.MApprovalAnswer, api.ApprovalAnswerParams{}, store.Approval{}},

	{api.MTerminalOpen, api.TerminalOpenParams{}, terminal.Info{}},
	{api.MTerminalList, api.WorkspaceRef{}, []terminal.Info{}},
	{api.MTerminalAttach, api.TerminalAttachParams{}, api.TerminalAttachResult{}},
	{api.MTerminalDetach, api.TerminalID{}, Empty{}},
	{api.MTerminalWrite, api.TerminalWriteParams{}, Empty{}},
	{api.MTerminalResize, api.TerminalResizeParams{}, api.TerminalResizeResult{}},
	{api.MTerminalRead, api.TerminalID{}, api.TerminalReadResult{}},
	{api.MSessionReadTerminal, api.SessionReadTerminalParams{}, api.SessionReadTerminalResult{}},
	{api.MTerminalKill, api.TerminalID{}, terminal.Info{}},

	{api.MHarnessList, nil, []api.HarnessInfo{}},
	{api.MHarnessUpdate, api.HarnessUpdateParams{}, api.HarnessUpdateResult{}},
	{api.MWorkspaceProposePR, api.WorkspaceProposePRParams{}, api.WorkspaceProposePRResult{}},
	{api.MWorkspaceSpawn, api.WorkspaceSpawnParams{}, api.WorkspaceSpawnResult{}},
	{api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{}, store.Workspace{}},
	{api.MWorkspaceAcceptProposals, api.WorkspaceAcceptProposalsParams{}, api.WorkspaceAcceptProposalsResult{}},
	{api.MWorkspaceChildren, api.WorkspaceChildrenParams{}, api.WorkspaceChildrenResult{}},
	{api.MForgeStatus, api.ForgeStatusParams{}, api.ForgeStatusResult{}},
	{api.MHarnessSetKey, api.HarnessKeyParams{}, api.HarnessInfo{}},
	{api.MHarnessDeleteKey, api.HarnessKeyParams{}, api.HarnessInfo{}},
	{api.MForgeSetToken, api.ForgeTokenParams{}, api.ForgeStatusResult{}},
	{api.MForgeLogout, api.ForgeTokenParams{}, api.ForgeStatusResult{}},

	{api.MPolicyList, api.ProjectRef{}, api.PolicyListResult{}},
	{api.MPolicyAdd, api.PolicyAddParams{}, api.PolicyListResult{}},
	{api.MPolicyUpdate, api.PolicyUpdateParams{}, api.PolicyListResult{}},
	{api.MPolicyRemove, api.PolicyRemoveParams{}, api.PolicyListResult{}},
	{api.MPolicyMove, api.PolicyMoveParams{}, api.PolicyListResult{}},
	{api.MPolicyTest, api.PolicyTestParams{}, api.PolicyTestResult{}},
	{api.MConfigNotify, nil, api.NotifyConfig{}},
	{api.MConfigSetNotify, api.NotifyPatch{}, api.NotifyConfig{}},
	{api.MNotifyTest, api.NotifyTestParams{}, api.NotifyTestResult{}},
	{api.MConfigDaemon, nil, api.DaemonConfig{}},
	{api.MConfigSetDaemon, api.DaemonPatch{}, api.DaemonConfig{}},
	{api.MConfigEditor, nil, api.EditorConfig{}},
	{api.MConfigSetEditor, api.EditorPatch{}, api.EditorConfig{}},
	{api.MSessionRequeue, api.SessionRequeueParams{}, store.Session{}},
	{api.MWorkspaceGrep, api.WorkspaceGrepParams{}, api.WorkspaceGrepResult{}},
	{api.MSessionFilesRead, api.Target{}, api.SessionFilesReadResult{}},
	{api.MSessionSubagents, api.Target{}, api.SessionSubagentsResult{}},
	{api.MSessionFork, api.SessionForkParams{}, api.SessionForkResult{}},
	{api.MProjectBranches, api.ProjectBranchesParams{}, api.ProjectBranchesResult{}},
	{api.MWorkspaceRename, api.WorkspaceRenameParams{}, store.Workspace{}},
	{api.MWorkspaceSessions, api.WorkspaceSessionsParams{}, api.WorkspaceSessionsResult{}},
	{api.MWorkspaceRestore, api.WorkspaceRestoreParams{}, api.WorkspaceRestoreResult{}},
	{api.MTerminalRename, api.TerminalRenameParams{}, terminal.Info{}},
	{api.MWorkspaceHistory, api.WorkspaceHistoryParams{}, api.WorkspaceHistoryResult{}},
	{api.MWorkspaceWatch, api.WorkspaceWatchParams{}, Empty{}},
	{api.MWorkspaceFileHistory, api.WorkspaceFileHistoryParams{}, api.FileHistory{}},
	{api.MCancel, api.CancelParams{}, Empty{}},
	{api.MUploadBegin, api.UploadBeginParams{}, api.UploadBeginResult{}},
	{api.MUploadPut, api.UploadPutParams{}, api.UploadPutResult{}},
	{api.MUploadCommit, api.UploadCommitParams{}, api.UploadCommitResult{}},
	{api.MUploadAbort, api.UploadAbortParams{}, Empty{}},
	{api.MUploadDelete, api.UploadDeleteParams{}, Empty{}},
}

// Notification is a message the daemon sends without being asked.
type Notification struct {
	Name   string
	Params any
}

var Notifications = []Notification{
	{api.NEvent, api.Event{}},
	{api.NTerminalOutput, api.TerminalOutput{}},
	{api.NTerminalExit, api.TerminalExit{}},
	{api.NSystemLogLines, api.SystemLogLines{}},
}

// EventType is one bus event type and what its data holds. Data nil: none.
// Any: JSON whose shape is not part of the contract (refetch instead).
type EventType struct {
	Name string
	Data any
	Doc  string
}

// Any marks data whose shape is not part of the contract.
type Any struct{}

var Events = []EventType{
	{bus.SessionStateChanged, supervisor.StateSnapshot{}, "a session's state; topics all, project, session"},
	{bus.SessionSummary, "", "the session's last line; topics all, project, session"},
	{bus.SessionEvent, supervisor.SessionEventData{}, "one log entry, for live transcripts; topic session only"},
	{bus.SessionStarted, nil, "a session was started or reclaimed"},
	{bus.SessionOptionsChanged, attention.OptionsView{}, "model, mode, effort or another option changed, by sulky or by the agent"},
	{bus.SessionCommandsChanged, attention.CommandsView{}, "the agent's slash commands and skills changed"},
	{bus.SessionReport, supervisor.SessionReport{}, "the agent reported new context fill, cost or title for the session"},
	{bus.SessionQueued, api.SessionQueued{}, "the held prompts changed (prompts, in order): one was held back, edited, moved, sent or dropped; queued_for, after_turn and text describe the first (all empty: none held)"},
	{bus.SessionTurn, supervisor.StateSnapshot{}, "a turn started or ended without a state change (turn_started_at); topics all, project, session"},
	{bus.SessionHistory, nil, "new rows in session.context_history – refetch"},
	{bus.InboxChanged, nil, "an inbox entry was snoozed or acknowledged, or came back – refetch inbox.list"},
	{bus.ApprovalOpened, store.Approval{}, "a permission request waits"},
	{bus.ApprovalDecided, map[string]string{}, `{"id", "decision"}: a request was answered or cancelled`},
	{bus.WorkspaceCreated, store.Workspace{}, "a workspace was created"},
	{bus.WorkspaceChanged, Any{}, `the workspace (state, setup, archive), {"terminal": TerminalInfo}, {"git": ref} (new git facts: ahead, behind, change size) or {"refs": ref} (a ref of the workspace's repos moved – a commit, checkout, fetch or push; sent only while a client holds a workspace.watch lease on it) – refetch`},
	{bus.ConflictsChanged, map[string][]workspace.Conflict{}, "overlapping changes by workspace ref"},
	{bus.WorkspaceGitChecked, nil, "Git check completed without changing board facts; refetch status for the workspace check revisions"},
	{bus.ProjectChanged, nil, "config.toml was reloaded – refetch"},
	{bus.ProjectCloneProgress, api.CloneProgress{}, "a project.clone is at this phase and percentage; topic all"},
	{bus.ProjectCloneDone, api.CloneDone{}, "a project.clone ended: the project was added, it failed or it was cancelled (the partial folder is removed); topic all"},
	{bus.AccountUsage, nil, "a harness reported new plan windows – refetch account.usage"},
	{bus.Warning, "", "a warning for a session (e.g. a model the agent does not offer)"},
	{bus.Notification, api.Notification{}, "a notification the daemon decided to send; topic notify only"},
	{bus.Resync, nil, "this client lost events – take a fresh snapshot"},
	{bus.SessionPlan, supervisor.SessionPlan{}, "the agent sent a new plan (store.Session.plan); topics all, project, session"},
	{bus.SessionSubagent, attention.Subagent{}, "a subagent started, changed or ended (without prompt and report: session.subagents has them); topics all, project, session"},
	{bus.SessionFiles, map[string]int64{}, `{"seq"}: new rows in session.files_read (a read or edit tool call completed, or a shell call's writes were recorded after it ended) – refetch; topics all, session`},
}

// ErrorCodes are every JSON-RPC error code the daemon answers with: its
// own and the standard ones, so a client takes them all from here.
var ErrorCodes = []struct {
	Name string
	Code int
	Doc  string
}{
	{"app", api.CodeApp, "a method failed; error.data may hold what it got done (the result type), only when it got something done"},
	{"notFound", api.CodeNotFound, "the project, workspace, session, approval, terminal, repo or other thing the call named does not exist"},
	{"confirm", api.CodeConfirm, "the change needs the person's say (it would stop approval requests in a project with approvals = \"ask\", remove a project with work in it, rewind files, purge an archive): ask the person, then send it again with confirm; a refusal confirm cannot lift never has this code"},
	{"parseError", api.CodeParseError, "a request line that is no JSON"},
	{"invalidRequest", api.CodeInvalidRequest, "a request over the size a daemon reads; the connection ends"},
	{"methodNotFound", api.CodeMethodNotFound, "the daemon does not know the method: it is older than the client"},
	{"invalidParams", api.CodeInvalidParams, "params that do not decode, or a call the daemon refuses as wrong; error.data may carry error_message"},
	{"internalError", api.CodeInternalError, "a result that does not encode, or a handler that failed unexpectedly"},
}

// Const is a named string value a client compares against.
type Const struct {
	Name, Value string
}

// Constants groups the string values of the contract.
var Constants = []struct {
	Group  string
	Doc    string
	Values []Const
}{
	{"SessionState", "states of a session (InboxEntry.state may also be setupFailed)", []Const{
		{"starting", attention.Starting}, {"running", attention.Running}, {"needsApproval", attention.NeedsApproval},
		{"awaitingInput", attention.AwaitingInput}, {"rateLimited", attention.RateLimited}, {"stalled", attention.Stalled},
		{"error", attention.Error}, {"external", attention.External}, {"stopped", attention.Stopped},
		{"setupFailed", attention.SetupFailed},
	}},
	{"WorkspaceState", "states of a workspace", []Const{
		{"ready", store.WSReady}, {"settingUp", store.WSSettingUp}, {"error", store.WSError}, {"archived", store.WSArchived},
	}},
	{"Decision", "approval.decide decisions and notification actions", []Const{
		{"allowOnce", "allow_once"}, {"allowAlways", "allow_always"}, {"rejectOnce", "reject_once"}, {"rejectAlways", "reject_always"},
		{"reply", api.ActionReply},
	}},
	{"OptionKind", "SessionOption.kind", []Const{
		{"model", attention.OptionModel}, {"mode", attention.OptionMode}, {"effort", attention.OptionEffort}, {"other", attention.OptionOther},
	}},
	{"PolicyAction", "Policy.action and PolicyTestResult.action", []Const{
		{"allow", attention.ActionAllow}, {"deny", attention.ActionDeny}, {"ask", attention.ActionAsk},
	}},
	{"RuleOutcome", "RuleCheck.outcome: how a rule fared in policy.test; outside and asks only for the stop's entry", []Const{
		{"kind", attention.CheckKind}, {"command", attention.CheckCommand}, {"path", attention.CheckPath},
		{"tool", attention.CheckTool}, {"chained", attention.CheckChained}, {"match", attention.CheckMatch},
		{"outside", attention.CheckOutside}, {"asks", attention.CheckAsks},
	}},
	{"ForgeType", "ForgeAccount.forge, WorkspaceRepo.forge and RepoPR.forge", []Const{
		{"github", config.ForgeGitHub}, {"gitlab", config.ForgeGitLab}, {"forgejo", config.ForgeForgejo},
	}},
	{"NotifySendStatus", "NotifySend.status", []Const{
		{"sent", "sent"}, {"skipped", "skipped"}, {"failed", "failed"},
	}},
	{"CheckStatus", "system.check item statuses, in increasing severity", []Const{
		{"ok", api.CheckOK}, {"info", api.CheckInfo}, {"warn", api.CheckWarn}, {"error", api.CheckError},
	}},
	{"Topic", "subscribe topics; project and session take an id: project:<id>, session:<id>", []Const{
		{"all", "all"}, {"notify", "notify"}, {"projectPrefix", "project:"}, {"sessionPrefix", "session:"},
	}},
	{"QueueAfter", "QueuedPrompt.after: what a held prompt waits for", []Const{
		{"turn", api.QueueAfterTurn}, {"reset", api.QueueAfterReset},
	}},
	{"StopID", "Stop.id, session.configure stop, ProjectConfig.default_stop: the ring's stops in order", []Const{
		{"plan", config.StopPlan}, {"ask", config.StopAsk}, {"edits", config.StopEdits}, {"auto", config.StopAuto},
	}},
	{"ForkMethod", "SessionForkResult.method: how the fork got the conversation", []Const{
		{"turn", api.ForkMethodTurn}, {"whole", api.ForkMethodWhole}, {"transcript", api.ForkMethodTranscript}, {"new", api.ForkMethodNew},
	}},
	{"Place", "workspace.create place: where a new workspace works", []Const{
		{"new", api.PlaceNew}, {"branch", api.PlaceBranch}, {"direct", api.PlaceDirect},
	}},
	{"DiffScope", "workspace.diff scope: what is compared", []Const{
		{"base", api.DiffBase}, {"uncommitted", api.DiffUncommitted}, {"turn", api.DiffTurn}, {"session", api.DiffSession}, {"commit", api.DiffCommit}, {"commits", api.DiffCommits},
	}},
	{"WorkspaceKind", "Workspace.kind", []Const{
		{"main", store.KindMain}, {"worktree", store.KindWorktree}, {"direct", store.KindDirect},
	}},
	{"Branching", "ProjectConfig.branching: where a project's new workspaces work by default", []Const{
		{"new", config.BranchingNew}, {"pick", config.BranchingPick}, {"direct", config.BranchingDirect},
	}},
	{"AgentWorkspaces", "ProjectConfig.agent_workspaces: what an agent's start_workspace does", []Const{
		{"propose", config.AgentWorkspacesPropose}, {"start", config.AgentWorkspacesStart}, {"off", config.AgentWorkspacesOff},
	}},
	{"SubagentStatus", "Subagent.status and Entry.agent_status; unknown: the harness does not say (no child-session protocol, or its process is gone)", []Const{
		{"running", attention.SubagentRunning}, {"waits", attention.SubagentWaits}, {"done", attention.SubagentDone},
		{"failed", attention.SubagentFailed}, {"cancelled", attention.SubagentCancelled}, {"unknown", attention.SubagentUnknown},
	}},
}
