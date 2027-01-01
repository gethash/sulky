package api

import (
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// Times on the wire are integers: unix milliseconds (since, created_at,
// checked_at, archived_before, mtime, from, to, …), except the few fields
// that are unix seconds and stay so: rate_limit_resets_at,
// prompt_queued_for, sent_back_at, InboxSnoozeParams.at and
// SessionQueued.queued_for. Durations are Go duration strings
// (min_interval, stalled_after, conflict_check) or the age form ("14d").
// A new time field is unix milliseconds.

// Method names (the API contract shared by daemon, CLI and future UIs).
const (
	MVersion         = "api.version"
	MStatus          = "status"
	MProjectList     = "project.list"
	MProjectAdd      = "project.add"
	MConfigReload    = "config.reload"
	MWorkspaceList   = "workspace.list"
	MWorkspaceCreate = "workspace.create"
	// MWorkspaceCreateMany creates one workspace of the same name with the
	// same first prompt in each of several projects (or a sidebar group),
	// one after the other; one that fails is reported and does not stop
	// the rest.
	MWorkspaceCreateMany = "workspace.create_many" // params WorkspaceCreateManyParams; result WorkspaceCreateManyResult
	MSessionStart        = "session.start"
	MSessionPrompt       = "session.prompt"
	MSessionCancel       = "session.cancel"
	MSessionStop         = "session.stop"
	MSessionEvents       = "session.events"
	MSessionGet          = "session.get"
	MSessionTranscript   = "session.transcript"
	// MSessionToolOutput is one tool call's output, for a UI that opens a
	// call without paging the whole transcript with output.
	MSessionToolOutput = "session.tool_output"
	// MSessionOutline is the outline of one session's shown run: its
	// turns, each with its prompt and the agent's headings, from the whole
	// log and not only the tail session.transcript pages.
	MSessionOutline   = "session.outline" // params SessionOutlineParams; result SessionOutlineResult
	MSessionHandoff   = "session.handoff"
	MSessionReclaim   = "session.reclaim"
	MInboxList        = "inbox.list"
	MWorkspaceSetup   = "workspace.setup"
	MWorkspaceRun     = "workspace.run"
	MWorkspaceOpen    = "workspace.open"
	MWorkspaceDiff    = "workspace.diff"
	MWorkspaceFiles   = "workspace.files"
	MWorkspaceArchive = "workspace.archive"
	MWorkspacePurge   = "workspace.purge"
	// MWorkspaceArchiveCheck is the archive's dry run. A method of its own,
	// not a flag: a daemon that does not know it answers "method not
	// found" instead of archiving for real.
	MWorkspaceArchiveCheck = "workspace.archive_check"
	// MSessionCancelSubagent cancels one subagent. A method of its own, not
	// a field of session.cancel: a daemon that does not know it answers
	// "method not found" instead of cancelling the whole turn.
	MSessionCancelSubagent = "session.cancel_subagent"
	MTerminalOpen          = "terminal.open"
	MTerminalAttach        = "terminal.attach"
	MTerminalDetach        = "terminal.detach"
	MTerminalWrite         = "terminal.write"
	MTerminalResize        = "terminal.resize"
	MTerminalList          = "terminal.list"
	MTerminalKill          = "terminal.kill"
	MTerminalRead          = "terminal.read" // params TerminalID; result TerminalReadResult
	MApprovalList          = "approval.list"
	MApprovalDecide        = "approval.decide"
	MApprovalAnswer        = "approval.answer" // params ApprovalAnswerParams; result store.Approval
	MSubscribe             = "subscribe"
	MUnsubscribe           = "unsubscribe"
)

// Daemon environment: the PATH for everything the daemon starts.
const (
	MConfigPath    = "config.path"     // no params; result ConfigPathResult
	MConfigSetPath = "config.set_path" // params ConfigSetPathParams; result ConfigPathResult
)

// ConfigSetPathParams stores Path as [daemon] path in config.toml ("" removes
// the override: the daemon goes back to the PATH it was started with).
type ConfigSetPathParams struct {
	Path string `json:"path"`
}

// ConfigPathResult shows [daemon] path and the PATH the daemon uses now.
type ConfigPathResult struct {
	Configured string `json:"configured,omitempty"`
	Effective  string `json:"effective"`
}

// Notifications. The daemon decides when to notify (settle time,
// min_interval, once per state entry, also across restarts) and publishes
// each notification as an event of type "notification" on the topic
// "notify", data Notification. While a connection holds a claim, the
// daemon leaves Notification Center to that client; ntfy is unaffected.
const MNotifyClaim = "notify.claim" // no params; result NotifyClaimResult; the claim ends with the connection

type NotifyClaimResult struct {
	Claims int `json:"claims"` // connections holding a claim, this one included
}

// Notification is the data of a "notification" event.
type Notification struct {
	SessionID string `json:"session_id"` // empty for a failed setup and a proposal
	ProjectID string `json:"project_id"`
	Workspace string `json:"workspace"` // ref
	State     string `json:"state"`     // a session state or attention.SetupFailed; empty for a proposal
	// Review is set for an agent's proposal waiting in the inbox:
	// ReviewWorkspaceProposed (Workspace is the proposing agent's) or
	// ReviewPRProposed. StateSince is then when the newest one it tells
	// of was made.
	Review string `json:"review,omitempty"`
	// StateSince identifies the state entry: a newer notification of the
	// same session replaces an older one.
	StateSince int64  `json:"state_since"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Priority   string `json:"priority"` // high | default
	ApprovalID string `json:"approval_id,omitempty"`
	// Actions a client can offer right in the notification: approval
	// option kinds (allow_once, allow_always, reject_once, reject_always →
	// approval.decide with ApprovalID), a question's options (ActionAnswer)
	// and reply (→ session.prompt).
	Actions []string `json:"actions,omitempty"`
	// ActionTitles names an action by the agent's option where the kind
	// alone would mislead (Approve Plan: which mode “allow” enters); a
	// client shows it instead of its own word for the kind.
	ActionTitles map[string]string `json:"action_titles,omitempty"`
	// Lines says Body line by line in a form clients translate, the
	// approval's CLI hint left out. For an error or a failed setup a line
	// with id msg.Error carries the text sulky has no id for.
	Lines []msg.Message `json:"lines,omitempty"`
	// Test: sent by notify.test, about nothing waiting.
	Test bool `json:"test,omitempty"`
}

// Notification actions besides the approval option kinds. ActionAnswer
// followed by an option's index answers a question of one single choice
// with that option (→ approval.answer with ApprovalID: the first field's id
// and the option's value); ActionTitles names it by the option's label.
const (
	ActionReply  = "reply"
	ActionAnswer = "answer:"
)

// Requirements check: what a fresh machine still needs, for `sulky
// doctor` and the app's first start.
const MSystemCheck = "system.check" // params SystemCheckParams (optional); result SystemCheckResult

// SystemCheckParams: what the check does besides its usual items. Params
// are optional; an older client sends none.
type SystemCheckParams struct {
	// Credentials also asks each project's origin whether git can reach it
	// without a prompt (CredentialCheck). It talks to the network, so it
	// runs only when asked, never on a client's refresh.
	Credentials bool `json:"credentials,omitempty"`
}

type SystemCheckResult struct {
	Daemon string `json:"daemon"` // version
	API    int    `json:"api"`
	Owner  string `json:"owner"` // who started the daemon: install | app | manual
	// Where the daemon runs, for a client connected to a remote one.
	Host string `json:"host"`
	OS   string `json:"os"`   // e.g. "macOS 26.2"
	Arch string `json:"arch"` // e.g. arm64
	// MachineID is an app-specific hash of the daemon machine's id; a
	// client compares it with its own to tell local from remote; empty
	// when unknown.
	MachineID string `json:"machine_id,omitempty"`
	// Home is the daemon user's home directory on its machine.
	Home string `json:"home,omitempty"`
	// UploadMax is the most bytes one uploaded file may be on this daemon
	// (`[daemon] upload_max`, at most the quota), and UploadQuota what one
	// workspace folder may hold in all (`upload_quota`), so a client can
	// refuse a file before it reads it. Absent from older daemons; clients
	// then assume the defaults.
	UploadMax   int64 `json:"upload_max,omitempty"`
	UploadQuota int64 `json:"upload_quota,omitempty"`
	// KeyStore says where this daemon keeps API keys and forge tokens;
	// absent from older daemons.
	KeyStore *KeyStoreInfo `json:"key_store,omitempty"`
	// Credentials is the answer to SystemCheckParams.Credentials, one entry
	// per git repository of each project; absent when not asked.
	Credentials []CredentialCheck `json:"credentials,omitempty"`
	// CredentialsChecked says the daemon ran the check asked for. A daemon
	// that predates the param ignores it and leaves both out: without this
	// a client would read "no repository" where nothing was looked at.
	CredentialsChecked bool        `json:"credentials_checked,omitempty"`
	Items              []CheckItem `json:"items"`
}

// KeyStoreInfo is the store `[daemon] key_store` resolved to.
type KeyStoreInfo struct {
	// Kind is the store in use: keychain, systemd-creds or file.
	Kind string `json:"kind"`
	// Setting is `[daemon] key_store` as configured (auto when unset).
	Setting string `json:"setting"`
	// Path is the folder of the encrypted or plain files on the daemon's
	// machine; absent for the keychain.
	Path string `json:"path,omitempty"`
	// Detail says why auto chose as it did, or why the configured store
	// cannot be used (Error).
	Detail string `json:"detail,omitempty"`
	// Error is set when the configured store cannot be used here; no key
	// can be stored or read until it is fixed.
	Error string `json:"error,omitempty"`
}

// Push access states of a CredentialCheck.
const (
	CredentialOK          = "ok"
	CredentialMissing     = "missing"     // no key, token or login for the remote
	CredentialPassphrase  = "passphrase"  // an ssh key that needs a passphrase no agent holds
	CredentialUnreachable = "unreachable" // no answer from the remote (or no such repository)
	CredentialNoOrigin    = "no_origin"   // the repository has no remote "origin"
)

// CredentialCheck is the result of reading one repository's origin with
// every prompt off (`git ls-remote`): whether a push would find its
// credentials, found without sending anything.
type CredentialCheck struct {
	Project string `json:"project"`
	Repo    string `json:"repo"`
	// Remote is origin's URL without credentials; empty without an origin.
	Remote string `json:"remote,omitempty"`
	State  string `json:"state"`
	// Detail is the line of git's error that says why, for a person.
	Detail string `json:"detail,omitempty"`
}

// CheckItem is one requirement. Fix is a command to run or, failing that,
// what to do.
type CheckItem struct {
	ID     string `json:"id"` // daemon | path | git | node | harness:<name> | cli | shims | leftovers
	Title  string `json:"title"`
	Status string `json:"status"` // ok | info | warn | error
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// Daemon log: the lines of the file the daemon writes with --log
// ($SULKY_HOME/logs/sulky.log), for a client that cannot open it (one
// connected to a daemon on another machine). Every line is redacted (token
// shapes, values named for a key, token, secret or password) and cut at
// 4 KiB, marked with "…". A daemon started without --log answers with an
// error.
const (
	MSystemLog = "system.log" // params SystemLogParams; result SystemLogResult
	// MSystemLogStop ends a follow. One that already ended (its
	// connection closed, the daemon stopping) answers CodeNotFound.
	MSystemLogStop = "system.log.stop" // params SystemLogStopParams; result {}
)

type SystemLogParams struct {
	Lines int `json:"lines,omitempty"` // the last lines; 0: 200, at most 5000
	// Follow: send the lines appended after these as system.log.lines
	// notifications until system.log.stop or the connection ends.
	Follow bool `json:"follow,omitempty"`
}

type SystemLogResult struct {
	Path string `json:"path"` // the log on the daemon's machine
	// Lines, oldest first. When the file holds fewer than asked, the
	// generation before the last rotation (path + ".1") fills up.
	Lines []string `json:"lines"`
	// Truncated: older lines were left out to keep the answer under
	// 1 MiB.
	Truncated bool `json:"truncated,omitempty"`
	// FollowID names the follow (with follow) in its notifications and
	// for system.log.stop. The first notification can, rarely, arrive
	// before this answer.
	FollowID string `json:"follow_id,omitempty"`
}

type SystemLogStopParams struct {
	FollowID string `json:"follow_id"`
}

// SystemLogLines is a system.log.lines notification: lines appended to
// the log, oldest first, at most about 256 KiB together. A log that was
// truncated or replaced is followed again from its start.
type SystemLogLines struct {
	FollowID string   `json:"follow_id"`
	Lines    []string `json:"lines"`
}

// CheckItem statuses, in increasing severity.
const (
	CheckOK    = "ok"
	CheckInfo  = "info"
	CheckWarn  = "warn"
	CheckError = "error"
)

// Harness methods.
const (
	MHarnessList   = "harness.list"
	MHarnessUpdate = "harness.update"
	MProjectCheck  = "project.check" // params WorkspaceRef; result []harness.Finding
)

type HarnessInfo struct {
	Name      string   `json:"name"`
	Command   []string `json:"command"`
	Auth      string   `json:"auth"`
	KeyEnv    string   `json:"key_env,omitempty"`
	KeyStored bool     `json:"key_stored,omitempty"`
	Ask       string   `json:"ask,omitempty"` // how approvals = "ask" is applied
	// AskSkipsMCP is the effective value (config.Harness.SkipsMCP): even
	// with approvals = "ask" the harness runs MCP tools without asking
	// (config ask_skips_mcp, and no valid ask_mcp_env that makes it ask).
	// Its sessions then get no commit tool, and a planner on it proposes
	// workspaces under agent_workspaces = "start".
	AskSkipsMCP bool `json:"ask_skips_mcp,omitempty"`
	// SkipEndsTurn: declining one of the agent's questions ends its turn
	// (config skip_ends_turn; OpenCode).
	SkipEndsTurn bool   `json:"skip_ends_turn,omitempty"`
	Installed    bool   `json:"installed"`
	Path         string `json:"path,omitempty"`
	Version      string `json:"version,omitempty"`
	Error        string `json:"error,omitempty"`
	// Login: where the harness's own login was found ("keychain item …",
	// a file); LoginChecked says whether the harness names a place to look.
	Login        string `json:"login,omitempty"`
	LoginChecked bool   `json:"login_checked,omitempty"`
	// LoginCommand is the command that logs the harness in, to run in a
	// terminal on the daemon's machine (`ssh -t host <command>`); empty
	// when sulky knows none for it.
	LoginCommand []string `json:"login_command,omitempty"`
	// LoginProvider names whom the harness's own login belongs to
	// ("Claude", "ChatGPT"; config login_provider); empty when it can hold
	// several providers' keys (OpenCode).
	LoginProvider string `json:"login_provider,omitempty"`
	// CLIVersion is the agent an npx adapter bundles (Claude Code for the
	// Claude adapter, e.g. "2.1.240"); empty until npx installed it.
	CLIVersion string `json:"cli_version,omitempty"`
	// KeyInEnv: key_env is set in the daemon's environment. sulky never
	// passes it on (keys come from the keychain); it only says it is there.
	KeyInEnv bool `json:"key_in_env,omitempty"`
	// Options are the options (model, mode, effort, …) the newest session
	// of this harness, in any project, was last offered, with the values
	// it had: the choices for a project's defaults or a new session before
	// one runs. Empty before the first session. Mode values carry asks
	// from the harness's ask_modes.
	Options []attention.SessionOption `json:"options,omitempty"`
}

type HarnessUpdateParams struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"` // default: latest on npm
}

type HarnessUpdateResult struct {
	Name    string `json:"name"`
	Package string `json:"package,omitempty"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Note    string `json:"note,omitempty"`
}

// Forge methods.
const (
	MWorkspaceCommit    = "workspace.commit"
	MWorkspacePush      = "workspace.push"
	MWorkspacePR        = "workspace.pr"
	MWorkspaceConflicts = "workspace.conflicts"
	MWorkspacePrune     = "workspace.prune"
	MForgeStatus        = "forge.status" // params ForgeStatusParams (optional); result ForgeStatusResult
	// MProjectFetch is the one fetch sulky does, and only when the person
	// asks: git fetch of origin in each git repo of the project, so
	// behind_origin counts what the remote has now. It moves no branch,
	// touches no working tree, runs no hook and prunes nothing.
	MProjectFetch = "project.fetch" // params ProjectFetchParams; result ProjectFetchResult
	// MWorkspaceCommitCheck is the commit's dry run as a method of its own
	// (params WorkspaceCommitParams, result WorkspaceCommitResult): a daemon
	// that does not know it refuses, where it would ignore dry_run and
	// commit.
	MWorkspaceCommitCheck = "workspace.commit_check"
)

type WorkspaceCommitParams struct {
	Workspace string `json:"workspace"`
	Message   string `json:"message"` // may be empty with dry_run
	NoTrailer bool   `json:"no_trailer,omitempty"`
	// Trailer adds the Assisted-by trailers to this commit even where the
	// project turns them off (commit_trailer = false); NoTrailer wins.
	// The person decides per commit; neither changes the project's key.
	Trailer bool `json:"trailer,omitempty"`
	// DryRun answers what a commit would do (files per repo, copy_files
	// left out, trailers) without staging or committing anything. Clients
	// use workspace.commit_check instead: a daemon that predates dry_run
	// would ignore it and commit.
	DryRun bool `json:"dry_run,omitempty"`
	// Session is the session whose agent commits through sulky's commit
	// tool: with the trailers on, the commit names it and its running
	// turn (Sulky-Session, Sulky-Turn). A person's commit leaves it out.
	Session string `json:"session,omitempty"`
}

type WorkspaceCommitResult struct {
	Commits  []workspace.RepoCommit `json:"commits"`
	Trailers []string               `json:"trailers,omitempty"`
	DryRun   bool                   `json:"dry_run,omitempty"` // nothing was committed
}

type WorkspacePushResult struct {
	Pushed  []string `json:"pushed"`            // repo ids
	Skipped []string `json:"skipped,omitempty"` // "repo: reason"
	// SkippedMessages says each entry of Skipped, in the same order, in a
	// form clients translate (msg.NothingToPush with repo).
	SkippedMessages []msg.Message `json:"skipped_messages,omitempty"`
}

type ProjectFetchParams struct {
	Project string `json:"project"`
	// Repos names the repos to fetch (their ids or names); default: every
	// git repo of the project.
	Repos []string `json:"repos,omitempty"`
}

// ProjectFetchResult lists the repos fetched, once each however many
// workspaces share them. A repo that fails ends the call with an error
// (msg.FetchFailed) after the others were tried; Fetched still says what
// worked.
type ProjectFetchResult struct {
	Fetched []string `json:"fetched"`           // repo ids
	Skipped []string `json:"skipped,omitempty"` // "repo: reason"
	// SkippedMessages says each entry of Skipped, in the same order, in a
	// form clients translate (msg.FetchNoOrigin with repo).
	SkippedMessages []msg.Message `json:"skipped_messages,omitempty"`
}

// WorkspacePRParams: without a title and body, an agent's proposal for
// the workspace (ReviewPRProposed) gives them and the draft flag; opening
// the pull requests ends the proposal.
type WorkspacePRParams struct {
	Workspace string `json:"workspace"`
	Title     string `json:"title,omitempty"` // default: the proposal's, else the only commit's subject, else the workspace name
	Body      string `json:"body,omitempty"`
	Draft     bool   `json:"draft,omitempty"`
}

// MWorkspaceProposePR is what sulky's MCP tool pull_request calls: the
// session's agent proposes a pull request for its workspace. With the
// project's agent_prs = "open" it is opened at once (Opened, PRs);
// otherwise it waits in the inbox (ReviewPRProposed).
const MWorkspaceProposePR = "workspace.propose_pr" // params WorkspaceProposePRParams; result WorkspaceProposePRResult

type WorkspaceProposePRParams struct {
	Session string `json:"session"`
	Title   string `json:"title"`
	Body    string `json:"body,omitempty"`
	Draft   bool   `json:"draft,omitempty"`
}

type WorkspaceProposePRResult struct {
	Workspace string   `json:"workspace"`
	Opened    bool     `json:"opened"`
	PRs       []RepoPR `json:"prs,omitempty"`
}

type RepoPR struct {
	Repo string `json:"repo"`
	// Forge is the kind of forge the pull request is (or would be) on:
	// github, gitlab (a merge request) or forgejo; empty when no forge
	// serves the repo's origin.
	Forge   string `json:"forge,omitempty"`
	Number  int    `json:"number,omitempty"`
	URL     string `json:"url,omitempty"`
	State   string `json:"state,omitempty"`
	Created bool   `json:"created,omitempty"` // false: an open PR already existed
	Skipped string `json:"skipped,omitempty"`
	// SkippedMessage says Skipped in a form clients translate
	// (msg.NoCommits with repo and branch).
	SkippedMessage *msg.Message `json:"skipped_message,omitempty"`
}

type WorkspacePRResult struct {
	PRs []RepoPR `json:"prs"`
}

// ConflictsResult maps workspace ref → overlaps with other workspaces.
type ConflictsResult struct {
	CheckedAt int64                           `json:"checked_at"`
	Conflicts map[string][]workspace.Conflict `json:"conflicts"`
}

type WorkspacePruneParams struct {
	OlderThan string `json:"older_than,omitempty"` // unused workspaces older than this (default 14d)
	Apply     bool   `json:"apply,omitempty"`      // false: only report
	Project   string `json:"project,omitempty"`    // only this project's workspaces and orphan directories (default: all)
	// Stop also archives a workspace whose agent waits for you, stopping
	// it first; an agent mid-turn still keeps its workspace.
	Stop bool `json:"stop,omitempty"`
	// Only, when set, limits prune to these workspace refs (project/name):
	// every other workspace is skipped and left out of the result, even if
	// it is prunable now. A client sends the refs of the report the person
	// confirmed, so an apply never archives (or, with stop, stops the agent
	// of) a workspace that became prunable after the report was shown. Each
	// listed one is still checked again and kept as today when it no
	// longer qualifies. Empty: every workspace, as before.
	Only []string `json:"only,omitempty"`
}

type PruneItem struct {
	Workspace string `json:"workspace"`
	Reason    string `json:"reason"`         // merged | pr merged | unused since …
	Keep      string `json:"keep,omitempty"` // why it is not pruned (active session, agent working, uncommitted changes)
	// Stops: its agent waits for you, and pruning (with stop) stops it.
	Stops bool   `json:"stops,omitempty"`
	Done  bool   `json:"done,omitempty"`
	Error string `json:"error,omitempty"`
}

type WorkspacePruneResult struct {
	Items   []PruneItem `json:"items"`
	Orphans []string    `json:"orphans,omitempty"` // directories without workspace (never deleted automatically)
	Applied bool        `json:"applied"`
}

// ForgeStatusParams: with Project, the result lists only the forges that
// serve the origins of that project's repos (WorkspaceRepo.forge_host);
// its top-level fields are then empty unless GitHub is among them.
type ForgeStatusParams struct {
	Project string `json:"project,omitempty"`
}

// ForgeStatusResult: the top-level fields are GitHub's (as before there
// were other forges); Forges lists every configured forge, GitHub first,
// then one entry per GitLab and Forgejo host.
type ForgeStatusResult struct {
	Name        string         `json:"name"`
	APIURL      string         `json:"api_url"`
	Hosts       []string       `json:"hosts"`
	TokenSource string         `json:"token_source,omitempty"` // keychain | GH_TOKEN | GITHUB_TOKEN | GH_ENTERPRISE_TOKEN | GITHUB_ENTERPRISE_TOKEN | gh (the GitHub CLI's login)
	User        string         `json:"user,omitempty"`
	Error       string         `json:"error,omitempty"`
	Forges      []ForgeAccount `json:"forges"`
}

// ForgeAccount is one forge sulky can open pull requests on: GitHub, or
// one GitLab or Forgejo instance. Without a token, TokenSource is empty and
// Error says how to add one; with one, User is who it belongs to or Error
// why the forge refused it.
type ForgeAccount struct {
	Forge       string   `json:"forge"`          // github | gitlab | forgejo
	Host        string   `json:"host,omitempty"` // GitLab, Forgejo: the instance
	APIURL      string   `json:"api_url"`
	Hosts       []string `json:"hosts"`                  // remote hosts it serves
	TokenSource string   `json:"token_source,omitempty"` // keychain | GH_TOKEN | GITHUB_TOKEN | GH_ENTERPRISE_TOKEN | GITHUB_ENTERPRISE_TOKEN | gh | GITLAB_TOKEN | FORGEJO_TOKEN
	User        string   `json:"user,omitempty"`
	Error       string   `json:"error,omitempty"`
	// CheckedAt (unix ms) is when the daemon last read this forge
	// successfully for pull requests, branch tips or commit counts; 0
	// after a start until the first read, and without a token.
	CheckedAt int64 `json:"checked_at,omitempty"`
}

// Notification methods.
const (
	NEvent          = "event"            // bus.Event
	NTerminalOutput = "terminal.output"  // TerminalOutput
	NTerminalExit   = "terminal.exit"    // TerminalExit
	NSystemLogLines = "system.log.lines" // SystemLogLines
)

// WorkspaceRef addresses a workspace ("project/name" or "project" for main).
type WorkspaceRef struct {
	Workspace string `json:"workspace"`
}

type WorkspaceRunParams struct {
	Workspace string `json:"workspace"`
	Stop      bool   `json:"stop,omitempty"`
	Restart   bool   `json:"restart,omitempty"`
}

// WorkspaceOpenParams: with Path, the result also names that file (and
// line), for an editor to open it there.
type WorkspaceOpenParams struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo,omitempty"` // id or short name; empty: the only repo
	Path      string `json:"path,omitempty"` // relative to the repo
	Line      int    `json:"line,omitempty"`
	Editor    string `json:"editor,omitempty"` // an editor id (config.editor's found list) instead of the configured one
	// Remote: the client opens the files itself with an editor of its own
	// machine, over SSH (the daemon is on another machine). The daemon
	// resolves no editor then (no Argv, no "no editor" answer) and writes
	// the .code-workspace file of several repos, whatever its own editor.
	Remote bool `json:"remote,omitempty"`
}

// WorkspaceOpenResult says what to open and, since the daemon knows which
// editor is installed on its machine, the command that opens it: a client
// that runs on that machine executes Argv as it is. Without Argv (and with
// Msg) no editor was found; without both the daemon is older and Target,
// File and Line are all there is (`code <Target> --goto <File>:<Line>`).
type WorkspaceOpenResult struct {
	// Target is the folder to open, or the .code-workspace file of a
	// workspace with several repos (also written when no editor is
	// found, for clients that open it themselves).
	Target string `json:"target"`
	// Folders are the repos' worktrees (the workspace's folder for a
	// single repo) and CodeWorkspace the generated .code-workspace file
	// of several repos, empty when none was written (always written with
	// Remote and several repos): what a client on another machine
	// composes Target from, for the editor it opens with.
	Folders       []string `json:"folders,omitempty"`
	CodeWorkspace string   `json:"code_workspace,omitempty"`
	File          string   `json:"file,omitempty"` // absolute path of Path, when given
	Line          int      `json:"line,omitempty"`
	// Argv is the whole command line, its first element the program.
	Argv []string `json:"argv,omitempty"`
	// Editor is the opened editor's name as a person reads it (VS Code).
	Editor string `json:"editor,omitempty"`
	// Note and Msg say why Argv is empty: no editor found (msg.NoEditor).
	Note string       `json:"note,omitempty"`
	Msg  *msg.Message `json:"msg,omitempty"`
}

// WorkspaceFilesParams asks for one directory level of a repo's tree.
// With Query or Limit it searches the files of all the workspace's repos
// instead (Repo: only that one), at most Limit (default 50, at most 200)
// ranked entries; an empty Query with a Limit ranks by what lifts a file
// alone (changed, read, recent).
type WorkspaceFilesParams struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo,omitempty"` // id or short name; empty: the only repo
	Dir       string `json:"dir,omitempty"`  // relative to the repo; empty: its top
	Ignored   bool   `json:"ignored,omitempty"`
	Query     string `json:"query,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	// Archived workspace only: the turn-ending sequence and its session.
	Turn    int64  `json:"turn,omitempty"`
	Session string `json:"session,omitempty"`
}

type WorkspaceFilesResult = workspace.FileList

type WorkspaceDiffParams struct {
	Workspace string `json:"workspace"`
	Patch     bool   `json:"patch,omitempty"`
	// Scope is what is compared: base (default: the branch with its
	// uncommitted changes against where it left its base), uncommitted
	// (the working tree against HEAD), turn (what one turn changed: from
	// the snapshot before it to the one at its end) or session (everything
	// since the session's first turn began; up to now for the workspace's
	// newest session, else up to its last turn), commit (one commit
	// against its first parent, a root commit against nothing) or commits
	// (what the branch committed: HEAD against where it left its base,
	// without uncommitted changes or untracked files; with Provenance the
	// turns that wrote the committed lines).
	Scope string `json:"scope,omitempty"`
	// Turn is the seq that ended the turn (session.context_history) for
	// scope turn; Session the session for turn and session (default: the
	// workspace's newest).
	Turn    int64  `json:"turn,omitempty"`
	Session string `json:"session,omitempty"`
	// Provenance, with patch: each repo's hunks say which turns wrote their
	// added lines (RepoDiff.hunks, by the seq that ended each turn), and
	// RepoDiff.turn_lines count per file and finished turn the patch's
	// lines that turn added and removed (none where blame could not read
	// them all: clients show no number then).
	Provenance bool `json:"provenance,omitempty"`
	// Commit is the commit id (full or abbreviated, as workspace.commits
	// gives it) for scope commit: the repos that have it are diffed.
	Commit string `json:"commit,omitempty"`
	// Against, for scope commit only, is what the commit is compared with
	// instead of its first parent: "base" (the merge-base of the
	// workspace's base and the commit: all the branch did up to it),
	// "upstream" (the branch's upstream, as last fetched) or a commit id
	// (full or abbreviated). A repo where it does not resolve is left
	// out, as one without the commit is.
	Against string `json:"against,omitempty"`
	// Repo, an id or short name, keeps the diff to that repo ("": all).
	Repo string `json:"repo,omitempty"`
	// IgnoreWhitespace, with patch, diffs the patch with git's -w, for
	// tracked and untracked files alike. Only the patch and its hunks
	// change: files, numstat and stat still count whitespace changes, so a
	// file that changed only in whitespace stays listed without a hunk.
	// Provenance is read from this same patch, so RepoDiff.hunks always
	// describes the hunks the patch has.
	IgnoreWhitespace bool `json:"ignore_whitespace,omitempty"`
	// Context, with patch, is the patch's lines of context around each
	// change (git -U): 0 leaves git's default (3), more than 10000 counts as
	// 10000, a negative value is an error.
	Context int `json:"context,omitempty"`
	// Path keeps the diff (files, numstat, stat, patch, hunks) to one file,
	// or the files under a folder, matched literally (no glob). Relative to
	// each repo diffed (with Repo: that one); an absolute path must lie in
	// one of them, which alone is diffed. A path that leaves its repo is an
	// error. A rename stays whole when either of its paths matches.
	Path string `json:"path,omitempty"`
}

// Values of WorkspaceDiffParams.Scope.
const (
	DiffBase        = "base"
	DiffUncommitted = "uncommitted"
	DiffTurn        = "turn"
	DiffSession     = "session"
	DiffCommit      = "commit"
	DiffCommits     = "commits"
)

// Values of WorkspaceDiffParams.Against besides a commit id.
const (
	AgainstBase     = "base"
	AgainstUpstream = "upstream"
)

// MWorkspaceCommits lists a workspace branch's own commits per repo, each
// with the files it changed, for the files view; it is asked when that view
// opens, not kept in the status, which every bus event rebuilds. A commit's
// patch: workspace.diff with scope commit.
const MWorkspaceCommits = "workspace.commits"

// WorkspaceCommitsParams asks for the commits of a workspace's git repos
// (Repo, an id or short name: only that one). Repos without git are left
// out, as in workspace.diff.
type WorkspaceCommitsParams struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo,omitempty"`
}

// WorkspaceCommitsResult has one entry per git repo, in the workspace's
// order; a repo git could not read has its error and no commits.
type WorkspaceCommitsResult = []workspace.RepoCommits

type WorkspaceArchiveParams struct {
	Workspace    string `json:"workspace"`
	Force        bool   `json:"force,omitempty"`
	DeleteBranch bool   `json:"delete_branch,omitempty"`
	// Stop stops the workspace's agent first, under the workspace's lock,
	// then checks again: one that waits for you, and one mid-turn (that
	// turn ends unfinished). An open approval and a handoff still refuse.
	Stop bool `json:"stop,omitempty"`
}

type WorkspaceArchiveResult struct {
	Teardown string `json:"teardown,omitempty"` // "ok", "failed (exit N)", "" if none
	// Stopped is the session archive stopped first (with stop).
	Stopped string `json:"stopped,omitempty"`
	// Main is the fresh main workspace that follows an archived main.
	Main string `json:"main,omitempty"`
}

// WorkspaceArchiveCheckResult (workspace.archive_check, with the params of
// workspace.archive) lists every check archive would make, changing
// nothing: one entry per worktree repo that passes and one per reason to
// refuse; ok on a problem means force overrides it.
type WorkspaceArchiveCheckResult struct {
	Checks []ArchiveCheck `json:"checks"`
}

// ArchiveCheck is one finding of an archive dry run.
type ArchiveCheck = workspace.ArchiveCheck

type TerminalOpenParams struct {
	Workspace string `json:"workspace"`
	// Name: default "shell". setup, run and teardown name the project's
	// scripts (only their existing terminals open); any other new name
	// opens a login shell of that name.
	Name string `json:"name,omitempty"`
	// Command runs in that login shell instead (`$SHELL -lc`), so the
	// terminal ends with the command's exit code. Not for setup, run or
	// teardown, nor for a terminal of that name that still runs.
	Command string `json:"command,omitempty"`
	Rows    uint16 `json:"rows,omitempty"`
	Cols    uint16 `json:"cols,omitempty"`
}

type TerminalID struct {
	ID string `json:"id"`
}

// TerminalAttachResult: Snapshot is the replay from Offset (a byte offset
// into everything the terminal wrote since it started at StartedAt);
// NextOffset is where the first output chunk after it starts. Offset is
// later than asked when the buffer no longer holds what was asked for,
// earlier (0 or the buffer's start) when the offset is from before a
// daemon or terminal restart.
type TerminalAttachResult struct {
	Snapshot   []byte `json:"snapshot"` // buffered output so far
	Offset     int64  `json:"offset,omitempty"`
	NextOffset int64  `json:"next_offset,omitempty"`
	StartedAt  int64  `json:"started_at,omitempty"`
}

// TerminalReadResult is a terminal's buffered output without attaching
// to it, e.g. the log of a setup script that failed.
type TerminalReadResult struct {
	Output []byte `json:"output"`
}

// MSessionReadTerminal is what sulky's MCP tool read_terminal calls: the
// terminals (dev servers, shells, scripts) of the session's own workspace,
// or the last lines of one of them as plain text. Never a terminal of
// another workspace.
const MSessionReadTerminal = "session.read_terminal" // params SessionReadTerminalParams; result SessionReadTerminalResult

// Bounds of session.read_terminal: the lines it reads by default and at
// most, and the bytes of text it returns at most (the newest kept).
const (
	ReadTerminalLines    = 100
	MaxReadTerminalLines = 1000
	MaxReadTerminalBytes = 16 << 10
)

type SessionReadTerminalParams struct {
	Session string `json:"session"`
	// Name is the terminal to read, by its name (dev, shell, run, setup)
	// or the title the person gave it; "" lists the terminals.
	Name string `json:"name,omitempty"`
	// Lines: how many of the last lines (0: ReadTerminalLines; at most
	// MaxReadTerminalLines).
	Lines int `json:"lines,omitempty"`
}

// SessionReadTerminalResult: Terminals are the workspace's terminals when
// listing, the one read otherwise. Text is its last lines without escape
// sequences (Lines of them), cut from the start to MaxReadTerminalBytes
// (Truncated).
type SessionReadTerminalResult struct {
	Workspace string          `json:"workspace"`
	Terminals []terminal.Info `json:"terminals"`
	Text      string          `json:"text,omitempty"`
	Lines     int             `json:"lines,omitempty"`
	Truncated bool            `json:"truncated,omitempty"`
}

type TerminalWriteParams struct {
	ID   string `json:"id"`
	Data []byte `json:"data"`
}

type TerminalResizeParams struct {
	ID   string `json:"id"`
	Rows uint16 `json:"rows"`
	Cols uint16 `json:"cols"`
}

// TerminalOutput is a chunk of output, coalesced over about 16 ms. Offset
// is where it starts: a chunk that does not start where the last one
// ended means output was dropped (a slow client); attach again with the
// last offset seen.
type TerminalOutput struct {
	ID     string `json:"id"`
	Data   []byte `json:"data"`
	Offset int64  `json:"offset,omitempty"`
}

type TerminalExit struct {
	ID   string `json:"id"`
	Code int    `json:"code"`
}

type VersionResult struct {
	API int `json:"api"`
	// APIMin is the oldest client API whose meanings the daemon still
	// honours (MinClientVersion); a daemon from before it sends none,
	// which counts as API. A client checks both with Compatible.
	APIMin  int      `json:"api_min,omitempty"`
	Daemon  string   `json:"daemon"`
	Methods []string `json:"methods"`
	// Recovering counts the sessions the daemon is still reattaching after
	// its start (the API serves meanwhile; those sessions answer that
	// they are being reattached).
	Recovering int `json:"recovering,omitempty"`
	// MachineID is an app-specific hash of the daemon machine's id; a
	// client compares it with its own to tell local from remote; empty
	// when unknown.
	MachineID string `json:"machine_id,omitempty"`
	// Home is the daemon user's home directory on its machine.
	Home string `json:"home,omitempty"`
}

// StatusResult is a board snapshot. Subscribe first, then take it, and apply
// only events with rev > Rev: an event published between a snapshot and a
// later subscribe is never delivered.
type StatusResult struct {
	Rev       int64                           `json:"rev"`
	Projects  []ProjectSummary                `json:"projects"`
	Rows      []BoardRow                      `json:"rows"`
	Conflicts map[string][]workspace.Conflict `json:"conflicts,omitempty"` // by workspace ref
	// GitCheckedAt is when the git facts on the rows' repos (ahead,
	// behind, added, …) and the conflicts were last computed (unix ms).
	GitCheckedAt int64 `json:"git_checked_at,omitempty"`
	// Recovering counts the sessions still being reattached after the
	// daemon's start; their rows show the state from before.
	Recovering int `json:"recovering,omitempty"`
}

// BoardRow is a workspace on the board: the store's row plus what lives in
// the daemon (its terminals: dev server, shells).
type BoardRow struct {
	store.BoardRow
	Terminals []terminal.Info `json:"terminals,omitempty"`
	// GitCheckRevision names the last completed Git check that scanned this
	// workspace. Zero means it has not been checked, nil an older daemon.
	GitCheckRevision *int64 `json:"git_check_revision,omitempty"`
	// ApprovalsOff: the row's live session runs in a mode in which its
	// harness no longer asks before edits and commands (the harness's
	// ask_modes), a warning every card shows.
	ApprovalsOff bool `json:"approvals_off,omitempty"`
}

// ProjectSummary is the rollup of a project's workspaces (§7.2).
type ProjectSummary struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	State  string         `json:"state,omitempty"` // most urgent session state
	Counts map[string]int `json:"counts"`
	Label  string         `json:"label,omitempty"` // "3 running · 1 approval · 1 waiting"
	Inbox  int            `json:"inbox"`
	// Group is the name of the sidebar group the project is in; empty for an
	// ungrouped one. Projects come in layout order: the ungrouped ones, then
	// each group's.
	Group string `json:"group,omitempty"`
}

