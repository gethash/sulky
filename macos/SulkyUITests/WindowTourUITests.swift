import AppKit
import Foundation
import SulkyKit
import XCTest

/// Not a check but a tour: opens every window, sheet, popover and panel the
/// app has and saves a screenshot of the screen for each to
/// /tmp/sulky-window-tour/<section>-<nn>-<name>.png, with the windows'
/// frames in `<section>-frames.txt`, so margins and layout can be looked
/// at on a real screen (the gallery renders offscreen, without sheets and
/// popovers). Each section starts the app afresh, so a crash costs only its
/// own shots; `<section>-progress.txt` says how far it got, `missing.txt`
/// what did not open. Run it in the VM with `make vm-tour` (see
/// docs/testing.md): it runs this class there, brings the folder back to
/// `.artifact/tour/` and shrinks the shots.
///
/// The variant comes from the environment (`make vm-tour TOUR_LANG=de
/// TOUR_APPEARANCE=dark TOUR_WIDTH=900`; xcodebuild forwards
/// `TEST_RUNNER_SULKY_TOUR_*` as `SULKY_TOUR_*`): the app's language
/// (launch arguments), Dark or Light (launch arguments, see `UITestApp`;
/// the app has no appearance setting of its own) and the main window's width (dragged
/// at its right edge, since XCUITest cannot size a window; a window never
/// gets narrower than its minimum, and `missing.txt` says what it became).
/// A variant's files are named `<lang>-<appearance>-w<width>-<section>-…`.
/// Menu titles are looked up in the app's own `Localizable.xcstrings`.
///
/// What the tour cannot reach: the Welcome window. SulkyApp opens it only
/// without `firstRunDone` and without `useExternalDaemon`, and the tests
/// run against an external daemon, so it stays closed (`missing.txt` says
/// so) instead of being forced.
final class WindowTourUITests: XCTestCase {
    static let dir = "/tmp/sulky-window-tour"

    /// What this run varies, from `SULKY_TOUR_LANG`, `SULKY_TOUR_APPEARANCE`
    /// and `SULKY_TOUR_WIDTH`; none set: English, the Mac's appearance, the
    /// window as it opens.
    struct Variant {
        var language = "en"
        var appearance: String?
        var width: Int?

        init(_ env: [String: String] = ProcessInfo.processInfo.environment) {
            if let l = env["SULKY_TOUR_LANG"], !l.isEmpty { language = l.lowercased() }
            if let a = env["SULKY_TOUR_APPEARANCE"], !a.isEmpty { appearance = a.lowercased() }
            if let w = env["SULKY_TOUR_WIDTH"].flatMap({ Int($0) }), w > 0 { width = w }
        }

        /// The prefix of every file of the run: empty for the default.
        var tag: String {
            var parts: [String] = []
            if language != "en" { parts.append(language) }
            if let appearance { parts.append(appearance) }
            if let width { parts.append("w\(width)") }
            return parts.isEmpty ? "" : parts.joined(separator: "-") + "-"
        }
    }

    static let variant = Variant()

    /// The app's own translations of its menu titles and tabs (English needs
    /// none), read from the catalog next to the app's sources: this file's
    /// path is the checkout's, where the tests were built.
    static let catalog: [String: String] = {
        guard WindowTourUITests.variant.language != "en" else { return [:] }
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sulky/Localizable.xcstrings")
        guard let data = try? Data(contentsOf: url),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let strings = root["strings"] as? [String: Any] else { return [:] }
        var out: [String: String] = [:]
        for (key, entry) in strings {
            let loc = (entry as? [String: Any])?["localizations"] as? [String: Any]
            let unit = (loc?[WindowTourUITests.variant.language] as? [String: Any])?["stringUnit"] as? [String: Any]
            if let value = unit?["value"] as? String { out[key] = value }
        }
        return out
    }()

    /// The system's own titles, which the catalog does not hold.
    static let systemTitles: [String: [String: String]] = ["Help": ["de": "Hilfe", "fr": "Aide", "es": "Ayuda"]]

    /// A title as the app shows it in the variant's language.
    private func tr(_ title: String) -> String {
        guard Self.variant.language != "en" else { return title }
        return Self.catalog[title] ?? Self.systemTitles[title]?[Self.variant.language] ?? title
    }

    private var t: UITestApp!
    private var section = ""
    private var n = 0
    private var frames = ""
    private var progress = ""

