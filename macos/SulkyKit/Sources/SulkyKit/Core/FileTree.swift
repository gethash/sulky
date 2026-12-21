import Foundation

/// What the tree's markers compare against: the base branch, or the last
/// commit.
public enum TreeScope: String, Hashable, Sendable {
    case base, uncommitted
}

/// A workspace's files as the tree shows them (FileTree README),
/// computed from what is loaded: the repos, the diff per repo, the folders
/// opened and listed so far, the scope, the filter and the files the
/// agent edits now. Pure: the view feeds it its state, the tests feed it
/// the daemon's answers.
///
/// The markers read what the build computed once – the diff's files by
/// path and the changed files under each directory, per repo, and each
/// loaded folder's listing sorted once – so a row costs one lookup and
/// not a scan of the repo's whole numstat: the outline draws every row
/// and the filter field re-runs the build per keystroke.
public struct FileTree: Sendable {
    public let repos: [WorkspaceRepo]
    /// The diff's files per repo (numstat, copy_files, untracked).
    public let diffs: [RepoDiff]
    public var scope: TreeScope = .base {
        didSet { if scope != oldValue { rebuild() } }
    }
    public var filter = ""
    public var changedOnly = false
    /// Absolute paths the agent edits in the running turn.
    public var editing: Set<String> = []
    /// Overlaps with other workspaces (`status.conflicts[ref]`).
    public var conflicts: [Conflict] = []
    /// The listing of each folder loaded, by `key(repoPath, dir)`.
    public var children: [String: [FileEntry]] = [:] {
        didSet { if children != oldValue { rebuild() } }
    }
    public var expanded: Set<String> = []

    /// What a repo's markers read, computed once per build: the scope's
    /// changed files by path, the changed files under each directory, and
    /// the sets `letter` reads.
    private struct Facts {
        /// The repo's diff, as `diff(_:)` finds it.
        let diff: RepoDiff?
        /// The scope's changed files, in the diff's order.
        let changed: [FileStat]
        /// The changed files by path.
        let stat: [String: FileStat]
        /// The changed files under each directory, "" the repo's root.
        let under: [String: Int]
        let copyFiles: Set<String>
        let untracked: Set<String>
        /// Files deleted against the base, by the directory holding them.
        let deleted: [String: [FileStat]]
    }

    /// The facts per repo, by the repo's path.
    private var facts: [String: Facts] = [:]
    /// Each loaded folder's listing – the base's deleted files appended,
    /// sorted once – by `key(repoPath, dir)`.
    private var listings: [String: [FileEntry]] = [:]

    public init(repos: [WorkspaceRepo], diffs: [RepoDiff], scope: TreeScope = .base, filter: String = "", changedOnly: Bool = false,
                editing: Set<String> = [], conflicts: [Conflict] = [], children: [String: [FileEntry]] = [:], expanded: Set<String> = []) {
        self.repos = repos
        self.diffs = diffs
        self.scope = scope
        self.filter = filter
        self.changedOnly = changedOnly
        self.editing = editing
        self.conflicts = conflicts
        self.children = children
        self.expanded = expanded
        rebuild()
    }

    /// (Re)computes what the markers read: the scope or the listings
    /// changed, and the build's caches follow.
    private mutating func rebuild() {
        var facts: [String: Facts] = [:]
        for repo in repos {
            let d = diffs.first { $0.path == repo.path || $0.repo == repo.repoId }
            let changed = d.map { scope == .base ? $0.numstat : $0.numstat.filter(\.uncommitted) } ?? []
            var stat: [String: FileStat] = [:]
            var under: [String: Int] = [:]
            for f in changed {
                if stat[f.path] == nil { stat[f.path] = f }
                under["", default: 0] += 1
                let parts = f.path.split(separator: "/")
                var prefix = ""
                for (i, part) in parts.enumerated() {
                    prefix = prefix.isEmpty ? String(part) : prefix + "/" + part
                    // Only the directories a file is under count; a file
                    // named like a directory does not.
                    if i < parts.count - 1 { under[prefix, default: 0] += 1 }
                }
            }
            var deleted: [String: [FileStat]] = [:]
            if scope == .base {
                for f in d?.numstat ?? [] where f.status.hasPrefix("D") {
                    deleted[(f.path as NSString).deletingLastPathComponent, default: []].append(f)
                }
            }
            facts[repo.path] = Facts(diff: d, changed: changed, stat: stat, under: under,
                                     copyFiles: Set(d?.copyFiles ?? []), untracked: Set(d?.untracked ?? []), deleted: deleted)
        }
        self.facts = facts
        var listings: [String: [FileEntry]] = [:]
        for repo in repos {
            let f = facts[repo.path]
            let mark = repo.path + "\u{0}"
            for (key, list) in children where key.hasPrefix(mark) {
                let dir = String(key.dropFirst(mark.count))
                var entries = list
                if scope == .base, f?.diff != nil {
                    let prefix = dir.isEmpty ? "" : dir + "/"
                    for s in f?.deleted[dir] ?? [] where !entries.contains(where: { $0.path == s.path }) {
                        entries.append(FileEntry(name: String(s.path.dropFirst(prefix.count)), path: s.path, status: "D"))
                    }
                }
                listings[key] = scope == .base && f?.diff != nil
                    ? entries.sorted { ($0.dir ? 0 : 1, $0.name.lowercased()) < ($1.dir ? 0 : 1, $1.name.lowercased()) }
                    : entries
            }
        }
        self.listings = listings
    }