// InboxEntry is one session waiting for the user (§7.3).
type InboxEntry struct {
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	Workspace   string `json:"workspace"`  // "project/name"
	SessionID   string `json:"session_id"` // empty for a failed setup
	State       string `json:"state"`      // a session state or attention.SetupFailed
	Since       int64  `json:"since"`
	Harness     string `json:"harness"`
	Summary     string `json:"summary,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	// LastErrorMessage says LastError in a form clients translate (the
	// session's, or for a failed setup the workspace's StateMessage).
	LastErrorMessage *msg.Message     `json:"last_error_message,omitempty"`
	Ended            bool             `json:"ended,omitempty"`
	Approvals        []store.Approval `json:"approvals,omitempty"`
	// RateLimitResetsAt: when the rate limit ends (unix seconds), see
	// store.Session.
	RateLimitResetsAt int64 `json:"rate_limit_resets_at,omitempty"`
	// PromptQueuedFor: a prompt waits for the limit to end, see
	// store.Session.
	PromptQueuedFor int64 `json:"prompt_queued_for,omitempty"`
	// ID names the entry for inbox.snooze and inbox.acknowledge:
	// "session:<id>", "setup:<workspace id>", "pr:<workspace id>/<repo>",
	// "proposal:<workspace id>" (a proposed pull request) or
	// "wsproposal:<proposal id>" (a proposed workspace).
	ID string `json:"id"`
	// Review is set for finished work to look at (the Review split): a
	// turn that ended without a question, or a pull request ready to
	// merge. Such an entry's state is its session's ("" without one).
	Review *InboxReview `json:"review,omitempty"`
	// Snoozed is set for an entry put aside until an event or a time; it
	// stays in the list, after the others. Acknowledged entries are left
	// out until new activity.
	Snoozed *store.InboxHold `json:"snoozed,omitempty"`
}

// Review kinds.
const (
	ReviewTurnEnded = "turn_ended"
	ReviewPRReady   = "pr_ready"
	// ReviewPRProposed: an agent proposed a pull request (sulky's MCP tool
	// pull_request). workspace.pr opens it with its title and body,
	// inbox.acknowledge declines it. Entry id "proposal:<workspace id>".
	ReviewPRProposed = "pr_proposed"
	// ReviewWorkspaceProposed: an agent proposed a workspace (sulky's MCP
	// tool start_workspace). workspace.accept_proposal starts it,
	// inbox.acknowledge declines it (with a reason: the agent is told).
	// Entry id "wsproposal:<proposal id>"; the entry's workspace and
	// session are the proposing agent's.
	ReviewWorkspaceProposed = "workspace_proposed"
)

// InboxReview is finished work in the inbox.
type InboxReview struct {
	Kind string `json:"kind"` // turn_ended | pr_ready | pr_proposed | workspace_proposed
	// turn_ended: the files the turn's edits named.
	Files int `json:"files,omitempty"`
	// pr_ready: the pull request, its checks (success, or "" when it has
	// none) and its repo.
	Repo     string `json:"repo,omitempty"`
	PRNumber int    `json:"pr_number,omitempty"`
	PRURL    string `json:"pr_url,omitempty"`
	Checks   string `json:"checks,omitempty"`
	// pr_proposed: the title, body and draft flag the agent proposed; when
	// opening it failed, the entry's LastError and LastErrorMessage say
	// why (inbox.send_back tells the agent).
	// workspace_proposed: Title is the workspace's name (made from the
	// prompt when the agent gave none), Body the first prompt.
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
	Draft bool   `json:"draft,omitempty"`
	// pr_proposed: when the person sent the failure of opening it back to
	// the agent (unix seconds, absent until then).
	SentBackAt int64 `json:"sent_back_at,omitempty"`
	// workspace_proposed: the proposal (workspace.accept_proposal), the
	// harness, model and effort it would start with ("": the project's),
	// where it would work (Place: new, a worktree on a new branch, or
	// direct in a project without git), what a new branch starts from
	// (Base; "parent": the proposing agent's branch, "": the default
	// branch) and the stop its agent starts in (Stop; "": the project's).
	Proposal string `json:"proposal,omitempty"`
	Harness  string `json:"harness,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
	Place    string `json:"place,omitempty"`
	Base     string `json:"base,omitempty"`
	Stop     string `json:"stop,omitempty"`
	// PlannerArchived (workspace_proposed): the proposing agent's
	// workspace is archived, so the proposal can only be declined
	// (workspace.accept_proposal refuses it). Read from the store each
	// time, not kept with the proposal.
	PlannerArchived bool `json:"planner_archived,omitempty"`
}

