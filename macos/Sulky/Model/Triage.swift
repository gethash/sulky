import AppKit
import SulkyKit
import SwiftUI

/// What an inbox entry asks of you, as the splits divide it (TriageSplits
/// README): approvals, every other ask (questions, errors, failed setups,
/// rate limits, stalled turns), and finished work to look at.
enum InboxKind: Hashable, CaseIterable {
    case approve, ask, review

    static func of(_ e: InboxEntry) -> InboxKind {
        if e.review != nil { return .review }
        if e.state == SessionState.needsApproval || e.approvals.contains(where: \.isOpen) { return .approve }
        return .ask
    }

    var title: LocalizedStringResource {
        switch self {
        case .approve: LocalizedStringResource("Approve", comment: "Inbox split")
        case .ask: LocalizedStringResource("Ask", comment: "Inbox split")
        case .review: LocalizedStringResource("Review", comment: "Inbox split")
        }
    }
}

/// The splits above the inbox (⌃1–⌃4).
enum InboxSplit: String, CaseIterable, Hashable {
    case all, approve, ask, review

    var kind: InboxKind? {
        switch self {
        case .all: nil
        case .approve: .approve
        case .ask: .ask
        case .review: .review
        }
    }

    var title: LocalizedStringResource {
        switch self {
        case .all: LocalizedStringResource("All", comment: "Inbox split")
        case .approve: InboxKind.approve.title
        case .ask: InboxKind.ask.title
        case .review: InboxKind.review.title
        }
    }

    var command: CommandID {
        switch self {
        case .all: .splitAll
        case .approve: .splitApprove
        case .ask: .splitAsk
        case .review: .splitReview
        }
    }
}

/// The daemon's words for review items and snooze conditions (api/types.go).
enum ReviewKind {
    static let turnEnded = "turn_ended"
    static let prReady = "pr_ready"
    /// A pull request an agent proposed through sulky's tools: Open makes
    /// it, Decline drops it (with a reason for the agent).
    static let prProposed = "pr_proposed"
    /// A workspace an agent proposed through sulky's tools: Start makes
    /// it (`workspace.accept_proposal`), Decline drops it.
    static let workspaceProposed = "workspace_proposed"
}

enum SnoozeUntil {
    static let reset = "reset"
    static let checks = "checks"
    static let session = "session"
    static let time = "time"
}

extension InboxEntry {
    var isSnoozed: Bool { snoozed != nil }
    var isPRReady: Bool { review?.kind == ReviewKind.prReady }
    var isProposal: Bool { review?.kind == ReviewKind.prProposed }
    /// Needs you: what waits now. A snoozed entry, a pull request ready to
    /// merge and an agent's proposal do not (`inbox.list` without `all`,
    /// `digest.waiting`).
    var needsYou: Bool { snoozed == nil && !isPRReady && !isAgentProposal }
}

/// One way to put an entry aside (SnoozeMenu README): only the events that
/// apply to it.
struct SnoozeChoice: Identifiable {
    enum Kind { case reset, checks, session, hour }

    let kind: Kind
    let title: String
    /// What the menu shows beside it: the reset time, the pull request.
    var accessory: String = ""
    /// The menu's key (4-keyboard.md: r c s h).
    let key: String
    /// Until another session is done: the sessions to pick from.
    var sessions: [BoardRow] = []
    var id: String { "\(kind)" }
}

/// Where the person answered the selected entry: when its row leaves the
/// list, the next one is selected in place (InboxRow README).
struct LeavingEntry {
    let ref: String
    /// The listed refs when it was answered, in order.
    let order: [String]
    let at: Date
}

extension AppModel {
    // MARK: Counts

    /// What needs you now: the Dock badge, the menu bar, the ambient panel
    /// and the rows under Needs you. Snoozed entries and pull requests
    /// ready to merge are listed elsewhere and not counted. Finished turns
    /// count; the daemon's
    /// `digest.waiting` leaves them out, so the summary checks both.
    var needsYou: [InboxEntry] { inbox.filter(\.needsYou) }

    /// The entries the sidebar lists above the projects: everything that is
    /// not snoozed, in the daemon's order.
    var active: [InboxEntry] { inbox.filter { !$0.isSnoozed } }

    var snoozedEntries: [InboxEntry] { inbox.filter(\.isSnoozed) }

    /// The kinds that wait.
    var kinds: Set<InboxKind> { Set(active.map(InboxKind.of)) }

    /// Split blocking items from finished work when the inbox contains
    /// both.
    var showsSplits: Bool { kinds.count > 1 && kinds.contains(.review) }

    /// The split in force: All while there is nothing to split.
    var effectiveSplit: InboxSplit { showsSplits ? split : .all }

    func count(_ split: InboxSplit) -> Int {
        guard let k = split.kind else { return active.count }
        return active.filter { InboxKind.of($0) == k }.count
    }

