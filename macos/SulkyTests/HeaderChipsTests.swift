import AppKit
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The header's chip row (HeaderChips): the Subagents popover's order and
/// a row that never widens the header.
@MainActor
struct HeaderChipsTests {
    private func run(_ id: String, parent: String = "", depth: Int = 0) -> Subagent {
        Subagent(id: id, status: SubagentStatus.done, depth: depth, parent: parent)
    }

    /// Top-level runs newest first, each followed by the runs it started,
    /// again newest first; the list arrives in start order.
    @Test func testSubagentsNestedNewestFirst() {
        let list = [run("a"), run("a1", parent: "a", depth: 1), run("b"), run("a2", parent: "a", depth: 1),
                    run("a1x", parent: "a1", depth: 2), run("c")]
        #expect(SubagentWords.ordered(list).map(\.id) == ["c", "b", "a", "a2", "a1", "a1x"])
    }

    /// A run whose parent is not listed counts as top level; a cycle in
    /// `parent` neither hides nor repeats a run.
    @Test func testSubagentsOrphansAndCycles() {
        let orphan = [run("a"), run("x", parent: "gone", depth: 1)]
        #expect(SubagentWords.ordered(orphan).map(\.id) == ["x", "a"])
        let cycle = [run("p", parent: "q"), run("q", parent: "p"), run("self", parent: "self")]
        let ids = SubagentWords.ordered(cycle).map(\.id)
        #expect(ids.count == 3 && Set(ids) == ["p", "q", "self"])
        #expect(SubagentWords.ordered([]).isEmpty)
    }

    /// More chips than the column holds: the header keeps the column's
    /// width, the chips are clipped at its edge.
    @Test func testChipRowDoesNotWidenHeader() {
        let header = SessionHeader(workspace: "checkout-v2", project: "shop", session: Session(id: "s", state: SessionState.running),
                                   chips: { AnyView(Scenes.wideChips) })
        let host = NSHostingController(rootView: header)
        let size = host.sizeThatFits(in: CGSize(width: 420, height: 400))
        #expect(size.width <= 420, "the header is \(size.width) pt wide")
    }

