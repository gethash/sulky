# The app's keys

Every menu item, ⌘ shortcut and single key of the macOS app comes from one register, `AppCommand.all` in [`macos/Sulky/Commands/Registry.swift`](../../macos/Sulky/Commands/Registry.swift). This file lists it. `HelpOverlayTests.keyReferenceMatchesRegister` (`macos/SulkyTests/HelpOverlayTests.swift`) reads it and fails when a register table here differs from the register: a command missing or listed twice, another shortcut, key, scope, title or help text, or a command under the wrong heading. Change the register first, then this file.

Columns of the register tables:

- **Shortcut:** the shortcut as the menus show it, modifiers in the order ⌃⌥⇧⌘.
- **Key:** the single key, taken where focus is on a list, a card, the transcript or the peek, never in a text field, and only while Settings › Keyboard leaves single keys on.
- **Scope:** where the shortcut and the key act. `main` is the main window; a narrower scope wins over `main` for a key both have (`x` is Stop Subagent on a row of the Subagents list, Deny elsewhere; ⌘↩ widens a subagent's lane while the lane or a subagent's head has focus, Allow Once elsewhere). Commands that share a shortcut have one menu item, which routes by scope.
- **Title:** the menu item (or, outside the menus, the command palette and Settings › Keyboard).
- **Help:** what the help overlay says after the key; `–` keeps the command out of it.

## Help overlay

`?` or ⌘/ shows these rows over the window, in four groups (`HelpGroup`), in this order. A row's key is the single key while single keys are on, else the ⌘ shortcut; a row with neither leaves the overlay. Four rows show their shortcut always: ⌃1–4 stands for the four splits, ⌘I is Show Agent, the Agent chip, Stop Subagent's `x` acts only on a row of the Subagents list, and ⌥⌘I shows or hides the files sidebar.

| Group | Key | Single keys off | Says | Command |
|---|---|---|---|---|
| Attention | n | ⌘J | next waiting | nextWaiting |
| Attention | a | ⌘↩ | allow once | allowOnce |
| Attention | A | ⇧⌘↩ | always allow | allowAlways |
| Attention | x | ⌘⌫ | deny | deny |
| Attention | p | ⌘R | reply | reply |
| Triage | Space | ⌘Y | peek | peek |
| Triage | z | – | snooze | snooze |
| Triage | e | ⌃⌘E | acknowledge | acknowledge |
| Triage | ⌃1–4 | ⌃1–4 | splits | splitAll |
| Agent | c | ⌘. | cancel turn | cancelTurn |
| Agent | s | ⌥⌘. | stop agent | stopSession |
| Agent | H | ⇧⌘H | hand off | handOff |
| Agent | R | ⇧⌘R | reclaim | reclaim |
| Agent | ⌘I | ⌘I | agent | sessionInfo |
| Agent | v | – | subagents | showSubagents |
| Agent | ⇧⌘. | ⇧⌘. | stop subagent | stopSubagent |
| Workspace | N | ⌘N | new | newWorkspace |
| Workspace | d | ⌘D | diff | diff |
| Workspace | C | ⇧⌘C | commit | commit |
| Workspace | P | ⇧⌘P | push and PR | push |
| Workspace | u | ⇧⌘U | rerun setup | rerunSetup |
| Workspace | ⌥⌘I | ⌥⌘I | files | toggleFiles |

## Menus

In the menu bar, in the register's order. The Workspace menu has two parts: the agent's commands, then the workspace's.

### sulky menu

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| about | – | – | main | About sulky | – |
| checkForUpdates | – | – | main | Check for Updates… | – |
| settings | ⌘, | – | main | Settings… | – |
| installCLI | – | – | main | Install Command Line Tool… | – |
| restartDaemon | – | – | main | Restart Daemon | – |
| uninstall | – | – | main | Uninstall sulky… | – |
| quit | ⌘Q | – | main | Quit sulky | – |
| quitAndStopDaemon | ⌥⌘Q | – | main | Quit and Stop Daemon | – |

### File menu

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| newWorkspace | ⌘N | N | main | New Workspace… | new |
| newProject | ⇧⌘N | – | main | New Project… | – |
| choosePlace | ⌥⌘P | – | main | Choose Place… | – |
| closeFileTab | – | – | main | Close Tab | – |