    override func setUp() {
        continueAfterFailure = true
        try? FileManager.default.createDirectory(atPath: Self.dir, withIntermediateDirectories: true)
    }

    /// web/a (Alpha) after two turns with a plan, tool output, an edit and
    /// a subagent; web/b waiting for an approval; api/c (Gamma) with a
    /// changed file; the fake GitHub behind every repo. `sessions: false`
    /// leaves the sessions out; `tweak` changes the daemon's setup.
    @MainActor
    private func staged(_ name: String, sessions: Bool = true,
                        tweak: (inout DaemonFixture.Options) -> Void = { _ in },
                        more: (() async throws -> Void)? = nil) async throws -> XCUIApplication {
        section = Self.variant.tag + name
        for f in (try? FileManager.default.contentsOfDirectory(atPath: Self.dir)) ?? [] where f.hasPrefix(section + "-") {
            try? FileManager.default.removeItem(atPath: Self.dir + "/" + f)
        }
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        o.forge = true
        var api = DaemonFixture.Project()
        api.id = "api"
        api.repos = ["api"]
        o.projects.append(api)
        tweak(&o)
        t = try await UITestApp(o, language: Self.variant.language, appearance: Self.variant.appearance)
        t.stopAfter(self)
        if sessions { try await stageSessions() }
        if let more { try await more() }
        t.launch()
        if let width = Self.variant.width { await resizeMainWindow(to: width) }
        try await pause(1.5)
        return t.app
    }

    @MainActor
    private func stageSessions() async throws {
        try await t.idle("web/a", prompt: "WRITE:notes.txt PLAN:3 TOOLOUT:4 EDIT", title: "Alpha")
        try await t.say("web/a", "READ:notes.txt SUBAGENT", want: "subagent")
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/b", prompt: "PERMIT"))
        try await t.eventually("web/b asks", timeout: 20) {
            try await self.t.row("web/b")?.session?.state == SessionState.needsApproval
        }
        try await t.idle("api/c", prompt: "WRITE:main.go", title: "Gamma")
    }

    /// Drags the main window's right edge to the width (XCUITest has no
    /// call to size a window) and says in missing.txt where it ended.
    @MainActor
    private func resizeMainWindow(to width: Int) async {
        let window = t.app.windows.firstMatch
        let target = CGFloat(width)
        for dx in [CGFloat(0), -3, 3] where abs(window.frame.width - target) > 8 {
            let frame = window.frame
            let origin = window.coordinate(withNormalizedOffset: .zero)
            let from = origin.withOffset(CGVector(dx: frame.width + dx, dy: frame.height / 2))
            let to = origin.withOffset(CGVector(dx: target + dx, dy: frame.height / 2))
            from.press(forDuration: 0.3, thenDragTo: to)
            try? await pause(0.8)
        }
        let now = window.frame.width
        if abs(now - target) > 8 { note("width \(width): the window is \(Int(now)) wide (dragging its edge did not get it there)") }
    }

    @MainActor
    private func selectAlpha() async {
        let row = t.treeRow("web/a")
        if row.waitForExistence(timeout: 10) {
            row.click()
            try? await pause(1)
        } else {
            note("tree row web/a")
        }
    }

    // MARK: Sections

    @MainActor
    func test1Inbox() async throws {
        let app = try await staged("1inbox")
        app.typeKey("1", modifierFlags: .command)
        await shot("inbox")
        let inboxRow = t.element("inbox.row.web/b")
        guard inboxRow.waitForExistence(timeout: 5) else { return note("inbox row web/b") }
        inboxRow.click()
        await shot("approval-selected")
        await surface("peek", open: { app.typeKey("y", modifierFlags: .command) })
        await surface("snooze", open: { self.menu("Inbox", "Snooze…") })
        // Esc in the composer would cancel the turn: the hint stays.
        await surface("deny-with-reason", open: { app.typeKey(.delete, modifierFlags: [.command, .option]) }, close: {})
        app.typeKey("2", modifierFlags: .command)
        try await pause(1)
        await shot("board")
        // The Board with the files sidebar (⌥⌘I): opened if it is closed,
        // shot, put back as it was.
        let files = t.element("files.sidebar")
        let filesWasOpen = files.exists
        if !filesWasOpen {
            app.typeKey("i", modifierFlags: [.command, .option])
            try await pause(1)
        }
        if files.waitForExistence(timeout: 3) { await shot("board-files-sidebar") } else { note("files.sidebar on the board") }
        if !filesWasOpen {
            app.typeKey("i", modifierFlags: [.command, .option])
            try await pause(0.6)
        }
        app.typeKey(.downArrow, modifierFlags: .command)
        try await pause(1)
        await shot("project-detail")
        // Activity (⌘4): its range capsule beside the project pop-up.
        app.typeKey("4", modifierFlags: .command)
        try await pause(1)
        await shot("activity")
    }

