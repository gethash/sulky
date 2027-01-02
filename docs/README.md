# sulky's documents

Every document of the repository, by who reads it. Each topic lives in one place; the others link to it.

## Using sulky

| Document | What it holds |
|---|---|
| [README.md](../README.md) | what sulky is, how it works in brief, installing in short |
| [guide/getting-started.md](guide/getting-started.md) | installing in full, requirements, the first task, files and slash commands, updating and uninstalling, concepts, how it works |
| [guide/tui.md](guide/tui.md) | the terminal UI |
| [guide/app.md](guide/app.md) | the macOS app |
| [guide/linux.md](guide/linux.md) | sulky headless on Linux: install from the archive, the systemd user unit, linger, ntfy, access over SSH |
| [guide/sessions.md](guide/sessions.md) | session states and the inbox, approvals and policies, mode, model, effort and stops |
| [guide/workspaces.md](guide/workspaces.md) | workspaces and where they work, commits and pull requests, handing a session over, rewinding |
| [guide/harnesses.md](guide/harnesses.md) | harnesses, notifications, security and billing, remote use |
| [guide/troubleshooting.md](guide/troubleshooting.md) | where things are, what to check when something fails |

## Reference

| Document | Made from |
|---|---|
| [reference/configuration.md](reference/configuration.md) | `config.toml`, every key and default (written by hand) |
| [reference/cli.md](reference/cli.md) | every command and flag, generated from the command tree |
| [reference/tui-keys.md](reference/tui-keys.md) | the TUI's keys, generated from `internal/tui/keys.go` |
| [reference/app-keys.md](reference/app-keys.md) | the app's keys, checked against its command register |
| [api/schema.json](../api/schema.json), [api/swift/SulkyAPI.swift](../api/swift/SulkyAPI.swift) | the daemon API, generated from the Go types (`make api`) |

## Changing sulky

| Document | What it holds |
|---|---|
| [AGENTS.md](../AGENTS.md) | the rules for changing sulky: workflow, the model in brief, conventions, commands, which document to update |
| [model.md](model.md) | the model's properties every change keeps, in full |
| [ARCHITECTURE.md](../ARCHITECTURE.md) | how sulky works inside and why |
| [MAP.md](MAP.md) | every file, what it holds and its tests |
| [development.md](development.md) | building from source, the app, releasing, contributing |
| [testing.md](testing.md) | the test environment in detail and the fake agent's keywords |
| [open-points.md](open-points.md) | what is still open, briefly |
| [boards.md](boards.md) | the design boards' numbers and chapters, the old ids beside them, how to number a new board |
| [handtest.md](handtest.md) | the person's checklist for what only a real machine shows: the app, the TUI, real harnesses, the system, the release |

## Specification and research

| Document | What it holds |
|---|---|
| [Product specification](PROJECT.md) | Current concepts, behavior and interfaces |
| [Harness and forge findings](spikes/README.md) | Versioned observations from real adapters and forge APIs |
| [spikes/claude-code.md](spikes/claude-code.md) | Claude Code over ACP: session loading and resume, permissions, questions with choices, subagents, plan limits and artifacts |
| [spikes/opencode.md](spikes/opencode.md) | OpenCode over ACP: workspace context, Code Mode tools, child sessions, permission rules, questions with choices and resume |
| [spikes/codex.md](spikes/codex.md) | Codex over ACP: modes, model selection, handoff, MCP approvals, account limits, questions with choices and resume |
| [spikes/antigravity.md](spikes/antigravity.md) | Antigravity CLI over ACP: session loading and resume, tool calls, timeouts, model-group limits and questions with choices |
| [spikes/forges.md](spikes/forges.md) | GitHub, GitLab and Forgejo: repository discovery, credentials and pull or merge requests |
| [spikes/macos-notifications.md](spikes/macos-notifications.md) | macOS Notification Center: who a notification is credited to |
