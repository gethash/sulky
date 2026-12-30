import SulkyKit
import SwiftUI
@testable import Sulky

/// Boards 317 and 318: an agent's question with choices – the card above
/// the composer in its states, its lines in the transcript, the inbox rows.
extension Fixtures {
    static let roundingField = QuestionField(id: "where", kind: "choice", title: "Rounding", question: "Where should tax be rounded?",
                                             options: [QuestionOption(value: "order", label: "Per order", description: "Round once in `orderTotal()`; line items stay exact."),
                                                       QuestionOption(value: "line", label: "Per line item", description: "Keep rounding each item in `lineTax()`, as today."),
                                                       QuestionOption(value: "invoice", label: "In the invoice only", description: "Leave the cart exact and round when the invoice is written.")],
                                             other: QuestionOther(id: "where_other", label: "Other"))
    static let checksField = QuestionField(id: "checks", kind: "multi", title: "Checks", question: "Which checks should run before the commit?",
                                           options: [QuestionOption(value: "unit", label: "Unit tests", description: "`npm test -- cart`"),
                                                     QuestionOption(value: "lint", label: "Lint", description: "`npm run lint`"),
                                                     QuestionOption(value: "tsc", label: "Type check", description: "`tsc --noEmit`"),
                                                     QuestionOption(value: "e2e", label: "End-to-end", description: "Playwright, about 4 minutes")],
                                           other: QuestionOther(id: "checks_other", label: "Other"))
    static let changelogField = QuestionField(id: "changelog", kind: "bool", title: "Changelog", question: "Add a line to the changelog?")
    static let codexField = QuestionField(id: "mode", kind: "choice", question: "Which rounding mode should orderTotal() use?", required: true,
                                          options: [QuestionOption(value: "Half up (Recommended)", label: "Half up (Recommended)", description: "Use the common commercial rounding."),
                                                    QuestionOption(value: "Half even", label: "Half even", description: "Banker’s rounding, as the invoice service does."),
                                                    QuestionOption(value: "None of the above", label: "None of the above", description: "Provide a different answer in the note field.")],
                                          other: QuestionOther(id: "mode_note", label: "Additional answer or note"))
    static let totalsField = QuestionField(id: "totals", kind: "choice", question: "How should the cart show the totals?",
                                           options: [QuestionOption(value: "under", label: "Totals under the items", description: "One tax line for the order.",
                                                                    preview: "Subtotal          42.00\nTax 8 %            3.36\n──────────────────────\nTotal             45.36"),
                                                     QuestionOption(value: "beside", label: "Tax beside each item", description: "A tax column, the order total below.",
                                                                    preview: "Item       Net   Tax\nShirt    20.00  1.60\nMug      22.00  1.76"),
                                                     QuestionOption(value: "collapsed", label: "Collapsed", description: "Only the total; a disclosure shows the rest.")],
                                           other: QuestionOther(id: "totals_other", label: "Other"))

    static func questionApproval(_ fields: [QuestionField], afterTurn: Bool = false, ago seconds: Int = 12) -> Approval {
        let q = Question(fields: fields, afterTurn: afterTurn)
        return Approval(id: "s1:24", sessionId: "s1", requestSeq: 24, requestedAt: ago(seconds), toolKind: "question", title: q.text, question: q)
    }
}

