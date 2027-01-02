# Harness and forge findings

These notes record what a real adapter or service returned. Each observation belongs to the version, account and probe conditions recorded with it.

| Integration | Version | Questions covered |
|---|---|---|
| [Claude Code](claude-code.md) | `claude-agent-acp` 0.120.1 (pinned) | Session loading and resume, permissions, questions with choices, subagents, plan limits and artifacts |
| [OpenCode](opencode.md) | 2.5.1 | Workspace context, Code Mode tools, child sessions, permission rules, questions with choices and resume |
| [Codex](codex.md) | `codex-acp` 2.18.0 (pinned) | Modes, model selection, handoff, MCP approvals, account limits, questions with choices and resume |
| [Antigravity CLI](antigravity.md) | agy 1.6.7 | Session loading and resume, tool calls, timeouts, model-group limits and questions with choices |
| [GitHub, GitLab and Forgejo](forges.md) | – | Repository discovery, credentials and pull or merge requests |
| [macOS Notification Center](macos-notifications.md) | macOS 27.2 | Who a notification is credited to: osascript, the app's executable run directly |

Run `go run ./spike/m0 -h` from the repository root to inspect the ACP probe. For a live check, select the adapter with `-agent` and use a disposable repository with `-cwd`. The probe writes raw frames and adapter stderr under `spike/m0/` by default. Get the account owner's approval before a probe that uses a subscription.