// Inbox holds (snooze and acknowledge): kept by the daemon, so every client
// agrees and they survive a restart. New activity of the entry (a new
// since: another state, a new failure, another pull request state) ends
// either; a snooze also ends with its event.
const (
	MInboxSnooze      = "inbox.snooze"      // params InboxSnoozeParams; result InboxResult
	MInboxAcknowledge = "inbox.acknowledge" // params InboxEntryParams; result InboxResult
	// MInboxSendBack tells the agent that proposed a pull request why
	// opening it failed (the entry's LastError) and what to do about it: a
	// prompt after its running turn. Only for a "proposal:" entry that has
	// a failure; the proposal stays, marked with Review.SentBackAt until
	// the agent proposes again.
	MInboxSendBack = "inbox.send_back" // params InboxSendBackParams; result InboxResult
)

// Snooze conditions.
const (
	UntilReset   = "reset"   // the session's rate limit ends (needs its end time)
	UntilChecks  = "checks"  // the workspace's pull request checks finish
	UntilSession = "session" // another session's turn ends (Session)
	UntilTime    = "time"    // At (unix seconds)
)

type InboxSnoozeParams struct {
	Entry   string `json:"entry"` // InboxEntry.ID
	Until   string `json:"until"` // reset | checks | session | time
	Session string `json:"session,omitempty"`
	At      int64  `json:"at,omitempty"`
}

