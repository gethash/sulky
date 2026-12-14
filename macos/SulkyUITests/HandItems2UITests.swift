import AppKit
import Foundation
import SulkyKit
import XCTest

/// More items of the hand test (docs/handtest.md) that the real window
/// decides and that need no input the VM drops (no wheel, hover or Esc):
/// the previous transcript dimmed with a spinner until the next has
/// loaded, Rewind before turn 1 (files, reclaimed history, no git), the
/// Restore sheet's “branch deleted”, an edit row's green and red counts,
/// the Timeline's bars, ⌥⌘E, older entries loading at the top and ⌘K in
/// the drawer. What has no accessibility element (colors, bars, the
/// terminal's screen) is read from the pixels of an element's screenshot;
/// the shots of the geometry tests go to /tmp/handitems2 in the VM.
final class HandItems2UITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Finding

    @MainActor
    private func find(_ t: UITestApp, _ format: String, _ args: Any...) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: format, argumentArray: args)).firstMatch
    }

    /// Words inside `scope`, as a label or a selectable Text's value.
    @MainActor
    private func words(_ scope: XCUIElement, _ s: String) -> XCUIElement {
        scope.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ OR value CONTAINS %@", s, s)).firstMatch
    }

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

    @MainActor
    private func history(_ t: UITestApp, _ ref: String) async throws -> SessionContextHistoryResult {
        try await t.api.call(SulkyMethods.sessionContextHistory, Target(workspace: ref))
    }

    @MainActor
    private func worktree(_ t: UITestApp, _ ref: String) async throws -> String {
        let path = try await t.row(ref)?.workspace.repos.first?.path
        return try XCTUnwrap(path, "\(ref)'s repo folder")
    }

    /// `git -C <dir> …` with an identity of its own.
    private func git(_ dir: String, _ args: String...) throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/git")
        p.arguments = ["-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"] + args
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        try p.run()
        p.waitUntilExit()
        guard p.terminationStatus == 0 else { throw FixtureError("git \(args.joined(separator: " ")) failed in \(dir)") }
    }

    /// `web/a` (Alpha) started without a prompt, so its files are saved
    /// before the first one (`before_first`), then two turns: WRITE:a.txt
    /// and WRITE:b.txt (as SessionCardsUITests does).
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
        let session = try await t.row("web/a")?.session
        return (t, try XCTUnwrap(session))
    }

    // MARK: Pixels

    /// A screenshot as RGBA bytes, row 0 on top.
    private struct Raster {
        let width: Int
        let height: Int
        let rgba: [UInt8]

        @MainActor static func of(_ e: XCUIElement) -> Raster? {
            let shot = e.screenshot()
            return make(shot.image)
        }

        static func make(_ image: NSImage) -> Raster? {
            guard let cg = image.cgImage(forProposedRect: nil, context: nil, hints: nil) else { return nil }
            let w = cg.width, h = cg.height
            var buf = [UInt8](repeating: 0, count: w * h * 4)
            let drawn: Bool = buf.withUnsafeMutableBytes { raw in
                guard let ctx = CGContext(data: raw.baseAddress, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                          space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return false }
                ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
                return true
            }
            return drawn ? Raster(width: w, height: h, rgba: buf) : nil
        }

        func pixel(_ x: Int, _ y: Int) -> (r: Int, g: Int, b: Int) {
            let i = (y * width + x) * 4
            return (Int(rgba[i]), Int(rgba[i + 1]), Int(rgba[i + 2]))
        }

        /// Hue in degrees, saturation and value (0...1).
        static func hsv(_ p: (r: Int, g: Int, b: Int)) -> (h: Double, s: Double, v: Double) {
            let r = Double(p.r) / 255, g = Double(p.g) / 255, b = Double(p.b) / 255
            let mx = max(r, g, b), mn = min(r, g, b), d = mx - mn
            guard d > 0 else { return (0, 0, mx) }
            var h: Double
            if mx == r { h = (g - b) / d + (g < b ? 6 : 0) } else if mx == g { h = (b - r) / d + 2 } else { h = (r - g) / d + 4 }
            h *= 60
            return (h, d / mx, mx)
        }

        /// Pixels of a saturated green and of a saturated red.
        func greenAndRed() -> (green: Int, red: Int) {
            var green = 0, red = 0
            for y in 0..<height {
                for x in 0..<width {
                    let c = Self.hsv(pixel(x, y))
                    guard c.s > 0.3, c.v > 0.3 else { continue }
                    if (90...160).contains(c.h) { green += 1 } else if c.h < 20 || c.h > 340 { red += 1 }
                }
            }
            return (green, red)
        }

        /// The most common color: the ground of a mostly empty element.
        func ground() -> (r: Int, g: Int, b: Int) {
            var counts: [Int: Int] = [:]
            for y in stride(from: 0, to: height, by: 2) {
                for x in stride(from: 0, to: width, by: 2) {
                    let p = pixel(x, y)
                    counts[(p.r >> 2) << 16 | (p.g >> 2) << 8 | (p.b >> 2), default: 0] += 1
                }
            }
            let top = counts.max { $0.value < $1.value }?.key ?? 0
            return (((top >> 16) & 0xFF) << 2, ((top >> 8) & 0xFF) << 2, (top & 0xFF) << 2)
        }

        /// How much of the area x0..<x1, y0..<y1 differs from `ground`
        /// by more than `by` in some channel (the ink of text).
        func ink(_ ground: (r: Int, g: Int, b: Int), by: Int = 40, x0: Int = 0, x1: Int? = nil, y0: Int = 0, y1: Int? = nil) -> Int {
            var n = 0
            for y in max(0, y0)..<min(height, y1 ?? height) {
                for x in max(0, x0)..<min(width, x1 ?? width) {
                    let p = pixel(x, y)
                    if abs(p.r - ground.r) > by || abs(p.g - ground.g) > by || abs(p.b - ground.b) > by { n += 1 }
                }
            }
            return n
        }

        /// The summed distance from `ground` (largest channel difference
        /// per pixel): dimmed ink weighs less though it covers the same pixels.
        func mass(_ ground: (r: Int, g: Int, b: Int), x0: Int = 0, x1: Int? = nil) -> Int {
            var n = 0
            for y in 0..<height {
                for x in max(0, x0)..<min(width, x1 ?? width) {
                    let p = pixel(x, y)
                    let d = max(abs(p.r - ground.r), abs(p.g - ground.g), abs(p.b - ground.b))
                    if d > 12 { n += d }
                }
            }
            return n
        }

        /// The widest run of pixels on row `y` between x0 and x1 that
        /// differ from `ground` by at least `by`: (first, last) x.
        func widestRun(y: Int, x0: Int, x1: Int, ground: (r: Int, g: Int, b: Int), by: Int = 4) -> (first: Int, last: Int)? {
            var best: (Int, Int)?
            var start: Int?
            for x in max(0, x0)...min(width - 1, x1) {
                let p = pixel(x, y)
                let differs = abs(p.r - ground.r) >= by || abs(p.g - ground.g) >= by || abs(p.b - ground.b) >= by
                if differs {
                    if start == nil { start = x }
                } else if let s = start {
                    if best == nil || x - 1 - s > best!.1 - best!.0 { best = (s, x - 1) }
                    start = nil
                }
            }
            if let s = start, best == nil || x1 - s > best!.1 - best!.0 { best = (s, min(width - 1, x1)) }
            return best.map { (first: $0.0, last: $0.1) }
        }
    }

    /// Writes an element's screenshot to /tmp/handitems2 (for a look at it
    /// afterwards) and attaches it to the result.
    @MainActor
    private func keepShot(_ e: XCUIElement, _ name: String) {
        let shot = e.screenshot()
        try? FileManager.default.createDirectory(atPath: "/tmp/handitems2", withIntermediateDirectories: true)
        try? shot.pngRepresentation.write(to: URL(fileURLWithPath: "/tmp/handitems2/\(name).png"))
        let a = XCTAttachment(screenshot: shot)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    // MARK: 1. The previous transcript while another loads

    /// The daemon's pid, found by the path of this test's binary.
    @MainActor
    private func daemonPID(_ t: UITestApp) throws -> Int32 {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/pgrep")
        p.arguments = ["-f", t.daemon.bin + "/sulky daemon"]
        let pipe = Pipe()
        p.standardOutput = pipe
        try p.run()
        p.waitUntilExit()
        let out = String(decoding: pipe.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        return try XCTUnwrap(out.split(separator: "\n").compactMap { Int32($0) }.first, "the daemon's pid: \(out)")
    }

    /// Clicking another workspace (hand test, App: window): the previous
    /// transcript stays, with a small spinner beside the title, until the
    /// new one has loaded. The daemon is stopped (SIGSTOP) so the load
    /// cannot finish: the first one's words stay under Beta's title with
    /// the spinner, at about 60 % of their ink (opacity 0.6); continued
    /// (SIGCONT), the spinner goes and Beta's words replace them.
    @MainActor
    func testSwitchKeepsThePreviousTranscriptDimmedWithASpinner() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "alpha words", title: "Alpha")
        try await t.idle("web/b", prompt: "beta words", title: "Beta")
        let pid = try daemonPID(t)
        // Registered after stopAfter's, so it runs first: a stopped daemon
        // would not hear the SIGTERM that ends it.
        addTeardownBlock { @Sendable in kill(pid, SIGCONT) }
        await t.launchSelecting("web/a")
        let alpha = find(t, "label BEGINSWITH %@", "Agent: echo: alpha words")
        let beta = find(t, "label BEGINSWITH %@", "Agent: echo: beta words")
        XCTAssertTrue(alpha.waitForExistence(timeout: 10), "Alpha's answer")
        let scroll = t.element("transcript.scroll")
        let before = Raster.of(scroll)
        keepShot(scroll, "transcript-before-switch")

        kill(pid, SIGSTOP)
        t.treeRow("web/b").click()
        let spinner = find(t, "label == %@", "Loading the transcript")
        let spun = spinner.waitForExistence(timeout: 5)
        let titled = t.treeRow("web/b").isSelected
        let stillAlpha = alpha.exists
        let early = beta.exists
        let during = Raster.of(scroll)
        keepShot(scroll, "stale-transcript")
        kill(pid, SIGCONT)
        XCTAssertTrue(spun, "the spinner beside the title while Beta's transcript loads")
        XCTAssertTrue(titled, "Beta is selected in the tree already")
        XCTAssertTrue(stillAlpha, "Alpha's transcript stays on screen meanwhile")
        XCTAssertFalse(early, "Beta's answer is not there before it loaded")
        if let before, let during {
            let ground = before.ground()
            // The transcript's left part: its words, away from anything a
            // system banner or dialog may cover on the VM's screen.
            func ink(_ r: Raster) -> Int {
                r.mass(ground, x0: 0, x1: r.width * 31 / 100)
            }
            let full = ink(before), dimmed = ink(during)
            let ratio = Double(dimmed) / Double(max(1, full))
            XCTAssertTrue(full > 5000 && ratio > 0.35 && ratio < 0.85, "dimmed: ink weight \(dimmed) of \(full), ratio \(String(format: "%.2f", ratio)), expected near 0.6")
        } else {
            XCTFail("no screenshot of the transcript")
        }

        XCTAssertTrue(beta.waitForExistence(timeout: 15), "Beta's answer once it loaded")
        await t.until("the spinner goes", timeout: 10) { !spinner.exists }
        XCTAssertFalse(alpha.exists, "Alpha's answer is gone")
    }

    // MARK: 2. Rewind before turn 1, with files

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

    @MainActor
    private func rewindRows(_ sheet: XCUIElement) -> [XCUIElement] {
        let actions = ["Cancel", "Conversation Only", "Files Only", "Both", "New Run"]
        return sheet.buttons.allElementsBoundByIndex.filter { !actions.contains($0.label) }
    }

    @MainActor
    private func rewindRow(_ t: UITestApp, _ sheet: XCUIElement, turn n: Int) async -> XCUIElement? {
        _ = await t.holds(within: 10) { self.rewindRows(sheet).contains { $0.label.contains("turn \(n) ·") } }
        return rewindRows(sheet).first { $0.label.contains("turn \(n) ·") }
    }

    /// Files Only before turn 1 (hand test, App: chat): both files of the
    /// two turns are gone from the workspace's folder, a.txt too (it came
    /// with turn 1), the files as they were stay in `a-before-rewind`, the
    /// conversation stays the same session.
    @MainActor
    func testRewindBeforeTurnOneFilesOnly() async throws {
        let (t, before) = try await twoTurns()
        let wt = try await worktree(t, "web/a")
        XCTAssertTrue(FileManager.default.fileExists(atPath: wt + "/a.txt") && FileManager.default.fileExists(atPath: wt + "/b.txt"), "both files before")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: wrote b.txt").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        guard let one = await rewindRow(t, sheet, turn: 1) else {
            return XCTFail("turn 1 is listed: \(rewindRows(sheet).map(\.label))")
        }
        one.click()
        let files = sheet.buttons["Files Only"]
        XCTAssertTrue(files.waitForExistence(timeout: 5), "Files Only")
        await t.until("Files Only is on") { files.isEnabled }
        files.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 20), "the sheet closes")
        try await t.eventually("both files are gone", timeout: 20) {
            !FileManager.default.fileExists(atPath: wt + "/a.txt") && !FileManager.default.fileExists(atPath: wt + "/b.txt")
        }
        let kept = try await t.row("web/a-before-rewind")
        let keptPath = kept?.workspace.repos.first?.path ?? ""
        try await t.eventually("the files as they were in web/a-before-rewind", timeout: 20) {
            try await t.row("web/a-before-rewind") != nil
        }
        let kept2 = try await t.row("web/a-before-rewind")
        let place = kept2?.workspace.repos.first?.path ?? keptPath
        XCTAssertTrue(FileManager.default.fileExists(atPath: place + "/a.txt") && FileManager.default.fileExists(atPath: place + "/b.txt"), "a.txt and b.txt are kept in \(place)")
        let s = try await t.row("web/a")?.session
        XCTAssertEqual(s?.id, before.id, "the conversation stays the same session")
    }

    /// Both before turn 1 (hand test, App: chat): a new run forked from
    /// nothing, and the files back as before the first prompt.
    @MainActor
    func testRewindBeforeTurnOneBoth() async throws {
        let (t, before) = try await twoTurns()
        let wt = try await worktree(t, "web/a")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: wrote b.txt").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        guard let one = await rewindRow(t, sheet, turn: 1) else {
            return XCTFail("turn 1 is listed: \(rewindRows(sheet).map(\.label))")
        }
        one.click()
        let both = sheet.buttons["Both"]
        XCTAssertTrue(both.waitForExistence(timeout: 5), "Both")
        await t.until("Both is on") { both.isEnabled }
        both.click()
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 20), "the sheet closes")
        try await t.eventually("a new run: a new session forked from nothing", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s != nil && s?.id != before.id && s?.forkedFrom == ""
        }
        try await t.eventually("both files are gone", timeout: 20) {
            !FileManager.default.fileExists(atPath: wt + "/a.txt") && !FileManager.default.fileExists(atPath: wt + "/b.txt")
        }
    }

    // MARK: 3. Rewind before turn 1 not offered

    /// A folder without git (hand test, App: chat): the sheet lists turn 2
    /// but not turn 1, says files cannot go back, and Files Only and Both
    /// are off.
    @MainActor
    func testRewindBeforeTurnOneNotWithoutGit() async throws {
        let dir = "/tmp/skk-nogit-" + UUID().uuidString.prefix(8)
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try "- one\n".write(toFile: dir + "/todo.md", atomically: true, encoding: .utf8)
        addTeardownBlock { try? FileManager.default.removeItem(atPath: dir) }
        var o = DaemonFixture.Options()
        o.extraConfig = "[project.n]\nharness = \"fake\"\nbranching = \"pick\"\n[[project.n.repo]]\nname = \"notes\"\npath = \"\(dir)\"\n"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        _ = try await t.api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "n", name: "notes"))
        _ = try await t.api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: "n/notes", prompt: "first turn"))
        try await waitState(t, "n/notes", SessionState.awaitingInput)
        try await t.retitle("n/notes", "Notes")
        try await t.say("n/notes", "second turn", want: "echo: second turn")
        try await t.eventually("two turns", timeout: 15) { try await self.history(t, "n/notes").turns.count == 2 }
        let h = try await history(t, "n/notes")
        XCTAssertFalse(h.beforeFirst, "no snapshot before the first turn without git")
        await t.launchSelecting("n/notes")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: echo: second turn").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        _ = await t.holds(within: 10) { !self.rewindRows(sheet).isEmpty }
        let labels = rewindRows(sheet).map(\.label)
        XCTAssertEqual(labels.count, 1, "only turn 2 is listed: \(labels)")
        XCTAssertFalse(labels.contains { $0.contains("turn 1 ·") }, "turn 1 is not offered: \(labels)")
        XCTAssertTrue(t.element("rewind.shared").waitForExistence(timeout: 5), "the sheet says files cannot go back without git")
        XCTAssertFalse(sheet.buttons["Files Only"].isEnabled, "Files Only is off")
        XCTAssertFalse(sheet.buttons["Both"].isEnabled, "Both is off")
        sheet.buttons["Cancel"].click()
    }

    /// A session sulky ran itself keeps its snapshot from before turn 1
    /// through a handoff and a reclaim: the sheet still lists turn 1. (What
    /// the guide excludes, “a reclaimed history”, is turns that began before
    /// the first snapshot, from a run the agent made outside sulky: the fake
    /// agent cannot make those, so that case stays on the hand test.)
    @MainActor
    func testRewindBeforeTurnOneStaysAfterAReclaim() async throws {
        let (t, _) = try await twoTurns()
        let ho = try await t.api.call(SulkyMethods.sessionHandoff, Target(workspace: "web/a"))
        try await waitState(t, "web/a", SessionState.external)
        _ = try await t.api.call(SulkyMethods.sessionReclaim, Target(workspace: "web/a"))
        try await t.eventually("the session is back with sulky", timeout: 20) {
            let s = try await t.row("web/a")?.session
            return s?.state == SessionState.awaitingInput && s?.driver == "sulky" && s?.id == ho.session.id
        }
        try await t.say("web/a", "after the reclaim", want: "echo: after the reclaim")
        let h = try await history(t, "web/a")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: echo: after the reclaim").waitForExistence(timeout: 10), "the last turn's answer")
        let sheet = await openRewind(t)
        guard sheet.exists else { return }
        _ = await t.holds(within: 10) { !self.rewindRows(sheet).isEmpty }
        let labels = rewindRows(sheet).map(\.label)
        XCTAssertTrue(h.beforeFirst && labels.contains { $0.contains("turn 1 ·") },
                      "turn 1 stays offered after a reclaim of sulky's own run: before_first \(h.beforeFirst), \(h.turns.count) turns; the sheet lists \(labels)")
        sheet.buttons["Cancel"].click()
    }

    // MARK: 4. Restore: a branch deleted at archive

    /// The Restore sheet (hand test, App: chat): for a workspace archived
    /// with its branch deleted, the dry run says “branch deleted: new
    /// sulky/… from main”.
    @MainActor
    func testRestoreSheetNamesADeletedBranch() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:a.txt", title: "Alpha")
        try await t.idle("web/b", title: "Beta")
        _ = try await t.api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
        try await t.eventually("web/a stopped") { try await t.row("web/a")?.session?.isActive != true }
        let archivedRow = try await t.row("web/a")
        let id = try XCTUnwrap(archivedRow).workspace.id
        _ = try await t.api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: "web/a", force: true, deleteBranch: true))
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
        let line = words(sheet, "branch deleted: new")
        let shown = { sheet.descendants(matching: .any).allElementsBoundByIndex.prefix(80).map(\.label).filter { !$0.isEmpty }.joined(separator: " | ") }
        let found = await t.holds(within: 10) { line.exists }
        XCTAssertTrue(found, "“branch deleted: new …”; the sheet shows: \(shown())")
        guard found else { return }
        let text = line.label.isEmpty ? value(line) : line.label
        XCTAssertTrue(text.contains("sulky/") && text.contains("from main"), "the line names the new branch and its base: \(text)")
        t.escape()
    }

    // MARK: 5. An edit row's colors

    /// The transcript's edit rows after `WRITE:notes.txt` (a line added)
    /// and `REPLACE:seed.txt` (one added, one removed). The row of the
    /// replace shows green and red; the row of the write green only.
    @MainActor
    private func editRows(appearance: String?) async throws {
        let t = try await UITestApp(appearance: appearance)
        t.stopAfter(self)
        try git(t.daemon.repo, "checkout", "-q", "main")
        try "one\ntwo\nthree\n".write(toFile: t.daemon.repo + "/seed.txt", atomically: true, encoding: .utf8)
        try git(t.daemon.repo, "add", "seed.txt")
        try git(t.daemon.repo, "commit", "-qm", "seed")
        try await t.idle("web/a", prompt: "WRITE:notes.txt", title: "Alpha")
        try await t.say("web/a", "REPLACE:seed.txt", want: "replaced seed.txt")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: replaced seed.txt").waitForExistence(timeout: 10), "the last turn's answer")
        t.clickMenu("View", "Expand All Tool Output")
        let scroll = t.element("transcript.scroll")
        let replace = scroll.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Edit seed.txt'")).firstMatch
        let write = scroll.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Edit notes.txt'")).firstMatch
        XCTAssertTrue(replace.waitForExistence(timeout: 10), "the replace's edit row")
        XCTAssertTrue(write.waitForExistence(timeout: 10), "the write's edit row")
        await t.until("the rows name their lines once the turns ended", timeout: 15) {
            replace.label.contains("removed") && write.label.contains("removed")
        }
        let mode = appearance ?? "default"
        keepShot(replace, "edit-row-replace-\(mode)")
        keepShot(write, "edit-row-write-\(mode)")
        guard let r = Raster.of(replace), let w = Raster.of(write) else { return XCTFail("no screenshot of the edit rows") }
        let rc = r.greenAndRed(), wc = w.greenAndRed()
        XCTAssertTrue(rc.green >= 3 && rc.red >= 3, "“+1 −1” has green and red pixels (\(mode)): green \(rc.green), red \(rc.red); label “\(replace.label)”")
        XCTAssertTrue(wc.green >= 3 && wc.red == 0, "“+1” has green and no red pixels (\(mode)): green \(wc.green), red \(wc.red); label “\(write.label)”")
    }

    /// An edit row's `+n −m` is green and red (hand test, App: chat), in
    /// the Mac's own look and in both explicit ones.
    @MainActor
    func testEditRowCountsAreGreenAndRed() async throws { try await editRows(appearance: nil) }

    @MainActor
    func testEditRowCountsAreGreenAndRedInLight() async throws { try await editRows(appearance: "light") }

    @MainActor
    func testEditRowCountsAreGreenAndRedInDark() async throws { try await editRows(appearance: "dark") }

    // MARK: 6. Timeline bars

    /// List | Timeline (hand test, App: subagents): the bars run from
    /// start to end on the axis. `DELAY SUBAGENT HANG` starts a
    /// subagent 1.5 s into the turn that the test cancels 2.5 s later, so
    /// the agent's bar runs from 0:00 to the turn's end and the subagent's
    /// from 40 % of it to the end. The bars' places are read from the
    /// popover's screenshot (the chart is drawn, not an element) and
    /// compared with the times the daemon recorded, with the timeline's
    /// own measures: label column 250 pt, 16 pt before 0:00, 18 pt after
    /// the end.
    @MainActor
    func testTimelineBarsRunFromStartToEnd() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "DELAY SUBAGENT HANG"))
        var sub: Subagent?
        try await t.eventually("Survey files runs", timeout: 20) {
            sub = try await t.api.call(SulkyMethods.sessionSubagents, Target(workspace: "web/a")).subagents.first { $0.task == "Survey files" && $0.startedAt > 0 }
            return sub != nil
        }
        let started = try XCTUnwrap(sub).startedAt
        try await t.eventually("it has run for 2.5 s", timeout: 15) { Int(Date().timeIntervalSince1970 * 1000) - started >= 2500 }
        _ = try await t.api.call(SulkyMethods.sessionCancelSubagent, SessionCancelSubagentParams(workspace: "web/a", subagent: try XCTUnwrap(sub).id))
        try await waitState(t, "web/a", SessionState.awaitingInput)
        let ended = try await t.api.call(SulkyMethods.sessionSubagents, Target(workspace: "web/a")).subagents.first { $0.id == sub?.id }
        let sidOpt = try await t.row("web/a")?.session?.id
        let sid = try XCTUnwrap(sidOpt)
        let tr = try await t.api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: sid, limit: 500))
        let prompt = try XCTUnwrap(tr.entries.last { $0.kind == "prompt" && $0.subagent.isEmpty }, "the last prompt")
        let end = try XCTUnwrap(tr.entries.first { $0.kind == "turn_end" && $0.subagent.isEmpty && $0.seq > prompt.seq }, "its turn end")
        let duration = max(1, Double(end.ts - prompt.ts) / 1000)
        let subFrom = min(duration, max(0, Double(started - prompt.ts) / 1000))
        let subTo = min(duration, max(subFrom, Double((ended?.endedAt ?? end.ts) - prompt.ts) / 1000))

        await t.launchSelecting("web/a")
        let chip = t.element("header.subagents")
        XCTAssertTrue(chip.waitForExistence(timeout: 15), "the Subagents chip")
        chip.click()
        let popover = t.app.popovers.firstMatch
        XCTAssertTrue(popover.waitForExistence(timeout: 5), "the Subagents popover")
        let timeline = t.element("subagents.view.timeline")
        XCTAssertTrue(timeline.waitForExistence(timeout: 5), "the capsule's Timeline")
        timeline.click()
        await t.until("Timeline is chosen") { timeline.isSelected }
        let subRow = popover.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Survey files, ")).firstMatch
        let agentRow = popover.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Agent, ")).firstMatch
        XCTAssertTrue(subRow.waitForExistence(timeout: 5), "the subagent's row")
        XCTAssertTrue(agentRow.waitForExistence(timeout: 5), "the agent's row")
        keepShot(popover, "timeline-popover")
        guard let raster = Raster.of(popover) else { return XCTFail("no screenshot of the popover") }

        // Points to pixels, and the plot's frame from the row's.
        let scale = Double(raster.width) / popover.frame.width
        let labelW = 250.0, lead = 16.0, trail = 18.0
        let rowFrame = agentRow.frame
        let plotLeft = rowFrame.minX + labelW + lead
        let plotW = rowFrame.width - labelW - lead - trail
        func expected(_ t: Double) -> Double { plotLeft + t / duration * plotW }
        func measured(_ row: XCUIElement) -> (left: Double, right: Double)? {
            let y = Int(((row.frame.midY - 2) - popover.frame.minY) * scale)
            let canvas = Int((rowFrame.minX + labelW - popover.frame.minX) * scale)
            let x1 = Int((rowFrame.maxX - popover.frame.minX) * scale)
            // The row's own ground, from beyond the plot's end.
            let ground = raster.pixel(x1 - Int(6 * scale), y)
            guard let run = raster.widestRun(y: y, x0: canvas + Int(2 * scale), x1: x1, ground: ground) else { return nil }
            return (popover.frame.minX + Double(run.first) / scale, popover.frame.minX + Double(run.last + 1) / scale)
        }
        guard let agent = measured(agentRow), let subagent = measured(subRow) else {
            return XCTFail("no bar found: popover \(popover.frame), agent row \(agentRow.frame), subagent row \(subRow.frame)")
        }
        let want: [(String, Double, Double)] = [
            ("agent from", agent.left, expected(0)), ("agent to", agent.right, expected(duration)),
            ("subagent from", subagent.left, expected(subFrom)), ("subagent to", subagent.right, expected(subTo)),
        ]
        let off = want.filter { abs($0.1 - $0.2) > 4 }
        let report = want.map { "\($0.0) \(String(format: "%.1f", $0.1)) (want \(String(format: "%.1f", $0.2)))" }.joined(separator: "; ")
        XCTAssertTrue(off.isEmpty, "bars off the axis by more than 4 pt: \(off.map(\.0)); \(report); turn \(String(format: "%.2f", duration)) s, subagent \(String(format: "%.2f", subFrom))–\(String(format: "%.2f", subTo)) s, plot \(String(format: "%.0f", plotLeft))+\(String(format: "%.0f", plotW))")
    }

    // MARK: 7. ⌥⌘E

    /// The composer opens its draft file with the system's default app for
    /// Markdown (on the VM: Xcode). Changing that default raises a system
    /// dialog that stays on the screen, so it is left alone; the app the
    /// file opens in is ended after the test when this test started it.
    private func endEditorAfterTest() {
        let probe = URL(fileURLWithPath: "/tmp/handitems2-probe.md")
        guard let app = NSWorkspace.shared.urlForApplication(toOpen: probe), let id = Bundle(url: app)?.bundleIdentifier else { return }
        let wasRunning = !NSRunningApplication.runningApplications(withBundleIdentifier: id).isEmpty
        addTeardownBlock { @Sendable in
            guard !wasRunning else { return }
            for r in NSRunningApplication.runningApplications(withBundleIdentifier: id) { r.terminate() }
        }
    }

    /// ⌥⌘E (hand test, App: chat, composer): the draft goes to a file in
    /// the editor (the field reads “editing in …”, with Stop Waiting) and
    /// comes back when the file is saved: the test saves it as an editor
    /// would, with a marker. The app opens the file with the default app
    /// for Markdown (no $EDITOR), whatever it is.
    @MainActor
    func testExternalEditorRoundTrip() async throws {
        endEditorAfterTest()
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        await t.launchSelecting("web/a")
        let text = composerText(t)
        XCTAssertTrue(text.waitForExistence(timeout: 10), "the composer")
        text.click()
        text.typeText("first draft")
        let typed = await t.holds(within: 5) { self.value(text).contains("first draft") }
        XCTAssertTrue(typed, "the draft is typed: \(value(text))")
        let tmp = NSTemporaryDirectory()
        t.app.activate()
        t.app.typeKey("e", modifierFlags: [.command, .option])
        let editing = words(t.app, "editing in")
        let shown = await t.holds(within: 10) { editing.exists }
        XCTAssertTrue(shown, "⌥⌘E: the composer says it is editing in an editor")
        let files = (try? FileManager.default.contentsOfDirectory(atPath: tmp))?.filter { $0.hasPrefix("sulky-web-a-") && $0.hasSuffix(".md") } ?? []
        XCTAssertEqual(files.count, 1, "the draft's file in \(tmp): \(files)")
        guard let name = files.first else { return }
        let url = URL(fileURLWithPath: tmp).appending(path: name)
        XCTAssertEqual(((try? String(contentsOf: url, encoding: .utf8)) ?? "").trimmingCharacters(in: .whitespacesAndNewlines), "first draft", "the file holds the draft")
        // The editor saves.
        try "from the editor\n".write(to: url, atomically: true, encoding: .utf8)
        let back = await t.holds(within: 10) { self.value(self.composerText(t)).contains("from the editor") }
        XCTAssertTrue(back, "the saved text is the draft again: \(value(composerText(t)))")
        await t.until("the composer no longer waits for the editor") { !editing.exists }
        XCTAssertFalse(FileManager.default.fileExists(atPath: url.path), "the file is removed")
    }

    // MARK: 8. Older entries at the top

    /// Entries loaded at the top (hand test, App: chat): a turn of 600
    /// entries opens at its newest 500 (“line 52” is the first message of
    /// that page). The wheel (+400 moves the transcript 400 pt, as the
    /// person's own scroll; ⌘↑ pins the view to the top edge, the new top
    /// after a load) scrolls up, in 100 pt steps near the top, until the
    /// load row shows; the older page loads above and the view stays: the
    /// lowest line number in view is about the one before (not 1, the new
    /// top, 50 lines away).
    @MainActor
    func testOlderEntriesLoadAtTheTopWithoutAJump() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "LONG:300", title: "Alpha")
        let sidOpt = try await t.row("web/a")?.session?.id
        let sid = try XCTUnwrap(sidOpt)
        let page = try await t.api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: sid, limit: 500))
        XCTAssertTrue(page.more, "the newest 500 entries are not all of them")
        let firstLine = try XCTUnwrap(page.entries.first { $0.kind == "message" }.flatMap { Int($0.text.replacingOccurrences(of: "line ", with: "")) }, "a message “line n” in the first page")
        await t.launchSelecting("web/a")
        XCTAssertTrue(find(t, "label BEGINSWITH %@", "Agent: long 300").waitForExistence(timeout: 10), "the turn's answer at the end")
        t.clickMenu("View", "Expand All Tool Output")
        let scroll = t.element("transcript.scroll")
        let promptRow = scroll.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "You: LONG:300")).firstMatch
        // The line numbers of the messages in view.
        let lines = { () -> [Int] in
            let box = scroll.frame
            return scroll.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Agent: line ")).allElementsBoundByIndex
                .filter { $0.frame.intersects(box) }
                .compactMap { Int($0.label.dropFirst("Agent: line ".count).prefix { $0.isNumber }) }
        }
        let lowest = { lines().min() }

        // The load row goes as soon as the page is in (so it cannot be the
        // signal): a message older than the page's first one in view says
        // the page loaded. In 400 pt steps until a few lines above the
        // page's first, then in 100 pt steps.
        var coarse = 0
        while (lowest() ?? Int.max) > firstLine + 25, coarse < 200 {
            scroll.scroll(byDeltaX: 0, deltaY: 400)
            coarse += 1
        }
        var fine = 0
        var trail: [Int?] = [lowest()]
        while (trail.last.flatMap { $0 } ?? Int.max) >= firstLine, fine < 60 {
            scroll.scroll(byDeltaX: 0, deltaY: 100)
            fine += 1
            trail.append(lowest())
        }
        keepShot(scroll, "after-the-top-load")
        guard let first = trail.last.flatMap({ $0 }), first < firstLine else {
            return XCTFail("no older line came into view: \(coarse) coarse and \(fine) fine scrolls, lowest lines \(trail)")
        }
        // The first sight of an older line: a view that stays shows the
        // line just before the page's first (a step or two of 100 pt); one
        // that jumped to the new top shows line 1 and the lines after it.
        XCTAssertTrue(firstLine - first <= 8,
                      "the view stays where it was: the first older line in view is \(first), the page starts at line \(firstLine) (a jump to the new top would show line 1); lowest lines per step \(trail.suffix(6)); \(coarse) coarse and \(fine) fine scrolls")
        // It stays there once the page has settled.
        try await Task.sleep(for: .seconds(2))
        let settled = lowest()
        XCTAssertTrue(settled.map { abs($0 - first) <= 8 } ?? false, "and it stays: \(String(describing: settled)) two seconds later")
        // Further up shows what was loaded: the prompt at the very top.
        for _ in 0..<300 where !promptRow.exists { scroll.scroll(byDeltaX: 0, deltaY: 800) }
        XCTAssertTrue(promptRow.exists, "scrolling further up reaches the prompt, which only the older page holds")
    }

    // MARK: 9. The drawer's ⌘K

    /// The terminal's emulator is the app's; the daemon only buffers the
    /// bytes. ⌘K clears the emulator and tells nothing to the process
    /// (TerminalDrawerModel.clear), so the daemon's buffer still holds the
    /// text while the screen is empty: the screen is read from the
    /// strip's pixels (ink below the tab bar), the buffer through
    /// `terminal.read`.
    @MainActor
    func testDrawerCommandKClearsTheScreen() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        let info = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(
            workspace: "web/a", name: "one",
            command: "for i in 1 2 3 4 5 6; do echo MARKERMARKERMARKERMARKERMARKER$i; done; sleep 120"))
        await t.launchSelecting("web/a")
        XCTAssertTrue(t.element("terminal.tab.one").waitForExistence(timeout: 10), "the strip's tab")
        t.clickMenu("View", "Show Terminal")
        let strip = t.element("foot.strip")
        await t.until("the drawer opens", timeout: 15) { strip.exists && strip.frame.height > 100 }
        // The text arrives; the screen is mostly ink-free around it.
        let ink = { () -> Int in
            guard let r = Raster.of(strip) else { return 0 }
            let ground = r.ground()
            // The strip spans the window: the terminal is its middle part.
            // Left of its scroll bar and below the first row (the tab bar is
            // above it, the cursor stands on it after a clear).
            let scale = Double(r.width) / strip.frame.width
            return r.ink(ground, x0: r.width * 24 / 100, x1: r.width * 72 / 100, y0: Int(66 * scale), y1: nil)
        }
        let shown = await t.holds(within: 15) { ink() > 150 }
        let inkBefore = ink()
        keepShot(strip, "drawer-before-clear")
        XCTAssertTrue(shown, "the terminal's text is on screen: ink \(inkBefore) in a strip of \(strip.frame)")
        strip.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7)).click()
        t.app.typeKey("k", modifierFlags: .command)
        let cleared = await t.holds(within: 5) { ink() < max(10, inkBefore / 8) }
        keepShot(strip, "drawer-after-clear")
        XCTAssertTrue(cleared, "⌘K clears the screen: ink \(inkBefore) before, \(ink()) after")
        let read = try await t.api.call(SulkyMethods.terminalRead, TerminalID(id: info.id))
        XCTAssertTrue(String(decoding: read.output, as: UTF8.self).contains("MARKERMARKER"),
                      "the process is not told: the daemon still buffers the output")
        XCTAssertFalse(find(t, "label == %@", "Command palette").exists, "⌘K in the drawer does not open the palette")
    }
}
