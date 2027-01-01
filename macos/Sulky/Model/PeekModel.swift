import AppKit
import Observation
import SulkyKit
import SwiftUI

/// The peek (Space, ⌘Y; PeekPanel README): the ask of one inbox row with
/// just enough of its last turn to answer it, without changing the
/// selected session. ↑↓ move to the next ask; an answer moves on by
/// itself; Esc returns to exactly where you were.
@Observable final class PeekModel {
    private(set) var isOpen = false
    /// The entry shown (`key`).
    private(set) var current: String?
    /// The last turn of its session (`session.transcript`).
    private(set) var entries: [Entry] = []
    private(set) var loading = false
    /// What you write in the peek's field; ⌘↩ (a routed command) reads it.
    var draft = ""
    /// The suggestion ⇥ put into the field last.
    var suggestion: Int?
    /// Bumped when the field should take focus (p, 1–3, ⇥).
    private(set) var focusField = 0
    /// The sidebar had focus when the peek opened: it gets it back.
    private var sidebarHadFocus = false
    /// The listed rows when the peek last moved: where to go when the shown
    /// one leaves.
    private var order: [String] = []
    private var generation = 0
    private var staged = false

    /// An entry's identity in the peek: its id, or its workspace for a
    /// daemon without ids.
    static func key(_ e: InboxEntry) -> String { e.id.isEmpty ? "ws:" + e.workspace : e.id }

    func entry(in model: AppModel) -> InboxEntry? {
        guard let current else { return nil }
        return model.inbox.first { Self.key($0) == current }
    }

    /// The gallery's peek: an entry and its last turn, without a daemon.
    func stage(_ e: InboxEntry, entries: [Entry], draft: String = "", suggestion: Int? = nil) {
        staged = true
        isOpen = true
        current = Self.key(e)
        self.entries = entries
        self.draft = draft
        self.suggestion = suggestion
    }

    // MARK: Open, move, close

    /// Space or ⌘Y on the selected row.
    func open(_ model: AppModel) {
        // Snoozed rows are put aside: the peek moves over what waits.
        if model.currentEntry?.isSnoozed == true || model.plannerRowID != nil { return }
        guard let e = model.currentEntry ?? model.listed.first else { return }
        sidebarHadFocus = model.sidebarFocused
        isOpen = true
        show(e, model)
        AccessibilityNotification.Announcement(Self.label(e)).post()
    }

    func close() {
        guard isOpen else { return }
        isOpen = false
        current = nil
        entries = []
        draft = ""
        suggestion = nil
        generation += 1
        if sidebarHadFocus { NotificationCenter.default.post(name: .focusSidebar, object: nil) }
    }

    /// ↓ ↑: the next or previous ask, with the panel still open.
    func move(_ by: Int, _ model: AppModel) {
        let rows = model.listed
        guard !rows.isEmpty else { return }
        let i = rows.firstIndex { Self.key($0) == current }
        let next = rows[i.map { max(0, min(rows.count - 1, $0 + by)) } ?? 0]
        guard Self.key(next) != current else { return }
        show(next, model)
        AccessibilityNotification.Announcement(Self.label(next)).post()
    }

    /// After an answer: the next ask, or close when none is left.
    func advance(_ model: AppModel) {
        let keys = model.listed.map(Self.key)
        guard let id = current, let i = order.firstIndex(of: id) else {
            if let e = model.listed.first(where: { Self.key($0) != current }) { show(e, model) } else { close() }
            return
        }
        let next = order[(i + 1)...].first { keys.contains($0) } ?? order[..<i].last { keys.contains($0) }
        if let next, let e = model.listed.first(where: { Self.key($0) == next }) {
            show(e, model)
            AccessibilityNotification.Announcement(Self.label(e)).post()
        } else {
            close()
        }
    }

    /// A new inbox: the shown entry left (answered elsewhere) → the next.
    func inboxChanged(_ model: AppModel) {
        guard isOpen, !staged else { return }
        let keys = model.listed.map(Self.key)
        if let id = current, keys.contains(id) {
            order = keys
        } else {
            advance(model)
        }
    }