    /// A row of the flattened tree.
    public struct Node: Identifiable, Sendable {
        public let id: String
        public let repo: WorkspaceRepo
        public let path: String
        public let name: String
        public let dir: Bool
        public let depth: Int
        public let root: Bool
        /// The ids of the open folders above it, outermost first.
        public let ancestors: [String]
        public var status = ""
        /// Compact folders: the ids of the folders merged into
        /// this row, outermost first – “src/cart” is `src` holding nothing
        /// but `cart`. The row itself is the innermost folder.
        public var merged: [String] = []
        /// An ignored folder as one counted row (“node_modules · ignored ·
        /// 1,284”), listed only on request (`workspace.files` `ignored`).
        public var ignored = false
        public var count = 0

        public init(id: String, repo: WorkspaceRepo, path: String, name: String, dir: Bool, depth: Int, root: Bool, ancestors: [String],
                    status: String = "", merged: [String] = [], ignored: Bool = false, count: Int = 0) {
            self.id = id
            self.repo = repo
            self.path = path
            self.name = name
            self.dir = dir
            self.depth = depth
            self.root = root
            self.ancestors = ancestors
            self.status = status
            self.merged = merged
            self.ignored = ignored
            self.count = count
        }
    }

    public static func key(_ repoPath: String, _ path: String) -> String { repoPath + "\u{0}" + path }

    public func diff(_ repo: WorkspaceRepo) -> RepoDiff? {
        if let d = facts[repo.path]?.diff { return d }
        return diffs.first { $0.path == repo.path || $0.repo == repo.repoId }
    }

    /// A repo without a git diff, once the diff is loaded: a referenced
    /// folder without git, dimmed and without markers.
    public func noGit(_ repo: WorkspaceRepo) -> Bool {
        !diffs.isEmpty && diff(repo) == nil
    }

    /// The files of a repo that count as changed in this scope.
    public func changed(_ repo: WorkspaceRepo) -> [FileStat] {
        if let f = facts[repo.path] { return f.changed }
        guard let d = diff(repo) else { return [] }
        return scope == .base ? d.numstat : d.numstat.filter(\.uncommitted)
    }

    public func changedCount(_ repo: WorkspaceRepo, under dir: String) -> Int {
        if let f = facts[repo.path] { return f.under[dir] ?? 0 }
        let prefix = dir.isEmpty ? "" : dir + "/"
        return changed(repo).filter { $0.path.hasPrefix(prefix) }.count
    }

    /// The rows, top to bottom: each repo's root, then its open folders.
    /// The outline (FileTree.swift) shows exactly these: a folder's
    /// children are the rows whose last ancestor it is.
    public var visibleRows: [Node] {
        var out: [Node] = []
        for repo in repos {
            let rootID = Self.key(repo.path, "")
            out.append(Node(id: rootID, repo: repo, path: "", name: repoShortName(repo.repoId, path: repo.path), dir: true, depth: 0, root: true, ancestors: []))
            if expanded.contains(rootID) { add(repo, dir: "", depth: 1, ancestors: [rootID], to: &out) }
        }
        return out
    }

