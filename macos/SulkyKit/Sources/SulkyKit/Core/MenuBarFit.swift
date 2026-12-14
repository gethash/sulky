import CoreGraphics

/// How tall the menu bar menu's scrolling part may be (MenuBarContent):
/// with three accounts the menu outgrows a small screen and Quit, at its
/// end, would leave it. The foot (the ways into the app, the daemon line,
/// Quit) always shows; what is above it scrolls once the whole would not fit.
public enum MenuBarFit {
    /// Left free of the screen's usable height: the pop-up's gap to the
    /// menu bar and its shadow.
    public static let margin: CGFloat = 16

    /// The height of the scrolling part: `content` while the whole fits in
    /// `screen` (its usable height, the menu bar and the Dock left out),
    /// else what remains after the `pinned` foot and the menu's own
    /// `padding`; never below a few rows.
    public static func scrollHeight(content: CGFloat, pinned: CGFloat, padding: CGFloat, screen: CGFloat) -> CGFloat {
        let room = screen - margin - padding - pinned
        return max(minimum, min(content, room))
    }

    /// Two rows of the menu: it never shrinks to nothing.
    public static let minimum: CGFloat = 120
}
