import Foundation

/// Which commits History lists (`workspace.history`'s scope).
public enum GitLogScope: String, CaseIterable, Sendable {
    /// The branch's own commits since its base: the default.
    case branch
    /// The branch, what the base gained (incoming), the merge-base and the
    /// base's older history.
    case base
    /// Every local branch, a lane each.
    case all
}

/// A commit's files as History shows them under the opened commit
/// (`workspace.diff` scope commit without the patch).
public enum CommitFiles: Equatable, Sendable {
    case loading
    case loaded([FileStat])
    case failed(String)
}

/// The uncommitted changes of the shown repo, for History's first row.
public struct WorkingTreeSize: Equatable, Sendable {
    public var files: Int
    public var added: Int
    public var deleted: Int

    public init(files: Int, added: Int, deleted: Int) {
        self.files = files
        self.added = added
        self.deleted = deleted
    }

    /// The diff's files that also differ from the last commit, with their
    /// lines as Not committed shows them; nil when there are none.
    public static func of(_ diff: RepoDiff?) -> WorkingTreeSize? {
        let files = (diff?.numstat ?? []).filter(\.uncommitted)
        guard !files.isEmpty else { return nil }
        return WorkingTreeSize(files: files.count, added: files.reduce(0) { $0 + $1.added }, deleted: files.reduce(0) { $0 + $1.deleted })
    }
}

/// One row of History, with what its graph cell draws.
public struct GitHistoryRow: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        /// “Working tree · 2 files”, above HEAD while the tree is dirty.
        case workingTree(WorkingTreeSize)
        /// A commit: two lines.
        case commit(HistoryCommit)
        /// The merge-base as a separator row (“merge-base main · 8e1f20a”):
        /// the commit itself in Branch + base and All, where the lanes
        /// meet; in Branch, where the branch's line ends, nil.
        case mergeBase(HistoryCommit?, sha: String)
        /// A file of an opened commit.
        case file(sha: String, FileStat)
        /// An opened commit whose files are loading or failed.
        case filesNote(sha: String, CommitFiles)
        /// “Load 50 more”.
        case more
        /// “shallow clone · history ends at 3f9d0aa”.
        case shallow(sha: String)
    }

    public let id: String
    public let kind: Kind
    public let graph: GraphCell

    public init(id: String, kind: Kind, graph: GraphCell) {
        self.id = id
        self.kind = kind
        self.graph = graph
    }

    /// The commit a row is or belongs to.
    public var sha: String? {
        switch kind {
        case .commit(let c): c.sha
        case .mergeBase(let c, let sha): c?.sha ?? sha
        case .file(let sha, _), .filesNote(let sha, _): sha
        case .workingTree, .more, .shallow: nil
        }
    }

    /// The commit drawn by the row (a commit, the merge-base commit).
    public var commit: HistoryCommit? {
        switch kind {
        case .commit(let c): c
        case .mergeBase(let c, _): c
        default: nil
        }
    }

    /// The keys stop here: everything but a note and the Branch scope's
    /// merge-base line, which is no commit of the list.
    public var selectable: Bool {
        switch kind {
        case .filesNote, .shallow: false
        case .mergeBase(let c, _): c != nil
        default: true
        }
    }

    /// Two lines (`row-commit`) or one (24 pt).
    public var tall: Bool { if case .commit = kind { true } else { false } }

    public static func commitID(_ sha: String) -> String { "c\u{0}" + sha }
    public static func fileID(_ sha: String, _ path: String) -> String { "f\u{0}" + sha + "\u{0}" + path }
    public static let workingTreeID = "wt"
    public static let moreID = "more"
}

/// History's state for one repo: the log as loaded (pages merged), the
/// scope, the opened commits and their files. Pure: the model loads, this
/// decides the rows.
public struct GitHistory: Equatable, Sendable {
    /// The pages so far, merged; nil until the first answer.
    public private(set) var log: RepoHistory?
    public var scope: GitLogScope
    /// The opened commits, by sha; kept across reloads (a commit's files
    /// never change).
    public private(set) var expanded: Set<String> = []
    /// The files of commits asked for, by sha.
    public private(set) var files: [String: CommitFiles] = [:]

    /// The page size.
    public static let page = 50
    /// The most one reload asks for (`workspace.history`'s cap).
    public static let maxReload = 200

    public init(scope: GitLogScope = .branch) {
        self.scope = scope
    }

    /// The first page again (a reload): replaces the log; what is opened
    /// stays opened.
    public mutating func apply(_ first: RepoHistory) {
        log = first
    }

    /// A further page: its commits go after the ones shown (any already
    /// there are skipped), its cursor replaces the old one.
    public mutating func append(_ page: RepoHistory) {
        guard var l = log else {
            log = page
            return
        }
        let have = Set(l.commits.map(\.sha))
        l.commits += page.commits.filter { !have.contains($0.sha) }
        l.nextCursor = page.nextCursor
        log = l
    }

