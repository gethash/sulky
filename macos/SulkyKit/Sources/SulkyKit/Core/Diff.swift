import Foundation

/// A turn's weight by the context it added: S under 5k tokens, M to 20k,
/// L to 60k, XL above.
public enum TurnWeight: String, Sendable {
    case s = "S", m = "M", l = "L", xl = "XL"

    public init(added: Int) {
        switch added {
        case ..<5_000: self = .s
        case ..<20_000: self = .m
        case ..<60_000: self = .l
        default: self = .xl
        }
    }

    /// The context turn `i` added to the one before (nil for the first,
    /// or when either did not report); a compaction counts as nothing.
    public static func added(_ turns: [Turn], at i: Int) -> Int? {
        guard i > 0, turns.indices.contains(i), turns[i].contextUsed > 0, turns[i - 1].contextUsed > 0 else { return nil }
        return max(0, turns[i].contextUsed - turns[i - 1].contextUsed)
    }
}

/// What the transcript's divider says about a finished turn (TurnRail):
/// its number, files, weight and the context it added, by the seq that
/// ended it (the turn_end entry's). `shared`: its end snapshot was taken
/// while another workspace worked in the same folder, so its changes may
/// hold that one's edits too.
public struct TurnFact: Hashable, Sendable {
    public let number: Int
    public let files: Int
    public let added: Int?
    public let shared: Bool

    public init(number: Int, files: Int, added: Int?, shared: Bool = false) {
        self.number = number
        self.files = files
        self.added = added
        self.shared = shared
    }

    public var weight: TurnWeight? { added.map(TurnWeight.init) }

    /// The facts of one session's turns. `kind` is its workspace's: only
    /// main and direct workspaces share a folder, so only their turns say
    /// so (as the TUI's note); a worktree's never do.
    public static func facts(_ turns: [Turn], kind: String = "") -> [Int: TurnFact] {
        let sorted = turns.sorted { $0.seq < $1.seq }
        let folder = kind == "main" || kind == "direct"
        var out: [Int: TurnFact] = [:]
        for (i, t) in sorted.enumerated() {
            out[t.seq] = TurnFact(number: i + 1, files: t.files, added: TurnWeight.added(sorted, at: i), shared: folder && t.shared)
        }
        return out
    }
}

/// Unified or split.
public enum DiffLayout: String, Codable, Hashable, Sendable {
    case unified, split
}

/// The Diff window's file list: the changed files, or the whole tree.
public enum DiffListMode: String, Hashable, Sendable {
    case changed, all
}

/// One line of a hunk.
nonisolated public struct DiffLine: Hashable, Sendable {
    public enum Kind: Hashable, Sendable { case context, add, del, note }
    public let kind: Kind
    /// Line numbers in the old and the new file.
    public let old: Int?
    public let new: Int?
    public let text: String

    /// What identifies a line across a reload: its kind and numbers.
    public struct Key: Hashable, Sendable {
        let kind: Kind
        let old: Int?
        let new: Int?
    }

    public var key: Key { Key(kind: kind, old: old, new: new) }

    /// The number a person reads: the new side's, a removed line's old one.
    public var number: Int? { new ?? old }

    public var sign: String {
        switch kind {
        case .add: "+"
        case .del: "−"
        case .context, .note: " "
        }
    }

    /// The range a set of lines reads as: “19–20”, or “19” for one line.
    /// The new side's numbers when there are any: that is the file now;
    /// a removed line's old ones else.
    public static func rangeLabel(_ lines: [DiffLine]) -> String {
        let new = lines.compactMap(\.new)
        let numbers = new.isEmpty ? lines.compactMap(\.old) : new
        guard let lo = numbers.min(), let hi = numbers.max() else { return "" }
        return lo == hi ? "\(lo)" : "\(lo)–\(hi)"
    }

    /// A line's leading whitespace, tabs as four spaces (SF Mono: the
    /// spaces' width is the indent), and the rest. A line of only
    /// whitespace keeps it as text: nothing wraps there.
    public static func hanging(_ s: String) -> (indent: String, code: String) {
        let lead = s.prefix { $0 == " " || $0 == "\t" }
        guard !lead.isEmpty, lead.count < s.count else { return ("", s) }
        // A very deep indent would leave the code too little room to wrap
        // in: it then wraps from the column's edge.
        let indent = lead.replacingOccurrences(of: "\t", with: "    ")
        guard indent.count <= 40 else { return ("", s) }
        return (indent, String(s.dropFirst(lead.count)))
    }
}

