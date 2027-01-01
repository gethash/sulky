import Foundation
import SulkyKit
import XCTest

/// The sidebar's tree: a workspace an agent started sits right under the
/// workspace that started it; ↑↓ move the selection through the rows, ←
/// goes from a workspace to its project and folds it, → unfolds it, and so
/// does the project's menu. Archived workspaces: a
/// row's Archive… moves it into the project's “Archived · n” group, which
/// folds by click and keys; an archived row shows its history, read only,
/// whose Restore… brings it back as a new workspace.
final class SidebarUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    /// web: `plan`, `mid` and `kid`, which plan's agent started after mid
    /// existed (agent_workspaces = start); api: `c`. Workspaces stand newest
    /// first, so mid is above plan, and kid, the newest of all, would head
    /// the list: only the nesting puts it right under plan.
    @MainActor
    private func staged() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.projects[0].extra = "agent_workspaces = \"start\""
        var api = DaemonFixture.Project()
        api.id = "api"
        api.repos = ["api"]
        o.projects.append(api)
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/plan", title: "Plan the work")
        try await t.idle("web/mid", title: "Middle")
        try await t.say("web/plan", #"MCPCALL:sulky.start_workspace {"name":"kid","prompt":"hello kid"}"#, want: "mcp ok")
        try await t.eventually("web/kid started by web/plan", timeout: 20) {
            let r = try await t.row("web/kid")
            return r?.workspace.spawnedByWorkspace == "web/plan" && r?.session?.state == SessionState.awaitingInput
        }
        try await t.retitle("web/kid", "Kid")
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "api", name: "c"))
        return t
    }

    /// The tree's workspace rows from top to bottom, by ref.
    @MainActor
    private func treeOrder(_ t: UITestApp) -> [String] {
        let rows = t.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH 'tree.row.'")).allElementsBoundByIndex
        return rows.sorted { $0.frame.minY < $1.frame.minY }.map { String($0.identifier.dropFirst("tree.row.".count)) }
    }

    @MainActor
    func testStartedWorkspaceNestsAndArrowsMove() async throws {
        let t = try await staged()
        await t.launchSelecting("web/plan")
        XCTAssertTrue(t.treeRow("api/c").waitForExistence(timeout: 10))

        let order = treeOrder(t)
        let web = order.filter { $0.hasPrefix("web/") }
        let i = try XCTUnwrap(web.firstIndex(of: "web/plan"), "\(order)")
        XCTAssertEqual(web.indices.contains(i + 1) ? web[i + 1] : nil, "web/kid", "kid right under its planner: \(order)")

        // ↓ from the first row through every row, entering each project
        // on its own row first (projects in name order: api, web); ↑ back.
        let first = try XCTUnwrap(order.first)
        t.treeRow(first).click()
        await t.until("\(first) selected") { t.treeRow(first).isSelected }
        try await walk(t, order, key: .downArrow)
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ on the last row stays") { t.treeRow(order.last!).isSelected }
        try await walk(t, order.reversed(), key: .upArrow)
    }

    /// Presses `key` from the first of `refs` to the last, one row at a
    /// time; between two projects the next project's row comes first
    /// going down, the project of the row left behind going up.
    @MainActor
    private func walk(_ t: UITestApp, _ refs: [String], key: XCUIKeyboardKey) async throws {
        let project = { (ref: String) in String(ref.split(separator: "/")[0]) }
        for (from, to) in zip(refs, refs.dropFirst()) {
            t.app.typeKey(key, modifierFlags: [])
            if project(from) != project(to) {
                let p = key == .downArrow ? project(to) : project(from)
                await t.until("\(key == .downArrow ? "↓" : "↑") from \(from) selects the project \(p)") { t.projectRow(p).isSelected }
                t.app.typeKey(key, modifierFlags: [])
            }
            await t.until("\(key == .downArrow ? "↓" : "↑") from \(from) selects \(to)") { t.treeRow(to).isSelected }
            XCTAssertFalse(t.treeRow(from).isSelected, "one selection")
        }
    }

    @MainActor
    func testFoldingByKeysAndMenu() async throws {
        let t = try await staged()
        await t.launchSelecting("web/mid")
        let web = t.projectRow("web")
        XCTAssertEqual(web.value as? String, "expanded")

        // ← on a workspace: its project; ← again folds it, → unfolds it.
        t.app.typeKey(.leftArrow, modifierFlags: [])
        await t.until("← selects the project web") { web.isSelected }
        XCTAssertTrue(t.treeRow("web/mid").exists, "still unfolded")
        t.app.typeKey(.leftArrow, modifierFlags: [])
        XCTAssertTrue(t.treeRow("web/mid").waitForNonExistence(timeout: 5), "← folds web")
        XCTAssertFalse(t.treeRow("web/kid").exists)
        XCTAssertEqual(web.value as? String, "collapsed")
        // ↑ from a folded project goes to the row above (api's last
        // workspace); ↓ comes back to it, past nothing hidden.
        t.app.typeKey(.upArrow, modifierFlags: [])
        await t.until("↑ leaves web") { !web.isSelected }
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ back on web") { web.isSelected }
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ on a folded last project stays") { web.isSelected }
        t.app.typeKey(.rightArrow, modifierFlags: [])
        XCTAssertTrue(t.treeRow("web/mid").waitForExistence(timeout: 5), "→ unfolds web")
        XCTAssertEqual(web.value as? String, "expanded")

        // The project's menu: Collapse and Expand.
        web.rightClick()
        t.app.menuItems["Collapse"].firstMatch.click()
        XCTAssertTrue(t.treeRow("web/plan").waitForNonExistence(timeout: 5), "Collapse folds web")
        web.rightClick()
        t.app.menuItems["Expand"].firstMatch.click()
        XCTAssertTrue(t.treeRow("web/plan").waitForExistence(timeout: 5), "Expand unfolds web")

        // Folding the project of the selected workspace moves the
        // selection to the project.
        t.treeRow("web/kid").click()
        await t.until("web/kid selected") { t.treeRow("web/kid").isSelected }
        web.rightClick()
        t.app.menuItems["Collapse"].firstMatch.click()
        XCTAssertTrue(t.treeRow("web/kid").waitForNonExistence(timeout: 5))
        await t.until("the selection moves to web") { web.isSelected }

        // Space on the selected project folds and unfolds it (app-keys.md,
        // Keys outside the register).
        web.rightClick()
        t.app.menuItems["Expand"].firstMatch.click()
        XCTAssertTrue(t.treeRow("web/mid").waitForExistence(timeout: 5))
        // A click puts the keys in the sidebar (the menu's click may not).
        web.click()
        await t.until("web selected") { web.isSelected }
        // The click gave the list the keys, so Space acts on the row.
        t.app.typeKey(.space, modifierFlags: [])
        XCTAssertTrue(t.treeRow("web/mid").waitForNonExistence(timeout: 5), "Space folds web")
        t.app.typeKey(.space, modifierFlags: [])
        XCTAssertTrue(t.treeRow("web/mid").waitForExistence(timeout: 5), "Space unfolds web")
    }

    // MARK: The folder

    /// The project row is the folder (board 205): a click opens main's view
    /// and the selection stays on the project row; a fresh main has no row
    /// of its own until an agent has talked there, and Clear Folder
    /// Conversation… (its menu item, the same sheet as archive) takes it away
    /// again. Narrow to Project is the project menu's, and ⌘↓.
    @MainActor
    func testProjectRowIsTheFolder() async throws {
        let t = try await staged()
        await t.launchSelecting("web/mid")
        XCTAssertFalse(t.treeRow("web/main").exists, "a fresh folder has no row of its own")
        let web = t.projectRow("web")
        web.click()
        await t.until("the project row carries the selection") { web.isSelected }
        await t.until("main's view shows, called Your folder") { t.header("Your folder").exists }
        XCTAssertFalse(t.treeRow("web/main").exists, "opening the folder adds no row")
        XCTAssertNil(shownItem(t, "Clear Folder Conversation…"))

        web.rightClick()
        let clearBefore = await t.holds(within: 2) { self.shownItem(t, "Clear Folder Conversation…") != nil }
        XCTAssertFalse(clearBefore, "nothing to clear while the folder is fresh")
        let openFolder = await contextItem(t, "Open Folder")
        let prompt = await contextItem(t, "Prompt in Folder…")
        XCTAssertNotNil(openFolder, "the project's menu opens the folder")
        XCTAssertNotNil(prompt, "and prompts in it")
        t.escape()

        // ⌘↓ narrows to the project: the Board, where the header is gone.
        t.app.typeKey(.downArrow, modifierFlags: .command)
        await t.until("Narrow to Project replaces the folder's view") { !t.header("Your folder").exists }

        // An agent talks in the folder: its row stands first under the project.
        try await t.idle("web/main", create: false)
        XCTAssertTrue(t.treeRow("web/main").waitForExistence(timeout: 10), "Your folder has a row once main has a session")
        let order = treeOrder(t).filter { $0.hasPrefix("web/") }
        XCTAssertEqual(order.first, "web/main", "\(order)")
        t.treeRow("web/main").rightClick()
        let clear = await contextItem(t, "Clear Folder Conversation…")
        XCTAssertNotNil(clear, "the folder's menu clears the conversation")
        clear?.click()
        let sheet = t.app.sheets.firstMatch
        XCTAssertTrue(sheet.staticTexts["Clear the folder conversation?"].waitForExistence(timeout: 10), "the folder's sheet")
        let button = sheet.buttons["Clear Conversation"].firstMatch
        await t.until("Clear Conversation enabled after the dry run") { button.isEnabled }
        button.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 15), "the sheet closes")
        XCTAssertTrue(t.treeRow("web/main").waitForNonExistence(timeout: 10), "a cleared folder has no row again")
        await t.until("the project row carries the selection") { web.isSelected }
    }

    // MARK: Archived workspaces

    /// web: `a` (Alpha), whose run wrote a.txt, committed and stopped, and
    /// `b` (Beta) with a finished turn; with `c` in `archive` also Gamma,
    /// which wrote c.txt. Those in `archive` are archived through the API
    /// before the app starts; returns their ids by name.
    @MainActor
    private func archivedStaged(archive: [String] = []) async throws -> (UITestApp, [String: String]) {
        let t = try await UITestApp(DaemonFixture.Options())
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:a.txt", title: "Alpha")
        try await t.idle("web/b", title: "Beta")
        var done = ["a"]
        if archive.contains("c") {
            try await t.idle("web/c", prompt: "WRITE:c.txt", title: "Gamma")
            done.append("c")
        }
        for name in done {
            let ref = "web/" + name
            _ = try await t.api.call(SulkyMethods.sessionStop, Target(workspace: ref))
            try await t.eventually("\(ref) stopped") { try await t.row(ref)?.session?.isActive != true }
            _ = try await t.api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: ref, message: "Write \(name)"))
        }
        var ids: [String: String] = [:]
        for name in archive {
            let ref = "web/" + name
            ids[name] = try await t.row(ref)?.workspace.id
            _ = try await t.api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: ref))
            try await t.eventually("\(ref) archived") { try await t.row(ref) == nil }
        }
        return (t, ids)
    }

    /// The Archived group of a project.
    @MainActor
    private func archivedGroup(_ t: UITestApp, _ project: String = "web") -> XCUIElement {
        t.element("tree.archived." + project)
    }

    /// The tree row of an archived workspace, by its id.
    @MainActor
    private func archivedRow(_ t: UITestApp, _ id: String?) -> XCUIElement {
        t.element("tree.archived.row." + (id ?? "?"))
    }

    /// An item of the open context menu: the menu bar's items of the
    /// same title (Workspace › Archive…, Rename…) are in the tree too, but
    /// not hittable while their menu is closed.
    @MainActor
    private func shownItem(_ t: UITestApp, _ title: String) -> XCUIElement? {
        t.app.menuItems.matching(NSPredicate(format: "title == %@", title)).allElementsBoundByIndex.first { $0.isHittable }
    }

    /// Waits for `shownItem`.
    @MainActor
    private func contextItem(_ t: UITestApp, _ title: String, within timeout: TimeInterval = 5) async -> XCUIElement? {
        _ = await t.holds(within: timeout) { self.shownItem(t, title) != nil }
        return shownItem(t, title)
    }

    /// Archive… in a workspace row's menu (not in main's) opens
    /// the sheet; Archive takes the row out of the tree, the project takes
    /// the selection and its tree ends with “Archived · 1”, folded.
    @MainActor
    func testArchiveFromTreeRowMenu() async throws {
        let (t, _) = try await archivedStaged()
        await t.launchSelecting("web/a")
        XCTAssertFalse(archivedGroup(t).exists, "no Archived group before anything was archived")
        let main = t.treeRow("web/main")
        if main.exists {
            main.rightClick()
            let rename = await contextItem(t, "Rename…")
            XCTAssertNotNil(rename, "main's menu")
            // main archives too: archiving stops the agent first.
            let archive = await contextItem(t, "Archive…", within: 1)
            XCTAssertNotNil(archive, "main's menu has Archive…")
            t.escape()
            _ = await t.holds(within: 3) { self.shownItem(t, "Rename…") == nil }
        }

        let id = try await t.row("web/a")?.workspace.id
        t.treeRow("web/a").rightClick()
        let item = await contextItem(t, "Archive…")
        XCTAssertNotNil(item, "Archive… in web/a's menu")
        item?.click()
        let sheet = t.app.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 10), "the Archive sheet")
        XCTAssertTrue(sheet.staticTexts["Archive Alpha?"].waitForExistence(timeout: 5), "the sheet names Alpha")
        let archive = sheet.buttons["Archive"].firstMatch
        await t.until("Archive enabled after the dry run") { archive.isEnabled }
        archive.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 15), "the sheet closes")
        XCTAssertTrue(t.treeRow("web/a").waitForNonExistence(timeout: 10), "web/a leaves the tree")
        try await t.eventually("web/a archived") { try await t.row("web/a") == nil }
        let group = archivedGroup(t)
        XCTAssertTrue(group.waitForExistence(timeout: 10), "web's Archived group")
        await t.until("Archived · 1 (\(group.label))") { group.label == "Archived workspaces, 1" }
        XCTAssertEqual(group.value as? String, "collapsed", "folded at first")
        XCTAssertFalse(archivedRow(t, id).exists, "its rows hidden while folded")
        await t.until("the project takes the selection") { t.projectRow("web").isSelected }
        XCTAssertTrue(t.treeRow("web/b").exists, "web/b stays")
    }

    /// The quick archive: ⌘⌫ on a worktree that passes every check (Beta has
    /// no commit that is yet to land; Alpha's yellow check opens the sheet)
    /// archives it without the sheet and moves the selection to the next row; the
    /// note above the foot offers Undo, which restores it with its branch.
    /// The hover Archive on a landed row needs a merged branch the fixture
    /// cannot wait for: it stays on the hand test (the pointer's onHover does
    /// not reach SwiftUI in the VM either).
    @MainActor
    func testQuickArchiveAndUndo() async throws {
        let (t, _) = try await archivedStaged()
        await t.launchSelecting("web/b")
        t.app.typeKey(.delete, modifierFlags: .command)
        let note = t.element("sidebar.archiveNote")
        XCTAssertTrue(note.waitForExistence(timeout: 15), "the Undo note above the foot")
        XCTAssertFalse(t.app.sheets.firstMatch.exists, "no sheet: every check was green")
        XCTAssertTrue(t.treeRow("web/b").waitForNonExistence(timeout: 10), "web/b leaves the tree")
        await t.until("the selection moves to the next row") { t.treeRow("web/a").isSelected }

        let undo = t.element("sidebar.archiveUndo")
        XCTAssertTrue(undo.exists, "Undo")
        undo.click()
        XCTAssertTrue(t.treeRow("web/b").waitForExistence(timeout: 15), "Undo restores web/b")
        XCTAssertTrue(note.waitForNonExistence(timeout: 10), "the note goes once Undo ran")
    }

    /// The group unfolds and folds by a click, by → and ←; ↑↓
    /// reach it from the workspace above and go on to its rows.
    @MainActor
    func testArchivedGroupFoldsByClickAndKeys() async throws {
        let (t, ids) = try await archivedStaged(archive: ["a"])
        await t.launchSelecting("web/b")
        let group = archivedGroup(t), row = archivedRow(t, ids["a"])
        XCTAssertTrue(group.waitForExistence(timeout: 10), "web's Archived group")
        XCTAssertEqual(group.label, "Archived workspaces, 1")
        XCTAssertEqual(group.value as? String, "collapsed")
        XCTAssertFalse(row.exists)

        // A click unfolds it: the row under the group; another folds it.
        group.click()
        XCTAssertTrue(row.waitForExistence(timeout: 5), "a click unfolds the group")
        XCTAssertEqual(group.value as? String, "expanded")
        XCTAssertTrue(row.label.hasPrefix("Alpha, archived "), row.label)
        XCTAssertGreaterThan(row.frame.minY, group.frame.minY, "the row under its group")
        group.click()
        XCTAssertTrue(row.waitForNonExistence(timeout: 5), "a second click folds it")
        XCTAssertEqual(group.value as? String, "collapsed")

        // Keys: ↓ from the last workspace reaches the group; → unfolds it,
        // ↓ the archived row (its history shows), ↑ back, ← from the row
        // its group, ← folds it, ← again its project.
        let last = try XCTUnwrap(treeOrder(t).filter { $0.hasPrefix("web/") }.last)
        t.treeRow(last).click()
        await t.until("\(last) selected") { t.treeRow(last).isSelected }
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ from \(last) selects the group") { group.isSelected }
        t.app.typeKey(.rightArrow, modifierFlags: [])
        XCTAssertTrue(row.waitForExistence(timeout: 5), "→ unfolds the group")
        XCTAssertEqual(group.value as? String, "expanded")
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ selects the archived row") { row.isSelected }
        XCTAssertTrue(t.element("history").waitForExistence(timeout: 10), "↓ onto the row shows its history")
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ on the last row stays") { row.isSelected }
        t.app.typeKey(.upArrow, modifierFlags: [])
        await t.until("↑ back on the group") { group.isSelected }
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ on the row again") { row.isSelected }
        t.app.typeKey(.leftArrow, modifierFlags: [])
        await t.until("← on a row selects its group") { group.isSelected }
        XCTAssertTrue(row.exists, "still unfolded")
        t.app.typeKey(.leftArrow, modifierFlags: [])
        XCTAssertTrue(row.waitForNonExistence(timeout: 5), "← folds the group")
        XCTAssertEqual(group.value as? String, "collapsed")
        t.app.typeKey(.leftArrow, modifierFlags: [])
        await t.until("← on a folded group selects its project") { t.projectRow("web").isSelected }

        // ↑ from the folded group: the last workspace again.
        t.treeRow(last).click()
        await t.until("\(last) selected") { t.treeRow(last).isSelected }
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ selects the group") { group.isSelected }
        t.app.typeKey(.downArrow, modifierFlags: [])
        await t.until("↓ on the folded group, the tree's last row, stays") { group.isSelected }
        t.app.typeKey(.upArrow, modifierFlags: [])
        await t.until("↑ from the group selects \(last)") { t.treeRow(last).isSelected }
    }

    /// An archived row shows its history in the middle: the
    /// header with the title, “archived …”, the kept branch and Restore…,
    /// the run's words and the closing line; no composer, no agent chip.
    @MainActor
    func testArchivedRowShowsHistory() async throws {
        let (t, ids) = try await archivedStaged(archive: ["a"])
        await t.launchSelecting("web/b")
        let composer = t.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Message to'")).firstMatch
        XCTAssertTrue(t.element("header.agent").waitForExistence(timeout: 10), "web/b's agent chip")
        XCTAssertTrue(composer.waitForExistence(timeout: 10),
                      "web/b has a composer; text views: \(t.app.textViews.allElementsBoundByIndex.map { "\($0.identifier)|\($0.label)" })")

        let group = archivedGroup(t), row = archivedRow(t, ids["a"])
        XCTAssertTrue(group.waitForExistence(timeout: 10))
        group.click()
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.click()
        await t.until("the archived row selected") { row.isSelected }
        let history = t.element("history")
        XCTAssertTrue(history.waitForExistence(timeout: 10), "the history")
        XCTAssertTrue(t.element("history.restore").waitForExistence(timeout: 10), "Restore… in its header")
        let branch = t.element("history.branch")
        XCTAssertTrue(branch.waitForExistence(timeout: 5), "the branch chip")
        // Texts carry their words as the label or as the value.
        let texts = { history.staticTexts.allElementsBoundByIndex.map { "\($0.label)|\($0.value as? String ?? "")" } }
        var header = await t.until("the header's title “Alpha · web”") { texts().contains { $0.hasPrefix("Alpha · web|") } }
        header = await t.until("“archived <day>” in the header") { texts().contains { $0.contains("|archived ") || $0.hasPrefix("archived ") } } && header
        header = await t.until("“1 run” in the header") { texts().contains { $0.contains("1 run") } } && header
        if !header { XCTFail("the history's texts: \(texts())") }
        // One snapshot of the history, not a query per element (slow).
        await t.until("the run's words “wrote a.txt”") { history.debugDescription.contains("wrote a.txt") }
        XCTAssertTrue(t.element("history.archivedLine").waitForExistence(timeout: 10), "the closing “archived … · worktree removed” line")
        XCTAssertFalse(composer.exists, "no composer in the history")
        XCTAssertFalse(t.element("header.agent").exists, "no agent chip: nothing runs here")
        XCTAssertFalse(t.treeRow("web/b").isSelected, "no live workspace selected meanwhile")

        // Back on a live workspace: the composer returns.
        t.treeRow("web/b").click()
        XCTAssertTrue(history.waitForNonExistence(timeout: 10), "the history leaves")
        XCTAssertTrue(composer.waitForExistence(timeout: 10), "the composer returns")
    }

    /// Restore… in the history's header opens the sheet with
    /// the old name; a name another workspace has is refused with the next
    /// free one; Restore with a first prompt makes the workspace again and
    /// selects it, its run under a “restored from archive” divider with
    /// the archived run above; the archived one stays in the group.
    @MainActor
    func testRestoreFromHistory() async throws {
        let (t, ids) = try await archivedStaged(archive: ["a", "c"])
        await t.launchSelecting("web/b")
        let group = archivedGroup(t), row = archivedRow(t, ids["a"]), other = archivedRow(t, ids["c"])
        XCTAssertTrue(group.waitForExistence(timeout: 10))
        XCTAssertEqual(group.label, "Archived workspaces, 2")
        group.click()
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        XCTAssertTrue(other.exists, "both archived rows")
        row.click()
        let restoreButton = t.element("history.restore")
        XCTAssertTrue(restoreButton.waitForExistence(timeout: 10), "Restore… in the history")
        restoreButton.click()

        let sheet = t.app.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 10), "the Restore sheet")
        let name = t.element("restore.name"), go = t.element("restore.button")
        XCTAssertTrue(name.waitForExistence(timeout: 5))
        // VoiceOver reads the sheet's own words: its title, the repo lines.
        let sheetTexts = { sheet.staticTexts.allElementsBoundByIndex.map { "\($0.label)|\($0.value as? String ?? "")" } }
        let titled = await t.holds(within: 3) { sheetTexts().contains { $0.contains("Restore “Alpha”?") } }
        XCTAssertTrue(titled, "the sheet's title is read as it shows: \(sheetTexts())")
        XCTAssertEqual(go.label, "Restore")
        XCTAssertEqual(name.value as? String, "a", "the old name")
        await t.until("Restore enabled after the dry run") { go.isEnabled }

        // A name web/b has: refused, with the next free one.
        name.click()
        name.typeKey("a", modifierFlags: .command)
        name.typeText("b")
        let suggestion = t.element("restore.useSuggestion")
        XCTAssertTrue(suggestion.waitForExistence(timeout: 10), "a taken name offers the next free one")
        XCTAssertTrue(suggestion.label.hasPrefix("Use b-"), suggestion.label)
        XCTAssertFalse(go.isEnabled, "Restore is off while the name is taken")
        name.typeKey("a", modifierFlags: .command)
        name.typeText("a")
        XCTAssertTrue(suggestion.waitForNonExistence(timeout: 10), "its own name is free")
        await t.until("Restore enabled again") { go.isEnabled }

        // A first prompt starts the agent at once (lower case: no keyword).
        let prompt = t.element("restore.prompt")
        XCTAssertTrue(prompt.exists, "the prompt field")
        prompt.click()
        prompt.typeText("hello again")
        go.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 20), "the sheet closes")
        let restored = t.treeRow("web/a")
        XCTAssertTrue(restored.waitForExistence(timeout: 15), "web/a back in the tree")
        // Selected: its tree row, or once its turn ended and it waits for
        // review, its inbox row (Sidebar.isTreeSelected); either way the
        // middle shows it.
        // Read the labels: a predicate on the label (UITestApp.header) did
        // not find this title, built from text runs, though it showed.
        let headed = await t.holds(within: 10) { t.app.staticTexts.allElementsBoundByIndex.contains { $0.label == "Alpha · web" } }
        XCTAssertTrue(headed, "its header, under the old title “Alpha · web”")
        await t.until("the restored workspace selected") { restored.isSelected || t.element("inbox.row.web/a").isSelected }
        XCTAssertFalse(t.treeRow("web/b").isSelected, "web/b no longer selected")
        XCTAssertFalse(t.element("history").exists, "the history left")
        try await t.eventually("web/a restored from its archived id") {
            try await t.row("web/a")?.workspace.restoredFrom == ids["a"]
        }
        try await t.eventually("the restored agent's first turn", timeout: 20) {
            try await t.row("web/a")?.session?.state == SessionState.awaitingInput
        }

        // The new run sits under “restored from archive · archived <day>”,
        // the archived run's words above it (they load as the top shows).
        let says = { (e: XCUIElement, words: String) in e.label.contains(words) || (e.value as? String ?? "").contains(words) }
        let dividers = { t.app.descendants(matching: .any).matching(identifier: "transcript.runDivider").allElementsBoundByIndex }
        let divider = { dividers().first { says($0, "restored from archive") } }
        let earlier = { (t.app.textViews.allElementsBoundByIndex + t.app.staticTexts.allElementsBoundByIndex).first { says($0, "wrote a.txt") } }
        let shown = await t.until("the “restored from archive” divider") { divider() != nil }
        if !shown { XCTFail("run dividers: \(dividers().map(\.label))") }
        let window = t.app.windows["main"]
        await t.until("the archived run's words") { window.debugDescription.contains("wrote a.txt") }
        if let d = divider(), let e = earlier() {
            XCTAssertLessThan(e.frame.minY, d.frame.minY, "the archived run above the divider")
        }

        // The archived workspace stays in the group: the history the new
        // one's runs continue from (restored_from).
        XCTAssertEqual(group.label, "Archived workspaces, 2", "the group keeps both")
        XCTAssertTrue(row.exists, "the restored one's archive stays listed")
        XCTAssertTrue(other.exists, "the other stays")
    }

    @MainActor
    func testPurgeArchivedHistory() async throws {
        let (t, ids) = try await archivedStaged(archive: ["a", "c"])
        await t.launchSelecting("web/b")
        let group = archivedGroup(t), row = archivedRow(t, ids["a"]), other = archivedRow(t, ids["c"])
        XCTAssertTrue(group.waitForExistence(timeout: 10))
        group.click()
        XCTAssertTrue(row.waitForExistence(timeout: 5))

        row.rightClick()
        let menu = await contextItem(t, "Purge History…")
        XCTAssertNotNil(menu, "the archived row offers purge")
        menu?.click()
        let sheet = t.app.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 5))
        let details = t.element("purge.details")
        XCTAssertTrue(details.waitForExistence(timeout: 5), "the purge sheet describes what stays")
        XCTAssertTrue(details.label.contains("branches") || (details.value as? String ?? "").contains("branches"),
                      "the sheet says the branches stay")
        sheet.buttons["Cancel"].click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 5))
        XCTAssertTrue(row.exists)

        row.click()
        let purge = t.element("history.purge")
        XCTAssertTrue(purge.waitForExistence(timeout: 5))
        purge.click()
        let confirm = t.element("purge.confirm")
        XCTAssertTrue(confirm.waitForExistence(timeout: 5))
        confirm.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 10))
        XCTAssertTrue(row.waitForNonExistence(timeout: 10))
        XCTAssertTrue(other.exists, "purge is scoped to the selected archived id")
    }

}
