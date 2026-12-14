import Foundation

/// One row of a drawn patch (`PatchLines` in the app): a hunk's head, a
/// unified line or a split row. Indices count in the file's flat line list
/// (`DiffHunk.start` + the line's place in its hunk), as selection and
/// comments do.
nonisolated public enum PatchRow: Hashable, Sendable {
    case head(hunk: Int)
    case line(hunk: Int, index: Int)
    case split(hunk: Int, row: SplitRow)
    /// The unchanged lines git left out before a hunk (More Context's
    /// gap row): above the first hunk, or between two.
    case gap(hunk: Int, lines: Int)
}

nonisolated public enum PatchRows {
    /// The rows of `hunks` in `layout`: each hunk's head, then its lines
    /// (unified) or its old/new pairs (split). With a `cap`, at most that
    /// many line rows; a hunk whose head would come after the cap is left
    /// out, head and all. With `gaps`, a hunk that follows unchanged lines
    /// git left out gets a gap row before its head (not counted by `cap`).
    public static func rows(_ hunks: [DiffHunk], layout: DiffLayout, cap: Int? = nil, gaps: Bool = false) -> [PatchRow] {
        var out: [PatchRow] = []
        var lines = 0
        func full() -> Bool { cap.map { lines >= $0 } ?? false }
        let left = gaps ? Self.gaps(hunks) : []
        for (n, h) in hunks.enumerated() {
            if full() { break }
            if gaps, left[n] > 0 { out.append(.gap(hunk: n, lines: left[n])) }
            out.append(.head(hunk: n))
            switch layout {
            case .unified:
                for i in h.lines.indices {
                    if full() { break }
                    out.append(.line(hunk: n, index: h.start + i))
                    lines += 1
                }
            case .split:
                for r in SplitRow.rows(h) {
                    if full() { break }
                    out.append(.split(hunk: n, row: r))
                    lines += 1
                }
            }
        }
        return out
    }

    /// How many line rows `hunks` make in `layout`, heads not counted: with
    /// a cap, the caller's “n more lines” is this minus the cap.
    public static func count(_ hunks: [DiffHunk], layout: DiffLayout) -> Int {
        switch layout {
        case .unified: hunks.reduce(0) { $0 + $1.lines.count }
        case .split: hunks.reduce(0) { $0 + SplitRow.rows($1).count }
        }
    }

    /// The unchanged lines before each hunk that the patch leaves out: above
    /// the first one, then between each and the one before, counted on the
    /// old side (`@@ -a,b`). Lines after the last hunk are unknown to the
    /// patch and not counted. A hunk with no old lines (`-5,0`) starts
    /// after line a.
    public static func gaps(_ hunks: [DiffHunk]) -> [Int] {
        var out: [Int] = []
        var last = 0
        for h in hunks {
            let count = h.lines.filter { $0.kind == .context || $0.kind == .del }.count
            // A new file (`-0,0`) has no old lines and nothing above it.
            let first = count == 0 ? h.oldStart + 1 : h.oldStart
            out.append(h.oldStart == 0 && count == 0 ? 0 : max(first - last - 1, 0))
            last = count == 0 ? h.oldStart : first + count - 1
        }
        return out
    }

    /// The widest line of `hunks` in columns, as a line that does not wrap
    /// draws it: the indent with tabs as four spaces, then the code; a
    /// very long line counts as far as it is shown (`maxShown`).
    public static func widestLine(_ hunks: [DiffHunk]) -> Int {
        var widest = 0
        for h in hunks {
            for l in h.lines where l.kind != .note {
                let shown = l.text.utf8.count > 600 ? String(l.text.prefix(maxShown)) : l.text
                let (indent, code) = DiffLine.hanging(shown)
                widest = max(widest, indent.count + code.count)
            }
        }
        return widest
    }

    /// The words a line's marks cover, in order, as VoiceOver reads them
    /// after the line (“changed: round(”); marks outside the text are
    /// cut to it, empty ones dropped.
    public static func markedWords(_ marks: [Range<Int>], text: String) -> [String] {
        let chars = Array(text)
        return marks.compactMap { r in
            let lo = max(r.lowerBound, 0), hi = min(r.upperBound, chars.count)
            guard lo < hi else { return nil }
            let w = String(chars[lo..<hi]).trimmingCharacters(in: .whitespaces)
            return w.isEmpty ? nil : w
        }
    }

    /// How much of a very long line (over 600 bytes, minified code) the
    /// patch shows.
    public static let maxShown = 2000

    /// Word marks (Character offsets into a line's whole text) moved onto
    /// the code part `DiffLine.hanging` leaves after the indent column:
    /// shifted by the indent's length, cut to the code, empty ones dropped.
    /// A mark inside the indent is not drawn; the line's tint still is.
    public static func codeMarks(_ marks: [Range<Int>], text: String) -> [Range<Int>] {
        guard !marks.isEmpty else { return [] }
        let code = DiffLine.hanging(text).code
        let lead = text.count - code.count
        let end = code.count
        return marks.compactMap { r in
            let lo = max(r.lowerBound - lead, 0), hi = min(r.upperBound - lead, end)
            return lo < hi ? lo..<hi : nil
        }
    }
}

nonisolated extension WordDiff {
    /// The word marks of a file's hunks by line (`marks(_:)` per hunk):
    /// computed once per file, off the main actor with the parse.
    public static func marks(_ hunks: [DiffHunk]) -> [DiffLine.Key: [Range<Int>]] {
        var out: [DiffLine.Key: [Range<Int>]] = [:]
        for h in hunks { out.merge(marks(h)) { a, _ in a } }
        return out
    }
}
