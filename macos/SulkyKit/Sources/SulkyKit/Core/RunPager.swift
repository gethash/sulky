import Foundation

/// The runs of a workspace before the one shown, paged one at
/// a time with `workspace.sessions` (`limit` 1): which `before` to ask
/// next, whether the answer's run shows or only names the source of a
/// fork, and what the divider between two runs says. The live transcript
/// and an archived workspace's history page the same way.
///
/// The runs are the workspace's sessions in the order they were created:
/// a reclaim never brings an earlier one back behind a newer one, so
/// `created_at` is run order. A restored workspace's list goes on into
/// the archived workspace it came from (`restored_from`), and a divider
/// says so where a session's workspace changes.
public struct RunPager: Sendable, Equatable {
    /// The run shown at the end, the newest.
    public let current: Session
    /// The earlier runs that show, newest first.
    public private(set) var runs: [Session] = []
    /// The run each fork was copied from, by the fork's id: not shown as
    /// a run of its own (the fork's transcript starts with it), named by
    /// the fork's divider instead.
    public private(set) var forkSources: [String: Session] = [:]
    /// The archived workspaces the pages reached through restores, by id.
    public private(set) var restoredFrom: [String: Workspace] = [:]
    /// Nothing before the oldest run considered.
    public private(set) var done: Bool
    /// The creation time of the oldest run considered, shown or skipped.
    private var cursor: Int

    public init(current: Session) {
        self.current = current
        cursor = current.createdAt
        done = current.createdAt <= 0
    }

    /// What one answer of `workspace.sessions` means.
    public enum Step: Equatable, Sendable {
        /// A run to show: load its transcript, then it stands above the
        /// runs shown so far.
        case show(Session)
        /// The source of a fork shown already: ask again (`before`).
        case skip
        /// No run before the oldest considered.
        case done
    }

    /// The `before` of the next `workspace.sessions` call; nil when
    /// nothing is left.
    public var before: Int? { done ? nil : cursor }

    /// The runs shown, newest first: the current one and the earlier ones.
    public var shown: [Session] { [current] + runs }

    /// Takes the answer to `before` and says what it means.
    public mutating func take(_ page: WorkspaceSessionsResult) -> Step {
        guard !done else { return .done }
        for w in page.restoredFrom { restoredFrom[w.id] = w }
        guard let prev = page.sessions.first, prev.createdAt < cursor else {
            done = true
            return .done
        }
        cursor = prev.createdAt
        // A fork's transcript starts with its source's, copied: the source
        // is not shown twice. The same holds for the source's source, and
        // for the source of any run shown, wherever it lies among the runs.
        let known = shown + Array(forkSources.values)
        let forks = known.filter { $0.forkedFrom == prev.id }
        if !forks.isEmpty {
            for f in forks where forkSources[f.id] == nil { forkSources[f.id] = prev }
            if !page.more || cursor <= 0 { done = true }
            return done ? .done : .skip
        }
        runs.append(prev)
        if !page.more || cursor <= 0 { done = true }
        return .show(prev)
    }

    /// Nothing more can be paged (an answer that failed for good).
    public mutating func finish() { done = true }

    /// The run shown just after `run` (newer), nil for the current one.
    public func next(after run: Session) -> Session? {
        if run.id == current.id { return nil }
        guard let i = runs.firstIndex(where: { $0.id == run.id }) else { return nil }
        return i == 0 ? current : runs[i - 1]
    }

    /// What the divider above `run` says, `prev` being the run shown just
    /// before it (nil at the top: only a fork has a divider there).
    public func boundary(above run: Session, after prev: Session?) -> RunBoundary {
        if let prev, !prev.workspaceId.isEmpty, !run.workspaceId.isEmpty, prev.workspaceId != run.workspaceId {
            return .restored(run, from: restoredFrom[prev.workspaceId])
        }
        if !run.forkedFrom.isEmpty { return .forked(run, source: forkSources[run.id]) }
        return .restarted(run)
    }

    /// The oldest run shown, when it is a fork and nothing is left to
    /// page: its divider stands at the top.
    public var forkAtTop: Session? {
        guard done else { return nil }
        let top = runs.last ?? current
        return top.forkedFrom.isEmpty ? nil : top
    }
}

/// The divider between two runs.
public enum RunBoundary: Equatable, Sendable {
    /// “restarted · OpenCode · today 14:02”.
    case restarted(Session)
    /// “forked from today 13:40 · Claude · today 14:02”; the source when known.
    case forked(Session, source: Session?)
    /// “restored from archive · archived 3 Dec”: the first run after a
    /// restore of `from` (nil when the page did not name it).
    case restored(Session, from: Workspace?)
}

/// A project's archived workspaces in the sidebar: paged
/// newest first with `workspace.list {archived, before, limit}`.
public enum ArchivedPaging {
    /// The group loads this many at a time (“Show 20 more”).
    public static let page = 20

    /// The `before` of the page after `list`: the oldest one's archive
    /// time (0: from the newest).
    public static func before(_ list: [Workspace]) -> Int {
        list.last?.archivedAt ?? 0
    }

    /// `page` after `list`: each workspace once, newest archived first.
    public static func merge(_ list: [Workspace], _ page: [Workspace]) -> [Workspace] {
        var seen = Set<String>()
        return (list + page).filter { seen.insert($0.id).inserted }
            .enumerated()
            .sorted { ($0.element.archivedAt, -$0.offset) > ($1.element.archivedAt, -$1.offset) }
            .map(\.element)
    }

