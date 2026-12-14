import Foundation

/// The hunks an edit wrote (EditPatch). The daemon reports no hunks per tool
/// call, but the session's diff with provenance names the turn that wrote
/// each hunk: an edit's hunks are the hunks of its file that its turn wrote.
/// Only for an edit that is its finished turn's one edit of that file and
/// names one file: two edits of one file in one turn cannot be told apart,
/// and sulky never invents. The line counts are the daemon's (`lines`), the
/// TUI's too.
public enum EditHunks {
    public struct Call: Hashable, Sendable {
        public let id: String
        /// The seq of the turn_end that ended the edit's turn.
        public let turn: Int
        public let path: String

        public init(id: String, turn: Int, path: String) {
            self.id = id
            self.turn = turn
            self.path = path
        }
    }

    /// An edit folded open (EditPatch): its file's hunks that its turn
    /// wrote, as the session's diff shows them now.
    public struct Patch: Equatable, Sendable {
        /// The seq of the turn_end that ended the edit's turn (Open in Diff).
        public let turn: Int
        /// The file in the Diff window (`DiffFile.id`).
        public let file: String
        /// The path in its repo: it picks the shading's language.
        public let path: String
        /// The hunks, their `start`s counted in the file's flat line list.
        public let hunks: [DiffHunk]
        /// Changed words per line (`WordDiff.marks`), across the hunks.
        public let marks: [DiffLine.Key: [Range<Int>]]

        /// The lines the transcript shows at most; past them “n more lines”.
        public static let cap = 12

        /// Line rows across the hunks, unified (heads not counted).
        public var lines: Int { PatchRows.count(hunks, layout: .unified) }
        /// The lines past the cap: “6 more lines · Open in Diff”.
        public var more: Int { max(0, lines - Self.cap) }

        public init(turn: Int, file: String, path: String, hunks: [DiffHunk], marks: [DiffLine.Key: [Range<Int>]] = [:]) {
            self.turn = turn
            self.file = file
            self.path = path
            self.hunks = hunks
            self.marks = marks
        }
    }

    /// The edits whose hunks can be named.
    public static func calls(_ entries: [Entry]) -> [Call] {
        let ends = entries.filter { $0.kind == "turn_end" }.map(\.seq).sorted()
        var found: [Call] = []
        var perFile: [String: Int] = [:]
        for e in entries where e.kind == "tool_call" && e.toolKind == "edit" && !e.toolCallId.isEmpty {
            guard let end = ends.first(where: { $0 > e.seq }) else { continue }
            for f in e.files {
                perFile["\(end)|\(standard(f.path))", default: 0] += 1
            }
            guard e.files.count == 1, e.toolStatus != "failed" else { continue }
            found.append(Call(id: e.toolCallId, turn: end, path: standard(e.files[0].path)))
        }
        return found.filter { perFile["\($0.turn)|\($0.path)"] == 1 }
    }

    /// The calls with their files named under each repo's path as the
    /// workspace has it, where the harness named them under the path with
    /// symlinks resolved (`RepoDiff.realPath`: a linked `~/src`): counts,
    /// lines and patches key on the repo's own path.
    public static func local(_ calls: [Call], diffs: [RepoDiff]) -> [Call] {
        let roots = diffs.filter { !$0.realPath.isEmpty }.map { (real: standard($0.realPath), path: standard($0.path)) }
        guard !roots.isEmpty else { return calls }
        return calls.map { c in
            for r in roots where c.path.hasPrefix(r.real + "/") {
                return Call(id: c.id, turn: c.turn, path: r.path + c.path.dropFirst(r.real.count))
            }
            return c
        }
    }

    /// Hunks per edit from the session's diff with provenance: the hunks
    /// of the edit's file whose added lines its turn wrote (in part).
    public static func counts(_ calls: [Call], diffs: [RepoDiff]) -> [String: Int] {
        var hunks: [String: [Int: Int]] = [:]
        for r in diffs {
            for h in r.hunks {
                let path = standard(h.path.hasPrefix("/") ? h.path : (r.path as NSString).appendingPathComponent(h.path))
                for t in Set(h.turns) where t > 0 { hunks[path, default: [:]][t, default: 0] += 1 }
            }
        }
        var out: [String: Int] = [:]
        for c in calls {
            if let n = hunks[c.path]?[c.turn], n > 0 { out[c.id] = n }
        }
        return out
    }

    /// An edit's lines (“+12 −3”) as the daemon counts them: what its turn
    /// added to and removed from its file (`RepoDiff.turnLines`).
    public struct Lines: Equatable, Sendable {
        public let added: Int
        public let deleted: Int

        public init(added: Int, deleted: Int) {
            self.added = added
            self.deleted = deleted
        }
    }

    /// Lines per edit from the session's diff with provenance: the
    /// daemon's count for the edit's turn and file, by tool call id, in
    /// `session`'s turns only (seqs count per session). The daemon leaves
    /// out what it could not count in full, and so does this: an edit
    /// without a count gets none.
    public static func lines(_ calls: [Call], diffs: [RepoDiff], session: String) -> [String: Lines] {
        guard !calls.isEmpty else { return [:] }
        var counted: [String: Lines] = [:]
        for r in diffs {
            for t in r.turnLines where t.session == session {
                let path = standard(t.path.hasPrefix("/") ? t.path : (r.path as NSString).appendingPathComponent(t.path))
                counted["\(t.turn)|\(path)"] = Lines(added: t.added, deleted: t.deleted)
            }
        }
        var out: [String: Lines] = [:]
        for c in calls {
            if let n = counted["\(c.turn)|\(c.path)"] { out[c.id] = n }
        }
        return out
    }

    /// The same hunks with their lines, from the session's diff parsed
    /// (`PatchParser.files`): by the edit's tool call id, only where the
    /// patch holds them (a binary file or one past the patch's cap has
    /// none). `session` picks the turns of that session where the daemon
    /// names them (`DiffHunk.turns(in:)`).
    public static func patches(_ calls: [Call], files: [DiffFile], session: String? = nil) -> [String: Patch] {
        guard !calls.isEmpty else { return [:] }
        var byPath: [String: DiffFile] = [:]
        for f in files { byPath[standard((f.repoPath as NSString).appendingPathComponent(f.path))] = f }
        var out: [String: Patch] = [:]
        for c in calls {
            guard let f = byPath[c.path] else { continue }
            var start = 0
            let hunks: [DiffHunk] = f.hunks.filter { $0.turns(in: session).contains(c.turn) }.map { h in
                // Their starts in the lines the transcript passes: a hunk
                // left out leaves no gap.
                var h = h
                h.start = start
                start += h.lines.count
                return h
            }
            guard !hunks.isEmpty, start > 0 else { continue }
            var marks: [DiffLine.Key: [Range<Int>]] = [:]
            for h in hunks { marks.merge(WordDiff.marks(h)) { a, _ in a } }
            out[c.id] = Patch(turn: c.turn, file: f.id, path: f.path, hunks: hunks, marks: marks)
        }
        return out
    }

    /// What `loadEditHunks` depends on: the session, its finished turns
    /// and the edits that can be named.
    public static func key(session: String, _ entries: [Entry]) -> String {
        let c = calls(entries)
        return "\(session)/\(c.count)/\(c.last?.turn ?? 0)"
    }

    private static func standard(_ path: String) -> String { (path as NSString).standardizingPath }
}
