import CoreGraphics
import SulkyKit
import Testing

/// The menu bar menu's scrolling part (`MenuBarFit`): Quit stays on a
/// screen shorter than the menu.
struct MenuBarFitTests {
    @Test(arguments: [
        // The whole shows while it fits.
        (400, 200, 24, 900, 400),
        // Three accounts: 900 pt of content on a 700 pt screen; the foot
        // and Quit stay on the screen.
        (900, 200, 24, 700, 700 - MenuBarFit.margin - 24 - 200),
        // It never shrinks to nothing.
        (900, 200, 24, 300, MenuBarFit.minimum),
    ])
    func theScrollingPartFitsTheScreen(content: CGFloat, pinned: CGFloat, padding: CGFloat, screen: CGFloat,
                                       height: CGFloat) {
        #expect(MenuBarFit.scrollHeight(content: content, pinned: pinned, padding: padding, screen: screen) == height)
    }
}
