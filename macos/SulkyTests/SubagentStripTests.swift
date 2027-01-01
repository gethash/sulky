import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The live strip's rules and words (SubagentStrip) and what
/// Quick Look picks from a subagent's entries (SubagentQuickLook).
@MainActor struct SubagentStripTests {
    static let now = 1_000_000_000

    static func sub(_ id: String, _ status: String, started: Int, ended: Int = 0, parent: String = "", task: String = "") -> Subagent {
        Subagent(id: id, task: task.isEmpty ? "task \(id)" : task, status: status, startedAt: started, endedAt: ended, parent: parent)
    }

    static func tile(_ status: String, started: Int, ended: Int = 0, now: StripNow = .none, depth: Int = 1) -> StripTile {
        StripTile(id: "a", task: "Find every caller of lineTax()", status: status, depth: depth, startedAt: started, endedAt: ended, now: now)
    }

    static let prompt = Entry(seq: 1, ts: now - 200_000, kind: "prompt", text: "go")

    /// A subagent that runs or waits shows, with or without a turn (a
    /// background one outlives its turn); one that ended is no tile – it
    /// counts in “+n done” while the turn it ended in runs.
    @Test func visibility() {
        let running = [Self.sub("a", SubagentStatus.running, started: Self.now - 10_000)]
        #expect(StripWords.visible(subagents: running, entries: [Self.prompt], turnRunning: false, nowMs: Self.now))
        let waits = [Self.sub("a", SubagentStatus.waits, started: Self.now - 10_000)]
        #expect(StripWords.visible(subagents: waits, entries: [], turnRunning: false, nowMs: Self.now))
        #expect(!StripWords.visible(subagents: [], entries: [Self.prompt], turnRunning: true, nowMs: Self.now))
        #expect(StripWords.visible(subagents: running, entries: [Self.prompt], turnRunning: true, nowMs: Self.now))
        let doneNow = [Self.sub("a", SubagentStatus.done, started: Self.now - 100_000, ended: Self.now - 50_000)]
        #expect(!StripWords.visible(subagents: doneNow, entries: [Self.prompt], turnRunning: true, nowMs: Self.now))
        #expect(StripWords.tiles(subagents: doneNow, entries: [Self.prompt], turnRunning: true, nowMs: Self.now).moreDone == 1)
        #expect(!StripWords.visible(subagents: doneNow, entries: [Self.prompt], turnRunning: false, nowMs: Self.now))
        // After the turn: the running one alone, no "+n done" for the rest.
        let mixed = running + [Self.sub("d", SubagentStatus.done, started: Self.now - 100_000, ended: Self.now - 50_000)]
        let after = StripWords.tiles(subagents: mixed, entries: [Self.prompt], turnRunning: false, nowMs: Self.now)
        #expect(after.tiles.map(\.id) == ["a"])
        #expect(after.moreDone == 0)
        let doneBefore = [Self.sub("a", SubagentStatus.done, started: Self.now - 900_000, ended: Self.now - 800_000)]
        #expect(!StripWords.visible(subagents: doneBefore, entries: [Self.prompt], turnRunning: true, nowMs: Self.now))
        // No prompt loaded: the turn's start is unknown, only what runs shows.
        #expect(!StripWords.visible(subagents: doneNow, entries: [], turnRunning: true, nowMs: Self.now))
        #expect(StripWords.visible(subagents: running, entries: [], turnRunning: true, nowMs: Self.now))
    }

    /// Ended ones fold into “+n done”; waiting ones first.
    @Test func moreDone() {
        let subs = [Self.sub("r", SubagentStatus.running, started: Self.now - 50_000),
                    Self.sub("w", SubagentStatus.waits, started: Self.now - 40_000),
                    Self.sub("d", SubagentStatus.done, started: Self.now - 90_000, ended: Self.now - 30_000)]
        let made = StripWords.tiles(subagents: subs, entries: [Self.prompt], turnRunning: true, nowMs: Self.now)
        #expect(made.tiles.map(\.id) == ["w", "r"])
        #expect(made.moreDone == 1)
        #expect(StripWords.more(1).contains("1"))
        #expect(StripWords.moreSpoken(1) == String(localized: "1 more subagent done, show all"))
    }

