import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// A question with choices in the row, the Board card and the key route
/// (boards 317, 318).
@MainActor struct QuestionCardTests {
    private func question(_ fields: [QuestionField]) -> Approval {
        Approval(id: "s1:24", sessionId: "s1", requestSeq: 24, toolKind: "question", title: "Where should tax be rounded?", question: Question(fields: fields))
    }

    private static let rounding = QuestionField(id: "where", kind: "choice", question: "Where should tax be rounded?",
                                                options: [QuestionOption(value: "order", label: "Per order"), QuestionOption(value: "line", label: "Per line item")])
    private static let regions = QuestionField(id: "regions", kind: "multi", question: "Which regions first?",
                                               options: [QuestionOption(value: "de", label: "Germany")])

    /// The row says “Choose” and the question, “Question” being the cyan
    /// waiting state's word; several questions say how many.
    @Test func theRowSaysChooseAndTheQuestion() {
        let one = question([Self.rounding])
        #expect(one.isQuestion)
        #expect(StateStyle.askLabel(state: SessionState.needsApproval, toolKind: "question").map { String(localized: $0) } == "Choose")
        #expect(Ask.approvalDetail(one).plain == "Where should tax be rounded?")
        #expect(Ask.approvalDetail(question([Self.regions, Self.rounding])).plain == "2 questions · Which regions first?")
    }

    /// The Board card's buttons answer at once only for one single choice
    /// of up to three options.
    @Test func quickOptionsOnlyForOneSmallChoice() {
        #expect(CardReply.quickOptions(question([Self.rounding])).count == 2)
        #expect(CardReply.quickOptions(question([Self.regions])).isEmpty, "a multiple choice goes through Answer…")
        #expect(CardReply.quickOptions(question([Self.rounding, Self.rounding])).isEmpty, "several questions go through Answer…")
        let four = QuestionField(id: "n", kind: "choice", question: "Which?", options: (1...4).map { QuestionOption(value: "\($0)", label: "\($0)") })
        #expect(CardReply.quickOptions(question([four])).isEmpty)
    }

    /// The peek carries the card for one question without a preview
    /// column; several questions or previews go through Answer… (board 318).
    @Test func thePeekCarriesOneSimpleQuestion() {
        #expect(AppModel.peekCarriesCard(question([Self.rounding])))
        #expect(!AppModel.peekCarriesCard(question([Self.rounding, Self.regions])))
        let shown = QuestionField(id: "t", kind: "choice", question: "How?", options: [QuestionOption(value: "a", label: "A", preview: "Total 1")])
        #expect(!AppModel.peekCarriesCard(question([shown])))
    }

    /// A question's notification (board 318): “choose · shop” under the
    /// workspace, the question as the body.
    @Test func theNotificationSaysChoose() {
        let n = SulkyKit.Notification(projectId: "shop", workspace: "shop/a", state: SessionState.needsApproval,
                                      lines: [Message(id: "question_asked", args: ["question": "Where should tax be rounded?"])])
        #expect(Notifier.isQuestion(n))
        #expect(Notifier.subtitle(n) == "choose · shop")
        #expect(n.localizedWhat == "Where should tax be rounded?")
        #expect(!Notifier.isQuestion(SulkyKit.Notification(state: SessionState.needsApproval)))
    }

    /// An approval without fields is no question (an older daemon, a
    /// permission).
    @Test func anEmptyFormIsNoQuestion() {
        #expect(!question([]).isQuestion)
        #expect(!Approval(id: "s1:9", toolKind: "execute").isQuestion)
    }

    // MARK: Who asks (board 319)

    private static let team = QuestionField(id: "team", kind: "choice", question: "Which team gets the issue?",
                                            options: [QuestionOption(value: "eng", label: "Engineering")])

    private func asked(fields: [QuestionField] = [], from: String = "mcp", server: String = "linear", confirm: Bool = false,
                       link: QuestionLink? = nil, message: String) -> Approval {
        let field = link != nil ? [QuestionField(id: "opened", kind: "choice", options: [QuestionOption(value: "opened", label: "Opened")])]
            : confirm ? [QuestionField(id: "continue", kind: "choice", options: [QuestionOption(value: "continue", label: "Continue")])] : fields
        let q = Question(fields: field, from: from, server: server, link: link, confirm: confirm, message: message)
        return Approval(id: "s1:30", sessionId: "s1", requestSeq: 30, toolKind: "question", title: message, question: q)
    }

    private static let signIn = QuestionLink(url: "https://mcp.linear.app/authorize?state=1", host: "mcp.linear.app", elicitationId: "e1")

