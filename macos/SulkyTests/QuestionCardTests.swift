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
}
