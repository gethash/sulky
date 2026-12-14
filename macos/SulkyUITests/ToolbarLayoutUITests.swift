import Foundation
import SulkyKit
import XCTest

/// The main window's toolbar on macOS 26 (2-window.md › Toolbar): the view
/// capsule leads the workspace column; New Workspace and Show Files sit
/// right before the search field, which macOS pins to the trailing edge;
/// the sidebar toggle stays left of the capsule – at the sidebar's edge,
/// or beside the lights while the sidebar is hidden. Only the real window
/// shows where macOS puts toolbar items (the gallery draws them offscreen
/// without glass), so this measures their frames; run it in the VM (`make
/// vm-uitest`).
final class ToolbarLayoutUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    @MainActor
    private struct Bar {
        let window: CGRect
        let toggle: CGRect?
        let view: CGRect
        let search: CGRect
        let plus: CGRect
        let files: CGRect
    }

    @MainActor
    private func measure(_ t: UITestApp) -> Bar? {
        let window = t.app.windows.firstMatch
        let bar = window.toolbars.firstMatch
        let view = t.element("toolbar.view")
        let search = bar.searchFields.firstMatch
        let plus = bar.buttons["New Workspace"].firstMatch
        let files = t.element("toolbar.files")
        guard view.exists, search.exists, plus.exists, files.exists else {
            XCTFail("toolbar items: view \(view.exists), search \(search.exists), New Workspace \(plus.exists), files \(files.exists)")
            return nil
        }
        // The split view's own button; macOS names it after what it does.
        let toggle = window.buttons.matching(NSPredicate(format: "label ENDSWITH 'Sidebar'")).firstMatch
        return Bar(window: window.frame, toggle: toggle.exists ? toggle.frame : nil, view: view.frame, search: search.frame, plus: plus.frame, files: files.frame)
    }

    /// Check toolbar order from the sidebar toggle through the view
    /// picker and workspace actions to search.
    @MainActor
    private func checkOrder(_ b: Bar, _ s: String) {
        // The frames go into every message: only the summary leaves the VM.
        let x = { (r: CGRect) in "\(Int(r.minX))–\(Int(r.maxX))" }
        let state = "\(s) [window \(x(b.window)), toggle \(b.toggle.map(x) ?? "none"), view \(x(b.view)), New Workspace \(x(b.plus)), Show Files \(x(b.files)), search \(x(b.search))]"
        if let toggle = b.toggle {
            XCTAssertLessThan(toggle.midX, b.view.minX, "\(state): the sidebar toggle before the view capsule")
        } else {
            XCTFail("\(state): no sidebar toggle")
        }
        XCTAssertLessThan(b.view.maxX, b.plus.minX, "\(state): New Workspace after the view capsule")
        XCTAssertLessThan(b.plus.midX, b.files.minX, "\(state): Show Files after New Workspace")
        XCTAssertLessThanOrEqual(b.files.maxX, b.search.minX + 1, "\(state): the search after Show Files")
        XCTAssertGreaterThan(b.search.maxX, b.window.maxX - 40, "\(state): the search at the trailing edge")
        let toSearch = b.search.minX - b.files.maxX
        XCTAssertLessThan(toSearch, 80, "\(state): the group right before the search")
        XCTAssertLessThan(toSearch, b.plus.minX - b.view.maxX, "\(state): the group nearer the search than the capsule")
    }

    @MainActor
    func testToolbarFollowsTheBoards() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let files = t.element("toolbar.files")
        XCTAssertTrue(files.waitForExistence(timeout: 10), "Show Files in the toolbar")

        // Files closed (a fresh Inbox window starts with them open).
        if files.label == "Hide Files" { files.click() }
        await t.until("files closed") { files.label == "Show Files" }
        if let b = measure(t) { checkOrder(b, "files closed") }

        // Files open: the search spans the files column, the group stays
        // right before it.
        files.click()
        await t.until("files open") { files.label == "Hide Files" }
        try await Task.sleep(for: .milliseconds(600))
        if let b = measure(t) { checkOrder(b, "files open") }
        files.click()
        await t.until("files closed again") { files.label == "Show Files" }

        // Sidebar hidden (⌃⌘S): the toggle moves beside the lights, still
        // before the capsule.
        t.app.typeKey("s", modifierFlags: [.control, .command])
        try await Task.sleep(for: .milliseconds(800))
        if let b = measure(t) { checkOrder(b, "sidebar hidden") }
    }
}