### View menu

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| showInbox | ⌘1 | – | main | Inbox | – |
| showBoard | ⌘2 | – | main | Board | – |
| showGit | ⌘3 | – | main | Git | – |
| showActivity | ⌘4 | – | main | Activity | – |
| previousTab | ⇧⌘[ | – | main | Show Previous View | – |
| nextTab | ⇧⌘] | – | main | Show Next View | – |
| toggleFiles | ⌥⌘I | – | main | Show Files | files |
| filesLensChanged | ⌥⌘1 | 1 | files | Changes | – |
| filesLensAgent | ⌥⌘2 | 2 | files | Files the Agent Saw | – |
| filesLensAll | ⌥⌘3 | 3 | files | All Files | – |
| filesLensSearch | ⌥⌘4 | 4 | files | Search Results | – |
| filterAgentFiles | ⌥⌘F | – | main | Filter Files the Agent Saw… | – |
| showFiles | ⇧⌘E | – | main | Focus the File Tree | – |
| searchInFiles | ⇧⌘F | – | main | Search in Files… | – |
| nextSearchHit | ⌃⌘G | – | main | Next Search Result | – |
| previousSearchHit | ⌃⇧⌘G | – | main | Previous Search Result | – |
| showSession | – | – | main | Show Chat | – |
| commandPalette | ⌘K | / | main | Command Palette… | – |
| search | ⌘F | – | main | Search Transcripts | – |
| previousPrompt | ⌥⌘↑ | – | transcript | Previous Prompt | – |
| nextPrompt | ⌥⌘↓ | – | transcript | Next Prompt | – |
| expandToolOutput | ⌥⌘O | – | main | Expand All Tool Output | – |
| terminalDrawer | ⌃` | – | main | Show Terminal | – |
| renameTerminal | – | e | terminalStrip | Rename Terminal… | – |
| closeTerminal | – | x | terminalStrip | Close Terminal | – |
| footDetails | ⌃⌘U | – | main | Show Usage Details | – |
| showSummaries | – | – | main | Show Summaries | – |

### Go menu

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| openAnyFile | ⌘P | – | main | Open File… | – |
| nextWaiting | ⌘J | n | main | Next Waiting Item | next waiting |
| projectDetail | ⌘↓ | – | main | Narrow to Project | – |
| back | ⌘[ | – | main | Back | – |
| showOutline | ⇧⌘O | – | transcript | Show Outline | – |

After these, Go › Project lists All Projects and every project, a checkmark on the one Board, Git and Activity are narrowed to, as the toolbar's project pop-up does; its items are the projects of the moment, so they are not in the register. Show Outline lists the transcript's turns (the plan window's headings) for the keyboard: ↑↓ move, ↩ jumps, esc closes; Previous and Next Prompt step between the turns' prompts, as the outline rail's ticks do. Back goes through what the main window showed: each change of view or project, the last 20.

### Workspace menu: the agent

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| allowOnce | ⌘↩ | a | approvalCard | Allow Once | allow once |
| allowAlways | ⇧⌘↩ | A | approvalCard | Always Allow | always allow |
| deny | ⌘⌫ | x | approvalCard | Deny | deny |
| denyWithReason | ⌥⌘⌫ | – | approvalCard | Deny with Reason… | – |
| reply | ⌘R | p | main | Reply | reply |
| removeQueued | ⌘⌫ | – | queuedLine | Remove Queued Prompt | – |
| cancelTurn | ⌘. | c | main | Cancel Turn | cancel turn |
| attach | ⇧⌘A | – | main | Attach… | – |
| dictate | ⇧⌘D | – | main | Dictate | – |
| stopSession | ⌥⌘. | s | main | Stop Agent | stop agent |
| handOff | ⇧⌘H | H | main | Hand Off | hand off |
| reclaim | ⇧⌘R | R | main | Reclaim | reclaim |
| sessionInfo | ⌘I | i | main | Show Agent | agent |
| showSubagents | – | v | main | Show Subagents | subagents |
| stopSubagent | ⇧⌘. | x | subagentList | Stop Subagent | stop subagent |
| widenLane | ⌘↩ | – | lane | Widen Subagent Lane | – |
| previousSubagent | ⌥↑ | – | main | Previous Subagent | – |
| nextSubagent | ⌥↓ | – | main | Next Subagent | – |
| changeOptions | ⇧⌘M | – | main | Model and Effort… | – |
| rewind | – | – | main | Rewind… | – |
| editInEditor | ⌥⌘E | – | main | Edit in Editor | – |
| showContext | ⌃⌘K | – | main | Show Context | – |
| compactContext | – | – | main | Compact Context | – |
| sendAtReset | – | – | main | Send at Reset… | – |
| sendAnswer | – | – | main | Send Answer | – |
| skipQuestion | – | x | questionCard | Skip Question | – |

### Inbox menu

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| peek | ⌘Y | Space | main | Peek | peek |
| splitAll | ⌃1 | – | main | All | splits |
| splitApprove | ⌃2 | – | main | Approve | – |
| splitAsk | ⌃3 | – | main | Ask | – |
| splitReview | ⌃4 | – | main | Review | – |
| snooze | – | z | main | Snooze… | snooze |
| acknowledge | ⌃⌘E | e | main | Acknowledge | acknowledge |
| sendToAgent | – | b | main | Send to Agent | – |

On a proposed workspace, Acknowledge (and `z` then `e`) opens Decline… with an optional reason for the agent instead of acknowledging the row.

Send to Agent (`b`, also in the peek and in `z`'s menu) is for an agent's pull request proposal whose push origin refused: it tells the proposing agent to pull and propose again. It has no ⌘ shortcut and is on only while the proposal is rejected and not yet sent.

### Workspace menu: the workspace

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| diff | ⌘D | d | main | Diff | diff |
| readPlan | ⌃⌘P | – | main | Read Plan | – |
| showTasks | ⌃⌘L | – | main | Show Tasks | – |
| commit | ⇧⌘C | C | main | Commit… | commit |
| push | ⇧⌘P | P | main | Push and Open Pull Requests… | push and PR |
| fetch | – | – | main | Fetch | – |
| openInEditor | ⌘O | o | main | Open in Editor | – |
| openTerminal | ⌃⌘T | – | main | Open in Terminal | – |
| toggleDevServer | ⌃⌘R | r | main | Start or Stop Dev Server | – |
| rerunSetup | ⇧⌘U | u | main | Rerun Setup | rerun setup |
| rename | – | – | main | Rename… | – |
| useAgentTitle | – | – | main | Use the Agent's Title | – |
| archive | ⌘⌫ | – | workspace | Archive… | – |
| restore | – | – | main | Restore… | – |
| prune | – | – | main | Prune… | – |
| copyPath | ⌥⌘C | – | main | Copy Path | – |

### Window menu

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| usage | ⌘5 | – | main | Usage… | – |

### Help menu

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| helpOverlay | ⌘/ | ? | main | Keyboard Shortcuts | – |
| openTUI | – | – | main | Open TUI in Terminal | – |
| openLog | – | – | main | Open Log | – |

Settings… reserves ⌘, but is not offered by the register (`ready: false`): SwiftUI's Settings scene brings its own menu item with ⌘,.

## In no menu

Keys inside a field, a card or a window of their own. They show in the command palette and Settings › Keyboard where they have a title there.

### Approve Plan card

The card never takes focus, so its keys reach it from anywhere in the main window while no text field has the cursor; a focused fold row, subagent tile, file row or button keeps Space for itself (`PlanCardKeyRoute`, issue #75).

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| planOption1 | – | 1 | planCard | Plan Option 1 | – |
| planOption2 | – | 2 | planCard | Plan Option 2 | – |
| planOption3 | – | 3 | planCard | Plan Option 3 | – |
| planOption4 | – | 4 | planCard | Plan Option 4 | – |
| readPlanCard | – | Space | planCard | Read Plan | – |

### Question card

An agent's question with choices (board 317). Its keys reach the card the way the Approve Plan card's do (`PlanCardKeyRoute`): `1`–`9` pick an option (toggle it in a multiple choice) and never send; ↑/↓ move the keyboard row, but only when nothing else used them (a list, the transcript), and Space picks it; ⇥ goes into the Other field; ↩ is Send Answer, or Next while more questions follow; `x` is Skip Question. In the Other field ↩ sends as well.

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| questionOption1 | – | 1 | questionCard | Question Option 1 | – |
| questionOption2 | – | 2 | questionCard | Question Option 2 | – |
| questionOption3 | – | 3 | questionCard | Question Option 3 | – |
| questionOption4 | – | 4 | questionCard | Question Option 4 | – |
| questionOption5 | – | 5 | questionCard | Question Option 5 | – |
| questionOption6 | – | 6 | questionCard | Question Option 6 | – |
| questionOption7 | – | 7 | questionCard | Question Option 7 | – |
| questionOption8 | – | 8 | questionCard | Question Option 8 | – |
| questionOption9 | – | 9 | questionCard | Question Option 9 | – |
| questionRowUp | – | ↑ | questionCard | Previous Option | – |
| questionRowDown | – | ↓ | questionCard | Next Option | – |
| toggleQuestionRow | – | Space | questionCard | Pick Option | – |
| questionOtherField | – | ⇥ | questionCard | Other Field | – |

### Composer

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| sendNow | ⌘↩ | – | composer | Send Now | – |
| searchPrompts | ⌃R | – | composer | Search Prompts | – |
| nextStop | ⇧⇥ | – | composer | Next Mode | – |
| previousStop | ⌥⇧⇥ | – | composer | Previous Mode | – |

### Transcript

While the session's transcript shows, whatever has focus but a text field: ⌘↓ at the composer's end, where it would move nothing, goes on to the transcript's end. Narrow to Project keeps the menu item's ⌘↓, the Diff window ⌘↑ and ⌘↓ for its files.

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| transcriptTop | ⌘↑ | – | transcript | Scroll to Top | – |
| transcriptEnd | ⌘↓ | – | transcript | Scroll to End | – |

### Diff window

Jump to Turn's ⌘T also acts in the main window while History's or the Timeline's list has focus: on the selected commit's or edit's turn.

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| diffLastTurn | ⌃⌘1 | 1 | diff | Last Turn | – |
| diffSession | ⌃⌘2 | 2 | diff | All Turns | – |
| diffBranch | ⌃⌘3 | 3 | diff | Branch | – |
| diffUncommitted | ⌃⌘4 | 4 | diff | Uncommitted | – |
| previousTurn | ⌥⌘↑ | – | diff | Previous Turn | – |
| nextTurn | ⌥⌘↓ | – | diff | Next Turn | – |
| refreshDiff | ⌥⌘R | r | diff | Refresh | – |
| nextFile | ⌘↓ | ] | diff | Next File | – |
| previousFile | ⌘↑ | [ | diff | Previous File | – |
| unifiedDiff | ⌥⌘U | – | diff | Unified | – |
| splitDiff | ⌥⌘S | – | diff | Split | – |
| wrapLines | ⌥⌘L | w | diff | Wrap Lines | – |
| hideWhitespace | ⌃⌘W | – | diff | Hide Whitespace | – |
| moreContext | ⌥⌘X | e | diff | More Context | – |
| defaultContext | – | – | diff | Default Context | – |
| commentLines | ⌥↩ | – | diff | Comment on Lines | – |
| sendComments | ⌘↩ | – | diff | Send as One Prompt | – |
| jumpToTurn | ⌘T | t | diff | Jump to Turn | – |

### Peek

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| peekNext | – | ↓ | peek | Next Ask | – |
| peekPrevious | – | ↑ | peek | Previous Ask | – |
| peekPick | – | 1 | peek | Pick Suggested Reply | – |
| peekCopySuggestion | – | ⇥ | peek | Edit Suggestion | – |
| peekSend | ⌘↩ | – | peek | Send and Open | – |

### Suggested rule

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| createRule | ⌘↩ | – | suggestedRule | Create Rule | – |
| editRule | ⌥⌘↩ | – | suggestedRule | Edit Pattern… | – |

### Files

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| addFileReference | ⌥↩ | – | files | Add to Prompt | – |

### Subagents list

The Subagents popover takes `L` itself, as it takes `x` (Stop Subagent, above); the palette's entry switches the view and opens the popover.

| Command | Shortcut | Key | Scope | Title | Help |
|---|---|---|---|---|---|
| subagentsView | – | L | subagentList | Subagents as List or Timeline | – |

## Keys outside the register

These keys are handled by the view they act in, not by the register, so the test above does not check them.

| Keys | Where | Action |
|---|---|---|
| ⌃⌥⌘N | anywhere on the Mac | brings the main window forward on the next waiting item (Settings › Keyboard changes it) |
| ↩ | composer | send; queued while a turn runs, held while rate limited; while the agent is stalled: stop the turn and send; while creating a workspace: create it |
| ⇧↩, ⌥↩ | composer | new line (⌥↩ in the `@` list: reference the folder) |
| Esc | composer | close a list, leave a ! or # line or the wait for a Deny with Reason, else interrupt the turn |
| Esc Esc | composer | Rewind… |
| ↑ / ↓ | composer, caret on the first / last line | the last queued prompt, else your earlier prompts |
| ⇥ | composer | complete |
| / @ ! # | composer, at the start of a word | slash commands; references; a command in a terminal of its own; a note for the agent's instructions file |
| ⌃B | composer, while a ! command runs | leave the command in the terminal drawer |
| ⌃⇥ / ⌃⇧⇥ | composer | next view (the terminal strip when it has tabs) / previous view |
| ⇥ | transcript | into the terminal strip |
| → / ←, ↩ or Space | a finished turn's “Worked” row in the transcript | open / close its steps; ↩ and Space switch |
| → / ←, ↩ | a subagent's head on a trail | open / close its calls; open its lane beside the transcript |
| Space | a subagent's head, a strip tile, a row of the Subagents popover | Quick Look: its task, last calls and newest message; Space again closes it |
| ↩, ⌘↩, Esc | a subagent's Quick Look | open its lane; open it widened; close |
| ← / →, ↩ | the strip of subagents above the cards | move between tiles; open the subagent in its lane |
| Esc | a subagent's lane or its rail | close the lane; a nested one: back to its parent's |
| ⌥↑ / ⌥↓ | composer and other text fields | the text's (by paragraph), not Previous / Next Subagent |
| ← → | terminal strip | move between tabs |
| ↩ | terminal strip | open the drawer on the tab |
| Esc, ⇧⇥ | terminal strip | back to the composer |
| ⌘W | terminal strip | Close Terminal |
| ⌘W | a file tab in front of Chat (main window) | Close Tab; otherwise ⌘W closes the window |
| Esc | a file tab's preview or patch, the files sidebar's tree | back to Chat (Show Chat) |
| click, ↩ / double click | a row of the files sidebar | open as a preview tab beside Chat / open and keep the tab |
| Space | a file's row of the files sidebar (every lens) | Quick Look; Space again closes it |
| ↑ / ↓, → / ← | History under the Changes lens | move; open / close a commit into its files (← on a file: back to its commit) |
| click, ↩ | History: a commit, a file of an open commit, the working tree's row, “Load 50 more” | open or close the commit; the file's patch in that commit as a tab (a double click keeps it); the first uncommitted file; the next page |
| ⌥↩ | History: a file of an open commit | Add to Prompt |
| ⌘C | History | Copy Hash of the selected commit; on a file of an open commit, its path |
| ⌘T, a click on a session's badge | History, the Timeline | Jump to Turn (not while that turn runs) |
| ↑ / ↓ | the Timeline under the All lens | move |
| ↩, double click | the Timeline: an entry | Diff with Previous, as a tab (an edit: not while its turn runs); on “Load 50 more”, the next page |
| ⌥↩ | the Timeline | the file as a reference in the prompt |
| ⌘C | the Timeline: a commit | Copy Hash |
| Esc | History, the Timeline, with a tab in front | back to Chat |
| ⌃⇥ / ⌃⇧⇥ | terminal drawer | next / previous terminal |
| ⌘K | terminal drawer | clear |
| → / ← | sidebar | unfold / fold a project; on a workspace ← goes to its project |
| Space | sidebar, on a project | fold or unfold it (elsewhere Space is Peek) |
| ↩ | sidebar | on a project: open its folder (main's view in the Inbox; the selection stays on the project row; ⌘↓ is Narrow to Project, the Board narrowed to it); on a row its conversation and the composer |
| ← → or ↩ (Space with single keys on) | Needs you: a planner's group row | fold / unfold it; ↑ ↓ skip a folded group's children, ← on a child folds the group and selects its row |
| Esc | Board, Git or Activity narrowed to a project | every project again |
| ↑ / ↓, ↩, → / ←, Esc | Subagents popover (`v`), list or timeline | move; open the subagent in its lane (a click on a timeline tick: at that step; the agent's row: its transcript); fold a level (list only); close |
| ↑ / ↓, ↩, Esc | Started list (the Started chip's popover) | move; open the workspace (a proposal: its card in this workspace); close |
| ⌃⌘S | Usage window | hide / show its sidebar |
