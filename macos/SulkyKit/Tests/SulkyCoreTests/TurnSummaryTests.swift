import Foundation
import SulkyKit
import Testing

/// A finished turn's fold (StepTrail): “Worked 1m 40s · 4 reads
/// · 2 edits +18 −4 · 2 commands”, and what never folds away.
struct TurnSummaryTests {
    @Test func countsAtTheEndOfATitle() {
        #expect(ToolCounts.split("Edit src/cart/tax.ts +12 −3") == ("Edit src/cart/tax.ts", 12, 3))
        #expect(ToolCounts.split("Edit a.ts -4") == ("Edit a.ts", nil, 4))
        #expect(ToolCounts.split("Write test/cart.test.ts +18") == ("Write test/cart.test.ts", 18, nil))
        #expect(ToolCounts.split("Run npm test") == ("Run npm test", nil, nil))
        // A lone sign, a word, a count inside the title: no counts.
        #expect(ToolCounts.split("Edit a.ts +") == ("Edit a.ts +", nil, nil))
        #expect(ToolCounts.split("Edit a.ts +x") == ("Edit a.ts +x", nil, nil))
        #expect(ToolCounts.split("Edit +3 a.ts") == ("Edit +3 a.ts", nil, nil))
        #expect(ToolCounts.split("") == ("", nil, nil))
    }

    static let turn: [Entry] = [
        Entry(seq: 1, ts: 10_000, kind: "prompt", text: "Round per order"),
        Entry(seq: 2, ts: 11_000, kind: "thought", text: "where is the rounding"),
        Entry(seq: 3, ts: 12_000, kind: "tool_call", text: "Read src/cart/tax.ts", toolCallId: "t1", toolKind: "read"),
        Entry(seq: 4, ts: 13_000, kind: "tool_call", text: "Grep lineTax", toolCallId: "t2", toolKind: "search"),
        Entry(seq: 5, ts: 14_000, kind: "message", text: "I'll move the rounding."),
        Entry(seq: 6, ts: 15_000, kind: "tool_call", text: "Edit src/cart/tax.ts +12 −3", toolCallId: "t3", toolKind: "edit"),
        Entry(seq: 7, ts: 16_000, kind: "tool_call", text: "Edit test/cart.test.ts +6 −1\nmore", toolCallId: "t4", toolKind: "edit"),
        Entry(seq: 8, ts: 17_000, kind: "tool_call", text: "Run npm test", toolCallId: "t5", toolKind: "execute", toolStatus: "failed"),
        Entry(seq: 9, ts: 17_500, kind: "tool_failed", text: "failed Run npm test – exited 1", toolCallId: "t5", toolKind: "execute"),
        Entry(seq: 10, ts: 18_000, kind: "tool_call", text: "Run npm test", toolCallId: "t6", toolKind: "execute"),
        Entry(seq: 11, ts: 19_000, kind: "message", text: "Tax is now rounded once per order."),
        Entry(seq: 12, ts: 110_000, kind: "turn_end", text: "end_turn"),
    ]

    @Test func countsTheTurnsWork() {
        let s = TurnSummary(Self.turn)
        #expect(s.seconds == 100, "from the prompt to the turn end")
        #expect(s.counts == [.read: 1, .search: 1, .edit: 2, .command: 2], "the failed call counts, its failure line stays")
        #expect(s.parts.map(\.category) == [.read, .search, .edit, .command])
        #expect(s.added == 18 && s.deleted == 4, "from the edits' first lines")
        #expect(s.failed == [9])
        #expect(s.lastMessage == 11)
        #expect(s.waiting == nil && s.running.isEmpty)
        #expect(s.kept == [9, 11])
        #expect(!s.isEmpty)
    }