    @MainActor
    func test2Session() async throws {
        let app = try await staged("2session")
        await selectAlpha()
        await shot("session")
        await surface("agent-popover", open: { app.typeKey("i", modifierFlags: .command) })
        // ⌃⌘K did not open it: the ring in the composer is a button.
        let gauge = t.element("composer.context")
        if gauge.waitForExistence(timeout: 3) {
            await surface("context-popover", open: { gauge.click() })
        } else {
            note("composer.context (no context usage reported, so no ring)")
        }
        await surface("model-effort-popover", open: { app.typeKey("m", modifierFlags: [.command, .shift]) })
        for chip in ["header.run", "header.subagents", "header.started", "header.pr", "header.more", "header.branch"] {
            let e = t.element(chip)
            if e.exists {
                await surface("chip-" + chip.replacingOccurrences(of: "header.", with: ""),
                              open: { e.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).click() })
            } else {
                note("chip \(chip) (not shown)")
            }
        }
        await surface("rename", open: { self.menu("Workspace", "Rename…") })
    }

    @MainActor
    func test3Files() async throws {
        let app = try await staged("3files")
        await selectAlpha()
        if !t.element("files.sidebar").exists { app.typeKey("i", modifierFlags: [.command, .option]) }
        try await pause(1)
        for (key, lens) in [("1", "changes"), ("2", "agent"), ("3", "all")] {
            app.typeKey(key, modifierFlags: [.command, .option])
            try await pause(1)
            await shot("lens-" + lens)
        }
        await surface("quick-open", open: { app.typeKey("p", modifierFlags: .command) })
        // ⇧⌘F: the sidebar's Search lens, its field focused;
        // then words typed, and their hits: a file of Alpha's, not
        // committed (git grep reads untracked files too), with three.
        if let dir = try await t.row("web/a")?.workspace.repos.first?.path {
            let text = "const sub = round(net, 2)\nconst tax = round(sub * rate, 2)\nreturn round(sub + tax, 2)\n"
            try? text.write(toFile: dir + "/total.ts", atomically: true, encoding: .utf8)
        } else {
            note("web/a's worktree for the search's hits")
        }
        app.typeKey("f", modifierFlags: [.command, .shift])
        try await pause(1)
        await shot("lens-search")
        app.typeText("round(")
        try await pause(1.5)
        await shot("lens-search-hits")
        await surface("filter-agent-files", open: { app.typeKey("f", modifierFlags: [.command, .option]) })
        app.typeKey("`", modifierFlags: .control)
        try await pause(1.5)
        await shot("terminal-drawer")
        let newTerminal = t.element("terminal.new")
        if newTerminal.waitForExistence(timeout: 3) {
            await surface("terminal-new-popover", open: { newTerminal.click() })
        } else {
            note("terminal.new")
        }
    }

    @MainActor
    func test4Overlays() async throws {
        let app = try await staged("4overlays")
        await selectAlpha()
        await surface("command-palette", open: { app.typeKey("k", modifierFlags: .command) })
        // ⌘/ types the Help menu's search on a German keyboard layout: the
        // menu item opens it, and a second click closes it (Esc would reach
        // the composer).
        await surface("help-overlay", open: { self.menu("Help", "Keyboard Shortcuts") },
                      close: { self.menu("Help", "Keyboard Shortcuts") })
        await surface("search", open: { app.typeKey("f", modifierFlags: .command) })
        await surface("new-workspace", open: { app.typeKey("n", modifierFlags: .command) }, inside: { [self] in
            let place = t.element("newWorkspace.place")
            if place.waitForExistence(timeout: 3) {
                await surface("new-workspace-place", open: { place.click() })
                // Choose Place… (⌥⌘P) applies only here: it opens the same popover.
                await surface("new-workspace-choose-place", open: { app.typeKey("p", modifierFlags: [.command, .option]) })
            } else { note("newWorkspace.place") }
            let agent = t.element("newWorkspace.agent")
            if agent.exists {
                await surface("new-workspace-agent", open: { agent.click() })
            } else { note("newWorkspace.agent") }
        })
    }

    @MainActor
    func test5Sheets() async throws {
        let app = try await staged("5sheets")
        await selectAlpha()
        await surface("new-project", open: { app.typeKey("n", modifierFlags: [.command, .shift]) })
        await surface("commit", open: { app.typeKey("c", modifierFlags: [.command, .shift]) })
        await surface("push", open: { app.typeKey("p", modifierFlags: [.command, .shift]) })
        await surface("archive", open: { self.menu("Workspace", "Archive…") })
        await surface("prune", open: { self.menu("Workspace", "Prune…") })
        await surface("rewind", open: { self.menu("Workspace", "Rewind…") })
        await surface("uninstall", open: { self.menu("sulky", "Uninstall sulky…") })
        await surface("install-cli", open: { self.menu("sulky", "Install Command Line Tool…") })
        await surface("about", open: { self.menu("sulky", "About sulky") }, close: closeFrontWindow)
    }

    @MainActor
    func test6Windows() async throws {
        let app = try await staged("6windows")
        await selectAlpha()
        await surface("diff-window", open: { app.typeKey("d", modifierFlags: .command) }, settle: 2.5,
                      inside: { await self.sheetFrom("diff.viewOptions", "diff-view-menu") }, close: closeFrontWindow)
        await surface("usage-window", open: { app.typeKey("5", modifierFlags: .command) }, settle: 2.5, close: closeFrontWindow)
        let item = app.statusItems.firstMatch
        if item.waitForExistence(timeout: 3) {
            await surface("menu-bar-extra", open: { item.click() })
        } else {
            note("menu bar extra (status item)")
        }
        note("welcome window: not opened (SulkyApp skips it with firstRunDone or an external daemon, which every test has)")
    }

    @MainActor
    func test7Settings() async throws {
        // No sessions: a harness that bills a key (to show Set Key…) would
        // refuse to start one. A forge without a token shows Set Token…, one
        // rule gives Approvals something to edit.
        let app = try await staged("7settings", sessions: false) { o in
            o.forgeToken = false
            o.harnessAuth = "api_key"
            o.harnessExtra = "key_env = \"FAKE_KEY\""
            o.projects[0].policies = ["name = \"lint\"\nkind = \"execute\"\ncommand = \"^make lint\"\naction = \"allow\""]
        }
        app.typeKey(",", modifierFlags: .command)
        try await pause(1.5)
        for tab in ["Projects", "Harnesses", "Approvals", "Notifications", "Keyboard", "Daemon"] {
            let button = app.toolbars.buttons[tr(tab)].firstMatch
            guard button.waitForExistence(timeout: 3) else {
                note("Settings tab \(tab)")
                continue
            }
            button.click()
            try await pause(1)
            await shot(tab.lowercased())
            switch tab {
            case "Harnesses":
                await sheetFrom("harness.addAccount", "harnesses-add-account")
                await sheetFrom("harness.setKey", "harnesses-set-key")
                await sheetFrom("harness.setToken", "harnesses-set-token")
            case "Approvals":
                await sheetFrom("policy.add", "approvals-add-rule")
                // The rule is web's; the picker starts on the first project (api).
                let picker = t.app.windows[tr("Approvals")].popUpButtons.firstMatch
                if picker.waitForExistence(timeout: 3) {
                    picker.click()
                    let web = t.app.menuItems["web"].firstMatch
                    if web.waitForExistence(timeout: 3) { web.click() } else { note("approvals: the project “web” in the picker") }
                    try await pause(1)
                } else {
                    note("approvals: the project picker")
                }
                let rule = t.app.descendants(matching: .any)
                    .matching(NSPredicate(format: "label CONTAINS 'lint' OR value CONTAINS 'lint'")).firstMatch
                if rule.waitForExistence(timeout: 5) {
                    rule.click()
                    await sheetFrom("policy.edit", "approvals-edit-rule")
                } else {
                    note("approvals: the rule “lint” to select")
                }
            case "Daemon":
                // Done is the sheet's default button; Esc may not close it.
                await sheetFrom("daemon.check", "daemon-check", settle: 3, close: { self.t.app.typeKey(.return, modifierFlags: []) })
            default:
                break
            }
        }
    }

    /// Archived workspaces: web/d (Delta) archived with
    /// its branch kept after two runs' worth of turns, web/e (Echo)
    /// archived with its branch deleted. Shots: the tree with web's
    /// Archived group unfolded, an archived row's menu, Delta's history
    /// (with and without its files sidebar), the Restore sheet, the sheet
    /// with a name another workspace has, and Delta restored with a first
    /// prompt: its run under “restored from archive”.
    @MainActor
    func test8Archived() async throws {
        var ids: [String: String] = [:]
        let app = try await staged("8archived", more: { [self] in
            try await t.idle("web/d", prompt: "WRITE:d.txt PLAN:2 TOOLOUT:2", title: "Delta")
            try await t.say("web/d", "WRITE:e.txt", want: "wrote e.txt")
            try await t.idle("web/e", title: "Echo")
            for (name, delete) in [("d", false), ("e", true)] {
                let ref = "web/" + name
                _ = try await t.api.call(SulkyMethods.sessionStop, Target(workspace: ref))
                try await t.eventually("\(ref) stopped") { try await self.t.row(ref)?.session?.isActive != true }
                if !delete {
                    _ = try await t.api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: ref, message: "Write d and e"))
                }
                ids[name] = try await t.row(ref)?.workspace.id
                _ = try await t.api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: ref, deleteBranch: delete))
                try await t.eventually("\(ref) archived") { try await self.t.row(ref) == nil }
            }
        })
        let group = t.element("tree.archived.web")
        guard group.waitForExistence(timeout: 10) else { return note("tree.archived.web (the Archived group)") }
        await shot("archived-group-folded")
        group.click()
        let delta = t.element("tree.archived.row." + (ids["d"] ?? "?"))
        guard delta.waitForExistence(timeout: 5) else { return note("tree.archived.row of web/d") }
        try await pause(0.8)
        await shot("archived-group")
        await surface("archived-row-menu", open: { delta.rightClick() })
        delta.click()
        guard t.element("history.restore").waitForExistence(timeout: 10) else { return note("history.restore (Delta's history)") }
        try await pause(1.5)
        await shot("history")
        // The history with the files sidebar the other way (⌥⌘I), then back.
        let filesWasOpen = t.element("files.sidebar").exists
        app.typeKey("i", modifierFlags: [.command, .option])
        try await pause(1)
        await shot(filesWasOpen ? "history-no-files-sidebar" : "history-files-sidebar")
        app.typeKey("i", modifierFlags: [.command, .option])
        try await pause(0.6)
        await surface("restore", open: { self.t.element("history.restore").click() }, settle: 2)
        // A name web/b has: the sheet offers the next free one.
        step("open restore-name-taken")
        t.element("history.restore").click()
        let name = t.element("restore.name")
        guard name.waitForExistence(timeout: 5) else { return note("restore.name (the Restore sheet again)") }
        name.click()
        name.typeKey("a", modifierFlags: .command)
        name.typeText("b")
        if t.element("restore.useSuggestion").waitForExistence(timeout: 5) {
            try await pause(0.8)
        } else {
            note("restore.useSuggestion (the name “b” was not refused)")
        }
        await shot("restore-name-taken")
        // Its own name again and a first prompt: the restored workspace,
        // its run under “restored from archive”, the archived run above.
        name.typeKey("a", modifierFlags: .command)
        name.typeText("d")
        let prompt = t.element("restore.prompt"), go = t.element("restore.button")
        guard prompt.waitForExistence(timeout: 3) else { return note("restore.prompt") }
        prompt.click()
        prompt.typeText("hello again")
        _ = await t.holds(within: 5) { go.isEnabled }
        step("restore")
        go.click()
        guard name.waitForNonExistence(timeout: 15) else { return note("the Restore sheet did not close after Restore") }
        try await t.eventually("web/d's first turn after the restore", timeout: 20) {
            try await self.t.row("web/d")?.session?.state == SessionState.awaitingInput
        }
        try await pause(2.5)
        await shot("restored")
    }

    /// The shots of sulky.io's Mac page, on the story of the website's
    /// boards: projects shop, api, web and blog with real-looking
    /// workspaces, one for each thing that waits for a person (an approval,
    /// a question, a rate limit, a stalled turn, a failed setup), the
    /// agents named Claude Code, Codex and OpenCode with model names of
    /// today. The transcripts are `REPLAY` scripts of the fake agent
    /// (`internal/acp/acptest/fakeagent/replay/`). Run it with
    /// `TOUR_APPEARANCE=light`. Not reachable: a notification, since the
    /// tests run the app without Notification Center (SULKY_TEST_NO_NOTIFY).
    @MainActor
    func test9Website() async throws {
        let app = try await staged("9website", sessions: false, tweak: { o in
            // A running turn without output counts as stalled after a minute.
            o.daemon["stalled_after"] = "65s"
            // Asked after each turn and every few minutes: the plan windows
            // read "reported 2m ago" in the shots, not "0s ago".
            o.env["SULKY_TEST_LIMITS_INTERVAL"] = "4m"
            // Subscription accounts, as the person's own harnesses are.
            o.harnessAuth = "subscription"
            // An npm whose `ci` fails, so blog's setup fails the way the
            // board shows it; the daemon's PATH finds it first.
            let bin = "/tmp/sulky-website-bin"
            try? FileManager.default.createDirectory(atPath: bin, withIntermediateDirectories: true)
            let shim = "#!/bin/sh\necho 'npm error code EUSAGE' >&2\necho 'npm error The `npm ci` command can only install with an existing package-lock.json' >&2\nexit 1\n"
            try? shim.write(toFile: bin + "/npm", atomically: true, encoding: .utf8)
            try? FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: bin + "/npm")
            o.daemon["path"] = bin + ":/usr/bin:/bin:/usr/sbin:/sbin"
            o.extraHarnesses = [
                // The subagent works for seconds, as a real one does.
                "claude": ["FAKE_MODEL_NAMES": "a=Opus 5.5,m1=Sonnet 5.5", "FAKE_REPLAY_PACE": "1"],
                // Windows half and three-and-a-half days from their reset:
                // "now" stands clear of the "even use" label in the charts.
                "codex": ["FAKE_MODEL_NAMES": "a=gpt-5.5-codex,m1=gpt-5.5-mini", "FAKE_CODEX_LIMITS": "34,12",
                          "FAKE_CODEX_RESETS": "9000,302400"],
                "opencode": ["FAKE_MODEL_NAMES": "a=Sonnet 5.5,m1=Haiku 5.5"],
            ]
            // Rules that leave `npm test` to the person: the approval waits.
            let policies = [
                "kind = \"read\"\naction = \"allow\"",
                "name = \"lint\"\nkind = \"execute\"\ncommand = \"^npm run lint\"\naction = \"allow\"",
                "name = \"no destructive commands\"\nkind = \"execute\"\ncommand = \"rm -rf|sudo \"\naction = \"deny\"",
                "name = \"make\"\nkind = \"execute\"\ncommand = \"^make \"\naction = \"allow\"\nallow_compound = true",
            ]
            var shop = DaemonFixture.Project(id: "shop", harness: "claude", repos: ["shop"])
            shop.approvals = "ask"
            shop.policies = policies
            var api = DaemonFixture.Project(id: "api", harness: "codex", repos: ["api"])
            api.run = "npm run dev"
            var web = DaemonFixture.Project(id: "web", harness: "opencode", repos: ["web"])
            web.run = "npm run dev"
            var blog = DaemonFixture.Project(id: "blog", harness: "claude", repos: ["blog"])
            blog.setup = "npm ci"
            o.projects = [shop, api, web, blog]
        }, more: { [self] in
            // Folded so the project list ends above the plan windows in the
            // sidebar's foot instead of cutting a row in half.
            UserDefaults(suiteName: t.suite)?.set(["api", "blog", "shop"], forKey: "foldedProjects")
            let shopRepo = t.daemon.home + "/repos/shop"
            try t.daemon.write("src/cart/round.ts", """
                import { Line } from './types'

                export function round(value: number, digits: number): number {
                  const f = 10 ** digits
                  return Math.round(value * f) / f
                }

                export function roundVat(lines: Line[], rate: number): number {
                  return lines.reduce((sum, l) => sum + round(l.net * rate, 2), 0)
                }

                """, in: shopRepo)
            try t.daemon.write("src/cart/tax.ts", "export const VAT_RATE = 0.19\n", in: shopRepo)
            try t.daemon.write("package.json", "{ \"name\": \"shop\", \"scripts\": { \"test\": \"vitest\" } }\n", in: shopRepo)
            try await t.daemon.commit(in: shopRepo, "Add the cart")
            for (name, ref, prompt, title) in [
                ("round-tax", "shop/round-tax", "Round VAT per order instead of per line item, and add a test.", "Round tax per order"),
                ("coupons", "shop/coupons", "Add a POST /coupons endpoint that applies a code to the cart.", "Coupon endpoint"),
            ] {
                _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "shop", name: name))
                _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: ref, prompt: prompt))
                try await t.eventually("\(ref) waits", timeout: 30) {
                    let state = try await self.t.row(ref)?.session?.state
                    return state == SessionState.needsApproval || state == SessionState.awaitingInput
                }
                try await t.retitle(ref, title)
            }
            // api: a turn that completes (its tokens count in Usage), then the one that hits the limit.
            try await t.idle("api/reindex", prompt: "Check the search index mapping for the new analyzer.", title: "Search index rebuild")
            _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "api/reindex", text: "Rebuild the search index with the new analyzer settings."))
            try await t.eventually("api/reindex is rate limited", timeout: 30) { try await self.t.row("api/reindex")?.session?.state == SessionState.rateLimited }
            _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "login-redirect"))
            _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/login-redirect", prompt: "Fix the redirect after login so it keeps the page the user came from."))
            try await t.eventually("web/login-redirect is stalled", timeout: 150) { try await self.t.row("web/login-redirect")?.session?.state == SessionState.stalled }
            try await t.retitle("web/login-redirect", "Fix login redirect")
            _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "blog", name: "docs-preview"))
            try await t.eventually("blog/docs-preview setup failed", timeout: 30) {
                try await self.t.row("blog/docs-preview")?.workspace.state == WorkspaceState.error
            }
            try await t.retitle("blog/docs-preview", "Docs preview")
        })
        // The stalled turn's age reads “a minute” instead of seconds.
        try await pause(58)
        // Both banners can be there at once.
        await dismissSystemBanner()
        await dismissSystemBanner()
        t.app.activate()
        app.typeKey("1", modifierFlags: .command)
        try await pause(1)
        await shot("inbox")
        // An inbox row selects its workspace: the session next to the list.
        func select(_ ref: String, shot name: String) async throws {
            let row = t.element("inbox.row." + ref)
            guard row.waitForExistence(timeout: 5) else { return note("inbox row \(ref)") }
            row.click()
            // The pointer off the row: no tooltip over the shot.
            app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.7, dy: 0.45)).hover()
            try await pause(1.5)
            await shot(name)
        }
        try await select("shop/coupons", shot: "inbox-question-selected")
        try await select("api/reindex", shot: "inbox-rate-limit-selected")
        try await select("blog/docs-preview", shot: "inbox-setup-failed-selected")
        // Last, the approval: the Diff window opens for the selected workspace.
        try await select("shop/round-tax", shot: "inbox-approval-selected")
        await surface("diff-window", open: { app.typeKey("d", modifierFlags: .command) }, settle: 2.5, close: closeFrontWindow)
        await surface("usage-window", open: { app.typeKey("5", modifierFlags: .command) }, settle: 2.5, close: closeFrontWindow)
        let item = app.statusItems.firstMatch
        if item.waitForExistence(timeout: 3) {
            await surface("menu-bar-extra", open: { item.click() })
        } else {
            note("menu bar extra (status item)")
        }
        note("notification: not captured (the tour runs the app without Notification Center)")
        app.typeKey(",", modifierFlags: .command)
        try await pause(1.5)
        let tab = app.toolbars.buttons[tr("Approvals")].firstMatch
        if tab.waitForExistence(timeout: 3) {
            tab.click()
            try await pause(1)
            // The picker starts on the first project in the alphabet (api).
            let picker = t.app.windows[tr("Approvals")].popUpButtons.firstMatch
            if picker.waitForExistence(timeout: 3) {
                picker.click()
                let shop = t.app.menuItems["shop"].firstMatch
                if shop.waitForExistence(timeout: 3) { shop.click() } else { note("approvals: the project “shop” in the picker") }
                try await pause(1)
            } else {
                note("approvals: the project picker")
            }
            // The window key again (the picker's menu leaves it inactive,
            // its traffic lights grey) and the pointer off its controls.
            let settings = t.app.windows[tr("Approvals")]
            settings.coordinate(withNormalizedOffset: CGVector(dx: 0.2, dy: 0.015)).click()
            settings.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97)).hover()
            try await pause(0.8)
            await shot("settings-approvals")
        } else {
            note("Settings tab Approvals")
        }
    }

    // MARK: Helpers

    /// macOS' own banners “App Background Activity” (the first run of a
    /// build that registers a background item) and “Multiple Extensions
    /// Added” (Xcode in the VM) stay over the window's corner: closed from
    /// Notification Center's process if they are there.
    @MainActor
    private func dismissSystemBanner() async {
        let center = XCUIApplication(bundleIdentifier: "com.apple.notificationcenterui")
        let banner = center.descendants(matching: .any)
            .matching(NSPredicate(format: "label CONTAINS 'App Background Activity' OR label CONTAINS 'Extensions Added'")).firstMatch
        guard banner.waitForExistence(timeout: 4) else { return }
        banner.hover()
        let close = center.buttons["Close"].firstMatch
        if close.waitForExistence(timeout: 2) {
            close.click()
        } else {
            let from = banner.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
            from.press(forDuration: 0.2, thenDragTo: from.withOffset(CGVector(dx: 600, dy: 0)))
        }
        try? await pause(1)
        if banner.exists { note("a macOS banner stays on screen: \(banner.label)") }
    }

    @MainActor
    private func pause(_ seconds: Double) async throws {
        try await Task.sleep(for: .milliseconds(Int(seconds * 1000)))
    }

    /// A menu item by its English titles, looked up in the variant's language.
    @MainActor
    private func menu(_ title: String, _ path: String...) {
        t.clickMenu(tr(title), path: path.map { tr($0) })
    }

    /// A surface that a button opens, found by its identifier; a note when
    /// the button is not there.
    @MainActor
    private func sheetFrom(_ id: String, _ name: String, settle: Double = 1.2, close: (() -> Void)? = nil) async {
        let button = t.element(id)
        guard button.waitForExistence(timeout: 3) else { return note("\(id) (\(name): not shown)") }
        await surface(name, open: { button.click() }, settle: settle, close: close)
    }

    /// Opens a surface, waits until a new window, sheet, popover or menu
    /// shows (or the time is up), takes the shot, then closes it with Esc
    /// (or `close`) and waits for the screen to settle.
    @MainActor
    private func surface(_ name: String, open: () -> Void, settle: Double = 1.2,
                         inside: (() async -> Void)? = nil, close: (() -> Void)? = nil) async {
        step("open " + name)
        let before = count()
        open()
        let appeared = await t.holds(within: 4) { self.count() != before }
        try? await Task.sleep(for: .milliseconds(Int(settle * 1000)))
        if !appeared { note("\(name): nothing new appeared (shot taken anyway)") }
        await shot(name)
        if let inside { await inside() }
        if let close { close() } else { t.escape() }
        _ = await t.holds(within: 3) { self.count() == before }
        if count() != before {
            // A popover inside a sheet, or a sheet that wants Cancel.
            t.escape()
            _ = await t.holds(within: 2) { self.count() == before }
        }
        try? await Task.sleep(for: .milliseconds(400))
    }

    /// Windows, sheets, popovers and open menus together: a change means
    /// something opened or closed.
    @MainActor
    private func count() -> Int {
        t.app.windows.count + t.app.sheets.count + t.app.popovers.count + t.app.menus.count + t.app.dialogs.count
    }

    @MainActor
    private func closeFrontWindow() {
        t.app.typeKey("w", modifierFlags: .command)
    }

    @MainActor
    private func shot(_ name: String) async {
        n += 1
        let file = String(format: "%@-%02d-%@", section, n, name)
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? png.write(to: URL(fileURLWithPath: Self.dir + "/" + file + ".png"))
        frames += "## \(file)\n"
        for w in t.app.windows.allElementsBoundByIndex {
            frames += "window \(w.identifier.isEmpty ? w.title : w.identifier) \(w.frame)\n"
        }
        for s in t.app.sheets.allElementsBoundByIndex { frames += "sheet \(s.identifier) \(s.frame)\n" }
        for p in t.app.popovers.allElementsBoundByIndex { frames += "popover \(p.identifier) \(p.frame)\n" }
        try? frames.write(toFile: Self.dir + "/\(section)-frames.txt", atomically: true, encoding: .utf8)
        step("shot " + file)
    }

    /// What did not open, appended across sections.
    private func note(_ s: String) {
        let path = Self.dir + "/missing.txt"
        let old = (try? String(contentsOfFile: path, encoding: .utf8)) ?? ""
        try? (old + section + ": " + s + "\n").write(toFile: path, atomically: true, encoding: .utf8)
    }

    /// What the section does next, written at once: when the app crashes,
    /// the last line says where.
    private func step(_ s: String) {
        progress += s + "\n"
        try? progress.write(toFile: Self.dir + "/\(section)-progress.txt", atomically: true, encoding: .utf8)
    }
}
