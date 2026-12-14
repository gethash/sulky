import Foundation
import SulkyKit
import Testing

/// The Search lens's place in its hits: stepping across
/// files, folded files, wrapping, the place kept when the hits reload,
/// “hit n of m”, and a long line cut so its match shows.
struct GrepCursorTests {
    static func h(_ path: String, _ line: Int, _ column: Int = 1, repo: String = "web") -> GrepHit {
        GrepHit(repo: repo, path: path, line: line, column: column, text: "x")
    }

    /// tax.ts 12, 22 · total.ts 8, 10, 19 · money.ts 4, 11: 7 hits in 3 files.
    static let hits = [h("tax.ts", 12), h("tax.ts", 22), h("total.ts", 8), h("total.ts", 10), h("total.ts", 19), h("money.ts", 4), h("money.ts", 11)]

    @Test func hitsAreGroupedByFile() {
        // The daemon's order with a file that comes back later: the lens
        // lists it once, so the cursor walks the same order.
        let c = GrepCursor(hits: [Self.h("a", 1), Self.h("b", 1), Self.h("a", 5)])
        #expect(c.hits.map(\.path) == ["a", "a", "b"])
        #expect(c.groups.map(\.hits.count) == [2, 1])
        #expect(GrepCursor(hits: Self.hits, index: 9).index == nil, "out of range selects none")
    }

    @Test func stepsAcrossFilesAndStopsAtTheEnds() {
        var c = GrepCursor(hits: Self.hits)
        #expect(c.position == nil)
        #expect(c.step(1) && c.index == 0, "from nothing forward: the first hit")
        c.step(1)
        c.step(1)
        #expect(c.hit?.path == "total.ts" && c.hit?.line == 8, "into the next file")
        #expect(c.position! == (3, 7))
        c.select(6)
        #expect(!c.step(1) && c.index == 6, "↓ stops at the last hit")
        c.select(0)
        #expect(!c.step(-1) && c.index == 0, "↑ stops at the first")
        var d = GrepCursor(hits: Self.hits)
        d.step(-1)
        #expect(d.index == 6, "from nothing back: the last hit")
    }

    /// ⌃⌘G and ⌃⇧⌘G go round.
    @Test func wrapsForNextAndPreviousHit() {
        var c = GrepCursor(hits: Self.hits, index: 6)
        #expect(c.step(1, wrap: true) && c.index == 0)
        #expect(c.step(-1, wrap: true) && c.index == 6)
        var one = GrepCursor(hits: [Self.h("a", 1)], index: 0)
        #expect(!one.step(1, wrap: true) && one.index == 0, "one hit: nowhere to go")
        var none = GrepCursor()
        #expect(!none.step(1, wrap: true) && none.index == nil)
    }

    /// A folded file is one stop, its first hit standing for its row.
    @Test func foldedFilesAreOneStop() {
        let total = GrepCursor.file(Self.h("total.ts", 0))
        var c = GrepCursor(hits: Self.hits, index: 1)
        #expect(c.stops(folded: [total]) == [0, 1, 2, 5, 6])
        c.step(1, folded: [total])
        #expect(c.index == 2, "onto the folded file's row")
        c.step(1, folded: [total])
        #expect(c.hit?.path == "money.ts", "past it in one step")
        c.step(-1, folded: [total])
        #expect(c.index == 2, "back onto its row")
        // Folded while a later hit of it was selected: it counts as the row.
        var d = GrepCursor(hits: Self.hits, index: 4)
        d.step(1, folded: [total])
        #expect(d.index == 5)
        var e = GrepCursor(hits: Self.hits, index: 4)
        e.step(-1, folded: [total])
        #expect(e.index == 1)
    }

