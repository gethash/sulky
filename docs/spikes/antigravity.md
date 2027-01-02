# Antigravity CLI over ACP

Tested with Antigravity CLI `agy` 1.5.28 (installer from antigravity.google, program `~/.local/bin/agy`), Google authentication via `agy acp --login`, account on "Antigravity Starter Quota" (`free-tier`), model `gemini-4-hydrogen` with `thought_level = low`, spike program `spike/m0` with `-agent "agy acp"`, mini-prompts in a disposable repo under `/tmp/sk-probe-g`.

**Why not Gemini CLI.** Google disabled Gemini CLI on June 18, 2026 for individual accounts (Google AI Pro/Ultra, free Code Assist); login ends with "This client is no longer supported for Gemini Code Assist for individuals". Gemini CLI is now only available with an API key or Code Assist Standard/Enterprise. The successor for Google subscriptions is Antigravity CLI, which includes its own ACP server (`agy acp`), without adapters.

## Initialization and Session

- `agentInfo`: "Antigravity ACP Server", Version 1.5.28. `loadSession: true`, `sessionCapabilities` with `resume`, `close`, `load`, `list`, `additionalDirectories`, `fork`; images, audio, and embedded context in the prompt; `mcpCapabilities: {http: true}` (stdio is already implied, see MCP). Every capability is listed twice, including in snake_case (`load_session`, `session_capabilities`, …).
- `authMethods`: `oauth-personal` ("Log in with Google"), `oauth-business` (Gemini Enterprise), `gemini-api-key`, `agent-platform` (Vertex/ADC). With existing authentication, no `authenticate` is needed.
- `session/new` returns `models` (`gemini-4-hydrogen-{low,medium,high,xhigh}`), `modes`, and `configOptions`: `model` (only `gemini-4-hydrogen`), `thought_level` (`low`, `medium`, `high` (start), `xhigh`), and `mode`. `_meta.antigravity.tier` indicates the account tier (`free-tier`, "Antigravity Starter Quota", `upgradeUri`).
- Then `available_commands_update` (e.g. `goal`, `compact`, `schedule`), `usage_update` (`size` 1048576) and `session_info_update` with a title.
- The agent works from the `cwd` in `session/new` (the spike program ran in the sulky repo, and the files were generated in `/tmp/sk-probe-g`). Also, `agy conversations list` orders sessions by this `cwd`, not by the directory of the process.
- Authentication is stored in the macOS Keychain: service `gemini`, account `antigravity`. Logs are written by the server to `~/.gemini/antigravity-cli/log/`.

## Modes and Permissions

| Mode | Agent description | Edit file | Command |
|---|---|---|---|
| `default` (Start) | "Ask before edits and commands, per your permission settings." | asks | asks |
| `accept-edits` | "Approve file edits in the workspace without asking." | without asking inside the workspace | asks |
| `auto` | "Approve edits and safe commands; ask before irreversible actions." | without confirmation | `git status` and **also `rm -f README.md`** without confirmation |
| `plan` | "Plan carefully before executing a task." | asks | – |

- Permission requests: `session/request_permission` with exactly two options, `allow` (`allow_once`, "Allow") and `deny` (`reject_once`, "Deny"); no `allow_always`. The choice based on `kind` is appropriate.
- **Path with symlink.** With `cwd = /tmp/sk-probe-g`, both `accept-edits` and `auto` queried before editing, with the title being “File ../../private/tmp/sk-probe-g/hello.txt“: the agent compares against the resolved path. `accept-edits` edited the file at `/private/tmp/sk-probe-g` without further confirmation (`_meta.antigravity.autoReview {decision: "approved", mode: "accept-edits"}` in the `pending` update). sulky's workspaces reside on actual paths.
- **Auto mode can run destructive commands without asking.** The adapter ran `rm -f README.md` in the disposable repository. Sulky requires confirmation to select Auto in a project configured with `approvals = "ask"`.
- **`plan`** is not a read-only mode. For a small task, the agent directly proceeded to editing and requested; for a larger task, it wrote to `~/.gemini/antigravity-cli/brain/<sessionId>/implementation_plan.md` without prior inquiry (a `tool_call` of type `edit` outside the workspace), and ended the turn with "Review it with `/artifact` and reply to approve." No `plan_update`, no `switch_mode` request: the approval is a regular prompt.

## Tools