    /// The rows of the split that match the search, not snoozed: what ↑↓,
    /// n and the peek move over, in the order the sidebar shows them.
    var listed: [InboxEntry] {
        let rows = filtered(active)
        guard let k = effectiveSplit.kind else {
            // All, grouped by kind when there is more than one.
            guard showsSplits else { return rows.filter(\.needsYou) + rows.filter { !$0.needsYou } }
            return InboxKind.allCases.flatMap { k in rows.filter { InboxKind.of($0) == k } }
        }
        return rows.filter { InboxKind.of($0) == k }
    }

    /// Snoozed rows of the split that match the search.
    var listedSnoozed: [InboxEntry] {
        let rows = filtered(snoozedEntries)
        guard let k = effectiveSplit.kind else { return rows }
        return rows.filter { InboxKind.of($0) == k }
    }

    func filtered(_ entries: [InboxEntry]) -> [InboxEntry] {
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return entries }
        return entries.filter { "\($0.workspace) \(title(of: $0.workspace)) \($0.summary) \($0.lastError)".lowercased().contains(q) }
    }

    /// ⌃1–⌃4.
    func show(split s: InboxSplit) {
        view = .inbox
        split = s
    }

    /// The replies the peeked agent offered (1–3, ⇥).
    var peekSuggestions: [String] {
        guard peek.isOpen, let e = peek.entry(in: self), e.state == SessionState.awaitingInput else { return [] }
        return PeekModel.suggestions(in: peek.lastMessage ?? e.summary)
    }

    // MARK: The selected entry

    /// The entry the selected row stands for: a workspace can list a
    /// session and a pull request; the one clicked, else its first.
    /// What z snoozes: the selected inbox entry, on the Board the selected
    /// card's (CardReply).
    var snoozeTarget: InboxEntry? {
        if view == .board {
            return selectedRow.flatMap { BoardCard.askEntry($0, inbox: inbox) }.flatMap { $0.id.isEmpty ? nil : $0 }
        }
        return currentEntry
    }

    /// The selected entry. None while a planner's group row carries the
    /// selection: the actions (approve, snooze, acknowledge) act on a
    /// child only.
    var currentEntry: InboxEntry? { plannerRowID == nil ? selectedEntry : nil }

    /// The entry the selection stands on, also while a group row is
    /// selected (the detail keeps showing it).
    var selectedEntry: InboxEntry? {
        guard case .entry(let ref) = selection else { return nil }
        let rows = inbox.filter { $0.workspace == ref }
        return rows.first { $0.id == selectedEntryID } ?? rows.first { !$0.isSnoozed }
    }

    /// Selects an inbox row; a review item opened counts as looked at. A
    /// proposal does not: acknowledging it declines it, so it stays until
    /// you open or decline it.
    func open(_ e: InboxEntry, acknowledgeReview: Bool = true) {
        treeRef = nil
        endCreating()
        // An entry opened some other way than by its row (a notification, a
        // link) unfolds the group it hides in.
        revealInGroup(e)
        selectedEntryID = e.id
        view = .inbox
        if selection != .entry(e.workspace) { selection = .entry(e.workspace) }
        keptRef = nil
        if acknowledgeReview, e.review != nil, !e.isAgentProposal, !e.isSnoozed, !e.id.isEmpty {
            keptRef = e.workspace
            Task { await acknowledge(e, quiet: true) }
        }
    }

    /// A prompt goes to the workspace from here: its entry leaves the
    /// inbox because you work in it, so All caught up does not take the
    /// content. Set before the request, since the inbox can arrive first.
    func keep(_ ref: String) {
        keptRef = ref
    }

    /// Marks the row as selected without opening it (↑↓ in the sidebar).
    func highlight(_ e: InboxEntry) {
        treeRef = nil
        selectedEntryID = e.id
        selectQuietly(.entry(e.workspace))
    }

    func isCurrent(_ e: InboxEntry) -> Bool { currentEntry?.id == e.id && currentEntry?.workspace == e.workspace }

    /// The person answered the selected entry: once its row leaves the
    /// list, the next one is selected where it was (never the top).
    func markAnswered(_ ref: String) {
        guard case .entry(let current) = selection, current == ref else { return }
        let order = listed.map(\.workspace)
        guard order.contains(ref) else { return }
        leaving = LeavingEntry(ref: ref, order: order, at: Date())
    }

    /// After a refresh: the answered row left, select its successor.
    func advanceIfLeft() {
        guard let l = leaving else { return }
        guard case .entry(let current) = selection, current == l.ref, Date().timeIntervalSince(l.at) < 15 else {
            leaving = nil
            return
        }
        let now = listed.map(\.workspace)
        guard !now.contains(l.ref) else { return }
        leaving = nil
        guard let i = l.order.firstIndex(of: l.ref) else { return }
        let after = l.order[(i + 1)...].first(where: now.contains)
        let before = l.order[..<i].last(where: now.contains)
        if let next = after ?? before, let e = listed.first(where: { $0.workspace == next }) {
            selectedEntryID = e.id
            selection = .entry(next)
        } else if needsYou.isEmpty {
            selection = nil
        }
    }

    // MARK: Snooze and acknowledge

    /// What the SnoozeMenu offers for an entry, in the README's order.
    func snoozeChoices(_ e: InboxEntry) -> [SnoozeChoice] {
        var out: [SnoozeChoice] = []
        if e.state == SessionState.rateLimited, e.rateLimitResetsAt > Int(AppClock.now.timeIntervalSince1970) {
            out.append(SnoozeChoice(kind: .reset, title: String(localized: "Until the limit resets", comment: "Snooze menu"),
                                    accessory: clockTime(unixSeconds: e.rateLimitResetsAt), key: "r"))
        }
        if let row = row(for: e.workspace), let pr = row.workspace.repos.first(where: { $0.prState == "open" && $0.prChecks == "pending" }) {
            out.append(SnoozeChoice(kind: .checks, title: String(localized: "Until checks finish", comment: "Snooze menu"),
                                    accessory: pr.prNumber > 0 ? ForgeKind.label(pr) : "", key: "c"))
        }
        let busy = [SessionState.running, SessionState.starting, SessionState.needsApproval, SessionState.stalled]
        let others = (status?.rows ?? []).filter { r in
            guard let s = r.session else { return false }
            return r.project.id == e.projectId && s.id != e.sessionId && s.isActive && busy.contains(s.state)
        }
        if !others.isEmpty {
            out.append(SnoozeChoice(kind: .session, title: String(localized: "Until another agent is done", comment: "Snooze menu"),
                                    key: "s", sessions: others))
        }
        out.append(SnoozeChoice(kind: .hour, title: String(localized: "For an hour", comment: "Snooze menu"), key: "h"))
        return out
    }

    func snooze(_ e: InboxEntry, _ choice: SnoozeChoice, session: String = "") async {
        var p = InboxSnoozeParams(entry: e.id)
        switch choice.kind {
        case .reset: p.until = SnoozeUntil.reset
        case .checks: p.until = SnoozeUntil.checks
        case .session:
            p.until = SnoozeUntil.session
            p.session = session
        case .hour:
            p.until = SnoozeUntil.time
            p.at = Int(Date().timeIntervalSince1970) + 3600
        }
        markAnswered(e.workspace)
        if let r = await perform(SulkyMethods.inboxSnooze, p) {
            applyInbox(r.entries)
            let what = String(localized: "snoozed \(title(of: e.workspace)) \(Ask.until(p.until, at: p.at, session: sessionName(session)))", comment: "Result line")
            show(ok: true, what)
        }
    }

    /// e: out of Needs you until new activity, nothing archived.
    func acknowledge(_ e: InboxEntry, quiet: Bool = false) async {
        if !quiet { markAnswered(e.workspace) }
        guard let r = await perform(SulkyMethods.inboxAcknowledge, InboxEntryParams(entry: e.id)) else { return }
        applyInbox(r.entries)
        guard !quiet else { return }
        let note = String(localized: "\(title(of: e.workspace)) acknowledged, returns on new activity", comment: "Acknowledge: result and VoiceOver")
        acknowledgedNote = note
        AccessibilityNotification.Announcement(note).post()
    }

    /// The workspace a snooze waits for, by its session.
    func sessionName(_ id: String) -> String? {
        (status?.rows ?? []).first { $0.session?.id == id }.map { $0.workspace.displayTitle }
    }

    /// A Board card's one-line reply (CardReply): `session.prompt` like the
    /// peek, held until the reset on a rate limit. True when sent.
    @discardableResult
    func reply(_ e: InboxEntry, _ text: String) async -> Bool {
        let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, PeekModel.canReply(e) else { return false }
        let wait = e.state == SessionState.rateLimited && e.rateLimitResetsAt > Int(AppClock.now.timeIntervalSince1970)
        let ref = e.workspace
        let done = wait ? String(localized: "\(ref) sends it when the limit resets") : String(localized: "sent to \(ref)")
        return await perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: e.sessionId, text: text, afterReset: wait), done: done) != nil
    }

    // MARK: The snooze menu (z)

    /// z: the SnoozeMenu at the selected row, as a real menu (arrows, ↩,
    /// r c s h and e inside it).
    /// On the Board (CardReply), the selected card's entry; the menu opens
    /// at the pointer, since the row frame is the sidebar's.
    func showSnoozeMenu(for entry: InboxEntry? = nil) {
        guard let e = entry ?? snoozeTarget, !e.id.isEmpty, let window = NSApp.keyWindow, let view = window.contentView else { return }
        let menu = SnoozeMenuBuilder.menu(for: e, model: self)
        var point: NSPoint
        if self.view == .inbox, entry == nil, let f = selectedRowFrame {
            point = NSPoint(x: f.maxX + 4, y: f.minY)
            if !view.isFlipped { point.y = view.bounds.height - f.minY }
        } else {
            point = view.convert(window.mouseLocationOutsideOfEventStream, from: nil)
        }
        menu.popUp(positioning: nil, at: point, in: view)
    }
}