/// A turn that wrote a hunk: the seq that ended it in its session.
nonisolated public struct HunkTurnRef: Hashable, Sendable {
    public let seq: Int
    public let session: String

    public init(seq: Int, session: String) {
        self.seq = seq
        self.session = session
    }
}

/// A hunk: its header and lines; `start` is the index of its first line in
/// the file's flat line list.
nonisolated public struct DiffHunk: Hashable, Sendable {
    public let header: String
    public let oldStart: Int
    public let newStart: Int
    public let lines: [DiffLine]
    public var start = 0
    /// The turns that wrote its added lines (by the seq that ended each;
    /// empty: not from a session, or no provenance asked). Seqs count per
    /// session: `turnRefs` names each turn's session.
    public var turns: [Int] = []
    /// The same turns with their session (`Hunk.turn_refs`); empty from a
    /// daemon that sends only the bare seqs.
    public var turnRefs: [HunkTurnRef] = []

    /// The seqs of the turns `session` wrote; every bare seq when the
    /// daemon sent no sessions or none is known.
    public func turns(in session: String?) -> [Int] {
        guard let session, !session.isEmpty, !turnRefs.isEmpty else { return turns }
        return turnRefs.filter { $0.session == session }.map(\.seq)
    }

    /// “@@ −18,7” and “+18,9 @@” for the two columns of a split view.
    public var oldHeader: String {
        let parts = header.split(separator: " ")
        return parts.count > 1 ? "@@ \(parts[1])" : header
    }

    public var newHeader: String {
        let parts = header.split(separator: " ")
        return parts.count > 2 ? "\(parts[2]) @@" : ""
    }
}

/// A file of a repo's diff: its numbers from numstat and its hunks from the
/// patch (none for a binary file or one past the patch's cap).
nonisolated public struct DiffFile: Identifiable, Equatable, Sendable {
    /// The repo's path, NUL, the file's path.
    public var id: String { repoPath + "\u{0}" + path }
    public let repo: String
    public let repoPath: String
    public let path: String
    public var stat = FileStat()
    public var hunks: [DiffHunk] = [] {
        didSet { lines = hunks.flatMap(\.lines) }
    }
    /// Every line of every hunk, in order (selection and comments count in it).
    public private(set) var lines: [DiffLine] = []
    public var copyFile = false
    public var untracked = false
    /// The patch was cut off (`RepoDiff.truncated`) in or before this file.
    public var partial = false

    /// The file's +/− as shown. The daemon counts every changed line (its
    /// numstat has no -w); with Hide Whitespace on, the patch it sent was
    /// diffed with -w, so its hunks hold the lines that still differ and
    /// the counts are those. A cut-off patch and a binary file cannot be
    /// counted from their hunks and keep the daemon's numbers.
    public func shownStat(ignoringWhitespace: Bool) -> FileStat {
        guard ignoringWhitespace, !stat.binary, !partial else { return stat }
        var s = stat
        s.added = lines.filter { $0.kind == .add }.count
        s.deleted = lines.filter { $0.kind == .del }.count
        return s
    }

    /// The repo's short name, as the file list's head says it.
    public var repoName: String { repoShortName(repo, path: repoPath) }

    /// git's letter, as the file tree shows it: U for an untracked file,
    /// “copy” for a copy_files file.
    public var letter: String {
        if copyFile { return "copy" }
        if untracked { return "U" }
        return stat.status.isEmpty ? "M" : String(stat.status.prefix(1))
    }
}

/// A repo's short name: the last part of its id, else of its path.
nonisolated public func repoShortName(_ id: String, path: String = "") -> String {
    if let last = id.split(separator: "/").last, !last.isEmpty { return String(last) }
    return (path as NSString).lastPathComponent
}