    /// Whether a page that came back with `count` workspaces leaves more.
    public static func more(_ count: Int, limit: Int = page) -> Bool {
        count >= limit
    }

    /// The group's count: “7”, or “20+” while more are left.
    public static func count(_ n: Int, more: Bool) -> String {
        more ? "\(n)+" : "\(n)"
    }
}

/// A purge always targets the exact archived id, since active or older
/// workspaces can share its project/name.
public enum ArchivePurge {
    public static func canPurge(_ workspace: Workspace, online: Bool) -> Bool {
        online && workspace.archivedAt > 0 && !workspace.id.isEmpty
    }

    public static func request(_ workspace: Workspace, online: Bool, confirmed: Bool) -> WorkspacePurgeParams? {
        guard confirmed, canPurge(workspace, online: online) else { return nil }
        return WorkspacePurgeParams(workspace: workspace.id, confirm: true)
    }
}

/// Only a positive check can say whether an archived branch still exists.
public enum ArchivedBranchState: String, Sendable {
    case kept, deleted, unknown

    public init(_ value: String) {
        self = Self(rawValue: value) ?? .unknown
    }
}

/// What restoring an archived workspace does with one repo,
/// from `workspace.restore`'s answer (`RestoredRepo.how`).
public enum RestoreWay: Equatable, Sendable {
    /// The old branch is back: “continues sulky/tax-export”.
    case continues(branch: String, fromRemote: Bool)
    /// The old branch is gone: “branch deleted: new sulky/spike-x from main”.
    case fresh(branch: String, base: String, old: String)
    /// The branch asked for, made new at the archived commit: the work
    /// goes on there.
    case branched(branch: String, old: String)
    /// A direct workspace works in the project folder again.
    case direct
    /// A worktree workspace now works in the project folder.
    case folder(old: String, state: ArchivedBranchState)
    /// The repo left the project.
    case leftOut(old: String)

    public init(_ r: RestoredRepo) {
        switch r.how {
        case "continued": self = .continues(branch: r.branch, fromRemote: false)
        case "from_remote": self = .continues(branch: r.branch, fromRemote: true)
        case "branched": self = .branched(branch: r.branch, old: r.oldBranch)
        case "direct":
            let state: ArchivedBranchState = r.oldBranchUnknown ? .unknown : (r.oldBranchDeleted ? .deleted : .kept)
            self = r.oldBranch.isEmpty ? .direct : .folder(old: r.oldBranch, state: state)
        case "left_out": self = .leftOut(old: r.oldBranch)
        default: self = .fresh(branch: r.branch, base: r.base, old: r.oldBranch)
        }
    }
}

/// Where a restored workspace works and on which branch (the
/// Restore sheet's place and branch): what the person chose, checked as
/// the daemon checks it before the dry run is asked.
public struct RestoreChoice: Equatable, Sendable {
    /// Places as `workspace.create` takes them.
    public static let places = ["new", "branch", "direct"]

    /// "" where the archived workspace worked, else new, branch or direct.
    public var place: String
    /// The branch every repo works on; "" the archived one's (else
    /// sulky/<name>).
    public var branch: String

    public init(place: String = "", branch: String = "") {
        self.place = place
        self.branch = branch
    }

    /// Why the choice cannot be asked for.
    public enum Problem: Equatable, Sendable {
        /// Place branch without a branch.
        case branchNeeded
        /// A direct workspace takes no branch.
        case directTakesNoBranch
        /// Not a name git takes (or one that would read as an option).
        case badBranch
    }

    public var trimmedBranch: String { branch.trimmingCharacters(in: .whitespaces) }

    /// The place it ends up in: the chosen one, else the archived
    /// workspace's (`kind` worktree → new; direct and main → direct, new
    /// once a branch is named), as the daemon decides.
    public func effectivePlace(kind: String) -> String {
        if !place.isEmpty { return place }
        if kind == "worktree" || !trimmedBranch.isEmpty { return "new" }
        return "direct"
    }

    public func problem(kind: String) -> Problem? {
        let b = trimmedBranch
        switch effectivePlace(kind: kind) {
        case "branch" where b.isEmpty: return .branchNeeded
        case "direct" where !b.isEmpty: return .directTakesNoBranch
        default: break
        }
        return b.isEmpty || Self.validBranch(b) ? nil : .badBranch
    }

    /// What git takes as a branch name, as `checkBranchName` in the daemon.
    public static func validBranch(_ b: String) -> Bool {
        guard !b.isEmpty, !b.hasPrefix("-"), !b.contains("..") else { return false }
        return !b.contains { " \t\n~^:?*[\\".contains($0) }
    }

    /// Choosing direct drops the branch (it takes none).
    public mutating func choose(place p: String) {
        place = p
        if p == "direct" { branch = "" }
    }

    /// `workspace.restore` for this choice.
    public func params(workspace: String, name: String, prompt: String = "", dryRun: Bool = false) -> WorkspaceRestoreParams {
        WorkspaceRestoreParams(workspace: workspace, name: name, prompt: prompt, dryRun: dryRun, place: place, branch: trimmedBranch)
    }

    /// The key the dry run is asked again for.
    public func key(name: String) -> String { [name, place, trimmedBranch].joined(separator: "\u{1}") }
}