extension Scenes {
    /// The card on its own, its draft as given.
    @MainActor private static func questionCard(_ a: Approval, harness: String = "claude", skipEnds: Bool = false,
                                                width: CGFloat = 560, _ change: (inout QuestionDraft) -> Void = { _ in }) -> some View {
        let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, harnesses: skipEnds ? [HarnessInfo(name: harness, skipEndsTurn: true)] : [])
        var d = QuestionDraft(a.question ?? Question())
        change(&d)
        m.questionDrafts[a.id] = d
        return QuestionCard(approval: a, harness: harness).environment(m).frame(width: width)
    }

    static let questionScenes: [GalleryScene] = [
        GalleryScene(id: "317-question-card", source: .board, title: "One question (Claude Code): the approval card's shape, its options as rows; 1 is picked, Send Answer sends it", width: 620) {
            AnyView(questionCard(Fixtures.questionApproval([Fixtures.roundingField])) { $0.pick(0) }.padding(30))
        },
        GalleryScene(id: "317-question-multi", source: .board, title: "Several answers to one question: checkboxes, “pick any”; the keyboard row (3) has the fill", width: 620) {
            AnyView(questionCard(Fixtures.questionApproval([Fixtures.checksField], ago: 40)) { $0.pick(0); $0.pick(1); $0.move(1) }.padding(30))
        },
        GalleryScene(id: "317-question-steps", source: .board, title: "Several questions: one at a time under a step row; Next, and on the last Send Answers", width: 620) {
            let a = Fixtures.questionApproval([Fixtures.roundingField, Fixtures.checksField, Fixtures.changelogField], ago: 60)
            return AnyView(VStack(alignment: .leading, spacing: 20) {
                questionCard(a) { $0.pick(0); _ = $0.next(); $0.pick(0); $0.pick(1) }
                questionCard(a) { $0.pick(0); _ = $0.next(); $0.pick(0); _ = $0.next(); $0.pick(0) }
            }.padding(30))
        },
        GalleryScene(id: "317-question-codex", source: .board, title: "An answer the agent needs (Codex): Send Answer waits for a pick; Skip still works", width: 620) {
            AnyView(questionCard(Fixtures.questionApproval([Fixtures.codexField], ago: 120), harness: "codex").padding(30))
        },
        GalleryScene(id: "317-question-preview", source: .board, title: "Options with a preview (Claude Code): the picked option's preview beside the list", width: 620) {
            AnyView(questionCard(Fixtures.questionApproval([Fixtures.totalsField], ago: 20)) { $0.pick(0) }.padding(30))
        },
        GalleryScene(id: "317-question-preview-narrow", source: .board, title: "Under 560 pt of card width the preview moves under the list", width: 540) {
            AnyView(questionCard(Fixtures.questionApproval([Fixtures.totalsField], ago: 20), width: 480) { $0.pick(0) }.padding(30))
        },
        GalleryScene(id: "317-question-harnesses", source: .board, title: "OpenCode ends its turn on Skip; Codex's question that outlived the turn", width: 620) {
            AnyView(VStack(alignment: .leading, spacing: 20) {
                questionCard(Fixtures.questionApproval([Fixtures.changelogField], ago: 30), harness: "opencode", skipEnds: true)
                questionCard(Fixtures.questionApproval([Fixtures.roundingField], afterTurn: true, ago: 180), harness: "codex")
            }.padding(30))
        },
        GalleryScene(id: "317-question-transcript", source: .board, title: "In the transcript: waiting for you, then what was chosen; skipped and withdrawn", width: 620) {
            let q = Fixtures.roundingField.question
            let entries = [
                Entry(seq: 24, ts: Fixtures.ago(60), kind: "permission", text: q, toolKind: "question"),
                Entry(seq: 25, ts: Fixtures.ago(50), kind: "decision", text: "answered: Per order · “keep invoice.ts as it is”", toolKind: "question", approval: "s1:24"),
                Entry(seq: 26, ts: Fixtures.ago(40), kind: "decision", text: "declined: " + q, toolKind: "question", approval: "s1:24"),
                Entry(seq: 27, ts: Fixtures.ago(30), kind: "decision", text: "withdrawn: " + q, toolKind: "question", approval: "s1:24"),
            ]
            return AnyView(VStack(alignment: .leading, spacing: 6) {
                ToolLine(entry: entries[0]).environment(\.waitingRequests, [24])
                ForEach(entries.dropFirst(), id: \.seq) { ToolLine(entry: $0) }
            }
            .environment(\.questionTexts, [24: q])
            .padding(24).frame(width: 620, alignment: .leading)
            .environment(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)))
        },
        GalleryScene(id: "318-question-rows", source: .board, title: "The row: “Choose” and the question; several questions say how many; the Board card's option buttons", width: 720) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            @MainActor func entry(_ a: Approval) -> InboxEntry { Fixtures.entry(Fixtures.shop, "checkout-v2", Fixtures.checkout, approvals: [a]) }
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                SidebarList {
                    InboxRow(entry: entry(Fixtures.questionApproval([Fixtures.roundingField])))
                    InboxRow(entry: entry(Fixtures.questionApproval([Fixtures.checksField, Fixtures.roundingField, Fixtures.changelogField], ago: 60)))
                }
                .frame(width: 330)
            }.padding(16).environment(m))
        },
        GalleryScene(id: "318-question-peek", source: .board, title: "Peek (Space): one question carries the card itself; ↩ sends, ⌘↩ sends and opens", width: 1000, height: 640, window: true) {
            let a = Fixtures.questionApproval([Fixtures.roundingField])
            let e = Fixtures.entry(Fixtures.shop, "checkout-v2", Fixtures.checkout, approvals: [a])
            let m = AppModel.staged(status: Fixtures.status, inbox: [e] + Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2",
                                    entries: Fixtures.transcript, approvals: [a])
            var d = QuestionDraft(a.question ?? Question())
            d.pick(0)
            m.questionDrafts[a.id] = d
            m.peek.stage(e, entries: Fixtures.searchTurn)
            return mainWindow(m)
        },
    ]
}
