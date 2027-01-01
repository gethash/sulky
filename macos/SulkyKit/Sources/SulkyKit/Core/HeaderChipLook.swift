import Foundation

/// The chips after Agent in the workspace header's row, in their order:
/// the identity group (Branch, or the folder of a workspace without git)
/// and the object chips (PR, Plan, Tasks, Run, Subagents, Started, Started by).
public enum HeaderChipKind: Hashable, Sendable, CaseIterable {
    case branch, folder, pr, plan, tasks, run, subagents, started, startedBy

    /// The chips after the hairline: facts about what the workspace made or
    /// started, not about where it lives.
    public var isObject: Bool {
        switch self {
        case .branch, .folder: false
        case .pr, .plan, .tasks, .run, .subagents, .started, .startedBy: true
        }
    }
}

/// How the dev server stands, for the Run chip.
public enum HeaderChipRun: Equatable, Sendable {
    case running
    /// Exited with a code other than 0.
    case failed
    /// Not running, no error (never started, stopped, exited 0).
    case stopped
}

/// What the header's chips need to know to decide whether they are live.
public struct HeaderChipFacts: Equatable, Sendable {
    /// The Plan chip reads “to approve”: its Approve Plan card is open.
    public var planToApprove = false
    /// The Tasks chip's checklist has an entry left and a turn runs.
    public var tasksOpen = false
    /// The dev server's state; nil without a Run chip.
    public var run: HeaderChipRun?
    public var subagentsRunning = 0
    public var subagentsWaiting = 0
    /// Started workspaces that wait for the person.
    public var startedWaiting = 0

    public init(planToApprove: Bool = false, tasksOpen: Bool = false, run: HeaderChipRun? = nil, subagentsRunning: Int = 0,
                subagentsWaiting: Int = 0, startedWaiting: Int = 0) {
        self.planToApprove = planToApprove
        self.tasksOpen = tasksOpen
        self.run = run
        self.subagentsRunning = subagentsRunning
        self.subagentsWaiting = subagentsWaiting
        self.startedWaiting = startedWaiting
    }

    /// The subagent counts of a list, the facts the chip's summary words.
    public static func subagentCounts(_ list: [Subagent]) -> (running: Int, waiting: Int) {
        (list.filter { $0.status == SubagentStatus.running }.count, list.filter { $0.status == SubagentStatus.waits }.count)
    }
}

/// A chip's capsule means live: something goes on or asks for the person.
/// Every other chip is plain text in the same place and shows its capsule
/// on hover (and while open).
public enum HeaderChipLook {
    public static func isLive(_ kind: HeaderChipKind, _ facts: HeaderChipFacts) -> Bool {
        switch kind {
        case .branch, .folder, .pr, .startedBy: false
        case .plan: facts.planToApprove
        case .tasks: facts.tasksOpen
        case .run: facts.run == .running || facts.run == .failed
        case .subagents: facts.subagentsRunning > 0 || facts.subagentsWaiting > 0
        case .started: facts.startedWaiting > 0
        }
    }

    /// Tasks go live while a turn runs and an entry is open; after the
    /// turn the chip stays as plain text.
    public static func tasksOpen(_ progress: TaskProgress, turnRunning: Bool) -> Bool {
        turnRunning && progress.hasOpen
    }

    /// The hairline between the groups shows when an object chip is in the row.
    public static func showsRule(_ shown: [HeaderChipKind]) -> Bool {
        shown.contains { $0.isObject }
    }
}

/// How many chips fit the row before “+n”, with the hairline between the
/// groups and the shim note at the trailing edge.
public enum HeaderChipFold {
    public static let spacing: CGFloat = 6
    /// The hairline's own width; its margins are the row's spacing.
    public static let ruleWidth: CGFloat = 1
    /// The least the note keeps from the last chip.
    public static let noteGap: CGFloat = 12

    /// The width of the first `count` chips, with the hairline when one of
    /// them is an object chip (`objectsFrom`: the index of the first). Widths
    /// not measured yet count as 0.
    public static func width(_ widths: [CGFloat?], count: Int, objectsFrom: Int?) -> CGFloat {
        let n = min(count, widths.count)
        guard n > 0 else { return 0 }
        var w = widths.prefix(n).reduce(0) { $0 + ($1 ?? 0) } + spacing * CGFloat(n - 1)
        if let from = objectsFrom, n > from { w += spacing + ruleWidth }
        return w
    }

    /// How many chips fit in `available` before “+n” (all when every chip
    /// fits; widths not measured yet count as fitting). `objectsFrom`: the
    /// index of the first object chip (nil: none).
    public static func shown(_ widths: [CGFloat?], objectsFrom: Int? = nil, more: CGFloat, available: CGFloat) -> Int {
        if width(widths, count: widths.count, objectsFrom: objectsFrom) <= available { return widths.count }
        for n in 1...max(widths.count, 1) where n <= widths.count {
            if width(widths, count: n, objectsFrom: objectsFrom) + spacing + more > available { return n - 1 }
        }
        return widths.count
    }

    /// The shim note shows only while every chip does, with room to spare;
    /// it is the first thing to go.
    public static func noteFits(chips: CGFloat, note: CGFloat, available: CGFloat) -> Bool {
        chips + noteGap + note <= available
    }
}
