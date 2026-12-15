import Foundation

/// What Fetch (`project.fetch`) and the forge's hints (`WorkspaceRepo.origin_moved`,
/// `.branch_moved`) ask of the views: which projects can fetch, which bases
/// moved, and which names the result line lists. The words are the app's.
public enum FetchHints {
    /// The repo has a remote named origin, as the daemon read it from the
    /// repo's config (`has_origin`): a forge, another host or a local path.
    public static func hasOrigin(_ r: WorkspaceRepo) -> Bool {
        r.isGit && r.hasOrigin
    }

    /// The projects among `ids` (in that order) with a git repo that has
    /// an origin in one of `workspaces`: the ones Fetch can act on.
    public static func projectsWithOrigin(_ workspaces: [Workspace], among ids: [String]) -> [String] {
        let with = Set(workspaces.filter { $0.repos.contains(where: hasOrigin) }.map(\.projectId))
        return ids.filter(with.contains)
    }

    /// How many commits the forge says are new since the last fetch
    /// (`origin_new`, `branch_new`; 0 is “not read yet”). From 100 on the
    /// views say “99+”: the forge's count is a bound, not a measure.
    public enum NewCommits: Equatable, Sendable {
        case unknown
        case few(Int)
        case many

        public static let cap = 99

        public init(_ n: Int) {
            self = n <= 0 ? .unknown : n > Self.cap ? .many : .few(n)
        }

        public var isKnown: Bool { self != .unknown }
    }

    /// A base the forge says moved, with the commits it has that the
    /// local `origin/<base>` lacks.
    public struct MovedBase: Equatable, Sendable {
        public var base: String
        public var count: NewCommits

        public init(base: String, count: NewCommits = .unknown) {
            self.base = base
            self.count = count
        }
    }

    /// The bases whose `origin/<base>` the forge says is newer, each once,
    /// in the repos' order: the section head stacks one line per base. Repos
    /// of one base add up their counts, each repo once however many
    /// workspaces show it (their worktrees share one origin/<base>); one
    /// that has not been read makes the
    /// base's count unknown (a sum of some repos would state too little).
    /// A repo without a base says nothing.
    public static func movedBases(_ repos: [WorkspaceRepo]) -> [MovedBase] {
        var order: [String] = []
        var sums: [String: Int] = [:]
        var unread = Set<String>()
        var counted = Set<String>()
        for r in repos where r.originMoved && !r.base.isEmpty {
            if sums[r.base] == nil { order.append(r.base) }
            // Worktrees of one repo share its origin/<base>: count it once.
            guard counted.insert(r.repoId + "\u{0}" + r.base).inserted else { continue }
            sums[r.base, default: 0] += max(0, r.originNew)
            if r.originNew <= 0 { unread.insert(r.base) }
        }
        return order.map { MovedBase(base: $0, count: unread.contains($0) ? .unknown : NewCommits(sums[$0] ?? 0)) }
    }

    /// What History's head says about one repo: the base that moved and
    /// the branch whose pull request has new commits (nil: nothing), each
    /// with its count.
    public struct Repo: Equatable, Sendable {
        public var movedBase: String?
        public var movedBaseNew: NewCommits
        public var movedBranch: String?
        public var movedBranchNew: NewCommits

        public init(movedBase: String? = nil, movedBaseNew: NewCommits = .unknown,
                    movedBranch: String? = nil, movedBranchNew: NewCommits = .unknown) {
            self.movedBase = movedBase
            self.movedBaseNew = movedBaseNew
            self.movedBranch = movedBranch
            self.movedBranchNew = movedBranchNew
        }

        /// A hint is up: the row and its Fetch button show.
        public var isUp: Bool { movedBase != nil || movedBranch != nil }
    }

    public static func hint(_ r: WorkspaceRepo) -> Repo {
        let base = r.originMoved && !r.base.isEmpty
        let branch = r.branchMoved && !r.branch.isEmpty
        return Repo(movedBase: base ? r.base : nil, movedBaseNew: base ? NewCommits(r.originNew) : .unknown,
                    movedBranch: branch ? r.branch : nil, movedBranchNew: branch ? NewCommits(r.branchNew) : .unknown)
    }

    /// The state cell's count: how many commits the pull request's branch
    /// has on the forge (unknown unless the branch moved).
    public static func branchNew(_ r: WorkspaceRepo) -> NewCommits {
        r.branchMoved ? NewCommits(r.branchNew) : .unknown
    }

    /// A phrase whose words stay together: “3 new commits” does not break
    /// inside itself (no-break spaces).
    public static func unbreakable(_ s: String) -> String {
        s.replacingOccurrences(of: " ", with: "\u{00A0}")
    }

    /// “ · 3 new commits”: the separator hangs on the count, so a narrow
    /// row wraps before the “·” and the count is never split.
    public static func tail(_ count: String) -> String {
        " ·\u{00A0}" + unbreakable(count)
    }

    /// The names the result line lists after “fetched”: the repos' short
    /// names when one project was fetched, else the projects' (a fetch
    /// across projects names what it reached, not every repo). A project
    /// without a fetched repo is left out.
    public static func fetchedNames(_ results: [(name: String, repos: [String])]) -> [String] {
        let reached = results.filter { !$0.repos.isEmpty }
        if reached.count == 1, let only = reached.first {
            return only.repos.map { repoShortName($0) }
        }
        return reached.map(\.name)
    }
}
