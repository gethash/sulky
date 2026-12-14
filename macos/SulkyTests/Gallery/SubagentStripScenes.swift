import SulkyKit
import SwiftUI
@testable import Sulky

/// The live strip of subagents above the cards and the Quick Look on Space,
/// beside the SubagentStrip and SubagentQuickLook previews. The turn of
/// checkout-v2 in shop: “Find every caller of lineTax()” waits, the invoice
/// callers it started run, the tax tests are done.
extension Fixtures {
    static let stripSubagents: [Subagent] = [
        Subagent(id: "agent-1", task: "Find every caller of lineTax()", type: "general-purpose",
                 prompt: "Find every caller of lineTax() in src/ and list file and line.", status: SubagentStatus.waits, tracked: true,
                 startedAt: ago(130), tools: 9, waiting: "s1:40", cancellable: true, depth: 1, spawn: "sa1", model: "Haiku 4.5"),
        Subagent(id: "agent-2", task: "Check the tax tests for per-line rounding", type: "general-purpose",
                 report: "Two tests assert per-line rounding: cart.test.ts:41 and :88.", status: SubagentStatus.done, tracked: true,
                 startedAt: ago(124), endedAt: ago(59), tools: 4, depth: 1, spawn: "sa2", model: "Haiku 4.5"),
        Subagent(id: "agent-1-b", task: "Read the invoice callers", type: "general-purpose",
                 prompt: "Read src/api/invoice.ts and src/api/credit.ts and say where they call lineTax().",
                 status: SubagentStatus.running, tracked: true, startedAt: ago(40), tools: 3, depth: 2, parent: "agent-1",
                 spawn: "sb1", model: "Haiku 4.5"),
    ]

    /// The running turn: the prompt, the spawns, each one's calls, the ask.
    static let stripEntries: [Entry] = [
        Entry(seq: 30, ts: ago(135), kind: "prompt", text: "Make sure nothing else rounds per line item, then fix the callers."),
        Entry(seq: 31, ts: ago(130), kind: "subagent", text: "Find every caller of lineTax()", toolCallId: "sa1", spawns: "agent-1",
              agentStatus: SubagentStatus.waits, toolKind: "other", toolStatus: "completed"),
        Entry(seq: 32, ts: ago(124), kind: "subagent", text: "Check the tax tests for per-line rounding", toolCallId: "sa2", spawns: "agent-2",
              agentStatus: SubagentStatus.done, toolKind: "other", toolStatus: "completed"),
        Entry(seq: 33, ts: ago(120), kind: "tool_call", text: "Grep lineTax src/", toolCallId: "g1", parent: "sa1", subagent: "agent-1",
              toolKind: "search", toolStatus: "completed"),
        Entry(seq: 34, ts: ago(41), kind: "subagent", text: "Read the invoice callers", toolCallId: "sb1", parent: "sa1", subagent: "agent-1",
              spawns: "agent-1-b", agentStatus: SubagentStatus.running, toolKind: "other", toolStatus: "completed"),
    ] + quickLookEntries + [
        Entry(seq: 40, ts: ago(20), kind: "permission", text: "Bash grep -rn lineTax src", toolCallId: "g9", parent: "sa1", subagent: "agent-1",
              toolKind: "execute"),
    ]

    /// The invoice callers' own steps: the Quick Look's trail and message.
    static let quickLookEntries: [Entry] = [
        Entry(seq: 35, ts: ago(38), kind: "tool_call", text: "Grep invoice src/api\n4 matches", toolCallId: "q1", parent: "sb1", subagent: "agent-1-b",
              toolKind: "search", toolStatus: "completed"),
        Entry(seq: 36, ts: ago(30), kind: "tool_call", text: "Read src/api/invoice.ts", toolCallId: "q2", parent: "sb1", subagent: "agent-1-b",
              toolKind: "read", files: [Location(path: "src/api/invoice.ts")], toolStatus: "completed"),
        Entry(seq: 37, ts: ago(12), kind: "tool_call", text: "Read src/api/credit.ts", toolCallId: "q3", parent: "sb1", subagent: "agent-1-b",
              toolKind: "read", files: [Location(path: "src/api/credit.ts")], toolStatus: "completed"),
        Entry(seq: 38, ts: ago(5), kind: "message", text: "invoice.ts calls lineTax() twice, at :52 and :97, and rounds each line before it sums them; credit.ts calls it once per refund line.",
              parent: "sb1", subagent: "agent-1-b"),
    ]

