import Foundation
import SulkyKit
import Testing

/// The strip's and the timeline's turn starts.
private let turn = 1_000_000
private let t0 = 10_000_000

/// Subagents beside the transcript: the tree, the lane
/// stack, the live strip and the timeline's layout.
struct SubagentsTests {
    static func sub(_ id: String, parent: String = "", status: String = SubagentStatus.running,
                    start: Int = 0, end: Int = 0, task: String = "", report: String = "") -> Subagent {
        Subagent(id: id, task: task.isEmpty ? "task \(id)" : task, report: report, status: status,
                 startedAt: start, endedAt: end, parent: parent)
    }

    static func byID(_ subs: [Subagent]) -> [String: Subagent] {
        Dictionary(subs.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    }

    // MARK: SubagentTree

    @Test func chainWalksUpToTheTop() {
        let m = Self.byID([Self.sub("a"), Self.sub("b", parent: "a"), Self.sub("c", parent: "b")])
        #expect(SubagentTree.chain("c", byID: m) == ["a", "b", "c"])
        #expect(SubagentTree.chain("a", byID: m) == ["a"])
    }

    @Test func chainStopsAtAnUnknownParentOrACycle() {
        let m = Self.byID([Self.sub("b", parent: "gone"), Self.sub("x", parent: "y"), Self.sub("y", parent: "x"),
                           Self.sub("s", parent: "s")])
        #expect(SubagentTree.chain("b", byID: m) == ["b"], "its parent is not in the list")
        #expect(SubagentTree.chain("x", byID: m) == ["y", "x"], "the cycle stops the walk")
        #expect(SubagentTree.chain("s", byID: m) == ["s"], "its own parent")
        #expect(SubagentTree.chain("nobody", byID: m) == ["nobody"])
    }

    @Test func orderedIsDepthFirstWithSiblingsByStart() {
        let subs = [
            Self.sub("late", start: 300),
            Self.sub("b2", parent: "a", start: 200),
            Self.sub("a", start: 100),
            Self.sub("b1", parent: "a", start: 150),
            Self.sub("c", parent: "b1", start: 160),
            Self.sub("z", start: 100), // same start as a: by id
        ]
        #expect(SubagentTree.ordered(subs).map(\.id) == ["a", "b1", "c", "b2", "z", "late"])
        #expect(SubagentTree.nested(subs).map(\.depth) == [1, 2, 3, 2, 1, 1])
    }

    @Test func orderedKeepsOrphansAndCyclesOnce() {
        let subs = [
            Self.sub("orphan", parent: "gone", start: 50),
            Self.sub("x", parent: "y", start: 20),
            Self.sub("y", parent: "x", start: 10),
            Self.sub("self", parent: "self", start: 30),
            Self.sub("root", start: 40),
            Self.sub("root", start: 40), // twice in the list: once in the tree
        ]
        let ids = SubagentTree.ordered(subs).map(\.id)
        #expect(ids.sorted() == ["orphan", "root", "self", "x", "y"], "none dropped, none twice")
        #expect(ids == ["root", "orphan", "y", "x", "self"],
                "roots first; a cycle starts at its earliest, after the real roots")
    }

    /// The popover's order (HeaderChips): the list arrives in start order,
    /// the newest run on top, each followed by the runs it started.
    @Test func newestFirstPutsTheNewestRunsOnTop() {
        let list = [
            Self.sub("a"),
            Self.sub("a1", parent: "a"),
            Self.sub("b"),
            Self.sub("a2", parent: "a"),
            Self.sub("a1x", parent: "a1"),
            Self.sub("c"),
        ]
        #expect(SubagentTree.newestFirst(list).map(\.id) == ["c", "b", "a", "a2", "a1", "a1x"])
    }

    @Test func newestFirstKeepsOrphansAndCyclesOnce() {
        let orphan = [Self.sub("a"), Self.sub("x", parent: "gone")]
        #expect(SubagentTree.newestFirst(orphan).map(\.id) == ["x", "a"], "a missing parent counts as top level")
        let cycle = [Self.sub("p", parent: "q"), Self.sub("q", parent: "p"), Self.sub("self", parent: "self")]
        let ids = SubagentTree.newestFirst(cycle).map(\.id)
        #expect(ids.count == 3 && Set(ids) == ["p", "q", "self"], "a cycle neither hides nor repeats a run")
        #expect(SubagentTree.newestFirst([]).isEmpty)
    }

