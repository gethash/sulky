import Foundation

/// How fast the terminal drawer scrolls while a selection is dragged past its
/// top or bottom edge: the further the pointer is outside, the faster, so a
/// long scrollback can be selected without letting go.
public enum TerminalAutoScroll {
    /// Seconds between two ticks.
    public static let interval: TimeInterval = 0.05

    /// Lines to scroll per tick when the pointer is `distance` points outside
    /// the view's top or bottom edge and a row is `rowHeight` points tall:
    /// 1 line up to a row out, then 2, 4 and 8 (20 to 160 lines a second).
    /// Nothing while the pointer is inside.
    public static func lines(distance: Double, rowHeight: Double) -> Int {
        guard distance > 0 else { return 0 }
        let rowsOut = distance / max(rowHeight, 1)
        switch rowsOut {
        case ...1: return 1
        case ...3: return 2
        case ...6: return 4
        default: return 8
        }
    }
}
