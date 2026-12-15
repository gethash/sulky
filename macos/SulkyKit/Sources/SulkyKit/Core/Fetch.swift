import Foundation

/// What Fetch (`project.fetch`) and the forge's hints (`WorkspaceRepo.origin_moved`,
/// `.branch_moved`) ask of the views: which projects can fetch, which bases
/// moved, and which names the result line lists. The words are the app's.
public enum FetchHints {
    /// The repo has an origin the daemon can see: the host of its origin
    /// is known, or a fact that only an origin gives (behind origin, a
    /// hint) is there. A repo with a local-path origin and no facts yet
    /// reads as without; the daemon's own answer (`fetch_no_origin`) is
    /// the last word.
    public static func hasOrigin(_ r: WorkspaceRepo) -> Bool {
        r.isGit && (!r.forgeHost.isEmpty || r.behindOrigin > 0 || r.originMoved || r.branchMoved)
    }

    /// The projects among `ids` (in that order) with a git repo that has
    /// an origin in one of `workspaces`: the ones Fetch can act on.
    public static func projectsWithOrigin(_ workspaces: [Workspace], among ids: [String]) -> [String] {
        let with = Set(workspaces.filter { $0.repos.contains(where: hasOrigin) }.map(\.projectId))
        return ids.filter(with.contains)
    }

    /// The bases whose `origin/<base>` the forge says is newer, each once,
    /// in the repos' order: the section head's “origin/main moved ·
    /// origin/release moved”. A repo without a base says nothing.
    public static func movedBases(_ repos: [WorkspaceRepo]) -> [String] {
        var out: [String] = []
        for r in repos where r.originMoved && !r.base.isEmpty && !out.contains(r.base) { out.append(r.base) }
        return out
    }

    /// What History's head says about one repo: the base that moved and
    /// the branch whose pull request has new commits (nil: nothing).
    public struct Repo: Equatable, Sendable {
        public var movedBase: String?
        public var movedBranch: String?

        public init(movedBase: String? = nil, movedBranch: String? = nil) {
            self.movedBase = movedBase
            self.movedBranch = movedBranch
        }

        /// A hint is up: the row and its Fetch button show.
        public var isUp: Bool { movedBase != nil || movedBranch != nil }
    }

    public static func hint(_ r: WorkspaceRepo) -> Repo {
        Repo(movedBase: r.originMoved && !r.base.isEmpty ? r.base : nil,
             movedBranch: r.branchMoved && !r.branch.isEmpty ? r.branch : nil)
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
