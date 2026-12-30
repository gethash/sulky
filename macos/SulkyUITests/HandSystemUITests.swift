import AppKit
import Darwin
import Foundation
import SulkyKit
import Vision
import XCTest

/// Hand test items that the system decides (docs/handtest.md, App: settings,
/// menu bar, Usage, notifications; System): the summary notifications, the
/// ambient panel and the global hotkey, Settings › Projects' open panel, the
/// SSH tunnel to an external daemon, Terminal.app on the daemon's terminals.
/// The tests that need the app's own signing, launchd and a first start are
/// in `HandLaunchdUITests`.
///
/// The app runs with `SULKY_TEST_SYSTEM=1` where the notifier and the hotkey
/// must run: Notification Center is then a file (`SULKY_TEST_NOTIFY_FILE`,
/// one JSON line per request), and the summary's minute, hour and 15 minutes
/// away shrink to seconds (AppRuntime.testSystem). `SULKY_TEST_SOCKET` lets
/// the bundled mode (the open panel, the helper in Terminal) talk to the
/// throwaway daemon.
final class HandSystemUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Helpers

    /// A directory of the test's own under /tmp, removed after it.
    private func scratch() throws -> String {
        var template = Array("/tmp/skk-sys.XXXXXX".utf8CString)
        guard let dir = mkdtemp(&template) else { throw FixtureError("mkdtemp failed") }
        let path = String(cString: dir)
        addTeardownBlock { try? FileManager.default.removeItem(atPath: path) }
        return path
    }

    @MainActor
    private func system(_ t: UITestApp, _ env: [String: String] = [:]) {
        t.app.launchEnvironment.merge(["SULKY_TEST_SYSTEM": "1"].merging(env) { $1 }) { $1 }
    }

    /// The app in its bundled mode (the open panel for folders, its own helper
    /// in Terminal) against the test's daemon.
    @MainActor
    private func bundled(_ t: UITestApp) {
        UserDefaults(suiteName: t.suite)?.set(false, forKey: "useExternalDaemon")
        t.app.launchEnvironment["SULKY_TEST_SOCKET"] = t.daemon.socket
    }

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

    /// The words an image shows (Vision), for views whose text is not in the
    /// accessibility tree (the terminal's screen).
    @MainActor
    private func recognizedText(_ shot: XCUIScreenshot) -> String {
        guard let cg = shot.image.cgImage(forProposedRect: nil, context: nil, hints: nil) else {
            HandTrace.log("OCR: the screenshot has no CGImage")
            return ""
        }
        for level in [VNRequestTextRecognitionLevel.fast, .accurate] {
            let request = VNRecognizeTextRequest()
            request.recognitionLevel = level
            request.usesLanguageCorrection = false
            let name = level == .fast ? "fast" : "accurate"
            do {
                try VNImageRequestHandler(cgImage: cg, options: [:]).perform([request])
            } catch {
                HandTrace.log("OCR \(name): \(error)")
                continue
            }
            let text = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: "\n")
            HandTrace.log("OCR \(name): image \(cg.width)x\(cg.height), \(request.results?.count ?? -1) observations")
            if !text.isEmpty { return text }
        }
        return ""
    }

    /// The share of pixels in a part of the screen (points) that differ
    /// between two screenshots by more than a little; -1 when they cannot be
    /// compared.
    @MainActor
    private func differ(_ a: XCUIScreenshot, _ b: XCUIScreenshot, in rect: CGRect) -> Double {
        guard let ca = a.image.cgImage(forProposedRect: nil, context: nil, hints: nil),
              let cb = b.image.cgImage(forProposedRect: nil, context: nil, hints: nil), ca.width == cb.width, ca.height == cb.height else { return -1 }
        let scale = Double(ca.width) / Double(a.image.size.width)
        let crop = CGRect(x: rect.minX * scale, y: rect.minY * scale, width: rect.width * scale, height: rect.height * scale).integral
        guard let pa = ca.cropping(to: crop), let pb = cb.cropping(to: crop) else { return -1 }
        func pixels(_ img: CGImage) -> [UInt8] {
            var data = [UInt8](repeating: 0, count: img.width * img.height * 4)
            let ctx = CGContext(data: &data, width: img.width, height: img.height, bitsPerComponent: 8, bytesPerRow: img.width * 4,
                                space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
            ctx?.draw(img, in: CGRect(x: 0, y: 0, width: img.width, height: img.height))
            return data
        }
        let x = pixels(pa), y = pixels(pb)
        var changed = 0
        for i in stride(from: 0, to: x.count, by: 4) where abs(Int(x[i]) - Int(y[i])) + abs(Int(x[i + 1]) - Int(y[i + 1])) + abs(Int(x[i + 2]) - Int(y[i + 2])) > 30 { changed += 1 }
        return Double(changed) / Double(max(1, x.count / 4))
    }

    /// Seconds since the last keyboard or mouse event of the session: what the
    /// app's “away” counts.
    private func idleSeconds() -> Double {
        CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: CGEventType(rawValue: ~0)!)
    }

    /// The JSON lines of the notification file.
    private func notifications(_ file: String) -> [[String: String]] {
        guard let text = try? String(contentsOfFile: file, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap { line in
            (try? JSONSerialization.jsonObject(with: Data(line.utf8))) as? [String: String]
        }
    }

    /// Lets one finished turn of `ref` pass without anything waiting at the
    /// end: the prompt, its end (the fake agent says the prompt back), the
    /// entry acknowledged.
    @MainActor
    private func quietTurn(_ t: UITestApp, _ ref: String, number: Int) async throws {
        if number == 0 {
            try await t.idle(ref, prompt: "turn0", create: false)
        } else {
            try await t.say(ref, "turn\(number)", want: "turn\(number)")
        }
        try await acknowledge(t, ref)
    }

    @MainActor
    private func acknowledge(_ t: UITestApp, _ ref: String) async throws {
        let list = try await t.api.call(SulkyMethods.inboxList, InboxListParams())
        for e in list.entries where e.workspace == ref {
            _ = try await t.api.call(SulkyMethods.inboxAcknowledge, InboxEntryParams(entry: e.id))
        }
    }

    // MARK: Summaries

    /// The hourly summary (here every six seconds): the turns that finished
    /// since the last one, while nothing waits, as “Since 13:05: …”.
    @MainActor
    func testHourlySummaryAppears() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let file = try scratch() + "/notify.jsonl"
        UserDefaults(suiteName: t.suite)?.set(true, forKey: "sendSummary")
        system(t, ["SULKY_TEST_NOTIFY_FILE": file, "SULKY_TEST_DIGEST_TICK": "1", "SULKY_TEST_DIGEST_EVERY": "6",
                   "SULKY_TEST_AWAY_AFTER": "86400"])
        t.launch()
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
        // A summary names what finished since the last one and goes out only
        // when nothing waits: turns and acknowledgements until one does.
        var summary: [String: String]?
        for turn in 0..<12 where summary == nil {
            try await quietTurn(t, "web/a", number: turn)
            let deadline = Date().addingTimeInterval(8)
            while summary == nil, Date() < deadline {
                summary = notifications(file).first { $0["id"] == "summary" }
                try await Task.sleep(for: .milliseconds(250))
            }
        }
        guard let summary else {
            return XCTFail("no summary in 12 turns; the file holds \(notifications(file))")
        }
        XCTAssertEqual(summary["title"], "sulky · summary", "the summary's title")
        XCTAssertEqual(summary["category"], "SUMMARY", "its category")
        let body = summary["body"] ?? ""
        XCTAssertTrue(body.hasPrefix("Since "), "the hourly summary says since when: \(body)")
        XCTAssertTrue(body.contains("finished"), "it names the finished turns: \(body)")
        XCTAssertFalse(body.contains("While you were away"), "it is not the come-back summary: \(body)")
    }

    /// The summary when you come back (here after three idle seconds): “While
    /// you were away: …”. It needs the session's idle time to count the
    /// runner's events; the message says what the Mac measured.
    @MainActor
    func testComeBackSummaryAppears() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let file = try scratch() + "/notify.jsonl"
        UserDefaults(suiteName: t.suite)?.set(true, forKey: "sendSummary")
        system(t, ["SULKY_TEST_NOTIFY_FILE": file, "SULKY_TEST_DIGEST_TICK": "1", "SULKY_TEST_AWAY_AFTER": "3"])
        t.launch()
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
        // While nobody touches the keyboard: a turn ends and is acknowledged.
        try await quietTurn(t, "web/a", number: 0)
        // The app notices the idleness (its minute is one second here).
        let idle = await t.holds(within: 20) { self.idleSeconds() >= 6 }
        let measuredIdle = idleSeconds()
        XCTAssertTrue(idle, "the Mac idles for 6 s without input (measured \(measuredIdle))")
        XCTAssertTrue(notifications(file).filter { $0["id"] == "summary" }.isEmpty, "no summary while the person is away: \(notifications(file))")
        // Back: one key.
        t.app.typeKey(.escape, modifierFlags: [])
        let afterInput = idleSeconds()
        let found = await t.holds(within: 15) { self.notifications(file).contains { $0["id"] == "summary" } }
        let body = notifications(file).first { $0["id"] == "summary" }?["body"] ?? ""
        XCTAssertTrue(found, "a summary when the person is back (idle before the key \(measuredIdle) s, after it \(afterInput) s): \(notifications(file))")
        XCTAssertTrue(body.hasPrefix("While you were away:"), "the come-back summary: \(body)")
        XCTAssertTrue(body.contains("finished") && body.hasSuffix("Nothing waits for you."), "it names the turn and says nothing waits: \(body)")
    }

    // MARK: Ambient panel and hotkey

    /// Both asks waiting, the panel on and another app in front.
    @MainActor
    private func twoApprovals(_ t: UITestApp, ambient: Bool) async throws {
        for (name, title) in [("a", "Alpha"), ("b", "Beta")] {
            _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: name))
            _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/\(name)", prompt: "PERMIT"))
            try await t.eventually("web/\(name) asks", timeout: 20) { try await t.row("web/\(name)")?.session?.state == SessionState.needsApproval }
            try await t.retitle("web/\(name)", title)
        }
        UserDefaults(suiteName: t.suite)?.set(ambient, forKey: "ambientPanel")
    }

    /// The panel's window, found among the app's windows (a borderless panel
    /// of no title): whichever holds Allow Once.
    @MainActor
    private func panelWindow(_ t: UITestApp) -> XCUIElement? {
        t.app.windows.allElementsBoundByIndex.first { $0.descendants(matching: .any).matching(identifier: "ambient.allowOnce").count > 0 }
    }

    /// The ambient panel stays on top while another app is in front and takes
    /// the keyboard on its hotkey, without bringing sulky forward. Only the
    /// first half of "takes the keyboard" is checkable here: the hotkey leaves
    /// sulky in the background and the panel up.
    @MainActor
    func testAmbientPanelStaysOnTopAndTakesTheKeyboardOnItsHotkey() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await twoApprovals(t, ambient: true)
        system(t, ["SULKY_TEST_NOTIFY_FILE": try scratch() + "/notify.jsonl"])
        // The screen with Finder in front and no panel: what the panel is
        // compared with below.
        let finder = XCUIApplication(bundleIdentifier: "com.apple.finder")
        finder.activate()
        _ = await t.holds(within: 2) { false }
        let bare = XCUIScreen.main.screenshot()
        t.launch()
        await t.until("both wait in the sidebar's inbox") { t.element("inbox.row.web/a").exists && t.element("inbox.row.web/b").exists }
        finder.activate()
        let allow = t.element("ambient.allowOnce")
        guard allow.waitForExistence(timeout: 10) else { return XCTFail("the panel with Finder in front: \(labels(in: t.app))") }
        // On top of the app in front, and it stays there.
        let screen = NSScreen.screens.first?.frame ?? .zero
        // Seen on the screen itself: its place differs from the bare screen.
        _ = await t.holds(within: 1.5) { false }
        let seen = XCUIScreen.main.screenshot()
        let place = allow.frame.insetBy(dx: -150, dy: -60).intersection(CGRect(x: 0, y: 0, width: screen.width, height: screen.height))
        let changed = differ(bare, seen, in: place)
        HandTrace.log("ambient: panel place \(place), \(changed) of its pixels differ from the screen without it")
        XCTAssertGreaterThan(changed, 0.15, "the panel is drawn on top of Finder: \(changed) of the pixels at \(place) differ from the bare screen")
        XCTAssertTrue(screen.intersects(allow.frame), "the panel is on the screen \(screen): \(allow.frame)")
        let stays = await t.holds(within: 3) { !allow.exists }
        XCTAssertFalse(stays, "the panel stays up while Finder is in front")
        XCTAssertNotEqual(t.app.state, .runningForeground, "sulky stays in the background: state \(t.app.state.rawValue)")

        // ⌃⌥⌘N: the panel takes the keyboard, sulky stays behind.
        finder.typeKey("n", modifierFlags: [.control, .option, .command])
        _ = await t.holds(within: 2) { t.app.state == .runningForeground }
        let windows = t.app.windows.allElementsBoundByIndex.map { w in
            "\(w.identifier)/'\(w.title)' focus \(String(describing: w.value(forKey: "hasKeyboardFocus")))"
        }
        HandTrace.log("ambient hotkey: state \(t.app.state.rawValue), panel up \(allow.exists), windows \(windows)")
        XCTAssertNotEqual(t.app.state, .runningForeground, "the hotkey leaves sulky in the background while the panel is up (windows \(windows))")
        XCTAssertTrue(allow.exists, "the panel is still up after the hotkey")
        // What the runner cannot show: that the panel is the key window. A
        // key typed through XCUITest goes to a process, not to the key window
        // (typed at sulky it activates the app and answers nothing; typed at
        // Finder it never reaches the panel), and the runner has no
        // Accessibility to post HID events. The hand test keeps that step.
    }

    /// ⌃⌥⌘N from another app brings sulky forward and selects the next waiting
    /// item; again, the one after.
    @MainActor
    func testHotkeySelectsTheNextWaitingItemFromAnotherApp() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await twoApprovals(t, ambient: false)
        system(t, ["SULKY_TEST_NOTIFY_FILE": try scratch() + "/notify.jsonl"])
        t.launch()
        await t.until("both wait in the sidebar's inbox") { t.element("inbox.row.web/a").exists && t.element("inbox.row.web/b").exists }
        let finder = XCUIApplication(bundleIdentifier: "com.apple.finder")
        var shown: [String] = []
        for press in 1...2 {
            finder.activate()
            _ = await t.holds(within: 5) { t.app.state != .runningForeground }
            XCTAssertNotEqual(t.app.state, .runningForeground, "press \(press): another app is in front")
            finder.typeKey("n", modifierFlags: [.control, .option, .command])
            let front = await t.holds(within: 5) { t.app.state == .runningForeground }
            XCTAssertTrue(front, "press \(press): ⌃⌥⌘N brings sulky forward from Finder")
            guard front else { break }
            let a = t.element("inbox.row.web/a"), b = t.element("inbox.row.web/b")
            let which = await t.holds(within: 5) { a.isSelected || b.isSelected }
            HandTrace.log("hotkey press \(press): a selected \(a.isSelected), b selected \(b.isSelected), header Alpha \(t.header("Alpha").exists)")
            XCTAssertTrue(which, "press \(press): a waiting workspace is selected in the inbox: \(labels(in: t.app, 12))")
            shown.append(a.isSelected ? "Alpha" : "Beta")
        }
        if shown.count == 2 { XCTAssertNotEqual(shown[0], shown[1], "the second press moves to the next waiting item: \(shown)") }
    }

    /// The hotkey turned off does nothing; changed, the new one works and the
    /// old one does not.
    @MainActor
    func testHotkeyCanBeChangedOrTurnedOff() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await twoApprovals(t, ambient: false)
        system(t, ["SULKY_TEST_NOTIFY_FILE": try scratch() + "/notify.jsonl"])
        t.launch()
        await t.until("both wait in the sidebar's inbox") { t.element("inbox.row.web/a").exists }
        let finder = XCUIApplication(bundleIdentifier: "com.apple.finder")

        /// Settings › Keyboard in front (the hotkey brings the main window over it).
        func keyboardTab() -> XCUIElement? {
            t.app.activate()
            return settings(t, "Keyboard")
        }
        /// Presses the hotkey in Finder; whether sulky came forward.
        func works(_ key: String) async -> Bool {
            finder.activate()
            _ = await t.holds(within: 5) { t.app.state != .runningForeground }
            finder.typeKey(key, modifierFlags: [.control, .option, .command])
            let came = await t.holds(within: 3) { t.app.state == .runningForeground }
            HandTrace.log("hotkey ⌃⌥⌘\(key.uppercased()): sulky came forward \(came)")
            return came
        }

        // The default works (the control for everything below).
        let control = await works("n")
        XCTAssertTrue(control, "⌃⌥⌘N brings sulky forward (the default hotkey)")
        guard control else { return }

        // Off.
        guard let window = keyboardTab() else { return XCTFail("Settings › Keyboard opens") }
        let toggle = window.checkBoxes["Global hotkey"].firstMatch
        XCTAssertTrue(toggle.waitForExistence(timeout: 10), "the hotkey's checkbox: \(labels(in: window, 60))")
        XCTAssertTrue(window.buttons["⌃⌥⌘N"].firstMatch.exists, "the shortcut button says ⌃⌥⌘N: \(labels(in: window, 60))")
        toggle.click()
        XCTAssertEqual(toggle.value as? Int, 0, "the checkbox is off: \(String(describing: toggle.value))")
        let offWorks = await works("n")
        XCTAssertFalse(offWorks, "with the hotkey off ⌃⌥⌘N does nothing")

        // On, changed to ⌃⌥⌘M.
        guard let window2 = keyboardTab() else { return XCTFail("Settings › Keyboard opens again") }
        let toggle2 = window2.checkBoxes["Global hotkey"].firstMatch
        toggle2.click()
        XCTAssertEqual(toggle2.value as? Int, 1, "the checkbox is on again")
        window2.buttons["⌃⌥⌘N"].firstMatch.click()
        XCTAssertTrue(window2.buttons["Type the shortcut…"].waitForExistence(timeout: 5), "the shortcut waits for keys: \(labels(in: window2, 40))")
        t.app.typeKey("m", modifierFlags: [.control, .option, .command])
        XCTAssertTrue(window2.buttons["⌃⌥⌘M"].waitForExistence(timeout: 5), "the button shows ⌃⌥⌘M: \(labels(in: window2, 40))")
        let oldWorks = await works("n")
        XCTAssertFalse(oldWorks, "after the change the old ⌃⌥⌘N does nothing")
        let newWorks = await works("m")
        XCTAssertTrue(newWorks, "the new ⌃⌥⌘M brings sulky forward")
    }

    /// Waits for a condition on the daemon.
    @MainActor
    private func waitDaemon(timeout: TimeInterval = 10, _ cond: () async -> Bool) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if await cond() { return true }
            try? await Task.sleep(for: .milliseconds(100))
        }
        return await cond()
    }

    // MARK: Settings › Projects

    /// + opens New Project, whose Add Folder… is the system's open panel
    /// (⇧⌘G and a typed path); the project lands in config.toml; − asks and
    /// removes it again.
    @MainActor
    func testSettingsProjectsAddWithTheOpenPanelAndRemove() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        bundled(t)
        let repo = try await t.daemon.createRepo("shop")
        t.launch()
        guard let window = settings(t, "Projects") else { return XCTFail("Settings › Projects opens") }
        let plus = window.buttons["Add Project…"].firstMatch
        XCTAssertTrue(plus.waitForExistence(timeout: 10), "the + under the list: \(labels(in: window, 40))")
        plus.click()
        let sheet = window.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 5), "New Project opens as a sheet")
        let folder = sheet.buttons["Add Folder…"].firstMatch
        XCTAssertTrue(folder.waitForExistence(timeout: 5), "Add Folder… (the bundled daemon's way): \(labels(in: sheet, 40))")
        folder.click()

        // The open panel: Go to the folder (⇧⌘G), the path, then Add.
        let panel = t.app.dialogs.firstMatch
        let panelUp = panel.waitForExistence(timeout: 10) || t.app.windows.matching(NSPredicate(format: "title == 'Open'")).firstMatch.waitForExistence(timeout: 5)
        XCTAssertTrue(panelUp, "the open panel: windows \(t.app.windows.allElementsBoundByIndex.map(\.title)); \(labels(in: t.app, 30))")
        t.app.typeKey("g", modifierFlags: [.command, .shift])
        let goTo = t.app.sheets.matching(NSPredicate(format: "identifier == 'GoToWindow' OR label CONTAINS 'Go to'")).firstMatch
        _ = goTo.waitForExistence(timeout: 5)
        t.app.typeText(repo)
        t.app.typeKey(.return, modifierFlags: [])
        // Add takes the folder the panel stands in: wait for its title.
        let add = t.app.buttons.matching(NSPredicate(format: "label == 'Add' OR title == 'Add' OR identifier == 'Add'")).firstMatch
        let found = add.waitForExistence(timeout: 10)
        HandTrace.log("open panel: \(labels(in: t.app, 120))")
        XCTAssertTrue(found, "the panel's Add button: \(labels(in: t.app, 120))")
        add.click()
        let row = sheet.staticTexts["shop"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the folder shop is listed in the sheet: \(labels(in: sheet, 40))")
        let name = sheet.descendants(matching: .any).matching(identifier: "newProject.name").firstMatch
        XCTAssertEqual((name.textFields.firstMatch.exists ? name.textFields.firstMatch.value : name.value) as? String, "shop", "the name follows the folder")
        let addProject = t.element("newProject.add")
        XCTAssertTrue(addProject.isEnabled, "Add Project is enabled")
        addProject.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 10), "the sheet closes: \(labels(in: window, 40))")
        let config = { (try? String(contentsOfFile: t.daemon.home + "/config.toml", encoding: .utf8)) ?? "" }
        var added = await t.holds(within: 10) { config().contains("[project.shop]") }
        XCTAssertTrue(added, "[project.shop] is in config.toml:\n\(config())")
        XCTAssertTrue(config().contains("repos/shop"), "its repo path is the folder chosen in the panel:\n\(config())")
        let listed = try await t.api.call(SulkyMethods.projectList, Empty()).contains { $0.id == "shop" }
        XCTAssertTrue(listed, "the daemon lists shop")
        added = listed

        // −: asks, then removes the project (the folder stays).
        let minus = window.buttons["Remove Project…"].firstMatch
        let enabled = await t.holds(within: 10) { minus.exists && minus.isEnabled }
        XCTAssertTrue(enabled, "the − is enabled for the new project: \(labels(in: window, 40))")
        minus.click()
        let confirm = window.sheets.buttons["Remove"].firstMatch
        XCTAssertTrue(confirm.waitForExistence(timeout: 5) || t.app.buttons["Remove"].firstMatch.waitForExistence(timeout: 5), "the alert asks before removing: \(labels(in: window, 40))")
        if confirm.exists { confirm.click() } else { t.app.buttons["Remove"].firstMatch.click() }
        let gone = await t.holds(within: 10) { !config().contains("[project.shop]") }
        XCTAssertTrue(gone, "[project.shop] leaves config.toml:\n\(config())")
        XCTAssertTrue(config().contains("# kept by config.Edit"), "config.toml keeps its comment")
        XCTAssertTrue(FileManager.default.fileExists(atPath: repo), "the folder itself stays")
    }

    // MARK: Settings › Daemon over SSH

    /// With a host the app keeps its own ssh control master (under `sulky
    /// ssh-guard`), adds the socket forward through it and titles say “on
    /// <host>”. The host is this very Mac (ssh to localhost with a key of the
    /// VM user); the app is told another Mac is “here”
    /// (SULKY_TEST_LOCAL_MACHINE_ID, and SULKY_TEST_LOCAL_HOST for the host
    /// name), since a daemon on the same machine is not remote.
    @MainActor
    func testExternalDaemonOverAnSSHTunnel() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let user = NSUserName()
        let host = "\(user)@localhost"
        let defaults = UserDefaults(suiteName: t.suite)
        defaults?.set(host, forKey: "externalSSHHost")
        defaults?.set(t.daemon.socket, forKey: "externalRemoteSocket")
        t.app.launchEnvironment["SULKY_TEST_LOCAL_HOST"] = "elsewhere"
        t.app.launchEnvironment["SULKY_TEST_LOCAL_MACHINE_ID"] = "elsewhere"
        let uid = UInt32(getuid())
        let control = SSHCommand.controlPath(uid: uid, host: host, remote: t.daemon.socket)
        let local = SSHCommand.localSocket(uid: uid, host: host, remote: t.daemon.socket)
        // Quit ends the master; this is the net under a failed test.
        addTeardownBlock { @Sendable in
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/pkill")
            p.arguments = ["-f", control]
            try? p.run()
            p.waitUntilExit()
        }
        try await t.idle("web/a", title: "Alpha")
        t.launch()
        let foot = t.element("foot.daemon")
        XCTAssertTrue(foot.waitForExistence(timeout: 15), "the daemon's line in the sidebar's foot")
        let connected = await t.holds(within: 40) { foot.exists && foot.label.contains("daemon ") && !foot.label.localizedCaseInsensitiveContains("not reachable") }
        XCTAssertTrue(connected, "the app connects through the tunnel: foot '\(foot.label)'")
        XCTAssertTrue(t.treeRow("web/a").waitForExistence(timeout: 10), "the daemon's workspace shows in the tree")
        // The master runs under the guard, forwards nothing of its own, and
        // the forward's local end exists.
        let ps = DaemonFixtureShell.output("/usr/bin/pgrep", ["-fl", "ssh -M"])
        XCTAssertTrue(ps.contains(control) && ps.contains("ClearAllForwardings=yes") && ps.contains(host) && !ps.contains("-L"), "ssh -M -S \(control) … \(host) runs: \(ps)")
        XCTAssertTrue(DaemonFixtureShell.output("/usr/bin/pgrep", ["-fl", "ssh-guard"]).contains(control), "the master runs under sulky ssh-guard")
        var st = stat()
        XCTAssertTrue(lstat(local, &st) == 0 && st.st_mode & S_IFMT == S_IFSOCK, "the forward's local socket \(local) exists")
        // Titles: “on <the daemon's host>”.
        var buffer = [CChar](repeating: 0, count: 256)
        gethostname(&buffer, buffer.count)
        let daemonHost = String(decoding: buffer.prefix { $0 != 0 }.map { UInt8(bitPattern: $0) }, as: UTF8.self).split(separator: ".").first.map(String.init) ?? ""
        let title = t.app.staticTexts["on \(daemonHost)"].firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 15), "the window's title says on \(daemonHost): \(labels(in: t.app.windows["main"], 40))")

        // Settings › Daemon: the host, the remote socket, the status.
        guard let window = settings(t, "Daemon") else { return XCTFail("Settings › Daemon opens") }
        let said = labels(in: window, 80)
        XCTAssertTrue(said.contains("Remote socket"), "the form names the remote socket: \(said)")
        XCTAssertTrue(said.contains("over SSH"), "the checkbox says over SSH: \(said)")
        XCTAssertTrue(said.contains(host), "the host is shown: \(said)")
    }

    // MARK: Terminal.app

    /// Open in Terminal (⌃⌘T): Terminal.app opens a window that attaches to
    /// the workspace's shell terminal in the daemon; what is typed there lands
    /// in that terminal.
    @MainActor
    func testOpenInTerminalAttachesTerminalApp() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        bundled(t)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let terminal = XCUIApplication(bundleIdentifier: "com.apple.Terminal")
        addTeardownBlock { @Sendable in
            // The shell the window attached to ends with the daemon; Terminal
            // goes with its window.
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
            p.arguments = ["-e", "tell application \"Terminal\" to quit"]
            try? p.run()
            p.waitUntilExit()
        }
        t.app.typeKey("t", modifierFlags: [.command, .control])
        let opened = await t.holds(within: 30) { terminal.state != .notRunning && terminal.windows.count > 0 }
        XCTAssertTrue(opened, "Terminal.app shows a window (state \(terminal.state.rawValue), windows \(terminal.windows.count))")
        guard opened else { return }
        // The daemon has the workspace's shell terminal, with Terminal.app on it.
        var info: TerminalInfo?
        try await t.eventually("the shell terminal exists", timeout: 20) {
            info = try await t.api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/a")).first { $0.name == "shell" }
            return info != nil
        }
        guard let id = info?.id else { return }
        terminal.activate()
        let view = terminal.windows.firstMatch.textViews.firstMatch
        let text = await t.holds(within: 20) { view.exists }
        XCTAssertTrue(text, "Terminal's text view: \(labels(in: terminal.windows.firstMatch, 20))")
        // Typed in Terminal, run by the daemon's shell.
        terminal.typeText("printf 'TER%sAPP-%s\\n' M OK\n")
        let reached = try await waitDaemonThrows(timeout: 20) {
            let out = try await t.api.call(SulkyMethods.terminalRead, TerminalID(id: id)).output
            return String(decoding: out, as: UTF8.self).contains("TERM" + "APP-OK")
        }
        let window = terminal.windows.firstMatch
        XCTAssertTrue(reached, "a command typed in Terminal.app runs in the daemon's terminal; Terminal says: \(labels(in: window, 30))")
        // Ends the attach (Terminal's window shows the end instead of
        // prompting at quit).
        _ = try? await t.api.call(SulkyMethods.terminalKill, TerminalID(id: id))
    }

    /// The app's terminal strip (the drawer) shows a terminal's screen, and
    /// after a daemon restart goes on where it ended: what was written before
    /// is on the screen once, what is written after follows below it.
    @MainActor
    func testTerminalStripGoesOnAfterADaemonRestart() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        let term = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: "web/a", name: "shell"))
        let write = { (text: String) async throws in
            _ = try await t.api.call(SulkyMethods.terminalWrite, TerminalWriteParams(id: term.id, data: Data(text.utf8)))
        }
        // The command line has the word split: only the output holds it whole.
        try await write("printf 'BE%sRE-%s\\n' FO ONE\n")
        await t.launchSelecting("web/a")
        let tab = t.element("terminal.tab.shell")
        XCTAssertTrue(tab.waitForExistence(timeout: 10), "the shell's tab in the strip")
        t.clickMenu("View", "Show Terminal")
        let strip = t.element("foot.strip")
        await t.until("the drawer opens") { strip.exists && strip.frame.height > 100 }
        HandTrace.log("strip: accessibility tree: \(labels(in: strip, 80))")
        let before = await t.holds(within: 20) { self.recognizedText(strip.screenshot()).contains("BEFORE-ONE") }
        let first = recognizedText(strip.screenshot())
        let stripBefore = strip.screenshot()
        HandTrace.log("strip before restart: strip frame \(strip.frame), OCR:\n\(first)")
        // Where Vision reads nothing at all (a VM without a GPU may not),
        // the pixels of the strip stand in: new output changes them.
        let reads = !first.isEmpty
        if reads { XCTAssertTrue(before, "the strip shows BEFORE-ONE (OCR):\n\(first)") }

        try await t.daemon.restart()
        await t.until("the strip is back on the terminal", timeout: 40) { tab.exists }
        // The shim kept the terminal; this goes to it through the new daemon.
        try await t.eventually("the daemon lists the terminal again", timeout: 30) {
            try await t.api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/a")).contains { $0.id == term.id && $0.running }
        }
        try await write("printf 'AF%sER-%s\\n' T TWO\n")
        guard reads else {
            _ = await t.holds(within: 3) { false }
            let moved = differ(stripBefore, strip.screenshot(), in: CGRect(origin: .zero, size: strip.frame.size))
            HandTrace.log("strip: Vision reads nothing here; \(moved) of the strip's pixels changed after the restart and a new line")
            XCTAssertGreaterThan(moved, 0.0005, "the strip shows the new output after the restart (pixels changed \(moved); the screen's text could not be read)")
            return
        }
        let after = await t.holds(within: 30) { self.recognizedText(strip.screenshot()).contains("AFTER-TWO") }
        let screen = recognizedText(strip.screenshot())
        HandTrace.log("strip after restart: OCR:\n\(screen)")
        XCTAssertTrue(after, "the strip shows AFTER-TWO after the restart:\n\(screen)")
        let lines = screen.components(separatedBy: "\n")
        let b = lines.filter { $0.contains("BEFORE-ONE") }.count
        let a = lines.filter { $0.contains("AFTER-TWO") }.count
        XCTAssertEqual(b, 1, "BEFORE-ONE once, not replayed (\(b) times):\n\(screen)")
        XCTAssertEqual(a, 1, "AFTER-TWO once (\(a) times):\n\(screen)")
        if let i = lines.firstIndex(where: { $0.contains("BEFORE-ONE") }), let j = lines.firstIndex(where: { $0.contains("AFTER-TWO") }) {
            XCTAssertLessThan(i, j, "the new output follows below the old:\n\(screen)")
        }
    }

    @MainActor
    private func waitDaemonThrows(timeout: TimeInterval, _ cond: () async throws -> Bool) async throws -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if (try? await cond()) == true { return true }
            try await Task.sleep(for: .milliseconds(200))
        }
        return (try? await cond()) == true
    }
}

/// A line per step in /tmp/hand-system-trace.log: what the run did and what the
/// screen showed, since a result bundle only keeps the first failure of a test.
enum HandTrace {
    static func log(_ line: String) {
        let path = "/tmp/hand-system-trace.log"
        let text = "\(Date().formatted(date: .omitted, time: .standard)) \(line)\n"
        if !FileManager.default.fileExists(atPath: path) { FileManager.default.createFile(atPath: path, contents: nil) }
        guard let h = FileHandle(forWritingAtPath: path) else { return }
        defer { try? h.close() }
        _ = try? h.seekToEnd()
        try? h.write(contentsOf: Data(text.utf8))
    }
}

/// Short shell reads for a test's messages.
enum DaemonFixtureShell {
    static func output(_ exe: String, _ args: [String]) -> String {
        (try? DaemonFixture.output(exe, args)) ?? ""
    }
}
