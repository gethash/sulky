import Foundation

/// A lane's turns and commits, as Activity's tape draws them.
public struct ActivityTape: Sendable {
    /// A turn: the session's busy spans (running, an approval or a stall
    /// in between) merged.
    public struct Turn: Equatable, Sendable {
        public let session: String
        public let from: Int
        public var to: Int

        public init(session: String, from: Int, to: Int) {
            self.session = session
            self.from = from
            self.to = to
        }
    }

    public enum Event: Equatable, Sendable {
        case turn(Turn)
        case commit(CommitInfo)

        public var time: Int {
            switch self {
            case .turn(let t): t.from
            case .commit(let c): c.time
            }
        }
    }

    public let lane: ActivityLane
    public let turns: [Turn]
    public let events: [Event]
    /// The span the session is in now, drawn in its state's hue.
    public let live: StateSpan?

    /// States in which a turn runs; the time between turns (waiting for
    /// you, an error, a limit) stays empty.
    public static let busy: Set<String> = [SessionState.running, SessionState.starting, SessionState.needsApproval,
                                           SessionState.stalled, SessionState.external]

    public init(_ lane: ActivityLane, to: Int) {
        self.lane = lane
        var turns: [Turn] = []
        for s in lane.spans.sorted(by: { $0.from < $1.from }) where Self.busy.contains(s.state) {
            if let last = turns.last, last.session == s.session, s.from - last.to <= 1000 {
                turns[turns.count - 1].to = max(last.to, s.to)
            } else {
                turns.append(Turn(session: s.session, from: s.from, to: s.to))
            }
        }
        self.turns = turns
        events = (turns.map(Event.turn) + lane.commits.map(Event.commit)).sorted { $0.time < $1.time }
        live = lane.archived ? nil : lane.spans.max(by: { $0.to < $1.to }).flatMap { $0.to >= to - 1000 ? $0 : nil }
    }

    /// “turn 4 of 6”.
    public func number(of turn: Turn) -> Int { (turns.firstIndex(of: turn) ?? 0) + 1 }

    /// Something happened in the lane during the range: a turn or a commit.
    /// A workspace that only sat there is no lane of Activity across every
    /// project.
    public var happened: Bool { !events.isEmpty }
}

/// A project's group head in Activity across every project:
/// “4 workspaces · 9 turns · 3 commits”. The app words it.
public struct ActivityFacts: Equatable, Sendable {
    public let workspaces: Int
    public let turns: Int
    public let commits: Int

    public init(workspaces: Int, turns: Int, commits: Int) {
        self.workspaces = workspaces
        self.turns = turns
        self.commits = commits
    }

    /// The facts of the lanes shown.
    public init(_ tapes: [ActivityTape]) {
        workspaces = tapes.count
        turns = tapes.reduce(0) { $0 + $1.turns.count }
        commits = tapes.reduce(0) { $0 + $1.lane.commits.count }
    }
}

/// Activity across every project: one `project.activity` per
/// project, on one time axis.
public enum ActivityAcross {
    /// The axis every lane shares: from the earliest start to the latest
    /// end of the answers; nil without any.
    public static func axis(_ results: some Sequence<ProjectActivityResult>) -> (from: Int, to: Int)? {
        var from = Int.max, to = Int.min
        for r in results {
            from = min(from, r.from)
            to = max(to, r.to)
        }
        return from <= to ? (from, to) : nil
    }

    /// The projects, in `order`, whose answer came and holds nothing that
    /// happened in the range: the line at the end (“notes, infra: nothing
    /// in the last 4 hours”). A project not answered yet, or whose call
    /// failed, is not quiet.
    public static func quiet(_ order: [String], _ results: [String: ProjectActivityResult]) -> [String] {
        order.filter { id in
            guard let r = results[id] else { return false }
            return !r.lanes.contains { ActivityTape($0, to: r.to).happened }
        }
    }
}
