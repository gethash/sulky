# Claude Code over ACP

The probe used `@agentclientprotocol/claude-agent-acp@0.113.0`, which bundles `@anthropic-ai/claude-agent-sdk` 0.3.331. The local `claude` CLI was 2.1.311. The `spike/m0` program spoke `protocolVersion: 1` in a temporary Git repository at `/tmp/sk-spike`.

```
go run ./spike/m0 -cwd /tmp/sk-spike -mode default -prompt "…" -approve allow_once
go run ./spike/m0 -cwd /tmp/sk-spike -load <sessionId> -prompt "…"
```

**M0 completion criterion met:**

- A message was sent, and the response came back streamed.
- A permission request has been responded to.
- The questions under §11 and §19 (4, 5) are resolved.

## Handshake

- `initialize` → `agentInfo = {name: "@agentclientprotocol/claude-agent-acp", version: "0.113.0"}`. From this, sulky takes the **`adapter_version`**.
- **`harness_version`:** not reported. The adapter bundles the Agent SDK together with its own Claude code runtime. For transparency, sulky records the adapter package with attached version; the standalone `claude --version` provides no information about the session.
- **Skills:**
  - `loadSession: true`
  - `sessionCapabilities`: list, resume, close, delete, fork, additionalDirectories, systemPrompt
  - `mcpCapabilities`: http, sse, acp
  - `promptCapabilities`: image, embeddedContext
- `authMethods: []`, since the client does not provide terminal authentication. The existing Claude login (subscription) is simply used. Shortly after the handshake, the adapter sends a notification `auth/status_update` containing the account type and the organization.

## session/new: Modes and Configuration

- The `sessionId` is a UUID.
- **`configOptions`:**

  | id | category | values |
  |---|---|---|
  | `model` | model | `default`, `opus`, `sonnet`, `haiku`, `fable` and full IDs |
  | `effort` | thought_level | |
  | `fast` | speed | |
  | `ultracode` | model_config | |
  | `mode` | mode | `default`, `acceptEdits`, `plan`, `auto`, `bypassPermissions` |

- A model is set using `session/set_config_option {sessionId, configId: "model", value}`. That works.
- **Important:** Without further specification, the adapter adopts the mode and allowlist from `~/.claude/settings.json`, here set to `auto`. Then, **no** permission request is issued, neither for file writing.
  - **Consequence for sulky:** The mode is configurable per project or session (`mode = "default"` …) and is set after `session/new`. Without specification, the harness default is retained.
- The notifications `available_commands_update` (Skills and Slash-Commands), `session_info_update` (title) and `usage_update` (context usage, costs, `_meta["_claude/rateLimit"]`) are delivered without permission request.

## Options during session (Adapter 0.113.0)

Tried with `spike/m0 -model haiku -mode plan -effort low -midturn …`:

- **Values:** `effort` (thought_level) `default`, `low`, `medium`, `high`, `xhigh`, `max` (start: `high`); `fast` (speed) `off`/`on`; `ultracode` (model_config) `on`/`off`; `mode` as above, starts with `auto` from `~/.claude/settings.json`. Additionally, `session/new` also provides the older field `modes {currentModeId, availableModes[{id, name, description}]}`; the names are more readable there (e.g., "Manual" for `default`).
- **Response to `session/set_config_option`:** always return the complete list `{configOptions: [...]}` with the current values.
- **A change in one option affects others.** When `effort = low` was set for `haiku`, the model was switched to `sonnet` (announced via `config_option_update`), and the turn actually proceeded using `sonnet`. With `haiku`, the `fast` option disappeared from the list. The Plan mode also switches the model (from `haiku` to `sonnet` and back to the plan); this transition occurred in the test with sulky **only after** the response to `set_config_option`, as a separate `config_option_update`. Whether `effort = low` triggers a model switch was not stable (it worked once, failed once). **Consequence:** sulky adopts the entire list after every response and every update, reports side effects that were visible prior to the response, and clients subscribe to `session.options_changed` for subsequent updates.
- **Unrequested Updates:** A mode switch is delivered as `current_mode_update {currentModeId}` (even if sulky itself set it beforehand, prior to the response), other changes as `config_option_update {configOptions: [...]}` with the complete list.
- **During a turn:** `set_config_option` is immediately accepted (2 ms), `current_mode_update` follows immediately, and the turn continues.
- **Leave plan:** Claude invokes a tool of type `switch_mode` ("Approve Plan") and requests permission via `session/request_permission` with four options: `exit-plan-default` (allow_once, "Yes, manually approve edits"), `exit-plan-auto` (allow_always, "Yes, and use auto mode"), `exit-plan-bypass` (allow_always, "Yes, and bypass permissions"), `reject` (reject_once, "No, keep planning"). Following the response come `current_mode_update` with the new mode and `config_option_update`.
  - **Warning:** Two options have the same type `allow_always`. A selection based only on type (`acp.PickOption`) takes the first one, i.e., the auto mode: "always allow" would silently disable permissions. sulky requires here a specific option selection and permission protection.

## Subagents (Adapter 0.113.0)

Tested with "Use a subagent (your Agent/Task tool) to …" (haiku, mode `default`):

