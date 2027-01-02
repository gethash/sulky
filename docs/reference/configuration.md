# Configuration reference

`~/.sulky/config.toml` is the source of truth for projects and harnesses.
- `sulky project add`, `project set`, `project rm`, `project repo add|rm`, `sulky policy add|set|rm|mv` and `sulky harness update` edit it as text, so your comments survive; so do the app's settings for notifications and the daemon. Each change is checked before it is written: one that would not load is refused, and the file stays as it was.
- Running sessions keep their harness, model, mode and effort; the next start or reclaim uses the new settings.
- `sulky project move` and `sulky project group rename|rm` (API `project.arrange`) write the `[sidebar]` table: the order of the projects and their groups. Everything else in the file stays, comments included; an arrangement that reads like no `[sidebar]` at all (every project by id, no groups) removes the table again.
- `sulky project rm` and the app's Settings › Projects (−) remove a project (API `project.remove`): its `[project.<id>]` table and the tables under it leave the file, comments elsewhere stay. A project with an active session or a workspace that is not archived asks first. Confirmed, it stops the project's active sessions (also mid-turn) before the file changes, since nothing would show or end them afterwards; a session handed off to your terminal or waiting for an approval refuses the removal. Worktrees and branches stay on disk, and adding the project again with the same id brings its workspaces back. A project taken out of the file by hand leaves its sessions running: `sulky doctor` lists them with the `sulky s stop` that ends them.
- After editing it by hand, run `sulky project reload` or send `SIGHUP` to the daemon.
- An invalid file is rejected as a whole, with the reasons, and the previous configuration stays in effect.

