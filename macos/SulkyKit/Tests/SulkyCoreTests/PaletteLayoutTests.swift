import Foundation
import SulkyKit
import Testing

/// The palette panel's rules: no lonely head, ⌘P's groups, the
/// searches ⇧⌘F keeps.
struct PaletteLayoutTests {
    /// A list that fits leaves every head where it is.
    @Test func gapsNeedNoSpaceWhenItFits() {
        #expect(PaletteLayout.gaps(rows: [5, 5], viewport: 400) == [0, 0])
    }

    /// A head whose first row would be cut off by the viewport's end
    /// starts below it; one that is whole stays; a head already below
    /// needs nothing.
    @Test func gapsPushALonelyHeadBelowTheEnd() {
        let h = PaletteLayout.headHeight
        let r = PaletteLayout.rowHeight
        // The first section ends at h + 2r; the second head fits, its row does not.
        let viewport = h + 2 * r + h + r - 1
        let g = PaletteLayout.gaps(rows: [2, 3], viewport: viewport)
        #expect(g[0] == 0)
        #expect(g[1] == viewport - (h + 2 * r), "the head starts at the viewport's end")
        // One point more and the first row is whole.
        #expect(PaletteLayout.gaps(rows: [2, 3], viewport: viewport + 1) == [0, 0])
        // The third head is already below the end: no space for it.
        #expect(PaletteLayout.gaps(rows: [2, 3, 1], viewport: viewport)[2] == 0)
        // An empty section has no head and takes no space.
        #expect(PaletteLayout.gaps(rows: [2, 0, 3], viewport: viewport) == [0, 0, g[1]])
    }

    @Test func quickOpenGroupsByWhy() {
        func f(_ name: String, _ why: String, dir: Bool = false) -> FileEntry { FileEntry(name: name, path: name, dir: dir, why: why) }
        let all = (1...7).map { f("c\($0)", "changed") } + [f("r1", "read"), f("x", ""), f("t1", "recent"), f("sub", "changed", dir: true)]
        let g = QuickOpenGroups.group(all)
        #expect(g.map(\.why) == ["changed", "read", "recent"])
        #expect(g[0].entries.map(\.name) == ["c1", "c2", "c3", "c4", "c5"], "five at most, a submodule is no file")
        #expect(QuickOpenGroups.group([f("x", "")]).isEmpty, "no reason, no group")
    }

    @Test func recentSearchesKeepEachOnce() {
        let a = RecentSearch(query: "round(", results: 4, files: 3)
        let b = RecentSearch(query: "TAX", changedOnly: true, results: 1, files: 1)
        var list = RecentSearches.remembering(a, in: [])
        list = RecentSearches.remembering(b, in: list)
        #expect(list.map(\.query) == ["TAX", "round("])
        // The same words with the same options move to the front with the new counts.
        list = RecentSearches.remembering(RecentSearch(query: "round(", results: 5, files: 3), in: list)
        #expect(list.map(\.query) == ["round(", "TAX"] && list[0].results == 5)
        // Other options are another search.
        list = RecentSearches.remembering(RecentSearch(query: "TAX", results: 9, files: 4), in: list)
        #expect(list.count == 3)
        var many: [RecentSearch] = []
        for i in 0..<20 { many = RecentSearches.remembering(RecentSearch(query: "q\(i)", results: 1, files: 1), in: many) }
        #expect(many.count == 8 && many[0].query == "q19")
    }

    /// ⌫ and the ×: the search goes, the
    /// selection stays on its search, or takes the next one's place.
    @Test func recentSearchesRemoveOne() {
        let list = ["a", "b", "c", "d"].map { RecentSearch(query: $0, results: 1, files: 1) }
        // The selected one: the next takes its place.
        var r = RecentSearches.removing(at: 1, from: list, selected: 1)
        #expect(r.list.map(\.query) == ["a", "c", "d"] && r.selected == 1)
        // One above the selection: the selection stays on its search.
        r = RecentSearches.removing(at: 0, from: list, selected: 2)
        #expect(r.list.map(\.query) == ["b", "c", "d"] && r.list[r.selected].query == "c")
        // One below: nothing moves.
        r = RecentSearches.removing(at: 3, from: list, selected: 1)
        #expect(r.list.map(\.query) == ["a", "b", "c"] && r.selected == 1)
        // The last, selected: the new last.
        r = RecentSearches.removing(at: 3, from: list, selected: 3)
        #expect(r.list.count == 3 && r.selected == 2)
        // The only one: an empty list, the selection at 0.
        r = RecentSearches.removing(at: 0, from: [list[0]], selected: 0)
        #expect(r.list.isEmpty && r.selected == 0)
        // Out of range: nothing changes.
        r = RecentSearches.removing(at: 9, from: list, selected: 2)
        #expect(r.list == list && r.selected == 2)
    }
}
