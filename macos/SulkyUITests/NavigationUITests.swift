import AppKit
import Foundation
import SulkyKit
import XCTest

/// The hand test's “App: window and navigation” items (docs/handtest.md)
/// that only the real window decides: the narrow window's two sidebars,
/// the header's “+n” chip, the views with their keys, the project pop-up
/// and Back, the Board's arrow keys, the Started list and Started by, and
/// the key overlay with single keys turned off. XCUITest cannot size a
/// window, and dragging its edge did not move it in the VM: the window
/// takes Window › Move & Resize › Fill to be wide and Left to be narrow.
final class NavigationUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Staging

    /// web and api, with `web/a` (Alpha) and `api/c` (Gamma) after a turn
    /// each, and `web/b` (Beta) too with `beta`.
    @MainActor
    private func twoProjects(beta: Bool = false) async throws -> UITestApp {
        var o = DaemonFixture.Options()
        var api = DaemonFixture.Project()
        api.id = "api"
        api.repos = ["api"]
        o.projects.append(api)
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        if beta { try await t.idle("web/b", title: "Beta") }
        try await t.idle("api/c", title: "Gamma")
        return t
    }

    /// web (agent_workspaces = start): the planner `web/<planner>` (Plan
    /// the work), whose agent started each of `kids` (titled as given);
    /// `chips` adds a run script (the Run chip) and a subagent in the
    /// planner's last turn (the Subagents chip).
    @MainActor
    private func planner(_ name: String = "plan", kids: [(name: String, title: String)], chips: Bool = false) async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.projects[0].extra = "agent_workspaces = \"start\""
        if chips { o.projects[0].run = "sleep 30" }
        let t = try await UITestApp(o)
        t.stopAfter(self)
        let plan = "web/" + name
        try await t.idle(plan, title: "Plan the work")
        for kid in kids {
            try await t.say(plan, #"MCPCALL:sulky.start_workspace {"name":"\#(kid.name)","prompt":"hello kid"}"#, want: "mcp ok")
            try await t.eventually("web/\(kid.name) started by \(plan)", timeout: 20) {
                let r = try await t.row("web/" + kid.name)
                return r?.workspace.spawnedByWorkspace == plan && r?.session?.state == SessionState.awaitingInput
            }
            try await t.retitle("web/" + kid.name, kid.title)
        }
        if chips { try await t.say(plan, "SUBAGENT", want: "subagent") }
        return t
    }

    // MARK: The window

    /// Window › Fill, or Window › Move & Resize › `item`; returns the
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

    /// The left sidebar is on screen: web/a's tree row can be hit.
    @MainActor
    private func sidebarShown(_ t: UITestApp) -> Bool {
        let row = t.treeRow("web/a")
        return row.exists && row.isHittable
    }

    /// The sidebar's state for messages: the tree row, the foot's daemon
    /// line and the split view's toggle.
    @MainActor
    private func sidebarState(_ t: UITestApp) -> String {
        let row = t.treeRow("web/a"), foot = t.element("foot.daemon")
        let toggle = t.app.windows.firstMatch.buttons.matching(NSPredicate(format: "label ENDSWITH 'Sidebar'")).firstMatch
        return "row \(row.exists)/\(row.exists && row.isHittable) \(row.exists ? "\(row.frame)" : ""), foot \(foot.exists)/\(foot.exists && foot.isHittable), toggle '\(toggle.exists ? toggle.label : "none")', files \(filesOpen(t))"
    }

    /// The session header shows “<title> · <project>”. A predicate on the
    /// title (UITestApp's `header`, even CONTAINS) did not find it in the
    /// VM, though the label read back as “Kid One · web”: the header's
    /// labels are read and compared here, without invisible characters.
    @MainActor
    private func headerShows(_ t: UITestApp, _ title: String, in project: String = "web") -> Bool {
        headerLabels(t).contains { Self.visible($0) == "\(title) · \(project)" }
    }

    @MainActor
    private func headerLabels(_ t: UITestApp) -> [String] {
        t.app.staticTexts.matching(NSPredicate(format: "label ENDSWITH ' · web' OR label ENDSWITH ' · api'"))
            .allElementsBoundByIndex.map(\.label)
    }

    /// The text as it reads: format and ignorable characters dropped,
    /// every kind of space a plain one.
    static func visible(_ s: String) -> String {
        var out = String.UnicodeScalarView()
        for u in s.unicodeScalars where !u.properties.isDefaultIgnorableCodePoint && u.properties.generalCategory != .format {
            out.append(u.properties.isWhitespace ? " " : u)
        }
        return String(out)
    }

    @MainActor
    private func filesOpen(_ t: UITestApp) -> Bool { t.element("files.sidebar").exists }

    /// What the window and the screen are, for messages.
    @MainActor
    private func sizes(_ t: UITestApp) -> String {
        "window \(Int(t.app.windows.firstMatch.frame.width)), screen \(Int(NSScreen.screens.first?.frame.width ?? 0))"
    }

    /// The session header's title (“Alpha · web”), for messages.
    @MainActor
    private func shownHeader(_ t: UITestApp) -> String {
        // Non-ASCII spelled out, so a stray character shows.
        headerLabels(t).map { l in
            l.unicodeScalars.map { $0.isASCII || $0 == "·" ? String($0) : String(format: "\\u{%04X}", $0.value) }.joined()
        }.joined(separator: " | ")
    }

    /// The view the capsule shows (its selected segment).
    @MainActor
    private func shownView(_ t: UITestApp) -> String? {
        let bar = t.app.windows.firstMatch.toolbars.firstMatch
        for name in ["Inbox", "Board", "Git", "Activity"] {
            let s = bar.radioButtons[name].firstMatch
            if s.exists, s.isSelected || (s.value as? Int) == 1 || (s.value as? NSNumber)?.intValue == 1 { return name }
        }
        return nil
    }

    /// The project pop-up's title: All Projects or the project.
    @MainActor
    private func scopeTitle(_ t: UITestApp) -> String {
        let e = t.element("toolbar.scope")
        guard e.exists else { return "<no pop-up>" }
        if !e.label.isEmpty { return e.label }
        if !e.title.isEmpty { return e.title }
        return (e.value as? String) ?? ""
    }

    /// `until` whose message is read when it fails, so it says what the
    /// window showed then.
    @MainActor
    private func wait(_ t: UITestApp, _ what: () -> String, timeout: TimeInterval = 10, _ cond: () -> Bool) async {
        if await t.holds(within: timeout, cond) { return }
        XCTFail("timed out waiting for: \(what())")
    }

    /// Waits until the capsule shows `view` and the pop-up says `scope`.
    @MainActor
    private func expect(_ t: UITestApp, _ view: String, scope: String, after what: String) async {
        await wait(t, { "\(what): \(view), \(scope) [shows \(shownView(t) ?? "none"), pop-up \(scopeTitle(t))]" }) {
            shownView(t) == view && scopeTitle(t) == scope
        }
    }

    /// Picks a project (or All Projects) in the toolbar's pop-up.
    @MainActor
    private func pickScope(_ t: UITestApp, _ title: String) {
        let popup = t.element("toolbar.scope")
        XCTAssertTrue(popup.waitForExistence(timeout: 5), "the project pop-up")
        popup.click()
        let item = t.app.menuItems.matching(NSPredicate(format: "title == %@ OR label == %@ OR title BEGINSWITH %@", title, title, title + " ")).firstMatch
        XCTAssertTrue(item.waitForExistence(timeout: 5), "\(title) in the project pop-up")
        item.click()
    }

    /// Elements whose identifier starts with `prefix`, by identifier.
    @MainActor
    private func ids(_ t: UITestApp, _ prefix: String) -> Set<String> {
        let all = t.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", prefix)).allElementsBoundByIndex
        return Set(all.map(\.identifier))
    }

    // MARK: 1. Narrow window

    /// Below 1,180 pt the files sidebar closes first; opening it hides the
    /// left sidebar, and showing the left one closes it again.
    @MainActor
    func testNarrowWindowSidebarsTakeTurns() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")

        let wide = await resize(t, "Fill")
        XCTAssertGreaterThanOrEqual(wide, 1180, "Fill makes the window wide [\(sizes(t))]")
        if !filesOpen(t) { t.app.typeKey("i", modifierFlags: [.command, .option]) }
        await wait(t, { "wide: files open beside the sidebar [\(sizes(t)); \(sidebarState(t))]" }) { filesOpen(t) && sidebarShown(t) }

        let narrow = await resize(t, "Left")
        XCTAssertLessThan(narrow, 1180, "Left makes the window narrow [\(sizes(t))]")
        await wait(t, { "narrow: files close first, the sidebar stays [\(sizes(t)); \(sidebarState(t))]" }) { !filesOpen(t) && sidebarShown(t) }

        // ⌥⌘I opens files: the left sidebar makes way.
        t.app.typeKey("i", modifierFlags: [.command, .option])
        await wait(t, { "files open, the sidebar hidden [\(sizes(t)); \(sidebarState(t))]" }) { filesOpen(t) && !sidebarShown(t) }

        // The split view's Show Sidebar shows it: files close. (⌃⌘S did
        // not show it in the VM while files were open.)
        let toggle = t.app.windows.firstMatch.buttons["Show Sidebar"].firstMatch
        XCTAssertTrue(toggle.waitForExistence(timeout: 5), "the split view's Show Sidebar [\(sidebarState(t))]")
        toggle.click()
        await wait(t, { "the sidebar shown, files closed [\(sizes(t)); \(sidebarState(t))]" }) { sidebarShown(t) && !filesOpen(t) }

        await resize(t, "Return to Previous Size")
    }

    // MARK: 2. The “+n” chip

    /// In a narrow window the last chips fold into “+n”, whose popover
    /// lists them; a row there shows that chip's own popover.
    @MainActor
    func testNarrowHeaderFoldsChipsIntoMore() async throws {
        let t = try await planner("plan-the-quarterly-roadmap", kids: [("kid", "Kid")], chips: true)
        await t.launchSelecting("web/plan-the-quarterly-roadmap")
        let started = t.element("header.started"), more = t.element("header.more")

        await resize(t, "Fill")
        if filesOpen(t) { t.app.typeKey("i", modifierFlags: [.command, .option]) }
        await wait(t, { "wide: every chip shows, no +n [\(sizes(t)); started \(started.exists), +n \(more.exists)]" }, timeout: 15) {
            started.exists && t.element("header.subagents").exists && t.element("header.run").exists && !more.exists
        }

        await resize(t, "Left")
        await wait(t, { "narrow: Started folds into +n [\(sizes(t)); started \(started.exists), +n \(more.exists)]" }) { more.exists && !started.exists }
        XCTAssertTrue(more.label.hasSuffix("more facts"), "+n's label: \(more.label)")

        more.click()
        let popover = t.app.popovers.firstMatch
        XCTAssertTrue(popover.waitForExistence(timeout: 5), "+n opens its popover")
        let row = popover.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Started'")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5), "the popover lists Started: \(popover.buttons.allElementsBoundByIndex.map(\.label))")
        row.click()
        XCTAssertTrue(t.element("started.list").waitForExistence(timeout: 5), "Started's row shows the Started list in its place")
        XCTAssertTrue(t.element("started.row.web/kid").exists, "the list has the workspace it started")
        more.click()
        XCTAssertTrue(popover.waitForNonExistence(timeout: 5), "a second click on +n closes it")

        await resize(t, "Return to Previous Size")
    }

    // MARK: 3. Views, the project pop-up and Back

    /// ⌘1–⌘4 and ⇧⌘[ / ⇧⌘] switch the views; the pop-up narrows Board,
    /// Git and Activity, never the Inbox; ⌘[ goes back through views and
    /// projects.
    @MainActor
    func testViewsScopeAndBack() async throws {
        let t = try await twoProjects()
        await t.launchSelecting("web/a")
        let all = "All Projects"
        await expect(t, "Inbox", scope: all, after: "launch")

        for (key, view) in [("2", "Board"), ("3", "Git"), ("4", "Activity"), ("1", "Inbox")] {
            t.app.typeKey(key, modifierFlags: .command)
            await expect(t, view, scope: all, after: "⌘\(key)")
        }
        // ⇧⌘[ / ⇧⌘] and ⌘[ as keys: on the US layout (the VM's German one
        // has the brackets on ⌥5 and ⌥6).
        try await t.withUSLayout(self) {
            for (next, view) in [(true, "Board"), (true, "Git"), (false, "Board"), (false, "Inbox"), (false, "Activity")] {
                t.app.typeKey(next ? "]" : "[", modifierFlags: [.command, .shift])
                await expect(t, view, scope: all, after: next ? "⇧⌘]" : "⇧⌘[")
            }

            // Activity across every project, then narrowed to web: the view
            // stays, the project groups go.
            XCTAssertTrue(t.element("activity.group.web").waitForExistence(timeout: 15), "Activity groups by project")
            pickScope(t, "web")
            await expect(t, "Activity", scope: "web", after: "the pop-up's web")
            XCTAssertTrue(t.element("activity.group.web").waitForNonExistence(timeout: 5), "narrowed Activity has no project groups")
            t.app.typeKey("[", modifierFlags: .command)
            await expect(t, "Activity", scope: all, after: "Back from narrowed Activity")
            XCTAssertTrue(t.element("activity.group.api").waitForExistence(timeout: 10), "every project's group again")

            pickScope(t, "web")
            await expect(t, "Activity", scope: "web", after: "web again")
            t.app.typeKey("3", modifierFlags: .command)
            await expect(t, "Git", scope: "web", after: "⌘3 keeps the project")
            t.app.typeKey("2", modifierFlags: .command)
            await expect(t, "Board", scope: "web", after: "⌘2 keeps the project")
            XCTAssertTrue(t.element("board.card.web/a").waitForExistence(timeout: 10), "web's card on the narrowed Board")
            XCTAssertFalse(t.element("board.card.api/c").exists, "no card of api on web's Board")

            // The Inbox is never narrowed; ⌘2 comes back to web's Board.
            t.app.typeKey("1", modifierFlags: .command)
            await expect(t, "Inbox", scope: all, after: "⌘1")
            t.app.typeKey("2", modifierFlags: .command)
            await expect(t, "Board", scope: "web", after: "⌘2 from the Inbox")

            // Back (⌘[) through what showed: the Inbox, web's Board, web's Git.
            t.app.typeKey("[", modifierFlags: .command)
            await expect(t, "Inbox", scope: all, after: "Back from web's Board")
            t.app.typeKey("[", modifierFlags: .command)
            await expect(t, "Board", scope: "web", after: "Back from the Inbox")
            t.app.typeKey("[", modifierFlags: .command)
            await expect(t, "Git", scope: "web", after: "Back from web's Board")

            // All Projects widens again.
            pickScope(t, all)
            await expect(t, "Git", scope: all, after: "the pop-up's All Projects")
        }
    }

    // MARK: 4. Board keys, Git and Activity across projects

    /// The Board's arrow keys move between cards and ↩ opens one; Git and
    /// Activity across every project show a section per project.
    @MainActor
    func testBoardKeysAndSectionsPerProject() async throws {
        let t = try await twoProjects(beta: true)
        t.launch()
        t.app.typeKey("2", modifierFlags: .command)
        let refs = ["web/a", "web/b", "api/c"]
        for ref in refs { XCTAssertTrue(t.element("board.card." + ref).waitForExistence(timeout: 15), "\(ref)'s card on the Board") }

        // The columns as they stand, left to right, top to bottom.
        let frames = Dictionary(uniqueKeysWithValues: refs.map { ($0, t.element("board.card." + $0).frame) })
        let byProject = Dictionary(grouping: refs) { String($0.split(separator: "/")[0]) }
        let columns = byProject.values
            .map { $0.sorted { frames[$0]!.minY < frames[$1]!.minY } }
            .sorted { frames[$0[0]]!.minX < frames[$1[0]]!.minX }
        let titles = ["web/a": "Alpha", "web/b": "Beta", "api/c": "Gamma"]

        // BoardView.move: ↑↓ within a column, ←→ to the same row of the
        // next column (or its last).
        var at = (c: 0, r: 0)
        func press(_ keys: [XCUIKeyboardKey]) {
            for key in keys {
                t.app.typeKey(key, modifierFlags: [])
                switch key {
                case .upArrow: at.r = max(0, at.r - 1)
                case .downArrow: at.r = min(columns[at.c].count - 1, at.r + 1)
                case .leftArrow: if at.c > 0 { at.c -= 1; at.r = min(at.r, columns[at.c].count - 1) }
                case .rightArrow: if at.c + 1 < columns.count { at.c += 1; at.r = min(at.r, columns[at.c].count - 1) }
                default: break
                }
            }
        }

        // A click selects a card and gives the Board the keys; the arrows
        // move from there, ↩ opens the card they reached.
        let rounds: [(start: (c: Int, r: Int), keys: [XCUIKeyboardKey])] = [
            ((0, 0), [.rightArrow, .downArrow]),
            ((columns.count - 1, columns[columns.count - 1].count - 1), [.upArrow, .leftArrow]),
        ]
        for (i, round) in rounds.enumerated() {
            if i > 0 {
                t.app.typeKey("2", modifierFlags: .command)
                XCTAssertTrue(t.element("board.card.web/a").waitForExistence(timeout: 10), "back on the Board")
            }
            at = round.start
            let from = columns[at.c][at.r]
            // Near its top: a selected or hovered card grows a Reply… field
            // at its foot, which would take the keys.
            t.element("board.card." + from).coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.15)).click()
            press(round.keys)
            let ref = columns[at.c][at.r]
            XCTAssertNotEqual(ref, from, "the keys move off the clicked card")
            let title = titles[ref]!, project = String(ref.split(separator: "/")[0])
            t.app.typeKey(.return, modifierFlags: [])
            await wait(t, { "↩ after a click on \(from) and \(round.keys.count) arrows opens \(ref) [columns \(columns), shows \(shownView(t) ?? "none"), header \(shownHeader(t))]" }) {
                headerShows(t, title, in: project) && shownView(t) == "Inbox"
            }
        }

        // Git and Activity across every project: a section each.
        t.app.typeKey("3", modifierFlags: .command)
        await wait(t, { "Git: a section per project [\(ids(t, "git.section."))]" }, timeout: 15) {
            ids(t, "git.section.") == ["git.section.web", "git.section.api"]
        }
        t.app.typeKey("4", modifierFlags: .command)
        await wait(t, { "Activity: a group per project [\(ids(t, "activity.group."))]" }, timeout: 15) {
            ids(t, "activity.group.") == ["activity.group.web", "activity.group.api"]
        }
    }

    // MARK: 5. Started and Started by

    /// The Started chip's list: a click on a row opens that workspace, ↓
    /// and ↩ open the next; Started by opens the planner, ⌘[ comes back.
    @MainActor
    func testStartedListAndStartedBy() async throws {
        let t = try await planner(kids: [("kid1", "Kid One"), ("kid2", "Kid Two")])
        await t.launchSelecting("web/plan")
        let plan = { self.headerShows(t, "Plan the work") }, one = { self.headerShows(t, "Kid One") }, two = { self.headerShows(t, "Kid Two") }
        let chip = t.element("header.started")
        XCTAssertTrue(chip.waitForExistence(timeout: 10), "the Started chip")

        // A click on a row opens it.
        chip.click()
        XCTAssertTrue(t.element("started.list").waitForExistence(timeout: 5), "the Started list")
        let row = t.element("started.row.web/kid1")
        XCTAssertTrue(row.waitForExistence(timeout: 5), "Kid One's row")
        XCTAssertTrue(t.element("started.row.web/kid2").exists, "Kid Two's row")
        let frames = "row \(row.frame), list \(t.element("started.list").frame), hittable \(row.isHittable)"
        row.click()
        await wait(t, { "the row opens Kid One [header \(shownHeader(t)); \(frames)]" }) { one() }
        XCTAssertFalse(t.element("started.list").exists, "the list closes")

        // Started by opens the planner; ⌘[ comes back.
        let by = t.element("header.startedBy")
        XCTAssertTrue(by.waitForExistence(timeout: 5), "Started by in Kid One")
        by.click()
        await wait(t, { "Started by opens the planner [header \(shownHeader(t))]" }) { plan() }
        // Back (⌘[) is meant to come back (guide/app.md › Started by), but
        // goBack() steps back through views and projects only: Started by
        // keeps the Inbox, so there is no step to go back to, and the
        // planner stays. Non-strict, so the day it works this still passes.
        let backItem = t.menuBarItem("Go").menuItems["Back"].firstMatch
        let enabled = backItem.exists && backItem.isEnabled
        try await t.withUSLayout(self) { t.app.typeKey("[", modifierFlags: .command) }
        let back = await t.holds(within: 5) { one() }
        // A disabled item leaves its menu open: Esc closes it, or the next
        // click would only close the menu.
        if backItem.exists && backItem.isHittable { t.escape() }
        _ = await t.holds(within: 3) { !(backItem.exists && backItem.isHittable) }
        let after = shownHeader(t)
        // The xcresult keeps an expected failure's reason, not its message:
        // what Back showed goes into an activity's name.
        XCTContext.runActivity(named: "after Back (enabled \(enabled)): Kid One shown \(back), header \(after), view \(shownView(t) ?? "none")") { _ in }
        XCTAssertTrue(back, "Back (⌘[) comes back to Kid One [header \(after)]")

        // ↓ ↩ in the list open the second row.
        if !plan() {
            t.treeRow("web/plan").click()
            await t.until("the planner again") { plan() }
        }
        XCTAssertTrue(chip.waitForExistence(timeout: 5))
        chip.click()
        XCTAssertTrue(t.element("started.list").waitForExistence(timeout: 5), "the Started list again")
        t.app.typeKey(.downArrow, modifierFlags: [])
        t.app.typeKey(.return, modifierFlags: [])
        await wait(t, { "↓ ↩ open Kid Two [header \(shownHeader(t))]" }) { two() }
    }

    // MARK: 6. The key overlay and single keys

    /// `?` and Help › Keyboard Shortcuts show the key overlay; with single
    /// keys turned off in Settings › Keyboard `?` does nothing in a list,
    /// the menu still shows it and its foot says they are off. (⌘/ does
    /// not arrive on the VM's German layout.)
    @MainActor
    func testKeyOverlayAndSingleKeysOff() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        t.launch()
        let overlay = t.element("help.overlay")
        let onBoard = {
            t.app.typeKey("1", modifierFlags: .command)
            t.app.typeKey("2", modifierFlags: .command)
            XCTAssertTrue(t.element("board.card.web/a").waitForExistence(timeout: 10), "the Board")
        }

        // `?` on the Board shows it, Esc closes it.
        onBoard()
        t.app.typeKey("?", modifierFlags: [])
        XCTAssertTrue(overlay.waitForExistence(timeout: 5), "? shows the key overlay")
        XCTAssertTrue(overlay.staticTexts["Single-key shortcuts are on – Settings › Keyboard"].exists, "its foot says single keys are on")
        t.escape()
        XCTAssertTrue(overlay.waitForNonExistence(timeout: 5), "Esc closes it")

        // The Help menu shows and hides it.
        t.clickMenu("Help", "Keyboard Shortcuts")
        XCTAssertTrue(overlay.waitForExistence(timeout: 5), "Help › Keyboard Shortcuts shows it")
        t.clickMenu("Help", "Keyboard Shortcuts")
        XCTAssertTrue(overlay.waitForNonExistence(timeout: 5), "the menu again hides it")

        // Settings › Keyboard: single keys off.
        t.app.typeKey(",", modifierFlags: .command)
        let tab = t.app.toolbars.buttons["Keyboard"].firstMatch
        XCTAssertTrue(tab.waitForExistence(timeout: 10), "Settings opens")
        tab.click()
        let toggle = t.app.checkBoxes.matching(NSPredicate(format: "label BEGINSWITH 'Single-key shortcuts'")).firstMatch
        XCTAssertTrue(toggle.waitForExistence(timeout: 5), "the single keys' checkbox")
        let on = { (toggle.value as? Int) == 1 || (toggle.value as? NSNumber)?.intValue == 1 }
        XCTAssertTrue(on(), "single keys start on")
        toggle.click()
        await t.until("single keys off") { !on() }
        let settings = t.app.windows["Keyboard"]
        settings.typeKey("w", modifierFlags: .command)
        XCTAssertTrue(settings.waitForNonExistence(timeout: 5), "Settings closes")

        // `?` no longer works in the Board's list; the menu still does.
        onBoard()
        t.app.typeKey("?", modifierFlags: [])
        let shown = await t.holds(within: 3) { overlay.exists }
        XCTAssertFalse(shown, "? does nothing with single keys off")
        t.clickMenu("Help", "Keyboard Shortcuts")
        XCTAssertTrue(overlay.waitForExistence(timeout: 5), "the menu still shows it")
        XCTAssertTrue(overlay.staticTexts["Single-key shortcuts are off – Settings › Keyboard"].exists, "its foot says single keys are off")
        t.clickMenu("Help", "Keyboard Shortcuts")
        XCTAssertTrue(overlay.waitForNonExistence(timeout: 5), "the menu hides it")
    }
}
