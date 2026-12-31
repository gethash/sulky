import SulkyKit
import SwiftUI

/// Answering an agent's question with choices (boards 317, 318): the card's
/// draft, Send Answer and Skip, the result line.
extension AppModel {
    /// The shown session's open question, which the card above the composer
    /// and the keys 1–9, ↩ and x answer.
    var questionApproval: Approval? {
        if keyPlan != nil { return nil }
        return session.openApprovals.first.flatMap { $0.isQuestion ? $0 : nil }
    }

    /// The draft of a question, made when first asked for.
    func draft(for a: Approval) -> QuestionDraft {
        if let d = questionDrafts[a.id] { return d }
        return QuestionDraft(a.question ?? Question())
    }

    /// Changes the draft of a question.
    func editDraft(_ a: Approval, _ change: (inout QuestionDraft) -> Void) {
        var d = draft(for: a)
        change(&d)
        questionDrafts[a.id] = d
    }

    /// Whether the agent ends its turn when a question goes unanswered
    /// (`skip_ends_turn`, OpenCode): the card says so beside Skip.
    func skipEndsTurn(_ harness: String) -> Bool {
        harnesses.first { $0.name == harness }?.skipEndsTurn ?? false
    }

    /// ↩: the next question, or Send Answer(s) after the last.
    func sendOrNext(_ a: Approval) {
        var d = draft(for: a)
        if !d.isLast {
            if d.next() { questionDrafts[a.id] = d }
            return
        }
        guard d.canSend else {
            // Back to the first question that still lacks its answer.
            if let i = d.question.fields.indices.first(where: { d.lacks($0) }) {
                d.show(i)
                questionDrafts[a.id] = d
            }
            return
        }
        Task { await answer(a, draft: d) }
    }

    /// Sends the draft's answers; true once the daemon took them.
    @discardableResult
    func answer(_ a: Approval, draft d: QuestionDraft) async -> Bool {
        let answers: [String: JSONValue]
        do {
            answers = try d.answers()
        } catch let e as QuestionDraft.NotANumber {
            show(ok: false, String(localized: "“\(e.text)” is no number", comment: "Question card: a number field"))
            return false
        } catch {
            report(error)
            return false
        }
        let ref = (status?.rows ?? []).first { $0.session?.id == a.sessionId }?.ref
        do {
            let done = try await client.call(SulkyMethods.approvalAnswer, ApprovalAnswerParams(id: a.id, action: "accept", answers: answers))
            questionDrafts[a.id] = nil
            let title = ref.map { title(of: $0) } ?? ""
            let words = done.answer.isEmpty ? String(localized: "nothing", comment: "Result line: a question answered with nothing picked") : done.answer
            result = ResultMessage(ok: true, text: String(localized: "answered in \(title): \(words)", comment: "Result line: a question answered"), ref: ref ?? "")
            scheduleResultClear()
            if let ref { markAnswered(ref) }
            await session.refreshApprovals()
            return true
        } catch {
            report(error)
            return false
        }
    }

    /// Whether the peek carries the card itself (board 318): one question
    /// without a preview column. Several questions or previews open the
    /// workspace on the card (Answer…).
    static func peekCarriesCard(_ a: Approval) -> Bool {
        guard a.isQuestion, let q = a.question, q.fields.count == 1 else { return false }
        return !QuestionDraft(q).hasPreviews
    }

    /// Skip (x): declines the whole request; the agent decides what that
    /// means.
    func skip(_ a: Approval) async {
        let ref = (status?.rows ?? []).first { $0.session?.id == a.sessionId }?.ref
        do {
            _ = try await client.call(SulkyMethods.approvalAnswer, ApprovalAnswerParams(id: a.id, action: "decline"))
            questionDrafts[a.id] = nil
            let title = ref.map { title(of: $0) } ?? ""
            result = ResultMessage(ok: true, text: String(localized: "skipped the question in \(title)", comment: "Result line: a question skipped"), ref: ref ?? "")
            scheduleResultClear()
            if let ref { markAnswered(ref) }
            await session.refreshApprovals()
        } catch {
            report(error)
        }
    }

    /// Picks option `n` (1-based) of the shown question (the keys 1–9).
    func pickQuestionOption(_ n: Int) {
        guard let a = questionApproval else { return }
        editDraft(a) { _ = $0.pick(n - 1) }
    }

    /// ↑/↓ on the card: the keyboard row.
    func moveQuestionRow(_ delta: Int) {
        guard let a = questionApproval else { return }
        editDraft(a) { $0.move(delta) }
    }

    /// Space on the card: picks (toggles) the keyboard row.
    func toggleQuestionRow() {
        guard let a = questionApproval else { return }
        editDraft(a) { _ = $0.toggleCursor() }
    }

    /// Whether the shown question has a field to type in: the Other field
    /// or a question answered in words.
    var questionHasField: Bool {
        guard let a = questionApproval else { return false }
        let d = draft(for: a)
        return d.isTyped || d.field.other != nil
    }

    /// Opens a workspace with its question card (Answer… on a row, the
    /// peek, a Board card or a notification).
    func openQuestion(ref: String) {
        view = .inbox
        choose(.entry(ref))
    }
}
