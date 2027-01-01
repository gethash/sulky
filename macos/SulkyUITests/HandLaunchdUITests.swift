import AppKit
import Darwin
import Foundation
import SulkyKit
import XCTest

/// What launchd decides (docs/handtest.md, System: restart, shutdown, launchd;
/// App: window and navigation, First start; App: settings, Settings › Daemon;
/// ⌥⌘Q): the app registers its own daemon as a login item
/// (`io.sulky.dev.daemon`, SMAppService), the daemon then runs under launchd
/// with the data in the VM user's `~/.sulky`. The tests run in order, as one
/// story: the first start registers, the next ones use the registered daemon,
/// the last one unregisters it again (and the class cleans up whatever is left
/// in `tearDown`). The app runs in its bundled mode with settings of its own
/// (`SULKY_TEST_DEFAULTS`) and no throwaway daemon; the VM user's `~/.sulky` and
/// the app's launch agent are the only things touched, both removed afterwards.
final class HandLaunchdUITests: XCTestCase {
    static let label = "io.sulky.dev.daemon"
    /// Whether the first start got the daemon registered and running: the
    /// later tests need it.
    nonisolated(unsafe) static var registered = false
    /// The sessions' fixture: a repo and the fake agent for ~/.sulky.
    nonisolated(unsafe) static var fixtureNote = ""
    /// Why launchd refused the first start's helper, when it did for its
    /// launch constraint (`launchConstraintKill`): the tests that need a
    /// running daemon skip with it.
    nonisolated(unsafe) static var refused: String?

    var home: String { NSHomeDirectory() + "/.sulky" }
    var socket: String { home + "/run/sulky.sock" }
    var uid: String { String(getuid()) }

    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Helpers

