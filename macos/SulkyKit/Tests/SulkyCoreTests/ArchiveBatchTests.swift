import Foundation
import SulkyKit
import Testing

/// What the single Archive sheet and the Archive N sheet read from the
/// daemon's dry runs.
struct ArchiveBatchTests {
    static let waits = ArchiveCheck(ok: true, kind: "stop")
    static let midTurn = ArchiveCheck(ok: true, kind: "stop", midTurn: true)
    static let approval = ArchiveCheck(ok: false, kind: "session")
    static let clean = ArchiveCheck(repo: "shop/web", ok: true)
    static let dirty = ArchiveCheck(repo: "shop/web", ok: false, kind: "changes", reason: "uncommitted changes in shop/web")
    static let dirtyForced = ArchiveCheck(repo: "shop/web", ok: true, kind: "changes", reason: "uncommitted changes in shop/web")

    @Test func tones() {
        #expect(ArchiveTone.of(Self.waits) == .ok, "an agent that waits stops without a warning")
        #expect(ArchiveTone.of(Self.midTurn) == .warn, "mid-turn is yellow: the turn ends unfinished")
        #expect(ArchiveTone.of(Self.approval) == .refuse)
        #expect(ArchiveTone.of(ArchiveCheck(ok: false, kind: "stop")) == .refuse, "a stop the daemon would not do")
        #expect(ArchiveTone.of(Self.clean) == .ok)
        #expect(ArchiveTone.of(Self.dirty) == .refuse)
        #expect(ArchiveTone.of(Self.dirtyForced) == .warn)
        #expect(ArchiveTone.of(ArchiveCheck(repo: "shop/api", ok: true, kind: "branch_kept")) == .warn)
    }

    @Test func anEntryGoesWhenNothingRefuses() {
        #expect(ArchiveEntry(ref: "a", title: "A", checks: [Self.waits, Self.clean]).goes)
        #expect(ArchiveEntry(ref: "a", title: "A", checks: [Self.midTurn, Self.dirtyForced]).goes, "with Force")
        #expect(!ArchiveEntry(ref: "a", title: "A", checks: [Self.midTurn, Self.dirty]).goes)
        #expect(!ArchiveEntry(ref: "a", title: "A", checks: [Self.approval, Self.clean]).goes)
        #expect(!ArchiveEntry(ref: "a", title: "A").goes, "not checked yet")
        #expect(ArchiveEntry(ref: "shop/main", title: "main", checks: []).goes, "main has nothing to check")
    }

    @Test func theBlockerNamesTheAgentFirst() {
        let both = ArchiveEntry(ref: "a", title: "A", checks: [Self.dirty, Self.approval])
        #expect(both.blocker == Self.approval)
        #expect(ArchiveEntry(ref: "a", title: "A", checks: [Self.clean, Self.dirty]).blocker == Self.dirty)
        #expect(ArchiveEntry(ref: "a", title: "A", checks: [Self.waits, Self.clean]).blocker == nil)
    }

    private static let entries = [
        ArchiveEntry(ref: "shop/coupon-api", title: "Coupon endpoint", checks: [clean]),
        ArchiveEntry(ref: "shop/search-ui", title: "New facet panel", checks: [waits, clean]),
        ArchiveEntry(ref: "shop/cart-tax", title: "Tax on discounted items", checks: [midTurn, dirty]),
    ]

    @Test func theSheetCountsWhatGoes() {
        #expect(ArchiveBatch.going(Self.entries).map(\.title) == ["Coupon endpoint", "New facet panel"])
        #expect(ArchiveBatch.staying(Self.entries).map(\.title) == ["Tax on discounted items"])
        #expect(ArchiveBatch.checked(Self.entries))
        #expect(!ArchiveBatch.checked(Self.entries + [ArchiveEntry(ref: "x", title: "X")]))
    }

    @Test func forceNamesWhereItDiscards() {
        #expect(ArchiveBatch.forceTitles(Self.entries) == ["Tax on discounted items"])
        let forced = Self.entries.map { e in ArchiveEntry(ref: e.ref, title: e.title, checks: e.checks?.map { $0 == Self.dirty ? Self.dirtyForced : $0 }) }
        #expect(ArchiveBatch.forceTitles(forced) == ["Tax on discounted items"], "still named once Force is on")
        #expect(ArchiveBatch.going(forced).count == 3)
    }

    @Test func theOutcomeNamesWhatStayed() {
        let o = ArchiveBatch.outcome(Self.entries, failed: [])
        #expect(o.archived == ["shop/coupon-api", "shop/search-ui"] && o.stayed == ["shop/cart-tax"])
        let failed = ArchiveBatch.outcome(Self.entries, failed: ["shop/search-ui"])
        #expect(failed.archived == ["shop/coupon-api"] && failed.stayed == ["shop/search-ui", "shop/cart-tax"])
    }

    @Test func landedBranchesOnceEach() {
        #expect(ArchiveBatch.landedBranches([["sulky/a", "sulky/a"], [], ["sulky/b"], ["sulky/a"]]) == ["sulky/a", "sulky/b"])
    }
}
