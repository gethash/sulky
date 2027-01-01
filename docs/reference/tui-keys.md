# sulky ui: keys

Generated from internal/tui/keys.go by `go test ./internal/tui -run TestTUIKeys -update`; do not edit.

`?` in `sulky ui` shows the same table.

## Navigation

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | move the selection; in the Board, switch the pane | Inbox, Board |
| `h/l ←/→` | the same as k/j; in the Board, the previous/next pane; on a planner’s group line in Needs you, → opens it and ← folds it, on an entry of an open group ← folds the group | Inbox, Board |
| `1–4` | the view: Inbox, Board, Git, Activity; a narrowed project stays narrowed | Inbox, Board, Git, Activity |
| `tab` | jump between Needs you, Review and Projects (an empty section is skipped) | Inbox |
| `space` | fold or unfold the project, group or planner’s group of started workspaces; on its archived line, unfold or fold its archived workspaces | Inbox |
| `enter` | narrow to the row's project: its Board, that workspace's pane focused; on a project's archived line, unfold or fold it; on a planner’s group line, open or fold the group | Inbox |
| `J/K` | move the project one place; across a group's edge it changes group; on a group header, move the group | Inbox |
| `G` | new group from the project, asking for its name; on a group header, ungroup it | Inbox |
| `[ ]` | the previous / next project, in the order of Projects; before the first and after the last, every project | Board, Git, Activity |
| `n` | next entry that needs you (Review rows are skipped: they wait for a look, not an answer) | Inbox, Board |
| `esc` | narrowed: every project; on every project: back to the Inbox | Board, Git, Activity |
| `q` | quit; in Board, Git and Activity, back to the Inbox | Inbox, Board, Git, Activity |
| `ctrl+c` | quit, from every view (not while typing) | every view |
| `?` | this help; the current view's keys first | every view |
| `g` | refresh | Inbox, Board, Git, Activity |

## Agent

| Keys | What | Where |
|---|---|---|
| `a` | allow the pending approval once; on a question, open its form | Inbox, Board, workspace beside a subagent |
| `A` | allow the pending approval always | Inbox, Board, workspace beside a subagent |
| `x` | deny the pending approval; skip a question | Inbox, Board, workspace beside a subagent |
| `p` | write to the agent: answer, prompt, start an idle one, bring a crashed one back | Inbox, Board, workspace beside a subagent |
| `Z` | compact the agent's context: sends the harness's /compact (only while it offers the command and no turn runs) | Inbox, Board, workspace beside a subagent |
| `c` | cancel the turn | Inbox, Board |
| `s` | stop the agent (dismiss a run that ended), after a confirm | Inbox, Board |
| `H` | hand off to the terminal, after a confirm | Inbox, Board |
| `R` | reclaim a handed-off or ended run | Inbox, Board |
| `m` | options: model, mode, effort; on a workspace proposal or its planner's row, the agent and model it starts with; on a project's line, the project's options (agent workspaces) | Inbox, Board |
| `shift+tab` | next stop: Plan · Ask · Edits · Auto (Edits and Auto ask first where the project asks for approvals) | Inbox, Board |
| `v` | the run's subagents | Inbox, Board |
| `z` | rewind to before an earlier prompt: the conversation, the files or both | Inbox, Board |
| `i` | read the agent's plan full screen: the one it asks to leave plan mode with (the options are at its foot), or its last one, also after the decision | Inbox, Board |
| `T` | the outline of the run: its turns, oldest first, each with its prompt, time, files and the headings of the reply; enter reads one (see Outline) | Inbox, Board |
| `O` | walk the pane's tool calls: a cursor on the newest, enter opens a call's last 10 lines of output under it (see Tool calls) | Inbox, Board |
| `I` | read the arguments of the MCP call that waits for approval, whole, in the pager (the pane shows the first six, values cut) | Inbox, Board |

## Workspace

