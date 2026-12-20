import Foundation
import SulkyKit
import XCTest

/// The app launched against a throwaway daemon (DaemonFixture), with its
/// settings in a suite of their own (`SULKY_TEST_DEFAULTS`), no
/// Notification Center and no global hotkey (`SULKY_TEST_NO_NOTIFY`), in
/// English whatever the Mac's language (`language` says another, which the
/// window tour uses; the other tests look controls up by English titles).
/// `stop()` ends the app and the daemon and removes the suite's plist; a
/// test registers it with `stopAfter(self)`, which XCTest awaits even when
/// the test failed.
@MainActor
final class UITestApp {
    let daemon: DaemonFixture
    let app = XCUIApplication()
    let suite = "io.sulky.uitests." + UUID().uuidString
    private var stopped = false

    /// `language` is the app's UI language (`en`, `de`); `appearance`
    /// forces `dark` (`-AppleInterfaceStyle Dark`) or `light`
    /// (`-NSRequiresAquaSystemAppearance YES`), else the Mac's own.
    init(_ options: DaemonFixture.Options = DaemonFixture.Options(), firstRunDone: Bool = true,
         language: String = "en", appearance: String? = nil) async throws {
        if let container = ProcessInfo.processInfo.environment["APP_SANDBOX_CONTAINER_ID"] {
            // Support/SulkyUITests.entitlements keeps the runner out of it.
            throw FixtureError("the UI test runner runs in the App Sandbox (\(container)): it cannot start a daemon under /tmp")
        }
        daemon = try DaemonFixture()
        try await daemon.start(options)
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defaults.set(true, forKey: "useExternalDaemon")
        defaults.set(daemon.socket, forKey: "externalSocketPath")
        defaults.set(firstRunDone, forKey: "firstRunDone")
        defaults.set(false, forKey: "ambientPanel")
        defaults.set(false, forKey: "sendSummary")
        app.launchEnvironment = [
            "SULKY_TEST_DEFAULTS": suite,
            "SULKY_TEST_NO_NOTIFY": "1",
        ]
        // Titles of menus and controls are looked up in English. Saved
        // window state is ignored, said here: XCUITest does not always do
        // it, and a Diff window left by an earlier run then opens over the
        // main window and covers its sidebar.
        let locale = language == "en" ? "en_US" : "\(language)_\(language.uppercased())"
        app.launchArguments = ["-AppleLanguages", "(\(language))", "-AppleLocale", locale, "-ApplePersistenceIgnoreState", "YES"]
        switch appearance?.lowercased() {
        case "light":
            // Light is no value of AppleInterfaceStyle (the key is absent
            // in light mode), so "-AppleInterfaceStyle Light" leaves a Mac
            // in dark mode dark; this argument keeps the app in Aqua.
            app.launchArguments += ["-NSRequiresAquaSystemAppearance", "YES"]
        case "dark":
            app.launchArguments += ["-AppleInterfaceStyle", "Dark"]
        default:
            break
        }
    }

    /// Launches and waits for the main window.
    func launch() {
        app.launch()
        XCTAssertTrue(app.windows.firstMatch.waitForExistence(timeout: 15), "the main window")
        closeStrayDiffWindows()
    }

    /// A Diff window that macOS brings back from an earlier run (talagent
    /// kept it, though the state was ignored and its files removed) opens
    /// over the main window and covers the sidebar: close it, so every
    /// test starts from the main window alone.
    private func closeStrayDiffWindows() {
        let strays = app.windows.matching(NSPredicate(format: "identifier BEGINSWITH 'diff-'"))
        var closed = 0
        while strays.count > 0, closed < 5 {
            let w = strays.firstMatch
            w.buttons[XCUIIdentifierCloseWindow].click()
            _ = w.waitForNonExistence(timeout: 3)
            closed += 1
        }
        if closed > 0 { print("UITestApp: closed \(closed) Diff window(s) left from an earlier run") }
    }

    /// The API, for staging what the window should show.
    var api: SulkyClient { SulkyClient(socketPath: daemon.socket) }

    func stop() async {
        if stopped { return }
        stopped = true
        if app.state != .notRunning { app.terminate() }
        await Self.stopDaemon(daemon, suite: suite)
    }

    /// Stops the daemon after the test, however it ended. A failed click
    /// or query interrupts a test, and XCTest then runs its teardown
    /// synchronously on the main thread the test holds: a teardown that
    /// awaits the main actor (as `stop()` does) never ends. This one stays
    /// off it (a `@Sendable` closure); XCTest ends the app it launched.
    func stopAfter(_ test: XCTestCase, then: (@Sendable () -> Void)? = nil) {
        let daemon = daemon, suite = suite
        test.addTeardownBlock { @Sendable in
            await UITestApp.stopDaemon(daemon, suite: suite)
            then?()
        }
    }

    nonisolated static func stopDaemon(_ daemon: DaemonFixture, suite: String) async {
        let left = await daemon.stop()
        XCTAssertTrue(left.isEmpty, "processes left behind: \(left)")
        UserDefaults(suiteName: suite)?.removePersistentDomain(forName: suite)
        let plist = NSHomeDirectory() + "/Library/Preferences/\(suite).plist"
        try? FileManager.default.removeItem(atPath: plist)
    }

