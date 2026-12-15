import Foundation
import SulkyKit
import XCTest

/// Items of the hand test (docs/handtest.md) that the real window decides:
/// what a click, a double-click or a key does in SwiftUI, which the live
/// tests (SulkyTests/Live) check only through the model.
final class HandItemsUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    /// A project MCP server named `sulky` (hand test, App: chat): the
    /// session starts, and the warning stands in the transcript at the
    /// run's start, not above the composer.
    @MainActor
    func testStartWarningForASulkyNamedServer() async throws {
        var o = DaemonFixture.Options()
        o.extraConfig = "[[project.web.mcp]]\nname = \"sulky\"\ncommand = [\"true\"]"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let warning = t.element("transcript.startWarning")
        XCTAssertTrue(warning.waitForExistence(timeout: 10), "the start warning, a row of the transcript")
        XCTAssertFalse(t.element("session.startWarning").exists, "not in the result slot above the composer")
        let text = warning.label + " " + ((warning.value as? String) ?? "")
            + warning.staticTexts.allElementsBoundByIndex.map(\.label).joined(separator: " ")
        XCTAssertTrue(text.contains("sulky"), "the warning names the server: \(text)")
    }

    /// The daemon stops (hand test, App: window, offline): the sidebar's
    /// foot says it is not reachable, and the app comes back by itself
    /// when the daemon does.
    @MainActor
    func testOfflineAndBack() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let foot = t.element("foot.daemon")
        XCTAssertTrue(foot.waitForExistence(timeout: 10), "the daemon's line in the sidebar's foot")
        await t.daemon.stopDaemon()
        await t.until("the foot says the daemon is not reachable", timeout: 20) {
            foot.exists && foot.label.localizedCaseInsensitiveContains("not reachable")
        }
        try await t.daemon.restart()
        await t.until("the foot no longer says it is not reachable", timeout: 30) {
            foot.exists && !foot.label.localizedCaseInsensitiveContains("not reachable")
        }
        XCTAssertTrue(t.treeRow("web/a").waitForExistence(timeout: 10), "the workspace is back in the tree")
    }

    /// A rate limit (hand test, App: chat, composer): typed text is held
    /// for the reset (“Hold for …”) and the daemon keeps it; Send Now
    /// Anyway sends the next one at once. The composer's text view lies
    /// under SwiftUI's wrapper, which carries the identifier: typing goes
    /// to the text view (typed into the wrapper it reached nothing). The
    /// tree goes into the result as an attachment.
    @MainActor
    func testComposerAtARateLimit() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "RATELIMIT:600"))
        try await t.eventually("web/a is rate limited", timeout: 20) {
            try await t.row("web/a")?.session?.state == SessionState.rateLimited
        }
        await t.launchSelecting("web/a")
        let field = t.element("composer.field")
        let found = field.waitForExistence(timeout: 10)
        let dump = XCTAttachment(string: t.app.debugDescription)
        dump.name = "accessibility tree"
        dump.lifetime = .keepAlways
        add(dump)
        XCTAssertTrue(found, "the composer's field by its identifier")
        guard found else { return }
        // The identifier may sit on SwiftUI's wrapper, the text view below it.
        let inner = field.textViews.firstMatch
        let target = inner.exists ? inner : field
        target.click()
        target.typeText("again")
        let typed = await t.until("the typed text reaches the field", timeout: 5) {
            ((target.value as? String) ?? "").contains("again")
        }
        let after = XCTAttachment(string: t.app.debugDescription)
        after.name = "accessibility tree after typing"
        after.lifetime = .keepAlways
        add(after)
        XCTAssertTrue(typed, "typed text in the field: value \(String(describing: target.value)), type \(field.elementType.rawValue), inner text view \(inner.exists), focus \(String(describing: target.value(forKey: "hasKeyboardFocus")))\n\(field.debugDescription)")
        let send = t.element("composer.send")
        let holds = t.app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Hold for'"))
        XCTAssertTrue(send.waitForExistence(timeout: 5),
                      "the send button; buttons labelled Hold: \(holds.count); buttons under the window: \(t.app.windows.firstMatch.buttons.count)")
        XCTAssertTrue(send.label.hasPrefix("Hold for"), "it holds for the reset: \(send.label)")
        let now = t.element("composer.sendNowAnyway")
        XCTAssertTrue(now.waitForExistence(timeout: 5), "Send Now Anyway")
        // Hold: the prompt waits for the reset, held by the daemon.
        send.click()
        try await t.eventually("the prompt is held for the reset") {
            let s = try await t.row("web/a")?.session
            return s?.promptsQueued.contains { $0.text == "again" } == true && (s?.promptQueuedFor ?? 0) > 0
        }
        // Send Now Anyway sends despite the limit, but the prompt held for
        // its end goes first: “again”, then “now”, nothing left held.
        guard let held = try await t.row("web/a")?.session else { return XCTFail("no session") }
        target.click()
        target.typeText("now")
        XCTAssertTrue(now.waitForExistence(timeout: 5), "Send Now Anyway with text again")
        now.click()
        try await t.eventually("both went out at once", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s?.lastSummary.contains("now") == true && s?.promptsQueued.isEmpty == true
        }
        let tr: SessionTranscriptResult = try await t.api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: held.id))
        let prompts = tr.entries.filter { $0.kind == "prompt" }.map(\.text)
        XCTAssertEqual(Array(prompts.suffix(2)), ["again", "now"], "the held prompt first: \(prompts)")
    }

    /// A double-click renames a terminal's tab (hand test, App: subagents,
    /// the terminal strip), and the name survives a daemon restart.
    @MainActor
    func testTerminalRenameSurvivesRestart() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: "web/a", name: "sleeper", command: "sleep 120"))
        await t.launchSelecting("web/a")
        let tab = t.element("terminal.tab.sleeper")
        XCTAssertTrue(tab.waitForExistence(timeout: 10), "the terminal's tab in the strip")
        tab.doubleClick()
        let field = t.element("terminal.rename")
        XCTAssertTrue(field.waitForExistence(timeout: 5), "a double-click opens the rename field")
        field.typeKey("a", modifierFlags: .command)
        field.typeText("nap")
        field.typeKey(.return, modifierFlags: [])
        await t.until("the tab is called nap") { tab.exists && tab.label.hasPrefix("nap,") }
        try await t.daemon.restart()
        try await t.eventually("the daemon keeps the name") {
            let list = try await t.api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/a"))
            return list.contains { $0.name == "sleeper" && $0.title == "nap" }
        }
        await t.until("the tab is still called nap after the restart", timeout: 30) { tab.exists && tab.label.hasPrefix("nap,") }
    }
}
