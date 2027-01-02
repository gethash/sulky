# Sulky product specification

Sulky runs coding agents across a person's projects and brings requests for attention into one inbox. This document defines the terms and behavior shared by the daemon and its clients. The [architecture](../ARCHITECTURE.md) describes the implementation, and the [harness findings](spikes/README.md) record what each adapter does.

## 1. Problem

Several agents can work on different tasks at once. The person using them needs to see which workspace each agent is changing, which requests need an answer, and how to resume earlier work.

## 2. Goals

- Manage projects, workspaces and agent sessions independently of the client that starts them.
- Show activity across projects and let a person inspect a single workspace's conversation, changes and terminals.
- Support different harnesses within a project. Show the harness, model, authentication method and reported usage for each session.
- Keep sessions and terminals available through client and daemon restarts. Let a person take a conversation into the harness's own CLI and reclaim it afterwards.

## 3. Boundaries

Sulky serves one user through a local Unix socket. The harness handles reasoning, tools and model access. The workspace provides the agent's working directories and processes. It shares the operating-system user's permissions. Remote clients connect through SSH.

## 4. Concepts

| Term | Meaning |
|---|---|
| Project | A named group of one or more repositories or ordinary directories, with shared settings for agents, scripts and approvals. |
| Repository | A configured project directory. A Git repository can supply a worktree for each task. An ordinary directory is shared. |
| Workspace | The place where a task happens. It owns its terminals, port block and session history. Its short name identifies it in commands and paths. Its display title can change. |
| Place | Where a workspace uses each repository: a worktree on a new branch, a worktree on an existing branch, or the project directory itself. Every project has a `main` workspace on its own directories: the project folder. The app and TUI call it "your folder" and list it only once an agent has talked there. |
| Harness | The coding agent that sulky drives through the Agent Client Protocol (ACP). The built-in integrations are Claude Code, OpenCode, Codex and Antigravity CLI. |
| Session or run | One agent conversation in a workspace. The CLI and API call it a session. The app and TUI show it as a run in the workspace history. A workspace can have many runs and at most one active session. |
| Turn | The work associated with one prompt within a run. Turn boundaries organize the transcript and its file changes. |
| Subagent | A helper to which the running agent delegates work. The harness can report its task, state, actions and result within the parent conversation. A child workspace started by a planner has its own workspace, harness and runs. |
| Shim | The process that owns a session's harness and records its events. A terminal shim owns a terminal process and its PTY. |
| Inbox | A cross-project list of work that needs attention, including approvals, failed setup, proposals and finished work to review. |

## 5. Architecture

The CLI, TUI and native macOS app use the daemon's JSON-RPC API. A session shim owns each harness connection. Restarting the daemon reconnects it to the shim and replays the log. Terminal shims keep shells and development servers alive the same way. On macOS, launchd can manage the daemon. On headless Linux, a systemd user unit serves that role.

The default home is `~/.sulky`. It holds project configuration in `config.toml`, the daemon socket in `run/sulky.sock`, and per-session logs in `sessions/<id>/events.jsonl`. See the [architecture](../ARCHITECTURE.md) for process boundaries, transports and storage.

## 6. Data model

### 6.1 Relationships

A project owns repositories and workspaces. A workspace records its place and branch for each repository and owns its runs. A session records ordered events. Permission requests are identified by session and sequence number so a client can answer the same request after reconnecting.

### 6.2 Persistent state

The shim appends the conversation to the event log. The daemon folds its records into session state and indexes transcripts, usage and activity in SQLite. Configuration edits go through the TOML writer so comments and user choices survive a reload. The [store migrations](../internal/store/migrations) define the database schema, and the [model](model.md) explains what must survive a restart or an upgrade.

## 7. Session state and attention

### 7.1 Session states