    /// Waits until a condition on the daemon holds.
    func eventually(_ what: String, timeout: TimeInterval = 10, _ cond: () async throws -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if (try? await cond()) == true { return }
            try await Task.sleep(for: .milliseconds(100))
        }
        XCTFail("timed out waiting for: \(what)")
    }

    // MARK: The window

    /// The element with this accessibility identifier, of any kind.
    func element(_ id: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: id).firstMatch
    }

    /// Waits until a condition on the window holds; fails with `what`
    /// when it does not within the timeout. Returns whether it held.
    @discardableResult
    func until(_ what: String, timeout: TimeInterval = 10, _ cond: () -> Bool) async -> Bool {
        if await holds(within: timeout, cond) { return true }
        XCTFail("timed out waiting for: \(what)")
        return false
    }

    /// Whether a condition on the window holds within the timeout, without
    /// failing: for a check inside XCTExpectFailure, whose closure is
    /// synchronous – a waitFor… there blocked the async test for good.
    func holds(within timeout: TimeInterval, _ cond: () -> Bool) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if cond() { return true }
            try? await Task.sleep(for: .milliseconds(100))
        }
        return cond()
    }

    /// The sidebar's tree row of a workspace (`tree.row.<ref>`).
    func treeRow(_ ref: String) -> XCUIElement { element("tree.row." + ref) }

    /// The session header's title while it shows a workspace (“Beta · web”).
    /// The label can carry format characters or other spaces around the
    /// words (a localized title), so it is compared as it reads.
    func header(_ title: String, in project: String = "web") -> XCUIElement {
        let want = "\(title) · \(project)"
        let exact = app.staticTexts.matching(NSPredicate(format: "label == %@", want)).firstMatch
        if exact.exists { return exact }
        let candidates = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", project)).allElementsBoundByIndex
        return candidates.first { NavigationUITests.visible($0.label) == want } ?? exact
    }

    /// The sidebar's row of a project, found by its spoken label
    /// (“web, project, …”).
    func projectRow(_ id: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", id + ", project")).firstMatch
    }

    /// A menu of the menu bar, by its title (`sulky` is the app's menu).
    func menuBarItem(_ title: String) -> XCUIElement {
        app.menuBars.menuBarItems[title].firstMatch
    }

    /// Clicks a menu item: opens its menu (and submenu) first.
    func clickMenu(_ menu: String, _ path: String...) { clickMenu(menu, path: path) }

    /// The same with the path as an array, for titles that were computed.
    func clickMenu(_ menu: String, path: [String]) {
        let bar = menuBarItem(menu)
        XCTAssertTrue(bar.waitForExistence(timeout: 5), "the \(menu) menu")
        bar.click()
        var scope = bar
        for (i, title) in path.enumerated() {
            let item = scope.menuItems[title].firstMatch
            XCTAssertTrue(item.waitForExistence(timeout: 5), "\(menu) › \(path.prefix(i + 1).joined(separator: " › "))")
            if i < path.count - 1 {
                item.hover()
                scope = item
            } else {
                item.click()
            }
        }
    }

    /// Esc to the key window.
    func escape() { app.typeKey(.escape, modifierFlags: []) }

    // MARK: Staging

    /// The daemon's row of a workspace now.
    func row(_ ref: String) async throws -> BoardRow? {
        try await api.call(SulkyMethods.status, Empty()).rows.first { $0.ref == ref }
    }

    /// Creates a workspace (unless `create` is false), starts its agent on
    /// a prompt and waits for the turn's end; `title` gives it a title of
    /// the person's (the fake agent calls every session “Fake session”).
    func idle(_ ref: String, prompt: String = "hello", title: String? = nil, create: Bool = true) async throws {
        let api = api
        if create {
            let parts = ref.split(separator: "/", maxSplits: 1).map(String.init)
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: parts[0], name: parts[1]))
        }
        _ = try await api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: ref, prompt: prompt))
        try await eventually("\(ref) finished its turn", timeout: 20) {
            try await self.row(ref)?.session?.state == SessionState.awaitingInput
        }
        if let title { try await retitle(ref, title) }
    }

    /// Sends a prompt to a running session and waits for the turn's end
    /// with `want` in its summary.
    func say(_ ref: String, _ text: String, want: String) async throws {
        _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: ref, text: text))
        try await eventually("\(ref): \(want)", timeout: 20) {
            let s = try await self.row(ref)?.session
            return s?.state == SessionState.awaitingInput && s?.lastSummary.contains(want) == true
        }
    }

    /// A title of the person's (`workspace.rename`).
    func retitle(_ ref: String, _ title: String) async throws {
        _ = try await api.call(SulkyMethods.workspaceRename, WorkspaceRenameParams(workspace: ref, title: title))
        try await eventually("\(ref) titled \(title)") { try await self.row(ref)?.workspace.title == title }
    }

    /// Launches and selects a workspace by its tree row.
    func launchSelecting(_ ref: String) async {
        launch()
        let row = treeRow(ref)
        XCTAssertTrue(row.waitForExistence(timeout: 15), "\(ref) in the sidebar's tree")
        row.click()
        await until("\(ref) selected") { row.isSelected }
    }
}
