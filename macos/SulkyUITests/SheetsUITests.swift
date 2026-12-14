import AppKit
import Foundation
import SulkyKit
import XCTest

/// What the menus open in the main window, each from its menu item and
/// from its shortcut, and each closed with Esc: New Workspace (⌘N, in the
/// session's place), New Project… (⇧⌘N), Commit… (⇧⌘C), Push and Open
/// Pull Requests… (⇧⌘P), Archive… (⌘⌫ on the sidebar), Prune… (no key).
final class SheetsUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    /// web/a with a finished turn and a file it changed, selected.
    @MainActor
    private func launched() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:notes.txt", title: "Alpha")
        await t.launchSelecting("web/a")
        return t
    }

    /// Opens with `open`, then Esc closes.
    @MainActor
    private func opensAndEscCloses(_ t: UITestApp, _ what: String, _ shown: XCUIElement, _ open: () -> Void) {
        XCTAssertFalse(shown.exists, "\(what) not open yet")
        open()
        XCTAssertTrue(shown.waitForExistence(timeout: 10), "\(what) opens")
        t.escape()
        XCTAssertTrue(shown.waitForNonExistence(timeout: 5), "Esc closes \(what)")
    }

    @MainActor
    func testNewWorkspace() async throws {
        let t = try await launched()
        let new = t.element("newWorkspace.create")
        opensAndEscCloses(t, "New Workspace from the menu", new) { t.clickMenu("File", "New Workspace…") }
        XCTAssertTrue(t.element("header.agent").waitForExistence(timeout: 5), "back on web/a")
        opensAndEscCloses(t, "New Workspace from ⌘N", new) { t.app.typeKey("n", modifierFlags: .command) }
        opensAndEscCloses(t, "New Workspace from the toolbar", new) { t.app.toolbars.buttons["New Workspace"].firstMatch.click() }

        // It fits the window: once a fixed-height text made the split view
        // thousands of points tall and every column left the window.
        t.app.toolbars.buttons["New Workspace"].firstMatch.click()
        XCTAssertTrue(new.waitForExistence(timeout: 10), "New Workspace opens again")
        let window = t.app.windows["main"].frame
        XCTAssertTrue(window.contains(new.frame), "Create \(new.frame) inside the window \(window)")
        XCTAssertTrue(window.contains(t.treeRow("web/a").frame), "the sidebar stays inside the window")
        t.escape()
    }

    @MainActor
    func testNewProjectSheet() async throws {
        let t = try await launched()
        let sheet = t.app.sheets.firstMatch
        opensAndEscCloses(t, "New Project… from the menu", sheet) { t.clickMenu("File", "New Project…") }
        opensAndEscCloses(t, "New Project… from ⇧⌘N", sheet) { t.app.typeKey("n", modifierFlags: [.command, .shift]) }

        // It fits: four pop-ups and a long hint once pushed the content past
        // the sheet's width, cutting the title and the fields on both sides.
        t.app.typeKey("n", modifierFlags: [.command, .shift])
        XCTAssertTrue(sheet.waitForExistence(timeout: 10), "New Project… opens again")
        let window = t.app.windows["main"].frame
        XCTAssertTrue(window.contains(sheet.frame), "the sheet \(sheet.frame) inside the window \(window)")
        for id in ["newProject.name", "start.effort", "newProject.add"] {
            let control = t.element(id)
            XCTAssertTrue(control.waitForExistence(timeout: 5), "\(id) is in the sheet")
            XCTAssertTrue(sheet.frame.contains(control.frame), "\(id) \(control.frame) inside the sheet \(sheet.frame)")
        }
        t.escape()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 5), "Esc closes New Project…")
    }

    @MainActor
    func testCommitAndPushSheets() async throws {
        let t = try await launched()
        let sheet = t.app.sheets.firstMatch
        opensAndEscCloses(t, "Commit… from the menu", sheet) { t.clickMenu("Workspace", "Commit…") }
        opensAndEscCloses(t, "Commit… from ⇧⌘C", sheet) { t.app.typeKey("c", modifierFlags: [.command, .shift]) }

        // It sizes to its content, inside the window, with the Commit
        // button inside the sheet.
        t.app.typeKey("c", modifierFlags: [.command, .shift])
        XCTAssertTrue(sheet.waitForExistence(timeout: 10), "Commit… opens again")
        let window = t.app.windows["main"].frame
        XCTAssertTrue(window.contains(sheet.frame), "the sheet \(sheet.frame) inside the window \(window)")
        let commit = t.element("commit.commit")
        XCTAssertTrue(commit.waitForExistence(timeout: 5), "the Commit button is in the sheet")
        XCTAssertTrue(sheet.frame.contains(commit.frame), "Commit \(commit.frame) inside the sheet \(sheet.frame)")
        t.escape()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 5), "Esc closes Commit…")
        opensAndEscCloses(t, "Push… from the menu", sheet) { t.clickMenu("Workspace", "Push and Open Pull Requests…") }
        opensAndEscCloses(t, "Push… from ⇧⌘P", sheet) { t.app.typeKey("p", modifierFlags: [.command, .shift]) }
    }

    @MainActor
    func testArchiveAndPruneSheets() async throws {
        let t = try await launched()
        let sheet = t.app.sheets.firstMatch
        opensAndEscCloses(t, "Archive… from the menu", sheet) { t.clickMenu("Workspace", "Archive…") }
        // ⌘⌫ archives the selected workspace while the sidebar has focus.
        opensAndEscCloses(t, "Archive… from ⌘⌫ on the sidebar", sheet) {
            t.treeRow("web/a").click()
            t.app.typeKey(.delete, modifierFlags: .command)
        }
        opensAndEscCloses(t, "Prune… from the menu", sheet) { t.clickMenu("Workspace", "Prune…") }
        let row = try await t.row("web/a")
        XCTAssertNotNil(row, "nothing archived")
    }

    /// Settings (⌘,) switches through every tab and back: the window stays
    /// on the screen and is never shorter than the tab's content. The
    /// width is one for all tabs; the height follows the tab.
    @MainActor
    func testSettingsTabsFitTheWindow() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        o.forgeToken = false
        o.harnessAuth = "api_key"
        o.harnessExtra = "key_env = \"FAKE_KEY\""
        o.projects[0].policies = ["name = \"lint\"\nkind = \"execute\"\ncommand = \"^make lint\"\naction = \"allow\""]
        let t = try await UITestApp(o)
        t.stopAfter(self)
        t.launch()
        t.app.typeKey(",", modifierFlags: .command)
        let tabs = ["Projects", "Harnesses", "Approvals", "Notifications", "Keyboard", "Daemon"]
        guard t.app.toolbars.buttons[tabs[0]].firstMatch.waitForExistence(timeout: 10) else { return XCTFail("the Settings window opens") }

        // The primary screen's visible area (below the menu bar, above the
        // Dock) in XCUITest's coordinates: the origin is the top left.
        let screen = NSScreen.screens[0]
        let visible = CGRect(x: screen.visibleFrame.minX, y: screen.frame.maxY - screen.visibleFrame.maxY,
                             width: screen.visibleFrame.width, height: screen.visibleFrame.height)
        var widths = Set<Int>()
        for tab in tabs + tabs.dropLast().reversed() {
            t.app.toolbars.buttons[tab].firstMatch.click()
            let window = t.app.windows[tab]
            guard window.waitForExistence(timeout: 5) else { XCTFail("the window of \(tab)"); continue }
            // The window takes its height a moment after the click.
            // Wait until the frame stops changing (three equal reads).
            var last = CGRect.null
            var same = 0
            _ = await t.holds(within: 5) {
                same = window.frame == last ? same + 1 : 0
                last = window.frame
                return same >= 3
            }
            let frame = window.frame
            widths.insert(Int(frame.width.rounded()))
            XCTAssertTrue(visible.contains(frame), "\(tab): the window \(frame) is inside the screen \(visible)")
            // The lowest control or text of the tab is inside the window.
            // One snapshot reads the whole tree at once (a query per kind
            // took minutes).
            var bottom: CGFloat = 0
            var lowest = ""
            func walk(_ s: any XCUIElementSnapshot) {
                let f = s.frame
                let counts: Set<XCUIElement.ElementType> = [.button, .checkBox, .textField, .secureTextField, .popUpButton, .staticText, .radioButton, .switch, .tableRow, .outlineRow, .cell]
                if counts.contains(s.elementType), !f.isEmpty, f.height < 400, f.maxY > bottom {
                    bottom = f.maxY
                    lowest = "type \(s.elementType.rawValue) id '\(s.identifier)' label '\(s.label)' value '\(s.value ?? "")' frame \(f)"
                }
                for c in s.children { walk(c) }
            }
            if let snapshot = try? window.snapshot() { walk(snapshot) } else { XCTFail("\(tab): no snapshot") }
            // Keyboard's command list is long on purpose and scrolls.
            if tab == "Keyboard" { continue }
            XCTAssertLessThanOrEqual(bottom, frame.maxY + 1, "\(tab): the lowest element (\(lowest)) ends at \(bottom), below the window's bottom \(frame.maxY) (\(frame))")
        }
        XCTAssertEqual(widths.count, 1, "every tab has the same width: \(widths.sorted())")
    }
}
