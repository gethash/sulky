import Foundation

// MARK: - Changes

/// One repo of the Changes lens: its git facts (`WorkspaceRepo`) and what
/// is not committed (`workspace.diff`). The branch's commits are History's
/// (`GitHistory`).
public struct ChangesRepo: Equatable, Identifiable, Sendable {
    public let repo: WorkspaceRepo
    public let name: String
    /// The files that differ from the last commit (`FileStat.uncommitted`),
    /// with their counts against the base.
    public let uncommitted: [FileStat]
    /// Files from `copy_files`: never committed.
    public let copied: [String]
    /// The diff's files against the base: the section's “5 changed”.
    public let changed: Int
    /// The diff's error (git could not read the repo).
    public let error: String

    public init(repo: WorkspaceRepo, name: String, uncommitted: [FileStat], copied: [String], changed: Int, error: String) {
        self.repo = repo
        self.name = name
        self.uncommitted = uncommitted
        self.copied = copied
        self.changed = changed
        self.error = error
    }

    public var id: String { repo.path }

    /// A repo without changes takes one line.
    public var hasChanges: Bool {
        changed > 0 || repo.ahead > 0 || !uncommitted.isEmpty || repo.landed || !error.isEmpty
    }

    /// The git repos of a workspace in its order, each with its diff.
    public static func list(repos: [WorkspaceRepo], diffs: [RepoDiff]) -> [ChangesRepo] {
        repos.filter(\.isGit).map { repo in
            let diff = diffs.first { $0.path == repo.path || $0.repo == repo.repoId }
            return ChangesRepo(repo: repo, name: repoShortName(repo.repoId, path: repo.path),
                               uncommitted: (diff?.numstat ?? []).filter(\.uncommitted),
                               copied: diff?.copyFiles ?? [],
                               changed: diff?.numstat.count ?? 0, error: diff?.error ?? "")
        }
    }
}

// MARK: - Agent

/// Whose files the Agent lens shows (its filter, ⌥⌘F).
public enum AgentWho: Hashable, Sendable {
    /// The agent and its subagents.
    case everyone
    /// The agent's own turns, without the subagents' sections.
    case agent
    /// One subagent's files (its id).
    case subagent(String)
}

/// A file in the Agent lens.
public struct AgentRow: Identifiable, Equatable, Sendable {
    public enum Mark: Equatable, Sendable {
        /// The running turn edits it now: the 6 pt green dot.
        case editing
        /// Edited (pencil, its +/−).
        case edited
        /// Read (the eye).
        case read
        /// Changed since the agent read it (`eye.trianglebadge`).
        case stale
    }

    public let repo: WorkspaceRepo
    public let path: String
    public let mark: Mark
    /// A stale row's change: who and when (nil when the daemon did not say).
    public var change: FileChange?

    public init(repo: WorkspaceRepo, path: String, mark: Mark, change: FileChange? = nil) {
        self.repo = repo
        self.path = path
        self.mark = mark
        self.change = change
    }

    public var id: String { FileTree.key(repo.path, path) }
    public var name: String { (path as NSString).lastPathComponent }
    public var folder: String { (path as NSString).deletingLastPathComponent }
}

