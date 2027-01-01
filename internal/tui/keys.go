package tui

import "strings"

// keyScope is where a key works: the view, or the input, whose handler
// takes it. Its value is how help and docs/reference/tui-keys.md name it.
type keyScope string

const (
	scopeAnyView   keyScope = "every view"
	scopeOverview  keyScope = "Inbox"
	scopeBoard     keyScope = "Board"
	scopeGit       keyScope = "Git"
	scopeActivity  keyScope = "Activity"
	scopeDiff      keyScope = "diff"
	scopeHistory   keyScope = "History in the diff"
	scopeTimeline  keyScope = "Timeline in the diff"
	scopeOptions   keyScope = "options"
	scopeTerminals keyScope = "terminals"
	scopeSubagents keyScope = "subagents"
	scopeSubagent  keyScope = "one subagent"
	scopeBeside    keyScope = "workspace beside a subagent"
	scopeRewind    keyScope = "rewind"
	scopeOutline   keyScope = "outline"
	scopeTurn      keyScope = "a turn of the outline"
	scopeTasks     keyScope = "tasks"
	scopePlan      keyScope = "plan"
	scopeWalk      keyScope = "tool calls"
	scopeOutput    keyScope = "tool output"
	scopeArchived  keyScope = "archived workspace"
	scopeRestore   keyScope = "restore"
	scopePrune     keyScope = "prune"
	scopeQuestion  keyScope = "question"
	scopeComposer  keyScope = "composer"
	scopeForm      keyScope = "new workspace"
	scopeConfirm   keyScope = "confirm"
	scopeHelp      keyScope = "help"
)

// keyRow is one line of help: keys that do one thing in their scopes.
type keyRow struct {
	show    string   // the keys as help shows them: "j/k ↑/↓"
	keys    []string // as tea.KeyPressMsg.String() names them
	scopes  []keyScope
	section string
	what    string
	foot    string // the footer's hint for it ("a allow"); empty: none
	// editor: help shows the row only while an editor is found on the
	// daemon's machine (the reference always lists it).
	editor bool
}

var (
	inList = []keyScope{scopeOverview, scopeBoard}
	// inViews are the four views the frame switches between (1–4);
	// inScoped the three a project narrows.
	inViews  = []keyScope{scopeOverview, scopeBoard, scopeGit, scopeActivity}
	inScoped = []keyScope{scopeBoard, scopeGit, scopeActivity}
	inTyping = []keyScope{scopeComposer, scopeForm}
	// inBeside: the keys that answer and prompt the agent work on the
	// workspace's side of a subagent opened beside the pane too.
	inBeside = []keyScope{scopeOverview, scopeBoard, scopeBeside}
)