    private func add(_ repo: WorkspaceRepo, dir: String, depth: Int, ancestors: [String], to out: inout [Node]) {
        for e in entries(repo, dir: dir) {
            var node = e.dir ? compacted(repo, e, depth: depth, ancestors: ancestors)
                : Node(id: Self.key(repo.path, e.path), repo: repo, path: e.path, name: e.name, dir: false, depth: depth, root: false, ancestors: ancestors, status: e.status)
            if e.ignored {
                node.ignored = true
                node.count = e.count
            }
            var below: [Node] = []
            if node.dir, expanded.contains(node.id) { add(repo, dir: node.path, depth: depth + 1, ancestors: ancestors + [node.id], to: &below) }
            guard shows(node, below: below) else { continue }
            out.append(node)
            out += below
        }
    }

    /// A folder as one row with the folders it alone holds, as far as they
    /// are loaded; a folder holding one folder and a deleted file is not
    /// merged, nor one whose single entry is a file. In the Changed lens
    /// only what shows counts: `src` holding the changed `cart` and the
    /// unchanged `search` is “src/cart” there.
    public func compacted(_ repo: WorkspaceRepo, _ e: FileEntry, depth: Int, ancestors: [String]) -> Node {
        var path = e.path, name = e.name, status = e.status
        var merged: [String] = []
        while true {
            let list = shownEntries(repo, dir: path)
            guard list.count == 1, let only = list.first, only.dir else { break }
            merged.append(Self.key(repo.path, path))
            path = only.path
            name += "/" + only.name
            status = only.status
        }
        return Node(id: Self.key(repo.path, path), repo: repo, path: path, name: name, dir: true, depth: depth, root: false,
                    ancestors: ancestors, status: status, merged: merged)
    }

    /// The entries of a folder the tree can show: all of them, in the
    /// Changed lens those that hold or are changes.
    public func shownEntries(_ repo: WorkspaceRepo, dir: String) -> [FileEntry] {
        let list = entries(repo, dir: dir)
        guard changedOnly else { return list }
        return list.filter { e in
            e.dir ? changedCount(repo, under: e.path) > 0
                : !letter(repo, path: e.path, status: e.status).isEmpty
        }
    }

    /// A folder whose listing is loaded and holds nothing but one folder:
    /// that folder is loaded too, so the two show as one row.
    public func soleFolder(_ repo: WorkspaceRepo, dir: String) -> FileEntry? {
        let list = entries(repo, dir: dir)
        guard !dir.isEmpty, list.count == 1, let only = list.first, only.dir else { return nil }
        return only
    }

    /// The listing of a folder, plus files deleted against the base (git
    /// status does not list a deletion that is committed). The build sorts
    /// each loaded folder's listing once.
    public func entries(_ repo: WorkspaceRepo, dir: String) -> [FileEntry] {
        listings[Self.key(repo.path, dir)] ?? []
    }

    private func shows(_ n: Node, below: [Node]) -> Bool {
        if !below.isEmpty { return true }
        let q = filter.trimmingCharacters(in: .whitespaces).lowercased()
        if n.dir {
            if changedOnly, changedCount(n.repo, under: n.path) == 0 { return false }
            return q.isEmpty || n.name.lowercased().contains(q)
        }
        if changedOnly, letter(n).isEmpty { return false }
        return q.isEmpty || n.name.lowercased().contains(q)
    }

    // MARK: Markers

    public func stat(_ n: Node) -> FileStat? {
        if let f = facts[n.repo.path] { return f.stat[n.path] }
        return changed(n.repo).first { $0.path == n.path }
    }

    /// git's letter as text: M A U D R, “copy” for copy_files.
    public func letter(_ n: Node) -> String {
        guard !n.dir else { return "" }
        return letter(n.repo, path: n.path, status: n.status)
    }

    /// The letter of a file's path and status: the Changed lens filters a
    /// folder's listing without building its rows' nodes.
    private func letter(_ repo: WorkspaceRepo, path: String, status: String) -> String {
        guard !noGit(repo) else { return "" }
        let f = facts[repo.path]
        if f?.copyFiles.contains(path) == true, scope == .base || f?.stat[path] != nil { return "copy" }
        if scope == .uncommitted {
            switch status {
            case "", "!": return ""
            case "?": return "U"
            default: return String(status.prefix(1))
            }
        }
        guard let s = f?.stat[path] else { return "" }
        if f?.untracked.contains(path) == true { return "U" }
        return s.status.isEmpty ? "M" : String(s.status.prefix(1))
    }

    public func editsNow(_ n: Node) -> Bool {
        guard !n.dir else { return false }
        let abs = (n.repo.path as NSString).appendingPathComponent(n.path)
        return editing.contains(abs) || editing.contains(n.path)
    }
}
