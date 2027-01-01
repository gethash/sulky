import AppKit
import SulkyKit
import SwiftUI

/// The registry assigns shortcuts to commands and their focus scopes.
/// Reserved commands are marked ready: false.
extension AppCommand {
    // One list per menu, joined: as one literal the registry took the
    // type checker too long. The order is the menus' order.
    static let all: [AppCommand] = [appMenu, fileMenu, viewMenu, goMenu, sessionMenu, planCardCommands, questionCardCommands, inboxMenu, workspaceMenu, windowMenu, helpMenu, diffWindowCommands, peekCommands, suggestedRuleCommands].flatMap { $0 }

    // MARK: sulky menu
    private static let appMenu: [AppCommand] = [
        AppCommand(id: .about, title: LocalizedStringResource("About sulky", comment: "Menu"), menu: .app,
                   perform: { $0.openAboutWindow?() }),
        // Sparkle: release builds only, no key (Sparkle's own
        // apps leave it without one, and the keyboard tables name none).
        AppCommand(id: .checkForUpdates, title: LocalizedStringResource("Check for Updates…", comment: "Menu"), menu: .app,
                   isEnabled: { _ in AppUpdater.shared.canCheck }, perform: { _ in AppUpdater.shared.checkForUpdates() }),
        AppCommand(id: .settings, title: LocalizedStringResource("Settings…", comment: "Menu"), shortcut: Shortcut(","), menu: .app, ready: false),
        AppCommand(id: .installCLI, title: LocalizedStringResource("Install Command Line Tool…", comment: "Menu"), symbol: "terminal", menu: .app,
                   perform: { $0.installCLI() }),
        AppCommand(id: .restartDaemon, title: LocalizedStringResource("Restart Daemon", comment: "Menu"), menu: .app,
                   isEnabled: { !$0.settings.useExternalDaemon }, perform: { $0.restartDaemon() }),
        AppCommand(id: .uninstall, title: LocalizedStringResource("Uninstall sulky…", comment: "Menu"), symbol: "trash", menu: .app,
                   isEnabled: { !$0.settings.useExternalDaemon }, perform: { m in m.openWindow?(); m.showUninstall = true }),
        AppCommand(id: .quit, title: LocalizedStringResource("Quit sulky", comment: "Menu"), symbol: "power", shortcut: Shortcut("q"), menu: .app,
                   perform: { _ in NSApp.terminate(nil) }),
        AppCommand(id: .quitAndStopDaemon, title: LocalizedStringResource("Quit and Stop Daemon", comment: "Menu: the ⌥ alternate of Quit"), symbol: "power",
                   shortcut: Shortcut("q", [.command, .option]), menu: .app,
                   perform: { model in
                       if !model.settings.useExternalDaemon { DaemonService.stopDaemon() }
                       NSApp.terminate(nil)
                   }),
    ]

    // MARK: File
    private static let fileMenu: [AppCommand] = [
        AppCommand(id: .newWorkspace, title: LocalizedStringResource("New Workspace…", comment: "Menu"), help: HelpRow(.workspace, 1, LocalizedStringResource("new", comment: "Help overlay")),
                   symbol: "plus", shortcut: Shortcut("n"), key: "N", menu: .file,
                   // With no project yet, ⌘N opens New Project (2-window.md › Creating).
                   isEnabled: { $0.isOnline }, perform: { m in
                       if m.projects.isEmpty { m.showNewProject = true; return }
                       // The composer in the session's place, in the
                       // selected workspace's project.
                       m.startCreating()
                   }),
        AppCommand(id: .newProject, title: LocalizedStringResource("New Project…", comment: "Menu"), symbol: "folder.badge.plus",
                   shortcut: Shortcut("n", [.command, .shift]), menu: .file, isEnabled: { $0.isOnline }, perform: { $0.showNewProject = true }),
        // K-Q2: the place chip of New Workspace.
        AppCommand(id: .choosePlace, title: LocalizedStringResource("Choose Place…", comment: "Menu: where a new workspace works (⌥⌘P)"),
                   shortcut: Shortcut("p", [.command, .option]), menu: .file,
                   isEnabled: { $0.creating.map { !$0.noGit } ?? false }, perform: { $0.creating?.placeOpen = true }),
        // ⌘W is the window's (Close, the system's item): while a file tab is
        // in front RoutedKeys gives it to this command instead.
        AppCommand(id: .closeFileTab, title: LocalizedStringResource("Close Tab", comment: "Menu: close the file tab in front (⌘W)"), menu: .file,
                   isEnabled: { $0.fileTabInFront }, perform: { $0.files.closeTab() }),
    ]