// keyTable is every key sulky ui handles, in the order help shows them;
// a section's rows stand together. Help, the footers' hints and
// docs/reference/tui-keys.md come from it. TestKeysAreHandled drives each
// key in its scopes; TestEveryCaseHasARow fails on a key a handler takes
// that is not here (or in its notInHelp list).
var keyTable = []keyRow{
	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: inList, section: "Navigation", what: "move the selection; in the Board, switch the pane"},
	{show: "h/l ←/→", keys: []string{"h", "l", "left", "right"}, scopes: inList, section: "Navigation", what: "the same as k/j; in the Board, the previous/next pane; on a planner’s group line in Needs you, → opens it and ← folds it, on an entry of an open group ← folds the group", foot: "←/→ pane"},
	{show: "1–4", keys: []string{"1", "2", "3", "4"}, scopes: inViews, section: "Navigation", what: "the view: Inbox, Board, Git, Activity; a narrowed project stays narrowed", foot: "1–4 view"},
	{show: "tab", keys: []string{"tab"}, scopes: []keyScope{scopeOverview}, section: "Navigation", what: "jump between Needs you, Review and Projects (an empty section is skipped)"},
	{show: "space", keys: []string{"space"}, scopes: []keyScope{scopeOverview}, section: "Navigation", what: "fold or unfold the project, group or planner’s group of started workspaces; on its archived line, unfold or fold its archived workspaces", foot: "space fold"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeOverview}, section: "Navigation", what: "narrow to the row's project: its Board, that workspace's pane focused; on a project's archived line, unfold or fold it; on a planner’s group line, open or fold the group", foot: "enter narrow"},
	{show: "J/K", keys: []string{"J", "K"}, scopes: []keyScope{scopeOverview}, section: "Navigation", what: "move the project one place; across a group's edge it changes group; on a group header, move the group", foot: "J/K move"},
	{show: "G", keys: []string{"G"}, scopes: []keyScope{scopeOverview}, section: "Navigation", what: "new group from the project, asking for its name; on a group header, ungroup it", foot: "G group"},
	{show: "[ ]", keys: []string{"[", "]"}, scopes: inScoped, section: "Navigation", what: "the previous / next project, in the order of Projects; before the first and after the last, every project", foot: "[ ] project"},
	{show: "n", keys: []string{"n"}, scopes: inList, section: "Navigation", what: "next entry that needs you (Review rows are skipped: they wait for a look, not an answer)", foot: "n next waiting"},
	{show: "esc", keys: []string{"esc"}, scopes: inScoped, section: "Navigation", what: "narrowed: every project; on every project: back to the Inbox", foot: "esc all projects"},
	{show: "q", keys: []string{"q"}, scopes: inViews, section: "Navigation", what: "quit; in Board, Git and Activity, back to the Inbox", foot: "q quit"},
	{show: "ctrl+c", keys: []string{"ctrl+c"}, scopes: []keyScope{scopeAnyView}, section: "Navigation", what: "quit, from every view (not while typing)"},
	{show: "?", keys: []string{"?"}, scopes: []keyScope{scopeAnyView}, section: "Navigation", what: "this help; the current view's keys first", foot: "? help"},
	{show: "g", keys: []string{"g"}, scopes: inViews, section: "Navigation", what: "refresh"},

	{show: "a", keys: []string{"a"}, scopes: inBeside, section: "Agent", what: "allow the pending approval once; on a question, open its form", foot: "a allow"},
	{show: "A", keys: []string{"A"}, scopes: inBeside, section: "Agent", what: "allow the pending approval always", foot: "A always"},
	{show: "x", keys: []string{"x"}, scopes: inBeside, section: "Agent", what: "deny the pending approval; skip a question", foot: "x deny"},
	{show: "p", keys: []string{"p"}, scopes: inBeside, section: "Agent", what: "write to the agent: answer, prompt, start an idle one, bring a crashed one back", foot: "p prompt"},
	{show: "Z", keys: []string{"Z"}, scopes: inBeside, section: "Agent", what: "compact the agent's context: sends the harness's /compact (only while it offers the command and no turn runs)", foot: "Z compact"},
	{show: "c", keys: []string{"c"}, scopes: inList, section: "Agent", what: "cancel the turn", foot: "c cancel"},
	{show: "s", keys: []string{"s"}, scopes: inList, section: "Agent", what: "stop the agent (dismiss a run that ended), after a confirm", foot: "s stop"},
	{show: "H", keys: []string{"H"}, scopes: inList, section: "Agent", what: "hand off to the terminal, after a confirm"},
	{show: "R", keys: []string{"R"}, scopes: inList, section: "Agent", what: "reclaim a handed-off or ended run", foot: "R reclaim"},
	{show: "m", keys: []string{"m"}, scopes: inList, section: "Agent", what: "options: model, mode, effort; on a workspace proposal or its planner's row, the agent and model it starts with; on a project's line, the project's options (agent workspaces)", foot: "m options"},
	{show: "shift+tab", keys: []string{"shift+tab"}, scopes: inList, section: "Agent", what: "next stop: Plan · Ask · Edits · Auto (Edits and Auto ask first where the project asks for approvals)", foot: "⇧⇥ stop"},
	{show: "v", keys: []string{"v"}, scopes: inList, section: "Agent", what: "the run's subagents", foot: "v subagents"},
	{show: "z", keys: []string{"z"}, scopes: inList, section: "Agent", what: "rewind to before an earlier prompt: the conversation, the files or both", foot: "z rewind"},
	{show: "i", keys: []string{"i"}, scopes: inList, section: "Agent", what: "read the agent's plan full screen: the one it asks to leave plan mode with (the options are at its foot), or its last one, also after the decision", foot: "i read plan"},
	{show: "T", keys: []string{"T"}, scopes: inList, section: "Agent", what: "the outline of the run: its turns, oldest first, each with its prompt, time, files and the headings of the reply; enter reads one (see Outline)", foot: "T outline"},
	{show: "O", keys: []string{"O"}, scopes: inList, section: "Agent", what: "walk the pane's tool calls: a cursor on the newest, enter opens a call's last 10 lines of output under it (see Tool calls)"},
	{show: "I", keys: []string{"I"}, scopes: inList, section: "Agent", what: "read the arguments of the MCP call that waits for approval, whole, in the pager (the pane shows the first six, values cut)", foot: "I read arguments"},

	{show: "N", keys: []string{"N"}, scopes: inList, section: "Workspace", what: "new workspace: project, place (new branch, existing branch, direct), first prompt; ← → also pick a sidebar group, with project lines marked (M) the marked ones: a new branch in each", foot: "N new workspace"},
	{show: "e", keys: []string{"e"}, scopes: inList, section: "Workspace", what: "rename the workspace (empty: the agent's title); on a group header, the group", foot: "e rename"},
	{show: "t", keys: []string{"t"}, scopes: inList, section: "Workspace", what: "the workspace's terminals", foot: "t terminals"},
	{show: "L", keys: []string{"L"}, scopes: inList, section: "Workspace", what: "the agent's tasks: its own checklist, done ones ticked, the one it works on marked; the pane's head counts them", foot: "L tasks"},
	{show: "r", keys: []string{"r"}, scopes: inList, section: "Workspace", what: "start or attach the run script (dev server)"},
	{show: "u", keys: []string{"u"}, scopes: inList, section: "Workspace", what: "run the setup again; after a failed start, start the agent again", foot: "u rerun setup"},
	{show: "d", keys: []string{"d"}, scopes: inList, section: "Workspace", what: "the diff: with an agent's run, all its turns on a turn rail (t/T), else the branch against its base; hunks name their turn", foot: "d diff"},
	{show: "C", keys: []string{"C"}, scopes: inList, section: "Workspace", what: "commit all changes (Assisted-by trailer, never copy_files)", foot: "C commit"},
	{show: "P", keys: []string{"P"}, scopes: inList, section: "Workspace", what: "push and open pull requests; on a proposal, the agent's title, text and draft flag", foot: "P push"},
	{show: "b", keys: []string{"b"}, scopes: inList, section: "Workspace", what: "on a proposal whose pull request failed to open (a rejected push): send the agent the reason, to pull, check and propose again after its turn; nothing is forced", foot: "b send to agent"},
	{show: "y", keys: []string{"y"}, scopes: inList, section: "Workspace", what: "on a workspace proposal, or its planner's row in Projects (the oldest first): start it as proposed (m changes its agent, model or mode first)", foot: "y start"},
	{show: "Y", keys: []string{"Y"}, scopes: inList, section: "Workspace", what: "on a workspace proposal or its planner's row, with two or more open: start all of them as proposed, after one question (one that cannot start is skipped and stays)", foot: "Y all"},
	{show: "x", keys: []string{"x"}, scopes: inList, section: "Workspace", what: "on a proposal (pull request or workspace; on a planner's row, its oldest workspace proposal): decline it, with an optional reason for the agent", foot: "x decline"},
	{show: "w", keys: []string{"w"}, scopes: inList, section: "Workspace", what: "archive after a dry run (a landed one with its branch; your folder: clear it); a waiting agent stops, one mid-turn after a warning; marked (M) together", foot: "w archive"},
	{show: "M", keys: []string{"M"}, scopes: []keyScope{scopeOverview}, section: "Workspace", what: "mark a workspace, an archive or a project line (again unmarks); N then starts one workspace in the marked projects", foot: "M mark"},
	{show: "D", keys: []string{"D"}, scopes: []keyScope{scopeOverview}, section: "Workspace", what: "purge the marked archives after a confirm", foot: "D purge them"},
	{show: "esc", keys: []string{"esc"}, scopes: []keyScope{scopeOverview}, section: "Workspace", what: "clear every mark", foot: "esc clear marks"},
	{show: "o", keys: []string{"o"}, scopes: inList, section: "Workspace", what: "open in editor", editor: true},
	{show: "W", keys: []string{"W"}, scopes: []keyScope{scopeOverview, scopeGit}, section: "Workspace", what: "the Prune screen: archive the workspaces whose work has landed or that stayed unused, and, if you turn it on, purge the histories of old archives; in a narrowed Git view, only that project"},

	{show: "space", keys: []string{"space"}, scopes: []keyScope{scopeArchived}, section: "Archived", what: "fold the project's archived workspaces again", foot: "space fold"},
	{show: "d", keys: []string{"d"}, scopes: []keyScope{scopeArchived}, section: "Archived", what: "the diff of its last run on the turn rail: all turns or one (the branch went with the worktree)", foot: "d diff"},
	{show: "R", keys: []string{"R"}, scopes: []keyScope{scopeArchived}, section: "Archived", what: "restore it as a new workspace: its old branches where they still exist, else new ones from their base; after a confirm", foot: "R restore"},
	{show: "D", keys: []string{"D"}, scopes: []keyScope{scopeArchived}, section: "Archived", what: "purge the archive and its snapshots after confirmation; branches and their commits stay", foot: "D purge"},
	{show: "pgup/pgdown", keys: []string{"pgup", "pgdown"}, scopes: []keyScope{scopeArchived}, section: "Archived", what: "scroll its runs; at the first one loaded, the runs before it load", foot: "pgup earlier runs"},

	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeRestore}, section: "Restore (R)", what: "restore, under the name shown (and with the first prompt, if one is set)", foot: "enter restore"},
	{show: "e", keys: []string{"e"}, scopes: []keyScope{scopeRestore}, section: "Restore (R)", what: "change the name", foot: "e name"},
	{show: "b", keys: []string{"b"}, scopes: []keyScope{scopeRestore}, section: "Restore (R)", what: "the branch every repo works on: one that holds the archived work goes on, a new one starts at the archived commit; enter shows what happens", foot: "b branch"},
	{show: "tab", keys: []string{"tab"}, scopes: []keyScope{scopeRestore}, section: "Restore (R)", what: "where it works: a new branch, an existing branch, or directly in the project folder (the work stays on its branch)", foot: "tab place"},
	{show: "p", keys: []string{"p"}, scopes: []keyScope{scopeRestore}, section: "Restore (R)", what: "a first prompt: an agent starts with it after the setup (without one, none starts)", foot: "p prompt"},
	{show: "esc", keys: []string{"esc"}, scopes: []keyScope{scopeRestore}, section: "Restore (R)", what: "cancel", foot: "esc cancel"},

	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopePrune}, section: "Prune (W)", what: "ask in the footer, a line for each step; y confirms: prune first, then the listed purges; with a purge only y confirms", foot: "enter prune"},
	{show: "a", keys: []string{"a"}, scopes: []keyScope{scopePrune}, section: "Prune (W)", what: "the age a workspace must be unused: 1d, 7d, 14d, 30d, 90d; each step is a new report", foot: "a age"},
	{show: "s", keys: []string{"s"}, scopes: []keyScope{scopePrune}, section: "Prune (W)", what: "stop agents that wait for you: on or off; each change is a new report", foot: "s stop"},
	{show: "u", keys: []string{"u"}, scopes: []keyScope{scopePrune}, section: "Prune (W)", what: "also purge the histories of archives older than the purge age: off by default, then each archive is listed", foot: "u purge"},
	{show: "b", keys: []string{"b"}, scopes: []keyScope{scopePrune}, section: "Prune (W)", what: "the purge section's age: 1d, 7d, 14d, 30d, 90d (only with the section on)", foot: "b age"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopePrune}, section: "Prune (W)", what: "close", foot: "esc close"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeGit}, section: "Git (3)", what: "the row", foot: "↑/↓ row"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeGit}, section: "Git (3)", what: "open the workspace in the Inbox", foot: "enter open"},
	{show: "d", keys: []string{"d"}, scopes: []keyScope{scopeGit}, section: "Git (3)", what: "the workspace's diff, as d in the Inbox", foot: "d diff"},
	{show: "P", keys: []string{"P"}, scopes: []keyScope{scopeGit}, section: "Git (3)", what: "push and open pull requests, after a confirm", foot: "P push"},
	{show: "f", keys: []string{"f"}, scopes: []keyScope{scopeGit}, section: "Git (3)", what: "fetch origin of the selected row's project (narrowed: the project shown), no confirm: only remote-tracking refs move, so the Behind counts are exact afterwards", foot: "f fetch"},
	{show: "w", keys: []string{"w"}, scopes: []keyScope{scopeGit}, section: "Git (3)", what: "clean up a landed workspace: archive it, delete the branch sulky made", foot: "w clean up"},
	{show: "C", keys: []string{"C"}, scopes: []keyScope{scopeGit}, section: "Git (3)", what: "commit all changes (Assisted-by trailer, never copy_files)"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeActivity}, section: "Activity (4)", what: "the previous/next lane (workspace)", foot: "↑/↓ lane"},
	{show: "h/l ←/→", keys: []string{"h", "l", "left", "right"}, scopes: []keyScope{scopeActivity}, section: "Activity (4)", what: "the lane's previous/next event: a turn or a commit", foot: "←/→ events"},
	{show: "t", keys: []string{"t"}, scopes: []keyScope{scopeActivity}, section: "Activity (4)", what: "range: last hour, last 4 hours, today", foot: "t range"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeActivity}, section: "Activity (4)", what: "open the lane's workspace in the Inbox; an archived one's read-only pane, under its project's archived line", foot: "enter open"},
	{show: "d", keys: []string{"d"}, scopes: []keyScope{scopeActivity}, section: "Activity (4)", what: "the diff of the selected turn (of the turn a commit came from) on the turn rail", foot: "d diff of the turn"},

	{show: "]/[", keys: []string{"]", "["}, scopes: []keyScope{scopeDiff, scopeHistory}, section: "Diff", what: "next / previous file, across repos; History follows the file's repo", foot: "]/[ next/prev file"},
	{show: "t/T", keys: []string{"t", "T"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "the next / previous row of the turn rail: all turns, one turn, the branch", foot: "t/T turn"},
	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "scroll a line", foot: "j/k scroll"},
	{show: "space/f pgdown", keys: []string{"space", "f", "pgdown"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "a page down", foot: "space/b page"},
	{show: "b pgup", keys: []string{"b", "pgup"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "a page up"},
	{show: "g/G", keys: []string{"g", "G"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "top / end", foot: "g/G top/end"},
	{show: "h", keys: []string{"h"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "History under the file list: the commits of the file's repo with the runs that made them (the turn rail folds away meanwhile)", foot: "h history"},
	{show: "l", keys: []string{"l"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "the current file's Timeline under the file list: its commits and the turns that edited it (the turn rail folds away meanwhile)", foot: "l timeline"},
	{show: "esc/q/d", keys: []string{"esc", "q", "d"}, scopes: []keyScope{scopeDiff}, section: "Diff", what: "back", foot: "esc back"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "the row; with a patch over the list (below 100 columns), scroll it", foot: "j/k row"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "open a commit into its files (again: close it); on a file, its patch in that commit at the right; on the working tree, the uncommitted changes; on “Load 50 more”, the next page", foot: "enter open"},
	{show: "s", keys: []string{"s"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "the scope: Branch (its own commits), base (and the base's, incoming ones ○), All (every local branch)", foot: "s scope"},
	{show: "y", keys: []string{"y"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "copy the commit's hash (OSC 52, through the terminal)", foot: "y copy hash"},
	{show: "o", keys: []string{"o"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "open the commit on the forge of the repo's origin", foot: "o remote"},
	{show: "c", keys: []string{"c"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "the commit against the merge-base with the base: all the branch did up to it (an incoming one: what the base gained up to it)", foot: "c vs base"},
	{show: "t", keys: []string{"t"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "the workspace of the run that made the commit, its pane in the Inbox (an archived one's under its project); the flash names the turn", foot: "t turn"},
	{show: "f", keys: []string{"f"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "fetch origin of the workspace's project; the footer offers it while the forge says origin or the branch moved (in the diff view itself f is a page down)", foot: "f fetch"},
	{show: "pgup/pgdown", keys: []string{"pgup", "pgdown"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "scroll the right side: a commit's card or patch"},
	{show: "h/esc", keys: []string{"h", "esc"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "close History (esc first takes a patch off the list below 100 columns)", foot: "h/esc close"},
	{show: "l", keys: []string{"l"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "the current file's Timeline in History's place"},
	{show: "q/d", keys: []string{"q", "d"}, scopes: []keyScope{scopeHistory}, section: "History (h)", what: "leave the diff; History closes with it"},
	{show: "]/[", keys: []string{"]", "["}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "next / previous file; the Timeline follows it"},
	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "the row; with a diff over the list (below 100 columns), scroll it", foot: "j/k row"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "the entry's diff against the previous one at the right: a commit against its parent, an edit's turn against the state before it, the uncommitted state against the last commit; on “Load 50 more”, the next page", foot: "enter diff with previous"},
	{show: "y", keys: []string{"y"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "copy the commit's hash (OSC 52, through the terminal)", foot: "y copy hash"},
	{show: "t", keys: []string{"t"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "the workspace of the run that made the commit or the edit, its pane in the Inbox (an archived one's under its project); the flash names the turn", foot: "t turn"},
	{show: "pgup/pgdown", keys: []string{"pgup", "pgdown"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "scroll the right side: an entry's card or diff"},
	{show: "h", keys: []string{"h"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "History in the Timeline's place"},
	{show: "l/esc", keys: []string{"l", "esc"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "close the Timeline (esc first takes a diff off the list below 100 columns)", foot: "l/esc close"},
	{show: "q/d", keys: []string{"q", "d"}, scopes: []keyScope{scopeTimeline}, section: "Timeline (l)", what: "leave the diff; the Timeline closes with it"},

	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeComposer}, section: "Writing", what: "send (a one-line input: done)", foot: "enter send"},
	{show: "alt+enter", keys: []string{"alt+enter", "ctrl+j", "shift+enter"}, scopes: inTyping, section: "Writing", what: "a new line (so does ctrl+j, and shift+enter where the terminal tells it from enter)", foot: "alt+enter new line"},
	{show: "tab", keys: []string{"tab"}, scopes: []keyScope{scopeComposer}, section: "Writing", what: "complete the suggested slash command"},
	{show: "ctrl+o", keys: []string{"ctrl+o"}, scopes: inTyping, section: "Writing", what: "attach a file to the prompt (a path; one dragged in works)", foot: "ctrl+o file"},
	{show: "ctrl+x", keys: []string{"ctrl+x"}, scopes: inTyping, section: "Writing", what: "remove all attached files (the N form always does; the composer on a daemon on another machine removes only the file attached last: its upload stops, or one already on the host is deleted there)"},
	{show: "esc", keys: []string{"esc"}, scopes: inTyping, section: "Writing", what: "cancel (in N's branch list: back to it)", foot: "esc cancel"},
	{show: "y/enter", keys: []string{"y", "enter"}, scopes: []keyScope{scopeConfirm}, section: "Writing", what: "go ahead where sulky asks first; any other key cancels. Only y confirms pushes, pull requests, Git clean-up, forced archives (marked ones too, where only forced ones are left), purges, the stop switch and everything that turns approvals off (leaving plan mode, a mode in the options picker); enter confirms the rest. The line under the question always says which"},
	{show: "F", keys: []string{"F"}, scopes: []keyScope{scopeConfirm}, section: "Writing", what: "archiving marked workspaces: all of them, with --force, where the question offers it (what is refused stays marked)"},

	{show: "←/→", keys: []string{"left", "right"}, scopes: []keyScope{scopeForm}, section: "New workspace", what: "the project (while the prompt is empty, or in the branch list)"},
	{show: "tab", keys: []string{"tab"}, scopes: []keyScope{scopeForm}, section: "New workspace", what: "the place: new branch, existing branch, direct", foot: "tab place"},
	{show: "↑/↓ ctrl+p/n", keys: []string{"up", "down", "ctrl+p", "ctrl+n"}, scopes: []keyScope{scopeForm}, section: "New workspace", what: "pick an existing branch", foot: "↑/↓ branch"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeForm}, section: "New workspace", what: "create the workspace (nothing typed: at once, and the first prompt names its branch); in the branch list, use the branch", foot: "enter create"},
	{show: "ctrl+r", keys: []string{"ctrl+r"}, scopes: []keyScope{scopeForm}, section: "New workspace", what: "name the new branch yourself (sulky/<name>, also the folder): type it, tab takes the free name when it is taken, enter goes back to the prompt, esc gives naming back to the prompt", foot: "ctrl+r name"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeOptions}, section: "Options (m)", what: "the option", foot: "↑/↓ option"},
	{show: "h/l ←/→", keys: []string{"h", "l", "left", "right"}, scopes: []keyScope{scopeOptions}, section: "Options (m)", what: "its value", foot: "←/→ value"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeOptions}, section: "Options (m)", what: "apply every change at once; on a workspace proposal, start it; in a project's options, write them to config.toml", foot: "enter apply"},
	{show: "esc/q/m", keys: []string{"esc", "q", "m"}, scopes: []keyScope{scopeOptions}, section: "Options (m)", what: "close without changes", foot: "esc cancel"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeTerminals}, section: "Terminals (t)", what: "the terminal", foot: "↑/↓ terminal"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeTerminals}, section: "Terminals (t)", what: "attach it (ctrl+] returns to sulky)", foot: "↩ attach"},
	{show: "n", keys: []string{"n"}, scopes: []keyScope{scopeTerminals}, section: "Terminals (t)", what: "a new one: a command, or nothing for a shell", foot: "n new"},
	{show: "e", keys: []string{"e"}, scopes: []keyScope{scopeTerminals}, section: "Terminals (t)", what: "rename it in place", foot: "e rename"},
	{show: "x", keys: []string{"x"}, scopes: []keyScope{scopeTerminals}, section: "Terminals (t)", what: "stop it, after a confirm", foot: "x stop"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopeTerminals}, section: "Terminals (t)", what: "back", foot: "esc back"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeSubagents}, section: "Subagents (v)", what: "the subagent", foot: "↑/↓ subagent"},
	{show: "enter l/→", keys: []string{"enter", "l", "right"}, scopes: []keyScope{scopeSubagents}, section: "Subagents (v)", what: "show its work – task, trail, report – beside the pane (120 columns and wider), else over it", foot: "↩ open"},
	{show: "x", keys: []string{"x"}, scopes: []keyScope{scopeSubagents, scopeSubagent}, section: "Subagents (v)", what: "stop it where the agent can stop one alone; the turn goes on", foot: "x stop"},
	{show: "t", keys: []string{"t"}, scopes: []keyScope{scopeSubagents}, section: "Subagents (v)", what: "the list or the timeline: the turn over time, a bar per subagent (the choice stays)", foot: "t timeline"},
	{show: "d", keys: []string{"d"}, scopes: []keyScope{scopeSubagent}, section: "Subagents (v)", what: "in one subagent: the diff of the files it changed", foot: "d its files"},
	{show: "tab", keys: []string{"tab"}, scopes: []keyScope{scopeSubagent, scopeBeside}, section: "Subagents (v)", what: "beside the pane: switch the side that has the keys – the subagent, or its workspace (a A x p)", foot: "tab switches side"},
	{show: "w", keys: []string{"w"}, scopes: []keyScope{scopeSubagent}, section: "Subagents (v)", what: "beside the pane: widen the subagent over the whole screen; w again goes back to the split", foot: "w widen"},
	{show: "]/[", keys: []string{"]", "["}, scopes: []keyScope{scopeSubagent}, section: "Subagents (v)", what: "in one subagent: the next / previous subagent in tree order", foot: "[ ] previous, next"},
	{show: "esc/q/v", keys: []string{"esc", "q", "v"}, scopes: []keyScope{scopeSubagents}, section: "Subagents (v)", what: "back to the agent", foot: "esc back"},
	{show: "esc h/←", keys: []string{"esc", "h", "left"}, scopes: []keyScope{scopeSubagent}, section: "Subagents (v)", what: "in one subagent: widened, back to the split; else back to the subagent that started it, if that was open, else to the list", foot: "esc back"},
	{show: "esc", keys: []string{"esc"}, scopes: []keyScope{scopeBeside}, section: "Subagents (v)", what: "close the subagent beside the pane (back to the one that started it, if that was open)", foot: "esc closes the subagent"},
	{show: "q", keys: []string{"q"}, scopes: []keyScope{scopeSubagent, scopeBeside}, section: "Subagents (v)", what: "in one subagent: back to the agent"},

	{show: "1–9", keys: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "pick that option; in a multiple choice, toggle it", foot: "1–9 pick"},
	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "move the cursor line over the options", foot: "↑/↓ move"},
	{show: "space", keys: []string{"space"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "pick the option under the cursor; in a multiple choice, toggle it", foot: "space toggle"},
	{show: "o", keys: []string{"o"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "type your own answer or a note (the question's free text; ↩ or esc ends typing); on a page to open: open it in the browser and answer", foot: "o other"},
	{show: "h/l ←/→", keys: []string{"h", "l", "left", "right"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "the previous / next question, when the agent asks several", foot: "←/→ question"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "the next question; after the last, send the answers (a required question waits for its answer); on a confirmation: continue", foot: "↩ send"},
	{show: "x", keys: []string{"x"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "skip the whole request: the agent hears you did not answer (OpenCode then ends its turn); on a confirmation or a page: decline", foot: "x skip"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopeQuestion}, section: "Question (a)", what: "close the form; the question stays open", foot: "esc close"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeRewind}, section: "Rewind (z)", what: "the prompt to go back before; then what goes back", foot: "↑/↓ prompt"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeRewind}, section: "Rewind (z)", what: "pick the prompt; then rewind (with the files, after a confirm)", foot: "↩ pick"},
	{show: "esc", keys: []string{"esc"}, scopes: []keyScope{scopeRewind}, section: "Rewind (z)", what: "back to the prompts; from the prompts, close", foot: "esc cancel"},
	{show: "q", keys: []string{"q"}, scopes: []keyScope{scopeRewind}, section: "Rewind (z)", what: "close"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeOutline}, section: "Outline (T)", what: "the turn", foot: "↑/↓ turn"},
	{show: "h/l ←/→", keys: []string{"h", "l", "left", "right"}, scopes: []keyScope{scopeOutline}, section: "Outline (T)", what: "→ steps down into the selected turn’s headings, ← back up to the turn", foot: "←/→ headings"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopeOutline}, section: "Outline (T)", what: "read the turn – or the turn at the selected heading – read-only in a pager", foot: "↩ read"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopeOutline}, section: "Outline (T)", what: "close", foot: "esc cancel"},
	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeTurn}, section: "Outline (T)", what: "in the pager: scroll a line", foot: "j/k scroll"},
	{show: "space/f pgdown", keys: []string{"space", "f", "pgdown"}, scopes: []keyScope{scopeTurn}, section: "Outline (T)", what: "in the pager: a page down", foot: "space/b page"},
	{show: "b pgup", keys: []string{"b", "pgup"}, scopes: []keyScope{scopeTurn}, section: "Outline (T)", what: "in the pager: a page up"},
	{show: "g/G", keys: []string{"g", "G"}, scopes: []keyScope{scopeTurn}, section: "Outline (T)", what: "in the pager: top / end", foot: "g/G top/end"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopeTurn}, section: "Outline (T)", what: "in the pager: back to the outline", foot: "esc back to the outline"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeTasks}, section: "Tasks (L)", what: "scroll a line, when the list is taller than the pane", foot: "↑/↓ scroll"},
	{show: "esc/L/q", keys: []string{"esc", "L", "q"}, scopes: []keyScope{scopeTasks}, section: "Tasks (L)", what: "close", foot: "esc close"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeWalk}, section: "Tool calls (O)", what: "the previous / next call or command run (3 or more calls that are not edits are one node), finished step of the running turn or ended thought; the pane follows the cursor", foot: "↑/↓ call"},
	{show: "enter l/→", keys: []string{"enter", "l", "right"}, scopes: []keyScope{scopeWalk}, section: "Tool calls (O)", what: "open the call: a command shows its $ lines and facts, then the last 10 lines of output under it (“… n more” above them); on an open call with more, the whole output in the pager; enter closes an open one that has no more; on a command run or a step, its calls come into view, on a thought all of it (enter again closes it)", foot: "enter/→ open"},
	{show: "h/←", keys: []string{"h", "left"}, scopes: []keyScope{scopeWalk}, section: "Tool calls (O)", what: "close the call's output (a failed command's card stays closed); on a call already closed, up to its command run or step; on a run, a step or a thought, close it", foot: "← close"},
	{show: "O", keys: []string{"O"}, scopes: []keyScope{scopeWalk}, section: "Tool calls (O)", what: "open every step, command run, thought and call's output; again, close them all", foot: "O all"},
	{show: "y", keys: []string{"y"}, scopes: []keyScope{scopeWalk}, section: "Tool calls (O)", what: "copy the call's whole command; on a command run or a step, its commands one per line (OSC 52, through the terminal)", foot: "y command"},
	{show: "Y", keys: []string{"Y"}, scopes: []keyScope{scopeWalk}, section: "Tool calls (O)", what: "copy the call's output (OSC 52)", foot: "Y output"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopeWalk}, section: "Tool calls (O)", what: "leave the walk; the outputs opened stay open", foot: "esc leave"},
	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeOutput}, section: "Tool output (O)", what: "scroll a line", foot: "j/k scroll"},
	{show: "space/f pgdown", keys: []string{"space", "f", "pgdown"}, scopes: []keyScope{scopeOutput}, section: "Tool output (O)", what: "a page down", foot: "space/b page"},
	{show: "b pgup", keys: []string{"b", "pgup"}, scopes: []keyScope{scopeOutput}, section: "Tool output (O)", what: "a page up"},
	{show: "g/G", keys: []string{"g", "G"}, scopes: []keyScope{scopeOutput}, section: "Tool output (O)", what: "top / end", foot: "g/G top/end"},
	{show: "y", keys: []string{"y"}, scopes: []keyScope{scopeOutput}, section: "Tool output (O)", what: "copy the whole output (OSC 52, through the terminal)", foot: "y copy"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopeOutput}, section: "Tool output (O)", what: "close the pager; the walk goes on", foot: "q/esc close"},

	{show: "1–4", keys: []string{"1", "2", "3", "4"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "answer the request with that option, by its kind: Exit Plan keeping approvals on, the ones that turn them off (they ask first where the project asks for approvals), Keep Planning; read-only once decided", foot: "1–4 pick"},
	{show: "x", keys: []string{"x"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "send the plan back: Keep Planning, with a reason the agent gets as a prompt (enter sends, esc cancels; an empty reason sends none)", foot: "x send back with a reason"},
	{show: "enter", keys: []string{"enter"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "in the reason line: send it; in the pager itself it does nothing"},
	{show: "p", keys: []string{"p"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "close the pager and write to the agent (Antigravity waits for the reply to its plan)", foot: "p reply"},
	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "scroll a line", foot: "j/k scroll"},
	{show: "space/f pgdown", keys: []string{"space", "f", "pgdown"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "a page down", foot: "space/b page"},
	{show: "b pgup", keys: []string{"b", "pgup"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "a page up"},
	{show: "g/G", keys: []string{"g", "G"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "top / end", foot: "g/G top/end"},
	{show: "esc/q", keys: []string{"esc", "q"}, scopes: []keyScope{scopePlan}, section: "Plan (i)", what: "close the pager and decide nothing", foot: "q/esc close"},

	{show: "j/k ↑/↓", keys: []string{"j", "k", "down", "up"}, scopes: []keyScope{scopeHelp}, section: "Help", what: "scroll a line, when help is taller than the terminal", foot: "j/k scroll"},
	{show: "space/f pgdown", keys: []string{"space", "f", "pgdown"}, scopes: []keyScope{scopeHelp}, section: "Help", what: "a page down", foot: "space/b page"},
	{show: "b pgup", keys: []string{"b", "pgup"}, scopes: []keyScope{scopeHelp}, section: "Help", what: "a page up"},
	{show: "g/G", keys: []string{"g", "G"}, scopes: []keyScope{scopeHelp}, section: "Help", what: "top / end", foot: "g/G top/end"},
	{show: "esc/q/?", keys: []string{"esc", "q", "?"}, scopes: []keyScope{scopeHelp}, section: "Help", what: "close the help; so does any other key", foot: "? or esc closes"},
}

// hint is a footer's hint from the table: the row's own, or its key with
// another word ("p answer" where the row says "p prompt"). The first row
// of the scope that has the key and a hint counts; TestHintsHaveRows
// checks every call.
func hint(sc keyScope, key string, word ...string) string {
	for _, r := range keyTable {
		if r.foot == "" || !r.in(sc) || !r.has(key) {
			continue
		}
		if len(word) == 0 {
			return r.foot
		}
		k, _, _ := strings.Cut(r.foot, " ")
		return k + " " + strings.Join(word, " ")
	}
	return key + " " + strings.Join(word, " ")
}

func (r keyRow) in(sc keyScope) bool {
	for _, s := range r.scopes {
		if s == sc {
			return true
		}
	}
	return false
}

func (r keyRow) has(key string) bool {
	for _, k := range r.keys {
		if k == key {
			return true
		}
	}
	return false
}

// where names the row's scopes: "Inbox, Board".
func (r keyRow) where() string {
	var out []string
	for _, s := range r.scopes {
		out = append(out, string(s))
	}
	return strings.Join(out, ", ")
}

// keySections is the table's sections in order.
func keySections() []string {
	var out []string
	for _, r := range keyTable {
		if len(out) == 0 || out[len(out)-1] != r.section {
			out = append(out, r.section)
		}
	}
	return out
}

// editorAvailable is whether o can open an editor: the daemon found one, or
// it is too old to say (the CLI then still tries VS Code).
func (m *Model) editorAvailable() bool {
	return m.remote() || m.editor == nil || m.editor.Available // remote: o prints the host path
}

// hiddenRow is a row help leaves out for this model: o without an editor.
func (m *Model) hiddenRow(r keyRow) bool { return r.editor && !m.editorAvailable() }
