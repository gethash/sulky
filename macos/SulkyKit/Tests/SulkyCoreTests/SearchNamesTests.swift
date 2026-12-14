import Foundation
import SulkyKit
import Testing

/// The Search lens's File names: which of ⌘P's files it lists, and ↑↓
/// through names and hits as one list.
struct SearchNamesTests {
    private func f(_ path: String, why: String = "", status: String = "", dir: Bool = false) -> FileEntry {
        FileEntry(name: (path as NSString).lastPathComponent, path: path, dir: dir, status: status, why: why)
    }

    /// Only names that hold the words, in ⌘P's order; a folder that
    /// matches is not enough, nor is a directory.
    @Test func namesKeepTheRankingAndMatchTheName() {
        let ranked = [f("src/cart/tax.ts", why: "changed", status: "M"), f("src/tax/total.ts", why: "read"), f("api/order/taxes.go", why: "read"),
                      f("src/tax", dir: true), f("docs/billing/Tax.md"), f("src/t/a/x.ts")]
        let names = SearchNames.matching(ranked, match: GrepMatch(query: "tax"), changedOnly: false)
        #expect(names.map(\.path) == ["src/cart/tax.ts", "api/order/taxes.go", "docs/billing/Tax.md"])
        // Match Case as for the hits.
        #expect(SearchNames.matching(ranked, match: GrepMatch(query: "Tax", matchCase: true), changedOnly: false).map(\.path) == ["docs/billing/Tax.md"])
        // Changed only narrows the names too: in the diff, by the daemon's
        // reason or git's letter (an ignored file's ! is none).
        let more = ranked + [f("web/taxi.ts", status: "?"), f("build/tax.o", status: "!")]
        #expect(SearchNames.matching(more, match: GrepMatch(query: "tax"), changedOnly: true).map(\.path) == ["src/cart/tax.ts", "web/taxi.ts"])
        // A regular expression and no words find no names.
        #expect(SearchNames.matching(ranked, match: GrepMatch(query: "tax", regex: true), changedOnly: false).isEmpty)
        #expect(SearchNames.matching(ranked, match: GrepMatch(), changedOnly: false).isEmpty)
    }

    /// Two names above three hits: ↓ from nothing is the first name, runs
    /// from the last name onto the first hit, stops at the end; ↑ back.
    @Test func stepRunsThroughBothSections() {
        let stops = [0, 1, 2]
        var at = SearchNames.step(1, name: nil, hit: nil, names: 2, stops: stops)
        #expect(at?.name == 0 && at?.hit == nil)
        at = SearchNames.step(1, name: 1, hit: nil, names: 2, stops: stops)
        #expect(at?.name == nil && at?.hit == 0, "the last name, then the first hit")
        at = SearchNames.step(-1, name: nil, hit: 0, names: 2, stops: stops)
        #expect(at?.name == 1 && at?.hit == nil, "the first hit, back to the last name")
        #expect(SearchNames.step(1, name: nil, hit: 2, names: 2, stops: stops) == nil, "stops at the end")
        #expect(SearchNames.step(-1, name: 0, hit: nil, names: 2, stops: stops) == nil, "stops at the start")
        // From nothing back: the last hit.
        at = SearchNames.step(-1, name: nil, hit: nil, names: 2, stops: stops)
        #expect(at?.hit == 2)
        // No names: the hits alone, as GrepCursor steps them.
        at = SearchNames.step(1, name: nil, hit: 0, names: 0, stops: stops)
        #expect(at?.hit == 1)
        // No hits: the names alone.
        at = SearchNames.step(1, name: 0, hit: nil, names: 2, stops: [])
        #expect(at?.name == 1)
        #expect(SearchNames.step(1, name: nil, hit: nil, names: 0, stops: []) == nil)
    }

    /// A folded file is one stop: a hit inside it stands on its row.
    @Test func stepOverAFoldedFile() {
        // Hits 0–2 in a folded file (stop 0), 3 and 4 open.
        let stops = [0, 3, 4]
        let at = SearchNames.step(1, name: nil, hit: 1, names: 1, stops: stops)
        #expect(at?.hit == 3)
        let back = SearchNames.step(-1, name: nil, hit: 2, names: 1, stops: stops)
        #expect(back?.name == 0)
    }
}