    /// The Branch and PR chips open the files sidebar on Changes (their
    /// popovers are gone); from the Board too.
    @Test func branchChipOpensChanges() {
        var status = Fixtures.status
        for i in status.rows.indices { for j in status.rows[i].workspace.repos.indices { status.rows[i].workspace.repos[j].isGit = true } }
        let model = AppModel.staged(status: status, inbox: [], selected: "shop/checkout-v2", diff: Fixtures.checkoutDiff)
        model.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .all, preview: nil)
        #expect(!model.filesSidebarOpen && model.files.lens == .all)
        HeaderChips.openChanges(model)
        #expect(model.filesSidebarOpen && model.files.lens == .changed)
        model.files.lens = .agent
        model.view = .board
        HeaderChips.openChanges(model)
        #expect(model.filesSidebarBoard && model.files.lens == .changed)
        #expect(HeaderChips.changesTooltip.hasSuffix("⌥⌘1"))
    }

    /// The header chip shows pull request state. Its checks appear in the Changes lens.
    @Test func prChipSaysTheState() {
        var pr = WorkspaceRepo(prNumber: 57, prState: "draft", prChecks: "pending")
        #expect(PullRequestWords.state(pr) == "draft", "not “checks running”")
        pr.prState = "open"
        pr.prChecks = "success"
        pr.prMergeable = true
        #expect(PullRequestWords.state(pr) == "open", "not “ready to merge”")
        pr.prChecks = "failure"
        #expect(PullRequestWords.state(pr) == "open")
        pr.prState = "merged"
        #expect(PullRequestWords.state(pr) == "merged")
        pr.prState = "closed"
        #expect(PullRequestWords.state(pr) == "closed")
        // The checks are in the Changes lens's pull request line.
        pr.prState = "draft"
        pr.prChecks = "pending"
        #expect(ProjectGit.checksWord(pr) == "checks running")
    }

    /// The fold: every chip while all fit, else as many as fit before “+n”.
    @Test func foldCountsWhatFits() {
        let w: [CGFloat?] = [120, 60, 50, 80]
        // 120+60+50+80 + 3·6 = 328
        #expect(HeaderChips.shown(w, more: 30, available: 328) == 4)
        #expect(HeaderChips.shown(w, more: 30, available: 327) == 3, "120+60+50, then 6 + “+1”")
        #expect(HeaderChips.shown(w, more: 30, available: 222) == 2, "120+6+60, then 6 + “+2”")
        #expect(HeaderChips.shown(w, more: 30, available: 221) == 1)
        #expect(HeaderChips.shown(w, more: 30, available: 100) == 0, "only “+4”")
        #expect(HeaderChips.shown([nil, nil], more: 30, available: 10) == 2, "not measured yet: all")
        #expect(HeaderChips.shown([], more: 30, available: 0) == 0)
    }

    /// The hairline between the groups counts in the fold (HeaderChipFold).
    @Test func foldCountsTheHairline() {
        let w: [CGFloat?] = [120, 60, 50, 80]
        // Branch | PR, Plan, Run: 328 + spacing + 1 for the rule.
        #expect(HeaderChips.shown(w, objectsFrom: 1, more: 30, available: 335) == 4)
        #expect(HeaderChips.shown(w, objectsFrom: 1, more: 30, available: 334) == 3)
    }

    // MARK: The Subagents popover's List | Timeline

    /// The capsule's two views in order; the list until something else is
    /// stored, and `L` flips what is stored.
    @Test func subagentsViewDefaultsToTheListAndToggles() throws {
        #expect(SubagentsView.allCases == [.list, .timeline])
        #expect(SubagentsView.list.title == "List" && SubagentsView.timeline.title == "Timeline")
        let defaults = try #require(UserDefaults(suiteName: "HeaderChipsTests.subagentsView"))
        defaults.removePersistentDomain(forName: "HeaderChipsTests.subagentsView")
        #expect(SubagentsView.stored(defaults) == .list, "nothing stored: the list")
        SubagentsView.toggleStored(defaults)
        #expect(defaults.string(forKey: SubagentsView.key) == "timeline")
        SubagentsView.toggleStored(defaults)
        #expect(SubagentsView.stored(defaults) == .list)
        defaults.set("chart", forKey: SubagentsView.key)
        #expect(SubagentsView.stored(defaults) == .list, "an unknown choice: the list")
        defaults.removePersistentDomain(forName: "HeaderChipsTests.subagentsView")
    }

    /// `L` is the popover's own key, as `x` is; from the palette it
    /// switches and opens the popover.
    @Test func subagentsViewKey() {
        let c = AppCommand.command(.subagentsView)
        #expect(c.key == "L" && c.scope == .subagentList && c.menu == .none && c.shortcut == nil && c.help == nil)
        #expect(AppCommand.forKey("L", scopes: [.subagentList])?.id == .subagentsView)
        #expect(AppCommand.forKey("L", scopes: [.main]) == nil, "outside the popover L does nothing")

        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2", subagents: Fixtures.subagents)
        let before = UserDefaults.standard.string(forKey: SubagentsView.key)
        defer { UserDefaults.standard.set(before, forKey: SubagentsView.key) }
        let was = SubagentsView.stored()
        #expect(c.isEnabled(model))
        c.run(model)
        #expect(SubagentsView.stored() == was.other && model.showSubagents)
    }

    /// The list keeps its 680 pt; the timeline is about 880 pt, narrower
    /// in a narrow window.
    @Test func timelineIsWiderButFitsTheWindow() {
        func width(_ view: SubagentsView, window: CGFloat) -> CGFloat {
            let p = SubagentsPopover(subagents: Fixtures.fanOutSubagents, entries: Fixtures.fanOutEntries, finished: 1,
                                     windowWidth: window, staged: view)
            return NSHostingController(rootView: p).sizeThatFits(in: CGSize(width: 2000, height: 2000)).width
        }
        #expect(width(.list, window: 1328) == 680)
        #expect(width(.timeline, window: 1328) == 880)
        #expect(width(.timeline, window: 800) == 720)
    }

    /// Check the labels for parallel subagents on the timeline.
    @Test func timelineRowWords() {
        let t = Fixtures.inTurn(0, started: Fixtures.fanOutStarted)
        let l = TimelineLayout.make(subagents: Fixtures.fanOutSubagents, entries: Fixtures.fanOutEntries,
                                    turnStartMs: t, turnEndMs: nil, nowMs: Fixtures.ago(0))
        #expect(l.rows.map { SubagentTimelineWords.name($0) } == ["Agent", "Explore src/cart", "Explore src/api", "Explore src/legacy", "Explore test/", "Explore scripts/"])
        #expect(l.rows.map { SubagentTimelineWords.time($0, duration: l.duration, number: 2) }
            == ["turn 2", "46s", "1m 8s", "quiet 1m 52s", "40s", "failed · 21s"])
        #expect(SubagentTimelineWords.time(l.rows[0], duration: l.duration, number: nil) == "", "no number, no words")
        let running = TimelineTurnChoice(turn: TimelineTurn(startMs: t, endMs: nil, endSeq: nil), number: 2)
        #expect(SubagentTimelineWords.head(running, duration: l.duration) == "turn 2 · 2m 30s so far")
        let ended = TimelineTurnChoice(turn: TimelineTurn(startMs: t, endMs: t + 100_000, endSeq: 9), number: nil)
        #expect(SubagentTimelineWords.head(ended, duration: 100) == "1m 40s")
        #expect(SubagentTimeline.split("Read src/cart/line.ts") == ("Read", "src/cart/line.ts"))
        #expect(SubagentTimeline.split("Thinking") == ("Thinking", ""))
    }

    /// Check the VoiceOver description for each timeline row.
    @Test func timelineRowsSpoken() {
        let t = Fixtures.inTurn(0, started: Fixtures.timelineStarted)
        let l = TimelineLayout.make(subagents: Fixtures.timelineSubagents, entries: Fixtures.timelineEntries,
                                    turnStartMs: t, turnEndMs: nil, nowMs: Fixtures.ago(0))
        #expect(l.rows.map(\.id) == ["", "agent-1", "agent-1-b", "agent-2"])
        let spoken = l.rows.map { SubagentTimelineWords.spoken($0, duration: l.duration, number: 4) }
        #expect(spoken == [
            "Agent, turn 4, running 2 minutes 48 seconds, 4 calls",
            "Find every caller of lineTax(), waits for you, started at 0:14, running 2 minutes 34 seconds, 4 calls, waits since 2:26",
            "Read the invoice callers, running, started at 2:10, running 38 seconds, 3 calls",
            "Check the tax tests for per-line rounding, done, started at 0:15, took 1 minute 5 seconds, 5 calls",
        ])
    }

    /// The turn menu: newest first, the running turn always, an earlier
    /// one only when a subagent worked in it; numbers from the history.
    @Test func timelineTurnChoices() {
        let old = Subagent(id: "old", task: "Look around", status: SubagentStatus.done, startedAt: Fixtures.ago(590), endedAt: Fixtures.ago(550), depth: 1)
        let earlier = [
            Entry(seq: 1, ts: Fixtures.ago(600), kind: "prompt", text: "first"),
            Entry(seq: 2, ts: Fixtures.ago(500), kind: "turn_end", text: "end_turn"),
            Entry(seq: 3, ts: Fixtures.ago(400), kind: "prompt", text: "second, no subagents"),
            Entry(seq: 4, ts: Fixtures.ago(300), kind: "turn_end", text: "end_turn"),
        ]
        let choices = SubagentTimelineWords.choices(subagents: [old] + Fixtures.timelineSubagents, entries: earlier + Fixtures.timelineEntries,
                                                    numbers: [2: 1, 4: 2], finished: 3)
        #expect(choices.map(\.number) == [4, 1])
        #expect(choices.map(\.running) == [true, false])
        #expect(choices.last?.turn == TimelineTurn(startMs: Fixtures.ago(600), endMs: Fixtures.ago(500), endSeq: 2))
        #expect(SubagentTimelineWords.choices(subagents: [], entries: [], numbers: [:], finished: 0).isEmpty)
    }
}