    // MARK: View
    private static let viewMenu: [AppCommand] = [
        // The capsule's views; from the Usage or a Diff
        // window ⌘1–⌘4 go back to the main window.
        AppCommand(id: .showInbox, title: LocalizedStringResource("Inbox", comment: "Menu"), shortcut: Shortcut("1"), menu: .view,
                   perform: { m in m.view = .inbox; m.bringMainForward() }),
        AppCommand(id: .showBoard, title: LocalizedStringResource("Board", comment: "Menu"), shortcut: Shortcut("2"), menu: .view,
                   perform: { m in m.view = .board; m.bringMainForward() }),
        AppCommand(id: .showGit, title: LocalizedStringResource("Git", comment: "Menu"), shortcut: Shortcut("3"), menu: .view,
                   perform: { m in m.view = .git; m.bringMainForward() }),
        AppCommand(id: .showActivity, title: LocalizedStringResource("Activity", comment: "Menu"), shortcut: Shortcut("4"), menu: .view,
                   perform: { m in m.view = .activity; m.bringMainForward() }),
        // ⌘[ is Back on the Mac, so the views also step on ⇧⌘[ / ⇧⌘].
        AppCommand(id: .previousTab, title: LocalizedStringResource("Show Previous View", comment: "Menu: the capsule's previous view"),
                   shortcut: Shortcut("[", [.command, .shift]), menu: .view, isEnabled: { $0.keyDiff == nil }, perform: { $0.stepView(-1) }),
        AppCommand(id: .nextTab, title: LocalizedStringResource("Show Next View", comment: "Menu: the capsule's next view"),
                   shortcut: Shortcut("]", [.command, .shift]), menu: .view, isEnabled: { $0.keyDiff == nil }, perform: { $0.stepView(1) }),
        // The files sidebar sits beside Chat and its file tabs. ⌥⌘I toggles
        // it while ⌘I opens the Agent chip.
        AppCommand(id: .toggleFiles, title: LocalizedStringResource("Show Files", comment: "Menu: show the files sidebar (⌥⌘I)"),
                   help: HelpRow(.workspace, 6, LocalizedStringResource("files", comment: "Help overlay: show or hide the files sidebar"), cap: .shortcut),
                   shortcut: Shortcut("i", [.command, .option]), menu: .view,
                   isEnabled: { $0.filesAvailable }, perform: { $0.toggleFilesSidebar() },
                   stateTitle: { $0.filesSidebarOpen ? LocalizedStringResource("Hide Files", comment: "Menu: hide the files sidebar (⌥⌘I)")
                       : LocalizedStringResource("Show Files", comment: "Menu: show the files sidebar (⌥⌘I)") }),
        lens(.changed, LocalizedStringResource("Changes", comment: "Files: the Changes lens (⌥⌘1, key 1)"), key: "1"),
        lens(.agent, LocalizedStringResource("Files the Agent Saw", comment: "Files: the Agent lens (⌥⌘2, key 2)"), key: "2"),
        lens(.all, LocalizedStringResource("All Files", comment: "Files: the All lens (⌥⌘3, key 3)"), key: "3"),
        lens(.search, LocalizedStringResource("Search Results", comment: "Files: the Search lens (⌥⌘4, key 4)"), key: "4"),
        // The Agent lens's filter – everyone, the agent only, one
        // subagent, only what changed since it was read.
        AppCommand(id: .filterAgentFiles, title: LocalizedStringResource("Filter Files the Agent Saw…", comment: "Menu: the Agent lens's filter menu (⌥⌘F)"),
                   shortcut: Shortcut("f", [.command, .option]), menu: .view, isEnabled: { $0.canShowFiles },
                   perform: { $0.openAgentFilter() }),
        // VS Code's Explorer key: opens the sidebar and moves the keys into its tree.
        AppCommand(id: .showFiles, title: LocalizedStringResource("Focus the File Tree", comment: "Menu: the files sidebar's tree takes the keys (⇧⌘E)"),
                   shortcut: Shortcut("e", [.command, .shift]), menu: .view, isEnabled: { $0.canShowFiles }, perform: { $0.focusFileTree() }),
        // ⇧⌘F whenever a workspace is open: the sidebar opens on
        // the Search lens, its field focused with its words selected.
        AppCommand(id: .searchInFiles, title: LocalizedStringResource("Search in Files…", comment: "Menu: ⇧⌘F, whenever a workspace is open"), shortcut: Shortcut("f", [.command, .shift]),
                   menu: .view, isEnabled: { $0.canShowFiles }, perform: { $0.searchInFiles() }),
        // The Search lens's hits from anywhere in the workspace, the preview
        // included; ⌘G stays the preview's own find bar (macOS's Find Next).
        AppCommand(id: .nextSearchHit, title: LocalizedStringResource("Next Search Result", comment: "Menu: the Search lens's next hit (⌃⌘G)"),
                   shortcut: Shortcut("g", [.command, .control]), menu: .view,
                   isEnabled: { $0.canStepSearchHits }, perform: { $0.files.stepHit(1) }),
        AppCommand(id: .previousSearchHit, title: LocalizedStringResource("Previous Search Result", comment: "Menu: the Search lens's previous hit (⌃⇧⌘G)"),
                   shortcut: Shortcut("g", [.command, .control, .shift]), menu: .view,
                   isEnabled: { $0.canStepSearchHits }, perform: { $0.files.stepHit(-1) }),
        // Esc from a tab's preview or the tree (handled there).
        AppCommand(id: .showSession, title: LocalizedStringResource("Show Chat", comment: "Menu: the transcript back in front of the file tabs (Esc)"), menu: .view,
                   isEnabled: { $0.fileTabInFront }, perform: { $0.files.showChat() }),
        AppCommand(id: .openAnyFile, title: LocalizedStringResource("Open File…", comment: "Menu: ⌘P, whenever a workspace is open"), shortcut: Shortcut("p"), menu: .go,
                   isEnabled: { $0.canShowFiles && $0.creating == nil }, perform: { m in m.showFileTabs(); m.files.openQuick() }),
        // ⌥↩ comments in the Diff window, adds to the prompt in Files.
        AppCommand(id: .addFileReference, title: LocalizedStringResource("Add to Prompt", comment: "File tree menu"), shortcut: Shortcut(.return, .option),
                   scope: .files, owner: .commentLines, isEnabled: { $0.fileTabInFront && $0.files.reference != nil }, perform: { $0.files.addReference() }),
        AppCommand(id: .commandPalette, title: LocalizedStringResource("Command Palette…", comment: "Menu"), shortcut: Shortcut("k"), key: "/", menu: .view,
                   perform: { $0.palette.toggle($0) }),
        AppCommand(id: .search, title: LocalizedStringResource("Search Transcripts", comment: "Menu"), symbol: "magnifyingglass", shortcut: Shortcut("f"), menu: .view,
                   perform: { m in
                       // The query filters the Inbox and the Board's cards:
                       // from Git or Activity to the Board, in the same scope.
                       if m.view == .git || m.view == .activity { m.view = .board }
                       Task { @MainActor in NotificationCenter.default.post(name: .focusSearch, object: nil) }
                   }),
        AppCommand(id: .helpOverlay, title: LocalizedStringResource("Keyboard Shortcuts", comment: "Menu: the help overlay"), shortcut: Shortcut("/"), key: "?",
                   menu: .help, perform: { $0.showHelp.toggle() }),
    ]

    // MARK: Go
    private static let goMenu: [AppCommand] = [
        AppCommand(id: .nextWaiting, title: LocalizedStringResource("Next Waiting Item", comment: "Menu"), help: HelpRow(.attention, 1, LocalizedStringResource("next waiting", comment: "Help overlay")),
                   shortcut: Shortcut("j"), key: "n", menu: .go, perform: { $0.nextWaiting() }),
        // Narrows Board, Git and Activity to the selected project row.
        AppCommand(id: .projectDetail, title: LocalizedStringResource("Narrow to Project", comment: "Menu: Board, Git and Activity show only the selected project"), shortcut: Shortcut(.down), menu: .go,
                   isEnabled: { if case .project = $0.selection { return true } else { return false } },
                   perform: { m in
                       // ⌘↓ in a text field moves to its end, as everywhere.
                       if let text = NSApp.keyWindow?.firstResponder as? NSTextView { text.moveToEndOfDocument(nil) } else { m.openProjectDetail() }
                   }),
        // Back through what the main window showed: views and scopes.
        AppCommand(id: .back, title: LocalizedStringResource("Back", comment: "Menu"), shortcut: Shortcut("["), menu: .go,
                   isEnabled: { !$0.backStack.isEmpty && $0.keyDiff == nil }, perform: { $0.goBack() }),
    ]

