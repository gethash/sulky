import Foundation
import SulkyKit
import XCTest

/// The Usage window's hard top edge: its content runs under the transparent
/// toolbar of macOS 26, so scrolled content must pass under a band, never
/// print through the title. Only the real window shows the scroll edge
/// effect: run it in the VM (`make vm-uitest SUITE=UsageEdgeUITests`). Ten
/// projects with a turn each make the content taller than the window, so it
/// really scrolls; the test writes the window before and after scrolling to
/// /tmp/sulky-usage-edge to look at.
final class UsageEdgeUITests: XCTestCase {
    static let dir = "/tmp/sulky-usage-edge"

    @MainActor
    private func shot(_ name: String, _ window: XCUIElement) {
        try? FileManager.default.createDirectory(atPath: Self.dir, withIntermediateDirectories: true)
        try? window.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: Self.dir + "/\(name).png"))
    }

    @MainActor
    func testScrolledContentPassesUnderTheToolbar() async throws {
        let ids = (1...10).map { "p\($0)" }
        var opts = DaemonFixture.Options()
        // The fixture's 100 ports hold ten blocks of 10: too few for ten
        // projects with their main workspaces.
        opts.daemon["port_block"] = "2"
        opts.projects = ids.map { DaemonFixture.Project(id: $0, repos: [$0]) }
        let t = try await UITestApp(opts)
        t.stopAfter(self)
        for id in ids { try await t.idle("\(id)/a", title: "Work in \(id)") }
        await t.launchSelecting("p1/a")
        t.app.typeKey("5", modifierFlags: .command)
        let usage = t.app.windows["Usage"]
        XCTAssertTrue(usage.waitForExistence(timeout: 10), "the Usage window opens with ⌘5")
        _ = await t.holds(within: 2.5) { false }
        shot("top", usage)
        let head = usage.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "API keys")).firstMatch
        XCTAssertTrue(head.exists, "the API keys section shows")
        let before = head.frame.minY
        let scroll = usage.scrollViews.allElementsBoundByIndex.max { $0.frame.width < $1.frame.width }
        XCTAssertNotNil(scroll, "the Usage window's content scrolls")
        scroll?.scroll(byDeltaX: 0, deltaY: -240)
        _ = await t.holds(within: 1.5) { false }
        shot("scrolled", usage)
        XCTAssertGreaterThan(abs(head.frame.minY - before), 50, "the content scrolls: the API keys head moved from \(before) to \(head.frame.minY) in a window \(usage.frame.height) pt high")
    }

    /// Board 412: “Usage” at the content's leading edge, right of the
    /// sidebar, as macOS places a split view's title, the range at the
    /// trailing edge; with the sidebar hidden the title moves with the
    /// content to the lights and Show Sidebar, once. The frames go into
    /// every message: only the summary leaves the VM.
    @MainActor
    func testTitleFollowsTheContent() async throws {
        var opts = DaemonFixture.Options()
        opts.projects = [DaemonFixture.Project(id: "web", repos: ["web"])]
        let t = try await UITestApp(opts)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        t.app.typeKey("5", modifierFlags: .command)
        let usage = t.app.windows["Usage"]
        XCTAssertTrue(usage.waitForExistence(timeout: 10), "the Usage window opens with ⌘5")
        let title = usage.descendants(matching: .any).matching(identifier: "usage.title").firstMatch
        let all = usage.descendants(matching: .any).matching(identifier: "usage.account.all").firstMatch
        let range = usage.descendants(matching: .any).matching(identifier: "usage.range").firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 5) && all.waitForExistence(timeout: 5) && range.waitForExistence(timeout: 5), "the title, the All accounts row and the range")
        _ = await t.holds(within: 1.5) { false }
        let w = usage.frame, tf = title.frame, sb = all.frame
        let state = "window \(Int(w.minX))–\(Int(w.maxX)), title \(Int(tf.minX))–\(Int(tf.maxX)) y \(Int(tf.midY)), sidebar row \(Int(sb.minX))–\(Int(sb.maxX)), range \(Int(range.frame.minX))–\(Int(range.frame.maxX))"
        shot("title", usage)
        // The board puts the title 16 pt after the sidebar's edge; the
        // All accounts row ends a few points inside that edge.
        XCTAssertGreaterThanOrEqual(tf.minX, sb.maxX, "\(state): the title right of the sidebar, not over it")
        XCTAssertLessThan(tf.minX - sb.maxX, 48, "\(state): the title at the content's leading edge")
        XCTAssertLessThan(tf.midY - w.minY, 52, "\(state): the title in the title bar")
        // The range at the trailing edge, as the Diff window's Commit….
        XCTAssertLessThan(w.maxX - range.frame.maxX, 40, "\(state): the range trailing")

        // The split view's sidebar button: the title moves with the
        // content to the lights. ⌃⌘S follows below.
        let toggle = usage.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@ OR identifier CONTAINS[c] %@", "sidebar", "sidebar")).firstMatch
        XCTAssertTrue(toggle.exists, "the sidebar button")
        toggle.click()
        let gone = await t.holds(within: 3) { !all.exists || !all.isHittable }
        XCTAssertTrue(gone, "the sidebar hides: All accounts at \(Int(all.frame.minX))–\(Int(all.frame.maxX))")
        _ = await t.holds(within: 1.5) { false }
        shot("title-sidebar-hidden", usage)
        let hidden = title.frame
        XCTAssertTrue(title.exists, "the title stays with the sidebar hidden")
        let titles = usage.descendants(matching: .any).matching(identifier: "usage.title").count
        XCTAssertEqual(titles, 1, "sidebar hidden: one title, not the sidebar's and the detail's")
        XCTAssertLessThan(hidden.minX - w.minX, 200, "sidebar hidden, title \(Int(hidden.minX))–\(Int(hidden.maxX)): beside the lights and the sidebar button")
        XCTAssertGreaterThan(tf.minX - hidden.minX, (sb.maxX - w.minX) / 2, "sidebar hidden, title from \(Int(tf.minX)) to \(Int(hidden.minX)): it moved left with the content")
        XCTAssertLessThan(hidden.midY - w.minY, 52, "sidebar hidden, title y \(Int(hidden.midY)): in the title bar")
        XCTAssertLessThan(w.maxX - range.frame.maxX, 40, "sidebar hidden, range \(Int(range.frame.minX))–\(Int(range.frame.maxX)) in a window to \(Int(w.maxX)): trailing")

        // ⌃⌘S shows and hides this window's sidebar, as in the main window.
        t.app.typeKey("s", modifierFlags: [.control, .command])
        let back = await t.holds(within: 3) { all.exists && all.isHittable }
        XCTAssertTrue(back, "⌃⌘S shows the sidebar again: All accounts at \(Int(all.frame.minX))–\(Int(all.frame.maxX))")
        t.app.typeKey("s", modifierFlags: [.control, .command])
        let hiddenAgain = await t.holds(within: 3) { !all.exists || !all.isHittable }
        XCTAssertTrue(hiddenAgain, "⌃⌘S hides it again: All accounts at \(Int(all.frame.minX))–\(Int(all.frame.maxX))")
        XCTAssertTrue(t.app.windows["Usage"].exists, "⌃⌘S acts on the Usage window, which stays in front")
    }
}