- Each `tool_call` includes, in addition to `kind`, `title`, and `rawInput`, a `name` (`write_file`, `call_mcp_tool`, …) and `args` (= `rawInput`). The fields in `rawInput` are capitalized: Edit `{Path, Content, Overwrite | Append}` respectively `{Path, Target, Replacement}`, Command `{CommandLine, WaitMsBeforeAsync, toolSummary}`, MCP `{ServerName, ToolName, Arguments}`.
- Edits contain `locations [{path}]` and at the end `content` with `type: diff` (`path`, `oldText`, `newText`). Commands carry text output in `content`.
- Title: Edit "File <relative path>", command from the command line, MCP "MCP Tool <tool>" (without server)
- The response to `session/prompt` carries `usage = {inputTokens, outputTokens, cachedReadTokens, cachedWriteTokens, thoughtTokens, totalTokens}`, the same fields as in Claude and Codex, without costs. `thoughtTokens` is inside `outputTokens` (ACP 1.5.28: 5163 + 27437 + 0 + 203 = 32803 = `totalTokens`, `thoughtTokens` 66); sulky records `thought_tokens` as reported and leaves the output as it is. `usage_update` with `used`/`size`.

## MCP

- **Servers supplied in `session/new` work.** `mcpecho` as a stdio server `echo` (`spike/m0 -mcp echo=<path>`) was present in the first turn; `--process-per-session` is not required for it (document says only needed for HTTP servers of an editor).
- **The agent queries before MCP tools** (in `default` mode): `kind: execute`, title "MCP Tool whoami", `name: "call_mcp_tool"`, `rawInput {ServerName: "echo", ToolName: "whoami", Arguments: {}}`. The name is the same for each MCP tool; the server and tool are specified only in `rawInput`. Result: `rawOutput` as a string and the same text in `content`.

## MCP tool duration

A disposable stdio server `sleep` with a tool `sleep {seconds}` (none of this in the repo), invoked with 620 s:

- **Limit 180 s.** After the permission request, a `tool_call_update` `failed` occurred exactly 3 minutes later. The agent reported "MCP tool call to server \"sleep\" timed out after 3m0s: context deadline exceeded" and terminated the turn.
- **Silence in the log.** Nothing appeared between `in_progress` and `failed` (gap of 180.0 s).
- For servers from `session/new`, there is no setting; the documentation mentions `timeoutSeconds` only for servers in Antigravity's own `mcp_config.json`.
- **Sulky run guidelines:** `wait_max` must maintain a gap of less than 180 s to allow `wait` with polling and daemon retries (up to 32 s) to respond: 120 s.

## Load, Resume, Lock

- `session/load` plays back the run prior to the response (`user_message_chunk`, `tool_call` with `completed`, `agent_message_chunk`), similar to the Claude adapter; the model and mode come next as at startup (`thought_level` remains `high`).
- The ACP session ID is the Conversation ID of the CLI: `agy conversations list` (in the Workspace) displays it, `agy --conversation <id>` resumes it (alias `-r`, `--resume`). The documentation refers to conversations being bound to the worktree.
- **No lock, but a harness instead.** A session loaded via ACP, currently sending a prompt, and simultaneously running `agy --conversation <id> -p=…` in the shell: the CLI responded (it output the response to both prompts), but the ACP prompt received no response until termination after 120 seconds. A later `session/load` showed the ACP prompt response ("one") appearing during execution, while the CLI prompt appeared only as agent text without a corresponding user message; after that, a new prompt functioned normally. There is no equivalent to Codex's `thread_active_writer`. sulky terminates the harness before handoff; a reclaim remains open while the user still has the CLI open. Superseded by [Update to agy 1.6.5](#update-to-agy-165) below: the reclaim went through while the person's own agy had the conversation open.
- A conversation consumes space: after each mini-turn, 1.7 MB respectively 8 MB.

## Limit errors (agy 1.5.29, not observed)

No limit error has been seen over ACP. The binary contains Google's quota errors: `RESOURCE_EXHAUSTED`, `RATE_LIMIT_EXCEEDED`, `NON_RETRYABLE_QUOTA_EXCEEDED`, "You have exhausted your quota on this model.", "5-hour usage limit reached" and `quotaResetTimeStamp`. How they reach a client (an error answer or text) is unknown.

sulky recognizes them by their words (`acp.LimitText`: "quota", "resource_exhausted", "usage limit", "rate limit"). The reset time comes from the used-up window of `agy usage` (`store.FillLimitResets`). `go run ./spike/ratelimits` finds a real sample in the sessions' logs.