type InboxSendBackParams struct {
	Entry string `json:"entry"` // InboxEntry.ID of a proposed pull request whose opening failed
}

type InboxEntryParams struct {
	Entry string `json:"entry"` // InboxEntry.ID
	// Reason, for a proposed pull request (declined), goes to the agent
	// that proposed it as a prompt (after the running turn). Refused when
	// that session has ended; the proposal then stays.
	Reason string `json:"reason,omitempty"`
}

// MDigest sums up what happened without the person since a time, across
// projects: turns that ended, approvals a policy answered, pull requests
// merged or opened, and how many entries wait now. For the app's
// summary notification and "While you were away"; the wording is the
// client's.
const MDigest = "digest" // params DigestParams; result DigestResult

// MAccountUsage lists the plan windows of subscriptions as their harnesses
// last reported them (Claude: five_hour, seven_day, …, with utilization and
// reset time). A harness reports a window when its limit state comes up,
// so a window can be old (updated_at says when) or missing. An account can
// have several limits (Codex' model-specific ones, Antigravity's model
// groups, Claude's weeks for Opus and Sonnet), each with its windows.
const MAccountUsage = "account.usage" // no params; result AccountUsageResult

type AccountUsageResult struct {
	// Windows of every account, by account as in Accounts, then by limit
	// (the main one first, then in the harness's order: limit_pos) and window.
	Windows []store.PlanWindow `json:"windows"`
	// Accounts are the harnesses with windows, in the order to show them:
	// claude, codex, antigravity, then the rest by name.
	Accounts []PlanAccountSummary `json:"accounts"`
	// Silent are harnesses that ran in the last 30 days and have no way to
	// report plan windows (OpenCode; a subscription without limits_args or
	// limits_command), by name.
	Silent []string `json:"silent,omitempty"`
}

