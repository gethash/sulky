import Foundation

/// One row of a file's Timeline (FileTimeline README, board 610), with
/// what its graph cell draws.
public struct FileTimelineRow: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        /// “Uncommitted · tax.ts +12 −3” on top while the file differs
        /// from the last commit: the file's row of the workspace's diff.
        case uncommitted(FileStat)
        /// A commit of the branch that changed the file.
        case commit(FileHistoryEntry)
        /// A turn whose agent edited the file.
        case edit(FileHistoryEntry)
        /// “Load 50 more”.
        case more
    }

    public let id: String
    public let kind: Kind
    public let graph: GraphCell
    /// The path the file had before the commit that moved it (“was
    /// src/tax.ts”); "" for anything else.
    public let renamedFrom: String

    public init(id: String, kind: Kind, graph: GraphCell, renamedFrom: String = "") {
        self.id = id
        self.kind = kind
        self.graph = graph
        self.renamedFrom = renamedFrom
    }

    /// The daemon's entry of a commit or edit row.
    public var entry: FileHistoryEntry? {
        switch kind {
        case .commit(let e), .edit(let e): e
        case .uncommitted, .more: nil
        }
    }

    /// Two lines (`row-commit`) or one (24 pt).
    public var tall: Bool {
        switch kind {
        case .commit, .edit: true
        case .uncommitted, .more: false
        }
    }

    /// Diff with Previous (↩, a double-click) has something to show: a
    /// commit's patch, an ended turn's patch, the uncommitted change. A
    /// running turn has no seq to diff yet.
    public var canDiff: Bool {
        switch kind {
        case .uncommitted, .commit: true
        case .edit(let e): (e.attribution.map { !$0.session.isEmpty && $0.seq > 0 }) ?? false
        case .more: false
        }
    }

    /// Jump to Turn (⌘T) has a target: a commit or edit of a known
    /// session's ended turn.
    public var canJump: Bool { GitHistory.canJump(entry?.attribution) }

    /// Copy Hash (⌘C) has a hash: commits only.
    public var canCopyHash: Bool {
        if case .commit(let e) = kind { !e.sha.isEmpty } else { false }
    }

    public static let uncommittedID = "tl\u{0}u"
    public static let moreID = "tl\u{0}more"

    /// A commit's or edit's id; the same entry keeps it across a reload.
    public static func id(_ e: FileHistoryEntry) -> String {
        if e.kind == "commit" { return "tl\u{0}c\u{0}" + e.sha }
        let a = e.attribution
        return "tl\u{0}e\u{0}\(a?.session ?? "")\u{0}\(a?.turn ?? 0)\u{0}\(a?.seq ?? 0)"
    }

    /// Ids of the Timeline's rows, as this type makes them.
    public static func isRow(_ id: String) -> Bool { id.hasPrefix("tl\u{0}") }
}

/// A file's Timeline: `workspace.file_history`'s pages merged, and the rows
/// they make with the uncommitted state on top. Pure: the model loads, this
/// decides the rows. One lane: the entries are the file's, not the
/// branch's. The graph uses `GraphRole` for its inks – `head` for `ink`
/// (a commit's dot, the uncommitted ring), `base` for `dim` (an edit's
/// square), `other` for the `faint` line between them.
public struct FileTimeline: Equatable, Sendable {
    /// The pages so far, merged; nil until the first answer.
    public private(set) var history: FileHistory?

    /// The page size in commits.
    public static let page = GitHistory.page
    /// The most commits one reload asks for (`workspace.file_history`'s cap).
    public static let maxReload = GitHistory.maxReload

    public init() {}

    /// The first page again (a reload): replaces what was loaded.
    public mutating func apply(_ first: FileHistory) {
        history = first
    }

    /// A further page: its entries go after the ones shown (any already
    /// there are skipped), its cursor replaces the old one.
    public mutating func append(_ page: FileHistory) {
        guard var h = history else {
            history = page
            return
        }
        let have = Set(h.entries.map(FileTimelineRow.id))
        h.entries += page.entries.filter { !have.contains(FileTimelineRow.id($0)) }
        h.nextCursor = page.nextCursor
        if !page.error.isEmpty { h.error = page.error }
        history = h
    }

