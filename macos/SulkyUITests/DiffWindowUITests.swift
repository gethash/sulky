import Foundation
import SulkyKit
import XCTest

/// The Diff window (⌘D) and its keys from the register's Diff
/// window table: ⌃⌘1–4 pick the scope, ⌥⌘U and ⌥⌘S the layout, ⌘↓ ⌘↑
/// the file, ⌥⌘↑ ⌥⌘↓ the turn, ⌘W closes it; with the patch focused the
/// single keys 1–4 and ] [, ⌥↩ comments on a line, ⌘↩ sends the comments.
final class DiffWindowUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    /// web/a with two turns, each writing a file of its own.
    @MainActor
    private func launched() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:one.txt", title: "Alpha")
        try await t.say("web/a", "WRITE:two.txt", want: "wrote two.txt")
        await t.launchSelecting("web/a")
        return t
    }

    @MainActor
    private func diffWindow(_ t: UITestApp) -> XCUIElement {
        t.app.windows.matching(NSPredicate(format: "title ENDSWITH %@", "· Diff")).firstMatch
    }

    /// A segment of a segmented picker is on.
    @MainActor
    private func on(_ segment: XCUIElement) -> Bool {
        segment.isSelected || (segment.value as? Int) == 1 || (segment.value as? NSNumber)?.intValue == 1
    }

    /// The Diff window's file row of a path (its label starts with it).
    @MainActor
    private func file(_ window: XCUIElement, _ path: String) -> XCUIElement {
        window.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", path)).firstMatch
    }

    @MainActor
    func testOpensFromMenuAndShortcut() async throws {
        let t = try await launched()
        let window = diffWindow(t)
        t.clickMenu("Workspace", "Diff")
        XCTAssertTrue(window.waitForExistence(timeout: 10), "Workspace › Diff opens the Diff window")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(window.waitForNonExistence(timeout: 5), "⌘W closes it")
        t.app.typeKey("d", modifierFlags: .command)
        XCTAssertTrue(window.waitForExistence(timeout: 10), "⌘D opens it")
        // Again from the main window: the same window comes forward.
        t.app.windows.matching(NSPredicate(format: "identifier BEGINSWITH 'main'")).firstMatch.click()
        t.treeRow("web/a").click()
        t.app.typeKey("d", modifierFlags: .command)
        XCTAssertTrue(window.waitForExistence(timeout: 10))
        await t.until("one Diff window for the workspace") {
            t.app.windows.matching(NSPredicate(format: "title ENDSWITH %@", "· Diff")).count == 1
        }
    }

    @MainActor
    func testScopeLayoutFileAndTurnKeys() async throws {
        let t = try await launched()
        let window = diffWindow(t)
        t.app.typeKey("d", modifierFlags: .command)
        XCTAssertTrue(window.waitForExistence(timeout: 10), "⌘D opens the Diff window")

        // The scope: ⌃⌘1–4, then the single keys 1–4.
        let scopes = ["1": "Last turn", "2": "All turns", "3": "Branch", "4": "Uncommitted"]
        for key in ["4", "3", "2", "1"] {
            let segment = window.radioButtons[scopes[key]!].firstMatch
            XCTAssertTrue(segment.waitForExistence(timeout: 5), scopes[key]!)
            t.app.typeKey(key, modifierFlags: [.command, .control])
            await t.until("⌃⌘\(key) shows \(scopes[key]!)") { on(segment) }
        }

        // The layout: ⌥⌘S and ⌥⌘U.
        let split = window.radioButtons["Split"].firstMatch
        let unified = window.radioButtons["Unified"].firstMatch
        XCTAssertTrue(unified.waitForExistence(timeout: 5), "the layout capsule")
        t.app.typeKey("s", modifierFlags: [.command, .option])
        await t.until("⌥⌘S splits") { on(split) && !on(unified) }
        t.app.typeKey("u", modifierFlags: [.command, .option])
        await t.until("⌥⌘U unifies") { on(unified) && !on(split) }

        // The files of All turns: ⌘↓ ⌘↑, then ] and [.
        t.app.typeKey("2", modifierFlags: [.command, .control])
        let one = file(window, "one.txt")
        let two = file(window, "two.txt")
        XCTAssertTrue(one.waitForExistence(timeout: 10), "one.txt in All turns")
        XCTAssertTrue(two.waitForExistence(timeout: 10), "two.txt in All turns")
        one.click()
        await t.until("one.txt selected") { one.isSelected }
        t.app.typeKey(.downArrow, modifierFlags: .command)
        await t.until("⌘↓ selects two.txt") { two.isSelected && !one.isSelected }
        t.app.typeKey(.upArrow, modifierFlags: .command)
        await t.until("⌘↑ selects one.txt") { one.isSelected && !two.isSelected }

        // The turns of Last turn: the last one, ⌥⌘↑ the one before.
        t.app.typeKey("1", modifierFlags: [.command, .control])
        // A turn's label is “2 · WRITE:two.txt, 1 file, …”.
        let turn2 = window.buttons.matching(NSPredicate(format: "label CONTAINS %@", "· WRITE:two.txt")).firstMatch
        let turn1 = window.buttons.matching(NSPredicate(format: "label CONTAINS %@", "· WRITE:one.txt")).firstMatch
        XCTAssertTrue(turn2.waitForExistence(timeout: 10), "the second turn on the rail")
        await t.until("Last turn shows the second turn") { turn2.isSelected }
        XCTAssertTrue(two.waitForExistence(timeout: 5))
        t.app.typeKey(.upArrow, modifierFlags: [.command, .option])
        await t.until("⌥⌘↑ shows the first turn") { turn1.isSelected && !turn2.isSelected }
        XCTAssertTrue(one.waitForExistence(timeout: 5), "its file")
        t.app.typeKey(.downArrow, modifierFlags: [.command, .option])
        await t.until("⌥⌘↓ shows the second turn again") { turn2.isSelected }

        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(window.waitForNonExistence(timeout: 5), "⌘W closes it")
    }

    @MainActor
    func testPatchKeysAndComments() async throws {
        let t = try await launched()
        let window = diffWindow(t)
        t.app.typeKey("d", modifierFlags: .command)
        XCTAssertTrue(window.waitForExistence(timeout: 10), "⌘D opens the Diff window")
        t.app.typeKey("2", modifierFlags: [.command, .control])
        let one = file(window, "one.txt")
        let two = file(window, "two.txt")
        XCTAssertTrue(one.waitForExistence(timeout: 10), "one.txt in All turns")
        one.click()
        await t.until("one.txt selected") { one.isSelected }

        // A click on a line of the patch selects it and gives the patch the keys.
        let line = window.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "written 1")).firstMatch
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the patch's line")
        line.click()
        await t.until("the line selected") { line.isSelected }

        // Brackets are keys of the US layout: type them on it.
        try await t.withUSLayout(self) {
            t.app.typeKey("]", modifierFlags: [])
            await t.until("] selects two.txt") { two.isSelected && !one.isSelected }
            t.app.typeKey("[", modifierFlags: [])
            await t.until("[ selects one.txt") { one.isSelected && !two.isSelected }

            let scopes = ["1": "Last turn", "2": "All turns", "3": "Branch", "4": "Uncommitted"]
            for key in ["4", "3", "2"] {
                let segment = window.radioButtons[scopes[key]!].firstMatch
                t.app.typeKey(key, modifierFlags: [])
                await t.until("\(key) shows \(scopes[key]!)") { on(segment) }
            }

            // ⌥↩ on a selected line: a comment to write; ⌥↩ again puts it in
            // the tray, ⌘↩ sends the tray as one prompt.
            XCTAssertTrue(one.waitForExistence(timeout: 5))
            one.click()
            XCTAssertTrue(line.waitForExistence(timeout: 10))
            line.click()
            await t.until("the line selected again") { line.isSelected }
            t.app.typeKey(.return, modifierFlags: .option)
            let draft = window.textViews.firstMatch
            XCTAssertTrue(draft.waitForExistence(timeout: 5), "⌥↩ opens a comment on the line")
            t.escape()
            XCTAssertTrue(draft.waitForNonExistence(timeout: 5), "Esc drops it")
            line.click()
            t.app.typeKey(.return, modifierFlags: .option)
            XCTAssertTrue(draft.waitForExistence(timeout: 5))
            t.app.typeText("looks fine here")
            t.app.typeKey(.return, modifierFlags: .option)
            XCTAssertTrue(draft.waitForNonExistence(timeout: 5), "⌥↩ adds it to the tray")
            t.app.typeKey(.return, modifierFlags: .command)
            try await t.eventually("the comment reaches the agent", timeout: 20) {
                let tr = try await t.api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(workspace: "web/a"))
                return tr.entries.contains { $0.kind == "prompt" && $0.text.contains("looks fine here") }
            }
        }
    }

    // MARK: View options

    /// The view options the app stored in the test's settings suite.
    @MainActor
    private func prefs(_ t: UITestApp) -> DiffPrefs {
        UserDefaults(suiteName: t.suite)?.string(forKey: "diffPrefs").flatMap(DiffPrefs.init(rawValue:)) ?? DiffPrefs()
    }

    /// Opens the Diff window on All turns with one.txt selected.
    @MainActor
    private func openOnFile(_ t: UITestApp) async -> XCUIElement {
        let window = diffWindow(t)
        t.app.typeKey("d", modifierFlags: .command)
        XCTAssertTrue(window.waitForExistence(timeout: 10), "⌘D opens the Diff window")
        t.app.typeKey("2", modifierFlags: [.command, .control])
        let one = file(window, "one.txt")
        XCTAssertTrue(one.waitForExistence(timeout: 10), "one.txt in All turns")
        one.click()
        await t.until("one.txt selected") { one.isSelected }
        return window
    }

    /// The view menu beside Unified | Split and View › Diff: Wrap Lines
    /// ⌥⌘L, Hide Whitespace ⌃⌘W, More Context ⌥⌘X, Default Context; the
    /// options are stored app-wide, Hide Whitespace says so in the summary.
    @MainActor
    func testViewOptionsMenuAndKeys() async throws {
        let t = try await launched()
        let window = await openOnFile(t)

        // The toolbar's view menu lists the four.
        let menu = t.element("diff.viewOptions")
        XCTAssertTrue(menu.waitForExistence(timeout: 5), "the view menu beside Unified | Split")
        menu.click()
        for title in ["Wrap Lines", "Hide Whitespace", "More Context", "Default Context"] {
            XCTAssertTrue(t.app.menuItems[title].firstMatch.waitForExistence(timeout: 5), "the view menu has \(title)")
        }
        XCTAssertFalse(t.app.menuItems["Default Context"].firstMatch.isEnabled, "Default Context waits for More Context")
        t.escape()

        // ⌥⌘L: Wrap Lines off, stored; again: on.
        t.app.typeKey("l", modifierFlags: [.command, .option])
        await t.until("⌥⌘L turns Wrap Lines off") { !prefs(t).wrap }
        t.app.typeKey("l", modifierFlags: [.command, .option])
        await t.until("⌥⌘L turns it on again") { prefs(t).wrap }

        // ⌃⌘W: whitespace hidden, in the summary too.
        let summary = t.element("diff.summary")
        XCTAssertTrue(summary.waitForExistence(timeout: 5), "the scope bar's summary")
        t.app.typeKey("w", modifierFlags: [.command, .control])
        await t.until("⌃⌘W hides whitespace") { prefs(t).ignoreWhitespace }
        await t.until("the summary says so") { "\(summary.label) \((summary.value as? String) ?? "")".contains("whitespace hidden") }
        t.clickMenu("View", "Diff", "Show Whitespace")
        await t.until("View › Diff › Show Whitespace shows it again") { !prefs(t).ignoreWhitespace }

        // ⌥⌘X: More Context, then Default Context from View › Diff.
        t.app.typeKey("x", modifierFlags: [.command, .option])
        menu.click()
        let back = t.app.menuItems["Default Context"].firstMatch
        XCTAssertTrue(back.waitForExistence(timeout: 5))
        await t.until("⌥⌘X shows more context: Default Context can go back") { back.isEnabled }
        back.click()
        menu.click()
        await t.until("Default Context went back") { !t.app.menuItems["Default Context"].firstMatch.isEnabled }
        t.escape()

        // `w` and `e` while the patch has the keys (as `r`).
        let line = window.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "written 1")).firstMatch
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the patch's line")
        line.click()
        t.app.typeKey("w", modifierFlags: [])
        await t.until("w turns Wrap Lines off") { !prefs(t).wrap }
        t.app.typeKey("w", modifierFlags: [])
        await t.until("w turns it on") { prefs(t).wrap }
    }

    /// Split is remembered; under 900 pt of diff the capsule shows Unified
    /// and Split is disabled, and Split comes back when the window widens.
    @MainActor
    func testSplitFallsBackWhenNarrow() async throws {
        let t = try await launched()
        let window = await openOnFile(t)
        let split = window.radioButtons["Split"].firstMatch
        let unified = window.radioButtons["Unified"].firstMatch
        XCTAssertTrue(split.waitForExistence(timeout: 5))
        t.app.typeKey("s", modifierFlags: [.command, .option])
        await t.until("⌥⌘S splits") { on(split) }
        XCTAssertEqual(prefs(t).layout, .split, "Split is stored")

        // Narrower: dragging the edge did not move it in the VM, so the
        // window takes the screen's left half (Window › Move & Resize),
        // at least its 820 pt minimum, under 900 pt of diff either way.
        let width = window.frame.width
        t.clickMenu("Window", "Move & Resize", "Left")
        await t.until("narrower [\(Int(width)) → \(Int(window.frame.width))]") { window.frame.width < width - 200 }
        await t.until("Unified shows below 900 pt [window \(Int(window.frame.width))]") { on(unified) && !on(split) }
        // A disabled segment still reads as enabled through XCUITest;
        // a click on it keeps Unified.
        split.click()
        XCTAssertFalse(on(split), "Split cannot show below 900 pt [window \(Int(window.frame.width))]")
        XCTAssertEqual(prefs(t).layout, .split, "the choice stays Split")

        // Wider again: Split is back. The untiled frame, so the next
        // test's window (its frame is saved) is not left tiled.
        t.clickMenu("Window", "Move & Resize", "Return to Previous Size")
        await t.until("Split returns [window \(Int(window.frame.width))]") { on(split) }
        t.app.typeKey("u", modifierFlags: [.command, .option])
        await t.until("⌥⌘U unifies") { on(unified) && prefs(t).layout == .unified }
    }

    // MARK: Header metrics (Diff README › Header metrics, measured on macOS 26)

    /// The scope bar's summary ends on the detail's 20 pt inset, as the
    /// file head and the patch card do.
    @MainActor
    func testHeaderSummaryEndsOnInset() async throws {
        let t = try await launched()
        _ = await openOnFile(t)
        let summary = t.element("diff.summary")
        XCTAssertTrue(summary.waitForExistence(timeout: 5), "summary")
        let edge = diffWindow(t).frame.maxX, s = summary.frame
        XCTAssertLessThanOrEqual(abs(edge - s.maxX - 20), 1, "summary ends at \(s.maxX), window at \(edge)")
    }

    /// The sidebar's band and the scope bar end on one line, 44 pt below
    /// the toolbar. A band's own frame is the union of what it shows (its
    /// text and its rule: 109–138 and 104–138 on macOS 26), so the height
    /// is measured from the toolbar's foot to the rule.
    @MainActor
    func testHeaderBandsMeet() async throws {
        let t = try await launched()
        _ = await openOnFile(t)
        let window = diffWindow(t)
        let band = t.element("diff.sidebarBand"), bar = t.element("diff.scopeBar")
        XCTAssertTrue(band.waitForExistence(timeout: 5) && bar.waitForExistence(timeout: 5), "both bands")
        let toolbar = window.toolbars.firstMatch
        let a = band.frame, b = bar.frame, w = window.frame
        let bar0 = toolbar.exists ? toolbar.frame : .zero
        // The toolbar's foot: its own frame, else macOS 26's 52 pt.
        let foot = bar0.height > 0 ? bar0.maxY : w.minY + 52
        let numbers = "band \(a.minY)–\(a.maxY), scope bar \(b.minY)–\(b.maxY), window from \(w.minY), toolbar \(bar0.minY)–\(bar0.maxY)"
        XCTAssertLessThanOrEqual(abs(a.maxY - b.maxY), 0.5, "the rules meet: \(numbers)")
        XCTAssertEqual(b.maxY - foot, 44, accuracy: 1, "44 pt from the toolbar to the rule: \(numbers)")
    }

    /// A gap between the title and Unified | Split; the scope capsule at
    /// the regular size, as Unified | Split.
    @MainActor
    func testHeaderTitleGapAndOneControlSize() async throws {
        let t = try await launched()
        _ = await openOnFile(t)
        let title = t.element("diff.title"), layout = t.element("diff.layout"), scope = t.element("diff.scope")
        XCTAssertTrue(title.waitForExistence(timeout: 5) && layout.waitForExistence(timeout: 5) && scope.waitForExistence(timeout: 5))
        let gap = layout.frame.minX - title.frame.maxX
        XCTAssertGreaterThanOrEqual(gap, 8, "title → Unified | Split: \(gap) (title ends \(title.frame.maxX), capsule starts \(layout.frame.minX))")
        XCTAssertLessThanOrEqual(gap, 32, "title → Unified | Split: \(gap) (title ends \(title.frame.maxX), capsule starts \(layout.frame.minX))")
        // Both are regular; the toolbar draws its own glass around
        // Unified | Split, so its frame measures 38 against the scope's 26
        // (macOS 26, VM). A small picker would measure about 20.
        XCTAssertGreaterThanOrEqual(scope.frame.height, 24, "scope capsule \(scope.frame.height) high (regular), Unified | Split \(layout.frame.height)")
    }
}
