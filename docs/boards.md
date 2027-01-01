# Board index

Every board on the canvas **sulky - Mac boards** has a three-digit number: the chapter times 100 plus its place in the chapter. Board 412 is the twelfth board of chapter 4. The number is the board's name everywhere: in plans, messages and commit messages, in cross-references between boards, in the design systems' documents and in the app gallery's scene ids (`412-usage-window`, variants `412-usage-window-two`).

- **A new board** takes the next free number in its chapter. Its file is `project/<number>-<slug>.dc.html`, its canvas title starts with `<number> · `, and its head's `bd-flow` line names the number and the chapter.
- **No letter suffixes**, and a number is never reused, not even after its board is removed.
- **Before 2026-12-22** boards had ids such as `15k` or `48h`. Each board's head still names its old id ("was 15k"), and the table below maps both ways, so older commit messages and notes stay findable. The old and the new numbers overlap: old board 113 is not board 113.

The TUI boards are chapter 9; the TUI walkthrough (**sulky - TUI boards**) shows the gallery's screens. The board-number rule for scene ids above is the app gallery's: the TUI gallery's scenes keep their descriptive ids (`overview-review`, `plan-pager-confirm`), and only scenes made for a board since 2026-12-22 start with its number (`930-outline-heading`).


## 0 · Overview

| Board | Title | Was |
|---|---|---|
| 000 | Overview | — |
| 001 | Sculptor and sulky: where we stand, what to learn | 111 |

## 1 · System: install, menu bar, notifications, errors

| Board | Title | Was |
|---|---|---|
| 101 | Register the daemon | 01 |
| 102 | Read PATH, write [daemon] path, offer the CLI | 02-path |
| 103 | Ask for notifications | 02-alerts |
| 104 | system.check as a doctor | 03 |
| 105 | Take over an old sulky install | 04 |
| 106 | Quit, update and uninstall | 08 |
| 107 | About sulky | 08b |
| 108 | Menu bar extra | 05 |
| 109 | The menu bar meter | 05b |
| 110 | Notifications with buttons | 06 |
| 111 | Quiet notifications | 07 |
| 112 | Ambient: the panel and the digest | 07b |
| 113 | Connecting, daemon not reachable, version mismatch | 60 |
| 114 | Errors and refusals in place | 61 |
| 115 | Connecting to a remote daemon: host key, refused key, security key | — |
| 116 | The daemon’s log in a window, for a daemon on another machine | — |
| 117 | Set up or update sulky on a host: the steps, progress, errors | — |

## 2 · Main window: inbox, sidebar, board, triage

| Board | Title | Was |
|---|---|---|
| 201 | Inbox and workspace – light | 10 |
| 202 | Inbox and workspace – dark | 11 |
| 203 | Sidebar: groups, and the order of projects and workspaces | 10b |
| 204 | Sidebar: drag to reorder, group and name | 10c |
| 205 | The project row is the folder: “Your folder” only once an agent has talked there | 10d |
| 206 | Rows that carry facts: one slot, the most useful thing first | 10e |
| 207 | Board view | 12 |
| 208 | Triage: answer, next, reply | 13 |
| 209 | Board, narrowed to a project | 14 |
| 210 | Moving around: the view and the scope change apart | 14b |
| 211 | Project order everywhere: the scope pop-up and the Board | 14c |
| 212 | Peek and reply | 16 |
| 213 | Triage: splits, snooze, acknowledge, rules | 17 |
| 214 | All caught up | 18 |
| 215 | Sidebar: + on every project (open idea) | 110 |
| 216 | Inbox: a planner’s started workspaces in one row | — |

## 3 · Transcript & agents