    @Test func visibleHidesTheRunsUnderAFold() {
        let list = [Self.sub("a"), Self.sub("a1", parent: "a"), Self.sub("a1x", parent: "a1"), Self.sub("b")]
        #expect(SubagentTree.visible(list, folded: []).map(\.id) == ["b", "a", "a1", "a1x"])
        #expect(SubagentTree.visible(list, folded: ["a"]).map(\.id) == ["b", "a"],
                "a's branch goes with it; a itself stays as the fold")
        #expect(SubagentTree.visible(list, folded: ["a1"]).map(\.id) == ["b", "a", "a1"])
    }

    @Test func endedStatuses() {
        for s in [SubagentStatus.done, SubagentStatus.failed, SubagentStatus.cancelled, SubagentStatus.unknown] {
            #expect(SubagentTree.ended(s))
        }
        #expect(!SubagentTree.ended(SubagentStatus.running))
        #expect(!SubagentTree.ended(SubagentStatus.waits))
    }

    // MARK: LaneStack

    @Test func openingANestedOneFoldsItsParentToARail() {
        var l = LaneStack()
        #expect(l.isEmpty && l.open == nil && l.rails.isEmpty)
        l.open("a", chain: ["a"])
        l.widened = true
        l.open("b", chain: ["a", "b"])
        #expect(l.ids == ["a", "b"] && l.open == "b" && l.rails == ["a"])
        #expect(l.widened, "widening stays while the stack goes on")
        // Two levels at once from a: the level between comes as a rail.
        var m = LaneStack()
        m.open("a", chain: ["a"])
        m.open("c", chain: ["a", "b", "c"])
        #expect(m.ids == ["a", "b", "c"])
    }

    @Test func openingAnUnrelatedOneReplacesTheStack() {
        var l = LaneStack()
        l.open("a", chain: ["a"])
        l.open("b", chain: ["a", "b"])
        l.open("x", chain: ["x"])
        #expect(l.ids == ["x"])
        // From an empty stack: no rails, not widened.
        var e = LaneStack()
        e.widened = true
        e.open("c", chain: ["a", "b", "c"])
        #expect(e.ids == ["c"] && !e.widened)
    }

    @Test func openingASiblingKeepsTheCommonParent() {
        var l = LaneStack()
        l.open("a", chain: ["a"])
        l.open("b", chain: ["a", "b"])
        l.open("b2", chain: ["a", "b2"])
        #expect(l.ids == ["a", "b2"], "b's lane gives way, a stays a rail")
    }

    @Test func reopeningARailCutsTheStack() {
        var l = LaneStack()
        l.open("a", chain: ["a"])
        l.open("c", chain: ["a", "b", "c"])
        l.open("b", chain: ["a", "b"])
        #expect(l.ids == ["a", "b"])
        l.open("b", chain: ["a", "b"])
        #expect(l.ids == ["a", "b"], "the open one again changes nothing")
    }

    @Test func upCloseAndRetain() {
        var l = LaneStack()
        l.open("a", chain: ["a"])
        l.open("c", chain: ["a", "b", "c"])
        l.widened = true
        l.up()
        #expect(l.ids == ["a", "b"] && l.widened)
        l.up()
        l.up()
        #expect(l.isEmpty && !l.widened, "the last Esc closes and unwidens")
        l.up()
        #expect(l.isEmpty)

        l.open("a", chain: ["a"])
        l.open("c", chain: ["a", "b", "c"])
        l.widened = true
        l.retain(["a", "c"])
        #expect(l.ids == ["a"], "below the first that vanished nothing stays")
        #expect(l.widened)
        l.retain(["a"])
        #expect(l.ids == ["a"])
        l.retain([])
        #expect(l.isEmpty && !l.widened)

        l.open("a", chain: ["a"])
        l.widened = true
        l.close()
        #expect(l.isEmpty && !l.widened)
    }

    @Test func neighborWalksTreeOrder() {
        let order = ["a", "b", "c"]
        var l = LaneStack()
        #expect(l.neighbor(1, in: order) == nil, "nothing open")
        l.open("b", chain: ["b"])
        #expect(l.neighbor(1, in: order) == "c")
        #expect(l.neighbor(-1, in: order) == "a")
        #expect(l.neighbor(2, in: order) == nil, "past the end")
        l.open("a", chain: ["a"])
        #expect(l.neighbor(-1, in: order) == nil, "before the first")
        l.open("gone", chain: ["gone"])
        #expect(l.neighbor(1, in: order) == "a")
        #expect(l.neighbor(-1, in: order) == "c")
        #expect(l.neighbor(1, in: []) == nil)
    }

    // MARK: StripTiles

    @Test func stripFitsWholeTilesAndCountsFinishedOnes() {
        let tiles = ["running", "running", "done", "done"].enumerated().map { i, status in
            StripTile(id: String(i), task: "", status: status, depth: 1, startedAt: 0, endedAt: 0, now: .none)
        }
        func fit(_ width: Double, alreadyHidden: Int = 0) -> ([String], Int) {
            let result = StripTiles.fit(tiles, moreDone: alreadyHidden, width: width,
                                        tileWidth: 230, moreWidth: 88, spacing: 8)
            return (result.tiles.map(\.id), result.moreDone)
        }
        let wide = fit(944)
        #expect(wide.0 == ["0", "1", "2", "3"] && wide.1 == 0)
        let medium = fit(802, alreadyHidden: 1)
        #expect(medium.0 == ["0", "1", "2"] && medium.1 == 2)
        let narrow = fit(564)
        #expect(narrow.0 == ["0", "1"] && narrow.1 == 2)
        let wrappedActive = fit(230)
        #expect(wrappedActive.0 == ["0", "1"] && wrappedActive.1 == 2)
    }


    @Test func stripOrdersWaitsRunningThenEndedNewestFirst() {
        let subs = [
            Self.sub("r2", start: turn + 300),
            Self.sub("r1", start: turn + 100),
            Self.sub("old", status: SubagentStatus.done, start: turn - 9000, end: turn - 1),
            Self.sub("d1", status: SubagentStatus.done, start: turn + 10, end: turn + 500),
            Self.sub("d2", status: SubagentStatus.failed, start: turn + 20, end: turn + 900),
            Self.sub("w", status: SubagentStatus.waits, start: turn + 400),
            Self.sub("u", status: SubagentStatus.unknown, start: turn + 30),
            Self.sub("edge", status: SubagentStatus.cancelled, start: turn - 50, end: turn),
        ]
        let (tiles, more) = StripTiles.make(subagents: subs, entries: [], turnStartMs: turn, nowMs: turn + 1000)
        #expect(tiles.map(\.id) == ["w", "r1", "r2", "d2", "d1"])
        #expect(more == 1)
        #expect(tiles[0].waits && !tiles[0].ended)
        #expect(tiles[3].ended && !tiles[3].waits)
        let all = StripTiles.make(subagents: subs, entries: [], turnStartMs: turn, nowMs: turn + 1000, maxTiles: 10)
        #expect(all.tiles.map(\.id) == ["w", "r1", "r2", "d2", "d1", "edge"],
                "ended before the turn, or with no end seen, are left out; one ending as it starts stays")
        #expect(all.moreDone == 0)
    }

    @Test func activeTilesAreNeverCut() {
        let subs = (0..<4).map { Self.sub("r\($0)", start: turn + $0) }
            + [Self.sub("d", status: SubagentStatus.done, start: turn, end: turn + 5)]
        let (tiles, more) = StripTiles.make(subagents: subs, entries: [], turnStartMs: turn, nowMs: turn + 10,
                                            maxTiles: 2)
        #expect(tiles.map(\.id) == ["r0", "r1", "r2", "r3"])
        #expect(more == 1)
    }

    @Test func stripDepthFollowsTheTree() {
        let subs = [Self.sub("a", start: turn), Self.sub("b", parent: "a", start: turn + 1)]
        let (tiles, _) = StripTiles.make(subagents: subs, entries: [], turnStartMs: turn, nowMs: turn + 2)
        #expect(tiles.map(\.depth) == [1, 2])
        #expect(tiles[1].task == "task b" && tiles[1].startedAt == turn + 1)
    }

    @Test func runningShowsItsNewestCallOrQuiet() {
        let subs = [Self.sub("a", start: turn)]
        let entries = [
            Entry(seq: 1, ts: turn + 1000, kind: "tool_call", text: "Read a.go", subagent: "a", toolKind: "read"),
            Entry(seq: 2, ts: turn + 2000, kind: "tool_call", text: "Grep x\nmore", subagent: "a", toolKind: "search"),
            Entry(seq: 3, ts: turn + 3000, kind: "message", text: "found it", subagent: "a"),
            // Someone else's newer call never counts.
            Entry(seq: 4, ts: turn + 50_000, kind: "tool_call", text: "Edit b.go", subagent: "b", toolKind: "edit"),
            Entry(seq: 5, ts: turn + 50_000, kind: "tool_call", text: "Run make", toolKind: "execute"),
        ]
        func now(_ ms: Int) -> StripNow {
            StripTiles.make(subagents: subs, entries: entries, turnStartMs: turn, nowMs: ms).tiles[0].now
        }
        #expect(now(turn + 3000 + 59_999) == .call(kind: "search", text: "Grep x"))
        #expect(now(turn + 3000 + 60_000) == .quiet(sinceMs: turn + 3000), "quiet at exactly a minute")
        // Without entries: quiet from its start, else nothing to say.
        let bare = [Self.sub("n", start: turn)]
        #expect(StripTiles.make(subagents: bare, entries: [], turnStartMs: turn, nowMs: turn + 10).tiles[0].now == .none)
        #expect(StripTiles.make(subagents: bare, entries: [], turnStartMs: turn, nowMs: turn + 60_000).tiles[0].now
            == .quiet(sinceMs: turn))
    }

    @Test func waitsShowsWhatItAsks() {
        let subs = [Self.sub("w", status: SubagentStatus.waits, start: turn)]
        let call = Entry(seq: 1, ts: turn + 1000, kind: "tool_call", text: "Run rm -rf build", subagent: "w",
                         toolKind: "execute")
        let ask = Entry(seq: 2, ts: turn + 1100, kind: "permission", text: "Allow Run rm -rf build?", subagent: "w",
                        toolKind: "execute")
        let later = Entry(seq: 3, ts: turn + 1200, kind: "tool_call", text: "Read x", subagent: "w", toolKind: "read")
        let far = turn + 10 * 60_000 // waiting is never quiet
        #expect(StripTiles.make(subagents: subs, entries: [call, ask, later], turnStartMs: turn, nowMs: far).tiles[0].now
            == .call(kind: "permission", text: "Allow Run rm -rf build?"))
        #expect(StripTiles.make(subagents: subs, entries: [call], turnStartMs: turn, nowMs: far).tiles[0].now
            == .call(kind: "execute", text: "Run rm -rf build"))
    }

    @Test func waitsOnAnMCPCallShowsTheCallNotTheHarnessTitle() {
        let subs = [Self.sub("w", status: SubagentStatus.waits, start: turn)]
        let ask = Entry(seq: 2, ts: turn + 1100, kind: "permission",
                        text: "sulky: pull_request\n" + #"{"title":"Builder 2026.12.139"}"#, subagent: "w", toolKind: "other",
                        mcp: "sulky.pull_request")
        let now = StripTiles.make(subagents: subs, entries: [ask], turnStartMs: turn, nowMs: turn + 5000).tiles[0].now
        guard case .mcpAsk(let call) = now else { Issue.record("expected an MCP ask, got \(now)"); return }
        #expect(call.phrase == .pullRequest("Builder 2026.12.139"))
        // Another server's tool: its label, still not the title's first line.
        let gh = Entry(seq: 3, ts: turn + 1200, kind: "permission", text: "github: create_issue", subagent: "w", mcp: "github.create_issue")
        guard case .mcpAsk(let other) = StripTiles.make(subagents: subs, entries: [gh], turnStartMs: turn, nowMs: turn + 5000).tiles[0].now
        else { Issue.record("expected an MCP ask"); return }
        #expect(other.label == "github: create_issue")
    }

    @Test func endedShowsItsReportsFirstLine() {
        let subs = [
            Self.sub("d", status: SubagentStatus.done, start: turn, end: turn + 5, report: "\n  Found 3 callers. \nmore"),
            Self.sub("e", status: SubagentStatus.failed, start: turn, end: turn + 4),
        ]
        let tiles = StripTiles.make(subagents: subs, entries: [], turnStartMs: turn, nowMs: turn + 10).tiles
        #expect(tiles.map(\.now) == [.report("Found 3 callers."), .none])
    }

    // MARK: TimelineLayout

    @Test func turnBoundsFromTheLastPrompt() {
        #expect(TimelineLayout.turnBounds([]) == nil)
        #expect(TimelineLayout.turnBounds([Entry(seq: 1, ts: 5, kind: "message")]) == nil)
        let es = [
            Entry(seq: 1, ts: 100, kind: "prompt"),
            Entry(seq: 2, ts: 200, kind: "turn_end"),
            Entry(seq: 3, ts: 300, kind: "prompt"),
            Entry(seq: 4, ts: 400, kind: "message"),
        ]
        let open = TimelineLayout.turnBounds(es)
        #expect(open?.startMs == 300 && open?.endMs == nil)
        let closed = TimelineLayout.turnBounds(es + [Entry(seq: 5, ts: 500, kind: "turn_end"),
                                                     Entry(seq: 6, ts: 600, kind: "turn_end")])
        #expect(closed?.startMs == 300 && closed?.endMs == 500)
    }

    @Test func turnsFromPromptToTurnEnd() {
        #expect(TimelineLayout.turns([]).isEmpty)
        let es = [
            Entry(seq: 1, ts: 100, kind: "prompt"),
            Entry(seq: 2, ts: 150, kind: "turn_end", subagent: "a"),
            Entry(seq: 3, ts: 200, kind: "turn_end"),
            Entry(seq: 4, ts: 300, kind: "prompt"),
            Entry(seq: 5, ts: 400, kind: "prompt"),
            Entry(seq: 6, ts: 450, kind: "prompt", subagent: "a"),
            Entry(seq: 7, ts: 500, kind: "turn_end"),
            Entry(seq: 8, ts: 600, kind: "prompt"),
        ]
        #expect(TimelineLayout.turns(es) == [
            TimelineTurn(startMs: 100, endMs: 200, endSeq: 3),
            TimelineTurn(startMs: 300, endMs: 400, endSeq: nil),
            TimelineTurn(startMs: 400, endMs: 500, endSeq: 7),
            TimelineTurn(startMs: 600, endMs: nil, endSeq: nil),
        ], "a subagent's prompt and turn end are not the agent's; an overtaken turn ends at the next prompt")
        let last = TimelineLayout.turns(es).last, bounds = TimelineLayout.turnBounds(es)
        #expect(last?.startMs == bounds?.startMs && last?.endMs == bounds?.endMs)
    }

    static func layout(turnEnd: Int? = nil, now: Int = t0 + 180_000) -> TimelineLayout {
        let subs = [
            sub("before", status: SubagentStatus.done, start: t0 - 90_000, end: t0 - 1),
            sub("carried", start: t0 - 30_000),
            sub("a", status: SubagentStatus.done, start: t0 + 10_000, end: t0 + 70_000),
            sub("b", parent: "a", status: SubagentStatus.failed, start: t0 + 20_000, end: t0 + 40_000),
            sub("q", start: t0 + 30_000),
            sub("later", start: t0 + 200_000),
        ]
        let es = [
            Entry(seq: 1, ts: t0, kind: "prompt", text: "go"),
            Entry(seq: 2, ts: t0 + 5000, kind: "tool_call", text: "Read x", toolKind: "read"),
            Entry(seq: 3, ts: t0 + 12_000, kind: "tool_call", text: "Edit a.go +1", subagent: "a", toolKind: "edit"),
            Entry(seq: 4, ts: t0 + 13_000, kind: "tool_call", text: "Move b c", subagent: "a", toolKind: "move"),
            Entry(seq: 5, ts: t0 + 14_000, kind: "message", text: "ok", subagent: "a"),
            Entry(seq: 6, ts: t0 + 25_000, kind: "tool_call", text: "Run t", subagent: "b", toolKind: "execute"),
            Entry(seq: 7, ts: t0 + 26_000, kind: "tool_failed", text: "failed Run t", subagent: "b",
                  toolKind: "execute"),
            Entry(seq: 8, ts: t0 + 35_000, kind: "permission", text: "Allow?", subagent: "q", toolKind: "execute"),
            Entry(seq: 9, ts: t0 + 40_000, kind: "tool_call", text: "Grep", subagent: "q", toolKind: "search"),
            Entry(seq: 10, ts: t0 + 150_000, kind: "tool_call", text: "Read y", subagent: "carried",
                  toolKind: "read"),
        ]
        return TimelineLayout.make(subagents: subs, entries: es, turnStartMs: t0, turnEndMs: turnEnd, nowMs: now)
    }

    @Test func rowsAreTheAgentThenOverlappingSubagentsInTreeOrder() {
        let l = Self.layout()
        #expect(l.rows.map(\.id) == ["", "carried", "a", "b", "q"],
                "ended before the turn and started after now are left out")
        #expect(l.rows.map(\.depth) == [0, 1, 1, 2, 1])
        #expect(l.duration == 180)
        #expect(l.turnStartMs == t0)
        let agent = l.rows[0]
        #expect(agent.start == 0 && agent.end == nil && !agent.ended)
        #expect(agent.ticks == [TimelineTick(t: 5, seq: 2, edit: false, text: "Read x")])
        #expect(l.rows[1].start == 0 && l.rows[1].end == nil, "carried over from before: from the turn's start")
        let a = l.rows[2]
        #expect(a.start == 10 && a.end == 70 && a.ended && !a.failed)
        #expect(a.ticks.map(\.seq) == [3, 4] && a.ticks.allSatisfy(\.edit), "edit and move change files")
        let b = l.rows[3]
        #expect(b.failed && b.ended && b.ticks.map(\.t) == [25, 26] && !b.ticks[0].edit)
        let q = l.rows[4]
        #expect(q.asks == [35] && q.ticks.map(\.seq) == [9])
    }

    @Test func aClosedTurnEndsTheAgentsRow() {
        let l = Self.layout(turnEnd: t0 + 100_000, now: t0 + 500_000)
        #expect(l.duration == 100)
        #expect(l.rows[0].end == 100 && l.rows[0].ended)
        #expect(l.rows.map(\.id) == ["", "carried", "a", "b", "q"])
        #expect(l.rows[1].ticks.isEmpty, "a call after the turn's end is not on it")
    }

    /// The list counts an open subagent from its own start to now; the row's
    /// time says the same even where the bar stops: a turn that ended while
    /// it still waited (“0s” beside the list's “waits for you · 37 s”), one
    /// carried over from before the turn.
    @Test func anOpenSubagentsTimeRunsFromItsStartToNow() {
        let l = Self.layout(turnEnd: t0 + 100_000, now: t0 + 500_000)
        let q = l.rows[4], carried = l.rows[1], a = l.rows[2]
        #expect(q.openFor == 470, "started at 30 s, now at 500 s")
        #expect(q.ran(turnDuration: l.duration) == 470)
        #expect(carried.openFor == 530, "started 30 s before the turn")
        #expect(a.openFor == nil && a.ran(turnDuration: l.duration) == 60, "an ended one: its own bar")
        #expect(l.rows[0].openFor == nil, "the agent's row has none")
    }

    @Test func quietFromALongSilence() {
        let l = Self.layout()
        // q: its last entry at 40 s, now at 180 s.
        #expect(l.rows[4].quietFrom == 40)
        // carried: its last entry at 150 s, only 30 s ago.
        #expect(l.rows[1].quietFrom == nil)
        #expect(l.rows[2].quietFrom == nil, "an ended one is not quiet")
        // Exactly a minute after its last entry.
        let edge = Self.layout(now: t0 + 100_000)
        #expect(edge.rows.first { $0.id == "q" }?.quietFrom == 40)
        let before = Self.layout(now: t0 + 99_999)
        #expect(before.rows.first { $0.id == "q" }?.quietFrom == nil)
    }

    @Test func durationIsAtLeastASecond() {
        let l = TimelineLayout.make(subagents: [], entries: [], turnStartMs: 500, turnEndMs: 500, nowMs: 500)
        #expect(l.duration == 1 && l.rows.count == 1)
    }

    @Test func xFitsTheTurnToTheWidth() {
        let l = TimelineLayout(rows: [], duration: 180, turnStartMs: 0)
        #expect(l.x(0, width: 600) == 0)
        #expect(l.x(90, width: 600) == 300)
        #expect(l.x(180, width: 600) == 600)
        #expect(l.x(400, width: 600) == 600, "clamped to the width")
    }

    @Test func axisStepsKeepLabelsApart() {
        let short = TimelineLayout(rows: [], duration: 180, turnStartMs: 0)
        #expect(short.axis(width: 600) == [0, 30, 60, 90, 120, 150, 180])
        #expect(short.axis(width: 300) == [0, 60, 120, 180], "30 s would be 50 pt, 60 s is 100 pt")
        let long = TimelineLayout(rows: [], duration: 1500, turnStartMs: 0)
        #expect(long.axis(width: 600) == [0, 300, 600, 900, 1200, 1500], "compressed: 5 min steps")
        let huge = TimelineLayout(rows: [], duration: 100_000, turnStartMs: 0)
        #expect(huge.axis(width: 100).prefix(2) == [0, 3600], "beyond every step: the largest")
    }

    @Test func labels() {
        #expect(TimelineLayout.label(0) == "0:00")
        #expect(TimelineLayout.label(150) == "2:30")
        #expect(TimelineLayout.label(725.9) == "12:05")
        #expect(TimelineLayout.label(3600) == "1:00:00")
        #expect(TimelineLayout.label(3725) == "1:02:05")
    }

    @Test func labelsNextToTheNowLineHide() {
        let l = TimelineLayout(rows: [], duration: 200, turnStartMs: 0)
        // 1 s = 3 pt at 600 pt.
        #expect(l.hidesLabel(120, nowAt: 125, width: 600), "15 pt away")
        #expect(!l.hidesLabel(120, nowAt: 128, width: 600), "24 pt away")
        #expect(!l.hidesLabel(120, nowAt: nil, width: 600))
    }

    @Test func hitFindsTheTickThenTheBar() {
        let row = TimelineRow(id: "a", task: "t", depth: 1, status: SubagentStatus.done, start: 10, end: 50,
                              ticks: [TimelineTick(t: 20, seq: 7, edit: false, text: ""),
                                      TimelineTick(t: 21, seq: 8, edit: true, text: "")],
                              ended: true)
        let open = TimelineRow(id: "o", task: "t", depth: 1, status: SubagentStatus.running, start: 90, end: nil)
        let l = TimelineLayout(rows: [row, open], duration: 100, turnStartMs: 0)
        // 1 s = 6 pt at 600 pt: ticks at 120 and 126, bar 60…300.
        let tick = l.hit(x: 121, row: 0, width: 600)
        #expect(tick?.subagent == "a" && tick?.seq == 7)
        #expect(l.hit(x: 125, row: 0, width: 600)?.seq == 8, "the nearer tick")
        #expect(l.hit(x: 130, row: 0, width: 600)?.seq == 8, "within 4 pt")
        let bar = l.hit(x: 200, row: 0, width: 600)
        #expect(bar?.subagent == "a" && bar?.seq == nil)
        #expect(l.hit(x: 30, row: 0, width: 600) == nil, "before the bar")
        #expect(l.hit(x: 400, row: 0, width: 600) == nil, "after it")
        #expect(l.hit(x: 599, row: 1, width: 600)?.subagent == "o", "an open bar runs to now")
        #expect(l.hit(x: 100, row: 5, width: 600) == nil)
    }
}
