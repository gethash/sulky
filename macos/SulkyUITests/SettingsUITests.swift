import AppKit
import Darwin
import Foundation
import SulkyKit
import XCTest

/// The hand test's “App: settings, menu bar, Usage, notifications” items
/// (docs/handtest.md) that the real app decides: the Usage window's
/// accounts and model groups beside the sidebar's foot, the menu bar
/// item's list, an answer from the ambient panel, Settings › Projects,
/// Harnesses' accounts and Approvals' tester writing or reading through
/// the daemon, the sidebar's row height, the probe of a harness that never
/// ran, and Quit leaving the daemon running. Writes are checked in the
/// fixture's config.toml and keys.json, answers over the API.
final class SettingsUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Helpers

    /// The first words of the elements under `scope`, for messages.
    @MainActor
    private func labels(in scope: XCUIElement, _ n: Int = 40) -> String {
        guard let root = try? scope.snapshot() else { return "(gone)" }
        var out: [String] = []
        var queue = [root]
        while !queue.isEmpty, out.count < n {
            let e = queue.removeFirst()
            let words = e.label.isEmpty ? ((e.value as? String) ?? "") : e.label
            if !words.isEmpty { out.append((e.identifier.isEmpty ? "" : "[\(e.identifier)] ") + String(words.prefix(70))) }
            queue += e.children
        }
        return out.joined(separator: " | ")
    }

    /// The elements with this identifier, top to bottom, left to right.
    @MainActor
    private func ordered(_ scope: XCUIElement, _ id: String) -> [XCUIElement] {
        scope.descendants(matching: .any).matching(identifier: id).allElementsBoundByIndex
            .filter(\.exists)
            .sorted { a, b in
                let fa = a.frame, fb = b.frame
                return abs(fa.minY - fb.minY) > 4 ? fa.minY < fb.minY : fa.minX < fb.minX
            }
    }

    /// Opens Settings (⌘,) on a tab; nil when its window does not show.
    @MainActor
    private func settings(_ t: UITestApp, _ tab: String) -> XCUIElement? {
        t.app.typeKey(",", modifierFlags: .command)
        let button = t.app.toolbars.buttons[tab].firstMatch
        if !button.waitForExistence(timeout: 10) {
            t.clickMenu("sulky", "Settings…")
            guard button.waitForExistence(timeout: 10) else { return nil }
        }
        button.click()
        let window = t.app.windows[tab]
        return window.waitForExistence(timeout: 5) ? window : nil
    }

    /// Picks a menu item of a pop-up button.
    @MainActor
    private func pick(_ popup: XCUIElement, _ title: String) {
        popup.click()
        let item = popup.menuItems[title].firstMatch
        if item.waitForExistence(timeout: 5) {
            item.click()
        } else {
            XCTFail("\(title) in the pop-up \(popup.identifier) (\(popup.menuItems.allElementsBoundByIndex.map(\.title)))")
            popup.typeKey(.escape, modifierFlags: [])
        }
    }

    /// The text field under an identifier that may sit on SwiftUI's wrapper.
    @MainActor
    private func field(_ e: XCUIElement) -> XCUIElement {
        for inner in [e.textFields.firstMatch, e.secureTextFields.firstMatch] where inner.exists { return inner }
        return e
    }

    /// The lines of a table of the fixture's config.toml as written now
    /// (`project.web`, `forge.gitlab`), without comments.
    private func table(_ t: UITestApp, _ name: String) -> [String] {
        let text = (try? String(contentsOfFile: t.daemon.home + "/config.toml", encoding: .utf8)) ?? ""
        var out: [String] = []
        var inside = false
        for line in text.components(separatedBy: "\n") {
            let l = line.trimmingCharacters(in: .whitespaces)
            if l.hasPrefix("[") { inside = l == "[\(name)]"; continue }
            if inside, !l.isEmpty, !l.hasPrefix("#") { out.append(l) }
        }
        return out
    }

    /// A key's value in a table of config.toml without its quotes
    /// (config.Edit writes literal strings, 'pick'), nil without the key.
    private func value(_ t: UITestApp, _ table: String, _ key: String) -> String? {
        for l in self.table(t, table) {
            guard let eq = l.firstIndex(of: "=") else { continue }
            if l[..<eq].trimmingCharacters(in: .whitespaces) == key {
                return l[l.index(after: eq)...].trimmingCharacters(in: .whitespaces).trimmingCharacters(in: CharacterSet(charactersIn: "'\""))
            }
        }
        return nil
    }

    /// Waits for a condition on the window; on a timeout fails with
    /// `detail` read then (a message built before the wait shows the state
    /// before it).
    @MainActor
    @discardableResult
    private func wait(_ t: UITestApp, _ what: String, timeout: TimeInterval = 10, _ cond: () -> Bool, _ detail: () -> String) async -> Bool {
        if await t.holds(within: timeout, cond) { return true }
        XCTFail("timed out waiting for: \(what) – \(detail())")
        return false
    }

    /// The same for a condition on the daemon.
    @MainActor
    private func waitDaemon(_ what: String, timeout: TimeInterval = 20, _ cond: () async throws -> Bool, _ detail: () async -> String) async {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if (try? await cond()) == true { return }
            try? await Task.sleep(for: .milliseconds(100))
        }
        XCTFail("timed out waiting for: \(what) – \(await detail())")
    }

    /// keys.json, the daemon's keychain stand-in.
    private func keys(_ t: UITestApp) -> [String: String] {
        guard let data = FileManager.default.contents(atPath: t.daemon.home + "/keys.json") else { return [:] }
        return (try? JSONDecoder().decode([String: String].self, from: data)) ?? [:]
    }

    /// A directory of the test's own under /tmp, removed after it.
    private func scratch() throws -> String {
        var template = Array("/tmp/skk-ui.XXXXXX".utf8CString)
        guard let dir = mkdtemp(&template) else { throw FixtureError("mkdtemp failed") }
        let path = String(cString: dir)
        addTeardownBlock { try? FileManager.default.removeItem(atPath: path) }
        return path
    }

    // MARK: Usage

    /// Codex, Antigravity CLI (two model groups) and the fake agent on
    /// subscriptions, each with a turn, every limit reported; the app
    /// launched with Usage (⌘5) open and filling the screen. Nil when the
    /// window does not open.
    @MainActor
    private func usageWindow() async throws -> (UITestApp, XCUIElement)? {
        var o = DaemonFixture.Options()
        o.harnessAuth = "subscription"
        o.env["SULKY_TEST_LIMITS_INTERVAL"] = "300ms"
        o.extraHarnesses = [
            "codex": ["FAKE_CODEX_LIMITS": "8,2", "FAKE_CODEX_LIMITS_BY_ID": "aaa_spark,Spark,50,20"],
            "antigravity": [:],
        ]
        // The daemon runs it in its run directory: ../ is the home.
        o.extraHarnessLines = ["antigravity": #"limits_command = ["/bin/cat", "../agy.json"]"#]
        o.projects = [.web, DaemonFixture.Project(id: "c", harness: "codex", repos: ["c"]),
                      DaemonFixture.Project(id: "g", harness: "antigravity", repos: ["g"])]
        let t = try await UITestApp(o)
        t.stopAfter(self)
        let reset = ISO8601DateFormatter().string(from: Date().addingTimeInterval(3 * 86400))
        let group = { (name: String, left: Double) in
            #"{"name":"\#(name)","buckets":[{"window":"weekly","remaining_fraction":\#(left),"reset_time":"\#(reset)"}]}"#
        }
        try t.daemon.write("agy.json", #"{"status":"SUCCESS","command":{"data":{"groups":[\#(group("Gemini Models", 0.75)),\#(group("Claude Models", 0.4))]}}}"#,
                           in: t.daemon.home)
        try await t.idle("web/a", prompt: "PLANLIMIT:0.5", title: "Alpha")
        try await t.idle("c/a", title: "Codex work")
        try await t.idle("g/a", title: "Gemini work")
        let limits = { (u: AccountUsageResult) in Set(u.windows.filter { $0.utilization != nil }.map { "\($0.harness)/\($0.limit)/\($0.window)" }) }
        let every: Set<String> = ["codex//five_hour", "codex//seven_day", "codex/aaa_spark/five_hour", "codex/aaa_spark/seven_day",
                                  "antigravity/gemini-models/seven_day", "antigravity/claude-models/seven_day", "fake//five_hour", "fake//seven_day"]
        try await t.eventually("three accounts with every limit", timeout: 30) {
            let u = try await t.api.call(SulkyMethods.accountUsage, Empty())
            return u.accounts.map(\.harness) == ["codex", "antigravity", "fake"] && limits(u).isSuperset(of: every)
        }
        let u = try await t.api.call(SulkyMethods.accountUsage, Empty())
        XCTAssertEqual(u.accounts.map(\.harness), ["codex", "antigravity", "fake"], "the daemon's accounts; limits \(limits(u).sorted()), silent \(u.silent)")
        await t.launchSelecting("web/a")

        t.app.typeKey("5", modifierFlags: .command)
        let usage = t.app.windows["Usage"]
        if !usage.waitForExistence(timeout: 10) { t.clickMenu("Window", "Usage…") }
        guard usage.waitForExistence(timeout: 10) else {
            XCTFail("the Usage window opens (⌘5, Window › Usage…)")
            return nil
        }
        // As tall as the screen: fewer charts below the fold.
        t.clickMenu("Window", "Fill")
        return (t, usage)
    }

    /// The accounts the pace charts in view belong to (each chart's label
    /// starts with its account), in order, without repeats.
    @MainActor
    private func chartAccounts(_ usage: XCUIElement) -> [String] {
        var out: [String] = []
        for e in ordered(usage, "usage.chart") {
            let a = NavigationUITests.visible(e.label).components(separatedBy: ", ")[0]
            if !out.contains(a) { out.append(a) }
        }
        return out
    }

    /// Usage (⌘5): one account per row in the fixed order (Codex,
    /// Antigravity CLI, then by name; not alphabetical) after “All
    /// accounts”, each account's charts in the order the harness reports
    /// its limits with the main limit first (Codex' model limit `aaa_spark`
    /// comes first in its JSON), Antigravity's groups as `agy usage` lists
    /// them (Gemini before Claude); the sidebar's foot lists the accounts
    /// in the same order with the same share.
    @MainActor
    func testUsageAccountsAndGroupsInOrder() async throws {
        guard let w = try await usageWindow() else { return }
        let (t, usage) = w

        let all = usage.descendants(matching: .any).matching(identifier: "usage.account.all").firstMatch
        await wait(t, "“All accounts” heads Usage's sidebar", timeout: 15, { all.exists }, { labels(in: usage) })
        XCTAssertTrue(all.isSelected, "“All accounts” is selected when the window opens: \(all.label)")
        let names = ["Codex", "Antigravity CLI", "fake"]
        let accounts = usage.descendants(matching: .any).matching(identifier: "usage.account")
        await wait(t, "three accounts in Usage's sidebar", timeout: 15, { accounts.count == 3 }, { labels(in: usage) })
        let rows = ordered(usage, "usage.account").map { NavigationUITests.visible($0.label) }
        XCTAssertEqual(rows.map { $0.components(separatedBy: ", ")[0] }, names, "Usage's accounts in the fixed order: \(rows)")
        if let first = ordered(usage, "usage.account").first {
            XCTAssertLessThan(all.frame.minY, first.frame.minY, "“All accounts” above the accounts")
        }

        // Each chart's label starts with its account, group and window. A
        // lazy grid may leave charts below the fold out: read, scroll, read.
        let want = ["Codex, 5-hour window, ", "Codex, Week, ", "Codex, 5-hour window · Spark, ", "Codex, Week · Spark, ",
                    "Antigravity CLI, Gemini Models, Week, ", "Antigravity CLI, Claude Models, Week, ",
                    "fake, 5-hour window, ", "fake, Week, "]
        var charts: [String] = []
        let scroll = usage.scrollViews.allElementsBoundByIndex.max { $0.frame.width < $1.frame.width }
        for _ in 0..<6 {
            for e in ordered(usage, "usage.chart") {
                let l = NavigationUITests.visible(e.label)
                if !charts.contains(l) { charts.append(l) }
            }
            if charts.count >= want.count { break }
            scroll?.scroll(byDeltaX: 0, deltaY: -300)
            _ = await t.holds(within: 0.5) { false }
        }
        XCTAssertEqual(charts.count, want.count, "one chart per window and group: \(charts)")
        for (i, w) in want.enumerated() where i < charts.count {
            XCTAssertTrue(charts[i].hasPrefix(w), "chart \(i + 1) is \(w)…: \(charts[i])\nall: \(charts)")
        }

        // The sidebar's foot: the same accounts in the same order, each
        // with the share Usage names beside it.
        let foot = t.app.windows["main"].descendants(matching: .any).matching(identifier: "foot.account")
        await wait(t, "three accounts in the sidebar's foot", { foot.count == 3 }, { labels(in: t.app.windows["main"]) })
        let feet = ordered(t.app.windows["main"], "foot.account").map { NavigationUITests.visible($0.label) }
        XCTAssertEqual(feet.map { $0.components(separatedBy: "; ")[0] }, names, "the foot's accounts in Usage's order: \(feet)")
        for (row, f) in zip(rows, feet) {
            guard let share = row.range(of: #"\d+\s?%"#, options: .regularExpression).map({ String(row[$0]) }) else {
                XCTFail("Usage names a share: \(row)")
                continue
            }
            XCTAssertTrue(f.contains(share), "the foot names \(share) as Usage does: foot \(f), Usage \(row)")
        }
    }

    /// A click on an account filters Usage to it: only its charts are
    /// left, and “All accounts” brings every account back. The toolbar's
    /// range renames the range sections' heads while the plan section
    /// stays “now”.
    @MainActor
    func testUsageAccountSelectionFilters() async throws {
        guard let w = try await usageWindow() else { return }
        let (t, usage) = w
        let accounts = usage.descendants(matching: .any).matching(identifier: "usage.account")
        await wait(t, "three accounts in Usage's sidebar", timeout: 15, { accounts.count == 3 }, { labels(in: usage) })
        await wait(t, "charts of every account", timeout: 15, { chartAccounts(usage).count >= 2 }, { "\(chartAccounts(usage))" })

        let rows = ordered(usage, "usage.account")
        guard rows.count == 3 else { return XCTFail("three account rows: \(rows.map(\.label))") }
        rows[0].click()
        await wait(t, "a click on Codex leaves only Codex's charts", { chartAccounts(usage) == ["Codex"] }, { "\(chartAccounts(usage))" })
        XCTAssertTrue(rows[0].isSelected, "Codex is selected: \(rows[0].label)")

        // ↑↓ in the list are not driven here: XCUITest's arrow keys never
        // reached it in the VM (docs/open-points.md).
        rows[1].click()
        await wait(t, "a click on Antigravity CLI leaves only its charts", { chartAccounts(usage) == ["Antigravity CLI"] }, { "\(chartAccounts(usage))" })
        let all = usage.descendants(matching: .any).matching(identifier: "usage.account.all").firstMatch
        all.click()
        await wait(t, "“All accounts” brings every account's charts back", { all.isSelected && chartAccounts(usage).count >= 2 },
                   { "\(chartAccounts(usage)), “All accounts” selected: \(all.isSelected)" })

        // The range: the range sections name it; the plan section stays “now”.
        let heads = { self.ordered(usage, "usage.head").map { NavigationUITests.visible($0.label) } }
        await wait(t, "the range sections name 7 days", { heads().contains { $0.hasPrefix("Where it went · 7 days") } }, { "\(heads())" })
        XCTAssertTrue(heads().contains { $0.hasPrefix("Plan limits · now") }, "the plan section's head: \(heads())")
        let today = usage.radioButtons["Today"].firstMatch
        guard today.waitForExistence(timeout: 5) else { return XCTFail("the range control in the toolbar: \(labels(in: usage))") }
        today.click()
        await wait(t, "Today renames the range sections", {
            let h = heads()
            return h.contains { $0.hasPrefix("Where it went · Today") } && h.contains { $0.hasPrefix("Busiest workspaces · Today") }
                && h.contains { $0.hasPrefix("30 days") && $0.contains("today framed") }
        }, { "\(heads())" })
        XCTAssertTrue(heads().contains { $0.hasPrefix("Plan limits · now") }, "the plan section stays “now”: \(heads())")
    }

    // MARK: Menu bar and ambient panel

    /// The menu bar item: its menu lists what waits, an approval and a
    /// finished turn. ⌥ (Quit and Stop Daemon) is not checked: the tests
    /// run against an external daemon, for which the menu keeps Quit.
    @MainActor
    func testMenuBarItemListsWhatWaits() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/b", title: "Beta")
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/a", prompt: "PERMIT"))
        try await t.eventually("web/a asks", timeout: 20) { try await t.row("web/a")?.session?.state == SessionState.needsApproval }
        try await t.retitle("web/a", "Alpha")
        t.launch()
        await t.until("both wait in the sidebar's inbox") { t.element("inbox.row.web/a").exists && t.element("inbox.row.web/b").exists }

        var item = t.app.statusItems.firstMatch
        if !item.waitForExistence(timeout: 10) { item = t.app.menuBars.statusItems.firstMatch }
        guard item.waitForExistence(timeout: 5) else {
            return XCTFail("the menu bar item; menu bars: \(t.app.menuBars.count), status items: \(t.app.statusItems.count)")
        }
        item.click()
        let a = t.element("menubar.row.web/a"), b = t.element("menubar.row.web/b")
        XCTAssertTrue(a.waitForExistence(timeout: 10), "web/a in the menu: \(labels(in: t.app))")
        XCTAssertTrue(b.waitForExistence(timeout: 5), "web/b in the menu")
        if a.exists { XCTAssertTrue(NavigationUITests.visible(a.label).contains("Alpha"), "the row names its workspace: \(a.label)") }
        if b.exists { XCTAssertTrue(NavigationUITests.visible(b.label).contains("Beta"), "the row names its workspace: \(b.label)") }
        t.escape()
    }

    /// The ambient panel (Settings › Notifications): while you work in
    /// another app it shows the waiting approval, and Allow Once there
    /// answers it in the daemon.
    @MainActor
    func testAmbientPanelAllowsOnce() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/a", prompt: "PERMIT"))
        try await t.eventually("web/a asks", timeout: 20) { try await t.row("web/a")?.session?.state == SessionState.needsApproval }
        UserDefaults(suiteName: t.suite)?.set(true, forKey: "ambientPanel")
        t.launch()
        await t.until("the approval waits in the sidebar's inbox") { t.element("inbox.row.web/a").exists }
        // Another app in front: the panel comes up.
        XCUIApplication(bundleIdentifier: "com.apple.finder").activate()
        let allow = t.element("ambient.allowOnce")
        guard allow.waitForExistence(timeout: 10) else {
            return XCTFail("the ambient panel's Allow Once; app \(t.app.state.rawValue), windows \(t.app.windows.count): \(labels(in: t.app))")
        }
        let answered = { () async -> Bool in
            let s = try? await t.row("web/a")?.session
            return s?.state == SessionState.awaitingInput && s?.lastSummary.contains("permission: allow") == true
        }
        // The panel never activates sulky; a click XCUITest sends to it
        // may (and the panel then leaves): click its place through Finder,
        // which stays in front.
        let finder = XCUIApplication(bundleIdentifier: "com.apple.finder")
        let target = allow.frame, origin = finder.frame.origin
        finder.coordinate(withNormalizedOffset: .zero)
            .withOffset(CGVector(dx: target.midX - origin.x, dy: target.midY - origin.y)).click()
        var how = "a click through Finder at \(target)"
        let deadline = Date().addingTimeInterval(5)
        while Date() < deadline, !(await answered()) { try? await Task.sleep(for: .milliseconds(100)) }
        if !(await answered()), allow.exists {
            how += ", then XCUITest's click"
            allow.click()
        }
        await waitDaemon("the daemon took the answer", { await answered() }) {
            let s = try? await t.row("web/a")?.session
            return "\(how); session \(s?.state ?? "none"): \(s?.lastSummary ?? ""); app \(t.app.state.rawValue), Allow Once \(allow.exists)"
        }
    }

    // MARK: Settings

    /// Settings › Projects: Branching, Agent workspaces Off, Start and
    /// Propose, Max active 0 and cleared each land in config.toml.
    @MainActor
    func testProjectSettingsWriteConfig() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        t.launch()
        guard let window = settings(t, "Projects") else { return XCTFail("Settings › Projects opens") }
        let branching = t.element("project.branching")
        guard branching.waitForExistence(timeout: 10) else { return XCTFail("the Branching pop-up: \(labels(in: window))") }

        pick(branching, "Pick a branch")
        await wait(t, "branching = pick in config.toml", { value(t, "project.web", "branching") == "pick" }, { "\(table(t, "project.web"))" })
        pick(branching, "Direct in the project folder")
        await wait(t, "branching = direct", { value(t, "project.web", "branching") == "direct" }, { "\(table(t, "project.web"))" })

        let agents = t.element("settings.agentWorkspaces")
        XCTAssertTrue(agents.waitForExistence(timeout: 5), "the Agent workspaces pop-up")
        for (title, word) in [("Off", "off"), ("Start", "start"), ("Propose", "propose")] {
            pick(agents, title)
            await wait(t, "agent_workspaces = \(word)", { value(t, "project.web", "agent_workspaces") == word }, { "\(table(t, "project.web"))" })
        }

        let limit = field(t.element("settings.maxAgentWorkspaces"))
        XCTAssertTrue(limit.waitForExistence(timeout: 5), "the Max active field")
        limit.click()
        limit.typeKey("a", modifierFlags: .command)
        limit.typeText("0")
        limit.typeKey(.return, modifierFlags: [])
        await wait(t, "max_agent_workspaces = 0", { value(t, "project.web", "max_agent_workspaces") == "0" }, { "\(table(t, "project.web")), field \(String(describing: limit.value))" })
        limit.click()
        limit.typeKey("a", modifierFlags: .command)
        limit.typeKey(.delete, modifierFlags: [])
        limit.typeKey(.return, modifierFlags: [])
        await wait(t, "max_agent_workspaces gone once cleared", { value(t, "project.web", "max_agent_workspaces") == nil }, { "\(table(t, "project.web")), field \(String(describing: limit.value))" })
        // Text edits: the comment under the project stays.
        let text = (try? String(contentsOfFile: t.daemon.home + "/config.toml", encoding: .utf8)) ?? ""
        XCTAssertTrue(text.contains("# kept by config.Edit"), "config.toml keeps its comment:\n\(text)")
    }

    /// Settings › Harnesses › Accounts: a token from the daemon's
    /// environment (FORGEJO_TOKEN) and from the GitHub CLI (a stand-in for
    /// `gh auth token`) show “from …”; Add Account… adds a GitLab and a
    /// Forgejo host to config.toml with the token in the keychain.
    @MainActor
    func testForgeAccounts() async throws {
        let dir = try scratch()
        let gh = dir + "/gh"
        try "#!/bin/sh\necho \(FakeGH.token)\n".write(toFile: gh, atomically: true, encoding: .utf8)
        chmod(gh, 0o755)
        var o = DaemonFixture.Options()
        o.forge = true
        o.forgeToken = false
        o.env["SULKY_TEST_GH"] = gh
        o.env["FORGEJO_TOKEN"] = "fjenvtoken"
        o.extraConfig = "[forge.forgejo]\nhosts = [\"codeberg.test\"]"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        t.launch()
        guard let window = settings(t, "Harnesses") else { return XCTFail("Settings › Harnesses opens") }

        // A row's words, by its identifier and its label or value: the
        // row holds a button, so the identifier alone can match an element
        // inside it.
        let says = { (id: String, words: [String]) -> Bool in
            let all = t.app.descendants(matching: .any).matching(identifier: id).allElementsBoundByIndex
            // A static text on macOS keeps its words in its value.
            return all.contains { e in
                let text = e.label + " " + ((e.value as? String) ?? "")
                return words.allSatisfy { text.contains($0) }
            }
        }
        let rows = { (id: String) -> String in
            t.app.descendants(matching: .any).matching(identifier: id).allElementsBoundByIndex
                .map { "\($0.elementType.rawValue):'\($0.label)'/'\(($0.value as? String) ?? "")'" }.joined(separator: ", ")
        }
        let github = "harness.account.github/"
        guard t.element(github).waitForExistence(timeout: 15) else { return XCTFail("GitHub's account row: \(labels(in: window))") }
        await wait(t, "GitHub's token from the GitHub CLI, signed in", timeout: 15, {
            says(github, ["from the GitHub CLI", "signed in as \(FakeGH.user)"])
        }, { "rows \(rows(github))" })
        let codeberg = "harness.account.forgejo/codeberg.test"
        XCTAssertTrue(t.element(codeberg).waitForExistence(timeout: 5), "the Forgejo host of config.toml: \(labels(in: window))")
        await wait(t, "Forgejo's token from FORGEJO_TOKEN", { says(codeberg, ["from FORGEJO_TOKEN"]) }, { "rows \(rows(codeberg))" })

        for (forge, title, host, token) in [("gitlab", "GitLab", "gitlab.test", "gltoken1"), ("forgejo", "Forgejo", "forgejo.test", "fjtoken1")] {
            t.element("harness.addAccount").click()
            let sheet = window.sheets.firstMatch
            guard sheet.waitForExistence(timeout: 5) else { XCTFail("Add Account… opens a sheet"); continue }
            let kind = t.element("addAccount.forge")
            XCTAssertTrue(kind.waitForExistence(timeout: 5), "the Forge pop-up: \(labels(in: sheet))")
            if forge != "gitlab" { pick(kind, title) }
            let h = field(t.element("addAccount.host"))
            h.click()
            h.typeText(host)
            let k = field(t.element("addAccount.token"))
            k.click()
            k.typeText(token)
            t.element("addAccount.add").click()
            XCTAssertTrue(sheet.waitForNonExistence(timeout: 10), "\(title): the sheet closes after adding: \(labels(in: sheet))")
            let row = "harness.account.\(forge)/\(host)"
            XCTAssertTrue(t.element(row).waitForExistence(timeout: 10), "\(title)'s new row: \(labels(in: window))")
            await wait(t, "\(title)'s token is in the keychain", { says(row, ["token in the keychain"]) }, { "rows \(rows(row))" })
            XCTAssertTrue(table(t, "forge.\(forge)").contains { $0.hasPrefix("hosts") && ($0.contains("'\(host)'") || $0.contains("\"\(host)\"")) },
                          "\(host) in [forge.\(forge)] hosts: \(table(t, "forge.\(forge)"))")
            XCTAssertEqual(keys(t)["forge:\(forge):\(host)"], token, "the token in the keychain stand-in")
        }
    }

    /// Settings › Approvals: a tested command marks the rule that decides
    /// it, and only that one.
    @MainActor
    func testApprovalTesterMarksTheMatchingRule() async throws {
        var o = DaemonFixture.Options()
        o.projects[0].policies = [
            "name = \"lint\"\nkind = \"execute\"\ncommand = \"^make lint\"\naction = \"allow\"",
            "name = \"danger\"\nkind = \"execute\"\ncommand = \"^rm \"\naction = \"deny\"",
        ]
        let t = try await UITestApp(o)
        t.stopAfter(self)
        t.launch()
        guard let window = settings(t, "Approvals") else { return XCTFail("Settings › Approvals opens") }
        let lint = t.element("policy.rule.0"), danger = t.element("policy.rule.1")
        guard lint.waitForExistence(timeout: 10), danger.exists else { return XCTFail("the two rules: \(labels(in: window))") }
        let mark = "the test matches here"
        let command = field(t.element("policy.test.command"))
        XCTAssertTrue(command.waitForExistence(timeout: 5), "the tester's field")
        command.click()
        command.typeText("rm build")
        // The row carries the tester's mark as its value.
        let marked = { (_: Int, row: XCUIElement) in ((row.value as? String) ?? "").contains(mark) }
        let verdict = t.element("policy.test.verdict")
        let state = { "field '\(String(describing: command.value))'; rule 1 '\(lint.label)' = '\(String(describing: lint.value))'; rule 2 '\(danger.label)' = '\(String(describing: danger.value))'; verdict \(verdict.exists) '\(verdict.label)'; \(self.labels(in: window, 60))" }
        await wait(t, "rule 2 marked for rm", { marked(1, danger) }, state)
        XCTAssertFalse(marked(0, lint), "rule 1 unmarked for rm: \(state())")
        command.typeKey("a", modifierFlags: .command)
        command.typeText("make lint")
        await wait(t, "rule 1 marked for make lint", { marked(0, lint) }, state)
        XCTAssertFalse(marked(1, danger), "rule 2 unmarked for make lint: \(state())")
    }

    /// The sidebar's rows follow macOS's sidebar icon size (there is no
    /// Density setting in the app): Small is compact (one-line rows 24 pt),
    /// Medium regular (28 pt). Set per launch through the argument domain;
    /// changing it live would write the Mac's global preferences.
    @MainActor
    func testSidebarRowsFollowTheSidebarIconSize() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        let base = t.app.launchArguments
        var heights: [String: CGFloat] = [:]
        for (size, mode) in [("medium", "2"), ("small", "1")] {
            if t.app.state != .notRunning { t.app.terminate() }
            t.app.launchArguments = base + ["-NSTableViewDefaultSizeMode", mode]
            t.launch()
            let row = t.treeRow("web/a")
            guard row.waitForExistence(timeout: 15) else { XCTFail("\(size): web/a in the tree"); continue }
            // Wait until its frame settles.
            var last = CGRect.null
            var same = 0
            _ = await t.holds(within: 5) {
                same = row.frame == last ? same + 1 : 0
                last = row.frame
                return same >= 3
            }
            heights[size] = row.frame.height
        }
        let regular = heights["medium"] ?? 0, compact = heights["small"] ?? 0
        XCTAssertEqual(regular, 28, accuracy: 1, "a one-line row at Medium: \(heights)")
        XCTAssertEqual(compact, 24, accuracy: 1, "a one-line row at Small: \(heights)")
    }

    // MARK: Harness probe and quitting

    /// A harness that never ran a session (`fake2`, whose models start with
    /// `probemodel`): a planner's start with a model it lacks is refused
    /// before any session (the daemon probed it), and New Workspace's agent
    /// menu then lists its models.
    @MainActor
    func testProbedHarnessListsItsModels() async throws {
        var o = DaemonFixture.Options()
        o.projects[0].extra = "agent_workspaces = \"start\""
        o.extraHarnesses = ["fake2": ["FAKE_CONFIG_MODEL": "probemodel"]]
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/plan", title: "Plan the work")
        try await t.say("web/plan", #"MCPCALL:sulky.start_workspace {"name":"kid","prompt":"hello kid","harness":"fake2","model":"nope"}"#,
                        want: "offers no model")
        let summary = try await t.row("web/plan")?.session?.lastSummary ?? ""
        XCTAssertTrue(summary.contains("probemodel"), "the refusal lists the probed models: \(summary)")
        let st = try await t.api.call(SulkyMethods.status, Empty())
        XCTAssertNil(st.rows.first { $0.ref == "web/kid" }, "no workspace for the refused start")
        XCTAssertFalse(st.rows.contains { $0.session?.harness == "fake2" }, "fake2 ran no session")

        await t.launchSelecting("web/plan")
        t.app.typeKey("n", modifierFlags: .command)
        XCTAssertTrue(t.element("newWorkspace.create").waitForExistence(timeout: 10), "New Workspace opens")
        let chip = t.element("newWorkspace.agent")
        XCTAssertTrue(chip.waitForExistence(timeout: 5), "the Agent chip")
        chip.click()
        let popover = t.app.popovers.firstMatch
        guard popover.waitForExistence(timeout: 5) else { return XCTFail("the Agent chip's menu") }
        let fake2 = popover.buttons.matching(NSPredicate(format: "label BEGINSWITH 'fake2'")).firstMatch
        guard fake2.waitForExistence(timeout: 5) else { return XCTFail("fake2 in the agent menu: \(labels(in: popover))") }
        fake2.click()
        if !popover.waitForExistence(timeout: 2) { chip.click() }
        let model = t.app.popovers.firstMatch.buttons.matching(NSPredicate(format: "label CONTAINS 'probemodel'")).firstMatch
        XCTAssertTrue(model.waitForExistence(timeout: 10), "fake2's probed model in the menu: \(labels(in: t.app.popovers.firstMatch))")
        let menu = NavigationUITests.visible(labels(in: t.app.popovers.firstMatch, 60))
        XCTAssertTrue(menu.contains("Model · fake2"), "the model section names fake2: \(menu)")
        // Esc does not close a chip popover in the VM; the test ends here.
    }

    /// ⌘Q quits the app only: the daemon and the session keep running and
    /// still take a prompt.
    @MainActor
    func testQuitLeavesTheDaemonRunning() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let before = try await t.row("web/a")?.session
        t.app.typeKey("q", modifierFlags: .command)
        var quit = t.app.wait(for: .notRunning, timeout: 10)
        if !quit {
            t.clickMenu("sulky", "Quit sulky")
            quit = t.app.wait(for: .notRunning, timeout: 10)
            XCTAssertTrue(quit, "sulky › Quit sulky quits the app")
        }
        guard quit else { return }
        let after = try await t.row("web/a")?.session
        XCTAssertNotNil(after, "the daemon still answers")
        XCTAssertEqual(after?.id, before?.id, "the same session")
        XCTAssertEqual(after?.state, SessionState.awaitingInput, "the session still runs")
        XCTAssertTrue(after?.isActive == true, "the session has not ended")
        try await t.say("web/a", "still here", want: "still here")
    }
}
