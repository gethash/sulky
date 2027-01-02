# Workspaces, pull requests and handoff

Where a task happens, how its work becomes commits and pull requests, and how a session is handed over or rewound.

## Workspaces

### What `sulky ws new <project> [name] [prompt]` does

1. **Worktrees.** It creates `~/.sulky/worktrees/<project>/<name>/` with a git worktree per repo on the branch `sulky/<name>`.
   - The worktree starts from `default_branch`, or else from the branch of `origin/HEAD` if it exists locally, or else from the current branch of the main checkout.
   - If `sulky/<name>` already exists, for example from an archived workspace with the same name, `ws new` continues that branch (the dry run says so, `reused`). To bring an archived workspace back with its history, use `sulky ws restore` instead (see [archiving](#archived-workspaces)).
   - A repo path that is not a git repo is symlinked.
   - With a single repo, the workspace path is that repo's worktree.
2. **`copy_files`.** It copies the `copy_files` globs (relative to the repo, for example `.env` or `config/local/`) from the main checkout into each worktree. These files never count as changes and are never committed.
3. **Ports.** It reserves a port block: the lowest block of `port_block` ports in `port_range` that no other workspace uses and whose first port is free right now.
4. **Setup.** It runs the `setup` script in the workspace terminal `setup` and prints its output. If setup fails, the workspace is in the inbox and no session starts. A first prompt you gave with `ws new` is not lost: when a setup runs, the daemon holds it and starts the session once a run of the setup succeeds (`sulky ws setup <workspace>` after a failure; `ws new` says so). When no setup runs, the CLI starts the session itself, so an error or warning of the start shows right there.
5. **Session.** It starts a session with the project's harness, unless you pass `--no-session`.

#### The same workspace in several projects

When one change has to be followed up in many projects (a new version of a shared builder or theme in every site, a CI rule in every repo), give the projects comma-separated, or a sidebar group:

```bash
sulky ws new site-a,site-b,site-c builder-bump -p "update the builder to v1.4 and fix what breaks"
sulky ws new --group sites builder-bump --dry-run -p "update the builder to v1.4"
```

Each project gets an ordinary workspace with the same name and the same first prompt (`workspace.create_many`), on a new branch from each repo's default branch (or `--base`), with that project's harness, model, stop and setup; `--harness`, `--model` and `--effort` apply to all. A project where the name is taken, or a repo without a commit, is reported with the reason (a taken name with the next free one) and skipped: nothing is renamed, so the workspaces stay findable together. `--dry-run` shows all of it before anything is made. `ws new` exits 1 if a project was skipped.

### Where a workspace works

The project's `branching` key says where a new workspace works; `sulky ws new --place new|branch|direct` (with `--branch`, `--base`), the API's `workspace.create` and the app's New Workspace pick per workspace (`place`):

- **`new`** (the default): a worktree on a new branch `sulky/<name>`, as above. `base` names the branch it starts from.
- **Existing branch** (`branching = "pick"`, `--place branch`): a worktree on a branch you pick (`branch`), local or from `origin`. `project.branches` lists the branches per repo, newest first, with their age and which workspace has each checked out; git checks out a branch in one place only, so a branch held elsewhere is refused, and the dry run (`dry_run`) says where it is. sulky never deletes a branch it did not create (see [archiving](#archiving)).
- **`direct`**: the project folder itself, without worktree, setup or `copy_files`, on whatever branch it is on. It still gets its own port block and terminals, and several direct workspaces may work in the folder at once. They share every file, so each session says which other workspaces with a running session work in the same folder (`shared_with`), each finished turn is marked `shared` while they do, and rewinding files (`session.fork` with `files`) is refused then, since it would also undo the other sessions' work.

A project whose repos are not git repos always works directly; once you run `git init` (and a first commit) in its folder, the next new workspace is a worktree, without a config reload. A git repo without any commit yet (`git init` only) has nothing a branch could start from: a new or restored worktree is refused with "<repo> has no commits yet" (`repo_no_commits`), and only a direct workspace works there. The app's composer and the TUI's `N` form start such a project at Direct and say why (“no commits yet”); New and Existing branch wait for the first commit. `sulky project add` and `sulky project check` warn about such a repo, and `project.branches` marks it (`no_commits`). After the first commit, new workspaces work as usual, without a config reload. `sulky project branches <project>` lists the branches `--branch` can name; `sulky ws new … --dry-run` says what would be created, and where a branch is checked out already.

The workspace's name is optional (`sulky ws new <project> -p "<prompt>"`, or through the API): without one, sulky makes one from the first prompt (`Fix the login bug` → `fix-the-login-bug`, at most four words and 30 characters, `-2`, `-3` … when taken), and the prompt starts the first session once the workspace is ready, like `after_setup`. With neither a name nor a prompt (`sulky ws new <project>`, ↩ in an empty New Workspace composer, `enter` in the TUI's empty `N` form) the workspace takes the next free word of sulky's list (linden, rowan, alder, …) and no agent starts (`branch_auto` on the workspace). The first `session.start` with a prompt then renames its new branch `sulky/<word>` once from the prompt's words, before the agent runs, and only while sulky made that branch, nothing was pushed (no upstream, no remote-tracking branch of that name) and no pull request was opened from it; otherwise, and after any start, the branch keeps the word. The folder always keeps it. `sulky ws rename <workspace> <title>` (`workspace.rename`) gives a workspace a title of yours, `--reset` goes back to the agent's; `sulky ws term rename <workspace> <terminal> <title>` titles a terminal; `sulky ws sessions <workspace>` (`workspace.sessions`) lists its sessions, newest first.

Every process in a workspace (the agent, scripts, shells) gets these variables:

| Variable | Value |
|---|---|
| `PORT`, `SULKY_PORT_BASE` | first port of the workspace's block |
| `SULKY_PORT_COUNT` | ports in the block (`port_block`, default 10): `$PORT` … `$PORT+9` |
| `SULKY_PROJECT`, `SULKY_WORKSPACE` | `shop`, `shop/header` |
| `SULKY_WORKSPACE_PATH` | the workspace directory |

The agent also gets `SULKY_HOME` and `SULKY_SESSION_ID`.

### Scripts and terminals

- `setup`, `run` and `teardown` run in your login shell (`$SHELL -lc`), so your profile applies. They start from a whitelisted environment, not the daemon's (see [Security](harnesses.md#security-and-billing)).
- `setup` has 30 minutes and `teardown` 5 minutes.
- `sulky ws run <workspace>` starts the `run` script (usually a dev server on `$PORT`) and attaches to it.
  - `-d` starts it without attaching.
  - `--restart` and `--stop` do what they say.
- `sulky ws term <workspace>` attaches a login shell. `sulky ws term <workspace> setup|run|teardown` shows the output of that script. Any other name attaches to the terminal of that name, or opens a login shell under it; through the API (`terminal.open` with `command`, the app's `!`) such a terminal runs one command and ends with its exit code.
- `Ctrl-]` detaches; the process keeps running.
- A terminal can have a title (`terminal.rename`, the app's drawer); it is kept by the daemon, also across a restart, and goes with the workspace.
- Terminals and dev servers run in small processes of their own, like sessions: they **keep running when the daemon restarts**, and a setup that runs meanwhile finishes. They end when their process exits, with `sulky ws run --stop`, when you stop the terminal (the TUI's `x`, the app's drawer) or when the workspace is archived; detaching with Ctrl-] and stopping `sulky daemon` do not end them.
- Several views of one terminal (`sulky ws term` in two windows, the app's drawer) share it: the terminal takes the smallest size any attached view asks for, so each shows all of it, and goes back to the others' size when one detaches. Output reaches the views in chunks of about 16 ms, each with its byte offset, so a view that fell behind or comes back reattaches from where it was instead of reading everything again.

### Looking at the work

- Workspaces are listed `main` first, then the newest first (`sulky ws ls` and the board). The TUI and the app list it first under its project line, as "your folder", and leave it out while nothing ran in it.
- `sulky ws diff <workspace>` shows the changes per repo against the base branch: committed, uncommitted and untracked. `--stat` lists lines added and deleted per file with git's letter (`A`dded, `M`odified, `D`eleted, `R`enamed with its old path) and marks `copy_files` and untracked files.
- `--scope uncommitted` shows only what differs from the last commit; `--turn <seq>` what one turn changed, `--scope session` everything since the session began, `--commit <sha>` one commit against its parent, `--scope commits` what the branch committed without what is not committed yet (`--repo` keeps any of these to one repo). `sulky s turns <workspace>` lists the turns with their seq.

  For this, sulky records the working tree as a commit before each prompt and when each turn ends, on `refs/sulky/snapshots/<workspace>` (never on your branches; ignored files, `copy_files` and untracked files over 5 MB stay out; archiving keeps the ref, so an archived workspace's turns stay readable). The app uses the same snapshots to show which turn wrote which lines.
- `sulky ws files <workspace> [dir]` lists one directory level of a repo with git's status per entry (`M`, `A`, `D`, `?` untracked, a directory `M` when something below changed). Ignored files only with `--ignored`; an ignored folder such as `node_modules` is then one entry with the number of files below it (counted up to 100,000), and its contents are listed when you name it as `dir`. `--repo` picks the repo in a multi-repo workspace. Like the diff, it runs no code from the repo's config and does not enter submodules.
- **Finding files** (for the app; API `workspace.files` with `query`, `workspace.grep`). A few letters find a file across all repos of the workspace (`tot` finds `total.ts` before `totals.go`): first the files the diff changes, then those the agent read or edited in its session, then those changed in the last 24 hours, then the rest. The list comes from `git ls-files` (tracked and untracked files, not ignored ones) and is read again after each git check and turn.

  A changed file comes with the lines it adds and deletes in the workspace's diff (the app's “+6 −4”). A search in the files runs `git grep` over the same files, skipping binary ones: a fixed string unless you ask for a regular expression, case ignored unless you ask, optionally only in the changed files, up to 500 hits with line and column. Neither runs code from the repo's config.
- **What the agent has seen.** sulky notes every file a read or edit tool call of the agent or one of its subagents named, as it completes (and which subagent it was), with a hash of what the file held right then (files up to 8 MiB). A file that changed since, by you or another tool, counts as stale: the agent still works from the older version. For clients such as the app, `session.files_read` lists these files, `workspace.files` marks them (read, the turn, stale), and `workspace.file` with `turns` says which turn last wrote each range of lines.
- `sulky ws cat <workspace> <path>` shows the start of a file (up to 256 KiB, `--max-bytes` up to 1 MiB). A link is named, not followed; a binary file only gets its size; nothing outside the repo or in `.git` is read, also not through a linked directory.
- `sulky ws get <workspace> <path>` downloads a whole file, byte for byte with its hash checked at the end, also from a daemon on another machine. It reads what `ws cat` may read, and the workspace's uploads folder.
- The diff header, `sulky ws ls` and the TUI show where the branch stands: commits ahead of and behind the base, and how many newer commits `origin/<base>` has (as last fetched: sulky fetches only when you ask, with `sulky project fetch <project>`, which updates `origin/*` in each git repo and moves no branch, touches no working tree, runs no hook and prunes nothing). With a forge token, the status also says when a fetch would bring something without any git network call: `origin_moved` when the forge's tip of the base branch is a commit your `origin/<base>` does not have, and `branch_moved` when the open pull request's head on the forge is not in your local branch (someone pushed to it). `ws ls` also shows the size of the change (`+120 −8`).
- These numbers come from a git check that runs right after each turn and on the changes that move them (a commit, a push, a fetch, a pull request's progress, a workspace's refs), with a slow fallback every `conflict_check` (default 5 minutes), so between turns they can be up to that old.
- `sulky ws open <workspace> [path[:line[:col]]]` opens the workspace in your editor, at a file and line if given. The daemon picks the editor: the one `[editor]` in `config.toml` names, else the first it finds on its machine (VS Code, Grok Build, Windsurf, Zed, VSCodium, Sublime Text, JetBrains, Nova, BBEdit, Xcode); `--editor <id>` picks another for one call and `--print` only prints the paths and the command.

  The path is relative to the repo (`--repo` names the repo when there are several) or absolute inside the workspace, as agents name files. Several repos open as one window where the editor can: the VS Code family through a generated multi-root `.code-workspace` file, Zed and Sublime Text with each repo's folder. With no editor found the command says so and names `[editor]`; see the [configuration reference](../reference/configuration.md#editor).

### Archiving

`sulky ws archive <project/workspace>` runs `teardown`, stops the terminals, removes the worktrees and frees the ports. The session history stays, and so do the snapshots of its turns (see [archived workspaces](#archived-workspaces)).

- It refuses while a session is active, unless you pass `--stop`: then it stops the agent first, one that waits for you and one mid-turn alike (that turn ends unfinished), and checks again, so what the agent wrote up to its stop counts as uncommitted. An open approval (answer it first) and a session handed off to your terminal (reclaim it first) refuse even with `--stop`. A start that arrives during archiving waits and is refused once the workspace is archived.
- It refuses with uncommitted changes, unless you pass `--force`. A repo whose status cannot be read, or one with a checked-out submodule, counts as changed.
- `--delete-branch` also deletes the `sulky/<name>` branches, but only branches sulky created and whose commits have landed: their tip is in the base branch, in `origin/<base>` or in a merged pull request (asked live from the forge, so a squash merge counts). `--force` deletes them without having landed; a branch sulky did not create (a workspace on a branch you picked) is never deleted, not even with `--force`.
- A direct workspace leaves the project folder as it is: no `teardown` runs (it would run in your folder, and only worktrees ran `setup`), nothing is removed, no branch is deleted.
- All checks run before `teardown`, so a refusal leaves the dev server running. They run once more after it, in case the teardown left changes behind. `--dry-run` only lists them: `ok` per repo, `refused` with the reason, `forced` for what `--force` overrides, `stops` for the agent `--stop` stops. It is a method of its own (`workspace.archive_check`), so a daemon too old to know it refuses instead of archiving.
- `main` is your project folder and archives like a direct workspace: the folder stays as it is, with its branch and uncommitted work, and no `teardown` runs. Its runs move to the archived workspaces, and a fresh, empty `main` takes its place at once; the TUI and the app call this clearing the folder conversation. Restoring the archived one brings it back as a direct workspace under another name, since `main` exists again.

**Archiving by itself.** A project's `archive_landed` (`never` by default, `now` or an age such as `1d` or `36h`; `sulky project set <project> archive_landed=1d`) lets the daemon archive a workspace for you once its work has landed. It takes a worktree workspace only when every repo's branch landed (its pull request merged, or the branch merged into its base; a workspace that never committed does not count), its agent, if any, only waits for its next prompt (it is stopped then; an agent mid-turn, asking for an approval or handed off keeps the workspace), it has no uncommitted changes, none of its terminals runs (a dev server or your shell there keeps it), and nothing happened in it for the age (the latest of its sessions' changes and ends, its own state and its pull requests). The branches sulky created go with it under the same rule as `--delete-branch`. The sweep runs after each pull request check and when the git check sees a branch land. It never purges history; such a workspace is marked archived automatically (`archived_by` `auto`) in the archive list.

### Archived workspaces

An archived workspace keeps a history you can read, and you can bring it back. Its name is free again once it is archived, so a later workspace may have it too: an archived one is addressed by its **id**, which `sulky ws ls --archived [<project>]` lists, newest first, with each branch marked `kept`, `deleted` or `unknown` if Git could not check it (`workspace.list` with `archived`, paged with `before` and `limit`). A ref (`web/fix-login`) means the active workspace of that name, else the most recently archived one.

- **What can be read.** `sulky ws sessions <id>` lists its runs, `sulky s show <session>` and `sulky s attach <session> --history N` print one (an ended session prints and exits). `sulky ws diff <id>` shows what one turn changed (`--turn <seq> --session <session>`), a whole run (`--scope session`) and a commit (`--commit <sha>`); `workspace.commits` lists the branch's commits while the branch exists (once it is deleted the list is empty and says why).

  These reads run in the project's repo folder, where the worktree's commits live on. What needs the working tree is refused (`--scope base`, `uncommitted`, `commits`), and so is everything that would change the workspace. `sulky search` marks hits in archived workspaces `(archived)`; `--workspace <id>` searches only that one.
- **Files.** `sulky ws files <id>` and `sulky ws cat <id> <path>` read the newest snapshot. Use `--turn <seq> --session <id>` to read the snapshot at the end of a particular turn. Ignored files and oversized untracked files were left out when the snapshot was taken.
- **Purge.** `sulky ws purge <id|project/workspace> --yes` permanently removes the archive, its sessions and turn history, and its snapshot refs. A ref selects the newest archive of that name. Branches and their commits stay. Git can reclaim unreferenced snapshot objects during a later garbage collection.

  `sulky ws purge --archived-before <age>` (e.g. `30d`, `36h`) or `--all`, optionally with `--project <id>`, picks the archives instead. Without `--yes` it only lists what would go: each archive with the time it was archived, its runs and the status of each branch. With `--yes` the archives are purged one after the other, not all or nothing; one that fails stays archived, is named, and the command exits with an error. Prune never purges, and nothing purges on its own.
  Both `--archived-before` and prune's `--older-than` accept whole days such as `14d` or a nonnegative Go duration such as `36h` or `90m`. A day is 24 hours. For half a day use `12h`. Fractional days such as `0.5d`, extra characters and durations that overflow are rejected even with `--yes`.

- **Restore.** `sulky ws restore <id|ref> [--name <name>] [--place new|branch|direct] [--branch <branch>] [--prompt <prompt>]` (`workspace.restore`) makes a new workspace from it. Here a ref always means the most recently archived workspace of that name, even while an active one has the name. Each repo comes back on the old branch if it still exists and still holds the archived work, sulky's own if sulky made it, or from `origin` if only the remote still has it.

  A deleted branch starts again as `sulky/<name>` from the old base, and the result says so. So does a branch that no longer holds the work: archiving records the commit each worktree had, and a branch of that name whose history lacks the commit was made again since (by a new workspace of the name, say); one whose commit is in the base already has nothing of its own left.

  When the new `sulky/<name>` would be that very branch (you restore under the old name), the restore is refused unless the branch is still exactly where the workspace left it, and the error suggests a free name. Workspaces archived before sulky recorded that commit continue a branch of the name as before. A direct workspace works in the project folder again.

  The setup runs as for `ws new`. An agent starts only with `--prompt`. A name that an active workspace has is refused, and the error suggests a free one. `--dry-run` shows what would happen per repo and where the workspace would work.
- **Restore elsewhere.** `--place` chooses where the restored workspace works, with the same places as `ws new`; without it, where the archived one worked. `--place direct` works in the project folder as it is: sulky checks out nothing there, and a worktree's archived work stays on its branch (the result says so, or that the branch was deleted). `--branch <branch>` names the branch every repo works on instead of the old one or `sulky/<name>`, one name for all repos: where it exists and holds that repo's archived work it is continued; where it does not exist it is made at the commit the archived worktree had, so the work goes on from there even after its old branch was deleted (a repo the archived workspace did not have starts it from its default branch).

  A branch that exists with other work is refused, never moved, and the error suggests a free name (`feat-2`). `--place branch` needs `--branch`, and the branch must exist; `--place direct` takes no branch; a `--branch` alone brings a direct workspace back in a worktree. A branch made this way is sulky's, so archiving may delete it once it landed.
- **Agents.** Session commands on a ref only an archived workspace has (`sulky s prompt web/fix-login …`, `s new`, `s stop`) are refused with the hint to restore it.
- **Runs across a restore.** The restored workspace records where it came from (`restored_from`). `sulky ws sessions` (`workspace.sessions`) lists its own runs, then those of the archived workspace it came from, after a line `restored from archive · <ref> (<id>), archived <date>`. The archived workspace stays archived, with its own history.

## From workspace to pull request

```bash
sulky ws commit shop/header -m "Add a sticky header"
#   shop/site: 3f2a1c9 (2 files)
#     Assisted-by: Claude Opus 5.5
sulky forge login github          # once: fine-grained token, Pull requests read/write, Contents, Checks and Commit statuses read
sulky forge login gitlab --host git.example.org   # or a GitLab instance: personal access token, scope api
sulky ws pr shop/header           # pushes sulky/header, opens a pull request (merge request) per repo
sulky ws prune                    # later: what can go (merged PR or branch); add --yes to archive
```

- **`ws commit`** commits all changes in every repo of the workspace, except files from `copy_files`, even if an agent staged them. It lists the `copy_files` it left out.
  - `--dry-run` shows what a commit would take, leave out and add as trailers, without staging or committing anything (`-m` is not needed then).
  - It adds one `Assisted-by: <agent> <model>` line for each agent and model that did work in the workspace (sessions that produced output). The model is the name the agent reports, without provider prefixes. In the `main` workspace and direct workspaces, which share the project folder and commit everything in it, these are the agents of all of them that worked in the folder since its last commit (a turn running or ended since); a folder without a commit names every agent that worked there.
  - `--no-trailer`, or `commit_trailer = false` in the project, leaves the trailer out; `--trailer` adds it to one commit where the project turns it off.
  - Your repository's hooks run as with plain git.
- **`ws push`** pushes the workspace branches to `origin`, never forced.
- The `main` workspace and direct workspaces commit, push and open pull requests too, on the branch the project folder is on. A repo on its default branch (or a detached `HEAD`) is skipped by a push, and a pull request from it is refused: switch to a branch first.
  - The default branch is read when you push or open the pull request: `refs/remotes/origin/HEAD`, else the forge's (with a token). If neither tells, sulky pushes nothing and opens nothing there; `git remote set-head origin --auto` in the folder fixes that.
  - The pull request belongs to the branch it was opened from: the workspace shows it, its checks and whether it is ready to merge while the folder has that branch checked out. A pull request opened elsewhere for the folder's branch is picked up too.
- **`ws pr`** pushes and opens one pull request per repo that has commits, or finds the one that is already open. On GitLab it is a merge request.
  - Several pull requests of one workspace link to each other (`owner/repo#3`, on GitLab `group/repo!3`).
  - The title defaults to the title an agent proposed, else the subject of the only commit, otherwise the workspace name. The description defaults to the agent's, else the list of commits.
  - `--title`, `--body` and `--draft` override this; `-m` commits pending changes first. A draft is a draft on GitHub, a title starting with `Draft:` on GitLab and `WIP:` on Forgejo.
- **Forges.** The host of a repo's `origin` picks the forge: `[forge.github] hosts`, `[forge.gitlab] hosts` (default `gitlab.com`) or `[forge.forgejo] hosts` (default `codeberg.org`). sulky talks to their REST APIs directly; `gh`, `glab` and `tea` are not needed. A GitLab or Forgejo host has its API at `https://<host>/api/v4` or `/api/v1`; `api_url` overrides that for an instance under a path or another port (one host only).
- **Tokens.** `sulky forge login github|gitlab|forgejo [--host <host>]` reads the token from stdin and the daemon stores it in its machine's key store (the keychain on macOS; [on Linux](linux.md#api-keys-and-forge-tokens) systemd-creds or a file) (also when you reach the daemon over an SSH socket forward), one per GitLab or Forgejo host; a host the config does not list yet is added to it. A token goes only to the API of its own forge and host.

  `status` and `workspace.list` name each repo's forge and its origin's host (`forge`, `forge_host`; the remote is read again every five minutes), and `forge.status` with a project lists only the forges its repos point at. If the keychain has none, sulky uses `GH_TOKEN` or `GITHUB_TOKEN`, `GITLAB_TOKEN` or `FORGEJO_TOKEN` from the daemon's environment, each only for the instance it is made for: GitHub's only for github.com (with `[forge.github] api_url` elsewhere, GitHub Enterprise, `GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN` instead, as for `gh`), the latter two only while their forge has one host.

  For GitHub it then asks the GitHub CLI, if `gh` is on the daemon's `PATH`: `gh auth token --hostname <host>` for the first of `[forge.github] hosts` (a GitHub Enterprise host too), so a `gh auth login` is enough. `sulky forge status` checks every token and names where it came from (`keychain`, `GH_TOKEN`, `gh`, …).
  - GitHub: a fine-grained token with Pull requests read/write and Contents, Checks and Commit statuses read (without the last two, a private repo's pull requests never count as ready to merge).
  - GitLab: a personal (or group or project) access token with the scope `api`.
  - Forgejo: an access token with `write:repository` and `read:user`.
- **GitHub Enterprise.** Set `api_url` and add your host to `hosts` under `[forge.github]`.
- **Pull requests opened elsewhere.** When a workspace branch is on `origin` and has an open pull request sulky did not open (an agent ran `gh` or `glab`, you used the browser), sulky finds it within two minutes and follows it like its own: checks, ready to merge, merged.
- **Conflict warning.** After each turn, commit, push or fetch and at least every `conflict_check` (default 5 minutes), sulky compares the changed files of the workspaces in each project. `sulky status` and the TUI mark workspaces that change the same files with `⚠`, so you see likely merge conflicts before opening the pull requests. `sulky status` also names the files whose changes would conflict in git's merge (the same lines, or touching ones); the same file changed apart usually merges cleanly.
- **`ws prune`** lists task workspaces that can go:
  - all their pull requests are merged (checked live on the forge, which also covers squash merges);
  - or their branches were merged into the base;
  - or nothing was ever committed and they were unused for `--older-than` (default `14d`).

  Each candidate stays if it has an active session, uncommitted changes, or commits that landed nowhere. With `--stop` a candidate whose agent only waits for you goes too, its agent stopped first; one whose agent is working, asks for an approval or is handed off still stays. `--yes` archives the others and deletes their branches. Directories under `worktrees/` that belong to no workspace are only reported, never deleted.

### sulky's tools for agents

Every session gets an MCP server of sulky's own (`sulky mcp`, started by the agent over stdio, talking to the daemon). In a workspace with a git repo its tools tell the agent to use them instead of `git commit`, `git push`, `gh`, `glab` or `tea`; in one without git it offers only `read_terminal` (and the tools for [agents that start workspaces](#agents-that-start-workspaces)):

- **`commit`** commits all changes of the workspace with the agent's message, like `sulky ws commit`: with the `Assisted-by:` trailers, never `copy_files`. With the trailers on it also names the session and its running turn (`Sulky-Session:`, `Sulky-Turn:`); so does a `git commit` the agent runs in its own shell, through sulky's git hooks, which then run your repository's hooks. History and the Timeline show those commits with their session; a commit you make yourself names none.
- **`pull_request`** proposes a pull request with the agent's title, description and draft flag. It waits in the inbox (`sulky inbox`, the TUI and the app show it as PROPOSED, or “Pull request proposed”) until you open it with `sulky ws pr` (which takes the agent's title and text), `P` in the TUI or Open Pull Request in the app, or decline it with `sulky inbox ack <entry> [--reason …]`, `x` in the TUI or Decline… in the app.

  A reason reaches the agent as a message after its turn (not when its session has ended). A proposal sends a notification (“Pull request proposed: `<title>`”). With `agent_prs = "open"` in the project, sulky pushes and opens it at once. One open per workspace runs at a time: a second request while it runs (from another window, the TUI or the CLI) is refused with “a pull request is already being opened in …”. When origin refuses the push because its branch has commits that are not here, the proposal stays and says why (“push rejected in web: origin/sulky/x has 2 commits that are not here – someone else pushed”, or “– the branch was rebased or amended after it was pushed”). Send to Agent in the app, `b` in the TUI or `sulky inbox send-back <entry>` tells the agent after its turn to pull with rebase, check and propose again; sulky never force-pushes.
- **`pr_status`** reports the workspace's pull requests: state, checks, whether they can be merged, and a proposal still waiting for you.
- **`read_terminal`** lets the agent see the workspace's terminals, which it cannot otherwise: the dev server (`run`), the setup script's log, your shells. Without a name it lists them with their state; with one it returns its last lines as plain text, escape sequences dropped (100 by default, at most 1,000 lines and the last 16 KB). It only reads, and only the terminals of the session's own workspace. To hand the agent a terminal's lines with a prompt instead, attach the terminal with `@`.

Claude asks before it calls an MCP tool when its mode asks (`default`), Codex under `read-only`, Antigravity under `default`; a policy with `tool = "sulky.commit"` allows one by name. OpenCode does not ask for MCP tools, so in a project with `approvals = "ask"` its sessions get no `commit` tool. `sulky_tools = false` turns the server off for a project.

#### In the project folder

The `main` workspace and direct workspaces get these tools too. They work in your project folder itself, so the agent's `commit` there takes every change in the folder: your own uncommitted work and that of other agents in it included, on whatever branch you have checked out. If you do not want that, set `sulky_tools = false` for the project.

### Agents that start workspaces

A planning agent (say Claude on an expensive model) can hand the work to agents on other harnesses and models. A session gets six more tools in the same server, unless the project sets `agent_workspaces = "off"` or `sulky_tools = false`. In a project without git a started workspace works in the project folder itself, on the same files as the planner (a direct workspace), and `start_workspace` takes no `base`:

- **`harnesses`** lists the installed harnesses and their models, and the project's default harness, model and stop, so the agent picks names that exist.
- **`start_workspace`** asks for a new workspace with a harness, model, effort, name, [stop](sessions.md#mode-model-and-effort) and a first prompt. `base: "parent"` branches from the planner's own branch, so a plan it committed is in the new workspace. A harness, model or stop that is wrong, or a repo without any commit, fails in the tool call, not later in the inbox; a proposal accepted after its repo lost its commits is refused and stays in the inbox.
- **`workspaces`** lists what its agents proposed and started, with state, stop (when it is not ask), branch, pull requests and the last answer.
- **`send_prompt`** sends a follow-up prompt to one of those workspaces, after its current turn.
- **`wait`** returns when a started workspace's turn ends, needs you, or after `timeout_s` (default 120, at most the planner's harness's `wait_max`: 480 seconds for Claude Code, OpenCode and Codex, 120 for Antigravity, which gives up on an MCP call after 180 seconds, and always two minutes below `stalled_after`, since OpenCode and Antigravity log nothing while it waits). The answer names what still runs, and the agent calls `wait` again. Codex gives up on an MCP call after 300 seconds unless the server's own config says otherwise, so sulky hands Codex its server through `CODEX_CONFIG` with a longer `tool_timeout_sec` (see [`mcp_config_env`](../reference/configuration.md#harnessname)).
- **`read_answer`** returns a workspace's whole answer to the last prompt.

The planner's transcript words these calls by what they did, not by the harness's tool title (`sulky: wait`, OpenCode's `execute`): “Proposed workspace tax-tests · OpenCode · qwen3.6-27b · Plan” (the stop it asked for, unless Ask), “Started workspace shop/tax-tests · Codex · gpt-6.2-sol”, “Prompted tax-tests”, “Waited for 3 workspaces”, “Read the answer of tax-tests”, with a dim line of the answer under each in the TUI (the prompt it sent, what changed during a wait). A call still running says what it does (“Waiting for every started workspace”), a failed one names its error. The same holds for `commit` and `pull_request` (“Committed “subject””, “Proposed a pull request “title””).

#### While the planner waits

A started workspace whose agent waits for an answer stays out of the inbox (and its counts in `sulky status`) while its planner's session runs a `wait` that covers it: one that names it, or one that names none (it then waits for every workspace the planner started). It stays out for the rest of that turn of the planner's, too: the `wait` returns because the workspace needs an answer, and the planner reads it and answers in the same turn. So you are not asked, and not notified, for what an agent will answer.

The entry comes back when the planner's turn ends (without a notification of its own: the planner's turn end tells you) or its session ends, and the workspace keeps its state everywhere else (`waiting` in Projects, `sulky ws ls`, the app's sidebar). Only “waits for input” is held back: an approval, an error or a rate limit of a started workspace stays in the inbox, since the planner cannot answer them. sulky reads the pending `wait` from the planner's event log, so this holds across a daemon restart; a `wait` whose workspaces it cannot read (OpenCode passing them in a variable) holds nothing back.

What `agent_workspaces` does with `start_workspace`:

- **`propose`** (default): the proposal waits in the inbox as PROPOSED (`workspace <name> · <harness>/<model>` and the prompt) and sends a notification (“Workspace proposed: `<name>`”, see [notifications](harnesses.md#notifications)). `sulky inbox start <entry> [--harness … --model … --stop …]` creates the workspace and runs the prompt there; `sulky inbox ack <entry> [--reason …]` declines it. In the TUI, `y`, `m` (another agent, model or mode) and `x` do the same on the PROPOSED row, or on the planner's row in Projects for its oldest proposal. Starting tells the planner after its turn, a reason reaches it the same way.
  - When the planner's workspace is archived, its proposals stay in the inbox but can only be declined (without a reason: no agent of it runs). The inbox entry and `workspace.children` mark them `planner_archived`, read from the store each time; `workspace.accept_proposal` refuses them and says why.
  - Several proposals start together as proposed: `sulky inbox start <entry> <entry>…`, or `sulky inbox start --all-from <planner workspace>` for every open proposal of that planner (`workspace.accept_proposals`). One line per proposal; one that cannot start stays in the inbox and does not stop the others. The planner hears once about all of them.
- **`start`**: the workspace is created and started at once. In a project with `approvals = "ask"` whose planner's harness runs MCP tools without asking (a harness of your own with `ask_skips_mcp`; the built-in ones ask), a start still waits for you. Which harnesses do that is `ask_skips_mcp` in `harness.list`, the effective value.
  - `edits` or `auto` beyond the project's `stop` waits for you as a proposal ([the stop a started agent works in](#the-stop-a-started-agent-works-in)).
  - A planner starts at most `max_agent_workspaces` workspaces at once (default 3, `0` for no limit): when its workspace already has that many started workspaces that are not archived, the next `start_workspace` waits in the inbox as a proposal, and the tool tells the agent why. Archiving one frees its place. The setting limits concurrent child workspaces. There is no spending cap. You can start the proposal all the same; that is your decision, not the agent's.
- **`off`**: the six tools are not offered.

Set it with `sulky project set <project> agent_workspaces=start`, in `config.toml`, with `m` on the project's line in the TUI, or in the app's Settings › Projects. The limit is `sulky project set <project> max_agent_workspaces=5`, in `config.toml`, or the Workspace limit row under `m` in the TUI.

One level only: a workspace an agent started gets no orchestration tools (only `commit`, `pull_request`, `pr_status` and `read_terminal`), and a planner sends prompts only to workspaces its own agents started. `sulky ws ls` marks them with `↳ <planner workspace>`, the TUI and the app list them one level under their planner; a prompt the planner sent (the first one and every `send_prompt`) shows in the transcript with its origin, `Entry.from`, and carries the same `from` in its live `session_event` and, while it is held, in the session's `prompts_queued` (a session whose shim speaks protocol 1 logs no origin); the API's `session.prompt` takes a `from` session for this, accepted only from a session of the planner's workspace and only for a workspace that planner started.

#### The stop a started agent works in

`stop` in `start_workspace` (`plan`, `ask`, `edits` or `auto`) is the stop the new agent starts in; without it the agent starts as one you start: in the project's `stop` with the project's harness, else in the harness's own mode. “Plan first” is the usual case: the agent reads and writes a plan, changes nothing, and asks you to approve its plan, as any agent in plan does. The planner cannot change the stop afterwards; only you can, in the started workspace.

An agent never gives another agent more room than you gave the project:

- In a project with `approvals = "ask"`, `start_workspace` takes only `plan` and `ask`; `edits` and `auto` fail in the tool call and say why.
- Under `agent_workspaces = "start"`, `edits` or `auto` beyond the project's `stop` (none counts as `ask`) does not start: it waits in the inbox as a proposal, and the tool tells the agent why. With `stop = "auto"` on the project an agent's `auto` starts at once, since that is your own setting. `plan` and `ask` always start at once.

The proposal shows the stop it asks for (`· stop plan` in `sulky inbox`), and starting it takes another one: `sulky inbox start <entry> --stop ask`. A project that came to ask before edits after the proposal refuses its `edits` or `auto`; the proposal stays, and you start it with another stop.

A new session in the planner's workspace keeps control of what an earlier one started. A policy with `tool = "sulky.start_workspace"` answers the agent's request to use a tool, not the proposal; that is always yours.

## Handing a session over

```bash
sulky s handoff shop/header
# waits for the turn, stops the agent and prints e.g.
#   cd ~/.sulky/worktrees/shop/header && claude --resume 6ba2ec65-…
sulky s reclaim shop/header     # later: same session, full context
```

- **Handoff** waits for the current turn to end (at most `--wait`, default 30 minutes). It refuses while an approval is pending: answer it first. It then stops the harness and marks the session as handed off.
  - From then on, sulky sends the session nothing until you reclaim it.
  - If the harness does not exit within 15 seconds, the session stays with sulky.
- **Reclaim** starts the harness again in the same workspace and resumes the agent's session (ACP `session/resume`; `session/load` where the agent cannot resume, or with `reclaim = "load"` in its `[harness.*]`), so the conversation continues with full context. It also works for stopped and crashed sessions.
  - If the agent cannot load sessions, sulky starts a fresh conversation and says so. `sulky s attach` still shows the old history.
  - Reclaim refuses if the workspace already has another active session.
  - If the harness still has the session open elsewhere (Codex: its command line tool, app, IDE extension or background server), reclaim says so and names what frees it (`codex app-server daemon stop`). Quit that client, then reclaim again; the session stays ready for it.
  - Antigravity does not refuse a session that `agy` still has open: quit `agy` before you reclaim, or the two clients get in each other's way (a prompt may go unanswered).
- The printed command runs the harness's own command line tool. If it is not on the PATH, handoff adds a note with how to install it.

### Rewinding a session

`session.fork` (API; the app's rewind sheet; `z` in `sulky ui`; `sulky s fork <workspace> --turn <seq>|--before-first [--files|--files-only] [--yes]`) goes back to an earlier turn, named by the seq that ended it (`sulky s turns`):

- **Conversation.** The session is stopped and kept; a new session (`forked_from` names the old one) becomes the workspace's current one. Claude and Codex fork the agent's session at the point before the next turn (ACP `session/fork` with the session cursor sulky recorded) and keep model, mode and effort. OpenCode forks only whole sessions: the fork then has every turn, and the result says so. An agent that cannot fork gets a new session whose first prompt carries the transcript up to the turn. The new session's transcript starts with the old one's turns up to there.
- **Files** (`files`, needs `confirm`). The worktree goes back to the snapshot taken when that turn ended. What it held before stays in a new workspace `<name>-before-rewind`: a worktree on a new branch at the current HEAD with the current files uncommitted, to compare or archive. Commits stay on the branch; ignored files and `copy_files` are left alone. `files_only` restores the files and leaves the conversation.
- **Before the first turn** (`before_first`, `--before-first`). The files go back to the snapshot taken before the run's first prompt, and instead of a fork a new run starts in the workspace with the same agent, model, mode and effort (no transcript is carried over; the old run stays readable as an earlier run). Offered only while that snapshot exists and belongs to this run: not for a fork, a reclaimed history, a session from an older daemon or a folder without git. `session.context_history` says whether it is (`before_first`).