/// The activity line's words for a subagent's approval.
@MainActor
struct ActivityLineTests {
    private let session = Session(id: "s1", state: SessionState.needsApproval, turnStartedAt: 1_000)

    @Test func theOpenApprovalDecidesWhoAsks() {
        let entries = [
            Entry(seq: 1, ts: 1_000, kind: "prompt", text: "go"),
            Entry(seq: 2, ts: 1_100, kind: "subagent", text: "Find callers", toolCallId: "sa1", spawns: "a1", agentStatus: "running"),
            Entry(seq: 3, ts: 1_200, kind: "permission", text: "Run grep", toolCallId: "t3", parent: "sa1", subagent: "a1", toolKind: "execute"),
            Entry(seq: 4, ts: 1_300, kind: "permission", text: "Run npm test", toolCallId: "t4", toolKind: "execute"),
        ]
        // The agent's own ask came last, but the open one is the subagent's.
        let sub = Approval(id: "s1:3", sessionId: "s1", requestSeq: 3)
        let a = ActivityLine.Activity.from(entries, session: session, approval: sub)
        #expect(a?.what == "waiting for you" && a?.note == "subagent asks")
        // The open one is the agent's own, though a subagent asked before.
        let own = Approval(id: "s1:4", sessionId: "s1", requestSeq: 4)
        let b = ActivityLine.Activity.from(Array(entries.prefix(3)) + [entries[3]], session: session, approval: own)
        #expect(b?.note == "" && b?.waitingForYou == true)
        // The daemon's name for the subagent is enough on its own.
        #expect(ActivityLine.Activity.asksForSubagent(Approval(requestSeq: 99, subagent: "Find callers"), entries: entries))
        #expect(!ActivityLine.Activity.asksForSubagent(own, entries: entries))
        // No open approval: no “subagent asks”.
        #expect(ActivityLine.Activity.from(entries, session: session)?.note == "")
    }

