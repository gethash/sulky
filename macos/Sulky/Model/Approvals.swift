import SulkyKit

/// The open approvals of an inbox entry or row, newest last.
extension Array where Element == Approval {
    var open: [Approval] { filter(\.isOpen) }
}
