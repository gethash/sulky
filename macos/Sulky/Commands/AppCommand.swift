import SwiftUI

/// One action of the app, as the keyboard tables of the design system list
/// it: a menu item, its ⌘ shortcut, the TUI's single key, its place in the
/// help overlay and the command palette. Menus, single keys, the help
/// overlay, the palette and Settings › Keyboard are all built from the
/// registry (`AppCommand.all`), so a key lives in one place.
///
/// State is read when the action runs, never when the menu is built:
/// SwiftUI does not rebuild `Commands` on every change, so `isEnabled` is
/// checked again in `run`.
struct AppCommand: Identifiable {
    let id: CommandID
    /// The menu item's title (HIG title case; German sentence case).
    let title: LocalizedStringResource
    /// The command's row in the help overlay (`?`): its group,
    /// its place and what it says after the key. Without one the command
    /// stays out of the overlay; the reason is a comment where it is
    /// registered.
    var help: HelpRow? = nil
    /// A leading symbol in menus, only where the design system shows one.
    var symbol: String? = nil
    var shortcut: Shortcut? = nil
    /// The TUI's key, live when a list, card, the transcript or the peek has
    /// focus (never in a text field) and single keys are on.
    var key: String? = nil
    var menu: MenuID = .none
    /// Where the shortcut and the key act. Commands in other scopes than
    /// `.main` that share a shortcut are routed by their `owner`.
    var scope: CommandScope = .main
    /// The command whose menu item carries the shared shortcut; it runs this
    /// one when this one's scope is active (⌘⌫: Deny on the approval card,
    /// Archive on a workspace, Remove on the queued prompt).
    var owner: CommandID? = nil
    /// False until the round that builds it: registered, not offered.
    var ready = true
    var isEnabled: (AppModel) -> Bool = { _ in true }
    var perform: (AppModel) -> Void = { _ in }
    /// A title that follows the state (“Show Terminal” / “Hide
    /// Terminal”): menu items name what will happen. `title` is the one
    /// shown where no state is at hand (Settings › Keyboard).
    var stateTitle: ((AppModel) -> LocalizedStringResource)? = nil
    /// A setting the item turns on and off (Wrap Lines, Unified, Split):
    /// the menu shows a checkmark while it holds.
    var isOn: ((AppModel) -> Bool)? = nil

    /// A tooltip: the title, and the shortcut once the command works.
    var tooltip: String {
        let t = String(localized: title)
        guard ready, let s = shortcut else { return t }
        return "\(t) \(s.display)"
    }

    /// The title for the model's state now.
    func title(for model: AppModel) -> LocalizedStringResource {
        stateTitle?(model) ?? title
    }

    /// The tooltip for the model's state now.
    func tooltip(for model: AppModel) -> String {
        let t = String(localized: title(for: model))
        guard ready, let s = shortcut else { return t }
        return "\(t) \(s.display)"
    }

    /// Runs the command if it may run now.
    func run(_ model: AppModel) {
        guard ready, isEnabled(model) else { return }
        perform(model)
    }
}

/// A ⌘ shortcut.
struct Shortcut: Hashable, Sendable {
    enum Key: Hashable, Sendable {
        case char(Character)
        case `return`, delete, up, down, escape, tab, space
    }

    let key: Key
    let modifiers: EventModifiers

    init(_ key: Key, _ modifiers: EventModifiers = .command) {
        self.key = key
        self.modifiers = modifiers
    }

    init(_ c: Character, _ modifiers: EventModifiers = .command) {
        self.init(.char(c), modifiers)
    }

    var keyEquivalent: KeyEquivalent {
        switch key {
        case .char(let c): KeyEquivalent(c)
        case .return: .return
        case .delete: .delete
        case .up: .upArrow
        case .down: .downArrow
        case .escape: .escape
        case .tab: .tab
        case .space: .space
        }
    }

    var keyboardShortcut: KeyboardShortcut { KeyboardShortcut(keyEquivalent, modifiers: modifiers) }