/// The SnoozeMenu as an NSMenu for z: titled with the workspace, only the
/// choices that apply, then Acknowledge; no leading symbols.
enum SnoozeMenuBuilder {
    static func menu(for e: InboxEntry, model: AppModel) -> NSMenu {
        let menu = NSMenu()
        menu.autoenablesItems = false
        menu.addItem(NSMenuItem.sectionHeader(title: String(localized: "Snooze \(model.title(of: e.workspace))", comment: "Snooze menu title")))
        for c in model.snoozeChoices(e) {
            if c.kind == .session {
                let item = NSMenuItem(title: c.title, action: nil, keyEquivalent: "")
                let sub = NSMenu()
                for r in c.sessions {
                    guard let s = r.session else { continue }
                    let si = ClosureMenuItem.make(title: r.workspace.displayTitle) { Task { await model.snooze(e, c, session: s.id) } }
                    si.image = dot(StateStyle(s.state).color)
                    sub.addItem(si)
                }
                item.submenu = sub
                menu.addItem(item)
            } else {
                let item = ClosureMenuItem.make(title: c.title, key: c.key) { Task { await model.snooze(e, c) } }
                if !c.accessory.isEmpty {
                    // The reset time or the pull request beside it, quieter.
                    let t = NSMutableAttributedString(string: c.title + "   ", attributes: [.font: NSFont.menuFont(ofSize: 0)])
                    t.append(NSAttributedString(string: c.accessory, attributes: [.font: NSFont.menuFont(ofSize: 0), .foregroundColor: NSColor.secondaryLabelColor]))
                    item.attributedTitle = t
                }
                menu.addItem(item)
            }
        }
        menu.addItem(.separator())
        if e.isWorkspaceProposal {
            // Acknowledging a proposal declines it: say so, and ask why.
            let title = e.declineOnly ? String(localized: "Decline Proposal", comment: "Row menu: drop an agent's proposed workspace whose proposing workspace was archived")
                : String(localized: "Decline Proposal…", comment: "Row menu: drop an agent's proposed workspace, with a reason")
            menu.addItem(ClosureMenuItem.make(title: title, key: "e") {
                model.askDecline(e)
            })
        } else if e.isProposal {
            // Acknowledging a proposal declines it: say so.
            let decline = ClosureMenuItem.make(title: String(localized: "Decline Proposal", comment: "Snooze menu: drop an agent's pull request proposal"), key: "e") {
                Task { await model.declineProposal(e) }
            }
            // Declining what is being opened would race the request.
            decline.isEnabled = model.proposalActions(for: e.workspace).canDecline
            let buttons = model.proposalActions(for: e.workspace)
            if buttons.offersSendBack {
                let send = ClosureMenuItem.make(title: String(localized: "Send to Agent", comment: "Proposal card, row, Peek: tell the agent its push was rejected and have it propose again"), key: "b") {
                    Task { await model.sendBackProposal(e) }
                }
                send.isEnabled = buttons.canSendBack
                menu.addItem(send)
            }
            menu.addItem(decline)
        } else {
            menu.addItem(ClosureMenuItem.make(title: String(localized: "Acknowledge", comment: "Snooze menu"), key: "e") {
                Task { await model.acknowledge(e) }
            })
        }
        return menu
    }

    private static func dot(_ color: Color) -> NSImage {
        let size = NSSize(width: 8, height: 8)
        let image = NSImage(size: size, flipped: false) { rect in
            NSColor(color).setFill()
            NSBezierPath(ovalIn: rect.insetBy(dx: 0.5, dy: 0.5)).fill()
            return true
        }
        return image
    }
}

/// A menu item that runs a closure; the item holds its target (AppKit
/// calls it on the main thread).
enum ClosureMenuItem {
    static func make(title: String, key: String = "", run: @escaping @MainActor () -> Void) -> NSMenuItem {
        let target = MenuAction(run)
        let item = NSMenuItem(title: title, action: #selector(MenuAction.fire), keyEquivalent: key)
        item.keyEquivalentModifierMask = []
        item.target = target
        item.representedObject = target
        return item
    }
}

final class MenuAction: NSObject {
    private let run: @MainActor () -> Void
    init(_ run: @escaping @MainActor () -> Void) { self.run = run }
    @objc func fire() { run() }
}