/// The project id of a workspace ref (“project/name”): the part before
/// the first “/”; the whole ref without one, “” for an empty ref.
nonisolated public func projectID(ofRef ref: String) -> String {
    String(ref.split(separator: "/").first ?? "")
}

/// Reads a unified patch (`git diff`, one or more files) into files with
/// hunks. Off the main actor: a large patch is parsed in the background.
nonisolated public enum PatchParser {
    /// Lines split at LF only (a CRLF file keeps one line per line), the
    /// CR of a CRLF ending dropped.
    public static func lines(_ s: String) -> [String] {
        s.utf8.split(separator: 10, omittingEmptySubsequences: false).map { raw in
            let bytes = raw.last == 13 ? raw.dropLast() : raw[...]
            return String(decoding: bytes, as: UTF8.self)
        }
    }

    /// git's C quoting of a path (“"b/caf\303\251.txt"”), undone; a path
    /// without quotes as it is.
    public static func unquote(_ s: Substring) -> String {
        guard s.count >= 2, s.first == "\"", s.last == "\"" else { return String(s) }
        var bytes: [UInt8] = []
        var it = Array(s.dropFirst().dropLast().utf8)[...]
        while let b = it.popFirst() {
            guard b == UInt8(ascii: "\\"), let e = it.popFirst() else { bytes.append(b); continue }
            switch e {
            case UInt8(ascii: "n"): bytes.append(10)
            case UInt8(ascii: "t"): bytes.append(9)
            case UInt8(ascii: "r"): bytes.append(13)
            case UInt8(ascii: "a"): bytes.append(7)
            case UInt8(ascii: "b"): bytes.append(8)
            case UInt8(ascii: "f"): bytes.append(12)
            case UInt8(ascii: "v"): bytes.append(11)
            case UInt8(ascii: "0")...UInt8(ascii: "7"):
                var v = Int(e - UInt8(ascii: "0"))
                for _ in 0..<2 {
                    guard let d = it.first, (UInt8(ascii: "0")...UInt8(ascii: "7")).contains(d) else { break }
                    v = v * 8 + Int(d - UInt8(ascii: "0"))
                    it.removeFirst()
                }
                bytes.append(UInt8(truncatingIfNeeded: v))
            default: bytes.append(e)
            }
        }
        return String(decoding: bytes, as: UTF8.self)
    }

    /// A path of a `---`/`+++` line: git ends a path with spaces with a
    /// TAB; quoted paths unquoted; `a/`/`b/` dropped. Nil for /dev/null.
    public static func headerPath(_ rest: Substring) -> String? {
        var p = rest
        if let tab = p.firstIndex(of: "\t") { p = p[..<tab] }
        let path = unquote(p)
        if path == "/dev/null" { return nil }
        return stripPrefix(path)
    }

    private static func stripPrefix(_ p: String) -> String {
        p.hasPrefix("a/") || p.hasPrefix("b/") ? String(p.dropFirst(2)) : p
    }

    /// The new path of “diff --git a/x b/y”, quoted or not, with or without
    /// prefixes; nil when it cannot be told apart (spaces, a rename).
    public static func gitHeaderPath(_ rest: Substring) -> String? {
        if rest.first == "\"" {
            // "a/x" then the second, quoted or not.
            var i = rest.index(after: rest.startIndex)
            var escaped = false
            while i < rest.endIndex {
                let c = rest[i]
                if escaped { escaped = false } else if c == "\\" { escaped = true } else if c == "\"" { break }
                i = rest.index(after: i)
            }
            guard i < rest.endIndex else { return nil }
            let second = rest[rest.index(after: i)...].drop { $0 == " " }
            return stripPrefix(unquote(second))
        }
        if rest.hasSuffix("\""), let q = rest.range(of: " \"", options: .backwards) {
            return stripPrefix(unquote(rest[rest.index(after: q.lowerBound)...]))
        }
        // Unquoted: the same path twice (no rename), with or without a/ b/.
        let s = String(rest)
        if s.hasPrefix("a/"), let r = s.range(of: " b/", options: .backwards) {
            let a = String(s[s.index(s.startIndex, offsetBy: 2)..<r.lowerBound]), b = String(s[r.upperBound...])
            if a == b { return b }
            if !a.contains(" "), !b.contains(" ") { return b }
            return nil
        }
        let half = (s.count - 1) / 2
        if s.count % 2 == 1, s.count > 1 {
            let a = s.prefix(half), b = s.suffix(half)
            if a == b, s[s.index(s.startIndex, offsetBy: half)] == " " { return String(b) }
        }
        return nil
    }

    /// The hunks of each file of `patch`, by the file's path (the new one;
    /// a deleted file's old one).
    public static func parse(_ patch: String) -> [String: [DiffHunk]] {
        var out: [String: [DiffHunk]] = [:]
        var gitPath: String?, minus: String?, plus: String?
        var hunks: [DiffHunk] = []
        var header = ""
        var oldStart = 0, newStart = 0, oldN = 0, newN = 0
        var lines: [DiffLine] = []
        var inHunk = false

        func closeHunk() {
            if inHunk { hunks.append(DiffHunk(header: header, oldStart: oldStart, newStart: newStart, lines: lines)) }
            inHunk = false
            lines = []
        }
        func closeFile() {
            closeHunk()
            if let path = gitPath ?? plus ?? minus, !path.isEmpty { out[path, default: []] += hunks }
            hunks = []
            gitPath = nil
            minus = nil
            plus = nil
        }

        for line in Self.lines(patch) {
            if line.hasPrefix("diff --git ") {
                closeFile()
                gitPath = gitHeaderPath(line.dropFirst("diff --git ".count))
                continue
            }
            let body = inHunk && (line.hasPrefix(" ") || line.hasPrefix("+") || line.hasPrefix("-") || line.hasPrefix("\\"))
            if !body {
                if line.hasPrefix("+++ ") { plus = headerPath(line.dropFirst(4)); closeHunk(); continue }
                if line.hasPrefix("--- ") { minus = headerPath(line.dropFirst(4)); closeHunk(); continue }
                if line.hasPrefix("@@") {
                    closeHunk()
                    header = line
                    (oldStart, newStart) = starts(line)
                    oldN = oldStart
                    newN = newStart
                    inHunk = true
                    continue
                }
                // index, mode, rename, similarity, Binary files …
                closeHunk()
                continue
            }
            switch line.first {
            case "+":
                lines.append(DiffLine(kind: .add, old: nil, new: newN, text: String(line.dropFirst())))
                newN += 1
            case "-":
                lines.append(DiffLine(kind: .del, old: oldN, new: nil, text: String(line.dropFirst())))
                oldN += 1
            case "\\":
                lines.append(DiffLine(kind: .note, old: nil, new: nil, text: String(line.dropFirst(2))))
            default:
                lines.append(DiffLine(kind: .context, old: oldN, new: newN, text: String(line.dropFirst())))
                oldN += 1
                newN += 1
            }
        }
        closeFile()
        return out
    }

    /// The old and new start lines of “@@ -18,7 +18,9 @@ …”.
    public static func starts(_ header: String) -> (Int, Int) {
        let parts = header.split(separator: " ")
        func first(_ s: Substring) -> Int { Int(s.dropFirst().split(separator: ",").first ?? "") ?? 0 }
        guard parts.count > 2 else { return (0, 0) }
        return (first(parts[1]), first(parts[2]))
    }

    /// The files of a workspace's diff, in numstat's order, each with its
    /// hunks; `copy_files`, untracked and cut-off files marked.
    public static func files(_ diffs: [RepoDiff]) -> [DiffFile] {
        var out: [DiffFile] = []
        for d in diffs {
            let hunks = parse(d.patch)
            // Which turns wrote each hunk (provenance), by path and starts.
            var turnsOf: [String: [Int]] = [:]
            var refsOf: [String: [HunkTurnRef]] = [:]
            // 0 stands for “not from a session” (a person, or before it).
            for h in d.hunks where h.turns.contains(where: { $0 > 0 }) || !h.turnRefs.isEmpty {
                let key = "\(h.path)\u{0}\(h.oldStart)\u{0}\(h.newStart)"
                turnsOf[key] = h.turns.filter { $0 > 0 }
                refsOf[key] = h.turnRefs.filter { $0.seq > 0 }.map { HunkTurnRef(seq: $0.seq, session: $0.session) }
            }
            let copied = Set(d.copyFiles)
            let untracked = Set(d.untracked)
            var repoFiles: [DiffFile] = []
            for f in d.numstat {
                var file = DiffFile(repo: d.repo, repoPath: d.path, path: f.path, stat: f,
                                    copyFile: copied.contains(f.path), untracked: untracked.contains(f.path))
                var start = 0
                file.hunks = (hunks[f.path] ?? (f.oldPath.isEmpty ? nil : hunks[f.oldPath]) ?? []).map { h in
                    var h = h
                    h.turns = turnsOf["\(f.path)\u{0}\(h.oldStart)\u{0}\(h.newStart)"] ?? []
                    h.turnRefs = refsOf["\(f.path)\u{0}\(h.oldStart)\u{0}\(h.newStart)"] ?? []
                    h.start = start
                    start += h.lines.count
                    return h
                }
                repoFiles.append(file)
            }
            if d.truncated {
                // The cap cuts the last file that has hunks; the ones after
                // it have none.
                let last = repoFiles.lastIndex { !$0.hunks.isEmpty }
                for i in repoFiles.indices where i == last || (repoFiles[i].hunks.isEmpty && !repoFiles[i].stat.binary) {
                    repoFiles[i].partial = true
                }
            }
            out += repoFiles
        }
        return out
    }
}