    /// As macOS shows it: ⌃⌥⇧⌘ then the key (“⇧⌘↩”).
    var display: String {
        var s = ""
        if modifiers.contains(.control) { s += "⌃" }
        if modifiers.contains(.option) { s += "⌥" }
        if modifiers.contains(.shift) { s += "⇧" }
        if modifiers.contains(.command) { s += "⌘" }
        switch key {
        case .char(let c): s += String(c).uppercased()
        case .return: s += "↩"
        case .delete: s += "⌫"
        case .up: s += "↑"
        case .down: s += "↓"
        case .escape: s += "⎋"
        case .tab: s += "⇥"
        case .space: s += String(localized: "Space", comment: "Key cap")
        }
        return s
    }
}

extension EventModifiers: @retroactive Hashable {
    public func hash(into hasher: inout Hasher) { hasher.combine(rawValue) }
}

/// The menus of the menu bar, in order.
enum MenuID: String, CaseIterable, Sendable {
    /// `session` is the Workspace menu's first part (the agent's commands),
    /// `workspace` its second: one menu in the menu bar since K-Q4.
    case app, file, view, go, session, inbox, workspace, window, help
    /// Not in a menu: keys inside a field or a window of their own.
    case none
}

/// A command's row in the help overlay.
struct HelpRow: Sendable {
    let group: HelpGroup
    /// One-based position in the shortcut group. Triage lists its split commands last.
    let order: Int
    /// What the overlay says after the key (lower case, like the TUI).
    let text: LocalizedStringResource
    var cap: HelpCap = .key

    init(_ group: HelpGroup, _ order: Int, _ text: LocalizedStringResource, cap: HelpCap = .key) {
        self.group = group
        self.order = order
        self.text = text
        self.cap = cap
    }
}

/// Which key a help overlay row shows in its cap.
enum HelpCap: Sendable, Equatable {
    /// The single key while single keys are on, else the ⌘ shortcut; no
    /// row when neither is there.
    case key
    /// Always the ⌘ shortcut: where the single key acts only in a narrower
    /// place than the overlay suggests, or the board names the shortcut.
    case shortcut
    /// One row for a run of commands, from this one's shortcut to the
    /// named one's (⌃1–4 for the four splits). The others of the run have
    /// no row of their own.
    case through(CommandID)
}

/// The help overlay's groups, in the overlay's order.
enum HelpGroup: String, CaseIterable, Sendable {
    case attention, triage, session, workspace

    var title: LocalizedStringResource {
        switch self {
        case .attention: LocalizedStringResource("Attention", comment: "Help overlay group")
        case .triage: LocalizedStringResource("Triage", comment: "Help overlay group")
        case .session: LocalizedStringResource("Agent", comment: "Help overlay group")
        case .workspace: LocalizedStringResource("Workspace", comment: "Help overlay group")
        }
    }
}

/// Where a shortcut or key acts.
enum CommandScope: String, CaseIterable, Sendable {
    /// The main window, whatever has focus there (except text fields for
    /// single keys).
    case main
    /// The approval card or a row with an open approval has focus.
    case approvalCard
    /// An Approve Plan card shows in the session (its options on 1–4).
    case planCard
    /// A question card shows in the session (board 317): `1`–`9` pick, ↩
    /// sends, `x` skips.
    case questionCard
    /// A workspace (sidebar row, Board card) has focus.
    case workspace
    /// The queued prompt above the composer has focus.
    case queuedLine
    /// The composer has focus.
    case composer
    /// The diff window is key.
    case diff
    /// The peek panel is open.
    case peek
    /// The suggested-rule card has focus.
    case suggestedRule
    /// The files sidebar's tree or a file tab's preview has focus: the
    /// lenses `1`–`4` and ⌥↩ Add to Prompt.
    case files
    /// The terminal strip's tabs have focus (block B1): `e`
    /// renames, `x` closes. The strip takes these keys itself, before the
    /// window's single keys (Deny, Acknowledge).
    case terminalStrip
    /// A row of the Subagents list has focus: `x` stops that
    /// subagent. The list takes the key itself; elsewhere `x` stays Deny.
    case subagentList
    /// A subagent's lane, its rail or a subagent's head on a trail has
    /// focus: ⌘↩ widens the lane or opens the head's widened.
    case lane
    /// The session's transcript is on screen (`AppModel.transcriptShown`):
    /// ⌘↑ and ⌘↓ go to its top and its end, whatever has focus but a text
    /// field. Narrow to Project keeps the menu item's ⌘↓.
    case transcript
}