/// A section of the Agent lens: the running turn, an ended turn, or a
/// subagent's reads under its task.
public struct AgentGroup: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        /// The running turn (its number when the turns are loaded).
        case now(Int?)
        /// An ended turn by the seq that ended it, and its number.
        case turn(seq: Int, number: Int?)
        case subagent(id: String, task: String)
    }

    public let kind: Kind
    public var rows: [AgentRow]
    /// An ended turn's length in seconds; nil for the running turn, a
    /// subagent and a turn recorded without its start.
    public var seconds: Int?

    public init(kind: Kind, rows: [AgentRow], seconds: Int? = nil) {
        self.kind = kind
        self.rows = rows
        self.seconds = seconds
    }

    /// A turn's length from its start and end (unix ms); nil unless both
    /// are known and the end is not before the start (old rows have no
    /// start: never invent one).
    public static func turnSeconds(startedAt: Int, endedAt: Int) -> Int? {
        guard startedAt > 0, endedAt >= startedAt else { return nil }
        return (endedAt - startedAt) / 1000
    }

    public var id: String {
        switch kind {
        case .now: "now"
        case .turn(let seq, _): "turn \(seq)"
        case .subagent(let id, _): "subagent " + id
        }
    }

    /// “2 edited”, “4 read”, “1 edited · 3 read”; nothing for the running turn.
    public var counts: (edited: Int, read: Int) {
        (rows.filter { $0.mark == .edited }.count, rows.filter { $0.mark == .read || $0.mark == .stale }.count)
    }

    /// A subagent and the files its own calls named (`Subagent.paths`).
    /// `seen`: what `session.files_read` lists as its own calls (one per
    /// file); nil when the daemon recorded them before it said whose call
    /// a row was (`SeenByCaller.of`): then `files` stand for them, read.
    /// `editing` and `edited`: its edit calls of the running turn, as the
    /// agent's (ids as `FileTree.key`).
    public struct Sub: Equatable, Sendable {
        public let id: String
        public let task: String
        public let files: [(repo: WorkspaceRepo, path: String)]
        public let seen: [SeenFile]?
        public let editing: Set<String>
        public let edited: Set<String>

        public init(id: String, task: String, files: [(repo: WorkspaceRepo, path: String)], seen: [SeenFile]? = nil,
                    editing: Set<String> = [], edited: Set<String> = []) {
            self.id = id
            self.task = task
            self.files = files
            self.seen = seen
            self.editing = editing
            self.edited = edited
        }

        public static func == (a: Sub, b: Sub) -> Bool {
            a.id == b.id && a.task == b.task && a.files.map { FileTree.key($0.repo.path, $0.path) } == b.files.map { FileTree.key($0.repo.path, $0.path) }
                && a.seen == b.seen && a.editing == b.editing && a.edited == b.edited
        }

        /// Its section's rows: from `seen` like the agent's own – what it
        /// edits now, then what it edited, then what it read, each newest
        /// first; a file changed since its newest call is stale whether
        /// read or edited – else `files` as read.
        func rows(agentSeen: (String) -> SeenFile?) -> [AgentRow] {
            guard let seen else {
                var ids: Set<String> = []
                return files.compactMap { f in
                    let id = FileTree.key(f.repo.path, f.path)
                    guard ids.insert(id).inserted else { return nil }
                    let a = agentSeen(id)
                    return a?.stale == true ? AgentRow(repo: f.repo, path: f.path, mark: .stale, change: a?.change) : AgentRow(repo: f.repo, path: f.path, mark: .read)
                }
            }
            var now: [AgentRow] = [], done: [AgentRow] = [], read: [AgentRow] = []
            var listed: Set<String> = []
            for f in seen {
                listed.insert(f.id)
                if editing.contains(f.id) {
                    now.append(AgentRow(repo: f.repo, path: f.path, mark: .editing))
                } else if f.stale {
                    read.append(AgentRow(repo: f.repo, path: f.path, mark: .stale, change: f.change))
                } else if f.editTurn != nil || edited.contains(f.id) {
                    done.append(AgentRow(repo: f.repo, path: f.path, mark: .edited))
                } else {
                    read.append(AgentRow(repo: f.repo, path: f.path, mark: .read))
                }
            }
            // Its running edits `session.files_read` does not list yet.
            for (ids, mark) in [(editing, AgentRow.Mark.editing), (edited.subtracting(editing), .edited)] {
                for id in ids.sorted() where !listed.contains(id) {
                    let parts = id.split(separator: "\u{0}", omittingEmptySubsequences: false)
                    guard parts.count == 2, let repo = (seen.first { $0.repo.path == String(parts[0]) }?.repo
                                                         ?? files.first { $0.repo.path == String(parts[0]) }?.repo) else { continue }
                    let row = AgentRow(repo: repo, path: String(parts[1]), mark: mark)
                    if mark == .editing { now.append(row) } else { done.append(row) }
                    listed.insert(id)
                }
            }
            return now + done + read
        }
    }

    /// The lens's sections, newest first: what the running turn edits now
    /// (and what it edited and saw so far), each ended turn with what it
    /// edited and read, then each subagent's files under its task. A file
    /// the agent read in one turn and edited in another is in both; one it
    /// is editing now only under Now. `editing` are the files an edit call
    /// is changing right now, `edited` those whose edit call of the
    /// running turn finished: they are edited rows under Now, also before
    /// `session.files_read` lists them. `seen`, `editing` and `edited` are
    /// the agent's own calls (with those of any subagent whose calls the
    /// daemon did not attribute); a subagent with its own `Sub.seen` gets
    /// a section like the agent's, edits included, and the agent's turns
    /// keep every file the agent itself touched. Without (rows recorded
    /// before the daemon said whose call it was) a file the subagent
    /// named sits under it, read, and not in the agent's turns.
    /// `staleOnly` keeps the files changed since they were read.
    public static func groups(seen: [SeenFile], editing: Set<String>, edited: Set<String> = [], subagents: [Sub], who: AgentWho, staleOnly: Bool,
                       turnNumber: (Int) -> Int?, turnSeconds: (Int) -> Int? = { _ in nil }) -> [AgentGroup] {
        var out: [AgentGroup] = []
        let byID = Dictionary(seen.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        if case .subagent = who {} else {
            out = turns(seen: seen, editing: editing, edited: edited, subagents: subagents.filter { $0.seen == nil }, turnNumber: turnNumber, turnSeconds: turnSeconds)
        }
        for s in subagents {
            switch who {
            case .agent: continue
            case .subagent(let id) where id != s.id: continue
            default: break
            }
            let rows = s.rows { byID[$0] }
            if !rows.isEmpty || who == .subagent(s.id) { out.append(AgentGroup(kind: .subagent(id: s.id, task: s.task), rows: rows)) }
        }
        if staleOnly {
            out = out.compactMap { g in
                var g = g
                g.rows = g.rows.filter { $0.mark == .stale }
                return g.rows.isEmpty ? nil : g
            }
        }
        return out
    }

    /// The agent's own turns, newest first.
    private static func turns(seen: [SeenFile], editing: Set<String>, edited: Set<String>, subagents: [Sub], turnNumber: (Int) -> Int?, turnSeconds: (Int) -> Int?) -> [AgentGroup] {
        let theirs = Set(subagents.flatMap { $0.files.map { FileTree.key($0.repo.path, $0.path) } })
        var rowsBySeq: [Int: [AgentRow]] = [:]
        var now: [AgentRow] = []
        func add(_ row: AgentRow, turn: Int) {
            if turn == 0 { now.append(row) } else { rowsBySeq[turn, default: []].append(row) }
        }
        for f in seen {
            if editing.contains(f.id) {
                now.append(AgentRow(repo: f.repo, path: f.path, mark: .editing))
                continue
            }
            if theirs.contains(f.id) { continue }
            let readOwn = f.readTurn != nil && f.readTurn != f.editTurn
            if let e = f.editTurn {
                // Stale with no read of its own: the edit row says so.
                add(f.stale && !readOwn ? AgentRow(repo: f.repo, path: f.path, mark: .stale, change: f.change) : AgentRow(repo: f.repo, path: f.path, mark: .edited), turn: e)
            }
            if let r = f.readTurn, readOwn {
                add(AgentRow(repo: f.repo, path: f.path, mark: f.stale ? .stale : .read, change: f.stale ? f.change : nil), turn: r)
            }
        }
        // Edits of the running turn `session.files_read` does not list as
        // the running turn's yet: the one under way with its dot, a
        // finished one as edited.
        var listed = Set(now.filter { $0.mark == .editing || $0.mark == .edited }.map(\.id))
        for (ids, mark) in [(editing, AgentRow.Mark.editing), (edited.subtracting(editing).subtracting(theirs), .edited)] {
            for id in ids.sorted() where !listed.contains(id) {
                let parts = id.split(separator: "\u{0}", omittingEmptySubsequences: false)
                guard parts.count == 2, let f = seen.first(where: { $0.repo.path == String(parts[0]) }) else { continue }
                // A read of the running turn gives way to the edit.
                now.removeAll { $0.id == id }
                now.append(AgentRow(repo: f.repo, path: String(parts[1]), mark: mark))
                listed.insert(id)
            }
        }
        var out: [AgentGroup] = []
        if !now.isEmpty {
            // Editing first, then what the turn edited and read.
            let order: [AgentRow.Mark] = [.editing, .edited, .stale, .read]
            out.append(AgentGroup(kind: .now(turnNumber(0)), rows: now.enumerated().sorted { a, b in
                let x = order.firstIndex(of: a.element.mark) ?? 0, y = order.firstIndex(of: b.element.mark) ?? 0
                return x != y ? x < y : a.offset < b.offset
            }.map(\.element)))
        }
        for seq in rowsBySeq.keys.sorted(by: >) {
            let rows = rowsBySeq[seq] ?? []
            // Edits before reads within a turn, each newest first.
            out.append(AgentGroup(kind: .turn(seq: seq, number: turnNumber(seq)),
                                  rows: rows.filter { $0.mark == .edited } + rows.filter { $0.mark != .edited },
                                  seconds: turnSeconds(seq)))
        }
        return out
    }

    /// The foot: “9 files · 3 edited · 6 read · 1 changed since”, each file
    /// once (edited wins over read).
    public static func summary(_ groups: [AgentGroup]) -> (files: Int, edited: Int, read: Int, stale: Int) {
        var edited: Set<String> = [], read: Set<String> = [], stale: Set<String> = []
        for r in groups.flatMap(\.rows) {
            switch r.mark {
            case .editing, .edited: edited.insert(r.id)
            case .read: read.insert(r.id)
            case .stale: stale.insert(r.id); read.insert(r.id)
            }
        }
        read.subtract(edited)
        return (edited.count + read.count, edited.count, read.count, stale.count)
    }
}

// MARK: - Fetch order

/// Keeps a fetch that was asked for earlier from overwriting one asked for
/// later. The daemon answers requests of one connection concurrently, so
/// two `workspace.diff` calls (before and after an agent's write) can come
/// back in the other order; the older answer then shows files that are
/// gone, or none that are there, until the next event.
public struct FetchOrder: Sendable {
    private var asked = 0
    private var applied = 0

    public init() {}

    /// Call when a fetch is sent; hand the ticket to `accept` with its answer.
    public mutating func ask() -> Int {
        asked += 1
        return asked
    }

    /// Whether the answer to `ticket` may be applied: not when an answer to
    /// a later ask was applied already.
    public mutating func accept(_ ticket: Int) -> Bool {
        guard ticket > applied else { return false }
        applied = ticket
        return true
    }
}
