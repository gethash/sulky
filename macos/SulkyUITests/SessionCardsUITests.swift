import AppKit
import Foundation
import SulkyKit
import XCTest

/// The hand test's “App: chat, composer, transcript” items
/// (docs/handtest.md) about the cards above the composer, the Rewind and
/// Restore sheets and the composer's keys, as only the real window decides
/// them: the stalled card's Nudge… and Cancel Turn, the handoff card's
/// Copy and Reclaim and the locked composer, Rewind's three ways and New
/// Run before turn 1 (not for a fork), the Restore sheet's place picker
/// and branch field, an MCP tool's approval card, the `@` list and ⇧⇥ ⌃⇥.
/// What happened is read back over the API.
final class SessionCardsUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Finding

    /// The first element of the window matching a predicate.
    @MainActor
    private func find(_ t: UITestApp, _ format: String, _ args: Any...) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: format, argumentArray: args)).firstMatch
    }

    /// Words inside `scope`, as a label or a selectable Text's value.
    @MainActor
    private func words(_ scope: XCUIElement, _ s: String) -> XCUIElement {
        scope.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ OR value CONTAINS %@", s, s)).firstMatch
    }

    /// The composer's text view: the identifier sits on SwiftUI's wrapper.
    @MainActor
    private func composerText(_ t: UITestApp) -> XCUIElement {
        let field = t.element("composer.field")
        let inner = field.textViews.firstMatch
        return inner.exists ? inner : field
    }

    @MainActor
    private func value(_ e: XCUIElement) -> String { e.exists ? (e.value as? String) ?? "" : "" }

    // MARK: Staging

    @MainActor
    private func waitState(_ t: UITestApp, _ ref: String, _ state: String, timeout: TimeInterval = 20) async throws {
        try await t.eventually("\(ref) is \(state)", timeout: timeout) { try await t.row(ref)?.session?.state == state }
    }

    /// The workspace's open approval, if one waits.
    @MainActor
    private func openApproval(_ t: UITestApp, _ ref: String) async throws -> Approval? {
        guard let sid = try await t.row(ref)?.session?.id else { return nil }
        return try await t.api.call(SulkyMethods.approvalList, ApprovalListParams())
            .first { $0.sessionId == sid && $0.decision.isEmpty }
    }

    @MainActor
    private func history(_ t: UITestApp, _ ref: String) async throws -> SessionContextHistoryResult {
        try await t.api.call(SulkyMethods.sessionContextHistory, Target(workspace: ref))
    }

    /// The workspace's first repo folder (where the fake agent writes).
    @MainActor
    private func worktree(_ t: UITestApp, _ ref: String) async throws -> String {
        let path = try await t.row(ref)?.workspace.repos.first?.path
        return try XCTUnwrap(path, "\(ref)'s repo folder")
    }

    /// `web/a` (Alpha) started without a prompt, so its files are saved
    /// before the first one (`before_first`), then two turns: WRITE:a.txt
    /// and WRITE:b.txt. Waits for the snapshot after turn 1, which Files
    /// Only and Both go back to.
    @MainActor
    private func twoTurns() async throws -> (UITestApp, Session) {
        let t = try await UITestApp()
        t.stopAfter(self)
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/a"))
        try await waitState(t, "web/a", SessionState.awaitingInput)
        try await t.retitle("web/a", "Alpha")
        try await t.say("web/a", "WRITE:a.txt", want: "wrote a.txt")
        try await t.say("web/a", "WRITE:b.txt", want: "wrote b.txt")
        try await t.eventually("two turns, files saved before the first", timeout: 15) {
            let h = try await self.history(t, "web/a")
            return h.turns.count == 2 && h.beforeFirst
        }
        let first = try await history(t, "web/a").turns.sorted { $0.seq < $1.seq }[0].seq
        try await t.eventually("the snapshot after turn 1", timeout: 15) {
            _ = try await t.api.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: "web/a", scope: DiffScope.turn, turn: first))
            return true
        }
        let session = try await t.row("web/a")?.session
        let s = try XCTUnwrap(session)
        return (t, s)
    }

    // MARK: Rewind

    /// Workspace › Rewind… (Esc Esc is InputItemsUITests'): the item is
    /// on once the session's history loaded, so it is tried until the
    /// sheet shows.
    @MainActor
    private func openRewind(_ t: UITestApp) async -> XCUIElement {
        let sheet = t.app.sheets.firstMatch
        for _ in 0..<6 {
            let bar = t.menuBarItem("Workspace")
            guard bar.waitForExistence(timeout: 5) else { break }
            bar.click()
            let item = bar.menuItems["Rewind…"].firstMatch
            if item.waitForExistence(timeout: 5), item.isEnabled {
                item.click()
                if sheet.waitForExistence(timeout: 5) { return sheet }
            } else {
                t.escape()
            }
        }
        XCTFail("Workspace › Rewind… opens the sheet")
        return sheet
    }

    /// The sheet's turn rows: its buttons other than the actions.
    @MainActor
    private func rewindRows(_ sheet: XCUIElement) -> [XCUIElement] {
        let actions = ["Cancel", "Conversation Only", "Files Only", "Both", "New Run"]
        return sheet.buttons.allElementsBoundByIndex.filter { !actions.contains($0.label) }
    }

    /// The turn row whose words say `turn <n> · …`.
    @MainActor
    private func rewindRow(_ t: UITestApp, _ sheet: XCUIElement, turn n: Int) async -> XCUIElement? {
        _ = await t.holds(within: 10) { self.rewindRows(sheet).contains { $0.label.contains("turn \(n) ·") } }
        return rewindRows(sheet).first { $0.label.contains("turn \(n) ·") }
    }

    /// The Rewind sheet (hand test, App: chat): the turns listed newest
    /// first with their files; Conversation Only on turn 2 forks the
    /// conversation (a new session forked from the old one) and leaves
    /// the files as they are.
    @MainActor
    func testRewindListsTurnsAndConversationOnlyForks() async throws {
        let (t, before) = try await twoTurns()
        let wt = try await worktree(t, "web/a")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: wrote b.txt").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        let two = await rewindRow(t, sheet, turn: 2)
        let one = await rewindRow(t, sheet, turn: 1)
        let labels = rewindRows(sheet).map(\.label)
        XCTAssertNotNil(two, "turn 2 is listed: \(labels)")
        XCTAssertNotNil(one, "turn 1 is listed (its files were saved before it): \(labels)")
        if let two {
            XCTAssertTrue(two.label.contains("WRITE:b.txt"), "turn 2 with its prompt: \(two.label)")
            XCTAssertTrue(two.label.contains("turn 2 · 1 file"), "turn 2 with its file: \(two.label)")
            if let one { XCTAssertLessThan(two.frame.minY, one.frame.minY, "newest first") }
            two.click()
        }
        let conversation = sheet.buttons["Conversation Only"]
        XCTAssertTrue(conversation.waitForExistence(timeout: 5), "Conversation Only for turn 2")
        conversation.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 20), "the sheet closes")
        try await t.eventually("a new session forked from the old one", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s != nil && s?.id != before.id && s?.forkedFrom == before.id
        }
        XCTAssertTrue(FileManager.default.fileExists(atPath: wt + "/b.txt"), "the files stay: b.txt is there")
        let kept = try await t.row("web/a-before-rewind")
        XCTAssertNil(kept, "no files kept aside")
    }

    /// Files Only on turn 2 (hand test, App: chat): the files go back to
    /// after turn 1 (b.txt gone, a.txt there), the files as they were go
    /// to `a-before-rewind`, the conversation stays the same session.
    @MainActor
    func testRewindFilesOnly() async throws {
        let (t, before) = try await twoTurns()
        let wt = try await worktree(t, "web/a")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: wrote b.txt").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        (await rewindRow(t, sheet, turn: 2))?.click()
        let files = sheet.buttons["Files Only"]
        XCTAssertTrue(files.waitForExistence(timeout: 5), "Files Only")
        await t.until("Files Only is on") { files.isEnabled }
        files.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 20), "the sheet closes")
        try await t.eventually("b.txt goes back", timeout: 20) { !FileManager.default.fileExists(atPath: wt + "/b.txt") }
        XCTAssertTrue(FileManager.default.fileExists(atPath: wt + "/a.txt"), "a.txt from turn 1 stays")
        try await t.eventually("the files as they were in web/a-before-rewind", timeout: 20) {
            try await t.row("web/a-before-rewind") != nil
        }
        let s = try await t.row("web/a")?.session
        XCTAssertEqual(s?.id, before.id, "the conversation stays the same session")
    }

    /// Both on turn 2 (hand test, App: chat): a new session forked from the
    /// old one and the files back as after turn 1.
    @MainActor
    func testRewindBoth() async throws {
        let (t, before) = try await twoTurns()
        let wt = try await worktree(t, "web/a")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: wrote b.txt").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        (await rewindRow(t, sheet, turn: 2))?.click()
        let both = sheet.buttons["Both"]
        XCTAssertTrue(both.waitForExistence(timeout: 5), "Both")
        both.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 20), "the sheet closes")
        try await t.eventually("a new session forked from the old one", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s != nil && s?.id != before.id && s?.forkedFrom == before.id
        }
        try await t.eventually("b.txt goes back", timeout: 20) { !FileManager.default.fileExists(atPath: wt + "/b.txt") }
        XCTAssertTrue(FileManager.default.fileExists(atPath: wt + "/a.txt"), "a.txt from turn 1 stays")
    }

    /// Rewind before turn 1 (hand test, App: chat): the first turn offers
    /// New Run instead of Conversation Only, and it starts a new run of
    /// the workspace (a new session, forked from nothing); the files stay.
    @MainActor
    func testRewindBeforeTurnOneOffersNewRun() async throws {
        let (t, before) = try await twoTurns()
        let wt = try await worktree(t, "web/a")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: wrote b.txt").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        let conversation = sheet.buttons["Conversation Only"], newRun = sheet.buttons["New Run"]
        XCTAssertTrue(conversation.waitForExistence(timeout: 5), "turn 2 (picked first) offers Conversation Only")
        XCTAssertFalse(newRun.exists, "turn 2 offers no New Run")
        guard let one = await rewindRow(t, sheet, turn: 1) else {
            return XCTFail("turn 1 is listed: \(rewindRows(sheet).map(\.label))")
        }
        XCTAssertTrue(one.label.contains("WRITE:a.txt"), "turn 1 with its prompt: \(one.label)")
        one.click()
        await t.until("turn 1 offers New Run") { newRun.exists }
        XCTAssertFalse(conversation.exists, "… instead of Conversation Only")
        guard newRun.exists else { return }
        newRun.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 20), "the sheet closes")
        try await t.eventually("a new run: a new session forked from nothing", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s != nil && s?.id != before.id && s?.forkedFrom == ""
        }
        try await waitState(t, "web/a", SessionState.awaitingInput)
        let h = try await history(t, "web/a")
        XCTAssertTrue(h.turns.isEmpty, "the new run starts without the old turns: \(h.turns.count)")
        XCTAssertTrue(FileManager.default.fileExists(atPath: wt + "/b.txt"), "New Run leaves the files")
    }

    /// Rewind before turn 1 is not offered for a fork (hand test, App:
    /// chat): a fork's turns were copied, so no snapshot comes before its
    /// first; the sheet lists only the turn after it, without New Run.
    @MainActor
    func testRewindBeforeTurnOneNotForAFork() async throws {
        let (t, _) = try await twoTurns()
        let first = try await history(t, "web/a").turns.sorted { $0.seq < $1.seq }[0].seq
        _ = try await t.api.call(SulkyMethods.sessionFork, SessionForkParams(workspace: "web/a", afterTurn: first))
        try await waitState(t, "web/a", SessionState.awaitingInput)
        try await t.say("web/a", "hello again", want: "echo: hello again")
        try await t.eventually("the fork has two turns and nothing before its first", timeout: 15) {
            let h = try await self.history(t, "web/a")
            return h.turns.count == 2 && !h.beforeFirst && !h.session.forkedFrom.isEmpty
        }
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: echo: hello again").waitForExistence(timeout: 10), "the fork's last answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        _ = await t.holds(within: 10) { !self.rewindRows(sheet).isEmpty }
        let rows = rewindRows(sheet)
        XCTAssertEqual(rows.count, 1, "only the turn after the copied one: \(rows.map(\.label))")
        rows.last?.click()
        XCTAssertTrue(sheet.buttons["Conversation Only"].waitForExistence(timeout: 5), "Conversation Only")
        XCTAssertFalse(sheet.buttons["New Run"].exists, "no New Run for a fork")
        sheet.buttons["Cancel"].click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 10), "Cancel closes the sheet")
    }

    // MARK: Cards

    /// The stalled card (hand test, App: chat; board 410): a turn that
    /// hangs with `stalled_after` at 1 s shows “no output for …”; Nudge…
    /// puts the focus in the composer, where typing arrives, the status
    /// line says “↩ stops the turn and sends” and Send reads Stop and Send;
    /// ↩ stops the turn and the agent answers. A second stall: Cancel Turn
    /// ends the turn.
    @MainActor
    func testStalledCardNudgeAndCancelTurn() async throws {
        var o = DaemonFixture.Options()
        o.daemon["stalled_after"] = "1s"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "HANG"))
        try await waitState(t, "web/a", SessionState.stalled)
        await t.launchSelecting("web/a")

        let cancel = t.element("ask.cancelTurn"), nudge = t.element("ask.nudge")
        XCTAssertTrue(cancel.waitForExistence(timeout: 10), "the stalled card's Cancel Turn")
        XCTAssertTrue(nudge.exists, "the stalled card's Nudge…")
        XCTAssertTrue(words(t.app, "no output for").waitForExistence(timeout: 5), "the card says how long it has been quiet")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Stalled").exists, "the card's label")

        // Nudge…: the composer takes the keyboard.
        nudge.click()
        let text = composerText(t)
        t.app.typeText("go on")
        let typed = await t.holds(within: 5) { self.value(text).contains("go on") }
        XCTAssertTrue(typed, "after Nudge… typing reaches the composer: \(value(text))")
        XCTAssertTrue(words(t.app, "↩ stops the turn and sends").exists, "the status line says what ↩ does while stalled")
        XCTAssertEqual(t.element("composer.send").label, "Stop and Send", "the send button while stalled")

        // ↩: the turn stops (HANG never ends by itself) and the nudge goes
        // out at once; R6ComposerTests checks the agent's answer.
        t.app.typeKey(.return, modifierFlags: [])
        try await waitState(t, "web/a", SessionState.awaitingInput)
        await t.until("the card leaves") { !cancel.exists }

        // A second stall: Cancel Turn ends it without a word.
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "HANG"))
        try await waitState(t, "web/a", SessionState.stalled)
        XCTAssertTrue(cancel.waitForExistence(timeout: 10), "the stalled card again")
        cancel.click()
        try await waitState(t, "web/a", SessionState.awaitingInput)
        await t.until("the card leaves") { !cancel.exists }
    }

    /// The handoff card (hand test, App: chat): `session.handoff` shows
    /// “Handed off to your terminal · since <time>” with the resume
    /// command; Copy puts it on the clipboard (put back afterwards); the
    /// composer is locked (typing does not arrive, Send is off); Reclaim
    /// brings the session back and the composer takes text again.
    @MainActor
    func testHandoffCardCopyReclaimAndLockedComposer() async throws {
        var o = DaemonFixture.Options()
        // `true` is on every PATH: no note that the program is missing.
        o.harnessExtra = "resume = \"cd {cwd} && true resume {id}\""
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        let ho = try await t.api.call(SulkyMethods.sessionHandoff, Target(workspace: "web/a"))
        try await waitState(t, "web/a", SessionState.external)
        let hint = ho.resumeHint
        XCTAssertFalse(hint.isEmpty, "the handoff has a resume command")
        await t.launchSelecting("web/a")

        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Handed off to your terminal").waitForExistence(timeout: 10), "the handoff card")
        XCTAssertTrue(words(t.app, "· since ").exists, "the card says since when")
        XCTAssertTrue(words(t.app, "true resume").exists, "the card shows the resume command")

        // Copy.
        let copy = t.element("ask.copy")
        XCTAssertTrue(copy.waitForExistence(timeout: 5), "Copy")
        let board = NSPasteboard.general
        let saved = board.string(forType: .string)
        board.clearContents()
        copy.click()
        let copied = await t.holds(within: 5) { board.string(forType: .string) == hint }
        XCTAssertTrue(copied, "the resume command on the clipboard: \(board.string(forType: .string) ?? "nothing") vs \(hint)")
        board.clearContents()
        if let saved { board.setString(saved, forType: .string) }

        // The composer is locked.
        let text = composerText(t)
        XCTAssertTrue(text.waitForExistence(timeout: 5), "the composer")
        text.click()
        t.app.typeText("locked")
        let arrived = await t.holds(within: 2) { self.value(text).contains("locked") }
        XCTAssertFalse(arrived, "typing does not reach a handed-off composer: \(value(text))")
        let send = t.element("composer.send")
        if send.exists { XCTAssertFalse(send.isEnabled, "Send is off while handed off") }

        // Reclaim.
        let reclaim = t.element("ask.reclaim")
        XCTAssertTrue(reclaim.exists, "Reclaim")
        reclaim.click()
        try await t.eventually("the session is back with sulky", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s?.state == SessionState.awaitingInput && s?.driver == "sulky"
        }
        await t.until("the card leaves") { !reclaim.exists }
        text.click()
        text.typeText("free")
        let typed = await t.holds(within: 5) { self.value(text).contains("free") }
        XCTAssertTrue(typed, "after Reclaim the composer takes text: \(value(text))")
    }

    /// An MCP tool's approval card (hand test, App: chat): it names the
    /// tool (“files: read_file”); Allow Once, Always Allow and Deny each
    /// answer with their option (the agent replies `permission: <id>`),
    /// and the daemon records the decision. That a second call after
    /// Always does not ask is the harness's memory (sulky passes the
    /// option on; the fake agent asks every time): not checked here.
    @MainActor
    func testMCPApprovalCard() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let session = try await t.row("web/a")?.session
        let sid = try XCTUnwrap(session?.id)
        let rounds: [(button: String, option: String, decision: String)] = [
            ("approval.allowOnce", "allow", Decision.allowOnce),
            ("approval.allowAlways", "allow_always", Decision.allowAlways),
            ("approval.deny", "reject", Decision.rejectOnce),
        ]
        for (i, r) in rounds.enumerated() {
            _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "PERMIT:mcp:files.read_file"))
            try await waitState(t, "web/a", SessionState.needsApproval)
            let card = find(t, "label BEGINSWITH %@", "Approval:")
            XCTAssertTrue(card.waitForExistence(timeout: 10), "the approval card (\(r.option))")
            XCTAssertTrue(card.label.contains("files: read_file"), "the card names the MCP tool: \(card.label)")
            let button = t.element(r.button)
            XCTAssertTrue(button.waitForExistence(timeout: 5), r.button)
            button.click()
            try await t.eventually("the agent got \(r.option)", timeout: 20) {
                let s = try await t.row("web/a")?.session
                return s?.state == SessionState.awaitingInput && s?.lastSummary.hasSuffix("permission: " + r.option) == true
            }
            try await t.eventually("the daemon recorded \(r.decision)") {
                let all = try await t.api.call(SulkyMethods.approvalList, ApprovalListParams(all: true, session: sid))
                    .filter { $0.title.contains("read_file") }.sorted { $0.requestedAt < $1.requestedAt }
                return all.count == i + 1 && all.last?.decision == r.decision && all.last?.decidedBy == "user"
            }
            await t.until("the card leaves after \(r.option)") { !button.exists }
        }
    }

    // MARK: Restore

    /// Restore's place and branch (hand test, App: chat; opening the sheet
    /// and “Use x-2” are SidebarUITests/testRestoreFromHistory): from the
    /// history of archived `web/a`, the dry run says it continues its
    /// branch; Direct says the work stays on that branch and hides the
    /// branch field; New branch with a name makes it at the archived
    /// commit; Existing branch needs a name and goes on with the old one.
    @MainActor
    func testRestorePlaceAndBranchChangeTheDryRun() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:a.txt", title: "Alpha")
        try await t.idle("web/b", title: "Beta")
        _ = try await t.api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
        try await t.eventually("web/a stopped") { try await t.row("web/a")?.session?.isActive != true }
        _ = try await t.api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Write a"))
        let found = try await t.row("web/a")
        let row = try XCTUnwrap(found)
        let id = row.workspace.id
        let branch = try XCTUnwrap(row.workspace.repos.first?.branch)
        XCTAssertFalse(branch.isEmpty, "web/a's branch")
        _ = try await t.api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: "web/a"))
        try await t.eventually("web/a archived") { try await t.row("web/a") == nil }

        await t.launchSelecting("web/b")
        let group = t.element("tree.archived.web")
        XCTAssertTrue(group.waitForExistence(timeout: 10), "the Archived group")
        group.click()
        let archived = t.element("tree.archived.row." + id)
        XCTAssertTrue(archived.waitForExistence(timeout: 5), "the archived row")
        archived.click()
        let restore = t.element("history.restore")
        XCTAssertTrue(restore.waitForExistence(timeout: 10), "Restore… in the history")
        restore.click()
        let sheet = t.app.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 10), "the Restore sheet")
        let go = t.element("restore.button"), field = t.element("restore.branch")
        let line = { (s: String) in self.words(sheet, s) }
        let shown = { sheet.descendants(matching: .any).allElementsBoundByIndex.prefix(80).map(\.label).filter { !$0.isEmpty }.joined(separator: " | ") }

        // As archived: the old branch goes on.
        await t.until("the dry run: continues \(branch)") { line("continues " + branch).exists }
        await t.until("Restore on after the dry run") { go.isEnabled }

        // Direct: the project folder, the work stays on its branch.
        let direct = sheet.radioButtons["Direct"]
        XCTAssertTrue(direct.waitForExistence(timeout: 5), "the place picker's Direct")
        direct.click()
        let stays = await t.holds(within: 10) { line("the work stays on " + branch).exists }
        XCTAssertTrue(stays, "Direct: the dry run says the work stays on \(branch); the sheet shows: \(shown())")
        XCTAssertTrue(line("the archived work stays on its branch").exists, "Direct's note")
        XCTAssertFalse(field.exists, "no branch field for Direct")

        // New branch with a name: made at the archived commit.
        sheet.radioButtons["New branch"].click()
        XCTAssertTrue(field.waitForExistence(timeout: 5), "the branch field is back")
        field.click()
        field.typeKey("a", modifierFlags: .command)
        field.typeText("redo")
        let branched = await t.holds(within: 10) { line("redo").exists && line("at the archived commit").exists }
        XCTAssertTrue(branched, "New branch redo: new at the archived commit; the sheet shows: \(shown())")
        await t.until("Restore on for the new branch") { go.isEnabled }

        // Existing branch: needs a name; the old one goes on.
        sheet.radioButtons["Existing branch"].click()
        field.click()
        field.typeKey("a", modifierFlags: .command)
        field.typeKey(.delete, modifierFlags: [])
        await t.until("an existing branch needs its name") { t.element("restore.choiceProblem").exists }
        XCTAssertFalse(go.isEnabled, "Restore is off without a branch")
        field.typeText(branch)
        let continues = await t.holds(within: 10) { line("continues " + branch).exists && !t.element("restore.choiceProblem").exists }
        XCTAssertTrue(continues, "Existing branch \(branch): it continues; the sheet shows: \(shown())")
        await t.until("Restore on for the existing branch") { go.isEnabled }

        t.escape()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 10), "Esc closes the sheet")
        let after = try await t.row("web/a")
        XCTAssertNil(after, "nothing restored")
    }

    // MARK: Composer

    /// The `@` list (hand test, App: chat, composer): `@zeb` lists the
    /// workspace's zebra.txt; ↩ puts its reference into the field in
    /// place of the typed text, and the reference goes with the prompt as
    /// a link (ATTACH replies with what came besides the text).
    @MainActor
    func testComposerReferencePopover() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:zebra.txt", title: "Alpha")
        await t.launchSelecting("web/a")
        let text = composerText(t)
        XCTAssertTrue(text.waitForExistence(timeout: 10), "the composer")
        text.click()
        text.typeText("ATTACH @zeb")
        let popover = t.app.popovers.firstMatch
        let listed = await t.holds(within: 10) { popover.exists && self.words(popover, "zebra.txt").exists }
        XCTAssertTrue(listed, "the @ list shows zebra.txt; popovers \(t.app.popovers.count)")
        guard listed else { return }
        text.typeKey(.return, modifierFlags: [])
        await t.until("the list closes") { !popover.exists }
        let inserted = await t.holds(within: 5) { !self.value(text).contains("@zeb") && self.value(text).hasPrefix("ATTACH") }
        XCTAssertTrue(inserted, "the reference takes the typed text's place: \(value(text).debugDescription)")
        let send = t.element("composer.send")
        XCTAssertTrue(send.waitForExistence(timeout: 5), "Send")
        send.click()
        try await t.eventually("the reference went as a link", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s?.state == SessionState.awaitingInput && s?.lastSummary.contains("link:") == true && s?.lastSummary.contains("zebra.txt") == true
        }
    }

    /// ⇧⇥ and ⌃⇥ in the composer (hand test, App: chat, composer; as
    /// docs/guide/app.md says): ⇧⇥ moves the agent to the next stop of the
    /// ring and ⌥⇧⇥ back; ⌃⇥ moves into the terminal strip, where `e`
    /// renames the tab.
    @MainActor
    func testComposerTabKeys() async throws {
        var o = DaemonFixture.Options()
        o.harnessExtra = "stops = { plan = [\"plan\"], ask = [\"default\"], edits = [\"acceptEdits\"], auto = [\"auto\"] }"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: "web/a", name: "sleeper", command: "sleep 120"))
        let session = try await t.row("web/a")?.session
        let start = try XCTUnwrap(session?.stop)
        XCTAssertFalse(start.isEmpty, "the session stands at a stop")
        await t.launchSelecting("web/a")
        let text = composerText(t)
        XCTAssertTrue(text.waitForExistence(timeout: 10), "the composer")
        let tab = t.element("terminal.tab.sleeper")
        XCTAssertTrue(tab.waitForExistence(timeout: 10), "the terminal's tab in the strip")

        // ⇧⇥ and ⌥⇧⇥.
        text.click()
        text.typeKey(.tab, modifierFlags: .shift)
        var next = ""
        try await t.eventually("⇧⇥ moves to the next stop", timeout: 10) {
            next = try await t.row("web/a")?.session?.stop ?? ""
            return !next.isEmpty && next != start
        }
        text.typeKey(.tab, modifierFlags: [.shift, .option])
        try await t.eventually("⌥⇧⇥ goes back to \(start) from \(next)", timeout: 10) {
            try await t.row("web/a")?.session?.stop == start
        }

        // ⌃⇥ into the strip: `e` renames the focused tab.
        await t.focusTerminalStrip(from: text)
        t.app.typeKey("e", modifierFlags: [])
        let rename = t.element("terminal.rename")
        XCTAssertTrue(rename.waitForExistence(timeout: 5), "after ⌃⇥ the strip has the keyboard: `e` renames the tab")
        if rename.exists {
            t.escape()
            await t.until("Esc drops the rename") { !rename.exists }
        }
        XCTAssertFalse(value(text).contains("e"), "`e` did not go into the composer: \(value(text))")
    }
}