/// Every command of the app. The raw value is stable: Settings › Keyboard
/// and the palette's history refer to it.
enum CommandID: String, CaseIterable, Sendable {
    // sulky menu
    case about, checkForUpdates, settings, installCLI, restartDaemon, uninstall, quit, quitAndStopDaemon
    // File
    case newWorkspace, newProject, choosePlace
    // View
    case showInbox, showBoard, showGit, showActivity, previousTab, nextTab, commandPalette, search, helpOverlay
    // The files sidebar and the tabs beside Chat
    case toggleFiles, showFiles, showSession, closeFileTab, openAnyFile, searchInFiles, filesLensChanged, filesLensAgent, filesLensAll, filterAgentFiles, addFileReference
    // The Search lens: ⌥⌘4, and ⌃⌘G / ⌃⇧⌘G step its hits.
    case filesLensSearch, nextSearchHit, previousSearchHit
    // Go
    case nextWaiting, projectDetail, back
    // Session
    case allowOnce, allowAlways, deny, denyWithReason, reply, removeQueued, cancelTurn, attach, dictate
    case stopSession, handOff, reclaim, sessionInfo, showSubagents, stopSubagent, changeOptions, showContext, compactContext, sendAtReset
    // The Subagents popover's List | Timeline, in no menu.
    case subagentsView
    // A subagent's lane beside the transcript.
    case widenLane, previousSubagent, nextSubagent
    // The composer: Rewind… and Edit in Editor in the Session
    // menu, Send Now and Search Prompts inside the field.
    case rewind, editInEditor, sendNow, searchPrompts, expandToolOutput
    // The transcript's top and end (⌘↑, ⌘↓), in no menu.
    case transcriptTop, transcriptEnd
    // The outline (board 316): View › Previous Prompt / Next Prompt (⌥⌘↑ / ⌥⌘↓,
    // the Diff window's turn keys in the transcript scope), Go › Show Outline (⇧⌘O).
    case previousPrompt, nextPrompt, showOutline
    // The mode ring: in the composer and the transcript, in no menu.
    case nextStop, previousStop
    case planOption1, planOption2, planOption3, planOption4
    case questionOption1, questionOption2, questionOption3, questionOption4, questionOption5, questionOption6, questionOption7, questionOption8, questionOption9
    case sendAnswer, skipQuestion, questionRowUp, questionRowDown, toggleQuestionRow, questionOtherField
    // Read Plan: Workspace › Read Plan (⌃⌘P) and Space on the Approve Plan card.
    case readPlan, readPlanCard
    // The Tasks chip's popover: Workspace › Show Tasks (⌃⌘L).
    case showTasks
    // Inbox
    case peek, splitAll, splitApprove, splitAsk, splitReview, snooze, acknowledge, sendToAgent
    // Workspace
    case diff, commit, push, fetch, openInEditor, openTerminal, toggleDevServer, rerunSetup, archive, prune
    case copyPath, terminalDrawer, rename, useAgentTitle
    // An archived workspace's history: Workspace › Restore….
    case restore
    // The terminal strip: View › Rename Terminal… / Close Terminal.
    case renameTerminal, closeTerminal
    // The sidebar's foot: View › Show Usage Details.
    case footDetails
    // The tree's second line: View › Show Summaries.
    case showSummaries
    // Window
    case usage
    // Help
    case openTUI, openLog
    // Diff window
    case diffLastTurn, diffSession, diffBranch, diffUncommitted, previousTurn, nextTurn, refreshDiff
    case nextFile, previousFile, unifiedDiff, splitDiff, commentLines, sendComments, jumpToTurn
    // The Diff window's view menu, also View › Diff.
    case wrapLines, hideWhitespace, moreContext, defaultContext
    // Peek
    case peekNext, peekPrevious, peekPick, peekCopySuggestion, peekSend
    // Suggested rule
    case createRule, editRule
}
