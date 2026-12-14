import Foundation

/// What a finished turn changed, for the card under its end node in the
/// transcript (TurnChanges): “3 files changed +36 −7”,
/// up to four file rows with their +/−, then “and n more files”. From the
/// turn's numstat (`workspace.diff` with `scope: turn`, no patch); files
/// that `copy_files` put into the workspace are not the agent's changes
/// and stay out.
public struct TurnChanges: Equatable, Sendable {
    public struct File: Equatable, Sendable, Identifiable {
        /// The file in the Diff window (`DiffFile.id`): repo path, NUL, path.
        public var id: String { repoPath + "\u{0}" + path }
        public let repoPath: String
        public let path: String
        public let added: Int
        public let deleted: Int
        public let binary: Bool

        public init(repoPath: String, path: String, added: Int, deleted: Int, binary: Bool = false) {
            self.repoPath = repoPath
            self.path = path
            self.added = added
            self.deleted = deleted
            self.binary = binary
        }
    }

    public let files: [File]

    /// The rows the card lists at most.
    public static let rows = 4

    public init(files: [File]) {
        self.files = files
    }

    /// The files of each repo's numstat, in its order, copied files left out.
    public init(_ diffs: [RepoDiff]) {
        var files: [File] = []
        for d in diffs {
            let copied = Set(d.copyFiles)
            for f in d.numstat where !copied.contains(f.path) {
                files.append(File(repoPath: d.path, path: f.path, added: f.added, deleted: f.deleted, binary: f.binary))
            }
        }
        self.files = files
    }

    public var added: Int { files.reduce(0) { $0 + $1.added } }
    public var deleted: Int { files.reduce(0) { $0 + $1.deleted } }
    /// The rows shown.
    public var shown: [File] { Array(files.prefix(Self.rows)) }
    /// The files past the rows: “and 3 more files”.
    public var more: Int { max(0, files.count - Self.rows) }
}

/// Fetches asked for by what is on screen (the transcript's turn ends): each
/// key once, at most `limit` at a time, the rest waiting in order; a key
/// that leaves the screen before its turn leaves the queue. A fetch that
/// failed is forgotten, so the key may be asked for again.
public struct FetchQueue<Key: Hashable & Sendable>: Sendable {
    public let limit: Int
    public private(set) var done: Set<Key> = []
    public private(set) var running: Set<Key> = []
    public private(set) var waiting: [Key] = []

    public init(limit: Int) {
        self.limit = max(1, limit)
    }

    /// Asks for `key`; returns the keys to start now.
    public mutating func want(_ key: Key) -> [Key] {
        guard !done.contains(key), !running.contains(key), !waiting.contains(key) else { return [] }
        waiting.append(key)
        return next()
    }

    /// `key` is no longer wanted: it leaves the queue unless it runs.
    public mutating func drop(_ key: Key) {
        waiting.removeAll { $0 == key }
    }

    /// The fetch of `key` ended; returns the keys to start now.
    public mutating func finished(_ key: Key, ok: Bool) -> [Key] {
        running.remove(key)
        if ok { done.insert(key) }
        return next()
    }

    private mutating func next() -> [Key] {
        var out: [Key] = []
        while running.count < limit, !waiting.isEmpty {
            let k = waiting.removeFirst()
            running.insert(k)
            out.append(k)
        }
        return out
    }
}
