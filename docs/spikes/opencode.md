# OpenCode over ACP

The probe used OpenCode 2.2.7 (`opencode acp`, Homebrew) with the locally configured OpenAI-compatible provider. The comparison used `claude-agent-acp@0.113.0`. The ACP probe ran with `-agent "opencode acp"` and `-mcp name=/path`, using the `internal/acp/acptest/mcpecho` test server.

## Handshake and Session

- `initialize`:
  - `agentInfo = {name: "OpenCode", version: "2.2.7"}`, `loadSession: true`
  - `sessionCapabilities`: list, resume, close, delete, fork, additionalDirectories
  - `mcpCapabilities`: http (no sse)
- `authMethods = [opencode-login]`. The provider access is managed by OpenCode itself; sulky reports `auth = "provider"`.
- `session/new`:
  - Session IDs of the form `ses_…`.
  - `configOptions`: `model` (provider/model IDs), `effort` (low/medium/high/default), `mode` (**build**/plan; not `default`/`auto` like with Claude)
  - Session options (OpenCode 2.2.7): no field `modes`. The response to `session/set_config_option` is the complete list `{configOptions: [...]}`. Unrequested `current_mode_update` or `config_option_update` did not occur. A mode change during a turn (`plan` → `build`) was immediately accepted. The mode does not affect permissions: permissions are enforced by OpenCode via `OPENCODE_CONFIG_CONTENT`.
- Responses come as `agent_thought_chunk` and `agent_message_chunk`. A turn ends with `stopReason` and additionally `usage`.

## Instructions (§8.3)

- **OpenCode** reads `AGENTS.md` in the workspace.
- **Claude Code** (Agent-SDK in Adapter 0.113.0) reads `AGENTS.md` **in addition, independently**, without requiring `CLAUDE.md`. The detour `CLAUDE.md` = `@AGENTS.md` is no longer necessary, but does not cause any harm.
- Only own contents in `CLAUDE.md` are problematic, since it only detects Claude. `sulky project check <p>` and the session start warn against this.

## MCP

- Both harnesses start the stdio MCP servers passed via `session/new` and invoke their tools. The log from `mcpecho` shows `client=opencode` and `client=claude-code`.
- The MCP configurations specific to the harness are not required.

## Permission requests

- **OpenCode does not request permission by default:** According to its own configuration, `edit`/`bash` is permitted.
- `OPENCODE_PERMISSION` does not take effect.
- `OPENCODE_CONFIG_CONTENT='{"permission":{"edit":"ask","bash":"ask","webfetch":"ask"}}'` takes effect per process, without modifying `opencode.json`. Then comes `session/request_permission`:
  - `options`: `once`/`always`/`reject` with `kind` `allow_once`/`allow_always`/`reject_once`. The choice based on `kind` thus matches.
  - `toolCall.rawInput` uses `path` (not `file_path`); `PolicyInputFrom` takes into account both.
