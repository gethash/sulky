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
}
