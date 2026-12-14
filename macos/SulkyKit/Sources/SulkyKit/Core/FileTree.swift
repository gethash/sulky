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
public struct FileTree: Sendable {
    public let repos: [WorkspaceRepo]
    /// The diff's files per repo (numstat, copy_files, untracked).
    public let diffs: [RepoDiff]
    public var scope: TreeScope = .base
    public var filter = ""
    public var changedOnly = false
    /// Absolute paths the agent edits in the running turn.
    public var editing: Set<String> = []
    /// Overlaps with other workspaces (`status.conflicts[ref]`).
    public var conflicts: [Conflict] = []
    /// The listing of each folder loaded, by `key(repoPath, dir)`.
    public var children: [String: [FileEntry]] = [:]
    public var expanded: Set<String> = []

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
        diffs.first { $0.path == repo.path || $0.repo == repo.repoId }
    }

    /// A repo without a git diff, once the diff is loaded: a referenced
    /// folder without git, dimmed and without markers.
    public func noGit(_ repo: WorkspaceRepo) -> Bool {
        !diffs.isEmpty && diff(repo) == nil
    }

    /// The files of a repo that count as changed in this scope.
    public func changed(_ repo: WorkspaceRepo) -> [FileStat] {
        guard let d = diff(repo) else { return [] }
        return scope == .base ? d.numstat : d.numstat.filter(\.uncommitted)
    }

    public func changedCount(_ repo: WorkspaceRepo, under dir: String) -> Int {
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
                : !letter(Node(id: Self.key(repo.path, e.path), repo: repo, path: e.path, name: e.name, dir: false, depth: 0, root: false,
                               ancestors: [], status: e.status)).isEmpty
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
    /// status does not list a deletion that is committed).
    public func entries(_ repo: WorkspaceRepo, dir: String) -> [FileEntry] {
        guard var list = children[Self.key(repo.path, dir)] else { return [] }
        guard scope == .base, let d = diff(repo) else { return list }
        let prefix = dir.isEmpty ? "" : dir + "/"
        for f in d.numstat where f.status.hasPrefix("D") && f.path.hasPrefix(prefix) {
            let rest = f.path.dropFirst(prefix.count)
            guard !rest.contains("/"), !list.contains(where: { $0.path == f.path }) else { continue }
            list.append(FileEntry(name: String(rest), path: f.path, status: "D"))
        }
        return list.sorted { ($0.dir ? 0 : 1, $0.name.lowercased()) < ($1.dir ? 0 : 1, $1.name.lowercased()) }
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
        changed(n.repo).first { $0.path == n.path }
    }

    /// git's letter as text: M A U D R, “copy” for copy_files.
    public func letter(_ n: Node) -> String {
        guard !n.dir, !noGit(n.repo) else { return "" }
        let d = diff(n.repo)
        if d?.copyFiles.contains(n.path) == true, scope == .base || stat(n) != nil { return "copy" }
        if scope == .uncommitted {
            switch n.status {
            case "", "!": return ""
            case "?": return "U"
            default: return String(n.status.prefix(1))
            }
        }
        guard let s = stat(n) else { return "" }
        if d?.untracked.contains(n.path) == true { return "U" }
        return s.status.isEmpty ? "M" : String(s.status.prefix(1))
    }

    public func editsNow(_ n: Node) -> Bool {
        guard !n.dir else { return false }
        let abs = (n.repo.path as NSString).appendingPathComponent(n.path)
        return editing.contains(abs) || editing.contains(n.path)
    }
}
