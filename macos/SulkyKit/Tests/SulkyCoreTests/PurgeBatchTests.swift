import Foundation
import SulkyKit
import Testing

/// Purge N Histories over a selection of archived rows.
struct PurgeBatchTests {
    static let a = SelectableRow.workspace("shop/a")
    static let b = SelectableRow.workspace("shop/b")
    static let x = SelectableRow.archived("w-x")
    static let y = SelectableRow.archived("w-y")
    static let z = SelectableRow.archived("w-z")

    static func selection(_ rows: SelectableRow...) -> RowSelection {
        var s = RowSelection()
        s.select(rows)
        return s
    }

    static func archived(_ id: String, at: Int = 1000) -> Workspace {
        Workspace(id: id, name: id, archivedAt: at)
    }

    @Test func theSelectionSplitsIntoLiveRefsAndArchivedIds() {
        let s = Self.selection(Self.a, Self.x, Self.b, Self.y)
        #expect(s.workspaces == ["shop/a", "shop/b"])
        #expect(s.archivedIDs == ["w-x", "w-y"])
        #expect(s.kind == .mixed)
    }

    @Test func theKindTellsWhichEntriesAMenuOffers() {
        #expect(Self.selection(Self.a, Self.b).kind == .live)
        #expect(Self.selection(Self.x, Self.y).kind == .archived)
        #expect(Self.selection(Self.a, Self.y).kind == .mixed)
    }

    @Test func archivedRowsComeFromTheSelectionAndOfflineNothingPurges() {
        let s = Self.selection(Self.a, Self.x, Self.y)
        let known = ["w-x": Self.archived("w-x"), "w-y": Self.archived("w-y")]
        #expect(PurgeBatch.purgeable(s, archived: { known[$0] }, online: true).map(\.id) == ["w-x", "w-y"])
        #expect(PurgeBatch.purgeable(s, archived: { known[$0] }, online: false).isEmpty)
        #expect(PurgeBatch.purgeable(s, archived: { $0 == "w-x" ? known[$0] : nil }, online: true).map(\.id) == ["w-x"], "an id the client lost is skipped")
        #expect(PurgeBatch.purgeable(s, archived: { Workspace(id: $0, name: $0) }, online: true).isEmpty, "a live workspace is never purged")
    }

    @Test func theOutcomeSplitsPurgedAndFailedInPlanOrder() {
        let o = PurgeBatch.outcome(["w-x", "w-y", "w-z"], failed: ["w-y"])
        #expect(o == PurgeBatch.Outcome(purged: ["w-x", "w-z"], failed: ["w-y"]))
        #expect(PurgeBatch.outcome(["w-x"], failed: []).failed.isEmpty)
    }

    @Test func purgedRowsLeaveAndTheFailedOnesStaySelected() {
        var s = Self.selection(Self.x, Self.y, Self.z)
        #expect(s.settle(purged: ["w-x", "w-z"]) == Self.y, "one left is no selection: it opens as usual")
        #expect(s.isEmpty)

        var two = Self.selection(Self.x, Self.y, Self.z)
        #expect(two.settle(purged: ["w-z"]) == nil)
        #expect(two.rows == [Self.x, Self.y])
    }

    @Test func liveRowsStayInAMixedSelection() {
        var s = Self.selection(Self.a, Self.b, Self.x)
        #expect(s.settle(purged: ["w-x"]) == nil)
        #expect(s.rows == [Self.a, Self.b], "Purge never touches the live rows")

        var one = Self.selection(Self.a, Self.x)
        #expect(one.settle(purged: ["w-x"]) == Self.a)
        #expect(one.isEmpty)
    }

    @Test func purgingEverythingEndsTheSelection() {
        var s = Self.selection(Self.x, Self.y)
        #expect(s.settle(purged: ["w-x", "w-y"]) == nil)
        #expect(s.isEmpty)
    }
}