The daemon derives session state from recorded events. A turn in progress is `running`. A permission request can move it to `needs_approval`, a finished turn to `awaiting_input`, and a reported limit to `rate_limited`. A quiet running session can become `stalled` after the configured interval. The next event clears that overlay. A handoff makes the session `external`. An unexpected process exit can produce `error`. The app and TUI display a stopped agent or an empty workspace as *idle*. The [session state table](guide/sessions.md#session-states-and-the-inbox) gives the raw values, display names and actions.

### 7.2 Project status

The board shows the highest-priority state and counts for each project. Approval requests take precedence over errors, rate limits, stalled sessions and sessions waiting for input.

### 7.3 Inbox

Items of equal urgency are ordered by waiting time, oldest first. A failed workspace setup or a failed held start can need attention before a session exists. The inbox also includes proposed workspaces, pull requests and finished work for review. A child workspace awaiting input stays out of the inbox while its planner waits for it and for the rest of that planner turn. In the clients, two or more child workspaces of one planner that need the person stand under one folded group row, drawn like a project row with the most urgent state and the counts by state; this is display only, each child is answered in its own workspace and every count still counts each child. The person can open, answer, snooze or acknowledge an item using its stable ID, and send a proposal whose pull request failed to open back to its agent with the reason (`inbox.send_back`).

## 8. Harness integration

### 8.1 Registry

The built-in registry and `[harness.*]` configuration describe how to start each agent, select its authentication environment, enforce permission requests and resume its conversations. The project selects a default harness. A session can select another. Project model, mode and effort defaults apply to the project's default harness. See the [harness guide](guide/harnesses.md) and [versioned adapter findings](spikes/README.md).

### 8.2 Session lifecycle

The daemon initializes the adapter with ACP protocol version 1 and starts or loads a conversation with the workspace as its working directory. It applies supported options from the harness, sends prompts and consumes streamed updates. A permission request records the options offered by that harness. A decision selects an option by its ACP kind. A cancellation answers outstanding requests and asks the harness to stop the turn. Replay reconstructs the conversation after reconnect without issuing the recorded actions again.

### 8.3 Shared project instructions and tools

Project instructions belong in `AGENTS.md`. A `CLAUDE.md` that includes it lets both files lead to the same instructions. Project MCP servers are supplied to the session. Sulky can also supply its own MCP server; in a workspace without a Git repository it offers no commit, pull request or pull request status, only the terminals and the orchestration tools. The harness definition controls adapter-specific configuration such as Codex's MCP timeout.

## 9. Authentication and usage

Each session records its harness, version and authentication mode. A subscription session receives an explicitly constructed environment. An API-key session needs the configured key from the daemon host's keychain. Provider-managed authentication stays with the harness. Sulky reports the usage and plan windows its integrations supply. Missing token or cost data stays unknown. The [harness guide](guide/harnesses.md#security-and-billing) describes credentials and billing.

## 10. Workspaces

### 10.1 Creation and placement

A project can default to a new branch, a branch selected by the person, or the project directory. The configuration value for branch selection is `branching = "pick"`. A creation request specifies `place = "branch"` and the branch name. A project with only ordinary directories works directly. The workspace can derive its short name from the first prompt; for a new branch the person can set it before creating (it names the folder and `sulky/<name>` and is not renamed later). Created with neither a name nor a prompt, the workspace takes a free word from sulky's list and starts no agent; the first prompt that starts its agent renames its new branch once from its words, before the agent runs and only while the branch is unpushed and has no pull request, and the folder keeps the word. A user-set title takes precedence over the agent's title.

For a new worktree, the daemon prepares the repositories, copies the configured files, reserves ports and runs setup. If setup fails, its output is available in the setup terminal and the first prompt stays held for retry. Direct workspaces share their project directories and skip worktree setup. A git repository without any commit can only work directly: a new worktree there, a restore into one and an agent's proposal are refused with `repo_no_commits` (the proposal already when the agent makes it), and adding the project warns about it. See [workspace placement](guide/workspaces.md#where-a-workspace-works).

### 10.2 Running work

Each workspace can have an agent, terminals and a development server. The daemon provides their workspace path, identifiers and allocated port range. Terminal shims retain the PTY and buffered output across daemon restarts. Multiple direct workspaces can use the same files at once. The UI identifies shared work, and file rewind is refused while another live session shares the folder.

A planner can propose or start child workspaces according to project policy. Those workspaces have their own sessions. The planner can choose the stop a child starts in, such as plan first. It cannot choose a stop the project's approvals forbid. Under `start`, a stop that asks less than the project's own waits for the person as a proposal. A planner can prompt its children, wait for their turns and read the results. Children cannot start further workspaces. The project can limit how many active children the planner starts. This limit controls concurrency and carries no monetary budget. See [agents that start workspaces](guide/workspaces.md#agents-that-start-workspaces).

The person can start all open proposals of one planner in one step (`workspace.accept_proposals`); each is checked and reported on its own, and the planner hears once. To follow one change up in several projects, the person creates the same workspace with the same first prompt in a list of projects or a sidebar group (`workspace.create_many`): ordinary workspaces in their own projects, on a new branch each, one name for all; a project where the name is taken or a repo has no commit is skipped and reported, never renamed.

### 10.3 Completing and archiving work

A workspace can show diffs by repository, branch, run, turn or commit. Its agent can contribute a commit and propose a pull request. The person chooses whether to push and open it; the daemon refuses a second open of the same workspace while one runs (`pr_in_progress`), so two pushes never race to create one pull request. Sulky supports GitHub, GitLab and Forgejo, and attributes assisted commits according to the project's trailer setting. Sulky never fetches by itself: `project.fetch` updates `origin/*` when the person asks, and with a forge token `origin_moved` and `branch_moved` say from the forge alone that a fetch would bring commits; `origin_new` and `branch_new` count them, from the forge's compare of the last fetched commit with its tip.

Archive checks active sessions, pending approvals, handoff and working-tree changes before teardown. Branch deletion requires an explicit request and is restricted to branches sulky created. The one standing request is a project's `archive_landed` (default `never`): the daemon then archives a worktree workspace whose work has landed, with no uncommitted changes, no running terminal and whose agent only waits, once it rested that long, deletes the branches sulky created and marks the archive `archived_by = auto`; it never purges. Archiving a direct workspace preserves its project folders. Archiving `main` preserves its runs in history and provides a fresh `main`; the app and TUI word it as clearing the folder conversation, and a `main` nothing ran in is not listed in their project tree (the Board and Needs you keep it). Restore, purge and prune have distinct effects and confirmation rules. See the [workspace guide](guide/workspaces.md#archived-workspaces) and the [destructive-operation rules](model.md).

## 11. Handoff and reclaim

Handoff locks the session against new prompts, waits for an active turn to finish and returns the harness's resume command after it exits. An open approval must be answered first. While the session is external, sulky sends it nothing. Reclaim prepares a new shim, appends a process epoch to the same session log and reopens the agent's session with ACP `session/resume`, which replays no history; it falls back to `session/load` where the agent cannot resume or resume fails, and a harness can choose `load` with `reclaim`. Start, handoff, reclaim and archive are serialized per workspace. Only the newest session can be reclaimed. Earlier sessions can be forked where supported. See [handoff and rewind](guide/workspaces.md#handing-a-session-over).

## 12. Approvals and policies

The daemon evaluates project rules in order when the harness asks for permission. Rules can match tool kind, command, path or MCP tool. An automatic allow requires explicit permission to match compound shell commands. A stop evaluates the remaining request after the policies have had their say. Edits and Auto use one-time allowances and leave mode-switch requests for the person.

A question the agent asks with choices (ACP `elicitation/create`) is an approval the person answers: it holds the session in `needs_approval`, stands in the inbox and notifies like a permission request, but no rule or stop answers it. The daemon reads every harness's form into one shape of fields and options; a form it cannot show is answered cancel at once and named in the transcript. A stopped turn cancels it, and the agent may withdraw it. sulky announces `elicitation.form` and `elicitation.url`, so a harness also forwards what others ask: MCP servers' requests and Claude Code's own dialogs (`Question.from`: agent, harness, mcp). The harnesses send no server name; the daemon takes the one MCP call that runs, else the question says "an MCP server". A request with a message and no fields is a yes/no (`Question.confirm`: Continue or Decline). A page to open (mode `url`, often an MCP server's sign-in, possibly outside a turn; `Question.link`: https, or http to this machine) is opened only by a client on the person's click, which then accepts; the transcript waits for the page until the server's `elicitation/complete` says it is done (Codex sends none: the waiting ends with the turn). The daemon never opens a link: it may run on another machine (#70), where the sign-in reports back to that machine.

In a project configured to ask, switching to a mode or stop that answers requests automatically requires confirmation. Starting, reclaiming or forking a session restores the asking guard. An approval records the selected option and the source of the decision. The [sessions guide](guide/sessions.md#approvals-and-policies) covers the policy tester, rule order and available stops.

## 13. Notifications

The daemon waits for an inbox state to settle before notifying. The app can claim delivery of macOS notifications and present actions for the pending request. While the app is closed, the daemon posts through the app's executable, so the notification shows as sulky. The daemon handles ntfy delivery. Remote notifications include workspace and state by default. Including message text or commands requires `ntfy_details`. Project notification settings also apply to ntfy. The daemon's `digest` sums up what happened without the person since a time; the app posts it as a summary notification on the hour or when it comes back. See [notifications](guide/harnesses.md#notifications).

## 14. API and CLI

### 14.1 Daemon API

Clients send newline-delimited JSON-RPC 2.0 messages over the Unix socket. A client can subscribe to revisions and must refresh its snapshot after a resync event. Operations that fail partway can return completed work in `error.data`. Destructive operations requiring a compatible preview have distinct check methods so an older daemon can reject an unknown request.

A rate-limited session can hold prompts through a daemon restart. `session.prompt` with `after_reset` queues a prompt for the reported reset. `release_held` (“Send Now Anyway” in the app) releases earlier held prompts first and appends the new prompt. Each turn finishes before the next prompt is sent. If another limit occurs, the remaining prompts wait for the next reset.

The [API schema](../api/schema.json) defines methods, parameters, results and events. The [architecture](../ARCHITECTURE.md) describes replay, indexing, event delivery and compatibility.

### 14.2 Command line

Commands use a project ID, a workspace reference such as `shop/checkout`, or a session ID. A project ID alone selects its main workspace where a workspace is expected. Session commands can use a workspace to select its latest session. The [CLI reference](reference/cli.md) is generated from the command tree.

## 15. Configuration

`config.toml` is the source of truth for projects, harnesses and project policy. Configuration edits are validated, serialized and written atomically. Settings that affect a new process take effect when the next session starts or is reclaimed. The [configuration reference](reference/configuration.md) gives the supported keys, defaults and examples.

## 16. User interfaces

The [terminal UI](guide/tui.md) and [macOS app](guide/app.md) present the same projects, workspaces, agents and inbox through the daemon API. The workspace transcript shows runs in sequence, groups work by turn, and can open a subagent's own activity. Workspace views provide access to terminals, files, changes and history. The [TUI keys](reference/tui-keys.md) and [app keys](reference/app-keys.md) document commands in their focus contexts. Both keep what waits for an answer (Needs you, the count in the header) apart from the proposals of agents, a new workspace or a pull request, which wait for a look in Review. Every TUI question names the keys that answer it in one foot line: `y/enter <verb>` where enter confirms, `y <verb> … enter does not confirm` where only `y` does.

The transcript has an outline of the shown run (`session.outline`, built from the daemon's folded log, so it covers turns older than a client has loaded and the running one): one entry per turn with its prompt's first line, its facts and the headings of the agent's own answers (levels 1–3, at most eight per turn). The app draws it as a tick rail with a panel (board 316) and gives the plan window the same rail over its headings; the TUI lists it with `T` (board 930). Earlier runs are not in it.

### 16.1 History and Timeline

History shows one repository's commits as a lane graph with ref chips, ahead and behind against upstream and base, and the session behind each commit. Its scopes are the branch's own commits, the branch with its base (commits the base gained are marked incoming), and every local branch. Pages hold 50 commits and stay stable while refs move; paging stops at 2,000 commits. An empty repository, a detached HEAD, a shallow clone or a branch without upstream is shown as a state, never as an error. While a client shows History or a Timeline it holds a lease, and the daemon tells it when the workspace's refs move.

A commit names its session only through its `Sulky-Session` and `Sulky-Turn` trailers. The daemon adds them to commits from the agent's `commit` tool, and sulky's git hooks add them to the agent's own `git commit`, together with the session's `Assisted-by: <agent> <model>` line that sulky's own commits carry; a person's commit never gets them. Both follow the project's trailer setting. A commit without trailers shows its author only: sulky never infers a session from authorship or time.

The Timeline shows one file's history: the branch's commits that changed it (renames followed) and, per session and turn, the turns that edited it, merged by time at whole seconds. An edit in the same second as a commit counts as older. Edits follow the file's path through committed renames and include those from workspaces this one was restored from. Each entry opens its diff against the previous state.

Revert, cherry-pick into a session and squashing agent commits before a pull request are planned, each behind a confirmation, and not built. Blame, bisect, interactive rebase and stash have no view of their own; Open in Editor covers them.

### 16.2 A daemon on another machine

One daemon on another machine, typically a headless Linux host, serves the CLI, the TUI and the app over an SSH socket forward; the daemon itself opens no port. The CLI and TUI take the forwarded socket with `--socket` or `SULKY_SOCKET`. The app keeps its own SSH connection: a control master that forwards nothing of the person's SSH configuration, signs in with keys or an SSH agent only, checks host keys as ssh does (an unknown key needs the person's trust in a sheet, a changed key stops it) and ends with the app. After a drop it reconnects on a backoff and asks the person only for what it cannot do itself (a refused key, a passphrase, a password).

A client knows the daemon runs elsewhere when its socket was overridden and the daemon's app-specific machine id differs from its own; an unknown id counts as elsewhere. Then the client never hands the daemon a path of its own machine and never opens a daemon path itself.

Files go to the daemon as content: pictures and text that fit the daemon's limits within the prompt, every other file (a folder as a tar) as an upload into the workspace's `.sulky/uploads` (`upload.*`; `[daemon] upload_max`, `upload_quota`, `upload_keep`; `system.check` reports the first two so a client refuses a file before it reads it), and the prompt names the uploaded path. A chip the person takes away, or a draft they drop, deletes its committed file on the host (`upload.delete`); a message that was sent never does. A new workspace has no folder yet: its files wait, and ↩ creates the workspace without the prompt, uploads, then starts the agent with the prompt (a failed upload leaves prompt and chips in the new workspace's composer). Files of the daemon's machine come back through the API (`workspace.blob` for the workspace's files, `session.image` for an image a message names) into a read-only cache that the client clears with the connection: Quick Look, Save a Copy… and dragging out work on that copy. A file link in the transcript opens sulky's own file view or stays inert. New projects take folders on the host (`fs.dirs`, `project.inspect_path`) or a clone into `[daemon] clone_dir` (`project.clone`, which takes the project's agent settings as `project.add` does and checks them before git starts).

Open in Editor starts an editor of the client's machine that opens the files over SSH, where the editor has a remote form (`[editor] remote`). Open in Browser and `localhost` links go through a port forward over the app's SSH connection; a port outside the workspace's block needs the person's yes. Terminals and the TUI opened from the app run its bundled `sulky` against the tunnel. The daemon's log is read through the API (`system.log`). On a Linux host API keys and tokens live in `systemd-creds` or, without it, a 0600 file. The app sets up and updates sulky on a Linux host over its SSH connection (a verified release into `~/.local/bin/sulky`, then `sulky install`; linger stays a command for the person to run); it never takes over a remote daemon. What is left is in the [open points](open-points.md).

## 17. Delivery status

The daemon, CLI, TUI and native macOS app are implemented. Packaging exists for the app and for headless Linux. Signed public macOS releases have been published since v0.1.0, with the Homebrew tap and the Sparkle appcast in place. See [release verification](handtest.md#release).

## 18. Operational risks

Harness capabilities and wire formats vary by adapter and version. The [probe findings](spikes/README.md) record the observed versions and conditions. Configuration, approvals and billing remain visible to the person running a session. Compatibility with older shims, workspace ownership and the rules for destructive operations are specified in the [model](model.md).

## 19. Open questions

The [open points](open-points.md) track outstanding questions. The [manual checklist](handtest.md) covers checks that need a real machine, account or release.

## 20. Repository structure

The [code map](MAP.md) locates each component and its tests. The [documentation index](README.md) groups guides, reference material, contributor documents and research records.

## 21. References

- [Agent Client Protocol](https://agentclientprotocol.com)
- [Harness configuration and authentication](guide/harnesses.md)
- [Daemon API schema](../api/schema.json)
- [Contributor workflow](../AGENTS.md)
