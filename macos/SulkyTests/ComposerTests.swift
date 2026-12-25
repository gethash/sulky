import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The composer's rules that need the app: the history, the
/// draft with its tokens, the rewind list, the wording (the pure rules:
/// SulkyCoreTests).
struct ComposerTests {
    @MainActor @Test func longQueueKeepsItsOwnHeight() {
        let prompts = (1...32).map { QueuedPrompt(id: "q\($0)", text: "Draft \($0)") }
        func height(_ count: Int) -> CGFloat {
            NSHostingController(rootView: QueueList(prompts: Array(prompts.prefix(count))))
                .sizeThatFits(in: CGSize(width: 420, height: 600)).height
        }
        let short = height(3)
        let long = height(32)
        #expect(short > 0 && short < long)
        #expect(long == 112)
    }

    @MainActor @Test func activityLineFitsItsOneLineDisplay() {
        let now = Date()
        let activity = ActivityLine.Activity(what: "Running %@", argument: "npm test -- --watch=false",
                                             turnStarted: now, tools: 7, lastOutput: now)
        let host = NSHostingController(rootView: ActivityLine(activity: activity))
        for width in [CGFloat(240), 700] {
            let size = host.sizeThatFits(in: CGSize(width: width, height: 600))
            #expect(size.height == 20)
        }
    }

    @MainActor @Test func activityLayerDrawsTheRunningDots() throws {
        let now = Date()
        var inputs = ActivityHostTests.inputs(now: now)
        inputs.colorScheme = .light
        let (host, window) = ActivityHostTests.host(inputs, width: 420)
        defer { host.stop(); window.close() }
        // Offscreen windows intentionally do not animate. Exercise the
        // real layer with an explicit clock rather than the gallery path.
        for frame in 0...5 { host.draw(at: now.addingTimeInterval(Double(frame) / 30)) }
        host.needsDisplay = false
        let bitmap = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let drawsGreenDots = (0..<bitmap.pixelsHigh).contains { y in
            (0..<(bitmap.pixelsWide / 2)).contains { x in
                guard let color = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { return false }
                return color.greenComponent > color.redComponent + 0.1
                    && color.greenComponent > color.blueComponent + 0.1
            }
        }
        #expect(drawsGreenDots, "The AppKit layer shows the activity line's green dots")
    }

    @Test func testHistoryWalk() {
        let entries = [Entry(seq: 1, kind: "prompt", text: "first"), Entry(seq: 2, kind: "message", text: "ok"),
                       Entry(seq: 3, kind: "prompt", text: "second"), Entry(seq: 5, kind: "prompt", text: "first")]
        let items = PromptHistory.prompts(entries)
        #expect(items == ["first", "second"])
        var h = PromptHistory()
        #expect(h.older(items, current: "draft") == "first")
        #expect(h.older(items, current: "first") == "second")
        #expect(h.older(items, current: "second") == nil, "the oldest stays")
        #expect(h.newer(items) == "first")
        #expect(h.newer(items) == "draft", "past the newest: the draft from before")
        #expect(h.index == nil)
    }

    /// The list is rebuilt from the session on every key press; if the
    /// session changes mid-walk, ↓ must end the walk instead of reading
    /// past the (now shorter) list.
    @Test func testHistoryNewerWhenListShrinks() {
        let long = ["p1", "p2", "p3", "p4", "p5"]
        var h = PromptHistory()
        _ = h.older(long, current: "draft")
        _ = h.older(long, current: "p1")
        _ = h.older(long, current: "p2")
        _ = h.older(long, current: "p3")
        #expect(h.index == 3)
        let short = ["p1", "p2"]
        #expect(h.newer(short) == nil, "a shorter list ends the walk, no crash")
        #expect(h.index == nil, "the walk resets")
    }

    @Test func testComposerDraftAndTokens() {
        let c = ComposerModel(ref: "shop/x", app: nil)
        c.type("look at @tot")
        let file = ComposerToken(kind: .file, label: "@web/src/total.ts", attachment: Attachment(path: "/w/web/src/total.ts"))
        c.insert(file, replacing: NSRange(location: 8, length: 4))
        #expect(c.text == "look at \u{FFFC} " && c.tokens == [file])
        c.type("and @lines")
        let lines = ComposerToken(kind: .lines, label: "@tax.ts:15-24", attachment: Attachment(path: "/w/web/tax.ts", range: AttachmentRange(from: 15, to: 24)))
        c.insert(lines, replacing: NSRange(location: 14, length: 6))
        #expect(c.plainText == "look at @web/src/total.ts and @tax.ts:15-24 ")
        #expect(c.promptAttachments.map(\.path) == ["/w/web/src/total.ts", "/w/web/tax.ts"])
        c.addPaste("a\nb")
        #expect(c.promptText == "look at @web/src/total.ts and @tax.ts:15-24\n\na\nb", "a folded paste goes in full")
        // The same file twice goes once.
        c.insert(file)
        #expect(c.promptAttachments.count == 2)
    }

