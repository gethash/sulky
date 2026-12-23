import AppKit
import Foundation
import ImageIO
import SulkyKit
import XCTest

/// Not a check but a camera, like `WindowTourUITests`: it photographs the
/// hand test's "looks right" items on staged data, to be judged by eye. The
/// shots land in /tmp/sulky-handlook/<item>-<nn>-<name>.png (the VM's
/// screen; crops are named `…-crop-…`), with `notes.txt` (what each test
/// measured) and `missing.txt` (what did not open). Run one item or all:
///
///     make vm-uitest SUITE=HandLookUITests
///     make vm-uitest SUITE=HandLookUITests/testActivityLine
///
/// What the window tour already shoots (the lens shots, the Agent filter's
/// menu, the Usage window, the menu bar item's menu on small data) is
/// repeated here only where the item needs more than the tour gives: light
/// and dark, the sidebar icon size, a real-sized diff, a burst of frames,
/// the menu bar itself, a real terminal.
///
/// The only clipping a test can assert is a static text whose frame leaves
/// its row (`testAppearanceAndIconSize`); the rest is looked at.
///
/// The menu bar test changes the Mac's appearance (a global default) and
/// puts it back in a teardown block; Terminal.app is started for the TUI
/// shot and quit again.
final class HandLookUITests: XCTestCase {
    static let dir = "/tmp/sulky-handlook"

    private var item = ""
    private var n = 0
    private var t: UITestApp!

    override func setUp() {
        continueAfterFailure = true
        try? FileManager.default.createDirectory(atPath: Self.dir, withIntermediateDirectories: true)
    }

    // MARK: 0. A dialog left on the screen

    /// A “keep this app for .md files?” dialog (CoreServicesUIAgent) that
    /// another run left on the VM's screen covers the middle of every shot.
    /// Answered with the current app kept, so nothing changes; a separate
    /// test and first in the alphabet, since reaching that process may crash
    /// the runner. `notes.txt` says what was there.
    @MainActor
    func testAAStrayDialog() async throws {
        try await begin("stray")
        let agent = XCUIApplication(bundleIdentifier: "com.apple.coreservices.uiagent")
        log("coreservices.uiagent state \(agent.state.rawValue), windows \(agent.windows.count)")
        let keep = agent.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Keep'")).firstMatch
        if keep.exists {
            log("clicking \(keep.label)")
            keep.click()
        } else {
            log("no Keep button found")
        }
    }

    // MARK: 1. Light, dark and the sidebar icon size

    /// The main window, the sidebar's rows and the composer in light and
    /// dark, at the sidebar icon size Medium and Small (the argument
    /// `-NSTableViewDefaultSizeMode`, per launch, as `SettingsUITests`
    /// does); and a mechanical check: no static text of a sidebar row is
    /// wider than its row.
    @MainActor
    func testAppearanceAndIconSize() async throws {
        try await begin("appearance")
        t = try await staged()
        var clipped: [String] = []
        for (look, size, mode) in [("light", "medium", "2"), ("dark", "medium", "2"), ("light", "small", "1"), ("dark", "small", "1")] {
            relaunch(args(appearance: look, sizeMode: mode))
            await select("web/a")
            try await pause(1.5)
            let tag = "\(look)-\(size)"
            await shot(tag + "-main")
            let w = t.app.windows.firstMatch.frame
            let tree = t.treeRow("web/a").frame
            await crop(tag + "-sidebar", CGRect(x: w.minX, y: w.minY, width: max(tree.maxX - w.minX + 20, 300), height: w.height))
            let composer = t.element("composer.field").frame
            await crop(tag + "-composer", CGRect(x: composer.minX - 40, y: composer.minY - 70, width: composer.width + 80, height: composer.height + 130))
            // web/b waits for an approval: its card and the inbox row too.
            await select("web/b")
            try await pause(1)
            await shot(tag + "-approval")
            clipped += clipping(tag)
            log("\(tag): tree row web/a \(Int(tree.height)) pt high")
        }
        XCTAssertTrue(clipped.isEmpty, "static texts wider than their row:\n" + clipped.joined(separator: "\n"))
    }

