import CoreGraphics
import Foundation

/// Where the dots of the logo's dot display land in one drawing. The logo
/// is two cells of 5 × 8 dots; which dots are lit comes from the app's
/// generated `DotMark`, the geometry from each drawing (the menu bar tile,
/// the activity display), so one source serves every size.
public struct DotGrid: Equatable, Sendable {
    /// The centre of the first cell's dot at column 0, row 0.
    public var origin: CGPoint
    /// Centre to centre, across and down.
    public var pitch: CGFloat
    /// From a cell's column 0 to the next cell's column 0.
    public var cellAdvance: CGFloat

    public init(origin: CGPoint, pitch: CGFloat, cellAdvance: CGFloat) {
        self.origin = origin
        self.pitch = pitch
        self.cellAdvance = cellAdvance
    }

    public func center(cell: Int, column: Int, row: Int) -> CGPoint {
        CGPoint(x: origin.x + CGFloat(cell) * cellAdvance + CGFloat(column) * pitch,
                y: origin.y + CGFloat(row) * pitch)
    }

    /// The menu bar tile in the mark's units (view box 11 28.5 61 40, board
    /// “The menu bar meter”): pitch 4.8, the cursor's cell 26.88 further on.
    public static let menuBarTile = DotGrid(origin: CGPoint(x: 18.5, y: 26.9), pitch: 4.8, cellAdvance: 26.88)

    /// The activity line's display in points (26.67 × 20, board “The
    /// activity block and its dot display”): eight rows in 20 pt, the
    /// second cell 5.6 pitches on.
    public static let activityDisplay = DotGrid(origin: CGPoint(x: 1.03, y: 1.03), pitch: 20 / 7.8, cellAdvance: 20 / 7.8 * 5.6)
    /// A dot's radius on the activity display.
    public static let activityDot: CGFloat = 1.03
    public static let activitySize = CGSize(width: 26.67, height: 20)

    /// The wordmark `sulky_` at `height` points (Wordmark.imageset, view box
    /// 328 × 78): six cells of 5 × 8 dots of 8 units, pitch 10, each cell
    /// 56 on. The launch mark draws it.
    public static func wordmark(height: CGFloat) -> DotGrid {
        let u = height / wordmarkUnits.height
        return DotGrid(origin: CGPoint(x: 4 * u, y: 4 * u), pitch: 10 * u, cellAdvance: 56 * u)
    }
    /// A wordmark dot's radius at `height` points.
    public static func wordmarkDot(height: CGFloat) -> CGFloat { 4 * height / wordmarkUnits.height }
    /// The wordmark's size at `height` points.
    public static func wordmarkSize(height: CGFloat) -> CGSize {
        CGSize(width: wordmarkUnits.width * height / wordmarkUnits.height, height: height)
    }
    /// The wordmark's view box.
    public static let wordmarkUnits = CGSize(width: 328, height: 78)
}

/// The menu bar tile's cursor as a meter of the 5-hour window: one of its
/// five dots per full 20 %, the rest drawn as rings.
public enum MeterDots {
    public static let count = 5

    /// Filled dots for `share` (0…1). nil when no share is known: the tile
    /// then draws the cursor solid, as the logo does.
    public static func filled(share: Double?) -> Int? {
        guard let share, share.isFinite else { return nil }
        // A share like 0.6 is 2.9999… after a round trip through percent;
        // the epsilon keeps a full step full.
        return min(count, max(0, Int((share * Double(count) + 1e-9).rounded(.down))))
    }
}