    private func show(_ e: InboxEntry, _ model: AppModel) {
        let key = Self.key(e)
        if key != current {
            draft = ""
            suggestion = nil
        }
        current = key
        // The row marked in the sidebar is never hidden in a folded group.
        if !staged { model.revealInGroup(e) }
        order = model.listed.map(Self.key)
        guard !staged else { return }
        entries = []
        generation += 1
        let gen = generation
        guard !e.sessionId.isEmpty else { return }
        loading = true
        let client = model.client
        Task { [weak self] in
            let t = try? await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: e.sessionId, limit: 80))
            guard let self, gen == generation else { return }
            loading = false
            entries = t?.entries ?? []
        }
    }

    // MARK: Actions

    /// ↩ or Send: the field's text to the session; ⌘↩ also opens it.
    func send(_ model: AppModel, open: Bool = false) async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let e = entry(in: model), canReply(e), !text.isEmpty else { return }
        let now = Int(AppClock.now.timeIntervalSince1970)
        let wait = e.state == SessionState.rateLimited && e.rateLimitResetsAt > now
        let running = [SessionState.running, SessionState.starting, SessionState.needsApproval, SessionState.stalled].contains(e.state)
        let ref = e.workspace
        let done = wait ? String(localized: "\(ref) sends it when the limit resets")
            : running ? String(localized: "queued for \(ref) – sends when the turn ends", comment: "Result line")
            : String(localized: "sent to \(ref)")
        guard await model.perform(SulkyMethods.sessionPrompt,
                                  SessionPromptParams(session: e.sessionId, text: text, afterReset: wait, afterTurn: running && !wait),
                                  done: done) != nil else { return }
        draft = ""
        if open {
            close()
            // You answered it; it is no review item you looked at.
            model.open(e, acknowledgeReview: false)
        } else {
            advance(model)
        }
    }

    /// a, A, x on an approval in the peek.
    func decide(_ decision: String, _ model: AppModel) async {
        guard let e = entry(in: model), let a = e.approvals.first(where: \.isOpen), model.canQuickDecide(a, decision) else { return }
        await model.decide(a, decision: decision)
        advance(model)
    }

    /// x on a question: skips it and moves on.
    func skip(_ model: AppModel) async {
        guard let e = entry(in: model), let a = e.approvals.first(where: \.isOpen), a.isQuestion else { return }
        await model.skip(a)
        advance(model)
    }

    /// ↩ on a question the peek carries: sends the answer and moves on;
    /// ⌘↩ (`open`) sends and opens the workspace.
    func answer(_ model: AppModel, open: Bool) async {
        guard let e = entry(in: model), let a = e.approvals.first(where: \.isOpen), AppModel.peekCarriesCard(a) else { return }
        let d = model.draft(for: a)
        guard d.canSend, await model.answer(a, draft: d) else { return }
        if open {
            close()
            model.open(e)
        } else {
            advance(model)
        }
    }

    /// a and x on an Approve Plan: the agent's default option or Keep
    /// Planning, by the option's id.
    func decidePlan(_ option: ApprovalOption, _ model: AppModel) async {
        guard let e = entry(in: model), let a = e.approvals.first(where: \.isOpen), a.toolKind == "switch_mode" else { return }
        await model.decide(a, decision: option.kind, optionID: option.optionId)
        advance(model)
    }

    /// u, c, R, Open Pull Request: the one remedy of the other asks.
    func remedy(_ model: AppModel) async {
        guard let e = entry(in: model) else { return }
        switch e.state {
        case SessionState.setupFailed:
            await model.retrySetup(ref: e.workspace)
        case SessionState.stalled:
            await model.perform(SulkyMethods.sessionCancel, Target(session: e.sessionId), done: String(localized: "turn cancelled"))
        case SessionState.error:
            await model.perform(SulkyMethods.sessionReclaim, Target(session: e.sessionId), done: String(localized: "reclaimed"))
        default:
            if e.isProposal {
                // Refused (it is opening already) or failed: the proposal
                // stays, so does the panel.
                guard await model.openProposal(e) else { return }
                break
            }
            if e.isWorkspaceProposal {
                await model.startProposal(e)
                break
            }
            guard let r = e.review, r.kind == ReviewKind.prReady, let url = URL(string: r.prUrl) else { return }
            NSWorkspace.shared.open(url)
            await model.acknowledge(e, quiet: true)
        }
        advance(model)
    }

    /// 1–3: a suggestion into the field; ⇥: the next one (to edit).
    func pick(_ i: Int, _ suggestions: [String]) {
        guard suggestions.indices.contains(i) else { return }
        suggestion = i
        draft = suggestions[i]
        focusField += 1
    }

    func cycleSuggestion(_ suggestions: [String]) {
        guard !suggestions.isEmpty else { return }
        pick(suggestion.map { ($0 + 1) % suggestions.count } ?? 0, suggestions)
    }

    func takeFocus() { focusField += 1 }

    /// Whether the peek takes a reply: a question, a finished turn, a rate
    /// limit (sent at the reset) of a session that still runs.
    func canReply(_ e: InboxEntry) -> Bool { Self.canReply(e) }

    /// Shared with the Board's CardReply.
    static func canReply(_ e: InboxEntry) -> Bool {
        guard !e.sessionId.isEmpty, !e.ended, e.approvals.allSatisfy({ !$0.isOpen }) else { return false }
        if e.review?.kind == ReviewKind.prReady || e.isAgentProposal { return false }
        return [SessionState.awaitingInput, SessionState.rateLimited].contains(e.state)
    }

    /// For VoiceOver: “search-ui, waiting 6 minutes, shop”.
    static func label(_ e: InboxEntry) -> String {
        let word = String(localized: StateStyle(e.state).word)
        return "\(shortName(e.workspace)), \(word) \(spokenAge(since: e.since)), \(e.projectName)"
    }

    // MARK: The last turn

    /// The last prompt of the shown session.
    var lastPrompt: String? {
        entries.last { $0.kind == "prompt" }?.text
    }

    private var lastTurn: ArraySlice<Entry> {
        guard let i = entries.lastIndex(where: { $0.kind == "prompt" }) else { return entries[...] }
        return entries[(i + 1)...]
    }

    /// The agent's last words in this turn: the question as it wrote it.
    var lastMessage: String? {
        lastTurn.last { $0.kind == "message" }?.text
    }

    /// What the turn did, for a line drawn with code and colors: the edited
    /// files with their counts (at most two), how many more, the last
    /// command. Only what the transcript says.
    var turnParts: (edits: [(name: String, counts: String)], more: Int, command: String?) {
        var edits: [(name: String, counts: String)] = []
        for e in lastTurn where e.kind == "tool_call" && e.toolKind == "edit" {
            let name = e.files.first.map { ($0.path as NSString).lastPathComponent } ?? ""
            guard !name.isEmpty, !edits.contains(where: { $0.name == name }) else { continue }
            edits.append((name, Self.counts(in: e.text)))
        }
        let run = lastTurn.last(where: { $0.kind == "tool_call" && $0.toolKind == "execute" })?.text
        return (Array(edits.prefix(2)), max(0, edits.count - 2), run?.isEmpty == false ? run : nil)
    }

    /// “+41 −17” at the end of a tool line, as the daemon writes it.
    static func counts(in text: String) -> String {
        let count = /^[+−-]\d+$/
        return text.split(separator: " ").suffix(2).filter { $0.wholeMatch(of: count) != nil }.joined(separator: " ")
    }

    /// Replies the agent offered: a numbered or lettered list of two or
    /// three choices in a message that asks something. sulky never invents
    /// answers: no list, no suggestions.
    static func suggestions(in message: String) -> [String] {
        guard message.contains("?") else { return [] }
        let item = /^\s*(?:\*\*)?\(?(?:[1-9]|[a-cA-C])[.)](?:\*\*)?\s+(.+?)\s*$/
        var blocks: [[String]] = []
        var current: [String] = []
        for line in message.split(separator: "\n", omittingEmptySubsequences: false) {
            if let m = String(line).firstMatch(of: item) {
                current.append(String(m.1).replacingOccurrences(of: "**", with: ""))
            } else if !line.trimmingCharacters(in: .whitespaces).isEmpty {
                if !current.isEmpty { blocks.append(current) }
                current = []
            }
        }
        if !current.isEmpty { blocks.append(current) }
        guard let last = blocks.last, (2...3).contains(last.count), last.allSatisfy({ $0.count <= 80 }) else { return [] }
        return last
    }
}

extension Foundation.Notification.Name {
    /// The peek closed: the sidebar takes focus again.
    static let focusSidebar = Foundation.Notification.Name("io.sulky.focusSidebar")
}
