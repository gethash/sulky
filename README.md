# sulky

Website and docs: [sulky.io](https://sulky.io)

A personal cockpit for coding agents. sulky runs Claude Code, OpenCode, Codex and Antigravity CLI sessions across all your projects, keeps them alive when its own daemon restarts, and puts everything that waits for you in one inbox: approvals, finished turns, errors, rate limits, stalled sessions.

> *Sulky*: the light two-wheeled cart in harness racing, pulled by a horse in a harness. The agents are the horses.

- **Many projects, many sessions.** A project is one or more repos (or plain folders). Each task gets its own workspace (a git worktree per repo on a new `sulky/<name>` branch or one you pick, or the project folder itself) with its own agent session, port block and terminals.
- **Your choice of agent.** Claude Code, OpenCode, Codex and Antigravity CLI are built in and driven through the [Agent Client Protocol](https://agentclientprotocol.com) (ACP). Choose the harness per project or per session; instructions (`AGENTS.md`) and MCP servers are the same for every harness.
- **One inbox.** Sessions waiting for an approval or your next message, plus errors, rate limits, stalled sessions and workspaces whose setup failed, sorted by urgency and waiting time. Answer from the macOS app, the TUI or the CLI, or get a macOS or [ntfy](https://ntfy.sh) notification.
- **Policies.** Per-project rules allow or deny tool calls (read, edit, execute, fetch …) before they reach you. Chained shell commands are never auto-allowed.
- **Search.** Every transcript stays searchable, also of stopped sessions and archived workspaces: `sulky search payment retry`.
- **Hand over and take back.** Continue a session in the terminal (`claude --resume`, `opencode --session`, `codex resume`, `agy --conversation`) and reclaim it later without losing context.
- **Transparency.** Every session shows its harness, version and billing path: subscription, API key or provider. API keys live only in the OS key store: the macOS keychain, systemd-creds, or a 0600 file on a headless Linux host.
- **From workspace to pull request.**
  - `sulky ws commit` commits a workspace and adds an `Assisted-by:` trailer for the agents that worked in it; files from `copy_files` (such as `.env`) are never committed.
  - `sulky ws pr` pushes and opens one pull request per repo on GitHub, GitLab or Forgejo, through their APIs: no `gh`, `glab` or `tea` needed.
  - Agents get sulky's own tools: they commit through sulky and propose a pull request that you open from the inbox.
  - A planning agent can also hand work to other agents: it proposes workspaces on any harness and model, and you start them from the inbox, one by one or all at once (`sulky inbox start`); it then prompts them, waits for them and reads their answers. One prompt can also start the same workspace in several projects at once (`sulky ws new site-a,site-b builder-bump -p …`).
  - sulky warns when two workspaces change the same files.
  - `sulky ws prune` cleans up workspaces whose work has been merged; a project with `archive_landed` archives them on its own.

The native macOS app is built through packaging; signed and notarized releases have been published since v0.1.0 ([releases](https://github.com/gethash/sulky/releases)). The [release checklist](docs/handtest.md#release) records what a real machine verified.

## Concepts

A **project** groups the repositories or folders you work on together. Start a **workspace** for a task such as fixing checkout. Its **harness** runs an agent **session**, shown as a **run** in the workspace's history. Each prompt begins a **turn**. A harness can delegate part of the work to a **subagent**. A planner can also propose another workspace, with its own files and agent.

Use the [product glossary](docs/PROJECT.md#4-concepts) for the shared vocabulary and the [workspace guide](docs/guide/workspaces.md) for branches, direct workspaces and handoff.

## How it works

```text
 macOS app / sulky ui / CLI
          │  JSON-RPC over a Unix socket
          ▼
 ┌──────────────────────────────┐
 │ sulky daemon (launchd agent) │──────▶ notifications (macOS, ntfy)
 └─┬──────────────────────────┬─┘
   │ one socket per session   │
   ▼                          ▼
 ┌──────┐                 ┌──────┐
 │ shim │                 │ shim │
 └─┬──┬─┘                 └─┬──┬─┘
   │  └▶ events.jsonl       │  └▶ events.jsonl
   │ ACP over stdio         │ ACP over stdio
   ▼                        ▼
 Claude Code              OpenCode
 (claude-agent-acp)       (opencode acp)
```

- **Daemon.** It holds projects, workspaces, terminals and the state in SQLite, and serves the API on `~/.sulky/run/sulky.sock`. There is no TCP port.
- **Shims.** Each session runs in its own small shim process. The shim owns the agent's stdio and logs every message, so killing or upgrading the daemon never ends a session: the restarted daemon reattaches and rebuilds the state from the log.
- **Clients.** The macOS app, the TUI and the CLI are clients of the daemon's API.

[ARCHITECTURE.md](ARCHITECTURE.md) explains the inside: processes, the event log, recovery, the API and the design decisions.

## Install

The macOS app (macOS 26 or later, Apple silicon) brings the daemon and the CLI along. Download `sulky-<version>.dmg` from the [latest release](https://github.com/gethash/sulky/releases/latest), or use Homebrew:

```bash
brew trust --tap gethash/tap
brew install --cask gethash/tap/sulky-app
```

The CLI alone, from Homebrew, then `sulky install`:

```bash
brew trust --tap gethash/tap
brew install gethash/tap/sulky
sulky install
```

On Linux, take the release archive for amd64 or arm64 and run `sulky install` ([sulky on Linux](docs/guide/linux.md)). To build from source, see [Developing sulky](docs/development.md#the-cli-from-source).

The [getting-started guide](docs/guide/getting-started.md) has the rest: [requirements](docs/guide/getting-started.md#requirements), [your first task](docs/guide/getting-started.md#your-first-task), [files, images and slash commands](docs/guide/getting-started.md#files-images-and-slash-commands), and [updating and uninstalling](docs/guide/getting-started.md#update-and-uninstall).

## Read on

- **Guide:** [getting started](docs/guide/getting-started.md), [the terminal UI](docs/guide/tui.md), [the macOS app](docs/guide/app.md), [sulky on Linux](docs/guide/linux.md), [sessions, approvals and stops](docs/guide/sessions.md), [workspaces, commits and pull requests](docs/guide/workspaces.md), [harnesses, notifications and security](docs/guide/harnesses.md), [troubleshooting](docs/guide/troubleshooting.md).
- **Reference:** [configuration](docs/reference/configuration.md), [CLI](docs/reference/cli.md), keys of [the TUI](docs/reference/tui-keys.md) and [the app](docs/reference/app-keys.md).
- **Inside and contributing:** [ARCHITECTURE.md](ARCHITECTURE.md), [developing sulky](docs/development.md), and [every document](docs/README.md).

## License

sulky is licensed under the [Apache License 2.0](LICENSE).