    /// Running: from its start to now; ended: how long it took; no start,
    /// no time. Two units at most.
    @Test func time() {
        #expect(StripWords.seconds(Self.tile(SubagentStatus.running, started: Self.now - 130_000), nowMs: Self.now) == 130)
        #expect(StripWords.seconds(Self.tile(SubagentStatus.done, started: Self.now - 130_000, ended: Self.now - 65_000), nowMs: Self.now) == 65)
        #expect(StripWords.seconds(Self.tile(SubagentStatus.running, started: 0), nowMs: Self.now) == nil)
        #expect(StripWords.time(Self.tile(SubagentStatus.running, started: 0), nowMs: Self.now).isEmpty)
        let two = StripWords.duration(130)
        #expect(two.contains("2") && two.contains("10"), "two units: \(two)")
        #expect(two != compactDuration(130))
        #expect(StripWords.duration(40) == compactDuration(40))
    }

    /// Line 2: the call split as the tool line splits it; a waiting one's
    /// symbol from the permission's tool kind; quiet in words.
    @Test func words() {
        let p = StripWords.call("Bash grep -rn lineTax src")
        #expect(p.verb == "Bash" && p.arg == "grep -rn lineTax src")
        #expect(StripWords.call("Edit test/cart/cart.test.ts +2").arg == "test/cart/cart.test.ts")
        // A “ · ” inside a call stays in its argument; a command is whole.
        #expect(StripWords.call(#"Grep "help · " macos"#) == ("Grep", #""help · " macos"#))
        #expect(StripWords.call(#"git grep -n "help · " macos"#, kind: "execute") == ("", #"git grep -n "help · " macos"#))
        let ask = Entry(seq: 5, kind: "permission", text: "Run grep", subagent: "a", toolKind: "execute")
        let waits = Self.tile(SubagentStatus.waits, started: 1, now: .call(kind: "permission", text: "Run grep"))
        #expect(StripWords.symbolKind(waits, entries: [ask]) == "execute")
        #expect(StripWords.symbolKind(waits, entries: []) == "other")
        let reads = Self.tile(SubagentStatus.running, started: 1, now: .call(kind: "read", text: "Read a.ts"))
        #expect(StripWords.symbolKind(reads, entries: [ask]) == "read")
        #expect(StripWords.quiet(sinceMs: Self.now - 100_000, nowMs: Self.now).contains(StripWords.duration(100)))
        // A quiet one carries the yellow dot.
        let quiet = Self.tile(SubagentStatus.running, started: 1, now: .quiet(sinceMs: Self.now - 100_000))
        #expect(StripWords.dot(quiet).0 == Palette.yellow)
        #expect(StripWords.dot(waits).0 == Palette.attention)
    }