    // MARK: Session
    private static let sessionMenu: [AppCommand] = [
        AppCommand(id: .allowOnce, title: LocalizedStringResource("Allow Once", comment: "Menu"), help: HelpRow(.attention, 2, LocalizedStringResource("allow once", comment: "Help overlay")),
                   shortcut: Shortcut(.return), key: "a", menu: .session, scope: .approvalCard,
                   isEnabled: { $0.answerableApproval != nil }, perform: { $0.answerShown(Decision.allowOnce) }),
        AppCommand(id: .allowAlways, title: LocalizedStringResource("Always Allow", comment: "Menu"), help: HelpRow(.attention, 3, LocalizedStringResource("always allow", comment: "Help overlay")),
                   shortcut: Shortcut(.return, [.command, .shift]), key: "A", menu: .session, scope: .approvalCard,
                   isEnabled: { $0.answerableApproval != nil }, perform: { $0.answerShown(Decision.allowAlways) }),
        AppCommand(id: .deny, title: LocalizedStringResource("Deny", comment: "Menu"), help: HelpRow(.attention, 4, LocalizedStringResource("deny", comment: "Help overlay")),
                   shortcut: Shortcut(.delete), key: "x", menu: .session, scope: .approvalCard,
                   isEnabled: { $0.answerableApproval != nil }, perform: { $0.answerShown(Decision.rejectOnce) }),
        AppCommand(id: .denyWithReason, title: LocalizedStringResource("Deny with Reason…", comment: "Menu"), shortcut: Shortcut(.delete, [.command, .option]),
                   menu: .session, scope: .approvalCard, isEnabled: { $0.answerableApproval != nil || $0.keyPlan?.canSendBack == true },
                   // In the Plan window: Send Back with Reason….
                   perform: { m in if let p = m.keyPlan { p.beginSendBack() } else { NotificationCenter.default.post(name: .denyWithReason, object: nil) } }),
        AppCommand(id: .reply, title: LocalizedStringResource("Reply", comment: "Menu: focus the composer"), help: HelpRow(.attention, 5, LocalizedStringResource("reply", comment: "Help overlay")),
                   shortcut: Shortcut("r"), key: "p", menu: .session,
                   // In the Plan window (Antigravity): the main window's composer.
                   perform: { m in if let p = m.keyPlan { p.reply() } else { NotificationCenter.default.post(name: .focusComposer, object: nil) } }),
        AppCommand(id: .removeQueued, title: LocalizedStringResource("Remove Queued Prompt", comment: "Menu"), shortcut: Shortcut(.delete), menu: .session,
                   scope: .queuedLine, owner: .deny, isEnabled: { !$0.session.queued.isEmpty },
                   perform: { m in Task { await m.session.unqueue() } }),
        AppCommand(id: .cancelTurn, title: LocalizedStringResource("Cancel Turn", comment: "Menu"), help: HelpRow(.session, 1, LocalizedStringResource("cancel turn", comment: "Help overlay")),
                   symbol: "xmark.circle", shortcut: Shortcut("."), key: "c", menu: .session,
                   isEnabled: { $0.session.session?.state == SessionState.running }, perform: { m in Task { await m.session.cancelTurn() } }),
        AppCommand(id: .attach, title: LocalizedStringResource("Attach…", comment: "Menu"), shortcut: Shortcut("a", [.command, .shift]), menu: .session,
                   perform: { _ in NotificationCenter.default.post(name: .attachToComposer, object: nil) }),
        AppCommand(id: .dictate, title: LocalizedStringResource("Dictate", comment: "Menu"), shortcut: Shortcut("d", [.command, .shift]), menu: .session,
                   isEnabled: { m in
                       if m.peek.isOpen { return m.peek.entry(in: m).map { m.peek.canReply($0) } ?? false }
                       // A handed-off session's field takes nothing.
                       guard m.session.session?.state != SessionState.external else { return false }
                       return m.view == .inbox && m.session.row.map { $0.session != nil || $0.workspace.state == WorkspaceState.ready } ?? false
                   },
                   perform: { _ in NotificationCenter.default.post(name: .toggleDictation, object: nil) }),
        // In the overlay beside Cancel Turn: the other way to end the agent's
        // work, as in the keyboard table's Session group (`s` stop).
        AppCommand(id: .stopSession, title: LocalizedStringResource("Stop Agent", comment: "Menu"),
                   help: HelpRow(.session, 2, LocalizedStringResource("stop agent", comment: "Help overlay")), shortcut: Shortcut(".", [.command, .option]), key: "s",
                   menu: .session, isEnabled: { $0.session.session?.isActive == true }, perform: { m in Task { await m.session.stop() } }),
        AppCommand(id: .handOff, title: LocalizedStringResource("Hand Off", comment: "Menu"), help: HelpRow(.session, 3, LocalizedStringResource("hand off", comment: "Help overlay")),
                   symbol: "arrow.up.forward.app", shortcut: Shortcut("h", [.command, .shift]), key: "H", menu: .session,
                   isEnabled: { $0.session.session?.isActive == true && $0.session.session?.state != SessionState.external },
                   perform: { m in m.session.confirmHandOff() }),
        AppCommand(id: .reclaim, title: LocalizedStringResource("Reclaim", comment: "Menu"), help: HelpRow(.session, 4, LocalizedStringResource("reclaim", comment: "Help overlay")),
                   symbol: "arrow.uturn.backward", shortcut: Shortcut("r", [.command, .shift]), key: "R", menu: .session,
                   isEnabled: { $0.session.session != nil }, perform: { m in Task { await m.session.reclaim() } }),
        // ⌘I opens the Agent chip and v opens Subagents. Branch, pull
        // request and run details open from their chips.
        AppCommand(id: .sessionInfo, title: LocalizedStringResource("Show Agent", comment: "Menu: the Agent chip's popover (⌘I)"), help: HelpRow(.session, 5, LocalizedStringResource("agent", comment: "Help overlay"), cap: .shortcut),
                   shortcut: Shortcut("i"), key: "i", menu: .session,
                   isEnabled: { $0.session.session != nil },
                   perform: { m in m.view = .inbox; m.agentFocusesMenu = false; m.showSubagents = false; m.showAgent.toggle() }),
        AppCommand(id: .showSubagents, title: LocalizedStringResource("Show Subagents", comment: "Menu: the Subagents chip's popover (v)"), help: HelpRow(.session, 6, LocalizedStringResource("subagents", comment: "Help overlay")),
                   key: "v", menu: .session,
                   isEnabled: { !$0.session.subagents.isEmpty },
                   perform: { m in m.view = .inbox; m.showAgent = false; m.showSubagents.toggle() }),
        // One subagent, while the harness can stop it alone; ⇧⌘. beside ⌘.
        // (Cancel Turn) and ⌥⌘. (Stop Agent). `x` only on a focused row of
        // the list; no confirm, the turn goes on. In the overlay as ⇧⌘.:
        // everywhere else `x` is Deny.
        AppCommand(id: .stopSubagent, title: LocalizedStringResource("Stop Subagent", comment: "Menu: stop the selected or focused subagent; the turn goes on"),
                   help: HelpRow(.session, 7, LocalizedStringResource("stop subagent", comment: "Help overlay"), cap: .shortcut),
                   shortcut: Shortcut(".", [.command, .shift]), key: "x", menu: .session, scope: .subagentList,
                   isEnabled: { $0.stopSubagentTarget != nil },
                   perform: { m in if let a = m.stopSubagentTarget { Task { await m.stopSubagent(a) } } }),
        // The Subagents popover as a list or a timeline. `L`
        // acts only in the popover, which takes it itself (as `x`); from
        // the palette it switches and opens the popover. Not in the help
        // overlay: no ⌘ shortcut to show there, and its single key does
        // nothing outside the popover, whose foot names it.
        AppCommand(id: .subagentsView, title: LocalizedStringResource("Subagents as List or Timeline", comment: "Command palette: switch the Subagents popover between its list and its timeline (L)"),
                   key: "L", scope: .subagentList,
                   isEnabled: { !$0.session.subagents.isEmpty },
                   perform: { m in
                       SubagentsView.toggleStored()
                       m.view = .inbox
                       m.showAgent = false
                       m.showSubagents = true
                   },
                   stateTitle: { _ in
                       SubagentsView.stored() == .list
                           ? LocalizedStringResource("Show Subagents as Timeline", comment: "Command palette: the Subagents popover as a timeline (L)")
                           : LocalizedStringResource("Show Subagents as List", comment: "Command palette: the Subagents popover as a list (L)")
                   }),
        // ⌘↩ in a subagent's lane widens it to the chat column
        // and back; on a subagent's head it opens the lane widened. Routed
        // by focus (scope `.lane`), so ⌘↩ stays Allow Once and Send Now
        // everywhere else; the menu item works while a lane is open.
        AppCommand(id: .widenLane, title: LocalizedStringResource("Widen Subagent Lane", comment: "Menu: the subagent's lane at the chat column's width (⌘↩ in the lane)"),
                   shortcut: Shortcut(.return), menu: .session, scope: .lane, owner: .allowOnce,
                   isEnabled: { m in m.view == .inbox && (!m.lanes.isEmpty || m.focusedHead != nil) },
                   perform: { $0.widenLane() },
                   stateTitle: { m in m.lanes.widened
                       ? LocalizedStringResource("Show Subagent Beside the Transcript", comment: "Menu: a widened subagent lane goes back beside the transcript (⌘↩ in the lane)")
                       : LocalizedStringResource("Widen Subagent Lane", comment: "Menu: the subagent's lane at the chat column's width (⌘↩ in the lane)") }),
        // ⌥↑ ⌥↓: the subagent before or after the one in the lane, in the
        // tree's order. Typed in a text field they stay the text's.
        AppCommand(id: .previousSubagent, title: LocalizedStringResource("Previous Subagent", comment: "Menu: the subagent before the one in the lane (⌥↑)"),
                   shortcut: Shortcut(.up, .option), menu: .session,
                   isEnabled: { $0.view == .inbox && $0.canStepLane(-1) }, perform: { $0.stepLane(-1) }),
        AppCommand(id: .nextSubagent, title: LocalizedStringResource("Next Subagent", comment: "Menu: the subagent after the one in the lane (⌥↓)"),
                   shortcut: Shortcut(.down, .option), menu: .session,
                   isEnabled: { $0.view == .inbox && $0.canStepLane(1) }, perform: { $0.stepLane(1) }),
        // ⇧⌘M opens the status line's model and effort menu. The mode ring selects the stop separately.
        AppCommand(id: .changeOptions, title: LocalizedStringResource("Model and Effort…", comment: "Menu: the composer's model and effort menu"), shortcut: Shortcut("m", [.command, .shift]),
                   menu: .session, isEnabled: { $0.session.session?.isActive == true }, perform: { $0.view = .inbox; $0.session.showModelMenu = true }),
        AppCommand(id: .rewind, title: LocalizedStringResource("Rewind…", comment: "Menu: Session › Rewind… (Esc Esc in the composer)"), menu: .session,
                   isEnabled: { $0.session.session != nil && !$0.session.rewindTurns.isEmpty }, perform: { $0.view = .inbox; $0.session.showRewind = true }),
        AppCommand(id: .editInEditor, title: LocalizedStringResource("Edit in Editor", comment: "Menu: the draft in your text editor"), shortcut: Shortcut("e", [.command, .option]),
                   menu: .session, isEnabled: { m in m.view == .inbox && m.session.row != nil && m.session.session?.state != SessionState.external },
                   perform: { m in if let ref = m.session.row?.ref { m.composer(for: ref).editInEditor() } }),
        // In the composer: ⌘↩ sends now, interrupting the turn (the card
        // keeps ⌘↩ while it has focus); ⌃R searches your prompts.
        AppCommand(id: .sendNow, title: LocalizedStringResource("Send Now", comment: "Keyboard: ⌘↩ in the composer interrupts the turn and sends"),
                   shortcut: Shortcut(.return), scope: .composer, owner: .allowOnce,
                   isEnabled: { m in m.composerFocused && m.session.row.map { m.composer(for: $0.ref).canSend } == true },
                   perform: { m in if let ref = m.session.row?.ref { Task { await m.composer(for: ref).sendNow() } } }),
        AppCommand(id: .searchPrompts, title: LocalizedStringResource("Search Prompts", comment: "Keyboard: ⌃R in the composer"),
                   shortcut: Shortcut("r", .control), scope: .composer,
                   isEnabled: { m in m.composerFocused && m.session.row != nil },
                   perform: { m in if let ref = m.session.row?.ref { m.composer(for: ref).searchPrompts() } }),
        // The transcript's ends (Transcript component: “⌘↑ / ⌘↓ top and
        // bottom”): the end follows the output again and clears “New
        // output”, the top lets go of it. Taken before the menu while the
        // transcript shows (RoutedKeys); in a text field they stay the
        // text's, but ⌘↓ at the composer's end goes on to the transcript's.
        // Out of the help overlay: shows none of the transcript's keys, and
        // the “New output” pill names ⌘↓ in its tooltip.
        AppCommand(id: .transcriptTop, title: LocalizedStringResource("Scroll to Top", comment: "Keyboard: ⌘↑ scrolls the transcript to its top"),
                   shortcut: Shortcut(.up), scope: .transcript, owner: .previousFile,
                   isEnabled: { $0.transcriptShown && !$0.fileTabInFront },
                   perform: { _ in NotificationCenter.default.post(name: .transcriptTop, object: nil) }),
        AppCommand(id: .transcriptEnd, title: LocalizedStringResource("Scroll to End", comment: "Keyboard: ⌘↓ scrolls the transcript to its end and follows the output again"),
                   shortcut: Shortcut(.down), scope: .transcript, owner: .projectDetail,
                   // A project row selected: ⌘↓ stays Narrow to Project.
                   isEnabled: { m in
                       if case .project = m.selection { return false }
                       return m.transcriptShown && !m.fileTabInFront
                   },
                   perform: { _ in NotificationCenter.default.post(name: .transcriptEnd, object: nil) }),
        // The outline (TranscriptOutline component, board 316): ⌥⌘↑ / ⌥⌘↓ go to
        // the previous / next prompt while the transcript shows – the Diff
        // window's turn keys, so “previous turn” keeps one meaning – and ⇧⌘O
        // lists the turns for the keyboard. In the plan window the same keys
        // step through its headings and list them.
        AppCommand(id: .previousPrompt, title: LocalizedStringResource("Previous Prompt", comment: "Menu: View › Previous Prompt, the transcript's previous turn"),
                   shortcut: Shortcut(.up, [.command, .option]), menu: .view, scope: .transcript, owner: .previousTurn,
                   isEnabled: { $0.keyPlan != nil || ($0.transcriptShown && !$0.fileTabInFront) },
                   perform: { m in
                       if m.keyPlan != nil { NotificationCenter.default.post(name: .stepPlanHeading, object: -1) } else { NotificationCenter.default.post(name: .stepPrompt, object: -1) }
                   }),
        AppCommand(id: .nextPrompt, title: LocalizedStringResource("Next Prompt", comment: "Menu: View › Next Prompt, the transcript's next turn"),
                   shortcut: Shortcut(.down, [.command, .option]), menu: .view, scope: .transcript, owner: .nextTurn,
                   isEnabled: { $0.keyPlan != nil || ($0.transcriptShown && !$0.fileTabInFront) },
                   perform: { m in
                       if m.keyPlan != nil { NotificationCenter.default.post(name: .stepPlanHeading, object: 1) } else { NotificationCenter.default.post(name: .stepPrompt, object: 1) }
                   }),
        AppCommand(id: .showOutline, title: LocalizedStringResource("Show Outline", comment: "Menu: Go › Show Outline; also the rail's VoiceOver action"),
                   shortcut: Shortcut("o", [.command, .shift]), menu: .go, scope: .transcript,
                   isEnabled: { $0.keyPlan != nil || ($0.transcriptShown && !$0.fileTabInFront) },
                   perform: { m in
                       NotificationCenter.default.post(name: m.keyPlan != nil ? .showPlanOutline : .showOutline, object: nil)
                   }),
        // ⇧⇥ / ⌥⇧⇥ (4-keyboard.md › Composer): the mode ring. Taken before
        // the composer's text view and while the transcript has focus
        // (RoutedKeys, scope `.composer`); elsewhere ⇧⇥ moves between panes.
        // Before the agent starts it turns the stop the agent starts in.
        AppCommand(id: .nextStop, title: LocalizedStringResource("Next Mode", comment: "Keyboard: the mode ring's next stop (Plan · Ask · Edits · Auto)"),
                   shortcut: Shortcut(.tab, .shift), scope: .composer,
                   isEnabled: { $0.session.canCycleStop(forward: true) || $0.startStopCycles },
                   perform: { m in m.session.canCycleStop(forward: true) ? m.session.cycleStop(forward: true) : m.cycleStartStop(forward: true) }),
        AppCommand(id: .previousStop, title: LocalizedStringResource("Previous Mode", comment: "Keyboard: the mode ring's previous stop"),
                   shortcut: Shortcut(.tab, [.shift, .option]), scope: .composer,
                   isEnabled: { $0.session.canCycleStop(forward: false) || $0.startStopCycles },
                   perform: { m in m.session.canCycleStop(forward: false) ? m.session.cycleStop(forward: false) : m.cycleStartStop(forward: false) }),
        AppCommand(id: .showContext, title: LocalizedStringResource("Show Context", comment: "Menu"), shortcut: Shortcut("k", [.command, .control]), menu: .session,
                   isEnabled: { ($0.session.session?.contextSize ?? 0) > 0 }, perform: { $0.view = .inbox; $0.showContext.toggle() }),
        // The composer's Compact button, by menu: only between turns.
        AppCommand(id: .compactContext, title: LocalizedStringResource("Compact Context", comment: "Menu"), menu: .session,
                   isEnabled: { $0.session.compactState == .enabled }, perform: { m in Task { await m.session.compact() } }),
        AppCommand(id: .sendAtReset, title: LocalizedStringResource("Send at Reset…", comment: "Menu"), menu: .session,
                   isEnabled: { $0.session.session.map { $0.state == SessionState.rateLimited && $0.rateLimitResetsAt > 0 } ?? false },
                   perform: { _ in NotificationCenter.default.post(name: .sendComposer, object: nil) }),
    ]