```toml
[daemon]
path          = "/opt/homebrew/bin:/usr/bin:/bin"   # PATH for harnesses, git and scripts (set by sulky install / sulky path --save)
stalled_after = "10m"           # running without any event this long → "stalled"
port_range    = [20000, 29999]
port_block    = 10              # ports per workspace: $PORT … $PORT+9
conflict_check = "5m"           # how often the git check runs: overlapping changes, ahead/behind, change size ("0" turns it off)
clone_dir     = "~/src"         # where `sulky project clone` clones into when no folder is named
upload_max    = "200MB"         # the most one uploaded file may be
upload_quota  = "1GB"           # the most a workspace holds in .sulky/uploads
upload_keep   = "14d"           # how long an upload stays in a main or direct workspace
key_store     = "auto"          # where API keys and forge tokens are kept: auto, keychain, systemd-creds or file

[editor]
name    = "auto"                # "auto": the first installed editor sulky knows; or vscode, zed, sublime, goland, xcode, …
command = ""                    # replaces the named editor's command, e.g. "code-insiders" with name = "vscode"
remote  = "auto"                # the editor for a daemon on another machine: "auto", "off", or vscode, grokbuild, windsurf, zed

[notify]
macos        = true
ntfy_url     = "https://ntfy.sh/<secret-topic>"
ntfy_details = false            # true sends agent text and commands to ntfy, too
min_interval = "60s"            # at most one notification per session in this interval

[forge.github]                  # pull requests; the token: sulky forge login github, GH_TOKEN or `gh auth login`
api_url = "https://api.github.com"
hosts   = ["github.com"]        # remote hosts served by this API (add your GitHub Enterprise host)

[forge.gitlab]                  # merge requests; the token per host: sulky forge login gitlab --host <host>
hosts   = ["gitlab.com", "git.example.org"]   # each host has its API at https://<host>/api/v4

[forge.forgejo]                 # sulky forge login forgejo --host <host>
hosts   = ["codeberg.org"]      # API at https://<host>/api/v1

[sidebar]                       # the order of the projects, and groups (sulky project move)
projects = ["notes"]            # ungrouped projects first, in this order

[[sidebar.group]]               # then the groups, in this order
name     = "Work"
projects = ["shop", "api"]

[project.shop]
name       = "Shop"
harness    = "claude"           # default harness of the project
model      = "sonnet"           # applies to the default harness only
mode       = "default"          # ACP mode of the default harness (e.g. default, acceptEdits)
effort     = "high"             # reasoning effort of the default harness
approvals  = "ask"              # every harness asks before edits/commands → policies and inbox apply; "harness" (default) leaves it to the harness
copy_files = [".env"]           # copied from the main checkout into each new worktree
branching  = "new"              # new workspaces: a worktree on a new branch; "pick" an existing branch; "direct" the project folder
setup      = "npm ci"           # runs in every new workspace (login shell)
run        = "npm run dev -- --port $PORT"
teardown   = "docker compose down"
notify     = true
commit_trailer = true           # commits name the agents that worked here: "Assisted-by: <agent> <model>"
sulky_tools    = true           # sessions get sulky's MCP tools: read_terminal; with a git repo commit, pull_request, pr_status
agent_prs      = "propose"      # the pull_request tool proposes in the inbox; "open" opens at once
agent_workspaces = "propose"    # start_workspace proposes in the inbox; "start" starts at once, "off" hides the tools
max_agent_workspaces = 3        # under "start": at most this many started workspaces per planner, then it proposes; 0: no limit
archive_landed = "never"        # "now" or an age ("1d", "36h"): the daemon archives a workspace whose work landed once it rested that long

[[project.shop.repo]]
name = "site"
path = "~/git/shop-site"

[[project.shop.repo]]
name = "api"
path = "~/git/shop-api"
default_branch = "main"         # base of new worktrees (default: origin/HEAD or the current branch)

[[project.shop.mcp]]            # passed to every harness at session start
name    = "docs"
command = ["npx", "-y", "<mcp-server-package>", "~/docs"]
env     = { DOCS_ROOT = "~/docs" }

[[project.shop.mcp]]            # an MCP server over HTTP
name    = "tickets"
type    = "http"
url     = "https://mcp.example.com/tickets"
headers = { Authorization = "Bearer <token>" }

[[project.shop.policy]]         # first match wins; no match → ask
kind   = "read"
action = "allow"

[[project.shop.policy]]
name    = "lint"                # optional; the transcript says "allowed by policy “lint”"
kind    = "execute"
command = "^(npm (test|run lint)|go test)"
action  = "allow"               # never allows chained commands (&&, |, ; …) unless allow_compound = true

[[project.shop.policy]]
kind    = "execute"
command = "rm -rf|sudo "
action  = "deny"

[[project.shop.policy]]
kind   = "edit"
path   = "^/Users/me/git/shop-site/"  # an allow rule must cover every path a tool touches
action = "allow"

[[project.shop.policy]]
kind           = "execute"
command        = "^make "
action         = "allow"
allow_compound = true           # also "make a && make b"

[[project.shop.policy]]
tool   = "sulky.commit"         # one MCP tool by name, <server>.<tool>
action = "allow"

[harness.claude]                # only needed to override the built-in values
command = ["npx", "-y", "@agentclientprotocol/claude-agent-acp@0.120.1"]
auth    = "subscription"        # subscription | api_key | provider

[harness.opencode]
command = ["opencode", "acp"]
auth    = "provider"
```

Durations use Go syntax (`90s`, `10m`, `1h30m`). A `[daemon]` or `[notify]` value the daemon could not use (a duration that does not parse, `port_range` outside 1024–65535, reversed, or smaller than one block, `port_block` outside 0–1000, an `ntfy_url` that is no http(s) URL) is an error when the file loads, not a silent default.

## `[daemon]`

