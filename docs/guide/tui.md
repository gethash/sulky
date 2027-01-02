# The terminal UI

`sulky ui` is a terminal UI for everything the daemon does; every key is in [the key reference](../reference/tui-keys.md). It only talks to the daemon, so you can close and reopen it at any time.

## Reading the screen

### Views and scope

`sulky ui` has four views, as the app does: **Inbox**, **Board**, **Git** and **Activity**; `1`–`4` switch between them.

A project is a scope, not a place: Board, Git and Activity show every project or one, and keep it when you switch between them.

Line 1 says it all: `sulky_ · needs you 5   1 Inbox  2 Board  3 Git  4 Activity   │ shop`. It shows:

- what needs you (or `nothing waits for you`); proposals waiting in Review are not counted;
- the views with their keys (the shown one bold);
- after `│`, the scope: `every project` in the Inbox, which is never narrowed, else `all projects` or the project; Activity adds its range (`all projects · last 4 hours`).

Below 100 columns the views shrink to their keys (`1 2 3 4`), and where even that does not fit the scope goes.

- `enter` on a row of the Inbox (a project line or a workspace) narrows to its project and opens its Board on that workspace's pane.
- `[` and `]` in Board, Git and Activity step to the previous and next project in the order of Projects (the order of `[sidebar]`, which `sulky project move` sets); after the last, and before the first, comes every project again.
- `esc` there widens a narrowed view to every project; on every project it goes back to the Inbox. `q` goes back to the Inbox, and quits in the Inbox. `ctrl+c` quits from everywhere.

### A daemon on another machine