## Plan limits

`agy usage --json` (without model, without consumption) reports per group windows with share and end:

```json
{"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[
  {"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly",
   "remaining_fraction":0.8999,"reset_time":"2026-12-17T14:13:25Z"}]}]}}}
```

At the starter level, it's a weekly limit; the spike runs of this day consumed about 10%. Nothing was added via ACP.

**Implemented:** sulky retains each group as its own limit (`limit` derived from the group name, lowercase with hyphens replacing spaces: `gemini-models`; `limit_name` = the name), no longer just the most comprehensive one. `weekly` becomes `seven_day`, `daily` (not observed, on suspicion) becomes `one_day`; all other windows are removed. A main limit no longer exists. If a group disappears from the response, its windows are also removed. Higher levels (multiple groups, different windows) have not been tested.

## Plan mode: the plan file (agy 1.5.29)

agy 1.5.29, as above (`free-tier`, `gemini-4-hydrogen`, `thought_level = low`), `spike/m0 -mode plan -approve allow_once` in a disposable git repo (a three-file Go CLI) under the scratchpad, one prompt "Plan adding a --verbose flag ... Do not implement anything; write the plan.", once plain, once with `-caps '{"plan":{}}'` and a revision prompt in the same session. Three turns, about 25 s each.

- **The plan is one `edit` tool call, no request.** After a few reads and one `find` (which asked, like any command), agy wrote `~/.gemini/antigravity-cli/brain/<sessionId>/implementation_plan.md` and ended the turn with a message that links the file and asks questions ("Review it with `/artifact` and reply ..."). No permission request for the write, no `switch_mode`, no `plan_update`. `clientCapabilities.plan = {}` changes nothing: the update types seen are the same with and without it.
- **The full text is in the tool call.** `tool_call` (`in_progress`, `kind: edit`, `name: write_file`, title "File ../../../../../../../Users/<name>/.gemini/antigravity-cli/brain/<id>/implementation_plan.md" relative to the cwd) carries `rawInput` = `args` = `{Path, Content, Overwrite: true, ArtifactMetadata {Summary, UserFacing: true, RequestFeedback: true}}`; `Path` is absolute and `locations` is `[{path}]`; its `content` is empty. The `tool_call_update` (`completed`, `rawOutput: {}`) repeats all of it and adds `content: [{type: diff, path, newText}]` with `newText` equal to `Content` (6.2 KB). The write on disk matches byte for byte; beside it agy keeps `implementation_plan.md.metadata.json` (`summary`, `updatedAt`, `requestFeedback`, `userFacing`).
- **The path is stable per session, a revision overwrites it.** The revision prompt wrote the same `Path` again with `Overwrite: true` and the complete new text (7.2 KB); its diff now carries `oldText` (the previous text) and `newText`. The directory is the ACP session id, so a new session writes a new file. The agent's links in its message point at the same file as `file://` URLs.
- **What sulky does with it:** the fold takes the completed `edit` of a file named `implementation_plan.md` under `/brain/` as the plan (text from `rawInput.Content`, else the diff's `newText`; a partial edit with `Target`/`Replacement` or `Append` has no whole text and is skipped) and keeps it as `Session.last_plan` and as `plan_markdown`. Not probed: whether agy also writes this file in `default` mode for a large task (the same tool is available there), and how it edits a plan it revises with `Target`/`Replacement`. `task.md` and `walkthrough.md` are other artifacts of the same directory and no plan.

## Implications for sulky

- Built-in harness `antigravity`: `agy acp` from the PATH (there is no npm package; `agy update` updates), `auth = "subscription"` (Google), `key_env = "GEMINI_API_KEY"` (applies only with `auth = "api_key"` and `"modelProvider": "gemini"` in `~/.gemini/antigravity-cli/settings.json`), `ask_mode = "default"`, `ask_modes = ["default", "plan"]`, stops `plan` → `plan`, `ask` → `default`, `edits` → `accept-edits`, `auto` → `auto`, `resume = "cd {cwd} && agy --conversation {id}"`, authentication via `keychain:gemini`, `login_provider = "Google"`. The process starts in the workspace (no npx, which could read a `.npmrc`).
- MCP-Tools: The name `call_mcp_tool` is not suitable for rules; sulky takes the server and tool from `rawInput` and refers to them in neutral form as `{server}.{tool}` as in Codex (`mcp_tool_name`).
- Command rules need `rawInput.CommandLine` (paths come via `locations`).
- `wait_max = 120`: Antigravity terminates an MCP call after 180 s.
- Plan limits: `agy usage --json` instead of an app-server.

**Manual test** (sulky with `harness = "antigravity"`, `approvals = "ask"`, disposable `SULKY_HOME`): Approval of edit in inbox (detail = `Path`), handover terminated `agy`, Reclaim loads the conversation with context, `ws commit` writes `Assisted-by: Antigravity Gemini 4 Hydrogen`, `sulky doctor` detects login and program, `sulky harness limits` shows `seven_day` with 13%.

**Live Tests** (agy 1.5.29, `make live`, `internal/live/antigravity_test.go`):

- **No session cursor.** agy sends no `cursor_update`s, so sulky forks entire sessions (`session/fork` without `cursorId`) and notes this in the fork's annotation ("the agent forks only whole sessions"). A fork after Turn 1 also includes Turn 2; a fork of that fork after its own turn includes the same.
- **MCP-Tools also query under `accept-edits`**: A call to sulky’s `pr_status` appeared as a permission request `execute` "MCP Tool pr_status" with `rawInput {ServerName: "sulky", ToolName: "pr_status", Arguments: {}}`, as in the `default` mode.
- **Subagents:** Requested to pass the task to another agent, agy did it itself; a subagent was not visible.
- **Probe before the first session:** `session/new` in an empty directory returns `model` (only `gemini-4-hydrogen`) and `thought_level` (`low` to `xhigh`, default `high`), as in the Spike.

## Environment of the shell tool (agy 1.5.29)

Probe: `spike/m0` with `SULKY_PROBE`, `SULKY_SESSION_ID`, `SULKY_TURN_FILE` and `GIT_CONFIG_COUNT=1`, `GIT_CONFIG_KEY_0=core.hooksPath`, `GIT_CONFIG_VALUE_0=/tmp/sk-probe-hooks` in the adapter's environment, disposable repo `/tmp/sk-probe-env`, one prompt: run `env | grep -E "^(SULKY_|GIT_CONFIG_)" | sort; git config --show-scope core.hooksPath; echo rc=$?` and reply with its output. `-agent "agy acp"`, `thought_level = low`, mode `default` (the command asked, `allow_once`), free tier.

- All six variables reached the command unchanged; `command /tmp/sk-probe-hooks`, `rc=0`.
- **Implemented:** sulky's git hooks reach Antigravity's own `git commit` through the harness's environment.

## Command calls (agy 1.5.32)

Observed in sulky's own `events.jsonl` logs (74 `run_command` calls, no probe). `name: "run_command"`, `kind: execute`; `rawInput` (and `args`) is `{CommandLine, WaitMsBeforeAsync: 5000, toolSummary[, BypassSandbox]}`: the full command (multi-line kept, equal to the title), the agent's one-line description in `toolSummary`, no working directory. The completed update has `rawOutput {output, exit_code}`; `exit_code` is an integer on all 73 (0 x63, 1 x8, 2, 128) and the status stays `completed` for a non-zero one. `output` starts `Command exited with code N.` or, for a long output, `The tool's output was truncated due to being too long…` with a `file://` path to the full text. After a permission request the call goes `in_progress`, `pending`, request, `in_progress` (the real start, 4 to 13 s later), `completed` within 60 ms; a call the person did not allow ended `failed` without `rawOutput`. Not seen: a command running past `WaitMsBeforeAsync`, a `Cwd` field.

- **Implemented:** `Entry.command` (`CommandLine`), `exit_code` (`rawOutput.exit_code`), `started_ts` (the second `in_progress` frame after a `pending` one) and `ended_ts`.

## Compaction (agy 1.6.1, 2026-12-21)

`spike/m0 -agent "agy acp" -opt thought_level=low -prompts 'Reply with the single word ok.|/compact'`, free tier, model `gemini-helium` (the start model now; `gemini-4-hydrogen` is the second option).

- `available_commands_update` lists `compact` ("Compact the conversation now (summarize history to free up the context window)").
- `/compact` as prompt text runs for about 2.7 s and reports nothing of its own: no tool call, no text, no `session_info_update`; only a `usage_update` whose `used` grew (11751 → 13052, `turnUsage` 3121 input + 9540 cached read, 391 output), then `end_turn`. The context number therefore does not show the compaction.
- **Implemented:** the fold counts a person's `/compact` prompt (alone or with words after it) that ends with `end_turn` as a compaction when the turn reported none (`Session.compacted_at`), for every harness. A compaction Antigravity starts on its own stays unseen.

## Questions with choices (agy 1.6.2)

Probed 2026-12-28 with `agy acp` 1.6.2 (default model), `spike/m0`, one prompt asking for a colour, once with `-caps '{"elicitation":{"form":{}}}'` and once without.

- agy's tool is `ask_question` (tool call `kind: other`, title "Run ask_question").
- **With `clientCapabilities.elicitation.form`** it becomes `elicitation/create`:

  ```json
  {"mode":"form","toolCallId":"call_…","message":"The agent has a question.","requestedSchema":{"type":"object","properties":{
    "q1":{"type":"string","title":"Which colour should the button be?","oneOf":[{"const":"1","title":"red"},{"const":"2","title":"green"},{"const":"3","title":"blue"}]},
    "q1_other":{"type":"string","title":"Other","description":"Optional free-form answer to: Which colour should the button be?"}}}}
  ```

  Fields `q<n>` (from 1) and `q<n>_other`; the question is the field's `title`, the option `const` is its number and the label is only the `title`, so an answer must send the `const`. No option descriptions. Refused by the client (`-32601`), agy wrote the question and its numbered options as text and ended the turn (`end_turn`).
- **Without the capability** agy also writes the question with numbered options as text (`[1] red`, …) and ends the turn; the `ask_question` call stays `pending`, no update ends it.

- **Answers, probed 2026-12-29** (`spike/m0 -elicit`): `accept` with `{"q1": "1"}` completes the tool call and agy uses "red". `decline` and `cancel` also complete it; agy reads both as "User Skipped" and ends the turn with `end_turn`. **An accepted label instead of the number** (`{"q1": "green"}`) is read as skipped too, without an error: an answer must send the option's `const`.
- **A harness that dies with the question open** (SIGKILL 20 s after the prompt): after `session/resume` nothing asks again; asked, agy says the question was cancelled. An open permission request behaves the same: not asked again, the command never ran.

- **MCP servers' elicitations** (probed 2027-01-01 with agy 1.6.6, `spike/m0 -mcp echo=<mcpecho> -caps '{"elicitation":{"form":{},"url":{}}}' -opt thought_level=low`, the test server's `ask` tool). agy's MCP client announces `elicitation: {form: {}, url: {}}` but **answers every request `cancel` itself**, form and url alike; nothing reaches the ACP client. Its MCP permission request names the server: title "MCP Tool ask", `rawInput: {"Arguments":{…},"ServerName":"echo","ToolName":"ask"}`.

