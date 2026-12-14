import Foundation

/// Where the Search lens stands in its hits: the hits in the
/// order the lens lists them (grouped by file), and the selected one. ↑↓
/// in the list step over the hits of open files and land once on a folded
/// one; ⌃⌘G and ⌃⇧⌘G step over every hit and wrap. A reload (an option
/// changed, the files changed) keeps the place: the same hit, else the
/// next one in its file.
public struct GrepCursor: Equatable, Sendable {
    /// The hits, file by file in the order each file first came.
    public private(set) var hits: [GrepHit] = []
    /// The selected hit's index in `hits`; nil when none is.
    public private(set) var index: Int?

    public init(hits: [GrepHit] = [], index: Int? = nil) {
        self.hits = GrepGroup.groups(hits).flatMap(\.hits)
        self.index = index.flatMap { self.hits.indices.contains($0) ? $0 : nil }
    }

    /// The selected hit.
    public var hit: GrepHit? { index.map { hits[$0] } }

    /// The hits grouped by file, as the lens draws them.
    public var groups: [GrepGroup] { GrepGroup.groups(hits) }

    /// “hit 3 of 7”: the selected hit's place from 1, and the count.
    public var position: (number: Int, count: Int)? { index.map { ($0 + 1, hits.count) } }

    /// The group a hit belongs to (`GrepGroup.id`).
    public static func file(_ h: GrepHit) -> String { h.repo + "\u{0}" + h.path }

    /// Selects a hit; an index out of range selects none.
    public mutating func select(_ i: Int?) {
        index = i.flatMap { hits.indices.contains($0) ? $0 : nil }
    }

    /// New hits for the same search. With `keepPlace` the selection stays
    /// on the same hit (by file, line and column: the line's text may have
    /// changed), else on the first hit at or after its line in its file,
    /// else the file's last; a file that has no hits left gives the hit
    /// now at the old index. Without `keepPlace` (other words) nothing is
    /// selected.
    public mutating func reload(_ new: [GrepHit], keepPlace: Bool = true) {
        let old = hit
        let oldIndex = index
        hits = GrepGroup.groups(new).flatMap(\.hits)
        index = nil
        guard keepPlace, let old, let oldIndex, !hits.isEmpty else { return }
        let key = Self.file(old)
        if let i = hits.firstIndex(where: { Self.file($0) == key && $0.line == old.line && $0.column == old.column })
            ?? hits.firstIndex(where: { Self.file($0) == key && $0.line >= old.line })
            ?? hits.lastIndex(where: { Self.file($0) == key }) {
            index = i
        } else {
            index = min(oldIndex, hits.count - 1)
        }
    }

    /// The indices ↑↓ can land on: every hit of an open file, the first
    /// hit of a folded one (it stands for the file's row).
    public func stops(folded: Set<String> = []) -> [Int] {
        var out: [Int] = []
        var last = ""
        for (i, h) in hits.enumerated() {
            let key = Self.file(h)
            if !folded.contains(key) || key != last { out.append(i) }
            last = key
        }
        return out
    }

    /// Moves the selection `by` stops (negative: back). From no selection
    /// forward is the first stop, back the last. Without `wrap` it stops
    /// at the ends; returns whether the selection moved.
    @discardableResult
    public mutating func step(_ by: Int, folded: Set<String> = [], wrap: Bool = false) -> Bool {
        let stops = stops(folded: folded)
        guard !stops.isEmpty, by != 0 else { return false }
        guard let index else {
            self.index = by > 0 ? stops.first : stops.last
            return true
        }
        // Inside a folded file the selection stands on the file's row.
        let at = stops.lastIndex { $0 <= index } ?? 0
        var next = at + by
        if wrap {
            next = ((next % stops.count) + stops.count) % stops.count
        } else {
            next = min(max(next, 0), stops.count - 1)
        }
        guard stops[next] != index else { return false }
        self.index = stops[next]
        return true
    }
}

/// Why `workspace.grep` failed, as the Search lens says it.
/// The daemon passes git's whole stderr (“git grep: exit status 128:
/// fatal: Unmatched ( or \(”): the lens shows git's reason alone, and
/// for a regular expression that does not compile how to search for the
/// words as typed.
public struct GrepFailure: Equatable, Sendable {
    /// git's own words, after its last “fatal: ” (else the whole message),
    /// without a final period.
    public let reason: String
    /// .* is on and the pattern does not compile.
    public let pattern: Bool

    public init(_ message: String, query: String, regex: Bool) {
        var r = message
        if let at = message.range(of: "fatal: ", options: .backwards) { r = String(message[at.upperBound...]) }
        r = r.trimmingCharacters(in: .whitespacesAndNewlines)
        while r.hasSuffix(".") { r.removeLast() }
        reason = r
        guard regex else {
            pattern = false
            return
        }
        // git compiles POSIX extended expressions, the lens ICU's: either
        // failing, or git naming a regcomp error, is the pattern's fault.
        let words = ["unmatched", "invalid", "regex", "regular expression", "trailing backslash", "premature end", "repetition"]
        pattern = (try? NSRegularExpression(pattern: query)) == nil || words.contains { r.lowercased().contains($0) }
    }

    /// The words with every character an extended regular expression
    /// reads specially escaped: what to type to find them as they are.
    public static func escaped(_ query: String) -> String {
        let special: Set<Character> = ["\\", ".", "^", "$", "*", "+", "?", "(", ")", "[", "]", "{", "}", "|"]
        var out = ""
        for c in query {
            if special.contains(c) { out.append("\\") }
            out.append(c)
        }
        return out
    }
}

extension GrepMatch {
    /// A hit's line as the lens shows it: leading whitespace
    /// trimmed, and when the first match starts further in than `lead`
    /// characters, the start cut to “…” and `context` characters before
    /// it, so a line cut off at the row's end still shows its match.
    /// Returns the text and the matches' ranges in it.
    public func excerpt(_ line: String, lead: Int = 24, context: Int = 8) -> (text: String, matches: [Range<String.Index>]) {
        var text = String(line.drop { $0 == " " || $0 == "\t" })
        var found = ranges(in: text)
        if let first = found.first {
            let offset = text.distance(from: text.startIndex, to: first.lowerBound)
            if offset > lead {
                text = "…" + String(text[text.index(first.lowerBound, offsetBy: -context)...])
                found = ranges(in: text)
            }
        }
        return (text, found)
    }

    /// The matches on `lines` (counted from 1) of a whole file, as UTF-16
    /// ranges in it: the preview underlines a search's hits in the file it
    /// shows. Only the lines git grep named are searched again, so a
    /// pattern never runs across lines; a line past the end is skipped.
    public func ranges(in text: String, lines: [Int]) -> [NSRange] {
        guard !query.isEmpty, !lines.isEmpty else { return [] }
        let ns = text as NSString
        var starts = [0]
        for (i, u) in text.utf16.enumerated() where u == 10 { starts.append(i + 1) }
        var out: [NSRange] = []
        for l in Set(lines).sorted() where l >= 1 && l <= starts.count {
            let start = starts[l - 1]
            let end = l < starts.count ? starts[l] - 1 : ns.length
            guard end > start else { continue }
            let line = ns.substring(with: NSRange(location: start, length: end - start))
            for r in ranges(in: line) {
                let n = NSRange(r, in: line)
                out.append(NSRange(location: start + n.location, length: n.length))
            }
        }
        return out
    }
}
