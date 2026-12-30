import AppKit
import SulkyKit
import SwiftUI

/// Where shortcuts act now, and the workspace they act on.
extension AppModel {
    /// Where shortcuts act now; commands that share a shortcut are routed by
    /// it (`RoutedKeys`). ⌘⌫: Deny while an approval waits in the
    /// shown session, else Remove while a prompt is queued, else Archive
    /// when a workspace itself has focus – a selected card on the Board or
    /// a workspace row in the focused sidebar – and no approval waits in it.
    var activeScopes: Set<CommandScope> {
        // The Diff window's keys act on it, never on the main window's cards.
        if keyDiff != nil { return [.main, .diff] }
        // The Plan window's keys are its own (PlanReaderContent): nothing of
        // the main window's cards acts while it has the keys.
        if keyPlan != nil { return [.main] }
        // The peek answers its own entry; nothing behind it acts.
        if peek.isOpen { return [.main, .peek] }
        // New workspace hides the selected session: its composer and cards
        // must not act on it (⌘↩, ⇧⇥, ⌃R, Allow). The create field
        // handles its own ↩, ⌘↩ and ⇧⇥.
        if creating != nil { return [.main] }
        var scopes: Set<CommandScope> = [.main]
        if view == .inbox, composerFocused || transcriptFocused { scopes.insert(.composer) }
        if view == .inbox, (laneFocused && !lanes.isEmpty) || focusedHead != nil { scopes.insert(.lane) }
        if filesHaveFocus { scopes.insert(.files) }
        if view == .inbox, transcriptShown { scopes.insert(.transcript) }
        // The card shows in the session view (SessionCard).
        if shownRuleOffer != nil { scopes.insert(.suggestedRule) }
        if planApproval != nil { scopes.insert(.planCard) }
        if questionApproval != nil { scopes.insert(.questionCard) }
        if answerableApproval != nil { scopes.insert(.approvalCard) }
        else if !(session.session?.promptQueued ?? "").isEmpty { scopes.insert(.queuedLine) }
        else if workspaceHasFocus { scopes.insert(.workspace) }
        // Several workspaces selected: the placeholder shows, and
        // ⌘⌫ archives them; no card or composer behind it acts.
        if multi.isMultiple {
            scopes.subtract([.composer, .lane, .transcript, .suggestedRule, .planCard, .questionCard, .approvalCard, .queuedLine])
            if isOnline { scopes.insert(.workspace) }
        }
        return scopes
    }

    /// A worktree workspace is what the keys act on: the Board with a card
    /// selected, or the sidebar's list focused on a workspace row – never
    /// the session view, where the composer and the cards take the keys.
    var workspaceHasFocus: Bool {
        if caughtUpTarget != nil { return true }
        guard isOnline, let row = selectedRow, !row.approvals.contains(where: \.isOpen) else { return false }
        if view == .board { return true }
        if sidebarFocused, case .entry = selection { return true }
        return false
    }

    /// The workspace Archive acts on: the selected one, main too.
    var archivable: BoardRow? {
        if let row = caughtUpTarget { return row }
        guard isOnline, let row = selectedRow else { return nil }
        return row
    }

    /// ⌘⌫ archives the selected workspaces when there are several.
    var archivesMany: Bool { isOnline && multi.isMultiple && !multiWorkspaces.isEmpty }

    /// The workspace All caught up offers to prune, while it shows.
    private var caughtUpTarget: BoardRow? {
        guard isOnline, view == .inbox, selection == nil, needsYou.isEmpty, let ref = caughtUpPrunable,
              let row = row(for: ref), !row.workspace.isMain, row.session?.isActive != true else { return nil }
        return row
    }
}
