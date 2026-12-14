import Foundation
import SulkyKit
import XCTest

/// One foot line: the sidebar's daemon row, the terminal strip and the
/// files sidebar's foot are `foot-h` rows with their line on top, so the
/// three lines meet across the window. The boards draw the columns flush
/// with the window's bottom; only the real window shows whether macOS 26's
/// sidebar and inspector end there too, so this measures the rows' frames
/// (`foot.daemon`, `foot.strip`, `foot.files`); run it in the VM (`make
/// vm-uitest`). One test per measurement, the frames in each message (only
/// the summary leaves the VM); each run also writes them with a screenshot
/// to /tmp/sulky-footline.
final class FootLineUITests: XCTestCase {
    static let dir = "/tmp/sulky-footline"

    override func setUp() {
        continueAfterFailure = true
    }

    private struct Lines: Equatable {
        let window: CGRect
        let daemon: CGRect?
        let strip: CGRect?
        let files: CGRect?

        var text: String {
            let f = { (r: CGRect?) in r.map { String(format: "%.1f–%.1f", $0.minY, $0.maxY) } ?? "none" }
            return "window \(f(window)), daemon \(f(daemon)), strip \(f(strip)), files \(f(files))"
        }
    }

    @MainActor
    private func measure(_ t: UITestApp) -> Lines {
        let frame = { (id: String) -> CGRect? in
            let e = t.element(id)
            return e.exists ? e.frame : nil
        }
        return Lines(window: t.app.windows.firstMatch.frame, daemon: frame("foot.daemon"), strip: frame("foot.strip"), files: frame("foot.files"))
    }

    /// The frames once they stop moving (the split view and the drawer
    /// animate).
    @MainActor
    private func settled(_ t: UITestApp) async -> Lines {
        var last = measure(t)
        for _ in 0..<20 {
            try? await Task.sleep(for: .milliseconds(250))
            let now = measure(t)
            if now == last { return now }
            last = now
        }
        return last
    }

    /// How far apart the lines' tops are; infinite when one is missing.
    private func spread(_ rects: [CGRect?]) -> CGFloat {
        let ys = rects.compactMap { $0?.minY }
        guard ys.count == rects.count, let lo = ys.min(), let hi = ys.max() else { return .infinity }
        return hi - lo
    }

    /// The frames and a screenshot to /tmp/sulky-footline in the VM.
    @MainActor
    private func record(_ name: String, _ l: Lines) {
        try? FileManager.default.createDirectory(atPath: Self.dir, withIntermediateDirectories: true)
        try? (l.text + "\n").write(toFile: Self.dir + "/\(name).txt", atomically: true, encoding: .utf8)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: Self.dir + "/\(name).png"))
    }

    /// web/a selected, the files sidebar open on Changes, the drawer closed.
    @MainActor
    private func launched() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        // The repos' git facts arrive with the daemon's git check.
        o.daemon["conflict_check"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let files = t.element("toolbar.files")
        XCTAssertTrue(files.waitForExistence(timeout: 10), "Show Files in the toolbar")
        if files.label == "Show Files" { files.click() }
        await t.until("files open") { files.label == "Hide Files" }
        for id in ["foot.daemon", "foot.strip", "foot.files"] {
            XCTAssertTrue(t.element(id).waitForExistence(timeout: 10), "\(id) on screen")
        }
        return t
    }

    @MainActor
    private func openDrawer(_ t: UITestApp, _ before: Lines) async {
        t.clickMenu("View", "Show Terminal")
        // Open, the drawer rises well above the foot line.
        let strip = t.element("foot.strip")
        await t.until("the drawer open") {
            guard let line = before.strip, strip.exists else { return false }
            return strip.frame.minY < line.minY - 60
        }
    }

    @MainActor
    private func hideSidebar(_ t: UITestApp) async {
        // ⌃⌘S, View › Hide Sidebar.
        t.app.typeKey("s", modifierFlags: [.control, .command])
        let daemon = t.element("foot.daemon")
        _ = await t.holds(within: 3) { !daemon.exists || !daemon.isHittable }
    }

    /// The strip closed, the sidebar shown: three lines on one.
    @MainActor
    func testLinesMeetStripClosed() async throws {
        let t = try await launched()
        let l = await settled(t)
        record("strip-closed", l)
        XCTAssertLessThanOrEqual(spread([l.daemon, l.strip, l.files]), 0.5, "strip closed, sidebar shown: \(l.text)")
    }

    /// The drawer open: it rises above the foot line, which the daemon row
    /// and the files foot keep (1-decisions.md, one foot line).
    @MainActor
    func testLinesMeetDrawerOpen() async throws {
        let t = try await launched()
        let closed = await settled(t)
        await openDrawer(t, closed)
        let l = await settled(t)
        record("drawer-open", l)
        let state = "drawer open, sidebar shown: \(l.text); closed \(closed.text)"
        XCTAssertLessThanOrEqual(spread([l.daemon, l.files]), 0.5, state)
        XCTAssertLessThanOrEqual(spread([l.daemon, closed.strip]), 0.5, state)
    }

    /// The sidebar hidden: the strip and the files foot still meet.
    @MainActor
    func testLinesMeetSidebarHidden() async throws {
        let t = try await launched()
        await hideSidebar(t)
        let l = await settled(t)
        record("sidebar-hidden", l)
        XCTAssertLessThanOrEqual(spread([l.strip, l.files]), 0.5, "strip closed, sidebar hidden: \(l.text)")
    }

    /// The sidebar hidden and the drawer open: the files foot stays on the
    /// line the closed strip drew.
    @MainActor
    func testLinesMeetSidebarHiddenDrawerOpen() async throws {
        let t = try await launched()
        await hideSidebar(t)
        let closed = await settled(t)
        await openDrawer(t, closed)
        let l = await settled(t)
        record("sidebar-hidden-drawer-open", l)
        XCTAssertLessThanOrEqual(spread([l.files, closed.strip]), 0.5, "drawer open, sidebar hidden: \(l.text); closed \(closed.text)")
    }
}
