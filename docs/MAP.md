# Code map

Every file of sulky's code, with its tests. The rules for changing sulky are in [AGENTS.md](../AGENTS.md); how the parts work together is in [ARCHITECTURE.md](../ARCHITECTURE.md); what a feature does is in the guide ([docs/README.md](README.md)).

There is one section per component. Its Where line names the component's directories; below it every file has a list line of its own, so changes to different files touch different lines. A name is relative to the section's directories, at any depth below them; a name that ends in `/` groups the names nested below it. A file gets a clause only when its name does not say what it holds. `*_test.go` stands for the Go tests beside their files. When a file is added, moved or removed, or its job changes, update its line; a new file gets a line of its own. `TestCodeMap` checks that every name here exists and that every source file is named.

## CLI

Where: `cmd/sulky/`

- `main.go` – the command tree, `daemon`, the hidden `shim`, `tshim`, `mcp`; `client`, which refuses a daemon whose API range does not take this sulky (`TestClientChecksAPI`)
- `commands.go` – status, project, `ws ls`, `s`, approve
- `wsnew.go`
- `attach.go` – `--attach` for `s start`, `s prompt` and `ws new`: the plan (path, content, or upload; a folder as a tar), refused against the daemon's `upload_max`/`upload_quota` from `system.check` and the uploads with progress on a terminal
- `workspace.go` – the other `ws` commands
- `wsget.go` – `ws get`: a workspace file downloaded in `workspace.blob` chunks, its hash checked, written atomically (`downloadBlob`, tested in `wsget_test.go`)
- `forge.go` – commit, push, pr, prune
- `titles.go`
- `subagents.go`
- `options.go`
- `inbox.go` – also `inbox send-back`
- `harness.go` – also doctor
- `log.go` – `sulky log`, `-f` follows until Ctrl-C
- `policy.go`
- `projectorder.go` – `project move`, `project group`
- `projectclone.go` – `project clone` (takes the agent flags of `project add`; follows the clone's events, Ctrl-C cancels it), `project inspect`
- `search.go`
- `term.go` – terminal attach
- `ssh.go` – the hidden `ssh-guard` and `ssh-askpass` the Mac app runs around its ssh connection
- `editor.go` – the hidden `editor argv` the Mac app asks which command opens a path in an editor on the Mac (JSON; `--remote <ssh-host>` for files on the daemon's machine), `ws open` for a daemon on another machine (`SULKY_SSH_HOST`), the `ssh -t` line of `s handoff`
- `remote.go` – whether the daemon the CLI talks to runs on another machine (the rule is `hostid.Remote`)
- `ui.go` – the TUI; over a socket the app made (`$SULKY_SOCKET` with `$SULKY_SSH_HOST`) it passes `tui.ViaApp`
- `install.go` – launchd agent or systemd user unit; on Linux the user's ssh-agent socket (`SSH_AUTH_SOCK=%t/…`) and the hint when there is none

Tests:

- `*_test.go`
- `cli_test.go` – pinned in `testdata/cli.golden`
- `reference_test.go` – writes `docs/reference/cli.md`
- `tree_test.go` – flag spellings, `-y`

## Daemon wiring

Where: `internal/daemon/`

- `daemon.go` – `Run`, lock, reload, core handlers
- `errors.go` – the API's error shapes, one helper per kind: `invalid`, `noSession`, `noProject`, `noApproval`, `noTerminal` (`d.term`), `resolveRepo`; `errors_test.go` checks a code per kind across handlers
- `runtime.go` – create, setup, run, terminals, diff, archive, `envFor`
- `places.go` – a new workspace's place, name, branch; the word and the first prompt's branch name of a workspace created with nothing typed (`nameFromFirstPrompt`, tested in `autoname_test.go`)
- `createmany.go` – one workspace in several projects or a sidebar group
- `titles.go`
- `fork.go`
- `queue.go` – held prompts
- `inbox.go` – inbox, reviews, proposals (with the failure of opening one), `inbox.send_back`, digest
- `forge.go` – forge accounts and their tokens (`forgeTokenCache`), which account and forge repository a repo's origin names (`forgeFor`, `forgeOf`, the remote cache), `forge.status`, `registerForge` (the table of commit, push, pull request, conflict and prune methods)
- `commit.go` – `workspace.commit` and `commit_check` with the `Assisted-by` and session trailers, `workspace.push` (`pushError`: `push_rejected` with the remote-only commits and their cause, kept on the proposal), `project.fetch`
- `prs.go` – `workspace.pr` (`makePRs`, linked per repo), `workspace.propose_pr`; the pull request poll (`prLoop`, `checkPRs`, `adoptPR`) with the forge's base tips and pull request heads (`checkOriginTips`, `setPRHead`) and what it last saw (`prSeen`)
- `gitcheck.go` – the git check per workspace (`checkGit`, `gitLoop`, `kickGit`), `workspace.conflicts`, the origin hints and their commit counts (`movedFacts`, `wantCompare`, `checkCompares`), landed facts
- `prune.go` – `workspace.prune` (`pruneReason`), the merged heads asked of the forge under one deadline (`mergedHeads`, `mergedHeadsOf`), the landed list (`withLanded`)
- `ghtoken.go` – the token from `gh` (per host, outside the cache's lock; a timeout is not cached)
- `editor.go` – the installed editors (cached 30 s), `config.editor` (with `[editor] remote`, which only clients on another machine read), `config.set_editor`, what `workspace.open` runs (with `remote` it names folders and the `.code-workspace` file and no editor)
- `harness.go` – harnesses, `account.usage`; `harness.list`'s options as a fold of the newest session continued from its offset (`optionsFold`), the keychain's answers kept 30 s (`presenceCache`)
- `limits.go` – plan windows asked from harnesses
- `system.go` – `system.check`: the requirements, the key store line, and with `credentials` the push access of each project's origin
- `systemlog.go` – the system.log method: the `--log` file's last lines (read backwards, filled from `sulky.log.1`), a follow goroutine per client tailing the file
- `logredact.go` – what system.log blanks in each line: token shapes, URL credentials (`forge.Redact`) and values named for a key, token, secret or password; `redactArgs` for an MCP server's command in `project.config`
- `settings.go`
- `sidebar.go` – the project order and groups: `project.arrange`, `project.layout`, status in layout order
- `policy.go`
- `preferences.go` – `config.notify`/`config.set_notify` (the write-only `ntfy_token` goes to the key store under `notify:ntfy`, `ntfy_token_set` says one is there), `notify.test`, `config.daemon`, `config.editor`
- `search.go` – the index pass
- `transcripts.go` – cached folds (`session.transcript`, `session.tool_output`, `session.subagents`, `session.outline`)
- `outline_test.go` – `session.outline` against `session.context_history`: numbers, headings, a running and a cancelled turn
- `activity.go` – `project.activity`, with each repo's commit log cached per resolved range so a repeated request reads no `git log` (read outside the cache's lock, a failed log not kept)
- `snapshots.go`
- `files.go`
- `blob.go` – `workspace.blob` (a file in chunks with the whole file's hash, from disk, a commit or an archived snapshot) and `session.image` (an image a message names: source check, magic bytes, size); tests in `blob_test.go`
- `hostrepos.go` – `fs.dirs`, `project.inspect_path`: what a client reads of the daemon's disk to add a project
- `clone.go` – `project.clone`, `project.clone_cancel`: the clones in progress, progress and end as events, the project added as `project.add` does, with the agent settings of the call checked (`validateNewProject`) before git starts
- `shellwrites.go` – the files a shell call wrote, and those a turn counts
- `termsize.go` – the smallest size of the connections attached to a terminal; `connOnce` (in `runtime.go`) registers a connection's close hooks once per purpose; tests in `connhook_internal_test.go`
- `readterminal.go`
- `orchestrate.go` – agents that start workspaces
- `probe.go` – a harness's options before its first session
- `archive.go` – archived workspaces: reads of them (`resolveWSAny`), the archived list, restore, purge
- `githistory.go` – `workspace.history` with session attribution, `workspace.watch`
- `filehistory.go` – `workspace.file_history`, a file's commits and edits merged by time
- `refwatch.go` – the ref watcher behind the leases
- `autoarchive.go` – the sweep behind `archive_landed`
- `uploads.go` – `upload.begin`, `put`, `commit`, `abort`, `delete` (what is in flight, the quota, the part files), the loop that drops stale uploads and sweeps `.sulky/uploads`, the purge's cleanup

Tests: in the next section.

## Daemon tests

Where: `internal/daemon/`

- `*_test.go`, by area
- `daemon_test.go` – `newEnv`, the leak check
- `api_test.go` – every method, the spec's acceptance tests
- `attention_test.go` – policies, stalled, inbox, notifications
- `forge_test.go` – forge flows end to end: commit with trailers, push, pull requests on GitHub, GitLab and Forgejo, prune, tokens, the agent's tools
- `gitcheck_test.go` – the origin hints (`origin_moved`, `branch_moved`) and their counts, `project.fetch`, a failed comparison not asked again
- `prs_test.go` – one `workspace.pr` at a time, `TestProposalPushRejected` (a rejected push on a proposal, send-back)
- `archive_test.go` – archived workspaces: history reads, restore (beside a namesake, onto a branch), purge by filter, snapshots
- `sendback_internal_test.go` – the prompt `inbox.send_back` sends
- `heldstart_test.go`, `startfailed_internal_test.go` – held starts that fail
- `shared_test.go` – a folder shared by workspaces
- `recovery_test.go` – crash, reclaim (resume, the fallback to load, `reclaim = "load"`), reclaim after a shim killed mid-turn, a setup that ended while the daemon was down (`TestSetupEndedWhileDaemonDown`, `TestSetupEndedAfterLinger`)
- `questions_test.go` – questions: answer, decline, cancel, agy's numbers, required fields, forms sulky cancels, who asks (an MCP server, the harness), a yes/no, a link and its page done, a withdrawn question, a daemon restart, stops that never answer, Codex' question after the turn
- `fakeagent_replace_test.go` – the fake agent's `REPLACE:<f>` edit counts one line added and one removed
- `commitsession_test.go` – commits that name their session and turn (git hooks, the commit tool)
- `githistory_test.go` – `workspace.history` with attribution, the ref watch, its leases and per-workspace Git check revisions, `against`
- `githistory_internal_test.go` – `commit_url`, a timeline page's merge
- `conflicts_internal_test.go` – a purge leaves the published conflicts map (and an active namesake's entry) untouched while a reader iterates it, and drops the workspace's pull request poll entries
- `filehistory_test.go` – a file's timeline: renames, edits per turn, pages, archived
- `ntfytoken_test.go` – the ntfy token: stored in the file key store, never in a result or `config.toml`, sent as a bearer token (winning over user info in the URL), removed by an empty string
- `keystore_test.go` – `[daemon] key_store`: the file store end to end (modes, a session gets the key, forge tokens, a loose file refused), `config.set_daemon`, `system.check` with `credentials`
- `forgecache_test.go`, `forgecache_internal_test.go` – the caches: a resolved forge token (the key store read once per TTL, a login drops it, a slow account holds up no other, a failed lookup is not kept) and a pull request the poll saw open (the auto-archive sweep skips it; the landed list and prune still see a merge since)
- `activity_internal_test.go` – the activity log cache: a slow repo holds up no other, a failed log is read again
- `options_test.go` – also the approvals guard
- `harness_internal_test.go` – `harness.list`'s continued fold equals a full one, the keychain cache (a slow key holds up no other, an unsure answer is not kept), `BenchmarkHarnessOptions*`
- `facts_test.go` – subagents, status facts, attachments, tool output and titles
- `preview_test.go` – also cost
- `turns_test.go` – reviews, digest
- `search_internal_test.go` – index passes cut anywhere record the same turns
- `sighup_test.go` – a SIGHUP while the daemon starts up (right after a restart) waits and reloads instead of ending it
- `systemlog_test.go` – system.log against a daemon with `--log`: tail, `.1`, caps, redaction, follow, stop, connection close, no `--log`
- `systemlog_internal_test.go`, `logredact_internal_test.go` – the backward tail, the follower, the redaction and its false positives
- `service_test.go` – logs, binary update
- `agentws_test.go` – agent workspaces, starting all of a planner's proposals
- `createmany_test.go` – one workspace in a sidebar group: taken names, repos without commits, the dry run
- `archivestop_test.go` – archive and prune stopping the agent, archiving main; an approval opened during archive's checks refuses the stop (`SULKY_TEST_ARCHIVE_GATE`)
- `hostrepos_test.go` – `fs.dirs`, `project.inspect_path`, `project.clone` from a local bare repo: progress, hooks and filters of the person's global git config never run, refused URLs and targets, cancel and timeout remove the partial folder
- `projectremove_test.go` – project.remove refused by an open approval, a failed one's stopped sessions in `error.data`; sessions of a project taken out by hand in `system.check`
- `uploads_test.go` – uploads: chunks, offsets, hash, `upload_max` and quota, names, symlinked `.sulky`, `info/exclude`, the prompt with a PDF as a link, archive, purge, the sweeps (`SULKY_TEST_UPLOAD_STALE`)
- `autoarchive_test.go`, `autoarchive_internal_test.go` – `archive_landed`: what the sweep archives and keeps (a running terminal keeps it), and the rest rule
- `storebatch_test.go` – batched store writes: approvals stored before announced, rows after a burst, a restart with an indexed log, a slow replay
- `nocommits_test.go` – a repo without commits: `repo_no_commits` for new, dry run, proposals and accepts, direct works, `project.branches` and `project.check` say so

Tests: none.

## API contract

Where: `internal/api/`

- `types.go` – methods, params, results
- `types_*.go` – the same by topic
- `types_history.go` – git history, a file's timeline, ref watch, `cancel`
- `types_repos.go` – `fs.dirs`, `project.inspect_path`, `project.clone` and its progress and end events
- `types_upload.go` – `upload.*`, a client's files sent to a workspace in chunks, and deleted again
- `upload_client.go` – `Upload` (also `Client.Upload`) over any `Caller`: hash, chunks, progress, abort on failure; for any client, the TUI on its `Conn` too
- `server.go` – `Version` and the API range (`MinClientVersion` sent as `api_min`, `MinDaemonVersion`, `Compatible`, `CheckVersion`; `TestCompatible`), refuses other users, per-request contexts for `cancel`, event notifications written from the bus's shared encoding; a failed or timed-out write closes the connection, a handler's panic fails only its request, temporary accept errors are retried
- `peercred_*.go`
- `client.go`
- `contract/contract.go` – types per method, events
- `contract/gen.go` – writes `api/`

Tests:

- `*_test.go`
- `conn_test.go` – the connection's failure paths: a client that stops reading is disconnected, `OnClose` and `subscribe` after the client left, a panicking handler, a temporary accept error
- `notify_test.go` – notification bytes as the plain encoder wrote them (events, resync, terminal output); `BenchmarkEventDelivery` (1/4/16 connections)
- `contract/contract_test.go` – generated files current, Go → Swift → Go

## Shim

Where: `internal/shim/`

- `shim.go` – the harness's stdio, `events.jsonl`, the socket protocol
- `spawn.go` – `Spawn`, the one way a shim is started: its own session, output to a log, GOCOVERDIR/GORACE passed on
- `turns.go` – `SULKY_TURN_FILE`, the running turn's number for the git hooks, folded on its own goroutine (`turnFeed`)

Tests: `*_test.go`

## Supervisor

Where: `internal/supervisor/`

- `supervisor.go` – start, handshake, `Recover`, sulky's MCP server
- `storebatch.go` – a read loop's store writes: batches, what is written at once, the replay's skip of indexed rows
- `lifecycle.go` – policies, stops, stalled, handoff, reclaim (`session/resume`, falling back to `session/load`)
- `options.go` – also the approvals guard
- `stops.go`
- `fork.go`
- `attach.go` – attachments as content blocks; a file in the workspace's `.sulky/uploads` always goes as a link
- `probe.go` – `initialize` and `session/new` without a session, for its options
- `systemend.go` – sessions ended by a shutdown or logout
- `githooks.go` – sulky's git hooks (`Assisted-by`, `Sulky-Session`, `Sulky-Turn`, the repository's own hooks), the harness's `GIT_CONFIG_*` entry for them and the assisted file

Tests:

- `*_test.go`
- `storebatch_test.go` – over a fake shim: a reattach writes only the rows past the store's, a replay writes only its last options; a refused batch keeps its rows; benchmarks of a live and a replayed event
- `storeerrors_test.go` – store errors that must not be swallowed or fail open (start, reclaim and fork with an unreadable latest session); a handoff against a prompt on its way
- `remote_limits_test.go` – the CLI's remote attachment limits mirror the daemon's
- `fork_test.go` – what a fork's copy of the log leaves behind
- the daemon tests

## State

Where: `internal/attention/`

- `fold.go` – `Fold`
- `frame.go` – an envelope's frame decoded once (`Frame`, `Result.Frame`): the update, a chunk's text, a call's files and output, a prompt's text, for the transcript, `CommandFacts` and the supervisor's live events
- `lastplan.go` – the last markdown plan, plan files, a plan's heading and length:
  - `PlanHeading`, `PlanLines`
  - also an Approve Plan request's detail
- `options.go`
- `attach.go`
- `remote.go` – attachments sent as content to a daemon on another machine (`ContentAttachment`, `ContentCost`, `ContentRefusal` for a UI's short reason), and `PlanRemote`, which says content or upload
- `stops.go`
- `policy.go`
- `rollup.go` – rollup, inbox order
- `subagents.go`
- `transcript.go` – the transcript entries, one plan entry per turn, a tool call's output (fences and trailers off, `CallOutput`), an MCP call's `mcp` on its permission and decision entries
- `outline.go` – `session.outline`'s turns: `Outline` cuts the log at the builder's turns (the store's numbering) and lists each prompt's first line and the agent's own headings (goldmark blocks)
- `sulky.go` – sulky's own tool calls, a planner's waits
- `commands.go` – an execute call's command facts on its entry (command, cwd, exit status, start and end) per harness (`CommandFacts`, shared by the transcript builder and the supervisor's live events)

Tests: `*_test.go`
- `equivalence_test.go` – the fold, transcript and live path against `testdata/equivalence.golden` (logs of the fake agent's REPLAY scripts in `testdata/replay`, the bench logs) and the decoders as they were before `Frame`
- `transcript_bench_test.go` – `BenchmarkNewTranscript`, `BenchmarkLivePath`, `BenchmarkLargeToolOutput`; a chat log and one with Claude- and Codex-shaped tool output

## ACP client

Where: `internal/acp/`

- `jsonrpc.go`
- `conn.go`
- `types.go`
- `subagents.go`
- `limits.go` – every harness's limit errors (`Error.IsLimit`, `Detail`, `ResetsAt`)
- `form.go` – questions (`elicitation/create`): every harness's form read into one `Question` (`ParseQuestion`), answers checked (`ValidateAnswer`) and said in words (`AnswerText`)
- `redact.go` – tokens out of logged frames

Tests: `*_test.go`

## Event log

Where: `internal/eventlog/`

- `eventlog.go` – append (one-pass encoding, the bytes `json.Marshal` wrote), read, repair (from the end)

Tests: `*_test.go`

## Store

Where: `internal/store/`

- `store.go` – open, migrate (file names must be numbered 001.. without gaps or repeats, `TestMigrationNamesAreContiguous`), the main tables
- `turns.go` – finished turns, holds
- `search.go` – FTS5
- `snapshots.go`
- `plan.go` – plan windows
- `fork.go`
- `proposals.go` – pull request and workspace proposals; a pull request proposal keeps a rejected push (`push_rejected`) and when it was sent back to the agent
- `filesread.go` – files read and edited, a workspace's edit rows
- `places.go` – shared folders
- `titles.go`
- `migrations/*.sql` – append-only

Tests:

- `*_test.go`
- `board_test.go` – the board's set-based queries against the per-project and per-workspace reads they replaced, and its benchmark
- `passstate_test.go` – the index pass
- `apply_bench_test.go` – `Apply` per event and in batches
- `notice_test.go` – `HoldNotice`

## Config

Where: `internal/config/`

- `config.go` – TOML, defaults, built-in harnesses
- `age.go` – `ParseAge`, the age rule `archive_landed` and the API share
- `size.go` – `ParseSize` for `[daemon] upload_max` and `upload_quota`, and their validation
- `edit.go` – text edits that keep comments
- `sidebar.go` – `[sidebar]`, the layout reading rules, `SetSidebarText`

Tests: `*_test.go`

## Editors

Where: `internal/editor/`

- `editor.go` – the editors sulky opens a workspace in (VS Code family, Zed, Sublime, JetBrains, Nova, BBEdit, Xcode), detection along PATH and in the app folders, the argv per editor
- `remote.go` – opening files on another machine over SSH from an editor installed where the client runs: which editors have a remote form (VS Code family `--remote ssh-remote+<host>`, Zed `ssh://`), `[editor] remote` (`ResolveRemote`), the argv (`RemoteArgv`, `OpenRemote`)

Tests: `editor_test.go`, `remote_test.go`

## Service

Where: `internal/service/`

- `service.go` – launchd labels, systemd unit, owner, linger
- `sysends*.go` – shutdowns and logouts the system recorded
- `wtmp.go` – Linux shutdowns from wtmp
- `wtmpdb.go` – from wtmpdb's database

Tests: `*_test.go`

## Harness

Where: `internal/harness/`

- `harness.go` – environment whitelist, pins
- `inspect.go` – version (`--version` with the harness's environment, its own process group and a `WaitDelay`; a timeout is not cached), API keys (`Keychain` is the key store of `internal/keystore`), the harness's own login, warnings
- `limits.go` – plan windows from Codex and `agy`

Tests: `*_test.go`

## Key store

Where: `internal/keystore/`

- `keystore.go` – `Store`, `Manager` (the store `[daemon] key_store` names, chosen at each call; `auto` on Linux reads the file store too), the cached systemd-creds probe
- `file.go` – the file store (0700 folder, 0600 files, atomic writes, loose modes refused) and `FileName`, the account to file name escape
- `creds.go` – the systemd-creds store (`systemd-creds --user`, secret on stdin) and its probe
- `keychain.go` – the macOS keychain, each call of the `Manager` bounded by a timeout with at most `maxKeychainCalls` left running (`boundedStore`), and `SULKY_TEST_KEYFILE`, the stand-in tests use (honoured only inside a `SULKY_HOME` under a temp dir; the daemon logs a warning while it is active)

Tests: `*_test.go`

## Workspaces

Where: `internal/workspace/`

- `workspace.go` – projects, worktrees, places; the repository lock (`lockRepo`, keyed by the common git directory) and the checkout lock of a commit (`lockCheckout`)
- `branches.go`
- `autoname.go` – the word list for a workspace created with nothing typed (`FreeWord`), and the branch renamed from its first prompt (`RenameAutoBranch`)
- `runtime.go` – ports, `copy_files`, archive checks
- `diff.go`
- `gitcache.go` – filter and ref caches, the Log preamble cache, `IsAncestor`
- `files.go`
- `filesearch.go` – index, grep
- `blob.go` – `OpenBlob` (`ReadFile`'s rules for a download: a repo or the workspace's `.sulky/uploads`, no link, no hard link), `ReadBlob`/`SnapshotBlob` (a chunk and the whole file's hash, cached by `HashCache`)
- `credcheck.go` – `RemoteAccess`: `git ls-remote origin` with every prompt off, classified ok, missing, passphrase, unreachable (`doctor --credentials`); `remoteEnv`, the no-prompt environment of every remote git call (push, fetch, clone); `credentialHint`
- `vcs.go` – commit, push (`PushRejected`), `RemoteOnly` (what origin has after a rejected push), fetch, conflicts, landed
- `snapshot.go` – turn snapshots and archived file reads
- `treestate.go` – a folder's picture around a shell call
- `provenance.go` – the turns behind each hunk
- `rewind.go`
- `archived.go` – archived workspaces, branch status and history notes
- `gitlog.go` – the commit log with its lane graph, a file's log
- `gitwatch.go` – the ref files a watcher stats, the commits a base gained
- `inspect.go` – what a folder's `.git` says (`ReadHead`, files only) and a repo's branches, remotes and default branch read with the safe git runner (`Inspect`)
- `clone.go` – `ParseCloneURL` (the schemes a clone accepts), `Clone` (`git clone` without hooks, filters or submodules, progress parsed, a partial clone removed)

Tests:

- `*_test.go`
- `nocommits_test.go` – a repo without commits: `NoCommitsError`, `HasCommits`, the diff of a direct workspace there
- `archived_test.go` – an archived repo's branch state, `ResolveAny`, restore's branches

## Forge

Where: `internal/forge/`

- `forge.go` – the interface (pull requests, checks, `BranchHead`, `Compare`), remote URLs, `Redact` (sulky's one URL redactor: API results, the log, ntfy errors)
- `rest.go`
- `github.go`
- `gitlab.go`
- `forgejo.go` – also Gitea

Tests:

- `*_test.go` – against the fake
- `live_test.go` – build tag `forgelive`: public repos on GitHub, GitLab.com and Codeberg without a token, run by hand

## Agent tools

Where: `internal/agentmcp/`

- `agentmcp.go` – `commit`, `pull_request`, `pr_status` (left out with `--no-git`)
- `terminal.go` – `read_terminal`
- `orchestrate.go` – `--orchestrate`

Tests:

- `*_test.go`
- `internal/daemon/agentws_test.go`, `places_test.go` (without git)

## Terminals

Where: `internal/terminal/`

- `terminal.go` – the daemon's `Manager`; `Recover` also brings back the exits shims left in `<key>.exit`
- `tshim.go` – one terminal's PTY; its exit file

Tests: `*_test.go` (`TestRecoverAfterLinger`: an exit no client acknowledged)

## SSH helpers

Where: `internal/sshhelper/`

- `guard.go` – `Guard`: one command (the app's ssh) in a process group of its own, ended with SIGTERM, then SIGKILL, once the lifeline (the guard's stdin) closes; signals passed on, the exit status passed back
- `askpass.go` – `Askpass`: ssh's prompt to the app over a Unix socket, one JSON line each way; prints only `yes`, a notice (`SSH_ASKPASS_PROMPT=none`) waits for SIGTERM or the socket's close
- `main.go` – `GuardMain`, `AskpassMain`: the process's stdin, environment and signals

Tests: `*_test.go` (the test binary runs itself as either helper)

## Notifications

Where: `internal/notify/`

- `notify.go` – macOS (through the app's poster or osascript) and ntfy (`Authorization: Bearer` from the key store's token when set, else the URL's user info), debounce

Tests: `*_test.go`

## Event bus

Where: `internal/bus/`

- `bus.go` – revisions, topics, resync, one JSON encoding per published event (`Event.JSON`)

Tests: `*_test.go`

## TUI

Where: `internal/tui/`

- `model.go` – state, keys, commands
- `view.go` – Inbox, Board
- `frame.go` – the views' frame
- `gitview.go` – the Git view, `f` fetch and the "origin moved" hints
- `activityview.go`
- `trail.go` – the step trail, start warnings as yellow "!" lines under their run's divider, a plan entry as one `▤ plan · heading` node (`plannode_test.go`, also the live plan events)
- `sulkycall.go`
- `mcpcall.go` – an MCP approval in words with its arguments as key: value lines (the Inbox row, the pane's approval block, the trail's permission node, the Projects row), `I` and the pager's arguments mode
- `form.go` – `N`
- `formmany.go` – `N` in several projects: the project field's stops (projects, groups, the marked ones), the fixed place, the dry run of `workspace.create_many` as rows, one status line per project
- `terminals.go` – `t`
- `subagents.go` – `v`
- `sublanes.go` – subagent lanes
- `rewind.go` – `z`; the prompts of turns older than the loaded transcript come from `session.outline`
- `tasks.go` – `L`, the agent's checklist over the pane (board 936), the header's `tasks n/m` and the running step; reads `Session.plan` from the status row, nothing fetched
- `outline.go` – `T`, the outline of the run over the pane (`session.outline`: turns oldest first with their facts, the reply's headings under each, a selection kept by turn number) and the pager that reads one turn (`session.transcript` paged back to the turn's start, scrolled to a heading's message):
  - `outline_test.go`
  - `gallery_outline_test.go`: board 930
- `plan.go` – `i`, the plan pager
- `question.go` – a question with choices (board 931): `⏸ Choose` in the pane and CHOOSE in the Inbox, `a`'s form in the pane's place (digits, space, `o` free text, `←/→` between questions, `↩` sends with `approval.answer`), `x` skips, the trail's `Chose …`/`Skipped …` lines. An MCP server's or Claude Code's own ask says who asks (board 937): a confirmation (`CONFIRM`, `↩` continues, `x` declines) and a page to open (`OPEN PAGE`, `o` opens it through `Model.openURL` and answers):
  - `question_test.go`
  - `gallery_questions_test.go`: board 931
  - `gallery_ask_test.go`: board 937 (who asks, confirmation, page, the trail after)
- `toolout.go` – `O`, the walk over the pane's tool calls: a call's output opened under it (`session.tool_output`, cached per call, fetched again while its events arrive), the output pager, `y`/`Y`:
  - `toolout_test.go`
  - `gallery_toolout_test.go`: board 912
- `foldrun.go` – command runs: 3 or more calls that are not edits as one trail node (“Ran 4 commands · read 3 files · 12 s”), an open command's `$` lines and facts, a failed command's card open by itself:
  - `foldrun_test.go`
  - `gallery_commandruns_test.go`: board 913
- `steps.go` – steps in the running turn: a finished step's calls as one dim node in the turn fold's words, the blank row before a step, interim messages dim, an ended thought as one line the walk opens:
  - `steps_test.go`: the grouping, the words, the walk, line 1's “waiting on n subagents” (`waitingOn` in `subagents.go`)
  - `gallery_steps_test.go`: board 914
- `paths.go` – a path in the trail worded short (workspace-relative, `~/`, no `/private`, cut in the middle), a leading `cd dir &&` as a dim “in dir”: `paths_test.go`
- `markdown.go` – the one Markdown renderer (goldmark's parse, board 911), used by the pager and the transcript's agent messages
- `diffrail.go` – `d`'s turn rail
- `history.go` – `h` in the diff: History (commit graph, cards, patches)
- `timeline.go` – `l` in the diff: the current file's Timeline in History's place
- `rowkeys.go` – the row-key walk History and the Timeline share: the next or previous selectable row's key
- `editlines.go` – `+n −m` per edit in the trail
- `rowfacts.go` – the row facts of Projects: your folder's name and facts line, the accessory priority (overlaps, pull request with checks, landed, `+a −d`, age), last activity and the seven-day dim
- `options.go`
- `keys.go` – source of `docs/reference/tui-keys.md`, `o` shown only while `config.editor` says an editor is found
- `wsproposal.go`
- `startall.go` – `Y`: the question over a planner's open proposals, one `workspace.accept_proposals`, one status line
- `planner.go` – a planner's group in Needs you (board 929): two or more Needs-you entries of one planner's started workspaces under one line drawn like a project line, its fold and keys
- `projectform.go`
- `archive.go` – `w`, marks (`M`, also of project lines for `N`), archived workspaces, restore
- `prune.go` – `W`, the Prune screen: the report, the purge section, one confirm for both
- `sendback.go` – a proposal whose push was rejected: the reason in the pane and the row, `b` sends it to the agent (`inbox.send_back`)
- `sidebar.go` – the order and groups of Projects: `J`/`K`, `G`, `e` on a group's header, the layout edits sent as `project.arrange`
- `remote.go` – a daemon on another machine (board 932): `OtherSocket`, the machine id check after each connect, `on <host>` in line 1, `o` starting a local editor over SSH when the app set `SULKY_SSH_HOST` (`SSHHost`) — “opened the worktree in VS Code on devbox · code --remote …” — and else printing the host path
- `uploads.go` – the composer's files for a remote daemon (board 932): `planFiles` (content, upload or stays here, by `attention.PlanRemote`), uploads started when a file is attached and run on a goroutine (`api.Upload` on the `Conn`, progress and the end as messages), one line per file with its bar, the daemon's limits from `system.check` (`limits`, defaults for an older daemon; a file over `upload_max` is refused at attach time), the daemon's refusals by message id, ↩ held until the last upload commits (`sendHold`), `ctrl+x` and esc on a draft delete committed uploads on the host (`upload.delete`, from a command), the prompt's attachments and folder notes (`sendAttachments`)
- `uploads_first.go` – the new-workspace form with files that must upload (board 932): they wait in the form, ↩ creates the workspace without the prompt (`createForUploads`, name by dry run as the CLI does), and `openFirstPrompt` opens the composer on it with the text and files, which uploads and sends when the last upload commits; a failure keeps the draft and ↩ tries the failed files again
- `remote_offline.go` – `ViaApp`: when the app that carried the connection quits, the offline text with its three ways back, the header “on devbox” and a redial every 2 s of the same socket path

Tests:

- `*_test.go`
- `model_test.go` – `drive` on staged data
- `integration_test.go` – a real daemon
- `pty_test.go` – `sulky ui` in a pseudo-terminal through a VT emulator
- `render_test.go` – layout, NO_COLOR
- `gallery*_test.go` – `make gallery`:
  - `gallery_plan_test.go`: the plan pager, board 919
  - `gallery_markdown_test.go`: an agent message as Markdown, board 911
  - `gallery_fetch_test.go`: the forge's "origin moved" hints and `f` fetch, with their tests
  - `gallery_groups_test.go`: board 905, the groups of Projects
  - `gallery_folder_test.go`: your folder, hidden while fresh, and the rows' facts, with `rowfacts_test.go`
  - `gallery_bottom_test.go`: board 201, a start warning in the trail and MCP approvals, with their tests in `mcpcall_test.go`
  - `gallery_prune_test.go`: board 927, the Prune screen's staged report and archives, with their scenes
  - `prune_test.go`: the screen's keys, reports and confirm
  - `gallery_many_test.go`: boards 917 and 928, `Y` and `N` in several projects, with `startmany_test.go`
  - `gallery_agentws_test.go`: boards 917/918 and 929 (`planner-group*`, a planner's group in Needs you), with `planner_test.go`
  - `gallery_remote_test.go`: board 932, a daemon on devbox: the header, `o` with and without the ssh host, the upload lines, the new-workspace form with a pending upload, ↩ while they run, the offline text after the app quit, with `remote_test.go` and `uploads_test.go` (a fake daemon that takes uploads and holds a put, a pump that runs commands as Bubble Tea does)
- `sidebar_test.go` – the layout edits, the keys and the list of groups
- `editor_test.go` – `o` and the editor the daemon found
- `history_test.go` – History's graph cells, keys and data flow
- `timeline_test.go` – the Timeline's keys, lease and reloads
- `plan_test.go` – the pager's keys, decisions and read-only states
- `sendback_test.go` – `b` on a rejected proposal: the pane, the row, the call, the sent state and its refusals
- `review_test.go` – the Review section: proposals apart from Needs you, the header count, `n` and `tab` over the sections, the confirm foot grammar; the scenes `overview-review` and `overview-review-only`
- `markdown_test.go` – the renderer (board 911's message, every construct, widths)
- `perf_test.go` – the render path's benchmarks: a long transcript's frame, streaming chunks, the Markdown renderer, the trail's blocks

## Paths, ids

Where: `internal/paths/`, `internal/ids/`

- `paths.go` – the layout under `SULKY_HOME`, `WriteFileAtomic` (temporary file and rename, for the turn file, the assisted file and the git hooks; `atomic_test.go`)
- `ids.go`

Tests: `*_test.go`

## Flight

Where: `internal/flight/`

- `flight.go` – `Group`, concurrent calls for one key coalesced into one, so the daemon's caches run slow lookups outside their lock without a stampede

Tests: `flight_test.go`

## Uploads

Where: `internal/upload/`

- `upload.go` – where uploads live (`.sulky/uploads`), `SanitizeName`, the folder opened through an `os.Root` so a symlink never leads out of it, the listing, what a sweep removes (`Doomed`)
- `exclude.go` – the `.sulky` folder into the repository's `info/exclude`, once, read from the files (a worktree's common git directory)
- `tar.go` – `PackDir`, a folder as one tar of regular files and folders; `FolderNote`, the sentence that tells the agent to unpack it (CLI and TUI)

Tests: `upload_test.go`

## Machine id

Where: `internal/hostid/`

- `hostid.go` – the app-specific machine id and home api.version and system.check report (`Identity`), and the raw id it derives from; `Remote`, the one rule for whether a daemon runs on another machine (CLI and TUI)

Tests:

- `hostid_test.go` – the machine id vectors: normalization and the app-specific hash; `Remote`'s cases

## Messages

Where: `internal/msg/`

- `msg.go` – ids and args of sulky's texts

Tests:

- `msg_test.go` – `New` (pairs, odd counts, empty values), the JSON shape, the ids' spelling
- `internal/notify/notify_test.go`
- `macos/SulkyTests/MessageTests.swift`

## Test doubles

Where: `internal/acp/acptest/`, `internal/forge/forgetest/`

- `fakeagent/main.go` – driven by prompt keywords ([testing.md](testing.md#the-fake-agent))
- `fakeagent/replay.go` and `fakeagent/replay/*.json` – the `REPLAY:<name>` scripts (embedded)
- `fakeagent/serve.go` – `fakeagent serve`, a dev server for run scripts
- `mcpecho/main.go` – a test MCP server: `whoami`, and `ask {variant}`, which asks its client with MCP `elicitation/create` (flat, nested, empty, url)
- `forgetest.go` – the fake forge (pull requests, checks, branch tips, compare counts, a delay on creating or reading a pull request, oversized compares)
- `fakegh/main.go` – the same as a process

Tests: `*_test.go`

## Test environment

Where: `internal/testenv/`, `internal/testhook/`

- `testhook.go` – the one reader of the `SULKY_TEST_*` hooks, honoured only under a throwaway `SULKY_HOME` (`Throwaway`, `Lookup`, `Get`, `Duration`); `testhook_test.go` also fails for a hook read around it or missing from docs/testing.md
- `build.go` – builds sulky and fakeagent once
- `testenv.go` – minimal environment, `Eventually`, `LeaveSession` (drops a surrounding sulky session's git hooks and variables)
- `shims.go` – `Shims`/`KillShims`: finds and ends the session and terminal shims a test's daemon left, with what they run

Tests: used by the daemon and TUI tests

## Live tests

Where: `internal/live/`

- `doc.go`
- `env_test.go` – a daemon against the real harnesses with the person's logins, the cost cap
- `claude_test.go`, `codex_test.go`, `opencode_test.go`, `antigravity_test.go` (`-tags live`)
- `long_test.go` – the helpers of the tests that wait many minutes (`needLong`, the `LIVE_LONG` gate, the config of a long wait); `TestClaudeLongWait` and `TestCodexLongWait` are in `claude_test.go` and `codex_test.go`
- `opencode_variants_test.go` – a hyphenated server name, a long wait, an older binary, `opencode service`
- `antigravity_reclaim_test.go` – a reclaim while the person's own `agy` has the conversation open
- `questions_test.go` – every harness: a question answered and one skipped; a reclaim with `session/resume` after `kill -9`; Claude with mcpecho as MCP server "echo": its form, its yes/no and its link (`elicitation/complete`)

Tests: `make live`, `make live-long`

## Doc check

Where: `internal/doccheck/`

- `doccheck.go` – links and anchors
- `codemap.go` – this map

Tests: `*_test.go`

## Generated API

Where: `api/`

- `schema.json`
- `swift/SulkyAPI.swift` – both from `make api`

Tests: `internal/api/contract/contract_test.go`

## macOS app

Where: `macos/`

- `Sulky.xcodeproj` – hand-written; SwiftTerm pinned to 1.99.x (its build-info plugin needs `-skipPackagePluginValidation` in every xcodebuild call; no Metal Toolchain, it draws with CoreGraphics)
- `Design/tokens.json`
- `Design/sulky-app-icon.svg` – the mark on its dot display
- `Design/sulky-wordmark-plain-*.svg` – the About window's wordmark

Tests: none.

## App client

Where: `macos/SulkyKit/` (Swift package)

- `Package.swift`
- `SulkyClient.swift`
- `LineSocket.swift` – NDJSON
- `SulkyFeed.swift` – snapshot, events, reconnect
- `Models.swift`
- `SulkyError.swift`
- `SulkyAPI.swift` – symlink
- `SulkyClient+SystemCheck.swift` – `call(systemCheck)` without parameters, since `system.check` takes optional ones
- `Core/` – the app's pure logic:
  - `InFlight.swift` – a request that must not start twice (a pull request being opened, per workspace) and `ProposalActions`, the proposal buttons' state while it opens
  - `SidebarLayout.swift` – the projects as ungrouped and groups
  - `ProjectArrangement.swift` – the layout and its moves (reorder, group, rename, ungroup, VoiceOver steps), the `project.arrange` payload
  - `SidebarDrop.swift` – what a drop does
  - `WorkspaceOrder.swift` – main first, then newest first
  - `FolderRow.swift` – whether the tree lists a workspace (a fresh main is hidden) and the folder's facts (branch, changed)
  - `EditorAction.swift` – Open in Editor: on or off, its title (with a daemon elsewhere “VS Code on devbox”, from the editor on this Mac), the argv for a lone file, the Settings pop-up's choices
  - `RemoteEditor.swift` – an editor on this Mac for a daemon's files (board 523): the call of the bundled `sulky editor argv --remote`, its JSON or reason, `RemoteEditorChoices` (the “Editor on devbox” pop-up: Automatic, what opens, what does not and why, Off)
  - `PortForwards.swift` – the ports of a daemon elsewhere (board 523): `PortBlock`, free local port picks with an injected source, `PortForwards` (what a use of a port needs: forward the block, ask once, declined), the `ssh -O forward`/`-O cancel` arguments (loopback both ends), `LocalhostLink`
  - `HandOff.swift` – the `ssh -t <host> bash -lc '<resume>'` line, quoted as the CLI's
  - `Diff.swift` – the patch parser, `WordDiff`, `DiffPrefs`, `ContextSteps`, `projectID(ofRef:)`, `DiffLine.rangeLabel`
  - `PatchRows.swift` – a patch's rows, gap rows, the widest line
  - `EditHunks.swift` – the hunks an edit wrote
  - `TurnChanges.swift` – what a turn changed, the fetch queue
  - `RewindTurns.swift` – the turns a rewind offers
  - `Composer.swift`
  - `CompactAvailability.swift` – whether the composer's Compact is hidden, waiting or live, and when the context readout shows
  - `Files.swift` – references, grep, code shading
  - `PaletteLayout.swift`
  - `GrepCursor.swift`
  - `SearchNames.swift`
  - `FileLenses.swift`
  - `FileTree.swift`
  - `WorkspaceTooltip.swift`
  - `SulkyWords.swift`
  - `TurnSummary.swift`
  - `CommandRuns.swift` – a run of calls folded under one head (what folds, what stays a row, the head's counts and clock), `CommandFacts` (exit, duration, folder) and `CommandInput` (an IN/OUT card's command)
  - `TranscriptBlocks.swift` – a session's entries as the transcript's blocks (`TranscriptBlock`): subagent branches, a failure on its call's row, one spine per turn with its stepped gaps and interim messages, finished turns and command runs folded (`TurnFold`, `RunBlock`), the plan rows placed (`PlanItem`)
  - `Steps.swift` – the running turn's finished steps folded under their message or thought (`StepFold`): what folds, what stays a row, the row's counts and clock
  - `PathDisplay.swift` – paths short for the eye: workspace-relative, `~`, no `/private`, a middle cut that keeps the last two segments, paths inside a title, a leading `cd dir &&`; `CommandInput.asRun` (the command with its `cd`)
  - `StepTrail.swift` – the spine's geometry, its stepped gaps and a block's place on it (`TrailLink`)
  - `HeaderChipLook.swift` – the header chips: which are live (capsule) and which plain, the hairline between the identity and object groups, the fold with it and the shim note's room (`HeaderChipLook`, `HeaderChipFold`)
  - `Subagents.swift` – the subagent tree's walks (`SubagentTree`: tree order, newest first, folded), the lane stack, the live strip (running and waiting tiles, the ended counted), the timeline
  - `ActivityTape.swift`
  - `SpinnerWords.swift`
  - `ToolMotion.swift` – the running tool icons' motion per kind, each kind's loop period and frame index
  - `ToolLineParts.swift` – a tool call's title as verb, argument and counts
  - `TranscriptFollow.swift` – following the output, the pinned prompt and its one line, the view's change keys (`outputKey`, `headKey`), a scroll asked for again for a height already asked for ends there, `nearTop`, scrolls of one frame merged
  - `TranscriptBlank.swift` – a blank transcript (rows, none in view) reported once per stretch with its geometry and the events before it, and its end (`TranscriptBlankWatch`); it only logs (`transcript.blank`, also posted for tests), it never scrolls
  - `HangTrail.swift` – what the app did before its main thread stopped answering, in two rings (notes; the transcript's scroll geometry, repeats counted) and its report (`HangTrail`); when an unanswered ping is a stall, reported again and ended (`StallWatch`)
  - `TranscriptOutline.swift` – the transcript's outline (board 316): which turn is current (the pinned prompt's rule), the jump target, the rail's ticks and their pitch, the panel's facts and dots, stepping; `PlanOutline` for the plan window's headings, `OutlineCursor` for the keyboard
  - `RunPager.swift` – earlier runs paged in, `ArchivedBranchState`, `RestoreChoice`
  - `MarkdownBlocks.swift` – a message's blocks, tables and fences by line, the rest through swift-markdown
  - `DotMark.swift` – `DotGrid`, `MeterDots`
  - `ActivityDisplayMotion.swift` – the activity display's scan, blink and fade
  - `ActivityLineLayout.swift` – the cached activity row's baseline geometry, right-to-left placement and visible/waiting timer cadence
  - `ConnectionGrace.swift` – how long a failed dial still counts as connecting, the launch mark's blink
  - `ReconnectPolicy.swift` – the tunnel's reconnect backoff: 1, 2, 5, 10, 30 s with ±20 % jitter, pausing, the stable-connection restart
  - `SSHFailure.swift` – what ssh's stderr means: the transient failures and the ones that need the person, the last line worth showing
  - `SSHCommand.swift` – the app's ssh connection: the literal control path and local socket under `/tmp/sulky-<uid>/`, the host and remote-socket checks, the master's options and the `-F none` client argument lists, the `-O check` pid; `StderrTail`, the drained tail of the master's stderr
  - `APIRange.swift` – which daemon API versions the app talks to (`api` and `api_min` against `SulkyAPI.version` and `.minDaemonVersion`), the same rule as Go's `api.Compatible`
  - `MachineID.swift` – the app-specific machine id (HMAC of IOPlatformUUID), the same value the daemon reports as machine_id
  - `RemoteRule.swift` – whether the daemon's files are on this Mac (unknown counts as remote), and the host for the "on <host>" label
  - `DaemonFiles.swift` – what the transcript does with a path an agent names while the daemon is on another machine (boards 301, 611): a file link inside a repo opens the file tab, an image link outside the repos offers Download…, other paths are inert, host-path images are never read here (`imageSource`: inside a repo `workspace.blob`, else `session.image`), an `http://localhost:<port>` link is a port of the daemon's machine (`forward`)
  - `RemoteBlobCache.swift` – the copies of a daemon's files on this Mac (board 611): `RemoteBlobPlan` (where a copy lives, safe names, which copies the cap evicts) and `RemoteBlobCache` (0400 files in 0700 folders under `<Caches>/<bundle id>/remote/<host>/<sha prefix>/`, least recently used out past 500 MB, cleared per machine, `purgeAll` at start)
  - `BlobAssembly.swift` – a file read in `workspace.blob` pieces: the next offset, a file that changed meanwhile read again once, the hash at the end; `TransferSize` (“2.1 of 8 MB”)
  - `AttachmentRule.swift` – how a local file can go as content to a remote daemon: the image types, the daemon's image and text limits, the JSON cost and the total budget
  - `RemoteAttach.swift` – a file from this Mac or a paste for a remote daemon (board 404): what the stat decides (read, upload, folder, unreadable), content or upload after reading, TIFF/HEIC through a converter, the chip that tips the prompt over the total goes as an upload, `RemoteRefusal` (unreadable, over the daemon's limit, over the quota)
  - `UploadPlan.swift` – an upload in chunks (`UploadPlan`: steps from what the daemon holds, the folder note for the agent), `UploadFailure` (the daemon's `upload_*` ids, a held offset, a lost connection) with what to do about each, `UploadFacts` with the `pending` phase of a new workspace's chip, `UploadStrip` and `UploadGate` (the line above the composer and what ↩ does)
  - `NewWorkspaceStart.swift` – how a new workspace starts when its prompt carries files that upload for a remote daemon (create without the prompt, upload, `session.start`), the name from the dry run, when the session starts after the uploads
  - `UploadLimits.swift` – what the daemon takes of one upload (`system.check`'s `upload_max` and `upload_quota`, the daemon's defaults when absent) and the refusal at the drop for a file or a folder over it
  - `UploadSizeWords.swift` – sizes as the upload chips say them (binary units, “2.1 of 8.4 MB”)
  - `TarArchive.swift` – a folder as one .tar (`TarPacker`, own ustar/pax writer: regular files and folders, symlinks left out), its hash, and `FileDigest`
  - `RemoteKeys.swift` – boards 802 with a daemon on another machine: where its keys live (`KeyPlace` from `system.check`'s `key_store`, the folder as `~/.sulky/keys`) and Log in on devbox… (`RemoteLogin`: the login command as one quoted argument of `ssh -t <alias>`, the `.command` script)
  - `NtfySetup.swift` – board 804: `ntfy_url` as server and topic, the generated topic (`NtfyTopic`: 128 bits, base32, after `sulky-`, the randomness given), the token field's rules (dots once set, ↩ on an empty field removes), what Send Test answered (`NtfyTestOutcome`), which host gets the phone tab
  - `QRMatrix.swift` – a QR code's modules from CoreImage's `CIQRCodeGenerator`, cut to the dark pixels' bounding box
  - `DaemonReach.swift` – how Terminal.app commands reach the daemon (`SULKY_HOME`, or `SULKY_SOCKET` over the app's ssh forward), the `.command` script (with `SULKY_SSH_HOST` for a daemon elsewhere), `SulkyHome` (a socket's home; the folders Uninstall never deletes), `ShellWords.quote`
  - `UpdateSteps.swift` – Copy Update Steps (board 113): the checked release archive into `~/.local/bin` without sudo, then `sulky install`
  - `HostSetup.swift` – `HostSetupPlan` (board 117): the check's `key=value` output and the host's facts, which steps a host needs (install, update, restart only, current, no release, not Linux, no architecture), the release's Linux archive (`sulky-<tag>-linux-<arch>.tar.gz`) and its line in `SHA256SUMS`, the verdict on a download, the shell lines that run on the host (check, atomic copy, `sulky install` through the login shell, the linger command to copy) and the sheet's `State` (marks, notes, failures, Cancel until the copy, no Retry after a second failed check); `FileDigest`
  - `HostRows.swift` – Settings › Daemon's host rows (board 805): the push check's answers grouped per project and state, the forge host a hint names, the service and its linger, `~/` paths
  - `LogFollow.swift` – the log window's lines (board 116): the system.log answer, the follow's lines (also those that come before the answer), the cap; the no-log-file error (by its id `no_log_file`, by its wording from older daemons)
  - `TestHooks.swift` – the one reader of the app's `SULKY_TEST_*` hooks: honoured only in a Debug build driven by a UI test (`SULKY_TEST_NO_NOTIFY=1`)
  - `ReconnectSummary.swift` – "N waiting on <host>" after more than a minute offline: what began to wait meanwhile, by key, never by the other machine's clock
  - `Sources.swift` – an answer's sources
  - `AboutInfo.swift`
  - `PlanAccounts.swift`
  - `UsageAccounts.swift`
  - `UsageScope.swift` – `UsageRange` from local midnight, the 30 local day keys and the range's marks, the account selection (All accounts first, ↑↓, an account gone falls back to All) and its filter
  - `UsageMeasured.swift` – the measured row of an account without plan windows, models merged by name, output speed
  - `PlanFoot.swift`
  - `PlanCardKeys.swift` – where the Approve Plan card's Space and `1`–`4` are heard: at once, if nothing else used them, or never, by what has the keys
  - `QuestionDraft.swift` – the answers to an agent's question with choices (board 317): picks and toggles, the keyboard row, the Other text, required questions, steps, the answers `approval.answer` takes; `QuestionKeys`, the card's `1`–`9`, ↑/↓, Space, ⇥, ↩ and `x`
  - `PlanReader.swift` – a plan to read: its outline, the Plan window's foot per harness, stale, options, the header chip's state, the transcript's plan entries (which one is the last plan) and where an older daemon's last-plan row stands
  - `QuestionAsker.swift` – who asks a question and what for (board 319): the agent, an MCP server (named or not) or the harness; choose, confirm or link; the row's subject; “Opened <host>” and “<who>: the page is done” read from the transcript and paired; the askers of closed questions from `Entry.ask`
  - `MCPCallWords.swift` – an MCP approval in words: server and tool, sulky's own phrases, the arguments as key: value lines (reads the cut JSON), of a permission entry, of a decision entry (without arguments) and of a subagent tile's ask
  - `StartWarnings.swift` – which transcript entries are start warnings, the ones no entry carries
  - `PlanGroups.swift` – model groups
  - `RowSelection.swift` – ⌘/⇧-click, its kind, what a purge leaves selected
  - `GitHistory.swift` – History's rows, pages, badges, ref chips
  - `CommitCard.swift` – the commit card's paragraphs, file block and place
  - `GraphLayout.swift` – the commit graph's cells and strokes
  - `FileTimeline.swift` – a file's Timeline: pages, rows, rename, actions
  - `ArchiveBatch.swift` – archiving several
  - `ProposalBatch.swift` – Start All N…: when it is offered (two or more open proposals), which proposals can start and why not (planner archived, harness not installed, an `approvals = "ask"` project and Edits or Auto), the ticks, the button count, the call and the outcome
  - `StartMany.swift` – a new workspace in several projects: `ManyTarget` (the ticked projects, a whole group, the chip's words), the dry run's `ManyState` per project (ready, name taken with the next free name, no commits), the ticks, the count and the outcome
  - `InboxGroups.swift` – a planner's group in Needs you (board 216): which entries group (two or more of one planner), where the group stands, its counts by state, the visible rows for the open groups
  - `BranchName.swift` – the New Workspace Branch field: typing normalized to the daemon's name rule, and the field's four states (follows the prompt, own, taken, continues)
  - `QuickArchive.swift` – when the quick archive skips the sheet, what Undo restores (`QuickArchive.Undo`), the Clean up pop-up's values (`CleanUp`)
  - `RowFact.swift` – the one fact of a sidebar tree row, by priority
  - `TaskProgress.swift` – the agent's checklist counted: done of all, the entry in progress, the step (board 414)
  - `LastActivity.swift` – when a workspace last moved, stale after seven days
  - `WorkspaceFacts.swift` – the workspace hover card's lines
  - `HoverCardLayout.swift` – a hover card's delay, grace and place beside its anchor
  - `PurgeBatch.swift` – purging several archives: which, the outcome
  - `PruneChoices.swift` – Prune…: the ages, the purge cutoff, which button and whether it is the default, the archive line's branches
  - `DoneToday.swift` – the sidebar's Done today: entries of a digest, the day's hidden set, the archive an entry opens
  - `PaceLabels.swift` – where a pace chart's words go clear of its lines and each other
  - `MenuBarFit.swift` – the menu bar menu's scroll height on a short screen
  - `ProjectID.swift` – the project id New Project derives from a name
  - `ProjectClone.swift` – New Project's Clone from URL (board 522): `CloneURL.repoName`, `ProjectAgentSettings` (the sheet's agent choice as `project.add` and `project.clone` take it), `CloneForm` (the URL, "Into" defaulting to `<clone_dir>/<name>`, the next free target), `CloneProgressLine` (the remote's progress line as the sheet writes it), `CloneFailure` (credentials, target exists, id taken, other: classified from the daemon's words), `CloneUpdate` (a bus event as an update) and `CloneFlow` (starting, running, cancelling, failed, cancelled, done; events matched by clone id; the board's new project ends a clone whose end event was lost)
  - `PathCompletion.swift` – the path field's list for a daemon on another machine: rows from `fs.dirs` as typed, ↑↓, Tab, what ↩ adds, a stale answer dropped
  - `RepoFacts.swift` – a folder as `project.inspect_path` and `fs.dirs` describe it (`RepoLabel`, `RepoFacts.Problem`)
  - `Fetch.swift` – `FetchHints`: which repos have an origin, the bases that moved with their counts (`NewCommits`: 99+ from 100), History's hint per repo, the names a fetch's result line lists
  - `ToolOutputSlice.swift` – a tool output block's last lines, hidden and cut counts, `ThoughtText`
  - `BareURLs.swift` – http(s) URLs in plain text, without a sentence's trailing punctuation
  - `PlaceDefault.swift` – the place a new workspace starts at: the project's branching, direct without git or before a repo's first commit
  - `ProposalStart.swift` – `ProposalChoice` and what Start Workspace sends for a proposal (`accept_proposal` with only the changes, the stop kept on a harness change), which stops the Mode pop-up offers, whether a proposal is held back by the project's own stop
  - `AskpassPrompt.swift` – what one of ssh's askpass prompts asks (an unknown host key with its host, key type and fingerprint, a FIDO touch, a passphrase, PIN or password, another yes/no) and whether the app may ever answer it yes

Tests:

- `Tests/SulkyCoreTests/*Tests.swift` (`make app-unit`)
  - `AskpassPromptTests.swift` – OpenSSH 9's own prompt texts
  - `HostSetupTests.swift` – the host setup plan, the release asset and its checksum, the shell lines, the sheet's state, the host rows' grouping; the shell lines and ssh argument lists equal `packaging/linux/hostsetup/*` (what `make linux-systemd` runs)
- `Tests/SulkyKitTests/`:
  - `ClientTests.swift` – against `FakeServer.swift`
  - `DaemonTests.swift`
  - `DaemonFixture.swift`

## App: commands

Where: `macos/Sulky/`

- `SulkyApp.swift` – `AppRuntime`, `AppDelegate`
- `Design/`:
  - `Tokens.swift` (generated), `Palette.swift`, `StateStyle.swift`, `Words.swift`, `MCPCallText.swift` – an MCP approval in the app's words, `ApprovalSubject`
- `Commands/`:
  - `AppCommand.swift`, `Registry.swift`, `MenuCommands.swift`, `TypingGuard.swift`
  - `PlanCardKeyRoute.swift` – the Approve Plan card's Space and `1`–`4`, and the question card's `1`–`9`, ↩ and `x`, from anywhere in the main window: the key monitor's early route and `PlanCardKeyCatcher`, the window's last responder
  - `Resources/SpinnerWords.json`
  - `Resources/Acknowledgements.json` – from `acknowledgements.py`

Tests: in the app's test sections.

## App: components

Where: `macos/Sulky/Components/`

- `StateBadge.swift`
- `InboxRow.swift`
- `WorkspaceRow.swift`
- `ProjectTreeRow.swift`
- `PlannerGroupRow.swift` – a planner's group row in Needs you, drawn like a project row (board 216)
- `GroupHeaderRow.swift` – the group header, its name field, the drop line and target look
- `SidebarFoot.swift` – plan windows, today, the daemon line
- `ArchiveUndoNote.swift` – the Undo note above the foot, the hover Archive button, the “N landed · Archive N” tail line
- `SessionHeader.swift`
- `HeaderChips.swift` – the chips after Agent in two groups (identity | objects) and the shim note at the row's end
- `SubagentStrip.swift`
- `SubagentQuickLook.swift`
- `SubagentTimeline.swift`
- `StartedList.swift`
- `OptionsSwitcher.swift`
- `ModeRing.swift`
- `Transcript.swift` – the blocks' views, the trail's hairline, `TurnFolds` (the fold choices per session: turns, steps, runs, opened thoughts); the blocks themselves are Core's `TranscriptBlocks.swift`
- `StepFoldRow.swift` – a finished step's fold row in the running turn, an ended thought on one line
- `CommandCard.swift` – an opened command's IN/OUT card and facts line
- `CommandRunView.swift` – a folded run's head and the rows it keeps
- `EditPatch.swift` – an edit folded open
- `ToolOutputBlock.swift` – a tool call's output block, the tool row's copying (menu, ⌘C, focus)
- `TurnChangesCard.swift` – a turn's changes under its end
- `MarkdownBlocksView.swift` – headings, lists, quotes, rules, images, tables, code
- `RemoteMessageImage.swift` – an image of a message on another machine, fetched through the daemon and shown from the copy (board 611)
- `DaemonLinks.swift` – the one function a click on a link in a message goes through (`route`): the browser, the file tab, the Download… card or nothing
- `TranscriptOutline.swift` – the outline's rail of ticks at the transcript's trailing edge, its hover panel and the ⇧⌘O list (`OutlineHost`, shared with the plan window), the rows' words
- `HeadingAnchors.swift` – where a message's headings stand in its text view, so a jump to a heading lands it near the top
- `MessageProse.swift` – TextKit 1 layout (TextKit 2 resized its view to its layout estimate behind SwiftUI: blank messages, a gap above a long plan) and mouse selection across paragraphs, lists, headings and quotes, Copy Message
- `ProseSelection.swift` – the selection across agent messages and its plain text, including intervening blocks
- `SulkyCallLine.swift`
- `ActivityLine.swift` – the one-line activity display, words, metadata and SwiftUI reference rendering
- `ActivityLineRendering.swift` – the fixed AppKit activity host: bounded text images, independent animated layers and visibility-controlled timers
- `ToolGlyph.swift` – a tool call's drawn icon: at rest a static canvas, running through `ToolGlyphHost`
- `ToolGlyphHost.swift` – the running icon's layer host: frames drawn once per loop and look, one shared 30 fps clock that runs only while an icon is visible (`ToolGlyphClock`)
- `AnimationVisibility.swift` – when a layer animation may tick (window visible and unoccluded, in the viewport, display awake), shared by the activity line and the tool icons
- `SourceChips.swift`
- `PlanList.swift` – a markdown plan's line in the transcript (disclosure, title, length, outcome, Read Plan)
- `TasksPopover.swift` – the Tasks chip's popover: every entry of the agent's checklist with its state (board 414)
- `ApprovalBar.swift` – approval and ask cards (an ask card's command with a note under it)
- `QuestionCard.swift` – an agent's question with choices above the composer (board 317): steps, Skip and Send Answer; `QuestionForm`, the option rows, preview and Other field it shares with the peek (board 318)
- `SuggestedRule.swift`
- `CardReply.swift`
- `Composer.swift`
- `UploadChip.swift` – the upload chip (thin bar, Retry, refused look), the strip line above the composer, the queue note and `UploadWords`
- `ComposerTextView.swift`
- `ReferencePopover.swift`
- `QueueList.swift` – queued prompts, scrollable within the composer when long
- `Context*.swift`
- `UsagePace.swift`
- `ResultLine.swift`
- `EmptyStates.swift`
- `LaunchMark.swift` – the wordmark while the app connects
- `CaughtUp.swift`
- `HelpOverlay.swift`
- `RepoStatus.swift`
- `SegmentBar.swift`
- `TextRuns.swift`
- `PatchLines.swift` – the shared line rows of a patch (Diff window, Files › Changes, the transcript)

Tests: in the app's test sections.

## App: model

Where: `macos/Sulky/Model/`

- `AppModel*.swift` – snapshot, selection, feed, parts by topic:
  - `AppModel+Groups.swift` – group folds, project.arrange
  - `AppModel+DoneToday.swift` – the sidebar's Done today: refresh, Hide, Clear, where an entry opens
  - `AppModel+Folder.swift` – the project row as the folder: open it, Prompt in Folder, Clear Folder Conversation
  - `AppModel+Board.swift` – lookups in the board: a project's rows, a row by ref (`BoardIndex`, built once per board), Working, the view and scope
- `SessionModel.swift`
- `ToolOutputs.swift` – the opened tool calls and their fetched output (`session.tool_output`), per session
- `Said.swift` – daemon messages localized
- `QuestionWords.swift` – the localized words of board 319: “<who> asks”, Confirm, Open a Page, the link hint (local and remote), the transcript's Opened/Continued/Declined lines
- `Approvals.swift`
- `Triage.swift`
- `PeekModel.swift`
- `RuleSuggestion.swift`
- `Proposals.swift`
- `WorkspaceProposals.swift` – the proposal card, its Start All N… button, `askStartAll`
- `StartAllModel.swift` – the Start All N… sheet's state: rows from the inbox, ticks, the one `accept_proposals` call, the result and its line
- `TranscriptSearch.swift` – ⌘F
- `ComposerModel.swift`
- `ComposerModel+Attach.swift` – Attach…, a drop and a paste: content, upload or refusal for a daemon on another machine, ↩ queued behind uploads and Esc taking it back; a new workspace's composer keeps files as pending chips
- `ComposerUploads.swift` – a composer's upload chips (board 404): packing a folder, running, Retry, ×, deleting a committed file on the host (`upload.delete`), what the prompt takes (paths, folder notes)
- `PromptHistory.swift`
- `NewWorkspaceDraft.swift` – the new workspace's draft, also for several projects (`target`, the dry run through `create_many`); with files that upload for a remote daemon ↩ creates, uploads, then starts the session (`createThenUpload`), and hands the prompt and chips to the new workspace's composer when an upload fails
- `StartManyModel.swift` – the list ↩ opens before a new workspace starts in several projects: the dry run per project, the shared Branch name, the start and the result
- `InboxGroupModel.swift` – Needs you with the planners' groups: the rows per section or split, the fold per planner while the app runs, `n` and a peek unfolding the group they reach, Open Planner
- `ProjectEditor.swift`
- `ArchiveModel.swift`
- `ArchiveManyModel.swift`
- `WorkspaceCardData.swift` – what the workspace card shows, usage loaded when it opens
- `AppModel+QuickArchive.swift` – the quick archive (⌘⌫, the hover button, the landed tail), the Undo note's state and Undo
- `PurgeManyModel.swift`
- `PruneModel.swift` – Prune…: the report, the purge section's list, the run (prune, then the listed archives)
- `HistoryModel.swift`
- `CommitModel.swift`
- `DiffModel.swift`
- `PlanReaderModel.swift` – the Plan window's state
- `LogWindowModel.swift` – the log window of a daemon on another machine: its own connection, system.log with follow, Follow off (system.log.stop), closing
- `AppModel+Plan.swift` – Read Plan
- `AppModel+Questions.swift` – a question's draft, Send Answer (Next), Skip, the result line
- `AppModel+Editor.swift` – `config.editor`, when it is fetched, Open in Editor; with a daemon elsewhere the probes of `sulky editor argv --remote` per `[editor] remote` choice and opening through it
  - `AppModel+Ports.swift` – Open in Browser and `localhost` links with a daemon elsewhere: the ssh route, the workspace's block, the forward, `LinkForward`
- `HostSetupRunner.swift` – sets up or updates sulky on the daemon's Linux host (board 117): check, download and verify, copy by rename, `sulky install`, linger as a command; Retry at the failed step, Cancel until the copy; `HostSetupEnvironment` holds what it reaches (ssh, GitHub, `tar`) so tests fake all of it
- `AppModel+HostSetup.swift` – `beginHostSetup` (only over the app's own ssh connection), the entry (update for an older daemon)
- `AppModel+Fetch.swift` – Fetch: Workspace › Fetch's scope, `project.fetch` per project, the result line, `FetchWords` – the hints' sentences with their counts
- `AppModel+Clone.swift` – New Project on any daemon (board 522): `inspect(path:)` (`project.inspect_path`), `completions(for:)` (`fs.dirs`), `watchClones` (the clone events, subscribed before `project.clone` is called), the result lines of a cloned or cancelled project
- `ProjectCloneModel.swift` – Clone from URL: `project.clone`, the events matched by clone id, Cancel Clone (`project.clone_cancel`); the call carries the agent the sheet chose (`ProjectAgentSettings`) and the daemon adds the project with it
- `RemoteFiles.swift` – files on a daemon's other machine fetched to this Mac (board 611): `RemoteFileRequest`, `RemoteTransfer` (progress, cancel), `RemoteFileService` (transfers, the cache, transcript images memoized per connection, cleared when the connection ends), `RemoteBlobDownload` (`workspace.blob` in 1–4 MiB pieces off the main actor, SHA-256 checked, `session.image`)
- `AppModel+RemoteFiles.swift` – what the tree, the lenses, the preview and the transcript ask for: Quick Look, Save a Copy…, the drag promise, `RemoteFilesScope` (`\.remoteFiles`, `\.messageSeq`)
- `FileBrowserModel.swift`
- `GitLogModel.swift` – History: `workspace.history`, pages, refresh, a commit's files
- `RefsLease`, the watch lease History and the Timeline share
- `FileTimelineModel.swift` – the Timeline: `workspace.file_history`, which file, Diff with Previous
- `FileTabs.swift`
- `FileLenses.swift`
- `FileTreeModel.swift`
- `TerminalDrawerModel.swift`
- `PlanPace*.swift`
- `ProjectTree.swift`
- `AgentUpdate.swift` – the launch agent around an update
- `FaviconStore.swift`

Tests: in the app's test sections.

## App: views

Where: `macos/Sulky/Views/`

- `MainWindow.swift` – toolbar, columns, restoration
- `ForwardPortSheet.swift` – “Forward port 5173 from devbox?” (board 523)
- `RemoteEditorRow.swift` – Settings › Daemon's “Editor on devbox” row (board 523)
- `RemoteFetchViews.swift` – the fetch panel of Space on a file of another machine, a link's Download… card, `transferSizeText`, `remoteCopyTitle` (board 611)
- `RemoteConnection.swift` – the ssh connection to a remote daemon: the offline pane (board 113; "No sulky is running on <host>" is `EmptyState.remoteNoDaemon` with Set up <host>…), the host key sheet and the security key panel (board 115), Settings › Daemon's status row (board 805) with Set up <host>…
- `HostSetupView.swift` – the host setup window (board 117): the step rail and the step that runs, ssh's and the download's own lines in mono, the failures, linger's command with Copy
- `DaemonHostRows.swift` – Settings › Daemon's rows for a daemon on another machine that answers (board 805): Log, sulky, Service with linger, Key store, Git push (the `credentials` check runs only on Check)
- `Sidebar.swift`
- `SidebarDragDrop.swift` – dragging projects and groups: drop destinations, the line and the preview
- `SessionView.swift` – the transcript (one list per shown session, since block ids are entry seqs) and its selection across the messages in the current run; the drop target for files (into the new workspace's composer while creating)
- scrolls asked for from its geometry happen after the layout pass, earlier entries load by the geometry (`EarlierLoader`), not by a lazy row's appearance
- `SubagentFocus.swift`
- `SubagentLane.swift`
- `NewWorkspaceView.swift` – the composer's head with the project pop-over (`ProjectPicker`)
- `StartOptions.swift`
- `FilesSidebar.swift`
- `FileSearchLens.swift`
- `FileTabsHost.swift` – the tabs beside Chat, a commit's and a turn's patch
- `FileBrowser.swift`
- `PaletteFiles.swift` – ⌘P
- `FileTree.swift`
- `ChangesLens.swift`
- `GitHistorySection.swift` – History under the Changes lens: `LensSplit`, head, scope, rows, `CommitGraph`, `AttributionBadge`, commit menu
- `FileTimelineSection.swift` – the Timeline under the All lens: head, rows, menu
- `CommitCard.swift` – the commit card's body over History's and the Timeline's commits
- `HoverCard.swift` – the hover-card host both cards use: its panel, the row anchor
- `WorkspaceCard.swift` – the workspace card beside a sidebar tree row
- `AgentLens.swift`
- `LensList.swift`
- `DiffWindow.swift`
- `PlanReaderWindow.swift` – the Plan window
- `TerminalDrawer.swift` – the drawer
- its terminal view's selection follows a scroll during a held press (SwiftTerm only scrolls; it auto-scrolls past the edges itself)
- `BoardView.swift`
- `Project*.swift` – a project's views, Settings › Projects
- `NewProjectSheet.swift` – New Project: Choose folder (Add Folder… with a daemon on this Mac, `TypedPathField` with one elsewhere) or Clone from URL (board 522); every folder is read by the daemon (`project.inspect_path`)
- `GitAcross.swift`
- `CaughtUpView.swift`
- `PeekPanel.swift`
- `CommandPalette.swift` – ⌘K
- `SearchResults.swift`
- `HistoryView.swift`
- `RestoreSheet.swift` – Restore and Purge History confirmation sheets
- `ArchiveManySheet.swift` – Archive N and the multi-selection placeholder
- `StartAllSheet.swift` – Start All N… (board 315)
- `StartManySheet.swift` – Start in N Projects (board 521)
- `PurgeManySheet.swift` – Purge N Histories…
- `MenuBarContent.swift`
- `UsageWindow.swift` – ⌘5: the account list, the range in the toolbar, the 30 local days
- `LogWindow.swift` – Open Log for a daemon on another machine (board 116): Follow, the path, Copy, the lines in a read-only text view, the foot
- `AboutWindow.swift`
- `*Sheet.swift`
- `FirstRunView.swift`
- `Settings*.swift`, `HarnessSettings.swift`, `PolicySettings.swift` (`SettingsParts.swift`: `TypedPathField`, the typed host path with the completion list from `fs.dirs`)
- `NtfySettings.swift` – Settings › Notifications with a daemon on another machine (board 804): server, generated topic with Regenerate (asks first) and Copy, token, Send Test and its line, the QR code drawn module by module on pixel boundaries

Tests: in the app's test sections.

## App: system

Where: `macos/Sulky/System/`, `macos/Support/`

- `DaemonService.swift` – SMAppService, takeover, CLI link, `openRemoteLogin` (a harness's login in Terminal through ssh)
- `AppUpdater.swift` – Sparkle
- `AppSettings.swift`
- `GlobalHotKey.swift`
- `Notifier.swift`
- `HeadlessPoster.swift` – the entry point and `--post-notification`, the daemon's posts while the app is closed
- `AmbientPanel.swift`
- `Dictation.swift`
- `SSHTunnel.swift` – the app's own ssh connection to a remote daemon: a control master under `sulky ssh-guard`, `-O check`/`$HOME`/`-O forward` over it, the reconnect policy, wake and network probes, SIGTERM at Quit
- `RemotePorts.swift` – the daemon's ports forwarded to this Mac through the master (`ssh -O forward`, one at a time, a question per port outside the block, gone with the connection)
- `SSHTunnel+Exec.swift` – a command on the host through the control master (`SSHExec`: a mux client, a file as stdin, ended with its task)
- `ReleaseFetch.swift` – a release's SHA256SUMS and archive from GitHub with progress, the binary taken out of the archive by `tar`
- `AppSettings+HostSetup.swift` – the absolute binary path the app installed to, per ssh host
- `AskpassServer.swift` – the app's end of `sulky ssh-askpass`: a Unix socket in `/tmp/sulky-<uid>/` (same uid, token), one question per connection, "yes" or nothing back
- `LocalMachine.swift` – this Mac's app-specific machine id from IOPlatformUUID (`SULKY_TEST_LOCAL_MACHINE_ID` in UI tests), compared with the daemon's `machine_id`
- `RemotePresenter.swift` – a file of another machine shown here (board 611): the fetch panel (Space or Esc stops the transfer, shown after 250 ms), Quick Look on the cached copy titled “name · host · read-only”, Save a Copy…, the Download… popover
- `RemoteFilePromise.swift` – the drag out of the tree when the files are elsewhere: an `NSFilePromiseProvider` whose fetch starts at the drop, with a published `Progress`
- `LocalAttachments.swift` – reads a file from this Mac for a daemon elsewhere, off the main thread: stat first, never past the read cap (a larger file uploads unread), content, upload, folder or refusal, TIFF/HEIC to PNG with ImageIO
- `UploadRunner.swift` – one upload off the main actor (hash, begin, put in chunks, commit, resume from what the daemon holds), `UploadTransport` (begin/put/commit/abort/delete; the app's client, a stand-in in tests) and `UploadSource`
- `Perf.swift` – signposts
- `HangWatch.swift` – a ping a second from a utility queue to the main thread; a stall of 2.5 s goes to the system log (category `hang`) with the `HangTrail` the transcript's follow state feeds; it changes nothing the app does
- `Support/`:
  - `Info.plist`
  - `*.entitlements`
  - `io.sulky*.plist` – launch agents
  - `build-helper.sh` – the Go helper for Xcode
  - `copy-launch-agent.sh`
  - `strip-sparkle-xpc.sh`
  - `release.sh`
  - `xcb.sh` – quiet xcodebuild
  - `xcresult.py`
  - `real-transcripts.py` – workspaces' transcripts, outlines and subagents from the running daemon, for the opt-in `realTranscriptsSwitchBack`, `quickSwitchesSettle` and `realSwitchWithSubagents`
  - `vm.sh`, `vm-provision.sh` – the macOS VM
  - `gen-design.py` – tokens to colorsets, the mark's dots to `DotMark`
  - `app-icon.py` – the app icon's PNGs from the mark
  - `gallery.py`
  - `l10n.py`
  - `acknowledgements.py`

Tests: none.

## App tests

Where: `macos/SulkyTests/`, `macos/SulkyUITests/`

- `SulkyTests/` (`make app-test`):
  - `*Tests.swift`, one suite per part
    - `PlannerGroupTests.swift` – the planner's group: rows, folds, keys, `n`, inert actions on the group row
  - `MessageProseTests.swift` – layout, selection, streaming and plain text, the frame SwiftUI gives kept (a long plan, messages across a resize)
  - `ActivityHostTests.swift` – activity text cache invalidation and bounds, timer visibility/cadence, rendered appearance and an opt-in isolated CPU profile
  - `ToolGlyphHostTests.swift` – the running tool icon: shared clock and visibility, frames reused after one loop, per-appearance frames, ticks that leave layout and constraints alone
  - `TranscriptProfileTests.swift` – opt-in staged streaming-follow, let-go, idle and hidden-window CPU, footprint and wakeup measurements without a daemon
  - `TranscriptOutlineJumpTests.swift` – ⌥⌘↑ / ⌥⌘↓ between prompts and a jump to a heading in the real transcript: no search mark, the heading near the top
  - `TranscriptLayoutTests.swift` – the real transcript in a window: it follows streaming output to its end and stays at the top once let go, also while the display sleeps (no animation moves; the test says so through the environment); a long turn that folds as it ends, a switch between two long sessions and switching back to a workspace in the app's order (the other session's entries first, then the snapshot, the outline and the earlier runs) leave rows drawn in view; opt-in, the same with real transcripts (`realTranscriptsSwitchBack`); quick switches through several workspaces at changing heights while entries load above and output streams settle, a `MainWatchdog` sampling a stuck main thread (`quickSwitchesSettle`, real transcripts opt-in); opt-in, one real switch in the whole session view with the sessions' subagents (`realSwitchWithSubagents`)
  - `HelpOverlayTests.swift` – also `docs/reference/app-keys.md`
  - `QuestionCardTests.swift` – a question's row, the Board card's option buttons
  - `DiffLayoutPerfTests.swift` – a 5,000-line patch with Wrap Lines off stays lazy
  - `DiffColorsTests.swift` – the word marks stand out from their line in both looks
  - `TerminalSelectionTests.swift` – what the drawer's selection covers after a scroll during a held press, auto-scrolling past both edges, an unchanged frame
  - `NoCommitsTests.swift` – a repo without commits: the composer starts and sends direct, follows Branching after the first commit, New Project's repo label (from the daemon's facts)
  - `NewWorkspaceEmptyTests.swift` – ↩ with nothing typed in New Workspace: no name in the call, an empty send only while creating one project, the branch shown as a word
  - `AskpassServerTests.swift` – the askpass server: the token, the answer line, a hang-up, and the real `sulky ssh-askpass` against it
  - `RemoteKeysAppTests.swift` – boards 802 and 804 with a daemon on another machine: the keys foot and the sheet notes per key store, the login example, Send Test's words, which host gets the phone tab
  - `RemoteRuntimeAppTests.swift` – port forwards through a stand-in for ssh (the block at once, a question for another port, declined, reconnect, refusal) and what the model offers: Open in Browser, the editor on the host
  - `HostSetupRunnerTests.swift` – the host setup runner against a fake ssh and release (steps, failures, Retry, the checksum gate, Cancel, linger), the real `tar` unpack, the remembered path; the host rows' words
  - `RemoteFilesTests.swift` – `AppModel.filesAreLocal` and what follows from it: the editor, `remoteHost`, the daemon's home in paths, the repos a transcript link opens
  - `UploadsTests.swift` – composer uploads for a daemon on another machine against `FakeUploadDaemon`: content and upload, Retry from what the daemon holds, refusals and the daemon's limits at the drop, × aborting and deleting, ↩ waiting for the last upload, a paste, a new workspace's pending chips and its create–upload–start order (with a failed upload)
  - `FakeUploadDaemon.swift` – the daemon's `upload.*` calls without a daemon: offset and hash checked as `internal/daemon/uploads.go` does, the same message ids, the names `upload.delete` removed, a dropped connection or a held put on request
- `SulkyUITests/` (`make app-uitest`):
  - `UITestApp.swift` – against a throwaway daemon
  - `*UITests.swift`
  - `UITestInput.swift` – the VM's input: `withUSLayout`, `clickFold`, `wheel`, `hoverChange`, `escEsc`, `settled`
  - `KeyboardLayout.swift` – the input source through HIToolbox
  - `HandItemsUITests.swift`, `NavigationUITests.swift`, `TranscriptUITests.swift`, `SelectionUITests.swift` (dragging across paragraphs and answers, Copy Message and ⌘-click), `SessionCardsUITests.swift`, `QuestionUITests.swift` (the question card's keys, ⇥ into Other, the peek; boards 317, 318), `FilesUITests.swift`, `SubagentUITests.swift`, `SettingsUITests.swift`, `InputItemsUITests.swift`, `InputItems2UITests.swift`, `HandItems2UITests.swift`, `HandSystemUITests.swift`, `HandLaunchdUITests.swift` – hand test items (the system ones use the app's `SULKY_TEST_*` hooks, [testing.md](testing.md#the-test-environment))
  - `HandLookUITests.swift` – a second camera beside the tour, for the items that only look right (`make vm-uitest SUITE=HandLookUITests`)
  - `ComposerStartUITests.swift` – mode, model and effort keep their line when a prompt starts the agent
  - `ProposalUITests.swift` – Open Pull Request reads “Opening…” and both buttons are off while a slow fake forge answers
  - `PlanWindowUITests.swift` – the Plan window: what opens it, the card's Space and 1–4 from anywhere but the composer, keys, Send Back, ⌘C, the confirmation in a guarded project, Antigravity's foot
  - `WindowTourUITests.swift` – every window photographed (`make vm-tour`)
  - `Live/DaemonFixture.swift` – symlink

Tests:

- `SulkyTests/Gallery/` (`make app-gallery`):
  - `GalleryTests.swift`
  - `Scenes.swift`
  - `Renderer.swift`
  - `Fixtures.swift` – the boards' data
  - `*Scenes.swift` – by topic:
    - `PlanReaderScenes.swift` – the Plan window
    - `QuestionScenes.swift` – boards 317, 318 and 319: the question card in its states (also from an MCP server, a yes/no and a page to open), its transcript lines, the inbox rows
    - `BottomScenes.swift` – the Plan chip, the plan rows (an older one and the last), the warning row, the compact proposal card, an MCP approval and its decision
    - `EditorScenes.swift` – board 511 and the Editor row
    - `RemoteKeysScenes.swift` – boards 802 and 804 with a daemon on another machine: Harnesses with systemd-creds and with the file key store, the key sheets, Notifications with ntfy (topic and code, before a topic, 401, a token set, unreachable)
    - `RemoteRuntimeScenes.swift` – board 523: the dev server's chip and popover through a forward, the question for a port, “Editor on devbox” and its pop-up, the repo head, Hand Off
    - `RemoteFilesScenes.swift` – board 611: the fetch panel and the read-only preview, Save a Copy… in the menu, a transcript image from another machine, the Download… card
    - `HostSetupScenes.swift` – board 117's states, board 113's "no sulky is running" pane and board 805's host rows
    - `UploadScenes.swift` – board 404's upload states: uploading, ↩ waiting, a failed upload with files too large
    - `StartManyScenes.swift` – boards 315 (Start All N…) and 521 (a new workspace in several projects)
    - `CloneScenes.swift` – board 522 (a new project on another machine: the path list, Clone from URL, cloning, the credentials and target-exists errors, the result lines)
    - `PlannerGroupScenes.swift` – board 216 (a planner's group: folded, open, the splits, dark) and 314's tree without guide lines

## App live tests

Where: `macos/SulkyTests/Live/`

- against a throwaway daemon: `AppHarness.swift` – `withApp`, `waitUntil`
- `DaemonFixture.swift` – symlink
- `RecordingCenter.swift`
- `R*Tests.swift` – by milestone round (`R10StartManyTests.swift`: Start All N… and a new workspace in several projects)
- `FetchLiveTests.swift` – Fetch: the menu item's scope and state, the result line
- `R11CloneTests.swift` – New Project on any daemon (board 522): `fs.dirs` and `project.inspect_path` through the model, Clone from URL from a local bare repository (done, target exists, refused URL, Cancel Clone with a hanging ssh), the daemon's `clone_dir`
- `RemoteFetchLiveTests.swift` – files of a daemon's machine fetched in pieces: the copy and its mode, the cache hit, a cancelled fetch, `session.image`, the image limit, the copies cleared with the connection (board 611)
- `QuestionLiveTests.swift` – a question's keys and Send Answer, several questions, Skip, the Board card's option button
- `PerfSelectTests.swift`
- `TranscriptSwitchStressTests.swift` – opt-in (`SULKY_STRESS=1`): the whole main window clicked quickly through five workspaces of `MIXED` transcripts at changing heights while another session streams; no main-thread stall, the transcript drawn

Tests: none.

## Workflows

Where: `.github/workflows/`

- `ci.yml` – checks, tests, the Linux archives, macOS
- `site.yml` – sends `repository_dispatch` to gethash/sulky.io when a release is published or the documents change (secret `SITE_DISPATCH_TOKEN`)

Tests: none.

## Packaging

Where: `packaging/homebrew/`

- `Casks/sulky-app.rb`
- `Formula/sulky.rb`
- `bump.sh` – version and sha256

Tests: `brew style`

## Linux check

Where: `packaging/linux/`

- `systemd.Dockerfile` – Debian (`BASE`: trixie by default, bookworm for systemd 252) with systemd as PID 1, a lingering user and an sshd (key auth) for a second user
- `check.sh` – install, restarts, uninstall against the user manager; the ssh-agent socket in the unit, the key in systemd-creds (systemd 256 or later) or as a file, `doctor --credentials` against its sshd; the daemon over `ssh -L` and `SULKY_SOCKET`, `ssh-guard`; the app's host setup over a real control master (check, copy by rename, `sulky install` through the login shell, linger, update, `-O exit`)
- `hostsetup/` – the lines the app sends, as files `check.sh` runs: `check.sh`, `copy.sh`, `install.sh` (the strings of `HostSetupPlan`) and `master.args`, `client.args` (one argument per line, from `SSHCommand`); `HostSetupTests` compares them with the Swift output, so they cannot drift

Tests: `make linux-systemd [LINUX_BASE=debian:bookworm-slim]`; `HostSetupTests` for `hostsetup/`

## Spike: m0

Where: `spike/m0/`

- `main.go` – ACP probe for the [harness findings](spikes/README.md)

Tests: none.

## Spike: ratelimits

Where: `spike/ratelimits/`

- `main.go` – reads the sessions' `events.jsonl` and lists the rate limits the fold classified and the limit-like errors it did not
- `main_test.go` – a fixture home, offline

Tests: `make check`
