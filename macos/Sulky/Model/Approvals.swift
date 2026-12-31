import SulkyKit

/// The open approvals of an inbox entry or row, newest last.
extension Array where Element == Approval {
    var open: [Approval] { filter(\.isOpen) }
}

extension Approval {
    /// An agent's question with choices (board 317): answered with
    /// `approval.answer`, never with an allow or a deny.
    var isQuestion: Bool { question.map { !$0.fields.isEmpty } ?? false }
}