    @Test func testRewindTurns() {
        let history = [Turn(seq: 10, files: 1), Turn(seq: 20, files: 2), Turn(seq: 30, files: 3)]
        let entries = [Entry(seq: 1, kind: "prompt", text: "one"), Entry(seq: 11, kind: "prompt", text: "two"),
                       Entry(seq: 21, kind: "prompt", text: "three"), Entry(seq: 31, kind: "prompt", text: "four")]
        // Idle, the session's turn_files still counts the last turn: not again.
        let idle = RewindTurn.list(history: history, entries: entries, numbers: [:], running: false, runningFiles: 3)
        #expect(idle.map(\.number) == [3, 2], "nothing before the first turn")
        #expect(idle[0] == RewindTurn(number: 3, prompt: "three", afterTurn: 20, before: 2, files: 3, restores: 3, running: false))
        // A row counts its own turn's files; what Both puts back counts it
        // and every later turn.
        #expect(idle[1].files == 2 && idle[1].restores == 5 && idle[1].afterTurn == 10 && idle[1].prompt == "two")
        let running = RewindTurn.list(history: history, entries: entries, numbers: [:], running: true, runningFiles: 1)
        #expect(running.first == RewindTurn(number: 4, prompt: "four", afterTurn: 30, before: 3, files: 1, restores: 1, running: true))
        #expect(running[1].files == 3 && running[1].restores == 4)
        #expect(RewindSheet.facts(idle[1]) == String(localized: "turn \(2) · \(2) files"))
        #expect(RewindSheet.facts(RewindTurn(number: 6, prompt: "", afterTurn: 1, before: 5, files: 1, restores: 4, running: false)).hasSuffix("1 file"))
    }

    @Test func testMemoryTargets() {
        #expect(MemoryTarget.targets(harness: "claude").map(\.file) == ["CLAUDE.md", "~/.claude/CLAUDE.md"])
        #expect(MemoryTarget.targets(harness: "opencode").first?.file == "AGENTS.md")
        // Antigravity reads AGENTS.md itself, the person's own in ~/.gemini.
        #expect(MemoryTarget.targets(harness: "antigravity").map(\.file) == ["AGENTS.md", "~/.gemini/AGENTS.md"])
        #expect(MemoryTarget.targets(harness: "fake").map(\.file) == ["AGENTS.md"])
        #expect(MemoryTarget.targets(harness: "claude")[0].prompt(note: "Round half to even").hasSuffix("Round half to even"))
    }

    @Test func testHintsFade() {
        #expect(ComposerHints.shown([:]) == ["/", "@", "!", "#", "↑"])
        #expect(ComposerHints.shown(["@": 3, "!": 2]) == ["/", "!", "#", "↑"])
        #expect(String(localized: QueueList.sendTitle(waiting: 0)) == String(localized: "Queue"))
        #expect(String(localized: QueueList.sendTitle(waiting: 2)) == String(localized: "Queue as \(3)"))
    }
    /// A `!` run's chip names the failed tests (TestSummary: SulkyCoreTests).
    @Test func testFailedTestsChip() {
        var run = ShellRun(command: "npm test -- cart")
        run.running = false
        run.exitCode = 1
        run.lines = 84
        run.failures = 2
        #expect(ComposerChips.how(run) == String(localized: "exit \(1) · \(84) lines") + " · " + String(localized: "\(2) failed"))
        run.failures = nil
        #expect(ComposerChips.how(run) == String(localized: "exit \(1) · \(84) lines"))
    }

    /// ⌃R rows: “turn 7 · 14:02” for this session's prompts.
    @Test func testPromptHitTurns() {
        let hits = PromptSearch.order([SearchHit(sessionId: "s1", workspace: "shop/a", seq: 9, ts: 1_700_000_000_000, kind: "prompt", turn: 7, snippet: "round tax")], session: "s1")
        #expect(hits.first?.turn == 7)
        let meta = HistoryList.meta(hits[0])
        #expect(meta.hasPrefix(String(localized: "turn \(7) · \(clockTime(unixSeconds: 1_700_000_000))")))
        var older = hits[0]
        older.turn = 0
        #expect(HistoryList.meta(older) == clockTime(unixSeconds: 1_700_000_000))
    }

    /// A markdown plan's title and lines (PlanList).
    @Test func testMarkdownPlanOutline() {
        let o = PlanList.outline("\n# Round tax per order\n\n1. Move it.\n2. Test it.\n\n")
        #expect(o.title == "Round tax per order" && o.rest == ["1. Move it.", "2. Test it."])
        let plain = PlanList.outline("Rename tax.ts\nthen run the tests")
        #expect(plain.title == "Rename tax.ts" && plain.rest == ["then run the tests"])
        #expect(PlanList.heading("## Checks") == "Checks" && PlanList.heading("#hashtag") == nil)
        let late = PlanList.outline("Some intro\n# Plan\n- a")
        #expect(late.title == "Plan" && late.rest == ["Some intro", "- a"])
    }
}