// PlanAccountSummary is one account of account.usage.
type PlanAccountSummary struct {
	Harness string `json:"harness"`
	// Binding is the window that stops work first (store.Binding): at its
	// limit, else running out before its reset at its pace, else the most
	// used; none while every window is far from its limit.
	Binding *store.PlanWindowRef `json:"binding,omitempty"`
}

type DigestParams struct {
	Since int64 `json:"since"` // unix ms
}

type DigestResult struct {
	Since         int64             `json:"since"`
	Until         int64             `json:"until"` // unix ms: when it was made
	Turns         int               `json:"turns"`
	PolicyAnswers int               `json:"policy_answers"`
	Merged        []DigestPR        `json:"merged"`
	Opened        []DigestPR        `json:"opened"`
	Waiting       int               `json:"waiting"` // inbox entries that wait now (not snoozed, not review)
	Workspaces    []DigestWorkspace `json:"workspaces"`
}

// DigestWorkspace is one workspace's share of a digest.
type DigestWorkspace struct {
	Workspace     string `json:"workspace"` // ref
	Turns         int    `json:"turns,omitempty"`
	Files         int    `json:"files,omitempty"`
	PolicyAnswers int    `json:"policy_answers,omitempty"`
}

// DigestPR is a pull request in a digest.
type DigestPR struct {
	Workspace string `json:"workspace"` // ref
	Repo      string `json:"repo"`
	Number    int    `json:"number"`
	URL       string `json:"url,omitempty"`
}

func (e InboxEntry) InboxState() string { return e.State }
func (e InboxEntry) InboxSince() int64  { return e.Since }

// InboxListParams: All also lists what does not wait: snoozed entries
// (marked, at the end) and pull requests ready to merge. Without it the
// list keeps its old meaning for older clients (acknowledged and snoozed
// entries are left out).
type InboxListParams struct {
	All bool `json:"all,omitempty"`
}

type InboxResult struct {
	Rev     int64        `json:"rev"`
	Entries []InboxEntry `json:"entries"`
}

// ProjectAgent is the agent settings a new project starts with, shared by
// project.add and project.clone so both check and store them the same way.
// An empty Harness means claude.
type ProjectAgent struct {
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Effort  string `json:"effort,omitempty"`
	// Stop is the stop new sessions start in (plan, ask, edits, auto;
	// config key stop), Approvals "ask" or empty, as in project.update:
	// edits and auto are refused together with approvals = "ask".
	Stop      string `json:"stop,omitempty"`
	Approvals string `json:"approvals,omitempty"`
	// Branching (new, pick, direct; empty: new) and CommitTrailer (nil:
	// on) as in project.update.
	Branching     string `json:"branching,omitempty"`
	CommitTrailer *bool  `json:"commit_trailer,omitempty"`
}

type ProjectAddParams struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	ProjectAgent
	Repos []ProjectRepo `json:"repos"`
}

type ProjectRepo struct {
	Name          string `json:"name"`
	Path          string `json:"path"`
	DefaultBranch string `json:"default_branch,omitempty"`
}

// ---- settings (config.toml as text: comments survive) ----

const (
	MProjectConfig     = "project.config"      // params ProjectRef; result ProjectConfig
	MProjectUpdate     = "project.update"      // params ProjectUpdateParams; result ProjectConfig
	MProjectAddRepo    = "project.add_repo"    // params ProjectAddRepoParams; result ProjectConfig
	MProjectRemoveRepo = "project.remove_repo" // params ProjectRemoveRepoParams; result ProjectConfig
	MProjectRemove     = "project.remove"      // params ProjectRemoveParams; result ProjectRemoveResult; error CodeConfirm without confirm
	MProjectLayout     = "project.layout"      // no params; result ProjectLayout
	MProjectArrange    = "project.arrange"     // params ProjectArrangeParams; result ProjectLayout
	MHarnessSetKey     = "harness.set_key"     // params HarnessKeyParams; result HarnessInfo
	MHarnessDeleteKey  = "harness.delete_key"  // params HarnessKeyParams (no key); result HarnessInfo
	MForgeSetToken     = "forge.set_token"     // params ForgeTokenParams; result ForgeStatusResult
	MForgeLogout       = "forge.logout"        // params ForgeTokenParams (no token); result ForgeStatusResult
)

type ProjectRef struct {
	Project string `json:"project"`
}

