# sulky CLI reference

Generated from the command tree by `go test ./cmd/sulky -run TestCLIReference -update`; do not edit.

sulky runs coding agents (Claude Code, OpenCode, Codex, Antigravity CLI) over the Agent Client Protocol in git worktrees across many projects. A daemon drives them; sessions survive its restarts, and everything that waits for you collects in one inbox. The commands talk to the running daemon: start it with `sulky install` (or the app), check the setup with `sulky doctor`.

Arguments name things the same way in every command:

```
<project>    a project's id, as in config.toml
<workspace>  <project>/<name>, or <project> alone for its main workspace
<target>     a session id, or a <workspace> for its newest session
```

Every command takes `-h`, `--help`. `sulky --version` prints the version, `sulky completion bash|zsh|fish|powershell` a shell completion script.

Global flags:

- `--socket string`: the daemon socket to use (default $SULKY\_SOCKET, else $SULKY\_HOME/run/sulky.sock); for a daemon reached over an SSH socket forward

## Inbox and overview

- [`sulky answer`](#sulky-answer): Answer a question an agent asks
- [`sulky approve`](#sulky-approve): Allow a pending permission request
- [`sulky deny`](#sulky-deny): Reject a pending permission request
- [`sulky inbox`](#sulky-inbox): List everything waiting for you, most urgent first
- [`sulky status`](#sulky-status): Show the board: projects, workspaces and their sessions
- [`sulky ui`](#sulky-ui): Open the terminal UI

### sulky answer

Answer a question an agent asks

```
sulky answer [<approval-id> [<field>=<answer>…]] [flags]
```

Without an id it lists the open questions with their fields and options. An answer names an option by its number, its label or its value; a bare answer is the first field's, `field=answer` names the field (repeat it for a multiple choice). --other gives the first field's free text (Other, a note); --decline skips the question. An MCP server's or the harness's question says who asks. A confirmation (`confirm:`) is answered with no words, which continues it; a page to open (`link:`) is answered the same way once you opened it, and sulky prints its URL but never opens it.

Stopping the turn (`sulky s cancel`) cancels a question instead.

Examples:

```
sulky answer
sulky answer k3v7q2m4x8ab:17 2
sulky answer k3v7q2m4x8ab:17 colour=Green sizes=S sizes=M
sulky answer k3v7q2m4x8ab:17 --decline
```

Flags:

- `--decline`: skip the question without an answer
- `--other text`: the first field's free text (Other, a note)

### sulky approve

Allow a pending permission request

```
sulky approve [<approval-id>] [flags]
```

Without an id it lists the pending requests with their ids (also in `sulky inbox`).

--always answers the same way for the rest of the session where the agent offers that; --option picks one option by its id when the agent offers two of one kind.

Examples:

```
sulky approve
sulky approve k3v7q2m4x8ab:17
```

Flags:

- `--always`: allow it always (for this session), where the agent offers that
- `--option id`: answer with the option of this id (e.g. exit-plan-bypass)
- `-y`, `--yes`: confirm an answer that turns approvals off in a project with approvals = "ask"

### sulky deny

Reject a pending permission request

```
sulky deny [<approval-id>] [flags]
```

Without an id it lists the pending requests with their ids (also in `sulky inbox`).

--always answers the same way for the rest of the session where the agent offers that; --option picks one option by its id when the agent offers two of one kind.

Examples:

```
sulky deny
sulky deny k3v7q2m4x8ab:17
```

Flags:

- `--always`: reject it always (for this session), where the agent offers that
- `--option id`: answer with the option of this id (e.g. exit-plan-bypass)
- `-y`, `--yes`: confirm an answer that turns approvals off in a project with approvals = "ask"

### sulky inbox

List everything waiting for you, most urgent first

```
sulky inbox [flags]
```

Approvals, errors, rate limits, stalled sessions, agents waiting for your next prompt, failed setups, finished work to look at, pull requests and workspaces an agent proposed, pull requests ready to merge: most urgent and oldest first, entries put aside last.

Each entry ends its first line with its id, for `sulky inbox ack` (and `sulky inbox start` for a proposed workspace), and says the commands that answer it.

Commands:

- [`sulky inbox ack`](#sulky-inbox-ack): Put an inbox entry aside until something new happens
- [`sulky inbox send-back`](#sulky-inbox-send-back): Tell the agent why its proposed pull request failed to open
- [`sulky inbox start`](#sulky-inbox-start): Start workspaces an agent proposed

Flags:

- `--json`: print the API result as JSON
- `-w`, `--watch`: keep the inbox on screen and refresh on changes

### sulky inbox ack

Put an inbox entry aside until something new happens

```
sulky inbox ack <entry-id> [flags]
```

`sulky inbox` ends each entry's first line with its id: session:&lt;id&gt;, setup:&lt;id&gt;, pr:&lt;id&gt;/&lt;repo&gt;, proposal:&lt;id&gt; or wsproposal:&lt;id&gt;. A pull request (proposal:…) or a workspace (wsproposal:…) an agent proposed is declined instead; --reason tells the agent why after its turn.

Examples:

```
sulky inbox ack session:k3v7q2m4x8ab
sulky inbox ack proposal:p5n2r7t4w6yc --reason "split it into two pull requests"
sulky inbox ack wsproposal:w4k8m2q7x3dn --reason "do the cart first"
```

Flags:

- `--reason string`: why a proposed pull request or workspace is declined, for its agent

### sulky inbox send-back

Tell the agent why its proposed pull request failed to open

```
sulky inbox send-back <entry-id>
```

When `sulky ws pr` fails for a pull request an agent proposed (a rejected push, a missing token), the proposal stays in the inbox with the reason. This sends the agent that reason and what to do about it, after its turn; for a push origin rejected it names `git pull --rebase`, since sulky never force-pushes. The agent then proposes the pull request again.

Examples:

```
sulky inbox send-back proposal:p5n2r7t4w6yc
```

### sulky inbox start

Start workspaces an agent proposed

```
sulky inbox start <entry-id>… [flags]
```

The entry (wsproposal:&lt;id&gt;, as `sulky inbox` shows it; the id alone works too) is a workspace a planning agent asked for with sulky's start\_workspace tool: a harness, a model and a first prompt. Starting it creates the workspace and runs the prompt there; the planning agent is told after its turn.

--harness, --model, --effort, --name and --stop replace the proposed ones. Another harness drops the proposed model and effort unless you give them too; the stop stays. A project with approvals = "ask" starts only in plan or ask. Decline with `sulky inbox ack`.

Several entries, or --all-from &lt;planner workspace&gt; for every open proposal of that planner, start as proposed, one after the other: one line per proposal, and one that cannot start stays in the inbox without stopping the others (exit 1). The planning agent hears once about all of them.

Examples:

```
sulky inbox start wsproposal:w4k8m2q7x3dn
sulky inbox start w4k8m2q7x3dn --harness opencode --model deepseek-v4.1-flash-free
sulky inbox start w4k8m2q7x3dn --stop plan
sulky inbox start --all-from web/plan
```

Flags:

- `--all-from string`: start every open proposal of this planner workspace
- `--effort string`: start with this effort instead of the proposed one
- `--harness string`: start with this harness instead of the proposed one
- `--model string`: start with this model instead of the proposed one
- `--name string`: name the workspace this instead
- `--stop string`: start its agent in this stop instead of the proposed one: plan, ask, edits or auto

### sulky status

Show the board: projects, workspaces and their sessions

```
sulky status [flags]
```

One row per workspace with its session's state, since when, harness and version, billing mode and what happened last; pending approvals and conflicts between workspaces below.

Flags:

- `--json`: print the API result as JSON

### sulky ui

Open the terminal UI

```
sulky ui [flags]
```

The inbox, the board and each project's workspaces with their live sessions.

Flags:

- `--theme string`: the colors: auto, dark or light (SULKY\_THEME sets the default) (default "auto")

## Workspaces

- [`sulky ws`](#sulky-ws): Create, inspect, commit and archive workspaces

### sulky ws

Create, inspect, commit and archive workspaces

A workspace is one task in a project: a worktree on a new branch, a worktree on an existing branch, or the project folder itself, with its ports, terminals and sessions.

&lt;workspace&gt; is &lt;project&gt;/&lt;name&gt;, or &lt;project&gt; alone for the project's main workspace, which works in the project's own folders.

Also called `workspace`.

Commands:

- [`sulky ws archive`](#sulky-ws-archive): Archive a workspace and remove its worktrees
- [`sulky ws cat`](#sulky-ws-cat): Show the start of a file in a workspace
- [`sulky ws commit`](#sulky-ws-commit): Commit all changes in a workspace's repos
- [`sulky ws diff`](#sulky-ws-diff): Show a workspace's changes per repo
- [`sulky ws files`](#sulky-ws-files): List a directory of a workspace with git's status
- [`sulky ws get`](#sulky-ws-get): Download a file of a workspace, byte for byte
- [`sulky ws ls`](#sulky-ws-ls): List workspaces
- [`sulky ws new`](#sulky-ws-new): Create a workspace and start a session in it
- [`sulky ws open`](#sulky-ws-open): Open a workspace in your editor
- [`sulky ws pr`](#sulky-ws-pr): Push and open a pull request per repo
- [`sulky ws prune`](#sulky-ws-prune): Find workspaces whose work landed or that were never used
- [`sulky ws purge`](#sulky-ws-purge): Delete the history of archived workspaces
- [`sulky ws push`](#sulky-ws-push): Push a workspace's branches to origin
- [`sulky ws rename`](#sulky-ws-rename): Give a workspace a title
- [`sulky ws restore`](#sulky-ws-restore): Bring an archived workspace back
- [`sulky ws run`](#sulky-ws-run): Start the project's run script and attach to it
- [`sulky ws sessions`](#sulky-ws-sessions): List a workspace's sessions, newest first
- [`sulky ws setup`](#sulky-ws-setup): Run the project's setup script again
- [`sulky ws term`](#sulky-ws-term): Attach to a terminal of a workspace

### sulky ws archive

Archive a workspace and remove its worktrees

```
sulky ws archive <workspace> [flags]
```

Runs the teardown script, stops the terminals, removes the worktrees and frees the ports; the session history stays. Uncommitted changes refuse it unless --force.

An active agent refuses it unless --stop, which stops it first: one that waits for you, and one mid-turn (that turn ends unfinished). An open approval and a handed-off agent refuse it even then.

--delete-branch also deletes the branches sulky created for the workspace, once their work landed (--force: also before). A direct workspace leaves the project folder alone, and so does main: a fresh main follows it right away.

The history stays readable by the workspace's id (`sulky ws ls --archived`): its sessions, the diff of each turn and run, and its commits while the branch exists. `sulky ws restore` brings it back.

Examples:

```
sulky ws archive web/fix-login --dry-run
sulky ws archive web/fix-login --delete-branch
sulky ws archive web/fix-login --stop
```

Flags:

- `--delete-branch`: also delete the branches sulky created for it
- `--dry-run`: only show what would happen; change nothing
- `--force`: archive even with uncommitted changes, which are lost
- `--stop`: stop its agent first, also mid-turn

### sulky ws cat

Show the start of a file in a workspace

```
sulky ws cat <workspace> <path> [flags]
```

Read-only: links are not followed and binary files are not shown. In an archived workspace, read the newest snapshot or select a finished turn.

Flags:

- `--max-bytes int`: show at most this many bytes (default 256 KiB, at most 1 MiB)
- `--repo repo`: the repo meant, when the workspace has several
- `--session string`: session of the archived turn (default: newest for --turn)
- `--turn int`: read the archived turn ending at this sequence

### sulky ws commit

Commit all changes in a workspace's repos

```
sulky ws commit <workspace> -m <message> [flags]
```

Takes every change except the files from copy\_files (such as .env). Adds one Assisted-by line per agent that worked in the workspace, unless the project turns that off (commit\_trailer = false); --trailer and --no-trailer decide for one commit.

In the main workspace and a direct one it commits everything in the project folder, your own uncommitted work included.

Examples:

```
sulky ws commit web/fix-login -m "Keep the password field after a failed login"
sulky ws commit web/fix-login --dry-run
```

Flags:

- `--dry-run`: only show what would happen; change nothing
- `-m`, `--message string`: the commit message (required unless --dry-run)
- `--no-trailer`: add no Assisted-by trailer to this commit
- `--trailer`: add the Assisted-by trailer though the project turns it off

### sulky ws diff

Show a workspace's changes per repo

```
sulky ws diff <workspace> [flags]
```

By default against the base branch: committed, uncommitted and untracked changes. --scope uncommitted compares with HEAD; --turn shows what one turn changed (its seq from `sulky s turns`), --scope session everything since the session began, --commit one commit against its parent, --scope commits what the branch committed (without the working tree).

An archived workspace (its id from `sulky ws ls --archived`, or its ref) has no working tree: --turn, --scope session and --commit still show its history.

Examples:

```
sulky ws diff web/fix-login --stat
sulky ws diff <id> --turn 42 --session <session>
sulky ws diff web/fix-login -w -U 10 --path src/login.go
```

Flags:

- `--commit sha`: the commit to show, by its sha (implies --scope commit)
- `-U`, `--context lines`: lines of context around each change (default: git's 3)
- `-w`, `--ignore-whitespace`: leave changes in whitespace out of the patch (files and --stat still count them)
- `--path file`: only this file or folder, relative to the repo
- `--repo repo`: only this repo's changes (default: every repo)
- `--scope string`: what to compare: base, uncommitted, turn, session, commit or commits (default: base)
- `--session id`: the session id for --scope turn or session (default: the workspace's newest)
- `--stat`: only lines added and deleted per file
- `--turn seq`: the turn to show, by its seq from sulky s turns (implies --scope turn)

### sulky ws files

List a directory of a workspace with git's status

```
sulky ws files <workspace> [<dir>] [flags]
```

One level of one repo, each entry with its git status and size. In an archived workspace, list the newest snapshot or select a finished turn.

Flags:

- `--ignored`: also list ignored files (active workspace only)
- `--repo repo`: the repo meant, when the workspace has several
- `--session string`: session of the archived turn (default: newest for --turn)
- `--turn int`: read the archived turn ending at this sequence

### sulky ws get

Download a file of a workspace, byte for byte

```
sulky ws get <workspace> <path> [flags]
```

Copies a file from the workspace, which may be on another machine: in chunks of up to 4 MiB, the hash of the whole file checked at the end, written to a temporary file that replaces the target only once it is whole. The target is the file's name in the current directory, or -o; `-o -` writes to standard output. An existing target is not replaced without --force.

A file of a repo of the workspace, as `sulky ws cat` reads it, or of the workspace's .sulky/uploads folder, which ws cat does not read; never the repo's .git folder, a link or a file with other names. With --commit, or in an archived workspace, the file comes from that tree as it is stored.

Flags:

- `--commit commit`: read the file from this commit of the repo
- `-f`, `--force`: replace an existing target
- `-o`, `--output file`: write to this file (default: the file's name here; - for standard output)
- `--repo repo`: the repo meant, when the workspace has several
- `--session string`: session of the archived turn (default: newest for --turn)
- `--turn int`: read the archived turn ending at this sequence

### sulky ws ls

List workspaces

```
sulky ws ls [<project>] [flags]
```

With title, kind, state, port, path and each repo's branch, changes, position against its base and pull request; all projects, or one.

A workspace an agent started says by whom: “↳ &lt;project&gt;/&lt;workspace&gt;” after its title.

--archived lists the archived workspaces instead, the most recently archived first, with their id and each branch's status (kept, deleted or unknown). Their history stays readable by that id (`sulky ws sessions`, `sulky ws diff`), and `sulky ws restore` brings one back.

Examples:

```
sulky ws ls web
sulky ws ls web --archived
```

Flags:

- `--archived`: list the archived workspaces instead
- `--before time`: with --archived: only those archived before this time (unix ms, as the hint under a full page prints it)
- `--limit int`: with --archived: at most this many (default 50)

### sulky ws new

Create a workspace and start a session in it

```
sulky ws new <project>[,<project>…] [<name>] [<prompt>…] [flags]
```

The words after &lt;name&gt; are the first prompt. Without a name the workspace is named after the prompt given with -p. With neither, it takes a word (linden, rowan, …) and no agent starts: the first prompt `sulky s start` sends renames its branch sulky/&lt;word&gt; from its words, while nothing is pushed.

--place decides where it works: new (a worktree on a new branch sulky/&lt;name&gt;, from --base), branch (a worktree on the existing --branch, which no other workspace has checked out) or direct (the project folder itself: no worktree, no setup). Without --place the project's branching key decides.

The workspace gets its ports, copy\_files and the project's setup script; the session starts once the setup succeeded.

Several projects, comma-separated, or --group &lt;sidebar group&gt; (then without the project argument) create the same workspace with the same first prompt in each, on a new branch from each repo's default branch (or --base). Every project gets the same name; where it is taken, or a repo has no commits yet, that project is reported and skipped. Exits 1 if any project was skipped.

--dry-run says what would be created and starts nothing.

Examples:

```
sulky ws new web fix-login "the login form loses the password on error"
sulky ws new web -p "fix the login form"
sulky ws new web hotfix --place branch --branch release/1.2 --no-session
sulky ws new web --dry-run -p "try the new router"
sulky ws new site-a,site-b builder-bump -p "update the builder to v1.4 and fix what breaks"
sulky ws new --group sites builder-bump --dry-run -p "update the builder to v1.4"
```

Flags:

- `--attach file`: a file or image to send with the prompt (repeatable)
- `--base string`: the branch --place new starts from (default: each repo's default branch)
- `--branch string`: the existing branch for --place branch (local, or a remote's)
- `--dry-run`: only show what would happen; change nothing
- `--effort string`: the reasoning effort, e.g. low or high (default: the project's)
- `--group string`: create the workspace in every project of this sidebar group
- `--harness string`: the harness to run (default: the project's)
- `--mode string`: the mode, e.g. default or plan (default: the project's)
- `--model string`: the model, as the agent names it (default: the project's)
- `--no-session`: only create the workspace, start no session
- `--place string`: where it works: new, branch or direct (default: the project's branching)
- `-p`, `--prompt string`: the first prompt; without a name the workspace is named after it

### sulky ws open

Open a workspace in your editor

```
sulky ws open <workspace> [<path>[:<line>]] [flags]
```

Opens it in the editor the daemon found on this machine or \[editor] in config.toml names: VS Code, Grok Build, Windsurf, VSCodium, Zed, Sublime Text, the JetBrains IDEs, Nova, BBEdit or Xcode. A workspace with several repos opens as one window where the editor can. With a path it opens that file too, with :&lt;line&gt; at that line. --editor takes one of them for this call. For a daemon on another machine the editor is one installed here that can open files over SSH (VS Code, Grok Build, Windsurf, Zed; \[editor] remote picks one), told the SSH host by SULKY\_SSH\_HOST, which the app sets in the terminals it opens for that daemon; without it, or without such an editor, the paths there are printed.

Flags:

- `--editor editor`: the editor for this call (an id like zed, vscode, goland), instead of \[editor]
- `--print`: only print the paths and the command
- `--repo repo`: the repo meant, when the workspace has several

### sulky ws pr

Push and open a pull request per repo

```
sulky ws pr <workspace> [flags]
```

A pull request that is already open is found, not opened twice. With -m it first commits pending changes, like `sulky ws commit`. The forge needs a token: `sulky forge login`.

Examples:

```
sulky ws pr web/fix-login -m "Keep the password field after a failed login"
sulky ws pr web/fix-login --draft --title "Login form keeps the password"
```

Flags:

- `--body string`: the description (default: the list of commits)
- `--draft`: open it as a draft
- `-m`, `--message string`: commit pending changes with this message first
- `--title string`: the title (default: the only commit's subject, else the workspace name)

### sulky ws prune

Find workspaces whose work landed or that were never used

```
sulky ws prune [flags]
```

Only reports, unless --yes archives them: never a workspace with an active session or uncommitted changes, and branches are deleted only once their work landed. Directories without a workspace are listed, never removed.

--stop also archives a workspace whose agent waits for you, stopping it first; an agent mid-turn keeps its workspace.

Flags:

- `--older-than string`: how long a workspace without commits must be unused (whole days or a duration, e.g. 7d or 36h) (default "14d")
- `--project string`: only this project
- `--stop`: also archive workspaces whose agent waits for you, stopping it
- `-y`, `--yes`: archive the candidates

### sulky ws purge

Delete the history of archived workspaces

```
sulky ws purge [<id|project/workspace>] [flags]
```

Permanently removes the archived workspace's sessions, turn history, and snapshot refs. Branches and the commits on them stay. Use the archive id from `sulky ws ls --archived` to choose a specific archive, or the full ref to choose the newest archive of that name. Requires --yes.

--all or --archived-before &lt;age&gt; (e.g. 30d, 36h) pick the archives instead, optionally of one project. Without --yes they only list what would go: each archive with the time it was archived, its runs and its branches. With --yes the archives are purged one after the other; one that fails stays archived and is named.

Examples:

```
sulky ws purge web/fix-login --yes
sulky ws purge --archived-before 30d
sulky ws purge --all --project web --yes
```

Flags:

- `--all`: every archive (of --project, if given)
- `--archived-before string`: the archives archived longer ago than this (whole days or a duration, e.g. 30d or 36h)
- `--project string`: only this project
- `-y`, `--yes`: confirm deleting the archived history

### sulky ws push

Push a workspace's branches to origin

```
sulky ws push <workspace>
```

Never forced. The main workspace and direct ones never push the default branch.

### sulky ws rename

Give a workspace a title

```
sulky ws rename <workspace> <title…> [flags]
```

One line, up to 200 characters. It replaces the agent's title everywhere and the agent no longer changes it; --reset follows the agent's title again.

Flags:

- `--reset`: drop the title you gave and follow the agent's

### sulky ws restore

Bring an archived workspace back

```
sulky ws restore <id|workspace> [flags]
```

Makes a new workspace from an archived one (its id from `sulky ws ls --archived`, or its ref for the most recently archived of that name, even while an active workspace has the name): a worktree on its old branch where that still exists and holds the archived work, else on a new sulky/&lt;name&gt; from its base; a direct workspace works in the project folder again. The setup runs as for `sulky ws new`.

--place chooses where it works instead: new (a worktree), branch (a worktree on the existing --branch) or direct (the project folder, which stays as it is; the archived work stays on its branch). --branch names the branch every repo works on: one that holds the archived work is continued, a new one starts at the commit the archived worktree had, so the work goes on there. A branch with other work is refused, with a free one to take.

Its earlier runs stay readable: `sulky ws sessions` goes on into them. An agent starts only with --prompt. A name an active workspace has is refused, with a free one to take (--name); so is the old name when its branch was made again since and holds other work.

Examples:

```
sulky ws restore web/fix-login --dry-run
sulky ws restore <id> --name fix-login-2 --prompt 'finish the tests'
sulky ws restore web/fix-login --branch fix-login-redo
sulky ws restore web/fix-login --place direct
```

Flags:

- `--branch branch`: the branch every repo works on (default: the archived one's, else sulky/&lt;name&gt;)
- `--dry-run`: only show what would happen; change nothing
- `--name name`: the restored workspace's name (default: the archived one's)
- `--place string`: where it works: new, branch or direct (default: where the archived one worked)
- `--prompt prompt`: start an agent with this prompt once the workspace is ready

### sulky ws run

Start the project's run script and attach to it

```
sulky ws run <workspace> [flags]
```

The run script (a dev server, say) runs in a terminal the daemon holds; Ctrl-] detaches and leaves it running, `sulky ws term <workspace> run` attaches again.

Flags:

- `-d`, `--detach`: start without attaching
- `--restart`: restart it if it already runs
- `--stop`: stop the run script

### sulky ws sessions

List a workspace's sessions, newest first

```
sulky ws sessions <workspace> [flags]
```

Each session is one run of the workspace's agent. A full page ends with the command that lists the older ones (--before).

An archived workspace's sessions are listed by its id (`sulky ws ls --archived`) or its ref. A restored workspace goes on with the runs of the one it was restored from, after a line that says so.

Flags:

- `--before time`: only sessions started before this time (unix ms, as the hint under a full page prints it)
- `--limit int`: at most this many sessions (default 50)

### sulky ws setup

Run the project's setup script again

```
sulky ws setup <workspace>
```

For example after it failed. A session start held for the workspace runs once the setup succeeded; the command waits for it and exits non-zero if the start is refused.

### sulky ws term

Attach to a terminal of a workspace

```
sulky ws term <workspace> [<terminal>]
```

The daemon holds the terminals, so they outlive it; Ctrl-] detaches. &lt;terminal&gt; is shell (the default, a login shell), run, setup or teardown for the project's scripts (only while their terminal exists), or any other name for a login shell of that name.

`sulky ws term rename` is the rename command below; to attach to a workspace named rename (such as the main workspace of a project named rename), write it as project/workspace: rename/main.

Commands:

- [`sulky ws term rename`](#sulky-ws-term-rename): Give a terminal of a workspace a title

### sulky ws term rename

Give a terminal of a workspace a title

```
sulky ws term rename <workspace> <terminal> <title…> [flags]
```

&lt;terminal&gt; is shell, run, setup, teardown or a terminal's own name; the title has up to 80 characters. --reset removes it.

Flags:

- `--reset`: remove the title

## Sessions

- [`sulky s`](#sulky-s): Start, prompt, follow and stop agent sessions
- [`sulky search`](#sulky-search): Search the transcripts of all sessions

### sulky s

Start, prompt, follow and stop agent sessions

A session is one run of an agent in a workspace. &lt;target&gt; names it: a session id, or a &lt;workspace&gt; (&lt;project&gt;/&lt;name&gt;, or &lt;project&gt; for its main workspace) for that workspace's newest session.

`sulky s options` shows what the agent offers for --model, --mode and --effort.

Also called `session`.

Commands:

- [`sulky s attach`](#sulky-s-attach): Follow a session live
- [`sulky s cancel`](#sulky-s-cancel): Cancel a session's current turn
- [`sulky s commands`](#sulky-s-commands): List the agent's slash commands and skills
- [`sulky s fork`](#sulky-s-fork): Continue a session in a new one after an earlier turn
- [`sulky s handoff`](#sulky-s-handoff): Hand a session over to continue it outside sulky
- [`sulky s options`](#sulky-s-options): Show the options the agent offers and those in effect
- [`sulky s prompt`](#sulky-s-prompt): Send a message to a session
- [`sulky s queue`](#sulky-s-queue): List the held-back messages in the order they go out
- [`sulky s reclaim`](#sulky-s-reclaim): Take a handed-off or ended session back into sulky
- [`sulky s requeue`](#sulky-s-requeue): Change or move a held-back message
- [`sulky s set`](#sulky-s-set): Change a running session's model, mode or other options
- [`sulky s show`](#sulky-s-show): Print a session's details as JSON
- [`sulky s start`](#sulky-s-start): Start a new session in a workspace
- [`sulky s stop`](#sulky-s-stop): Stop a session's agent
- [`sulky s subagents`](#sulky-s-subagents): List a session's subagents
- [`sulky s turns`](#sulky-s-turns): List a session's finished turns
- [`sulky s unqueue`](#sulky-s-unqueue): Drop a held-back message

### sulky s attach

Follow a session live

```
sulky s attach <target> [flags]
```

Prints the latest events, then each new one as it comes; subagents show as ◇ with their calls indented. Ctrl-C detaches, the session keeps running.

With --subagent it prints only that subagent's task, entries and report, and stops.

Examples:

```
sulky s attach web/fix-login
sulky s attach web --history 200
```

Flags:

- `--history int`: how many past events to show first (default 40)
- `--subagent id`: only this subagent, by its id from sulky s subagents

### sulky s cancel

Cancel a session's current turn

```
sulky s cancel <target> [flags]
```

Cancels the session's turn and answers its open approvals cancelled.

With --subagent only that subagent stops, with its own approvals; the agent's turn goes on. Only where the agent offers it (Claude): `sulky s subagents --json` says cancellable.

Flags:

- `--subagent id`: only this subagent, by its id from sulky s subagents

### sulky s commands

List the agent's slash commands and skills

```
sulky s commands <target>
```

Run one with `sulky s prompt <target> /<name> …`.

### sulky s fork

Continue a session in a new one after an earlier turn

```
sulky s fork <target> [flags]
```

A new session continues the conversation after the turn given by --turn (its seq, as `sulky s turns` lists it; without it, the whole session). The old session is stopped and kept.

--before-first goes back to before the first turn instead: a new run starts with the same agent, model, mode and effort, without the conversation.

--files also puts the working tree back to the snapshot taken when that turn ended (with --before-first: before the first prompt went out); what the files hold now stays in a new workspace &lt;name&gt;-before-rewind. sulky says what it replaces first and goes ahead only with --yes. --files-only restores the files and leaves the conversation alone.

Examples:

```
sulky s turns web/fix-login
sulky s fork web/fix-login --turn 42
sulky s fork web/fix-login --turn 42 --files --yes
sulky s fork web/fix-login --before-first --files --yes
```

Flags:

- `--before-first`: go back to before the first turn: a new run with the same agent, model, mode and effort
- `--files`: also restore the working tree to the snapshot taken when that turn ended
- `--files-only`: only restore the files; the conversation stays
- `--turn seq`: the last turn the fork keeps, by its seq from sulky s turns (0: the whole session)
- `-y`, `--yes`: go ahead with restoring the files

### sulky s handoff

Hand a session over to continue it outside sulky

```
sulky s handoff <target> [flags]
```

Waits for the current turn to end, then prints the command that resumes the session in a terminal or VS Code. sulky sends it nothing until `sulky s reclaim` takes it back. For a daemon on another machine the command runs there; where SULKY\_SSH\_HOST names its SSH host, the line that runs it from here is printed too.

Flags:

- `--wait duration`: how long to wait for the current turn to end (default 30m0s)

### sulky s options

Show the options the agent offers and those in effect

```
sulky s options <target>
```

Model, mode, effort and whatever else the agent offers, with the values to choose from; \* marks modes that still ask before edits and commands. Then the stops, the current one in brackets.

### sulky s prompt

Send a message to a session

```
sulky s prompt <target> [<text>…] [flags]
```

Text that starts with /&lt;name&gt; runs the agent's slash command (`sulky s commands` lists them).

--attach sends files and images along: a file inside the workspace as a link, an image as an image, a text file outside it embedded. To a daemon on another machine (--socket) a picture or text that fits goes as content; any other file, and a folder (as one .tar), is uploaded to the workspace's .sulky/uploads first and the agent gets a link to it.

While the session is rate limited, --after-reset holds the message back and sends it when the limit ends; while a turn runs, --after-turn sends it when the turn ends. Held messages wait in a queue per session that survives daemon restarts: `sulky s queue` lists it.

--release-held sends despite the rate limit, but after the messages held for its end: the first goes out now, the others and then this one each when the turn before ends.

Examples:

```
sulky s prompt web/fix-login "add a test for the error case"
sulky s prompt web/fix-login /review
sulky s prompt web/fix-login --attach screenshot.png "the button overlaps the field here"
sulky s prompt web/fix-login --after-turn "then update the changelog"
```

Flags:

- `--after-reset`: while the session is rate limited, send it when the limit ends
- `--after-turn`: while a turn runs, send it when the turn ends
- `--attach file`: a file or image to send with the prompt (repeatable)
- `--release-held`: send despite the rate limit, after the messages held for its end

### sulky s queue

List the held-back messages in the order they go out

```
sulky s queue <target>
```

Messages sent with --after-reset or --after-turn wait here, each with its id, until the rate limit or the turn ends.

### sulky s reclaim

Take a handed-off or ended session back into sulky

```
sulky s reclaim <target>
```

Also a stopped or crashed one. The conversation comes back where the agent can resume or load it. Only a workspace's newest session can be reclaimed; an earlier one can be forked (`sulky s fork`).

### sulky s requeue

Change or move a held-back message

```
sulky s requeue <target> <held-id> [flags]
```

--text replaces the message's text; --before moves it before another held message, --last to the end.

Flags:

- `--before held-id`: move it before the held message with this held-id
- `--last`: move it to the end
- `--text string`: the message's new text

### sulky s set

Change a running session's model, mode or other options

```
sulky s set <target> [flags]
```

--stop sets a stop (plan, ask, edits or auto): a mode together with how sulky answers permission requests; it does not go with --mode. `sulky s options` lists what the agent offers.

In a project with approvals = "ask", a mode or stop that does not ask needs --yes.

Examples:

```
sulky s set web/fix-login --model haiku
sulky s set web/fix-login --stop plan
sulky s set web/fix-login --option fast=on
```

Flags:

- `--effort string`: the reasoning effort, e.g. low or high
- `--mode string`: the mode, e.g. default or plan
- `--model string`: the model, as the agent names it
- `--option id=value`: another option as id=value (repeatable)
- `--stop stop`: the stop: plan, ask, edits or auto
- `-y`, `--yes`: confirm a mode or stop that does not ask in a project with approvals = "ask"

### sulky s show

Print a session's details as JSON

```
sulky s show <target>
```

State, harness and version, model, mode, effort, billing mode, context fill, cost, title and last error, as the API has them.

### sulky s start

Start a new session in a workspace

```
sulky s start <workspace> [<prompt>…] [flags]
```

The words after &lt;workspace&gt; are the first prompt. Only one agent runs in a workspace at a time; `sulky s reclaim` brings an ended session back instead.

Flags:

- `--attach file`: a file or image to send with the prompt (repeatable)
- `--effort string`: the reasoning effort, e.g. low or high (default: the project's)
- `--harness string`: the harness to run (default: the project's)
- `--mode string`: the mode, e.g. default or plan (default: the project's)
- `--model string`: the model, as the agent names it (default: the project's)

### sulky s stop

Stop a session's agent

```
sulky s stop <target>
```

Ends the harness process; the session's history stays. On a session that has already ended, it dismisses the session from the inbox.

### sulky s subagents

List a session's subagents

```
sulky s subagents <target> [flags]
```

Each with its status, task, type, duration, tools, files and, where the agent reports them, tokens. A nested subagent is indented under the one that started it.

The ID column is what `sulky s attach --subagent` and `sulky s cancel --subagent` take. An agent that does not report when its subagents end leaves them unknown after the run that started them.

Flags:

- `--json`: print the API result as JSON

### sulky s turns

List a session's finished turns

```
sulky s turns <target>
```

Each with its seq (what `sulky ws diff --turn` and `sulky s fork --turn` take), start, length, tool calls, files, context fill and cost.

### sulky s unqueue

Drop a held-back message

```
sulky s unqueue <target> [<held-id>]
```

Without an id the first one goes; `sulky s queue` lists the ids.

### sulky search

Search the transcripts of all sessions

```
sulky search <words…> [flags]
```

Every word must occur, each also as the start of a longer one (pay finds payment); "quoted phrases" match as written. Prompts, replies, tool calls, approvals and errors are searched; a turn shows up once it has ended.

Examples:

```
sulky search login password
sulky search '"rate limit"' --project web
```

Flags:

- `--limit int`: at most this many hits, up to 200 (default 20)
- `--project string`: only this project
- `--workspace workspace`: only this workspace (&lt;project&gt;/&lt;name&gt;, or an archived one's id)

## Projects and policies

- [`sulky policy`](#sulky-policy): List, change and test a project's approval rules
- [`sulky project`](#sulky-project): Add, change and inspect projects

### sulky policy

List, change and test a project's approval rules

Rules answer permission requests before they reach the inbox: allow, deny or ask (wait for you). The first rule that matches decides, so their order matters; a request no rule decides waits in the inbox. A rule matches by tool kind, shell command, paths or MCP tool; what it leaves empty matches anything.

Commands:

- [`sulky policy add`](#sulky-policy-add): Add a rule
- [`sulky policy ls`](#sulky-policy-ls): List a project's rules in order
- [`sulky policy mv`](#sulky-policy-mv): Move a rule to another position
- [`sulky policy rm`](#sulky-policy-rm): Remove a rule
- [`sulky policy set`](#sulky-policy-set): Replace a rule
- [`sulky policy test`](#sulky-policy-test): Show what the rules decide for a request

### sulky policy add

Add a rule

```
sulky policy add <project> allow|deny|ask [flags]
```

After the last rule, or at the position --at gives.

Examples:

```
sulky policy add web allow --kind execute --command '^npm (test|run lint)$' --name lint
sulky policy add web deny --kind edit --path '\.env$' --at 0
```

Flags:

- `--at index`: insert it at this index (0: first)
- `--command string`: a regular expression the shell command must match
- `--compound`: let an allow rule match chained or redirected commands too
- `--kind kind`: the tool kind: read, edit, delete, move, search, execute, think, fetch, switch\_mode or other (default: any)
- `--name string`: a name the rule's decisions show (e.g. lint)
- `--path string`: a regular expression on the paths (an allow rule must match all of them)
- `--tool server.tool`: one MCP tool as server.tool, e.g. sulky.commit

### sulky policy ls

List a project's rules in order

```
sulky policy ls <project>
```

Each with its index and how often it decided in the last 7 days.

### sulky policy mv

Move a rule to another position

```
sulky policy mv <project> <from> <to>
```

### sulky policy rm

Remove a rule

```
sulky policy rm <project> <index>
```

### sulky policy set

Replace a rule

```
sulky policy set <project> <index> allow|deny|ask [flags]
```

The rule at &lt;index&gt;, as `sulky policy ls` numbers them, becomes the one the flags describe.

Flags:

- `--command string`: a regular expression the shell command must match
- `--compound`: let an allow rule match chained or redirected commands too
- `--kind kind`: the tool kind: read, edit, delete, move, search, execute, think, fetch, switch\_mode or other (default: any)
- `--name string`: a name the rule's decisions show (e.g. lint)
- `--path string`: a regular expression on the paths (an allow rule must match all of them)
- `--tool server.tool`: one MCP tool as server.tool, e.g. sulky.commit

### sulky policy test

Show what the rules decide for a request

```
sulky policy test <project> [flags]
```

Prints the decision, then the rules of that kind that did not decide, and why. With --stop also what that stop does once no rule decides.

Flags:

- `--command string`: the request's shell command
- `--kind kind`: the request's tool kind, e.g. execute or edit
- `--path path`: a path the request touches (repeatable)
- `--stop stop`: the stop: plan, ask, edits or auto
- `--tool server.tool`: the request's MCP tool as server.tool, e.g. sulky.commit
- `--workspace workspace`: with --stop: the workspace whose worktree counts (default: the main one)

### sulky project

Add, change and inspect projects

A project is one or more git repos (or a plain folder) that workspaces are made from. config.toml is the source of truth: these commands change it as text, so its comments survive, and the daemon loads the change at once.

Commands:

- [`sulky project activity`](#sulky-project-activity): Show what each workspace did: session states and commits
- [`sulky project add`](#sulky-project-add): Add a project to config.toml and load it
- [`sulky project branches`](#sulky-project-branches): List each repo's branches and where they are checked out
- [`sulky project check`](#sulky-project-check): Check that a project's instructions suit every harness
- [`sulky project clone`](#sulky-project-clone): Clone a repository and add it as a project
- [`sulky project fetch`](#sulky-project-fetch): Fetch origin in a project's git repos
- [`sulky project group`](#sulky-project-group): Rename and remove project groups
- [`sulky project inspect`](#sulky-project-inspect): Say what a folder is, git facts included
- [`sulky project ls`](#sulky-project-ls): List projects in their order, with their groups
- [`sulky project move`](#sulky-project-move): Move a project in the list, or into a group
- [`sulky project reload`](#sulky-project-reload): Reload config.toml
- [`sulky project repo`](#sulky-project-repo): Add or remove a project's repos
- [`sulky project rm`](#sulky-project-rm): Remove a project from config.toml
- [`sulky project set`](#sulky-project-set): Change a project's settings in config.toml
- [`sulky project show`](#sulky-project-show): Show a project's settings
- [`sulky project usage`](#sulky-project-usage): Show sessions and their cost per harness

### sulky project activity

Show what each workspace did: session states and commits

```
sulky project activity <project> [flags]
```

Per workspace: when its sessions ran, waited for an approval or for you, and its commits, for the last day or since --since (at most 31 days).

Flags:

- `--since time`: the time the window starts: 7d, 12h, 30m or a date (default: a day ago)

### sulky project add

Add a project to config.toml and load it

```
sulky project add <project> --repo <name>=<path>… [flags]
```

&lt;project&gt; is the new project's id. Each --repo names one repo and its folder; a relative path is taken from here, ~ means the daemon's home. The project's main workspace works in these folders.

--branching decides where new workspaces work: new (a worktree on a new branch, the default), pick (a worktree on an existing branch) or direct (the project folder itself). --harness, --model, --mode and --effort set what the project's sessions start with; `sulky project set` changes them later.

Examples:

```
sulky project add web --repo site=~/src/web
sulky project add shop --repo api=~/src/shop-api --repo app=~/src/shop-app --harness opencode
```

Flags:

- `--branching string`: where new workspaces work: new, pick or direct (default: new)
- `--commit-trailer`: add Assisted-by trailers to commits; =false for none (default true)
- `--effort string`: the reasoning effort, e.g. low or high (default: the agent's)
- `--harness string`: the harness to run (default: claude)
- `--mode string`: the mode, e.g. default or plan (default: the agent's)
- `--model string`: the model, as the agent names it (default: the agent's)
- `--name string`: the display name (default: the id)
- `--repo name=path`: a repo as name=path (repeatable)

### sulky project branches

List each repo's branches and where they are checked out

```
sulky project branches <project> [flags]
```

Newest first, with the last commit and its age; these are the choices for `sulky ws new --branch`.

Flags:

- `--json`: print the API result as JSON
- `--limit int`: at most this many branches per repo (default 200)

### sulky project check

Check that a project's instructions suit every harness

```
sulky project check <project>
```

AGENTS.md should be the single source of instructions, so every harness reads the same. The check also warns where a harness would run MCP tools without asking, and about a repo without commits, where only a direct workspace works until the first commit.

### sulky project clone

Clone a repository and add it as a project

```
sulky project clone <url> [dir] [flags]
```

&lt;url&gt; is an https://, ssh://, git:// or file:// URL, an scp-like user@host:path, or a path to a local repository. \[dir] is where to clone to; by default \[daemon] clone\_dir (~/src) plus the repository's name. It must not exist or be an empty folder. The project is added as `sulky project add` does, with the clone as its one repo; --id and --name choose its id and display name (default: made from the repository's name). --harness, --model, --mode, --effort, --branching and --commit-trailer set what the project starts with, as for `sulky project add`; they are checked before git starts, so a setting the daemon refuses clones nothing.

git runs as it does for you on the daemon's machine, with its ssh agent and credential helpers, but without a prompt. It runs no code of the repository: no hooks, no filters (Git LFS files arrive as pointer files), no submodules. A clone that fails or is cancelled (Ctrl-C) leaves nothing behind.

Examples:

```
sulky project clone git@github.com:gethash/sulky.git
sulky project clone https://example.org/team/shop.git ~/work/shop --id shop --name Shop
sulky project clone git@github.com:gethash/sulky.git --harness opencode --branching direct
```

Flags:

- `--branching string`: where new workspaces work: new, pick or direct (default: new)
- `--commit-trailer`: add Assisted-by trailers to commits; =false for none (default true)
- `--effort string`: the reasoning effort, e.g. low or high (default: the agent's)
- `--harness string`: the harness to run (default: claude)
- `--id string`: the project's id (default: from the repository's name)
- `--mode string`: the mode, e.g. default or plan (default: the agent's)
- `--model string`: the model, as the agent names it (default: the agent's)
- `--name string`: the display name (default: the id)

### sulky project fetch

Fetch origin in a project's git repos

```
sulky project fetch <project> [flags]
```

sulky never fetches by itself; this is the one fetch, and only when you ask. It updates the origin/\* branches (so `behind_origin` counts what the remote has now) and nothing else: no local branch moves, no working tree changes, no hook or submodule fetch runs, nothing is pruned. Like a push it uses the repo's credential helper and ssh settings.

Examples:

```
sulky project fetch web
sulky project fetch web --repo api
```

Flags:

- `--repo repo`: fetch only this repo (repeatable; default: every git repo of the project)

### sulky project group

Rename and remove project groups

Groups come to be when a project is moved into one (`sulky project move --group`) and go when they have no project left.

Commands:

- [`sulky project group rename`](#sulky-project-group-rename): Rename a group
- [`sulky project group rm`](#sulky-project-group-rm): Remove a group, keeping its projects

### sulky project group rename

Rename a group

```
sulky project group rename <old> <new>
```

### sulky project group rm

Remove a group, keeping its projects

```
sulky project group rm <name>
```

The group's projects go to the end of the ungrouped ones, in their order.

### sulky project inspect

Say what a folder is, git facts included

```
sulky project inspect <path> [flags]
```

For a folder that is not a project yet: whether it exists, whether it is a git repo, its default and current branch, its local branches and remotes, whether it has commits, and which project has it already. The daemon reads this with its own git runner (no hooks, no filters). ~ is the daemon's home.

Examples:

```
sulky project inspect ~/src/web
sulky project inspect ~/src/web --json
```

Flags:

- `--json`: print the API result as JSON

### sulky project ls

List projects in their order, with their groups

```
sulky project ls
```

### sulky project move

Move a project in the list, or into a group

```
sulky project move <project> --before|--after <project> | --group <name> | --no-group [flags]
```

The projects are listed in the order you give them, ungrouped ones first, then the groups. --before and --after put the project next to another one, in that one's group. --group &lt;name&gt; puts it at the end of that group, --no-group at the end of the ungrouped ones; a group that does not exist yet is made, at the end of the groups, and a group left without projects goes.

The layout is the \[sidebar] table of config.toml, which these commands write as text. A project that no list names follows the ungrouped ones, by id.

Examples:

```
sulky project move shop --before blog
sulky project move shop --group Work
sulky project move shop --after api --group Work
sulky project move shop --no-group
```

Flags:

- `--after project`: put it after this project
- `--before project`: put it before this project
- `--group group`: put it in this group; with no --before or --after at its end
- `--no-group`: take it out of its group

### sulky project reload

Reload config.toml

```
sulky project reload
```

Needed only after editing config.toml by hand; the daemon also reloads it on SIGHUP.

### sulky project repo

Add or remove a project's repos

Commands:

- [`sulky project repo add`](#sulky-project-repo-add): Add a repo to a project
- [`sulky project repo rm`](#sulky-project-repo-rm): Remove a repo from a project

### sulky project repo add

Add a repo to a project

```
sulky project repo add <project> <name>=<path> [flags]
```

New workspaces get it, the main workspace at once; workspaces made before keep the repos they were created with.

Flags:

- `--branch string`: the repo's default branch (default: its current branch)

### sulky project repo rm

Remove a repo from a project

```
sulky project repo rm <project> <repo>
```

Workspaces that have it keep their worktree of it until they are archived.

### sulky project rm

Remove a project from config.toml

```
sulky project rm <project> [flags]
```

Removes the project's \[project.&lt;id&gt;] table and the tables under it. Worktrees and branches stay: adding the project again with the same id brings its workspaces back.

With an active session or a workspace not archived it asks first; --yes skips that. Its active sessions are stopped, also mid-turn: nothing would show or end them once the project is gone. A session handed off to your terminal or waiting for an approval refuses it until you reclaim or answer it.

Flags:

- `-y`, `--yes`: remove it without asking, stopping its active sessions and leaving workspaces not archived

### sulky project set

Change a project's settings in config.toml

```
sulky project set <project> <key>=<value>… [flags]
```

Keys: name, harness, model, mode, stop, effort, approvals, copy\_files, setup, run, teardown, notify, commit\_trailer, sulky\_tools, agent\_prs, agent\_workspaces, max\_agent\_workspaces, branching, archive\_landed. &lt;key&gt;= with nothing after it removes the key.

copy\_files takes a comma-separated list; notify, commit\_trailer and sulky\_tools true or false; agent\_prs propose or open; agent\_workspaces propose, start or off (whether agents start workspaces on other harnesses: propose waits in the inbox, start does it at once, off hides the tools); max\_agent\_workspaces a number (default 3, 0 for no limit: how many workspaces an agent starts at once under start before the next one waits in the inbox); branching new, pick or direct (where new workspaces work); archive\_landed never (the default), now or an age such as 1d or 36h (the daemon archives a workspace whose work has landed once it has rested that long; it never stops an agent).

Running sessions keep their settings until they are started again or reclaimed. Ending approvals = "ask" needs --yes; a project that asks cannot default to a mode that does not.

Examples:

```
sulky project set web effort=low copy_files=.env,config/local.yml
sulky project set web model=
```

Flags:

- `-y`, `--yes`: confirm a change that stops approval requests (approvals = "ask")

### sulky project show

Show a project's settings

```
sulky project show <project> [flags]
```

As config.toml has them, with the rules and MCP servers; MCP env and headers as names only, secrets in an MCP URL or command hidden.

Flags:

- `--json`: print the API result as JSON

### sulky project usage

Show sessions and their cost per harness

```
sulky project usage [project] [flags]
```

Per harness and billing mode: the sessions, the cost the agents reported (sulky never estimates one; 0.00 is a reported cost too, as an own provider has it) and their tokens. A subscription session's cost is what the use would cost, marked not billed. OUT/S is the output speed of the turns that ran without a tool call, shown once they add up to ten seconds; CONTEXT the fullest context an agent reported (used/size). Without a project: summed over all projects.

Flags:

- `--since time`: only sessions started since this time: 7d, 12h, 30m or a date (2026-12-01)

## Harnesses and forges

- [`sulky forge`](#sulky-forge): Log in to GitHub, GitLab or Forgejo for pull requests
- [`sulky harness`](#sulky-harness): Inspect and update the coding agents sulky drives

### sulky forge

Log in to GitHub, GitLab or Forgejo for pull requests

sulky opens pull requests and reads their checks on these forges (`sulky ws pr`, the agent's pull\_request tool). Tokens live in the key store of the daemon's machine (the macOS keychain, systemd-creds or a 0600 file; see `sulky doctor`). Without one there, the daemon takes GH\_TOKEN or GITHUB\_TOKEN (GH\_ENTERPRISE\_TOKEN for a GitHub Enterprise api\_url), GITLAB\_TOKEN or FORGEJO\_TOKEN from its environment, and for GitHub last the GitHub CLI's login (gh auth token). `sulky forge status` names where each token comes from.

Commands:

- [`sulky forge login`](#sulky-forge-login): Store a forge token in the key store
- [`sulky forge logout`](#sulky-forge-logout): Remove a forge token from the key store
- [`sulky forge status`](#sulky-forge-status): Show the configured forges and whether their tokens work

### sulky forge login

Store a forge token in the key store

```
sulky forge login github|gitlab|forgejo [flags]
```

Reads the token from stdin without echoing it, stores it in the key store of the daemon's machine and checks it. A GitLab or Forgejo instance is named with --host (gitlab.com and codeberg.org without); a host the config does not list yet is added to \[forge.gitlab] or \[forge.forgejo] hosts.

Examples:

```
sulky forge login github
sulky forge login gitlab --host git.example.org
```

Flags:

- `--host string`: the GitLab or Forgejo instance, e.g. git.example.org (default: gitlab.com, codeberg.org); GitHub has one account for every host

### sulky forge logout

Remove a forge token from the key store

```
sulky forge logout github|gitlab|forgejo [flags]
```

Flags:

- `--host string`: the GitLab or Forgejo instance, e.g. git.example.org (default: gitlab.com, codeberg.org); GitHub has one account for every host

### sulky forge status

Show the configured forges and whether their tokens work

```
sulky forge status
```

### sulky harness

Inspect and update the coding agents sulky drives

A harness is a coding agent sulky drives over ACP: Claude Code, OpenCode, Codex, Antigravity CLI or one of your own from \[harness.&lt;name&gt;] in config.toml.

Commands:

- [`sulky harness key`](#sulky-harness-key): Store or remove a harness's API key
- [`sulky harness limits`](#sulky-harness-limits): Show how much of each subscription's plan is used
- [`sulky harness ls`](#sulky-harness-ls): List harnesses with version, auth and how they ask
- [`sulky harness update`](#sulky-harness-update): Pin a harness's npx adapter to a newer version

### sulky harness key

Store or remove a harness's API key

For harnesses with auth = "api\_key". The key goes through the daemon, which must be running, into the key store of the machine it runs on: the macOS keychain, systemd-creds or a 0600 file (`key_store` under \[daemon] in config.toml; `sulky doctor` says which).

Commands:

- [`sulky harness key rm`](#sulky-harness-key-rm): Remove a harness's API key from the key store
- [`sulky harness key set`](#sulky-harness-key-set): Store a harness's API key in the key store

### sulky harness key rm

Remove a harness's API key from the key store

```
sulky harness key rm <harness>
```

### sulky harness key set

Store a harness's API key in the key store

```
sulky harness key set <harness>
```

Reads the key from stdin without echoing it.

### sulky harness limits

Show how much of each subscription's plan is used

```
sulky harness limits
```

The plan windows (five hours, seven days, …) of each subscription, with how much is used and when they reset. Claude reports a window when its limit comes up, so one may be old or missing; Codex and Antigravity are asked by the daemon after their turns and every few minutes while one of their sessions is open. LIMIT names a limit beside the account's main one: a Codex model, an Antigravity model group, Claude's week for Opus or Sonnet.

### sulky harness ls

List harnesses with version, auth and how they ask

```
sulky harness ls
```

AUTH is the billing mode (subscription, api\_key, provider); ASK VIA says how approvals = "ask" is enforced: through a mode or through the environment.

### sulky harness update

Pin a harness's npx adapter to a newer version

```
sulky harness update <harness> [flags]
```

Writes the version into the harness's command in config.toml; new sessions use it.

Flags:

- `--version string`: the exact version to pin (default: the latest)

## Daemon and setup

- [`sulky daemon`](#sulky-daemon): Run the daemon in the foreground
- [`sulky doctor`](#sulky-doctor): Check what sulky needs and say how to fix what is missing
- [`sulky install`](#sulky-install): Install and start the daemon as a launchd or systemd service
- [`sulky log`](#sulky-log): Show the daemon's log, also from another machine
- [`sulky notify`](#sulky-notify): Try the notifications set up in config.toml
- [`sulky path`](#sulky-path): Show the PATH the daemon gives harnesses and scripts
- [`sulky uninstall`](#sulky-uninstall): Stop and remove the launchd or systemd service

### sulky daemon

Run the daemon in the foreground

```
sulky daemon [flags]
```

Runs the daemon in this terminal until it is interrupted. Sessions and terminals run in processes of their own, so stopping the daemon ends none of them; the next daemon takes them over.

`sulky install` runs the daemon as a launchd agent (macOS) or systemd user unit (Linux) instead.

Flags:

- `--debug`: log at debug level
- `--log`: write the log to $SULKY\_HOME/logs/sulky.log instead of the terminal (as sulky install runs it)

### sulky doctor

Check what sulky needs and say how to fix what is missing

```
sulky doctor [flags]
```

Where the daemon runs and who started it, its PATH, git, Node.js, each harness (installed, logged in, API key), where API keys and forge tokens are kept, the sulky command, sessions still on an older version and sessions of projects no longer in config.toml (with the stop that ends them); on Linux also linger (running after logout) and the ntfy topic. Exits 1 if a configured project lacks something it needs.

--credentials also asks each project's origin, with `git ls-remote` and every prompt off, whether a push would find its credentials: ok, missing, passphrase (an ssh key no agent holds), unreachable or no\_origin (the repo has no origin). It talks to the network, so it runs only when asked; it never changes anything.

Flags:

- `--credentials`: also check that each project's origin can be reached with the credentials at hand (talks to the network)

### sulky install

Install and start the daemon as a launchd or systemd service

```
sulky install
```

Writes a launchd user agent (macOS) or a systemd user unit (Linux) for this binary, starts it and saves this shell's PATH as \[daemon] path in config.toml. Refused while the sulky app runs the daemon, and on Linux when a sulky.service exists that install did not write.

On Linux, `loginctl enable-linger` keeps the daemon and its sessions running after you log out, and the unit gets the user's ssh-agent socket (SSH\_AUTH\_SOCK) when one is running, so pushes over ssh find the keys in it; install says what to start when there is none.

### sulky log

Show the daemon's log, also from another machine

```
sulky log [flags]
```

Prints the last lines of the daemon's log ($SULKY\_HOME/logs/sulky.log on the machine the daemon runs on), read through the daemon, so it works over a forwarded socket too. When the file holds fewer lines, the one before the last rotation fills up. Lines that look like a key or token are redacted, long lines are cut.

The daemon writes the file only when it was started with --log, as `sulky install` and the app start it. -f keeps printing new lines until Ctrl-C.

Examples:

```
sulky log
sulky log -n 1000
sulky log -f
```

Flags:

- `-f`, `--follow`: keep printing lines as the daemon writes them
- `-n`, `--lines int`: how many of the last lines to show (default 200, at most 5000)

### sulky notify

Try the notifications set up in config.toml

sulky notifies through Notification Center and ntfy as \[notify] in config.toml says.

Commands:

- [`sulky notify test`](#sulky-notify-test): Send a test notification through each sender

### sulky notify test

Send a test notification through each sender

```
sulky notify test [flags]
```

Through Notification Center and ntfy, as \[notify] in config.toml configures them.

Flags:

- `--sender string`: only this sender: macos or ntfy

### sulky path

Show the PATH the daemon gives harnesses and scripts

```
sulky path [flags]
```

The daemon starts harnesses, git and workspace scripts with this PATH. --save stores this shell's PATH as \[daemon] path in config.toml; new sessions use it.

Flags:

- `--save`: store this shell's PATH as \[daemon] path

### sulky uninstall

Stop and remove the launchd or systemd service

```
sulky uninstall
```

Running sessions keep running; `sulky install` or the app starts a daemon for them again. On Linux a sulky.service that install did not write is left alone.