| Key | Default | Meaning |
|---|---|---|
| `path` | – | the `PATH` for everything the daemon starts (harnesses, git, scripts, shells, editors); a leading `~` in an entry is expanded. Unset: the daemon keeps the `PATH` it was started with, which under launchd is only `/usr/bin:/bin:/usr/sbin:/sbin`. Changes apply to new sessions and scripts |
| `stalled_after` | `"10m"` | a running session without any message for this long counts as stalled; a planner's `wait` stays 120 s below it (see `wait_max`) |
| `port_range` | `[20000, 29999]` | ports handed out to workspaces |
| `port_block` | `10` | ports per workspace |
| `key_store` | `"auto"` | where API keys (`sulky harness key set`) and forge tokens (`sulky forge login`) are kept on the daemon's machine. `auto`: the macOS keychain on macOS; on Linux `systemd-creds` where `systemd-creds --user` really encrypts and decrypts here (a probe, systemd 256 or later with a user manager), else the file store. `keychain`: macOS only. `systemd-creds`: one credential per account in `$SULKY_HOME/keys/<account>.cred`, encrypted by systemd for your user (`systemd-creds --user encrypt`); a copy of the folder is useless without the host's credential key. `file`: one file per account in `$SULKY_HOME/keys/<account>`, folder mode 0700, files 0600, written atomically; a folder or file that group or others can access is refused with the `chmod` to run, as ssh does for a private key. Account names are percent-escaped into file names (`forge:github` is `forge%3Agithub`). The file store and systemd-creds protect against other users of the machine, not against a process of your own user, which is also all the macOS keychain does. An explicit value is never replaced by another store: if it cannot work here, `sulky doctor` says so and keys cannot be stored. With `auto` on Linux, a key already in the file store stays readable once systemd-creds works, and setting it again moves it. Changing the value does not move existing keys; set them again. Takes effect at once |
| `conflict_check` | `"5m"` | how often the git check runs (overlapping changes between workspaces, commits ahead and behind, change size); it also runs for a workspace at once when a turn there ends, after a commit, push or fetch, on pull request progress and when its refs change; `"0"` turns it off, and with it the git numbers in `status`, `ws ls` and the TUI |
| `clone_dir` | `"~/src"` | the folder `project.clone` (`sulky project clone <url>`) clones into when the caller names no target: `<clone_dir>/<repository name>`. A leading `~` is the daemon user's home; a relative path is refused. The clone must not exist or be an empty folder. It runs no hooks, no filters and no submodules of the repository, and fails or is cancelled without leaving a partial folder |
| `upload_max` | `"200MB"` | the most one file may be that a client uploads to a workspace (`upload.begin` refuses a bigger one before any byte is sent; `system.check` reports it, so a client refuses the file before it reads it). A size is digits with an optional unit: `512KB`, `200MB`, `1GB` (powers of 1024), or plain bytes. A value above `upload_quota` is limited by it |
| `upload_quota` | `"1GB"` | the most a workspace holds in `.sulky/uploads`, counting what is committed and what is still being sent. Direct workspaces and `main` share the project folder, so they share its quota; `system.check` reports it as `upload_quota` |
| `upload_keep` | `"14d"` | how long an uploaded file stays in a `main` or direct workspace, where archiving removes no folder (an age like `14d` or `36h`). In a worktree uploads go with the worktree when it is archived |

### Uploads

A client of a daemon on another machine cannot hand it a path, so a file that is no picture and no text the prompt can carry (a PDF, a binary, anything big) and a folder (as one `.tar`) are uploaded first: `upload.begin`, `upload.put`, `upload.commit` (`sulky s prompt --attach` does it); a client whose person took the file away again deletes it with `upload.delete` (the stored name, a missing file is no error). The file lands in `<workspace>/.sulky/uploads/<short id>-<name>` (mode 0600, folders 0700; a name is cut to one safe path element of at most 120 bytes) and the prompt names it by path, so the agent reads it itself, under its own permission rules; nothing of its content goes into the session's log. sulky adds `.sulky/` to the repository's `info/exclude` (for a worktree, in the common git directory) so git and diffs never see it. It writes nothing through a `.sulky` or `uploads` that is a symlink or no folder, and removes only files under `.sulky/uploads`: an upload that nobody sent a chunk to for 10 minutes, the part files of a daemon that restarted mid-upload, and in `main` and direct workspaces what is older than `upload_keep`. Purging an archived workspace empties what its folder still holds when no active workspace shares it.

## `[editor]`