    /// A subagent's MCP ask reads in the approval's words, never the
    /// harness's title; its symbol comes from the permission's tool kind.
    @Test func anMCPAskIsInWords() {
        let ask = Entry(seq: 5, kind: "permission", text: "sulky: pull_request", subagent: "a", toolKind: "other", mcp: "sulky.pull_request")
        let call = MCPCallWords(permission: Entry(seq: 5, kind: "permission",
                                                  text: "sulky: pull_request\n" + #"{"title":"Builder 2026.12.139"}"#, mcp: "sulky.pull_request"))
        let t = Self.tile(SubagentStatus.waits, started: Self.now - 130_000, now: .mcpAsk(call!))
        #expect(StripWords.symbolKind(t, entries: [ask]) == "other")
        #expect(call?.lineWords == "Propose pull request “Builder 2026.12.139”")
        let s = StripWords.spoken(t, nowMs: Self.now)
        #expect(s.hasSuffix(String(localized: "now: \("Propose pull request “Builder 2026.12.139”")")))
        #expect(!s.contains("pull_request"))
    }

    /// VoiceOver reads the task, the status, the time and the call.
    @Test func spoken() {
        let t = Self.tile(SubagentStatus.waits, started: Self.now - 130_000, now: .call(kind: "permission", text: "Bash grep -rn lineTax src"))
        let s = StripWords.spoken(t, nowMs: Self.now)
        #expect(s.hasPrefix("Find every caller of lineTax(), \(SubagentWords.status(SubagentStatus.waits)), "))
        #expect(s.contains(StripWords.spokenDuration(130)))
        #expect(s.hasSuffix(String(localized: "now: \("Bash grep -rn lineTax src")")))
        let ended = Self.tile(SubagentStatus.done, started: Self.now - 130_000, ended: Self.now - 65_000, now: .report("Two tests."))
        #expect(StripWords.spoken(ended, nowMs: Self.now).hasSuffix(", Two tests."))
    }

    /// ↩ opens, Space Quick Look, ← → move; with a modifier nothing.
    @Test func keys() {
        #expect(StripWords.action(.return, []) == .open)
        #expect(StripWords.action(.space, []) == .quickLook)
        #expect(StripWords.action(.leftArrow, []) == .move(-1))
        #expect(StripWords.action(.rightArrow, .numericPad) == .move(1))
        #expect(StripWords.action(.return, .command) == nil)
        #expect(StripWords.action(.space, .shift) == nil)
        #expect(StripWords.neighbor(of: "b", 1, in: ["a", "b", "c"]) == "c")
        #expect(StripWords.neighbor(of: "a", -1, in: ["a", "b"]) == nil)
        #expect(StripWords.neighbor(of: "x", 1, in: ["a"]) == nil)
    }

    /// Quick Look: its own entries, the live tail over the loaded page;
    /// the last three calls, one per tool call; what they returned; its
    /// newest message, else its report.
    @Test func quickLook() {
        let loaded = [Entry(seq: 1, kind: "tool_call", text: "Grep x", toolCallId: "c1", subagent: "a"),
                      Entry(seq: 2, kind: "tool_call", text: "Read other", toolCallId: "z", subagent: "b")]
        let live = [Entry(seq: 1, kind: "tool_call", text: "Grep x\n4 matches", toolCallId: "c1", subagent: "a"),
                    Entry(seq: 3, kind: "tool_call", text: "Read a.ts", toolCallId: "c2", subagent: "a"),
                    Entry(seq: 4, kind: "permission", text: "Run ls", toolCallId: "c3", subagent: "a"),
                    Entry(seq: 5, kind: "tool_call", text: "Run ls", toolCallId: "c3", subagent: "a"),
                    Entry(seq: 6, kind: "tool_call", text: "Read b.ts", toolCallId: "c4", subagent: "a"),
                    Entry(seq: 7, kind: "message", text: "Found it.", subagent: "a")]
        let merged = QuickLookWords.merge(loaded, live, of: "a")
        #expect(merged.map(\.seq) == [1, 3, 4, 5, 6, 7])
        #expect(QuickLookWords.returned(merged[0]) == "4 matches")
        let calls = QuickLookWords.calls(merged)
        #expect(calls.map(\.toolCallId) == ["c2", "c3", "c4"])
        #expect(calls[1].kind == "tool_call", "the call's later entry stands in its place")
        #expect(QuickLookWords.calls(merged, limit: 10).count == 4)
        #expect(QuickLookWords.said(merged, agent: Subagent(id: "a", report: "Report.")) == "Found it.")
        #expect(QuickLookWords.said([], agent: Subagent(id: "a", report: "Report.\nMore")) == "Report.\nMore")
        #expect(QuickLookWords.said([], agent: Subagent(id: "a")) == nil)
        var out = Entry(seq: 9, kind: "tool_call", text: "Grep y\nfrom text")
        out.output = "\n  from output\nmore"
        #expect(QuickLookWords.returned(out) == "from output")
        #expect(QuickLookWords.task(Subagent(id: "a", type: "Explore")) == "Explore")
    }
}
