import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// An agent's question with choices (boards 317, 318) against the fake
/// agent's QUESTION: the card's scope and keys, Send Answer, several
/// questions, Skip, and the quick paths that must not answer it.
@Suite(.serialized)
struct QuestionLiveTests {
    @MainActor private func asked(_ prompt: String, _ model: AppModel, _ api: SulkyClient) async throws -> Approval {
        try await startSession(api, workspace: "web/a", prompt: prompt)
        try await waitUntil("web/a asks") { model.row("web/a")?.session?.state == SessionState.needsApproval }
        model.select(ref: "web/a")
        try await waitUntil("the question in the shown session") { model.questionApproval != nil }
        return try #require(model.questionApproval)
    }

    /// The card's keys: 2 picks Green, ↩ (Send Answer) sends its value;
    /// Allow, Deny and the plan's keys stay off.
    @Test func digitPicksAndReturnSends() async throws {
        try await withApp { d, model, api in
            let q = try await asked("QUESTION", model, api)
            #expect(q.question?.fields.first?.options.map(\.label) == ["Red", "Green", "Blue"])
            #expect(model.activeScopes.contains(.questionCard))
            #expect(!model.activeScopes.contains(.approvalCard) && !model.activeScopes.contains(.planCard), "a question is never allowed or denied")
            #expect(model.answerableApproval == nil && !model.canQuickDecide(q, Decision.allowOnce))
            let send = AppCommand.command(.sendAnswer)
            #expect(send.isEnabled(model), "nothing is required: Send Answer can go")
            let two = try #require(AppCommand.forKey("2", scopes: model.activeScopes))
            #expect(two.id == .questionOption2 && two.isEnabled(model))
            two.run(model)
            #expect(model.draft(for: q).isPicked(1))
            send.run(model)
            try await waitUntil("the answer arrived") { model.session.entries.contains { $0.kind == "message" && $0.text.contains(#""question_0":"Green""#) } }
            #expect(model.questionApproval == nil)
            #expect(model.result?.text.contains("Green") == true, "the result line says the answer")
            #expect(model.session.entries.contains { $0.kind == "decision" && $0.toolKind == "question" })
        }
    }

    /// The keyboard row (board 317): ↓ ↓ and Space pick Green, ⇥ asks the
    /// Other field for focus; then the peek carries the card and ↩ there
    /// sends (board 318).
    @Test func keyboardRowAndThePeek() async throws {
        try await withApp { d, model, api in
            let q = try await asked("QUESTION", model, api)
            let down = AppCommand.command(.questionRowDown)
            #expect(down.isEnabled(model))
            down.run(model)
            down.run(model)
            #expect(model.draft(for: q).cursor == 1 && model.draft(for: q).picks.isEmpty, "the row moves, nothing picked yet")
            AppCommand.command(.toggleQuestionRow).run(model)
            #expect(model.draft(for: q).isPicked(1))
            let tab = AppCommand.command(.questionOtherField)
            let focus = model.questionOtherFocus
            if tab.isEnabled(model) {
                tab.run(model)
                #expect(model.questionOtherFocus == focus + 1)
            }
            #expect(AppModel.peekCarriesCard(q))
            model.peek.open(model)
            await model.peek.answer(model, open: false)
            try await waitUntil("the answer arrived") { model.session.entries.contains { $0.kind == "message" && $0.text.contains(#""question_0":"Green""#) } }
        }
    }

    /// Several questions: ↩ goes on until the last; the multiple choice
    /// toggles; the Other text goes under its own id.
    @Test func severalQuestionsStepByStep() async throws {
        try await withApp { d, model, api in
            let q = try await asked("QUESTION:multi", model, api)
            #expect(model.draft(for: q).count == 2)
            model.pickQuestionOption(1)
            model.sendOrNext(q)
            #expect(model.draft(for: q).step == 1 && model.draft(for: q).isMulti)
            model.pickQuestionOption(1)
            model.pickQuestionOption(3)
            model.editDraft(q) { $0.texts["question_1_custom"] = "XL" }
            model.sendOrNext(q)
            try await waitUntil("the answers arrived") {
                model.session.entries.contains { $0.kind == "message" && $0.text.contains(#""question_1":["S","L"]"#) && $0.text.contains(#""question_1_custom":"XL""#) }
            }
        }
    }

    /// A required question (Codex): Send Answer waits for the pick; x
    /// skips it and the agent hears “declined”.
    @Test func requiredWaitsAndSkipDeclines() async throws {
        try await withApp { d, model, api in
            let q = try await asked("QUESTION:codex", model, api)
            #expect(!AppCommand.command(.sendAnswer).isEnabled(model), "answer needed")
            let x = try #require(AppCommand.forKey("x", scopes: model.activeScopes))
            #expect(x.id == .skipQuestion)
            x.run(model)
            try await waitUntil("declined") { model.session.entries.contains { $0.kind == "message" && $0.text.contains("declined") } }
            #expect(model.questionApproval == nil && model.draft(for: q).picks.isEmpty)
        }
    }

    /// The Board card's option button answers at once (board 318).
    @Test func boardOptionAnswers() async throws {
        try await withApp { d, model, api in
            let q = try await asked("QUESTION", model, api)
            let row = try #require(model.row("web/a"))
            #expect(CardReply.question(row)?.id == q.id && CardReply.approval(row) == nil)
            #expect(CardReply.quickOptions(q).map(\.label) == ["Red", "Green", "Blue"])
            await CardReply.answer(model, q, option: 2)
            try await waitUntil("the answer arrived") { model.session.entries.contains { $0.kind == "message" && $0.text.contains(#""question_0":"Blue""#) } }
        }
    }
}