/// A row of the split view: the old line on the left, the new on the
/// right; a change pairs removed with added lines, the longer side gets
/// blanks.
nonisolated public struct SplitRow: Hashable, Sendable {
    /// Indices into the file's flat line list.
    public var left: Int?
    public var right: Int?

    public static func rows(_ hunk: DiffHunk) -> [SplitRow] {
        var out: [SplitRow] = []
        var dels: [Int] = [], adds: [Int] = []
        func flush() {
            for i in 0..<max(dels.count, adds.count) {
                out.append(SplitRow(left: i < dels.count ? dels[i] : nil, right: i < adds.count ? adds[i] : nil))
            }
            dels = []
            adds = []
        }
        for (i, line) in hunk.lines.enumerated() {
            let index = hunk.start + i
            switch line.kind {
            case .del: if !adds.isEmpty { flush() }; dels.append(index)
            case .add: adds.append(index)
            case .context: flush(); out.append(SplitRow(left: index, right: index))
            case .note: flush()
            }
        }
        flush()
        return out
    }
}

/// The words that changed inside a removed line and the added line it is
/// paired with (word marks): a token LCS over the pairs `SplitRow`
/// builds, so unified and split mark the same words.
nonisolated public enum WordDiff {
    /// Above this many UTF-8 bytes on either side a pair gets no marks.
    public static let maxBytes = 600
    /// The LCS table's cap (tokens × tokens, after the common head and
    /// tail are taken off): past it a pair gets no marks.
    public static let maxCells = 40_000

    /// The marks of a hunk's paired lines by line, as Character offsets
    /// into `DiffLine.text` (the line without its sign). Unpaired lines,
    /// and pairs `ranges` gives up on, have no entry; nor has a side
    /// with nothing changed.
    public static func marks(_ hunk: DiffHunk) -> [DiffLine.Key: [Range<Int>]] {
        var out: [DiffLine.Key: [Range<Int>]] = [:]
        let lines = hunk.lines
        for row in SplitRow.rows(hunk) {
            guard let l = row.left, let r = row.right, l != r else { continue }
            let li = l - hunk.start, ri = r - hunk.start
            guard lines.indices.contains(li), lines.indices.contains(ri),
                  lines[li].kind == .del, lines[ri].kind == .add,
                  let m = ranges(old: lines[li].text, new: lines[ri].text) else { continue }
            if !m.old.isEmpty { out[lines[li].key] = m.old }
            if !m.new.isEmpty { out[lines[ri].key] = m.new }
        }
        return out
    }

    /// The changed stretches of `old` and `new`, as Character offsets. Nil
    /// when either is longer than `maxBytes`, when fewer than half of the
    /// longer line's tokens are shared, when the table would pass
    /// `maxCells`, or when nothing changed. One side may be empty (words
    /// only added, or only removed).
    public static func ranges(old: String, new: String) -> (old: [Range<Int>], new: [Range<Int>])? {
        guard old.utf8.count <= maxBytes, new.utf8.count <= maxBytes, old != new else { return nil }
        let a = tokens(old), b = tokens(new)
        // The common head and tail are part of some longest common
        // subsequence: only the middle needs the table.
        var head = 0
        while head < a.count, head < b.count, a[head].text == b[head].text { head += 1 }
        var tail = 0
        while tail < a.count - head, tail < b.count - head,
              a[a.count - 1 - tail].text == b[b.count - 1 - tail].text { tail += 1 }
        let am = a[head..<(a.count - tail)].map(\.text), bm = b[head..<(b.count - tail)].map(\.text)
        guard am.count * bm.count <= maxCells else { return nil }
        let (keptA, keptB) = common(am, bm)
        let shared = head + tail + keptA.filter { $0 }.count
        guard shared * 2 >= max(a.count, b.count) else { return nil }
        let same = { (n: Int) in Array(repeating: false, count: n) }
        let ra = merge(a, same(head) + keptA.map(!) + same(tail))
        let rb = merge(b, same(head) + keptB.map(!) + same(tail))
        guard !ra.isEmpty || !rb.isEmpty else { return nil }
        return (ra, rb)
    }

    /// A token: a run of letters, digits and underscores, a run of
    /// whitespace, or one other character; `start..<end` in Characters.
    struct Token {
        let text: String
        let start: Int
        let end: Int
    }

    static func tokens(_ s: String) -> [Token] {
        enum Class { case word, space, other }
        func cls(_ c: Character) -> Class {
            if c.isLetter || c.isNumber || c == "_" { return .word }
            if c.isWhitespace { return .space }
            return .other
        }
        var out: [Token] = []
        var cur = "", curClass = Class.other, start = 0, offset = 0
        for c in s {
            let k = cls(c)
            if cur.isEmpty || k != curClass || k == .other {
                if !cur.isEmpty { out.append(Token(text: cur, start: start, end: offset)) }
                cur = ""
                start = offset
                curClass = k
            }
            cur.append(c)
            offset += 1
        }
        if !cur.isEmpty { out.append(Token(text: cur, start: start, end: offset)) }
        return out
    }

    /// Which tokens of `a` and of `b` a longest common subsequence keeps.
    static func common(_ a: [String], _ b: [String]) -> ([Bool], [Bool]) {
        let n = a.count, m = b.count
        var keptA = Array(repeating: false, count: n), keptB = Array(repeating: false, count: m)
        guard n > 0, m > 0 else { return (keptA, keptB) }
        // dp[i * w + j]: the LCS length of a[i...] and b[j...].
        let w = m + 1
        var dp = Array(repeating: 0, count: (n + 1) * w)
        for i in stride(from: n - 1, through: 0, by: -1) {
            for j in stride(from: m - 1, through: 0, by: -1) {
                dp[i * w + j] = a[i] == b[j] ? dp[(i + 1) * w + j + 1] + 1 : max(dp[(i + 1) * w + j], dp[i * w + j + 1])
            }
        }
        var i = 0, j = 0
        while i < n, j < m {
            if a[i] == b[j] {
                keptA[i] = true
                keptB[j] = true
                i += 1
                j += 1
            } else if dp[(i + 1) * w + j] >= dp[i * w + j + 1] {
                i += 1
            } else {
                j += 1
            }
        }
        return (keptA, keptB)
    }

    /// One range per stretch of changed tokens; a whitespace token between
    /// two changed ones joins them, so “a + b” is one mark, not three.
    static func merge(_ tokens: [Token], _ changed: [Bool]) -> [Range<Int>] {
        var out: [Range<Int>] = []
        var i = 0
        while i < tokens.count {
            guard changed[i] else { i += 1; continue }
            let start = tokens[i].start
            var end = tokens[i].end
            i += 1
            while i < tokens.count {
                if changed[i] {
                    end = tokens[i].end
                    i += 1
                } else if i + 1 < tokens.count, changed[i + 1], tokens[i].text.allSatisfy(\.isWhitespace) {
                    end = tokens[i + 1].end
                    i += 2
                } else {
                    break
                }
            }
            out.append(start..<end)
        }
        return out
    }
}

