import Foundation
import SulkyKit
import Testing

/// The transcript's blocks (Transcript README, StepTrail): built from a
/// session's entries, tied into one spine per turn, finished turns and
/// command runs folded, plan rows placed.
struct TranscriptBlocksTests {
    /// A block as text, to compare two lists.
    static func sig(_ b: TranscriptBlock) -> String {
        switch b {
        case .prompt(let e): "prompt \(e.seq)"
        case .message(let e, _): "message \(e.seq)"
        case .thought(let e, _): "thought \(e.seq)"
        case .tools(let es, _), .kept(let es, _): "tools \(es.map(\.seq))"
        case .run(let r, _): "run \(r.run.all.first ?? 0)\(r.open ? " open" : "") \(r.rows.map(\.seq))"
        case .subagent(let spawn, let kids, let ended, _): "subagent \(spawn.seq) \(kids.map(\.seq)) \(ended)"
        case .turnEnd(let e, let s, _): "turn_end \(e.seq) \(s.map(String.init) ?? "-")"
        case .error(let e, _): "error \(e.seq)"
        case .other(let e): "other \(e.seq)"
        case .fold(let f, _): "fold \(f.end)\(f.open ? " open" : "")"
        case .step(let s, _): "step \(s.head)\(s.open ? " open" : "")"
        case .activity: "activity"
        case .plan(let p, _): "plan \(p.anchor)"
        }
    }

    /// A block's place on the spine as “jg”: joined above, goes on below.
    static func places(_ blocks: [TranscriptBlock]) -> [String] {
        blocks.map { "\(Self.sig($0).split(separator: " ").first ?? "") \($0.onTrail ? "\($0.trail.joined ? "j" : "-")\($0.trail.goesOn ? "g" : "-")" : "")" }
    }

    /// A subagent that starts one of its own, between tool calls.
    static var nested: [Entry] {
        [
            Entry(seq: 1, kind: "prompt", text: "go"),
            Entry(seq: 2, kind: "tool_call", text: "Read a.ts", toolCallId: "t1", toolKind: "read"),
            Entry(seq: 3, kind: "subagent", text: "Outer", toolCallId: "s1", spawns: "a1", agentStatus: "running", toolStatus: "completed"),
            Entry(seq: 4, kind: "tool_call", text: "Grep x", toolCallId: "t2", parent: "s1", subagent: "a1", toolKind: "search"),
            Entry(seq: 5, kind: "subagent", text: "Inner", toolCallId: "s2", parent: "s1", subagent: "a1", spawns: "a2", agentStatus: "done"),
            Entry(seq: 6, kind: "tool_call", text: "Read b.ts", toolCallId: "t3", parent: "s2", subagent: "a2", toolKind: "read"),
            Entry(seq: 7, kind: "tool_call", text: "Read c.ts", toolCallId: "t4", parent: "s1", subagent: "a1", toolKind: "read"),
            Entry(seq: 8, kind: "tool_call", text: "Edit a.ts", toolCallId: "t5", toolKind: "edit"),
            Entry(seq: 9, kind: "message", text: "done"),
            Entry(seq: 10, kind: "tool_call", text: "Run go test", toolCallId: "t6", toolKind: "execute"),
            Entry(seq: 11, kind: "turn_end", text: "end_turn"),
        ]
    }

    /// One spine per turn: every block from the turn's first
    /// agent block to its end is a node on it; the turn end is the last.
    @Test func trailPositions() {
        let blocks = TranscriptBlock.blocks(Self.nested)
        let trail = Self.places(blocks)
        #expect(trail == ["prompt ", "tools -g", "subagent jg", "tools jg", "message jg", "tools jg", "turn_end j-"], "\(trail)")
        // Calls stand 4 pt apart; a message more calls follow starts a step
        // 20 pt down and stands 6 pt above its own calls.
        #expect(blocks[1].trail.below == StepTrail.tight && blocks[2].trail.above == StepTrail.tight)
        #expect(blocks[3].trail.below == StepTrail.step && blocks[4].trail.above == StepTrail.step && blocks[4].trail.below == StepTrail.own)
        #expect(blocks[4].trail.interim && !blocks[3].trail.interim)
        #expect(blocks[6].trail.above == StepTrail.tight && blocks[6].trail.below == 0)
        // Inside the outer subagent: a call, the inner subagent, a call –
        // one inner run; the inner one's call is its own.
        guard case .subagent(_, let kids, let ended, _) = blocks[2] else { Issue.record("no subagent"); return }
        #expect(kids.map(\.seq) == [4, 5, 6, 7], "grandchildren belong to the outer branch")
        #expect(!ended, "running by its status, though its call completed")
        let inner = TranscriptBlock.blocks(kids)
        #expect(inner.map { "\($0.trail.joined)\($0.trail.goesOn)" } == ["falsetrue", "truetrue", "truefalse"])
        guard case .subagent(_, let grand, let innerEnded, _) = inner[1] else { Issue.record("no inner subagent"); return }
        #expect(grand.map(\.seq) == [6] && innerEnded)
    }

