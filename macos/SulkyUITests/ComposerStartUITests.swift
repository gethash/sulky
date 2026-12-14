import Foundation
import SulkyKit
import XCTest

/// The composer's mode, model and effort before and after a prompt starts
/// a stopped workspace's agent again (docs/guide/app.md, Writing to the
/// agent): both times they sit in the status line under the text, on the
/// same line, so nothing jumps when the agent starts. Measures the menus
/// (`start.*` before, `composer.*` after) against the text field and
/// writes their frames with a screenshot of each state to
/// /tmp/sulky-composer-start; run it in the VM (`make vm-uitest
/// SUITE=ComposerStartUITests`).
final class ComposerStartUITests: XCTestCase {
    static let dir = "/tmp/sulky-composer-start"

    override func setUp() {
        continueAfterFailure = true
    }

    /// The frames of the menus with these identifiers, nil where one is
    /// missing; written with a screenshot to `dir/<name>.*`.
    @MainActor
    private func record(_ name: String, _ t: UITestApp, field: CGRect, _ ids: [String]) -> [String: CGRect] {
        var found: [String: CGRect] = [:]
        for id in ids {
            let e = t.element(id)
            if e.exists { found[id] = e.frame }
        }
        let f = { (r: CGRect) in String(format: "x %.0f–%.0f y %.0f–%.0f", r.minX, r.maxX, r.minY, r.maxY) }
        var text = "composer.field \(f(field))\n"
        for id in ids { text += "\(id) \(found[id].map(f) ?? "missing")\n" }
        try? FileManager.default.createDirectory(atPath: Self.dir, withIntermediateDirectories: true)
        try? text.write(toFile: Self.dir + "/\(name).txt", atomically: true, encoding: .utf8)
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: Self.dir + "/\(name).png"))
        return found
    }

    /// Each menu under the field, left to right in the given order.
    private func checkUnder(_ when: String, field: CGRect, _ ids: [String], _ found: [String: CGRect]) {
        var lastX = -CGFloat.infinity
        for id in ids {
            guard let r = found[id] else {
                XCTFail("\(when): \(id) is missing")
                continue
            }
            XCTAssertGreaterThanOrEqual(r.minY, field.maxY - 2, "\(when): \(id) at y \(r.minY), above the field's end \(field.maxY)")
            XCTAssertGreaterThan(r.minX, lastX, "\(when): \(id) at x \(r.minX), not right of the one before")
            lastX = r.minX
        }
    }

    @MainActor
    func testPickersStayUnderTheTextWhenTheAgentStarts() async throws {
        var o = DaemonFixture.Options()
        // A ring, so the running composer shows the mode button as Claude
        // Code's and Codex's do.
        o.harnessExtra = "stops = { plan = [\"plan\"], ask = [\"default\"], edits = [\"acceptEdits\"], auto = [\"auto\"] }"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        // A first session, so harness.list knows the fake agent's models.
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
        try await t.eventually("web/a stopped") { try await t.row("web/a")?.session?.isActive != true }
        await t.launchSelecting("web/a")

        let field = t.element("composer.field")
        XCTAssertTrue(field.waitForExistence(timeout: 10), "the composer")
        let startIDs = ["start.mode", "start.model", "start.effort"]
        XCTAssertTrue(t.element("start.effort").waitForExistence(timeout: 10), "the start pickers before the agent runs")
        XCTAssertFalse(t.element("start.harness").frame.isEmpty, "the harness picker beside them")
        try? await Task.sleep(for: .milliseconds(500))
        let fieldBefore = field.frame
        let before = record("1-before-start", t, field: fieldBefore, startIDs + ["start.harness"])
        checkUnder("before the start", field: fieldBefore, startIDs, before)
        if let effort = before["start.effort"], let harness = before["start.harness"] {
            XCTAssertGreaterThan(harness.minX, effort.maxX, "the harness right of mode, model and effort")
        }

        // The person starts it again: a prompt in the composer, ↩.
        let inner = field.textViews.firstMatch
        let target = inner.exists ? inner : field
        target.click()
        target.typeText("hello again")
        await t.until("the typed text reaches the field", timeout: 5) { ((target.value as? String) ?? "").contains("hello again") }
        target.typeKey(.return, modifierFlags: [])
        try await t.eventually("web/a runs again and finished its turn", timeout: 30) {
            let s = try await t.row("web/a")?.session
            return s?.isActive == true && s?.state == SessionState.awaitingInput
        }
        let runIDs = ["composer.mode", "composer.model", "composer.effort"]
        XCTAssertTrue(t.element("composer.mode").waitForExistence(timeout: 10), "the mode button once the agent runs")
        await t.until("the start pickers gave way", timeout: 10) { !t.element("start.effort").exists }
        try? await Task.sleep(for: .milliseconds(800))
        let fieldAfter = field.frame
        let after = record("2-after-start", t, field: fieldAfter, runIDs)
        checkUnder("after the start", field: fieldAfter, runIDs, after)

        // The same line, measured from the field's end: the composer may
        // sit elsewhere in the window, the menus not inside it.
        for (b, a) in zip(startIDs, runIDs) {
            guard let rb = before[b], let ra = after[a] else { continue }
            XCTAssertEqual(ra.midY - fieldAfter.maxY, rb.midY - fieldBefore.maxY, accuracy: 4,
                           "\(b) → \(a) moved: \(rb.midY - fieldBefore.maxY) pt under the field before, \(ra.midY - fieldAfter.maxY) after")
        }
    }
}