- The start of a subagent is a `tool_call` of type `think`, titled "Task", with `_meta.claudeCode.toolName = "Agent"`. A `tool_call_update` notifies `toolResponse {isAsync: true, status: "async_launched", agentId, description}`: the subagent runs in the background, and the tool call is immediately marked as `completed`.
- The subagent's tool calls arrive as regular `tool_call`/`tool_call_update` events within the same session, with `_meta.claudeCode.parentToolUseId` set to the ID of the "Task" call.
- **Subagent permissions** come as a regular `session/request_permission` (here `Write …`, type `edit`, same options as usual), also including `parentToolUseId`. sulky's Inbox, rules, and permission protection thus also apply to subagents.
- The end of a subagent is not reported: no further update on the "Task" call, no dedicated event. The number of "running subagents" cannot be inferred from this.
- **Work after the turn** (Probe with "start a background subagent that runs `sleep 25; ls` and do not wait": The response to `session/prompt` returned with `end_turn`, while the subagent was still running. Around 20 seconds later, additional tool calls from the subagent appeared without being explicitly requested (with `parentToolUseId`), followed by a new agent response ("The background agent finished …") – without `session/prompt`. Claude initiates a new run on its own after receiving a background notification.)
  - Each run ends with a `usage_update`, whose `_meta["_claude/origin"]` indicates who triggered it: `{kind: "human"}` for a prompt, `{kind: "task-notification", producer: "session-task", runId}` for a self-launched run. Other `usage_update` entries within a run have no `_claude/origin`.
  - A self-launched run can also submit permissions (to a subagent).
  - Superseded: the later probe found the adapter holds the response to `session/prompt` while a background subagent runs — see [Subagents (Adapter 0.113.0 and 0.115.1)](#subagents-adapter-01130-and-01151).
- **Consequence for sulky:** Grants, rules, and grant protection remain unchanged. Two things are missing: (1) visualization – the call history and TUI display tool calls flatly, "Task" exists only as an idea; (2) the state after a turn: the session then shows as "waiting," and a grant within this run would keep it permanently on "running" (then "hanging"). Work without an open prompt must mean "running" until the `usage_update` with `_claude/origin` closes the run.

## Subagents (Adapter 0.113.0 and 0.115.1)

Adapter 0.113.0 (attached) and 0.115.1 (the latest version at the time), Claude Code 2.1.332, haiku, mode `default`, temporary directory `/tmp/sk-subprobe`. Tested: subagent in foreground, in background (`sleep 15; ls`), nested (A starts B), and with a permission request in the subagent, both with and without `clientCapabilities.subagents`. Both versions behaved identically.

**Without capability (sulky announces it today; these findings are for a client without it):**

- Start as before: `tool_call` of type `think`, title "Task", `name`/`toolName` "Agent". The `tool_call_update`s fill `rawInput` incrementally: `description` (used for the title), `prompt`, `subagent_type`, `run_in_background`. The task and type are thus available.
- **Foreground:** The task invocation remains open until the subagent is complete. Before `completed`, an update is issued with `_meta.claudeCode.toolResponse`:
  ```json
  {"status":"completed","agentId":"adeeca97be7cf081c","agentType":"general-purpose","toolsUsed":["Bash"],
   "resolvedModel":"claude-haiku-5-5","totalDurationMs":1609,"totalTokens":33632,"totalToolUseCount":1,
   "usage":{"input_tokens":2,"cache_creation_input_tokens":3575,"cache_read_input_tokens":29964,"output_tokens":91,…},
   "toolStats":{"readCount":0,"searchCount":0,"bashCount":1,"editFileCount":0,"linesAdded":0,"linesRemoved":0,…},
   "canContinueAgent":true}
  ```
  `rawOutput` is the report of the subagent as text, including `agentId: …` and `<usage>subagent_tokens: 33632 tool_uses: 1 duration_ms: 1609</usage>`. Dollar per subagent are not provided.
- **Background:** `toolResponse {isAsync: true, status: "async_launched", agentId, description, resolvedModel, prompt, outputFile, canContinueAgent}`, the task invocation is immediately `completed`. `outputFile` (located at `$TMPDIR/claude-<uid>/<cwd>/<session>/tasks/<agentId>.output`) is a symlink to the transcript of the subagent, `~/.claude/projects/<cwd>/<session>/subagents/agent-<agentId>.jsonl`, containing the model and `usage` per response.
- **New: The adapter holds the response to `session/prompt`**, as long as a background subagent is running for this turn. The `usage_update` with `_claude/origin {kind: "human"}` arrived after 3.2 s, while the response (`end_turn`) came only after 20.8 s, immediately following the `usage_update` of the self-launched run (`{kind: "task-notification", producer: "session-task", runId}`). According to the source code (`v1/acp-agent.js`, "Hold the turn open instead", Issues #864/#866), tool calls, permission requests, and summaries are retained within the turn; `session/cancel` or a new prompt ends the waiting period. Only a client with `clientCapabilities.subagents` (or AIR's capability) receives the response immediately.
- The end of a background subagent is still not reported: no update is sent to the task invocation, the `agentId` does not reappear, and the `runId` has nothing to do with it. Indirectly, it ends with the withheld response.
- The subagent's messages and thoughts do not arrive; only his report (foreground: `rawOutput`) and the main agent's response are received. His tool calls come with `parentToolUseId`.
- Token: `usage` of the response to `session/prompt` counts only the main agent. `_meta.quota.model_usage` includes the subagents, titles, and similar components (not individually breakable). `usage_update` now includes `_meta["_claude/model"]`, which represents the model of the main agent.

**With `clientCapabilities.subagents: {}`** (RFD for native subagent sessions, `dist/native-subagents.js`; the counterpart for JetBrains AIR is called `subagent_spawned`):

- The task invocation is not displayed. Instead, it appears on the parent session:
  ```json
  {"sessionUpdate":"subagent_update","sessionId":"aec82d9db64328200","title":"Count .txt files after delay",
   "description":"general-purpose","capabilities":{"cancel":{}},"state":{"state":"running"}}
  {"sessionUpdate":"session_message","messageId":"toolu_01EJ…","senderSessionId":"<parent>",
   "recipientSessionId":"aec82d9db64328200","content":[{"type":"text","text":"Run `sleep 15; ls` …"}]}
  ```
  The child `sessionId` is the `agentId`. The task arrives as a `session_message` on both parent and child sessions.
- All content from the subagent comes with `sessionId` = Kind: `tool_call`s (followed by `parentToolUseId`), `agent_message_chunk` (a full message per chunk, with `parentToolUseId`), `config_option_update` with `model`, `effort`, `mode`, and `agent` (subagent type).
- **End:** `subagent_update {sessionId, state: {state: "idle", stopReason: "end_turn"}}`, also in the background (after 19.5 s). According to the source code, there are also `requires_action`, `idle` with `stopReason` of `cancelled` or `error`, as well as `unknown`. In the foreground follows `session_message` `<toolUseId>:reply` from the child to the parent session, containing the report.
- **Permission requests** from the subagent: `session/request_permission` with `sessionId` = **Kind**-session (not the session that sulky created), `toolCall._meta.claudeCode.parentToolUseId` as before. Preceded by `subagent_update` with `requires_action`, followed by `running` upon response.
- The response to `session/prompt` arrives immediately (after 2.1 s), after which the subagent continues working. The self-launched run ends as usual with `usage_update` and `_claude/origin task-notification`.
- **Nesting** works (0.113.0 and 0.115.1, also in the background): A starts B, and `subagent_update` for B occurs on A's session. The tree is derived from the sessions.
- Cancel: `capabilities.cancel` enables `session/cancel` with the child session. Other requests with a child session are rejected by the adapter with −32602.
- **Note** (Adapter 0.117.0, haiku, Manual test against `/tmp/skrepo`): Title, description, and `capabilities` appear only in the **first** `subagent_update` of a child; all subsequent ones (`requires_action`, `running`, `idle`) contain only `state`. Termination still proceeds: two background subagents, both entering `sleep 120` after being granted, with `session/cancel` terminating only the session of one (marked `idle` `cancelled`); the other completes its run.
- **A subagent can wake up again after its turn ends:** If it sends a command into the background (`run_in_background`), it ends its turn with `idle` `end_turn` and the status "still running in the background"; once the command is complete, it transitions to `running`, a `Read` of the output file, a new message (with its own `messageId`), and back to `idle` `end_turn`. Its report is the message at the other end.
- Commands that hold Claude Code for read-only access (`ls`, `sleep`, `echo`) also do not request permission in `default` mode; a permission request in the subagent requires a writing command (`touch`).
- **Project `.mcp.json` and probe** (Live tests): A server in the `.mcp.json` of the repo fails to start within an ACP session (Claude code normally checks for project servers beforehand); a server named `sulky` there overrides sulky's self-hosted instance, thus preventing proper startup. The model probes (`initialize` and `session/new` without prompt) leave no session under `~/.claude/projects/`.
- **What is lost:** no more `toolResponse`, so no longer `totalTokens`, `totalDurationMs`, `toolStats`, or `resolvedModel` per subagent, and no longer a `usage_update` per child. Duration is derived only from the timestamps of `running` and `idle`, and the model from the `config_option_update` of the child.
- **Consequence for sulky:** The capability provides end, state, messages, and the subtree of subagents, but requires in the supervisor and during folding the assignment of child sessions (updates and especially permission requests with foreign `sessionId`). Without this, the session remains in "running" state at a background subagent until the held response arrives, and tokens and duration are available only for subagents in the foreground.

## Attachments, Slash Commands, Questions (Adapter 0.113.0)

Tested with `spike/m0 -attach … -link …` (haiku, mode `default`):

- **Attachments in the prompt:** A prompt consisting of text, an `image` block (PNG, base64, with `uri`), an `resource` block (embedded text file with `uri`, `mimeType`, `text`), and a `resource_link` (containing only `uri` and `name`) was fully understood: the color of the image, the password of the embedded file, the password of the linked file. The linked file was read by Claude himself using his Read tool (without follow-up, it was located in the workspace). `promptCapabilities` reports `image` and `embeddedContext`.
- **Slash-Commands:** They function as regular prompt text: `/context` returns the context table as a normal response. `available_commands_update` lists 74 entries (Slash-Commands and Skills, each with `name`, `description`, and optionally `input.hint`).
- **AskUserQuestion** is not available via the adapter: Claude searched for the tool (ToolSearch), could not find it, and submitted the question as text. In sulky, this appeared as regular “waiting“. The adapter disallows the tool for a client without `clientCapabilities.elicitation.form`; sulky announces it today, see [Questions with choices](#questions-with-choices-adapter-01170-and-01201).
- **TodoWrite** is also not available; Claude wrote the list as text. A `plan` update did not come.

## Permission requests

They were triggered with `mode=default` and "file write". In contrast, an `ls -la` passed through without prompting, due to the allowlist.

```json
{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{
  "sessionId":"…",
  "toolCall":{"toolCallId":"toolu_…","name":"Write","status":"pending","kind":"edit",
    "title":"Write /private/tmp/sk-spike/perm.txt",
    "rawInput":{"file_path":"…/perm.txt","content":"ok"},
    "content":[{"type":"diff","path":"…","oldText":null,"newText":"ok"}],
    "locations":[{"path":"…"}]},
  "options":[
    {"optionId":"allow-once","name":"Yes","kind":"allow_once"},
    {"optionId":"allow-with-updates","name":"Yes, allow all edits in sk-spike/ during this session","kind":"allow_always"},
    {"optionId":"reject","name":"No","kind":"reject_once"}]}}
→ {"jsonrpc":"2.0","id":0,"result":{"outcome":{"outcome":"selected","optionId":"allow-once"}}}
```

- **Agent request IDs are numbers and start at 0**, and are reset per process. Therefore, sulky assigns the permission ID as `<session>:<seq>` (sequence number in the event log) and not according to JSON-RPC ID.
- The option IDs are adapter-specific. sulky therefore always selects based on `kind` (`acp.PickOption`).
- For permission rules (M2), the `toolCall.kind` and `rawInput` (`command`, `file_path`) fields are the appropriate ones.

**MCP tools** (adapter 0.117.1, from sulky's own logs, no probe; plan mode and `ask`): the request names the tool as `name` and `_meta.claudeCode.toolName` (`mcp__<server>__<tool>`, server and tool with every character outside A-Z, a-z, 0-9, `_` and `-` as `_`), the server unchanged as `_meta.claudeCode.mcpServer {name, source}` (`dynamic` for servers from `session/new`), the arguments as the whole `rawInput` (`{}` for none), `kind: "other"`, title `<server>: <tool>`. In plan mode the options are `allow_once` ("Yes") and `reject_once` ("No") only. The `tool_call` frames carry `toolName` but no `mcpServer`. **Implemented:** `acp.ToolCallInfo.MCPTool` reads server and tool from a request with `mcpServer` and nothing else, since a server's name may hold `__`; the approval then carries `<server>.<tool>` and its arguments, and a tool rule matches it in the neutral form (issue #48, where the card showed the bare `{}`).

## session/load and `claude --resume` (§11, §19.4)

- **`session/load` works in a new process:**
  - The response came after 0.4 s.
  - **Davor** the trajectory is condensed as `session/update` is replayed again: one `user_message_chunk`, `tool_call`, `tool_call_update`, and `agent_message_chunk`.
  - Mode and configuration are preserved, and the context is complete.
  - **Consequence:** During Reclaim (M2), the folding must reapply updated changes from new ones, distinguishing them. Only the response to `session/load` signifies the end of the replay.
- **The ACP `sessionId` is the Claude session ID.** The transcript is located at `~/.claude/projects/<cwd with slashes replaced by hyphens>/<sessionId>.jsonl`. Note that on macOS: `/tmp` is resolved to `/private/tmp`.
- `cd <cwd> && claude --resume <sessionId>` resumes the session and retains **both** turns: the original one and the one continued via `session/load`.
  - → `resume_hint = "cd <cwd> && claude --resume <acp_session_id>"` is correct.
  - → Handoff and reclaim are possible without context loss.

## Process Directory (Adapter 0.113.0)

From the source code (`dist/`): The adapter operates in `cwd` from `session/new`/`session/load` (tools, settings, the Claude code process). It uses `process.cwd()` only as a fallback when no session exists (displaying login status with `apiKeyHelper`, `auth-status-reporter.js`). sulky therefore launches it in `sessions/<id>/` (`process_dir = "session"`), so that `npx` does not read the repository's `.npmrc` file.

## Rate and Subscription Limits (§19.5)

Nothing was intentionally triggered; the following information comes from the source code `dist/v1/acp-agent.js`, `dist/result-end.js`, and `dist/session-failure-extension.js`.

- **Turn Error:** The response to `session/prompt` is a JSON-RPC error **-32603** with `data = {errorKind, rateLimit?}`.
  - `errorKind` is the **raw SDK category**: `rate_limit`, `billing_error`, `account_on_hold`, `authentication_failed`, `overloaded`, `server_error`, `max_output_tokens`, …
  - `rateLimit` is only provided when `rate_limit` is included, along with `resetsAt` (Unix-seconds) and `rateLimitType` (e.g. `five_hour`).
- **Login missing:** Error **-32000** `authRequired`.
- **Warning:** `usage_update` with `_meta["_claude/rateLimit"] = {status: "allowed" | "allowed_warning" | …, resetsAt, rateLimitType, unifiedWindows{five_hour{utilization}…}}`
- **Note (Adapter 0.114.0, SDK 0.3.331, Source Code):** The `_meta["_claude/rateLimit"]` represents the `SDKRateLimitInfo` from the SDK, with one `rate_limit_event` entry per instance. For subscription accounts: `status`, `rateLimitType` (`five_hour`, `seven_day`, …), `resetsAt` (Unix seconds), overage details, and `unifiedWindows` with each window along with `utilization` (0–1, see "Edits, Plan-Limits, Compactification" below). An overall `utilization` is often missing. sulky reads both (`account.usage`, table `plan_window`): the aforementioned window and each window from `unifiedWindows` whose values are valid.
- **Live verified (haiku, Abo, Adapter 0.113.0 with Claude Code 2.1.331):** The adapter started in `sessions/<id>/` despite the presence of `.npmrc` with `before=2000-01-01` in the repo and wrote to the workspace; turn diff and provenance from the snapshots matched (`notes.txt` → both turns, one file manually added → 0); the response to `session/prompt` included `usage` per turn.
- **Tokens per Turn:** The response to `session/prompt` carries `usage = {inputTokens, outputTokens, cachedReadTokens, cachedWriteTokens, totalTokens}` (only for this turn; self-launched runs are not counted), plus `_meta.quota` according to model.
- **Compaction:** A threshold (`compact_at`) is not reported by the adapter. After a compaction, a `usage_update` is issued with the new fill level; details (`contextCompaction`) are sent only to JetBrains AIR.
- **Extension "sessionFailure":** The adapter provides additional prepared categories (`rate_limited`, `quota_exhausted`, …) as `session_info_update._meta`, but only if the client enables this capability. sulky reports them in M1 **not** and classifies them itself:
  - `errorKind ∈ {rate_limit, rate_limited, quota_exhausted, billing_error, account_on_hold}` or an existing `data.rateLimit` → `rate_limited`
  - -32000 → `error` (Authentication required)
  - everything else → `error`
- **Rejected quota (adapter 0.117.0, source `dist/quota-status.js`, not observed):** when `errorKind` is `rate_limit` and `rateLimit.status` is `rejected`, the answer is **-32003** with `data = {poolId, meterId, resetsAt, errorKind, rateLimit}`. Here `data.resetsAt` is an ISO-8601 string, while `data.rateLimit.resetsAt` stays in Unix seconds. sulky classifies it by `errorKind` and reads either time (`acp.Error.ResetsAt`). A 429 from a burst of requests stays -32603.
- **Not read yet:** 0.117.0 announces `agentCapabilities.quota` and sends `quota/status_update` (pools with meters, `resetsAt` as ISO-8601; 87 frames in the logs of 2026-12, none with the plan exhausted).

## Edits, Plan-Limits, Compaction (Adapter 0.113.0, Haiku 5.5)

Two short turns with edits in `/tmp/sk-probe` (`-model haiku -mode default -approve allow_once`), for the Phase-4 questions from M7 (turns and origin per hunk, `account.usage`, `compact_at`).

**Edits.** An edit is a `tool_call` of type `edit` with empty `rawInput`, followed by `tool_call_update`s that progressively fill in `rawInput` (`file_path`, then `old_string`, then `new_string`):

- Before approval, an update contains `content: [{type: "diff", path, oldText, newText}]` with exactly the replaced character strings (`"two"` → `"TWO"`) without context or line numbers; `locations` specifies only the path.
- The final update (after execution) has a diff with the surrounding context (`"one\ntwo\nthree"` → `"one\nTWO\nthree"`), `locations: [{path, line}]` with the first line of the hunk and in `_meta.claudeCode.toolResponse`:
  - `structuredPatch: [{oldStart, oldLines, newStart, newLines, lines: [" one", "-two", "+TWO", " three"]}]`, the hunks with line numbers as in `diff -u`;
  - `originalFile` (the entire content before the edit), `oldString`, `newString`, `replaceAll`, `userModified`
- A status `completed` is not included in this update; it will appear in the next.
- This covers the origin per hunk: Each edit invocation makes the file and line ranges known. However, it only accounts for the edit tool. Changes made by an agent via Bash (`sed`, a formatter, a code generator) do not appear there. The origin per turn thus comes further from tree snapshots at turn start (`refs/sulky/turns/…`); the patches from edit invocations assign each hunk to a specific invocation within a turn.

**Plan-Limits.** In the first turn, a `usage_update` was received with
`_meta["_claude/rateLimit"] = {status: "allowed", resetsAt, rateLimitType: "five_hour", overageStatus, overageDisabledReason, isUsingOverage, unifiedWindows: {five_hour: {utilization: 0.18, resetsAt, status}, seven_day: {utilization: 0.2, resetsAt, status}}}`.

- `utilization` is the portion of the window (0–1), `resetsAt` Unix seconds. These are the numbers that Claude Code itself displays, from the API response, not an estimate.
- It occurred once in two turns (the adapter forwards the `rate_limit_event` from the SDK, which does not occur with every request). `account.usage` therefore retains the latest state per account with a timestamp; between two messages, it remains as old as the display indicates.
- The values apply to the account, not to the session: All sessions of the same subscription report the same window.

**Compression.**

- The threshold is not reported by the adapter. Claude Code computes it internally from the context window of the model; it can be overridden using the environment variable `CLAUDE_AUTOCOMPACT_PCT_OVERRIDE` (disabled via `DISABLE_AUTO_COMPACT`). A value in `builtinHarness` would therefore be inferred, unless sulky sets the variable itself and thus knows the value.
- A compaction notifies the adapter to a client without the ACP capability `session.compaction` as its own tool call: title "Compact conversation", type `think`, tool name `compact`, facts (triggers, tokens before and after, duration, errors) in `rawOutput` of the final update. With `session.compaction`, dedicated updates are provided instead. sulky detects a compaction via this tool call (`Session.compacted_at`); the context jump remains only a fallback for the app if a harness reports nothing.
- Haiku 5.5 reports a context window of 1,000,000 tokens (`usage_update.size`); the percentage value of a progress bar is largely misleading in such cases, the absolute number being more informative.

## Implications for M1 (integrated)

1. The permission request ID is based on the seq, not on the JSON-RPC-ID.
2. New optional config fields `mode` and `model` per project; they are set via `set_config_option` after `session/new`.
3. `adapter_version` comes from `agentInfo.version`. `harness_version` = SDK version, if known; otherwise empty.
4. Rate-Limit Classification as above, in `internal/attention`.
5. The shim does not need buffering logic beyond the log. Agent requests have no time limit; the adapter waits until someone responds.

## Forks, modes, plans and references (Adapter 0.113.0)

Adapter 0.113.0, Haiku 5.5 (Abo), Disposable Repo `/tmp/sk-spike-d`. `spike/m0` introduces new switches for this purpose: `-prompts "a|b"` (multiple turns), `-cursors` (reports `clientCapabilities.session.cursors`), `-fork whole|<n>` with `-forkprompt`, `-setmode`, `-opt id=wert`, `-caps '<json>'` (additional client capabilities, e.g. `{"plan":{}}`), `-link pfad#L15-L24=name`.

```
go run ./spike/m0 -cwd /tmp/sk-spike-d -cursors -model haiku -prompts "Reply with exactly: one|Reply with exactly: two" -fork 1 -forkprompt "Which words did I ask you to reply with so far?"
```

**Fork.** `session/fork` (UNSTABLE in the schema of SDK 2.12) takes `{sessionId, cwd, mcpServers, cursorId?, configOptions?, additionalDirectories?, systemPrompt?}` and responds like `session/new`: `{sessionId (new UUID), modes, configOptions}`.

- The fork point is called a **Session-Cursor**, not a Turn-Number. Cursors are provided as `session/update` `cursor_update`, but only if the client registers `clientCapabilities.session.cursors = {}`:
  ```json
  {"sessionUpdate":"cursor_update","cursorId":"before:88a961c5-…","capabilities":{"fork":{}},
   "anchor":{"type":"agent_message","messageId":"msg_011Chk…","position":"after"}}
  ```
  `cursorId` is `before:<uuid der Nutzernachricht>`, i.e., the position **before** a prompt. In live mode, it appears as soon as Claude takes over the prompt (before its response), and `after` is anchored to the last agent message; in replay mode via `session/load`, `before` is anchored to the `user_message`. The first prompt of a session has no cursor (nothing precedes it), and a slash command also does not have one.
- Fork with cursor before Turn 2 → the new session knows only Turn 1 ("Just one so far: **one**."). Without `cursorId`, the entire session is copied (response: "one", "two"). An unknown cursor is −32602; a rollback to "entire session" does not occur.
- **No Replay:** After receiving a response to `session/fork`, no replay is automatically provided. To view it, the user must retrieve the turns from the source log (up to the fork point) or load the fork using `session/load`; the copied turns are then played back (verified).
- **Options are lost:** The fork started with model and mode from `~/.claude/settings.json` (here Fable 5.1 and `auto`), not with the `haiku` from the source – the fork turn cost $0.77. With `configOptions: [{configId: "model", value: "haiku"}]` in the fork request (the adapter reports `sessionCapabilities.options`), it worked immediately. Fork title: “<Title> (fork)“ via `session_info_update`.
- **Rewind at the scene** is only available as an extension `_session/rewind` for JetBrains AIR (`_meta` with AIR capability `sessionRewind`); for other clients `methodNotFound`.

**Modes.** `session/new` and `session/fork` return `modes.availableModes`: `default` "Manual" ("Always ask before making changes"), `acceptEdits` "Accept edits", `plan` "Plan", `auto` "Auto" ("Claude handles permission decisions"), `bypassPermissions` "Bypass permissions". `session/set_mode {sessionId, modeId}` works (response `{}`, followed by a `config_option_update` with the new `mode`, no `current_mode_update`); `set_config_option mode` as before. Plan → Haiku is set to Sonnet for the plan and reverted upon approval (as in "Options during session").

**Plan entries.**

- Without further ado, the session has neither TodoWrite nor the Task tools (ToolSearch finds nothing, the list appears as text). `CLAUDE_CODE_ENABLE_TASKS=1` alone is insufficient; with `CLAUDE_CODE_ENABLE_TODO_TOOLS=1` (and also `CLAUDE_CODE_ENABLE_TASKS=1`) in the adapter's environment, Claude uses `TaskCreate`. The tool calls are suppressed by the adapter, and the list is reported:
  - with `clientCapabilities.plan = {}`: `{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"Rename README.md to README.txt","status":"pending","priority":"medium"}, …]}}`, each update sends the full list, `plan_removed` for an empty one;
  - without: the old `{"sessionUpdate":"plan","entries":[…]}` (source text `plans.js`).
- Rechecked 2027-01-01 with adapter 0.120.1, `--model haiku`, both variables set and `clientCapabilities.plan`: a three-step checklist came as 15 `plan_update` items frames (after a `ToolSearch` for the task tools), from one pending entry to all three `completed`. Of sulky's 123 Claude sessions, 14 have a checklist.
- **Plan mode:** Claude writes the plan to `~/.claude/plans/<name>.md` (tool call `edit` "Preparing file…", without confirmation) and then requests approval with `switch_mode` "Approve Plan" (the four options as above). After approval, a plan update is sent only if `clientCapabilities.plan` is present, with `{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"plan-mode","content":"# Rename README.md …"}}`. The plan text is always available in `rawInput.plan` of the approval request.

**Line range as reference.** A `resource_link` `{uri: "file:///tmp/sk-spike-d/tax.ts#L15-L24", name: "tax.ts:15-24"}` is rendered as text `[@tax.ts#L15-L24](file:///…#L15-L24)`: The adapter **discards the `name`**, the fragment remains in the URI. Claude first read the entire file, then `offset 15`, then `offset 15, limit 10`, and responded correctly (15–24). An embedded `resource` block containing only the ten lines would be passed as `<context ref="uri">…</context>`, without actual reading.

**Permissions in `default` mode.** Edit in the worktree:

```json
{"toolCall":{"name":"Edit","kind":"edit","title":"Edit /private/tmp/sk-spike-d/notes.txt",
  "rawInput":{"file_path":"/private/tmp/sk-spike-d/notes.txt","old_string":"ok","new_string":"OK","replace_all":false},
  "content":[{"type":"diff",…}],"locations":[{"path":"/private/tmp/sk-spike-d/notes.txt"}]},
 "options":[{"optionId":"allow-once","kind":"allow_once","name":"Yes"},
  {"optionId":"allow-with-updates","kind":"allow_always","name":"Yes, allow all edits in sk-spike-d/ during this session"},
  {"optionId":"reject","kind":"reject_once","name":"No"}]}
```

- Paths are resolved (`/private/tmp/…`, even though `cwd` was `/tmp/…`): A comparison with the worktree requires `EvalSymlinks` on both sides.
- `allow_always` means "all edits in this directory for the session" – that is `acceptEdits` through the backdoor; automatically choose only `allow_once`.
- New files written by Haiku via Bash (`printf 'ok\n' > notes.txt`, action `execute`, options `allow_once`, `allow_always` “… and similar commands“, `reject_once`; outside the `cwd` only `allow_once`/`reject_once`). A rule “Allow edits in the workspace“ that only targets `kind = edit` does not capture such write operations.

## Samples: terminate a subagent (Adapter 0.113.0, Claude Code 2.1.331)

Adapter 0.113.0 (attached, Claude Code 2.1.331), haiku, mode `default`, `clientCapabilities.subagents: {}`, disposable repo `/tmp/sk-probe-d` (removed). The `spike/m0` has two new switches: `-cancelchild <Duration>` sends a `session/cancel` with the child session after the first `subagent_update` with `running`, and `-linger <Duration>` listens for additional work after the last turn (work from children after the turn).

```
go run ./spike/m0 -cwd /tmp/sk-probe-d/w -model haiku -mode default -approve allow_once -caps '{"subagents":{}}' -cancelchild 8s -linger 25s \
  -prompt "Use your Agent tool to start ONE foreground subagent (not in background) that runs the shell command: ping -c 30 127.0.0.1 …"
```

Side note: `sleep 30; ls` no longer allows Claude code (“blocked by the harness“, hinting at monitor or background); the subagent then executed only `ls`. For long-running tasks, `ping -c 30 127.0.0.1` works well.

**Subagent in focus.** The subagent requests (`requires_action`), receives `allow_once`, `running`, then the client sends:

```json
→ {"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"a5538ba6179074e2c"}}
← (+12 ms) {"method":"session/update","params":{"sessionId":"<parent>","update":{"sessionUpdate":"subagent_update",
     "sessionId":"a5538ba6179074e2c","state":{"state":"idle","stopReason":"cancelled"}}}}
← (+21 ms) {"method":"session/update","params":{"sessionId":"a5538ba6179074e2c","update":{"sessionUpdate":"tool_call_update",
     "toolCallId":"toolu_01N8…","status":"failed","rawOutput":"The user doesn't want to proceed with this tool use. …",
     "_meta":{"claudeCode":{"toolName":"Bash","parentToolUseId":"toolu_01Eox…"}}}}}
```

- Only the child ends, along with its running shell command (no `ping` remained). A `session_message …:reply` from the child does not arrive.
- **The parents' turn continues:** The agent call returns interruption as a result, the main agent responds itself ("The subagent never ran: the request was interrupted …"), then `usage_update` with `_claude/origin {kind: "human"}` and the response to `session/prompt` with `stopReason: "end_turn"` (not `cancelled`), 10.9 s after the prompt.

**Subagent in the background** (`run_in_background`): The response to the prompt arrived after 1.9 s. The termination 8 s after `running` yielded the same `idle`/`cancelled` state and the `failed` tool call. Afterwards, Claude initiates its own run (“The background ping agent was stopped before it finished …“), which, like every run started autonomously, ends with `usage_update` and `_claude/origin {kind: "task-notification", producer: "session-task", runId}`.

`session/cancel` is a notification; no response is returned, the result is `subagent_update`. `capabilities.cancel` thus fulfills its promise: exactly this subagent is terminated, the parent session and other subagents continue running.

**Sulky Run Instructions:**

- To pause a single subagent with Claude (using the protocol): `session/cancel` with the child session, as long as the latest `subagent_update` carries `capabilities.cancel` (it becomes `null` at the end). **Implemented:** the API method `session.cancel_subagent` (`Supervisor.CancelSubagent`) sends `session/cancel {sessionId: <child>}`; the fold marks the subagent `cancellable` (`Subagent.Cancellable`). `idle`/`cancelled` is already folded by sulky into `cancelled`.
- Folding ends a self-launched run only for a `session/cancel` on the own session (`attention/fold.go`); a cancel naming a child session leaves the parent's run open, because the agent answers that itself and goes on.
- Open permissions are released when the subagent that asked is cancelled: `Supervisor.CancelSubagent` releases its own requests and those of the subagents it started; terminating the own session (`Supervisor.cancel`) cancels everything.

## MCP tool duration (Adapter 0.113.0, Claude Code 2.1.331)

`claude-agent-acp@0.113.0` (Claude Code 2.1.331), Haiku 5.5, `spike/m0 -mcp sleep=<path>` with a disposable stdio server, whose only tool is `sleep {seconds}` which responds after N seconds (none of this is in the repo). Question: how long may a single `tools/call` block before the harness gives up (for the planned MCP tool `wait`).

- **No limit up to 620 s.** Calls with 30, 150, 330, and 620 s all returned as `DONE after <n>s`; the last turn lasted 10 min 25 s, without errors and without confirmation (mode `auto`). No probing was performed.
- **Heartbeat.** As long as the call is blocked, the adapter sends a `tool_call_update` every 30 seconds without a `status` (largest gap in the log: 30.1 s). The session remains alive in the log; thus, `stalled_after` does not apply.
- **Request.** The `tools/call` carries `_meta {"claudecode/toolUseId": …, "progressToken": 2}`; the client reports capabilities `roots` and `elicitation` in `initialize`. Progress updates from the server do not extend the deadline as described by Claude Code's own specification ("Hard wall-clock limit per call").
- **Screwdrivers.** Environment variable `MCP_TOOL_TIMEOUT` (milliseconds; default exceeds 620 s, exact value not specified) and per server the `timeout` field in the MCP configuration of Claude Code (overrides the variable, below 1000 ms is ignored). `session/new` does not contain a timeout field. With `MCP_TOOL_TIMEOUT=20000` set in the process of `spike/m0` (i.e., in the adapter, which inherits it to `claude`) and `sleep 40` executed, the call ended after 20 s via `tool_call_update` with `status: failed` and text `MCP server "sleep" tool "sleep" timed out after 20s`; the model detected the error, named it, and the turn ended with `end_turn`.
- **Sulky run instructions:** For Claude, `wait` does not require any configuration; if an explicit timeout is needed, use `MCP_TOOL_TIMEOUT` via `[harness.claude] env` (`harness.BuildEnv` suffices to inherit entries from `Harness.Env`). `wait` is guaranteed to be at least 600 seconds.

## Artifacts (Claude Code 2.1.340 and later)

Why does a Claude session in sulky not have Artifact tools (`mcp__claude-artifacts__*`: Canvas, Design System, pages on claude.ai), while a session in VS Code with the same subscription does? The login is not the cause.

- **Built-in Server.** `claude-artifacts` is embedded within Claude Code itself (endpoint `/v1/code/mcp/ccr-artifacts`) and is not present in any MCP configuration. `/design-login` and other interactive logins do not run within SDK or ACP sessions and are therefore not required.
- **Lock.** Claude Code loads the server only from **2.1.340** and only when the entrypoint is `claude-vscode` or `CLAUDE_CODE_ARTIFACT=1` is set. The SDK sets `CLAUDE_CODE_ENTRYPOINT=sdk-ts` only when the variable is empty (`core.mjs`). The adapter passes its environment to the SDK (`adapter-command.js`: `env: { ...process.env, ...options?.env }`).
- **Versions.** `claude-agent-acp` 0.114.0 and 0.115.0 → SDK 0.3.333 → Claude Code 2.1.333; 0.116.0 → 0.3.337; **0.117.0 → SDK 0.3.341 → Claude Code 2.1.341**.
- **Matrix** (Haiku, `-p`, tools counted from initialization message):

| Claude Code | Entrypoint | Additional | `claude-artifacts` tools |
|---|---|---|---|
| 2.1.333 | each | `CLAUDE_CODE_ARTIFACT=1` | 0 |
| 2.1.340 | `sdk-ts`, `sdk-cli`, `cli` | – | 0 |
| 2.1.340 | `sdk-ts` | `enableArtifact: true` in the settings, or `CLAUDE_CODE_HOST_GUARDS_ARTIFACTS_MCP=1` | 0 |
| 2.1.341 | `sdk-ts` | – | 0 |
| 2.1.341 | `sdk-ts` | `CLAUDE_CODE_ARTIFACT_TOOLSET=1` or `CLAUDE_ARTIFACT_HOST_GRANT=1` | 0 |
| 2.1.341 | `sdk-ts` | **`CLAUDE_CODE_ARTIFACT=1`** | **41** |
| 2.1.341 | `claude-vscode` | – | 41 |

Neither with `CLAUDE_CODE_ARTIFACT=1` nor with `claude-vscode` did the `mcp__ide__*` tools or an built-in Artifact tool come along.

- **About ACP.** `CLAUDE_CODE_ARTIFACT=1 go run ./spike/m0 -agent "npx -y @agentclientprotocol/claude-agent-acp@0.117.0" -model haiku -approve allow_once`: The invocation of `list_artifacts` was processed as a `tool_call` `"claude-artifacts: list_artifacts"`, without a permission request for reading, and the response named the title of an artifact.
- **Via sulky** (Disposable `SULKY_HOME`, `[harness.claude] env = { CLAUDE_CODE_ARTIFACT = "1" }`, Adapter 0.117.0, Mode `auto`): In `events.jsonl` the call `mcp__claude-artifacts__list_artifacts`, the response, and `stopReason: end_turn` are present. During the Claude Code execution, `CLAUDE_CODE_ARTIFACT=1`, the built-in `CLAUDE_CODE_ENABLE_TODO_TOOLS=1` and `CLAUDE_CODE_ENABLE_TASKS=1` were set, and the entrypoint remained `sdk-ts`. `sulky project check` did not object.
- **Not tested:** Writing (`publish_*`, `edit_version`): whether it arrives in the Inbox as a permission request under `approvals = "ask"`.
- **Sulky run instructions:** The built-in `[harness.claude]` sets `CLAUDE_CODE_ARTIFACT=1` and pins adapter 0.120.1 (see [Update to adapter 0.120.1](#update-to-adapter-01201)). The risk is accepted: an update may rename or remove the switch, in which case only the tools will be missing. It is not necessary to appear as `claude-vscode`.
- **Adapter 0.113.0 → 0.117.0** (Release notes reviewed): The protection against a second writer (0.116, `data.reason` `thread_active_writer`) applies only to clients that authenticate with `sessionWriterGuard`; sulky does not do this, so `in_use_reason` remains empty. "Steer at the next tool boundary" (0.117) affects prompts mid-turn that sulky holds back. In `auto` mode, Claude can now request permission when it cannot verify an action (0.117); such requests land in the Inbox like all other permission requests. Version 0.114 denies startup if Claude encounters an invalid settings file that it has skipped.

## Samples (Adapter 0.117.0, Claude Code 2.1.341, Haiku)

- **Artifacts under `ask`:** Reading tools and `guide` run without prompting. The writing tool is named `publish_version` (not `publish_*`) and appears as a `session/request_permission` with `toolCall.kind: "other"`, title `claude-artifacts: publish_version`, `_meta.claudeCode.toolName: "mcp__claude-artifacts__publish_version"`, `mcpServer.source: "dynamic"`; options include `allow_once`, `allow_always` ("don't ask again for Publish Version commands"), and `reject_once`. After `reject_once`, the call ends with `failed` and nothing is published. Policies thus apply via `mcp_tool_name` (`mcp__claude-artifacts__publish_*`). Haiku only counts a subset of tools on demand (excluding `publish_version`, `guide`, `list_artifacts`).
- **MCP-Call over 620 s:** A 720 s call (own `sleep` server, raw via ACP) ended without error, the turn concluded after 12 min 6 s with `end_turn`; 27 updates without status, largest gap 30 s. Claude invokes `ToolSearch` before the MCP tool: MCP tools are rolled back to 2.1.341 (deferred). `wait_max` 480 remains safe.
- **Background subagent via sulky:** Claude launched a general-purpose subagent in the background. `subagent_update` running (`capabilities.cancel: {}`) → `requires_action` → running → `idle`/`end_turn`; the invocation of its Bash command was placed in the inbox, `approve` resumed it, and the subsequently launched follow-up run (`_claude/origin` `task-notification`) returned the response. Bug in sulky: `report` immediately returned the response "Async agent launched successfully … agentId … output_file …" (internal metadata); the actual response came later as `agent_message_chunk` on the child session's session (`_meta.claudeCode.parentToolUseId`). The child session's session ID is the bare agentId; `files` and `tokens` remained empty. Cause (source code 0.117.0): The adapter suppresses the response only when the input of the `run_in_background: true` call indicates so; the Claude code launched the agent into the background without explicitly specifying this, and confirmation arrived as a `session_message` with `messageId` `…:reply`, while the child was still running. Each message carries its own `messageId`. sulky no longer treats a `:reply` prior to the child's `idle` state as a report, but as the last message sent by the child (fixed).

## Environment of the shell tool (Adapter 0.117.0, Claude Code 2.1.341, Haiku)

Probe: `spike/m0` with `SULKY_PROBE`, `SULKY_SESSION_ID`, `SULKY_TURN_FILE` and `GIT_CONFIG_COUNT=1`, `GIT_CONFIG_KEY_0=core.hooksPath`, `GIT_CONFIG_VALUE_0=/tmp/sk-probe-hooks` in the adapter's environment, disposable repo `/tmp/sk-probe-env`, one prompt: run `env | grep -E "^(SULKY_|GIT_CONFIG_)" | sort; git config --show-scope core.hooksPath; echo rc=$?` and reply with its output. `-model haiku`, mode `default`, `-approve allow_once`.

- All six variables reached the Bash tool's shell unchanged; `git config --show-scope core.hooksPath` answered `command /tmp/sk-probe-hooks`, `rc=0`. Cost of the probe: $0.008.
- **Implemented:** sulky's git hooks reach Claude's own `git commit` through the harness's environment (`supervisor.withGitHooks`, docs/model.md).

## Bash calls in the transcript (Adapter 0.114 to 0.117.1)

Observed in sulky's own `events.jsonl` logs of real sessions (no probe of its own; issue #2):

- **The call opens as "Terminal".** The `tool_call` is `{"name":"Bash","rawInput":{},"status":"pending","title":"Terminal","kind":"execute","content":[],"_meta":{"claudeCode":{"toolName":"Bash"}}}`. The command comes only in `tool_call_update`s: first `title` and `rawInput.command` with the `cd <dir> && …` Claude put in front, then a second with the bare command as `title`, `rawInput.description` and the description as `content` (before the command has run). An update with `_meta.claudeCode.toolResponse` (`stdout`, `stderr`, `interrupted`) follows, then the last one: `status: "completed"`, `rawOutput` (a string) and `content` with the output in a fence; that last update has no `title`, and neither has a `failed` one.
- **Longer fences.** The fence is ```` ```console ```` as a rule, ```` ````console ```` (four backticks) when the output holds ``` itself.
- **Cwd trailer.** After a command that left its working directory, the output's last line is `Shell cwd was reset to <dir>` (in `content` after a blank line inside the fence, in `rawOutput` after a single line break). Other notes can follow it (`[This command modified 1 file you've previously read: …]`, `[Output truncated (… bytes total): …]`), then it is not the last line.
- **Implemented:** the call's entry, and the session's summary while the call is its latest step, take the latest title (`Result.ToolTitle`); a `tool_failed` entry reads `failed <title>`; the output loses the fence (any length of backticks or tildes, closed by the same), a last `Shell cwd was reset to` line and a content that is only `rawInput.description`. Fake agent: `CLAUDEBASH`; tests `TestToolTitleFromUpdates`, `TestToolFailedNamesCall`, `TestToolOutputCwdTrailer`, `TestUnfenceLonger` (`internal/attention`), `TestClaudeBashTitle` (`internal/daemon`).
- **Command, exit and working directory per call** (2,860 Bash calls in sulky's own logs, no probe). The command is the last `rawInput.command` of the call (the title equals it; the opening title "Terminal" carries nothing). Where the first command began `cd <dir> &&`, Claude Code later repeats it without the prefix in 97 calls (the dir was the session's cwd in 84, a sub directory in 13); in 748 calls the `cd` to another directory stays. Only a `failed` update carries an exit code, as the first line of `rawOutput` (`Exit code 1`, `127`, …; the same text in `content`). A `completed` one carries none; exit 1 of `grep` and `diff` counts as no failure and is only worded in `_meta.claudeCode.toolResponse.returnCodeInterpretation` (`No matches found`, `Files differ`). A `failed` update without that first line never ran the command: `_meta.claudeCode.nonExecutionKind` is `permission-rule`, `automode-blocked` or `user-rejected`. `toolResponse.stderr` held only the cwd trailer in all 152 non-empty cases; `interrupted` was never true; a call that moved to the background answers `completed` with `backgroundTaskId`. The first frame of a call comes 0.2 to 5 s before its command is complete (Claude is still writing the arguments) and before the permission request when one is asked.
- **Implemented:** `Entry.command` (the last command, a leading `cd <dir> &&` moved to `cwd`), `exit_code` (only from a failed call's `Exit code N`; none on success), `started_ts` (the first frame that carries the command, moved to the answer of the call's permission request when it asked) and `ended_ts` (the completed or failed frame), in `attention/commands.go`. Not seen, needs a live probe: a command that times out or is interrupted (`sleep 20` with a 2 s timeout).

## Questions with choices (Adapter 0.117.0 and 0.120.1)

Source read in 0.117.0 and 0.120.1 (`dist/elicitation.js`, `dist/v1/acp-agent.js`); probed 2026-12-28 with 0.117.0, Haiku, `spike/m0 -caps '{"elicitation":{"form":{}}}'`, one prompt asking for a colour (cost $0.009).

- **The gate is the client capability.** Without `clientCapabilities.elicitation.form` the adapter passes `disallowedTools: ["AskUserQuestion"]`, which is why the 0.113.0 probe never saw the tool. With it, Claude calls `AskUserQuestion` (tool call `kind: other`, title "Asking for your input") and the adapter sends the client the request `elicitation/create` (ACP v1, stable; `@agentclientprotocol/sdk` 2.14.0):

  ```json
  {"mode":"form","sessionId":"…","toolCallId":"toolu_…","message":"Which colour should the button be?",
   "requestedSchema":{"type":"object","properties":{
     "question_0":{"type":"string","title":"Button colour","oneOf":[
       {"const":"Red","title":"Red","description":"Make the button red."}, …]},
     "question_0_custom":{"type":"string","title":"Other","description":"Type your own answer, or add a note to the option you chose above (optional)."}}}}
  ```

- **Shape.** One field `question_<n>` per question: single choice as `type: string` with `oneOf`, multiple choice as `type: array` with `items.anyOf`; `const` is the option label, `description` its secondary text, a `preview` travels in `_meta["_claude/askUserQuestionOption"]`. Each question has a free-text companion `question_<n>_custom` ("Other"). Nothing is required; with one question `message` is the question, with several "Please answer the following questions." and each field carries its question as `description`.
- **Answer.** `{action: "accept", content: {question_0: "Green", question_0_custom: "…"}}` (a multi-select answer as a string array); `decline` and `cancel` also exist. The adapter folds the answer into the tool's `updatedInput`, so Claude reads it as the tool result in the same turn. The request blocks the turn like a permission request; a cancelled turn or closed session withdraws it with `$/cancel_request`.
- **Refused by the client** (the probe: `-32601 method not supported by client`), the tool call fails ("Could not present the question to the user"); Claude retried once and then asked in plain text.
- The same capability also forwards MCP servers' elicitations (`onElicitation`) and Claude Code's own confirm dialogs as form elicitations.

- **Answers, probed 2026-12-29** (0.117.0, Haiku, `spike/m0 -elicit`): `accept` with `{"question_0": "Red"}` completes the tool call and Claude uses the answer. `decline` completes it with "The user did not answer the questions"; `cancel` fails it with "Tool use aborted". Each time Claude says so and the turn ends with `end_turn`.
- **A harness that dies with the question open** (SIGKILL 12 s after the prompt): after `session/resume` nothing asks again; asked, Claude says the question was interrupted. An open permission request behaves the same: not asked again, the command never ran.

### MCP servers' elicitations (Adapter 0.120.1)

Probed 2027-01-01 with 0.120.1, Haiku, `spike/m0 -mcp echo=<mcpecho> -caps '{"elicitation":{"form":{},"url":{}}}'`, the repo's test server `internal/acp/acptest/mcpecho` (tool `ask {variant}`), one prompt per variant ($0.005 each). Source read in `dist/elicitation.js`, `dist/mcp-oauth.js`, `dist/v1/acp-agent.js`.

- **Claude Code is the MCP client** and passes sulky's capability on: the server's `initialize` carries `capabilities.elicitation: {form: {}, url: {}}` (protocol `2025-11-25`).
- **A flat form** (string, integer with min/max, boolean, `oneOf` enum, one required) arrives unchanged, **with no `toolCallId`, no `_meta` and no server name**:

  ```json
  {"mode":"form","sessionId":"…","message":"mcpecho needs a few details to continue.",
   "requestedSchema":{"type":"object","properties":{"confirm":{"type":"boolean",…},"count":{"type":"integer","minimum":1,"maximum":9,…},
     "name":{"type":"string",…},"region":{"type":"string","oneOf":[{"const":"eu","title":"Europe"},…]}},"required":["region"]}}
  ```

  The SDK's `ElicitationRequest` has `serverName` (and `title`/`displayName`/`description` from `_meta['anthropic/permissionDisplay']`); `mcpElicitationToCreateRequest` drops them. The MCP tool call (`mcp__echo__ask`, title "echo: ask", `_meta.claudeCode.toolName`, status `pending`) was open when the request came and completed after the answer: that call is the only way to tell the server.
- **Answers reach the MCP server as sent:** `accept` with its `content`, `decline`, `cancel`. A client error makes the adapter answer `cancel` (its source: only the person's own refusal is `decline`).
- **A nested form never reaches the ACP client:** Claude Code's MCP client rejects the schema itself with `-32602 Invalid elicitation request` to the server; the tool call fails.
- **A message-only form** (`properties: {}`) arrives as such: a yes/no confirmation, `accept` with no content or `decline`.
- **Mode `url`** goes out only to a client that announces `elicitation.url`; otherwise the adapter answers `cancel` itself. With it: `{"mode":"url","sessionId":"…","message":"Sign in to mcpecho to continue.","url":"https://…","elicitationId":"mcpecho-url-1"}`. After `accept`, the server's `notifications/elicitation/complete` arrives at the client as the notification `elicitation/complete {"elicitationId":"mcpecho-url-1"}`; the tool call completed after it.
- **MCP OAuth** (source only, no OAuth server at hand): with `elicitation.url`, the adapter signs in every MCP server Claude reports as `needs-auth` after session setup, outside any turn, as a url elicitation "Authenticate with MCP server <name>" with `elicitationId` `mcp-oauth-<uuid>`. Claude Code runs the localhost callback listener itself; the adapter sends `elicitation/complete` once the server's status changes (10 min timeout). Without `url` these servers stay unauthenticated.
- **Claude Code's confirm dialogs** (source only, not triggered): `confirmWithUser` asks through AskUserQuestion's form with `toolCallId` `confirm_<uuid>`; no tool_use in the stream carries that id, and the adapter settles the tool call itself when answered. **The refusal-fallback dialog** (`request_user_dialog` of kind `refusal_fallback_prompt`) is a form with one field `choice`, consts `retry_fallback` and `cancelled`, no `toolCallId`.

## Resume (Adapter 0.117.0)

Probed 2026-12-29 with `spike/m0 -resume`, Haiku: one turn ("remember the word kiwi", mode `plan`), a new process, `session/resume` with the same id and `cwd`, a follow-up prompt.

- **No replay:** the answer came after 0.2–0.8 s with no `session/update` before it (`session/load` replays the history first). After it, unasked: `available_commands_update` (twice) and `session_info_update` with the title.
- **Answer:** `{sessionId, modes, configOptions}`, no `models`.
- **Context kept:** the follow-up answered "kiwi".
- **Options:** mode (`plan`, `default`) kept; **model not**: back to `opus` (the account's default), effort `high`. sulky sets the model again after a reclaim anyway (`Supervisor.setup`). The probe's turn after the resume ran on Opus because the probe did not set it.
- **Unknown id:** `-32002 Resource not found` with `data.sessionId`.

## Update to adapter 0.120.1

Probed 2026-12-30 with `claude-agent-acp@0.120.1`, Haiku, `spike/m0`; sulky pins it since that day (0.117.0 before). The rest of this file was found with earlier versions and has not been probed again; `make live HARNESS=claude` passed on 2026-12-30.

- **`initialize`:** the same `sessionCapabilities` (additionalDirectories, close, delete, fork, list, options, resume, status, systemPrompt, title) and the same other capabilities as 0.117.0.
- **Options:** model, effort, `ultracode`, mode; the `fast` option of 0.117.0 is gone, and a new session starts at effort `medium` (0.117.0: `high`).
- **Questions:** as with 0.117.0: the same form (`question_0` with `oneOf`, `question_0_custom`); `accept` gives the answer, `decline` "The user did not answer the questions", `end_turn`.
- **Resume:** as with 0.117.0 (no replay, context and mode kept, answer `{sessionId, modes, configOptions}`); the model came back as `sonnet` this time, not the Haiku the session ran on.
