# The macOS app

`macos/` holds a native app for macOS 26 and later (Apple silicon): another client of the daemon, like the TUI. It speaks English and German, including what the daemon says: errors, setup failures, push and archive outcomes and notifications come with a message id the app translates. An agent's own words stay as the agent wrote them.

Its text never says “session”: it speaks of workspaces, their agent and the agent's runs (the CLI and the API keep `session`).

## Projects, workspaces, agents

### Project

The sidebar lists what needs you, then your projects as a tree in your own order: the projects in no group first, then your groups. Each project shows the dot of its most urgent state, its counts (“2 wait · 1 working”; they count the workspaces listed under it, so the folder counts only while it has a conversation), and under it a facts line about your own checkout, the folder (“on main · 3 changed · PR 1 · run :10040”: its branch and how many files are not committed, then the open pull requests and the dev server). It reads “clean” when nothing changed and “on 2 branches” when the repos of a project sit on different branches; a project without git says “no git”. Its workspaces stand below it, the newest first, whatever their state (the Board's cards follow the same order, with the folder first; urgency orders only Needs you, the inbox and notifications). A workspace an agent started stands one level in under the workspace whose agent started it, newest first, indented and with no line beside it (its tooltip says “started by `<title>`”); one whose starter is not listed stays at the top level.

The project row is the folder. A click or ↩ on it opens what the folder's own workspace (main) opened: its transcript, composer and Git, in the Inbox; the selection stays on the project row. The folder is called “Your folder” wherever it is named (the tree, Needs you, the Board's cards, the header). A row of that name stands first under the project only while an agent has talked there; a fresh folder has none, and the Board shows its card dashed. The project's Board is Narrow to Project: ⌘↓ (Go menu) or the project's menu (see [the window](#the-window)).

The project's menu (Control-click) has Open Folder, Prompt in Folder… (opens the folder and focuses its composer), New Workspace…, Narrow to Project, Clear Folder Conversation… (only while the folder has a conversation), Expand or Collapse, Move to Group and New Group from Project.

#### Project order and groups

The order is yours and the same everywhere projects are listed: the sidebar, the Board's columns, the project pop-up and Go › Project (the projects in no group first, then a dim head per group), Settings › Projects (the group names as dim labels, no drag there) and the pickers. It is kept in `config.toml` (`[sidebar]`, see [the configuration](../reference/configuration.md)); a project not listed goes to the end of the ungrouped ones, so a new one needs no edit.

A group is a header with a chevron and its name, nothing else (no dot, no counts: what waits stands in Needs you, which a folded group cannot hide), and its projects one step in. There is one level of groups. A click, ↩, ← → or Space folds a header; the fold is remembered by the app, per group, and the Board ignores it.

- **Drag a project row.** Between two rows it reorders, with a line that shows the level it lands in; onto another project row it makes a group of the two, named “New Group”, the first group, with its name open in the row (↩ keeps what you typed, Esc keeps “New Group”, a click elsewhere keeps what was typed); onto a group header it goes to the end of that group. A group left empty disappears.
- **Drag a group header** among the groups, or to the end of the ungrouped block (the line above the first header); never onto a project or into a group.
- **The menus do the same.** A project's menu has Move to Group ▸ (every group with a check on its own, then No Group) and New Group from Project; a group header's menu has Rename… and Ungroup (its projects join the end of the ungrouped ones, with no question). VoiceOver offers Move Up, Move Down, the moves into each group and, on a header, Rename and Ungroup, so a drag is never the only way. There is no shortcut.
- **Searching** sets the groups aside: the matches stand flat under their projects, in layout order, and dragging is off.

### Workspace

One task in a project. It has:
- a **title**, shown everywhere: the agent's, until you give it one of yours (double-click the title in the header, or Workspace › Rename…, also in the tree's menu; ↩ keeps it, Esc drops it). The agent then no longer changes it; Use the Agent's Title gives it back.
- a **short name**, made from the first words of its first prompt: the folder and the branch `sulky/<name>`. The folder's name never changes. A workspace started with nothing typed takes a word instead (linden, rowan, …): its branch `sulky/linden` is renamed once from the first prompt you send there, before the agent runs, as long as nothing was pushed and no pull request exists; the folder keeps the word.
- a **place**: a worktree on a new branch from a base, a worktree on a branch that exists, or directly in the project folder (see [where a workspace works](workspaces.md#where-a-workspace-works)). The project's Branching setting picks the default; a project without git always works directly. Several direct workspaces may share the folder: their headers say so, and Rewind then goes back in the conversation only, since putting files back would undo the others' work too.
- its **runs**: each start of its agent is one. The transcript shows them one after the other, each new run behind a divider (“restarted · OpenCode · today 14:02”; a fork: “forked from today 13:40 · …”, without its source again, since the fork's transcript starts with it). Scrolling to the top loads the run before, again and again while the top stays in view.

### Agent

At most one runs in a workspace at a time: its harness, model, effort and mode (the stop on the ring Plan · Ask · Edits · Auto). The app says “idle” where the API says `stopped`.

### Subagents

Work the agent hands to a subagent is a branch of its transcript, with its own entries, its status (running, waits for you, done, failed, cancelled; “unknown” for a run the harness never reported as ended, never “done”) and its report. You can read a subagent's work beside the transcript and name it in a prompt to the agent, but not write to it.

## The window

### Three columns

Projects on the left, the workspace in the middle, and the files sidebar on the right (⌥⌘I, or the toolbar's trailing button, shows and hides it; see [reviewing changes](#reviewing-changes)). Below 1,180 pt of window width the files sidebar closes first, opening it there hides the left sidebar, and showing the left sidebar closes it again; the middle keeps its width.

Whether the files sidebar is open and how wide it is are remembered per window (on the Board, narrowed or not, it follows the selected card, closed at first; Git and Activity have none), the lens and the open tabs per workspace.

### While the app connects

At launch the middle shows the sulky wordmark with its cursor blinking until the daemon answers; the sidebar's foot says “connecting to the daemon…” beside a grey ring. Only when the daemon has not answered for 10 seconds does the window say “Daemon not reachable” and offer Restart Daemon; it keeps retrying every 2 seconds. The same 10 seconds apply after Restart Daemon and when a connection drops, then the window keeps what it showed, dimmed, instead of the wordmark. A daemon that speaks another API version is named at once.

With a daemon on another machine ([Settings › Daemon](#settings--daemon)) the offline pane names what failed (“devbox refused the key”, “The host key of devbox changed”), ssh's last line, the next try (“next try in 5 s – your agents keep running on devbox”) and Reconnect. When it comes back after more than 60 seconds out of reach, one notification says what began to wait meanwhile (“2 waiting on devbox”).

### Sidebar

Needs you, then the project tree. A click on a row selects it and gives the list the keys: → unfolds a project, ← folds it (Space does both while single-key shortcuts are on), ← on a workspace selects its project; a click or ↩ on a project opens its folder, and ↑↓ skip a folder that has no row. Folding is remembered per project and moves the selection off a workspace it hides. Searching lists the workspaces whose title or short name matches, also in folded projects.

A workspace row carries one fact beside its title, the first that applies: the state word while it waits (“approval”), word and time while it works (“running 40s”, or “6/10 · 40s” while the agent's tasks have open entries; the hover card names the entry in progress), “overlaps 1” when another workspace changes the same files, the open pull request's number with a dot for its checks (green passing, yellow pending, red failing; the dot, never coloured text), “landed”, the lines added and deleted with the last activity (“+212 −40 · 3h”), or the last activity alone. A resting row no longer says “idle”; the project row's counts keep that word. A row untouched for seven days has its title dimmed; the last activity is the latest of the session's state change or end, the workspace's state change and creation and its pull request's change.

View › Show Summaries (off by default, remembered by the app) gives each row a second line: the ask while it waits (“Approve · run npm test”), else the agent's last summary. Rows become two lines (44 pt, 38 pt in the small sidebar size); a row with nothing to say stays one line.

Resting on a workspace row for half a second opens a card beside the sidebar with everything else: branch and base, commits ahead and behind (and that origin's base moved), the diff, the pull request with its checks and whether it merges, overlaps, the agent with model, effort and context, what an API-key session cost with its turns and agent time, the last summary, and when it began and last moved. It is read-only; it follows the pointer from row to row, closes when the pointer leaves, on scrolling, a click elsewhere, Esc or when the window loses focus, and never opens from the keyboard, during a drag or while several rows are selected.

At the sidebar's foot, the plan limits per account in a fixed order (Claude Code, Codex, Antigravity, then the rest): with one or two accounts a block each with its name, the age of its last report and only the windows it has (the 5-hour window as a small pace chart with its share and when it runs out at this pace, else when it resets; the week with its pace tick and reset day; another limit such as “7d · Opus” only while it binds), from three accounts one row each with the meter of its binding window, its share, the window and when it runs out or resets (no meter in a sidebar narrower than 240 pt), and one line for the harnesses that report none (OpenCode); today's turns, agent time and tokens over every project, and the daemon with how many agents work and wait.

The chevron or ⌃⌘U (View › Show Usage Details, remembered per window) opens the details: the 5-hour chart large, the week, 14 days of turns, and today's turns, agents, agent time, tokens with the cached share, and what API keys billed (else the pull requests merged today); a window lower than 700 pt keeps the foot compact.

A click on the numbers opens Usage (⌘5); VoiceOver reads each account at the foot on its own. With nothing waiting, All caught up lists what works, what happened while you were away and what can be pruned (⌘⌫), and the sidebar shows what was done today (pull requests merged or opened since midnight, kept current as workspaces are archived or merge). An entry of an archived workspace is dim and opens its history; the context menu's Hide drops one entry and Clear Done today all of them, until midnight. It takes the window when the last waiting entry is answered elsewhere (TUI, notification); a workspace you just sent a prompt to, or whose review item you opened, stays on screen.

### Header

The title and its project, and a row of chips, each only when it has something to say; Branch and PR open the files sidebar on Changes, the others a popover. A chip has its capsule only while it is live, that is, while something goes on or asks for you; every other chip is plain text in the same place and shows the capsule when the pointer is over it. Live are Plan while it waits for approval, Tasks while a turn runs and an entry is open, Run while it runs or exited with an error, Subagents while one runs or waits for you and Started while a started workspace waits for you. The row has two groups, Agent and Branch, then a hairline, then PR, Plan, Tasks, Run, Subagents and Started (no hairline while none of the second group shows). In a narrow window the last ones fold into a “+n” chip whose popover lists them. When the session runs on an older shim than the daemon, the row ends with “shim 0.3.0 is old · Reclaim to update” (the link is Reclaim, ⇧⌘R); it is the first thing to go in a narrow window.
- **Agent** (⌘I): billing, harness, model, mode and effort.
- **Branch**: the branch and its files; “· overlaps” with a yellow dot when another workspace changes the same files; “· shared with …” when others work in the same folder (the tooltip says a direct workspace works directly in the project folder; a project folder without git says “direct · shared with …”). A click opens Changes, where the branch, Commit…, Push, Fetch and Open in `<editor>` are.
- **PR**: the pull request's number and state (“PR #57 draft”, open, merged, closed); a click opens Changes, where its checks are. An agent's proposal is a card above the composer.
- **Plan**: “Plan 14:01” for a written plan, “Plan to approve”, “Plan approved 11:18”, “Plan sent back 11:20”, “Plan closed 11:20”; a click reads it.
- **Tasks** (⌃⌘L, Workspace › Show Tasks): the agent's own checklist (Claude Code's todos, Antigravity's steps), “Tasks 6/10” for six of ten done, “Tasks 10/10 done” at the end. It is live while a turn runs and an entry is open, and it stays after the turn until the agent sends a new checklist. Its popover lists every entry: done ones dimmed with a check, the current one a dot, the rest rings.
- **Run**: the dev server and its port, also before its first start (“run :10040” with a green dot while it runs, a ring while it is stopped, a red dot and “exited 1” after an error): Start, Stop, Restart, the page. With a daemon on another machine Open in Browser forwards the workspace's whole port block to this Mac through the app's ssh connection (see [Ports on another machine](#ports-on-another-machine)).
- **Subagents** (`v`, Workspace › Show Subagents).
- **Started**, the last chip of a workspace whose agent started or proposed others ([agents that start workspaces](workspaces.md#agents-that-start-workspaces)): “Started 3 · 1 waits for you” (“Started none yet · 3 proposed” before the first). Its popover, the Started list, has a row per workspace (dot, title, state and age; agent · model · stop · API key $ · branch ↑ · pull request, the stop named only when it is not Ask; its ask or the first lines of its last answer) and a row per proposal that waits for you; ↑↓ move, ↩ opens, Esc closes.
- **Started by** in a workspace an agent started: “Started by `<title>`”, a click opens that workspace (⌘[ comes back). When it branched from the planner's branch, the Branch chip adds “· from `<branch>`”.

### Transcript

Each turn stands on one hairline, its spine, from the turn's first step to its end, and every step is a node on it: a tool call its symbol (with the approvals and decisions among them), the agent's words a dot, a thought a ring, a failure a red dot, a call that waits on you the approval dot, a subagent its head with its own calls.

#### The running turn

Your prompt stands between spines. While a turn runs, one line saying what the agent does right now is its last node; while a call waits on you, that call is. It is led by sulky's `s_` as a small dot display. It says what the agent does: where it only thinks, a joke word instead of “Thinking” (in English in every language; VoiceOver still says “Thinking”), a new one every few seconds that fades into the next; real work keeps its words (“Editing `tax.ts`”), and while the agent only waits for its subagents, “Waiting on 2 subagents”; three green dots after it wave as fast as the output flows.

After the words come the turn's time, its tools, the context it added and “esc to interrupt”, faint; in a narrow column they cut first, the words stay. The display lights column by column on each new word, its cursor row blinks while output arrives, and after a few quiet seconds (“quiet for 12s”) its dots sink and come back with the next output. The line stands a little below the running turn's spine.

The running turn folds as it goes: each of the agent's messages and thoughts heads a step, and once a newer one follows, the calls under it fold into one row (“2 reads · 1 edit +6 −2 · 0.4 s”, “· 1 failed” when one failed): a click, ↩ or → opens it, ← closes it, ⌥⌘O opens every step. A failure, a call that waits on you, your own decisions, a running subagent and a plan stay visible as rows. A message the agent wrote on its way, not its answer, reads dim with a faint dot; the answer stays in ink. An ended thought is one line (“Thought · first words…”) that opens to the whole thought; only the thought being written shows three lines. Rows sit 4 pt apart, a message or thought 20 pt below the work before it; opening and closing moves 0.2 s, not at all with Reduce Motion.

Paths read short: inside the workspace relative to it, your home as `~`, `/private` dropped before `/tmp` and `/var`, and a path too long for the row cut in the middle, keeping its last two parts. A command that starts with `cd dir &&` shows the rest with a faint “in dir”. The full text is in the tooltip, the command's IN card, Copy Command and ⌘C.

With Reduce Motion the display is lit and still, one word plainly fades into the next and the dots stand still. While a call runs its icon works (a fetch's globe turns, a read's book pages, a search's lens sweeps, an edit's pencil writes, a command types after its prompt, anything else turns a gear) and rests once the call ended.

#### Markdown and images

The agent's words show their Markdown as such, in a column at most 660 pt wide: headings, lists (nested ones too, task lists with a box that shows whether the task is done), quotes, rules, links (a click opens one, ⌘-click copies it), tables (a wide one scrolls sideways) and fenced code as a block with its language and a Copy button (for VoiceOver: the action Copy Code).

An image with an absolute path shows as a thumbnail with its path and size (a click opens Quick Look); a remote image shows as a chip with its host and loads only when you click it; raw HTML stays text. With a daemon on another machine the app never reads a path of that machine here: an image the message names loads through the daemon (`workspace.blob` inside a repo, `session.image` elsewhere, up to 10 MB) with “from devbox” under it, a link to a file inside a workspace's repo opens it in sulky's file tab, an image link outside the repos offers Download…, and any other path stays inert, with a tooltip that says where it is. A finished turn, the latest too, folds its work into one row (“Worked 1m 40s · 4 reads · 2 edits +18 −4 · 2 commands”): a click, ↩ or → opens it, ← closes it; the last answer, a failure, a call that waits and a subagent still running stay visible, and a search hit inside opens the fold.

#### Edits and changed files

An edit's row shows `+n −m` once its turn has ended, counted by the daemon from the turn snapshots and only when it was its turn's one edit of that file (the TUI's trail shows the same numbers). With ⌥⌘O nothing folds. The turn's end is the spine's last node (“turn 7 ended after 1m 40s · 3 files”, its weight S–XL by the context it added, “+28k context”) and opens the Diff window on that turn; in the project folder (main and direct workspaces) a turn taken while another workspace worked in the same folder adds “the folder is shared: its changes may include Fix login redirect's”, since its snapshot saw the other agent's edits too.

Under a finished turn's end that changed files a card says what it changed (“3 files changed +36 −7”, up to four files with their +/−, then “and 3 more files”): Review ⌘D opens the Diff window on that turn, a file's row (a click or ↩) on that file of it; a turn that changed nothing has no card, the running turn none until it ends, and an archived workspace's history shows the cards its turn snapshots still allow.

An edit says how many hunks of its file its turn wrote (“· 1 hunk”, when it is the turn's only edit of that file) and folds open with a click or →, shut with ←: its hunks in the Diff window's line rows, at most 12 lines, then “6 more lines · Open in Diff ⌘D”, which opens the Diff window on that turn and file.

They are labelled “as the file stands now”, since they come from the run's diff, so a later edit of the same lines shows there too; an edit whose hunks cannot be named (two edits of one file in one turn) does not fold, and one whose lines the diff lacks (binary, past the patch's cap) says “· 2 hunks · d shows them”.

`d` still opens the Diff window.

Three or more calls in a row that are not edits fold under one head (“Ran 4 commands · read 3 files · 12 s”): a click, ↩ or → opens it, ← closes it. An edit or the agent's words end such a run; a failed call and a call that waits on you stay rows under the head, and while the turn runs its newest call stays visible.

An opened command is one card: IN holds the whole command, OUT its output (below), and a facts line says what the harness reported (“exit 2 · 4.2 s · in web/”; the exit code only when it is not 0). A failed command's card opens by itself in the running turn and under a fold you opened.

A tool call that put out text ends in a chevron after its words. A click on the row, or → on the focused row, opens that call's output under it; ← or another click closes it. The block shows the last 10 lines in SF Mono, unwrapped (a long line scrolls sideways); “Show all 42 lines” on top opens the rest in place, and when the daemon cut some (it keeps the last 200 lines, at most 16 KB, per call) the top line says “… 160 lines cut”. ⌥⌘O opens every call's output at once in the same block; ⌥⌘O again closes them, the calls you opened stay open. What is open survives scrolling. A failed call carries a red dot and “· failed” on its own row.

Select text inside a tool’s output and press ⌘C, or hover over the block and click Copy to take the whole retained output. The tool row’s context menu offers Copy Command and Copy Output. Pressing ⌘C on the focused row copies the full command, even when the row shows a shortened version. Thoughts show bold, italic and code; an ended one is one line until you open it.

Drag through an agent’s answer to select paragraphs, headings, lists and quotes. You can keep dragging into other answers in the same run. The app highlights intervening code blocks, tables and images and copies them whole. Your prompts, thoughts and tool output each have their own selection and are skipped when you drag between answers.

Press ⌘C to copy the selection as plain text. Task boxes become `[ ]` and `[x]`. A blank line separates messages and blocks. To copy an entire answer with its original Markdown, right-click it and choose **Copy Message**. VoiceOver offers the same action.

Links read as links: `ink` text with a `dim` underline, never blue; a search hit's underline is `ink`. Bare `http(s)://` addresses in the agent's words, thoughts, your prompt and tool output are links too. A click opens the browser, ⌘-click copies the address, and the context menu's Copy Link copies it too. The context shows “compacted 14:02” after a compaction: Claude Code, Codex and OpenCode report it, also when they compact on their own; with Antigravity sulky sees only the `/compact` you sent.

#### Calls of sulky's own tools

Calls of sulky's own tools are worded by what they did to the workspaces, as in the TUI, instead of the harness's title (“sulky: wait”, “execute”): “Proposed workspace tax-tests · OpenCode · qwen3.6-27b · Plan” (the stop it asked for, unless Ask), “Started workspace shop/tax-tests …”, “Prompted tax-tests”, “Queued a prompt for tax-tests”, “Waited for 3 workspaces”, “Read the answer of docs”, “Read terminal run”, “Committed “…””, “Proposed a pull request “…””; while one runs it says so (“Waiting for tax-tests”, also on the activity line), a failed one reads “failed prompt tax-docs” with a red dot.

A short line under each call names its prompt, the answer (what changed in a wait) or the error; it follows the call live.

### Following the output

While you are at the transcript's end (within a few lines of it), it follows what the agent writes: new output, a turn that folds, cards above the composer or a lane beside it never push the end out of view. Scrolling up yourself lets go at once, and the transcript stays where you read; output that arrives meanwhile shows a “New output” pill above the composer, and a click on it or ⌘↓ goes to the end and follows again, as does sending a prompt or scrolling back down to the end.

⌘↑ goes to the top. A search hit lets go too, since it takes you elsewhere on purpose. Once your prompt's bubble has scrolled out of view, the prompt of the turn you are reading stays pinned in one line at the top (“Turn 4 · … · 14:02”; the running turn has no number yet) until the next turn's prompt pushes it out; a click on it scrolls back to the whole prompt. Earlier runs pin none.

#### The outline

From three turns on, a rail of short ticks stands at the transcript's trailing edge, one per turn; the turn you are reading has the longer, darker tick (the same turn the pinned prompt names), a turn that waits for you has an orange dot beside its tick, a failed one a red dot, and the running turn a ring. Rest the pointer on the rail and it unfolds into a panel with every turn of the run: the ticks stay where they are, in a column at the panel's trailing edge, and the turn you are reading has a light band. Each turn shows the first line of its prompt and under it its number, start time and facts (“Turn 4 · 14:02 · 1m 40s · 2 files”), and below it the headings of the agent's answers (up to eight, then “+3 more”); a prompt a planning agent sent ends its facts with “from <its workspace>”, a run the agent started itself “Started by the agent”. A click on a turn goes to its prompt, a click on a heading to that heading, even when it lies further back than the transcript has loaded; it lets go of the output as a search hit does, and marks nothing. ⇧⌘O opens the same list for the keyboard (↑↓, ↩, Esc), and ⌥⌘↑ / ⌥⌘↓ go to the previous and next prompt. The outline covers the current run; earlier runs keep their dividers. When the subagent lane covers the transcript (in a window narrower than 1100 pt) the rail is under it.

### Sources

When the agent ends its answer with a list of links only (after a web search, under “Sources:” or alone), they show as chips under “Sources · 4”, every one of them: the site's icon and the domain; hovering shows the title and the whole address, a click opens the link in your browser, the context menu copies it.

The icons come from the cited sites themselves (`/favicon.ico`, else the page's icon link), never through another service and never from local or private addresses, also not when a public name points to one; the app keeps them for a week in its Caches folder.

### Subagents in the transcript

A subagent's head on the trail says `Subagent · <task> · running 2m · 9 tools · 3 files`; the head starts folded, also while the subagent works, so several at once don't bury the agent's own words: → or a click unfolds its own calls (and those of the subagents it starts) on an inner trail below it, ← folds them again. The head is one row; its tooltip holds the task and, once its run ended, its report. A failed one keeps the first line of its report below the head, in ink, and a red dot before its facts.

The Subagents chip lists them as a tree with status, time, tools, files and model; tokens and cost only where the harness reports them per subagent. The capsule List | Timeline in its head (or `L`; the choice stays) shows one turn over time instead: the agent's row first, then a bar per subagent from its start to its end on an axis from 0:00 to now, a tick per call (an edit in ink), ◆ where it waits for you, a dashed line once it has said nothing for a minute, a ring where it ended and a red dot where it failed; “turn 4 · 2m 48s so far” is a menu when earlier turns of the loaded transcript had subagents too.

Hovering a tick names the call and its time; a click on a row opens that subagent in its lane, a click on a tick opens the lane at that step (on the agent's row: the transcript at that step). A strip above the cards shows one tile per subagent that runs or waits: the one that waits for you first, then by start, each saying what it does now or how long it has been quiet. It stays after the agent's turn ended while a subagent works on (a background subagent, as Claude Code starts with `run_in_background`); one that ended leaves the strip at once, and while a turn runs those that ended during it read “+3 done” (which opens the list). ← → move between tiles.

Space on a tile, on a head or on a row of the Subagents popover shows its Quick Look without opening anything: its task, its last three calls with what they returned and its newest message, live while it is open (↩ opens the lane, ⌘↩ widened, Space or Esc close). A click on a tile, on a row or on a head's task, or ↩ on any of them, opens that subagent in a lane beside the transcript (430 pt; on a window narrower than 1100 pt it lies over the transcript's edge), and its head on the trail says “beside →”.

The lane shows its status and time, the task the agent gave it, its own entries on their own trail (the newest at once, older ones as you scroll up), its report and the files it read or changed (pencil for an edit, the eye with a badge when the file changed since; each opens in the files sidebar's Agent lens filtered to that subagent's files), and in its foot its keys and Stop Subagent.

A subagent it started opens beside it and folds its parent to a narrow rail; Esc goes back one level and closes the last one; the lane's × closes it with its rails. ⌘↩ in the lane (or on a head) widens it to the chat column, with a breadcrumb through the subagents that started it; ⌘↩ again puts it back beside the transcript.

Elsewhere ⌘↩ stays Allow Once and Send Now. ⌥↑ ⌥↓ (Workspace › Previous / Next Subagent) step through the subagents in the tree's order. The composer stays: while a lane is open its chip “Subagent · `<task>`” sends your prompt to the agent with a line naming that subagent (its × drops the line until another lane opens); a subagent itself takes no prompts.

Another workspace or a new run in this one closes the lane. While a subagent runs or waits and the harness can stop it alone (Claude Code), Stop Subagent (⇧⌘., Workspace › Stop Subagent) stops it: the button in the list's foot or `x` on its row there, the button in its lane's foot (where `x` stays Deny, since its approvals show there).

Nothing asks first, since nothing is lost: the turn goes on, the agent answers the stop in the transcript, and the subagent then reads cancelled. Where the harness cannot stop one subagent alone (OpenCode, Codex) or it ended, the action is absent; ⌘. still cancels the whole turn.

### Live subagent strip

The strip keeps whole tiles as the chat column narrows and shows only subagents that run or wait; finished ones count in “+n done”, which opens the Subagents list. Active tiles wrap when they need another row.

### Below the transcript

What needs you (approvals, proposals), the composer, which is always there, and the terminal strip. A written plan is not pinned here: the header's Plan chip (“Plan approved 14:02”, “Plan to approve”, “Plan sent back 14:03”) opens it, and the transcript shows it once at the end of the turn that wrote it, as one line with its first heading, its length and how it ended, which opens to the whole plan, with Read Plan at its end. It stays until a newer plan replaces it. The agent's checklist is not pinned here either: it is the header's Tasks chip, and while a turn runs the activity line counts the step (“step 7 of 10”).

### Views and the project

The toolbar keeps one capsule, Inbox | Board | Git | Activity (⌘1–⌘4, View menu; ⇧⌘[ and ⇧⌘] step through them), and beside it the project pop-up: All Projects, or one project, each listed with its counts. A project narrows Board, Git and Activity, never the Inbox: ⌘↓ on a project row in the sidebar (Go › Narrow to Project, or the same item in the row's menu), a click on a Board column's head, the pop-up or Go › Project pick it. A click or ↩ on the project row itself opens its folder instead (see [Project](#project)).

From the Inbox that opens the project's Board; in Board, Git or Activity the view stays and only the project changes. All Projects or Esc widens again, and ⌘[ goes back through what you looked at. Opening a workspace shows it in the Inbox and keeps the project, so ⌘2 comes back to it with that card selected. Narrowed, the window's title and the search say the project (“Board – shop”, “Search in shop”), and New Workspace (⌘N, the toolbar's +) creates there.

### Board (⌘2)

Every project's workspaces as cards, each column headed by the project's counts (“2 wait · 1 working · 1 dev server”). Rows and cards name a stop other than Ask (“Edits · 40s”). Narrowed to a project, the Board is that project's column opened up into Waiting, Working and Done, with the same cards and “+ New Workspace in …”.

A failed setup or start waits, a setup that runs works, a crash waits, a handed-off agent works, a turn that ended without a question is done. The arrow keys move between cards, ↩ opens one.

### Git (⌘3) and Activity (⌘4)

Its workspaces' repos with branch, ahead, behind, pull request and overlaps, under a head with the project's name and a **Fetch** button; and a lane per workspace over the last hour, four hours or today (the range sits in the toolbar). Typing a search there shows the Board.

Fetch brings the project's remote-tracking refs up to date (`git fetch origin`) and nothing else: it never pulls, merges, rebases or prunes, so it asks nothing. The button is there while the project has an origin; while it runs it reads “Fetching…” and the result line says “fetching shop…”, then “fetched web, api”, or what failed. Workspace › Fetch (no shortcut; ⌃⌘P is Read Plan) does the same for every project in view (on All Projects, every project with an origin) and is off when none has one or while a fetch runs.

With a forge token the daemon also asks the forge whether a fetch is worth it, and says so in words, never in a colour: “origin/main moved · 3 new commits” in dim before the Fetch button (each base once, one line per base when several moved, right-aligned; the Behind origin counts stay plain, as of the last fetch), and the state “branch moved · 2 new” in a row whose pull request's branch has commits the local branch lacks (it ranks with behind). The count is what the forge has beyond the last fetch: “1 new commit”, “99+” from 100, and until the daemon has read it the words stand alone (“origin/main moved”, “branch moved”); the count never breaks inside itself, a narrow row wraps before the “·”. Without a token there are no hints, and Fetch still works. After a fetch the counts are exact and the hints are gone. The foot names each forge account with when it last answered, “forge github.com as octo-dev, checked 40s ago” (an account that has not answered shows no time; the foot's “git checked” is the daemon's own read of the repos).

### Git across every project (⌘3 on All Projects)

The same table for every project at once, a section per project headed by its name, its facts (“4 workspaces · 2 overlap · 1 landed”) and its own Fetch button with the hint before it, each project's overlaps below the table and the forges in the foot with the projects they serve. A click on a section's name narrows to that project; ↑↓ move over every section's rows, ↩ or a double click opens a row's diff. Projects without a workspace with a branch are named on the foot's last line.

### Activity across every project (⌘4 on All Projects)

The same lanes grouped by project, each under the project's name with its workspaces, turns and commits, on one time axis; workspaces where nothing happened in the range are left out, and so are projects, which one line at the end names (“notes: nothing in the last 4 hours”). A click on a project's name narrows to it.

### Switching workspaces

A click on another workspace selects it at once; until its transcript has loaded, the previous one stays on screen, dimmed, with a small spinner beside the title. The menu bar has one Workspace menu for the agent's and the workspace's commands.

## Creating a workspace

⌘N (the toolbar's +, a Board column's +, a project's menu in the tree) puts the composer of a new workspace where the transcript was. Its head names the project, the place (⌥⌘P opens it: a new branch from a base; an existing branch, where one checked out in another workspace offers Go There instead and the folder's own branch makes it direct; or directly in the project folder; for a new branch the menu ends in the Branch field: empty, the prompt names the branch (shown dim) and the folder; type a name and it is yours, lower-case with `-` for spaces; a name an active workspace holds offers the next free one and Create waits; a name whose branch is left over from an archived workspace continues that branch) and the agent: its menu picks the harness (with its billing), the model and the effort of the first run (Default: the project's for its own harness, else the agent's own; Create sends only what you picked), and the status line names them; above it the dry run says what will be made.

**In several projects.** The project chip in the head is a pop-over of checkmarks that stays open while you tick: the projects in no group first, then a section per sidebar group with “Whole group: sites” at its head. One prompt then starts a workspace in each. The chip reads the project, “shop, blog”, “3 projects” or “sites (3)”, the heading “New workspace in 3 projects”, and the send button “Start in 3 Projects”. The place is fixed to “new branch from each default branch” (Existing branch… and Direct read “one project only”) and keeps one field, the shared Branch name; the agent chip reads “each project's agent” until you pick one, which then applies to all. The dry run's line under the heading says “ready in all 3”. ↩ never starts at once: it opens a list with the Branch name and one row per project (agent · model · stop · API key $, and “ready · new branch from main”, “name taken by an active workspace – next free: round-shipping-2 · skipped unless the name changes” or “repo without commits – skipped”). Conflicts stay unticked and out; nothing is renamed for you, and typing another Branch name runs the dry run again for all. Start makes the workspaces of the ticked, ready projects one after the other; the sheet stays as the result (a green dot with the branch, or a red dot with the daemon's words per project) until Done, and the result line names who stayed. A prompt with an attachment goes to one project only.

No name is needed: ↩ (or ⌘↩) creates the workspace with the prompt, names it from the prompt's first words (or the Branch field's name) and starts the agent once setup is ready. ⇧↩ adds a line, ⇧⇥ and ⌥⇧⇥ turn the new agent's mode, Esc leaves.

No prompt is needed either: ↩ with nothing typed creates the workspace at once and opens it, with a word for its folder and branch (`sulky/linden`) and no agent yet, so nothing is spent. There you can drop files, paste images, `@` its own files and use Files and terminals; your first message starts the agent with them and renames the branch from its words (`sulky/round-shipping`), unless you typed a name in the Branch field. Files dropped on the window while you create join the new workspace's prompt. In several projects a prompt is still needed.

- The keys of the workspace it hides do not reach that workspace meanwhile.
- The draft stays until you choose something yourself (a click or ↩ on a row, the palette, a notification, ⌘N in another project; not ↑↓ in the sidebar or `n`), and words left in it come back with the next ⌘N.
- Go There takes what you typed into that workspace's composer, unsent (files that wait to upload are dropped with the draft).
- A held start that fails (an unknown harness, a missing key) shows as “Agent did not start” with Retry, which starts the agent with the kept prompt.
- Start warnings, such as a model the account cannot use, show in the transcript at the start of their run, with a yellow dot, including after a restart or reclaim.

## Writing to the agent

There is no separate start: a prompt to an idle workspace starts its agent again, and after a crash it brings the agent back with its conversation (reclaimed, then the prompt). Only a handed-off workspace needs Reclaim (⇧⌘R) first; Hand Off (⇧⌘H) asks first and waits while an approval is open. Until the agent runs, the composer's status line holds what it starts with, at the places they keep once it runs: mode, model and effort on the left (the project's, until you pick others), the harness and how it bills on the right; an API-key harness says under the composer where the money goes.

### Sending

While a turn runs, ↩ queues the message and the daemon sends it when the turn ends; ⌘↩ interrupts the turn and sends at once; Esc interrupts. While the agent is rate limited, ↩ holds the message until the limit resets (Send Now Anyway sends at once; messages already held for the reset go first, in their order, each after the turn before); a stalled agent offers Nudge… (p) and Cancel Turn (c). While the agent is stalled, ↩ does not queue: a turn that has gone quiet may never end, so ↩ stops it and sends at once, as ⌘↩ does (the field reads “Tell the agent what to do instead…”, the button Stop and Send). Nudge… only puts the cursor there. When the agent sends anything again, the stall ends and ↩ queues as before.

### Context and Compact

The ring and numbers in the composer's status line show how full the agent's context is after each turn (yellow from 75 %, red from 90 %); a click or ⌃⌘K opens the details above the composer. Compact, beside it, sends the agent's own `/compact` between turns (Workspace › Compact Context does the same); while a turn runs it waits.

### Queued prompts

Queued prompts show as a list above the composer: drag to reorder, ⌫ or ✕ removes one, ↑ on an empty field edits the last in place. Long queues scroll within their own list so the transcript and composer keep their room. A prompt the planner sent while the turn ran says whose it is (“from Plan the checkout rework”).

### References

`/` lists the agent's commands (↑↓ picks one, ↩ runs it, ⇥ completes it). `@`, anywhere, lists the workspace's files as the daemon ranks them (changed and read by the agent first, a changed one with its lines, “+6 −4”), its terminals and the lines selected in a file's preview; ↩ inserts a reference that ⌫ removes whole and that goes as a link (lines and terminals as their text), ⌥↩ inserts the file's folder.

### Running a command with !

`!` runs a line in a terminal of its own named after the command (`npm`, or `npm-2` while that one still runs), shown in the terminal drawer. Its chip says how it ended (“exit 1 · 84 lines”, and “· 2 failed” when a test runner's summary names failed tests: go test, jest, vitest, pytest, cargo test, swift test); ⌃B leaves it in the drawer, and its output goes with the next prompt.

### Adding a note with #

`#` asks the agent to add a note to `CLAUDE.md` or `AGENTS.md` (or your own file), so the edit shows in Changes.

### Prompt history

↑ on an empty field walks the workspace's prompts; ⌃R searches the project's prompts (again: every project), this run's with the turn they began (“turn 7 · 14:02”).

### Files and text

⌘V pastes an image, files can be dropped anywhere on a workspace, and each chip says how the file goes to the agent (a link, the image, or its text embedded). With a daemon on another machine nothing goes as a path of this Mac: pictures (TIFF and HEIC become PNG) up to 5 MB and text up to 1 MB go as content, 20 MB in one prompt; every other file, and one that would tip the total, uploads into the workspace's `.sulky/uploads` as soon as it is attached (a thin bar and “2.1 of 8.4 MB” on the chip, × stops it; a folder goes as one `.tar`, “folder · 120 files · 4.3 of 12 MB as .tar”, with a note to unpack it), and the prompt names the uploaded path. A line above the composer sums them (“Uploading 3 files to devbox · 12.8 of 27.6 MB”). ↩ while uploads run holds the message (“Sends when uploads finish”; Esc takes it back) and sends it with the last one. A failed upload (Retry continues where the daemon holds the file) and a refused file keep Send off until you retry or remove them; a file over `[daemon] upload_max` (which the daemon reports, so the app refuses it at the drop and never reads it) or over the quota is refused. × on an uploaded chip, and dropping a draft, delete the file on the host too; a message that was sent keeps its files. In the New Workspace composer the workspace has no folder yet: such a file waits as a chip (“uploads when the workspace is created”), and ↩ creates the workspace without the prompt, uploads into it and starts the agent with the prompt once they are in. If an upload fails, the workspace stays and opens with the prompt and the chips in its own composer, where ↩ goes on. With several projects ticked, files are refused (“Attachments go to one project at a time”). A paste over 12 lines or 1,000 characters becomes a chip and is sent in full. ⌥⌘E edits the draft as a Markdown file in the app your Mac opens such files with (not `$EDITOR`, and not the editor of Open in Editor) and takes it back on save; ⇧⌘D dictates on the Mac (no audio leaves it): ⇧⌘D again stops, ↩ stops and sends what you said, Esc discards it; the reply field of the peek panel works the same way.

### Mode

The mode button in the composer's status line, beside model and effort (⇧⌘M opens both), shows the agent's stop on the ring Plan · Ask · Edits · Auto, in ink that grows as sulky asks less: dashed for Plan, a hairline for Ask, filled grey for Edits, filled ink for Auto. The composer's edge follows (dashed, hairline, a firmer line, a bold ink line), and under the composer a line says what the stop means (“Edits · edits in the worktree pass · commands, network and outside paths still ask”, “Ask · every edit, command and network call asks you first”). The line keeps its height when it has nothing to say, so the composer does not move as the mode changes.

While the composer or the transcript has focus, ⇧⇥ moves to the next stop (⌥⇧⇥ back) and shows the ring for a moment. It skips stops the harness cannot do and, in a project that asks, Edits and Auto: the button's menu still offers them and asks first. The menu also lists the harness's other modes and sets the stop new agents start in (as does Settings › Projects › New workspaces start in; New Project offers the stops first).

Before the agent starts – a new project's main workspace, or one whose agent ended – the same button holds the stop the first prompt starts it in: the project's, or “default mode” for the agent's own. ⇧⇥ and ⌥⇧⇥ turn it there too (from “default mode” to Plan first), and the edge and the line follow. With an API-key harness the line says where the money goes instead.

When the agent leaves Plan by itself, that line says so instead until the next prompt; a stop set from another client (`sulky s set --stop`, the TUI) is not the agent's and gets no such line.

### Rewind

Esc Esc (or Workspace › Rewind…) goes back to before an earlier turn, each listed with the files that turn changed (“turn 6 · 1 file”): Conversation Only forks the agent's conversation at that turn, Files Only puts the files back as they were after the turn before (the files as they are now go to a new workspace `<name>-before-rewind`), Both does both; a harness that cannot fork gets a new run with the transcript.

Before turn 1, New Run takes the place of Conversation Only: a fresh run with the same agent, the files as they were before the first prompt.

### Keyboard settings

Settings › Keyboard has Vim keys for the composer and Show Composer Hints, which brings back the hints that fade once each key was used three times.

## Approving and answering

### In the workspace

A card above the composer asks for what needs you, so nothing that asks you to act lives only in the files sidebar: the stale warning (below) and an agent's proposals are cards too. An approval shows as a card above the composer: Allow Once, Always Allow, Deny (`a`, `A`, `x`), Deny with Reason… (with an empty field it asks you to write the reason first; Esc then drops that wait and leaves the turn running); Approve Plan lists its options with what each leads to (`1`–`4`) and has Read Plan (Space); the card never takes focus, so `1`–`4` and Space reach it from anywhere in the main window – the transcript, an agent's message, the sidebar – while no text field has the cursor (in the composer they are text) and single-key shortcuts are on; a focused fold row, subagent tile, file row or button keeps Space for itself; it shows none of the plan itself, which Read Plan, the Plan chip and the plan's row in the transcript name, and its row in the inbox reads “Approve plan · exit plan mode”. An agent's question with choices takes the same place (see [questions with choices](sessions.md#questions-with-choices)): “Choose”, the question and its options as rows with their descriptions (a preview beside them when the agent gives one), checkboxes for a multiple choice, the Other field for an answer of your own or a note, Skip (`x`) and Send Answer (↩); several questions show one at a time under a row of steps, Next until the last. `1`–`9` pick an option (toggle it in a multiple choice) and never send; ↑/↓ move the keyboard row (when no list or transcript uses them) and Space picks it; ⇥ goes into the Other field; these, ↩ and `x` reach the card the way Approve Plan's keys do. Send Answer with nothing ticked in a multiple choice sends an empty list, an answer rather than a skip. Under 560 pt of card width a preview moves under the list. A required question (Codex) keeps Send Answer off until something is picked; OpenCode's card says that Skip ends its turn. The row reads “Choose · <question>” (“Choose · 3 questions · …”), offers only Skip on hover, and its menu has Answer… and Skip Question; the peek carries the card itself for one question without a preview (`1`–`9` pick, ↩ sends, ⌘↩ sends and opens the workspace, `x` skips), and for several questions or a preview names them with Skip and Answer…, which opens the card; on the Board a question of one single choice of up to three options has the options as buttons that answer at once, any other Answer…; a notification reads “choose · <project>” over the question and has the options of such a question as its buttons, otherwise Answer… (opens the card), with Skip in both. Once answered the transcript says “Chose Per order · Where should tax be rounded?” (a note follows the pick in dim: “Per order · “keep invoice.ts””), or Skipped, Withdrawn. A call of an MCP tool reads as the tool, not as a command: sulky's own in its words (“propose pull request “…””), another server's as `server: tool` (“github: create_issue”), with its arguments as `key: value` lines; a suggested rule for it names the tool.

After the third alike approval in a project, the workspace suggests a narrow rule with a preview (Create Rule ⌘↩), never applied on its own.

### Reading a plan

Read Plan opens the plan in a window of its own, one per workspace, beside the workspace (never by itself – a plan arriving only changes the row, the card and the Plan chip). Open it from the Approve Plan card (Read Plan, or Space anywhere in the main window outside a text field), from the header's Plan chip, from the plan's line in the transcript, from Workspace › Read Plan (⌃⌘P), from the inbox row's menu or from the peek.

The window shows the plan as Markdown (its text is yours to select; ⌘C with nothing selected copies the whole plan, as does Copy Plan in the toolbar), who wrote it and when (state, harness and model, the workspace, “turn 7 · written 14:01 · 21 lines”) and, when the harness wrote a file on this Mac (not with a daemon on another machine), Open in `<editor>` (⌘O).

At its foot are the card's options with what each leads to (`1`–`4`, ↩ for the first, the options that turn approvals off confirm in a project that asks) and Send Back with Reason… (`x`, ⌥⌘⌫): the foot becomes a field, and Send Back rejects with Keep Planning and sends your words as the next prompt.

Codex offers Implement plan and Keep planning. Once decided the foot is one line – “approved · Exit Plan, Keep Asking · 14:02”, “sent back · Keep Planning · 14:02” with your words – and the plan stays readable until a newer plan replaces it; a newer plan while the window is open shows a bar (“A newer plan replaced this one at 14:20 · Show Newer Plan”) and never swaps by itself.

Antigravity asks nothing: the foot says it waits for your reply and Reply… (`p`, ⌘R) puts the cursor in the workspace's composer in the main window. Esc and ⌘W close the window and decide nothing. OpenCode sends no plan, so it has nothing to read.

A plan with three or more headings gets the same rail at the window's trailing edge, in a window at least 720 pt wide: one tick per heading, the panel lists them, a click goes there.

### On the cards

On the Board, narrowed or not, a card answers in place. The selected card shows an approval's command in full with Snooze, Deny (`x`) and Allow (`a`, Allow Once), Always Allow in its menu and on `A`; a hovered card offers nothing to click for an approval. On a question, a finished turn or a rate limit, the selected or hovered card has a one-line Reply… field (`p` focuses it, letters typed there never run single keys, a reply to a rate-limited card is held until the reset) and Snooze (`z`).

### Triage

Space peeks at an ask without leaving the list; `z` snoozes a row until a limit resets, checks finish or another agent is done; `e` acknowledges it; ⌃1–⌃4 split the inbox into All, Approve, Ask and Review when several kinds wait (a segmented control, each split with its count; where the sidebar is too narrow, a pop-up). ⌘K opens a command palette over actions, workspaces and transcripts.

When a planner has started workspaces and two or more of them wait for you (a question, an approval, an error, a rate limit, a failed setup, a stalled turn), Needs you shows one row for them instead of one each: the planner's title, then the dot of the most urgent one and what waits by state (“● 2 approval · 2 wait”), drawn like a project row, folded by default. Hover it or use VoiceOver for “4 started workspaces need you”. ← → or ↩ (Space with single-key shortcuts on) fold and unfold it; open, the started workspaces stand one level in, each row as it is elsewhere. ↑↓ skip a folded group's children, `n` still reaches every one of them and unfolds its group, ← on a child folds the group and selects its row. A group row has no actions of its own: approve, answer, snooze and acknowledge act on a child, and its menu is only Open Planner. The fold is remembered per planner while the app runs. A finished turn, a proposed pull request or workspace never joins a group, and with the splits on each split groups for itself, so a planner can have a group in Approve and another in Ask. The counts (the section's, the Dock badge, the menu bar) still count every child.

### From anywhere

Each notification has three lines: the workspace by its title, then what happened and in which project (“approval · shop”, “waiting · shop”, “pull request proposed · shop”), then only what it is about (the command, the agent's last line, the error). While the app runs it posts the notifications itself, with Allow Once, Deny and Reply right in them, and on the hour (or when you come back) a summary of what finished without you. While it is closed, the daemon still posts them as sulky, in the same three lines, without buttons; a click opens the app on the workspace. ⌃⌥⌘N selects the next waiting item from any app (Settings › Keyboard changes or turns off that hotkey; with the panel up it focuses the panel).

A menu bar item, a small tile of the app icon, shows how many things wait; its cursor's five dots fill, one per full 20 %, with the binding window of the tightest account: the one at its limit, else the one that runs out first at this pace, else the highest share, whether a 5-hour window, a week or a model group's week; VoiceOver names the account and the window.

Its menu lists the plan windows once per account, an account's model groups in the order its harness reports them under their own heads, and answers approvals too.

## Reviewing changes

### The files sidebar (⌥⌘I)

The files sidebar (⌥⌘I) is the window's right column, 300 pt wide (260–420) and as tall as the workspace. A row in it opens as a tab beside Chat in the middle: a click shows a preview tab (its name in italics) that the next click replaces, a double click keeps it, ↩ opens the focused row; Esc goes back to Chat and ⌘W closes the tab in front.

The tab row exists only while a file is open, and the composer and its cards never move. Four lenses (⌥⌘1–4, `1`–`4` while the tree has focus), remembered per workspace; ⇧⌘E focuses the tree:

#### Changes lens

Git per repo. Its head shows the branch with commits ahead and behind, how far `origin/<base>` moved, the pull request (state, checks, link), and Commit…, Push, Fetch, Open in `<editor>` (Archive… and Fetch once the branch landed). Fetch brings the project's remote-tracking refs up to date, as the Git view's Fetch does, so the ahead, behind and origin counts above it are fresh; it is there while the workspace's repos have an origin and dimmed while the project fetches. Below it: **Not committed** (the files that differ from the last commit: git's letter, +/− against the base, an eye when the agent read the file, a green dot while an edit of it is under way (only that one: a finished edit has none), deleted files struck through).

A repo without changes is one line. Below the lens, behind a split you can drag, is **History** (see below). The files sidebar's foot, in every lens of a git workspace, says “vs main · 6 files +36 −7” with ⌘D at its end (Open in Its Own Window, the Diff window); until the workspace's changes have been read once, the foot and the Changes lens give no count, so 0 always means none; it sits on one line with the terminal strip and the sidebar's daemon line.

A file's patch has a chip per hunk naming the turn that wrote it: the shown run's by its number (“turn 3”), an earlier run's as “turn 2 · earlier run” (turns count per run); a click on a chip shows the turn, in the transcript or, for an earlier run, in a sheet at its prompt.

A workspace without git has no Changes lens and shows All; a workspace with changes opens on Changes, one without on All.

#### Agent lens

What the agent has in its head, newest first by turn: Now (the file it is editing right now with a green dot, then what the running turn edited and read so far), then each ended turn (its head says how long it took, “Turn 3 · 1m 40s”; nothing for a turn recorded without its start, and none for the running turn) with what it edited (pencil, +/−) and read (eye), then each subagent's files under its task, marked the same way (what it edits now, edited, read, changed since).

A file the agent touched itself stays in its turns even when a subagent read it too; for subagents of sessions recorded before sulky said whose call a read was, their files are listed as read under them only. A file that changed after the agent read it shows “changed since”. The filter (⌥⌘F) shows everyone, the agent only or one subagent, and can keep only the files changed since they were read; a subagent's focus view opens the lens filtered to it. The lens's segment counts its files.

#### All lens

Every file in a tree (without git, the folder as the daemon lists it); Space is Quick Look. Its field filters the tree by file name; the hint under it leads to ⇧⌘F, which searches names and contents. Below the tree, behind a split like History's, is the file's **Timeline** (see below).

#### Search lens (⇧⌘F, also with the sidebar closed)

Searches every repo's files (case, regex, changed only; ignored files are skipped). While you type, File names lists up to five files whose name matches, ranked like ⌘P (changed and read first; not with regex); In contents follows. The hits are grouped by file with their line, the match underlined; ↑↓ move through names and hits, ←→ fold a file, ↩ or a click opens the hit in a preview tab at its line, ⌥↩ adds the line to the prompt.

The lens and the list stay while you look, and ⌃⌘G and ⌃⇧⌘G go to the next and previous hit from anywhere in the workspace; the tab then says “hit 3 of 7”. With nothing typed it lists the last eight searches you ran in this workspace: ↩ runs one again, ⌫ or its × removes it, Clear removes them all; the search stays with its workspace until the app quits.

A pattern that does not compile shows git's reason; when the daemon cuts the hits off at 200, In contents says “first 200 · refine the search”; the lens's segment counts the hits. Where the column is too narrow for four segments, the lenses are a pop-up.

### History under Changes

History under the Changes lens shows one repo's commits as a graph; with several repos a pop-up picks the repo. Its head names the branch with its upstream (“origin ↑1 ↓0”, or no upstream), how far it is from the base, and which workspaces landed what the base gained (“↑3 ↓1 vs main · landed by Coupon endpoint”); a detached HEAD, an empty repo and a shallow clone say so instead of failing.

Branch | Branch + base | All picks the scope: the branch's own commits, the base's too (the ones the base gained since are hollow, with a merge-base row between), or every local branch. Each row has its lane, subject, age, ref chips (HEAD with the pull request, the upstream, the base, tags) and a badge for the session that made it (“Round tax per order · Claude”); a click on the badge jumps to that turn. Resting the pointer on a commit for half a second opens a card beside the sidebar: who made it and when, its whole message (without the trailers), the files it changed with their +/− (up to eight), and links to copy the hash, open it on GitHub and jump to the turn. Moving to another commit swaps the card; you can move into it to use the links; Esc, scrolling or leaving it closes it.

Only commits with sulky's trailers have a badge (the agent's own commits, where the project keeps [`commit_trailer`](../reference/configuration.md#projectid) on); anything else shows its author. A click or ↩ opens a commit into its files (→ ← too), and a file of it opens its patch in that commit as a tab; the working tree's row on top goes to the uncommitted files.

A commit's menu: Compare with Base and Compare with Upstream (the Diff window on the commit against the merge-base or the upstream), Copy Hash (⌘C), Open on GitHub (GitLab, Forgejo, or Remote), Jump to Turn (⌘T; dimmed while that turn still runs). “Load 50 more” pages on. History follows commits, checkouts, fetches and pushes while it shows, and reloads when a turn ends.

While the forge says the remote has more, a dim row under the head says “origin/main moved · 3 new commits” and/or “origin/<branch> has 2 new commits” (without a count, “has new commits”) with one Fetch button for both (it fetches that repo); a fetch makes “origin ↑1 ↓2” exact and the row goes. Folded, the summary ends “· moved” (no count) and has no button. The Push sheet shows the same fact for a branch about to be pushed, “origin/<branch> has 2 new commits – fetch first” with Fetch, and after the fetch how far behind it is; Push stays on, since a hint can be stale and a rejected push says so.

### The Timeline under All

The Timeline under the All lens shows the history of the file in front, else of the file selected in the tree: “Uncommitted” on top while the file differs from the last commit, “Edited in turn 4” for each turn that edited it (with its session's badge; “Edited in the running turn” while it runs), and each commit that changed it with its hash and, where it moved the file, “was src/tax.ts”; hovering a commit opens the same card as in History, with this file listed first.

Diff with Previous (↩ or a double click) opens the entry's change as a tab: the uncommitted patch, the whole commit scrolled to the file, or the turn's patch of the file (as a tab, since the Diff window shows only the current run; not while the turn runs). Jump to Turn (⌘T), Copy Hash (⌘C on a commit) and “Load 50 more” work as in History.

Edits a turn made appear as it makes them. A daemon too old for it says “The Timeline needs a newer daemon.”

### Splits

Where each split stands and whether History or the Timeline is folded to its head are kept per window; the disclosure in a section's head folds it, and so does dragging it down to its head.

### The eye

The eye marks files in the agent’s context, including files the agent only edited. A warning on the eye means the file changed since the agent last saw it.

### Keyboard

Changes and Agent are one keyboard list: ↑↓ move, ↩ or a click opens a preview tab, a double click keeps it, ⌥↩ adds the file to the prompt, Space shows the file in Quick Look (Space again closes it; with a daemon on another machine Quick Look, Reveal in Finder and dragging files out are off, since the files are there), Esc returns to Chat. In the tree, folders that hold nothing else but one folder share a row (`src/cart`); a folder offers Show Ignored Folders, Copy Path (⌥⌘C) and Reveal in Finder.

### A stale file

When a file changed after the agent read it, a card above the composer says so, whether the sidebar is open or not, with who changed it and when: “Changed by cart-tax · 5m ago” when a sulky session's edit or shell command left the file as it is now (another workspace on the same folder, the agent itself or one of its subagents), “Changed outside sulky · 5m ago” when sulky cannot tell (a terminal, you, another program).

The Agent lens's stale rows say the same. Tell the Agent asks it to read the file again after its turn, Show What Changed opens the file's patch as a tab, Dismiss hides the card. Nothing is sent without a click.

### Finding a file with ⌘P

⌘P finds a file by name (changed and read first) in the palette's panel, whenever a workspace is open; ↩ opens it. A file's preview shows line numbers with a bar for the lines this run's turns wrote (“turn 7”) and says which version of the file the agent has seen. Code there and in every patch is shaded without color (keywords a little heavier, strings dimmer, comments dim and in italics), since color stays for what changed; ⌥↩ puts the selected lines (or the file, or a search hit) into the composer as a reference.

### The Diff window (⌘D)

The Diff window (⌘D) lists the turns above the files and compares by Last turn, All turns (the agent's current run), Branch or Uncommitted (1–4). Each hunk names the turn that wrote it, a click on that chip shows the prompt, and `t` jumps to the turn in the transcript (⌥⌘↑ and ⌥⌘↓ step through turns, ↑ and ↓ too while the turn list has focus).

Comments on lines (⌥↩) go to the agent as one prompt (⌘↩); a focused comment takes ↩ to edit it and ⌫ to delete it after asking. Unified | Split (⌥⌘U, ⌥⌘S) is remembered for every Diff window; Split needs 900 pt of diff, below that the window shows Unified and the Split segment says why, and Split returns once the window is wide enough.

Inside a removed line and the added line beside it the words that changed are marked deeper. The view menu beside Unified | Split (also View › Diff) holds Wrap Lines (⌥⌘L, `w` in the window; on by default; when off, the code scrolls sideways as one block while numbers, signs and hunk heads stay; Split always wraps), Hide Whitespace (⌃⌘W: the patch leaves out lines that differ only in spaces and the file list and the header count without them, the summary ends “· whitespace hidden” and a file that changed only in whitespace keeps its row, shows no counts and says so, with Show Whitespace), More Context (⌥⌘X, `e`: the file shown again with 23, then 63 lines around each change, then whole; rows above and between hunks name the unchanged lines and offer it too) and Default Context (back to 3 lines, as another file or scope does).

Wrap Lines and Hide Whitespace are remembered with the layout; selection and comments stay on their lines through every change, and a comment on a line that drops out says “line changed since”. Its commands are under View › Diff.

### Search (⌘F)

Search (⌘F) finds words in every transcript, also of earlier runs and archived workspaces.

## Commit and pull request

### Commit (⇧⌘C)

Commit (⇧⌘C, or Commit… in Changes) works in every workspace with git, the project folder's too. The sheet shows the files and, in the message it will write, the `Assisted-by:` lines; its switch Note agents in commits starts at the project's setting (`commit_trailer`) and decides for this commit only. If the lines change before the commit (an agent worked meanwhile), the sheet shows them again first, as with changed files.

### Push (⇧⌘P)

Push (⇧⌘P, or Push in Changes) pushes and opens pull requests; the PR chip then shows the pull request's state, the repo's head in Changes its checks and whether it can be merged. Wherever a repo is on GitLab the app says merge request and `!12`, also before its first one exists, and it shows a pull request's checks only while it is open or a draft.

### An agent's proposal

An agent's proposal (sulky's [tools for agents](workspaces.md#sulkys-tools-for-agents)) shows under Review as “Pull request proposed” and as a card above the composer with its title, the description's first line (Description opens all of it), Open Pull Request and Decline… (an optional reason goes to the agent after its turn); selecting the row does not decline it, and its menu says Decline Proposal where others say Acknowledge. When origin refuses the push (the branch was rebased, amended or pushed to by someone else), the card says why in red and offers **Send to Agent** (`b`, also in the row's menu, Peek and `z`'s menu), which queues a prompt to the proposing agent: pull, check, propose again. The row then reads “Push rejected”, then “Sent to the agent”; it stays under Review and is not counted in Needs you. Open Pull Request stays the retry, and sulky never force-pushes. If the agent's session has ended, the result line says so; pull in the terminal, then open the pull request again.

Opening pushes and asks the forge, which takes a few seconds. Meanwhile the card's button reads “Opening…” and the result line “opening the pull request in checkout-v2…”; Open and Decline are dimmed everywhere they appear (the card, the row's hover buttons and menu, z's Decline Proposal, the peek), and so is the Push sheet's Push and Open PR for that workspace. The Push sheet's own button reads “Pushing…” while it runs, and its line “pushing checkout-v2…”. If opening fails, the result line keeps the reason and the card is back as it was, ready to try again.

### A proposed workspace

A proposed workspace ([agents that start workspaces](workspaces.md#agents-that-start-workspaces)) shows under Review as “Workspace proposed · `<name>` · `<agent>` · `<model>` · `<stop>`” (the stop only when it is not Ask; never in Needs you, the Dock badge or the menu bar's count) and as a card above the planner's composer, one proposal at a time (“1 of 3”): the name with “new branch from <the planner's branch>”, the agent and the model as pop-ups (API key $ where the harness bills per key; “proposed: …” once you changed anything), the mode the agent chose to start in, the prompt (Show Whole Prompt for all of it), Decline… and Start Workspace.

The Mode row is a pop-up with the mode button's look (the stop's word and ink step, without ⇧⇥) and the stop's one-line meaning beside it: “default mode” (the project's own), Plan, Ask, Edits or Auto, never the agent's own modes. In a project that asks before tools run Edits and Auto read “– asks first” and cannot be chosen, and the daemon refuses them if the project began to ask after the agent proposed (the result line says so and the card stays). With `agent_workspaces = "start"`, an agent's Edits or Auto above the project's own stop does not start by itself; the card then says “waits for you: Auto asks less than this project's Ask”. A stop the agent chose cannot be cleared to “default mode”, only replaced; changing the agent keeps the stop.

Start tells the planner after its turn; Decline… takes an optional reason the agent gets the same way. The row's menu has Open `<planner>`, Start Workspace, Start With Another Agent… (the card with its agent pop-up focused), Peek, Snooze… and Decline Proposal…; Acknowledge (`e`) and `z` then `e` open Decline… instead of dropping it, and the peek shows the prompt with Decline and Start.

**Start All.** While the planner has two or more open proposals, the card gets **Start All 3…** beside Start Workspace and the row's menu **Start All 3 Proposals…** (never across planners; a single proposal has neither). It opens a sheet that lists every proposal of that planner before anything starts: a checkbox, the name, agent · model, the stop when it is not Ask and “API key $” for a harness billed per key. A row that cannot start stays unticked with its reason: the harness is not installed, the project asks first (`approvals = "ask"`) and the agent asked for Edits or Auto, or the planner was archived. Edits and Auto above the project's own stop do start from here: ticking is your say, as Start Workspace is. The button counts the ticked rows (“Start 2 Workspaces”). Agent, model and mode are changed on the card, not in the sheet. Start runs them one after the other through the card's own path (`workspace.accept_proposals`); one that fails does not stop the others, and stays in the inbox as its own card. The sheet stays as the result (a dot per row with its branch or the daemon's words, “Started 2 of 3 Workspaces”) until Done, and the planner hears about the started ones in one notice after its turn.

A proposal whose planner's workspace was archived stays in Review dimmed, “decline only: the workspace that proposed it was archived”: Start, Start With Another Agent… and the card's pop-ups are disabled with that reason as their help, and Decline (no reason, since no agent is left to hear it) drops it at once. A new proposal also posts a notification under the planner's workspace (“workspace proposed · shop” over “tax-tests”, “pull request proposed · shop” over its title), in the app's language.

### A prompt from the agent

In a workspace an agent started, the prompts that agent sent (the first one and each follow-up) are a quiet block “Prompt from the agent in `<title>` · 14:02”, not your own bubble, also while it arrives.

## Finishing and cleaning up

### Landed workspaces

A Done card whose branches all landed with nothing left, after commits of their own or a merged pull request, says “landed – clean up? Archive…”, which opens Archive with Delete branch checked; a fresh workspace never does. Git, the Board (narrowed or not) and the sidebar use the same rule for “landed” (`own_commits` in `workspace.list` with `landed`); Changes' “landed” line and Archive's Delete branch only say whether deleting the branch loses a commit.

### Archive (⌘⌫)

Archive (⌘⌫ while a workspace has focus, also on its row in the sidebar's tree; the row's menu has Open, Rename… and Archive…) checks first, with the daemon's dry run. It stops the workspace's agent and terminals: an agent that waits for you reads “agent waits for you – stops when you archive”, one in the middle of a turn gets a yellow dot and breaks off there.

An open approval or an agent handed off to your terminal turns Archive off until you answer or reclaim it. A branch sulky did not create is never deleted. Once archived, the project's row takes the selection.

### Quick archive and Undo

A worktree workspace that passes every check goes without the sheet: ⌘⌫ on its row archives it at once, and so does the Archive button that takes the place of “landed” while the pointer is over a landed row. The app runs the same dry run as the sheet (an agent that only waits is stopped, no uncommitted changes, nothing refused) and acts only when every line is green. Commits that have not landed do not stop it: the workspace goes and its branch stays. The selection moves to the next row, so ⌘⌫ ⌘⌫ clears a run of landed work. Anything else (an agent in the middle of a turn, uncommitted changes, an open approval, a hand-off, repos on different branch names, the folder or a direct workspace) opens the sheet as before. The menu's Archive… always opens the sheet.

A note above the sidebar's foot says “Archived Coupon endpoint” and offers Undo, which restores the workspace with its branch at the head it was archived with (Restore, not a resume: the old run stays in the history and the next prompt starts a fresh one; the button's tooltip says “Restores it with its branch”). The note goes after 10 seconds, when the next archive replaces it, or when Undo ran; VoiceOver announces it. If the name is taken since, Undo shows the daemon's words with a red dot and the note stays until the next archive; the row remains under Archived, where Restore… can rename it. Undo has no shortcut.

With landed workspaces in a project, a line “2 landed · Archive 2” stands above its Archived group. It archives them all with one Undo when each passes the checks, else it opens Archive 2 Workspaces… with them selected.

### Clean up

Settings › Projects › Clean up (`archive_landed`) lets the daemon archive landed work by itself: Never (the default), Right away, After 1 day or After 7 days; a custom age set in config.toml (`36h`) shows as it is. It takes only a worktree workspace whose branches all landed, with no uncommitted changes, no running terminal and nothing happening for that long. An agent that only waits for its next prompt is stopped; one in the middle of a turn, waiting for an approval or handed off keeps the workspace. Its branch is deleted under the same rule as the sheet's Delete branch, Restore brings it back and nothing is purged. The archived row's tooltip and the history's head say “archived automatically”.

### Main and direct workspaces

Main archives too, and so does a direct workspace: the sheet names the folders, which stay as they are (nothing in them is discarded), with no Force and no Delete branch. For main the item reads Clear Folder Conversation… (the project's menu, only while main has a conversation, and the row of Your folder), and the sheet asks “Clear the folder conversation?” with the button Clear Conversation: it stops the folder's agent and terminals and moves the conversation to Archived. A fresh, empty main takes its place and the selection, and its row leaves the tree until the next prompt in the folder; the archived main restores as a direct workspace under another name.

### Several at once

⌘-click adds a workspace row to the sidebar's selection or takes it out, ⇧-click selects the range from the last click, across projects. The middle then says “3 workspaces selected” with their titles and Archive 3 Workspaces… (⌘⌫, also in the rows' menu). Its sheet shows each workspace's checks, one Delete branch checkbox for the branches that landed and one Force that names whose changes it discards; the button counts the workspaces that go, and the ones refused stay selected (“archived 2 workspaces – Tax on discounted items stays”). Archived rows join the selection the same way. With archived rows selected, the rows' menu and the middle offer Purge 3 Histories… (the middle then says “3 archived workspaces selected”); with live rows too, Archive 2 Workspaces… (⌘⌫) stands above it, each counting only its own rows and neither touching the other's (the middle names the archived ones with “(archived)”). Esc or a plain click ends the selection.

### Prune…

Workspace › Prune… shows the report before it archives anything; a workspace it keeps says why (agent working, an approval waits, uncommitted changes, commits not merged in a repo). “Older than” offers 1, 7, 14, 30 and 90 days. “Stop agents that wait for you” (on by default) archives a landed workspace whose agent only waits, stopping it; an agent in the middle of a turn keeps its workspace. Prune… follows the project in view: on All Projects it takes every project, with a project narrowed only that one, and the title says so (“Prune Workspaces in shop”). Prune archives only the workspaces the report shows as going: one that could go only since the report was made (an agent that started waiting, a row shown as kept) stays, and its agent keeps running; one of the shown that no longer qualifies is still kept. Prune archives; Restore undoes it, and it never purges.

Under the report, “Also purge histories archived more than [30 days] ago” is off until you turn it on. It has its own age (1, 7, 14, 30 or 90 days) and its own count, and turned on it lists every archive it would purge: the day it was archived, its runs and each branch's status (a long list scrolls in place). A purge removes the archives' conversations, turn history and snapshots for good; their branches and commits stay. The list is made when the report is, and the app purges exactly the archives listed, one after the other: an archive made later, by this very prune too, is newer than the cutoff and stays. With no archive that old the section says so and the sheet behaves as with the section off.

With the section off, ↩ prunes. With it on, Close is the default button and the main button reads Prune and Purge… (Purge N Histories… when nothing is left to prune); it asks once, with a line for each step and Cancel the default, and has no shortcut. Prune runs first, then the purges. The result line counts both (“pruned: 4 archived · purged history for 3 archives”) and names an archive that failed, which stays archived. Offline both buttons are off; a daemon older than the app puts its refusal under the checkbox and prune still works. Archives can also be purged by hand (see Several at once above) or with `sulky ws purge --archived-before <age>`.

### Archived workspaces

Archived workspaces stay readable. Under each project's workspaces in the tree, “Archived · 7” folds them away (folded at first, remembered per project; “20+” while more are left); open, it lists them newest first, dimmed, with the day each was archived (“3 Dec”), 20 at a time with “Show 20 more”. A row's menu has Open History, Restore… and Copy Reference (⌥⌘C, the workspace's id, as `sulky ws sessions <id>` takes it).

Search hits in an archived workspace (Open History in the peek) and an archived workspace's lane in Activity open the same history.

### The history

The history of an archived workspace takes the middle, read only, with no composer: its title and project with Restore…, “archived 3 Dec”, the branch (“kept · ↑4”, “deleted” or “unknown” if Git could not check it), the pull request and its runs (“2 runs · OpenCode, Claude Code”). The transcript shows every run from the first, paged as you scroll up, each earlier run under the divider of the run after it, and ends with “archived 3 Dec 18:40 · worktree removed · branch kept”.

The files sidebar shows its changes: the branch, each run's turns that changed files (“turns 4 and 5 changed no files”), a click opening that turn's diff in the Diff window (only Turn and Run there: the worktree is gone), and the branch's commits while the branch is kept; its foot sums the newest turn that changed files (“turn 7 · 2 files +36 −3”) with ⌘D at its end, the newest run in the Diff window. Nothing in the history acts on another workspace: none is selected meanwhile.

### Restore…

Restore… (Workspace › Restore…, no shortcut; the history's header and an archived row's menu) puts the branch back as a new workspace with a fresh agent. The sheet shows the daemon's dry run per repo: “continues sulky/tax-export” with its commits where the branch was kept (from the remote when only the remote kept it), “branch deleted: new sulky/spike-x from main” where it was deleted.

The name is the old one; a name another workspace has is refused with the next free one to take (“Use tax-export-2”), and a branch checked out in another workspace refuses the restore with that reason. Place (New branch, Existing branch, Direct) and Branch choose where it works, as in `sulky ws restore --place --branch`: Direct works in the project folder as it is (“works in the project folder; the work stays on sulky/tax-export”), a branch named is continued where it holds the archived work and else made at the archived commit (“new tax-redo at the archived commit”); one that holds other work offers a free name (“Use tax-redo-2”).

An optional prompt starts the agent at once, else the workspace waits for your first. The new workspace is selected; its first run sits under “restored from archive · archived 3 Dec”, and the archived runs load above it as you scroll up.

### Purge History…

Purge History… in the archived row’s menu and the history header opens a confirmation sheet. Confirming deletes the archive’s conversations, turn history and snapshots. Its branches and their commits stay.

Several archives purge at once: select them (⌘-click, ⇧-click) and choose Purge 3 Histories… in a row's menu or in the middle. The sheet names each archive with the day it was archived, its runs and each branch's status, and says what goes; Cancel is the default button (↩ and esc cancel), the purge has no shortcut, and both are off while the daemon is offline. The archives are purged one after the other, not all or nothing: the result line counts what went (“purged history for 3 archived workspaces”), and an archive that failed is named and stays selected (“purged 2 histories – Try a faster cart failed, stays selected”).

## Terminals

### The strip

The strip under the composer always lists the workspace's terminals as tabs (run, shell, setup, then the `!` runs and other shells), each with a dot: green while it runs, red after a non-zero exit, a ring when it ended. A click opens the drawer on a tab; a double-click renames it in place (↩ keeps, Esc drops; the daemon keeps the name across restarts, an empty one gives the terminal its name back).

`+` opens another shell (`shell`, `shell-2` …), ⌥+ asks for a command to run in a new terminal named after it; Close in an ended tab's menu removes it from the strip. By keyboard, ⌃⇥ from the composer (⇥ from the transcript) moves into the strip: ← → move between its tabs, ↩ opens the drawer on one, `e` renames it, `x` or ⌘W closes it (a running one only after you confirm, which stops it).

View › Rename Terminal… and Close Terminal act on the focused tab, else the selected one.

### The drawer

The drawer (⌃`) shows the terminal itself, and the strip becomes its tab row. An ended terminal keeps its screen with “exited with code N” and Restart; while the drawer has focus ⌘K clears it and ⌃⇥ switches tabs; after a daemon restart it goes on where its screen ended.

### Open in Terminal

Open in Terminal (⌃⌘T) attaches Terminal.app to the daemon's terminals (`sulky ws term`); `r` or ⌃⌘R starts and stops the dev server (the Run chip has the same). With a daemon on another machine it runs the app's own `sulky` on this Mac against the SSH connection (`SULKY_SOCKET`), as does Help › Open TUI in Terminal; such a terminal loses its daemon when the app quits.

## Usage, notifications and settings

### Usage (⌘5, and the menu bar item's menu)

The sidebar picks the account, the toolbar the range. The sidebar button beside the lights, or ⌃⌘S, hides and shows the sidebar, as in the main window. The sidebar lists “All accounts”, then each account in a fixed order (Claude Code, Codex, Antigravity, then the rest) with its binding share and window (“87% · 7d”) or, for an API key, what it cost in the range; a click or ↑↓ selects one and filters the whole window to it, “All accounts” brings the overview back. The range control in the toolbar (Today | 7 days | 30 days) counts local days from midnight: today, today and the 6 days before, today and the 29 before. “Plan limits · now” shows the plan windows as Claude Code last reported them and as the daemon polls them from Codex (5 hours and a week) and Antigravity (a week per model group, no 5-hour window), whatever the range: a row per account, headed by its name and the age of its reading, then a pace chart per window and model group against even use (“Week · Opus”, “Gemini Models · Week”; Claude names the share only near a limit, below it the windows say “not near the limit”, Codex and Antigravity always name it); a harness that reports none (OpenCode) says so in one line until it ran turns in the range, then it gets a row of its own with what sulky measured: tokens (with the thinking share), the output speed over turns without tool calls (shown from 10 s of generating), the largest context of one turn against the model's window, and the cost as reported – a reported 0 $ is a cost, in ink, and the sidebar then shows the account's tokens instead. The range sections name the range in their heads: where the tokens went by project and by model (with each model's output speed), the busiest workspaces by their share of tokens and their turns, and 30 local days of tokens per day with the range's days framed. Beside each other, “API keys · what was billed” and “Subscriptions · at list price” (≈, not billed) list each project and account for Today, 7 days and 30 days, the range's column on a band.

### Plan alerts

Each once: a limit reached, also a model group's (“Weekly limit for Opus reached”, Resume at Reset sends the waiting agents “continue” when it resets, Show Usage), the limit's reset while agents wait, and at most once a day when the weekly limit would run out early at the current pace. Settings › Notifications switches them, the summary and an always-on-top panel.

### Settings › Projects

Settings › Projects lists the projects with + and − under the list (− removes a project from `config.toml` after asking and stops its running agents; its workspaces stay on disk); its form and New Project set Branching (`branching`), Note agents in commits (`commit_trailer`), Give agents sulky's tools (`sulky_tools`), Agent pull requests: Propose / Open (`agent_prs`), Agent workspaces: Propose / Start / Off (`agent_workspaces`; off without sulky's tools, and Start reads “Start (`<harness>` proposes)” in a project that asks for a harness that runs sulky's tools without asking, `ask_skips_mcp` in `harness.list`) and the stop new workspaces start in (`project.add` takes `stop`, refusing Edits and Auto together with `approvals = "ask"` like `project.update`).

### Max active

Max active, beside Agent workspaces, limits how many workspaces one agent can start at once. The default is 3. Enter 0 for no limit, or clear the field to restore the default.

### Settings › Approvals

Settings › Approvals tests a command against the rules with the mode that follows them (Plan · Ask · Edits · Auto, “mode Auto allows it once”) and marks in the table the rule that matched and the allows a chained command passed; a rule may name one MCP tool (Tool, `sulky.commit`). **Settings › Harnesses › Add Account…** takes a GitLab or Forgejo host and its token; a new host goes into `config.toml`.

A token the daemon takes from its environment or, for GitHub, from the GitHub CLI's login (`gh auth token`) shows “from …” there and cannot be changed in the app.

### Settings › Daemon

Settings › Daemon names the daemon's `config.toml` (Show in Finder for the bundled daemon) and also connects to a daemon on another machine: turn on “Use an external daemon”, enter the host (anything `ssh` accepts) and the remote socket (default `~/.sulky/run/sulky.sock`). The app then keeps an SSH connection of its own, keys or your ssh agent only, and every title bar says “on `<host>`”; what it runs and what the host needs is in [sulky on Linux](linux.md#the-macos-app). The Status row shows ssh's last line while it is not connected, the next try and Reconnect.

- **Host keys.** An unknown host key opens a sheet with ssh's fingerprint, Cancel as its default (compare it with `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` on the host, then Trust and Connect). A changed key is a hard stop: the app does not connect and offers nothing to accept.
- **Keys.** A refused key, a key that needs its passphrase or PIN, or a host that asks for a password stops the tries with a hint (“put the key in your ssh agent, then Reconnect”); a security key shows a panel to touch it.
- **Reconnecting** waits 1, 2, 5, 10, then 30 seconds, and after sleep or a network change checks the connection before it starts a new one. Quitting the app ends the connection; so does a killed app.
- **Files of the host.** Space, the preview's Fetch and Preview, and dragging a file to the Finder fetch it into a read-only copy on this Mac (a panel with its progress after 250 ms; the copies live under `~/Library/Caches/<bundle id>/remote/`, at most 500 MB, and go when the connection ends); Save a Copy… replaces Reveal in Finder. Attachments go as content or as uploads (see [Files and text](#files-and-text)). New Project completes folders from the host as you type and clones from a URL into `[daemon] clone_dir` (default `~/src`), with git's progress and Cancel Clone; the sheet's harness, model, mode and the rest go with the clone in one call, and the daemon checks them before git starts. Open in Editor opens them in an editor here over ssh ([below](#open-in-editor)), and Open in Browser goes through a port forward ([below](#ports-on-another-machine)).
- **Setting up and updating.** Set up <host>… (with no sulky answering on the host) and Update sulky on <host>… (with another API version) download the release for the host's architecture on this Mac, check it against `SHA256SUMS`, copy it to `~/.local/bin/sulky` on the host without sudo and run `sulky install` there through the login shell; if the user's systemd instance lingers off, the last step shows the `sudo loginctl enable-linger` command to run yourself. The app never takes over a daemon on another machine. Settings › Daemon then shows the host's sulky, its service, its key store and a Check of git push per project.
- **Open Log** shows the daemon's log in a window of its own (`system.log`, secrets redacted), following new lines.

### Open in Editor

The label carries the editor's name (“Open in Zed”, ⌘O, in the Workspace menu, the Changes lens, the Diff window, the file tree and the Plan window), and the editor is the one `[editor]` in `config.toml` names or, by default, the first the daemon finds. With none found the menu item reads “Open in Editor” and is disabled, and the buttons and context-menu items are gone; with a daemon on another machine the same.

Settings › Daemon has an Editor row beside PATH: Automatic or a pick of the editors found, “found: /usr/local/bin/code” below it, “not found” beside a configured editor that is not installed, and “No editor found – install one, or check PATH” when there is none. The editor opens at the file and line; a workspace with several repos opens as one window where the editor can.

With a daemon on another machine the editor is one on this Mac that opens the files over ssh (the VS Code family, Grok Build, Windsurf and Zed can; JetBrains IDEs, VSCodium, Sublime Text, Nova, BBEdit and Xcode cannot). The item reads “Open in VS Code on devbox”, and the Editor row of Settings › Daemon becomes “Editor on devbox”: Automatic (the first of those found on this Mac), the editors that open files on devbox, the ones that cannot with their reasons, and Off (`[editor] remote` in `config.toml`). The app asks its bundled `sulky` which editor and command (`sulky editor argv --remote`), the daemon only says what to open (`workspace.open` with `remote`). The terminals and the TUI the app opens for such a daemon know the host (`SULKY_SSH_HOST`), so `o` in the TUI and `sulky ws open` do the same.

### Ports on another machine

With a daemon on another machine `localhost` in a dev server's page is not this Mac. Open in Browser asks the app's ssh connection for forwards of the workspace's whole block of ports (`[daemon] port_block`, from the workspace's port base) on first use, each bound to `127.0.0.1` on a free port of this Mac, and opens the local one. The Run chip's tooltip and the popover's Port row read “10040 → localhost:52011”, the host's port first. The forwards last as long as the connection: they end with it and are made again on the next use after a reconnect. A link to `http://localhost:<port>` in the transcript uses the same forward without asking when the port is in the block; another port asks once per port and connection in a sheet (“Forward port 5173 from devbox?”), and nothing else on the host becomes reachable.

### Hand Off on another machine

The resume command of a handed-off session runs on the host, so the card shows `ssh -t <host> …` with the resume command inside `bash -lc` (a login shell, which has `claude` or `codex` on its PATH), to run from a terminal on this Mac, and Copy copies that line.

The sidebar's rows follow System Settings › Appearance › Sidebar icon size, as Finder's and Mail's do: Small makes them compact (one-line rows 24 instead of 28 pt, two-line rows 38 instead of 44).

### First start

The first start opens a welcome window that registers the daemon, saves your shell's PATH, links the command-line tool, asks for notifications and checks the machine. Saving PATH is only offered for a daemon on this Mac. Quitting the app leaves the daemon running (⌥⌘Q stops it too).

## Keys

Every menu item, shortcut and single key comes from one register (`macos/Sulky/Commands/`); ⌘/ (or `?`) shows the most used ones over the window, grouped as the register groups them. Single keys work when a list, a card, the transcript or the peek has focus, never in a text field; Settings › Keyboard turns them off. Every key, by group, is in [docs/reference/app-keys.md](../reference/app-keys.md); a test checks it against the register.
