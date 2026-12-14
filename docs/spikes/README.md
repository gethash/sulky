# Harness and forge findings

These notes record what a real adapter or service returned. Each observation belongs to the version, account and probe conditions recorded with it.

| Integration | Questions covered |
|---|---|
| [Claude Code](claude-code.md) | Session loading, permissions, subagents, plan limits and artifacts |
| [OpenCode](opencode.md) | Workspace context, Code Mode tools, child sessions and permission rules |
| [Codex](codex.md) | Modes, model selection, handoff, MCP approvals and account limits |
| [Antigravity CLI](antigravity.md) | Session loading, tool calls, timeouts and model-group limits |
| [GitHub, GitLab and Forgejo](forges.md) | Repository discovery, credentials and pull or merge requests |
| [macOS Notification Center](macos-notifications.md) | Who a notification is credited to: osascript, the app's executable run directly |

Run `go run ./spike/m0 -h` from the repository root to inspect the ACP probe. For a live check, select the adapter with `-agent` and use a disposable repository with `-cwd`. The probe writes raw frames and adapter stderr under `spike/m0/` by default. Get the account owner's approval before a probe that uses a subscription.
