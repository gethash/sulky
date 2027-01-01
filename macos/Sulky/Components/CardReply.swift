import SulkyKit
import SwiftUI

/// Answer a Board card where it stands (CardReply README): on an approval
/// Snooze, Deny `x` and Allow `a` (Allow Once); on a question, a finished
/// turn or a rate limit a one-line “Reply…” field and Snooze, which turns
/// into Send ↩ while there is text. Shown on the selected or hovered card;
/// longer answers belong in the composer (↩ on the card opens the
/// workspace).
struct CardReply: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    /// The card's entry (`BoardCard.askEntry`): the daemon's when it has
    /// one, which snooze needs.
    let entry: InboxEntry?
    let selected: Bool
    @State private var draft = ""
    @FocusState private var focused: Bool

    /// Whether the card has anything to answer here. An approval is
    /// answered only on the selected card, which shows what it asks in
    /// full; hover offers nothing to click for it (no allow by a passing
    /// pointer).
    static func shows(_ row: BoardRow, entry: InboxEntry?, selected: Bool) -> Bool {
        approval(row) != nil || question(row) != nil ? selected : entry.map(PeekModel.canReply) == true
    }

    /// The card's open question (board 318): its options as buttons when it
    /// is one single choice of up to three, else Answer….
    static func question(_ row: BoardRow) -> Approval? {
        row.approvals.first { $0.isOpen && $0.isQuestion }
    }

    /// The options a click answers at once: one single-choice question of at
    /// most three options, none required to take a note.
    static func quickOptions(_ a: Approval) -> [QuestionOption] {
        guard let q = a.question, q.fields.count == 1, !QuestionDraft(q).isSynthetic, let f = q.fields.first, f.kind == QuestionDraft.Kind.choice,
              (1...3).contains(f.options.count) else { return [] }
        return f.options
    }

    // MARK: Actions (the buttons and the tests call these)

    /// An option button of a question: answers with that option at once.
    static func answer(_ model: AppModel, _ q: Approval, option i: Int) async {
        var d = QuestionDraft(q.question ?? Question())
        guard d.pick(i) else { return }
        await model.answer(q, draft: d)
    }

    /// Continue on a confirmation.
    @discardableResult
    static func confirm(_ model: AppModel, _ q: Approval) async -> Bool {
        guard q.question?.confirm == true else { return false }
        return await model.confirmOrOpen(q)
    }

    /// Deny or Allow Once on the card's open approval.
    @discardableResult
    static func decide(_ model: AppModel, _ row: BoardRow, _ decision: String) async -> Bool {
        guard let a = approval(row), model.canQuickDecide(a, decision) else { return false }
        await model.decide(a, decision: decision)
        return true
    }

    /// The one-line reply to the card's entry.
    static func send(_ model: AppModel, _ entry: InboxEntry, _ text: String) async -> Bool {
        await model.reply(entry, text)
    }

    /// The open approval the buttons answer; a plan's switch stays with
    /// its own card in the session.
    static func approval(_ row: BoardRow) -> Approval? {
        row.approvals.first { $0.isOpen && $0.toolKind != "switch_mode" && !$0.isQuestion }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let a = Self.approval(row), selected {
                // The ask in full before the buttons answer it.
                ApprovalSubject(approval: a, maxValue: 120).padding(.vertical, 2)
                HStack(spacing: 6) {
                    snooze
                    Spacer(minLength: 0)
                    if model.canQuickDecide(a, Decision.rejectOnce) {
                        Button { Task { await Self.decide(model, row, Decision.rejectOnce) } } label: {
                            labelled(Text("Deny", comment: "Card"), key: AppCommand.command(.deny).key)
                        }
                        .accessibilityIdentifier("card.deny")
                    }
                    if model.canQuickDecide(a, Decision.allowOnce) {
                        Button { Task { await Self.decide(model, row, Decision.allowOnce) } } label: {
                            labelled(Text("Allow", comment: "Card reply: Allow Once"), key: AppCommand.command(.allowOnce).key)
                        }
                        .buttonStyle(.borderedProminent)
                        .help(Text("Allow Once", comment: "Card"))
                        .accessibilityIdentifier("card.allow")
                    }
                }
            } else if let q = Self.question(row), selected, let asker = q.question.map(QuestionAsker.init), asker.kind != .choose {
                // A confirmation answers here: Continue and Decline. A page
                // to open only opens the workspace on its card, where the
                // host and the URL are to be read before the click (board 319).
                HStack(spacing: 6) {
                    snooze
                    Spacer(minLength: 0)
                    if asker.kind == .confirm {
                        Button { Task { await model.skip(q) } } label: {
                            labelled(Text("Decline", comment: "Question card: turn down a confirmation or a page to open"), key: "x")
                        }
                        .accessibilityIdentifier("card.decline")
                        Button { Task { await Self.confirm(model, q) } } label: {
                            labelled(Text("Continue", comment: "Question card: go on with what the MCP server or the harness asked"), key: "↩")
                        }
                        .buttonStyle(.borderedProminent)
                        .accessibilityIdentifier("card.continue")
                    } else {
                        Button { model.openQuestion(ref: row.ref) } label: {
                            labelled(Text("Open…", comment: "Board card and peek: open the workspace on the page an MCP server asks you to open"), key: "↩")
                        }
                        .buttonStyle(.borderedProminent)
                        .accessibilityIdentifier("card.openPage")
                    }
                }
            } else if let q = Self.question(row), selected {
                let quick = Self.quickOptions(q)
                if !quick.isEmpty {
                    HStack(spacing: 6) {
                        ForEach(Array(quick.enumerated()), id: \.offset) { i, o in
                            Button { Task { await Self.answer(model, q, option: i) } } label: { Text(verbatim: "\(i + 1) \(o.label)") }
                                .accessibilityIdentifier("card.option.\(i + 1)")
                        }
                    }
                }
                HStack(spacing: 6) {
                    snooze
                    Spacer(minLength: 0)
                    Button { Task { await model.skip(q) } } label: {
                        labelled(Text("Skip", comment: "Card reply, question card: skip the agent's question"), key: "x")
                    }
                    .accessibilityIdentifier("card.skip")
                    Button { model.openQuestion(ref: row.ref) } label: {
                        labelled(Text("Answer…", comment: "Row menu, Peek, Board card: open the workspace on the agent's question"), key: "↩")
                    }
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("card.answer")
                }
            } else if let e = entry, PeekModel.canReply(e) {
                HStack(spacing: 6) {
                    TextField(text: $draft) { Text("Reply…", comment: "Card reply: the one-line field") }
                        .textFieldStyle(.plain)
                        .font(.style(.body))
                        .padding(.horizontal, 8)
                        .frame(height: 24)
                        .overlay(RoundedRectangle(cornerRadius: 7)
                            .strokeBorder(draft.isEmpty ? Palette.lineStrong : Palette.ink, lineWidth: draft.isEmpty ? 0.5 : 1))
                        .focused($focused)
                        .onSubmit { send(e) }
                        .onExitCommand { focused = false }
                        .accessibilityLabel(Text("Reply to \(row.workspace.displayTitle)", comment: "Card reply: the field for VoiceOver"))
                        .accessibilityIdentifier("card.reply")
                    if draft.trimmingCharacters(in: .whitespaces).isEmpty {
                        snooze
                    } else {
                        Button { send(e) } label: { Text("Send ↩", comment: "Card reply: send the one-line reply") }
                            .accessibilityIdentifier("card.send")
                    }
                }
                if held(e) {
                    Text("sends at \(clockTime(unixSeconds: e.rateLimitResetsAt))", comment: "Card reply: a reply held until the rate limit resets")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
        }
        .controlSize(.small)
        // p (Reply) on the Board: no composer there, so the selected card's
        // field takes the focus.
        .onReceive(NotificationCenter.default.publisher(for: .focusComposer)) { _ in
            if selected, model.view == .board { focused = true }
        }
    }

    @ViewBuilder private var snooze: some View {
        if let e = entry, !e.id.isEmpty {
            Button { model.showSnoozeMenu(for: e) } label: { Text("Snooze", comment: "Card reply: opens the snooze menu") }
                .accessibilityIdentifier("card.snooze")
        }
    }

    private func labelled(_ title: Text, key: String?) -> some View {
        HStack(spacing: 5) {
            title
            if let key { Text(verbatim: key).font(.style(.meta)).opacity(0.6) }
        }
    }

    private func held(_ e: InboxEntry) -> Bool {
        e.state == SessionState.rateLimited && e.rateLimitResetsAt > Int(AppClock.now.timeIntervalSince1970)
    }

    /// `session.prompt` like the peek: held until the reset on a rate
    /// limit. The card collapses to its new state; the selection stays.
    private func send(_ e: InboxEntry) {
        let text = draft
        Task {
            guard await Self.send(model, e, text) else { return }
            draft = ""
            focused = false
        }
    }
}