    // MARK: Approve plan
    private static let planCardCommands: [AppCommand] = [
        planOption(1, .planOption1), planOption(2, .planOption2), planOption(3, .planOption3), planOption(4, .planOption4),
        // Space on the card: a look at the plan without leaving your place
        // (the Quick Look key); the menu item is Workspace › Read Plan.
        AppCommand(id: .readPlanCard, title: LocalizedStringResource("Read Plan", comment: "Menu"), key: " ", scope: .planCard,
                   isEnabled: { m in m.planApproval != nil && m.canReadPlan(m.selectedRef) }, perform: { $0.readPlanOfSelection() }),
    ]

    // MARK: Question card
    private static let questionCardCommands: [AppCommand] = [
        questionOption(1, .questionOption1), questionOption(2, .questionOption2), questionOption(3, .questionOption3),
        questionOption(4, .questionOption4), questionOption(5, .questionOption5), questionOption(6, .questionOption6),
        questionOption(7, .questionOption7), questionOption(8, .questionOption8), questionOption(9, .questionOption9),
        // ↩ on the card (the key route): Next until the last question.
        AppCommand(id: .sendAnswer, title: LocalizedStringResource("Send Answer", comment: "Menu: answer the agent's question"), menu: .session,
                   isEnabled: { m in m.questionApproval.map { m.draft(for: $0).canGoOn } ?? false },
                   perform: { m in if let a = m.questionApproval { m.sendOrNext(a) } }),
        AppCommand(id: .skipQuestion, title: LocalizedStringResource("Skip Question", comment: "Row menu: skip the agent's question"), key: "x", menu: .session, scope: .questionCard,
                   isEnabled: { $0.questionApproval != nil },
                   perform: { m in if let a = m.questionApproval { Task { await m.skip(a) } } }),
        // The keyboard row (board 317): ↑/↓ only when nothing else used
        // them (the key route), Space toggles it.
        AppCommand(id: .questionRowUp, title: LocalizedStringResource("Previous Option", comment: "Question card: the keyboard row one up"), key: "↑", scope: .questionCard,
                   isEnabled: { m in m.questionApproval.map { !m.draft(for: $0).isTyped } ?? false }, perform: { $0.moveQuestionRow(-1) }),
        AppCommand(id: .questionRowDown, title: LocalizedStringResource("Next Option", comment: "Question card: the keyboard row one down"), key: "↓", scope: .questionCard,
                   isEnabled: { m in m.questionApproval.map { !m.draft(for: $0).isTyped } ?? false }, perform: { $0.moveQuestionRow(1) }),
        AppCommand(id: .toggleQuestionRow, title: LocalizedStringResource("Pick Option", comment: "Question card: Space picks (toggles) the keyboard row"), key: " ", scope: .questionCard,
                   isEnabled: { m in m.questionApproval.map { !m.draft(for: $0).isTyped } ?? false }, perform: { $0.toggleQuestionRow() }),
        AppCommand(id: .questionOtherField, title: LocalizedStringResource("Other Field", comment: "Question card: ⇥ goes into the free-text field"), key: "⇥", scope: .questionCard,
                   isEnabled: { $0.questionHasField }, perform: { $0.questionOtherFocus += 1 }),
    ]

