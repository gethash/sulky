import AppKit
import Foundation
import SulkyKit
import XCTest

/// More hand test items (docs/handtest.md) that the VM's input limits had
/// kept from the tests, now reached with the helpers of UITestInput.swift:
/// a tool glyph that moves while its call runs, a wide table's sideways
/// scroll, Copy in a message the tree does not reach, Esc at a rate limit,
/// the Diff window's plain keys on the US layout, Option typing in the
/// drawer on the German layout, and the terminal strip's `x` and ⌘W.
final class InputItems2UITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Finding

    @MainActor
    private func find(_ t: UITestApp, _ format: String, _ args: Any...) -> XCUIElement {
        t.app.descendants(matching: .any).matching(NSPredicate(format: format, argumentArray: args)).firstMatch
    }

    /// The composer's text view (its identifier sits on SwiftUI's wrapper).
    @MainActor
    private func composerText(_ t: UITestApp) -> XCUIElement {
        let field = t.element("composer.field")
        let inner = field.textViews.firstMatch
        return inner.exists ? inner : field
    }

    /// How many pixels of a rectangle (screen points) changed between two
    /// shots of the window; the row's own element is not photographed, as
    /// the transcript draws the running row again and the element is gone
    /// for a moment.
    @MainActor
    private func changesWithin(_ t: UITestApp, _ rect: CGRect, shots: Int, stopAtChange: Bool = true) async -> Int {
        let window = t.app.windows.firstMatch
        func crop() -> NSBitmapImageRep? {
            let frame = window.frame
            guard let rep = NSBitmapImageRep(data: window.screenshot().pngRepresentation), let cg = rep.cgImage, frame.width > 0 else { return nil }
            let k = CGFloat(cg.width) / frame.width
            let r = CGRect(x: (rect.minX - frame.minX) * k, y: (rect.minY - frame.minY) * k, width: rect.width * k, height: rect.height * k)
            return cg.cropping(to: r).map { NSBitmapImageRep(cgImage: $0) }
        }
        func differ(_ a: NSBitmapImageRep, _ b: NSBitmapImageRep) -> Int {
            guard a.pixelsWide == b.pixelsWide, a.pixelsHigh == b.pixelsHigh, a.samplesPerPixel == b.samplesPerPixel,
                  a.bitsPerSample == 8, b.bitsPerSample == 8, let da = a.bitmapData, let db = b.bitmapData else { return -1 }
            var n = 0
            for y in 0..<a.pixelsHigh {
                for x in 0..<a.pixelsWide {
                    for c in 0..<min(a.samplesPerPixel, 3) {
                        let i = y * a.bytesPerRow + x * a.samplesPerPixel + c, j = y * b.bytesPerRow + x * b.samplesPerPixel + c
                        if abs(Int(da[i]) - Int(db[j])) > 24 { n += 1; break }
                    }
                }
            }
            return n
        }
        guard var last = crop() else { return -1 }
        var changed = 0
        for _ in 0..<shots {
            try? await Task.sleep(for: .milliseconds(150))
            guard let next = crop() else { continue }
            changed += max(0, differ(last, next))
            last = next
            if changed > 0, stopAtChange { break }
        }
        return changed
    }

    // MARK: Tool glyph

    /// A running call's glyph moves, a finished one's stands still (hand
    /// test, App: chat: tool icons while a call runs). Codex's MCP call
    /// stays `in_progress` while its permission request waits (PERMIT:
    /// codexmcp); the row's glyph is drawn in a Canvas the tree does not
    /// show, so the row is photographed several times: while the call
    /// runs, two shots differ; once it was allowed and completed, they do
    /// not.
    @MainActor
    func testToolGlyphMovesWhileACallRuns() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "PERMIT:codexmcp:srv.probe"))
        try await t.eventually("web/a asks", timeout: 20) { try await t.row("web/a")?.session?.state == SessionState.needsApproval }
        await t.launchSelecting("web/a")
        let scroll = t.element("transcript.scroll")
        XCTAssertTrue(scroll.waitForExistence(timeout: 10), "the transcript")
        let row = scroll.descendants(matching: .any)
            .matching(NSPredicate(format: "label CONTAINS 'srv: probe' AND NOT (label BEGINSWITH 'Agent:') AND NOT (label BEGINSWITH 'You:')")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the call's row on the spine")
        guard row.exists else { return }

        // The glyph's cell: the row's leading 16 pt.
        let cell = CGRect(x: row.frame.minX, y: row.frame.minY, width: 16, height: row.frame.height)
        let moved = await changesWithin(t, cell, shots: 40)
        let moving = moved > 0
        XCTAssertTrue(moving, "the glyph moves while the call runs (\(moved) pixels in \(cell); \(row.label))")

        // Allowed and done: the row is the same shot after shot.
        let sid = try await t.row("web/a")?.session?.id
        let open = try await t.api.call(SulkyMethods.approvalList, ApprovalListParams()).first { $0.sessionId == sid && $0.decision.isEmpty }
        if let open { _ = try await t.api.call(SulkyMethods.approvalDecide, ApprovalDecideParams(id: open.id, decision: Decision.allowOnce)) }
        else { XCTFail("an open approval") }
        try await t.eventually("web/a finished", timeout: 20) { try await t.row("web/a")?.session?.state == SessionState.awaitingInput }
        // The finished turn folds: View › Expand All Tool Output shows its calls.
        t.clickMenu("View", "Expand All Tool Output")
        let done = find(t, "label CONTAINS 'srv: probe' AND NOT (label BEGINSWITH 'Agent:') AND NOT (label BEGINSWITH 'You:')")
        XCTAssertTrue(done.waitForExistence(timeout: 10), "the finished call's row")
        if done.exists {
            let f = done.frame
            let still = CGRect(x: f.minX, y: f.minY, width: 16, height: f.height)
            let changed = await changesWithin(t, still, shots: 10, stopAtChange: false)
            XCTAssertEqual(changed, 0, "the glyph stands still once the call ended (\(changed) pixels moved in \(still))")
        }
    }

    // MARK: Messages: table and Copy

    /// A wide table scrolls sideways (hand test, App: chat): a wheel with
    /// deltaX over it moves its cells, the transcript does not move.
    @MainActor
    func testWideTableScrollsSideways() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let cells = (1...8).map { "a long cell value \($0)" }
        let table = "| " + (1...8).map { "column \($0) header" }.joined(separator: " | ") + " |\n"
            + "|" + String(repeating: "---|", count: 8) + "\n"
            + "| " + cells.joined(separator: " | ") + " |"
        try await t.idle("web/a", prompt: "wide table\n\n" + table + "\n\nSources:\n- [Example](https://example.com)", title: "Alpha")
        await t.launchSelecting("web/a")
        let inTranscript = { (c: String) in
            t.element("transcript.scroll").descendants(matching: .any).matching(NSPredicate(format: "label == %@ OR value == %@", c, c)).firstMatch
        }
        let first = inTranscript(cells[0])
        XCTAssertTrue(first.waitForExistence(timeout: 10), "a table cell as its own text")
        guard first.exists else { return }
        let message = find(t, "label BEGINSWITH %@", "Agent: echo: wide table")
        XCTAssertTrue(message.waitForExistence(timeout: 5), "the message")
        let cellsFound = cells.map(inTranscript)
        let last = cellsFound[7]
        XCTAssertTrue(last.exists, "the last column's cell")
        let window = t.app.windows.firstMatch.frame
        let wide = last.exists && last.frame.maxX > message.frame.maxX
        XCTAssertTrue(wide, "the table is wider than its message: last cell ends at \(last.frame.maxX), message at \(message.frame.maxX), window \(window)")
        // The wheel goes over the message (a cell has no hit point under
        // the table's fade), then over the transcript's middle.
        let before = await t.stable { first.frame.minX }
        var after = before
        var tried = ""
        var over = message
        scrolling: for target in [message, t.element("transcript.scroll")] {
            over = target
            for delta in [CGFloat(-300), 300] {
                tried += " \(Int(delta)) over \(target.frame);"
                if await t.wheel(target, byDeltaX: delta, attempts: 2, within: 2, until: { after = first.frame.minX; return abs(after - before) > 20 }) { break scrolling }
            }
        }
        XCTAssertTrue(abs(after - before) > 20, "the table scrolled sideways (wheel\(tried) message \(message.frame), cells \(cellsFound.map { Int($0.frame.minX) })): first cell at \(before) → \(after)")
        // And back.
        // The table first stands still where the wheel took it, so that
        // “moved back” is measured from there, not from a frame in flight.
        let moved = await t.stable { first.frame.minX }
        let back = await t.wheel(over, byDeltaX: moved < before ? 600 : -600) { abs(first.frame.minX - moved) > 20 }
        XCTAssertTrue(back, "a wheel the other way moves it back: \(first.frame.minX) (was \(moved))")
    }

    /// Copy in a message without sources (hand test, App: chat): its code
    /// block is not a child in the tree (the message is one element), so
    /// the pointer goes over the block and the row is photographed: Copy
    /// goes from dim to ink under it, and back once the pointer left.
    @MainActor
    func testCopyInAMessageWithoutSources() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        let code = (1...5).map { "let value\($0) = \($0)" }.joined(separator: "\n")
        try await t.idle("web/a", prompt: "code only\n\n```swift\n\(code)\n```", title: "Alpha")
        await t.launchSelecting("web/a")
        let row = find(t, "label BEGINSWITH %@", "Agent: echo: code only")
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the echoed message")
        guard row.exists else { return }
        XCTAssertFalse(t.element("transcript.sources").exists, "no Sources row")
        XCTAssertFalse(t.element("transcript.code.copy").exists, "Copy is out of the tree's reach here")
        let away = t.element("header.agent")
        away.hover()
        let rest = await t.settled(row)
        // The block fills the lower part of the row.
        row.coordinate(withNormalizedOffset: CGVector(dx: 0.25, dy: 0.8)).hover()
        var changed = 0
        _ = await t.holds(within: 3) { changed = UITestApp.pixelsChanged(rest, row.screenshot()); return changed > 0 }
        XCTAssertGreaterThan(changed, 20, "Copy changes under the pointer over the block (\(changed) pixels, row \(row.frame))")
        away.hover()
        let back = await t.holds(within: 3) { UITestApp.pixelsChanged(rest, row.screenshot()) == 0 }
        XCTAssertTrue(back, "the row is as at rest once the pointer left")
    }

    // MARK: Composer

    /// Esc at a rate limit (hand test, App: chat, composer): the text typed
    /// for the reset goes with one Esc, and nothing was held or sent.
    @MainActor
    func testEscDiscardsTextTypedAtARateLimit() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "RATELIMIT:600"))
        try await t.eventually("web/a is rate limited", timeout: 20) {
            try await t.row("web/a")?.session?.state == SessionState.rateLimited
        }
        await t.launchSelecting("web/a")
        let field = composerText(t)
        XCTAssertTrue(field.waitForExistence(timeout: 10), "the composer")
        field.click()
        field.typeText("never mind")
        await t.until("the text is in the field") { ((field.value as? String) ?? "").contains("never mind") }
        let send = t.element("composer.send")
        XCTAssertTrue(send.waitForExistence(timeout: 5), "the send button")
        XCTAssertTrue(send.label.hasPrefix("Hold for"), "it would hold for the reset: \(send.label)")
        // One Esc, alone (a second within 0.5 s opens Rewind).
        field.typeKey(.escape, modifierFlags: [])
        let gone = await t.holds(within: 5) { !((field.value as? String) ?? "").contains("never mind") }
        XCTAssertTrue(gone, "Esc discards the typed text: \(String(describing: field.value))")
        let s = try await t.row("web/a")?.session
        XCTAssertEqual(s?.promptsQueued.isEmpty, true, "nothing was held: \(String(describing: s?.promptsQueued))")
        XCTAssertEqual(s?.state, SessionState.rateLimited, "still rate limited")
        XCTAssertFalse(t.app.sheets.firstMatch.exists, "one Esc does not open Rewind")
    }

    // MARK: Diff window

    /// A plain key typed straight after the last one: another file or scope
    /// replaces the patch's views, and the new ones must have the keys too.
    @MainActor
    private func press(_ t: UITestApp, _ key: String, _ what: String, until check: () -> Bool) async {
        t.app.typeKey(key, modifierFlags: [])
        await t.until("\(what) straight after the last key", check)
    }

    /// After a click on a patch line, plain keys reach the patch (hand
    /// test, App: files sidebar and Diff window): `]` and `[` step
    /// through the files, 1–4 pick the scope, Esc drops a comment's
    /// draft and typing writes into it, ⌥↩ puts it in the tray, ⌘↩ sends
    /// it. On the US layout, where `]` and `[` are those keys.
    @MainActor
    func testPlainKeysAfterAClickOnAPatchLine() async throws {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        let t = try await UITestApp(o)
        t.stopAfter(self)
        try await t.idle("web/a", prompt: "WRITE:one.txt", title: "Alpha")
        try await t.say("web/a", "WRITE:two.txt", want: "wrote two.txt")
        await t.launchSelecting("web/a")
        let window = t.app.windows.matching(NSPredicate(format: "title ENDSWITH %@", "· Diff")).firstMatch
        let file = { (path: String) in window.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", path)).firstMatch }
        let on = { (s: XCUIElement) in s.isSelected || (s.value as? Int) == 1 || (s.value as? NSNumber)?.intValue == 1 }
        t.app.typeKey("d", modifierFlags: .command)
        XCTAssertTrue(window.waitForExistence(timeout: 10), "⌘D opens the Diff window")
        t.app.typeKey("2", modifierFlags: [.command, .control])
        let one = file("one.txt"), two = file("two.txt")
        XCTAssertTrue(one.waitForExistence(timeout: 10), "one.txt in All turns")
        one.click()
        await t.until("one.txt selected") { one.isSelected }
        let line = window.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "written 1")).firstMatch
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the patch's line")
        line.click()
        await t.until("the line selected") { line.isSelected }

        try await t.withUSLayout(self) {
            await press(t, "]", "] selects two.txt", until: { two.isSelected && !one.isSelected })
            await press(t, "[", "[ selects one.txt", until: { one.isSelected && !two.isSelected })
            let scopes = ["1": "Last turn", "2": "All turns", "3": "Branch", "4": "Uncommitted"]
            for key in ["4", "3", "2"] {
                let segment = window.radioButtons[scopes[key]!].firstMatch
                await press(t, key, "\(key) shows \(scopes[key]!)", until: { on(segment) })
            }

            // ⌥↩ on a selected line: a comment to write; Esc drops it;
            // ⌥↩ again puts the typed one in the tray, ⌘↩ sends the tray.
            XCTAssertTrue(one.waitForExistence(timeout: 5))
            one.click()
            XCTAssertTrue(line.waitForExistence(timeout: 10))
            line.click()
            await t.until("the line selected again") { line.isSelected }
            t.app.typeKey(.return, modifierFlags: .option)
            let draft = window.textViews.firstMatch
            XCTAssertTrue(draft.waitForExistence(timeout: 5), "⌥↩ opens a comment on the line")
            // The card's own button says whether the draft is still open.
            let card = window.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Add Comment")).firstMatch
            XCTAssertTrue(card.exists, "the comment card is open")
            // The text view has the keys as the card opens: Esc and typing
            // reach it without a click.
            t.escape()
            let dropped = card.waitForNonExistence(timeout: 3)
            XCTAssertTrue(dropped, "Esc drops the draft")
            line.click()
            t.app.typeKey(.return, modifierFlags: .option)
            XCTAssertTrue(draft.waitForExistence(timeout: 5))
            t.app.typeText("looks fine here")
            await t.until("the comment's text is in the draft") { ((draft.value as? String) ?? "").contains("looks fine here") }
            t.app.typeKey(.return, modifierFlags: .option)
            XCTAssertTrue(draft.waitForNonExistence(timeout: 5), "⌥↩ adds it to the tray")
            t.app.typeKey(.return, modifierFlags: .command)
            try await t.eventually("the comment reaches the agent", timeout: 20) {
                let tr = try await t.api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(workspace: "web/a"))
                return tr.entries.contains { $0.kind == "prompt" && $0.text.contains("looks fine here") }
            }
        }
    }

    // MARK: Terminals

    /// Waits until the terminal's buffered output (the daemon's) holds
    /// `want`; returns the output as it was last read.
    @MainActor
    private func outputHolds(_ t: UITestApp, _ id: String, _ want: String, timeout: TimeInterval = 10) async throws -> (ok: Bool, seen: String) {
        let deadline = Date().addingTimeInterval(timeout)
        var seen = ""
        while Date() < deadline {
            let r = try await t.api.call(SulkyMethods.terminalRead, TerminalID(id: id))
            seen = String(decoding: r.output, as: UTF8.self)
            if seen.contains(want) { return (true, seen) }
            try await Task.sleep(for: .milliseconds(200))
        }
        return (false, seen)
    }

    /// Option typing in the drawer (hand test, App: subagents): ⌃` on the
    /// US layout opens it, then on the German layout ⌥L, ⌥5 … type @ [ ] |
    /// { } ~ € into a terminal running `cat`, which prints each line back;
    /// the daemon's buffer of the terminal holds them. (The terminal's own
    /// text is not in the accessibility tree.)
    @MainActor
    func testOptionTypingInTheDrawerOnAGermanKeyboard() async throws {
        guard KeyboardLayout.current() == "com.apple.keylayout.German" else {
            throw XCTSkip("the VM's layout is \(KeyboardLayout.current() ?? "unknown"), not German")
        }
        let german = "com.apple.keylayout.German"
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        _ = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: "web/a", name: "typing", command: "cat"))
        await t.launchSelecting("web/a")
        let strip = t.element("foot.strip")
        XCTAssertTrue(t.element("terminal.tab.typing").waitForExistence(timeout: 10), "the strip's tab")
        try await t.withUSLayout(self) {
            t.app.typeKey("`", modifierFlags: .control)
            await t.until("⌃` opens the drawer") { strip.exists && strip.frame.height > 100 }
        }
        // withUSLayout put the German layout back.
        XCTAssertEqual(KeyboardLayout.current(), german, "the German layout is back")
        guard strip.exists, strip.frame.height > 100 else { return }
        strip.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7)).click()
        let list = try await t.api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/a"))
        let id = try XCTUnwrap(list.first { $0.name == "typing" }?.id, "the terminal")

        // Option and a key, as on a German keyboard.
        let keys: [(String, XCUIElement.KeyModifierFlags, String)] = [
            ("l", .option, "@"), ("5", .option, "["), ("6", .option, "]"), ("7", .option, "|"),
            ("8", .option, "{"), ("9", .option, "}"), ("n", .option, "~"), ("e", .option, "€"),
        ]
        for (key, mods, _) in keys { t.app.typeKey(key, modifierFlags: mods) }
        t.app.typeKey(.return, modifierFlags: [])
        let want = keys.map(\.2).joined()
        let typed = try await outputHolds(t, id, want)
        XCTAssertTrue(typed.ok, "⌥ and a key typed \(want) in the terminal: \(typed.seen.debugDescription)")
        // The same characters as text.
        t.app.typeText("a@b[c]d|e{f}g")
        t.app.typeKey(.return, modifierFlags: [])
        let text = try await outputHolds(t, id, "a@b[c]d|e{f}g")
        XCTAssertTrue(text.ok, "typed text with @ [ ] | { } reached the terminal: \(text.seen.debugDescription)")
    }

    /// The terminal strip's `x` and ⌘W (hand test, App: subagents). Three
    /// running terminals; the strip has the keys (⌃⇥ from the composer).
    /// On a running terminal both ask Stop and Close, and the button must
    /// stop it. On an ended one they take its tab out of the strip at once,
    /// with no question.
    @MainActor
    func testTerminalStripXAndCommandWClose() async throws {
        let t = try await UITestApp()
        t.stopAfter(self)
        try await t.idle("web/a", title: "Alpha")
        let names = ["one", "two", "three", "four"]
        for name in names {
            _ = try await t.api.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: "web/a", name: name, command: "sleep 120"))
        }
        await t.launchSelecting("web/a")
        for name in names { XCTAssertTrue(t.element("terminal.tab.\(name)").waitForExistence(timeout: 10), "the tab \(name)") }
        let text = composerText(t)
        XCTAssertTrue(text.waitForExistence(timeout: 10), "the composer")
        // ⌃⇥ gives the strip the keys after a moment; an `x` typed before
        // that went to the composer (UITestInput.focusTerminalStrip).
        let focusStrip = { () async -> Void in
            await t.focusTerminalStrip(from: text)
        }
        let tabs = { t.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH 'terminal.tab.'")).count }
        let list = { try await t.api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/a")) }
        let running = { try await list().filter(\.running).count }
        let dialog = t.app.sheets.firstMatch
        let stop = t.app.sheets.buttons["Stop and Close"].firstMatch

        // `x` and ⌘W on a running terminal: the question, then the button.
        for (stage, press) in [("`x`", { t.app.typeKey("x", modifierFlags: []) }), ("⌘W", { t.app.typeKey("w", modifierFlags: .command) })] {
            await focusStrip()
            let before = try await running()
            press()
            XCTAssertTrue(stop.waitForExistence(timeout: 5), "\(stage) on a running terminal asks Stop and Close")
            guard stop.exists else { continue }
            stop.click()
            XCTAssertTrue(dialog.waitForNonExistence(timeout: 5), "the question goes")
            var after = before
            for _ in 0..<25 where after == before {
                try await Task.sleep(for: .milliseconds(200))
                after = try await running()
            }
            let states = try await list().map { "\($0.name) running \($0.running) exit \(String(describing: $0.exitCode))" }
            XCTAssertEqual(after, before - 1, "\(stage) and Stop and Close stopped a terminal: \(states)")
            // The stopped tab stays in the strip, ended, with the ring on
            // it (as R8ConceptTests has it); `x` takes it out without a
            // question and the ring goes on to a running one.
            await focusStrip()
            let shown = tabs()
            t.app.typeKey("x", modifierFlags: [])
            let out = await t.holds(within: 5) { tabs() == shown - 1 }
            XCTAssertTrue(out, "\(stage): `x` takes the stopped tab out (\(shown) tabs → \(tabs()))")
            XCTAssertFalse(stop.exists, "no question for the stopped tab")
        }

        // Whatever is left running ends by the API; the ended tabs go on
        // `x` and ⌘W at once, with no question.
        for info in try await list() where info.running {
            _ = try await t.api.call(SulkyMethods.terminalKill, TerminalID(id: info.id))
        }
        try await t.eventually("every terminal ended") { try await running() == 0 }
        for (stage, press) in [("`x`", { t.app.typeKey("x", modifierFlags: []) }), ("⌘W", { t.app.typeKey("w", modifierFlags: .command) })] {
            await focusStrip()
            let before = tabs()
            guard before > 0 else { XCTFail("\(stage): no tab left"); continue }
            press()
            let gone = await t.holds(within: 5) { tabs() == before - 1 }
            XCTAssertTrue(gone, "\(stage) on an ended terminal takes its tab out (\(before) tabs → \(tabs()))")
            XCTAssertFalse(stop.exists, "no question for an ended terminal")
        }
        // The window is still there and answers.
        XCTAssertTrue(t.element("composer.field").waitForExistence(timeout: 5), "the window answers")
    }
}
