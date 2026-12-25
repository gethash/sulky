import AppKit
import Foundation
import SulkyKit
import XCTest

/// The hand test's Plan window items (docs/guide/app.md, “Reading a plan”)
/// as the real window decides them: what opens it (and that nothing opens
/// it by itself), its keys 1–4, Esc and ⌘W, Send Back with Reason…, ⌘C
/// with nothing selected, ⌘O, the confirmation of a mode that stops
/// asking, the read-only line after the decision and Antigravity's foot.
/// PLANEXIT is Claude's Approve Plan (the plan “Write hi.txt”), PLANFILE
/// Antigravity's plan file, written on this machine. What happened is read
/// back over the API.
final class PlanWindowUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    static let title = "Write hi.txt"
    static let markdown = "# Write hi.txt\n\n1. Write hi.txt with one line.\n2. Check that it reads hi."

    // MARK: Finding

    /// The Plan window of the PLANEXIT plan (its title is the plan's).
    @MainActor
    private func planWindow(_ t: UITestApp, _ title: String = PlanWindowUITests.title) -> XCUIElement {
        t.app.windows.matching(NSPredicate(format: "title == %@", title)).firstMatch
    }

    /// An element of the Plan window by identifier (the card above the
    /// composer uses the same identifiers for its options).
    @MainActor
    private func inPlan(_ w: XCUIElement, _ id: String) -> XCUIElement {
        w.descendants(matching: .any).matching(identifier: id).firstMatch
    }

    /// The read-only foot after the decision, by what it says (a window's
    /// identifier covers the foot's own).
    @MainActor
    private func line(_ w: XCUIElement, _ start: String) -> XCUIElement {
        w.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", start)).firstMatch
    }

    /// The workspace's plan approval, open or decided.
    @MainActor
    private func approvals(_ t: UITestApp, _ ref: String) async throws -> [Approval] {
        guard let sid = try await t.row(ref)?.session?.id else { return [] }
        return try await t.api.call(SulkyMethods.approvalList, ApprovalListParams(all: true, session: sid))
            .filter { $0.toolKind == "switch_mode" }.sorted { $0.requestedAt < $1.requestedAt }
    }

    @MainActor
    private func waitState(_ t: UITestApp, _ ref: String, _ state: String) async throws {
        try await t.eventually("\(ref) is \(state)", timeout: 20) { try await t.row(ref)?.session?.state == state }
    }

    // MARK: Staging

    /// `web/a` (Alpha) asking to leave plan mode with a plan, its window
    /// selected; the Approve Plan card on screen, no Plan window.
    @MainActor
    private func asking(_ o: DaemonFixture.Options = DaemonFixture.Options(), ref: String = "web/a", prompt: String = "PLANEXIT") async throws -> UITestApp {
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle(ref, title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: ref, text: prompt))
        try await waitState(t, ref, SessionState.needsApproval)
        await t.launchSelecting(ref)
        XCTAssertTrue(t.element("approval.readPlan").waitForExistence(timeout: 10), "the Approve Plan card with Read Plan")
        return t
    }

    /// Opens the window from the card and waits for it.
    @MainActor
    private func openFromCard(_ t: UITestApp) -> XCUIElement {
        let w = planWindow(t)
        t.element("approval.readPlan").click()
        XCTAssertTrue(w.waitForExistence(timeout: 10), "Read Plan opens the Plan window")
        XCTAssertTrue(inPlan(w, "plan.option.1").waitForExistence(timeout: 10), "the window's foot with the options")
        return w
    }

    // MARK: Opening

    /// A plan arriving opens nothing; Read Plan on the card, Space on the
    /// focused card, ⌃⌘P and the plan line each open the one window
    /// (the same one again), ⌘W closes it.
    @MainActor
    func testOpensOnlyWhenAskedFor() async throws {
        let t = try await asking()
        let w = planWindow(t)
        // Nothing opened by itself: the plan has been on the card for a while.
        try await Task.sleep(for: .seconds(2))
        XCTAssertFalse(w.exists, "no Plan window before Read Plan")
        XCTAssertEqual(t.app.windows.count, 1, "only the main window")

        // The card's button.
        t.element("approval.readPlan").click()
        XCTAssertTrue(w.waitForExistence(timeout: 10), "the card's Read Plan opens the window")
        XCTAssertTrue(inPlan(w, "plan.body").waitForExistence(timeout: 10), "the plan's text")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(w.waitForNonExistence(timeout: 5), "⌘W closes it")

        // ⌃⌘P (Workspace › Read Plan).
        t.app.windows.matching(NSPredicate(format: "identifier BEGINSWITH 'main'")).firstMatch.click()
        t.app.typeKey("p", modifierFlags: [.command, .control])
        XCTAssertTrue(w.waitForExistence(timeout: 10), "⌃⌘P opens the window")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(w.waitForNonExistence(timeout: 5))

        // Space with the card focused: the key of the card's scope. Before the
        // transcript's plan row is clicked: Space in the transcript is its own.
        t.app.windows.matching(NSPredicate(format: "identifier BEGINSWITH 'main'")).firstMatch.click()
        t.app.typeKey(" ", modifierFlags: [])
        XCTAssertTrue(w.waitForExistence(timeout: 10), "Space on the Approve Plan card opens the window")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(w.waitForNonExistence(timeout: 5))

        // The plan row at the end of the transcript (the turn has not ended: under its work).
        let line = t.element("plan.readPlan")
        XCTAssertTrue(line.waitForExistence(timeout: 5), "the plan row's Read Plan")
        line.click()
        XCTAssertTrue(w.waitForExistence(timeout: 10), "the plan row's Read Plan opens the window")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(w.waitForNonExistence(timeout: 5))

        // The Plan chip in the header: “Plan to approve” while the card is open.
        let chip = t.element("header.plan")
        XCTAssertTrue(chip.waitForExistence(timeout: 5), "the Plan chip")
        chip.click()
        XCTAssertTrue(w.waitForExistence(timeout: 10), "the Plan chip opens the window")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(w.waitForNonExistence(timeout: 5))

        let open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "reading decided nothing")
    }

    /// The card never takes focus, so Space and 1–4 reach it from anywhere
    /// in the main window while no text field has the cursor (issue #75):
    /// in the composer they are text; from an empty spot of the transcript
    /// (a view that leaves Space alone, heard at the end of the window's
    /// chain) and from an agent's message (read-only text that would
    /// swallow it, heard before) Space opens the plan and 1 picks.
    @MainActor
    func testCardKeysReachFromAnywhereButTheComposer() async throws {
        let t = try await asking()
        let w = planWindow(t)
        let field = t.element("composer.field")
        let inner = field.textViews.firstMatch
        let composer = inner.exists ? inner : field

        // The composer: text.
        composer.click()
        let focused = await t.holds(within: 5) { (composer.value(forKey: "hasKeyboardFocus") as? Bool) == true }
        XCTAssertTrue(focused, "the composer has the cursor")
        composer.typeText(" 1")
        let typed = await t.holds(within: 5) { ((composer.value as? String) ?? "") == " 1" }
        XCTAssertTrue(typed, "Space and 1 are text in the composer: \(String(describing: composer.value))")
        XCTAssertFalse(w.waitForExistence(timeout: 2), "Space in the composer opens no Plan window")
        var open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "1 in the composer decided nothing")

        // An empty spot of the transcript, below the last entry.
        let scroll = t.element("transcript.scroll")
        XCTAssertTrue(scroll.waitForExistence(timeout: 5))
        scroll.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.95)).click()
        let left = await t.holds(within: 5) { (composer.value(forKey: "hasKeyboardFocus") as? Bool) != true }
        XCTAssertTrue(left, "the click took the cursor out of the composer")
        t.app.typeKey(" ", modifierFlags: [])
        XCTAssertTrue(w.waitForExistence(timeout: 10), "Space from the transcript opens the Plan window")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(w.waitForNonExistence(timeout: 5))

        // An agent's message: a click in its text (the main window is key
        // again once the Plan window closed).
        // A message row is one accessibility element; its words start 17 pt
        // in (SelectionUITests). Selecting a word gives its text the keys.
        let message = t.app.descendants(matching: .any)
            .matching(NSPredicate(format: "label BEGINSWITH %@", "Agent: echo: hello")).firstMatch
        XCTAssertTrue(message.waitForExistence(timeout: 10), "the agent's first answer")
        let word = message.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: 18, dy: 10))
        word.click(forDuration: 0.2, thenDragTo: word.withOffset(CGVector(dx: 30, dy: 0)))
        t.app.typeKey(" ", modifierFlags: [])
        XCTAssertTrue(w.waitForExistence(timeout: 10), "Space from an agent's message opens the Plan window")
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(w.waitForNonExistence(timeout: 5))
        open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "reading decided nothing")

        // 1 from the same place picks the first option.
        t.app.typeKey("1", modifierFlags: [])
        try await t.eventually("1 from the transcript approved the plan", timeout: 20) {
            try await self.approvals(t, "web/a").last?.decision == Decision.allowOnce
        }
    }

    /// A row inside the transcript that uses Space keeps it while a plan
    /// waits: Space on a focused fold row toggles the fold and opens no
    /// Plan window (issue #75).
    @MainActor
    func testFoldRowKeepsSpaceWhileAPlanWaits() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "READ:notes.md", title: "Alpha")
        try await t.say("web/a", "hello again", want: "hello again")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "PLANEXIT"))
        try await waitState(t, "web/a", SessionState.needsApproval)
        await t.launchSelecting("web/a")
        XCTAssertTrue(t.element("approval.readPlan").waitForExistence(timeout: 10), "the Approve Plan card")
        let fold = t.element("transcript.turnFold")
        XCTAssertTrue(fold.waitForExistence(timeout: 10), "the first turn's fold row")
        guard fold.exists else { return }
        let expanded = { (fold.value as? String) == "expanded" }
        // A click on the chevron toggles it and gives the row the keys.
        let was = expanded()
        let clicked = await t.clickFold(fold)
        // The fold click itself does not reach the row in the VM right now
        // (InputItemsUITests.testFoldRowOpensOnClick fails the same way,
        // before any key): without it the row never has the keys.
        if clicked == was {
            throw XCTSkip("a click on the fold's chevron does not toggle it in this environment")
        }
        t.app.typeKey(" ", modifierFlags: [])
        await t.until("Space on the fold row toggles it back") { expanded() == was }
        XCTAssertFalse(planWindow(t).waitForExistence(timeout: 2), "Space on the fold row opens no Plan window")
        let open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "nothing decided")
    }

    // MARK: Deciding

    /// 1 picks the first option (the agent leaves plan mode); the foot
    /// then is the read-only line and the plan line says how it ended.
    @MainActor
    func testKeyOneApprovesAndTheWindowGoesReadOnly() async throws {
        let t = try await asking()
        let w = openFromCard(t)
        XCTAssertTrue(inPlan(w, "plan.option.1").exists && inPlan(w, "plan.option.4").exists, "four options")
        t.app.typeKey("1", modifierFlags: [])
        try await t.eventually("the agent left plan mode", timeout: 20) {
            try await t.row("web/a")?.session?.lastSummary.contains("plan approved: default") == true
        }
        let decided = line(w, "Approved:")
        XCTAssertTrue(decided.waitForExistence(timeout: 10), "the foot is one line once decided")
        XCTAssertTrue(decided.label.hasPrefix("Approved: Yes, manually approve edits"), "the line says how it ended: \(decided.label)")
        XCTAssertFalse(inPlan(w, "plan.option.1").exists, "no options any more")
        XCTAssertTrue(inPlan(w, "plan.body").exists, "the plan stays readable")
        // The plan line of the main window stays, with its outcome.
        let record = try await approvals(t, "web/a").last
        XCTAssertEqual(record?.decision, Decision.allowOnce)
        let line = t.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "The agent's plan: Write hi.txt")).firstMatch
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the plan line stays after the decision")
    }

    /// Esc and ⌘W close the window and decide nothing: the approval stays
    /// open, the card still stands.
    @MainActor
    func testEscAndCommandWCloseWithoutDeciding() async throws {
        let t = try await asking()
        let w = openFromCard(t)
        t.app.typeKey(.escape, modifierFlags: [])
        XCTAssertTrue(w.waitForNonExistence(timeout: 5), "Esc closes the window")
        var open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "Esc decided nothing")
        let again = openFromCard(t)
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(again.waitForNonExistence(timeout: 5), "⌘W closes the window")
        open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "⌘W decided nothing")
        let state = try await t.row("web/a")?.session?.state
        XCTAssertEqual(state, SessionState.needsApproval)
        XCTAssertTrue(t.element("approval.readPlan").exists, "the card still asks")
    }

    // MARK: Send Back

    /// x (and ⌥⌘⌫) turn the foot into the reason field. Without words
    /// Send Back is off and ↩ sends nothing; Esc cancels; with words the
    /// approval is rejected and the words arrive as the agent's next prompt.
    @MainActor
    func testSendBackWithAReason() async throws {
        let t = try await asking()
        let w = openFromCard(t)
        let field = inPlan(w, "plan.reason")
        t.app.typeKey("x", modifierFlags: [])
        XCTAssertTrue(field.waitForExistence(timeout: 5), "x opens the reason field")
        let send = inPlan(w, "plan.confirmSendBack")
        XCTAssertTrue(send.waitForExistence(timeout: 5) && !send.isEnabled, "Send Back asks for words first")
        // The cursor is in the field at once: typing turns Send Back on.
        t.app.typeText("draft")
        let on = await t.holds(within: 5) { send.isEnabled }
        XCTAssertTrue(on, "typed words reach the field: Send Back turns on")
        t.app.typeKey("a", modifierFlags: .command)
        t.app.typeKey(.delete, modifierFlags: [])
        let off = await t.holds(within: 5) { !send.isEnabled }
        XCTAssertTrue(off, "emptied again: Send Back is off")
        t.app.typeKey(.return, modifierFlags: [])
        try await Task.sleep(for: .seconds(1))
        XCTAssertTrue(field.exists, "↩ with an empty field sends nothing")
        var open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "still open")
        t.app.typeKey(.escape, modifierFlags: [])
        XCTAssertTrue(field.waitForNonExistence(timeout: 5), "Esc cancels the field")
        XCTAssertTrue(w.exists, "…and leaves the window open")

        t.app.typeKey(.delete, modifierFlags: [.command, .option])
        XCTAssertTrue(field.waitForExistence(timeout: 5), "⌥⌘⌫ opens it too")
        t.app.typeText("Keep it to one file.")
        let typed = await t.holds(within: 5) { send.isEnabled }
        XCTAssertTrue(typed, "the field has the keys after ⌥⌘⌫: Send Back turns on")
        XCTAssertTrue(send.waitForExistence(timeout: 5) && send.isEnabled, "Send Back with words")
        t.app.typeKey(.return, modifierFlags: [])
        try await t.eventually("the approval was rejected", timeout: 20) {
            try await self.approvals(t, "web/a").last?.decision == Decision.rejectOnce
        }
        open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, Decision.rejectOnce)
        guard let sid = try await t.row("web/a")?.session?.id else { return XCTFail("no session") }
        try await t.eventually("the reason reached the agent as a prompt", timeout: 30) {
            let tr: SessionTranscriptResult = try await t.api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: sid))
            return tr.entries.contains { $0.kind == "prompt" && $0.text == "Keep it to one file." }
        }
        let decided = line(w, "Sent back:")
        XCTAssertTrue(decided.waitForExistence(timeout: 10), "the foot reads sent back")
        XCTAssertTrue(decided.label.hasPrefix("Sent back:"), "\(decided.label)")
        XCTAssertTrue(decided.label.contains("Keep it to one file."), "with the words: \(decided.label)")
    }

    // MARK: Copy and open

    /// ⌘C with nothing selected copies the whole plan's Markdown.
    @MainActor
    func testCommandCCopiesThePlan() async throws {
        let t = try await asking()
        let w = openFromCard(t)
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString("sentinel", forType: .string)
        w.click()
        t.app.typeKey("c", modifierFlags: .command)
        let copied = await t.holds(within: 5) { pb.string(forType: .string) != "sentinel" }
        XCTAssertTrue(copied, "⌘C changed the pasteboard: \(pb.string(forType: .string) ?? "nil")")
        XCTAssertEqual(pb.string(forType: .string), Self.markdown, "the whole plan's Markdown")
        // The toolbar's Copy Plan does the same.
        pb.clearContents()
        pb.setString("sentinel", forType: .string)
        let button = inPlan(w, "plan.copy")
        XCTAssertTrue(button.waitForExistence(timeout: 5), "Copy Plan in the toolbar")
        button.click()
        let again = await t.holds(within: 5) { pb.string(forType: .string) == Self.markdown }
        XCTAssertTrue(again, "Copy Plan: \(pb.string(forType: .string) ?? "nil")")
    }

    /// Options whose `[editor]` is a stand-in command (name `zed`) or, with
    /// `found: false`, Xcode, which the test daemon cannot find: the editor
    /// the app offers does not depend on the machine the test runs on.
    private func editorOptions(found: Bool = true, _ options: DaemonFixture.Options = DaemonFixture.Options()) throws -> DaemonFixture.Options {
        var o = options
        if found {
            let dir = NSTemporaryDirectory() + "sulky-uitest-editor-" + UUID().uuidString.prefix(8)
            try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            let script = dir + "/zed"
            try "#!/bin/sh\n".write(toFile: script, atomically: true, encoding: .utf8)
            chmod(script, 0o755)
            o.extraConfig = "[editor]\nname = \"zed\"\ncommand = \"\(script)\"\n"
        } else {
            o.extraConfig = "[editor]\nname = \"xcode\"\n"
        }
        return o
    }

    /// ⌘O and Open in <editor> show only for a plan whose file is known
    /// (and on this machine): Claude's plan of the fake agent has none.
    @MainActor
    func testOpenInEditorOnlyWithAFile() async throws {
        let t = try await asking(try editorOptions())
        let w = openFromCard(t)
        XCTAssertFalse(inPlan(w, "plan.openInEditor").exists, "no Open in Zed without a plan file")
        XCTAssertFalse(openInEditorItem(t, "Open in Zed").isEnabled, "the menu item is off in a Plan window without a file")
        t.app.typeKey(.escape, modifierFlags: [])
    }

    /// Workspace › Open in <editor>, its menu opened; `title` is what it
    /// reads now (“Open in Zed”, or “Open in Editor” while none is found).
    @MainActor
    private func openInEditorItem(_ t: UITestApp, _ title: String) -> XCUIElement {
        let item = t.menuBarItem("Workspace")
        XCTAssertTrue(item.waitForExistence(timeout: 5), "the Workspace menu")
        item.click()
        let open = item.menuItems[title].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 5), "Workspace › \(title)")
        return open
    }

    // MARK: Guarded projects

    /// In a project that asks (approvals = "ask"), the options that turn
    /// approvals off confirm in the Plan window: the alert shows there,
    /// Cancel keeps the plan waiting, Continue switches the mode.
    @MainActor
    func testGuardedProjectConfirmsInThePlanWindow() async throws {
        var o = DaemonFixture.Options()
        o.projects[0].approvals = "ask"
        o.harnessExtra = "ask_mode = \"default\"\nask_modes = [\"default\", \"plan\"]"
        let t = try await asking(o)
        let w = openFromCard(t)
        // The notes come from the options' kinds (Claude's ids name no mode).
        // A static text's words are its value on macOS, not its label.
        let note = w.staticTexts.matching(NSPredicate(format: "value CONTAINS %@ OR label CONTAINS %@", "approvals off – asks to confirm", "approvals off – asks to confirm")).firstMatch
        let said = note.waitForExistence(timeout: 10)
        let notes = w.staticTexts.matching(NSPredicate(format: "value CONTAINS 'approvals' OR label CONTAINS 'approvals'")).allElementsBoundByIndex.map { "\($0.label)|\(String(describing: $0.value))" }
        XCTAssertTrue(said, "Auto and Bypass say they turn approvals off and confirm; the window says: \(notes)")
        // 2: Auto.
        t.app.typeKey("2", modifierFlags: [])
        let alert = w.sheets.firstMatch
        XCTAssertTrue(alert.waitForExistence(timeout: 10), "the confirmation shows in the Plan window")
        let cancel = alert.buttons["Cancel"].firstMatch
        XCTAssertTrue(cancel.exists, "Cancel")
        cancel.click()
        XCTAssertTrue(alert.waitForNonExistence(timeout: 5), "Cancel closes the alert")
        var open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.decision, "", "Cancel decided nothing")
        // 3: Bypass, confirmed.
        t.app.typeKey("3", modifierFlags: [])
        XCTAssertTrue(alert.waitForExistence(timeout: 10), "the confirmation again")
        let confirm = alert.buttons.matching(NSPredicate(format: "label != 'Cancel'")).firstMatch
        XCTAssertTrue(confirm.exists, "the confirming button")
        confirm.click()
        try await t.eventually("the agent switched to bypass", timeout: 20) {
            try await t.row("web/a")?.session?.lastSummary.contains("plan approved: bypassPermissions") == true
        }
        open = try await approvals(t, "web/a").last
        XCTAssertEqual(open?.optionId, "exit-plan-bypass")
        XCTAssertTrue(line(w, "Approved:").waitForExistence(timeout: 10), "the window is read-only afterwards")
    }

    // MARK: Antigravity

    /// Antigravity asks nothing: the foot says it waits for the reply, no
    /// option bar; Reply… (p) puts the cursor in the workspace's composer.
    @MainActor
    func testAntigravityPlanHasNoOptionsAndRepliesInTheComposer() async throws {
        var o = try editorOptions()
        o.extraHarnesses = ["antigravity": [:]]
        o.projects = [DaemonFixture.Project(id: "g", harness: "antigravity", repos: ["g"])]
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("g/a", prompt: "PLANFILE:1", title: "Alpha")
        await t.launchSelecting("g/a")
        let line = t.element("plan.readPlan")
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the plan line offers Read Plan")
        let w = planWindow(t, "Add --verbose")
        line.click()
        XCTAssertTrue(w.waitForExistence(timeout: 10), "the Plan window")
        XCTAssertTrue(inPlan(w, "plan.reply").waitForExistence(timeout: 10), "Reply… in the foot")
        XCTAssertFalse(inPlan(w, "plan.option.1").exists, "no option bar")
        XCTAssertFalse(inPlan(w, "plan.sendBack").exists, "no Send Back")
        // The fake agent wrote the file on this machine: ⌘O opens it.
        XCTAssertTrue(inPlan(w, "plan.openInEditor").waitForExistence(timeout: 10), "Open in Zed for the plan's file")
        XCTAssertTrue(openInEditorItem(t, "Open in Zed").isEnabled, "Workspace › Open in Zed is on")
        t.app.typeKey(.escape, modifierFlags: [])
        // p: the main window comes forward with the composer focused.
        t.app.typeKey("p", modifierFlags: [])
        let field = t.element("composer.field")
        let inner = field.textViews.firstMatch
        let target = inner.exists ? inner : field
        let focused = await t.holds(within: 10) { (target.value(forKey: "hasKeyboardFocus") as? Bool) == true }
        XCTAssertTrue(focused, "Reply… focuses the composer")
        target.typeText("looks good")
        let typed = await t.holds(within: 5) { ((target.value as? String) ?? "").contains("looks good") }
        XCTAssertTrue(typed, "typing reaches the composer: \(String(describing: target.value))")
        XCTAssertTrue(w.exists, "the Plan window stays")
    }

    /// No editor found: the plan's button is left out, and the Workspace
    /// item stays, named “Open in Editor” and off.
    @MainActor
    func testNoEditorLeavesNoButtonAndTurnsTheItemOff() async throws {
        var o = try editorOptions(found: false)
        o.extraHarnesses = ["antigravity": [:]]
        o.projects = [DaemonFixture.Project(id: "g", harness: "antigravity", repos: ["g"])]
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("g/a", prompt: "PLANFILE:1", title: "Alpha")
        await t.launchSelecting("g/a")
        let line = t.element("plan.readPlan")
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the plan line offers Read Plan")
        let w = planWindow(t, "Add --verbose")
        line.click()
        XCTAssertTrue(w.waitForExistence(timeout: 10), "the Plan window")
        XCTAssertTrue(inPlan(w, "plan.reply").waitForExistence(timeout: 10), "Reply… in the foot")
        XCTAssertFalse(inPlan(w, "plan.openInEditor").exists, "no button without an editor, though the plan has a file")
        XCTAssertFalse(openInEditorItem(t, "Open in Editor").isEnabled, "Workspace › Open in Editor is off")
        t.app.typeKey(.escape, modifierFlags: [])
    }
}