    // MARK: Inbox
    private static let inboxMenu: [AppCommand] = [
        // ⌘Y again (or Esc) closes it; it never changes the selection.
        AppCommand(id: .peek, title: LocalizedStringResource("Peek", comment: "Menu"), help: HelpRow(.triage, 1, LocalizedStringResource("peek", comment: "Help overlay")),
                   shortcut: Shortcut("y"), key: " ", menu: .inbox,
                   isEnabled: { m in m.isOnline && m.view == .inbox && (m.peek.isOpen || (!m.listed.isEmpty && m.currentEntry?.isSnoozed != true)) },
                   perform: { m in if m.peek.isOpen { m.peek.close() } else { m.peek.open(m) } }),
        // One overlay row for the four splits, last in Triage.
        AppCommand(id: .splitAll, title: LocalizedStringResource("All", comment: "Menu: Inbox › Show"), help: HelpRow(.triage, 4, LocalizedStringResource("splits", comment: "Help overlay"), cap: .through(.splitReview)),
                   shortcut: Shortcut("1", .control), menu: .inbox, isEnabled: { $0.showsSplits }, perform: { $0.show(split: .all) }),
        AppCommand(id: .splitApprove, title: LocalizedStringResource("Approve", comment: "Menu: Inbox › Show"), shortcut: Shortcut("2", .control), menu: .inbox,
                   isEnabled: { $0.showsSplits }, perform: { $0.show(split: .approve) }),
        AppCommand(id: .splitAsk, title: LocalizedStringResource("Ask", comment: "Menu: Inbox › Show"), shortcut: Shortcut("3", .control), menu: .inbox,
                   isEnabled: { $0.showsSplits }, perform: { $0.show(split: .ask) }),
        AppCommand(id: .splitReview, title: LocalizedStringResource("Review", comment: "Menu: Inbox › Show"), shortcut: Shortcut("4", .control), menu: .inbox,
                   isEnabled: { $0.showsSplits }, perform: { $0.show(split: .review) }),
        AppCommand(id: .snooze, title: LocalizedStringResource("Snooze…", comment: "Menu"), help: HelpRow(.triage, 2, LocalizedStringResource("snooze", comment: "Help overlay")),
                   // ⌃⌘S belongs to Show/Hide Sidebar.
                   symbol: "moon.zzz", key: "z", menu: .inbox,
                   isEnabled: { m in m.isOnline && !(m.snoozeTarget?.id ?? "").isEmpty }, perform: { $0.showSnoozeMenu() }),
        AppCommand(id: .acknowledge, title: LocalizedStringResource("Acknowledge", comment: "Menu"), help: HelpRow(.triage, 3, LocalizedStringResource("acknowledge", comment: "Help overlay")),
                   shortcut: Shortcut("e", [.command, .control]), key: "e", menu: .inbox,
                   isEnabled: { m in m.isOnline && m.view == .inbox && !(m.currentEntry?.id ?? "").isEmpty },
                   perform: { m in
                       guard let e = m.currentEntry else { return }
                       // A proposed workspace is declined, with a reason if you give one.
                       if e.isWorkspaceProposal { m.askDecline(e) } else { Task { await m.acknowledge(e) } }
                   }),
        // A proposal whose push origin refused: tell the agent (b in the row,
        // the peek and z's menu; no ⌘ shortcut).
        AppCommand(id: .sendToAgent, title: LocalizedStringResource("Send to Agent", comment: "Proposal card, row, Peek: tell the agent its push was rejected and have it propose again"),
                   key: "b", menu: .inbox,
                   isEnabled: { m in
                       guard m.view == .inbox, let e = m.currentEntry, e.isProposal else { return false }
                       return m.proposalActions(for: e.workspace).canSendBack
                   },
                   perform: { m in
                       guard let e = m.currentEntry else { return }
                       Task { await m.sendBackProposal(e) }
                   }),
    ]

