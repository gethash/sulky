# Harnesses, notifications and security

The agents sulky drives, how it tells you that something waits, what it bills and keeps secret, and how to use it from another machine.

## Harnesses

Four harnesses are built in and need no configuration:

| | `claude` | `opencode` | `codex` | `antigravity` |
|---|---|---|---|---|
| Command | `npx -y @agentclientprotocol/claude-agent-acp@<pinned>` | `opencode acp` | `npx -y @agentclientprotocol/codex-acp@<pinned>` | `agy acp` |
| Billing (`auth`) | `subscription` | `provider` | `subscription` (your ChatGPT login in `~/.codex/auth.json`) | `subscription` (your Google login in the keychain) |
| `approvals = "ask"` via | ACP mode `default` | `OPENCODE_CONFIG_CONTENT` with edit, bash, webfetch and every MCP server's tools set to ask | ACP mode `read-only` (asks before commands and edits) | ACP mode `default` (asks before edits, commands and MCP tools) |
| Resume command | `cd {cwd} && claude --resume {id}` | `cd {cwd} && opencode --session {id}` | `cd {cwd} && codex resume --disable daemon_auto_start {id}` | `cd {cwd} && agy --conversation {id}` |

The resume command needs the harness's own command line tool on the PATH. sulky runs Codex through `npx` only, so `codex` is there only once you install it (`brew install codex`); `sulky doctor` and a handoff say so when it is missing. The command turns off Codex's background server: a session resumed through it stays open there after you quit, and sulky could not reclaim it.

### Codex

Codex starts with the model in `~/.codex/config.toml`; set the project's `model` (e.g. `gpt-6.1-terra`) if that one does not work with your account. Details: [docs/spikes/codex.md](../spikes/codex.md).

### Antigravity

`antigravity` is Google's Antigravity CLI (`agy`), the successor of Gemini CLI, which Google ended for personal accounts in June 2026. Install it with `curl -fsSL https://antigravity.google/cli/install.sh | bash` (it lands in `~/.local/bin`, so that folder must be in the daemon's `PATH`: `sulky path --save` from a shell that finds `agy`), log in once with `agy acp --login` (also on a Linux host, where Settings › Harnesses offers Log in on <host>; the login then lives in `~/.gemini/antigravity-cli/antigravity-oauth-token`), and update it with `agy update` (it is not pinned; `sulky harness update` does not apply).

Its mode `auto` also ran a deletion without asking; like every `auto` stop it needs your confirmation under `approvals = "ask"`. Its plan windows come from `agy usage --json`. With an API key instead of the Google login, set `auth = "api_key"` and also `"modelProvider": "gemini"` in `~/.gemini/antigravity-cli/settings.json`; without that, Antigravity ignores `GEMINI_API_KEY`. Details: [docs/spikes/antigravity.md](../spikes/antigravity.md).

### Choosing a harness

- A project's `harness` is the default.
- `--harness` on `ws new` or `s start` overrides it for one session; in the TUI, start the first prompt with `@opencode`.
- The project's `model` and `mode` apply only to its default harness. For another harness, only `--model` and `--mode` count.
- sulky selects model and mode through the agent's ACP options. If the agent does not offer a value, sulky keeps the agent's choice and shows a warning.

### Billing (`auth`)

Every session records and shows its billing mode:

