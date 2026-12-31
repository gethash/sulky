import Foundation

/// The path field's list in New Project when the daemon's files are on
/// another machine: the folders `fs.dirs` names for what was typed. Each
/// row keeps the path as typed (`~/src/…` stays `~`), the git label and
/// the branch. ↑↓ move, Tab completes, ↩ takes the row.
public struct PathCompletion: Equatable, Sendable {
    public struct Row: Equatable, Identifiable, Sendable {
        public var name: String
        /// Absolute, as the daemon has it.
        public var path: String
        public var label: RepoLabel
        /// The path as typed, ending in this row's name: "~/src/sulky".
        public var display: String
        /// How many characters of `name` the person typed.
        public var matched: Int
        public var id: String { path }

        /// What Tab writes: the folder, ready for its subfolders.
        public var completed: String { display + "/" }
    }

    public private(set) var typed = ""
    public private(set) var rows: [Row] = []
    public private(set) var selected: Int?
    public private(set) var truncated = false

    public init() {}

    /// Only absolute paths and `~/…` are asked for: the daemon refuses a
    /// relative one, and "~" alone has no folder to list yet.
    public static func wantsCompletion(_ typed: String) -> Bool {
        let t = typed.trimmingCharacters(in: .whitespaces)
        return t.hasPrefix("/") || t.hasPrefix("~/")
    }

    /// The folder part of what was typed, with its last "/": "~/src/".
    static func parent(of typed: String) -> String {
        guard let i = typed.lastIndex(of: "/") else { return "" }
        return String(typed[...i])
    }

    /// The name prefix after the last "/".
    static func prefix(of typed: String) -> String {
        guard let i = typed.lastIndex(of: "/") else { return typed }
        return String(typed[typed.index(after: i)...])
    }

    /// The answer for `typed`. An answer for other text than the field
    /// holds now is dropped (the newest wins).
    public mutating func update(typed text: String, result: FSDirsResult) {
        let t = text.trimmingCharacters(in: .whitespaces)
        let parent = Self.parent(of: t)
        let prefix = Self.prefix(of: t)
        // An answer for another prefix is for an older text.
        guard result.prefix.lowercased() == prefix.lowercased() else { return }
        let keep = selected.flatMap { rows.indices.contains($0) ? rows[$0].path : nil }
        typed = t
        rows = result.dirs.map {
            Row(name: $0.name, path: $0.path, label: RepoLabel($0), display: parent + $0.name, matched: prefix.count)
        }
        truncated = result.truncated
        if let keep, let i = rows.firstIndex(where: { $0.path == keep }) {
            selected = i
        } else {
            // A typed prefix has a first choice; a bare "dir/" has none, so
            // ↩ adds the folder that was typed, not its first subfolder.
            selected = !prefix.isEmpty && !rows.isEmpty ? 0 : nil
        }
    }

    /// The field changed: the old answer stays on screen until the new
    /// one comes, but it chooses nothing meanwhile.
    public mutating func typing(_ text: String) {
        let t = text.trimmingCharacters(in: .whitespaces)
        if !Self.wantsCompletion(t) {
            clear()
        } else {
            selected = nil
        }
        typed = t
    }

    public mutating func clear() {
        typed = ""
        rows = []
        selected = nil
        truncated = false
    }

    public var isShown: Bool { !rows.isEmpty }

    public mutating func moveDown() {
        guard !rows.isEmpty else { return }
        selected = selected.map { min($0 + 1, rows.count - 1) } ?? 0
    }

    public mutating func moveUp() {
        guard !rows.isEmpty else { return }
        selected = selected.map { max($0 - 1, 0) } ?? rows.count - 1
    }

    /// Tab: the chosen row, else the first, written as "folder/" so the
    /// next level lists at once. Nil without rows.
    public var tabCompletion: String? {
        guard !rows.isEmpty else { return nil }
        return rows[selected ?? 0].completed
    }

    /// ↩: the chosen row's folder, else the text as typed.
    public var submission: String {
        if let s = selected, rows.indices.contains(s) { return rows[s].path }
        return typed
    }
}