    /// Claude's background Task call completes at launch: the branch is
    /// not folded as done while the subagent works; `unknown` folds once
    /// the run that started it ended, never reading as done.
    @Test func subagentStatusIsNotItsCall() {
        let spawn = Entry(seq: 2, kind: "subagent", text: "Survey", toolCallId: "s", toolStatus: "completed")
        let kid = Entry(seq: 3, kind: "tool_call", text: "ls", toolCallId: "t", parent: "s", toolStatus: "completed")
        func ended(_ es: [Entry]) -> Bool? {
            TranscriptBlock.blocks(es).compactMap { if case .subagent(_, _, let e, _) = $0 { e } else { nil } }.first
        }
        #expect(ended([spawn, kid]) == false, "completed call, no status, no turn end: still running")
        var running = spawn
        running.agentStatus = SubagentStatus.running
        #expect(ended([running, kid, Entry(seq: 4, kind: "turn_end", text: "end_turn")]) == false, "the daemon says running")
        var waits = spawn
        waits.agentStatus = SubagentStatus.waits
        #expect(ended([waits, kid]) == false)
        var done = spawn
        done.agentStatus = SubagentStatus.done
        #expect(ended([done, kid]) == true)
        #expect(ended([spawn, kid, Entry(seq: 4, kind: "turn_end", text: "end_turn")]) == true, "no status after the run: unknown, folded")
        #expect(TranscriptBlock.status(of: spawn, lastTurnEnd: 4, after: 3) == SubagentStatus.unknown)
    }

    /// One spine per turn: a message, a thought or an error is a node on
    /// it (a message no longer ends the trail); your prompt and the
    /// daemon's own lines stand between spines; a turn end closes one.
    @Test func oneSpinePerTurn() {
        func blocks(_ kind: String) -> [TranscriptBlock] {
            TranscriptBlock.blocks([Entry(seq: 1, kind: "tool_call", text: "ls", toolCallId: "a"),
                                    Entry(seq: 2, kind: kind, text: "x"),
                                    Entry(seq: 3, kind: "tool_call", text: "cat", toolCallId: "b")])
        }
        for kind in ["message", "error", "thought"] {
            let b = blocks(kind)
            #expect(b.count == 3 && b.allSatisfy(\.onTrail), "\(kind)")
            #expect(b.map { "\($0.trail.joined)\($0.trail.goesOn)" } == ["falsetrue", "truetrue", "truefalse"], "\(kind) is a node")
        }
        for kind in ["prompt", "system"] {
            let b = blocks(kind)
            #expect(b.count == 3, "\(kind)")
            #expect(b.first?.trail == TrailLink() && b.last?.trail == TrailLink(), "\(kind) stands between spines")
            #expect(!b[1].onTrail, "\(kind)")
        }
        let b = blocks("turn_end")
        #expect(Self.places(b) == ["tools -g", "turn_end j-", "tools --"], "the turn end is its spine's last node")
    }

    /// A turn that worked, then the next one still running.
    static var twoTurns: [Entry] {
        [
            Entry(seq: 1, ts: 0, kind: "prompt", text: "Round per order"),
            Entry(seq: 2, ts: 1_000, kind: "thought", text: "where"),
            Entry(seq: 3, ts: 2_000, kind: "tool_call", text: "Read a.ts", toolCallId: "t1", toolKind: "read"),
            Entry(seq: 4, ts: 3_000, kind: "tool_call", text: "Read b.ts", toolCallId: "t2", toolKind: "read"),
            Entry(seq: 5, ts: 4_000, kind: "message", text: "I'll move it."),
            Entry(seq: 6, ts: 5_000, kind: "tool_call", text: "Edit a.ts +12 −3", toolCallId: "t3", toolKind: "edit"),
            Entry(seq: 7, ts: 6_000, kind: "tool_call", text: "Edit b.ts +6 −1", toolCallId: "t4", toolKind: "edit"),
            Entry(seq: 8, ts: 7_000, kind: "tool_call", text: "npm test", toolCallId: "t5", toolKind: "execute", toolStatus: "failed"),
            Entry(seq: 9, ts: 8_000, kind: "tool_failed", text: "failed npm test – exited 1", toolCallId: "t5", toolKind: "execute"),
            Entry(seq: 10, ts: 9_000, kind: "tool_call", text: "npm test", toolCallId: "t6", toolKind: "execute"),
            Entry(seq: 11, ts: 10_000, kind: "message", text: "Tax is rounded once per order."),
            Entry(seq: 12, ts: 100_000, kind: "turn_end", text: "end_turn"),
            Entry(seq: 13, ts: 110_000, kind: "prompt", text: "Now the coupons"),
            Entry(seq: 14, ts: 111_000, kind: "tool_call", text: "Read c.ts", toolCallId: "t7", toolKind: "read"),
        ]
    }