    /// Another repo or workspace: nothing carries over.
    public mutating func reset(scope: GitLogScope? = nil) {
        log = nil
        expanded = []
        files = [:]
        if let scope { self.scope = scope }
    }

    /// Another scope: the commits go, what was opened stays opened.
    public mutating func clearLog() {
        log = nil
    }

    /// How many commits a reload asks for: as many as show, at least a
    /// page, at most `maxReload`.
    public var reloadLimit: Int {
        min(max(log?.commits.count ?? 0, Self.page), Self.maxReload)
    }

    public func isExpanded(_ sha: String) -> Bool { expanded.contains(sha) }

    /// Opens or closes a commit; true when its files are still to load.
    @discardableResult
    public mutating func setExpanded(_ sha: String, _ on: Bool) -> Bool {
        if on { expanded.insert(sha) } else { expanded.remove(sha) }
        guard on else { return false }
        switch files[sha] {
        case nil, .failed?: return true
        default: return false
        }
    }

    public mutating func setFiles(_ sha: String, _ f: CommitFiles) {
        files[sha] = f
    }

    /// The commit with this sha among those loaded.
    public func commit(_ sha: String) -> HistoryCommit? {
        log?.commits.first { $0.sha == sha || $0.sha.hasPrefix(sha) || (sha.count >= 7 && sha.hasPrefix($0.sha)) }
    }

    /// The column of the workspace's HEAD: the commit with the head chip,
    /// else the first.
    public var headLane: Int {
        let commits = log?.commits ?? []
        return (commits.first { $0.refs.contains { $0.kind == "head" } } ?? commits.first)?.graph.lane ?? 0
    }

    /// The lanes the list draws.
    public var lanes: Int { GraphLayout.lanes((log?.commits ?? []).map(\.graph)) }

    /// The rows in order: the working tree (when dirty and the repo has a
    /// commit), the commits with their opened files, the merge-base, and
    /// the list's end (“Load 50 more” or a shallow clone's end).
    public func rows(workingTree: WorkingTreeSize?) -> [GitHistoryRow] {
        guard let log else { return [] }
        var out: [GitHistoryRow] = []
        var t = GraphLayout.Tracer()
        let commits = log.commits
        let head = headLane
        let headIndex = commits.firstIndex { $0.refs.contains { $0.kind == "head" } } ?? (commits.isEmpty ? nil : 0)
        // The working tree's line runs into HEAD only when HEAD is the
        // first row; elsewhere (All, a newer branch above it) other lines
        // could stand in its column.
        let joined = workingTree != nil && headIndex == 0
        if let wt = workingTree, !commits.isEmpty {
            out.append(GitHistoryRow(id: GitHistoryRow.workingTreeID, kind: .workingTree(wt),
                                     graph: joined ? t.workingTree(lane: head) : GraphCell(node: GraphNode(column: head, hollow: true, role: .head))))
        }
        let more = !log.nextCursor.isEmpty
        let shallowEnd = !more && log.shallow && !commits.isEmpty
        // The Branch scope ends where the branch leaves its base.
        let branchEnd = !more && !shallowEnd && scope == .branch && !log.mergeBase.isEmpty && !commits.isEmpty
        for (i, c) in commits.enumerated() {
            let role = GraphLayout.role(c, scope: scope, headLane: head)
            let last = i == commits.count - 1
            if scope != .branch, c.sha == log.mergeBase {
                out.append(GitHistoryRow(id: GitHistoryRow.commitID(c.sha), kind: .mergeBase(c, sha: c.sha),
                                         graph: t.commit(c, role: role, showNode: false, down: last && shallowEnd)))
            } else {
                out.append(GitHistoryRow(id: GitHistoryRow.commitID(c.sha), kind: .commit(c),
                                         graph: t.commit(c, role: role, hollow: c.incoming, fromAbove: joined && i == 0,
                                                         down: last && (shallowEnd || branchEnd))))
            }
            guard expanded.contains(c.sha) else { continue }
            switch files[c.sha] {
            case .loaded(let list)?:
                for f in list {
                    out.append(GitHistoryRow(id: GitHistoryRow.fileID(c.sha, f.path), kind: .file(sha: c.sha, f), graph: t.through()))
                }
            case let state?:
                out.append(GitHistoryRow(id: "n\u{0}" + c.sha, kind: .filesNote(sha: c.sha, state), graph: t.through()))
            case nil:
                out.append(GitHistoryRow(id: "n\u{0}" + c.sha, kind: .filesNote(sha: c.sha, .loading), graph: t.through()))
            }
        }
        if more {
            out.append(GitHistoryRow(id: GitHistoryRow.moreID, kind: .more, graph: t.end(dashed: true)))
        } else if shallowEnd, let lastSHA = commits.last?.sha {
            out.append(GitHistoryRow(id: "shallow", kind: .shallow(sha: lastSHA), graph: t.end(bar: true)))
        } else if branchEnd {
            out.append(GitHistoryRow(id: "mb\u{0}" + log.mergeBase, kind: .mergeBase(nil, sha: log.mergeBase), graph: t.end()))
        }
        return out
    }