// ProjectConfig is everything in [project.<id>], with defaults resolved.
type ProjectConfig struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Harness string `json:"harness"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Effort  string `json:"effort,omitempty"`
	// DefaultStop is the stop new sessions start in (config key stop;
	// empty: none, the mode decides).
	DefaultStop string   `json:"default_stop,omitempty"`
	Approvals   string   `json:"approvals,omitempty"` // "ask", or empty: the harness's own configuration
	CopyFiles   []string `json:"copy_files,omitempty"`
	Setup       string   `json:"setup,omitempty"`
	Run         string   `json:"run,omitempty"`
	Teardown    string   `json:"teardown,omitempty"`
	// Notify and CommitTrailer resolved (both default to true).
	Notify        bool `json:"notify"`
	CommitTrailer bool `json:"commit_trailer"`
	// SulkyTools: sessions get sulky's MCP server (default true);
	// AgentPRs what its pull_request tool does: propose (default) or open.
	SulkyTools bool   `json:"sulky_tools"`
	AgentPRs   string `json:"agent_prs"`
	// AgentWorkspaces is what its start_workspace tool does: propose (the
	// default; the person starts the workspace from the inbox), start (at
	// once) or off (no orchestration tools).
	AgentWorkspaces string `json:"agent_workspaces"`
	// MaxAgentWorkspaces: how many started workspaces a planner may have
	// at once under agent_workspaces = start before its next start waits
	// in the inbox as a proposal (default 3; 0: no limit, as from a
	// daemon before the key).
	MaxAgentWorkspaces int `json:"max_agent_workspaces"`
	// Branching is where new workspaces work by default: new (the
	// default), pick or direct. NoGit: the project has no git repo, so
	// every workspace works directly whatever Branching says.
	Branching string `json:"branching"`
	// ArchiveLanded says when the daemon archives a workspace whose work
	// has landed: never (the default; "" from a daemon before the key),
	// now or an age such as 1d or 36h. It never stops an agent.
	ArchiveLanded string        `json:"archive_landed,omitempty"`
	NoGit         bool          `json:"no_git,omitempty"`
	Repos         []ProjectRepo `json:"repos"`
	MCP           []MCPInfo     `json:"mcp,omitempty"`
	Policies      []PolicyRule  `json:"policies,omitempty"`
	// Guarded: approvals = "ask" through the harness's mode, so leaving the
	// asking modes needs confirm (config.ModeGuarded).
	Guarded bool `json:"guarded,omitempty"`
	// Note (after a change): what the change does not reach, e.g. running
	// sessions keep their settings until the next start or reclaim.
	Note string `json:"note,omitempty"`
}

// MCPInfo is an MCP server of a project. env and headers may hold tokens:
// only their names are given, never the values; the URL comes without user
// info and query values. The command is shown as written.
type MCPInfo struct {
	Name       string   `json:"name"`
	Type       string   `json:"type,omitempty"` // "" (stdio) | http | sse
	Command    []string `json:"command,omitempty"`
	URL        string   `json:"url,omitempty"`
	EnvKeys    []string `json:"env_keys,omitempty"`
	HeaderKeys []string `json:"header_keys,omitempty"`
}

// Policy is one approval rule as written in [[project.<id>.policy]]:
// kind (an ACP tool kind, "" or "*" for any), regular expressions on the
// command and the paths, the action (allow | deny | ask). An allow rule
// never matches a chained or redirected command unless allow_compound.
type Policy struct {
	// Name labels the rule in decisions; renaming keeps the Hash.
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Command string `json:"command,omitempty"`
	Path    string `json:"path,omitempty"`
	// Tool names one MCP tool, "<server>.<tool>" (sulky.commit).
	Tool          string `json:"tool,omitempty"`
	Action        string `json:"action"`
	AllowCompound bool   `json:"allow_compound,omitempty"`
}

// PolicyRule is one approval rule of a project, in order (the first match
// wins).
type PolicyRule struct {
	Index int `json:"index"`
	Policy
	// Hash identifies the rule's text. Pass it back with policy.update,
	// .remove and .move: if config.toml changed meanwhile and another rule
	// is at that index, the write is refused instead of hitting it.
	Hash string `json:"hash"`
	// Hits7d counts the requests of the last 7 days this rule decided (an
	// ask rule: sent to the person). It follows the rule's text, so moving
	// it keeps the count; editing it starts a new one.
	Hits7d int `json:"hits_7d"`
}

// ProjectUpdateParams changes keys of [project.<id>]: a field left out
// (null) stays, an empty string removes the key (back to its default).
type ProjectUpdateParams struct {
	Project string  `json:"project"`
	Name    *string `json:"name,omitempty"`
	Harness *string `json:"harness,omitempty"`
	Model   *string `json:"model,omitempty"`
	Mode    *string `json:"mode,omitempty"`
	Effort  *string `json:"effort,omitempty"`
	// DefaultStop: plan, ask, edits or auto ("" removes the key); edits
	// and auto are refused while approvals = "ask".
	DefaultStop   *string   `json:"default_stop,omitempty"`
	Approvals     *string   `json:"approvals,omitempty"`
	CopyFiles     *[]string `json:"copy_files,omitempty"` // empty list: remove the key
	Setup         *string   `json:"setup,omitempty"`
	Run           *string   `json:"run,omitempty"`
	Teardown      *string   `json:"teardown,omitempty"`
	Notify        *bool     `json:"notify,omitempty"`
	CommitTrailer *bool     `json:"commit_trailer,omitempty"`
	SulkyTools    *bool     `json:"sulky_tools,omitempty"`
	AgentPRs      *string   `json:"agent_prs,omitempty"` // propose | open; "" removes the key
	// AgentWorkspaces: propose | start | off; "" removes the key.
	AgentWorkspaces *string `json:"agent_workspaces,omitempty"`
	// MaxAgentWorkspaces: 0 (no limit) or more; a negative value removes
	// the key (back to the default, 3).
	MaxAgentWorkspaces *int    `json:"max_agent_workspaces,omitempty"`
	Branching          *string `json:"branching,omitempty"` // new | pick | direct; "" removes the key
	// ArchiveLanded: never | now | an age (1d, 36h); "" removes the key.
	ArchiveLanded *string `json:"archive_landed,omitempty"`
	// Confirm allows a change that ends the approvals guard of the project
	// (removing approvals = "ask", or a harness that cannot ask); without
	// it such a change fails with CodeConfirm.
	Confirm bool `json:"confirm,omitempty"`
}

type ProjectAddRepoParams struct {
	Project string      `json:"project"`
	Repo    ProjectRepo `json:"repo"`
}

type ProjectRemoveRepoParams struct {
	Project string `json:"project"`
	Name    string `json:"name"`
}

// ProjectRemoveParams removes [project.<id>] and its tables from
// config.toml. A project with an active session or a worktree workspace
// that is not archived is refused with CodeConfirm unless Confirm is set;
// with Confirm its active sessions are stopped first. A handed-off
// session or an open approval refuses it even then. Worktrees and
// branches stay on disk either way.
type ProjectRemoveParams struct {
	Project string `json:"project"`
	Confirm bool   `json:"confirm,omitempty"`
}

// ProjectGroup is one named group of the sidebar layout: its projects in
// order.
type ProjectGroup struct {
	Name     string   `json:"name"`
	Projects []string `json:"projects"`
}

// ProjectLayout is how clients list the projects: the ungrouped ones in
// order, then the groups in order, every active project exactly once
// (config.toml's [sidebar], read with its rules: what no list names is
// added to the ungrouped ones, in id order).
type ProjectLayout struct {
	Projects []string       `json:"projects"`
	Groups   []ProjectGroup `json:"groups"`
}

// ProjectArrangeParams is the whole new layout, in the shape of
// ProjectLayout: project.arrange replaces [sidebar] with it. An unknown
// project id, an id given twice, and a group name that is empty, longer
// than 64 characters or used twice are refused (invalid params, with a
// message id the client can say itself); a project the layout does not
// name goes to the end of the ungrouped ones, and an empty group is not
// kept. The result is the layout as it now reads.
type ProjectArrangeParams struct {
	Projects []string       `json:"projects"`
	Groups   []ProjectGroup `json:"groups"`
}

// ProjectRemoveResult names the project that left config.toml and the
// sessions removing it stopped; Note says what stayed (worktrees,
// branches).
type ProjectRemoveResult struct {
	Project string   `json:"project"`
	Stopped []string `json:"stopped,omitempty"`
	Note    string   `json:"note,omitempty"`
}

// HarnessKeyParams stores (key) or removes the API key of a harness in the
// keychain of the daemon's machine. The key is never returned or logged.
type HarnessKeyParams struct {
	Name string `json:"name"`
	Key  string `json:"key,omitempty"`
}

// ForgeTokenParams stores (token) or removes the forge's token in the
// keychain of the daemon's machine. Forge: github, gitlab or forgejo. Host
// names the GitLab or Forgejo instance (may be left out when the kind has
// one host); storing a token for a host the config does not list adds it
// to [forge.<forge>] hosts.
type ForgeTokenParams struct {
	Forge string `json:"forge"`
	Host  string `json:"host,omitempty"`
	Token string `json:"token,omitempty"`
}

// ---- approval policies ([[project.<id>.policy]], as text edits) ----
//
// Every write validates the rule (action, kind, regular expressions) and
// returns the project's rules in their new order. A changed rule set
// applies to the next permission request, not to approvals already open.

const (
	MPolicyList   = "policy.list"   // params ProjectRef; result PolicyListResult
	MPolicyAdd    = "policy.add"    // params PolicyAddParams; result PolicyListResult
	MPolicyUpdate = "policy.update" // params PolicyUpdateParams; result PolicyListResult
	MPolicyRemove = "policy.remove" // params PolicyRemoveParams; result PolicyListResult
	MPolicyMove   = "policy.move"   // params PolicyMoveParams; result PolicyListResult
	MPolicyTest   = "policy.test"   // params PolicyTestParams; result PolicyTestResult
)

type PolicyListResult struct {
	Project string       `json:"project"`
	Rules   []PolicyRule `json:"rules"`
}

// PolicyAddParams inserts a rule at Index (nil: after the last one). An
// allow rule must name a kind, a command or a path; one that allows every
// request says so with kind "*".
type PolicyAddParams struct {
	Project string `json:"project"`
	Rule    Policy `json:"rule"`
	Index   *int   `json:"index,omitempty"`
}

// PolicyUpdateParams replaces the rule at Index (required). Hash, if
// given, must be the hash of the rule there (PolicyRule.Hash).
type PolicyUpdateParams struct {
	Project string `json:"project"`
	Index   *int   `json:"index"`
	Hash    string `json:"hash,omitempty"`
	Rule    Policy `json:"rule"`
}

type PolicyRemoveParams struct {
	Project string `json:"project"`
	Index   *int   `json:"index"`
	Hash    string `json:"hash,omitempty"`
}

// PolicyMoveParams moves the rule at From so that it ends up at To (both
// required). Hash is that of the rule at From.
type PolicyMoveParams struct {
	Project string `json:"project"`
	From    *int   `json:"from"`
	To      *int   `json:"to"`
	Hash    string `json:"hash,omitempty"`
}

// PolicyTestParams asks what the project's rules would decide for a
// request: the tool kind, the shell command, the paths, the MCP tool
// ("<server>.<tool>"). Rules, if given, are tested instead of the
// project's (a rule being edited, unsaved). Stop (plan, ask, edits,
// auto) adds the stop's rule after the policies, as in a session in that
// stop; its worktree is Workspace's (default: the project's main
// workspace), and a relative path counts from there.
type PolicyTestParams struct {
	Project   string    `json:"project"`
	Kind      string    `json:"kind,omitempty"`
	Command   string    `json:"command,omitempty"`
	Paths     []string  `json:"paths,omitempty"`
	Tool      string    `json:"tool,omitempty"`
	Stop      string    `json:"stop,omitempty"`
	Workspace string    `json:"workspace,omitempty"`
	Rules     *[]Policy `json:"rules,omitempty"`
}

type PolicyTestResult struct {
	Action string `json:"action"` // allow | deny | ask
	Rule   int    `json:"rule"`   // index of the deciding rule; -1: none matched, sulky asks
	Reason string `json:"reason"`
	// Trace is every rule in order up to the deciding one (all of them
	// when none decides) and how it fared: kind | command | path | tool |
	// chained (an allow that does not cover chained commands) | match.
	// With a stop and no rule deciding, the last entry is the stop's (rule
	// -1, stop set): match | kind | outside | asks.
	Trace []attention.RuleCheck `json:"trace"`
	// Stop names the stop whose rule decided (edits, auto); "" when a rule
	// did or nothing allowed.
	Stop string `json:"stop,omitempty"`
}

// ---- notification and daemon settings ([notify], [daemon]) ----

const (
	MConfigNotify    = "config.notify"     // no params; result NotifyConfig
	MConfigSetNotify = "config.set_notify" // params NotifyPatch; result NotifyConfig
	MNotifyTest      = "notify.test"       // params NotifyTestParams; result NotifyTestResult
	MConfigDaemon    = "config.daemon"     // no params; result DaemonConfig
	MConfigSetDaemon = "config.set_daemon" // params DaemonPatch; result DaemonConfig
	MConfigEditor    = "config.editor"     // no params; result EditorConfig
	MConfigSetEditor = "config.set_editor" // params EditorPatch; result EditorConfig
)

// NotifyConfig is [notify] with defaults resolved, the notify switch of
// every project, and whether a client shows notifications itself.
type NotifyConfig struct {
	MacOS bool `json:"macos"` // Notification Center (default on; macOS only)
	// NtfyURL is shown without user info and query values, which may hold
	// a token; the topic in the path is the secret ntfy relies on, and the
	// person needs to see it. Send a whole new URL to change it.
	NtfyURL     string `json:"ntfy_url,omitempty"`
	NtfyDetails bool   `json:"ntfy_details,omitempty"` // agent text and commands to ntfy too
	// NtfyTokenSet: the key store holds a bearer token for the ntfy server
	// (NotifyPatch.NtfyToken). The token itself never comes back.
	NtfyTokenSet bool            `json:"ntfy_token_set,omitempty"`
	MinInterval  string          `json:"min_interval"` // between two notifications of one session
	Projects     map[string]bool `json:"projects"`     // project id → notify
	// Claimed: a client holds notify.claim, so Notification Center is left
	// to it (ntfy is not).
	Claimed bool `json:"claimed,omitempty"`
}

// NotifyPatch changes what it names: nil stays, an empty string removes
// the key (back to its default). Projects changes only the projects given.
type NotifyPatch struct {
	MacOS       *bool   `json:"macos,omitempty"`
	NtfyURL     *string `json:"ntfy_url,omitempty"`
	NtfyDetails *bool   `json:"ntfy_details,omitempty"`
	// NtfyToken is write-only: a bearer token for a private ntfy server,
	// stored in the daemon's key store (never config.toml) and sent as
	// `Authorization: Bearer`. An empty string removes it.
	NtfyToken   *string         `json:"ntfy_token,omitempty"`
	MinInterval *string         `json:"min_interval,omitempty"`
	Projects    map[string]bool `json:"projects,omitempty"`
}

// NotifyTestParams sends a test notification through the same path as a
// real one (an event on the topic notify, then each sender). Sender
// limits it to macos or ntfy; empty: all that are on.
type NotifyTestParams struct {
	Sender string `json:"sender,omitempty"`
}

type NotifyTestResult struct {
	Sent []NotifySend `json:"sent"`
}

// NotifySend is what one sender did with the test notification.
type NotifySend struct {
	Sender string `json:"sender"` // macos | ntfy
	Status string `json:"status"` // sent | skipped | failed
	Detail string `json:"detail,omitempty"`
}

// DaemonConfig is [daemon] with defaults resolved. Path is set with
// config.set_path.
type DaemonConfig struct {
	Path          string `json:"path,omitempty"`
	StalledAfter  string `json:"stalled_after"`  // a running session without events this long is stalled
	ConflictCheck string `json:"conflict_check"` // how often the git check runs; "0": only after turns
	PortRange     []int  `json:"port_range"`     // [from, to], inclusive
	PortBlock     int    `json:"port_block"`     // ports per workspace
	// KeyStore is `[daemon] key_store`: auto, keychain, systemd-creds or
	// file. Where it resolves to is in system.check's key_store.
	KeyStore string `json:"key_store,omitempty"`
	// CloneDir is `[daemon] clone_dir` as written, or ~/src: where
	// project.clone puts a clone without a target (a leading ~ is the
	// daemon user's home).
	CloneDir string `json:"clone_dir,omitempty"`
	Note     string `json:"note,omitempty"`
	// ConfigFile is the daemon's config.toml (on the daemon's machine), to
	// open in an editor.
	ConfigFile string `json:"config_file"`
}

// DaemonPatch changes what it names: nil stays, an empty string removes
// the key (back to its default).
type DaemonPatch struct {
	StalledAfter  *string `json:"stalled_after,omitempty"`
	ConflictCheck *string `json:"conflict_check,omitempty"`
	PortRange     *[]int  `json:"port_range,omitempty"` // two numbers; empty: default
	PortBlock     *int    `json:"port_block,omitempty"` // 0: default
	KeyStore      *string `json:"key_store,omitempty"`  // auto, keychain, systemd-creds, file; "": auto
	CloneDir      *string `json:"clone_dir,omitempty"`  // absolute or ~/…; "": ~/src
}

// ---- the editor ([editor]) ----

// EditorInfo is an editor sulky knows, as found on the daemon's machine.
type EditorInfo struct {
	ID   string `json:"id"`             // what [editor] name says: vscode, zed, …
	Name string `json:"name"`           // VS Code, Zed, …
	Path string `json:"path,omitempty"` // its command, or its app when it has none here
	// Remote: it can open files on another machine over SSH (a value of
	// [editor] remote); set in Known only.
	Remote bool `json:"remote,omitempty"`
}

// EditorConfig is [editor] with what the daemon found. Editors are looked
// up on the daemon's machine (its PATH and apps), so a client on another
// machine cannot open files with them.
type EditorConfig struct {
	Name    string `json:"name"`              // auto, or an editor id
	Command string `json:"command,omitempty"` // replaces the editor's own command
	// Remote is [editor] remote: auto, off, or the id of the editor that
	// opens files of a daemon on another machine. Clients on that other
	// machine read it and look for the editor there; the daemon never uses it.
	Remote string `json:"remote"`
	// NameLabel is the name of the configured editor as a person reads it;
	// empty for auto.
	NameLabel string `json:"name_label,omitempty"`
	// Resolved is the editor "open in editor" starts; absent when none is
	// found (or the configured one is not installed).
	Resolved  *EditorInfo `json:"resolved,omitempty"`
	Available bool        `json:"available"` // Resolved is set
	// Found are the installed editors, in the order auto tries them.
	Found []EditorInfo `json:"found"`
	// Known are all the editors sulky can open (ID and Name only), for a
	// picker that also shows the ones not installed.
	Known []EditorInfo `json:"known"`
}

// EditorPatch changes what it names: nil stays, an empty string removes
// the key (back to its default).
type EditorPatch struct {
	Name    *string `json:"name,omitempty"`
	Command *string `json:"command,omitempty"`
	Remote  *string `json:"remote,omitempty"`
}

// ---- previews and sums (priority 3 of the app's gap list) ----

const (
	MWorkspaceFile = "workspace.file" // params WorkspaceFileParams; result workspace.FileContent
	MProjectUsage  = "project.usage"  // params ProjectUsageParams; result ProjectUsageResult

	MProjectActivity = "project.activity" // params ProjectActivityParams; result ProjectActivityResult
)

// ProjectActivityParams: the window [From, To) in unix ms; To 0 is now,
// From 0 a day before To. At most 31 days.
type ProjectActivityParams struct {
	Project string `json:"project"`
	From    int64  `json:"from,omitempty"`
	To      int64  `json:"to,omitempty"`
}

// ProjectActivityResult has one lane per workspace that was active in the
// window, or still is: its sessions' time per status and its commits.
type ProjectActivityResult struct {
	Project string         `json:"project"`
	From    int64          `json:"from"`
	To      int64          `json:"to"`
	Lanes   []ActivityLane `json:"lanes"`
}

// ActivityLane: Spans come from each session's log (the fold's statuses)
// as far as its turns are indexed, plus the live status (stalled and
// handed off included) of a session that is newer; a stopped session's
// time after its end is no span. Commits are the branch's own (in the
// main workspace: HEAD's), not read for an archived workspace.
type ActivityLane struct {
	Workspace   string                 `json:"workspace"` // ref
	WorkspaceID string                 `json:"workspace_id"`
	Archived    bool                   `json:"archived,omitempty"`
	Spans       []store.StateSpan      `json:"spans"`
	Commits     []workspace.CommitInfo `json:"commits,omitempty"`
}

// WorkspaceFileParams asks for a read-only preview of a file: Path
// relative to Repo (which may be left out in a workspace with one repo)
// or absolute, as agents name files. MaxBytes defaults to 256 KiB, at
// most 1 MiB.
// Turns adds which turn last wrote each line range (FileContent.turns).
type WorkspaceFileParams struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo,omitempty"`
	Path      string `json:"path"`
	MaxBytes  int    `json:"max_bytes,omitempty"`
	Turns     bool   `json:"turns,omitempty"`
	// Archived workspace only: the turn-ending sequence and its session.
	Turn    int64  `json:"turn,omitempty"`
	Session string `json:"session,omitempty"`
}

