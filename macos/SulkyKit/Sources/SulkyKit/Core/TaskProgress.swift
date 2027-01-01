import Foundation

/// How far the agent's checklist (`Session.plan`, ACP `plan`) has come:
/// the numbers the Tasks chip, the activity line's step, the sidebar row
/// and the hover card share (board 414). The open entry is the one the
/// agent works on: the first that is in progress, else the first that is
/// still pending.
public struct TaskProgress: Equatable, Sendable {
    /// `PlanEntry.status` as ACP sends it.
    public static let completed = "completed"
    public static let inProgress = "in_progress"

    public let entries: [PlanEntry]

    public init(_ entries: [PlanEntry]) {
        self.entries = entries
    }

    public var total: Int { entries.count }

    public var done: Int { entries.filter { $0.status == Self.completed }.count }

    /// The index of the open entry; nil when every entry is done (or there is none).
    public var current: Int? {
        entries.firstIndex { $0.status == Self.inProgress } ?? entries.firstIndex { $0.status != Self.completed }
    }

    /// An entry is still open: the agent has something left to do.
    public var hasOpen: Bool { current != nil }

    /// The list is there and every entry is done.
    public var allDone: Bool { total > 0 && current == nil }

    /// The open entry's 1-based position (“step 7 of 10”).
    public var step: Int? { current.map { $0 + 1 } }

    /// The open entry's words.
    public var currentContent: String? { current.map { entries[$0].content } }
}