    /// Static texts of the sidebar's rows (tree and inbox) whose frame
    /// leaves their row's frame, and any static text that leaves the window.
    @MainActor
    private func clipping(_ tag: String) -> [String] {
        var found: [String] = []
        var checked = 0
        let rows = t.app.descendants(matching: .any)
            .matching(NSPredicate(format: "identifier BEGINSWITH 'tree.row.' OR identifier BEGINSWITH 'inbox.row.' OR identifier BEGINSWITH 'foot.'"))
        for row in rows.allElementsBoundByIndex {
            let r = row.frame
            guard r.width > 0 else { continue }
            for s in row.descendants(matching: .staticText).allElementsBoundByIndex {
                let f = s.frame
                checked += 1
                if f.minX < r.minX - 1 || f.maxX > r.maxX + 1 {
                    found.append("\(tag): '\(s.label)' is \(Int(f.width)) wide at \(Int(f.minX))–\(Int(f.maxX)), its row \(row.identifier) \(Int(r.minX))–\(Int(r.maxX))")
                }
            }
        }
        let window = t.app.windows.firstMatch.frame
        for s in t.app.windows.firstMatch.descendants(matching: .staticText).allElementsBoundByIndex {
            let f = s.frame
            checked += 1
            if f.width > 0, f.minX < window.minX - 1 || f.maxX > window.maxX + 1 {
                found.append("\(tag): '\(s.label)' at \(Int(f.minX))–\(Int(f.maxX)) leaves the window \(Int(window.minX))–\(Int(window.maxX))")
            }
        }
        log("\(tag): \(checked) static texts checked inside \(rows.count) rows, \(found.count) outside their frame")
        return found
    }

    // MARK: 2. The activity line