// WorkspacePurgeParams explicitly confirms deletion of archived
// workspaces' history and snapshots. It leaves branches intact.
//
// Workspace names one archive; without Confirm the call is refused with
// CodeConfirm.
// Without Workspace a filter picks the archives: All, or those archived
// before ArchivedBefore, optionally of one Project. A filter without
// Confirm only reports what would go. ArchivedBefore is a point in time,
// not an age, so the archives a report listed are the ones a confirmed
// call purges: an archive made after the report is always newer.
type WorkspacePurgeParams struct {
	Workspace string `json:"workspace,omitempty"`
	Confirm   bool   `json:"confirm"`
	// All: every archive (of Project, if set). Not with ArchivedBefore.
	All bool `json:"all,omitempty"`
	// ArchivedBefore (unix ms): the archives archived before it.
	ArchivedBefore int64  `json:"archived_before,omitempty"`
	Project        string `json:"project,omitempty"`
}

// WorkspacePurgeResult reports the archive and each snapshot ref dropped,
// including progress if a repository could not be written. A filter
// fills Items instead, one per archive it matched, the most recently
// archived first.
type WorkspacePurgeResult struct {
	ID        string      `json:"id"`
	Workspace string      `json:"workspace"`
	Repos     []string    `json:"repos"`
	Items     []PurgeItem `json:"items,omitempty"`
	// Applied: the filter's archives were purged (Confirm), not only
	// listed.
	Applied bool `json:"applied,omitempty"`
}

// PurgeItem is one archive a purge filter matched: what it is (the day it
// was archived, its runs, its branches) and, once applied, whether it went.
// One that failed stays archived; Error says why.
type PurgeItem struct {
	ID         string        `json:"id"`
	Workspace  string        `json:"workspace"` // project/name
	Title      string        `json:"title,omitempty"`
	ArchivedAt int64         `json:"archived_at"`
	Runs       int           `json:"runs"`
	Branches   []PurgeBranch `json:"branches,omitempty"`
	Done       bool          `json:"done,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// PurgeBranch is an archive's own branch in a repo; a purge never deletes
// it. State: kept, deleted or unknown if git could not check.
type PurgeBranch struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	State  string `json:"state"`
}

// ProjectUsageParams: sessions started since Since (unix ms; 0: all) of
// Project, or of every project when Project is empty (archived workspaces
// included, as for one).
type ProjectUsageParams struct {
	Project string `json:"project,omitempty"`
	Since   int64  `json:"since,omitempty"`
	// Harness and AuthMode limit every part of the result (rows, by
	// model, by workspace, by day) to one account, so a client that shows
	// one subscription or API key gets numbers of that account alone:
	// UsageWorkspace and UsageDay name no account, so only the daemon can
	// split them. Empty: no limit; either one alone limits only itself.
	Harness  string `json:"harness,omitempty"`
	AuthMode string `json:"auth_mode,omitempty"`
	// TZ is an IANA zone name (Europe/Berlin): ByDay's days are the local
	// days of that zone, midnight to midnight, so the bar for "today" is
	// the person's today. Empty: UTC days. An unknown zone is invalid
	// params.
	TZ string `json:"tz,omitempty"`
	// Days is how many days ByDay covers, today included; 0: UsageDays.
	// More than MaxUsageDays are cut to it; negative is invalid params.
	Days int `json:"days,omitempty"`
}

// ProjectUsageResult sums what the agents reported, per harness and
// billing mode. A subscription session's cost (if the agent reports one)
// is what the use would cost, not billed per use: show it as such.
//
// ByModel and ByWorkspace group the tokens of the turns that ended since
// Since (a turn counts for its session's model). ByDay has one entry per
// day (UTC, or of the params' TZ) for the last Days days (UsageDays by
// default), today included, oldest first, whatever Since is. For every
// project (Project empty) each part sums them all; ByWorkspace's refs
// name the project.
type ProjectUsageResult struct {
	Project     string                 `json:"project"` // empty: every project
	Since       int64                  `json:"since,omitempty"`
	Rows        []store.UsageRow       `json:"rows"`
	ByModel     []store.UsageModel     `json:"by_model"`
	ByWorkspace []store.UsageWorkspace `json:"by_workspace"`
	ByDay       []store.UsageDay       `json:"by_day"`
}

// UsageDays is how many days ProjectUsageResult.ByDay covers when the
// params ask for no number.
const UsageDays = 28

// MaxUsageDays caps ProjectUsageParams.Days: every day is an entry in
// every answer, and a daily chart gains nothing from more than a quarter.
const MaxUsageDays = 90

type WorkspaceListParams struct {
	Project string `json:"project,omitempty"`
	// Landed fills WorkspaceRepo.Landed/LandedBy/OwnCommits for worktree
	// branches. It asks the forge about pull requests, so it is slower:
	// only on request.
	Landed bool `json:"landed,omitempty"`
	// Archived lists the archived workspaces instead, the most recently
	// archived first, each repo with its branch_state (kept, deleted or unknown).
	// Before (unix ms, an archived_at) pages back: only those archived
	// before it; Limit caps the page (0: 50). Both apply only with
	// Archived. A full page may have more.
	Archived bool  `json:"archived,omitempty"`
	Before   int64 `json:"before,omitempty"`
	Limit    int   `json:"limit,omitempty"`
}

type WorkspaceCreateParams struct {
	Project string `json:"project"`
	// Name is the workspace's short name (its folder, its branch
	// sulky/<name>). Empty: made from the first words of prompt, unique in
	// the project (-2, -3, … when taken). With no prompt and no
	// attachments either, a free word from sulky's list (linden, rowan, …)
	// and no agent starts: the workspace reads branch_auto, and the first
	// session.start with a prompt renames its new branch from the prompt's
	// words once, before the agent runs, while nothing is pushed and no
	// pull request exists; the folder keeps the word.
	Name string `json:"name,omitempty"`
	// Place is where the workspace works: new (a worktree per git repo on
	// a new branch sulky/<name> from base), branch (a worktree on the
	// existing branch), direct (the project folder itself: no worktree, no
	// setup, no copy_files, a port block of its own; several may share
	// it). Empty: the project's branching (new, pick → branch, direct). A
	// project without git repos always works directly.
	Place string `json:"place,omitempty"`
	// Branch is the existing branch of place branch: local, or a remote's
	// (a local branch tracking it is made). A branch checked out
	// elsewhere is refused; the dry run says where (repos' checked_out).
	Branch string `json:"branch,omitempty"`
	// Base is what place new branches from ("": each repo's default
	// branch).
	Base string `json:"base,omitempty"`
	// Prompt starts the workspace's first session with it once the
	// workspace is ready: at once, or when its setup ended well (as
	// session.start with after_setup; start_pending meanwhile). Harness,
	// Model, Effort, Stop and Attachments go with that start as in
	// session.start: model and effort are option values as the harness
	// names them; one the agent does not offer is a warning of that
	// start, which keeps the agent's own (a held start has nobody to tell).
	// All of them stay with the held start, also across a restart.
	Prompt      string       `json:"prompt,omitempty"`
	Harness     string       `json:"harness,omitempty"`
	Model       string       `json:"model,omitempty"`
	Effort      string       `json:"effort,omitempty"`
	Stop        string       `json:"stop,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	// DryRun only says what would be created: the result has no id, its
	// repos say whether a branch is reused (reused) and from which base,
	// with place branch where it is checked out (checked_out), port_base
	// is the block it would get now, state whether a setup runs, name the
	// name it would get, start (with a prompt or attachments) what the
	// first session would start with.
	DryRun bool `json:"dry_run,omitempty"`
}