## Resume (agy 1.6.2)

Probed 2026-12-29 with `spike/m0 -resume`, default model: one turn ("remember the word kiwi", mode `plan`), a new process, `session/resume`, a follow-up prompt.

- **No replay:** the answer came after 1.6–1.9 s with no `session/update` before it.
- **Answer:** `{sessionId, models, modes, configOptions, _meta}`.
- **Context kept** ("kiwi"); model kept; **mode not**: back to `default` (as after `session/load`, see [Load, Resume, Lock](#load-resume-lock)).
- **Unknown id:** `-32603 Failed to read session <id>; retry, or load it with session/load`.

## Update to agy 1.6.5

Probed 2026-12-30 after `agy update` (1.6.2 → 1.6.5), default model, `spike/m0`. agy has no pin in sulky (`agy acp` from the PATH).

- **`initialize`:** the same capabilities as 1.6.2.
- **Questions:** the same form (`q1` with numbered `const`, `q1_other`, `message` "The agent has a question."); `accept` with `"1"` gives "red", `decline` reads as skipped, `end_turn`.
- **Resume:** as with 1.6.2: no replay (answer after 1.9 s), context kept.
- **agy 1.6.6** (it updated itself the same day): `make live HARNESS=antigravity` passed, and `TestAntigravityReclaimWhileOpen` (`LIVE_LONG=1`) passed with the reclaim on `session/resume`: it went through while the person's own agy had the conversation open, a prompt was answered after 3 s, and the code word from before the handoff was still known after the own agy closed.

## Checklist: `update_steps` (agy 1.6.6)

Probed 2027-01-01, default model, `spike/m0 -caps '{"plan":{}}' -approve allow_once` in a disposable git repo, one prompt: keep a checklist of three steps (create `a.txt`, `b.txt`, `c.txt`) with the todo or planning tool, then do them and tick each off. One turn, 25 s.

- **No plan update.** agy keeps the checklist with its own tool `update_steps` and sends it as an ordinary tool call, even with `clientCapabilities.plan`. Four calls, one per state, each with the whole list: a `tool_call` (`status: in_progress`) and at once a `tool_call_update` (`completed`) repeating it, no permission request:
  ```json
  {"sessionUpdate":"tool_call","toolCallId":"call_4206184999026057470","name":"update_steps","kind":"other","title":"Run update_steps","status":"in_progress",
   "args":{"steps":[…]},"rawInput":{"steps":[{"status":"in_progress","title":"Create a.txt"},{"status":"pending","title":"Create b.txt"},{"status":"pending","title":"Create c.txt"}]}}
  ```
  Statuses seen: `pending`, `in_progress`, `done`. `args` and `rawInput` are the same.
- **Implemented:** `acp.SessionUpdate.StepsEntries` reads an `update_steps` call's `rawInput.steps` as plan entries (`title` → content, `done` → `completed`, no priority); the fold makes it the session's checklist (`State.Plan`, event `session.plan`) and drops the call, so the transcript has no "Run update_steps" row (as Claude's adapter hides its task tools). Fake agent: `PLAN:<n>:agy`.

## Linux (agy 1.6.7, 2027-01-01)

Probed in a `debian:trixie-slim` container (linux/arm64, glibc 2.41, no D-Bus session bus) as a non-root user, the login done once by hand; spike program `spike/m0` built for linux/arm64 and run inside the container with `-agent "agy acp"`.

- **Install.** The same installer (`curl -fsSL https://antigravity.google/cli/install.sh | bash`) has builds for `linux_arm64` and `linux_amd64` (glibc only; it refuses musl). It reads a manifest from a Cloud Run host, downloads the tarball from `storage.googleapis.com/antigravity-public/…`, checks its sha512, puts one binary (~356 MB) at `~/.local/bin/agy` and appends a PATH line to `~/.bashrc` (`agy install`). It updates itself in the background.
- **ACP without a login.** `initialize` answers at once: `agentInfo` `Antigravity ACP Server` 1.6.7, `authMethods` `oauth-personal`, `gemini-api-key`, `agent-platform` (no `oauth-business` there, unlike the macOS notes), `agentCapabilities.auth.logout`.
- **Login, headless.** `agy acp --login` prints "Open this link in a browser to log in with Google:" and a Google OAuth link whose redirect is the fixed page `https://antigravity.google/oauth-callback`, then waits for "the authorization code, or the full URL of the page you land on". No local port, no device code: the link opens on any machine and the code goes back by hand, so it works over `ssh -t`. It answers "Logged in as <account>." and exits 0. `agy login` is a second flow with another OAuth client (`--no-browser`, `--status`); after `agy acp --login`, `agy login --status` says "Signed in as … (Google OAuth)", so both read the same store.
- **Where the login lives.** Without a D-Bus session bus (and in a container) agy logs "Using file-based token storage" and writes `~/.gemini/antigravity-cli/antigravity-oauth-token` (0600), plus `cache/acp-auth-state.json` and `cache/onboarding.json`. With a session bus it uses the keyring through Secret Service instead (`KeyringTokenStorage`), and `AGY_CLI_FORCE_FILE_TOKEN_STORAGE` forces the file.
- **A turn.** A one-word prompt (`thought_level = low`) ended with `end_turn` after 1.6 s; default model `gemini-helium` (options `gemini-helium`, `gemini-4-hydrogen`), modes `default`, `accept-edits`, `plan`, `usage_update` with `turnUsage` in `_meta.antigravity`, tier `free-tier`.
- **Limits.** `agy usage --json` gives the same JSON as on macOS (`Gemini Models`, weekly). Without a login it prints "Error: Please sign in to view account usage…" (not JSON) and exits 1.

**Implemented:** the built-in harness lists `file:~/.gemini/antigravity-cli/antigravity-oauth-token` after `keychain:gemini` in `login`, and `login_command = ["agy", "acp", "--login"]`, so the app's Settings › Harnesses offers "Log in on <host>" for Antigravity too. On a Linux desktop whose keyring holds the login, `sulky doctor` may name it missing (the check is a warning only).
