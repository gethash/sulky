# Sessions, approvals and stops

What a session can be waiting for, how approvals and policies answer it, and how mode, model, effort and stops change what it may do.

## Session states and the inbox

sulky derives a session's state from the messages between it and the agent. The TUI uses one short word per state; the API and `sulky s show` use the raw name.

| TUI | Raw name | Meaning | In the inbox | What you can do |
|---|---|---|---|---|
| approval | `needs_approval` | the agent waits for permission to run a tool, or for the answer to a [question](#questions-with-choices) | yes | allow once, allow always, deny (`a`/`A`/`x`, `sulky approve`/`deny`); a question: choose and send, or skip (`a` opens the TUI's form, `x` skips; `sulky answer`) |
| error | `error` | the harness crashed or a request failed | yes | write to it (`p` brings the agent back and sends the prompt), reclaim (`R`), or dismiss with stop (`s`) |
| setup failed | `setup_failed` | the workspace's setup script failed (a workspace state, not a session state; `sulky status` shows it in the workspace's row and counts it in the project's line); also when the start held for a new workspace was refused (`sulky inbox` says START FAILED, the message is `start_failed`): the prompt stays held | yes | read the output (`sulky ws term <workspace> setup`), run it again (`u`, `sulky ws setup`); after START FAILED (the TUI: “agent did not start: `<error>`”) `u` and `sulky ws setup` only start the agent again with the held prompt, and a new start (`sulky s start`, a first prompt) replaces the held prompt and starts at once; `sulky ws new -p` stops with the error (the app: Agent did not start, Retry) |
| rate limit | `rate_limited` | the turn ended with a usage or rate limit | yes | prompt again once it resets: Claude reports when, and the inbox, `sulky status` and the notification show it; `sulky s prompt <workspace> --after-reset "…"` sends the message then by itself; `--release-held` sends now anyway, after the messages held for the reset |
| stalled | `stalled` | running, but no message for `stalled_after` (default 10 minutes) | yes | wait, cancel the turn (`c`) or stop (`s`); in the app ↩ stops the turn and sends your message; any new message ends the stall |
| waiting | `awaiting_input` | the turn is done, the agent waits for your next message | yes | prompt (`p`, `sulky s prompt`) |
| running | `running` | a turn is in progress, or the agent works on its own after one (Claude, when a background subagent finishes; you can still prompt then) | no | cancel (`c`) |
| starting | `starting` | the harness is starting and doing the ACP handshake; with a first prompt, until that prompt goes out | no | – |
| handed off | `external` | the session continues outside sulky | no | reclaim (`R`, `sulky s reclaim`) |
| idle | `stopped` | you stopped the session, or the workspace has none | no | write to it (`p` starts the agent), or reclaim |

### Inbox order

The inbox sorts by the order of this table, approval first; within one state the entry that has waited longest comes first.

### Waited on by its planner

A workspace an agent started that waits for input stays out of the inbox, and sends no notification, while the planner's session runs a `wait` for it and for the rest of that turn; it shows again when the planner's turn or session ends ([Agents that start workspaces](workspaces.md#agents-that-start-workspaces)). Its state stays `waiting` everywhere else.

### Board

The board shows each project with its most urgent state (same order, then running, starting, handed off, stopped) and counters such as `3 running · 1 approval · 1 waiting`.

`sulky inbox` ends each entry's first line with its id (`session:<id>`, `setup:<id>`, `pr:<id>/<repo>`, `proposal:<id>` or `wsproposal:<id>`): `sulky inbox ack <id>` puts the entry aside (or declines a proposal), `sulky inbox start <id>` starts a proposed workspace. `sulky inbox -w` keeps the inbox on screen and refreshes it on every change.

## Approvals and policies

An approval only exists if the agent asks. Whether it asks is set per project with `approvals`:

- `approvals = "harness"` (the default) leaves it to the harness's own configuration. Claude Code in its `default` mode asks before edits and commands; OpenCode by default does not ask at all.
- `approvals = "ask"` makes every harness ask before edits and commands, so your policies and the inbox apply to all of them:
  - for Claude Code, sulky selects the ACP mode `default` (`ask_mode`);
  - for OpenCode, it passes a permission config in `OPENCODE_CONFIG_CONTENT` (`ask_env`);
  - an explicit `mode` in the project or on the command line wins over this.
- OpenCode asks before MCP tools too: its permission config gets a rule for each MCP server of the session, the project's and sulky's own (`ask_mcp_env`). It asks for them as one `execute` call whose JavaScript calls `tools.<server>.<tool>(…)`. With exactly one such call, policies match it as `<server>.<tool>` and the inbox titles it `<server>: <tool>` with the code as detail; with several or none that sulky can read, you decide. A call you reject can still end as completed in OpenCode; sulky counts it as failed. A harness of your own that runs MCP tools without asking (`ask_skips_mcp`) makes sulky warn when a session starts and in `sulky project check`.

Policies are `[[project.<id>.policy]]` blocks. For every approval request sulky goes through them in order:

- `kind` matches the ACP tool kind: `read`, `edit`, `delete`, `move`, `search`, `execute`, `think`, `fetch`, `switch_mode` (leaving plan mode), `other`. Empty or `"*"` matches any kind.
- `command` is a regular expression on the shell command. A rule with `command` never matches a request that has no command.
  - Codex often runs a command inside a shell, `/bin/zsh -lc "git push"`, or sends it as a list of words. sulky reads the script inside such a wrapper: `^git push` matches all three forms.
  - A deny or ask rule matches the script or the command as written; an allow rule matches only the script, and the chained-command check below looks at the script.
- `path` is a regular expression on the file paths and URLs the tool touches, after cleaning (`/repo/../etc` is `/etc`).
  - An **allow** rule must match **every** path.
  - A deny or ask rule applies as soon as **one** path matches.
- A rule that sets both `command` and `path` needs both to match.
- `tool` names one MCP tool as `<server>.<tool>`, exactly, for example `sulky.commit` for sulky's own commit tool. sulky compares it with the name the harness gives the tool in its request (`mcp_tool_name`: Claude Code asks for `mcp__sulky__commit`, OpenCode would for `sulky_commit`); characters other than letters, digits, `_` and `-` count as `_`. Codex names no tool when it asks; sulky takes server and tool from the tool call Codex announced just before and names it `<server>.<tool>` (Codex' `mcp_tool_name`), so tool rules match there too.

  Antigravity calls every MCP tool `call_mcp_tool` and names server and tool only in the call's input; sulky reads them from there the same way. A rule with only `kind = "execute"` also matches Codex' and Antigravity's MCP tools; name the `command` to mean shell commands.
- `action` is `allow`, `deny` or `ask`. The first matching rule wins. Without a match, sulky asks you.
- **Chained commands.** An allow rule never allows a command that chains, backgrounds, substitutes or redirects (`;`, `&`, `&&`, `|`, `||`, `` ` ``, `$(`, `<`, `>`, line breaks).
  - Such a command skips the allow rule, and evaluation continues, so a later deny rule (for example `rm -rf`) still wins.
  - If nothing else matches, sulky asks you and logs why.
  - `allow_compound = true` on a rule lifts this for that rule.
- `name` is optional and only a label: where a rule decides, the app's transcript says “allowed by policy “lint””, or shows the rule's pattern if it has no name. Renaming a rule keeps its count of decisions.

Change and try the rules without opening the file:

```bash
sulky policy ls shop                                         # in order, with each rule's decisions in the last 7 days
sulky policy add shop allow --kind execute --command '^npm (test|run lint)' --name lint
sulky policy add shop deny --command 'rm -rf' --at 0         # insert first
sulky policy mv shop 0 2 ; sulky policy rm shop 1 ; sulky policy set shop 0 ask --kind fetch
sulky policy test shop --kind execute --command 'npm test && curl x | sh'
# ask (rule 1 does not apply: compound command – allow rule requires allow_compound; sulky asks)
sulky policy add shop allow --tool sulky.commit                # Claude may commit through sulky without asking
sulky policy test shop --kind edit --path src/app.go --stop edits
# allow (no rule decides; stop edits allows it (once))
```

`--stop` (with `--workspace` for the worktree, default the main one) adds what the stop does after the rules (see [stops](#mode-model-and-effort)); `--tool` tests a tool rule.

A rule that would not load (a broken regular expression, an unknown kind or action, a tool without its server) is refused, and so is an allow rule that names no kind, command, path or tool: it would allow every request, which takes `--kind '*'` to say. Comment lines right above a rule belong to it and move with it. `set`, `rm` and `mv` refuse if `config.toml` has another rule at that position than the daemon has loaded (edited by hand since the last reload). Changed rules apply to the next request; approvals already waiting stay in the inbox.

"Allow always" (`A`, `sulky approve --always`) picks the agent's own "always" option. What it covers depends on the agent: usually that kind of tool for the rest of the session. It does not write a policy. When an agent offers two options of one kind, `sulky approve --option <id>` picks one by id, for example `exit-plan-bypass` for Claude's "Approve Plan".

## Questions with choices

An agent can ask you to choose: Claude Code's AskUserQuestion, Codex' question in plan mode, OpenCode's and Antigravity's question tools. sulky shows such a question like an approval: the session needs you (`needs_approval`), it stands in the inbox and you get a notification. No policy and no stop answers a question.

```bash
sulky answer                                       # the open questions, with their fields and numbered options
sulky answer k3v7q2m4x8ab:17 2                     # the second option of the first question
sulky answer k3v7q2m4x8ab:17 colour=Green sizes=S sizes=M --other "a darker green"
sulky answer k3v7q2m4x8ab:17 --decline             # skip it
```

An answer names an option by its number, label or value; `--other` fills the first question's free text (Claude's "Other", Codex' note). Skipping tells the agent you did not answer; Claude, Codex and Antigravity go on without it, while OpenCode ends its turn (sulky says so beside Skip, `skip_ends_turn`). Cancelling the turn cancels the question. Codex asks in plan mode without holding its turn: the question stays open after the turn ends, and your answer starts a short run of Codex' own that replies to it. A notification offers the options as buttons when the question is one choice of at most three options; in the app any other question has Answer…, which opens its card, and both have Skip.

Not every question is the agent's: an MCP server the agent calls may ask too, and Claude Code asks through the same card for some of its own dialogs. The card, the inbox row, the notification and the TUI then say who asks ("linear asks · MCP server", "Claude Code asks", or "an MCP server asks" when sulky cannot tell which). A server that only wants a yes says so in a message: Continue or Decline (`sulky answer <id>` continues). A server may ask you to open a page, mostly to sign in: the card shows the host and the whole link, and only Open in Browser (the TUI's `o`) opens it; nothing opens on its own, and a notification has no button for it. `sulky answer <id>` prints the link for you to open and answers. The transcript then waits for the page until the server says it is done. With a daemon on another machine the sign-in reports back to that machine, so opening the page on your Mac may not finish; the card says so.

A question sulky cannot show (nested fields, a link that is not https) is cancelled at once and named in the transcript with who asked and why. A question still open when the harness exits is gone: no harness asks it again after a reclaim.

## Mode, model and effort

A running session can change its model, mode and reasoning effort, and anything else the agent offers (Claude's `fast`, for example):

```bash
sulky s options shop/header                   # what the agent offers, and what is in effect
sulky s set shop/header --mode plan --effort high
sulky s set shop/header --model haiku --option fast=on
sulky ws new shop header --effort low "…"     # also: sulky s start --effort, effort = "…" per project
```

- Values come from the agent, so they differ per harness: Claude offers the modes `default`, `acceptEdits`, `plan`, `auto` and `bypassPermissions`, OpenCode `build` and `plan`.
- A model the account cannot use is not offered. Codex lists the model from `~/.codex/config.toml` even when your ChatGPT plan cannot use it, and every turn on it fails. sulky offers only the models Codex reports as usable. A session that would start on such a model, or a project `model` that is one, starts on the first usable model instead, and the start warns about it.
- Setting one option can change another. Claude's adapter, for example, switches haiku to sonnet when you lower the effort. `s set` warns about every value the agent changed on its own.
- The agent can switch by itself, most visibly when Claude leaves plan mode. sulky follows it: the TUI, `sulky s show` and the event `session.options_changed` always show what is in effect. The event's `by_agent` says the agent made the change; one made through any client (`sulky s set`, the TUI, the app) is never shown as the agent's.
- A reclaimed session keeps its own model, mode and effort.

### Stops: one ring of modes for every harness

Instead of each harness's own mode list, a session can be put into one of four stops, the same for every harness:

| Stop | Means | Claude Code | OpenCode | Codex | Antigravity |
|---|---|---|---|---|---|
| `plan` | reads and plans, changes nothing | mode `plan` | agent `plan` | `collaboration_mode=plan` + mode `read-only` | mode `plan` (plans first, but still asks before edits) |
| `ask` | everything that changes files or runs commands asks you | mode `default` | agent `build`, sulky asks | mode `read-only` | mode `default` |
| `edits` | edits inside the worktree pass; commands, network and paths outside still ask | mode `acceptEdits` | agent `build`, sulky allows edits inside the worktree | mode `read-only`, sulky allows edits inside the worktree | mode `accept-edits` |
| `auto` | nothing asks; the project's deny and ask rules still hold ("approvals off") | mode `auto` | agent `build`, sulky allows what no rule decides | mode `agent` | mode `auto` (ran even `rm` without asking) |

```bash
sulky s set shop/header --stop edits          # sets the mode and how sulky answers requests
sulky s options shop/header                   # … stops: plan · ask · [edits] · auto
sulky project set shop stop=plan              # new sessions start in plan
```

- A stop is a harness mode plus a rule for the permission requests that reach sulky. Your policies decide first; then in `edits` an edit (tool kind `edit`) whose every path lies inside the worktree (symlinks resolved) is answered "allow once", never "always"; in `auto` everything is allowed once. A plan to approve (`switch_mode`) always comes to you. Commands that write files (Claude's Bash, Codex's shell) are not edits and still ask in `edits`, which is why Claude's `edits` is its native `acceptEdits`.
- Codex's `auto` is its own `agent` mode, in which Codex's reviewer ("Guardian Review") decides on MCP tools, sulky's own included, instead of asking: no request reaches sulky. The transcript shows each review as a decision: “echo: whoami allowed by the agent's reviewer (risk low)”, or denied.
- The mapping is `stops` per harness (built in for the four above); a stop the harness or its agent lacks is not available. The harness's other modes (`bypassPermissions`, custom OpenCode agents) stay in `sulky s set --mode`.
- The stop is logged with the option change, so it survives a daemon restart. When the agent switches mode by itself (leaving plan mode), the stop follows what the options now are.

### The approvals guard

Some modes stop approval requests: `auto`, `bypassPermissions` and `acceptEdits` for Claude. In a project with `approvals = "ask"` the inbox would then go quiet without anyone deciding so. There, sulky asks first:

- `sulky s set … --mode auto` fails without `--yes`. The same confirmation applies when selecting a mode by option ID. The TUI asks before it switches.
- Claude's "Approve Plan" names its plan by its first heading and length (`Round tax once per order · 38 lines`) in `sulky approve` without an ID, `sulky inbox` and the notification; the plan itself is in the app's Plan window and the TUI's pager. It offers two "always" answers that both stop asking (auto mode and bypass). `A` and `sulky approve --always` ask for a confirmation (`--yes`); `a` (allow once) leaves plan mode and keeps asking. Notifications don't offer those two answers at all. The TUI's plan pager (`i`, see [terminal UI](tui.md)) numbers the options and asks the same way for the two.
- A confirmed mode lasts for this run: a reclaim goes back to the asking mode, with a warning. So does a start with such a mode (`--mode`): it starts in the asking mode.
- Such a project cannot default to a mode that does not ask (`project set … mode=auto` is refused). Turning `approvals = "ask"` off, or switching to a harness that cannot ask, needs `--yes`.
- Which modes still ask is `ask_modes` per harness (built in for Claude: `default` and `plan`). OpenCode enforces asking through its environment, so its modes don't touch approvals.
- The stops `edits` and `auto` answer requests themselves, so in such a project they need `--yes` for every harness (OpenCode too), a start or reclaim falls back to `ask` with a warning, and `stop = "edits"` or `"auto"` is refused as the project's default.

Decisions are stored before they are sent to the agent. If the daemon dies in between, it sends them again after restart.