// WorkspaceCreateManyParams creates the workspace Name in every project
// of Projects, or of the sidebar group Group (exactly one of the two),
// each on a new branch from Base ("" each repo's default branch): direct
// and an existing branch do not carry across projects. Name defaults to
// the one the prompt gives (as workspace.create makes it), so every
// project gets the same name; where it is taken the item fails with
// workspace_name_taken and the next free name there, and nothing is
// renamed. Harness, Model, Effort and Stop apply to every project; empty
// means each project's own. DryRun only says what each would get.
type WorkspaceCreateManyParams struct {
	Projects []string `json:"projects,omitempty"`
	Group    string   `json:"group,omitempty"`
	Name     string   `json:"name,omitempty"`
	Prompt   string   `json:"prompt,omitempty"`
	Base     string   `json:"base,omitempty"`
	Harness  string   `json:"harness,omitempty"`
	Model    string   `json:"model,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	Stop     string   `json:"stop,omitempty"`
	DryRun   bool     `json:"dry_run,omitempty"`
}

// WorkspaceCreateManyResult has one item per project, in the order given
// (a group's order); Name is the name every project was asked for.
type WorkspaceCreateManyResult struct {
	Name    string                    `json:"name"`
	Items   []WorkspaceCreateManyItem `json:"items"`
	Applied bool                      `json:"applied"`
}

// WorkspaceCreateManyItem is one project of workspace.create_many. Workspace is
// what was created, or with dry_run what would be (as workspace.create's
// dry run returns it); Done: it was created. Error and ErrorMsg say why
// not (a taken name carries the next free one, a repo without commits
// says so).
type WorkspaceCreateManyItem struct {
	Project   string           `json:"project"`
	Workspace *store.Workspace `json:"workspace,omitempty"`
	Done      bool             `json:"done,omitempty"`
	Error     string           `json:"error,omitempty"`
	ErrorMsg  *msg.Message     `json:"error_message,omitempty"`
}

// Target addresses a session either by id or by workspace ref
// ("project/workspace" or "project" for main) → its latest session.
type Target struct {
	Session   string `json:"session,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

// SessionCancelSubagentParams: session.cancel_subagent cancels only the
// subagent Subagent (its id as session.subagents gives it; required),
// where the harness offers that (Subagent.cancellable: Claude with child
// sessions). The agent's turn goes on; only the approvals of that
// subagent and of those it started are cancelled.
type SessionCancelSubagentParams struct {
	Target
	Subagent string `json:"subagent"`
}

type SessionStartParams struct {
	Workspace string `json:"workspace"`
	Harness   string `json:"harness,omitempty"`
	Model     string `json:"model,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Effort    string `json:"effort,omitempty"`
	// Stop to start in (plan, ask, edits, auto). It sets the mode, so
	// mode is ignored with it; in a project with approvals = "ask" edits
	// and auto start as ask (a warning). The project's stop and mode
	// apply only when neither stop nor mode is given.
	Stop   string `json:"stop,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// Attachments go with the first prompt (see SessionPromptParams).
	Attachments []Attachment `json:"attachments,omitempty"`
	// AfterSetup: while the workspace's setup runs or after it failed,
	// hold the start until a run ends well instead of refusing it (also
	// across a restart; a failed setup keeps it for the next run, a newer
	// start replaces it). The result then has no id, and the workspace
	// shows start_pending.
	AfterSetup bool `json:"after_setup,omitempty"`
}

// Session options: model, mode, effort and whatever else the agent
// offers, changed while the session runs.
const (
	MSessionOptions   = "session.options"   // params Target; result SessionOptionsResult
	MSessionConfigure = "session.configure" // params SessionConfigureParams; result SessionConfigureResult; error CodeConfirm without confirm
	// The agent's slash commands and skills, for completion in a composer.
	// A command is sent as prompt text: "/name" plus what its hint asks for.
	MSessionCommands = "session.commands" // params Target; result SessionCommandsResult

	// Full-text search over the transcripts of all sessions, also ended
	// and archived ones.
	MSessionSearch = "session.search" // params SessionSearchParams; result SessionSearchResult
)

// SessionSearchParams: Query is what the person typed – words (all must
// occur, each of two letters or more also as the start of a longer word)
// and "quoted phrases"; no search syntax of its own. Project and
// Workspace narrow it (Workspace: an active workspace as other methods
// take it, or the ref of an archived one); Limit defaults to 50, at most
// 200.
type SessionSearchParams struct {
	Query     string `json:"query"`
	Project   string `json:"project,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	// Kinds keeps hits of these transcript entry kinds only (SearchHit.kind,
	// e.g. ["prompt"] for the person's own prompts). With Kinds the query
	// may be empty: the newest entries of those kinds, newest first.
	Kinds []string `json:"kinds,omitempty"`
}

// SessionSearchResult lists matching transcript entries, best first. The
// index follows each session when its turns end (also runs the agent
// starts itself), so a turn still running is not in it yet.
type SessionSearchResult struct {
	Hits []store.SearchHit `json:"hits"`
}

// SessionCommandsResult lists what the agent offers as slash commands and
// skills; also the data of the session.commands_changed event.
type SessionCommandsResult = attention.CommandsView

// SessionOptionsResult lists what the agent offers, with current values.
// The event session.options_changed carries the same.
type SessionOptionsResult = attention.OptionsView

// SessionConfigureParams changes options; empty fields stay as they are.
// Values must be ones the agent offers (SessionOptionsResult).
type SessionConfigureParams struct {
	Target
	Model   string            `json:"model,omitempty"`
	Mode    string            `json:"mode,omitempty"`
	Effort  string            `json:"effort,omitempty"`
	Options map[string]string `json:"options,omitempty"` // other options by id, e.g. {"fast": "on"}
	// Stop sets a stop of SessionOptionsResult.stops (plan, ask, edits,
	// auto): the harness options it maps to and how sulky answers the
	// session's permission requests; not together with mode.
	Stop string `json:"stop,omitempty"`
	// Confirm allows leaving an asking mode in a project with approvals =
	// "ask" (SessionOptionsResult.Guarded), or switching to stop edits or
	// auto there (Stop.locked); without it that fails with CodeConfirm.
	Confirm bool `json:"confirm,omitempty"`
}

type SessionConfigureResult struct {
	Session  store.Session        `json:"session"`
	Options  SessionOptionsResult `json:"options"`
	Warnings []string             `json:"warnings,omitempty"` // e.g. a value the agent changed again
}

type SessionPromptParams struct {
	Target
	Text string `json:"text"`
	// Attachments: files and images sent with the text. A file inside the
	// workspace goes as a link the agent reads itself; an image as the
	// image; a text file outside the workspace embedded (up to 1 MB);
	// anything else is refused.
	Attachments []Attachment `json:"attachments,omitempty"`
	// AfterReset holds the prompt back while the session is rate limited,
	// until the time the agent gave for the limit's end (plus a few
	// seconds); the daemon sends it then, also after a restart. Held
	// prompts form a list (store.Session.PromptsQueued): a new one goes to
	// its end and they go out in order. Not rate limited and nothing held:
	// sent at once; not limited but prompts held: held until the turn
	// ends, behind them. A limit without an end time (OpenCode) is
	// refused.
	AfterReset bool `json:"after_reset,omitempty"`
	// AfterTurn holds the prompt back while a turn runs (also one waiting
	// on an approval) and sends it when the turn ends, also after a
	// restart; no turn runs and nothing held: sent at once. It goes to
	// the end of the held prompts; the first goes out when a turn ends,
	// the next when the turn after ends. A turn that ends in a rate limit
	// with an end time keeps the first until then.
	AfterTurn bool `json:"after_turn,omitempty"`
	// ReleaseHeld sends now despite a rate limit ("Send Now Anyway") and
	// lets the prompts held for the limit's end go first, in their order:
	// the first goes out at once, the others and then this one each when
	// the turn before ends, as with after_turn. A turn that ends in a new
	// limit holds the rest until its end. Nothing held: sent at once.
	ReleaseHeld bool `json:"release_held,omitempty"`
	// From sends the prompt as the agent of this session, which the
	// transcript then names (Entry.from) instead of the person: sulky's
	// tool send_prompt sets it to the planning agent's own session. Only
	// a session of the workspace that started the target's workspace
	// (spawned_by) is taken; held prompts keep it.
	From string `json:"from,omitempty"`
}

// MSessionUnqueue drops a held prompt (SessionUnqueueParams.id; empty:
// the first).
const MSessionUnqueue = "session.unqueue" // params SessionUnqueueParams; result store.Session

// SessionQueued is the data of the event session.queued: for the first
// held prompt when it goes out (unix seconds), or after_turn: when the
// running turn ends; both empty once nothing is held. Text is the first
// held prompt's, Prompts all of them in order (as
// store.Session.PromptsQueued).
type SessionQueued struct {
	QueuedFor int64                `json:"queued_for"`
	AfterTurn bool                 `json:"after_turn,omitempty"`
	Text      string               `json:"text,omitempty"`
	Prompts   []store.QueuedPrompt `json:"prompts,omitempty"`
}

// MSessionContextHistory lists a session's finished turns with the
// context and cost the agent reported after each (for the per-turn bars,
// the average and a forecast). It follows the index pass, which runs when
// a turn ends.
const MSessionContextHistory = "session.context_history" // params Target; result SessionContextHistoryResult

// SessionContextHistoryResult: BeforeFirst says a rewind can go back to
// before the first turn (session.fork's before_first): a snapshot was
// taken before the session's first prompt went out and no turn of it
// began earlier (not a fork's copied turns, history a reclaim replayed,
// or a session from before snapshots).
type SessionContextHistoryResult struct {
	Session     store.Session `json:"session"`
	Turns       []store.Turn  `json:"turns"`
	BeforeFirst bool          `json:"before_first,omitempty"`
}

// Attachment is a file on the daemon's machine (path) or content sent along
// (data with mime_type and name, e.g. a pasted screenshot).
type Attachment = attention.Attachment

type SessionEventsParams struct {
	Target
	AfterSeq int64 `json:"after_seq,omitempty"`
	Limit    int   `json:"limit,omitempty"`
}

type SessionEventsResult struct {
	Session store.Session `json:"session"`
	Events  []store.Event `json:"events"`
}

type SessionTranscriptParams struct {
	Target
	Limit int `json:"limit,omitempty"` // last N entries (default 200)
	// BeforeSeq pages back: the last Limit entries that start before this
	// seq (an entry's seq from an earlier page, or a search hit's).
	BeforeSeq int64 `json:"before_seq,omitempty"`
	// Output: entries carry their tool call's output (Entry.output,
	// .output_cut); left out otherwise, which keeps pages small.
	Output bool `json:"output,omitempty"`
	// Subagent (Subagent.id) limits the entries to that subagent's own and
	// those of the subagents it started, directly or not; the result then
	// carries the subagent with its prompt and report. An unknown id fails
	// with CodeNotFound.
	Subagent string `json:"subagent,omitempty"`
}

type SessionTranscriptResult struct {
	Session store.Session     `json:"session"`
	Entries []attention.Entry `json:"entries"`
	LastSeq int64             `json:"last_seq"`       // live session.event updates continue after this seq
	More    bool              `json:"more,omitempty"` // older entries remain before the first one
	// Subagent is the subagent asked for (SessionTranscriptParams.subagent).
	Subagent *attention.Subagent `json:"subagent,omitempty"`
}

// SessionOutlineParams names the session whose outline is wanted.
type SessionOutlineParams struct {
	Target
}

// OutlineTurn is one turn of the outline (attention.OutlineTurn).
type OutlineTurn = attention.OutlineTurn

// OutlineHeading is one heading of an agent message in the outline
// (attention.OutlineHeading).
type OutlineHeading = attention.OutlineHeading

// SessionOutlineResult lists every turn of the session's log, oldest
// first: the finished ones numbered 1..n as session.context_history
// numbers them and the running one, if any, as n+1 (end_seq 0). A turn has
// its prompt's first line (or self_started: the agent started the run itself), the
// planner that sent it (from), what its end said (failed), whether a
// permission request waits (waiting, the running turn only), the files its
// edits named and the agent's own headings of levels 1 to 3, at most 8,
// with more_headings counting the rest. A heading names the message entry
// (seq) and its position among the message's headings (index).
type SessionOutlineResult struct {
	Session store.Session `json:"session"`
	Turns   []OutlineTurn `json:"turns"`
}

// SessionToolOutputParams names one tool call of a session: the agent's
// or any of its subagents' (Entry.tool_call_id).
type SessionToolOutputParams struct {
	Target
	ToolCallID string `json:"tool_call_id"`
}

// SessionToolOutputResult is what the tool call put out, as
// session.transcript with output carries it on the call's entry
// (Entry.output, .output_cut): its last lines, without the Markdown fence
// and the harness's trailers. An unknown tool call id fails with
// CodeNotFound.
type SessionToolOutputResult struct {
	Output    string `json:"output"`
	OutputCut int    `json:"output_cut,omitempty"`
}

type ApprovalListParams struct {
	All     bool   `json:"all,omitempty"` // include decided ones
	Session string `json:"session,omitempty"`
}

type ApprovalDecideParams struct {
	ID       string `json:"id"`
	Decision string `json:"decision"` // allow_once | allow_always | reject_once | reject_always | allow | reject
	// OptionID picks one option by id instead of by kind (an agent may
	// offer two options of one kind; see store.Approval.options).
	OptionID string `json:"option_id,omitempty"`
	// Confirm allows an answer that switches to a mode that does not ask
	// (leaving plan mode) in a project with approvals = "ask"; without it
	// that fails with CodeConfirm.
	Confirm bool `json:"confirm,omitempty"`
}

// ApprovalAnswerParams answers a question (an approval whose question is
// set): Action accept with Answers by field id (QuestionField.id, or its
// other.id for the free text), or decline. A choice's answer is the
// option's value, a multiple choice's a list of values, a bool's true or
// false, a number's a number. Stopping the turn cancels the question.
type ApprovalAnswerParams struct {
	ID      string         `json:"id"`
	Action  string         `json:"action"` // accept | decline
	Answers map[string]any `json:"answers,omitempty"`
}

type SubscribeParams struct {
	Topics []string `json:"topics"` // "all" | "project:<id>" | "session:<id>" | "notify"
}

type SubscribeResult struct {
	Rev int64 `json:"rev"`
}

// Event re-exports bus.Event for clients.
type Event = bus.Event
