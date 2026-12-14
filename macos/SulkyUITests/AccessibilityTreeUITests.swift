import Foundation
import SulkyKit
import XCTest

/// The whole accessibility tree reads without crashing the app. An
/// accessibility label set on the transcript's selectable Text (the
/// agent's words) made SwiftUI resolve it through AppKit, which asked the
/// label again until the stack overflowed: the window tour crashed at the
/// first query after the header chips' popovers, VoiceOver could have too.
final class AccessibilityTreeUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    /// The window tour's session: web/a after two turns with the agent's
    /// words, an edit and a subagent; web/b waiting for an approval.
    @MainActor
    private func staged(selecting ref: String = "web/a") async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        o.forge = true
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:notes.txt PLAN:3 TOOLOUT:4 EDIT", title: "Alpha")
        try await t.say("web/a", "READ:notes.txt SUBAGENT", want: "subagent")
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/b", prompt: "PERMIT"))
        try await t.eventually("web/b asks", timeout: 20) {
            try await t.row("web/b")?.session?.state == SessionState.needsApproval
        }
        await t.launchSelecting(ref)
        return t
    }

    /// Reads every element: an identifier nothing has makes the query ask
    /// each element for its identifier and title.
    @MainActor
    private func readAll(_ t: UITestApp, _ when: String) {
        XCTAssertFalse(t.element("no.such.element").exists, when)
        XCTAssertGreaterThan(t.app.descendants(matching: .any).count, 0, when)
        XCTAssertEqual(t.app.state, .runningForeground, "the app still runs \(when)")
    }

    /// Opens a chip's popover and closes it (Esc, else a second click:
    /// Esc from XCUITest does not always reach it).
    @MainActor
    private func popover(_ t: UITestApp, _ id: String) async {
        let chip = t.element(id)
        guard chip.waitForExistence(timeout: 15) else { return XCTFail(id) }
        let popover = t.app.popovers.firstMatch
        chip.click()
        XCTAssertTrue(popover.waitForExistence(timeout: 5), "\(id) opens its popover")
        t.escape()
        let closed = await t.holds(within: 3) { !popover.exists }
        if !closed { chip.click() }
        _ = await t.holds(within: 3) { !popover.exists }
    }

    @MainActor
    func testTreeReadsAfterChipPopoversAndMenu() async throws {
        let t = try await staged()
        XCTAssertTrue(t.element("header.subagents").waitForExistence(timeout: 15), "web/a's header with its chips")
        readAll(t, "with the transcript")
        // The tour's order: Agent, Run, Subagents, then a menu.
        t.app.typeKey("i", modifierFlags: .command)
        XCTAssertTrue(t.app.popovers.firstMatch.waitForExistence(timeout: 5), "⌘I opens the Agent popover")
        t.app.typeKey("i", modifierFlags: .command)
        _ = await t.holds(within: 3) { !t.app.popovers.firstMatch.exists }
        await popover(t, "header.run")
        await popover(t, "header.subagents")
        readAll(t, "after the chips' popovers")
        t.clickMenu("Workspace", "Rename…")
        XCTAssertTrue(t.element("header.rename").waitForExistence(timeout: 5), "Rename… opens the field")
        t.escape()
        readAll(t, "after the menu")
        // An unfolded turn: its tools, output and plan read too.
        let fold = t.element("transcript.turnFold")
        XCTAssertTrue(fold.exists, "a folded turn")
        fold.click()
        readAll(t, "with a turn unfolded")
    }

    /// An open ask card: web/b waits for an approval (Run a command, with
    /// the command in a code block, Deny and Allow Once). Its label sits on
    /// a card that holds selectable Text, like the transcript's spine row.
    @MainActor
    func testTreeReadsWithAnOpenAskCard() async throws {
        let t = try await staged(selecting: "web/b")
        XCTAssertTrue(t.element("approval.allowOnce").waitForExistence(timeout: 15), "web/b's approval card is open")
        readAll(t, "with the ask card open")
        t.clickMenu("Workspace", "Rename…")
        XCTAssertTrue(t.element("header.rename").waitForExistence(timeout: 5), "Rename… opens the field")
        t.escape()
        readAll(t, "after the menu with the ask card open")
        XCTAssertTrue(t.element("approval.allowOnce").exists, "the card stays")
    }
}