    @discardableResult
    func sh(_ exe: String, _ args: [String], env: [String: String] = [:]) -> (status: Int32, out: String) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: exe)
        p.arguments = args
        if !env.isEmpty { p.environment = ProcessInfo.processInfo.environment.merging(env) { $1 } }
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = pipe
        do { try p.run() } catch { return (-1, "\(error)") }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        return (p.terminationStatus, String(decoding: data, as: UTF8.self))
    }

    /// `launchctl print` of the daemon's job: its pid and program, nil when
    /// launchd does not know the job.
    func job() -> (pid: Int?, program: String?, text: String)? {
        let r = sh("/bin/launchctl", ["print", "gui/\(uid)/\(Self.label)"])
        guard r.status == 0 else { return nil }
        var pid: Int?, program: String?
        for line in r.out.split(separator: "\n") {
            let l = line.trimmingCharacters(in: .whitespaces)
            if l.hasPrefix("pid = ") { pid = Int(l.dropFirst("pid = ".count)) }
            if l.hasPrefix("program = ") { program = String(l.dropFirst("program = ".count)) }
        }
        return (pid, program, r.out)
    }

    /// The daemon answers on the VM user's socket.
    func daemonUp() -> Bool { (try? DaemonFixture.probe(socket)) == true }

    var client: SulkyClient { SulkyClient(socketPath: socket) }

    /// The app in bundled mode against ~/.sulky: its own settings suite, the
    /// first run done unless a test walks through it.
    @MainActor
    func launcher(firstRunDone: Bool) throws -> (app: XCUIApplication, suite: String) {
        let suite = "io.sulky.uitests." + UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defaults.set(firstRunDone, forKey: "firstRunDone")
        defaults.set(false, forKey: "ambientPanel")
        defaults.set(false, forKey: "sendSummary")
        let app = XCUIApplication()
        app.launchEnvironment = ["SULKY_TEST_DEFAULTS": suite, "SULKY_TEST_NO_NOTIFY": "1"]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-ApplePersistenceIgnoreState", "YES"]
        addTeardownBlock { @Sendable in
            UserDefaults(suiteName: suite)?.removePersistentDomain(forName: suite)
            try? FileManager.default.removeItem(atPath: NSHomeDirectory() + "/Library/Preferences/\(suite).plist")
        }
        return (app, suite)
    }

    /// Everything the elements under `scope` say, for a failure message.
    @MainActor
    func said(_ scope: XCUIElement, _ n: Int = 40) -> String {
        guard let root = try? scope.snapshot() else { return "(gone)" }
        var out: [String] = []
        var queue = [root]
        while !queue.isEmpty, out.count < n {
            let e = queue.removeFirst()
            let words = e.label.isEmpty ? ((e.value as? String) ?? "") : e.label
            if !words.isEmpty { out.append(String(words.prefix(60))) }
            queue += e.children
        }
        return out.joined(separator: " | ")
    }

    @MainActor
    func waitFor(_ what: String, timeout: TimeInterval, _ cond: @escaping () -> Bool) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if cond() { return true }
            try? await Task.sleep(for: .milliseconds(200))
        }
        return cond()
    }

    /// A repo and the fake agent's config under ~/.sulky, written before the
    /// daemon starts, so the registered daemon has a project to start
    /// sessions in. Returns the repo's path.
    func stageHome() throws -> String {
        let fm = FileManager.default
        let bins = try DaemonFixture.binaries()
        let repo = NSHomeDirectory() + "/sulky-uitest-launchd-repo"
        try? fm.removeItem(atPath: repo)
        try fm.createDirectory(atPath: repo, withIntermediateDirectories: true)
        for args in [["init", "-q", "-b", "main"], ["commit", "-q", "--allow-empty", "-m", "init"]] {
            try DaemonFixture.run("/usr/bin/git", ["-C", repo] + args, env: DaemonFixture.gitEnv)
        }
        try fm.createDirectory(atPath: home, withIntermediateDirectories: true)
        let agent = home + "/fakeagent"
        try? fm.removeItem(atPath: agent)
        try fm.copyItem(atPath: bins + "/fakeagent", toPath: agent)
        let config = """
        [harness.fake]
        command = ["\(agent)"]
        auth    = "provider"

        [project.web]
        harness = "fake"
        [[project.web.repo]]
        name = "web"
        path = "\(repo)"

        """
        if !fm.fileExists(atPath: home + "/config.toml") { try config.write(toFile: home + "/config.toml", atomically: true, encoding: .utf8) }
        return repo
    }

    func step(_ s: String) { HandTrace.log("launchd: " + s) }

    var isRegistered: Bool { Self.registered || job() != nil }

    /// The app's helper, beside this runner in the build's products.
    var helperPath: String {
        Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("sulky.app/Contents/Helpers/sulky").path
    }

    /// Whether the helper is signed ad hoc (no Team ID), as the UI test
    /// builds are (`CODE_SIGN_IDENTITY=-`).
    func helperIsAdHoc() -> Bool {
        let r = sh("/usr/bin/codesign", ["-dv", helperPath])
        return r.status == 0 && r.out.contains("TeamIdentifier=not set")
    }

    /// Whether launchd killed the helper for its launch constraint since
    /// `since`: a crash report of `sulky` that says so. Background Task
    /// Management pins an agent to the helper it first saw; for an ad hoc
    /// helper that is its code hash, which every build changes, and without
    /// a Team ID launchd cannot move the pin at that start ("Unable to
    /// update LWCR").
    /// The refused start leaves the new helper pinned, so the next run of
    /// the same build starts it.
    nonisolated static func launchConstraintKill(since: Date) -> Bool {
        let dir = NSHomeDirectory() + "/Library/Logs/DiagnosticReports"
        let fm = FileManager.default
        guard let names = try? fm.contentsOfDirectory(atPath: dir) else { return false }
        return names.contains { name in
            // The helper's reports; the app's are Sulky-*.ips.
            guard name.hasPrefix("sulky-"), name.hasSuffix(".ips") else { return false }
            let path = dir + "/" + name
            guard let changed = (try? fm.attributesOfItem(atPath: path))?[.modificationDate] as? Date, changed >= since,
                  let text = try? String(contentsOfFile: path, encoding: .utf8) else { return false }
            return text.contains("Launch Constraint Violation")
        }
    }

    /// Settings › Daemon › Unregister Daemon… with its confirmation.
    @MainActor
    func unregisterThroughSettings() async throws {
        let (app, _) = try launcher(firstRunDone: true)
        app.launch()
        XCTAssertTrue(app.windows.firstMatch.waitForExistence(timeout: 15), "the main window")
        app.typeKey(",", modifierFlags: .command)
        let tab = app.toolbars.buttons["Daemon"].firstMatch
        guard tab.waitForExistence(timeout: 10) else { return XCTFail("Settings opens: \(said(app))") }
        tab.click()
        let window = app.windows["Daemon"]
        let unregister = window.buttons["Unregister Daemon…"]
        XCTAssertTrue(unregister.waitForExistence(timeout: 10), "Unregister Daemon…: \(said(window, 60))")
        unregister.click()
        let confirm = window.sheets.buttons["Unregister Daemon"].firstMatch
        let anyConfirm = app.buttons["Unregister Daemon"].firstMatch
        let shown = confirm.waitForExistence(timeout: 5) || anyConfirm.waitForExistence(timeout: 5)
        XCTAssertTrue(shown, "the confirmation: \(said(window, 60))")
        if confirm.exists { confirm.click() } else if anyConfirm.exists { anyConfirm.click() }
        let gone = await waitFor("launchd lets go", timeout: 30) { self.job() == nil }
        XCTAssertTrue(gone, "Unregister takes the job out of launchd: \(job().map { "pid \(String(describing: $0.pid))" } ?? "none")")
        app.terminate()
    }

    // MARK: 0. A clean VM

    /// A daemon registered by an earlier run goes first: the first start
    /// below must register it itself.
    @MainActor
    func test0_StartsClean() async throws {
        guard job() != nil else { return }
        step("a registered daemon from an earlier run: unregistering it first")
        try await unregisterThroughSettings()
        cleanUp()
    }

    // MARK: 1. First start (hand test: App: window and navigation)

    /// A fresh start: the welcome window registers the daemon, saves the
    /// PATH, links the CLI, asks for notifications and checks the machine.
    @MainActor
    func test1_FirstStartWelcomeWindow() async throws {
        _ = try stageHome()
        let (app, suite) = try launcher(firstRunDone: false)
        // The system's own prompt for notifications, should it come while a
        // step waits.
        let monitor = addUIInterruptionMonitor(withDescription: "notification permission") { alert in
            for title in ["Allow", "Erlauben"] where alert.buttons[title].exists {
                alert.buttons[title].click()
                return true
            }
            return false
        }
        defer { removeUIInterruptionMonitor(monitor) }
        step("test1: launching with a fresh suite")
        app.launch()
        let welcome = app.windows["Welcome to sulky"]
        guard welcome.waitForExistence(timeout: 20) else {
            return XCTFail("the welcome window: windows \(app.windows.allElementsBoundByIndex.map(\.title)); \(said(app))")
        }

        // Daemon: Continue registers the agent and waits for the daemon.
        let cont = welcome.buttons["Continue"]
        XCTAssertTrue(cont.waitForExistence(timeout: 5), "Continue on the daemon step: \(said(welcome))")
        // An ad hoc helper that launchd kills for its launch constraint is
        // the VM's state, not a fault of the app: XCTest's own "Critical
        // process sulky crashed" for it is expected, only with such a report.
        let adHoc = helperIsAdHoc()
        let registering = Date()
        if adHoc {
            let options = XCTExpectedFailure.Options()
            options.isStrict = false
            options.issueMatcher = { issue in
                issue.compactDescription.contains("Critical process sulky crashed") && Self.launchConstraintKill(since: registering)
            }
            XCTExpectFailure("launchd may refuse an ad hoc helper pinned to an earlier build", options: options)
        }
        step("test1: Continue on the daemon step (helper ad hoc: \(adHoc))")
        cont.click()
        let pathTitle = welcome.staticTexts["Your shell's PATH, for the daemon"]
        let atPath = await waitFor("the PATH step", timeout: 45) { pathTitle.exists }
        let state = job()
        if !atPath, adHoc, Self.launchConstraintKill(since: registering) {
            let why = "launchd refused the ad hoc signed helper (Launch Constraint Violation): Background Task Management keeps io.sulky.dev.daemon pinned to an earlier build's helper and cannot move the pin of a helper without a Team ID at that start. The refused start leaves the new helper pinned: run the suite again without rebuilding; should it still be refused, turn sulky off and on under System Settings › General › Login Items in the VM (docs/testing.md)."
            Self.refused = why
            app.terminate()
            throw XCTSkip(why)
        }
        if !atPath {
            let login = welcome.buttons["Open Login Items Settings"].exists
            let sysSettings = XCUIApplication(bundleIdentifier: "com.apple.systempreferences")
            return XCTFail("registering did not reach the PATH step in 45 s: login items button \(login), System Settings \(sysSettings.state.rawValue), launchd job \(state.map { "pid \(String(describing: $0.pid))" } ?? "none"), socket \(daemonUp()); window: \(said(welcome, 60))")
        }
        step("test1: registered, job \(String(describing: state?.pid)), socket \(daemonUp())")
        Self.registered = true
        XCTAssertNotNil(state, "launchd knows \(Self.label) once registered")
        XCTAssertTrue(daemonUp(), "the daemon answers on ~/.sulky")

        // PATH: read from the login shell, saved into config.toml.
        let save = welcome.buttons["Save PATH"]
        XCTAssertTrue(save.waitForExistence(timeout: 20), "Save PATH: \(said(welcome))")
        let enabled = await waitFor("Save PATH enabled", timeout: 20) { save.isEnabled }
        XCTAssertTrue(enabled, "Save PATH enables once the shell's PATH is read")
        step("test1: Save PATH")
        save.click()
        let cliTitle = welcome.staticTexts["Use sulky in Terminal too"]
        XCTAssertTrue(cliTitle.waitForExistence(timeout: 15), "the Command line step: \(said(welcome))")
        let config = (try? String(contentsOfFile: home + "/config.toml", encoding: .utf8)) ?? ""
        XCTAssertTrue(config.contains("path"), "[daemon] path in config.toml:\n\(config)")

        // CLI: linked without a password where /usr/local/bin is ours, else
        // an administrator prompt only the person can answer.
        step("test1: CLI step")
        let writable = FileManager.default.isWritableFile(atPath: "/usr/local/bin")
        let link = "/usr/local/bin/sulky"
        let hadLink = (try? FileManager.default.destinationOfSymbolicLink(atPath: link)) != nil || FileManager.default.fileExists(atPath: link)
        if writable, !hadLink {
            welcome.buttons["Install"].click()
        } else {
            print("HandLaunchdUITests: /usr/local/bin writable \(writable), link exists \(hadLink): the CLI step is skipped (an administrator prompt is for the person)")
            let skip = welcome.buttons["Skip"]
            if skip.exists { skip.click() } else { welcome.buttons["Continue"].click() }
        }
        let alertsTitle = welcome.staticTexts["sulky tells you when an agent needs you"]
        XCTAssertTrue(alertsTitle.waitForExistence(timeout: 15), "the Notifications step: \(said(welcome))")
        if writable, !hadLink {
            let dest = try? FileManager.default.destinationOfSymbolicLink(atPath: link)
            XCTAssertTrue(dest?.hasSuffix("Contents/Helpers/sulky") == true, "the CLI is linked into the app: \(String(describing: dest))")
            addTeardownBlock { @Sendable in try? FileManager.default.removeItem(atPath: link) }
        }

        // Notifications: macOS asks once.
        step("test1: Allow Notifications")
        welcome.buttons["Allow Notifications"].click()
        // The snapshot's words: a query by label does not see the title.
        let checkShown = { () -> Bool in
            let words = self.said(welcome, 400)
            return words.contains("Ready") || words.contains("Checking")
        }
        var prompted = false
        let deadline = Date().addingTimeInterval(40)
        while Date() < deadline, !checkShown() {
            // The prompt belongs to another process: the interruption monitor
            // sees it on the next interaction, and these look for it too.
            for bid in ["com.apple.UserNotificationCenter", "com.apple.notificationcenterui", "com.apple.systemuiserver"] {
                step("test1: looking at \(bid)")
                let other = XCUIApplication(bundleIdentifier: bid)
                guard other.state != .notRunning else { continue }
                for title in ["Allow", "Erlauben"] {
                    let b = other.buttons[title].firstMatch
                    if b.exists {
                        prompted = true
                        print("HandLaunchdUITests: notification prompt in \(bid): \(said(other, 20))")
                        b.click()
                    }
                }
            }
            _ = welcome.exists
            try? await Task.sleep(for: .milliseconds(500))
        }
        XCTAssertTrue(checkShown(), "the Check step after the notification prompt: prompt seen \(prompted); \(said(welcome))")

        step("test1: Check step, prompt seen \(prompted)")
        // Check: the machine's items, then Open sulky.
        let open = welcome.buttons["Open sulky"]
        XCTAssertTrue(open.waitForExistence(timeout: 20), "Open sulky: \(said(welcome))")
        let ready = await waitFor("the check's headline", timeout: 30) { self.said(welcome, 400).contains("Ready") }
        XCTAssertTrue(ready, "the check's headline says Ready: \(said(welcome, 60))")
        step("test1: Open sulky")
        open.click()
        XCTAssertTrue(app.windows["main"].waitForExistence(timeout: 15), "the main window opens after the welcome")
        let done = UserDefaults(suiteName: suite)?.bool(forKey: "firstRunDone")
        XCTAssertEqual(done, true, "the first run is done")
        // What macOS made of the request for notifications, as the app says it.
        app.typeKey(",", modifierFlags: .command)
        let notificationsTab = app.toolbars.buttons["Notifications"].firstMatch
        if notificationsTab.waitForExistence(timeout: 10) {
            notificationsTab.click()
            _ = await waitFor("the tab", timeout: 5) { app.windows["Notifications"].exists }
            step("test1: Settings › Notifications says: \(said(app.windows["Notifications"], 60))")
        }
        app.terminate()
    }

    // MARK: 2. The daemon under launchd (hand test: System)

    /// `sulky doctor` says the daemon was started by the sulky app, and a
    /// session survives the daemon being killed: launchd brings it back,
    /// the new daemon reattaches the session.
    @MainActor
    func test2_DoctorAndKillUnderLaunchd() async throws {
        try XCTSkipIf(Self.refused != nil, Self.refused)
        try XCTSkipUnless(isRegistered, "the first start did not register the daemon")
        guard let before = job(), let pid = before.pid else {
            return XCTFail("launchd has no running job \(Self.label): \(job()?.text.prefix(300) ?? "none")")
        }
        // The helper the job runs: its executable, as ps names it.
        let txt = sh("/usr/sbin/lsof", ["-p", String(pid), "-a", "-d", "txt", "-Fn"]).out
        let program = txt.split(separator: "\n").first { $0.hasPrefix("n/") && $0.hasSuffix("/sulky") }.map { String($0.dropFirst()) } ?? txt
        step("test2: job pid \(pid), program \(program)")
        XCTAssertTrue(program.hasSuffix("Contents/Helpers/sulky"), "the job runs the app's helper: \(program)")
        // doctor, from the app's own helper (the job's program).
        let doctor = sh(program, ["doctor"], env: ["SULKY_HOME": home])
        XCTAssertTrue(doctor.out.contains("started by the sulky app"), "sulky doctor: \(doctor.out)")

        // A session, then the daemon killed.
        let c = client
        _ = try await c.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "k"))
        let session = try await c.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/k", prompt: "hello"))
        _ = session
        var sessionID = ""
        for _ in 0..<100 {
            if let s = try await c.call(SulkyMethods.status, Empty()).rows.first(where: { $0.ref == "web/k" })?.session, s.state == SessionState.awaitingInput {
                sessionID = s.id
                break
            }
            try await Task.sleep(for: .milliseconds(200))
        }
        XCTAssertFalse(sessionID.isEmpty, "web/k finished its first turn")
        kill(pid_t(pid), SIGKILL)
        var newPid: Int?
        let back = await waitFor("launchd starts the daemon again", timeout: 60) {
            if let p = self.job()?.pid, p != pid, self.daemonUp() { newPid = p; return true }
            return false
        }
        XCTAssertTrue(back, "launchd brought the killed daemon (pid \(pid)) back: job \(job().map { "\(String(describing: $0.pid))" } ?? "none"), socket \(daemonUp())")
        guard back else { return }
        var after: Session?
        for _ in 0..<100 {
            if let s = try? await client.call(SulkyMethods.status, Empty()).rows.first(where: { $0.ref == "web/k" })?.session, s.id == sessionID, s.isActive {
                after = s
                break
            }
            try await Task.sleep(for: .milliseconds(200))
        }
        XCTAssertNotNil(after, "the session \(sessionID) reattached to the new daemon \(String(describing: newPid))")
        XCTAssertEqual(after?.state, SessionState.awaitingInput, "the session still waits for its next prompt")
    }

    // MARK: 3. Settings › Daemon (hand test: Restart, Open Log)

    /// Restart kicks the daemon (a new pid, the session stays), Open Log
    /// shows the log in Console.
    @MainActor
    func test3_SettingsDaemonRestartAndOpenLog() async throws {
        try XCTSkipIf(Self.refused != nil, Self.refused)
        try XCTSkipUnless(isRegistered, "the first start did not register the daemon")
        guard let before = job(), let pid = before.pid else { return XCTFail("no running job before Restart") }
        let (app, _) = try launcher(firstRunDone: true)
        app.launch()
        XCTAssertTrue(app.windows.firstMatch.waitForExistence(timeout: 15), "the main window")
        app.typeKey(",", modifierFlags: .command)
        let tab = app.toolbars.buttons["Daemon"].firstMatch
        guard tab.waitForExistence(timeout: 10) else { return XCTFail("Settings opens: \(said(app))") }
        tab.click()
        let window = app.windows["Daemon"]
        XCTAssertTrue(window.waitForExistence(timeout: 5), "the Daemon tab")

        // Restart: another pid, the daemon answers, the session is back.
        // Only the Settings button counts; a window over it (a system dialog
        // left on the VM's screen) fails the test instead of being clicked
        // away.
        let restart = window.buttons["Restart"]
        let log = window.buttons["Open Log"]
        XCTAssertTrue(restart.waitForExistence(timeout: 5), "Restart")
        let hittable = await waitFor("Restart can be clicked", timeout: 6) { restart.isHittable }
        if !hittable {
            try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: "/tmp/hand-test3-restart.png"))
        }
        XCTAssertTrue(hittable, "something covers Settings › Daemon › Restart (see /tmp/hand-test3-restart.png in the VM): \(said(app, 40))")
        guard hittable else { app.terminate(); return }
        restart.click()
        var newPid: Int?
        let restarted = await waitFor("a new daemon", timeout: 25) {
            if let p = self.job()?.pid, p != pid, self.daemonUp() { newPid = p; return true }
            return false
        }
        XCTAssertTrue(restarted, "Restart gives the daemon a new pid (was \(pid), now \(String(describing: job()?.pid))), socket \(daemonUp())")
        if restarted {
            let row = try? await client.call(SulkyMethods.status, Empty()).rows.first { $0.ref == "web/k" }
            XCTAssertEqual(row?.session?.isActive, true, "the session reattached after the restart (pid \(String(describing: newPid)))")
        }

        // Settings may have been covered while the daemon came back.
        app.activate()
        app.typeKey(",", modifierFlags: .command)
        app.toolbars.buttons["Daemon"].firstMatch.click()
        // Open Log: Console shows the log.
        let console = XCUIApplication(bundleIdentifier: "com.apple.Console")
        XCTAssertTrue(log.waitForExistence(timeout: 10), "Open Log: \(said(window, 60))")
        log.click()
        let opened = await waitFor("Console opens", timeout: 20) { console.state != .notRunning }
        XCTAssertTrue(opened, "Open Log opens Console (state \(console.state.rawValue))")
        let logFile = home + "/logs/sulky.log"
        XCTAssertTrue(FileManager.default.fileExists(atPath: logFile), "the daemon writes \(logFile)")
        if console.state != .notRunning { console.terminate() }

        app.terminate()
    }

    // MARK: 4. ⌥⌘Q (hand test: stops the daemon too)

    /// Quit and Stop Daemon: the app ends and so does the daemon (launchd
    /// does not start it again); the session keeps running in its shim, and
    /// the next start of the app brings the daemon back with the session.
    @MainActor
    func test4_QuitAndStopDaemon() async throws {
        try XCTSkipIf(Self.refused != nil, Self.refused)
        try XCTSkipUnless(isRegistered, "the first start did not register the daemon")
        guard job()?.pid != nil else { return XCTFail("no running job before ⌥⌘Q") }
        let (app, _) = try launcher(firstRunDone: true)
        app.launch()
        XCTAssertTrue(app.windows.firstMatch.waitForExistence(timeout: 15), "the main window")
        app.typeKey("q", modifierFlags: [.command, .option])
        var quit = app.wait(for: .notRunning, timeout: 15)
        if !quit {
            // The ⌥ alternate sits under the Quit item.
            let bar = app.menuBars.menuBarItems["sulky"].firstMatch
            bar.click()
            XCUIElement.perform(withKeyModifiers: .option) {
                let item = bar.menuItems["Quit and Stop Daemon"].firstMatch
                if item.waitForExistence(timeout: 3) { item.click() }
            }
            quit = app.wait(for: .notRunning, timeout: 15)
        }
        XCTAssertTrue(quit, "⌥⌘Q quits the app")
        let stopped = await waitFor("the daemon stops", timeout: 30) { self.job()?.pid == nil && !self.daemonUp() }
        XCTAssertTrue(stopped, "⌥⌘Q stops the daemon too: job pid \(String(describing: job()?.pid)), socket \(daemonUp())")
        // The shim of the session lives on.
        let shims = sh("/usr/bin/pgrep", ["-f", home + "|sulky shim"]).out
        print("HandLaunchdUITests: processes of ~/.sulky after ⌥⌘Q: \(shims.replacingOccurrences(of: "\n", with: " "))")

        // The next start brings the daemon back.
        let (again, _) = try launcher(firstRunDone: true)
        again.launch()
        XCTAssertTrue(again.windows.firstMatch.waitForExistence(timeout: 15), "the main window")
        let up = await waitFor("the daemon starts with the app", timeout: 60) { self.daemonUp() && self.job()?.pid != nil }
        XCTAssertTrue(up, "the app starts the stopped daemon again: job pid \(String(describing: job()?.pid)), socket \(daemonUp())")
        if up {
            var active = false
            for _ in 0..<50 {
                if let s = try? await client.call(SulkyMethods.status, Empty()).rows.first(where: { $0.ref == "web/k" })?.session, s.isActive { active = true; break }
                try await Task.sleep(for: .milliseconds(200))
            }
            XCTAssertTrue(active, "the session web/k is back with the daemon")
        }
        again.terminate()
    }

    // MARK: 5. Unregister (hand test: Settings › Daemon) and clean-up

    /// Unregister Daemon… asks, then launchd lets go of the daemon. Cleans
    /// the VM: no job, no daemon, ~/.sulky and the repo removed.
    @MainActor
    func test5_UnregisterAndCleanUp() async throws {
        try XCTSkipUnless(isRegistered, "the first start did not register the daemon")
        try await unregisterThroughSettings()
        Self.registered = false
        cleanUp()
    }

    /// Takes everything this class put into the VM away again, whatever
    /// state the tests ended in.
    func cleanUp() {
        // Sessions' shims, daemon and agent first.
        _ = sh("/bin/launchctl", ["bootout", "gui/\(uid)/\(Self.label)"])
        let bins = home
        _ = sh("/usr/bin/pkill", ["-f", bins + "/fakeagent"])
        _ = sh("/usr/bin/pkill", ["-f", "Helpers/sulky (shim|tshim|daemon)"])
        try? FileManager.default.removeItem(atPath: home)
        try? FileManager.default.removeItem(atPath: NSHomeDirectory() + "/sulky-uitest-launchd-repo")
    }

    override class func tearDown() {
        // The last test of the class: a failed run must not leave the agent
        // or ~/.sulky behind.
        let uid = String(getuid())
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/launchctl")
        p.arguments = ["print", "gui/\(uid)/\(label)"]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        try? p.run()
        p.waitUntilExit()
        if p.terminationStatus == 0 { print("HandLaunchdUITests: the launch agent \(label) is still loaded at the end of the class") }
        super.tearDown()
    }
}