| Board | Title | Was |
|---|---|---|
| 301 | Markdown in the transcript | 15e |
| 302 | The activity block and its dot display | 15f |
| 303 | The dots react | 15g |
| 304 | Tool output per call: click a row, copy what you need | 15h |
| 305 | Command runs: a run of calls folds into one node | 15i |
| 306 | An opened command: IN, OUT and its facts | 15j |
| 307 | Steps in the running turn, paths and spacing | 15k |
| 308 | One workspace, several runs; a title you can rename | 15b |
| 309 | Subagents: the trail, the list, one subagent's lane | 15 |
| 310 | Subagents beside the transcript: the live strip and lanes | 15c |
| 311 | Subagents over time: the Timeline | 15d |
| 312 | Pull request proposals: open or decline | 19 |
| 313 | Workspace proposals: start or decline | 19b |
| 314 | What an agent started: the Started list, Started by | 19c |
| 315 | Start all of a planner’s proposals at once | — |
| 316 | The outline: a rail of turns, a list to jump | — |
| 317 | Questions with choices: the card above the composer | — |
| 318 | A question in the inbox, the peek, the Board and a notification | — |
| 319 | Who asks: an MCP server, Claude Code, a page to open | — |

## 4 · Composer, harnesses & money

| Board | Title | Was |
|---|---|---|
| 401 | Composer: everything the terminal does | 39 |
| 402 | Composer: parity with the Claude terminal | 39b |
| 403 | ⇧⇥ modes: one ring for every harness | 39c |
| 404 | Attachments, commands and the title | 35 |
| 405 | Dictate a prompt | 35b |
| 406 | Context in the composer: the ring, Compact and the popover | 36 |
| 407 | Model, mode, effort and approvals off | 32 |
| 408 | Approve Plan: four named options | 33 |
| 409 | The plan window: read the plan, then decide | 33b |
| 410 | Rate limit and stalled | 31 |
| 411 | Context across workspaces | 34 |
| 412 | Usage window | 37 |
| 413 | Money, models and alerts | 38 |
| 414 | Tasks: the agent’s checklist in the header | — |

## 5 · Workspace lifecycle

| Board | Title | Was |
|---|---|---|
| 501 | New workspace: start it now, the prompt can wait | 20 |
| 502 | Where a new workspace works: the place chip | 20b |
| 503 | Naming the branch: the place menu’s Branch field | 20e |
| 504 | Direct workspaces sharing the project folder | 20c |
| 505 | A repo without commits: Direct until the first commit | 20d |
| 506 | Where you create: workspaces and projects | 26 |
| 507 | Setup running and failed | 21 |
| 508 | Dev server, terminals, VS Code | 22 |
| 509 | Terminals: the strip and the drawer | 22b |
| 510 | The terminal drawer: full width, maximized | 22c |
| 511 | Open in Editor: found, not found, remote | 22d |
| 512 | Hand off and reclaim | 23 |
| 513 | Archive, with refusals and Force | 24 |
| 514 | Archive in one move when it is safe, the sheet when it is not | 24g |
| 515 | Archive several workspaces at once | 24e |
| 516 | Clear the folder conversation: the folder stays as it was | 24d |
| 517 | Archived workspace: its history | 24b |
| 518 | Restore: the branch back, a fresh agent | 24c |
| 519 | Purge several archives at once | 24f |
| 520 | Prune: report first, then apply – and purge old archives | 25 |
| 521 | New workspace in several projects: one prompt, one list, one result | — |
| 522 | A new project on another machine: path completion and Clone from URL | — |
| 523 | Ports, editors and Hand Off on another machine | — |

## 6 · Files & git sidebar

| Board | Title | Was |
|---|---|---|
| 601 | Three columns: projects, workspace, files and git | 48 |
| 602 | Changes: git in the sidebar | 48b |
| 603 | Agent: what it read and touched | 48c |
| 604 | All: the tree, a file as a tab | 46 |
| 605 | Hidden and narrow: the chips stay the summary | 48d |
| 606 | Search: a lens for what is inside the files | 48e |
| 607 | One grid for every lens | 48f |
| 608 | History: the branch as a graph, each commit with its agent | 48g |
| 609 | Commit card: the whole commit when the pointer rests on it | 48h |
| 610 | Timeline: one file’s commits and agent edits | 46b |
| 611 | Files on another machine: Quick Look, Save a Copy, drag out, images, links | — |

## 7 · Git & diff