    /// A call of sulky's tools fails in its own words: no failure line
    /// follows, so the call itself stays.
    @Test func aCallMarkedFailedStays() {
        let s = TurnSummary([
            Entry(seq: 1, kind: "prompt"),
            Entry(seq: 2, kind: "tool_call", text: "mcp__sulky__send_prompt", toolCallId: "c", toolStatus: "failed"),
            Entry(seq: 3, kind: "error", text: "adapter exited"),
            Entry(seq: 4, kind: "turn_end"),
        ])
        #expect(s.failed == [2, 3])
        #expect(s.isEmpty, "nothing left to fold")
    }

    /// A subagent counts as one, its calls as none; one that still runs
    /// stays and is not counted.
    @Test func subagentsCountAsOne() {
        var done = Entry(seq: 2, kind: "subagent", text: "Find callers", toolCallId: "s1")
        done.agentStatus = SubagentStatus.done
        var running = Entry(seq: 5, kind: "subagent", text: "Read the tests", toolCallId: "s2")
        running.agentStatus = SubagentStatus.waits
        let es = [
            Entry(seq: 1, kind: "prompt"),
            done,
            Entry(seq: 3, kind: "tool_call", text: "Grep x", toolCallId: "a", parent: "s1", toolKind: "search"),
            Entry(seq: 4, kind: "tool_failed", text: "failed", toolCallId: "a", parent: "s1"),
            running,
            Entry(seq: 6, kind: "tool_call", text: "Read y", toolCallId: "b", parent: "s2", toolKind: "read"),
            Entry(seq: 7, kind: "turn_end"),
        ]
        let s = TurnSummary(es)
        #expect(s.counts == [.subagent: 1])
        #expect(s.running == [5])
        #expect(s.failed.isEmpty, "a subagent's failure is its branch's")
        // What the app knows of the subagents wins.
        #expect(TurnSummary(es, isRunning: { _ in false }).counts == [.subagent: 2])
    }

    @Test func aPermissionWaitsUntilADecisionAnswersIt() {
        let ask = Entry(seq: 3, kind: "permission", text: "Run npm test", toolCallId: "t", toolKind: "execute")
        let answered = Entry(seq: 4, kind: "decision", text: "allow_once: Run npm test", approval: "s1:3")
        #expect(TurnSummary.unanswered([ask]) == [3])
        #expect(TurnSummary.unanswered([ask, answered]).isEmpty)
        #expect(TurnSummary.unanswered([ask, Entry(seq: 4, kind: "decision", text: "allow_once: x", approval: "s1:9")]) == [3], "another request's")
        let two = Entry(seq: 5, kind: "permission", text: "Run ls")
        #expect(TurnSummary.unanswered([ask, two, Entry(seq: 6, kind: "decision", text: "x")]) == [5], "unnamed: the earliest")
        let review = Entry(seq: 6, kind: "decision", text: "allow_once: echo: whoami", decidedBy: "reviewer", rule: "low")
        #expect(TurnSummary.unanswered([ask, review]) == [3], "the agent's reviewer answers none of sulky's requests")
        let s = TurnSummary([Entry(seq: 1, kind: "prompt"), Entry(seq: 2, kind: "tool_call", text: "Run npm test", toolCallId: "t", toolKind: "execute"), ask])
        #expect(s.waiting == 3 && s.kept == [3])
        #expect(s.seconds == nil, "no turn end yet")
        #expect(s.counts == [.command: 1], "a permission is no call of its own")
    }

    @Test func categoriesByKind() {
        #expect(ToolCategory(toolKind: "read") == .read)
        #expect(ToolCategory(toolKind: "delete") == .edit && ToolCategory(toolKind: "move") == .edit)
        #expect(ToolCategory(toolKind: "execute") == .command)
        #expect(ToolCategory(toolKind: "think") == .other && ToolCategory(toolKind: "") == .other)
        // A turn without a prompt (self-started) times from its first entry.
        let s = TurnSummary([Entry(seq: 1, ts: 5_000, kind: "message", text: "on my own"), Entry(seq: 2, ts: 65_000, kind: "turn_end")])
        #expect(s.seconds == 60 && s.isEmpty)
    }
}
