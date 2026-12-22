import Foundation
import SulkyKit
import XCTest

/// The hand test's files sidebar and Diff window items (docs/handtest.md,
/// App: files sidebar and Diff window): ⌥⌘I and what the sidebar keeps
/// per window and per workspace, the Search lens, Commit… and Push in the
/// Changes lens with a pull request's checks, an archived workspace's
/// Diff window, and the stale card. The look (the gutter, the lens grid,
/// the pop-up widths) is not checked here.
final class FilesUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Helpers

    @MainActor
    private func sidebar(_ t: UITestApp) -> XCUIElement { t.element("files.sidebar") }

    /// An element inside the files sidebar whose label starts with `prefix`
    /// (a lens's row speaks the file's name first).
    @MainActor
    private func inSidebar(_ t: UITestApp, labelStarting prefix: String) -> XCUIElement {
        sidebar(t).descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", prefix)).firstMatch
    }

    /// An element inside the files sidebar whose label holds `text`.
    @MainActor
    private func inSidebar(_ t: UITestApp, labelContaining text: String) -> XCUIElement {
        sidebar(t).descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
    }

    /// The tab of a file in the tab row (its label holds the name).
    @MainActor
    private func tab(_ t: UITestApp, _ name: String) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: "identifier == 'files.tab' AND label CONTAINS %@", name)).firstMatch
    }

    /// Opens the files sidebar unless it is open (⌥⌘I).
    @MainActor
    private func openSidebar(_ t: UITestApp) {
        if !sidebar(t).waitForExistence(timeout: 5) {
            t.app.typeKey("i", modifierFlags: [.command, .option])
            XCTAssertTrue(sidebar(t).waitForExistence(timeout: 5), "⌥⌘I opens the files sidebar")
        }
    }

    /// The lens the sidebar shows, told by what only that lens draws:
    /// Changes its Push button, Agent its filter, Search its field; All
    /// none of them.
    @MainActor
    private func lensShown(_ t: UITestApp) -> String {
        if t.element("files.search").exists { return "Search" }
        if t.element("files.agentFilter").exists { return "Agent" }
        if t.element("changes.push").exists { return "Changes" }
        return sidebar(t).exists ? "All" : ""
    }

    /// The path of a workspace's first repo.
    @MainActor
    private func repoPath(_ t: UITestApp, _ ref: String) async throws -> String {
        let found = try await t.row(ref)
        return try XCTUnwrap(found?.workspace.repos.first?.path, "\(ref)'s repo")
    }

    /// Appends a line to a file on disk, as a person or another program would.
    private func append(_ line: String, to path: String) throws {
        let h = try FileHandle(forWritingTo: URL(fileURLWithPath: path))
        defer { try? h.close() }
        try h.seekToEnd()
        try h.write(contentsOf: Data((line + "\n").utf8))
    }

    // MARK: 1. ⌥⌘I, width and open state per window, lens and tabs per workspace

    /// ⌥⌘I hides and shows the sidebar. Its width across a relaunch stays
    /// on the hand test: dragging the inspector's edge does not resize it
    /// in the VM (four start points around the edge); the open
    /// state across a relaunch is RestorationUITests'.
    @MainActor
    func testToggleHidesAndShows() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:a.txt", title: "Alpha")
        await t.launchSelecting("web/a")
        let files = sidebar(t)
        openSidebar(t)
        t.app.typeKey("i", modifierFlags: [.command, .option])
        XCTAssertTrue(files.waitForNonExistence(timeout: 5), "⌥⌘I hides the files sidebar")
        t.app.typeKey("i", modifierFlags: [.command, .option])
        XCTAssertTrue(files.waitForExistence(timeout: 5), "⌥⌘I shows it again")
    }

    /// The lens and the open tabs are the workspace's: web/a on All with
    /// a.txt's tab, web/b on Agent without tabs; switching back and forth
    /// finds each as it was left.
    @MainActor
    func testLensAndTabsPerWorkspace() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:a.txt", title: "Alpha")
        try await t.idle("web/b", prompt: "WRITE:b.txt", title: "Beta")
        await t.launchSelecting("web/a")
        openSidebar(t)

        // web/a: a.txt from the Changes lens as a tab, then the All lens.
        t.clickMenu("View", "Changes")
        await t.until("web/a on Changes (\(lensShown(t)))") { lensShown(t) == "Changes" }
        let rowA = inSidebar(t, labelStarting: "a.txt")
        XCTAssertTrue(rowA.waitForExistence(timeout: 10), "a.txt in web/a's Changes")
        rowA.click()
        XCTAssertTrue(tab(t, "a.txt").waitForExistence(timeout: 10), "a.txt opens as a tab")
        t.clickMenu("View", "All Files")
        await t.until("web/a on All (\(lensShown(t)))") { lensShown(t) == "All" }

        // web/b: its own lens (Changes, as it has changes), no tabs; then Agent.
        t.treeRow("web/b").click()
        await t.until("web/b selected") { t.treeRow("web/b").isSelected }
        await t.until("web/b on Changes, its own (\(lensShown(t)))") { lensShown(t) == "Changes" }
        XCTAssertFalse(tab(t, "a.txt").exists, "web/a's tab is not web/b's")
        t.clickMenu("View", "Files the Agent Saw")
        await t.until("web/b on Agent (\(lensShown(t)))") { lensShown(t) == "Agent" }

        // Back to web/a: All and its tab.
        t.treeRow("web/a").click()
        await t.until("web/a selected") { t.treeRow("web/a").isSelected }
        await t.until("web/a on All again (\(lensShown(t)))") { lensShown(t) == "All" }
        XCTAssertTrue(tab(t, "a.txt").waitForExistence(timeout: 10), "web/a's tab is back")

        // And web/b once more: Agent, no tab.
        t.treeRow("web/b").click()
        await t.until("web/b selected") { t.treeRow("web/b").isSelected }
        await t.until("web/b on Agent again (\(lensShown(t)))") { lensShown(t) == "Agent" }
        XCTAssertTrue(tab(t, "a.txt").waitForNonExistence(timeout: 5), "no tab in web/b")
    }

    // MARK: 2. Search lens

    /// ⇧⌘F opens the sidebar on Search (also when it was closed); a file
    /// name matches; ⌃⌘G opens the next hit as a tab; the search is kept
    /// among the recent ones.
    @MainActor
    func testSearchLens() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:notes.txt", title: "Alpha")
        await t.launchSelecting("web/a")
        let files = sidebar(t)
        openSidebar(t)
        t.app.typeKey("i", modifierFlags: [.command, .option])
        XCTAssertTrue(files.waitForNonExistence(timeout: 5), "⌥⌘I hides the files sidebar")

        t.app.typeKey("f", modifierFlags: [.command, .shift])
        XCTAssertTrue(t.element("files.search").waitForExistence(timeout: 10), "⇧⌘F opens the sidebar on Search")
        let field = t.element("files.search.field")
        XCTAssertTrue(field.waitForExistence(timeout: 5), "the search field")
        field.click()
        field.typeText("notes")
        let name = t.app.descendants(matching: .any).matching(NSPredicate(format: "identifier == 'files.search.name' AND label BEGINSWITH 'notes.txt'")).firstMatch
        XCTAssertTrue(name.waitForExistence(timeout: 10), "the file name matches")

        // Words in the file: a hit.
        field.typeKey("a", modifierFlags: .command)
        field.typeKey(.delete, modifierFlags: [])
        field.typeText("written")
        let hit = t.app.descendants(matching: .any).matching(NSPredicate(format: "identifier == 'files.search.hit' AND label CONTAINS 'written 1'")).firstMatch
        XCTAssertTrue(hit.waitForExistence(timeout: 10), "a hit in notes.txt")

        // ⌃⌘G: the hit opens as a tab (“hit 1 of 1”).
        t.app.typeKey("g", modifierFlags: [.command, .control])
        XCTAssertTrue(tab(t, "hit 1 of 1").waitForExistence(timeout: 10), "⌃⌘G opens the hit as a tab")

        // Emptied, the field lists the search among the recent ones.
        field.click()
        field.typeKey("a", modifierFlags: .command)
        field.typeKey(.delete, modifierFlags: [])
        let recent = t.app.descendants(matching: .any).matching(NSPredicate(format: "identifier == 'files.search.recent' AND label BEGINSWITH 'written'")).firstMatch
        XCTAssertTrue(recent.waitForExistence(timeout: 10), "the search among the recent ones")
        // Removing it stays on the hand test: its × shows only under the
        // pointer, hover() does not reach SwiftUI's onHover in the VM, and
        // ↓ then ⌫ did not remove it there.
    }

    // MARK: 3. Changes lens: Commit…, Push, a pull request's checks

    /// Commit… commits what the agent wrote; Push pushes the branch to the
    /// fake GitHub and opens a pull request; its checks show in the lens.
    @MainActor
    func testChangesLensCommitPushAndChecks() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        o.env["SULKY_TEST_PR_CHECK"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:notes.txt", title: "Alpha")
        let path = try await repoPath(t, "web/a")
        await t.launchSelecting("web/a")
        openSidebar(t)
        t.clickMenu("View", "Changes")

        // Commit…: the sheet, a message, Commit.
        let commit = t.element("changes.commit")
        XCTAssertTrue(commit.waitForExistence(timeout: 10), "Commit… in the Changes lens")
        commit.click()
        let sheet = t.app.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 10), "the Commit sheet")
        let message = sheet.textViews.firstMatch
        XCTAssertTrue(message.waitForExistence(timeout: 5), "the message field")
        message.click()
        message.typeText("Add notes")
        let go = t.element("commit.commit")
        await t.until("Commit enabled") { go.isEnabled }
        go.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 15), "the sheet closes")
        let subject = try await t.daemon.git(path, "log", "-1", "--format=%s").trimmingCharacters(in: .whitespacesAndNewlines)
        XCTAssertEqual(subject, "Add notes", "the commit in web/a's worktree")
        try await t.eventually("web/a one ahead") { try await t.row("web/a")?.workspace.repos.first?.ahead == 1 }

        // Push: the sheet, Push and Open PR, Done.
        let push = t.element("changes.push")
        XCTAssertTrue(push.waitForExistence(timeout: 5), "Push in the Changes lens")
        push.click()
        XCTAssertTrue(sheet.waitForExistence(timeout: 10), "the Push sheet")
        let open = sheet.buttons["Push and Open PR"].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 5), "Push and Open PR")
        open.click()
        let done = sheet.buttons["Done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 20), "the outcome")
        done.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 5), "Done closes it")
        let gh = try XCTUnwrap(t.daemon.fakeGH)
        try await t.eventually("a pull request on the fake GitHub") { try await gh.pulls("web").count == 1 }
        try await t.eventually("web/a's PR known") { try await t.row("web/a")?.workspace.repos.first?.prNumber ?? 0 > 0 }

        // Fetch beside Push (board 703 cell 14): no sheet, and it comes back once the fetch ends.
        let fetch = t.element("changes.fetch")
        XCTAssertTrue(fetch.waitForExistence(timeout: 5), "Fetch beside Push")
        fetch.click()
        await t.until("the fetch ends") { fetch.isEnabled }
        XCTAssertFalse(sheet.exists, "a fetch asks nothing")

        // Its checks show in the lens.
        try await gh.setChecks("pending")
        XCTAssertTrue(inSidebar(t, labelContaining: "checks running").waitForExistence(timeout: 15), "checks running in the Changes lens")
        try await gh.setChecks("success")
        XCTAssertTrue(inSidebar(t, labelContaining: "checks passing").waitForExistence(timeout: 15), "checks passing in the Changes lens")
    }

    // MARK: 4. An archived workspace's Diff window

    /// The Diff window of an archived workspace's run offers only Turn and
    /// Run as scopes.
    @MainActor
    func testArchivedDiffWindowOffersTurnAndRun() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:a.txt", title: "Alpha")
        try await t.idle("web/b", title: "Beta")
        _ = try await t.api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
        try await t.eventually("web/a stopped") { try await t.row("web/a")?.session?.isActive != true }
        _ = try await t.api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Write a"))
        let found = try await t.row("web/a")
        let id = try XCTUnwrap(found?.workspace.id)
        _ = try await t.api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: "web/a"))
        try await t.eventually("web/a archived") { try await t.row("web/a") == nil }

        await t.launchSelecting("web/b")
        let group = t.element("tree.archived.web")
        XCTAssertTrue(group.waitForExistence(timeout: 10), "the Archived group")
        group.click()
        let archived = t.element("tree.archived.row." + id)
        XCTAssertTrue(archived.waitForExistence(timeout: 5), "the archived row")
        archived.click()
        XCTAssertTrue(t.element("history").waitForExistence(timeout: 10), "its history")
        openSidebar(t)
        let open = t.element("history.openDiffWindow")
        XCTAssertTrue(open.waitForExistence(timeout: 10), "the history's ⌘D in the files sidebar")
        open.click()

        let window = t.app.windows.matching(NSPredicate(format: "identifier BEGINSWITH 'diff-'")).firstMatch
        XCTAssertTrue(window.waitForExistence(timeout: 10), "the Diff window opens")
        let scope = window.descendants(matching: .any).matching(identifier: "diff.scope").firstMatch
        XCTAssertTrue(scope.waitForExistence(timeout: 10), "the scope capsule")
        await t.until("two scopes: \(scope.radioButtons.allElementsBoundByIndex.map(\.label))") {
            scope.radioButtons.allElementsBoundByIndex.map(\.label) == ["Turn", "Run"]
        }
        for live in ["Last turn", "All turns", "Branch", "Uncommitted"] {
            XCTAssertFalse(window.radioButtons[live].exists, "no \(live) for an archived workspace")
        }
        t.app.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(window.waitForNonExistence(timeout: 5), "⌘W closes it")
    }

    // MARK: 5. The stale card

    /// A file the agent wrote, open as a tab from the Agent lens, changes
    /// on disk: the stale card shows above the composer.
    @MainActor
    func testStaleCardWhenAnOpenFileChanges() async throws {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:notes.txt", title: "Alpha")
        let path = try await repoPath(t, "web/a")
        // The edit's fingerprint is taken after the call: until then any
        // file would count as changed.
        try await t.eventually("the edit recorded, not stale") {
            let r = try await t.api.call(SulkyMethods.sessionFilesRead, Target(workspace: "web/a"))
            return r.files.contains { $0.rel == "notes.txt" && !$0.hash.isEmpty && !$0.stale }
        }
        await t.launchSelecting("web/a")
        openSidebar(t)
        t.clickMenu("View", "Files the Agent Saw")
        let row = inSidebar(t, labelStarting: "notes.txt")
        XCTAssertTrue(row.waitForExistence(timeout: 10), "notes.txt in the Agent lens")
        row.click()
        XCTAssertTrue(tab(t, "notes.txt").waitForExistence(timeout: 10), "notes.txt opens as a tab")
        let card = t.element("stale.card")
        XCTAssertFalse(card.exists, "no stale card before the change")

        try append("changed by hand", to: path + "/notes.txt")
        XCTAssertTrue(card.waitForExistence(timeout: 20), "the stale card shows")
        XCTAssertTrue(inSidebar(t, labelContaining: "changed since the agent last saw it").waitForExistence(timeout: 10),
                      "the Agent lens marks the file")
    }
}
