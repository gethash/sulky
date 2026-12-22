import CoreGraphics
import SulkyKit
import Testing

/// The logo's dots as the menu bar tile places them, and its cursor as a
/// meter of the 5-hour window.
struct DotMarkTests {
    /// One filled dot per full 20 %; nothing known draws the cursor solid.
    @Test func meterDots() {
        #expect(MeterDots.filled(share: nil) == nil)
        #expect(MeterDots.filled(share: .nan) == nil)
        #expect(MeterDots.filled(share: 0) == 0)
        #expect(MeterDots.filled(share: 0.19) == 0)
        #expect(MeterDots.filled(share: 0.2) == 1)
        #expect(MeterDots.filled(share: 0.62) == 3)
        #expect(MeterDots.filled(share: 0.6) == 3)
        #expect(MeterDots.filled(share: 0.99) == 4)
        #expect(MeterDots.filled(share: 1) == 5)
        #expect(MeterDots.filled(share: 1.4) == 5)
        #expect(MeterDots.filled(share: -0.1) == 0)
    }

    /// The centres board 109 draws: the s's first lit dot, its lowest
    /// row, and the cursor row in the second cell.
    @Test func menuBarTileCentres() {
        let g = DotGrid.menuBarTile
        func close(_ p: CGPoint, _ x: CGFloat, _ y: CGFloat) -> Bool { abs(p.x - x) < 0.005 && abs(p.y - y) < 0.005 }
        #expect(close(g.center(cell: 0, column: 1, row: 2), 23.3, 36.5))
        #expect(close(g.center(cell: 0, column: 4, row: 5), 37.7, 50.9))
        #expect(close(g.center(cell: 0, column: 0, row: 6), 18.5, 55.7))
        #expect(close(g.center(cell: 1, column: 0, row: 7), 45.38, 60.5))
        #expect(close(g.center(cell: 1, column: 4, row: 7), 64.58, 60.5))
    }
}