| Keys | What | Where |
|---|---|---|
| `N` | new workspace: project, place (new branch, existing branch, direct), first prompt; ← → also pick a sidebar group, with project lines marked (M) the marked ones: a new branch in each | Inbox, Board |
| `e` | rename the workspace (empty: the agent's title); on a group header, the group | Inbox, Board |
| `t` | the workspace's terminals | Inbox, Board |
| `L` | the agent's tasks: its own checklist, done ones ticked, the one it works on marked; the pane's head counts them | Inbox, Board |
| `r` | start or attach the run script (dev server) | Inbox, Board |
| `u` | run the setup again; after a failed start, start the agent again | Inbox, Board |
| `d` | the diff: with an agent's run, all its turns on a turn rail (t/T), else the branch against its base; hunks name their turn | Inbox, Board |
| `C` | commit all changes (Assisted-by trailer, never copy_files) | Inbox, Board |
| `P` | push and open pull requests; on a proposal, the agent's title, text and draft flag | Inbox, Board |
| `b` | on a proposal whose pull request failed to open (a rejected push): send the agent the reason, to pull, check and propose again after its turn; nothing is forced | Inbox, Board |
| `y` | on a workspace proposal, or its planner's row in Projects (the oldest first): start it as proposed (m changes its agent, model or mode first) | Inbox, Board |
| `Y` | on a workspace proposal or its planner's row, with two or more open: start all of them as proposed, after one question (one that cannot start is skipped and stays) | Inbox, Board |
| `x` | on a proposal (pull request or workspace; on a planner's row, its oldest workspace proposal): decline it, with an optional reason for the agent | Inbox, Board |
| `w` | archive after a dry run (a landed one with its branch; your folder: clear it); a waiting agent stops, one mid-turn after a warning; marked (M) together | Inbox, Board |
| `M` | mark a workspace, an archive or a project line (again unmarks); N then starts one workspace in the marked projects | Inbox |
| `D` | purge the marked archives after a confirm | Inbox |
| `esc` | clear every mark | Inbox |
| `o` | open in editor | Inbox, Board |
| `W` | the Prune screen: archive the workspaces whose work has landed or that stayed unused, and, if you turn it on, purge the histories of old archives; in a narrowed Git view, only that project | Inbox, Git |

## Archived

| Keys | What | Where |
|---|---|---|
| `space` | fold the project's archived workspaces again | archived workspace |
| `d` | the diff of its last run on the turn rail: all turns or one (the branch went with the worktree) | archived workspace |
| `R` | restore it as a new workspace: its old branches where they still exist, else new ones from their base; after a confirm | archived workspace |
| `D` | purge the archive and its snapshots after confirmation; branches and their commits stay | archived workspace |
| `pgup/pgdown` | scroll its runs; at the first one loaded, the runs before it load | archived workspace |

## Restore (R)

| Keys | What | Where |
|---|---|---|
| `enter` | restore, under the name shown (and with the first prompt, if one is set) | restore |
| `e` | change the name | restore |
| `b` | the branch every repo works on: one that holds the archived work goes on, a new one starts at the archived commit; enter shows what happens | restore |
| `tab` | where it works: a new branch, an existing branch, or directly in the project folder (the work stays on its branch) | restore |
| `p` | a first prompt: an agent starts with it after the setup (without one, none starts) | restore |
| `esc` | cancel | restore |

## Prune (W)

| Keys | What | Where |
|---|---|---|
| `enter` | ask in the footer, a line for each step; y confirms: prune first, then the listed purges; with a purge only y confirms | prune |
| `a` | the age a workspace must be unused: 1d, 7d, 14d, 30d, 90d; each step is a new report | prune |
| `s` | stop agents that wait for you: on or off; each change is a new report | prune |
| `u` | also purge the histories of archives older than the purge age: off by default, then each archive is listed | prune |
| `b` | the purge section's age: 1d, 7d, 14d, 30d, 90d (only with the section on) | prune |
| `esc/q` | close | prune |

## Git (3)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the row | Git |
| `enter` | open the workspace in the Inbox | Git |
| `d` | the workspace's diff, as d in the Inbox | Git |
| `P` | push and open pull requests, after a confirm | Git |
| `f` | fetch origin of the selected row's project (narrowed: the project shown), no confirm: only remote-tracking refs move, so the Behind counts are exact afterwards | Git |
| `w` | clean up a landed workspace: archive it, delete the branch sulky made | Git |
| `C` | commit all changes (Assisted-by trailer, never copy_files) | Git |

## Activity (4)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the previous/next lane (workspace) | Activity |
| `h/l ←/→` | the lane's previous/next event: a turn or a commit | Activity |
| `t` | range: last hour, last 4 hours, today | Activity |
| `enter` | open the lane's workspace in the Inbox; an archived one's read-only pane, under its project's archived line | Activity |
| `d` | the diff of the selected turn (of the turn a commit came from) on the turn rail | Activity |

## Diff

| Keys | What | Where |
|---|---|---|
| `]/[` | next / previous file, across repos; History follows the file's repo | diff, History in the diff |
| `t/T` | the next / previous row of the turn rail: all turns, one turn, the branch | diff |
| `j/k ↑/↓` | scroll a line | diff |
| `space/f pgdown` | a page down | diff |
| `b pgup` | a page up | diff |
| `g/G` | top / end | diff |
| `h` | History under the file list: the commits of the file's repo with the runs that made them (the turn rail folds away meanwhile) | diff |
| `l` | the current file's Timeline under the file list: its commits and the turns that edited it (the turn rail folds away meanwhile) | diff |
| `esc/q/d` | back | diff |

## History (h)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the row; with a patch over the list (below 100 columns), scroll it | History in the diff |
| `enter` | open a commit into its files (again: close it); on a file, its patch in that commit at the right; on the working tree, the uncommitted changes; on “Load 50 more”, the next page | History in the diff |
| `s` | the scope: Branch (its own commits), base (and the base's, incoming ones ○), All (every local branch) | History in the diff |
| `y` | copy the commit's hash (OSC 52, through the terminal) | History in the diff |
| `o` | open the commit on the forge of the repo's origin | History in the diff |
| `c` | the commit against the merge-base with the base: all the branch did up to it (an incoming one: what the base gained up to it) | History in the diff |
| `t` | the workspace of the run that made the commit, its pane in the Inbox (an archived one's under its project); the flash names the turn | History in the diff |
| `f` | fetch origin of the workspace's project; the footer offers it while the forge says origin or the branch moved (in the diff view itself f is a page down) | History in the diff |
| `pgup/pgdown` | scroll the right side: a commit's card or patch | History in the diff |
| `h/esc` | close History (esc first takes a patch off the list below 100 columns) | History in the diff |
| `l` | the current file's Timeline in History's place | History in the diff |
| `q/d` | leave the diff; History closes with it | History in the diff |

## Timeline (l)

| Keys | What | Where |
|---|---|---|
| `]/[` | next / previous file; the Timeline follows it | Timeline in the diff |
| `j/k ↑/↓` | the row; with a diff over the list (below 100 columns), scroll it | Timeline in the diff |
| `enter` | the entry's diff against the previous one at the right: a commit against its parent, an edit's turn against the state before it, the uncommitted state against the last commit; on “Load 50 more”, the next page | Timeline in the diff |
| `y` | copy the commit's hash (OSC 52, through the terminal) | Timeline in the diff |
| `t` | the workspace of the run that made the commit or the edit, its pane in the Inbox (an archived one's under its project); the flash names the turn | Timeline in the diff |
| `pgup/pgdown` | scroll the right side: an entry's card or diff | Timeline in the diff |
| `h` | History in the Timeline's place | Timeline in the diff |
| `l/esc` | close the Timeline (esc first takes a diff off the list below 100 columns) | Timeline in the diff |
| `q/d` | leave the diff; the Timeline closes with it | Timeline in the diff |

## Writing

| Keys | What | Where |
|---|---|---|
| `enter` | send (a one-line input: done) | composer |
| `alt+enter` | a new line (so does ctrl+j, and shift+enter where the terminal tells it from enter) | composer, new workspace |
| `tab` | complete the suggested slash command | composer |
| `ctrl+o` | attach a file to the prompt (a path; one dragged in works) | composer, new workspace |
| `ctrl+x` | remove all attached files (the N form always does; the composer on a daemon on another machine removes only the file attached last: its upload stops, or one already on the host is deleted there) | composer, new workspace |
| `esc` | cancel (in N's branch list: back to it) | composer, new workspace |
| `y/enter` | go ahead where sulky asks first; any other key cancels. Only y confirms pushes, pull requests, Git clean-up, forced archives (marked ones too, where only forced ones are left), purges, the stop switch and everything that turns approvals off (leaving plan mode, a mode in the options picker); enter confirms the rest. The line under the question always says which | confirm |
| `F` | archiving marked workspaces: all of them, with --force, where the question offers it (what is refused stays marked) | confirm |

## New workspace

| Keys | What | Where |
|---|---|---|
| `←/→` | the project (while the prompt is empty, or in the branch list) | new workspace |
| `tab` | the place: new branch, existing branch, direct | new workspace |
| `↑/↓ ctrl+p/n` | pick an existing branch | new workspace |
| `enter` | create the workspace (nothing typed: at once, and the first prompt names its branch); in the branch list, use the branch | new workspace |
| `ctrl+r` | name the new branch yourself (sulky/<name>, also the folder): type it, tab takes the free name when it is taken, enter goes back to the prompt, esc gives naming back to the prompt | new workspace |

## Options (m)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the option | options |
| `h/l ←/→` | its value | options |
| `enter` | apply every change at once; on a workspace proposal, start it; in a project's options, write them to config.toml | options |
| `esc/q/m` | close without changes | options |

## Terminals (t)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the terminal | terminals |
| `enter` | attach it (ctrl+] returns to sulky) | terminals |
| `n` | a new one: a command, or nothing for a shell | terminals |
| `e` | rename it in place | terminals |
| `x` | stop it, after a confirm | terminals |
| `esc/q` | back | terminals |

## Subagents (v)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the subagent | subagents |
| `enter l/→` | show its work – task, trail, report – beside the pane (120 columns and wider), else over it | subagents |
| `x` | stop it where the agent can stop one alone; the turn goes on | subagents, one subagent |
| `t` | the list or the timeline: the turn over time, a bar per subagent (the choice stays) | subagents |
| `d` | in one subagent: the diff of the files it changed | one subagent |
| `tab` | beside the pane: switch the side that has the keys – the subagent, or its workspace (a A x p) | one subagent, workspace beside a subagent |
| `w` | beside the pane: widen the subagent over the whole screen; w again goes back to the split | one subagent |
| `]/[` | in one subagent: the next / previous subagent in tree order | one subagent |
| `esc/q/v` | back to the agent | subagents |
| `esc h/←` | in one subagent: widened, back to the split; else back to the subagent that started it, if that was open, else to the list | one subagent |
| `esc` | close the subagent beside the pane (back to the one that started it, if that was open) | workspace beside a subagent |
| `q` | in one subagent: back to the agent | one subagent, workspace beside a subagent |

## Question (a)

| Keys | What | Where |
|---|---|---|
| `1–9` | pick that option; in a multiple choice, toggle it | question |
| `j/k ↑/↓` | move the cursor line over the options | question |
| `space` | pick the option under the cursor; in a multiple choice, toggle it | question |
| `o` | type your own answer or a note (the question's free text; ↩ or esc ends typing); on a page to open: open it in the browser and answer | question |
| `h/l ←/→` | the previous / next question, when the agent asks several | question |
| `enter` | the next question; after the last, send the answers (a required question waits for its answer); on a confirmation: continue | question |
| `x` | skip the whole request: the agent hears you did not answer (OpenCode then ends its turn); on a confirmation or a page: decline | question |
| `esc/q` | close the form; the question stays open | question |

## Rewind (z)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the prompt to go back before; then what goes back | rewind |
| `enter` | pick the prompt; then rewind (with the files, after a confirm) | rewind |
| `esc` | back to the prompts; from the prompts, close | rewind |
| `q` | close | rewind |

## Outline (T)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the turn | outline |
| `h/l ←/→` | → steps down into the selected turn’s headings, ← back up to the turn | outline |
| `enter` | read the turn – or the turn at the selected heading – read-only in a pager | outline |
| `esc/q` | close | outline |
| `j/k ↑/↓` | in the pager: scroll a line | a turn of the outline |
| `space/f pgdown` | in the pager: a page down | a turn of the outline |
| `b pgup` | in the pager: a page up | a turn of the outline |
| `g/G` | in the pager: top / end | a turn of the outline |
| `esc/q` | in the pager: back to the outline | a turn of the outline |

## Tasks (L)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | scroll a line, when the list is taller than the pane | tasks |
| `esc/L/q` | close | tasks |

## Tool calls (O)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | the previous / next call or command run (3 or more calls that are not edits are one node), finished step of the running turn or ended thought; the pane follows the cursor | tool calls |
| `enter l/→` | open the call: a command shows its $ lines and facts, then the last 10 lines of output under it (“… n more” above them); on an open call with more, the whole output in the pager; enter closes an open one that has no more; on a command run or a step, its calls come into view, on a thought all of it (enter again closes it) | tool calls |
| `h/←` | close the call's output (a failed command's card stays closed); on a call already closed, up to its command run or step; on a run, a step or a thought, close it | tool calls |
| `O` | open every step, command run, thought and call's output; again, close them all | tool calls |
| `y` | copy the call's whole command; on a command run or a step, its commands one per line (OSC 52, through the terminal) | tool calls |
| `Y` | copy the call's output (OSC 52) | tool calls |
| `esc/q` | leave the walk; the outputs opened stay open | tool calls |

## Tool output (O)

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | scroll a line | tool output |
| `space/f pgdown` | a page down | tool output |
| `b pgup` | a page up | tool output |
| `g/G` | top / end | tool output |
| `y` | copy the whole output (OSC 52, through the terminal) | tool output |
| `esc/q` | close the pager; the walk goes on | tool output |

## Plan (i)

| Keys | What | Where |
|---|---|---|
| `1–4` | answer the request with that option, by its kind: Exit Plan keeping approvals on, the ones that turn them off (they ask first where the project asks for approvals), Keep Planning; read-only once decided | plan |
| `x` | send the plan back: Keep Planning, with a reason the agent gets as a prompt (enter sends, esc cancels; an empty reason sends none) | plan |
| `enter` | in the reason line: send it; in the pager itself it does nothing | plan |
| `p` | close the pager and write to the agent (Antigravity waits for the reply to its plan) | plan |
| `j/k ↑/↓` | scroll a line | plan |
| `space/f pgdown` | a page down | plan |
| `b pgup` | a page up | plan |
| `g/G` | top / end | plan |
| `esc/q` | close the pager and decide nothing | plan |

## Help

| Keys | What | Where |
|---|---|---|
| `j/k ↑/↓` | scroll a line, when help is taller than the terminal | help |
| `space/f pgdown` | a page down | help |
| `b pgup` | a page up | help |
| `g/G` | top / end | help |
| `esc/q/?` | close the help; so does any other key | help |
