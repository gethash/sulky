import Foundation
import SulkyKit
import XCTest

/// The hand test's “App: subagents” items (docs/handtest.md) that only the
/// real window decides: the lane, the live strip and the Subagents chip
/// with a subagent of the fake agent's protocol (`SUBAGENT`), its Quick
/// Look and keys, “+n done” in a narrow column, List | Timeline, Stop
/// Subagent from the menu, the lane and the list, a subagent's approval,
/// a background subagent's report, and the terminal strip's and drawer's
/// keys (`x` and ⌘W on the strip stay on the hand test). The strip shows
/// only while a turn runs or waits, so a subagent that should stay on it
/// asks first (`PERMIT`): it waits for you until the test answers or
/// stops it.
final class SubagentUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Finding

    /// The first element of the window matching a predicate.
    @MainActor
    private func find(_ t: UITestApp, _ format: String, _ args: Any...) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: format, argumentArray: args)).firstMatch
    }

    /// Words inside an element, as a label or a selectable Text's value.
    @MainActor
    private func text(in scope: XCUIElement, _ s: String) -> XCUIElement {
        scope.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ OR value CONTAINS %@", s, s)).firstMatch
    }

    /// The labels inside an element, for messages.
    @MainActor
    private func labels(in scope: XCUIElement, _ n: Int = 30) -> String {
        // One snapshot, which throws instead of failing the test when the
        // view is redrawn under it.
        guard let root = try? scope.snapshot() else { return "(gone)" }
        var out: [String] = []
        var queue = [root]
        while !queue.isEmpty, out.count < n {
            let e = queue.removeFirst()
            let words = e.label.isEmpty ? ((e.value as? String) ?? "") : e.label
            if !words.isEmpty { out.append(String(words.prefix(70))) }
            queue += e.children
        }
        return out.joined(separator: " | ")
    }

    /// A strip tile (`subagent.strip.<id>`).
    @MainActor
    private func tileOf(_ t: UITestApp, _ a: Subagent) -> XCUIElement { t.element("subagent.strip.\(a.id)") }

    /// The lane while it shows the subagent with this task.
    @MainActor
    private func laneShows(_ t: UITestApp, _ task: String) -> XCUIElement {
        find(t, "identifier == 'subagent.lane' AND label BEGINSWITH %@", "Subagent: \(task),")
    }

    /// The Subagents popover's row of a subagent, by its task.
    @MainActor
    private func listRow(_ t: UITestApp, _ task: String, containing words: String = "") -> XCUIElement {
        // CONTAINS "" never matches.
        let p = words.isEmpty ? NSPredicate(format: "label BEGINSWITH %@", task + ", ")
            : NSPredicate(format: "label BEGINSWITH %@ AND label CONTAINS %@", task + ", ", words)
        return t.app.popovers.firstMatch.descendants(matching: .any).matching(p).firstMatch
    }

    /// The composer's text view (its identifier sits on SwiftUI's wrapper).
    @MainActor
    private func composerText(_ t: UITestApp) -> XCUIElement {
        let field = t.element("composer.field")
        let inner = field.textViews.firstMatch
        return inner.exists ? inner : field
    }

    // MARK: Staging

    /// The session's subagents (`session.subagents`).
    @MainActor
    private func subagents(_ t: UITestApp, _ ref: String = "web/a") async throws -> [Subagent] {
        try await t.api.call(SulkyMethods.sessionSubagents, Target(workspace: ref)).subagents
    }

    /// web/a (Alpha) after a first turn, then `prompt`; returns once the
    /// subagent “Survey files” waits for you with its model and calls.
    @MainActor
    private func waiting(_ prompt: String) async throws -> (UITestApp, Subagent) {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: prompt))
        var found: Subagent?
        try await t.eventually("Survey files waits for you", timeout: 20) {
            found = try await self.subagents(t).first { $0.task == "Survey files" && $0.status == SubagentStatus.waits && !$0.model.isEmpty }
            return found != nil
        }
        return (t, try XCTUnwrap(found, "the waiting subagent"))
    }

    /// Opens the Subagents chip's popover on its list (the choice of List
    /// or Timeline is the app's own setting and stays from earlier runs).
    @MainActor
    private func openList(_ t: UITestApp) async {
        let chip = t.element("header.subagents")
        XCTAssertTrue(chip.waitForExistence(timeout: 15), "the Subagents chip")
        chip.click()
        XCTAssertTrue(t.app.popovers.firstMatch.waitForExistence(timeout: 5), "the Subagents popover")
        let list = t.element("subagents.view.list")
        XCTAssertTrue(list.waitForExistence(timeout: 5), "the capsule's List")
        if !list.isSelected { list.click() }
        await t.until("the popover shows its list") { list.isSelected }
    }

    /// Waits until the subagent's status is `status` and returns the list.
    @MainActor
    @discardableResult
    private func waitStatus(_ t: UITestApp, _ a: Subagent, _ status: String, timeout: TimeInterval = 15) async throws -> [Subagent] {
        var all: [Subagent] = []
        try await t.eventually("\(a.task) is \(status)", timeout: timeout) {
            all = try await self.subagents(t)
            return all.first { $0.id == a.id }?.status == status
        }
        return all
    }

    /// Stop Subagent stopped one subagent only: that one is cancelled, the
    /// agent's session is still there and answers the stop itself.
    @MainActor
    private func stoppedOnlyThis(_ t: UITestApp, _ a: Subagent, others: [Subagent] = []) async throws {
        let all = try await waitStatus(t, a, SubagentStatus.cancelled)
        for o in others {
            XCTAssertEqual(all.first { $0.id == o.id }?.status, o.status, "\(o.task) keeps its status")
        }
        try await t.eventually("the agent answers the stop", timeout: 15) {
            try await t.row("web/a")?.session?.lastSummary.contains("subagent cancelled") == true
        }
        let s = try await t.row("web/a")?.session
        XCTAssertEqual(s?.isActive, true, "the agent's session is still there: \(String(describing: s?.state))")
    }

    // MARK: The window

    /// Window › Fill, or Window › Move & Resize › `item` (as
    /// NavigationUITests: XCUITest cannot size a window); returns the
    /// width once the frame stopped moving.
    @MainActor
    @discardableResult
    private func resize(_ t: UITestApp, _ item: String) async -> CGFloat {
        let window = t.app.windows.firstMatch
        let before = window.frame
        t.clickMenu("Window", path: item == "Fill" ? [item] : ["Move & Resize", item])
        _ = await t.holds(within: 3) { window.frame != before }
        var last = CGRect.null
        var same = 0
        _ = await t.holds(within: 5) {
            same = window.frame == last ? same + 1 : 0
            last = window.frame
            return same >= 3
        }
        return window.frame.width
    }

    /// The files sidebar closed (⌥⌘I), so the chat column has the room.
    @MainActor
    private func closeFiles(_ t: UITestApp) async {
        if t.element("files.sidebar").exists { t.app.typeKey("i", modifierFlags: [.command, .option]) }
        await t.until("the files sidebar closed") { !t.element("files.sidebar").exists }
    }

    // MARK: 1. Lane, strip and chip

    /// A subagent that reads a file and asks (hand test: run a prompt that
    /// starts subagents): its tile, its lane and its row in the Subagents
    /// list say its state, time, tools, files and model (“Fake M1”) as the
    /// daemon has them.
    @MainActor
    func testLaneStripAndChipShowTheSubagent() async throws {
        let (t, a) = try await waiting("SUBAGENT PERMIT READ:notes.md")
        XCTAssertEqual(a.model, "m1", "the subagent's model id")
        XCTAssertEqual(a.modelName, "Fake M1", "its name, which the window shows")
        XCTAssertGreaterThanOrEqual(a.tools, 2, "ls and the read")
        XCTAssertTrue(a.paths.contains { $0.hasSuffix("notes.md") }, "the file it read: \(a.paths)")
        await t.launchSelecting("web/a")

        // The strip: task, state, time and the call that asks.
        let tile = tileOf(t, a)
        XCTAssertTrue(tile.waitForExistence(timeout: 15), "its tile in the live strip: \(labels(in: t.element("subagent.strip")))")
        // Queried by its words: the tile redraws each second.
        let says = find(t, "identifier == %@ AND label BEGINSWITH 'Survey files, waits for you, ' AND label CONTAINS 'second' AND label CONTAINS 'notes.md'",
                        "subagent.strip.\(a.id)")
        XCTAssertTrue(says.waitForExistence(timeout: 10), "the tile says task, state, time and the call that asks: \(labels(in: t.element("subagent.strip")))")

        // The Subagents list: status, tools, files and model.
        await openList(t)
        let row = listRow(t, "Survey files")
        XCTAssertTrue(row.waitForExistence(timeout: 5), "its row in the list: \(labels(in: t.app.popovers.firstMatch))")
        // The model by the name its harness gives it (“Fake M1”), not its id.
        for want in ["waits for you", "\(a.tools) tools", "\(a.files.count) files", "Fake M1"] {
            let has = listRow(t, "Survey files", containing: want)
            XCTAssertTrue(has.waitForExistence(timeout: 5), "the row says \(want): \(labels(in: t.app.popovers.firstMatch))")
        }
        t.element("header.subagents").click()
        XCTAssertTrue(t.app.popovers.firstMatch.waitForNonExistence(timeout: 5), "a second click closes the popover")

        // The lane: state with its time, model and tools, the file it read.
        tile.click()
        let lane = t.element("subagent.lane")
        XCTAssertTrue(lane.waitForExistence(timeout: 10), "a click on the tile opens its lane")
        let laneSays = find(t, "identifier == 'subagent.lane' AND label BEGINSWITH 'Subagent: Survey files, waits for you · '")
        XCTAssertTrue(laneSays.waitForExistence(timeout: 5), "the lane's state and time")
        // Its meta line: “fake · Fake M1 · 2 tools · tokens not reported
        // per subagent” (queried by its words: a label read back from a
        // view the lane redraws can come back empty).
        let inLane = { (format: String, args: [Any]) in
            lane.descendants(matching: .any).matching(NSPredicate(format: format, argumentArray: args)).firstMatch
        }
        let either = "(label CONTAINS %@ OR value CONTAINS %@) AND (label CONTAINS %@ OR value CONTAINS %@)"
        let meta = inLane(either, ["tokens not reported", "tokens not reported", "· \(a.tools) tools", "· \(a.tools) tools"])
        XCTAssertTrue(meta.waitForExistence(timeout: 5), "the lane's meta line counts \(a.tools) tools: \(labels(in: lane))")
        let named = inLane(either, ["tokens not reported", "tokens not reported", "· Fake M1 ·", "· Fake M1 ·"])
        XCTAssertTrue(named.exists, "the lane names the model Fake M1: \(labels(in: lane))")
        let path = try XCTUnwrap(a.paths.first)
        XCTAssertTrue(t.element("subagent.file.\(path)").waitForExistence(timeout: 5), "the lane lists \(path): \(labels(in: lane))")
        XCTAssertTrue(text(in: lane, "list the files").exists, "the task the agent gave it")
    }

    // MARK: 2. Quick Look and the strip's keys

    /// A tile's Quick Look and the strip's keys (hand test: the strip's
    /// keys and Quick Look): a second click on a tile gives it the keys
    /// (the first opens its lane, which takes them); Space shows its Quick
    /// Look and closes it, → and ↩ open the next tile's lane, ← and ↩ the
    /// one before.
    @MainActor
    func testStripQuickLookAndKeys() async throws {
        let (t, a) = try await waiting("SUBAGENT:2 PERMIT")
        let listed = try await subagents(t)
        let quick = try XCTUnwrap(listed.first { $0.task == "Check part 1" }, "the quick subagent")
        await t.launchSelecting("web/a")
        await resize(t, "Fill")
        await closeFiles(t)
        let first = tileOf(t, a), second = tileOf(t, quick)
        XCTAssertTrue(first.waitForExistence(timeout: 15), "the waiting tile")
        XCTAssertTrue(second.waitForExistence(timeout: 5), "the finished tile beside it: \(labels(in: t.element("subagent.strip")))")
        let lane = t.element("subagent.lane")

        first.click()
        XCTAssertTrue(laneShows(t, "Survey files").waitForExistence(timeout: 10), "the first click opens its lane")
        first.click()

        // Space: Quick Look, and Space again closes it.
        let look = t.element("subagent.quicklook")
        t.app.typeKey(" ", modifierFlags: [])
        XCTAssertTrue(look.waitForExistence(timeout: 5), "Space on the focused tile shows its Quick Look")
        if look.exists {
            XCTAssertTrue(find(t, "identifier == 'subagent.quicklook' AND label CONTAINS 'Survey files'").exists, "Quick Look of the tile")
            t.app.typeKey(" ", modifierFlags: [])
            XCTAssertTrue(look.waitForNonExistence(timeout: 5), "Space again closes Quick Look")
        }

        // → ↩: the next tile's lane; ← ↩: back.
        first.click()
        t.app.typeKey(.rightArrow, modifierFlags: [])
        t.app.typeKey(.return, modifierFlags: [])
        XCTAssertTrue(laneShows(t, "Check part 1").waitForExistence(timeout: 10), "→ and ↩ open the next tile's lane: \(labels(in: lane, 3))")
        second.click()
        t.app.typeKey(.leftArrow, modifierFlags: [])
        t.app.typeKey(.return, modifierFlags: [])
        XCTAssertTrue(laneShows(t, "Survey files").waitForExistence(timeout: 10), "← and ↩ open the tile before: \(labels(in: lane, 3))")
        await resize(t, "Return to Previous Size")
    }

    // MARK: 3. “+n done” in a narrow column

    /// Three quick subagents that ended and one that waits (hand test: in
    /// a narrow chat column finished tiles fold into “+n done”): narrow,
    /// the waiting tile stays and the finished ones that do not fit fold
    /// into “+n done”, which opens the Subagents list.
    @MainActor
    func testNarrowColumnFoldsFinishedTiles() async throws {
        let (t, a) = try await waiting("SUBAGENT:4 PERMIT")
        let quick = try await subagents(t).filter { $0.task.hasPrefix("Check part ") }
        XCTAssertEqual(quick.count, 3, "three quick subagents: \(quick.map(\.task))")
        await t.launchSelecting("web/a")
        let width = await resize(t, "Left")
        let more = t.element("subagent.strip.more")
        await t.until("narrow (\(Int(width))): finished tiles fold into +n done: \(labels(in: t.element("subagent.strip")))") { more.exists }
        XCTAssertTrue(tileOf(t, a).exists, "the waiting tile stays")
        let shown = quick.filter { tileOf(t, $0).exists }.count
        let folded = Int(more.label.split(separator: " ").first ?? "") ?? 0
        XCTAssertEqual(shown + folded, 3, "tiles \(shown) and “\(more.label)” add up to the three that ended")
        XCTAssertTrue(more.label.hasSuffix("more subagents done, show all") || more.label == "1 more subagent done, show all", more.label)
        more.click()
        XCTAssertTrue(listRow(t, "Check part 1").waitForExistence(timeout: 5), "+n done opens the Subagents list: \(labels(in: t.app.popovers.firstMatch))")
        await resize(t, "Return to Previous Size")
    }

    // MARK: 4. List | Timeline

    /// The Subagents popover's capsule (hand test: List | Timeline and
    /// `L`): Timeline shows the turn on its axis with the legend, List the
    /// rows; `L` switches while the popover has the keys.
    @MainActor
    func testListAndTimeline() async throws {
        let (t, _) = try await waiting("SUBAGENT PERMIT")
        await t.launchSelecting("web/a")
        await openList(t)
        let list = t.element("subagents.view.list"), timeline = t.element("subagents.view.timeline")
        let legend = text(in: t.app.popovers.firstMatch, "bar: from start to end")
        XCTAssertTrue(listRow(t, "Survey files").exists, "the list's row")
        timeline.click()
        await t.until("Timeline is chosen") { timeline.isSelected && !list.isSelected }
        XCTAssertTrue(legend.waitForExistence(timeout: 5), "the timeline's legend: \(labels(in: t.app.popovers.firstMatch))")
        XCTAssertTrue(text(in: t.app.popovers.firstMatch, "Survey files").exists, "the timeline's row of the subagent")

        t.app.typeKey("l", modifierFlags: [])
        await t.until("`L` switches back to the list") { list.isSelected && !timeline.isSelected }
        t.app.typeKey("l", modifierFlags: [])
        await t.until("`L` again shows the timeline") { timeline.isSelected }

        // Back to the list: the choice stays for the next run.
        list.click()
        await t.until("List is chosen again") { list.isSelected }
        XCTAssertTrue(listRow(t, "Survey files").waitForExistence(timeout: 5), "the list's row again")
    }

    // MARK: 5. Stop Subagent

    /// Workspace › Stop Subagent on the lane's subagent (hand test: Stop
    /// Subagent, ⇧⌘.): only it is cancelled; the quick one stays done and
    /// the agent is still there. The key itself, ⇧⌘., is
    /// InputItemsUITests.testStopSubagentByShiftCommandPeriod's (on the VM's
    /// German layout ⇧. is “:”, and a ⌘. that arrives without ⇧ would
    /// cancel the turn instead).
    @MainActor
    func testStopSubagentFromTheMenu() async throws {
        let (t, a) = try await waiting("SUBAGENT:2 PERMIT")
        let listed = try await subagents(t)
        let quick = try XCTUnwrap(listed.first { $0.task == "Check part 1" }, "the quick subagent")
        XCTAssertEqual(quick.status, SubagentStatus.done)
        await t.launchSelecting("web/a")
        let tile = tileOf(t, a)
        XCTAssertTrue(tile.waitForExistence(timeout: 15), "the waiting tile")
        tile.click()
        XCTAssertTrue(t.element("subagent.lane").waitForExistence(timeout: 10), "its lane")
        t.clickMenu("Workspace", "Stop Subagent")
        try await stoppedOnlyThis(t, a, others: [quick])
    }

    /// The lane's foot button (hand test: Stop Subagent, the lane's foot).
    @MainActor
    func testStopSubagentFromTheLane() async throws {
        let (t, a) = try await waiting("SUBAGENT PERMIT")
        await t.launchSelecting("web/a")
        let tile = tileOf(t, a)
        XCTAssertTrue(tile.waitForExistence(timeout: 15), "the waiting tile")
        tile.click()
        let stop = t.element("subagent.stop")
        XCTAssertTrue(stop.waitForExistence(timeout: 10), "Stop Subagent in the lane's foot: \(labels(in: t.element("subagent.lane")))")
        stop.click()
        try await stoppedOnlyThis(t, a)
        XCTAssertTrue(stop.waitForNonExistence(timeout: 10), "the button goes once it ended")
    }

    /// `x` in the Subagents list on the selected row (hand test: Stop
    /// Subagent, `x` in the list).
    @MainActor
    func testStopSubagentWithXInTheList() async throws {
        let (t, a) = try await waiting("SUBAGENT PERMIT")
        await t.launchSelecting("web/a")
        await openList(t)
        XCTAssertTrue(t.element("subagents.stop").waitForExistence(timeout: 5), "the selected row can be stopped: \(labels(in: t.app.popovers.firstMatch))")
        t.app.typeKey("x", modifierFlags: [])
        try await stoppedOnlyThis(t, a)
    }

    // MARK: 6. A subagent's approval

    /// A subagent asks (hand test: “waits for you” in the group and in the
    /// inbox): its head on the trail says it waits and stays folded (a
    /// subagent starts folded, also while it runs or waits), the inbox row
    /// names the subagent; Allow Once lets it finish, and it stays folded.
    @MainActor
    func testApprovalWaitsInGroupAndInboxThenFolds() async throws {
        // READ: a call of its own that only an open branch shows.
        let (t, a) = try await waiting("SUBAGENT PERMIT READ:probe.md")
        await t.launchSelecting("web/a")
        // Queried by label, never held: the transcript redraws the head
        // while it works.
        let head = { (format: String) in
            self.find(t, "label BEGINSWITH 'Subagent, Survey files' AND " + format)
        }
        let waits = head("label CONTAINS 'waits for you'")
        XCTAssertTrue(waits.waitForExistence(timeout: 15), "its head on the trail says it waits for you")
        // Folded: its calls stay inside. The head is a group to XCUITest,
        // which drops its “collapsed” value, so it is told by what it hides
        // (a folded head still shows its last words below it).
        // Its read call, not the prompt that asked for it (“READ:probe.md”).
        let scroll = t.element("transcript.scroll")
        let readCall = { scroll.descendants(matching: .any).matching(NSPredicate(format:
            "(label CONTAINS 'probe.md' OR value CONTAINS 'probe.md') AND NOT (label CONTAINS 'READ:' OR value CONTAINS 'READ:')")).firstMatch }
        XCTAssertFalse(readCall().exists, "folded while it waits: '\(readCall().label)' at \(readCall().frame), head at \(waits.frame)")
        // A click on the chevron opens it on its calls, another folds it
        // again (a click on the task opens the lane).
        let chevron = { head("label CONTAINS 'waits for you'").coordinate(withNormalizedOffset: CGVector(dx: 0.99, dy: 0.5)) }
        chevron().click()
        XCTAssertTrue(readCall().waitForExistence(timeout: 5), "open on its calls: \(labels(in: scroll))")
        chevron().click()
        await t.until("folded again", timeout: 5) { !readCall().exists }
        let inbox = t.element("inbox.row.web/a")
        XCTAssertTrue(inbox.waitForExistence(timeout: 10), "web/a in the inbox")
        XCTAssertTrue(find(t, "identifier == 'inbox.row.web/a' AND label CONTAINS 'subagent'").waitForExistence(timeout: 5),
                      "the inbox row names the subagent: \(labels(in: inbox, 3))")

        let allow = t.element("approval.allowOnce")
        XCTAssertTrue(allow.waitForExistence(timeout: 10), "the approval card")
        allow.click()
        try await waitStatus(t, a, SubagentStatus.done)
        // Folded: its head says done and is closed, or the agent's own run
        // after it (“subagent done”) closed the whole turn, head and all
        // (a finished turn's fold does not open under XCUITest).
        let any = head("TRUEPREDICATE"), done = head("label CONTAINS 'done'"), inside = readCall()
        await t.until("folded once done", timeout: 15) { !any.exists || (done.exists && !inside.exists) }
        if !any.exists { print("SubagentUITests: the subagent's head went into its folded turn") }
    }

    // MARK: 7. A background subagent's report

    /// A background subagent (hand test: its report is its own last
    /// message, not the launch acknowledgement): the daemon's report and
    /// its lane say “3 files”, and the lane shows no acknowledgement.
    @MainActor
    func testBackgroundReportIsItsLastMessage() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "SUBAGENT ASYNC READ:notes.md"))
        var done: Subagent?
        try await t.eventually("the background subagent done", timeout: 20) {
            done = try await self.subagents(t).first { $0.status == SubagentStatus.done }
            return done != nil
        }
        let a = try XCTUnwrap(done)
        XCTAssertEqual(a.report, "3 files", "the report is its last message")
        await t.launchSelecting("web/a")
        await openList(t)
        let row = listRow(t, "Survey files")
        XCTAssertTrue(row.waitForExistence(timeout: 5), "its row: \(labels(in: t.app.popovers.firstMatch))")
        row.click()
        let lane = t.element("subagent.lane")
        XCTAssertTrue(lane.waitForExistence(timeout: 10), "a click on its row opens its lane")
        XCTAssertTrue(text(in: lane, "3 files").waitForExistence(timeout: 10), "the lane shows its report: \(labels(in: lane))")
        XCTAssertFalse(text(in: lane, "Async agent launched").exists, "not the launch acknowledgement: \(labels(in: lane))")
    }

    // MARK: 8. The terminal strip

    /// web/a with three running terminals; the strip has the keys (⌃⇥
    /// from the composer). Returns the tabs' names left to right.
    @MainActor
    private func stripFocused(_ t: UITestApp) async throws -> [String] {
        try await t.idle("web/a", title: "Alpha")
        let names = ["one", "two", "three"]
        for name in names {
            _ = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: "web/a", name: name, command: "sleep 120"))
        }
        await t.launchSelecting("web/a")
        for name in names {
            XCTAssertTrue(t.element("terminal.tab.\(name)").waitForExistence(timeout: 10), "the tab \(name)")
        }
        let order = names.sorted { t.element("terminal.tab.\($0)").frame.minX < t.element("terminal.tab.\($1)").frame.minX }
        let text = composerText(t)
        XCTAssertTrue(text.waitForExistence(timeout: 10), "the composer")
        await t.focusTerminalStrip(from: text)
        return order
    }

    /// `e` on the ring's tab: that tab gives way to the rename field,
    /// which Esc drops; returns the tab's name (nil: no field, the strip
    /// did not have the keys).
    @MainActor
    private func ring(_ t: UITestApp, _ names: [String]) async -> String? {
        let rename = t.element("terminal.rename")
        t.app.typeKey("e", modifierFlags: [])
        guard await t.holds(within: 5, { rename.exists }) else { return nil }
        let name = names.first { !t.element("terminal.tab.\($0)").exists }
        t.escape()
        await t.until("Esc drops the rename") { !rename.exists }
        return name
    }

    /// The terminal strip's keys (hand test: ⌃⇥ into it, ← →, `e`): ⌃⇥
    /// from the composer gives the strip the keys, `e` renames the tab
    /// with the ring (its tab gives way to the field), ← → move the ring,
    /// a name typed into the field stays with the daemon. `x` and ⌘W are
    /// InputItems2UITests.testTerminalStripXAndCommandWClose's.
    @MainActor
    func testTerminalStripKeys() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let order = try await stripFocused(t)
        let start = await ring(t, order)
        XCTAssertNotNil(start, "after ⌃⇥ `e` renames the tab with the ring")
        guard let start, let i = order.firstIndex(of: start) else { return }
        let step = i < order.count - 1 ? 1 : -1
        t.app.typeKey(step > 0 ? .rightArrow : .leftArrow, modifierFlags: [])
        let moved = await ring(t, order)
        XCTAssertEqual(moved, order[i + step], "\(step > 0 ? "→" : "←") moves the ring from \(start) (order \(order))")
        t.app.typeKey(step > 0 ? .leftArrow : .rightArrow, modifierFlags: [])
        let back = await ring(t, order)
        XCTAssertEqual(back, start, "\(step > 0 ? "←" : "→") moves it back")

        // `e` and a name: the tab is called so, the daemon keeps it.
        let rename = t.element("terminal.rename")
        t.app.typeKey("e", modifierFlags: [])
        XCTAssertTrue(rename.waitForExistence(timeout: 5), "`e` opens the field")
        rename.typeKey("a", modifierFlags: .command)
        rename.typeText("renamed")
        rename.typeKey(.return, modifierFlags: [])
        XCTAssertTrue(find(t, "identifier == %@ AND label BEGINSWITH 'renamed,'", "terminal.tab.\(start)").waitForExistence(timeout: 10),
                      "the tab is called renamed")
        try await t.eventually("the daemon keeps the name") {
            try await t.api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/a")).contains { $0.name == start && $0.title == "renamed" }
        }
    }

    // MARK: 9. The drawer

    /// The drawer (hand test: ⌃`, ⌘K clears, ⌃⇥ switches tabs), opened
    /// with ⌃` on the US layout (on the VM's German one the key does not
    /// arrive): ⌘K in the terminal clears it instead of opening the
    /// palette, ⌃⇥ shows the next terminal. Option typing is
    /// InputItems2UITests'; whether ⌘K clears the screen is the hand
    /// test's (the terminal's text is not in the tree).
    @MainActor
    func testDrawerClearsAndSwitchesTabs() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        for name in ["one", "two"] {
            _ = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: "web/a", name: name, command: "printf 'out%s\\n' -\(name); sleep 120"))
        }
        await t.launchSelecting("web/a")
        XCTAssertTrue(t.element("terminal.tab.one").waitForExistence(timeout: 10), "the strip's tabs")
        try await t.withUSLayout(self) { t.app.typeKey("`", modifierFlags: .control) }
        // The drawer slides open: a query in the middle of it fails at once
        // ("Failed to get matching snapshot"), where the menu item left the
        // drawer time to settle.
        try await Task.sleep(for: .seconds(1))
        // The terminal's own view is not in the tree under XCUITest: the
        // selected tab says which one shows.
        let strip = t.element("foot.strip")
        let tabs = ["one", "two"].map { t.element("terminal.tab.\($0)") }
        let shown = { ["one", "two"].first { t.element("terminal.tab.\($0)").isSelected } }
        await t.until("the drawer opens on a terminal") { strip.exists && strip.frame.height > 100 && shown() != nil }
        guard let first = shown() else { return }
        XCTAssertTrue(tabs.allSatisfy(\.exists), "both tabs in the drawer's bar")
        // A click in the terminal gives it the keys.
        strip.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7)).click()

        // ⌘K: the screen clears (when its text can be read), no palette.
        let mark = text(in: strip, "out-\(first)")
        let readable = await t.holds(within: 5) { mark.exists }
        t.app.typeKey("k", modifierFlags: .command)
        if readable {
            await t.until("⌘K clears the screen") { !mark.exists }
        } else {
            print("SubagentUITests: the terminal's text is not readable; ⌘K checked by the palette staying shut")
        }
        let palette = find(t, "label == %@", "Command palette")
        let opened = await t.holds(within: 2) { palette.exists }
        XCTAssertFalse(opened, "⌘K in the drawer does not open the palette")
        if palette.exists { t.escape() }

        // ⌃⇥: the next terminal, and again back.
        t.app.typeKey(.tab, modifierFlags: .control)
        await t.until("⌃⇥ shows the other terminal: \(String(describing: shown()))") { shown().map { $0 != first } ?? false }
        t.app.typeKey(.tab, modifierFlags: .control)
        await t.until("⌃⇥ again comes back to \(first)") { shown() == first }
    }
}
