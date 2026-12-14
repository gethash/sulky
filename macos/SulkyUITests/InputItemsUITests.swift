import Foundation
import SulkyKit
import XCTest

/// Hand test items (docs/handtest.md) that need input the VM delivers
/// only in a particular way: Esc on a popover, Esc Esc, keys with
/// brackets, `/` and `.` (the VM's layout is German; `withUSLayout`), a
/// click on a fold row, hover, the scroll wheel. The helpers and what was
/// measured are in UITestInput.swift.
final class InputItemsUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Finding

    @MainActor
    private func find(_ t: UITestApp, _ format: String, _ args: Any...) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: format, argumentArray: args)).firstMatch
    }

    /// The view the toolbar's capsule shows.
    @MainActor
    private func shownView(_ t: UITestApp) -> String? {
        let bar = t.app.windows.firstMatch.toolbars.firstMatch
        for name in ["Inbox", "Board", "Git", "Activity"] {
            let s = bar.radioButtons[name].firstMatch
            if s.exists, s.isSelected || (s.value as? Int) == 1 || (s.value as? NSNumber)?.intValue == 1 { return name }
        }
        return nil
    }

    @MainActor
    private func expectView(_ t: UITestApp, _ view: String, after what: String) async {
        if await t.holds(within: 5, { self.shownView(t) == view }) { return }
        XCTFail("\(what): \(view) [shows \(shownView(t) ?? "none")]")
    }

    // MARK: Keys on the US layout

    /// ⇧⌘] / ⇧⌘[ step through the views and ⌘[ goes back (hand test,
    /// guide/app.md), typed as keys on the US layout.
    @MainActor
    func testViewKeysWithBrackets() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        await expectView(t, "Inbox", after: "launch")
        try await t.withUSLayout(self) {
            for (next, view) in [(true, "Board"), (true, "Git"), (false, "Board"), (false, "Inbox"), (false, "Activity")] {
                t.app.typeKey(next ? "]" : "[", modifierFlags: [.command, .shift])
                await expectView(t, view, after: next ? "⇧⌘]" : "⇧⌘[")
            }
            // Back (⌘[) through what showed.
            t.app.typeKey("2", modifierFlags: .command)
            await expectView(t, "Board", after: "⌘2")
            t.app.typeKey("[", modifierFlags: .command)
            await expectView(t, "Activity", after: "⌘[ from the Board")
        }
    }

    /// ⌘/ shows the key overlay and hides it again (hand test, guide/app.md).
    @MainActor
    func testKeyOverlayByCommandSlash() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let overlay = t.element("help.overlay")
        try await t.withUSLayout(self) {
            t.app.typeKey("/", modifierFlags: .command)
            XCTAssertTrue(overlay.waitForExistence(timeout: 5), "⌘/ shows the key overlay")
            t.app.typeKey("/", modifierFlags: .command)
            XCTAssertTrue(overlay.waitForNonExistence(timeout: 5), "⌘/ again hides it")
        }
    }

    /// ⇧⌘. stops the subagent whose lane is open (hand test: Stop
    /// Subagent): only it is cancelled, the agent's session goes on.
    @MainActor
    func testStopSubagentByShiftCommandPeriod() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "SUBAGENT PERMIT"))
        var found: Subagent?
        try await t.eventually("Survey files waits for you", timeout: 20) {
            found = try await t.api.call(SulkyMethods.sessionSubagents, Target(workspace: "web/a")).subagents
                .first { $0.task == "Survey files" && $0.status == SubagentStatus.waits }
            return found != nil
        }
        let a = try XCTUnwrap(found)
        await t.launchSelecting("web/a")
        let tile = t.element("subagent.strip.\(a.id)")
        XCTAssertTrue(tile.waitForExistence(timeout: 15), "the waiting tile")
        tile.click()
        XCTAssertTrue(t.element("subagent.lane").waitForExistence(timeout: 10), "its lane")
        try await t.withUSLayout(self) {
            t.app.typeKey(".", modifierFlags: [.command, .shift])
            try await t.eventually("the subagent is cancelled", timeout: 15) {
                try await t.api.call(SulkyMethods.sessionSubagents, Target(workspace: "web/a")).subagents
                    .first { $0.id == a.id }?.status == SubagentStatus.cancelled
            }
        }
        let s = try await t.row("web/a")?.session
        XCTAssertEqual(s?.isActive, true, "the agent's session is still there: \(String(describing: s?.state))")
    }

    // MARK: Esc

    /// Esc Esc in the composer opens Rewind (hand test, guide/app.md).
    @MainActor
    func testRewindByEscEsc() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:a.txt", title: "Alpha")
        try await t.say("web/a", "WRITE:b.txt", want: "wrote b.txt")
        await t.launchSelecting("web/a")
        // Rewind… is on once the history loaded.
        let bar = t.menuBarItem("Workspace")
        let ready = await t.holds(within: 15) {
            bar.click()
            let item = bar.menuItems["Rewind…"].firstMatch
            let on = item.waitForExistence(timeout: 3) && item.isEnabled
            t.escape()
            return on
        }
        XCTAssertTrue(ready, "Workspace › Rewind… is on")
        let field = t.element("composer.field")
        XCTAssertTrue(field.waitForExistence(timeout: 10), "the composer")
        let text = field.textViews.firstMatch.exists ? field.textViews.firstMatch : field
        let sheet = t.app.sheets.firstMatch
        XCTAssertFalse(sheet.exists, "no sheet before")
        text.click()
        t.escEsc(in: text)
        XCTAssertTrue(sheet.waitForExistence(timeout: 5), "Esc Esc opens the Rewind sheet")
        XCTAssertTrue(sheet.buttons["Cancel"].exists, "the Rewind sheet's Cancel")
        sheet.buttons["Cancel"].click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 5), "Cancel closes it")
    }

    /// Esc closes a chip's popover (hand test, open-points), the Started
    /// chip's too (concept): the planner `web/plan` with a run script, a
    /// workspace its agent started and a subagent shows the Agent, Run,
    /// Subagents and Started chips. The files sidebar is closed so the
    /// header has room for every chip (else the last fold into “+n”).
    @MainActor
    func testEscClosesChipPopovers() async throws {
        var o = DaemonFixture.Options()
        o.projects[0].extra = "agent_workspaces = \"start\""
        o.projects[0].run = "sleep 60"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/plan", title: "Plan the work")
        try await t.say("web/plan", #"MCPCALL:sulky.start_workspace {"name":"kid1","prompt":"hello kid"}"#, want: "mcp ok")
        try await t.eventually("web/kid1 started", timeout: 20) {
            try await t.row("web/kid1")?.session?.state == SessionState.awaitingInput
        }
        try await t.say("web/plan", "SUBAGENT", want: "subagent")
        await t.launchSelecting("web/plan")
        let files = t.element("files.sidebar")
        if files.waitForExistence(timeout: 3) {
            t.app.typeKey("i", modifierFlags: [.command, .option])
            XCTAssertTrue(files.waitForNonExistence(timeout: 5), "⌥⌘I closes the files sidebar")
        }
        let popover = t.app.popovers.firstMatch
        // Each popover takes the keys when it opens, so Esc reaches it.
        for id in ["header.subagents", "header.started", "header.agent", "header.run"] {
            let chip = t.element(id)
            guard chip.waitForExistence(timeout: 15) else {
                XCTFail("the chip \(id) (+n: \(t.element("header.more").exists))")
                continue
            }
            XCTAssertFalse(popover.exists, "no popover before \(id)")
            chip.click()
            guard popover.waitForExistence(timeout: 5) else {
                XCTFail("\(id) opens its popover")
                continue
            }
            // Esc once the popover stands still, as a person would press it.
            _ = await t.settled(popover)
            t.pressEscape(on: popover)
            let closed = popover.waitForNonExistence(timeout: 3)
            XCTAssertTrue(closed, "Esc closes \(id)'s popover")
            if !closed {
                chip.click()
                _ = popover.waitForNonExistence(timeout: 3)
            }
        }
    }

    // MARK: The pointer

    /// A click opens a finished turn's fold row (hand test, App: chat), and
    /// with the row clicked → and ← open and close it. A click on the
    /// chevron and one on the row's words both toggle it (the transcript's
    /// selectable text must not take the click).
    @MainActor
    func testFoldRowOpensOnClick() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "READ:notes.md", title: "Alpha")
        try await t.say("web/a", "hello again", want: "hello again")
        await t.launchSelecting("web/a")
        let fold = t.element("transcript.turnFold")
        XCTAssertTrue(fold.waitForExistence(timeout: 10), "the first turn's fold row")
        guard fold.exists else { return }
        let expanded = { (fold.value as? String) == "expanded" }
        let tool = t.element("transcript.scroll").descendants(matching: .any)
            .matching(NSPredicate(format: "label CONTAINS 'notes.md' AND NOT (label BEGINSWITH 'Agent:') AND NOT (label BEGINSWITH 'You:')")).firstMatch
        XCTAssertFalse(expanded(), "the fold starts closed")

        // The chevron.
        let opened = await t.clickFold(fold)
        XCTAssertTrue(opened, "a click on the chevron opens the fold")
        XCTAssertTrue(tool.waitForExistence(timeout: 5), "the read shows in the opened fold")
        // The row has the keys now.
        t.app.typeKey(.leftArrow, modifierFlags: [])
        await t.until("← closes it") { !expanded() }
        t.app.typeKey(.rightArrow, modifierFlags: [])
        await t.until("→ opens it") { expanded() }
        let closed = await t.clickFold(fold)
        XCTAssertFalse(closed, "a click on the chevron closes it again")

        // Its words.
        fold.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: 60, dy: fold.frame.height / 2)).click()
        let byWords = await t.holds(within: 3) { expanded() }
        XCTAssertTrue(byWords, "a click on the row's words opens the fold")
    }

    /// A code block's Copy shows on hover (hand test, App: chat): dim at
    /// rest, ink under the pointer, dim again when it leaves.
    @MainActor
    func testCodeCopyShowsOnHover() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "code\n\n```swift\nlet answer = 42\n```\n\nSources:\n- [Example](https://example.com)", title: "Alpha")
        await t.launchSelecting("web/a")
        let copy = t.element("transcript.code.copy")
        XCTAssertTrue(copy.waitForExistence(timeout: 10), "the code block's Copy")
        guard copy.exists else { return }
        let away = t.element("header.agent")
        let rest = await t.settled(copy)
        let changed = await t.hoverChange(copy, away: away)
        XCTAssertGreaterThan(changed, 20, "Copy changes under the pointer (\(changed) pixels)")
        away.hover()
        let back = await t.holds(within: 3) { UITestApp.pixelsChanged(rest, copy.screenshot()) == 0 }
        XCTAssertTrue(back, "Copy is as at rest once the pointer left")
    }

    /// Following the output (hand test, open-points): the scroll wheel
    /// lets go, output that arrives then shows “New output”; ⌘↓ follows
    /// again and the pill goes; ⌘↑ goes to the top. (Page Up did not
    /// scroll the transcript in the VM at all and stays on the hand test.)
    @MainActor
    func testWheelLetsGoOfFollowing() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let filler = (1...120).map { "filler line \($0) of the long answer" }.joined(separator: "\n")
        try await t.idle("web/a", prompt: filler, title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "PERMIT:3"))
        try await t.eventually("web/a asks", timeout: 20) { try await t.row("web/a")?.session?.state == SessionState.needsApproval }
        await t.launchSelecting("web/a")
        let scroll = t.element("transcript.scroll")
        XCTAssertTrue(scroll.waitForExistence(timeout: 10), "the transcript")
        let bar = scroll.scrollBars.firstMatch
        let position = { (bar.value as? NSNumber)?.doubleValue ?? -1 }
        await t.until("the transcript opens at its end (\(position()))") { bar.exists && position() > 0.99 }
        let pill = t.element("transcript.newOutput")
        XCTAssertFalse(pill.exists, "no New output while following")

        // More output: answer the open ask, the next one arrives.
        let answer = {
            let sid = try await t.row("web/a")?.session?.id
            try await t.eventually("an open ask") {
                try await t.api.call(SulkyMethods.approvalList, ApprovalListParams()).contains { $0.sessionId == sid && $0.decision.isEmpty }
            }
            let open = try await t.api.call(SulkyMethods.approvalList, ApprovalListParams()).first { $0.sessionId == sid && $0.decision.isEmpty }
            if let open { _ = try await t.api.call(SulkyMethods.approvalDecide, ApprovalDecideParams(id: open.id, decision: Decision.allowOnce)) }
        }

        // Wheel from a transcript that stands still (layout of the lazy
        // list and the scroll to its end done), and again if the event
        // was lost.
        _ = await t.stable { position() }
        let up = await t.wheel(scroll, deltaY: 400) { position() < 0.99 }
        XCTAssertTrue(up, "the wheel scrolled up (\(position()))")
        try await answer()
        XCTAssertTrue(pill.waitForExistence(timeout: 10), "New output shows once let go")

        t.app.typeKey(.downArrow, modifierFlags: .command)
        XCTAssertTrue(pill.waitForNonExistence(timeout: 5), "⌘↓ follows again: the pill goes")
        await t.until("⌘↓ at the end (\(position()))") { position() > 0.99 }
        try await answer()
        let shown = await t.holds(within: 3) { pill.exists }
        XCTAssertFalse(shown, "following again: no pill when output arrives")
        await t.until("still at the end (\(position()))") { position() > 0.99 }

        // ⌘↑ is the transcript's only while the keys are not in a text
        // field: with the composer focused it moves the caret there (⌘↓
        // goes on from its end, which is why that step needs no click). Who
        // has the keys here depends on how the asks came and went, so the
        // transcript takes them first, as a person's click would.
        scroll.click()
        t.app.typeKey(.upArrow, modifierFlags: .command)
        let focus = t.app.descendants(matching: .any).matching(NSPredicate(format: "hasKeyboardFocus == true")).allElementsBoundByIndex.map { "\($0.elementType.rawValue) \($0.identifier)" }
        await t.until("⌘↑ at the top (\(position()); keyboard focus on \(focus))") { position() < 0.01 }
    }
}
