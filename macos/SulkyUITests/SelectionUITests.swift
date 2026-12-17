import AppKit
import Foundation
import SulkyKit
import XCTest

/// Selecting the agent's words with the mouse (issue #15, hand test App:
/// chat): a drag runs across paragraphs and on into the next message, ⌘C
/// copies it as plain text; the context menu's Copy Message copies the
/// whole message; a click on a link still opens it and ⌘-click copies it.
/// The fake agent echoes the prompt (`echo: …`). A message row is one
/// accessibility element, so the tests point at its words by offsets from
/// the row's frame. Its leading edge is the 5 pt dot, 4 pt inside
/// StepTrail's 13 pt symbol column. The words follow the dot by 12 pt.
final class SelectionUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    private let indent: CGFloat = 17

    @MainActor
    private func message(_ t: UITestApp, _ start: String) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Agent: echo: \(start)")).firstMatch
    }

    /// The fixtures use one line per paragraph, 18 pt high with a gap.
    @MainActor
    private func at(_ row: XCUIElement, line n: Int, x: CGFloat) -> XCUICoordinate {
        row.coordinate(withNormalizedOffset: .zero)
            .withOffset(CGVector(dx: indent + x, dy: CGFloat(n) * 24 + 10))
    }

    /// Runs `body` with an empty system clipboard and puts back what was on it.
    @MainActor
    private func withClipboard(_ body: (NSPasteboard) async -> Void) async {
        let board = NSPasteboard.general
        let before = board.string(forType: .string)
        board.clearContents()
        await body(board)
        board.clearContents()
        if let before { board.setString(before, forType: .string) }
    }

    @MainActor
    func testDragAcrossParagraphsAndMessages() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "first para one\n\nsecond para two", title: "Alpha")
        try await t.say("web/a", "third words here", want: "third")
        await t.launchSelecting("web/a")
        let first = message(t, "first para one")
        let second = message(t, "third words here")
        XCTAssertTrue(first.waitForExistence(timeout: 10), "the first answer")
        XCTAssertTrue(second.waitForExistence(timeout: 10), "the second answer")
        guard first.exists, second.exists else { return }

        let beforeFirst = await t.settled(first)
        let beforeSecond = await t.settled(second)
        await withClipboard { board in
            // Only click(forDuration:thenDragTo:) sends mouse events in the Mac VM.
            // Within one message: from its first word to its second paragraph.
            at(first, line: 0, x: 1).click(forDuration: 0.2, thenDragTo: at(first, line: 1, x: 400))
            t.app.typeKey("c", modifierFlags: .command)
            let one = await t.holds(within: 3) { board.string(forType: .string)?.contains("second para two") == true }
            XCTAssertTrue(one, "a drag across paragraphs copies both: \(board.string(forType: .string) ?? "nothing")")
            XCTAssertEqual(board.string(forType: .string), "echo: first para one\nsecond para two")

            // Select backwards across the prompt between the two messages.
            board.clearContents()
            at(second, line: 0, x: 400).click(forDuration: 0.2, thenDragTo: at(first, line: 1, x: 1))
            t.app.typeKey("c", modifierFlags: .command)
            let two = await t.holds(within: 3) { board.string(forType: .string)?.contains("third words here") == true }
            XCTAssertTrue(two, "a drag into the next message copies into it: \(board.string(forType: .string) ?? "nothing")")
            XCTAssertEqual(board.string(forType: .string), "second para two\n\necho: third words here")
            // Both views have to draw the selection even though only one
            // of them handles the keyboard shortcut.
            XCTAssertGreaterThan(UITestApp.pixelsChanged(beforeFirst, first.screenshot()), 100)
            XCTAssertGreaterThan(UITestApp.pixelsChanged(beforeSecond, second.screenshot()), 100)
        }
    }

    @MainActor
    func testCopyMessageFromTheContextMenu() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "menu para one\n\n**menu para two**", title: "Alpha")
        await t.launchSelecting("web/a")
        let row = message(t, "menu para one")
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the answer")
        guard row.exists else { return }

        await withClipboard { board in
            at(row, line: 0, x: 20).rightClick()
            // The text view's menu does not show up in the accessibility
            // tree; Copy Message is its first item, so ↓ and ↩ pick it.
            t.app.typeKey(.downArrow, modifierFlags: [])
            t.app.typeKey(.return, modifierFlags: [])
            let copied = await t.holds(within: 3) { board.string(forType: .string) == "echo: menu para one\n\n**menu para two**" }
            XCTAssertTrue(copied, "the whole message as Markdown: \(board.string(forType: .string) ?? "nothing")")
        }
    }

    @MainActor
    func testCommandClickCopiesALink() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "[example link text](https://example.com/selection)", title: "Alpha")
        await t.launchSelecting("web/a")
        let row = message(t, "[example link text]")
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the answer")
        guard row.exists else { return }

        await withClipboard { board in
            // “echo: ” is about 40 pt; the link's words follow.
            let link = at(row, line: 0, x: 80)
            XCUIElement.perform(withKeyModifiers: .command) { link.click() }
            let copied = await t.holds(within: 3) { board.string(forType: .string) == "https://example.com/selection" }
            XCTAssertTrue(copied, "⌘-click copies the link: \(board.string(forType: .string) ?? "nothing")")
        }
    }
}
