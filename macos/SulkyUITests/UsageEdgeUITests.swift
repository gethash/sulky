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

    /// Board 412 (H-17): “Usage” beside the traffic lights, over the
    /// sidebar, as the Diff window's title; with the sidebar hidden it
    /// stays in the title bar. The frames go into every message: only the
    /// summary leaves the VM.
    @MainActor
    func testTitleBesideTheLights() async throws {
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
        XCTAssertTrue(title.waitForExistence(timeout: 5) && all.waitForExistence(timeout: 5), "the title and the All accounts row")
        _ = await t.holds(within: 1.5) { false }
        let w = usage.frame, tf = title.frame, sb = all.frame
        let state = "window \(Int(w.minX))–\(Int(w.maxX)), title \(Int(tf.minX))–\(Int(tf.maxX)) y \(Int(tf.midY)), sidebar row \(Int(sb.minX))–\(Int(sb.maxX))"
        shot("title", usage)
        // The lights end about 76 pt in; the board puts the title 10 after.
        XCTAssertLessThan(tf.minX - w.minX, 110, "\(state): the title beside the lights")
        XCTAssertLessThan(tf.maxX, sb.maxX, "\(state): the title over the sidebar")
        XCTAssertLessThan(tf.midY - w.minY, 52, "\(state): the title in the title bar")

        // ⌃⌘S, View › Hide Sidebar: the title stays in the title bar.
        t.app.typeKey("s", modifierFlags: [.control, .command])
        _ = await t.holds(within: 3) { !all.exists || !all.isHittable }
        _ = await t.holds(within: 1.5) { false }
        shot("title-sidebar-hidden", usage)
        let hidden = title.frame
        XCTAssertTrue(title.exists, "the title stays with the sidebar hidden")
        XCTAssertLessThan(hidden.minX - w.minX, 200, "sidebar hidden, title \(Int(hidden.minX))–\(Int(hidden.maxX)): beside the lights and the sidebar button")
        XCTAssertLessThan(hidden.midY - w.minY, 52, "sidebar hidden, title y \(Int(hidden.midY)): in the title bar")
    }
}
