import Foundation
import SulkyKit
import Testing

/// ⌘-click and ⇧-click over the sidebar's rows.
struct RowSelectionTests {
    static let a = SelectableRow.workspace("shop/a")
    static let b = SelectableRow.workspace("shop/b")
    static let c = SelectableRow.workspace("shop/c")
    static let main = SelectableRow.workspace("shop/main")
    static let old = SelectableRow.archived("w-old")
    static let blog = SelectableRow.workspace("blog/x")
    static let visible = [a, b, c, main, old, blog]

    @Test func aPlainClickOpensOneRowAndLeavesTheSelection() {
        var s = RowSelection()
        s.click(Self.a, visible: Self.visible, current: nil, command: true, shift: false)
        s.click(Self.b, visible: Self.visible, current: Self.a, command: true, shift: false)
        #expect(s.isMultiple)
        #expect(s.click(Self.c, visible: Self.visible, current: Self.a, command: false, shift: false) == .open(Self.c))
        #expect(s.isEmpty && !s.isMultiple)
    }

    @Test func commandClickStartsFromTheShownRowAndToggles() {
        var s = RowSelection()
        #expect(s.click(Self.c, visible: Self.visible, current: Self.a, command: true, shift: false) == .selected)
        #expect(s.rows == [Self.a, Self.c], "kept in the order on screen, the shown row included")
        #expect(s.click(Self.b, visible: Self.visible, current: Self.a, command: true, shift: false) == .selected)
        #expect(s.rows == [Self.a, Self.b, Self.c])
        #expect(s.click(Self.a, visible: Self.visible, current: Self.a, command: true, shift: false) == .selected)
        #expect(s.rows == [Self.b, Self.c])
    }

    @Test func shrinkingToOneRowOpensIt() {
        var s = RowSelection()
        s.click(Self.c, visible: Self.visible, current: Self.a, command: true, shift: false)
        #expect(s.click(Self.c, visible: Self.visible, current: Self.a, command: true, shift: false) == .open(Self.a))
        #expect(s.isEmpty)
    }

    @Test func commandClickWithNothingShownSelectsOneRow() {
        var s = RowSelection()
        #expect(s.click(Self.b, visible: Self.visible, current: nil, command: true, shift: false) == .open(Self.b))
        #expect(!s.isMultiple)
    }

    @Test func shiftClickTakesTheRangeFromTheAnchor() {
        var s = RowSelection()
        #expect(s.click(Self.c, visible: Self.visible, current: Self.a, command: false, shift: true) == .selected)
        #expect(s.rows == [Self.a, Self.b, Self.c])
        // A second ⇧-click ranges from the last click, not from the shown row.
        #expect(s.click(Self.old, visible: Self.visible, current: Self.a, command: false, shift: true) == .selected)
        #expect(s.rows == [Self.c, Self.main, Self.old])
        // Upwards works too.
        #expect(s.click(Self.main, visible: Self.visible, current: Self.a, command: false, shift: true) == .selected)
        #expect(s.rows == [Self.main, Self.old])
    }

    @Test func shiftCommandClickAddsTheRange() {
        var s = RowSelection()
        s.click(Self.a, visible: Self.visible, current: nil, command: true, shift: false)
        s.click(Self.blog, visible: Self.visible, current: Self.a, command: true, shift: false)
        // The range runs from the last click (blog) and joins what is selected.
        #expect(s.click(Self.c, visible: Self.visible, current: Self.a, command: true, shift: true) == .selected)
        #expect(s.rows == [Self.a, Self.c, Self.main, Self.old, Self.blog])
    }

    @Test func mainAndArchivedRowsSelectLikeOthers() {
        var s = RowSelection()
        s.click(Self.main, visible: Self.visible, current: Self.a, command: true, shift: false)
        s.click(Self.old, visible: Self.visible, current: Self.a, command: true, shift: false)
        #expect(s.rows == [Self.a, Self.main, Self.old])
        #expect(s.workspaces == ["shop/a", "shop/main"], "the archived row is no workspace to archive")
    }

    @Test func rowsThatLeaveDropOut() {
        var s = RowSelection()
        s.click(Self.c, visible: Self.visible, current: Self.a, command: true, shift: false)
        s.click(Self.b, visible: Self.visible, current: Self.a, command: true, shift: false)
        s.keep(only: [Self.a, Self.b, Self.main])
        #expect(s.rows == [Self.a, Self.b])
        s.keep(only: [Self.a])
        #expect(s.isEmpty, "one row left is no selection")
    }

    @Test func selectingWhatStayed() {
        var s = RowSelection()
        s.select([Self.b, Self.c])
        #expect(s.isMultiple && s.anchor == Self.c)
        s.select([Self.b])
        #expect(s.isEmpty)
    }
}