| Board | Title | Was |
|---|---|---|
| 701 | Git, narrowed to a project | 40 |
| 702 | Git across every project | 40b |
| 703 | Fetch and origin moved: every state | 40c |
| 704 | Changes per repo, unified diff | 41 |
| 705 | Diff view options: wrap, whitespace, context | 41b |
| 706 | Split diff, word marks and comments to the agent | 42 |
| 707 | Commit, push, pull request | 43 |
| 708 | Overlaps before they become conflicts | 44 |
| 709 | Hunk ↔ the turn that produced it | 45 |
| 710 | Turns: rail, four scopes, comment tray | 47 |

## 8 · Settings, search, help & languages

| Board | Title | Was |
|---|---|---|
| 801 | Projects | 50 |
| 802 | Harnesses | 51 |
| 803 | Approval policies | 52 |
| 804 | Notifications | 53 |
| 805 | Daemon: own or external over SSH | 54 |
| 806 | Keyboard | 55 |
| 807 | Search across workspaces | 70 |
| 808 | Command palette and Quick Open: one panel, one place | 74 |
| 809 | Help as an overlay | 72 |
| 810 | Activity, narrowed to a project: the tape | 73 |
| 811 | Activity across every project | 73b |
| 812 | Terminals and dev servers on the board | 71 |
| 813 | Inbox and workspace – English | 80 |
| 814 | Inbox and workspace – German | 81 |
| 815 | Inbox and workspace – Double-length pseudo-locale | 82 |

## 9 · TUI

| Board | Title | Was |
|---|---|---|
| 901 | Needs you, Projects and the pane | 90 |
| 902 | The pane: chip line, step trail, subagents | 91 |
| 903 | TUI: one view line, a project narrows | 102 |
| 904 | TUI Board: a narrowed project’s panes, or the most urgent across every project | 95 |
| 905 | TUI Projects: the person's order and groups | 112 |
| 906 | ?: help over the view | 101 |
| 907 | N: a new workspace in one small form | 92 |
| 908 | Direct workspaces sharing the project folder | 96 |
| 909 | N in a repo without commits: direct, and why | 115 |
| 910 | t: the terminal picker | 93 |
| 911 | Markdown in an agent message | 107 |
| 912 | O: walk the calls, enter opens a call's output | 114 |
| 913 | Command runs in the TUI: one node, enter opens it | 117 |
| 914 | Steps in the running turn in the TUI: a step is one dim node, one blank row between steps | 118 |
| 915 | v: the subagent list and one subagent | 94 |
| 916 | Subagents beside the pane: the split, the strip line, the timeline | 94b |
| 917 | A planning agent proposes a workspace | 97 |
| 918 | The planner and the workspaces it started | 98 |
| 919 | i: read the plan, then decide | 108 |
| 920 | z: rewind to before a prompt | 99 |
| 921 | d: the diff by turn, on a turn rail | 100 |
| 922 | TUI Git: every branch, narrowed or across every project | 103 |
| 923 | h and l in the diff view: History and a file’s Timeline | 109 |
| 924 | TUI Activity: the tape in text, narrowed or across every project | 104 |
| 925 | w: archive any workspace, after a dry run | 105 |
| 926 | Archived workspaces: the archived line, the history, R restore | 106 |
| 927 | W: prune, and purge old archives, from the TUI | 116 |
| 928 | N: one prompt in several projects, a group or the marked ones | — |
| 929 | Needs you: a planner’s started workspaces in one line | — |
| 930 | T: the outline, a turn to read | — |
| 931 | a: answer a question in a small form | — |
| 932 | On another machine: the header, o, attachments, offline | — |
| 933 | m: project options | — |
| 934 | ⇧⇥: the stop switch | — |
| 935 | H, R, s: hand off, reclaim, stop | — |
| 936 | L: the agent’s tasks | — |
| 937 | Who asks in the TUI: an MCP server, a yes/no, a page to open | — |

Removed on 2026-12-22, because what they drafted is built: 30 (Start an agent, merged into board 501) and 113 (the bottom of the session, before and after; the result is on board 201 and the boards it lists).