    /// The row's label is the kind's word and its detail names who asks;
    /// the agent's own question keeps today's row.
    @Test func theRowNamesWhoAsks() {
        let form = asked(fields: [Self.team], message: "Which team gets the issue?")
        #expect(Ask.approvalDetail(form).plain == "linear: Which team gets the issue?")
        let confirm = asked(from: "harness", server: "", confirm: true, message: "Enable the plugin?")
        #expect(Ask.approvalDetail(confirm, harness: "claude").plain == "Claude Code: Enable the plugin?")
        #expect(Ask.approvalDetail(asked(from: "mcp", server: "", confirm: true, message: "Go on?")).plain == "an MCP server: Go on?")
        let link = asked(link: Self.signIn, message: "Authenticate with MCP server linear.")
        #expect(Ask.approvalDetail(link).plain == "linear: mcp.linear.app")
        #expect(Ask.approvalDetail(question([Self.rounding])).plain == "Where should tax be rounded?")
        func label(_ a: Approval) -> String? { StateStyle.askLabel(state: SessionState.needsApproval, toolKind: "question", question: a.question).map { String(localized: $0) } }
        #expect(label(form) == "Choose")
        #expect(label(confirm) == "Confirm")
        #expect(label(link) == "Open a Page")
    }

    /// A confirmation and a page have no option rows: the Board card and
    /// the notification's option buttons are not offered for them.
    @Test func aConfirmationHasNoOptions() {
        let confirm = asked(confirm: true, message: "Enable the plugin?")
        #expect(confirm.isQuestion)
        #expect(CardReply.quickOptions(confirm).isEmpty)
        #expect(CardReply.quickOptions(asked(link: Self.signIn, message: "Sign in")).isEmpty)
        #expect(AppModel.peekCarriesCard(confirm), "a confirmation answers in the peek")
        #expect(!AppModel.peekCarriesCard(asked(link: Self.signIn, message: "Sign in")), "a page opens the workspace on its card")
    }

    /// Open in Browser: the page opens first, then the daemon hears it was
    /// opened; only a web link opens, and a decline opens nothing.
    @Test func aPageOpensOnlyOnTheClick() async {
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        var opened: [URL] = []
        model.openPage = { opened.append($0) }
        let link = asked(link: Self.signIn, message: "Authenticate with MCP server linear.")
        #expect(opened.isEmpty, "nothing opens by itself")
        _ = await model.confirmOrOpen(link)
        #expect(opened == [URL(string: "https://mcp.linear.app/authorize?state=1")!])
        opened = []
        let odd = asked(link: QuestionLink(url: "file:///etc/passwd", host: "", elicitationId: ""), message: "Open it")
        #expect(await model.confirmOrOpen(odd) == false)
        #expect(opened.isEmpty, "no other scheme opens")
        _ = await model.confirmOrOpen(asked(confirm: true, message: "Enable the plugin?"))
        #expect(opened.isEmpty, "a confirmation opens nothing")
        await model.skip(link)
        #expect(opened.isEmpty, "Decline opens nothing")
    }

    /// The notification's lines: who asks, and the kind in the subtitle; a
    /// daemon that sends no “who” still reads as the agent's question.
    @Test func theNotificationNamesWhoAsks() {
        func note(_ id: String, _ args: [String: String]) -> SulkyKit.Notification {
            SulkyKit.Notification(projectId: "shop", workspace: "shop/a", state: SessionState.needsApproval, lines: [Message(id: id, args: args)])
        }
        let form = note("question_asked", ["question": "Which team?", "who": "linear"])
        #expect(Notifier.subtitle(form) == "choose · shop")
        #expect(form.localizedWhat == "linear asks: Which team?")
        #expect(note("question_asked", ["question": "Which team?"]).localizedWhat == "Which team?")
        let confirm = note("question_confirm", ["message": "Enable it?", "who": "Claude Code"])
        #expect(Notifier.isQuestion(confirm) && Notifier.questionKind(confirm) == .confirm)
        #expect(Notifier.subtitle(confirm) == "confirm · shop")
        #expect(confirm.localizedWhat == "Claude Code asks: Enable it?")
        let link = note("question_link", ["message": "Authenticate.", "host": "mcp.linear.app", "who": "linear"])
        #expect(Notifier.questionKind(link) == .link)
        #expect(Notifier.subtitle(link) == "open a page · shop")
        #expect(link.localizedWhat == "linear asks you to open mcp.linear.app: Authenticate.")
    }
}