    /// The agent only thinks (`HANG`: a turn that never answers): the activity line's word
    /// crossfades after 5–12 s and its dots wave; a continuous burst of
    /// small crops of the line, about every 150 ms, over 16 s, written as
    /// `activity-<ms>.png`, then a few full shots.
    @MainActor
    func testActivityLine() async throws {
        try await begin("activity")
        t = try await staged()
        await t.launchSelecting("web/a")
        // THINK does not hold a turn open with HANG (it ends after its
        // thoughts); HANG alone leaves the agent with nothing to do but think.
        let prompt = "HANG"
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: prompt))
        let activity = t.element("transcript.activity")
        guard activity.waitForExistence(timeout: 15) else { await shot("no-activity-line"); return note("transcript.activity") }
        log("activity: prompt \(prompt)")
        try await pause(0.3)
        XCTAssertTrue(activity.label.contains("is working"), "VoiceOver has the activity summary")
        await shot("running")
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = "Running ActivityLine"
        attachment.lifetime = .keepAlways
        add(attachment)
        let f = activity.frame
        print("ActivityLine row height: \(f.height) pt")
        XCTAssertEqual(f.height, 20, accuracy: 1, "The running activity line fits its one-line display")
        let rect = CGRect(x: f.minX - 16, y: f.minY - 14, width: max(f.width, 640) + 32, height: f.height + 28)
        var frames: [(Int, Data)] = []
        let start = Date()
        while Date().timeIntervalSince(start) < 16 {
            let ms = Int(Date().timeIntervalSince(start) * 1000)
            let png = XCUIScreen.main.screenshot().pngRepresentation
            if let c = Self.crop(png, rect) { frames.append((ms, c)) }
            try await Task.sleep(for: .milliseconds(100))
        }
        for (i, (ms, data)) in frames.enumerated() {
            try? data.write(to: URL(fileURLWithPath: String(format: "%@/activity-burst-%03d-%05dms.png", Self.dir, i, ms)))
        }
        log("activity: \(frames.count) frames in 16 s, crop \(rect)")
        await shot("after-burst")
        _ = try await t.api.call(SulkyMethods.sessionCancel, Target(workspace: "web/a"))
    }

    // MARK: 3. The files sidebar: gutter, lens grid, segment bars, Agent filter

    /// The files sidebar in each lens, light and dark, at its width; the
    /// Agent filter's menu open; then the same in German, whose inbox
    /// filter and lens bar are the widest (a pop-up where they do not fit).
    /// The left sidebar's edge is dragged narrower once, to see the pop-up;
    /// `notes.txt` says whether the drag moved it.
    @MainActor
    func testFilesLensesAndSegmentBars() async throws {
        try await begin("lenses")
        t = try await cartFixture()
        for (language, look) in [("en", "dark"), ("en", "light"), ("de", "dark")] {
            relaunch(args(language: language, appearance: look))
            await select("web/a")
            if !t.element("files.sidebar").exists { t.app.typeKey("i", modifierFlags: [.command, .option]) }
            // The lens counts files from the diff fetched after the launch;
            // until it arrives the count reads 0, whatever the worktree holds.
            await waitForChangedFiles()
            try await pause(1.2)
            let tag = "\(language)-\(look)"
            t.app.typeKey("1", modifierFlags: .command)  // Inbox: the left filter bar
            try await pause(1)
            await shot(tag + "-inbox")
            let w = t.app.windows.firstMatch.frame
            let tree = t.treeRow("web/a").frame
            await crop(tag + "-left-sidebar", CGRect(x: w.minX, y: w.minY, width: tree.maxX - w.minX + 20, height: min(w.height, 420)))
            await elementShot(tag + "-lens-bar-search", t.element("files.sidebar"))
            for (key, lens) in [("1", "changes"), ("2", "agent"), ("3", "all")] {
                t.app.typeKey(key, modifierFlags: [.command, .option])
                try await pause(1)
                await shot("\(tag)-lens-\(lens)")
                let files = t.element("files.sidebar").frame
                await crop("\(tag)-lens-\(lens)-sidebar", files)
                await elementShot("\(tag)-lens-\(lens)-sidebar", t.element("files.sidebar"))
                if lens == "agent" {
                    t.app.typeKey("f", modifierFlags: [.command, .option])
                    try await pause(1)
                    await shot("\(tag)-agent-filter-menu")
                    await crop("\(tag)-agent-filter-menu-sidebar", CGRect(x: files.minX - 40, y: files.minY, width: files.width + 160, height: min(files.height, 520)))
                    t.escape()
                    try await pause(0.5)
                }
            }
            t.app.typeKey("f", modifierFlags: [.command, .shift])
            try await pause(1)
            await shot("\(tag)-lens-search")
            await crop("\(tag)-lens-search-sidebar", t.element("files.sidebar").frame)
        }
        // The left sidebar's edge, dragged 60 pt narrower (it may not move
        // under XCUITest in the VM).
        let window = t.app.windows.firstMatch
        let before = t.treeRow("web/a").frame
        let edge = window.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: before.maxX + 10 - window.frame.minX, dy: window.frame.height / 2))
        edge.press(forDuration: 0.3, thenDragTo: edge.withOffset(CGVector(dx: -60, dy: 0)))
        try await pause(1)
        let after = t.treeRow("web/a").frame
        log("left sidebar drag: row \(Int(before.minX))–\(Int(before.maxX)) → \(Int(after.minX))–\(Int(after.maxX))")
        t.app.typeKey("1", modifierFlags: .command)
        try await pause(1)
        await shot("de-dark-left-sidebar-dragged")
        await crop("de-dark-left-sidebar-dragged-crop", CGRect(x: window.frame.minX, y: window.frame.minY, width: after.maxX - window.frame.minX + 20, height: 420))
    }

    /// web/a on a committed baseline of `Sources/Cart/Item00…13.swift`: the
    /// agent writes to Item00 and reads Item01 (so Changes and Agent have
    /// rows), a commit of the worktree gives History something, and edited,
    /// added and removed files stay uncommitted. web/b waits for an approval.
    @MainActor
    private func cartFixture() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        for k in 0..<14 {
            try t.daemon.write("Sources/Cart/Item\(String(format: "%02d", k)).swift", Self.source(k, changed: false), in: t.daemon.repo)
        }
        try t.daemon.write("Sources/Cart/Removed.swift", Self.source(99, changed: false), in: t.daemon.repo)
        try await t.daemon.commit(in: t.daemon.repo, "baseline")
        // One keyword per prompt: the fake agent runs the first that matches,
        // so a prompt naming WRITE, READ and EDIT only ran EDIT (its own notes.md).
        try await t.idle("web/a", prompt: "WRITE:Sources/Cart/Item00.swift", title: "Alpha")
        try await t.say("web/a", "READ:Sources/Cart/Item01.swift", want: "read Sources/Cart/Item01.swift")
        guard let dir = try await t.row("web/a")?.workspace.repos.first?.path else { throw FixtureError("web/a's worktree") }
        for k in 2..<5 {
            try t.daemon.write("Sources/Cart/Item\(String(format: "%02d", k)).swift", Self.source(k, changed: true), in: dir)
        }
        try await t.daemon.commit(in: dir, "Round the cart totals")
        for k in 5..<9 {
            try t.daemon.write("Sources/Cart/Item\(String(format: "%02d", k)).swift", Self.source(k, changed: true), in: dir)
        }
        try FileManager.default.removeItem(atPath: dir + "/Sources/Cart/Removed.swift")
        try t.daemon.write("Sources/Cart/Added.swift", Self.source(77, changed: false), in: dir)
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/b", prompt: "PERMIT"))
        try await t.eventually("web/b asks", timeout: 20) { try await t.row("web/b")?.session?.state == SessionState.needsApproval }
        try await t.retitle("web/b", "Beta")
        return t
    }

    // MARK: 4. The Diff window on a real-sized diff

    /// Fourteen files of 70 lines, committed, then changed in the worktree:
    /// edited words, deleted and inserted lines, a re-indented file, a new
    /// and a removed file, about 450 changed lines. The Diff window on
    /// Uncommitted: unified, split, wrapped, without whitespace, with more
    /// context; the header at each.
    @MainActor
    func testDiffWindowLargeDiff() async throws {
        try await begin("diff")
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        t = try await UITestApp(o, appearance: nil)
        t.stopAfter(self)
        let files = 14
        for k in 0..<files {
            try t.daemon.write("Sources/Cart/Item\(String(format: "%02d", k)).swift", Self.source(k, changed: false), in: t.daemon.repo)
        }
        try t.daemon.write("Sources/Cart/Removed.swift", Self.source(99, changed: false), in: t.daemon.repo)
        try await t.daemon.commit(in: t.daemon.repo, "baseline")
        try await t.idle("web/a", prompt: "WRITE:notes.txt", title: "Alpha")
        guard let dir = try await t.row("web/a")?.workspace.repos.first?.path else { return note("web/a's worktree") }
        for k in 0..<files {
            try t.daemon.write("Sources/Cart/Item\(String(format: "%02d", k)).swift", Self.source(k, changed: true), in: dir)
        }
        try FileManager.default.removeItem(atPath: dir + "/Sources/Cart/Removed.swift")
        try t.daemon.write("Sources/Cart/Added.swift", Self.source(77, changed: false), in: dir)
        log("diff: worktree \(dir)")
        await t.launchSelecting("web/a")
        t.app.typeKey("d", modifierFlags: .command)
        let window = t.app.windows.matching(NSPredicate(format: "title ENDSWITH %@", "· Diff")).firstMatch
        guard window.waitForExistence(timeout: 15) else { return note("the Diff window") }
        t.clickMenu("Window", "Fill")
        try await pause(1.5)
        t.app.typeKey("4", modifierFlags: [.command, .control])
        let first = window.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Item00.swift")).firstMatch
        guard first.waitForExistence(timeout: 15) else { await shot("no-files"); return note("Item00.swift in the Diff window's file list") }
        first.click()
        try await pause(2)
        await shot("unified")
        await crop("unified-header", CGRect(x: window.frame.minX, y: window.frame.minY, width: window.frame.width, height: 150))
        t.app.typeKey("s", modifierFlags: [.command, .option])
        try await pause(1.5)
        await shot("split")
        await crop("split-header", CGRect(x: window.frame.minX, y: window.frame.minY, width: window.frame.width, height: 150))
        // Split with Wrap Lines off (it was on above), then on again.
        t.app.typeKey("l", modifierFlags: [.command, .option])
        try await pause(1.2)
        await shot("split-wrap-off")
        t.app.typeKey("l", modifierFlags: [.command, .option])
        t.app.typeKey("u", modifierFlags: [.command, .option])
        try await pause(1)
        // Item12 is the re-indented file: whitespace shown, then hidden.
        let reindented = window.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Item12.swift")).firstMatch
        if reindented.exists { reindented.click() } else { note("file row Item12.swift") }
        try await pause(1.5)
        await shot("reindented-whitespace-shown")
        t.app.typeKey("w", modifierFlags: [.command, .control])
        try await pause(1.5)
        await shot("reindented-hide-whitespace")
        await crop("hide-whitespace-header", CGRect(x: window.frame.minX, y: window.frame.minY, width: window.frame.width, height: 150))
        t.app.typeKey("w", modifierFlags: [.command, .control])
        first.click()
        t.app.typeKey("x", modifierFlags: [.command, .option])
        try await pause(1.5)
        await shot("more-context")
        // The view menu open, then the last file (added) and the removed one.
        let menu = t.element("diff.viewOptions")
        if menu.waitForExistence(timeout: 3) {
            menu.click()
            try await pause(0.8)
            await shot("view-menu")
            let back = t.app.menuItems["Default Context"].firstMatch
            if back.exists, back.isEnabled { back.click() } else { t.escape() }
        } else { note("diff.viewOptions") }
        t.app.typeKey(.downArrow, modifierFlags: .command)
        try await pause(1)
        await shot("second-file")
        for name in ["Added.swift", "Removed.swift", "Item07.swift"] {
            let row = window.buttons.matching(NSPredicate(format: "label CONTAINS %@", name)).firstMatch
            if row.exists { row.click(); try await pause(1.2); await shot("file-" + name.lowercased().replacingOccurrences(of: ".swift", with: "")) } else { note("file row \(name)") }
        }
        // Light.
        t.app.terminate()
        relaunch(args(appearance: "light"))
        await select("web/a")
        t.app.typeKey("d", modifierFlags: .command)
        if window.waitForExistence(timeout: 15) {
            t.clickMenu("Window", "Fill")
            t.app.typeKey("4", modifierFlags: [.command, .control])
            let again = window.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Item03.swift")).firstMatch
            if again.waitForExistence(timeout: 15) { again.click() }
            try await pause(2)
            await shot("light-unified")
        } else { note("the Diff window in light") }
    }

    /// A file of 70 lines: functions of an invented cart module. `changed`
    /// is the same file after the edit: words changed on every 7th line,
    /// every 11th deleted, three lines inserted after every 13th; file 12
    /// keeps its lines but is indented one level more.
    static func source(_ k: Int, changed: Bool) -> String {
        var out: [String] = []
        for i in 0..<70 {
            var line = "    func compute\(i)(value: Int, rate: Double) -> Int { return Int(Double(value * \(i + 1)) * rate) + base\(k) }"
            if changed {
                if i % 11 == 0, i > 0 { continue }
                if i % 7 == 0 { line = "    func compute\(i)(amount: Int, rate: Double) -> Int { return Int(Double(amount * \(i + 2)) * rate) + base\(k) + offset }" }
                if k == 12 { line = "    " + line }
            }
            out.append(line)
            if changed, i % 13 == 0 {
                out += ["    // inserted \(i).1 for item \(k)", "    func extra\(i)() -> Int { return \(i) + \(k) }", "    // end of \(i)"]
            }
        }
        return "struct Item\(k) {\n" + out.joined(separator: "\n") + "\n}\n"
    }

    // MARK: 5. Usage: the pace charts

    /// Usage (⌘5) with three accounts whose limits move: the fake agent
    /// reports 20, 40 and 60 % one turn after another, so the charts hold
    /// a few samples against the pace line; then one account selected and
    /// the range on Today. Dark and light.
    @MainActor
    func testUsagePaceCharts() async throws {
        try await begin("usage")
        t = try await usageFixture()
        for u in ["0.2", "0.4", "0.6"] {
            try await t.say("web/a", "PLANLIMIT:\(u)", want: "plan \(u)")
            try await pause(2.5)
        }
        for look in ["dark", "light"] {
            relaunch(args(appearance: look))
            await select("web/a")
            t.app.typeKey("5", modifierFlags: .command)
            let usage = t.app.windows["Usage"]
            if !usage.waitForExistence(timeout: 10) { t.clickMenu("Window", "Usage…") }
            guard usage.waitForExistence(timeout: 10) else { note("the Usage window"); continue }
            t.clickMenu("Window", "Fill")
            try await pause(2.5)
            await shot(look + "-usage")
            // The charts as their own pictures: the one with the projection
            // (Claude Models) and the one whose labels meet (Spark).
            for (i, chart) in usage.descendants(matching: .any).matching(identifier: "usage.chart").allElementsBoundByIndex.prefix(8).enumerated() {
                await elementShot("\(look)-usage-chart\(i + 1)", chart)
            }
            let scroll = usage.scrollViews.allElementsBoundByIndex.max { $0.frame.width < $1.frame.width }
            for i in 1...2 {
                scroll?.scroll(byDeltaX: 0, deltaY: -500)
                try await pause(1)
                await shot("\(look)-usage-scrolled\(i)")
            }
            // One account selected (the first, Codex), then Today: the
            // window filtered to it, the grid and the tables on the range.
            let account = usage.descendants(matching: .any).matching(identifier: "usage.account").firstMatch
            if account.exists {
                account.click()
                try await pause(1.5)
                await shot("\(look)-usage-account")
            } else { note("no account row in Usage's sidebar") }
            let today = usage.radioButtons["Today"].firstMatch
            if today.exists {
                today.click()
                try await pause(1)
                scroll?.scroll(byDeltaX: 0, deltaY: -1000)
                try await pause(1)
                await shot("\(look)-usage-today")
                usage.radioButtons["7 days"].firstMatch.click()
            } else { note("no range control in Usage's toolbar") }
            let all = usage.descendants(matching: .any).matching(identifier: "usage.account.all").firstMatch
            if all.exists { all.click() }
            usage.typeKey("w", modifierFlags: .command)
            try await pause(0.8)
        }
    }

    @MainActor
    private func usageFixture() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.harnessAuth = "subscription"
        o.env["SULKY_TEST_LIMITS_INTERVAL"] = "300ms"
        o.extraHarnesses = [
            "codex": ["FAKE_CODEX_LIMITS": "8,2", "FAKE_CODEX_LIMITS_BY_ID": "aaa_spark,Spark,50,20"],
            "antigravity": [:],
        ]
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
        try await t.idle("web/a", prompt: "PLANLIMIT:0.1", title: "Alpha")
        try await t.idle("c/a", title: "Codex work")
        try await t.idle("g/a", title: "Gemini work")
        // A second workspace waits for an approval: the menu bar item counts it.
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/b", prompt: "PERMIT"))
        try await t.eventually("web/b asks", timeout: 20) { try await t.row("web/b")?.session?.state == SessionState.needsApproval }
        try await t.retitle("web/b", "Beta")
        return t
    }

    // MARK: 6. The menu bar item

    /// The item's tile on the real menu bar and its open menu, with the app
    /// in dark and in light (the tile and the menu are the app's own
    /// drawing; the menu bar behind them is the Mac's, here the VM's dark
    /// appearance over its wallpaper). Switching the Mac's own appearance
    /// is not reachable from the runner (`defaults` plus the theme
    /// notification changed nothing on screen); `notes.txt` says what the
    /// Mac was. Shots: the top strip of the screen, a crop of the tile, the
    /// screen with the menu open and a crop of the menu.
    @MainActor
    func testMenuBarItem() async throws {
        try await begin("menubar")
        t = try await usageFixture()
        for u in ["0.3", "0.6"] {
            try await t.say("web/a", "PLANLIMIT:\(u)", want: "plan \(u)")
        }
        let mac = (try? await DaemonFixture.output("/usr/bin/defaults", ["read", "-g", "AppleInterfaceStyle"]))?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        log("the Mac's appearance: \(mac.isEmpty ? "Light" : mac)")
        for look in ["dark", "light"] {
            relaunch(args(appearance: look))
            var statusItem = t.app.statusItems.firstMatch
            if !statusItem.waitForExistence(timeout: 10) { statusItem = t.app.menuBars.statusItems.firstMatch }
            guard statusItem.waitForExistence(timeout: 5) else { note("the menu bar item (status item), \(look)"); continue }
            try await pause(2.5)
            let f = statusItem.frame
            log("\(look): status item frame \(f)")
            let screenWidth = NSScreen.main?.frame.width ?? 1920
            await crop(look + "-strip", CGRect(x: 0, y: 0, width: screenWidth, height: 40))
            await crop(look + "-tile", CGRect(x: f.minX - 60, y: 0, width: f.width + 120, height: 40))
            statusItem.click()
            try await pause(1.5)
            await shot(look + "-menu-open")
            await crop(look + "-menu-open-corner", CGRect(x: max(0, f.maxX - 520), y: 0, width: 560, height: 700))
            // Esc closes the menu; a second click only if it is still there.
            t.escape()
            _ = await t.holds(within: 3) { self.t.app.menus.count == 0 }
            if t.app.menus.count > 0 { statusItem.click(); _ = await t.holds(within: 3) { self.t.app.menus.count == 0 } }
        }
    }

    // MARK: 7. Subagents: List | Timeline

    /// One foreground subagent that runs for the whole turn (`HANG`: the
    /// agent waits on it for 30 s) beside three that ended at once and a
    /// nested one: the Timeline's axis grows, the first bar is long and the
    /// quick ones are ticks. Shots 3 s and 18 s into the turn, List and
    /// Timeline each time, and the window with its strip.
    @MainActor
    func testSubagentsListAndTimeline() async throws {
        try await begin("subagents")
        t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "SUBAGENT:4 HANG NESTED READ:notes.md"))
        try await t.eventually("Survey files runs", timeout: 25) {
            try await self.t.api.call(SulkyMethods.sessionSubagents, Target(workspace: "web/a")).subagents
                .contains { $0.task == "Survey files" }
        }
        await t.launchSelecting("web/a")
        t.clickMenu("Window", "Fill")
        try await pause(1.5)
        await shot("window-with-strip")
        let chip = t.element("header.subagents")
        guard chip.waitForExistence(timeout: 15) else { return note("header.subagents") }
        for phase in ["early", "late"] {
            if phase == "late" { try await pause(14) }
            chip.click()
            guard t.app.popovers.firstMatch.waitForExistence(timeout: 5) else { note("the Subagents popover (\(phase))"); break }
            try await pause(0.8)
            let list = t.element("subagents.view.list"), timeline = t.element("subagents.view.timeline")
            if list.exists, !list.isSelected { list.click(); try await pause(0.5) }
            await shot(phase + "-list")
            if t.app.popovers.firstMatch.exists { await crop(phase + "-list-popover", t.app.popovers.firstMatch.frame.insetBy(dx: -16, dy: -16)) }
            if timeline.exists { timeline.click() } else { note("subagents.view.timeline") }
            try await pause(1.2)
            await shot(phase + "-timeline")
            if t.app.popovers.firstMatch.exists { await crop(phase + "-timeline-popover", t.app.popovers.firstMatch.frame.insetBy(dx: -16, dy: -16)) }
            if list.exists { list.click() }
            // The popover closes with a click on its chip.
            chip.click()
            _ = await t.holds(within: 3) { self.t.app.popovers.count == 0 }
        }
        _ = try? await t.api.call(SulkyMethods.sessionCancel, Target(workspace: "web/a"))
    }

    // MARK: 8. The TUI in a real terminal

    /// A planner (`agent_workspaces = "start"`) and two workspaces its agent
    /// started: `sulky ui` against the test daemon in Terminal.app, opened
    /// as a `.command` file (no Automation permission needed), resized with
    /// an escape sequence. Terminal is quit afterwards.
    @MainActor
    func testTUIInTerminal() async throws {
        try await begin("tui")
        var o = DaemonFixture.Options()
        o.projects[0].extra = "agent_workspaces = \"start\""
        t = try await UITestApp(o)
        t.stopAfter(self)
        let plan = "web/plan"
        try await t.idle(plan, title: "Plan the work")
        for kid in [("kid1", "Kid One"), ("kid2", "Kid Two")] {
            try await t.say(plan, #"MCPCALL:sulky.start_workspace {"name":"\#(kid.0)","prompt":"hello kid"}"#, want: "mcp ok")
            try await t.eventually("web/\(kid.0) started by \(plan)", timeout: 20) {
                let r = try await self.t.row("web/" + kid.0)
                return r?.workspace.spawnedByWorkspace == plan && r?.session?.state == SessionState.awaitingInput
            }
            try await t.retitle("web/" + kid.0, kid.1)
        }
        let pidFile = Self.dir + "/tui.pid"
        let script = Self.dir + "/tui.command"
        try """
        #!/bin/bash
        printf '\\033[8;46;150t'
        echo $$ > \(pidFile)
        export SULKY_HOME=\(t.daemon.home)
        exec \(t.daemon.bin)/sulky ui
        """.write(toFile: script, atomically: true, encoding: .utf8)
        chmod(script, 0o755)
        let terminal = XCUIApplication(bundleIdentifier: "com.apple.Terminal")
        defer {
            if let pid = (try? String(contentsOfFile: pidFile, encoding: .utf8)).flatMap({ Int32($0.trimmingCharacters(in: .whitespacesAndNewlines)) }) {
                kill(pid, SIGTERM)
            }
            if terminal.state != .notRunning { terminal.terminate() }
        }
        do {
            _ = try await DaemonFixture.run("/usr/bin/open", ["-a", "Terminal", script])
        } catch {
            return note("open -a Terminal: \(error)")
        }
        try await pause(5)
        await shot("inbox")
        if terminal.state == .notRunning { note("Terminal.app is not running after open") }
        // Select the planner's row (down arrows in the Projects list), then
        // the second started workspace.
        for key in ["j", "j", "j"] {
            terminal.typeKey(key, modifierFlags: [])
            try await pause(0.4)
        }
        try await pause(1)
        await shot("after-keys")
        terminal.typeKey("2", modifierFlags: [])
        try await pause(1.5)
        await shot("board")
        terminal.typeKey("1", modifierFlags: [])
        try await pause(1)
        terminal.typeKey("q", modifierFlags: [])
    }

    // MARK: Staging

    /// web/a (Alpha) after a turn with a plan, tool output, an edit and a
    /// subagent; web/b waiting for an approval; api/c with a changed file.
    @MainActor
    private func staged() async throws -> UITestApp {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        o.forge = true
        var api = DaemonFixture.Project()
        api.id = "api"
        api.repos = ["api"]
        o.projects.append(api)
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:notes.txt PLAN:3 TOOLOUT:4 EDIT", title: "Alpha")
        try await t.say("web/a", "READ:notes.txt SUBAGENT", want: "subagent")
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "web/b", prompt: "PERMIT"))
        try await t.eventually("web/b asks", timeout: 20) { try await t.row("web/b")?.session?.state == SessionState.needsApproval }
        try await t.retitle("web/b", "Beta")
        try await t.idle("api/c", prompt: "WRITE:main.go", title: "Gamma")
        return t
    }

    /// The launch arguments of a variant (see `UITestApp.init`).
    private func args(language: String = "en", appearance: String? = nil, sizeMode: String? = nil) -> [String] {
        let locale = language == "en" ? "en_US" : "\(language)_\(language.uppercased())"
        var a = ["-AppleLanguages", "(\(language))", "-AppleLocale", locale, "-ApplePersistenceIgnoreState", "YES"]
        switch appearance {
        case "light": a += ["-NSRequiresAquaSystemAppearance", "YES"]
        case "dark": a += ["-AppleInterfaceStyle", "Dark"]
        default: break
        }
        if let sizeMode { a += ["-NSTableViewDefaultSizeMode", sizeMode] }
        return a
    }

    @MainActor
    private func relaunch(_ arguments: [String]) {
        if t.app.state != .notRunning { t.app.terminate() }
        t.app.launchArguments = arguments
        t.launch()
    }

    /// Waits until the files sidebar's foot (“vs main · 6 files”, from the
    /// same diff as the Changes count) names files, so a look is not shot
    /// before the diff arrives; notes it when it never does.
    @MainActor
    private func waitForChangedFiles() async {
        let foot = t.element("foot.files").descendants(matching: .any)
            .matching(NSPredicate(format: "label CONTAINS ' files' OR value CONTAINS ' files'")).firstMatch
        let loaded = await t.holds(within: 20) {
            foot.exists && !(foot.label + " " + ((foot.value as? String) ?? "")).contains(" 0 files")
        }
        if !loaded { note("the Changes count stayed 0 files (foot: \(foot.exists ? foot.label : "none"))") }
    }

    @MainActor
    private func select(_ ref: String) async {
        let row = t.treeRow(ref)
        if row.waitForExistence(timeout: 15) {
            row.click()
            _ = await t.holds(within: 5) { row.isSelected }
        } else {
            note("tree row \(ref)")
        }
    }

    // MARK: Camera

    /// Starts an item: its number resets and its old files go.
    @MainActor
    private func begin(_ name: String) async throws {
        item = name
        n = 0
        for f in (try? FileManager.default.contentsOfDirectory(atPath: Self.dir)) ?? [] where f.hasPrefix(name + "-") {
            try? FileManager.default.removeItem(atPath: Self.dir + "/" + f)
        }
        // The notes of an earlier run of this item go too.
        for file in ["notes.txt", "missing.txt"] {
            let path = Self.dir + "/" + file
            guard let old = try? String(contentsOfFile: path, encoding: .utf8) else { continue }
            let kept = old.split(separator: "\n", omittingEmptySubsequences: true).filter { !$0.hasPrefix(name + ": ") }
            try? (kept.map { $0 + "\n" }.joined()).write(toFile: path, atomically: true, encoding: .utf8)
        }
    }

    @MainActor
    private func pause(_ seconds: Double) async throws {
        try await Task.sleep(for: .milliseconds(Int(seconds * 1000)))
    }

    @MainActor
    private func shot(_ name: String) async {
        n += 1
        let file = String(format: "%@-%02d-%@", item, n, name)
        let png = XCUIScreen.main.screenshot().pngRepresentation
        try? png.write(to: URL(fileURLWithPath: Self.dir + "/" + file + ".png"))
        // The front window alone: a notification banner another run left on
        // the screen is not in it.
        if t != nil, t.app.state != .notRunning, t.app.windows.count > 0 {
            try? t.app.windows.element(boundBy: 0).screenshot().pngRepresentation
                .write(to: URL(fileURLWithPath: Self.dir + "/" + file + "-win.png"))
        }
    }

    /// An element's own picture (no overlays from other apps).
    @MainActor
    private func elementShot(_ name: String, _ e: XCUIElement) async {
        guard e.exists else { return note("element shot \(name): not there") }
        n += 1
        let file = String(format: "%@-%02d-el-%@", item, n, name)
        try? e.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: Self.dir + "/" + file + ".png"))
    }

    /// A part of the screen (in points, top left origin) at the screen's
    /// own resolution.
    @MainActor
    private func crop(_ name: String, _ rect: CGRect) async {
        n += 1
        let file = String(format: "%@-%02d-crop-%@", item, n, name)
        let png = XCUIScreen.main.screenshot().pngRepresentation
        guard let c = Self.crop(png, rect) else { return note("crop \(name) \(rect)") }
        try? c.write(to: URL(fileURLWithPath: Self.dir + "/" + file + ".png"))
    }

    @MainActor
    static func crop(_ png: Data, _ rect: CGRect) -> Data? {
        guard let src = CGImageSourceCreateWithData(png as CFData, nil), let img = CGImageSourceCreateImageAtIndex(src, 0, nil) else { return nil }
        let points = NSScreen.main?.frame.width ?? CGFloat(img.width)
        let scale = CGFloat(img.width) / points
        let r = CGRect(x: rect.minX * scale, y: rect.minY * scale, width: rect.width * scale, height: rect.height * scale)
            .integral.intersection(CGRect(x: 0, y: 0, width: img.width, height: img.height))
        guard !r.isNull, r.width > 1, r.height > 1, let c = img.cropping(to: r) else { return nil }
        return NSBitmapImageRep(cgImage: c).representation(using: .png, properties: [:])
    }

    private func note(_ s: String) { append("missing.txt", item + ": " + s) }
    private func log(_ s: String) { append("notes.txt", item + ": " + s) }

    private func append(_ file: String, _ line: String) {
        let path = Self.dir + "/" + file
        let old = (try? String(contentsOfFile: path, encoding: .utf8)) ?? ""
        try? (old + line + "\n").write(toFile: path, atomically: true, encoding: .utf8)
    }
}
