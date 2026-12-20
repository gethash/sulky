import Foundation
import SulkyKit
import Testing

/// The speed of the drawer's scroll while a selection is dragged outside it.
struct TerminalAutoScrollTests {
    let row = 10.0

    @Test func insideScrollsNothing() {
        #expect(TerminalAutoScroll.lines(distance: 0, rowHeight: row) == 0)
        #expect(TerminalAutoScroll.lines(distance: -5, rowHeight: row) == 0)
    }

    @Test func speedGrowsInBucketsWithTheDistance() {
        #expect(TerminalAutoScroll.lines(distance: 0.1, rowHeight: row) == 1)
        #expect(TerminalAutoScroll.lines(distance: 10, rowHeight: row) == 1)
        #expect(TerminalAutoScroll.lines(distance: 10.1, rowHeight: row) == 2)
        #expect(TerminalAutoScroll.lines(distance: 30, rowHeight: row) == 2)
        #expect(TerminalAutoScroll.lines(distance: 30.1, rowHeight: row) == 4)
        #expect(TerminalAutoScroll.lines(distance: 60, rowHeight: row) == 4)
        #expect(TerminalAutoScroll.lines(distance: 60.1, rowHeight: row) == 8)
        #expect(TerminalAutoScroll.lines(distance: 5_000, rowHeight: row) == 8)
    }

    /// A view without rows yet must not divide by zero.
    @Test func zeroRowHeightDoesNotCrash() {
        #expect(TerminalAutoScroll.lines(distance: 1, rowHeight: 0) == 1)
        #expect(TerminalAutoScroll.lines(distance: 100, rowHeight: 0) == 8)
        #expect(TerminalAutoScroll.lines(distance: 100, rowHeight: -3) == 8)
    }
}