    @Test func reloadKeepsThePlace() {
        var c = GrepCursor(hits: Self.hits, index: 3) // total.ts:10
        // An option changed, a hit before it is gone: the same hit stays.
        c.reload(Array(Self.hits.dropFirst()))
        #expect(c.hit?.path == "total.ts" && c.hit?.line == 10 && c.index == 2)
        // Its line moved down: the next hit in its file.
        c.reload([Self.h("tax.ts", 12), Self.h("total.ts", 8), Self.h("total.ts", 14), Self.h("money.ts", 4)])
        #expect(c.hit?.path == "total.ts" && c.hit?.line == 14)
        // Nothing at or after it in its file: the file's last.
        c.reload([Self.h("total.ts", 2), Self.h("total.ts", 6), Self.h("money.ts", 4)])
        #expect(c.hit?.line == 6)
        // The file has no hits left: the hit now at its index.
        c.reload([Self.h("tax.ts", 12), Self.h("money.ts", 4), Self.h("money.ts", 11), Self.h("rates.ts", 1)])
        #expect(c.index == 1)
        c.reload([Self.h("tax.ts", 12)])
        #expect(c.index == 0, "clamped to the hits there are")
        c.reload([])
        #expect(c.index == nil && c.position == nil)
        // Other words: nothing selected.
        var d = GrepCursor(hits: Self.hits, index: 3)
        d.reload(Self.hits, keepPlace: false)
        #expect(d.index == nil && d.hits.count == 7)
        // Nothing selected stays so.
        var e = GrepCursor(hits: Self.hits)
        e.reload(Self.hits)
        #expect(e.index == nil)
    }

    /// The same line in another repo is another hit.
    @Test func reposAreKeptApart() {
        var c = GrepCursor(hits: [Self.h("a.ts", 1, repo: "web"), Self.h("a.ts", 1, repo: "api")], index: 1)
        #expect(c.groups.count == 2)
        c.reload([Self.h("a.ts", 1, repo: "api")])
        #expect(c.hit?.repo == "api")
    }

    /// git's reason alone; a pattern that does not compile is told apart
    /// from other failures; the words escaped to search for them as typed.
    @Test func failureSaysGitsReason() {
        let f = GrepFailure("git grep: exit status 128: fatal: Unmatched ( or \\(", query: "round(", regex: true)
        #expect(f.reason == "Unmatched ( or \\(" && f.pattern)
        let other = GrepFailure("git grep: exit status 128: fatal: not a git repository.", query: "round", regex: true)
        #expect(other.reason == "not a git repository" && !other.pattern, "a valid pattern, another failure")
        #expect(!GrepFailure("fatal: Unmatched ( or \\(", query: "round(", regex: false).pattern, "without .* it is no pattern")
        #expect(GrepFailure("daemon gone", query: "x", regex: false).reason == "daemon gone", "no “fatal: ”: the whole message")
        #expect(GrepFailure.escaped("round(") == "round\\(")
        #expect(GrepFailure.escaped("a.b*[c]|d\\") == "a\\.b\\*\\[c\\]\\|d\\\\")
    }

    /// The line without its indent; a match far in is pulled to the front
    /// behind “…” with a little context.
    @Test func excerptKeepsTheMatchVisible() {
        let m = GrepMatch(query: "round(")
        let short = m.excerpt("    return round(exact, 2)")
        #expect(short.text == "return round(exact, 2)")
        #expect(short.matches.map { String(short.text[$0]) } == ["round("])
        let long = "\tconst discount = cart.coupon?.amount ?? cart.default ?? round(cart.total * rate, 2)"
        let cut = m.excerpt(long)
        #expect(cut.text.hasPrefix("…") && cut.text.hasSuffix("round(cart.total * rate, 2)"))
        #expect(cut.text.distance(from: cut.text.startIndex, to: cut.matches[0].lowerBound) == 9, "“…” and eight characters before it")
        #expect(GrepMatch(query: "zzz").excerpt("  a b").text == "a b", "no match: only the indent goes")
    }

    /// The preview's underlines: the matches on the hit lines only, as
    /// ranges in the whole file; lines past the end are skipped.
    @Test func rangesOnHitLines() {
        let text = "import { round } from 'm'\n  const a = round(x, 2)\n  round(y) + round(z)\nround(last)"
        let ns = text as NSString
        let m = GrepMatch(query: "round(")
        #expect(m.ranges(in: text, lines: [2, 3]).map { ns.substring(with: $0) } == ["round(", "round(", "round("])
        #expect(m.ranges(in: text, lines: [3]).map(\.location) == [52, 63])
        #expect(m.ranges(in: text, lines: [4, 9, 0]).map { ns.substring(with: $0) } == ["round("], "the last line without a newline")
        #expect(m.ranges(in: text, lines: [1]).isEmpty, "a line without the words")
        #expect(GrepMatch(query: "a.*", regex: true).ranges(in: "xa\nab", lines: [1]).map(\.length) == [1], "never across a line's end")
    }
}