    /// While the agent only waits on its subagents the line counts them and
    /// names no task (the strip's tiles carry it).
    @Test func waitingOnSubagentsNamesNoTask() {
        let running = Session(id: "s1", state: SessionState.running, turnStartedAt: 1_000)
        let entries = [
            Entry(seq: 1, ts: 1_000, kind: "prompt", text: "go"),
            Entry(seq: 2, ts: 1_100, kind: "subagent", text: "Find callers", toolCallId: "sa1", spawns: "a1", agentStatus: "running",
                  toolStatus: "completed"),
            Entry(seq: 3, ts: 1_200, kind: "tool_call", text: "Run grep", toolCallId: "t3", parent: "sa1", subagent: "a1", toolKind: "execute"),
        ]
        let a = ActivityLine.Activity.from(entries, session: running, subagentsWorking: 3)
        #expect(a?.what == String(localized: "Waiting on \(3) subagents") && a?.what.contains("Find callers") == false)
        // Without the session's subagents: counted from the entries, at least one.
        #expect(ActivityLine.Activity.from(entries, session: running)?.what == String(localized: "Waiting on \(1) subagents"))
    }

    /// A joke word only where the line said “Thinking”; real work keeps its
    /// words, VoiceOver keeps “Thinking”.
    @Test func aJokeWordOnlyWhereItThinks() {
        let running = Session(id: "s1", state: SessionState.running, turnStartedAt: 1_000)
        let prompt = Entry(seq: 1, ts: 1_000, kind: "prompt", text: "go")
        func activity(_ e: Entry?) -> ActivityLine.Activity? {
            ActivityLine.Activity.from([prompt] + (e.map { [$0] } ?? []), session: running)
        }
        for e in [nil,
                  Entry(seq: 2, ts: 1_100, kind: "thought", text: "hm"),
                  Entry(seq: 2, ts: 1_100, kind: "message", text: "ok"),
                  Entry(seq: 2, ts: 1_100, kind: "tool_call", text: "Read a.ts", toolCallId: "t", toolKind: "read", toolStatus: "completed"),
                  Entry(seq: 2, ts: 1_100, kind: "tool_call", text: "Think", toolCallId: "t", toolKind: "think")] {
            let a = activity(e)
            #expect(a?.thinking == true && a?.what == String(localized: "Thinking"), "\(String(describing: e?.kind))")
        }
        let edit = activity(Entry(seq: 2, ts: 1_100, kind: "tool_call", text: "Edit src/cart/tax.ts", toolCallId: "t", toolKind: "edit"))
        #expect(edit?.thinking == false && edit?.argument == "src/cart/tax.ts")
        let ask = ActivityLine.Activity.from([prompt], session: session)
        #expect(ask?.thinking == false && ask?.waitingForYou == true)
    }

    /// The words come with the app, in the JSON's shape.
    @Test func theWordsAreInTheBundle() {
        let words = ActivityTicker.bundled
        #expect(words.standard.count > 100 && !words.easterEggs.isEmpty)
    }
}
