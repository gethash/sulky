import SulkyKit
import SwiftUI
@testable import Sulky

/// The Subagents popover as a timeline. Turn 4 of checkout-v2 runs for
/// 2m 48s: a subagent waits for you, its own subagent runs, another is
/// done; and a fan-out of five in turn 2, one gone quiet and one
/// failed.
extension Fixtures {
    /// Unix milliseconds `s` seconds into a turn that began `started`
    /// seconds ago.
    static func inTurn(_ s: Int, started: Int) -> Int { ago(started - s) }

    private static func call(_ seq: Int, _ s: Int, started: Int, _ text: String, _ kind: String, by sub: String = "") -> Entry {
        Entry(seq: seq, ts: inTurn(s, started: started), kind: "tool_call", text: text, toolCallId: "tl\(seq)",
              subagent: sub, toolKind: kind, toolStatus: "completed")
    }

    // MARK: Turn 4: one waits, one runs, one is done

    static let timelineStarted = 168
    /// The tick the 15d tooltip points at: “Read src/cart/line.ts” at 1:01.
    static let timelineTooltipSeq = 124

    static let timelineSubagents: [Subagent] = {
        let s = timelineStarted
        return [
            Subagent(id: "agent-1", task: "Find every caller of lineTax()", status: SubagentStatus.waits, tracked: true,
                     startedAt: inTurn(14, started: s), tools: 5, cancellable: true, depth: 1, model: "Haiku 4.5"),
            Subagent(id: "agent-2", task: "Check the tax tests for per-line rounding", status: SubagentStatus.done, tracked: true,
                     startedAt: inTurn(15, started: s), endedAt: inTurn(80, started: s), tools: 5, depth: 1, model: "Haiku 4.5"),
            Subagent(id: "agent-1-b", task: "Read the invoice callers", status: SubagentStatus.running, tracked: true,
                     startedAt: inTurn(130, started: s), tools: 3, depth: 2, parent: "agent-1", model: "Haiku 4.5"),
        ]
    }()

    static let timelineEntries: [Entry] = {
        let s = timelineStarted
        return [
            Entry(seq: 101, ts: inTurn(0, started: s), kind: "prompt", text: "Round tax per order instead of per line."),
            call(102, 4, started: s, "Read src/cart/tax.ts", "read"),
            call(103, 9, started: s, "Grep lineTax src", "search"),
            call(110, 20, started: s, "Grep lineTax src", "search", by: "agent-1"),
            call(111, 35, started: s, "Read src/cart/cart.ts", "read", by: "agent-1"),
            call(112, 50, started: s, "Read src/invoice/total.ts", "read", by: "agent-1"),
            call(113, 76, started: s, "Read src/invoice/lines.ts", "read", by: "agent-1"),
            Entry(seq: 114, ts: inTurn(146, started: s), kind: "permission", text: "Run grep -rn lineTax src", toolCallId: "tl114",
                  subagent: "agent-1", toolKind: "execute"),
            call(120, 20, started: s, "Grep \"round(\" test/cart", "search", by: "agent-2"),
            call(121, 31, started: s, "Read test/cart/cart.test.ts", "read", by: "agent-2"),
            call(122, 45, started: s, "Read test/fixtures/totals.json", "read", by: "agent-2"),
            call(timelineTooltipSeq, 61, started: s, "Read src/cart/line.ts", "read", by: "agent-2"),
            call(125, 70, started: s, "Edit test/cart/cart.test.ts +2", "edit", by: "agent-2"),
            call(130, 135, started: s, "Read src/invoice/invoice.ts", "read", by: "agent-1-b"),
            call(131, 142, started: s, "Grep invoiceTotal src", "search", by: "agent-1-b"),
            call(132, 156, started: s, "Read src/invoice/pdf.ts", "read", by: "agent-1-b"),
            call(140, 150, started: s, "Read src/cart/tax.ts", "read"),
            call(141, 160, started: s, "Edit src/cart/tax.ts +12 −4", "edit"),
        ]
    }()

    // MARK: Turn 2: a fan-out of five

    static let fanOutStarted = 150

    static let fanOutSubagents: [Subagent] = {
        let s = fanOutStarted
        @MainActor func sub(_ id: String, _ dir: String, _ status: String, _ from: Int, _ to: Int?) -> Subagent {
            Subagent(id: id, task: "Explore \(dir)", type: "Explore", status: status, tracked: true,
                     startedAt: inTurn(from, started: s), endedAt: to.map { inTurn($0, started: s) } ?? 0, depth: 1)
        }
        return [
            sub("x-cart", "src/cart", SubagentStatus.done, 8, 54),
            sub("x-api", "src/api", SubagentStatus.done, 9, 77),
            sub("x-legacy", "src/legacy", SubagentStatus.running, 10, nil),
            sub("x-test", "test/", SubagentStatus.done, 10, 50),
            sub("x-scripts", "scripts/", SubagentStatus.failed, 11, 32),
        ]
    }()

    static let fanOutEntries: [Entry] = {
        let s = fanOutStarted
        var es = [Entry(seq: 201, ts: inTurn(0, started: s), kind: "prompt", text: "Map the repository before we change the tax code."),
                  call(202, 3, started: s, "Read README.md", "read"),
                  call(203, 6, started: s, "Read package.json", "read")]
        let ticks: [(String, [Int])] = [
            ("x-cart", [12, 18, 26, 32, 42]),
            ("x-api", [11, 20, 30, 36, 55, 70]),
            ("x-legacy", [15, 22, 38]),
            ("x-test", [14, 19, 26, 41]),
            ("x-scripts", [15, 23]),
        ]
        var seq = 210
        for (id, at) in ticks {
            for t in at {
                es.append(call(seq, t, started: s, "Read \(id.dropFirst(2))/index.ts", "read", by: id))
                seq += 1
            }
        }
        return es.sorted { $0.ts < $1.ts }
    }()
}

extension Scenes {
    static let subagentTimelineScenes: [GalleryScene] = [
        GalleryScene(id: "SubagentTimeline", source: .component, title: "The Subagents popover as a timeline: one turn, a bar per subagent", width: 944) {
            AnyView(timelinePanels)
        },
        GalleryScene(id: "311-subagent-timeline", source: .board, title: "Subagents over time: the Timeline", width: 944) {
            AnyView(timelinePanels)
        },
    ]

    /// Timeline popovers for a selected tick and a turn with parallel
    /// subagents.
    @MainActor static var timelinePanels: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Caption("List | Timeline (L): one row per subagent in tree order, a bar from start to end, ticks per call, ◆ where it waits")
            panel(SubagentsPopover(subagents: Fixtures.timelineSubagents, harness: "claude", entries: Fixtures.timelineEntries,
                                   finished: 3, windowWidth: 1328, staged: .timeline,
                                   stagedHover: SubagentTimeline.Hover(row: 3, seq: Fixtures.timelineTooltipSeq)))
            Caption("A fan-out: the one that went quiet (dashed) and the one that failed show at a glance")
            panel(SubagentsPopover(subagents: Fixtures.fanOutSubagents, harness: "claude", entries: Fixtures.fanOutEntries,
                                   finished: 1, windowWidth: 1328, staged: .timeline))
        }
        .padding(16)
    }

    @MainActor private static func panel(_ p: SubagentsPopover) -> some View {
        p.background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
            .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.line, lineWidth: 0.5))
    }
}
