import AppKit
import Foundation
import SulkyKit
import XCTest

/// The hand test's “App: chat, composer, transcript” items
/// (docs/handtest.md) that only the real window decides: the spine's
/// nodes on a turn, following the output with ⌘↑ ⌘↓ and Page Up, a code
/// block's Copy, a wide table and the sources, ⌥⌘O, the plan of plan mode,
/// an edit row's counts and a planner's trail naming the model. The
/// transcript's text is selectable: its words are read from labels and
/// values, a node's spoken label where it has one; queries that must not
/// match the cards above the composer look inside the transcript's scroll
/// view (`transcript.scroll`) only.
final class TranscriptUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Finding

    /// The first element of the window matching a predicate.
    @MainActor
    private func find(_ t: UITestApp, _ format: String, _ args: Any...) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: format, argumentArray: args)).firstMatch
    }

    /// The first element inside the transcript matching a predicate.
    @MainActor
    private func inTranscript(_ t: UITestApp, _ format: String, _ args: Any...) -> XCUIElement {
        t.element("transcript.scroll").descendants(matching: .any)
            .matching(NSPredicate(format: format, argumentArray: args)).firstMatch
    }

    /// Words in the window, as a label or a selectable Text's value.
    @MainActor
    private func text(_ t: UITestApp, _ s: String) -> XCUIElement {
        find(t, "label CONTAINS %@ OR value CONTAINS %@", s, s)
    }

    /// The labels of the transcript's fold rows, for messages.
    @MainActor
    private func folds(_ t: UITestApp) -> String {
        t.app.descendants(matching: .any).matching(identifier: "transcript.turnFold")
            .allElementsBoundByIndex.map(\.label).joined(separator: " | ")
    }

    /// The transcript's labelled elements, for messages: the first `n`.
    @MainActor
    private func shown(_ t: UITestApp, _ n: Int = 14) -> String {
        let all = t.element("transcript.scroll").descendants(matching: .any).allElementsBoundByIndex
        return all.prefix(60).map(\.label).filter { !$0.isEmpty }.prefix(n)
            .map { String($0.prefix(60)) }.joined(separator: " | ")
    }

    /// Opens a finished turn's fold row (`transcript.turnFold`) with a
    /// click in its symbol column (`clickFold`: in the VM a click on the
    /// words or the middle does not open it) and says whether it opened.
    @MainActor
    @discardableResult
    private func open(_ t: UITestApp, _ fold: XCUIElement) async -> Bool {
        if await t.clickFold(fold) { return true }
        let value = fold.exists ? "\(fold.value ?? "nil")" : "gone"
        XCTFail("a click on the fold's chevron opens it: value \(value)")
        return false
    }

    // MARK: Staging

    /// Waits until the workspace's session is in `state`.
    @MainActor
    private func waitState(_ t: UITestApp, _ ref: String, _ state: String) async throws {
        try await t.eventually("\(ref) is \(state)", timeout: 20) { try await t.row(ref)?.session?.state == state }
    }

    /// The workspace's open approval, if one waits.
    @MainActor
    private func openApproval(_ t: UITestApp, _ ref: String) async throws -> Approval? {
        guard let sid = try await t.row(ref)?.session?.id else { return nil }
        return try await t.api.call(SulkyMethods.approvalList, ApprovalListParams())
            .first { $0.sessionId == sid && $0.decision.isEmpty }
    }

    /// Answers the workspace's open approval with Allow Once over the API.
    @MainActor
    private func allowOnce(_ t: UITestApp, _ ref: String) async throws {
        try await t.eventually("\(ref) waits for an approval", timeout: 20) { try await self.openApproval(t, ref) != nil }
        guard let a = try await openApproval(t, ref) else { return }
        _ = try await t.api.call(SulkyMethods.approvalDecide, ApprovalDecideParams(id: a.id, decision: Decision.allowOnce))
    }

    // MARK: The items

    @MainActor
    func testLongPromptQueueLeavesRoomForTranscript() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        t.app.launchEnvironment["SULKY_TEST_MINIMUM_MAIN_WINDOW"] = "1"
        try await t.idle("web/a", prompt: "LONG:500", title: "Alpha")
        let ref = "web/a"
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: ref, text: "HANG"))
        try await waitState(t, ref, SessionState.running)
        for i in 1...32 {
            _ = try await t.api.call(SulkyMethods.sessionPrompt,
                                     SessionPromptParams(workspace: ref, text: "draft \(i)", afterTurn: true))
        }
        let row = try await t.row(ref)
        let session = try XCTUnwrap(row?.session)
        let queued = session.promptsQueued
        XCTAssertEqual(queued.count, 32)
        let last = try XCTUnwrap(queued.last)
        await t.launchSelecting(ref)
        let size = t.app.windows.firstMatch.frame.size
        print("Long prompt queue window: \(size.width) × \(size.height) pt")
        XCTAssertEqual(size.width, 900, accuracy: 2)
        XCTAssertLessThanOrEqual(size.height, 680)

        let transcript = t.element("transcript.scroll")
        let editor = t.element("composer.field").textViews.firstMatch
        guard await t.until("transcript and composer are usable", timeout: 10, {
            transcript.exists && transcript.frame.height > 100 && editor.isHittable
        }) else { return }
        transcript.click()
        t.app.typeKey(.upArrow, modifierFlags: .command)
        XCTAssertTrue(transcript.isHittable)
        editor.click()
        editor.typeText("unsent")
        await t.until("composer accepts a draft") { (editor.value as? String)?.contains("unsent") == true }

        let queue = t.element("queue.scroll")
        guard queue.waitForExistence(timeout: 5) else { return XCTFail("Long queue has a scroll view") }
        XCTAssertLessThanOrEqual(queue.frame.height, 113)
        let lastRow = t.element("queue.row." + last.id)
        let reached = await t.wheel(queue, deltaY: -1200) { lastRow.exists && lastRow.isHittable }
        guard reached else { return XCTFail("Can reach the last queued prompt") }
        let remove = lastRow.coordinate(withNormalizedOffset: .zero)
            .withOffset(CGVector(dx: lastRow.frame.width - 15, dy: lastRow.frame.height / 2))
        remove.click()
        try await t.eventually("last prompt removed") {
            try await t.row(ref)?.session?.promptsQueued.count == 31
        }
        for item in queued.dropLast().dropFirst(3) {
            _ = try await t.api.call(SulkyMethods.sessionUnqueue, SessionUnqueueParams(session: session.id, id: item.id))
        }
        XCTAssertTrue(queue.waitForNonExistence(timeout: 10))
        XCTAssertTrue(t.element("queue.row." + queued[0].id).isHittable)
        XCTAssertTrue(transcript.isHittable)
    }


    /// The spine on a turn (hand test, App: chat): a thought and the text
    /// after it, a failure that stays on a folded turn, a tool inside an
    /// opened fold, a call waiting for you that ends the spine with no
    /// activity line, and the activity line as the last node while the
    /// agent works.
    @MainActor
    func testSpineNodes() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "THINK", title: "Alpha")
        try await t.say("web/a", "FAIL", want: "failed")
        try await t.say("web/a", "READ:notes.md", want: "read notes.md")
        try await t.idle("web/b", title: "Beta")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/b", text: "PERMIT"))
        try await waitState(t, "web/b", SessionState.needsApproval)
        await t.launchSelecting("web/a")

        XCTAssertTrue(t.element("transcript.scroll").waitForExistence(timeout: 10), "the transcript's scroll view")
        XCTAssertTrue(text(t, "Considering the request").waitForExistence(timeout: 10), "the thought node")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: thought it through").exists, "the text node after the thought")
        XCTAssertTrue(inTranscript(t, "label BEGINSWITH[c] %@", "failed").exists,
                      "the failure node stays on its folded turn; folds: \(folds(t))")
        let readFold = find(t, "identifier == %@ AND label CONTAINS[c] %@", "transcript.turnFold", "read")
        XCTAssertTrue(readFold.waitForExistence(timeout: 5), "the READ turn's fold row; folds: \(folds(t))")
        if readFold.exists, await open(t, readFold) {
            let tool = inTranscript(t, "label CONTAINS %@ AND NOT (label BEGINSWITH 'Agent:') AND NOT (label BEGINSWITH 'You:')", "notes.md")
            XCTAssertTrue(tool.waitForExistence(timeout: 5), "the tool node in the opened fold; the transcript shows: \(shown(t))")
        }
        XCTAssertFalse(t.element("transcript.activity").exists, "no activity line once every turn ended")

        // web/b waits for an approval: the waiting call ends the spine.
        let b = t.treeRow("web/b")
        b.click()
        await t.until("web/b selected") { b.isSelected }
        XCTAssertTrue(t.element("approval.allowOnce").waitForExistence(timeout: 10), "the approval card")
        let waiting = inTranscript(t, "label CONTAINS %@", "echo hi")
        XCTAssertTrue(waiting.waitForExistence(timeout: 10), "the waiting node on the spine")
        XCTAssertFalse(t.element("transcript.activity").exists, "no activity line while the call waits for you")
        try await allowOnce(t, "web/b")
        try await waitState(t, "web/b", SessionState.awaitingInput)

        // The agent works: the activity line stands last, under its prompt.
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/b", text: "HANG"))
        let activity = t.element("transcript.activity")
        XCTAssertTrue(activity.waitForExistence(timeout: 15), "the activity line while the agent works")
        let prompt = find(t, "label == %@", "You: HANG")
        XCTAssertTrue(prompt.waitForExistence(timeout: 5), "the running turn's prompt")
        if activity.exists, prompt.exists {
            XCTAssertGreaterThanOrEqual(activity.frame.minY, prompt.frame.maxY - 1,
                                        "the activity line stands under the running turn: \(activity.frame) vs \(prompt.frame)")
        }
        _ = try await t.api.call(SulkyMethods.sessionCancel, Target(workspace: "web/b"))
        await t.until("the activity line leaves when the turn ends", timeout: 15) { !activity.exists }
    }

    /// A code block's Copy, a wide table and the sources (hand test, App:
    /// chat): an echoed message with a fenced block, an eight-column table
    /// and a list of two links at its end. Ending in sources, the row
    /// contains its children, so the code block's Copy is in reach: hovered
    /// and clicked it says Copied and puts the code on the clipboard (the
    /// system's under UI tests; what was on it is put back). The table's
    /// cells are their own texts and the row stays inside the window.
    @MainActor
    func testCodeCopyTableAndSources() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let cells = (1...8).map { "a long cell value \($0)" }
        let table = "| " + (1...8).map { "column \($0) header" }.joined(separator: " | ") + " |\n"
            + "|" + String(repeating: "---|", count: 8) + "\n"
            + "| " + cells.joined(separator: " | ") + " |"
        let prompt = "code and table\n\n```swift\nlet answer = 42\n```\n\n" + table
            + "\n\nSources:\n- [Example](https://example.com)\n- [Example Org](https://example.org)"
        try await t.idle("web/a", prompt: prompt, title: "Alpha")
        await t.launchSelecting("web/a")

        let row = find(t, "label BEGINSWITH %@", "Agent: echo: code and table")
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the echoed message")

        // The sources.
        let sources = t.element("transcript.sources")
        XCTAssertTrue(sources.waitForExistence(timeout: 5), "the Sources row under the message")
        let chips = t.app.descendants(matching: .any).matching(identifier: "transcript.source")
        XCTAssertEqual(chips.count, 2, "one chip per link")

        // The wide table.
        let cell = find(t, "label == %@ OR value == %@", cells[0], cells[0])
        XCTAssertTrue(cell.waitForExistence(timeout: 5), "a table cell as its own text")
        let window = t.app.windows.firstMatch
        if row.exists {
            XCTAssertLessThanOrEqual(row.frame.maxX, window.frame.maxX + 1,
                                     "the wide table scrolls inside the message, the row stays in the window: \(row.frame) in \(window.frame)")
        }

        // Copy.
        let copy = t.element("transcript.code.copy")
        XCTAssertTrue(copy.waitForExistence(timeout: 5), "the code block's Copy")
        guard copy.exists else { return }
        let board = NSPasteboard.general
        let before = board.string(forType: .string)
        board.clearContents()
        copy.hover()
        copy.click()
        let said = await t.holds(within: 1.4) { copy.label == "Copied" }
        XCTAssertTrue(said, "Copy says Copied once clicked: \(copy.label)")
        let copied = await t.holds(within: 3) { board.string(forType: .string)?.contains("let answer = 42") == true }
        XCTAssertTrue(copied, "the code is on the clipboard: \(board.string(forType: .string) ?? "nothing")")
        await t.until("Copied goes back to Copy", timeout: 5) { copy.label == "Copy" }
        board.clearContents()
        if let before { board.setString(before, forType: .string) }
    }

    /// ⌥⌘O (hand test, App: chat): a call with output (TOOLOUT:5) folded
    /// in its turn; the key shows every call with its output, again hides it.
    @MainActor
    func testToolOutputKey() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "TOOLOUT:5", title: "Alpha")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: output 5").waitForExistence(timeout: 10), "the turn's answer")
        let output = text(t, "out 5")
        XCTAssertFalse(output.exists, "the output is hidden before ⌥⌘O")
        t.app.typeKey("o", modifierFlags: [.command, .option])
        await t.until("⌥⌘O shows the call's output", timeout: 10) { output.exists }
        XCTAssertTrue(text(t, "out 1").exists, "the output from its first line")
        t.app.typeKey("o", modifierFlags: [.command, .option])
        await t.until("⌥⌘O again hides it", timeout: 10) { !output.exists }
    }

    /// The plan of plan mode (hand test, App: chat): PLANEXIT asks to
    /// leave plan mode with a markdown plan. The plan stands above the
    /// card behind a disclosure that opens and closes; Approve Plan lists
    /// the agent's four options; the first approves it.
    @MainActor
    func testPlanDisclosureAndApprovePlan() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "PLANEXIT"))
        try await waitState(t, "web/a", SessionState.needsApproval)
        await t.launchSelecting("web/a")

        let plan = t.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "plan: Write hi.txt")).firstMatch
        XCTAssertTrue(plan.waitForExistence(timeout: 10), "the markdown plan's disclosure")
        // The plan's lines; the card's JSON detail ends in "}", not in them.
        let line = find(t, "label ENDSWITH %@ OR value ENDSWITH %@", "Check that it reads hi.", "Check that it reads hi.")
        XCTAssertFalse(line.exists, "the plan starts closed")
        if plan.exists {
            plan.click()
            await t.until("the disclosure opens the plan") { line.exists }
            XCTAssertEqual(plan.value as? String, "expanded", "the disclosure says it is open")
            plan.click()
            await t.until("the disclosure closes the plan") { !line.exists }
        }

        let options = ["Yes, manually approve edits", "Yes, and use auto mode", "Yes, and bypass permissions", "No, keep planning"]
        for o in options {
            let b = t.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", o)).firstMatch
            XCTAssertTrue(b.waitForExistence(timeout: 5), "Approve Plan lists “\(o)”")
        }
        let first = t.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", options[0])).firstMatch
        if first.exists { first.click() }
        try await t.eventually("the plan approved into default", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s?.state == SessionState.awaitingInput && s?.lastSummary.contains("plan approved: default") == true
        }
    }

    /// An edit row's counts (hand test, App: chat): a turn that appended a
    /// line (WRITE) names its lines added once the turn ended; an edit
    /// naming several files (EDIT) names none. The rows' spoken labels
    /// carry the counts the row shows as “+n −m”.
    @MainActor
    func testEditRowCounts() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:notes.txt", title: "Alpha")
        try await t.say("web/a", "EDIT", want: "edited")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: edited").waitForExistence(timeout: 10), "the last turn's answer")
        // Both turns open, their calls shown.
        t.clickMenu("View", "Expand All Tool Output")

        let write = inTranscript(t, "label BEGINSWITH %@", "Edit notes.txt")
        XCTAssertTrue(write.waitForExistence(timeout: 10), "WRITE's edit row")
        await t.until("WRITE's edit row names its lines once the turn ended", timeout: 10) {
            write.exists && write.label.contains("added")
        }
        let edit = inTranscript(t, "label BEGINSWITH %@", "Edit notes.md")
        XCTAssertTrue(edit.waitForExistence(timeout: 10), "EDIT's edit row")
        if edit.exists {
            XCTAssertFalse(edit.label.contains("added") || edit.label.contains("removed"),
                           "an edit naming several files shows no counts: \(edit.label)")
        }
    }

    /// The step trail of a planner (hand test, App: chat): a planner
    /// (agent_workspaces = start) starts a workspace through sulky's
    /// start_workspace with the model id m1. MCPTOOL reports the call as a
    /// tool call, as a real harness does (MCPCALL only answers in words),
    /// so it stands on the trail: opened from its fold, the line names the
    /// model as its harness lists it, “Fake M1”, never by its id.
    @MainActor
    func testPlannerTrailNamesTheModel() async throws {
        var o = DaemonFixture.Options()
        o.projects[0].extra = "agent_workspaces = \"start\""
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/plan", title: "Plan the work")
        try await t.say("web/plan", #"MCPTOOL:sulky.start_workspace {"harness":"fake","model":"m1","name":"kid","prompt":"hello child"}"#, want: "mcp ok")
        try await t.eventually("web/kid started by web/plan", timeout: 20) {
            let r = try await t.row("web/kid")
            return r?.workspace.spawnedByWorkspace == "web/plan" && r?.session?.state == SessionState.awaitingInput
        }
        await t.launchSelecting("web/plan")
        let fold = t.element("transcript.turnFold")
        XCTAssertTrue(fold.waitForExistence(timeout: 10), "the start_workspace turn's fold")
        guard fold.exists, await open(t, fold) else { return }
        let line = inTranscript(t, "label CONTAINS[c] 'workspace' AND label CONTAINS 'kid' AND NOT (label BEGINSWITH 'Agent:') AND NOT (label BEGINSWITH 'You:')")
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the start_workspace call on the trail; the transcript shows: \(shown(t))")
        let named = await t.holds(within: 10) { line.exists && line.label.contains("Fake M1") }
        XCTAssertTrue(named, "the trail names the model by its display name: \(line.exists ? line.label : "no line")")
        let byID = t.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", " · m1"))
        XCTAssertEqual(byID.count, 0, "no label names the model by its id")
    }

    /// A long history at the top while the agent's output arrives: the
    /// transcript's scroll handling fed back into its lazy stack when
    /// earlier runs loaded at the top while output came in, and crashed
    /// the app. Seven runs of LONG:30; a PERMIT waits at the end, ⌘↑ goes
    /// to the top and loads earlier runs, the approval (over the API, not
    /// a prompt of yours, which would follow again) lets output arrive up
    /// there: the app stays up, New output shows, ⌘↓ follows again.
    @MainActor
    func testLongHistoryAtTheTopWhileStreaming() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)

        // Six runs of one long turn each, every one ended and replaced by
        // a new run; then the seventh, the one the window shows.
        for round in 1...6 {
            try await t.idle("web/a", prompt: "LONG:30", title: round == 1 ? "Alpha" : nil, create: round == 1)
            _ = try await t.api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
            try await t.eventually("web/a stopped after run \(round)", timeout: 20) {
                try await t.row("web/a")?.session?.isActive != true
            }
        }
        try await t.idle("web/a", prompt: "LONG:30", create: false)

        await t.launchSelecting("web/a")
        let scroll = t.element("transcript.scroll")
        XCTAssertTrue(scroll.waitForExistence(timeout: 10), "the transcript")
        let dividers = t.app.descendants(matching: .any).matching(identifier: "transcript.runDivider")
        let pill = t.element("transcript.newOutput")

        // A call waits for its approval at the end.
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "PERMIT"))
        try await t.eventually("web/a waits for an approval", timeout: 20) { try await self.openApproval(t, "web/a") != nil }

        // To the top: the earlier runs load as it comes into view. The
        // transcript takes the keys first, as a person's click would.
        scroll.click()
        t.app.typeKey(.upArrow, modifierFlags: .command)
        let loaded = await t.holds(within: 20) { dividers.count >= 2 }
        XCTAssertTrue(loaded, "earlier runs loaded at the top: \(dividers.count) run dividers")
        XCTAssertEqual(t.app.state, .runningForeground, "the app runs after the earlier runs loaded")

        // The agent's output arrives while the view stands at the top.
        try await allowOnce(t, "web/a")
        try await t.eventually("web/a ended its turn", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s?.state == SessionState.awaitingInput && s?.lastSummary.contains("permission:") == true
        }
        XCTAssertEqual(t.app.state, .runningForeground, "the app runs after output arrived at the top")
        XCTAssertTrue(pill.waitForExistence(timeout: 5), "New output shows while the view stands at the top")

        // ⌘↓ follows again.
        t.app.typeKey(.downArrow, modifierFlags: .command)
        XCTAssertTrue(pill.waitForNonExistence(timeout: 5), "⌘↓ follows again: the pill goes")
        let last = inTranscript(t, "label CONTAINS %@ OR value CONTAINS %@", "permission:", "permission:")
        let shownLast = await t.holds(within: 10) { last.exists && last.isHittable }
        XCTAssertTrue(shownLast, "the last answer is shown at the end; the transcript shows: \(shown(t))")
        XCTAssertEqual(t.app.state, .runningForeground, "the app still runs at the end")
    }

    // MARK: Coming back

    /// The transcript's rows drawn where it shows: labelled elements inside
    /// its scroll view whose frames reach into the view. None while the
    /// transcript has rows is the blank view seen after coming back to the
    /// app (2026-12-30), which stayed until the person scrolled.
    @MainActor
    private func drawn(_ t: UITestApp) -> [String] {
        let scroll = t.element("transcript.scroll")
        let view = scroll.frame
        return scroll.descendants(matching: .any).allElementsBoundByIndex
            .filter { !$0.label.isEmpty && $0.frame.height > 0 && $0.frame.intersects(view) }
            .map { String($0.label.prefix(40)) }
    }

    /// Back in the app after another app was in front, after it was hidden,
    /// and after a turn ended while it was hidden: the transcript shows its
    /// rows each time, with no scroll.
    @MainActor
    func testComingBackLeavesTheTranscriptDrawn() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let ref = "web/a"
        // Turns enough for a transcript taller than the window, each
        // folded once it ended.
        try await t.idle(ref, prompt: "LONG:40", title: "Alpha")
        for i in 1...11 { try await t.say(ref, "LONG:\(40 + i)", want: "long \(40 + i)") }
        await t.launchSelecting(ref)
        guard await t.until("the transcript draws its rows", timeout: 15, { !drawn(t).isEmpty }) else {
            return XCTFail("the transcript draws nothing at launch")
        }
        let finder = XCUIApplication(bundleIdentifier: "com.apple.finder")
        var n = 52
        for round in 1...4 {
            // Another app in front, then back.
            finder.activate()
            _ = await t.holds(within: 2) { false }
            t.app.activate()
            var shown = await t.holds(within: 3) { !drawn(t).isEmpty }
            XCTAssertTrue(shown, "round \(round): the transcript draws rows after Finder was in front")

            // Hidden (⌘H), a turn ends meanwhile, then back.
            t.app.typeKey("h", modifierFlags: .command)
            _ = await t.holds(within: 5) { t.app.state != .runningForeground }
            n += 1
            try await t.say(ref, "LONG:\(n)", want: "long \(n)")
            _ = await t.holds(within: 1) { false }
            t.app.activate()
            shown = await t.holds(within: 3) { !drawn(t).isEmpty }
            XCTAssertTrue(shown, "round \(round): the transcript draws rows after a turn ended while hidden")
            if !shown { return }
        }
    }

    /// Sends a prompt and waits for the turn's end: the session waits for
    /// input again, since a later moment than before.
    @MainActor
    private func turn(_ t: UITestApp, _ ref: String, _ text: String) async throws {
        let before = try await t.row(ref)?.session?.stateSince ?? 0
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: ref, text: text))
        try await t.eventually("\(ref): \(text) ended", timeout: 30) {
            let s = try await t.row(ref)?.session
            return s?.state == SessionState.awaitingInput && (s?.stateSince ?? 0) > before
        }
    }

    /// Back to a workspace from another one in the sidebar: its transcript
    /// shows its rows each time, with no scroll. Seen blank on 2026-12-30
    /// after switching back from a workspace with a short transcript, until
    /// the person scrolled; the turns here are of every kind a long one has
    /// (folded tool calls, edits, a subagent, headings, a plan, commands,
    /// long output, a thought), so what loads after the snapshot (history,
    /// hunks, subagents, outline) changes heights as it does there.
    @MainActor
    func testSwitchingBackLeavesTheTranscriptDrawn() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let a = "web/a", b = "web/b"
        try await t.idle(a, prompt: "LONG:40", title: "Alpha")
        for text in ["EDIT", "SUBAGENT", "HEADINGS", "PLAN:4", "CMDRUNS", "TOOLOUT:60", "THINK", "LONG:30"] {
            try await turn(t, a, text)
        }
        try await t.idle(b, prompt: "READ:beta.md", title: "Beta")
        await t.launchSelecting(a)
        guard await t.until("the transcript draws its rows", timeout: 15, { !drawn(t).isEmpty }) else {
            return XCTFail("the transcript draws nothing at launch")
        }
        let rowA = t.treeRow(a), rowB = t.treeRow(b)
        var log: [String] = []
        for (round, dwell) in [0.3, 2, 0.3, 5, 1, 0.3, 2, 0.5].enumerated() {
            rowB.click()
            // Beta's own rows: the short transcript after the long one.
            let beta = await t.holds(within: 4) { rowB.isSelected && drawn(t).contains { $0.contains("beta.md") } }
            XCTAssertTrue(beta, "round \(round + 1): Beta's rows are drawn after switching over: \(drawn(t).prefix(6))")
            _ = await t.holds(within: dwell) { false }
            rowA.click()
            // Its snapshot and what loads after it; then rows of its own in
            // view, not the dimmed ones of Beta's.
            _ = await t.holds(within: 3) { rowA.isSelected }
            _ = await t.holds(within: 1.5) { false }
            let shown = await t.holds(within: 2) {
                let rows = drawn(t)
                return !rows.isEmpty && !rows.contains { $0.contains("beta.md") }
            }
            log.append("\(round + 1) after \(dwell)s: \(shown ? "rows" : "BLANK")")
            XCTAssertTrue(shown, "round \(round + 1): the transcript draws rows after switching back: \(log)")
            if !shown { return }
        }
    }
}
