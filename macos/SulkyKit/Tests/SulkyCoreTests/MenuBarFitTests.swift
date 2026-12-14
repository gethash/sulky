import CoreGraphics
import SulkyKit
import Testing

/// The menu bar menu's scrolling part (`MenuBarFit`): Quit stays on a
/// screen shorter than the menu.
struct MenuBarFitTests {
    @Test func theWholeShowsWhileItFits() {
        #expect(MenuBarFit.scrollHeight(content: 400, pinned: 200, padding: 24, screen: 900) == 400)
    }

    @Test func aTallMenuScrollsAbovePinnedFoot() {
        // Three accounts: 900 pt of content on a 700 pt screen.
        let h = MenuBarFit.scrollHeight(content: 900, pinned: 200, padding: 24, screen: 700)
        #expect(h == 700 - MenuBarFit.margin - 24 - 200)
        #expect(h + 200 + 24 + MenuBarFit.margin <= 700, "foot and Quit stay on the screen")
    }

    @Test func itNeverShrinksToNothing() {
        #expect(MenuBarFit.scrollHeight(content: 900, pinned: 200, padding: 24, screen: 300) == MenuBarFit.minimum)
    }
}