    // MARK: Workspace
    private static let workspaceMenu: [AppCommand] = [
        AppCommand(id: .diff, title: LocalizedStringResource("Diff", comment: "Menu"), help: HelpRow(.workspace, 2, LocalizedStringResource("diff", comment: "Help overlay")),
                   symbol: "plus.forwardslash.minus", shortcut: Shortcut("d"), key: "d", menu: .workspace,
                   isEnabled: { $0.selectedRow != nil || $0.history?.current != nil },
                   perform: { m in
                       if let ref = m.selectedRef {
                           m.showDiff(ref: ref)
                       } else if let h = m.history, let w = h.workspace, let s = h.current {
                           // An archived workspace: its newest run.
                           m.openHistoryDiff(w, session: s)
                       }
                   }),
        AppCommand(id: .readPlan, title: LocalizedStringResource("Read Plan", comment: "Menu"), symbol: "doc.text", shortcut: Shortcut("p", [.command, .control]), menu: .workspace,
                   isEnabled: { m in m.canReadPlan(m.planTarget) }, perform: { $0.readPlanOfSelection() }),
        // The agent's checklist (board 414): the Tasks chip's popover.
        AppCommand(id: .showTasks, title: LocalizedStringResource("Show Tasks", comment: "Menu: the Tasks chip's popover (⌃⌘L)"), symbol: "checklist", shortcut: Shortcut("l", [.command, .control]), menu: .workspace,
                   isEnabled: { m in !m.tasks(of: m.selectedRef).entries.isEmpty },
                   perform: { m in m.view = .inbox; m.showAgent = false; m.showSubagents = false; m.showTasks.toggle() }),
        AppCommand(id: .commit, title: LocalizedStringResource("Commit…", comment: "Menu"), help: HelpRow(.workspace, 3, LocalizedStringResource("commit", comment: "Help overlay")),
                   shortcut: Shortcut("c", [.command, .shift]), key: "C", menu: .workspace,
                   // Any workspace with git, the project folder's too.
                   isEnabled: { $0.canCommit($0.actionRef) }, perform: { m in if let ref = m.actionRef { m.showCommit(ref: ref) } }),
        AppCommand(id: .push, title: LocalizedStringResource("Push and Open Pull Requests…", comment: "Menu"), help: HelpRow(.workspace, 4, LocalizedStringResource("push and PR", comment: "Help overlay")),
                   shortcut: Shortcut("p", [.command, .shift]), key: "P", menu: .workspace,
                   isEnabled: { $0.canCommit($0.actionRef) }, perform: { m in if let ref = m.actionRef { m.showPush(ref: ref) } }),
        // No key of its own (⌃⌘P is Read Plan, ⇧⌘P Push): it fetches every
        // project in view that has an origin, off when none has.
        AppCommand(id: .fetch, title: LocalizedStringResource("Fetch", comment: "Menu: fetch the remote-tracking refs of the projects in view"), menu: .workspace,
                   isEnabled: { $0.canFetch }, perform: { $0.fetchInView() }),
        // The item stays in the menu and turns off without an editor (or with
        // a daemon on another machine); its title names the editor.
        AppCommand(id: .openInEditor, title: LocalizedStringResource("Open in Editor", comment: "Menu"), shortcut: Shortcut("o"), key: "o", menu: .workspace,
                   isEnabled: { $0.editorAction.menuEnabled && ($0.keyPlan != nil ? $0.keyPlan?.file != nil : $0.actionRef != nil) },
                   perform: { m in
                       // In the Plan window: the plan's file.
                       if let p = m.keyPlan {
                           p.openInEditor()
                       } else if let d = m.keyDiff {
                           // In the Diff window: at its file and line.
                           d.openInEditor()
                       } else if m.fileTabInFront, let f = m.files.picked, f.ref == m.selectedRef {
                           // A file tab: at the file and the first selected line.
                           Task { await m.openInEditor(ref: f.ref, repo: f.repoID, path: f.path, line: m.files.lineSelection?.lowerBound ?? 0) }
                       } else if let ref = m.selectedRow?.ref {
                           Task { await m.openInEditor(ref: ref) }
                       }
                   },
                   stateTitle: { m in
                       m.editorAction.shownName.map { LocalizedStringResource("Open in \($0)", comment: "Menu") } ?? LocalizedStringResource("Open in Editor", comment: "Menu")
                   }),
        AppCommand(id: .openTerminal, title: LocalizedStringResource("Open in Terminal", comment: "Menu"), symbol: "terminal", shortcut: Shortcut("t", [.command, .control]),
                   menu: .workspace, isEnabled: { $0.selectedRow != nil },
                   perform: { m in if let ref = m.selectedRow?.ref { m.openTerminal(ref: ref) } }),
        AppCommand(id: .toggleDevServer, title: LocalizedStringResource("Start or Stop Dev Server", comment: "Menu"), shortcut: Shortcut("r", [.command, .control]), key: "r",
                   menu: .workspace, isEnabled: { m in m.isOnline && m.selectedRow.map { $0.workspace.state == WorkspaceState.ready } ?? false },
                   perform: { $0.toggleDevServer() }),
        // A held start that failed is retried the same way: workspace.setup
        // starts it again.
        AppCommand(id: .rerunSetup, title: LocalizedStringResource("Rerun Setup", comment: "Menu"), help: HelpRow(.workspace, 5, LocalizedStringResource("rerun setup", comment: "Help overlay")),
                   symbol: "arrow.clockwise", shortcut: Shortcut("u", [.command, .shift]), key: "u", menu: .workspace,
                   isEnabled: { $0.selectedRow?.workspace.state == "error" },
                   perform: { m in if let ref = m.selectedRow?.ref { Task { await m.retrySetup(ref: ref) } } },
                   stateTitle: { m in m.selectedRow?.workspace.startFailed == true ? LocalizedStringResource("Retry Start", comment: "Menu: start the agent a held start could not start") : LocalizedStringResource("Rerun Setup", comment: "Menu") }),
        // K-Q1: no shortcut (⇧⌘R stays Reclaim); a double-click on the
        // title does the same.
        AppCommand(id: .rename, title: LocalizedStringResource("Rename…", comment: "Menu: a workspace's title"), menu: .workspace,
                   isEnabled: { $0.isOnline && $0.selectedRow != nil }, perform: { m in if let ref = m.selectedRow?.ref { m.beginRename(ref: ref) } }),
        AppCommand(id: .useAgentTitle, title: LocalizedStringResource("Use the Agent's Title", comment: "Menu: drop the title you gave a workspace"), menu: .workspace,
                   isEnabled: { $0.isOnline && $0.selectedRow?.workspace.titleByPerson == true },
                   perform: { m in if let ref = m.selectedRow?.ref { Task { await m.rename(ref: ref, title: "") } } }),
        AppCommand(id: .archive, title: LocalizedStringResource("Archive…", comment: "Menu"), shortcut: Shortcut(.delete), menu: .workspace,
                   scope: .workspace, owner: .deny, isEnabled: { $0.archivable != nil || $0.archivesMany },
                   // One worktree that passes every check goes at once (an
                   // Undo note follows); anything else opens the sheet.
                   perform: { m in
                       if m.archivesMany { m.askArchiveMany() } else if let ref = m.archivable?.ref { Task { await m.archiveQuick(ref: ref) } }
                   }),
        // No shortcut (⇧⌘R stays Reclaim); the history's header
        // and an archived row's menu have it too. Without a key it stays
        // out of the help overlay.
        AppCommand(id: .restore, title: LocalizedStringResource("Restore…", comment: "Menu: an archived workspace back as a new one"), menu: .workspace,
                   isEnabled: { $0.restorable != nil }, perform: { m in if let w = m.restorable { m.askRestore(w) } }),
        AppCommand(id: .prune, title: LocalizedStringResource("Prune…", comment: "Menu"), menu: .workspace,
                   isEnabled: { $0.isOnline && !$0.projects.isEmpty }, perform: { $0.showPrune = true }),
        // On an archived workspace: Copy Reference, its id.
        AppCommand(id: .copyPath, title: LocalizedStringResource("Copy Path", comment: "Menu"), shortcut: Shortcut("c", [.command, .option]), menu: .workspace,
                   isEnabled: { $0.actionRef != nil || $0.restorable != nil }, perform: { $0.copyPath() },
                   stateTitle: { m in m.actionRef == nil && m.restorable != nil ? LocalizedStringResource("Copy Reference", comment: "Menu: an archived workspace's id") : LocalizedStringResource("Copy Path", comment: "Menu") }),
    ]