/// The Diff window's view options, app-wide and remembered (`@AppStorage`
/// keeps the whole as JSON through `rawValue`): the layout the person
/// chose, Wrap Lines (on by default) and Hide Whitespace (off). More
/// Context belongs to the file shown, not here (`ContextSteps`).
nonisolated public struct DiffPrefs: Codable, Hashable, Sendable, RawRepresentable {
    public var layout: DiffLayout = .unified
    public var wrap = true
    public var ignoreWhitespace = false

    /// The detail column's width under which Split falls back to Unified
    /// (the token `split-min-w`).
    public static let splitMinWidth = 900.0

    public init(layout: DiffLayout = .unified, wrap: Bool = true, ignoreWhitespace: Bool = false) {
        self.layout = layout
        self.wrap = wrap
        self.ignoreWhitespace = ignoreWhitespace
    }

    /// The layout shown at `width`: Split only from `splitMinWidth` on;
    /// below it Unified, while the choice stays Split.
    public static func effectiveLayout(_ preferred: DiffLayout, width: Double) -> DiffLayout {
        width < splitMinWidth ? .unified : preferred
    }

    public func effectiveLayout(width: Double) -> DiffLayout {
        Self.effectiveLayout(layout, width: width)
    }

    // Written out: a String RawRepresentable type would otherwise encode
    // through rawValue, which encodes itself (endless recursion). Missing
    // or unknown values keep their defaults, so an older store still reads.
    enum CodingKeys: String, CodingKey { case layout, wrap, ignoreWhitespace }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        layout = (try? c.decodeIfPresent(DiffLayout.self, forKey: .layout)) ?? .unified
        wrap = (try? c.decodeIfPresent(Bool.self, forKey: .wrap)) ?? true
        ignoreWhitespace = (try? c.decodeIfPresent(Bool.self, forKey: .ignoreWhitespace)) ?? false
    }

    public func encode(to encoder: any Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(layout, forKey: .layout)
        try c.encode(wrap, forKey: .wrap)
        try c.encode(ignoreWhitespace, forKey: .ignoreWhitespace)
    }

    public init?(rawValue: String) {
        guard let p = try? JSONDecoder().decode(DiffPrefs.self, from: Data(rawValue.utf8)) else { return nil }
        self = p
    }

    public var rawValue: String {
        let e = JSONEncoder()
        e.outputFormatting = .sortedKeys
        guard let data = try? e.encode(self) else { return "{}" }
        return String(decoding: data, as: UTF8.self)
    }
}

/// More Context's steps for the file shown: 3 → 23 → 63 → the whole file
/// (`maxContext`, the daemon's `workspace.MaxContext`). More Context at
/// the whole file stays there; there is no Less Context. Default Context,
/// another file or another scope go back to `default`: the caller applies
/// that reset.
nonisolated public enum ContextSteps {
    /// git's own context, where a file starts.
    public static let `default` = 3
    /// The whole file: the daemon caps `context` here.
    public static let maxContext = 10_000
    public static let steps = [3, 23, 63, maxContext]

    /// The step after `context`: the next larger one; the whole file at
    /// and past the last.
    public static func next(after context: Int) -> Int {
        steps.first { $0 > context } ?? maxContext
    }

    /// Whether `context` already shows the whole file (More Context has
    /// nothing to add).
    public static func isWhole(_ context: Int) -> Bool {
        context >= maxContext
    }
}
