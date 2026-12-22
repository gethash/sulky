import CoreGraphics
import Foundation

/// What every hover card shares (the commit card, board 609, and the
/// workspace card, board 206): when it opens and closes, the arrow, and where
/// it stands beside its row. Pure: the app owns the panel.
public enum HoverCardLayout {
    /// How long the pointer rests on a row before the card opens.
    public static let delay: Duration = .milliseconds(500)
    /// How long the card stays while the pointer crosses from the row to
    /// the card or back.
    public static let grace: Duration = .milliseconds(250)
    /// How far the arrow reaches out of the card's edge.
    public static let tip: CGFloat = 6
    /// The node's distance below the card's top when nothing pushes it.
    public static let nodeFromTop: CGFloat = 28

    /// The side of its row a card stands on; its arrow sits on the edge
    /// facing the row.
    public enum Side: Equatable, Sendable {
        /// Before the row (the files sidebar's cards): the arrow on the
        /// card's trailing edge.
        case leading
        /// After the row (the tree's cards): the arrow on the card's
        /// leading edge.
        case trailing
    }

    /// Where the card goes, in AppKit's screen coordinates (y grows up):
    /// `tip` away from `edge` (the row's leading edge for a card on the
    /// leading side, its trailing edge for one on the trailing side), its
    /// arrow on the node, `nodeFromTop` below the card's top, pushed up or
    /// down to stay 8 pt inside `bounds` (the window). `arrow` is the
    /// arrow's distance from the card's top, kept off the rounded corners.
    /// The frame is the card without its arrow.
    public static func place(card size: CGSize, edge x: CGFloat, side: Side, nodeY: CGFloat, in bounds: CGRect) -> (frame: CGRect, arrow: CGFloat) {
        let inset: CGFloat = 8
        var top = nodeY + nodeFromTop
        top = min(top, bounds.maxY - inset)
        top = max(top, bounds.minY + inset + size.height)
        let left = side == .leading ? x - tip - size.width : x + tip
        let frame = CGRect(x: left, y: top - size.height, width: size.width, height: size.height)
        let corner: CGFloat = 16
        let arrow = min(max(top - nodeY, corner), max(corner, size.height - corner))
        return (frame, arrow)
    }
}