The editor that Open in Editor (the app's ⌘O, `o` in `sulky ui`, `sulky ws open`) starts. The daemon looks for editors on its own machine, along `[daemon] path` and in `/Applications` and `~/Applications`, and hands clients a ready command line; a client runs it where the daemon runs, so with a daemon on another machine that command is of no use: `remote` says which editor of the client's own machine opens the files there instead. Detection runs no code from a repo.

| Key | Default | Meaning |
|---|---|---|
| `name` | `"auto"` | `"auto"` takes the first editor found, in this order: VS Code, Grok Build, Windsurf, Zed, VSCodium, Sublime Text, JetBrains, Nova, BBEdit, Xcode. Or an editor id: `vscode`, `grokbuild`, `windsurf`, `vscodium`, `zed`, `sublime`, `idea`, `webstorm`, `pycharm`, `goland`, `rustrover`, `phpstorm`, `clion`, `rubymine`, `datagrip`, `nova`, `bbedit`, `xcode`. An unknown name is refused when the file loads, `cursor` too: Cursor is now Grok Build, write `grokbuild`. A named editor that is not installed counts as none found: Open in Editor is off, it does not fall back to another |
| `command` | – | the command to run instead of the editor's own, a name looked up along `path` or a path (`code-insiders`, `/opt/bin/zed`). It needs a `name`, since the editor decides how a folder and a line are passed |
| `remote` | `"auto"` | the editor that opens the workspace of a daemon on another machine, looked up on the machine the client runs on (not the daemon's), over SSH to the host the person configured in the app. `"auto"` takes the first installed editor that can, in the order above: VS Code, Grok Build, Windsurf or Zed. `"off"` never opens files on another machine. Or one of `vscode`, `grokbuild`, `windsurf`, `zed`; any other editor is refused when the file loads, since it cannot open files on another machine (VSCodium and Sublime Text have no remote form, a JetBrains IDE needs Gateway, whose link wants more than an SSH alias). A named editor that is not installed there counts as none. Clients read it from `config.editor`; the daemon does not use it |

How an editor is told what to open: the VS Code family takes `--goto file:line`, and a workspace with several repos opens through a generated `.code-workspace` file; Zed and Sublime Text take each repo's folder (`file:line` for the line) and show them in one window; the JetBrains IDEs, Nova, BBEdit and Xcode take the workspace folder, or only the file (`--line N`, `-l N`, `+N`, as each one writes it). An app that ships no command opens through `open -a`, without the line. `sulky ws open --editor <id>` overrides the setting for one call. Over SSH, VS Code, Grok Build and Windsurf take `--remote ssh-remote+<host>` before the same folder and `--goto file:line`, with the generated `.code-workspace` file for several repos; Zed takes `ssh://<host>/<path>` for each folder and `ssh://<host>/<file>:<line>` for the file. `sulky ws open` and `o` in `sulky ui` use it when the app set `SULKY_SSH_HOST` in their terminal, else they print the path on the daemon's machine. The app's Settings › Daemon edits the same keys; an editor installed meanwhile is found within 30 seconds.

## `[notify]`

| Key | Default | Meaning |
|---|---|---|
| `macos` | `true` | macOS Notification Center: through the app while it runs, through the app's executable (as sulky) while it is closed, through `osascript` (as Script Editor) for a daemon from `sulky install` |
| `ntfy_url` | – | full ntfy topic URL; empty means no ntfy |
| `ntfy_details` | `false` | also send agent text and commands to ntfy (a private server's token is no key here: `config.set_notify`'s `ntfy_token` stores it in the key store, account `notify:ntfy`) |
| `min_interval` | `"60s"` | at most one notification per session in this interval (approvals on this machine excepted) |

## `[forge.github]`

| Key | Default | Meaning |
|---|---|---|
| `api_url` | `"https://api.github.com"` | REST API base URL |
| `hosts` | `["github.com"]` | remote hosts this API serves; a workspace repo's `origin` must be on one of them |

The token comes from the key store (`sulky forge login github`; [`[daemon] key_store`](#daemon)), else from `GH_TOKEN` or `GITHUB_TOKEN` in the daemon's environment (only while `api_url` is `https://api.github.com`; for any other `api_url`, GitHub Enterprise, from `GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN` instead, so a github.com token never goes elsewhere), else from the GitHub CLI's login: `gh auth token --hostname <first of hosts>`, with `gh` found in the daemon's `PATH` (`[daemon] path`). gh runs with a 5-second timeout and only the variables it needs to find its login (`HOME`, `PATH`, `XDG_*`, `GH_CONFIG_DIR`, …); its answer is used again for 30 seconds. `sulky forge status` names the source (`keychain`, `GH_TOKEN`, `gh`, …).

## `[forge.gitlab]` and `[forge.forgejo]`

| Key | Default | Meaning |
|---|---|---|
| `hosts` | `["gitlab.com"]` / `["codeberg.org"]` | the instances; each has its own token and its API at `https://<host>/api/v4` (GitLab) or `/api/v1` (Forgejo). A host belongs to one forge. |
| `api_url` | – | the API of the only host, when it is not at the default place (an instance under a path or on another port) |

## `[sidebar]`

The order in which clients list the projects (the app's sidebar, `sulky ui`, `sulky project ls`, `status`), and one level of named groups. The ungrouped projects come first, then the groups, each in the order written. A client changes it with `project.arrange`; written by hand it needs `sulky project reload`.

| Key | Meaning |
|---|---|
| `projects` | the ungrouped projects, by id, in order |
| `[[sidebar.group]]` | one group: `name` (not empty, at most 64 characters, unique) and `projects`, the ids in it, in order |

How it is read:

- A project that no list names goes to the end of the ungrouped ones, in id order among those; a project you add this way needs no entry.
- An id that is no project is skipped, an id listed twice counts at its first place, and a group without a project is dropped. None of this is an error: removing a project by hand does not break the file.
- Without `[sidebar]` the projects are listed by id, none grouped.
- sulky writes the whole table, in one place: where it stood, else right before the first `[project.…]` table. It writes the order it reads (every project named once, no empty group, no unknown id), and removes the table when that is the default order.
- `sulky project rm` takes the project's id out of it.

A project's workspaces are listed `main` first, then the newest first. The app's and the TUI's project tree lists `main` as "your folder", first, only once it has a session.

## `[project.<id>]`

The id must match `[a-z0-9][a-z0-9_-]*`, at most 63 characters, without dots: it is a bare TOML key, and `[project.a.b]` would be a table inside the project `a`. The app derives it from the name (spaces and dots become one `-`).

| Key | Default | Meaning |
|---|---|---|
| `name` | the id | display name |
| `harness` | `"claude"` | default harness |
| `model` | the agent's default | model for the default harness |
| `mode` | the agent's default | ACP session mode for the default harness; wins over `approvals` |
| `stop` | – | the [stop](../guide/sessions.md#mode-model-and-effort) new sessions start in (`plan`, `ask`, `edits`, `auto`); sets the mode, so `mode` is ignored while it is set; a start that names a mode or stop of its own (`s start --mode`) overrides both. With `approvals = "ask"` only `plan` or `ask`. It is also how far an agent may go for another: under `agent_workspaces = "start"` an agent's `start_workspace` with `edits` or `auto` beyond it waits for you |
| `effort` | the agent's default | reasoning effort for the default harness (e.g. `low`, `high`; `sulky s options` lists the values) |
| `approvals` | `"harness"` | `"ask"` makes every harness ask before edits and commands |
| `copy_files` | `[]` | globs relative to each repo, copied from the main checkout into new worktrees; never committed |
| `branching` | `"new"` | where a new workspace works: `new` a worktree on a new branch `sulky/<name>`, `pick` a worktree on an existing branch named at creation, `direct` the project folder itself (see [where a workspace works](../guide/workspaces.md#where-a-workspace-works)); a project without git repos always works directly |
| `archive_landed` | `"never"` | `"now"` or an age (`1d`, `36h`): the daemon archives a [worktree workspace whose work has landed](../guide/workspaces.md#archiving) (every branch merged or its pull request merged) once nothing happened in it for that long, if it has no uncommitted changes and no running terminal, and deletes the branches sulky created. An agent that only waits for its next prompt is stopped; one mid-turn, waiting for an approval or handed off keeps the workspace. It never purges; the archive is marked `archived_by` `auto` |
| `setup` | – | script run in every new workspace (not in a direct one) |
| `run` | – | script for `ws run` and `r` (usually a dev server on `$PORT`) |
| `teardown` | – | script run by `ws archive` of a worktree workspace (never in the project folder) |
| `notify` | `true` | notifications for this project |
| `commit_trailer` | `true` | `ws commit` and the agent's `commit` tool add the `Assisted-by:` trailer; `false` leaves it out, as does `--no-trailer` for one commit (`--trailer` adds it to one commit anyway). With it on, a commit the agent makes also names its session and turn (`Sulky-Session:`, `Sulky-Turn:`), so History and the Timeline can show who made it: the `commit` tool adds them, and for the agent's own `git commit` the harness (not terminals or the dev server) runs git with sulky's hooks (`core.hooksPath` = `~/.sulky/hooks` through `GIT_CONFIG_*`, `SULKY_TURN_FILE` and `SULKY_ASSISTED_FILE`), which add the session's `Assisted-by:` line too. The hooks run the repository's own hooks as before and never fail a commit. `false` turns both off, hooks included; a change applies from the next start or reclaim of a session. Codex passes the variables to its shell under its default `shell_environment_policy`; a policy of your own that drops `GIT_CONFIG_*` only costs the session lines, one that drops `GIT_CONFIG_KEY_<n>` but keeps `GIT_CONFIG_COUNT` makes every git command in the agent's shell fail ([findings](../spikes/codex.md)) |
| `sulky_tools` | `true` | sessions get sulky's MCP server: `read_terminal` and, unless `agent_workspaces = "off"`, the orchestration tools; in a workspace with a git repo also `commit`, `pull_request` and `pr_status` |
| `agent_prs` | `"propose"` | what the `pull_request` tool does: `propose` puts it into the inbox for you to open, `open` pushes and opens it at once |
| `agent_workspaces` | `"propose"` | what the `start_workspace` tool does: `propose` puts the workspace into the inbox for you to start (`sulky inbox start`), `start` creates it at once (an agent's `edits` or `auto` beyond `stop` still waits for you), `off` leaves out all orchestration tools; the TUI sets it with `m` on the project's line (see [agents that start workspaces](../guide/workspaces.md#agents-that-start-workspaces)) |
| `max_agent_workspaces` | `3` | under `agent_workspaces = "start"`: how many started workspaces that are not archived a planner may have before its next `start_workspace` becomes a proposal in the inbox (the tool says why); `0` means no limit. Workspaces you start from a proposal count too, but starting one is never refused |

## `[[project.<id>.repo]]`

At least one per project.

| Key | Default | Meaning |
|---|---|---|
| `name` | required | short name: `[a-z0-9][a-z0-9._-]*`, at most 63 characters (a dot is allowed, unlike a project id); also the directory name inside a workspace |
| `path` | required | the main checkout (`~` is expanded) |
| `default_branch` | `origin/HEAD`'s branch, else the current branch | base of new worktrees |

If you remove a repo from a project, it is archived in sulky's database. Older workspaces may still have a worktree of it.

## `[[project.<id>.mcp]]`

| Key | Meaning |
|---|---|
| `name` | required. `sulky` is taken by sulky's own server: a project server of that name replaces it, so sulky's tools are off in the project's sessions and the server's calls may be read as sulky's; a start warning and `project check` say so |
| `type` | empty for a local server (stdio), or `"http"` / `"sse"` |
| `command`, `env` | stdio: the command (`~` is expanded) and its environment |
| `url`, `headers` | http/sse: the endpoint and request headers |

## `[[project.<id>.policy]]`

| Key | Meaning |
|---|---|
| `name` | optional label, shown where the rule decides; not part of the rule (renaming keeps its count) |
| `kind` | `read`, `edit`, `delete`, `move`, `search`, `execute`, `think`, `fetch`, `switch_mode`, `other`; empty or `"*"` for any |
| `command` | regular expression on the shell command; a shell wrapper (`/bin/zsh -lc "<script>"`, an argv list) comes off first, deny and ask rules also see the command as written |
| `path` | regular expression on file paths and URLs |
| `tool` | one MCP tool, `<server>.<tool>` (e.g. `sulky.commit`); matched exactly, by the harness's `mcp_tool_name` |
| `action` | required: `allow`, `deny` or `ask` |
| `allow_compound` | `false`; `true` lets this allow rule match chained commands |

See [Approvals and policies](../guide/sessions.md#approvals-and-policies) for how rules are matched.

## `[harness.<name>]`

| Key | Default (`claude` / `opencode` / new) | Meaning |
|---|---|---|
| `command` | see [Harnesses](../guide/harnesses.md#harnesses) / required for a new one | the ACP agent's command line |
| `auth` | `subscription` / `provider` / `subscription` | `subscription`, `api_key` or `provider` |
| `key_env` | `ANTHROPIC_API_KEY` (Codex: `OPENAI_API_KEY`, Antigravity: `GEMINI_API_KEY`) | variable that gets the key from the key store when `auth = "api_key"` |
| `ask_mode` | `default` / – / – (Codex: `read-only`, Antigravity: `default`) | ACP mode that makes the agent ask (`approvals = "ask"`) |
| `ask_env` | – / permission config / – | extra environment that makes the agent ask |
| `agent_label` | `Claude` / `OpenCode` / the harness's name (Codex: `Codex`, Antigravity: `Antigravity`) | the agent's name in the `Assisted-by:` trailer of commits. A harness of your own whose `command` runs a built-in adapter (the same npx package at any version, or the same program: `opencode`, `agy`) inherits that harness's label, its place among the accounts of `account.usage`, whether its adapter reports plan windows itself (Claude's), its `sulky harness update` note and OpenCode's billing warning, so a second Claude account signs as `Claude`, not `claude-work` |
| `resume` | `cd {cwd} && claude --resume {id}` / `cd {cwd} && opencode --session {id}` / – (Codex, Antigravity: see [Harnesses](../guide/harnesses.md#harnesses)) | command shown on handoff; `{cwd}` and `{id}` are replaced |
| `resume_install` | `npm install -g @anthropic-ai/claude-code` / `npm install -g opencode-ai` / – (Codex: `brew install codex`, Antigravity: its `curl … \| bash` installer) | how to install the program `resume` runs (the first word of its last `&&` step); shown by `sulky doctor` and on handoff while that program is not on the PATH |
| `reclaim` | `resume` / `resume` / `resume` | how a reclaim reopens the agent's session: `resume` (ACP `session/resume`, which sends no history back; falls back to `load` when the agent does not offer resume or the call fails) or `load` (`session/load`, which replays the history first) |
| `skip_ends_turn` | – / `true` / – | declining one of the agent's [questions](../guide/sessions.md#questions-with-choices) ends its turn (OpenCode ends it cancelled), so the app and TUI say so beside Skip |
| `in_use_reason` | – / – / – (Codex: `thread_active_writer`) | the `data.reason` with which `session/resume` or `session/load` refuses a session another client of the harness still holds; a reclaim that meets it fails with a clear message (`session_in_use`) instead of the agent's error |
| `in_use_fix` | – / – / – (Codex: `codex app-server daemon stop`) | the command that frees such a session, named in that message; sulky never runs it |
| `ask_modes` | `default`, `plan` / – / `ask_mode` (Codex: `read-only`, Antigravity: `default`, `plan`) | modes in which the agent still asks before edits and commands; with `approvals = "ask"`, leaving them needs a confirmation |
| `env` | `CLAUDE_CODE_ENABLE_TODO_TOOLS=1`, `CLAUDE_CODE_ENABLE_TASKS=1` (the checklist as plan entries), `CLAUDE_CODE_ARTIFACT=1` (the claude.ai artifact tools) / – / – | extra environment for the harness (your keys win over the built-in ones); values are expanded with the daemon's environment, except that with `auth = "subscription"` a variable that looks like a secret (`ANTHROPIC_*`, `*_KEY`, `*_TOKEN`, `*_SECRET`, `*_PASSWORD`) expands to nothing, with a warning |
| `login` | Claude Code's keychain item and `~/.claude/.credentials.json` / `~/.local/share/opencode/auth.json` / – (Codex: `file:~/.codex/auth.json`, Antigravity: `keychain:gemini`, `file:~/.gemini/antigravity-cli/antigravity-oauth-token`) | where the harness keeps its own login, for `sulky doctor`: `keychain:<service>` or `file:<path>`; any one found counts |
| `login_provider` | `Claude` / – / – (Codex: `ChatGPT`, Antigravity: `Google`) | whom that login belongs to, shown with it (`harness.list`); empty for a login that holds keys of several providers |
| `login_command` | `claude /login` / `opencode auth login` / – (Codex: `codex login`; Antigravity: `agy acp --login`) | the command that logs the harness in, run in a terminal on the daemon's machine; shown in `harness.list` (`login_command`) so a client can offer "Log in on <host>" (`ssh -t host <command>`) for a daemon on another machine. Antigravity's is headless (a Google link, a code pasted back), so it works over `ssh -t` |
| `login_fix` | how to log in with `claude` / – / – (Antigravity: `agy acp --login`) | what `sulky doctor` tells you to do when it finds no login; empty: a generic hint |
| `cli_version` | the SDK's `claudeCodeVersion` / – / – | where an npx adapter's installation names the agent it bundles, `<file under node_modules>:<JSON key>`; shown by `harness.list` |
| `stops` | `{ plan = ["plan"], ask = ["default"], edits = ["acceptEdits"], auto = ["auto"] }` / `{ plan = ["plan"], ask = ["build"], edits = ["build"], auto = ["build"] }` / – (see [stops](../guide/sessions.md#mode-model-and-effort)) | what each stop sets: `{ plan = ["plan"], ask = ["default"], … }`, each entry a value of the mode option or `option=value` (an option's id or category), applied in order; a stop left out is not available |
| `mcp_tool_name` | `mcp__{server}__{tool}` / `{server}_{tool}` / `{server}.{tool}` (also Antigravity's) | how the harness names an MCP tool in a permission request, for policies with `tool` (Codex names none and Antigravity names every one `call_mcp_tool`: sulky takes server and tool from the tool call); empty: tool rules never match |
| `ask_mcp_env` | – / `OPENCODE_CONFIG_CONTENT = {"permission":{"{server}_*":"ask"}}` / – | per environment variable, a JSON object template merged into that variable's `ask_env` value once for every MCP server the session gets (the project's, plus sulky's own `sulky` when the session gets it); `{server}` becomes the server's name with every character outside letters, digits, `_` and `-` replaced by `_`. Objects merge by key and keep their order, arrays are appended to. This is how OpenCode asks before MCP tools. A value that is not a JSON object is ignored, with the start warning |
| `ask_skips_mcp` | – / `true` / – | the harness runs MCP tools without asking even with `approvals = "ask"`. Inherited from the built-in harness; it takes effect only when no valid `ask_mcp_env` applies. Then sulky warns at start and in `project check` where MCP servers are configured, leaves out its own `commit` tool, and `agent_workspaces = "start"` proposes. `false` overrides it: set it when your own `ask_env` already covers MCP tools. An `ask_env` of your own gets no built-in `ask_mcp_env` rule, so it keeps the warning unless you also set `ask_mcp_env` or `ask_skips_mcp = false` |
| `wait_max` | `480` / `480` / `270` (Codex: `480`, Antigravity: `120`) | seconds one call of a planner's `wait` tool blocks at most on this harness; kept 120 s below `[daemon] stalled_after` (at least 30). It must stay below the harness's own limit for an MCP tool call: Codex fails one after 300 s unless `mcp_config_env` raises it, Antigravity after 180 s, Claude and OpenCode did not give up up to 620 s, but OpenCode and Antigravity log nothing during the call |
| `limits_args` | – / – / – (Codex: `["cli", "app-server"]`) | arguments that, after `command`, start a Codex app-server; the daemon asks it for the plan windows (`account/rateLimits/read`, no tokens) after each turn, every 5 minutes while a session of the harness is open and when a client looks at windows older than 10 minutes. Only with `auth = "subscription"`; `[]` asks nothing |
| `limits_command` | – / – / – (Antigravity: `["agy", "usage", "--json"]`) | a command that prints the plan windows the way `agy usage --json` does; the daemon runs it at the same times as `limits_args` and keeps each group as a limit of its own, its weekly window as `seven_day` (daily: `one_day`). Only with `auth = "subscription"`; `[]` asks nothing |
| `mcp_config_env` | – / – / – (Codex: `CODEX_CONFIG`) | a variable that takes sulky's own MCP server as Codex config JSON (`{"mcp_servers": {"sulky": {command, args, env, tool_timeout_sec}}}`, merged into what `env` sets there; a server of your own named `sulky` there is replaced, with a start warning) instead of `session/new`, with `tool_timeout_sec` = the wait cap + 120. The project's MCP servers stay in `session/new` |
| `process_dir` | `session` / `workspace` / `workspace` (Codex: `session`, Antigravity: `workspace`) | where the harness process starts: `workspace` or `session` (its directory under `~/.sulky/sessions`); the agent works in the workspace either way. `session` keeps a repo's `.npmrc` (`before=`, a registry) from deciding which adapter `npx` installs |

Claude sessions get the claude.ai artifact tools (`mcp__claude-artifacts__*`: canvases, design systems, pages) through `CLAUDE_CODE_ARTIFACT=1`, an undocumented switch of Claude Code 2.1.340 and later; without it Claude Code offers them only in its own IDE extensions. A later Claude Code may rename or drop the switch: the tools are then missing, nothing else breaks. `env = { CLAUDE_CODE_ARTIFACT = "0" }` turns them off. Findings in [spike-m0](../spikes/claude-code.md#artifacts-claude-code-21340-and-later).
