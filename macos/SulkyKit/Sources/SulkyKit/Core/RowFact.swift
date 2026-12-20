import Foundation

/// The one fact a workspace row in the sidebar tree carries in its
/// accessory slot (WorkspaceRow README, “In the sidebar tree”): the first
/// that applies, so the slot says what a person scans for. Pure, from plain
/// values; the app turns the fact into words and the CI dot.
///
/// Priority:
/// 1. the waiting state word
/// 2. the running time
/// 3. overlaps with other workspaces
/// 4. an open pull request, its number with a dot for its checks
/// 5. landed
/// 6. the diff and the last activity
/// 7. the last activity alone
public enum RowFact: Equatable, Sendable {
    /// The state word of a session that waits for the person.
    case waiting
    /// The state word and its age: running, starting, handed off.
    case working
    /// Another workspace changes the same files (how many do).
    case overlaps(Int)
    case pullRequest(number: Int, checks: Checks)
    /// The branch landed and nothing is left.
    case landed
    /// Lines added and deleted, then the last activity (unix ms, 0 unknown).
    case diff(added: Int, deleted: Int, since: Int)
    /// The last activity alone (unix ms, 0 unknown: nothing to draw).
    case age(since: Int)

    /// A pull request's checks as the dot shows them: green, yellow, red.
    /// `unknown` (no checks reported) draws no dot.
    public enum Checks: Equatable, Sendable {
        case passing, pending, failing, unknown

        /// From the API's `pr_checks`.
        public init(_ raw: String) {
            switch raw {
            case "success": self = .passing
            case "pending": self = .pending
            case "failure": self = .failing
            default: self = .unknown
            }
        }
    }

    /// What a row's session is doing, for the first two places.
    public enum Phase: Equatable, Sendable {
        /// Something waits for the person (approval, question, error…).
        case waits
        /// The agent runs, starts, or is handed off to a terminal.
        case working
        /// Nothing runs: resting, stopped, no session.
        case rest
    }

    /// A repo's pull request.
    public struct PullRequest: Equatable, Sendable {
        public var number: Int
        public var state: String
        public var checks: String

        public init(number: Int, state: String, checks: String = "") {
            self.number = number
            self.state = state
            self.checks = checks
        }

        /// Open or draft, with a number: only such a pull request still decides anything.
        public var isOpen: Bool { number > 0 && (state == "open" || state == "draft") }
    }

    public struct Input: Equatable, Sendable {
        public var phase: Phase
        /// Workspaces that change the same files.
        public var overlaps: Int
        /// The pull requests of the workspace's repos, in repo order.
        public var pullRequests: [PullRequest]
        /// The work landed and nothing is left (a worktree only).
        public var landed: Bool
        /// Lines added and deleted over the repos.
        public var added: Int
        public var deleted: Int
        /// `LastActivity.of`, unix ms.
        public var activity: Int

        public init(phase: Phase, overlaps: Int = 0, pullRequests: [PullRequest] = [], landed: Bool = false, added: Int = 0, deleted: Int = 0, activity: Int = 0) {
            self.phase = phase
            self.overlaps = overlaps
            self.pullRequests = pullRequests
            self.landed = landed
            self.added = added
            self.deleted = deleted
            self.activity = activity
        }
    }

    public static func of(_ i: Input) -> RowFact {
        switch i.phase {
        case .waits: return .waiting
        case .working: return .working
        case .rest: break
        }
        if i.overlaps > 0 { return .overlaps(i.overlaps) }
        if let pr = i.pullRequests.first(where: \.isOpen) { return .pullRequest(number: pr.number, checks: Checks(pr.checks)) }
        if i.landed { return .landed }
        if i.added > 0 || i.deleted > 0 { return .diff(added: i.added, deleted: i.deleted, since: i.activity) }
        return .age(since: i.activity)
    }
}
