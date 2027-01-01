# Getting started

sulky runs coding agents in git worktrees across your projects and collects everything that waits for you in one inbox. This page takes you from installing it to a first pull request.

## Install

There are three ways to get sulky: the macOS app, which brings the daemon and the CLI along; the CLI alone from Homebrew; or the CLI built from source ([Developing sulky](../development.md#the-cli-from-source)). On Linux, take the release archive for amd64 or arm64 and run `sulky install`, which sets up a systemd user unit: [sulky on Linux](linux.md). Use one of them per machine: the app and `sulky install` refuse to run the daemon next to each other (the app offers to take over `sulky install`'s agent).

### The Mac app

The app needs macOS 26 (Tahoe) or later on Apple silicon. It is signed with a Developer ID and notarized by Apple.

- **Download:** open `sulky-<version>.dmg` from the [latest release](https://github.com/gethash/sulky/releases/latest) and drag sulky to Applications.
- **Homebrew:** sulky's tap is a third-party tap, which Homebrew asks you to trust once:

  ```bash
  brew trust --tap gethash/tap
  brew install --cask gethash/tap/sulky-app
  ```

  The cask also installs Node.js (Claude Code's adapter runs through `npx`) and links the CLI as `$(brew --prefix)/bin/sulky`.

On first start the app registers the daemon as a login item (System Settings › General › Login Items lists it as sulky; macOS asks whether it may run in the background), saves your shell's `PATH` for it, offers to link the CLI into `/usr/local/bin` (sulky › Install Command Line Tool… does it later) and checks the machine like `sulky doctor`. Quitting the app leaves the daemon running; ⌥⌘Q stops it too.

Terminals and scripts that sulky starts for a workspace find `sulky` even without that link: the daemon adds the folder of the app's helper (`sulky.app/Contents/Helpers`) to the end of their `PATH`.

### The CLI from Homebrew

```bash
brew trust --tap gethash/tap
brew install gethash/tap/sulky    # the CLI only, built from the release's source
sulky install
```

`sulky install` sets up the daemon as a launchd agent. `brew upgrade sulky` and `sulky install` again update it.

### Linux

Headless: the daemon, the CLI and the terminal UI as a systemd user unit, reached over SSH. Put the binary from the release archive (amd64 or arm64) on your `PATH`, then run `sulky install`. Notifications go out through [ntfy](https://ntfy.sh). All of it is in [sulky on Linux](linux.md).

## Requirements

- macOS (launchd, keychain, Notification Center), or headless on Linux with systemd: daemon, CLI and TUI, reached over SSH, with the harnesses' subscription login and ntfy for notifications ([sulky on Linux](linux.md)).
- Go (the version in [go.mod](../../go.mod)) to build, and git 2.31 or later (`workspace.commits`, the branch's commits in the app, reads merges with `--diff-merges=first-parent`).
- **Claude Code:**
  - Node.js with `npx`; the pinned ACP adapter `@agentclientprotocol/claude-agent-acp` is fetched on first use.
  - Signed in to Claude (`claude` → `/login`) for subscription use, or an API key in the keychain.
- **OpenCode (optional):** `opencode` on the `PATH`, with its providers configured in OpenCode itself.
- **Codex (optional):** Node.js with `npx` and a ChatGPT login (`~/.codex/auth.json`).
- **Antigravity CLI (optional):** `agy` from Google's installer (`curl -fsSL https://antigravity.google/cli/install.sh | bash`, into `~/.local/bin`, which must be on the daemon's `PATH`), signed in with `agy acp --login`. It replaces Gemini CLI, which Google ended for personal accounts.
- **An editor (optional):** for Open in Editor and `sulky ws open`: VS Code, Grok Build, Windsurf, VSCodium, Zed, Sublime Text, a JetBrains IDE, Nova, BBEdit or Xcode, found by itself or named in `[editor]` ([configuration](../reference/configuration.md#editor)).

`sulky doctor` checks the machine and says how to fix what is missing.

## Your first task

A project with two repos, a task, an approval, a pull request.

### 1. Add a project

```bash
sulky project add shop --repo site=~/git/shop-site --repo api=~/git/shop-api
```

This appends a block to `~/.sulky/config.toml`, which stays the source of truth: edit it by hand any time.

Projects are listed in id order. `sulky project move shop --before blog` puts one where you want it, and `sulky project move shop --group Work` collects projects under a name (`sulky project group rename|rm` change the groups, `sulky project ls` shows them); the order and groups live in the `[sidebar]` table of `config.toml`, see the [configuration reference](../reference/configuration.md#sidebar).

### 2. Start a task

```bash
# worktrees on branch sulky/header, its own ports, the setup script,
# then a Claude session with the first prompt
sulky ws new shop header "Add a sticky header to the landing page"

# the same with OpenCode
sulky ws new shop search --harness opencode "Add full-text search to the API"

# no name: the workspace is named after the prompt (shop/fix-the-login-form)
sulky ws new shop -p "Fix the login form"
```

### 3. Watch it

```bash
sulky ui
```

Board, inbox and the live session side by side. The [terminal UI guide](tui.md) has every view.

### 4. Answer it

When the agent wants to run a command that no policy answers, the session shows up in the inbox:

```
$ sulky inbox
1. APPROVAL     shop/header                 12s  session:a1b2c3d4e5f6
   [execute] npm test
   → sulky approve a1b2c3d4e5f6:17   sulky approve --always a1b2c3d4e5f6:17   sulky deny a1b2c3d4e5f6:17
```

```bash
sulky approve a1b2c3d4e5f6:17              # or press a in the TUI
```

### 5. Follow up and review

```bash
sulky s prompt shop/header "Looks good, now add a test"
sulky ws diff shop/header                  # what changed, per repo, against the base branch
```

### 6. Commit and open a pull request

```bash
sulky ws commit shop/header -m "Add a sticky header"
sulky ws pr shop/header                    # push and open a pull request per repo
```

The commit gets an `Assisted-by:` line for each agent that worked in the workspace. Pull requests open through the forge's API: log in once with `sulky forge login github` (on Linux: `gh auth login` or `GH_TOKEN`, see [workspaces](workspaces.md#from-workspace-to-pull-request)).

### 7. Clean up once it landed

```bash
sulky ws prune --yes                       # later, once it is merged: archive the workspace
```

A project can also do this on its own: with `archive_landed = "1d"` (or `"now"`) in its section of `config.toml`, the daemon archives a workspace whose work landed once it rested that long ([configuration](../reference/configuration.md)).

You can also work directly on the main checkout: `sulky s start shop "…"` starts a session in the `main` workspace.

## Files, images and slash commands

```bash
sulky s prompt shop/header "Match this mockup" --attach ~/Desktop/mockup.png --attach docs/spec.md
sulky s commands shop/header               # the agent's slash commands and skills
sulky s prompt shop/header /compact        # sent as text, like typing it in the native CLI
```

### Attachments

`--attach` is repeatable; it is also on `s start` and `ws new`, and `ctrl+o` does it in the TUI composer.

- A file inside the workspace goes as a link that the agent reads itself, under its own permissions (any kind, any size); a small image there (up to about 3.7 MB) goes as the image.
- An image from elsewhere (PNG, JPEG, GIF, WebP, up to about 3.7 MB, which is 5 MB as sent) goes as the image.
- A text file outside the workspace is embedded (up to 1 MB).
- Anything else is refused, and so is a kind the agent says it does not take.
- A symlink inside the workspace counts as a workspace file: it goes as a link, and sulky never reads where it points.
- At most 20 MB per prompt, as sent. The prompt with its attachments lands in the session's log like everything else.
- A bad path fails before a session starts. If the agent cannot take an attachment of the first prompt (an image for an agent without images), the session starts anyway and says the prompt was not sent.

Through the API (the app's composer) an attachment can also be:

- a line range of a text file (`range: {from, to}`): just those lines go, embedded with the uri `file://…#L<from>-L<to>`, after a line for the agent naming the range; an agent that takes no embedded files gets a link to the range instead, for a file inside the workspace only;
- the last lines of one of the workspace's terminals (`terminal: {id, lines}`, 100 by default, at most 2000): read when the message goes out, without color codes, under a line `<name> · exit <code> · last N lines`; embedded, or as plain text to an agent that takes no embedded files.

### Slash commands and skills

They are sent as prompt text, as in the native CLI. The TUI composer suggests them after `/` and completes with `tab`.

### Plan

An agent's checklist (ACP `plan` or `plan_update` with items; Claude's tasks, Antigravity's `update_steps`, which has no transcript row of its own; Codex and OpenCode send none today, see the spike notes) is kept as the session's `plan` (steps with priority and status, in `sulky s show` and the event `session.plan`); a new list replaces it, `plan_removed` clears it, a new turn does not.

A plan mode's written plan (a markdown plan: Claude's plan mode and Codex's plan review ask to leave plan mode with it, and send it as `plan_update` of type markdown) is kept beside it as `plan_markdown`; a newer one replaces it, a checklist of a later turn clears it, so does `plan_removed` naming it. The newest markdown plan also stays as `last_plan` (`markdown`, `path` of the file the harness wrote it to, `at`, `turn`, and `decided`: the option chosen on its approval request); no checklist, `plan_removed` or turn end clears it, only a different plan replaces it.

Antigravity's plan mode sends no plan update or request: its write of `brain/<session>/implementation_plan.md` is the plan. OpenCode sends none.

### Context and cost

The TUI and the app show how full the context window is, as the agent reports it. The cost so far shows only for sessions on an API key; on a subscription it is not what you pay. `sulky s show` has both, plus the session's title.

### Not available through ACP

Claude's questions with choices (it asks in plain text, so the session waits as usual) and rewinding in place (sulky's [rewind](workspaces.md#rewinding-a-session) forks instead). For those, hand the session off to the native CLI (`H`) and reclaim it later (`R`).

## Update and uninstall

### The app

**Update.** The app checks for updates once a day and asks before it installs one; sulky › Check for Updates… checks at once. Updates come from the appcast of the latest GitHub release, signed with sulky's EdDSA key (Sparkle). Installed with Homebrew, the app updates itself the same way (`brew upgrade` leaves it alone: the cask says `auto_updates`). Before an update replaces the app, it unregisters the daemon's login item, which stops the daemon; the new version registers it again when it starts, so the daemon always runs the binary of the app you have. Sessions keep running across all of this: they live in their shims, and the new daemon reattaches them.

**Uninstall.** Use sulky › Uninstall sulky…: it removes the login item (which stops the daemon) and the `/usr/local/bin/sulky` link, and only if you ask, stops the running agents and deletes `~/.sulky`. Then move the app to the Trash. With Homebrew, `brew uninstall --cask sulky-app` removes the login item and the app; `brew uninstall --zap --cask sulky-app` also deletes `~/.sulky` and the app's settings.

If you only move the app to the Trash, macOS keeps the login item registered but has nothing left to start: the daemon stops when you log out (or when it exits for any other reason) and does not come back. Running sessions are not stopped: each harness keeps running in its shim, still working and writing its log, but without a daemon nobody answers its approvals or sends it prompts. To end them, reinstall the app (its daemon reattaches them) or run `pkill -f "sulky shim"`. Remove the stale entry under System Settings › General › Login Items, and the `/usr/local/bin/sulky` link (it now points nowhere) with `sudo rm /usr/local/bin/sulky`. `~/.sulky` stays until you delete it.

### The CLI

`brew upgrade sulky` and `sulky install` again update the Homebrew CLI. On Linux, see [sulky on Linux](linux.md).

## Concepts

- **Project.** A named group of one or more repos, defined in `~/.sulky/config.toml`, with its default harness, scripts, MCP servers and approval policies.
- **Repo.** A directory on disk, usually a git checkout. A path that is not a git repo is linked into workspaces as it is.
- **Workspace.** Where one task happens: a worktree per repo on a new `sulky/<name>` branch or one you pick, or the project folder itself, with its own ports and terminals. Named `project/workspace`; the project alone means its main workspace.
- **Session.** One run of the agent in a workspace, shown as a run in the workspace's history. At most one is active; older ones stay in the history. Each prompt begins a turn. The CLI says session; the terminal UI and the app say workspace and agent.
- **Subagent.** Work the agent hands to a helper of its own. sulky follows its task, status and report, and routes its approvals to you.
- **Harness.** The coding agent that runs a session: Claude Code, Codex, OpenCode, Antigravity CLI or any other ACP agent you configure.
- **Inbox.** Everything that waits for you, across all projects, most urgent first.
- **Approval.** A request from the agent to run a tool. You allow it once, allow it always or deny it, unless a policy answers first.
- **Policy.** A per-project rule that answers approvals automatically. Chained shell commands are never allowed by one.
- **Handoff.** You take a session out of sulky, continue it in the harness's own CLI and reclaim it later.

A planner can also propose another workspace, with its own files and agent. The [product glossary](../PROJECT.md#4-concepts) has the shared vocabulary and the [workspace guide](workspaces.md) covers branches, direct workspaces and handoff.

## How it works

```text
 sulky CLI · sulky ui · sulky.app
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
- **Shims.** Each session runs in its own small process that owns the agent's stdio and logs every message, so killing or upgrading the daemon never ends a session: the new daemon reattaches and rebuilds the state from the log.
- **Clients.** The CLI, the terminal UI and the app all use the same API, and only that.

[ARCHITECTURE.md](../../ARCHITECTURE.md) explains the inside: processes, the event log, recovery, the API and the design decisions.

## Where to go next

- [The terminal UI](tui.md) and [the macOS app](app.md).
- [Sessions, approvals and stops](sessions.md), and [workspaces, commits and pull requests](workspaces.md).
- [Harnesses, notifications and security](harnesses.md), [sulky on Linux](linux.md) and [troubleshooting](troubleshooting.md).
- Reference: [configuration](../reference/configuration.md), [CLI](../reference/cli.md), keys of [the TUI](../reference/tui-keys.md) and [the app](../reference/app-keys.md).