    /// Every finished turn folds its work, the latest too: the prompt, a
    /// failure, the last answer and the turn end stay; the running turn
    /// stays open with the activity line at its end.
    @Test func finishedTurnsFold() {
        let blocks = TranscriptBlock.blocks(Self.twoTurns)
        let shown = TranscriptBlock.folded(blocks, activity: true)
        #expect(shown.map(Self.sig) == ["prompt 1", "fold 12", "tools [8]", "message 11", "turn_end 12 100", "prompt 13", "tools [14]", "activity"],
                "\(shown.map(Self.sig))")
        #expect(Self.places(shown) == ["prompt ", "fold -g", "tools jg", "message jg", "turn_end j-", "prompt ", "tools --", "activity "], "the activity line is off the spine")
        guard case .fold(let f, _) = shown[1] else { Issue.record("no fold"); return }
        #expect(f.key == "12" && !f.open)
        // The failed call marks its own row and stays: it counts as a failure,
        // not as a command.
        #expect(f.summary.counts == [.read: 2, .edit: 2, .command: 1] && f.summary.added == 18 && f.summary.deleted == 4,
                "\(f.summary.counts) +\(f.summary.added) −\(f.summary.deleted)")
        #expect(f.hidden == [2, 3, 4, 5, 6, 7, 10], "the thought folds too; the failed call stays")
        #expect(shown.map(\.id).count == Set(shown.map(\.id)).count, "ids stay unique")

        // Opened by the person: the fold row, then every step.
        let open = TranscriptBlock.folded(blocks, open: ["12": true])
        #expect(open.map(Self.sig) == ["prompt 1", "fold 12 open", "thought 2", "tools [3, 4]", "message 5", "tools [6, 7, 8, 10]", "message 11",
                                       "turn_end 12 100", "prompt 13", "tools [14]"], "\(open.map(Self.sig))")
        // ⌥⌘O: the tools' output shows, nothing folds.
        #expect(TranscriptBlock.folded(blocks, keepOpen: true).map(Self.sig) == blocks.map(Self.sig))
        // An earlier run's turns by its own key.
        guard case .fold(let earlier, _)? = TranscriptBlock.folded(blocks, run: "s0").dropFirst().first else { Issue.record("no fold"); return }
        #expect(earlier.key == "s0/12")
    }

    /// Never folded away: a permission that waits, a subagent still
    /// running (by what `session.subagents` says, when it says it); a turn
    /// with nothing to count does not fold.
    @Test func whatNeverFolds() {
        var sub = Entry(seq: 3, kind: "subagent", text: "Find callers", toolCallId: "s1", spawns: "a1")
        sub.agentStatus = SubagentStatus.running
        let es = [
            Entry(seq: 1, kind: "prompt", text: "go"),
            Entry(seq: 2, kind: "tool_call", text: "Read a.ts", toolCallId: "t1", toolKind: "read"),
            sub,
            Entry(seq: 4, kind: "tool_call", text: "Grep x", toolCallId: "t2", parent: "s1", toolKind: "search"),
            Entry(seq: 5, kind: "tool_call", text: "npm test", toolCallId: "t3", toolKind: "execute"),
            Entry(seq: 6, kind: "permission", text: "npm test", toolCallId: "t3", toolKind: "execute"),
            Entry(seq: 7, kind: "turn_end", text: "end_turn"),
        ]
        let blocks = TranscriptBlock.blocks(es)
        #expect(TranscriptBlock.folded(blocks).map(Self.sig) == ["prompt 1", "fold 7", "subagent 3 [4] false", "tools [6]", "turn_end 7 0"])
        let done = ["a1": Subagent(id: "a1", status: SubagentStatus.done)]
        #expect(TranscriptBlock.folded(blocks, info: done).map(Self.sig) == ["prompt 1", "fold 7", "tools [6]", "turn_end 7 0"], "an ended one folds")

        let talk = TranscriptBlock.blocks([Entry(seq: 1, kind: "prompt"), Entry(seq: 2, kind: "thought"), Entry(seq: 3, kind: "message"), Entry(seq: 4, kind: "turn_end")])
        #expect(TranscriptBlock.folded(talk).map(Self.sig) == talk.map(Self.sig), "nothing to fold")
    }

    /// Parent ids in a circle: the earliest spawn of the circle heads a
    /// branch, the other one and both their calls hang under it; nothing
    /// is lost, nothing shows twice.
    @Test func parentCycleKeepsEveryEntry() {
        let es = [
            Entry(seq: 1, kind: "prompt", text: "go"),
            Entry(seq: 2, kind: "subagent", text: "A", toolCallId: "sa", parent: "sb"),
            Entry(seq: 3, kind: "tool_call", text: "ls", toolCallId: "t1", parent: "sa"),
            Entry(seq: 4, kind: "subagent", text: "B", toolCallId: "sb", parent: "sa"),
            Entry(seq: 5, kind: "tool_call", text: "cat", toolCallId: "t2", parent: "sb"),
            Entry(seq: 6, kind: "subagent", text: "Self", toolCallId: "ss", parent: "ss"),
            Entry(seq: 7, kind: "tool_call", text: "wc", toolCallId: "t3", parent: "ss"),
        ]
        let blocks = TranscriptBlock.blocks(es)
        let shown = blocks.flatMap(\.seqs).sorted()
        #expect(shown == [1, 2, 3, 4, 5, 6, 7], "\(shown)")
        let heads = blocks.compactMap { if case .subagent(let s, let kids, _, _) = $0 { "\(s.text):\(kids.map(\.seq))" } else { nil } }
        #expect(heads == ["A:[3, 4, 5]", "Self:[7]"], "\(heads)")
    }

    /// A nested spawn without a status inside a branch: the turn end of
    /// the whole transcript counts, though the branch's entries hold none.
    @Test func nestedSpawnJudgedByTheOuterTurnEnd() {
        var outer = Entry(seq: 2, kind: "subagent", text: "Outer", toolCallId: "so", spawns: "o")
        outer.agentStatus = SubagentStatus.running
        let inner = Entry(seq: 3, kind: "subagent", text: "Inner", toolCallId: "si", parent: "so")
        let call = Entry(seq: 4, kind: "tool_call", text: "ls", toolCallId: "t", parent: "si")
        let end = Entry(seq: 5, kind: "turn_end", text: "end_turn")
        guard case .subagent(_, let kids, false, _)? = TranscriptBlock.blocks([outer, inner, call, end]).first else {
            Issue.record("no open outer branch"); return
        }
        guard case .subagent(_, _, let innerEnded, _)? = TranscriptBlock.blocks(kids).first else { Issue.record("no inner branch"); return }
        #expect(innerEnded, "the run that started it ended: unknown, folded")
        #expect(kids.first?.agentStatus == SubagentStatus.unknown)
        // The focus passes the session's turn end in.
        guard case .subagent(_, _, let alone, _)? = TranscriptBlock.blocks([inner, call], lastTurnEnd: 5).first else { Issue.record("no branch"); return }
        #expect(alone)
        guard case .subagent(_, _, let early, _)? = TranscriptBlock.blocks([inner, call]).first else { Issue.record("no branch"); return }
        #expect(!early)
    }

    /// The info of `session.subagents` wins over the block's ended.
    @Test func endedByTheSessionsSubagents() {
        var spawn = Entry(seq: 1, kind: "subagent", toolCallId: "s", spawns: "a")
        spawn.agentStatus = SubagentStatus.running
        #expect(TranscriptBlock.ended(spawn, false, ["a": Subagent(id: "a", status: SubagentStatus.done)]))
        #expect(!TranscriptBlock.ended(spawn, false, [:]))
    }

    // MARK: The plan row and start warnings

    private func twoTurns() -> [Entry] {
        [Entry(seq: 2, kind: "prompt", text: "plan it"), Entry(seq: 3, kind: "message", text: "ok"),
         Entry(seq: 9, kind: "turn_end", text: "end_turn"),
         Entry(seq: 11, kind: "prompt", text: "go"), Entry(seq: 12, kind: "message", text: "done"),
         Entry(seq: 20, kind: "turn_end", text: "end_turn")]
    }

    @Test func thePlanRowStandsBeforeTheTurnEndOfItsTurn() {
        let entries = twoTurns()
        let item = PlanItem(markdown: "# Plan\n- a", outcome: "approved 11:18")
        let placement = PlanReader.placement(turn: 2, entries: entries, complete: true)
        let shown = TranscriptBlock.placing(item, placement, in: TranscriptBlock.folded(TranscriptBlock.blocks(entries), keepOpen: true))
        let kinds = shown.map { b -> String in
            switch b {
            case .prompt: "prompt"
            case .message: "message"
            case .turnEnd: "end"
            case .plan: "plan"
            default: "other"
            }
        }
        #expect(kinds == ["prompt", "message", "plan", "end", "prompt", "message", "end"])
        // It is a node on the spine, joined to the turn's blocks, and the spine goes on to the turn end.
        #expect(shown[2].onTrail && shown[2].trail.joined && shown[2].trail.goesOn)
        #expect(shown[1].trail.goesOn, "the spine reaches the plan row")
        #expect(shown[2].id == TranscriptBlock.plan(PlanItem(markdown: "", anchor: 9)).id, "its identity is the turn end it stands before")
    }

    @Test func thePlanRowStaysWhenTheTurnIsFolded() {
        let entries = twoTurns() + [Entry(seq: 5, kind: "tool_call", text: "Read a.ts", toolCallId: "t1", toolKind: "read", toolStatus: "completed")]
        let sorted = entries.sorted { $0.seq < $1.seq }
        let folded = TranscriptBlock.folded(TranscriptBlock.blocks(sorted))
        let shown = TranscriptBlock.placing(PlanItem(markdown: "# P"), .beforeTurnEnd(9), in: folded)
        guard let plan = shown.firstIndex(where: { if case .plan = $0 { true } else { false } }),
              case .turnEnd(let e, _, _) = shown[plan + 1] else { Issue.record("the plan row is not before the turn end"); return }
        #expect(e.seq == 9)
    }

    @Test func aPlanRowForARunningTurnStandsUnderItsWorkBeforeTheActivityLine() {
        let entries = Array(twoTurns().prefix(2))
        var blocks = TranscriptBlock.folded(TranscriptBlock.blocks(entries), activity: true)
        blocks = TranscriptBlock.placing(PlanItem(markdown: "# P"), .atEnd, in: blocks)
        guard case .plan(let item, _) = blocks[blocks.count - 2], case .activity = blocks[blocks.count - 1] else {
            Issue.record("expected the plan before the activity line"); return
        }
        #expect(item.anchor == 0)
    }

    /// Two turns, a plan in each: the first one arrived mid-turn, before a tool call.
    private func twoPlanTurns(texts: (String, String) = ("# First", "# Second")) -> [Entry] {
        [Entry(seq: 2, kind: "prompt", text: "plan it"), Entry(seq: 3, kind: "plan", text: texts.0),
         Entry(seq: 4, kind: "message", text: "ok"), Entry(seq: 9, kind: "turn_end", text: "end_turn"),
         Entry(seq: 11, kind: "prompt", text: "again"), Entry(seq: 12, kind: "plan", text: texts.1),
         Entry(seq: 13, kind: "message", text: "done"), Entry(seq: 20, kind: "turn_end", text: "end_turn")]
    }

    private func kinds(_ blocks: [TranscriptBlock]) -> [String] {
        blocks.map { b -> String in
            switch b {
            case .prompt: "prompt"
            case .message: "message"
            case .turnEnd: "end"
            case .plan(let p, _): "plan:" + p.markdown
            case .activity: "activity"
            case .other: "other"
            default: "?"
            }
        }
    }

    @Test func everyPlanEntryIsARowAtTheEndOfItsTurn() {
        let blocks = TranscriptBlock.blocks(twoPlanTurns())
        #expect(kinds(blocks) == ["prompt", "message", "plan:# First", "end", "prompt", "message", "plan:# Second", "end"],
                "never a dim text entry, and not where the plan arrived")
        // The same after folding, and each row is a node on its turn's spine.
        let folded = TranscriptBlock.folded(blocks)
        #expect(kinds(folded).filter { $0.hasPrefix("plan:") } == ["plan:# First", "plan:# Second"])
        for b in folded { if case .plan = b { #expect(b.onTrail && b.trail.joined && b.trail.goesOn) } }
        // The identity of a row is its entry, which the transcript's growth leaves alone.
        let ids = blocks.compactMap { b -> Int? in if case .plan = b { b.id } else { nil } }
        #expect(Set(ids).count == 2 && ids.allSatisfy { $0 < 0 })
    }

    @Test func aRunningTurnsPlanStandsUnderItsWorkBeforeTheActivityLine() {
        let entries = Array(twoPlanTurns().prefix(7)) // the second turn runs
        let blocks = TranscriptBlock.folded(TranscriptBlock.blocks(entries), activity: true)
        #expect(Array(kinds(blocks).suffix(3)) == ["message", "plan:# Second", "activity"])
    }

    @Test func aPlanRowSharesNoSeqWithThePermissionAfterIt() {
        let entries = [Entry(seq: 2, kind: "prompt", text: "plan it"), Entry(seq: 3, kind: "plan", text: "# P"),
                       Entry(seq: 3, kind: "permission", text: "Ready to code?", toolKind: "switch_mode"),
                       Entry(seq: 9, kind: "turn_end", text: "end_turn")]
        let blocks = TranscriptBlock.blocks(entries)
        #expect(TranscriptBlock.id(of: 3, in: blocks) == blocks.first { if case .tools = $0 { true } else { false } }?.id)
        #expect(Set(blocks.map(\.id)).count == blocks.count, "every block has its own identity")
    }

    @Test func aPlanEntryWithoutTextOrOfASubagentHasNoRow() {
        let entries = [Entry(seq: 2, kind: "prompt", text: "go"), Entry(seq: 3, kind: "plan", text: "  \n"),
                       Entry(seq: 4, kind: "plan", text: "# Sub", parent: "spawn-1"), Entry(seq: 9, kind: "turn_end", text: "end_turn")]
        #expect(!kinds(TranscriptBlock.blocks(entries)).contains { $0.hasPrefix("plan:") || $0 == "other" })
    }

    @Test func onlyTheLastPlansRowHasItsOutcomeAndReadPlan() {
        let entries = twoPlanTurns()
        let item = PlanItem(markdown: "# Second", outcome: "approved 11:18")
        let last = PlanReader.lastEntrySeq(in: entries, last: LastPlan(markdown: "# Second", path: "", at: 1, turn: 11, decided: nil))
        #expect(last == 12)
        let shown = TranscriptBlock.placingLast(item, entrySeq: last, .notLoaded, in: TranscriptBlock.folded(TranscriptBlock.blocks(entries)))
        let rows = shown.compactMap { b -> PlanItem? in if case .plan(let p, _) = b { p } else { nil } }
        #expect(rows.count == 2, "no third row")
        #expect(rows[0].markdown == "# First" && rows[0].outcome == nil && !rows[0].canRead, "older: readable in place, nothing else")
        #expect(rows[1].markdown == "# Second" && rows[1].outcome == "approved 11:18" && rows[1].canRead)
        #expect(rows[1].anchor == 12, "its identity is unchanged by the outcome")
    }

    @Test func aPlanEntryThatIsNotTheLastPlanIsAnOlderRow() {
        // The session's last plan is another text than both entries': they are both older rows,
        // and the last plan stands where its turn puts it.
        let entries = twoPlanTurns()
        let plan = LastPlan(markdown: "# Third", path: "", at: 1, turn: 11, decided: nil)
        let seq = PlanReader.lastEntrySeq(in: entries, last: plan)
        #expect(seq == nil)
        let shown = TranscriptBlock.placingLast(PlanItem(markdown: "# Third", outcome: "x"), entrySeq: seq,
                                                PlanReader.placement(turn: 11, entries: entries, complete: true),
                                                in: TranscriptBlock.folded(TranscriptBlock.blocks(entries)))
        #expect(kinds(shown).filter { $0.hasPrefix("plan:") } == ["plan:# First", "plan:# Second", "plan:# Third"])
        let rows = shown.compactMap { b -> PlanItem? in if case .plan(let p, _) = b { p } else { nil } }
        #expect(rows.prefix(2).allSatisfy { $0.outcome == nil && !$0.canRead })
    }

    @Test func withoutPlanEntriesTheLastPlanStandsWhereItsTurnPutsIt() {
        let entries = twoTurns() // an older daemon: no plan entries
        let plan = LastPlan(markdown: "# Plan\n- a", path: "", at: 1, turn: 2, decided: nil)
        let seq = PlanReader.lastEntrySeq(in: entries, last: plan)
        #expect(seq == nil)
        let shown = TranscriptBlock.placingLast(PlanItem(markdown: plan.markdown, outcome: "approved 11:18"), entrySeq: seq,
                                                PlanReader.placement(turn: 2, entries: entries, complete: true),
                                                in: TranscriptBlock.folded(TranscriptBlock.blocks(entries), keepOpen: true))
        #expect(kinds(shown) == ["prompt", "message", "plan:# Plan\n- a", "end", "prompt", "message", "end"])
        guard case .plan(let row, _) = shown[2] else { return }
        #expect(row.outcome == "approved 11:18" && row.canRead && row.seq == 0 && row.anchor == 9)
        #expect(TranscriptBlock.placingLast(nil, entrySeq: nil, .atEnd, in: shown).count == shown.count)
    }

    @Test func noPlaceMeansNoRow() {
        let blocks = TranscriptBlock.blocks(twoTurns())
        #expect(TranscriptBlock.placing(PlanItem(markdown: "# P"), .notLoaded, in: blocks).count == blocks.count)
        #expect(TranscriptBlock.placing(nil, .atEnd, in: blocks).count == blocks.count)
        #expect(TranscriptBlock.placing(PlanItem(markdown: "# P"), .beforeTurnEnd(99), in: blocks).count == blocks.count, "a turn end that is not shown")
    }

    @Test func aStartWarningIsASystemEntryOfTheSessionsWarnings() {
        let warning = "the agent's default model “gpt-5.5” is not available to this account – using gpt-6.3-astra"
        let e = Entry(seq: 3, kind: "system", text: warning)
        #expect(!StartWarnings.lines(of: e, known: [warning]).isEmpty)
        // Still a block of the transcript off the spine: drawn as a warning by the view.
        guard case .other(let o)? = TranscriptBlock.blocks([e]).first else { Issue.record("not an .other block"); return }
        #expect(o.seq == 3 && !TranscriptBlock.blocks([e])[0].onTrail)
    }

    @Test func aFlaggedSystemEntryIsAWarningWhileTheSessionHasNone() {
        let e = Entry(seq: 3, kind: "system", text: "model gone", warning: true)
        #expect(!StartWarnings.lines(of: e, known: []).isEmpty)
        guard case .other(let o)? = TranscriptBlock.blocks([e]).first else { Issue.record("not an .other block"); return }
        #expect(o.warning)
    }

    // MARK: Command runs (board 305)

    static func call(_ seq: Int, _ title: String, kind: String = "execute", status: String = "completed", started: Int = 0, ended: Int = 0) -> Entry {
        Entry(seq: seq, ts: seq * 1000, kind: "tool_call", text: title, toolCallId: "c\(seq)", toolKind: kind, toolStatus: status, startedTs: started, endedTs: ended)
    }

    /// A turn: prompt, `calls`, then a message and the turn end unless it still runs.
    static func turn(_ calls: [Entry], running: Bool = false) -> [Entry] {
        var es = [Entry(seq: 1, ts: 1000, kind: "prompt", text: "go")] + calls
        if !running {
            es.append(Entry(seq: 90, ts: 90_000, kind: "message", text: "done"))
            es.append(Entry(seq: 91, ts: 91_000, kind: "turn_end", text: "end_turn"))
        }
        return es
    }

    static let fiveCalls = [call(2, "Run a"), call(3, "Run b"), call(4, "Read c", kind: "read"), call(5, "Edit x.ts +1 −1", kind: "edit"),
                            call(6, "Run d"), call(7, "Run e"), call(8, "Run f")]

    /// The running turn folds a stretch of 3 and keeps the newest call under
    /// the head; the edit stays a row and splits the stretch.
    @Test func aRunFoldsInTheRunningTurn() {
        let blocks = TranscriptBlock.blocks(Self.turn(Self.fiveCalls, running: true))
        let shown = TranscriptBlock.folded(blocks)
        // The first stretch is 2 calls and a read (3): one head, nothing kept;
        // the edit; then the last 3, whose newest call stays.
        #expect(shown.map(Self.sig) == ["prompt 1", "run 2 []", "tools [5]", "run 6 [8]"], "\(shown.map(Self.sig))")
        guard case .run(let first, _) = shown[1], case .run(let last, _) = shown[3] else { Issue.record("no runs"); return }
        #expect(first.run.counts == [.command: 2, .read: 1] && !first.run.live)
        #expect(last.run.counts == [.command: 2] && last.run.live)
        #expect(shown.map(\.id).count == Set(shown.map(\.id)).count, "ids stay unique")
        #expect(shown.dropFirst().allSatisfy { $0.onTrail })
    }

    /// A finished turn folds to its row as before; opened, each run is one
    /// node, closed; the kept failed row of a closed turn is a closed row.
    @Test func aRunInAFinishedTurnShowsOnlyWhenItIsOpened() {
        let es = Self.turn([Self.call(2, "Run a"), Self.call(3, "Run b"), Self.call(4, "Run c"), Self.call(5, "Run npm test", status: "failed")])
        let blocks = TranscriptBlock.blocks(es)
        let closed = TranscriptBlock.folded(blocks)
        #expect(closed.map(Self.sig) == ["prompt 1", "fold 91", "tools [5]", "message 90", "turn_end 91 90"], "\(closed.map(Self.sig))")
        if case .kept = closed[2] {} else { Issue.record("the failed call stays as a kept row") }
        let open = TranscriptBlock.folded(blocks, open: ["91": true])
        #expect(open.map(Self.sig) == ["prompt 1", "fold 91 open", "run 2 [5]", "message 90", "turn_end 91 90"], "\(open.map(Self.sig))")
        guard case .run(let r, _) = open[2] else { Issue.record("no run"); return }
        #expect(r.key == RunBlock.key(call: "c2") && !r.open && r.run.failed == 1)
        // The person opened it: every call is a row, in order.
        let opened = TranscriptBlock.folded(blocks, open: ["91": true], runs: [r.key: true])
        #expect(opened.map(Self.sig) == ["prompt 1", "fold 91 open", "run 2 open [2, 3, 4, 5]", "message 90", "turn_end 91 90"], "\(opened.map(Self.sig))")
        // ⌥⌘O: nothing folds and every run is open, unless the person closed it.
        #expect(TranscriptBlock.folded(blocks, keepOpen: true).map(Self.sig)[1] == "run 2 open [2, 3, 4, 5]")
        #expect(TranscriptBlock.folded(blocks, runs: [r.key: false], keepOpen: true).map(Self.sig)[1] == "run 2 [5]")
        // An earlier run's key carries its session.
        #expect(RunBlock.key(run: "s0", call: "c2") == "call:s0/c2")
    }

    @Test func oneOrTwoCallsAndEditsAreNoRun() {
        let few = TranscriptBlock.blocks(Self.turn([Self.call(2, "Run a"), Self.call(3, "Run b")], running: true))
        #expect(TranscriptBlock.folded(few).map(Self.sig) == few.map(Self.sig))
        let edits = TranscriptBlock.blocks(Self.turn([Self.call(2, "Edit a +1", kind: "edit"), Self.call(3, "Edit b +1", kind: "edit"), Self.call(4, "Edit c +1", kind: "edit")], running: true))
        #expect(TranscriptBlock.folded(edits).map(Self.sig) == edits.map(Self.sig), "an edit never folds")
    }

    // MARK: Failures, thoughts, the streaming message

    /// A failure marks its own call's row, also across the agent's words
    /// and for any tool; a second line only when the row is not there.
    @Test func aFailureMarksItsCallsRow() {
        let es = [
            Entry(seq: 1, kind: "prompt", text: "go"),
            Entry(seq: 2, kind: "tool_call", text: "git ls-files | head -100", toolCallId: "c1", toolKind: "execute", toolStatus: "failed"),
            Entry(seq: 3, kind: "message", text: "Let me look."),
            Entry(seq: 4, kind: "tool_failed", text: "failed git ls-files | head -100", toolCallId: "c1", toolKind: "execute"),
            Entry(seq: 5, kind: "tool_failed", text: "failed npm test", toolCallId: "gone", toolKind: "execute"),
        ]
        let blocks = TranscriptBlock.blocks(es)
        #expect(blocks.map(Self.sig) == ["prompt 1", "tools [2]", "message 3", "tools [5]"])
        guard case .tools(let run, _) = blocks[1] else { Issue.record("no run"); return }
        #expect(run[0].toolStatus == "failed")
        // Never across turns: the next prompt ends the search.
        let next = TranscriptBlock.blocks(Array(es.prefix(2)) + [Entry(seq: 3, kind: "prompt", text: "again"), es[3]])
        #expect(next.map(Self.sig) == ["prompt 1", "tools [2]", "prompt 3", "tools [4]"])
    }

    @Test func aThoughtOfWhiteSpaceHasNoNode() {
        let blocks = TranscriptBlock.blocks([Entry(seq: 1, kind: "prompt", text: "go"), Entry(seq: 2, kind: "thought", text: "\n\n"),
                                             Entry(seq: 3, kind: "thought", text: "\n\n**Starting check**\n\nI look.")])
        #expect(blocks.map(Self.sig) == ["prompt 1", "thought 3"])
    }

    /// While a turn runs, the agent's last message streams: the daemon's
    /// own lines after it do not count, a tool call after it ends it.
    @Test func streamingMessage() {
        let msg = Entry(seq: 5, kind: "message", text: "Done.\n\nSources:\n- [A](https://a.example.com)\n- [B](https://b.exa")
        let usage = Entry(seq: 6, kind: "usage", text: "tokens")
        let tool = Entry(seq: 7, kind: "tool_call", text: "Read x")
        #expect(TranscriptBlock.streaming([.message(msg)], running: true) == 5)
        #expect(TranscriptBlock.streaming([.message(msg), .other(usage)], running: true) == 5)
        #expect(TranscriptBlock.streaming([.message(msg)], running: false) == nil)
        #expect(TranscriptBlock.streaming([.message(msg), .tools([tool], trail: .none)], running: true) == nil)
        #expect(TranscriptBlock.streaming([], running: true) == nil)
    }

    /// The blocks compare by their entries and spine, so the transcript's
    /// memo can tell an unchanged fold from a changed one: the same entries
    /// build and fold the same, and one entry's change breaks it.
    @Test func blocksCompareByContent() {
        let blocks = TranscriptBlock.blocks(Self.nested)
        #expect(blocks == TranscriptBlock.blocks(Self.nested))
        #expect(TranscriptBlock.folded(blocks) == TranscriptBlock.folded(blocks))
        var changed = blocks
        changed[1] = .tools([Entry(seq: 99, kind: "tool_call", text: "other")], trail: .none)
        #expect(blocks != changed)
        // The spine is part of it: the same entries linked differently are
        // not equal.
        #expect(blocks != TranscriptBlock.linked(Array(blocks.reversed())))
    }
}