- `subscription`: your Claude (or ChatGPT, or Google) login. `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN` and the harness's `key_env` (`OPENAI_API_KEY` for Codex, `GEMINI_API_KEY` for Antigravity) are never passed to such a session, and sulky warns if they are set.
- `api_key`: sulky reads the key from its key store, the macOS keychain or on Linux systemd-creds or a 0600 file ([`key_store`](../reference/configuration.md#daemon); `sulky harness key set <harness>`, from stdin) and passes it in `key_env` (default `ANTHROPIC_API_KEY`). A key set or removed with the command, or a login made in a harness's own tool, shows in Settings within 30 seconds; one set in Settings shows at once.
- `provider`: the harness uses the providers configured in its own settings (OpenCode).

Claude models in OpenCode need an API key; sulky warns otherwise.

### Versions

- `sulky harness ls` shows each harness with its version, billing mode, whether it is installed and how `approvals = "ask"` is enforced.
- The Claude adapter is pinned. `sulky harness update claude` moves the pin in `config.toml` to the latest version; `--version` picks an exact one.
- Nothing updates on its own.

### Overriding or adding a harness

A `[harness.<name>]` block overrides single fields of a built-in harness. A block with a new name adds any ACP agent. See the [configuration reference](../reference/configuration.md#harnessname) for the fields. If you set `ask_mode` or `ask_env` for a built-in harness, both built-in values are replaced. An `ask_env` of your own also leaves out OpenCode's built-in rule for MCP tools (`ask_mcp_env`): sulky then warns that MCP tools run without asking, unless you set `ask_mcp_env` too, or `ask_skips_mcp = false` because your `ask_env` already covers them.

### Instructions and MCP servers are harness-neutral

- Put project instructions in `AGENTS.md`, which Claude Code, OpenCode, Codex and Antigravity all read. `sulky project check <project>` warns if a `CLAUDE.md` holds its own instructions (other harnesses would not see them); keep only `@AGENTS.md` in it.
- MCP servers from `[[project.<id>.mcp]]` are passed to every harness when a session starts.

## Notifications

sulky notifies you when a session enters the inbox: approval, waiting, rate limit, stalled or error.

- **Settle time.** It waits 1.5 seconds first. If a policy answers the approval in that time, nothing is sent.
- **Rate.** At most one notification per session per `min_interval` (default 60 seconds). A session that still waits after that interval is checked again. An approval is the exception on this machine: it shows at once, after the settle time, in Notification Center and in the app; ntfy still waits for the interval.
- **Once per state.** Each time a session enters a state, you get one notification, also across daemon restarts.
- **Where.** macOS Notification Center (`macos = true`, the default) and, if `ntfy_url` is set, an ntfy topic. Approvals and errors are sent to ntfy with high priority.
- **Through a client.** Every notification is also an API event (topic `notify`) with what can be done right in it: the approval's options, or a reply to a waiting session. A client that claims notifications (`notify.claim`, as the macOS app does while it runs) shows them instead of Notification Center, with buttons; when it disconnects, Notification Center takes over again. ntfy is not affected.
- **While the app is closed.** The daemon the app installed posts through the app, so the notification shows as sulky, in your language, without buttons; a click opens the workspace in the app. If notifications are off for sulky in System Settings, nothing is posted. A daemon from `sulky install`, and the app's daemon before the app has asked for permission, post through `osascript`, which macOS shows as Script Editor.
- **What it says.** The macOS app (and the daemon posting through it) shows three lines: the workspace by its title; the state and the project (“approval · shop”); then only what it is about. osascript and ntfy have no subtitle and keep one line under “sulky · <project/workspace>”: a rate limit reads “Rate limited: <the agent's error> – resets at 14:20”. A session that waits with its context at 90 % or more adds “Context 92 % – the next turn may compact. Answer or start fresh.” Approve Plan's buttons carry the agent's names for its options (`action_titles`), so “allow” says which mode it enters.
- **Details.** By default ntfy only gets the state ("needs approval"), because the topic may live on a third-party server. `ntfy_details = true` also sends the agent's text and commands.
- **Per project.** `notify = false` in a project turns its notifications off.

A failed setup sends one notification too (high priority), once per failure, also across daemon restarts.

An agent's proposal sends one as well, under the workspace of the agent that proposed it: “Workspace proposed: tax-tests” (several at once: “… (and 2 more)”) or “Pull request proposed: <its title>”. The same settle time applies, and `min_interval` per workspace and kind; a proposal you start or decline within the settle time is not told. Each proposal is told once; a daemon restart does not tell the waiting ones again. On the bus such a notification has `review` (`workspace_proposed` or `pr_proposed`) instead of a session state.

`sulky notify test` sends a test notification the way a real one goes, to Notification Center and ntfy as configured, and says what each did.

## Security and billing

- Agents run with your user's rights; there is no sandbox yet. Use `approvals = "ask"` and policies for projects where that matters.
- **Environment.** Each agent gets an explicit environment (a whitelist), not the daemon's.
  - The whitelist is `PATH`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `LANG`, `LC_*`, `TMPDIR`, `TERM` and `SSH_AUTH_SOCK`, plus the workspace variables and what the harness configuration adds.
  - Setup, run and teardown scripts and workspace shells start from the same whitelist; your login profile still applies to them.
- **Background reads.** sulky reads worktrees in the background (conflict check, diff, prune) without running anything a repository's config could add: fsmonitor, external diff, textconv, signature checks and clean/smudge filters are off for these reads.
  - Files that need a filter to compare, such as Git LFS files, may therefore show as changed.
  - sulky does not look inside submodules. A worktree with a checked-out submodule counts as changed, so `ws archive` needs `--force` for it.
  - `ws new`, `ws commit` and `ws push` run your repository's hooks and filters like plain git would.
- **No silent API billing.** `ANTHROPIC_API_KEY` is never passed to a subscription session, and sulky warns if it is set. Without that rule, usage could be billed to the API without you noticing.
- Claude models in OpenCode need an API key; sulky warns otherwise.
- **Secrets.** API keys and forge tokens live only in the OS key store: the macOS keychain, or on Linux systemd-creds or a 0600 file ([sulky on Linux](linux.md#api-keys-and-forge-tokens)).
  - The values of an MCP server's `env` and `headers` (tokens) are replaced with `[redacted]` in the session's `events.jsonl` (`acp.RedactSecrets`, applied by the supervisor to `session/new`, `session/load`, `session/resume` and `session/fork` before the frame goes to the shim); the harness still gets the real values. Names stay, and so does everything else in the frame. A shim from before protocol 2 that is still running logs the frame as sent, so its log keeps the tokens in plain text; the log is readable only by your user.
  - `[harness.*] env` values are expanded with the daemon's environment, so do not copy secrets through them.
- **Network.** sulky opens no network port. The API socket is guarded by its directory's permissions (only your user).

## Remote use

To use sulky from another machine, forward the daemon's socket over SSH and point the client at its local end: `--socket <path>`, else `SULKY_SOCKET`, else `$SULKY_HOME/run/sulky.sock`.

```bash
ssh -N -L /tmp/sk-devbox.sock:/home/<you>/.sulky/run/sulky.sock <host> &
SULKY_SOCKET=/tmp/sk-devbox.sock sulky ui
sulky --socket /tmp/sk-devbox.sock inbox
```

Use the absolute path on the remote side; a `$HOME` there would be expanded by your local shell. The override is for clients only: the daemon, its shims, `sulky install` and the agents' own sulky tools always use their home's socket, and `sulky path --save` refuses an override, since it would store this machine's `PATH` in a daemon that may run elsewhere.

With an overridden socket the client compares the daemon's machine id (`api.version`) with its own; a daemon that reports none counts as elsewhere. When it runs on another machine:

- `sulky ws open` prints the path, the line and the editor's command line on that machine instead of opening anything here.
- `--attach` sends a file's content, never its path: pictures (PNG, JPEG, GIF, WebP) up to 5 MB as sent, text up to 1 MB, 20 MB in one prompt; any other file, or a folder, stops the command with its reason before the prompt goes out.
- `sulky ui` names the host in its first line, `o` prints where the files are, and attachments follow the same rule ([TUI guide](tui.md#a-daemon-on-another-machine)).
- `sulky log [-n N] [-f]` reads the daemon's log through the socket, with secrets redacted.

A daemon on a Linux machine, and the macOS app's own SSH connection to it: [sulky on Linux](linux.md#access-over-ssh).