    /// Another file: nothing carries over.
    public mutating func reset() {
        history = nil
    }

    /// How many commits a reload asks for: as many as show, at least a
    /// page, at most `maxReload`.
    public var reloadLimit: Int {
        let commits = history?.entries.filter { $0.kind == "commit" }.count ?? 0
        return min(max(commits, Self.page), Self.maxReload)
    }

    /// The rows in order: the uncommitted state when the file has one,
    /// the entries newest first, “Load 50 more” while the daemon has more.
    public func rows(uncommitted: FileStat?) -> [FileTimelineRow] {
        let entries = history?.entries ?? []
        let more = !(history?.nextCursor ?? "").isEmpty && !entries.isEmpty
        var out: [FileTimelineRow] = []
        let line = GraphRole.other
        if let u = uncommitted {
            // A ring on a dashed line down into the newest entry.
            let segs = entries.isEmpty ? [] : [GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: line, dashed: true)]
            out.append(FileTimelineRow(id: FileTimelineRow.uncommittedID, kind: .uncommitted(u),
                                       graph: GraphCell(node: GraphNode(column: 0, hollow: true, role: .head), segments: segs)))
        }
        for (i, e) in entries.enumerated() {
            var segs: [GraphSegment] = []
            if i > 0 || uncommitted != nil {
                segs.append(GraphSegment(from: 0, to: 0, start: .top, end: .node, role: line, dashed: i == 0))
            }
            if i < entries.count - 1 || more {
                segs.append(GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: line))
            }
            let edit = e.kind == "edit"
            let node = edit ? GraphNode(column: 0, hollow: true, role: .base, square: true) : GraphNode(column: 0, role: .head)
            out.append(FileTimelineRow(id: FileTimelineRow.id(e), kind: edit ? .edit(e) : .commit(e),
                                       graph: GraphCell(node: node, segments: segs),
                                       renamedFrom: edit ? "" : Self.renamedFrom(e, older: entries[(i + 1)...])))
        }
        if more {
            out.append(FileTimelineRow(id: FileTimelineRow.moreID, kind: .more,
                                       graph: GraphCell(segments: [GraphSegment(from: 0, to: 0, start: .top, end: .node, role: line, dashed: true)])))
        }
        return out
    }

    /// Where a commit moved the file from: its `old_path`, else the path
    /// the next older commit knew it by when that differs (`git log
    /// --follow` names the path at each commit).
    public static func renamedFrom(_ e: FileHistoryEntry, older: ArraySlice<FileHistoryEntry>) -> String {
        guard e.kind == "commit" else { return "" }
        if !e.oldPath.isEmpty, e.oldPath != e.path { return e.oldPath }
        guard let prev = older.first(where: { $0.kind == "commit" }), !prev.path.isEmpty, !e.path.isEmpty, prev.path != e.path else { return "" }
        return prev.path
    }

    /// The file's row of the workspace's diff when it differs from the
    /// last commit (Not committed's numbers); nil otherwise.
    public static func uncommitted(_ diff: RepoDiff?, path: String) -> FileStat? {
        diff?.numstat.first { $0.uncommitted && $0.path == path }
    }

    /// Where a selection goes after the rows changed: the same row, else nil.
    public static func keep(selection id: String?, in rows: [FileTimelineRow]) -> String? {
        guard let id, rows.contains(where: { $0.id == id }) else { return nil }
        return id
    }

    /// The row before or after `id` (↑↓); the first or last when none is
    /// selected.
    public static func step(_ rows: [FileTimelineRow], from id: String?, by d: Int) -> String? {
        let ids = rows.map(\.id)
        guard !ids.isEmpty else { return nil }
        guard let id, let i = ids.firstIndex(of: id) else { return d > 0 ? ids.first : ids.last }
        return ids[min(max(i + d, 0), ids.count - 1)]
    }
}