- **MCP-Tools in OpenCode:** Runs without permission request, because the permission configuration above does not cover them. Claude also requests permission for MCP-Tools when `default` is specified.
  - Update (only documentation and schema from opencode.ai, not live verified): Newer OpenCode versions include a `permissions` array (`{action, resource, effect}`, wildcard `*`, the most specific matching rule applies), which appears in MCP tools as `<server>_<tool>`; the old `permission` object is deprecated. A `{"action": "*", "effect": "ask"}` would prompt for every read operation; a more specific form (default allowed, `edit`/`bash`/`webfetch` and `<server>_*` operations require prompting) would require the names of the MCP servers, which vary by project. Whether version 2.2.7 already supports this array remains unclear. Until a live test was conducted, sulky (`[harness.*] ask_skips_mcp`, implemented for OpenCode) issued a warning at startup and during `project check` when `approvals = "ask"` and MCP servers are present. Superseded by [MCP Permission Requests via Rules](#mcp-permission-requests-via-rules-opencode-251) below, which has live verified results for 2.5.1.
- **Implementation in sulky:** Project setting `approvals = "ask"`, translated per Harness. Claude receives `ask_mode = "default"`, OpenCode gets `ask_env = {OPENCODE_CONFIG_CONTENT = …}`. Both are preconfigured by default and can be overridden in `[harness.*]`.

## Continue

- `session/load` in a new process replays the run again (`user_message_chunk`, …), the response comes after 0.3 s.
- `opencode --session <id>` or `opencode run --session <id> "…"` in the same `cwd` resumes the session. Thus, `resume = "cd {cwd} && opencode --session {id}"`.

## Process model

- `opencode acp` starts a dedicated `opencode serve --stdio` and uses the background service (`opencode serve --service`) in parallel.
- The environment variables of the sulky-shim affect the stdio server; `OPENCODE_CONFIG_CONTENT` works accordingly.

## Subagents (OpenCode 2.2.7)

Tested with "Use the task tool to start a subagent that runs ls …":

- The start is a `tool_call` of type `think`, titled `"subagent"`, with `rawInput {agent: "general", description, prompt}`. The call remains `in_progress` until the subagent completes; only then does it transition to `completed`, including `rawOutput.metadata.sessionID` (the child session) and the result as text. Unlike with Claude, the subagent runs in turn, not in the background.
- The Subagent's tool calls occur within the same ACP session, with `_meta["opencode/child-session"] = {id, parentID, depth, title}`: `id` is the child session, `parentID` is the current session (not the ID of the initial call), `title` matches the `description` of the start. Their titles carry the prefix "<description>: ".
- Assignment to the start invocation is therefore done via the title (i.e. the only currently running start), not via an ID.

## Subagents (OpenCode 2.4.5)

OpenCode 2.4.5 (`opencode acp`, model `netways-qwen/Qwen/Qwen3.6-27B`, the only configured one), disposable directory `/tmp/sk-subprobe`, a nested run (A shall start B) and a background run with `sleep 10; ls`.

- **Changed since OpenCode 2.2.7: Subagents now always run in the background.** The description of the `subagent` tool states: "Subagents always run in the background: the call returns immediately with a sessionID, and you receive a `<background-result kind="subagent">` message each time the child goes idle." The start (`tool_call` with `name`/`title` "subagent", type `think`, `rawInput {agent, description, prompt}`, optionally including `model` and `sessionID` for a follow-up task with the same Subagent) is completed after about 1 second, returning `rawOutput.metadata {sessionID, status: "running", truncated}` and the text "The subagent is working in the background (sessionID: …)". The response to `session/prompt` follows immediately thereafter (3–4 seconds).
- **Without additional capability**, the child's updates occur only as long as the turn is open: via a regular `session/update` to the parent session with `_meta["opencode/child-session"] {id, parentID, depth, title}`, now also including `agent_thought_chunk` and `agent_message_chunk`. After the turn ends, no further messages from the child appear, neither tool calls nor termination signals.
- **Capability `clientCapabilities._meta["opencode/child-session-updates"] = true`:** OpenCode sends every update of the child session, including after the turn, as its own notification `opencode/session/child_update`:
  ```json
  {"rootSessionId":"ses_…WY518","childSessionId":"ses_…SACre","parentSessionId":"ses_…WY518","depth":1,
   "title":"Count .txt files after sleep","type":"status","status":"created"}
  … "type":"status","status":"running"
  … "type":"update","update":{"sessionUpdate":"tool_call","toolCallId":"ses_…SACre:chatcmpl-tool-…",
     "title":"Count .txt files after sleep: shell","kind":"execute",…,"_meta":{"opencode/child-session":{…}}}
  … "type":"status","status":"completed"
  ```
  Thus, there are start (`created`, `running`), end (`completed`, here after 16.7 s, the response to the prompt arrived after 4.2 s), thoughts, messages, and the child's tool calls. The tool call IDs of the child carry the prefix `<child-session>:`, and the titles carry the prefix `<title>: `.
- After completion, OpenCode wakes up the main agent with the "background-result": a self-launched run with thoughts and response, **without** `session/prompt` and **without** final `usage_update`. Unlike in Claudes `_claude/origin`, the end of this run is not detectable through ACP.
- With several subagents, the main agent is woken per finished subagent while the others still run (seen with OpenCode and Qwen 3.6 27B, three parallel subagents): its `agent_message_chunk`s alternate with the running children's `child_update`s chunk by chunk. Every chunk of one answer carries the same `messageId` (`msg_…`), each wake-up a new one. sulky's transcript joins the chunks of one `messageId` across the children's entries; before that, the answer fell apart into one entry per chunk (a Markdown table became a list of fragments).
- Nesting: The subagent (Agent `general`) had no subagent tool ("no task tool available") and performed the work itself. `depth` was always 1.
- Token, costs, and model per child: none. The `usage` from `session/prompt` and `usage_update` (cost 0 when using the own provider) applies to the parent session. The child's model is only available in `rawInput.model` if the agent sets it.
- Permission requests in the child were not triggered, so not exercised.
- **Consequence for sulky:** The start invocation is now immediately `completed` as in Claude's background start; the previous assumption that "it runs in the turn" no longer holds. Without the capability, sulky sees nothing from the subagent after the turn; with it, a handler for `opencode/session/child_update` (an unknown notification previously ignored by the folding logic) is required.

## Attachments, Slash-Commands, Todo

- **Attachments in prompt:** `image`, `resource` (embedded) and `resource_link` as practiced with Claude: all three understood (local default provider with image capability). `promptCapabilities`: `image`, `embeddedContext`.
- **Slash-Commands:** `available_commands_update` lists `init`, `review`, `goal`, `compact`. `/compact` as prompt text works: two `session_info_update` with `_meta["opencode/compaction"] = {status: "started" | "completed", reason: "manual"}`, then `end_turn`.
- **Todo:** No todo tool in this environment, no `plan` update; the list came as text.

## Edits and Costs

Two short turns with edits in `/tmp/sk-probe` using a free model (`opencode/deepseek-v4.1-flash-free`; the format does not depend on the model):

- An edit is a `tool_call` of type `edit` with empty `rawInput`, followed by an update `in_progress` with `rawInput: {path (relativ), oldString, newString}` and `locations: [{path}]` (absolute, without line number).
- The `completed` update carries `content: [{type: "content", text: "Edited notes.md (1 replacement)"}, {type: "diff", path, oldText, newText}]`, where `oldText` and `newText` represent the **entire file** before and after the edit, and `rawOutput.metadata.files: [{file, patch, status: "modified", additions, deletions}]` using a Unified Diff (`@@ -1,3 +1,3 @@`).
- Thus, OpenCode also provides file and line-range updates per edit call, in a different form than Claude (`structuredPatch` there, patch text here). A parser for both reads Unified Diff or hunks; the rest (snapshots per turn) is harness-neutral.
- **Limit errors (2.4.5, read from the binary, not observed):**
  - A failed prompt answers -32603 `"Internal error: <message>"` with `data = {service: "session", errorName, status?, retryAfterMs?}`.
  - The limit names are `provider.rate-limit`, `provider.quota`, `provider.free-limit`, `provider.budget-limit`, `provider.model-budget-limit`, `provider.go-limit`, `provider.chatgpt-limit` and `provider.chatgpt-workspace-limit`. `provider.auth` answers -32000.
  - sulky classifies by `errorName` (`acp.Error.IsLimit`), shows the message without the prefix, and takes the reset time from `retryAfterMs` counted from when the error arrived.
  - Fake agent: `RATELIMIT:opencode`.
- `usage_update` has `used`, `size` (200 000) and `cost` (here 0). OpenCode does not report plan limits; costs still accrue per turn as before. sulky keeps a reported cost of 0 as reported, and stores `usage.thoughtTokens` of each turn (`session_turn.thought_tokens`). OpenCode counts it apart from `outputTokens` (2.4.5: 66331 + 0 + 0 + 1828 + 643 = 68802 = `totalTokens`), so sulky adds it to the output tokens it records; with the turn's duration it gives the output speed in `project.usage`.
- In this run, OpenCode did not request approvals: It ran without `OPENCODE_CONFIG_CONTENT`, which sulky requires for `approvals = "ask"` (`ask_env`). The approval question here is irrelevant, as approvals were already verified above.

## Acceptance M5 (§17)

A workspace, `approvals = "ask"`, `AGENTS.md` with passphrase, `mcpecho` as the project MCP:

| Harness | Permission request | Response |
|---|---|---|
| Claude Code (Haiku) | one for the MCP tool | `TANGERINE MCP-MARKER-PLUM` |
| OpenCode (Standard-Provider), subsequently in the same workspace | – | `TANGERINE MCP-MARKER-PLUM` |

A write attempt from OpenCode ("notes.txt") landed as a permission request in the Inbox and was approved via `sulky approve`.

## Forks, modes, plans and references (OpenCode 2.2.7)

OpenCode 2.2.7, Model `opencode/deepseek-v4.1-flash-free`, temporary repository `/tmp/sk-spike-d`, `spike/m0 -agent "opencode acp"` with the new switches (see `claude-code.md`).

**Fork.** `session/fork` works (5 ms) and copies the **entire** session: Response `{sessionId: "ses_…", configOptions}` (no `modes`), the fork retained knowledge of "one" and "two". According to the source code, the ACP component only calls `session.fork({sessionID})`: `cursorId` and `configOptions` are ignored, `cursor_update` does not send OpenCode (even when using `session.cursors`), and `sessionCapabilities.options` is missing. The own server knows `fork({sessionID, before: messageID})` (the TUI offers "Fork session" from a message onward) and "Revert", but neither is available via ACP. The source model (set via `set_config_option`) persists in the fork. No replay occurs after the fork.

**Modes.** No `modes` field; the `mode` option (named "Session Mode", category `mode`) selects the agent: `build` ("The default agent. Executes tools based on configured permissions.") and `plan` ("Read-only agent for exploring the codebase and planning work before implementation."); custom primary agents from the config would be added additionally. `session/set_mode {modeId: "plan"}` is accepted (response `{}`), followed by **no** further update – in contrast, `set_config_option` returns the full list. When the agent changes on the server (event `session.agent.selected`, e.g. from the TUI), the ACP component sends a `config_option_update` with the full list and the new `mode` (source code). In the `plan` agent, the model wrote the plan as text and requested a switch to build; there is no release mechanism to leave the plan.

**Plan entries.** None: The ACP component does not recognize `plan`/`plan_update` (not present in Binary), `todowrite` is an experimental tool (can be disabled in the config, disabled by default) and appears only as a regular tool call. Rechecked 2027-01-01 with OpenCode 2.5.1 (default model, `-caps '{"plan":{}}'`, a prompt asking for a three-step checklist with the todo tool): the model said it has no todo or planning tool and wrote the checklist into its answer as text; no plan frame. None of sulky's 93 OpenCode sessions has one either.

**Line range as reference.** A `resource_link` becomes a file segment (`url` = URI, `filename` = `name`); OpenCode attaches the **entire** file (as a Tool-Call `read`, "Read file …, lines 1-30").

| `uri` | `name` | Response |
|---|---|---|
| `file:///…/tax.ts#L15-L24` | `tax.ts:15-24` | 15–24 (the model reads the name) |
| `file:///…/tax.ts#L15-L24` | `tax.ts` | 1–30: the fragment is ignored |
| `file:///…/tax.ts?start=15&end=24` | `tax.ts` | "no lines specified" |

Only an embedded `resource` with `#L<n>` in the URI is evaluated: `[<path>:<n>] | <text>` (source text, only the first line).

**Permissions in agent `build`** with `OPENCODE_CONFIG_CONTENT='{"permission":{"edit":"ask","bash":"ask","webfetch":"ask"}}'`: Edit and Write both appear as `kind: "edit"`, options `once`/`always`/`reject` (`allow_once`/`allow_always`/`reject_once`):

```json
{"toolCall":{"name":"edit","kind":"edit","title":"/tmp/sk-spike-d/notes.txt",
  "locations":[{"path":"/tmp/sk-spike-d/notes.txt"}],
  "rawInput":{"path":"/tmp/sk-spike-d/notes.txt","oldString":"OK","newString":"ok"},
  "content":[{"type":"diff","path":"…","oldText":"OK\n","newText":"ok\n"}]},
 "options":[{"optionId":"once","kind":"allow_once","name":"Allow once"},
  {"optionId":"always","kind":"allow_always","name":"Always allow"},
  {"optionId":"reject","kind":"reject_once","name":"Reject"}]}
```

A write outside the `cwd` (`/tmp/sk-spike-outside2.txt`, `name: "write"`) looks identical. The paths are absolute but **not resolved** (`/tmp/…`, Claude reports `/private/tmp/…`).

## Samples: Permission requests in the child, duplicate updates (OpenCode 2.4.5)

OpenCode 2.4.5 (`opencode acp`, Model `netways-qwen/Qwen/Qwen3.6-27B`), `OPENCODE_CONFIG_CONTENT='{"permission":{"edit":"ask","bash":"ask","webfetch":"ask"}}'` (sulky’s `ask_env`), disposable repository `/tmp/sk-probe-d` (removed), `spike/m0 -agent "opencode acp" -approve allow_once -linger 60s`, once with and once without `-caps '{"_meta":{"opencode/child-session-updates":true}}'`. Task: a subagent shall execute `ls -la` on its own; a third run with capability: first `sleep 8`, then `ls`, so that a permission request is securely granted after the turn.

**No duplicate updates.** In no run did a `session/update` with the `sessionId` of the child appear.

- With the ability, everything comes from the child only as `opencode/session/child_update` (status, thoughts, messages, tool calls). No single `session/update` from the parent session carries `_meta["opencode/child-session"]`; thus, nothing is duplicated.
- Without the ability, the child's work arrives (OpenCode 2.4.5) as `session/update` with the **parent**-`sessionId` and `_meta["opencode/child-session"] {id, parentID, depth, title}`, only as long as the turn is open.

**Permission request in the child.** It appears as a regular `session/request_permission` with the **parent** session (unlike Claude, which refers to the child session), even after the turn:

```json
{"jsonrpc":"2.0","id":0,"method":"session/request_permission","params":{"sessionId":"ses_daa5fea77ffeafZATpdlwmh2wq",
  "toolCall":{"toolCallId":"ses_daa5fe440ffezYjCQVB7RMNmiW:chatcmpl-tool-a0d1de0ccc3c712b","name":"shell","title":"ls",
    "kind":"execute","status":"pending","locations":[{"path":"/tmp/sk-probe-d/w"}],
    "rawInput":{"command":"ls","cwd":"/tmp/sk-probe-d/w"},
    "_meta":{"opencode/child-session":{"id":"ses_daa5fe440ffezYjCQVB7RMNmiW","parentID":"ses_daa5fea77ffeafZATpdlwmh2wq","depth":1,"title":"Run sleep 8 then ls"}}},
  "options":[{"optionId":"once","kind":"allow_once","name":"Allow once"},{"optionId":"always","kind":"allow_always","name":"Always allow"},
    {"optionId":"reject","kind":"reject_once","name":"Reject"}]}}
```

- The `toolCallId` is the same as that of the tool call in the `child_update` (prefix `<child-session>:`); preceding it is a `tool_call_update` `in_progress` with the same `rawInput`. The request title is the raw command (e.g., "ls"), without the prefix "<title>: " from the updates. The fields `name`, `kind`, and `rawInput.command` are identical to those in parent grants; thus, the same rules apply.
- Temporal: the first permission request (`sleep 8`) occurred 0.1 s after the response to `session/prompt`, the second (`ls`) 8.6 s later, both without an open prompt. After `once`, the command executed, the child reported `completed`, then OpenCode woke up the main agent (response without `usage_update`, as in "Subagents (OpenCode 2.4.5)").
- A "waiting for permission" status of the child does not appear; `child_update` knows only `created`, `running`, `completed`.

**Sulky Run Instructions:**

- The assignment via `_meta["opencode/child-session"]` (as in tool calls without the ability) also applies to permission requests; the `sessionId` of the request is not helpful. A child's permission request without an open prompt must not trigger a new run of the main agent if the child is being tracked via `child_update`.
- The fake agent does not cover this: `SPAWN` with `PERMIT` should query the child (parent `sessionId`, `toolCallId` `<child>:<id>`, `_meta["opencode/child-session"]`, plain title, with the ability to respond after the prompt), accompanied by a daemon test: permission grant in the inbox via the subagent, session not "running", after the child's decision marks as `completed`.

## MCP tool duration (OpenCode 2.4.5)

OpenCode 2.4.5 (`opencode acp`), Model `opencode/deepseek-v4.1-flash-free`, `spike/m0 -mcp sleep=<path>` with a disposable stdio server, whose only tool is `sleep {seconds}` which responds after N seconds (none of this is available in the repo). Question: how long may a single `tools/call` block (for the planned MCP tool `wait`).

- **No limit up to 620 s.** Calls with durations of 30, 90, 150, 330, and 620 s all returned successfully (`DONE after <n>s`); the longest turn lasted 10 min 26 s. No approval request (`-approve allow_once`) was ever needed. Further probing was not performed.
- **The invocation appears as `execute`.** OpenCode executes MCP tools through its "Code Mode" (Schema: "Expose this server's tools through Code Mode. Defaults to true"): a `tool_call` `execute` (`kind: other`), a `tool_call_update` `in_progress` at the start and `completed` at the end, with **nothing in between**. The gap in the log represents the full duration of the invocation (150 s for `sleep 150`, 330 s for 330).
- **Progress notifications do not help in this case.** The `tools/call` includes `_meta {"ai.opencode/sessionID": …, "progressToken": 2}`; the server sends `notifications/progress` every 10 seconds, yet nothing changes in the ACP stream (largest gap: 90 s during `sleep 90`).
- **Screwdrivers.** The MCP configuration of OpenCode includes `timeout` (ms, default 5000, "Timeout in ms for MCP server requests"); it applies only to servers from OpenCode's own configuration and does not impose limits on tool invocations. Servers from `session/new` do not receive this setting.
- **Sulky run behavior:** `wait` is here safely guaranteed for at least 600 s. Due to the silence in the log, a long `wait` in OpenCode is considered a session without events: after `stalled_after` (default 10 min), it will be marked as `stalled`. A cap significantly below this value prevents this occurrence.

## What an MCP Call in Code Mode Reports (OpenCode 2.4.5)

OpenCode 2.4.5, Model `opencode/deepseek-v4.1-flash-free`, a disposable server `sulky` with a tool `wait {workspaces, timeout_s}` (none of this is in the repo). Question: what does the Fold use to detect a call to sulky's tools and their arguments (`attention.SulkyCall`)?

- **The `tool_call` says nothing.** `name`/`title` "execute", `kind: other`, `rawInput {}`.
- **An update brings the code.** `rawInput.code` is JavaScript, for example `const r = await tools.sulky.wait({ workspaces: ["tax-tests", "docs"], timeout_s: 5 }); return r;`. The model typically writes arguments as literals, but can also use variables and invoke multiple tools within a single `execute`.
- **The completion lists the calls.** In `completed`, `rawOutput.metadata.toolCalls` contains `[{tool: "sulky.wait", status, input: {…}}]`; the content text is the return value of the code, not necessarily the tool's response.
- **Flow for sulky:** The fold reads from the code `tools.sulky.<tool>(…)` and the first argument as a JS literal (`jsArgs`); `metadata.toolCalls` takes precedence if it is present. If the argument is not a literal, the input remains unknown: such a `wait` does not process any incoming messages. Among multiple sulky calls within a single `execute`, the first one is counted. Older versions without Code Mode refer to the tool as `sulky_<tool>`.

## MCP Permission Requests via Rules (OpenCode 2.5.1)

Live verified with `opencode acp`, model `opencode/deepseek-v4.1-flash-free`, `mcpecho` as Server `mcpecho`. `OPENCODE_CONFIG_CONTENT` was either the new array `{"permissions":[{"action":"*","resource":"*","effect":"allow"},{"action":"edit","resource":"*","effect":"ask"},{"action":"bash","resource":"*","effect":"ask"},{"action":"webfetch","resource":"*","effect":"ask"},{"action":"mcpecho_*","resource":"*","effect":"ask"}]}` (the schema requires `resource`) or the outdated object `{"permission":{"edit":"ask","bash":"ask","webfetch":"ask","mcpecho_*":"ask"}}`.

- **Both forms behave the same:** A read operation proceeded without a request, an edit and the MCP tool triggered a request. Without the rule `mcpecho_*`, the MCP tool operated without a request.
- **Reject:** A reject on an edit ended the turn with `cancelled`. A reject on the MCP call ended the `execute` with `completed`, and the model indicated that it had been rejected.
- **Service:** 2.5.1 includes a background service (`opencode service`); `opencode acp` runs independently and reads configuration from the environment. The service is not revalidated with an ongoing service.

**Implications for sulky (built-in):** `[harness.opencode] ask_mcp_env` sets per MCP server in the session `{"permission":{"<server>_*":"ask"}}` into `OPENCODE_CONFIG_CONTENT` (`config.AskEnvFor`); the outdated `permission` object is selected because OpenCode has no defined version, and the object structure works consistently across versions (the array `permissions` also applies to version 2.5.1). The servers include those of the project plus sulky's own `sulky`, if the session receives it. The permission request for an MCP call is handled by the code-mode wrapper (`execute`, `rawInput.code` as in `tools.mcpecho.whoami({})`): sulky reads `tools.<server>.<tool>` invocations from the code; when exactly one such invocation exists, policies apply to `<server>.<tool>`, and the inbox refers to it as `mcpecho: whoami` with the code as detail; otherwise, human judgment decides. An rejected call, which OpenCode still reports as `completed`, is counted as a failure. `ask_skips_mcp` only applies if no valid `ask_mcp_env` is available.

**Live tests** (OpenCode 2.5.1, Model `opencode/deepseek-v4.1-flash-free`, `make live`, `internal/live/opencode_test.go`): Under `approvals = "ask"`, OpenCode requested input prior to writing (`edit`, title "edit a.txt"), prior to `bash`, prior to `webfetch` (`fetch`, "fetch https://example.com"; rejected, the turn proceeded), and prior to sulky’s `pr_status` in code mode (title "execute", type `other`, sulky in details). The command's output appeared in the transcript (`rawOutput.output`). An `ask_env` without an MCP rule in a project featuring its own MCP server triggers the warning in `project check`.

**Multiple sulky invocations in a single `execute`:** sulky now reads every call to `tools.sulky.<tool>(…)` in the code (and every entry in `rawOutput.metadata.toolCalls`), treating the first as the primary call and the rest as part of `SulkyCall.more`; each `wait` under it retains its workspaces from the inbox. The status and response apply to the entire `execute`. Observed in live execution (`TestOpenCodeCodeModeSulky`): `pr_status` and `harnesses` within an `execute`, both read.

## Environment of the shell tool (OpenCode 2.4.5)

Probe: `spike/m0` with `SULKY_PROBE`, `SULKY_SESSION_ID`, `SULKY_TURN_FILE` and `GIT_CONFIG_COUNT=1`, `GIT_CONFIG_KEY_0=core.hooksPath`, `GIT_CONFIG_VALUE_0=/tmp/sk-probe-hooks` in the adapter's environment, disposable repo `/tmp/sk-probe-env`, one prompt: run `env | grep -E "^(SULKY_|GIT_CONFIG_)" | sort; git config --show-scope core.hooksPath; echo rc=$?` and reply with its output. `-agent "opencode acp"`, model `opencode/deepseek-v4.1-flash-free`, mode `build`.

- All six variables reached the shell tool unchanged; `command /tmp/sk-probe-hooks`, `rc=0`.
- **Implemented:** sulky's git hooks reach OpenCode's own `git commit` through the harness's environment.

## Shell calls (OpenCode 2.5.1 and 2.4.5)

Observed in sulky's own `events.jsonl` logs (146 `shell` calls, no probe). `name: "shell"`, `kind: execute`. The opening `tool_call` (`pending`, title "shell") carries only `rawInput {cwd}` and `locations`; the update within 20 ms is `in_progress` with `rawInput {command, cwd[, timeout]}` and the command as `title`. The `completed` update has the output as a `content` text block and `rawOutput {metadata {status, truncated, exit}}`; `metadata.exit` is the exit code, and the status stays `completed` also for a non-zero exit (6 x 1, 1 x 28), with a second block `Exit code: N` after the output. A command past its timeout (120 s default) moves to the background: `metadata {status: "running", pid, shellID}`, no `exit`, text "Command moved to the background (shell ID: …)". No description input, no separate stderr. Not seen: the order of an approval request and the `in_progress` update (no log of a session with approvals on).

- **Implemented:** `Entry.command`, `cwd` (`rawInput.cwd`, relative to the workspace), `exit_code` (`metadata.exit`; none while `metadata.status` is `running`) and `ended_ts`; a non-zero exit on a `completed` call is not a failure.

## Questions with choices (OpenCode 2.5.1)

Probed 2026-12-28 with `opencode acp` 2.5.1, `opencode/deepseek-v4.1-flash-free`, `spike/m0`, one prompt asking for a colour, once with `-caps '{"elicitation":{"form":{}}}'` and once without.

- OpenCode's own `question` tool (`opencode.tool.question`) is offered either way (tool call `kind: other`, title `question`).
- **With `clientCapabilities.elicitation.form`** it becomes `elicitation/create`:

  ```json
  {"mode":"form","toolCallId":"call_…","message":"Questions","requestedSchema":{"type":"object","required":[],"properties":{
    "q0":{"type":"string","title":"Button colour","description":"Which colour should the button be?","oneOf":[
      {"const":"Red","title":"Red","description":"Make the button red."}, …]},
    "q0_custom":{"type":"string","title":"Button colour (other)","description":"Type your own answer"}}}}
  ```

  Fields `q<n>` and `q<n>_custom`; the question is the field's `description`, its header the `title`; nothing is required. **Refused by the client (`-32601`), OpenCode ends the whole turn with `stopReason: cancelled`** instead of asking in plain text.
- **Without the capability** the tool call fails at once and OpenCode asks in plain text; the turn ends with `end_turn`.

- **Answers, probed 2026-12-29** (`spike/m0 -elicit`): `accept` with `{"q0": "Red"}` completes the tool call and the turn goes on. **`decline` and `cancel` both fail the tool call and end the turn with `stopReason: cancelled`**, like a refused request.
- **A harness that dies with the question open** (SIGKILL 15 s after the prompt): after `session/resume` nothing asks again; asked, OpenCode says the question was cancelled. An open permission request (`OPENCODE_CONFIG_CONTENT` with `bash: ask`) behaves the same: not asked again, the command never ran.

- **MCP servers' elicitations** (probed 2027-01-01, `spike/m0 -mcp echo=<mcpecho> -caps '{"elicitation":{"form":{},"url":{}}}'`, the test server's `ask` tool). OpenCode's MCP client announces `elicitation: {form: {}, url: {}}` but **forwards nothing and answers nothing**: the Code Mode `execute` call stayed `in_progress` and the turn hung until the probe's 240 s timeout. An MCP server that asks for input blocks an OpenCode turn.

## Resume (OpenCode 2.5.1)

Probed 2026-12-29 with `spike/m0 -resume`, `opencode/deepseek-v4.1-flash-free`: one turn ("remember the word kiwi"), a new process, `session/resume`, a follow-up prompt.

- **No replay:** the answer came after 0.2 s with no `session/update` before it.
- **Answer:** `{configOptions}` only (no `sessionId`, `modes` or `models`).
- **Context kept** ("kiwi"); model, effort and mode (`build`) kept.
- **Unknown id:** `-32602 Invalid params: session not found: <id>`.