    // MARK: Window
    private static let windowMenu: [AppCommand] = [
        AppCommand(id: .usage, title: LocalizedStringResource("Usage…", comment: "Menu"), symbol: "chart.bar", shortcut: Shortcut("5"), menu: .window,
                   perform: { $0.openUsageWindow?() }),
    ]

    // MARK: Help
    private static let helpMenu: [AppCommand] = [
        AppCommand(id: .openTUI, title: LocalizedStringResource("Open TUI in Terminal", comment: "Menu"), symbol: "terminal", menu: .help,
                   perform: { $0.openTUI() }),
        AppCommand(id: .openLog, title: LocalizedStringResource("Open Log", comment: "Menu"), symbol: "doc.text", menu: .help,
                   perform: { $0.openLog() }),
    ]

    // MARK: Diff window
    private static let diffWindowCommands: [AppCommand] = [
        AppCommand(id: .diffLastTurn, title: LocalizedStringResource("Last Turn", comment: "Menu: diff scope"), shortcut: Shortcut("1", [.command, .control]), key: "1",
                   scope: .diff, isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.setScope(.lastTurn) }),
        AppCommand(id: .diffSession, title: LocalizedStringResource("All Turns", comment: "Menu: diff scope"), shortcut: Shortcut("2", [.command, .control]), key: "2",
                   scope: .diff, isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.setScope(.session) }),
        AppCommand(id: .diffBranch, title: LocalizedStringResource("Branch", comment: "Menu: diff scope"), shortcut: Shortcut("3", [.command, .control]), key: "3",
                   scope: .diff, isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.setScope(.branch) }),
        AppCommand(id: .diffUncommitted, title: LocalizedStringResource("Uncommitted", comment: "Menu: diff scope"), shortcut: Shortcut("4", [.command, .control]), key: "4",
                   scope: .diff, isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.setScope(.uncommitted) }),
        AppCommand(id: .previousTurn, title: LocalizedStringResource("Previous Turn", comment: "Menu"), shortcut: Shortcut(.up, [.command, .option]), scope: .diff,
                   isEnabled: { $0.keyDiff?.canStepTurn(-1) == true }, perform: { $0.keyDiff?.stepTurn(-1) }),
        AppCommand(id: .nextTurn, title: LocalizedStringResource("Next Turn", comment: "Menu"), shortcut: Shortcut(.down, [.command, .option]), scope: .diff,
                   isEnabled: { $0.keyDiff?.canStepTurn(1) == true }, perform: { $0.keyDiff?.stepTurn(1) }),
        AppCommand(id: .refreshDiff, title: LocalizedStringResource("Refresh", comment: "Menu: diff window"), shortcut: Shortcut("r", [.command, .option]), key: "r",
                   scope: .diff, isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.refresh() }),
        AppCommand(id: .nextFile, title: LocalizedStringResource("Next File", comment: "Menu"), shortcut: Shortcut(.down), key: "]", scope: .diff, owner: .projectDetail,
                   isEnabled: { $0.keyDiff?.canStep(1) == true }, perform: { $0.keyDiff?.nextFile(1) }),
        AppCommand(id: .previousFile, title: LocalizedStringResource("Previous File", comment: "Menu"), shortcut: Shortcut(.up), key: "[", scope: .diff,
                   isEnabled: { $0.keyDiff?.canStep(-1) == true }, perform: { $0.keyDiff?.nextFile(-1) }),
        // The layout is remembered app-wide; Split shows from 900 pt of
        // diff on and is kept as the choice below that.
        AppCommand(id: .unifiedDiff, title: LocalizedStringResource("Unified", comment: "Menu: diff layout"), shortcut: Shortcut("u", [.command, .option]), scope: .diff,
                   isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.layout = .unified },
                   isOn: { $0.keyDiff?.effectiveLayout == .unified }),
        AppCommand(id: .splitDiff, title: LocalizedStringResource("Split", comment: "Menu: diff layout"), shortcut: Shortcut("s", [.command, .option]), scope: .diff,
                   isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.layout = .split },
                   isOn: { $0.keyDiff?.effectiveLayout == .split }),
        // The view menu beside Unified | Split, also View › Diff. `w` and
        // `e` only while the patch has the keys (scope `.diff`); elsewhere
        // `e` stays Acknowledge. Split always wraps, so Wrap Lines waits for
        // Unified.
        AppCommand(id: .wrapLines, title: LocalizedStringResource("Wrap Lines", comment: "Menu: the Diff window's view options (⌥⌘L, w)"),
                   shortcut: Shortcut("l", [.command, .option]), key: "w", scope: .diff,
                   isEnabled: { $0.keyDiff.map { $0.effectiveLayout == .unified } ?? false }, perform: { $0.keyDiff?.wrap.toggle() },
                   isOn: { $0.keyDiff?.wraps == true }),
        AppCommand(id: .hideWhitespace, title: LocalizedStringResource("Hide Whitespace", comment: "Menu: the Diff window's view options (⌃⌘W)"),
                   shortcut: Shortcut("w", [.command, .control]), scope: .diff,
                   isEnabled: { $0.keyDiff != nil }, perform: { $0.keyDiff?.ignoreWhitespace.toggle() },
                   stateTitle: { $0.keyDiff?.ignoreWhitespace == true
                       ? LocalizedStringResource("Show Whitespace", comment: "Menu: the Diff window's view options (⌃⌘W); a whitespace-only file's button")
                       : LocalizedStringResource("Hide Whitespace", comment: "Menu: the Diff window's view options (⌃⌘W)") }),
        AppCommand(id: .moreContext, title: LocalizedStringResource("More Context", comment: "Menu: the Diff window's view options (⌥⌘X, e); the gap rows"),
                   shortcut: Shortcut("x", [.command, .option]), key: "e", scope: .diff,
                   isEnabled: { $0.keyDiff?.canMoreContext == true }, perform: { $0.keyDiff?.moreContext() }),
        AppCommand(id: .defaultContext, title: LocalizedStringResource("Default Context", comment: "Menu: the Diff window's view options, back to 3 lines"),
                   scope: .diff, isEnabled: { $0.keyDiff?.canDefaultContext == true }, perform: { $0.keyDiff?.defaultContext() }),
        AppCommand(id: .commentLines, title: LocalizedStringResource("Comment on Lines", comment: "Menu"), shortcut: Shortcut(.return, .option), scope: .diff,
                   isEnabled: { $0.keyDiff?.canComment == true }, perform: { $0.keyDiff?.commentLines() }),
        AppCommand(id: .sendComments, title: LocalizedStringResource("Send as One Prompt", comment: "Menu"), shortcut: Shortcut(.return), scope: .diff, owner: .allowOnce,
                   isEnabled: { $0.keyDiff?.canSend == true }, perform: { m in if let d = m.keyDiff { Task { await d.send() } } }),
        // ⌘T also jumps from History's focused commit and the Timeline's
        // focused entry in the main window.
        AppCommand(id: .jumpToTurn, title: LocalizedStringResource("Jump to Turn", comment: "Menu"), shortcut: Shortcut("t"), key: "t", scope: .diff,
                   isEnabled: { m in m.keyDiff.map { $0.jumpTarget != nil } ?? (m.files.gitLog.jumpTarget != nil || m.files.timeline.jumpTarget != nil) },
                   perform: { m in
                       if let d = m.keyDiff {
                           d.jumpToTurn()
                       } else if let a = m.files.gitLog.jumpTarget {
                           m.files.gitLog.jump(a)
                       } else if let a = m.files.timeline.jumpTarget {
                           m.files.timeline.jump(a)
                       }
                   }),
        // The terminal drawer under the composer: Show Terminal / Hide
        // Terminal by its state (glossary).
        AppCommand(id: .expandToolOutput, title: LocalizedStringResource("Expand All Tool Output", comment: "Menu"), shortcut: Shortcut("o", [.command, .option]),
                   menu: .view, isEnabled: { $0.session.session != nil }, perform: { $0.session.expandToolOutput.toggle() },
                   stateTitle: { $0.session.expandToolOutput ? LocalizedStringResource("Collapse All Tool Output", comment: "Menu") : LocalizedStringResource("Expand All Tool Output", comment: "Menu") }),
        AppCommand(id: .terminalDrawer, title: LocalizedStringResource("Show Terminal", comment: "Menu"), shortcut: Shortcut("`", .control), menu: .view,
                   isEnabled: { $0.session.row != nil }, perform: { $0.terminalDrawer.toggle() },
                   stateTitle: { $0.terminalDrawer.isOpen ? LocalizedStringResource("Hide Terminal", comment: "Menu") : LocalizedStringResource("Show Terminal", comment: "Menu") }),
        // Terminal commands target the focused tab or the selected terminal.
        // The focused strip handles e and x before the window.
        AppCommand(id: .renameTerminal, title: LocalizedStringResource("Rename Terminal…", comment: "Menu: the terminal strip's focused or selected tab"),
                   key: "e", menu: .view, scope: .terminalStrip,
                   isEnabled: { $0.isOnline && $0.terminalDrawer.target != nil },
                   perform: { m in if let t = m.terminalDrawer.target { m.terminalDrawer.beginRename(t) } }),
        AppCommand(id: .closeTerminal, title: LocalizedStringResource("Close Terminal", comment: "Menu: the terminal strip's focused or selected tab; stops it while it runs"),
                   key: "x", menu: .view, scope: .terminalStrip,
                   isEnabled: { $0.isOnline && $0.terminalDrawer.target != nil },
                   perform: { m in if let t = m.terminalDrawer.target { m.terminalDrawer.requestClose(t) } }),
        // Toggle the details in the sidebar footer. Short windows keep them collapsed.
        AppCommand(id: .footDetails, title: SidebarFoot.detailsTitle(open: false), shortcut: Shortcut("u", [.control, .command]), menu: .view,
                   isEnabled: { $0.footFits }, perform: { $0.footExpanded.toggle() },
                   stateTitle: { SidebarFoot.detailsTitle(open: $0.footOpen) }),
        // The tree's rows get a second line, the ask or the agent's last
        // summary (WorkspaceRow README). No key: a setting, with a checkmark.
        AppCommand(id: .showSummaries, title: LocalizedStringResource("Show Summaries", comment: "Menu: the sidebar tree's rows carry a second line"), menu: .view,
                   perform: { $0.settings.sidebarSummaries.toggle() },
                   isOn: { $0.settings.sidebarSummaries }),
    ]

    // MARK: Peek
    private static let peekCommands: [AppCommand] = [
        // The peek's keys are handled by the panel (PeekPanel); the
        // register lists them for the help overlay and Settings › Keyboard.
        AppCommand(id: .peekNext, title: LocalizedStringResource("Next Ask", comment: "Peek"), key: "↓", scope: .peek,
                   isEnabled: { $0.peek.isOpen }, perform: { $0.peek.move(1, $0) }),
        AppCommand(id: .peekPrevious, title: LocalizedStringResource("Previous Ask", comment: "Peek"), key: "↑", scope: .peek,
                   isEnabled: { $0.peek.isOpen }, perform: { $0.peek.move(-1, $0) }),
        AppCommand(id: .peekPick, title: LocalizedStringResource("Pick Suggested Reply", comment: "Peek"), key: "1", scope: .peek,
                   isEnabled: { !$0.peekSuggestions.isEmpty }, perform: { $0.peek.pick(0, $0.peekSuggestions) }),
        AppCommand(id: .peekCopySuggestion, title: LocalizedStringResource("Edit Suggestion", comment: "Peek"), key: "⇥", scope: .peek,
                   isEnabled: { !$0.peekSuggestions.isEmpty }, perform: { $0.peek.cycleSuggestion($0.peekSuggestions) }),
        AppCommand(id: .peekSend, title: LocalizedStringResource("Send and Open", comment: "Peek"), shortcut: Shortcut(.return), scope: .peek, owner: .allowOnce,
                   isEnabled: { m in
                       m.peek.isOpen && !m.peek.draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                           && m.peek.entry(in: m).map { m.peek.canReply($0) } == true
                   },
                   perform: { m in Task { await m.peek.send(m, open: true) } }),
    ]

    // MARK: Suggested rule
    private static let suggestedRuleCommands: [AppCommand] = [
        AppCommand(id: .createRule, title: LocalizedStringResource("Create Rule", comment: "Suggested rule"), shortcut: Shortcut(.return), scope: .suggestedRule,
                   owner: .allowOnce, isEnabled: { $0.activeScopes.contains(.suggestedRule) },
                   perform: { m in Task { await m.createRule() } }),
        AppCommand(id: .editRule, title: LocalizedStringResource("Edit Pattern…", comment: "Suggested rule"), shortcut: Shortcut(.return, [.command, .option]),
                   scope: .suggestedRule, isEnabled: { $0.activeScopes.contains(.suggestedRule) }, perform: { $0.editRule() }),
    ]

    /// A lens of the files sidebar: ⌥⌘1–⌥⌘4 in the View menu open the
    /// sidebar on it; its single key acts while the tree has focus.
    private static func lens(_ l: FileLens, _ title: LocalizedStringResource, key: String) -> AppCommand {
        // Without git there is no Changes lens.
        AppCommand(id: l.command, title: title, shortcut: Shortcut(Character(key), [.command, .option]), key: key, menu: .view, scope: .files,
                   isEnabled: { $0.canShowFiles && (l != .changed || $0.selectedRow?.workspace.hasGit == true) },
                   perform: { $0.showFilesLens(l) })
    }

    /// The question card's option at `n` (1-based): picks it, toggles it in
    /// a multiple choice; it never sends.
    private static func questionOption(_ n: Int, _ id: CommandID) -> AppCommand {
        AppCommand(id: id, title: LocalizedStringResource("Question Option \(n)", comment: "Question card: pick an option by its number"), key: "\(n)",
                   scope: .questionCard, isEnabled: { m in m.questionApproval.map { m.draft(for: $0).rows.count >= n } ?? false },
                   perform: { $0.pickQuestionOption(n) })
    }

    /// The Approve Plan option at `n` (1-based, the card's order).
    private static func planOption(_ n: Int, _ id: CommandID) -> AppCommand {
        AppCommand(id: id, title: LocalizedStringResource("Plan Option \(n)", comment: "Approve plan: pick an option by its number"), key: "\(n)",
                   scope: .planCard, isEnabled: { m in m.planApproval.map { ApprovalCard.planOrder($0.choices).count >= n } ?? false },
                   perform: { $0.pickPlanOption(n - 1) })
    }

    static func command(_ id: CommandID) -> AppCommand {
        guard let c = all.first(where: { $0.id == id }) else { fatalError("unregistered command \(id)") }
        return c
    }

    /// The ready commands of a menu, in the register's order.
    static func items(in menu: MenuID) -> [AppCommand] {
        all.filter { $0.menu == menu && $0.ready && $0.owner == nil }
    }

    /// The ready command a single key runs where focus is, if any: a
    /// command of a narrower active scope wins over one of `.main`.
    static func forKey(_ key: String, scopes: Set<CommandScope>) -> AppCommand? {
        all.first { $0.ready && $0.key == key && $0.scope != .main && scopes.contains($0.scope) }
            ?? all.first { $0.ready && $0.key == key && $0.scope == .main && scopes.contains(.main) }
    }
}

extension Foundation.Notification.Name {
    /// ⌘F: focus the toolbar's search field.
    static let focusSearch = Foundation.Notification.Name("io.sulky.focusSearch")
    /// ⇧⌘A: open the composer's file picker.
    static let attachToComposer = Foundation.Notification.Name("io.sulky.attachToComposer")
}