With `--socket` or `SULKY_SOCKET` (a socket forwarded over SSH, or the app's Open TUI) `sulky ui` compares the daemon's machine id with this machine's; with the default socket the daemon is always local. When the ids differ, line 1 names the host, `sulky_ on devbox · needs you 2`.

`o` opens the files with an editor of this machine over SSH when the TUI knows the SSH host (`SULKY_SSH_HOST`, which the app sets in the TUIs and terminals it opens) and an editor here has a remote form (VS Code, Grok Build, Windsurf, Zed; `[editor] remote` picks one): `opened the worktree in VS Code on devbox · code --remote ssh-remote+devbox …/shop/cart-tax`. Otherwise it prints where the files are, `o: the files are on devbox – open them there: /home/berk/.sulky/worktrees/shop/cart-tax`.

Attached files go as their content when they fit: images (PNG, JPEG, GIF, WebP) up to 5 MB and text up to 1 MB, 20 MB together. Everything else, a folder too (packed as `<name>.tar`), uploads to the workspace's `.sulky/uploads` as soon as it is attached, one line each with its bar, and the prompt names the uploaded paths; `enter` while uploads run holds the message until the last one commits, `ctrl+x` removes a file (on a daemon on another machine only the one attached last: its upload stops, or, once it is on the host, it is deleted there; a sent message keeps its files). A file over the daemon's `upload_max` (from `system.check`) is refused when attached, with a red dot and the reason. The new-workspace form has no workspace to upload to yet: such a file waits (“uploads when the workspace is created”), and `enter` creates the workspace without the prompt, uploads into it and starts the agent with the prompt once they are in; if an upload fails, the draft stays in the new workspace's composer and `enter` tries again.

A TUI the app opened uses the app's connection. When the app quits the socket goes with it; the TUI says so, names the ways back, and follows within 2 s when the reopened app brings the socket back.

## Four views

### Inbox

#### Needs you and Projects

On the left are **Needs you** (the inbox: one entry per thing that waits for you, with the state in capitals, the workspace's title, its project and age, and on the second line what it wants), **Review** (what an agent proposes and waits for your look, not your answer: a new workspace or a pull request, each a PROPOSED row; the section is there only while one waits) and **Projects**: each project as a line with `▼` and its counts in the colour of its most urgent state, a facts line, then one row per workspace with its title and what it says first.

The facts line is what your own checkout is doing: `on main · 3 changed · PR 1 · run :10040`. It reads `clean` when nothing changed, `on 2 branches · 4 changed` when the project's repos stand on different branches, and `no git` for a project without a git repo; the count is the changed files in the project folder.

A workspace row says, in this order, the first of these that applies, with the age of its last activity (the latest of its agent's state or end, the workspace's own state and the pull request's last change) in the next column:

- the state word of a workspace whose agent waits, runs or failed, with how long it has held it;
- `overlaps N`, with a yellow `⚠` before the title (the workspace changes files that another one changes too);
- the open pull request as `#44` with its checks as a word: `#44 ok`, `#45 failing`, `#46 pending`, a draft one `#44 draft`;
- `landed`;
- the size of the change, `+212 −40`;
- the age alone.

A resting workspace no longer reads `idle`. A row nothing happened in for seven days has its whole title dim. The summary of what the agent last did stays after the row where there is room.

A worktree whose work landed reads `landed` in its row: every git repo has nothing left against its base (the branch's commits are in it, nothing uncommitted) and at least one landed work of its own (commits, or a merged pull request), from the daemon's git check.

**Your folder.** A project's main is its folder, not an agent's workspace, and it stays out of Projects while nothing ever ran in it. Once an agent has talked there it is a row, first under the project, named `your folder` (Needs you and the Board call it that too, and the Board shows a fresh one as well). `enter` on the project line keeps narrowing to the project's Board, where the folder is a pane like the others. A project's other workspaces follow newest first; the ones an agent started follow their starter, newest first too.

`space` on a project line folds it to that line (`►`) and back; `tab` jumps from Needs you to Review to Projects and round again, skipping a section with no rows. With nothing that needs you the header says `nothing waits for you`, Needs you says so too, and Review still shows below it.

**A planner's group in Needs you.** When two or more entries that wait for you (a question, an approval, an error, a rate limit, a failed setup, a stall) are on workspaces the same planner started, they stand in one line drawn like a project line: `► Plan the checkout rework  ● 2 approval · 2 waiting`, the planner's title in bold, then the counts by state in the colour of the most urgent one. The line sits where its most urgent entry would. It is folded by default; `→`, `enter` or `space` open it (`▼`) and its entries follow two cells in, each as it was, while the counts stay on the line. `←` on the line folds it, `←` on an entry folds its group and selects the line. `j` and `k` skip a folded group's entries, `n` reaches every entry (it opens the group and selects that one), and the keys act on an entry only, never on the line. Which groups are open is remembered until you quit. Finished work to review (a turn, a pull request, a proposal) never joins a group, a planner with one waiting entry has no line, and the header's `needs you 9` and `Needs you (9)` still count every entry that needs you (proposals stand in Review and are not counted). While the line is selected the right pane keeps showing what it showed. A long title is cut with `…` inside the title, never the counts.

#### Order and groups of projects

Projects lists the ungrouped projects first, then each group: a header line `▼ Work ───` (`►` when folded, a rule to the edge so it cannot be taken for a project) and its projects two cells in, with their workspaces. A project without a workspace has its line too. The order is yours, kept in `[sidebar]` of `config.toml` (also set by `sulky project move` and `sulky project group`); the Board's columns, the project lists of Git and Activity, the new-workspace form and `[` `]` follow it. Needs you, the Inbox and notifications stay in urgency order, and the Board's four panes still choose the most urgent workspaces: that is a selection, not a list order.

On a project line:

- `J` and `K` move the project one place down or up. At the edge of a group it crosses the header: `J` on the last ungrouped project makes it the first of the first group, `K` on a group's first project makes it the last of the group above, or an ungrouped one from the first group. A group left without a project goes, and the status line says so.
- `G` makes a new group of the project and asks for its name in the footer's place (empty: `New Group`); the group stands first among the groups.

On a group's header:

- `J` and `K` move the group among the groups; `G` ungroups it, its projects follow the other ungrouped ones; `e` renames it, the old name in the field; `space` (or `enter`) folds it.

#### Titles and shared folders

Workspaces show by their title: the one the agent gave the session, or yours (`e` renames it; an empty title follows the agent's again).

Direct workspaces say under their row who else works in the same folder, and a turn whose changes may include that workspace's says so under its end (`the folder is shared: these changes may include …`); below the transcript a warning says that rewinding (`z`) goes back with the conversation only while the other works there.

#### The selected workspace

On the right is the selected workspace: its title, state and age, and `tasks 3/8` when the agent keeps a checklist (done of all); a chip line with the agent and model, the branch with commits ahead and `+`/`−` lines (`direct main` for a workspace in the project folder), the pull request in words (`PR #12 passing`), the dev server, overlaps with other workspaces and the number of subagents; then what waits for you and its keys, then the transcript.

Money (`API key $4.37`) and a mode that turns approvals off in a project with `approvals = "ask"` show in yellow. The harness version and billing are in the header of `m`.

#### Messages as Markdown

An agent's message is drawn as Markdown, in the terminal's own colours: text stays ink, `**bold**`, `*italic*`, `~~strikethrough~~` and links are bold, italic, struck and underlined without their marks, and every structure keeps a glyph in dim ink.

- a `#` title is bold and underlined, deeper headings bold;
- lists use `•` and `◦` (numbers stay as written, tasks read `[✓]` and `[ ]`) and wrap under their text;
- a quote has `│` at its left;
- a rule is a dim line across the pane;
- a fenced block shows its language and then a `┃` gutter (no syntax colours, long lines are cut, not wrapped);
- a table is drawn with box lines, its header in bold and its columns aligned as the separator row says, and in a narrow pane its widest columns shrink and end in `…`;
- an image is a dim `image <path> · <alt>`;
- `code` keeps its backticks, dimmed.

A bare `http://` or `https://` address in a message, a thought or a tool's output is a link too: underlined, and clickable where the terminal draws OSC 8; the full stop or bracket that ends the sentence is not part of it. A link is clickable (OSC 8) in iTerm2, Ghostty, WezTerm, kitty, Windows Terminal, VS Code, alacritty, foot, Hyper, rio, Tabby and other VTE-based terminals; anywhere else (also inside tmux and screen) its host follows the text in dim ink (`VAT rounding rules (example.org)`).

With `NO_COLOR` the dim ink goes but the glyphs, bold, italic and underline stay. Your own prompts stay plain; a thought is dim italic, and its own Markdown is drawn too (`**Starting check**` is bold without the asterisks), on at most three rows while it streams. Once it ended it is one line, `thought · <first words>…`, cut at the pane's edge; `O` opens it whole.

An agent message that more calls follow in its turn is dim: the agent is only saying what it does next. Its last answer stays ink.

#### The transcript

The transcript stands on a step trail: a run of tool calls hangs on `┌ ├ └`, a decision sits under its call (`✓ allowed once`), a failed call reads `failed <its command>` on its own row, a call that asks shows `⏸`, a plan the agent put in front of you is one line `▤ plan · <heading>` at its turn (the Markdown itself is read with `i`, see [Reading a plan](#reading-a-plan)). Earlier runs and archived workspaces show their plans the same way; `i` opens the newest one only.

- An edit of the current run shows the lines it added and removed, `+` green and `−` red (`Edit src/cart/tax.ts +12 −3`), once its turn has ended: the lines of its file that its turn wrote or removed as the file stands now, counted by the daemon over the turn snapshots. Only for an edit that names one file and is its turn's one edit of that file; two edits of one file in a turn, or a turn whose start is no longer in the transcript, show no numbers.
- A shell call reads as its command (`npm test -- cart`), also Claude Code's, whose adapter names the command only after the call has started.
- Paths read short: relative to the workspace, `~/` under your home, without `/private` before `/tmp` and `/var`; one too long for the line is cut in the middle and keeps its last two parts (`~/.claude/projects/…/memory/notes.md`). A command that starts with `cd <dir> &&` shows the rest and a dim `in <dir>` after it. `y`, the opened command and the pager keep the full text.
- A subagent is one row (`subagent · task · running 2m · 9 tools`); its calls hang under it while it works. Its report is read with `v`; only a failed one keeps the report's first line under its head, in red.
- In the running turn, a step is a message or thought and the calls after it. When the next message or thought arrives, the finished step's calls fold into one dim line under it in the words of the turn (`└ 1 edit +4 −1 · 1 command · 1 subagent · 1m 04s`, `· 1 failed` when a call failed). A step of one call stays as it is, the newest step stays open, and a failed call, a call that asks, a subagent still at work and a decision stay lines under the fold. A blank row stands before each step. Once the turn ends, its calls stand as lines again.
- While the agent only waits on its subagents, the pane's first line says so after its state (`running 4m · waiting on 2 subagents`).
- A call of sulky's own tools says what it did, with a dim line of its answer under it (`Started workspace shop/tax-tests · Codex · gpt-6.2-sol`, `Waited for 3 workspaces`; see [Agents that start workspaces](workspaces.md#agents-that-start-workspaces)).
- A prompt, a message or a turn end ends the run; a turn ends in words (`turn ended after 1m 12s · 2 files`).
- Up to two earlier runs of the workspace stand above the current one, a divider with the agent and the start before each (`restarted · OpenCode · today 14:02`); an agent process started again within a run (a reclaim) draws none.
- A fork's divider names when the run it came from started (`forked from today 13:40 · Claude Code · today 14:02`); its transcript starts with that run's, so that run is not shown again.
- In a restored workspace the runs of the archived workspace it came from stand above `restored from archive · archived Dec 3`.

#### Tool output with O

`O` walks the pane's tool calls: the trail's call lines get a cursor, on the newest call, and the pane follows it (the footer then names the walk's keys).

- `↑`/`↓` (or `j`/`k`) move between calls only.
- `enter`, `l` or `→` opens the call under it, behind a dim `│` guide and never wrapped: a command shows its `$` lines and facts (`exit 2 · 4.2 s · in web/`, the exit code only when it is not 0) first, then the last 10 lines of output; a failed command opens by itself in the running turn; `… n more` stands first when the call put out more (the lines above them and what the daemon cut). `←` or `h` closes it. A call that put out nothing says so instead of opening.
- `enter` on an open call with more opens its whole kept output in the pager (`j`/`k`, `space`/`b`, `g`/`G`, `q`); a call that is still running shows what it has put out so far there and in the pane.
- A folded step, a run of three or more calls that are not edits (`Ran 4 commands · read 3 files · 12 s`) and an ended thought are one stop each: `enter`, `l` or `→` opens it (its calls hang under it, a thought shows whole), `←` or `h` closes it, and `y` copies the commands it holds, one per line.
- `O` again opens every step, run, thought and call that has output, the app's `⌥⌘O`; once all are open it closes them.
- `y` copies the call's whole command and `Y` its output through the terminal (OSC 52; some terminals ask first), `y` also in the pager.
- `esc` or `q` leaves the walk; the outputs opened stay open while the workspace's pane shows. With `NO_COLOR` the cursor is a `>` where the line starts.

Output is read from the daemon with `session.tool_output` when a call opens, so the pane only holds what was opened. The daemon keeps the last 200 lines (16 KB) of each call; the escape sequences and carriage returns of a terminal program are dropped.

#### Plan windows

At the footer's right are the plan windows the harnesses report, when there is room: `5h 62% · 7d 31%` for one account; with several, each is named, Claude first, then Codex, Antigravity and the rest (`Claude 5h 62% · 7d 31%  Codex 5h 34% · 7d 12%`); Antigravity reports only its week (`Antigravity 7d 10%`).

- A limit beside an account's main one (Claude's week for Opus, a Codex model, an Antigravity model group) shows only when it is the one that stops work first (`5h 62% · 7d 31% · Opus 7d 81%`).
- A window the harness reports without a share is `not near the limit`; one that refused further work shows `100%`.
- When room is short the weeks go first, except the one that binds (`Claude 5h 62%  Codex 5h 34%  Antigravity 7d 10%`), then the accounts with the most reserve; an account at its limit always stays, and when even that does not fit, the windows go altogether.

### Board

Up to four panes side by side, the most urgent first (as the inbox orders them: approval, error, setup failed, rate limit, stalled, waiting, running, starting, handed off, then the idle ones); `←`/`→` (`h`/`l`) move the focus (`▶`), and every key of the Inbox works on the focused pane.

- Narrowed to a project, they are its workspaces, and a rule under them says how many more it has (`+1 more workspace – in the Inbox under shop`).
- Across every project the panes come from all projects at once, each chip line starting with its project, and the rule says where the rest are and what `]` narrows to (`+6 more workspaces in shop, blog and infra – ] narrows to shop`).

### Git

One row per repo of every workspace with a branch: workspace (by its short name, as the app's Git view does, not its title), repo, `branch → base`, commits ahead and behind, `+`/`−` lines, the pull request with its checks (`#12 open · checks passing`) and a state (`ahead`, `not committed`, `landed`).

Overlapping changes come first, each with the files two workspaces both change, then branches behind origin or whose open pull request has commits the local branch lacks (`branch moved`, with `· 2 new` when the forge has counted them), then the rest, then what landed (`landed – w cleans up` once the whole workspace has) and, narrowed to a project, orphaned folders.

Under the table: the forge and who its token belongs to (or how to add one: `sulky forge login github`) with when sulky last read it (`forge github.com as octo-dev, checked 40s ago`; no time for an account that has not answered yet), and narrowed, when the daemon checks git next.

With a forge token sulky also learns, without fetching, that the forge's base branch is ahead of the local `origin/<base>`. A project says so once, as `origin/main moved · 3 new commits`: in its head line across every project, first in the foot when narrowed. The count is the forge's own, the commits there that your last fetch did not bring (`1 new commit`, from a hundred `99+ new commits`); until the forge has said it the hint reads `origin/main moved`. Several bases each name their own, joined with `;` (`origin/main moved · 3 new commits; origin/release moved`). The Behind counts stay as of the last fetch; `f` makes them exact.

Across every project each project gets a section.

- `↑`/`↓` pick a row;
- `enter` opens its workspace in the Inbox, `d` its diff, `P` pushes and opens pull requests, `w` cleans up, `C` commits, as in the Inbox;
- `f` fetches origin for the row's project (narrowed: the project shown), without asking: a fetch moves only remote-tracking refs, never a branch or a working tree. The status line says `fetching shop…`, then `fetched web, api` or why it failed (`fetch failed in web: …`).

Narrower than 120 columns, Repo and Behind go first, then the pull request shortens. Room the State column does not need goes to long branch names.

### Activity

One lane per workspace on a time axis that ends now: a line where its agent was working, the state since in its colour, `●` for commits.

The range is the last hour, the last 4 hours (the start) or today; `t` steps through them, and the range stays when the scope changes.

Lanes are ordered as the inbox is: what needs you, then what runs, then the last thing that happened.

`↑`/`↓` pick a lane, `←`/`→` its turns and commits; the band under the lanes shows the selected one's trail (`at 14:00 · 1h 30m · turn 1 of 1`). `enter` opens the lane's workspace in the Inbox, `d` the diff of the selected turn on the turn rail (`esc` comes back).

Git and Activity load when you open them, when the scope changes and on `g`, and again when the daemon reports a change.

## The footer follows the selection

The footer names the keys for what is selected in bold, then navigation in dim, then (where there is room) the plan windows.

The keys follow the selection:

- `a allow · A always · x deny · p prompt` on an approval;
- `a answer · x skip · p prompt` on a question with choices (see [Answering a question](#answering-a-question));
- `i read plan · a exit plan · x keep planning · p prompt · d diff` on a request to leave plan mode;
- `p answer · ⇧⇥ stop · d diff · C commit` on a waiting session;
- `p prompt · c cancel · ⇧⇥ stop · d diff` while it works;
- `p write · t terminals · d diff · e rename` on an idle workspace;
- `p write · R reclaim · s dismiss` after a crash;
- `u rerun setup · t terminals · d diff` after a failed setup;
- `space fold · enter narrow · N new workspace` on a project line;
- `d diff · R restore · D purge` on an archived workspace;
- `w clean up` leads on a landed workspace;
- `Z compact` follows while the agent idles and offers `/compact` (it sends that command, see [Composer](#composer));
- `v subagents` follows when the run has some.

- Navigation is `? help · 1–4 view`, then in the Inbox `n next waiting` (when something waits), `space fold · enter narrow` and `q quit`;
- in Board, Git and Activity the view's own (`←/→ pane` in the Board), `[ ] project`, `esc all projects` (`esc Inbox` on every project) and `q Inbox`.

The terminal picker and the subagent views name their own keys.

- After an action, the footer shows the result (`✓ allowed once: …`) and gives the keys back after five seconds or with the next key.
- Errors stay until the next key.
- Every question has one foot line under it that names its keys: `y/enter archive   esc cancel` where enter confirms, `y push   esc cancel · enter does not confirm` where only `y` does (pushes, pull requests, Git clean-up, forced archives, purges, the stop switch and everything that turns approvals off: leaving plan mode, or a mode picked in the options). Any other key cancels. The line never says `[y/N]`.
- When an entry leaves Needs you because you answered it, the selection stays with its workspace; `n` takes you to the next entry that needs you (Review rows are skipped).

## Writing to the agent

### Prompts with p

`p` writes to the selected workspace's agent:

- A waiting agent gets the answer at once. While a turn runs (also one waiting for an approval or stalled), the prompt is queued and goes out when the turn ends.
- An idle workspace starts its agent with the prompt. A leading `@opencode …` (or another harness) picks the harness for this start only; it means nothing to an agent that runs. During setup the agent starts once the setup is done; but if the workspace's first prompt from `N` still waits for the setup, `p` refuses rather than replace it.
- After a crash, `p` brings the agent back with its conversation (reclaim, as `R` does) and the prompt follows once it can take it; the harness stays the one that crashed.
- A handed-off run needs `R` first.
- If a prompt cannot be sent, the composer opens again with your text and attachments and says why.

### New workspace

`N` opens a small form: the project (`←`/`→`, preset from the selection), the place (`tab`: a new branch from the default branch, an existing branch, or directly in the project folder; the default is the project's `branching`, a project without git always works directly) and the first prompt, which names the workspace and starts its agent once setup is done. `enter` with nothing typed creates the workspace at once and selects it: its folder and branch take a word (`sulky/linden`), no agent starts, and the first prompt you send from its pane starts the agent and renames the branch from its words.

A dim line says what the daemon will do (the branch, setup, ports; a shared folder).

#### One prompt in several projects

After the last project, `←`/`→` walk the sidebar groups, in the order of Projects (`‹ group sites (3) ›`, with the group's projects named after it); the dim hint under the field names them. The other way in is the mark: `M` on a project line marks it (the accent `*`, `esc` clears), and with marks `N` opens the form on the marked projects (`‹ blog, website ›`).

With several projects the place is fixed: a new branch from each project's default branch (`tab` says so, nothing else). The branch line is the one name every project gets, from the prompt until `ctrl+r` names it. Under it a dry run lists one row per project with its agent, model, the stop when it is not Ask and `API key $` where the harness bills per key: `✓ blog … ready · from main`; `! blog … name taken · skipped` when an active workspace of that project holds the name (the line under it says the next free one here; nothing is renamed for you, `ctrl+r` changes the name and the dry run runs again for all); `✕ docs … no commits · skipped` for a repo without a commit. The hint reads `enter start in 2` and counts what is ready; with none ready `enter` waits. A file cannot be attached in several projects.

`enter` starts the ready projects, one after the other, and the status line has one line per project: `✓ started “round-shipping” in website – OpenCode · Sonnet 5.5 · Plan` first, then `! blog: name taken – next free: round-shipping-2 – not started`; when every project started it is one line, `started “round-shipping” in blog, website, docs`. The single-project form is the one above, unchanged.

On a new branch, `ctrl+r` turns that line into a field for the branch's short name (`sulky/<name>`, also the workspace's folder). Space and `/` become `-`, letters are lower-cased, and characters outside `a-z 0-9 . _ -` are left out. `enter` goes back to the prompt and keeps the name, which the prompt no longer changes; `esc` gives naming back to the prompt; an emptied field does the same. If an active workspace already has the name, the field says so and `tab` takes the next free one; `enter` from the prompt creates nothing until the name is free. A name whose `sulky/<name>` branch is left from an archived workspace is fine: the line says it continues that branch.

On an existing branch a list opens, newest first, `↑`/`↓` and `enter` pick one; the folder's own branch makes the place direct, and a branch open in another workspace goes there instead (`enter` selects it and sends the prompt to it).

### Composer

Prompts and commit messages are written in a composer that grows to six lines.

- `enter` sends, `alt+enter` (or `ctrl+j`) starts a new line, and so does `shift+enter` in terminals that tell it from `enter`, `esc` cancels;
- The first line of a commit message is its subject;
- `ctrl+o` attaches a file (an image, a spec; a path dragged in from the Finder works); attached files are named above the composer, `ctrl+x` removes them (for a composer on another machine the one attached last; the new-workspace form always clears all);
- After `/` the composer suggests the agent's slash commands and skills; `tab` completes;
- A prompt's first line names the session's context after the label (`context 61%`, from 90 % `context 93% · next turn may compact`, after a compaction since your last prompt `context 21% · compacted 14:02`); on a narrow line the rule shrinks first, then the context goes;
- `Z` in the lists sends the agent's `/compact` without opening the composer, only while the agent offers the command and no turn runs (during a turn it says `Z waits until the turn ends`).

### Failed setup

A workspace whose setup failed is an entry in Needs you too: its pane shows the end of the setup output, and `u` runs setup again.

### Agent options

`m` opens the model, mode, effort and whatever else the agent offers for a running session, under the harness, its version and billing.

- `↑`/`↓` pick an option;
- `←`/`→` its value;
- `enter` applies all changes at once;
- `esc` cancels.

Modes marked `*` still ask before edits and commands; choosing another one in a project with `approvals = "ask"` asks you first.

### Project options

`m` on a project's line in Projects opens the project's options: Agent workspaces, `propose`, `start` or `off` (`agent_workspaces`, see [agents that start workspaces](workspaces.md#agents-that-start-workspaces)), with a line under it on what the chosen value does, and Workspace limit (`max_agent_workspaces`: 1 to 5, 10 or no limit, plus a number set by hand), which counts under `start` only. A project that sets `archive_landed` (anything but `never`) shows it in the head line, `archive_landed = "7d"`; `sulky project show` lists it always and `sulky project set <project> archive_landed=7d` changes it.

In a project with `approvals = "ask"`, `start` says that an agent whose tools run without asking (a harness with `ask_skips_mcp`) still proposes; you can pick it all the same.

- `enter` writes the change to `config.toml` with `project.update`, as `sulky project set` does (comments stay);
- `esc` sends nothing.

### Stops

`shift+tab` moves the selected session to the next stop on the ring Plan · Ask · Edits · Auto (see [stops](sessions.md#mode-model-and-effort)), skipping those its harness cannot do; in a project with `approvals = "ask"`, Edits and Auto ask first.

The header says the stop unless it is Ask, and so do the session's rows (“Edits · …”).

### Commit

`C` opens the commit composer, in any workspace with a git repo (a direct one too).

The line above it shows what the commit will take: the number of files, the `copy_files` it leaves out and the `Assisted-by:` lines.

### Proposals

A pull request an agent proposed is a PROPOSED row in Review, with the agent's title; its pane shows the title and the start of the description.

- `P` opens it (pushes, then the pull request with the agent's title, description and draft flag); after `y` the status line says `opening pull request “…”…` until the answer (`pushing <workspace>…` for `P` on a workspace without a proposal);
- `x` declines it and asks for an optional reason the agent gets after its turn.

While it is being opened, `P` and `x` on that workspace only say `already opening…` and send nothing.

When opening fails, the proposal stays and says why. The status line carries the daemon's words in red; a rejected push reads `push rejected in web: origin/sulky/a has 2 commits that are not here – the branch was rebased or amended after it was pushed` (or `… – someone else pushed`, or only `has commits that are not here` when sulky could not ask origin). The pane keeps the reason as a red `!` line under the description, the row's second line starts `push rejected · `, and the footer gains `b send to agent`:

- `b` sends the agent the reason, with what to do: pull with rebase, check, propose again (`inbox.send_back`, the same as `sulky inbox send-back`). It hears it after its turn and sulky never force-pushes. The status line says `sent to the agent – it gets this after its turn`; the pane then reads `sent to the agent 2m ago – it proposes again when it is done`, the row starts `sent to the agent · `, `b` leaves the footer and answers `already sent to the agent`. When the agent proposes again the reason is gone. If its session has ended, the status line says `the agent has ended – pull in the terminal, then P`.
- `P` tries again once you have fixed the branch yourself; `x` declines it as before.

If opening pull requests for several repos fails part-way, the result line includes the links already returned.

### Workspaces an agent proposes

A workspace a planning agent proposed ([agents that start workspaces](workspaces.md#agents-that-start-workspaces)) is a PROPOSED row in Review too: the proposed title, then `new workspace on OpenCode · Qwen 3.6 27B · Plan: <prompt>` (`the project's agent` when it names none). The stop it starts in stands after the model unless it is Ask or left to the project: Plan dim, Edits and Auto in yellow, like a session's.

The planner's pane lists each proposal under its chips: the title, the agent and model (`API key $` in yellow where the harness bills per key), the stop, the place (`new branch from <the planner's branch>`) and up to four lines of the prompt. In a project that starts agent workspaces by itself, a proposal in Edits or Auto that asks less than the project's stop says why it waits: `waits for you: Auto asks less than this project’s Ask`.

The keys act on the selected Review row, and on the planner's row in Projects, where they take its oldest proposal (the footer names it: `y start “Coupon tests” (the oldest of 2)`; after `y` the status line says how many more wait; `x` there answers a pending approval or declines a pull request proposal of the planner first):

- `y` starts it as proposed (an agent that is not installed is refused before anything is sent);
- `m` opens a form with the agent, the model and the mode (Plan, Ask, Edits, Auto) for this start only (`←`/`→` on Agent lists that agent's models; Mode offers `default`, the project's, only when the proposal names no stop, and another agent keeps the stop; `enter` starts, `esc` sends nothing). In a project with `approvals = "ask"` the Mode row offers `plan` and `ask` only (and `default`), and says so; `y` on an Edits or Auto proposal there is refused with `m picks plan or ask`;
- `x` declines it with an optional reason the planner gets after its turn.

- `Y` starts every open proposal of that planner, on a PROPOSED row or on the planner's row, while it has two or more open (the footer then reads `y start · Y all 3 · …`). One question lists them, a row each with the agent, the model, the stop when it is not Ask and `API key $`, then `✓`: `start all 3?` with `y/enter start 3   esc cancel` under it. A row that cannot start says why in red (`✕ Codex is not installed`, `✕ shop asks before edits and commands`, a planner that was archived) and stays out: `start 2, skip 1?`. `y` (or `enter`) sends one `workspace.accept_proposals` for the rest and the status line says `started 3 workspaces`, or `started 2, ! 1 failed: Fix cart rounding – shop asks before edits and commands`; a proposal that did not start stays in Review. Nothing is selected afterwards: the started workspaces stand under their planner in Projects.

After `y` the new workspace is selected in Projects.

A proposal whose planner's workspace was archived stays, dim, with `decline only: its planner was archived`: `y` and `m` say why instead of starting it, `x` declines it (no reason: no agent of the planner runs to hear one).

### Workspaces an agent started

They are workspaces like any other. In Projects they stand directly under their planner's row, one level in (`↳ <title>`), in the board's order among themselves; one whose planner is no longer listed (archived) stays where the board puts it, with a dim `↳ <planner>` line under its row.

Its chip line ends in `started by <planner>`, and the planner's chip line counts them (`started 3 workspaces · 1 waiting for you`).

A prompt the planner sent into one of them (its first prompt and every `send_prompt`) is not in your colour and leads with a dim `from <planner's title> ·`; yours stay as they were. A live prompt does not say who sent it, so the TUI fetches such a workspace's transcript again after each prompt.

### Reading a plan

`i` opens the agent's plan full screen, in Claude Code's plan mode, Codex' plan review and Antigravity's `implementation_plan.md` (OpenCode writes none).

On a request to leave plan mode (Approve Plan; Codex: Implement this plan?) the row in Needs you names it (`Approve Plan · Round tax once per order · 38 lines`: the plan's first heading and its length) and the pane says `i read plan · a exit plan, keep asking · x keep planning · p prompt`: `a` is the first option that keeps approvals on, `x` keeps planning, and there is no `A`, a plan has no “always”.

The pager shows the plan as Markdown drawn like an agent's message (see [Messages as Markdown](#messages-as-markdown); 120 columns at most) under a line with the agent, model, when it wrote the plan and how long the workspace has been in its state, with the position (`lines 1–23 of 36 · 63%`) above the foot.

#### Deciding

At the foot are the request's options, numbered in the order of their kinds:

- for Claude `1 Exit Plan, Keep Asking` (approvals stay on), `2 Exit Plan, Auto` and `3 Exit Plan, Bypass` (approvals off), `4 Keep Planning`;
- for Codex `1 Implement Plan`, `2 Keep Planning`.

`1`–`4` answer with that option (inside the pager only: on a row they are the views).

The two that turn approvals off ask first in a project with `approvals = "ask"`: `approvals off for this workspace – asks to confirm – go ahead?`, only `y` goes ahead (the foot reads `2 Exit Plan, Auto · y go ahead   esc cancel · enter does not confirm`); any other key, `enter` too, cancels and leaves the pager open.

`x` sends the plan back: one line for the reason, then `enter` answers Keep Planning and sends the words as a prompt the agent reads after its turn (an empty line sends Keep Planning alone); `esc` cancels.

#### Reading

`j`/`k`, `space`/`f`, `b`, `g`/`G` scroll; `q` and `esc` close and decide nothing; `enter` does nothing. `?` shows the pager's keys first.

#### After the decision

The plan stays readable until a newer one replaces it: the pane under the header says `plan · <heading> · 38 lines · approved 14:02 · i reads it`, the footer offers `i read plan`, and the pager shows the plan without options and with how it ended (`✓ approved · Exit Plan, Keep Asking · 14:02`, `sent back · Keep Planning · 14:03`).

The same holds for a request answered elsewhere while the pager is open.

A newer plan arriving while you read does not replace the text; the foot says `a newer plan replaced this one – q closes, i shows it`, and the options stop answering.

#### Antigravity

Antigravity asks nothing: its pager says `Antigravity waits for your reply – there is no approval to answer.`, and `p` closes it and opens the prompt.

### Answering a question

When the agent asks you to choose (see [questions with choices](sessions.md#questions-with-choices)), the row in Needs you says CHOOSE with the question and how many options it has (`Where should tax be rounded? · 3 options`, or `3 questions · …`), and the pane says `⏸ Choose <question>`, the options in one dim line and `a answer · x skip · p prompt`. There is no `A`: a question has no “always”.

`a` opens a small form in the pane's place, one question at a time:

- `1`–`9` pick an option (in a multiple choice they toggle it), `↑`/`↓` move the cursor line and `space` picks or toggles it;
- `o` types into the question's free text (Claude's Other, Codex' note); `↩` or `esc` ends typing;
- `↩` goes to the next question and sends after the last one; on an option with nothing picked yet it picks that option first. A required question (Codex) waits for its answer: `↩ needs a pick first`;
- `←`/`→` go between questions;
- `x` skips the whole request; OpenCode ends its turn then, and the flash says so;
- `esc` closes the form, and the question stays open.

A description stands dim under its option; a preview is left to the app (`preview in the app`). Once answered, the trail says `Chose Per order · Where should tax be rounded?`, or `Skipped · …`, `Withdrawn · …` (the agent took it back).

### Start warnings

Start warnings, including an unavailable model or mode, appear in the trail at the start of their run as yellow `!` lines. Only a warning from a shim too old to log it shows in the pane's header instead.

## Diff and rewind

### Diff view

`d` opens the workspace's diff. With an agent's run it starts with all turns of the current run (everything since its first turn began) on a **turn rail**: all turns, then each turn that changed files, newest first, with its number, the start of its prompt and its files, the turns that changed nothing folded into one dim line (`turns 1–3, 5 and 8 changed no files`), and last the branch against its base.

`t` steps down the rail and `T` up, both wrapping; one turn shows only what it changed, from the snapshot where the turn before ended to the one where it ended.

A workspace without a run, or a run without snapshots (an older daemon), shows the branch against its base, as before.

- The header names what is compared (`all turns`, `turn 7`, `the branch against main`) and the file you are in; each repo's line says it too (`turns 1–8 of this run · before turn 1 → now`).
- `]` and `[` jump between files across repos.
- `j`/`k`, `space`/`b` and `g`/`G` scroll.
- From 100 columns on, the rail and a file list sit beside the patch; below, the header counts the turns (`turn 7 of 8`) and `t`/`T` still step.
- Each hunk's head names, in dim, the turns that wrote its added lines, from the turn snapshots: the current run's by number (`turn 3`, `turns 2, 5`; counted from the run's first turn), an earlier run's of the workspace as `earlier run`. Hunks only you wrote stay unnamed; one turn's hunks need no names.

### History and Timeline

#### History

In the diff view `h` shows History under the file list, in the turn rail's place: the commits of the current file's repo as a graph, newest first, each with its subject, age, author or the run that made it, and its refs (the branch, its upstream, the base, tags); the working tree's changes stand on top.

`s` switches the scope: Branch (its own commits since the base), Branch + base (the base's too, the ones it gained since marked `○` as incoming) and All (every local branch).

Keys:

- `enter` opens a commit into its files (on a file: that file's patch in the commit at the right);
- `c` shows the commit against the merge-base with the base;
- `y` copies its hash;
- `o` opens it on the forge;
- `t` opens the workspace of the run that made it and names the turn.

`]`/`[` change the file, and History follows its repo.

When the forge says a fetch is worth it, a dim line after the head's facts says so: `origin/main moved · 3 new commits`, or `origin/<branch> has 2 new commits` (an open pull request's branch has commits the local one lacks). Without a count the words are `origin/main moved` and `has new commits`; one commit reads `1 new commit`, a hundred or more `99+ new commits`. In the narrow column the ref gives way with `…` (`origin/sulky/checkout… has 2 new commits`), the count never. While one is up the footer offers `f` to fetch the workspace's project; the hints go with the fetch. Without a forge token there are none. (In the diff view without History `f` is still a page down.)

#### Timeline

`l` shows the current file's **Timeline** in the same place:

- `◌` its uncommitted state;
- `□` each turn that edited it (“Edited in turn 4”);
- `●` each commit that changed it, renames followed.

Keys:

- `enter` shows an entry's diff against the one before it (a turn's only once it has ended);
- `y` and `t` work as in History;
- `]`/`[` move the Timeline to the next file.

#### Switching and reloading

`h` and `l` switch between the two; the same key or `esc` closes. Below 100 columns either one covers the patch, and a diff opened from it covers the list until `esc`.

Both reload when a commit, checkout, fetch or push moves the refs and after a resync; the Timeline also when a turn is recorded, so a running turn's edits show at the latest when it ends.

A commit names its session only when it carries sulky's trailers (the agent committed it; see [`commit_trailer`](../reference/configuration.md#projectid)); any other shows its author.

The keys are under [History and Timeline](../reference/tui-keys.md#history-h).

### The agent's tasks with L

`L` lists the agent's own checklist (Claude Code's todos, Antigravity's steps) over the pane as `z` does: `✓` for done in dim, `●` for the entry it works on, `○` for the rest, long entries wrapped. The list follows the agent while it stays open; `↑`/`↓` (or `j`/`k`) scroll, `esc`, `L` or `q` close. While a turn runs, the line of keys under the header starts with the step (`step 4 of 8`). Without a checklist `L` says “no tasks from the agent”.

### Outline with T

`T` lists the selected workspace's turns of the current run, over the pane as `z` does: each with its number, the first line of its prompt and its facts (`1m 40s  2 files`, `failed ✗`, `waits for you  2m ●`, `running  40s`), `started by the agent` for a run the agent began itself and a dim `from <workspace>` line for a planning agent's prompt. The headings of the agent's answers stand indented under their turn (up to eight, then `+n more`). The list follows the session while it is open and keeps the selected turn.

- `↑`/`↓` (or `j`/`k`) move between turns; `→`/`l` steps into the selected turn's headings, `←`/`h` back out.
- `enter` opens the turn in the pager, read only (`j`/`k`, `space`/`b`, `g`/`G`); on a heading it opens at that answer. A turn older than the pane's transcript is fetched for it. `esc` goes back to the list.
- `esc` or `q` closes the list.

### Rewind

`z` goes back to before an earlier prompt, over the pane as `v` opens the subagents (as the app's Rewind and `sulky s fork` do; see [rewinding a session](workspaces.md#rewinding-a-session)).

It lists the run's turns newest first, each with its number, the start of its prompt and the files it changed (a prompt older than the pane's transcript comes from the outline).

`enter` on one asks what goes back, each choice with a line on what it does: conversation and files (the default), conversation only, files only (not while a turn runs).

The first turn, listed last when its snapshot is there, offers a new run and files, a new run only, or files only, since there is no conversation before it to fork.

A choice with files asks first in the footer (`rewind 3 files to where turn 6 ended? the files as they are now move to <name>-before-rewind`), since what the files hold now moves to a new workspace.

Then the old run stops and stays readable, a new one continues after the turn before, the footer says what happened, and the rewound prompt waits in the composer to send or change.

In a folder another workspace works in, and in a folder without git, only the conversation is offered, with a line why.

`esc` goes back to the turns, then closes; `q` closes.

## Archive

### Archive with w

`w` archives any workspace in the Inbox and the Board, your folder included, after a confirm that shows the daemon's dry run (`workspace.archive_check`) above the footer: a line with `✓` in green for each check that passes (`✓ agent waits – w stops it   ✓ web clean`), `!` for what archiving would discard (`! web: uncommitted changes – archiving discards them`), and which branches go and which stay (`web: sulky/coupon-api landed in PR #41, sulky deletes it · api: fix/coupon-limits stays`).

- All clear: `archive?` and `y/enter archive   esc cancel`. Something would be lost: `archive anyway (--force)?` and `y archive --force   esc cancel · enter does not confirm`: only `y` archives with force.
- An agent that waits for you is stopped first, without another question. One in the middle of a turn shows a yellow `! agent working – w stops it mid-turn` and asks `stop and archive?` (`y/enter stop and archive   esc cancel`); the turn breaks off where it is. Afterwards the status line adds `· agent stopped`.
- A refusal names the reason and what clears it: `✕ an approval waits – answer it first, then w again`, or `✕ handed off to your terminal – reclaim it first`; any key closes it, nothing happens.
- A worktree whose work landed says `landed in main – clean up with w` under its transcript (`landed in PR #9` when a merged pull request is what landed it); its `w` also deletes the branches sulky made for it, as `sulky ws archive --delete-branch` does. The daemon checks again (its landed rule, live from the forge); a branch it does not count as landed stays, and force never deletes one.
- A direct workspace says that the folder and its branch stay as they are: only the workspace goes, and no teardown runs.
- Your folder (main) asks `clear the folder conversation in shop?  nothing in the folder is touched:`, then `clear?` with `y/enter clear   esc cancel` (`stop and clear?` while the agent works): the folders stay as they are, its runs move to archived, and your next prompt starts a fresh conversation; the status line reads `cleared the folder conversation in shop – see archived · a fresh one starts with your next prompt`. The archived conversation restores as a direct workspace in the project folder, under another name.
- Afterwards the workspace leaves the project's rows for its archived line: `archived Coupon endpoint – its history stays under archived`. The Git view keeps its own `w`, which only cleans up landed workspaces (and stops their agent as archive does).

#### Several at once

`M` marks the selected workspace in Projects (an accent `*` before its title; `M` again unmarks, `esc` clears every mark); the footer then reads `3 marked · w archive them`. `w` runs one dry run per marked workspace and shows them together: `archive 2, keep Tax on discounted items?  F all 3 (--force)`. `y` or `enter` archives the ones that pass, `F` all of them with force; when only forced ones are left, the question says `anyway (--force)` and only `y` confirms; one that fails does not stop the rest, and what stays is still marked (`archived 2 workspaces – Tax on discounted items stays marked`).

`M` marks a project line the same way, for `N` (see [One prompt in several projects](#one-prompt-in-several-projects)): the footer reads `2 marked · N new workspace in them`, and `w` says that only workspaces are archived.

`M` marks archived rows the same way (see [Archived workspaces](#archived-workspaces)). With both kinds marked the footer counts both, `2 marked · 1 archive marked · w archive 2 · D purge 1`: `w` takes only the marked workspaces and `D` only the marked archives, and neither touches the other's marks.

### Archived workspaces

Each open project in Projects ends with a dim `► archived · 7` line (`50+` while more may follow). `space` or `enter` unfolds it (`workspace.list {archived}`): one dim row per archived workspace with the day it was archived, newest first; more load as the selection reaches the last row. `space` on a row folds them again. `enter` on an archived lane in Activity opens its row here.

- A workspace the daemon archived itself (the project's `archive_landed`) says `archived automatically` in its row and in its pane's head.
- An archived workspace's pane is read only: its title with `archived Dec 3`, a chip line (each branch `kept`, `deleted` or `unknown` if Git could not check it, the pull request, the runs and their agents), `d diff · R restore`, then every run from the first, each behind its divider, ending with `archived Dec 3 18:40 · branch kept`. `pgup` and `pgdown` scroll the runs; at the first run loaded, the runs before it load.
- `d` shows its last run's turns on the turn rail (all turns, each turn), from the snapshots the archive kept; there is no row for the branch, since the worktree is gone.

- `R` restores it as a new workspace, after one confirm that says what each repo does (`web, api: continue sulky/tax-export`, or `deleted when archived – sulky/tax-export new from main`).
  - `enter` restores;
  - `e` changes the name;
  - `tab` moves the place as in `N` (`new branch`, `existing branch`, `direct in the project folder`, where the work stays on its branch: `site: the project folder – the work stays on sulky/tax-export`);
  - `b` types the branch every repo works on (`enter` then shows the dry run for it, `site: tax-redo new at the archived commit`, and a second `enter` restores; a branch with other work opens the field again with a free name);
  - `p` adds a first prompt, and an agent starts with it after the setup (without one none starts: your first prompt starts it).
  - A name an active workspace holds opens a small form with the next free one (`the name tax-export is taken by an active workspace`); a branch checked out in another workspace refuses, saying where.
  - The restored workspace is selected; the archived workspace's last runs stand above `restored from archive · archived Dec 3`, right away (before any agent runs) and then above its own runs.

- `D` opens the purge confirmation. Only `y` deletes the selected archive’s conversations, turn history and snapshots (`y purge   esc cancel · enter does not confirm`). Branches and their commits stay.
- `M` marks an archived row (an accent `*`; `M` again unmarks, `esc` clears every mark); the footer reads `3 archives marked · D purge them`. Marks hold while the lists reload and fall away for an archive that is gone. `D` then asks once, whatever row is selected, with a line per marked archive (the day, its runs when its pane was loaded, each branch's status; past what fits, `… and 4 more`):

  ```
  purge history for 3 marked archives?
    Export tax per order     archived Dec 3  · 2 runs · sulky/tax-export kept
    Try a faster cart        archived Nov 28 · 1 run  · sulky/spike-x deleted
    …
    removes their conversations, turn history and snapshots; branches and their commits stay
  purge 3?
  y purge   esc cancel · enter does not confirm
  ```

  `y` purges them one after the other, never all-or-nothing: the status line reads `purged history for 3 archives`, a purge that fails is named (`not purged: Try a faster cart: …`) and its archive stays listed and marked. `enter` does not confirm.
- Every other key on an archived row says `archived – read only`.

### Prune with W

`W` in the Inbox and in the Git view opens the Prune screen over the list: `workspace.prune` without apply, the same report as the app's Prune sheet, and nothing changes until you confirm. Narrowed to a project in Git it prunes (and purges) only that project; in the Inbox, which is never narrowed, every project.

```
Prune  older than ‹ 14d ›  ·  stop agents that wait for you: on   nothing changes until you confirm
WORKSPACE         REASON                                    BRANCH            RESULT
shop/coupon-api   pull request merged                       landed – deleted  archive
shop/search-ui    pull request merged · agent waits, stops  landed – deleted  archive
shop/cart-tax     branch merged · agent working                               keep
orphaned folders (never deleted): ~/.sulky/worktrees/shop/tmp-1/web
```

The workspaces that go are bold, the ones that stay dim with the reason they stay; folders without a workspace are listed and never deleted. `a` cycles the age (1d, 7d, 14d, 30d, 90d), `s` turns "stop agents that wait for you" off and on; each change reads a new report.

Below the report is a purge section, off by default: `[ ] also purge histories archived more than ‹ 30d › ago`, with how many archives that is. `u` turns it on and lists each archive as `D` with marks does (the day, its runs, each branch's status, and what a purge removes); `b` cycles its age. Past what fits the list says `… and 4 more`. With no archive that old it says so and `enter` only prunes. The list is read together with the report and the cutoff is fixed then, so `y` purges exactly the archives you saw: one archived later, by this very prune too, is always newer.

`enter` asks in the footer, a line for each step, then one question:

```
archive 4 workspaces? landed branches are deleted; restore brings a workspace back
purge history for 3 archives? their conversations, turn history and snapshots go for good
  branches and their commits stay
prune 4 and purge 3?
y prune and purge   esc cancel · enter does not confirm
```

With archives to purge only `y` confirms, as for `D`; without, the foot reads `y/enter prune   esc cancel` and `y` or `enter` does. The prune archives only the workspaces the report showed as going: one that could go only since the report was read (an agent that started waiting, a workspace shown as kept) stays, and its agent keeps running; one of the shown that no longer qualifies (new changes, an agent at work again) is still kept. Prune runs first, then the purges one after the other, never all-or-nothing. The status line counts what went (`pruned: 4 archived · purged history for 3 archives`) or names what failed in red (`… · not purged: Cart icons: some repositories of shop/c…`); an archive that failed to purge stays archived. `esc` closes the screen.

## Subagents and terminals

### Subagents

#### On the trail

When an agent hands work to a subagent (Claude's Task tool, Codex' and OpenCode's subagents), the transcript shows it as a node on the trail: `subagent · <task> · <status> · N tools · M files`, with its own calls on an inner trail while it works (the last six; earlier ones are counted) and folded to the first line of its report once it is done.

#### Approvals

A call of an MCP tool reads as the tool, not as a command, in Needs you and in the pane: sulky's own in its words (`Approve · propose pull request “…”`), another server's as `server: tool`, with its arguments as `key: value` lines under it (at most six, then `… and N more`). The same words stand on the call's node in the trail and on the workspace's row in Projects. `I` opens all the arguments whole in the pager (`q` closes it, then answer).

An approval the subagent asks for says `asked by a subagent: <task>` in the pane and `via subagent` in Needs you (also in `sulky inbox` and `sulky approve`); it is answered like any other, and your rules apply.

#### The line under the pane

While subagents run or wait, also after the agent's turn ended (a background subagent works on alone), the pane's last line (under a rule) names them: `subagents ⏸ <task> <time> · <newest call>  │  ● <task> <time> · <newest call>  │  +2 done` – the ones that wait for you first (`⏸` in the signal colour), then the running ones (`●` green) by their start, and while a turn runs the ones that ended during it counted. A running subagent that sent nothing for a minute shows `quiet 1m 40s` in yellow instead of its call. A narrow pane drops the calls first, then shortens the tasks, then the times, and at last only counts them; the line leaves once no subagent runs or waits.

#### The list and the timeline

`v` lists the run's subagents, newest first, two rows each (the task; its status, time, tools and files), the ones a subagent started indented under it, again newest first.

`t` switches the list to a timeline of the turn and back (the choice stays while `sulky ui` runs): the agent's row first, then one row per subagent in the same order, each with a `━` bar from its start to its end, `◆` where it asked you, `┄` from where it went quiet, `○` at its end (`✕` failed) and `│` now; the axis is labelled every 30 seconds or coarser, and a legend line names the marks.

#### One subagent

`enter` in either shows one subagent: its task as the agent gave it, its own trail, its report and the files it changed (`d` shows their diff).

From 120 columns it opens beside the workspace's pane: the list on the left yields, the pane (its head, chips, what waits, the transcript) takes the left half and the subagent the right, with a breadcrumb (`<workspace> › ▶ subagent · esc closes`), its task and status, a chip line (agent, model, time, tools, `tokens not reported per subagent` where the harness reports none) and its keys at its foot; in the transcript its head reads `beside →`.

`tab` switches the side that has the keys (`▶` marks it):

- on the workspace's side `a`, `A`, `x` and `p` answer the call that waits and prompt the agent;
- on the subagent's side `x` stops it, `w` widens it over the whole screen (`w` or `esc` goes back to the split), `[` and `]` step to the previous and next subagent in the list's order.

A subagent it started opens in its place, and `esc` steps back to it; otherwise `esc` closes it and the list comes back.

Below 120 columns the subagent covers the pane, and `esc` goes back.

#### Reports

The report shows in the trail once the subagent ended (done, failed or cancelled): its first line stands under the node, in place of its calls; the subagent view shows its own messages in full.

#### Writing and stopping

You can't write to a subagent. While a subagent runs or waits and the agent can stop it alone (Claude), `x stop` is among the keys of the list and of its own view: `x` stops it at once, the row then reads cancelled and the agent goes on; elsewhere `x` says why it can't.

#### What sulky sees

`sulky s attach` shows subagents as `◇ subagent · <task>` with their calls indented under `│`.

sulky asks each harness to report subagents as sessions of their own, so it sees a subagent's messages, nesting and real end, also when it works on after the agent's turn: the session then waits for you while the subagent still runs.

#### For clients

For clients, `session.subagents` lists them with task, prompt, report, status (running, waits, done, failed, cancelled or unknown), the files their edits named (`files`) and every file their own tool calls named (`paths`: reads and edits, relative to the workspace when inside it; a nested subagent's are in its own row), and `session.transcript` with `subagent` shows one alone.

#### Ends and tokens

A session started before this, or a harness that does not report subagents this way, gives no end: such a subagent reads unknown once the run that started it ends, never done; only a Claude subagent the agent waited for reads done, since Claude reports its end with its result.

Tokens per subagent appear only where the harness reports them; sulky never estimates them.

#### Cancelling one subagent

Where the harness offers it (Claude), one subagent can be cancelled alone: `sulky s cancel <target> --subagent <id>` (the ID from `sulky s subagents`; `session.cancel_subagent`, offered while `session.subagents` says `cancellable`) stops only it and answers its approvals (and those of subagents it started) cancelled; the agent goes on and its turn ends as the agent ends it.

An OpenCode subagent's approval names the agent's session, not its own; sulky still shows it as the subagent's.

### Terminals

`t` lists the workspace's terminals (setup, run, shells, commands) with their name, `● running` or their exit code, what they run and their age.

- `enter` attaches one (`Ctrl-]` returns to the TUI);
- `n` opens a new one (a command, or nothing for a shell, named after the command's first word);
- `e` renames it in place (the daemon keeps the name across restarts);
- `x` stops it after asking;
- `r` attaches the run script (dev server), starting it if it is not running.

## Help

`?` shows every key in a frame over the view it was opened from, which stays behind it in dim, the current view's keys first; at 160 columns the sheet has two columns, narrower one. Below 80 columns help takes the screen. When the keys do not fit, `j`/`k`, `space`/`b` and `g`/`G` scroll; `?`, `esc` and any other key close it, and no key reaches the view behind. The same list is in [docs/reference/tui-keys.md](../reference/tui-keys.md), generated from the key table the TUI uses.

## Colors

`sulky ui --theme dark|light` (or `SULKY_THEME`) sets the colors if they don't fit your terminal; the default `auto` uses `COLORFGBG` or the macOS appearance. The signal colour marks what needs you; everything else is ink, dim and the state colours. With `NO_COLOR` (or `TERM=dumb`), a `>` marks the selection.