    /// The states column of the preview, one tile each.
    static let stripStates: [(tile: StripTile, kind: String, inLane: Bool, caption: String)] = [
        (StripTile(id: "s1", task: "Check the tax tests for per-line rounding", status: SubagentStatus.running, depth: 1, startedAt: ago(18), endedAt: 0,
                   now: .call(kind: "edit", text: "Edit test/cart/cart.test.ts")), "edit", false, "running: its newest call, live"),
        (StripTile(id: "s2", task: "Find every caller of lineTax()", status: SubagentStatus.waits, depth: 1, startedAt: ago(130), endedAt: 0,
                   now: .call(kind: "permission", text: "Bash grep -rn lineTax src")), "execute", false, "waits for you: the call that asks; first in the strip"),
        (StripTile(id: "s3", task: "Map the price rules", status: SubagentStatus.running, depth: 1, startedAt: ago(182), endedAt: 0,
                   now: .quiet(sinceMs: ago(100))), "", false, "quiet for a while: says so"),
        (StripTile(id: "s4", task: "Check the tax tests for per-line rounding", status: SubagentStatus.done, depth: 1, startedAt: ago(130), endedAt: ago(65),
                   now: .report("Two tests assert per-line rounding.")), "", false, "ended: its report’s first line, then it leaves the strip after the turn"),
        (StripTile(id: "s5", task: "Read the invoice callers", status: SubagentStatus.running, depth: 1, startedAt: ago(40), endedAt: 0,
                   now: .call(kind: "read", text: "Read src/api/invoice.ts")), "read", true, "the one in the lane: an ink ring"),
    ]
}

extension Scenes {
    /// A running turn with several subagents and the waiting subagent
    /// open in its lane.
    @MainActor static func stripApp() -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2", entries: Fixtures.stripEntries,
                                subagents: Fixtures.stripSubagents)
        m.focusSubagent("agent-1")
        return m
    }

    static let subagentStripScenes: [GalleryScene] = [
        GalleryScene(id: "SubagentStrip", source: .component, title: "Above the cards: one tile per subagent that runs or waits; its states", width: 900) {
            let m = stripApp()
            let nowMs = Int(Fixtures.now.timeIntervalSince1970 * 1000)
            return AnyView(VStack(alignment: .leading, spacing: 0) {
                Caption("Above the cards: the one that waits first, then by start; the one in the lane has an ink ring; “+1 done” opens the list")
                VStack(spacing: 0) {
                    if let row = m.session.row { SubagentStrip(row: row, maxTiles: 2) }
                }
                .padding(.top, Space.s3)
                .frame(width: 760, alignment: .leading)
                .background(Palette.window, in: RoundedRectangle(cornerRadius: Radius.panel))
                .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.line, lineWidth: 0.5))
                .padding(.bottom, Space.s2)
                Caption("Its states")
                VStack(alignment: .leading, spacing: Space.s2) {
                    ForEach(Fixtures.stripStates, id: \.tile.id) { s in
                        HStack(spacing: Space.s2) {
                            SubagentTile(tile: s.tile, nowMs: nowMs, symbolKind: s.kind, inLane: s.inLane)
                            Text(verbatim: s.caption).font(.style(.meta)).foregroundStyle(Palette.dim)
                        }
                    }
                }
            }
            .environment(m))
        },
        GalleryScene(id: "SubagentQuickLook", source: .component, title: "Space on a tile, a head or a list row: its last steps", width: 520) {
            AnyView(VStack(alignment: .leading, spacing: 0) {
                Caption("Space on the focused tile, head or row; ↩ opens the lane")
                popover {
                    SubagentQuickLookCard(agent: Fixtures.stripSubagents[2], entries: Fixtures.quickLookEntries, now: Fixtures.now)
                }
            })
        },
    ]
}