    /// Where a selection goes after the rows changed: the same row, else
    /// the row of the same commit (a file of a commit that closed), else
    /// nil.
    public static func keep(selection id: String?, in rows: [GitHistoryRow]) -> String? {
        guard let id else { return nil }
        if rows.contains(where: { $0.id == id }) { return id }
        let parts = id.split(separator: "\u{0}", omittingEmptySubsequences: false)
        if parts.count >= 2, parts[0] == "f" || parts[0] == "n" {
            let c = GitHistoryRow.commitID(String(parts[1]))
            if rows.contains(where: { $0.id == c }) { return c }
        }
        return nil
    }

    /// The selectable row before or after `id` (↑↓); the first or last
    /// when none is selected.
    public static func step(_ rows: [GitHistoryRow], from id: String?, by d: Int) -> String? {
        let ids = rows.filter(\.selectable).map(\.id)
        guard !ids.isEmpty else { return nil }
        guard let id, let i = ids.firstIndex(of: id) else { return d > 0 ? ids.first : ids.last }
        return ids[min(max(i + d, 0), ids.count - 1)]
    }

    // MARK: Words that are names, not text

    /// The agent's short name on a badge (never translated): “Claude”,
    /// “Codex”, “OpenCode”, “Antigravity”.
    public static func agentName(_ harness: String) -> String {
        switch harness {
        case "claude": "Claude"
        case "codex": "Codex"
        case "opencode": "OpenCode"
        case "antigravity": "Antigravity"
        default: harness.prefix(1).uppercased() + harness.dropFirst()
        }
    }

    /// The badge's words, “Round tax per order · Claude” (workspace ·
    /// agent); nil when the commit names no session this daemon knows –
    /// the row then shows the author, never a guess.
    public static func badge(_ a: Attribution?) -> String? {
        guard let a, !a.unknown, !a.session.isEmpty else { return nil }
        let title = [a.workspaceTitle, a.sessionTitle, a.workspaceRef].first { !$0.isEmpty } ?? ""
        let agent = a.harness.isEmpty ? "" : agentName(a.harness)
        let parts = [title, agent].filter { !$0.isEmpty }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    /// Jump to Turn has a target: a known session and an ended turn (the
    /// commit from a running turn has no seq yet).
    public static func canJump(_ a: Attribution?) -> Bool {
        guard let a, !a.unknown, !a.session.isEmpty else { return false }
        return a.seq > 0
    }

    /// The seq to reveal: where the turn began, else where it ended.
    public static func revealSeq(_ a: Attribution) -> Int { a.startSeq > 0 ? a.startSeq : a.seq }

    /// The commit on the forge: `commit_url` and the full sha.
    public static func commitURL(_ prefix: String, sha: String) -> URL? {
        guard !prefix.isEmpty, !sha.isEmpty else { return nil }
        return URL(string: prefix + sha)
    }

    /// Which forge serves a commit URL, as the daemon's forge names go
    /// (“github”, “gitlab”, “forgejo”): the repo's own field first, then
    /// the URL's shape; nil for an unknown host.
    public static func forge(_ known: String, commitURL: String) -> String? {
        if ["github", "gitlab", "forgejo"].contains(known) { return known }
        guard let host = URL(string: commitURL)?.host?.lowercased() else { return nil }
        if commitURL.contains("/-/commit/") || host.contains("gitlab") { return "gitlab" }
        if host == "github.com" || host.hasSuffix(".github.com") || host.contains("github") { return "github" }
        if host.contains("codeberg") || host.contains("forgejo") || host.contains("gitea") { return "forgejo" }
        return nil
    }

    /// The remote of an upstream: “origin” of “origin/sulky/x”.
    public static func remote(_ upstream: String) -> String {
        upstream.split(separator: "/", maxSplits: 1).first.map(String.init) ?? upstream
    }

    /// A ref chip's words: the upstream's remote alone (“origin”: its
    /// branch is the head's), any other ref by its short name.
    public static func chipName(_ r: RefChip) -> String {
        r.kind == "upstream" ? remote(r.name) : r.name
    }

    /// The order chips stand in: HEAD first, then the upstream, the base,
    /// tags, other branches and remotes.
    public static func chips(_ refs: [RefChip]) -> [RefChip] {
        let order = ["head", "upstream", "base", "tag", "branch", "remote"]
        return refs.enumerated().sorted { a, b in
            let x = order.firstIndex(of: a.element.kind) ?? order.count, y = order.firstIndex(of: b.element.kind) ?? order.count
            return x != y ? x < y : a.offset < b.offset
        }.map(\.element)
    }

    /// The short hash.
    public static func short(_ sha: String) -> String { String(sha.prefix(7)) }
}
