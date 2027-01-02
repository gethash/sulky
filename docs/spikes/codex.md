# Codex over ACP

Tested with `@agentclientprotocol/codex-acp@2.13.0` via `npx` (sulky pins 2.18.0 since 2026-12-30: see [Update to 2.18.0](#update-to-codex-acp-2180)), ChatGPT-Plus authentication in `~/.codex/auth.json` (no `codex` CLI in PATH; the adapter includes everything), Spike program `spike/m0` with `-agent "npx -y @agentclientprotocol/codex-acp@2.13.0"`, model `gpt-6.1-terra`, mini-prompts in a disposable repo under `/tmp/sk-probe`.

## Initialization and Session

- `agentInfo`: `@agentclientprotocol/codex-acp`, title “Codex“, version 2.13.0. `loadSession: true`, images and embedded context in the prompt, MCP via stdio and http (not sse), including `sessionCapabilities` (resume, list, close, fork, …).
- After `initialize`, two notifications are sent without confirmation: `_auth/status_update` and `auth/status_update` (account, plan). sulky ignores unknown notifications.
- `session/new` returns `configOptions` with `model` (values without effort, e.g. `gpt-6.1-terra`), `mode`, and `collaboration_mode` (`default` | `plan`). Effort levels are only available in the older list `models.availableModels` (`gpt-6.1-terra[low]` …); the adapter rejects `set_config_option` with `model = gpt-6.1-terra[low]` with error code −32602.
- The startup model comes from `~/.codex/config.toml`. A model specified there that does not work with a ChatGPT account ends not as an error, but as text with `stopReason: end_turn` and `session_info_update._meta.codex.threadStatus.type = "systemError"` (order and implications: see "Model error" section below).
- The adapter runs in the `cwd` from `session/new` (the spike program ran in the sulky repo, the file was created at `/tmp/sk-probe`). sulky therefore starts it like the Claude adapter in `sessions/<id>/` (`process_dir = "session"`).

## Modes and Permissions

| Mode | Name | Command in Workspace | Edit file |
|---|---|---|---|
| `read-only` | Read-only | queries | queries |
| `workspace-write` | Workspace access | runs without permission request | – (not verified) |
| `agent` (Start) | Auto review | runs without confirmation | – |
| `agent-full-access` | Full access | – | – |

- Permission requests: `session/request_permission` with `kind` `execute` or `edit`; options `allow_once` ("Yes, proceed"), `allow_always` (`accept_execpolicy_amendment` or `allow_for_session`), `reject_once` (`cancel`). The selection based on `kind` matches.
- For `approvals = "ask"` sulky uses `ask_mode = "read-only"` (the only mode in `ask_modes`). The agent can then neither write without approval; writing requires an approval.

## Turns, Usage, Loading

- Tools: `tool_call` with `kind = execute` (title = Command) and `kind = edit` ("Editing files"), together with `tool_call_update` with `terminal_exit`.
- `usage_update` with `used`/`size` (Context 475000), no costs. The response to `session/prompt` includes `usage = {inputTokens, outputTokens, cachedReadTokens, cachedWriteTokens, thoughtTokens, totalTokens}` and `_meta.quota`, i.e., the same fields as in Claude; sulky handles them per turn. `thoughtTokens` is inside `outputTokens` (codex-acp 2.13.0: 24620 + 92032 + 0 + 1154 = 117806 = `totalTokens`, `thoughtTokens` 189); sulky records `thought_tokens` as reported and leaves the output as it is.
- `session_info_update` with `title` and `_meta.codex.threadStatus` (`active`, `idle`, `systemError`)
- `session/load` plays back the run (Prompt, Responses, Tools) prior to the response, similar to the Claude adapter. Afterward, the model from `~/.codex/config.toml` is restored, not the one from the session; sulky resets the model and mode upon reclaim anyway.

## Sulky integration

- Built-in Harness `codex`: `npx -y @agentclientprotocol/codex-acp@2.18.0` (2.13.0 until 2026-12-30), `auth = "subscription"` (ChatGPT), `key_env = "OPENAI_API_KEY"` for `auth = "api_key"`, `ask_mode = "read-only"`, `resume = "cd {cwd} && codex resume --disable daemon_auto_start {id}"` (see "Handoff and Locking"), authentication file `file:~/.codex/auth.json`, `process_dir = "session"`. `sulky harness update codex` releases the attachment as in the case of Claude.
- For subscription sessions, `harness.BuildEnv` now also removes the `key_env` of the Harness from the environment (here `OPENAI_API_KEY`), not just `ANTHROPIC_*`.
- Codex did not send plan limits over ACP in this probe. sulky now queries the app-server for them. At the time of this observation, edits in `workspace-write` and MCP tools under `read-only` had not been tested. See the later per-mode probes below.

## Forks, modes, plans and references (codex-acp 2.13.0)

`codex-acp@2.13.0`, model `gpt-6.1-terra` (the default model `gpt-5.5` from `~/.codex/config.toml` does not work with the ChatGPT account: response as text, see above), disposable repo `/tmp/sk-spike-d`, worktree `spike/m0` with the new switches (see `claude-code.md`).

**Fork.** As with the Claude adapter: `sessionCapabilities.fork` and `.options`, together with `clientCapabilities.session.cursors`, enable `cursor_update`:

```json
{"sessionUpdate":"cursor_update","cursorId":"before:01a24c6d-a44f-…","capabilities":{"fork":{}},
 "anchor":{"type":"agent_message","messageId":"msg_00a4…","position":"after"}}
```

`cursorId` is `before:<turnId>` (Codex-Turn, not message). `session/fork {sessionId, cwd, mcpServers, cursorId, configOptions: [{configId: "model", value: "gpt-6.1-terra"}]}` → after 71 ms `{sessionId, modes, configOptions}`; the fork knew only "one". Internally `thread/fork` with `lastTurnId` = turn before the cursor. A cursor before the first turn or at an ongoing turn is −32602. No replay after the fork. `_session/rewind` exists only for JetBrains AIR. After the model switch, the options `reasoning_effort` and `fast-mode` appeared in the fork.

**Modes.** Two axes, both as `configOptions` (and `modes` for the first):

- `mode`: `read-only` "Read-only" ("Requires approval to edit files and access the internet."), `workspace-write` "Workspace access" ("Edit workspace files; ask before writing outside the workspace or accessing the network."), `agent` "Auto review" (Start; "Only ask for actions detected as potentially unsafe"), `agent-full-access` "Full access"
- `collaboration_mode` (category `collaboration_mode`): `default`, `plan`. The slash-command `/plan` (“Turn plan mode on.“) is available.

**Plan.** With `collaboration_mode = plan` (and `mode = read-only`) Codex streams the plan as Markdown, each update including the entire previous text:

```json
{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"01a24c73-c1c3-…","content":"# Rename `tax.ts`\n\n1. Rename `tax.ts` to `taxes.ts`.\n2. Check …"}}
```

At turn end, the adapter queries `session/request_permission` with `toolCall {toolCallId: "plan-review:<planId>", kind: "switch_mode", title: "Implement this plan?", rawInput: {plan}}` and offers the options `implement_plan` (allow_once) and `revise_plan` (reject_once). `revise_plan` → `rawOutput "User kept the session in plan mode."`, `end_turn`. `implement_plan` sets `collaboration_mode` to `default` and sends itself during the same turn the prompt "Implement the approved plan." (using the configured `mode`, thus under `read-only` with appropriate permissions). Without `clientCapabilities.plan`, the plan does not appear as an update. The tool `update_plan` (structured list) would return `plan_update` `items` with `planId "codex-structured-plan"`, but lacks the ability to access the previous `plan` (as per source text, not observed in live execution).

**Line range as reference.** `resource_link` is converted to text `[@<name>](<uri>)`, name and fragment remain unchanged. With `#L15-L24` and `tax.ts:15-24`, the Codex reads the file via `exec_command` (type `read`) and responded with lines 15–24.

**Permissions granted under `read-only`.** The replacement in `notes.txt` was performed by Codex via shell: `kind: "execute"`, `rawInput {command: "printf 'OK\\n' > notes.txt", cwd}`. Options `allow_once` ("Yes, proceed"), `accept_execpolicy_amendment` (`allow_always`, "... don't ask again for commands that start with ..."), and `cancel` (reject_once) were provided. An `edit` call ("Editing files", `allow_for_session`) did not occur this time; a rule matching only after `kind = edit` would have failed to capture this change.

## Subagents (codex-acp 2.13.0)

`codex-acp@2.13.0`, ChatGPT login, model `gpt-6.1-terra`, disposable directory `/tmp/sk-subprobe`, a run with a subagent and one that starts with A, the B. Codex has subagents; according to the source code, the tools are `spawnAgent`, `wait`, `sendInput`, `sendMessage`, `followupTask`, `resumeAgent`, `closeAgent`, `interruptAgent`, and `listAgents`.

- **Without capability:** The start is a `tool_call` of type `other`, titled "Start subagent <Name>", with `rawInput {agentThreadId, agentPath: "/root/count_txt", activityKind: "started"}`, and immediately `completed`. The main agent waits with a "wait" invocation (`rawInput {senderThreadId, receiverThreadIds, agentsStates, model, reasoningEffort, status}`). Completion occurs as a separate tool call `subagent-completed-<id>`, titled "Complete subagent <Name>", with `activityKind: "completed"`. Additional types: `interacted`, `interrupted`. Tool calls, messages, and subagent instructions do not arrive.
- **With `clientCapabilities.subagents: {}`:** the same RFD format as the Claude adapter (`claude-code.md`). `subagent_update` with child session `<parent-session>:subagent:<threadId>`, `title` (name from `agentPath`, here "A" and "B"), `cwd`, `state` transitioning from `running` to `idle` with `stopReason: "end_turn"`, `capabilities.cancel` (set to `null` at end). `session_message` from parent to child (here without `content`: the task was missing) and from child back with the report. On the child session: `tool_call`s (`exec_command`), `agent_message_chunk`, `config_option_update` (`model`, `reasoning_effort`) and **a single `usage_update` per child** (`used`/`size`, context, without cost).
- Nesting works: A starts B, and B is announced on the session of A.
- Token: `usage` of the response for `session/prompt` and `_meta.quota.model_usage` were equal in size (47862), suggesting they likely only count the main thread.
- The start immediately returns, while the subagent runs in parallel. Testing was performed only with a main agent that waits for it using `wait`; thus, everything occurred within the same turn. A subagent that outlasts the turn is not considered tested.

## Samples: MCP Permission Requests (codex-acp 2.13.0)

`codex-acp@2.13.0` via `npx`, ChatGPT login, model `gpt-6.1-terra`, mode `read-only` (sulky `ask_mode`), disposable repo `/tmp/sk-probe-d` (removed), `mcpecho` as stdio MCP server `echo` (`spike/m0 -mcp echo=<path>`), task “Call the whoami tool of the MCP server named echo once …“.

Under `read-only`, Codex queries the MCP tool beforehand. **The request itself does not name the tool**, but the `tool_call` prior to it with the same ID does:

```json
← {"method":"session/update","params":{"sessionId":"01a255a1-…","update":{"sessionUpdate":"tool_call",
    "toolCallId":"exec-685a957b-40f4-4cad-8b4d-5a8004dc8408","kind":"execute","title":"echo: whoami","status":"in_progress",
    "rawInput":{"server":"echo","tool":"whoami","arguments":{}},"_meta":{"is_mcp_tool_call":true}}}}
← {"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"01a255a1-…",
    "toolCall":{"toolCallId":"exec-685a957b-40f4-4cad-8b4d-5a8004dc8408","kind":"execute","status":"pending"},
    "_meta":{"is_mcp_tool_approval":true},
    "options":[{"optionId":"allow_once","name":"Allow","kind":"allow_once"},
      {"optionId":"allow_session","name":"Allow for this session","kind":"allow_always"},
      {"optionId":"allow_always","name":"Always allow","kind":"allow_always"},
      {"optionId":"cancel","name":"Cancel","kind":"reject_once"}]}}
→ {"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"allow_once"}}}
← tool_call_update in_progress, then completed with rawOutput {"result":{"content":[{"type":"text","text":"MCP-MARKER-PLUM"}],…},"error":null}
```

- In the `toolCall` of the request, the fields `title`, `name`, `rawInput`, and `_meta` are missing; the type is `execute`, as with a shell command. The only indicator is `_meta.is_mcp_tool_approval` at the parameter level (not within the `toolCall`).
- The server and the tool are referenced by the previous `tool_call` (same `toolCallId`, `rawInput {server, tool, arguments}`, title "<Server>: <Tool>", `_meta.is_mcp_tool_call`). It occurred before the request; between the two, only a `session_info_update` was present (`threadStatus.activeFlags: ["waitingOnApproval"]`).
- Two `allow_always` options (Session and forever); `acp.PickOption` takes the first one, sulky automatically defaults to `allow_once` anyway.
- Unchecked: whether Codex also queries under `workspace-write` or `agent` prior to MCP tools. Superseded by [MCP Permission Requests per Mode](#mcp-permission-requests-per-mode-codex-acp-2130) below.

**Sulky Run Instructions:**

- Tool rules can apply in Codex, but not solely from the request itself. The folding must augment the `toolCall` of a permission request from a previous `tool_call` with the same `toolCallId` (title, `rawInput`, `_meta`) before invoking `PolicyInputFrom`; without this, both the title and details of the permission request remain empty in the inbox.
- The tool name is constructed by sulky from `rawInput.server` and `rawInput.tool` when `_meta.is_mcp_tool_call` is set, and the built-in harness `codex` receives a `mcp_tool_name` in the same format (e.g. `{server}.{tool}`, normalized identically on both sides). The note "Codex names no tool" in `config.Harness.MCPToolName` and the open points mentioned in `AGENTS.md` would thus be resolved.
- A rule matching only on `kind = execute` also applies to MCP tools in Codex; those who mean shell commands need `command`.

## MCP tool duration (codex-acp 2.13.0, Codex 0.172.0)

`codex-acp@2.13.0` (Codex 0.172.0), ChatGPT login, Model `gpt-6.1-terra`, Mode `read-only` (with `allow_once` response), `spike/m0 -mcp sleep=<path>` with a disposable stdio server, whose only tool is `sleep {seconds}` which responds after N seconds (none of this content in the repo). Question: how long may a single `tools/call` block (for the planned MCP tool `wait`).

- **Limit 300 s.** 30, 90, and 150 s returned. 330 s and 620 s terminate after exactly 300 s (Turn 5 min 7 s): `tool_call_update` `status: failed` with the text

  ```
  tool call error: tool call failed for `sleep/sleep`
  Caused by:
      timed out awaiting tools/call after 300s
  ```

  The model treats this error as a result of the call; the turn ends normally with `end_turn` (`threadStatus` becomes `idle`). The server continues running and responds with empty results. The documentation specifies 60 s as the default for `tool_timeout_sec`; observations show 300 s.
- **Progress notifications do not extend deadlines.** The `tools/call` includes `_meta {"progressToken": 1, "callId", "x-codex-turn-metadata" …}`; a server sending `notifications/progress` every 10 seconds still completed after 300 s in the case of `sleep 330`.
- **The stream does not remain silent, but not due to the tool.** During invocation, the model generates intermediate text on its own ("The sleep call is still running." …), typically every 20 to 50 seconds (longest gap across runs: 23 s). This keeps `stalled_after` at bay, but is model behavior and incurs token costs. The invocation itself generates a `tool_call` (`kind: execute`, `rawInput {server, tool, arguments}`) and an `in_progress` update—otherwise nothing.
- **Screwdriver.** The Codex knows of every MCP server `tool_timeout_sec`. The adapter writes server configurations from `session/new` without this field into the session configuration, so `session/new` cannot set it. This can be achieved via `CODEX_CONFIG` (JSON, mixed with the session configuration): `{"mcp_servers": {"sleep": {"command": "…", "args": […], "env": {…}, "tool_timeout_sec": 700}}}` allowed `sleep 330` to run through (`DONE after 330s`, Turn 5 min 38 s). **Side effect:** If the Codex configuration contains a server with the same name, the adapter will skip starting it from `session/new` (`DISABLE_MCP_CONFIG_FILTERING=true` disables this behavior), and reports a failed `tool_call` `mcp_startup.<server>.<uuid>`, with title `mcp__<server>__startup`. Thus, sulky should pass the server to Codex only via `CODEX_CONFIG` (environment of the shim, per session, via `harness.BuildEnv` through `Harness.Env`/`extra`), and not via `session/new`, and should suppress this error message.
- **Run limits for sulky:** Without intervention, 300 seconds is the hard cap for `wait` in Codex; a cap of 270 seconds (or less) remains below it, and the planner will re-call `wait`. The message `timed out awaiting tools/call after 300s` indicates that the cap was too high.
- **Implemented:** The built-in harness `codex` has `mcp_config_env = "CODEX_CONFIG"` and `wait_max = 480`. Sulkys' own server only accesses `CODEX_CONFIG` (in `Supervisor.launch`, i.e., at startup, reclaim, and fork prior to `session/new`), with `tool_timeout_sec` set to Cap + 120 = 600, combined with a `CODEX_CONFIG` from `[harness.codex] env`; project servers remain in `session/new`. `DISABLE_MCP_CONFIG_FILTERING` is not set by sulky: sulky's server is no longer in `session/new`, so the filter does not apply to it, and for project servers, the variable would differ between two servers with the same name. The message `mcp_startup.<server>.<uuid>` is logged as an info (`acp.SessionUpdate.MCPStartup`), not as a failed tool. Test with sulky itself (`codex-acp@2.13.0`, `gpt-6.1-terra`, mode `agent`): `session/new` with `"mcpServers": []`, no `mcp_startup` invocation in the log; a planner launched a workspace with the fake agent (`HANG`) and called `wait {"timeout_s": 330}`: response after 334 seconds with "Nothing changed within 5m30s", status `completed`, turn ended with `end_turn`. In `agent` mode, Codex inserts its own `tool_call` "Guardian Review" (`guardian_assessment:<uuid>`) before every MCP tool call, without triggering an ACP grant request.

## Model errors (codex-acp 2.13.0)

`codex-acp@2.13.0`, ChatGPT-Plus-Anmeldung, in `~/.codex/config.toml` `model = "gpt-5.5"` (this account is not usable), `spike/m0` in a disposable repo, once without a prompt, once with “hi“. The prompt incurs no cost: Codex rejects it before the model processes it.

- **The model list still lists the model.** `configOptions.model` has `currentValue: "gpt-5.5"` and lists `gpt-5.5` as the first value, before `gpt-6.2-sol`, `gpt-6.2-astra`, `gpt-6.1-terra`, and so on. The older list `models.availableModels` does not include it (`currentModelId` is still `gpt-5.5[high]`). The adapter appears to present the model from the configuration to the list, regardless of whether the account can use it; only `availableModels` indicates what the account actually can access.
- **Frame order** according to `session/prompt`:
  1. `agent_message_chunk` "Warning: Model metadata for `gpt-5.5` not found. Defaulting to fallback metadata; …"
  2. `available_commands_update`
  3. `session_info_update` with `_meta.codex.threadStatus {type: "active", activeFlags: []}`
  4. `session_info_update` with `_meta.codex.threadStatus {type: "systemError"}`
  5. `agent_message_chunk` "The 'gpt-5.5' model is not supported when using Codex with a ChatGPT account."
  6. Response `{stopReason: "end_turn", usage: null, _meta.quota {token_count: null, model_usage: []}}`

  Then there was no `idle`.
- **Implemented:** `acp.SessionUpdate.SystemError` reads the status. If it occurs while the prompt is open, the turn ends with a response in the `error` state (or `rate_limited` if the text is due to a limit), with the last line of the message as `LastError`; if it occurs after the response, it applies to the just-completed turn. The next prompt clears it. Fake-Agent: keyword `SYSERR`.
- **Implemented (Fallback model):** sulky reads `models.availableModels` (`acp.UsableModels`), without effort overhead. If the start model is not present in the list, sulky defaults to the first available model listed that also provides the model option at startup, during Reclaim, and before the first Prompt, and issues a warning ("the agent's default model 'gpt-5.5' is not available to this account – using gpt-6.2-sol"). An unusable project model is likewise replaced. The model menu now displays only usable models, while the current value remains visible. If the list does not include any value for the model option (other IDs), no change occurs. Claude does not send the list. Fake Agent: `FAKE_CONFIG_MODEL`.
- **Fork (Probe):** The response to `session/fork` contains only `sessionId`, `modes`, and `configOptions`, not `models`. Without `configOptions` in the request, the fork restarts on the model from `~/.codex/config.toml`, even if the source was running on a different instance. A fork is only created after a turn ("no rollout found for thread id …"), but rejecting a prompt on `gpt-5.5` is sufficient and incurs no cost. sulky therefore writes the list of source models into the `forked` entry of the new log (`usable`) and uses them for the menu and fallback model.
- **No effort option until the model is usable (2026-12-15, codex-acp 2.13.0).** Observed in a real session log, not probed on purpose: with the unusable default model `gpt-5.5` in effect, the `session/new` answer lists `configOptions` `model`, `mode` and `collaboration_mode` but no `reasoning_effort`. After `session/set_config_option model=gpt-6.3-astra`, the `config_option_update` and the result list `reasoning_effort` (category `thought_level`, current `high`). **Implemented:** `Supervisor.configure` defers an option whose category the first list lacks while a model change is still to come, and applies it against the list the model change answered with (`acp.SetConfigOptionResult`); it warns "agent offers no effort option" only if the option is still missing then. Fake agent: `FAKE_EFFORT_AFTER_MODEL`.

## Handoff and locking (codex-acp 2.13.0, Codex 0.172.0)

Trigger: a real handoff with `codex resume <id>` followed by a reclaim from sulky. Tested with `codex-acp@2.13.0`, the included Codex binary 0.172.0 from the npx cache, model `gpt-6.1-terra`, disposable directory `/tmp/sk-codex-lock`, workspace `spike/m0`.

- **`codex` is not in the PATH.** The adapter depends on `@openai/codex` and launches its binary as `codex app-server` (stdio). `npx` only places it in its cache (`~/.npm/_npx/<hash>/node_modules/@openai/codex-darwin-arm64/vendor/…/bin/codex`), never in the PATH. The command therefore requires a separate installation (`brew install codex` or `npm i -g @openai/codex`).
- **Thread-specific write lock.** The client holding a session keeps `~/.codex/thread-writer-locks/<id>.lock` open (`lsof`). A second client attempting `session/load` will receive error code −32600 `"Invalid request: This Codex session is in use by another Codex client (the Codex app, the CLI or an IDE extension). …"` with `data {"reason": "thread_active_writer", "threadId": "<id>"}`. When the adapter terminates, the lock file is removed.
- The command line starts a background service. With the `daemon_auto_start` feature (stable, enabled), `codex resume` operates through a shared service `~/.codex/packages/app-server-daemon/releases/<version>/bin/codex app-server --listen unix:// --managed-daemon` (parent process 1), along with `codex app-server daemon pid-update-loop`. This service maintains the lock even after the command line has terminated, and the reclaim fails with `thread_active_writer`. `codex app-server daemon stop` terminates it, but also all other sessions it was holding. The service updates itself automatically (`auto-update-version`): During the probe, version 0.175.0 was already running instead of 0.172.0, and the old service along with its lock had disappeared.
- **Without Service:** `codex resume --disable daemon_auto_start <id>` in a pseudo-terminal does not start a service. The lock holds the command line itself. After Ctrl-C, the lock file is gone, and `session/load` via the adapter succeeds immediately (`session/load ok`), followed by a turn with `end_turn`. An active service is not used during this process.
- **Implemented:** `resume = "cd {cwd} && codex resume --disable daemon_auto_start {id}"`, `resume_install = "brew install codex"` (warning on handoff and in `sulky doctor` if `codex` is missing), `in_use_reason = "thread_active_writer"` and `in_use_fix = "codex app-server daemon stop"`: A reclaim that fails reports `session_in_use` with this command instead of the raw error. sulky never terminates the service itself. Fake Agent: `FAKE_LOAD_BUSY_FILE`.

## Usage and rate limits (codex-acp 2.13.0)

- **Seen live (2026-12-15, ChatGPT Plus, five-hour window used up):** the frames arrived in this order:
  1. a subagent's `subagent_update` with `state.error` (the text in `message`)
  2. `session_info_update` with `threadStatus.type` `systemError`
  3. the text as an `agent_message_chunk`
  4. the child's `session_message` "Agent errored: …"
  5. the answer to `session/prompt`, `{"code":-32603,"message":"Internal error","data":{"message":"You’ve hit your usage limit. … try again at 4:15 PM.","codexErrorInfo":"usageLimitExceeded"}}`

  The top-level message says only "Internal error". The reset time is local time-of-day in free text only. The app-server's five-hour window gave the exact time (`resetsAt`, status `rejected`).
- **From the source (`dist/index.js`, `createErrorEvent`):** only `usageLimitExceeded` becomes an error answer, with `data = {message: additionalDetails ?? message, codexErrorInfo, additionalDetails}`.
  - Every other final error of the current turn arrives only as text, then `systemError` and `end_turn`: `rateLimitExceeded`, `serverOverloaded`, `contextWindowExceeded`, `{responseStreamDisconnected: {httpStatusCode: 429}}`, ….
  - An error it will retry, or one of another turn, comes as `session_info_update` `_meta.codex.error = {message, codexErrorInfo, additionalDetails, turnId, willRetry}`.
  - `codexErrorInfo` is a string or an object with one key. The adapter counts `usageLimitExceeded` as `quota_exhausted`, and `rateLimitExceeded` or HTTP 429 as `rate_limited`.
- **Implemented:**
  - `acp.Error.Detail` takes the reason from `data.message`, and `acp.Error.IsLimit` reads `codexErrorInfo` (`acp.CodexLimit`).
  - A `_meta.codex.error` that is a limit, reported during the open turn, makes a turn that then fails with `systemError` rate limited, whatever its text says.
  - With no time in the error, the session takes the end of the used-up window from the app-server (`store.FillLimitResets`, after `daemon.limitsLoop` asked).
  - Fake agent: `RATELIMIT:codex`, `SYSERR:limit`.

## Plan limits via the App Server (codex-acp 2.13.0, Codex 0.172.0)

`codex-acp@2.13.0` with `@openai/codex` 0.172.0 (bundled with the adapter), ChatGPT-Plus sign-in; alongside `codex-cli` 0.175.0 from Homebrew.

- **No plan limits are available via ACP.** The adapter calls `account/rateLimits/read` on its App Server itself, but only for its Slash Command `/status` ("Display session configuration and token usage."). The response is a `agent_message_chunk` in Markdown (`**Limits:** …`) within its own turn. The notification `account/rateLimits/updated` from its App Server is processed by it (`handleRateLimitsUpdated`), but it is not forwarded further.
- **The App Server answers the question itself.** `codex app-server` communicates via JSON-RPC over stdio (Protocol v2, marked as `[experimental]`; schema generated with `codex app-server generate-json-schema --out <dir>`). Flow: `initialize` (`clientInfo {name, version}`), response `{userAgent, codexHome, platformFamily, platformOs}`, then `initialized`, then `account/rateLimits/read` with no parameters. Intermediate notifications occur (`remoteControl/status/changed`, `account/updated`). No model call, no tokens.
- **Response:**

  ```json
  {"ordinaryUsageAllowed": true,
   "rateLimits": {"limitId": "codex", "limitName": null,
     "primary":   {"usedPercent": 8, "windowDurationMins": 300,   "resetsAt": 1796865063},
     "secondary": {"usedPercent": 2, "windowDurationMins": 10080, "resetsAt": 1797106686},
     "credits": {"hasCredits": false, "unlimited": false, "balance": "0"},
     "individualLimit": null, "spendControlReached": false, "planType": "plus", "rateLimitReachedType": null},
   "rateLimitsByLimitId": {"codex": {…same fields…}},
   "rateLimitResetCredits": {"availableCount": 2, "credits": […]}}
  ```

  `rateLimitReachedType` is `rate_limit_reached`, `workspace_owner_credits_depleted`, etc., whenever a limit applies. The same numbers are available as `token_count.rate_limits` (snake_case, `window_minutes`) in the rollout files under `~/.codex/sessions/`.
- **No local installation required.** `codex-acp cli <args>` launches the bundled binary; `npx -y @agentclientprotocol/codex-acp@2.13.0 cli app-server` runs with only `HOME`, `PATH`, and `USER` in the environment: `initialize` completes in 1.15 s, limits are reached in 1.66 s, `codexHome` = `~/.codex` (same authentication as the sessions). The server ends when stdin closes; no processes remain afterward.
- **Implemented:** The built-in harness `codex` has `limits_args = ["cli", "app-server"]`. The daemon (`daemon.limitsLoop`, `harness.ReadCodexLimits`) checks every turn of such a harness (bundled every 20 seconds), every 5 minutes, as long as any of its sessions remains open, and when `account.usage` detects that its windows are older than 10 minutes; only for `auth = "subscription"`. `primary`/`secondary` are set to `five_hour` (300 minutes) and `seven_day` (10080 minutes), `utilization = usedPercent / 100`, `status` is `rejected` at 100% (reports a reached limit to Codex without a window at 100% that is fully occupied), otherwise `allowed`. The lines in `plan_window` do not carry any session. A failed query retains the previous state. Fake Agent: `fakeagent cli app-server` with `FAKE_CODEX_LIMITS`.
- **Model-specific Limits (implemented):** The primary limit (`rateLimits`) is defined with `limit = ""` in `plan_window`; each entry in `rateLimitsByLimitId`, whose ID does not correspond to the primary limit, becomes a separate limit (`limit` = `limitId`, `limit_name` = `limitName`, otherwise the ID) with the same window rules. An account that reports more than `codex` is not visible in live systems; the form is omitted from the schema. A limit that disappears from the response also disappears in sulky. Fake Agent: `FAKE_CODEX_LIMITS_BY_ID`.

## MCP Permission Requests per Mode (codex-acp 2.13.0)

With `mcpecho` as server `echo`: Under `read-only` and `workspace-write`, Codex queries before the MCP invocation (first a `tool_call` "echo: whoami" with `rawInput{server,tool,arguments}`, then a bare grant with `kind: execute` without a title, as in "Samples: MCP Permission Requests"). Under `agent` (default, "Auto review"), it does not query: instead, a separate reviewer runs as a `tool_call` `guardian_assessment:<id>` with `kind: "think"`, title "Guardian Review", `rawInput.action{type: "mcpToolCall", server, toolName}`, and ends `completed` with "Status: Approved … Risk: low …" and `rawOutput.decisionSource: "agent"`. Under sulky’s Auto-Stop, MCP tools run—including sulky’s' own—thus without human involvement. `ask_mode = "read-only"` remains correct.

**Implemented:** sulky does not treat the review as a step, but as a decision (`acp.SessionUpdate.GuardianReview`): the server and tool extract the action from `rawInput.action` of the first frame, while the end point is derived from `completed`/`failed`; "Status: Denied" (or `rejected`, `declined`, `blocked`), also present in `rawOutput.decision`/`status`, is considered rejected. "Risk: <level>" is carried over. In the transcript: `decision` with `decided_by: "reviewer"` and the risk level as `rule`; this does not constitute a permission request from sulky. A rejected review had not yet been observed in live operations.

## Live tests (codex-acp 2.13.0, `make live HARNESS=codex`, `internal/live/codex_test.go`)

- **MCP under `read-only`:** Codex requested prior to sulky’s `pr_status`; the grant referred to the tool, the invocation came as sulky’s (`TestCodexMCPAsks`).
- **Reviewer under `agent`:** No permission request; sulky displayed the review as a decision "allow_once: sulky: pr_status", with risk "low" (`TestCodexGuardianReview`). The form from the Spike is therefore correct.
- **Shell output:** The adapter no longer sends it to `_meta.terminal_output`, but to the final `tool_call_update` as `_meta.terminal_output_delta` (`{data, terminal_id}`), alongside `terminal_exit`; the `tool_call` itself carries `content: [{type: "terminal", terminalId}]` and `name: "exec_command"`. sulky reads both fields (`attention.ToolOutput`, `TestCodexTerminalOutput`). `echo` ran under `read-only` without permission request.
- **Command, working directory and exit code per call** (282 `exec_command` calls in sulky's own logs, 2.13.0 and 2.16.0, no probe). The opening `tool_call` (`in_progress`) carries `rawInput {command, cwd}` and `_meta.terminal_info`; `cwd` is where the command ran (the session's in 279 calls). `rawInput.command` is the command as written, or `/bin/zsh -lc "<script>"` (26 calls, only `-lc` seen) whose `title` holds the script, quoted differently where it contains quotes. The final update has `_meta.terminal_exit {exit_code, signal, terminal_id}` on every call: `completed` exactly when `exit_code` is 0, `failed` otherwise (1, 4, 128, 134, and `-1` when the process could not start, with the reason in `terminal_output_delta`). `signal` was always `null`. MCP calls are `kind: execute` too (no `name`, `rawInput {server, tool, arguments}`, `_meta.is_mcp_tool_call`) and no command. With a permission request the `tool_call` is logged first and the request 3 ms later, so a duration from the first frame includes the wait (2.13.0, one sample). **Implemented:** `Entry.command` (a shell wrapper taken off, argv arrays too), `cwd`, `exit_code`, `started_ts` (moved to the request's answer) and `ended_ts`. Policies read the command through the same reader (`acp.CommandOf`, also behind the Guardian Review): a deny or ask rule matches the script inside the wrapper or the command as written, an allow rule only the script, and the chained-command check looks at the script (`TestPolicyCodexWrappedCommand`). A probe with 2.18.0 (2027-01-01, `read-only`, `touch b.txt`) showed the `session/request_permission` carrying `rawInput.command` wrapped as `/bin/zsh -lc 'touch b.txt'` (single quotes), the same as its `tool_call`; `git status` ran in the sandbox without a request. Before the shared reader an anchored deny rule such as `^touch` missed that form. Not seen, needs a live probe: a cancelled `sleep 60` (`signal`, exit code), the approval order in 2.16.0, and an argv array in a permission request.
- **Own `CODEX_CONFIG` with a server `sulky`:** sulky overrides it and warns upon startup (`TestCodexOwnConfigSulky`).

## Environment of the shell tool (codex-acp 2.13.0)

Probe: `spike/m0` with `SULKY_PROBE`, `SULKY_SESSION_ID`, `SULKY_TURN_FILE` and `GIT_CONFIG_COUNT=1`, `GIT_CONFIG_KEY_0=core.hooksPath`, `GIT_CONFIG_VALUE_0=/tmp/sk-probe-hooks` in the adapter's environment, disposable repo `/tmp/sk-probe-env`, one prompt: run `env | grep -E "^(SULKY_|GIT_CONFIG_)" | sort; git config --show-scope core.hooksPath; echo rc=$?` and reply with its output. Model `gpt-6-luna` (`-model`), mode `agent` (its start), `~/.codex/config.toml` without a `shell_environment_policy`.

- The `exec_command` output (`terminal_output_delta`) held all six variables, `GIT_CONFIG_KEY_0` included, and `command /tmp/sk-probe-hooks`, `rc=0`: the default `shell_environment_policy` dropped none of them, although the name `GIT_CONFIG_KEY_0` contains `KEY`.
- Not probed: a person's own `shell_environment_policy` (`inherit = "core"`, `include_only`, an `exclude` such as `*KEY*`). One that drops every `GIT_CONFIG_*` only costs the trailers; one that drops `GIT_CONFIG_KEY_<n>` but keeps `GIT_CONFIG_COUNT` makes every git command fail (`error: missing config key GIT_CONFIG_KEY_0`). sulky does not override the policy (it would have to go through `CODEX_CONFIG`, which changes nothing in `~/.codex`, but its merge with the person's `set` table is untested).
- **Implemented:** no Codex-specific setting; the hooks come through the harness's environment like for the others.

## Thoughts and reviewed commands in the transcript (codex-acp 2.13.0)

Observed in sulky's own `events.jsonl` logs of real sessions (no probe of its own; issue #2):

- **A thought opens with blank lines.** The first `agent_thought_chunk` of a thought is `{"type":"text","text":"\n\n"}`, the next (`"**Starting check**"`) carries the same `messageId`. **Implemented:** the transcript's thought entry starts at the first chunk with real text (an entry of blank lines only waits for it) and holds back trailing whitespace until more text follows, so its text reads `**Starting check**`; chunks are still joined by `messageId`. Test `TestThoughtTrimmed` (`internal/attention`).
- **Guardian Review of a shell command.** Under `agent` mode the reviewer also reviews commands: `rawInput.action` is `{"type":"command","source":"unifiedExec","command":"/bin/zsh -lc \"docker compose …\""}`, and `rawInput.targetItemId` names the exec call reviewed. **Implemented:** `acp.SessionUpdate.GuardianReview` reads `action.command` (a string, or an argv array) and takes off the shell around it (`acp.UnwrapShell`: `/bin/zsh -lc "…"`, `bash -lc '…'`, `sh -c …`, one level of quotes); the decision reads `allow_once: run docker compose …` instead of `allow_once: a tool call`. MCP actions keep `server: tool`. Tests `TestGuardianReview`, `TestUnwrapShell` (`internal/acp`), `TestGuardianCommand` (`internal/attention`).

## Compaction (codex-acp 2.13.0, 2026-12-21)

`spike/m0` with `-prompts 'Reply with the single word ok.|/compact'`, model `gpt-6.1-terra`, in an empty repo.

- `available_commands_update` lists `compact`; `/compact` as prompt text works (internally `thread/compact/start`).
- The adapter reports it like Claude's adapter, but without `_meta`: a `tool_call` of kind `think`, title "Compact conversation", `in_progress`; then a `tool_call_update` naming only the `toolCallId` with `completed`; then `usage_update` and `end_turn` after about 1.8 s. No text, no `rawOutput`.
- **Implemented:** `acp.SessionUpdate.Compaction` takes this tool call by kind and title; the fold remembers the id, so the bare update finishes it (`Session.compacted_at`). Fake agent keyword `CODEXCOMPACT`.

## Questions with choices (codex-acp 2.13.0)

Probed 2026-12-28 with `codex-acp@2.13.0`, `gpt-6.1-terra`, `collaboration_mode=plan`, `spike/m0 -caps '{"elicitation":{"form":{}}}'`, one prompt asking for a colour. Upstream documents the rest in `docs/async-questions.md` of agentclientprotocol/codex-acp.

- **Plan mode's `request_user_input` blocks and becomes `elicitation/create`** (form) when the client declares `clientCapabilities.elicitation.form`. `session_info_update` reports `threadStatus.activeFlags: ["waitingOnUserInput"]` while it is open. The probe's request:

  ```json
  {"mode":"form","toolCallId":"call_…","message":"Codex needs your input to continue.",
   "requestedSchema":{"type":"object","required":["button_colour"],"properties":{
     "button_colour":{"type":"string","title":"Which colour should the button be?","description":"Button colour",
       "_meta":{"codex":{"isOther":true,"isSecret":false}},
       "oneOf":[{"const":"Red (Recommended)","title":"Red (Recommended)","description":"Use red for the button."}, …,
                {"const":"None of the above","title":"None of the above","description":"Provide a different answer in the note field."}]},
     "button_colour_note":{"type":"string","title":"Additional answer or note","_meta":{"codex":{"questionId":"button_colour","role":"user_note"}}}}},
   "_meta":{"codex":{"autoResolutionMs":null}}}
  ```

  Field ids are Codex's question ids (not `question_<n>` as with Claude), the question is the field's `title`, `message` is generic, the answer is required, and a note field is tied to its question through `_meta.codex.questionId`. Refused by the client (`-32601`), Codex asked in plain text and ended the turn.
- **`request_user_input_async`** (outside plan mode) does not wait: the questions also arrive as an ordinary agent message, the form carries `_meta.codex.delivery: "async"` and stays open after the turn ends; an accepted answer is steered into the running turn (`turn/steer`) or starts a new turn when the session is idle. On ACP v1 no `session/prompt` owns that turn: its output arrives as `session/update` only. Not probed yet.

- **Answers, probed 2026-12-29** (`gpt-6-luna`, `collaboration_mode=plan`, `spike/m0 -elicit`): `accept` with `{"button_colour": "Red (Recommended)"}` gives "Red". `decline`, `cancel` and an `accept` without the required field (`content: {}`) all end the turn with `end_turn`; Codex reads each as no answer ("No colour selected yet."), without an error. `request_user_input` shows no tool call of its own over ACP.
- **A harness that dies with the question open** (SIGKILL 30 s after the prompt): after `session/resume` nothing asks again; asked, Codex says it received no answer. An open permission request (mode `read-only`) behaves the same: not asked again, the command never ran.

### MCP servers' elicitations (codex-acp 2.18.0)

Probed 2027-01-01 with 2.18.0 (account default model), `spike/m0 -mcp echo=<mcpecho> -caps '{"elicitation":{"form":{},"url":{}}}'`, the repo's test server's `ask` tool. Source read in `dist/index.js` (`ElicitationReporter`, `handleElicitation`).

- Codex's MCP client announces `elicitation: {form: {}, url: {}}` (protocol `2025-06-18`).
- **A flat form** arrives as `elicitation/create` with `_meta: null`, **no `toolCallId` and no server name**; the MCP tool call (`exec-<uuid>`, `kind: execute`, title "echo: ask", `in_progress`) was open, with a "Guardian Review" think call before it. The answer reaches the server as sent. A `toolCallId` comes only for an MCP tool approval correlated with its call (source).
- **Mode `url`** arrives as `elicitation/create` `{mode:"url", url, elicitationId, _meta:null}`. After `accept`, Codex did **not** relay the server's `notifications/elicitation/complete` to the client; the tool call just completed.
- **A message-only form** goes through `session/request_permission`, not `elicitation/create`: tool call `elicitation:<thread>:echo:1`, `kind: other`, title "Question from MCP server", `rawInput: {"serverName":"echo","description":"…","schema":{…}}`, options `accept` (allow_once), `decline` and `cancel` (both reject_once). A url request takes the same route when the client lacks `elicitation.url` ("MCP server requests to open a URL", source).
- **A nested form never reaches the ACP client:** Codex's MCP client answers the server `-32602 data did not match any variant of untagged enum ElicitRequestParamsWire`.

## Resume (codex-acp 2.13.0)

Probed 2026-12-29 with `spike/m0 -resume`, `gpt-6-luna`: one turn ("remember the word kiwi", `collaboration_mode=plan`), a new process, `session/resume`, a follow-up prompt.

- **No replay:** the answer came after 1.4–1.6 s with no `session/update` before it (`session/load` of the same session: 8 updates).
- **Answer:** `{models, modes, configOptions}`, no `sessionId`.
- **Context kept** ("kiwi"); `collaboration_mode` kept; **model not**: back to the model of `config.toml` (`gpt-6.3-astra`), effort to its default. As after `session/load`, Codex puts "Warning: This session was recorded with model `gpt-6-luna` but is resuming with `gpt-6.3-astra`. …" before its next answer, even when the model was set back before the prompt; only a session whose last turn ran on the config's model shows none.
- **Unknown id:** `-32603 Internal error` with `data.details` "no rollout found for thread id <id>".
- Not probed: `session/resume` while `codex resume` holds the thread (the `thread_active_writer` lock of `session/load`, [Handoff and locking](#handoff-and-locking-codex-acp-2130-codex-01720)).

## Update to codex-acp 2.18.0

Probed 2026-12-30 with `codex-acp@2.18.0` (latest; 2.14.0 to 2.17.0 skipped), `gpt-6-luna`, `spike/m0`. The rest of this file was found with 2.13.0 and has not been probed again (`make live` not run on 2.18.0).

- **`initialize`:** `sessionCapabilities` adds `delete`, `title`, `systemPrompt` and `_meta.ephemeral` to resume, list, close, fork, options and additionalDirectories; new are `agentCapabilities.auth` (logout, status), `providers`, `quota` and `mcpCapabilities.acp`. A `quota/status_update` notification now follows each turn.
- **Options:** the same ids (`model`, `reasoning_effort`, `fast-mode`, `mode`, `collaboration_mode`); `reasoning_effort` adds `persistent`, `fast-mode`'s values are `off` and `fast` (2.13.0: `off`, `on`). The models are the same.
- **Permission requests** unchanged: allow_once, allow_always ("… for commands that start with …"), reject_once.
- **Resume:** as with 2.13.0 (no replay, context and `collaboration_mode` kept, answer `{models, modes, configOptions}`), but **the model is kept now** (`gpt-6-luna`), so the warning about a model other than the recorded one no longer comes.
- **Plan mode's question is asynchronous now.** `request_user_input` in plan mode sends the form with `_meta.codex.delivery: "async"`, no `toolCallId`, no `required`, `message` the question itself, field ids `question_<n>` and `question_<n>_note` (still tied by `_meta.codex.questionId`, role `user_note`); "None of the above" stays an option. The question also arrives as an ordinary agent message ("Which colour should the button be?\n- Red\n- Green\n- Blue") just before the form.
  - Codex then waits by itself: a tool call "Sleep 30s" (`kind: other`, `rawInput.durationMs` 30000) after another while the form is open (three in a row for an answer after 78 s); the answer ends the running sleep and the turn goes on with it, ending `end_turn` after the answer.
  - Told to end its turn, Codex ends it (`end_turn`, `threadStatus` `idle`) with the form still open. An answer 16 s later starts a run of its own without a `session/prompt`: `session_info_update` with `_meta.codex.threadStatus` `{type: "active"}`, the reply ("Red"), then `threadStatus` `{type: "idle"}`. Nothing else marks that run's start or end.
  - `decline` answered at once: "You declined to answer.", `end_turn`.
  - In `TestCodexQuestion` (2026-12-31, default model) Codex often asks the same question a second time after a decline, in the same turn; skipped again, the turn ends. An answer is taken the first time.

## Checklist (codex-acp 2.18.0, 2027-01-01)

`spike/m0 -caps '{"plan":{}}' -approve allow_once -model gpt-6-luna` in a disposable git repo, one prompt: keep a checklist of three steps (create `a.txt`, `b.txt`, `c.txt`) with the todo or planning tool, then do them and tick each off.

- **No checklist arrives.** No `plan`, no `plan_update` of type `items`, and no tool call for `update_plan`: only the three `exec_command` calls. Codex said: "The planning tool only supports completing the overall goal, so I marked it complete after all three files were created." The `update_plan` items with `planId "codex-structured-plan"` ([Forks, modes, plans and references](#forks-modes-plans-and-references-codex-acp-2130)) are still from the source only, never observed.
- sulky's own logs agree: 6 Codex sessions, markdown plans from the plan review in 3, a checklist in none.
