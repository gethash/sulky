import AppKit
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The transcript's blocks, now built once per change in the session model
/// (cleanup C1), and the Markdown memo that keeps parsing out of the body.
@MainActor struct TranscriptBlockTests {
    /// The blocks as before C1, with a scan of all entries per subagent:
    /// the oracle for the one-pass version.
    static func oldBlocks(_ entries: [Entry]) -> [TranscriptBlock] {
        let spawns = Set(entries.filter { $0.kind == "subagent" }.map(\.toolCallId))
        var out: [TranscriptBlock] = []
        var lastPrompt: Entry?
        for e in entries {
            if !e.parent.isEmpty, spawns.contains(e.parent) { continue }
            switch e.kind {
            case "prompt":
                lastPrompt = e
                out.append(.prompt(e))
            case "message": out.append(.message(e))
            case "thought": if !e.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.append(.thought(e)) }
            case "tool_call", "tool_failed", "permission", "decision":
                // A failure marks its call's row in the turn, if it is there.
                if e.kind == "tool_failed", !e.toolCallId.isEmpty,
                   let b = out.lastIndex(where: { if case .tools(let r, _) = $0 { r.contains { $0.kind == "tool_call" && $0.toolCallId == e.toolCallId } } else { false } }),
                   !out[b...].contains(where: { if case .prompt = $0 { true } else { false } }),
                   case .tools(var r, let t) = out[b], let i = r.lastIndex(where: { $0.kind == "tool_call" && $0.toolCallId == e.toolCallId }) {
                    r[i].toolStatus = "failed"
                    out[b] = .tools(r, trail: t)
                    continue
                }
                if case .tools(var run, _)? = out.last {
                    run.append(e)
                    out[out.count - 1] = .tools(run, trail: .none)
                } else {
                    out.append(.tools([e], trail: .none))
                }
            case "subagent":
                // Every entry under it, at any depth: walk each entry's
                // parents up (a scan per step).
                let kids = entries.filter { k in
                    var p = k.parent
                    var hops = 0
                    while !p.isEmpty, hops < 64 {
                        if p == e.toolCallId { return true }
                        p = entries.first { $0.kind == "subagent" && $0.toolCallId == p }?.parent ?? ""
                        hops += 1
                    }
                    return false
                }
                // The daemon's status; without it running until a turn
                // ended after it, then unknown – never done by its call.
                let status = !e.agentStatus.isEmpty ? e.agentStatus
                    : entries.contains { $0.kind == "turn_end" && $0.seq > (kids.last?.seq ?? e.seq) } ? SubagentStatus.unknown : SubagentStatus.running
                out.append(.subagent(spawn: e, children: kids, ended: status != SubagentStatus.running && status != SubagentStatus.waits, trail: .none))
            case "turn_end":
                let secs = lastPrompt.map { max(0, (e.ts - $0.ts) / 1000) }
                out.append(.turnEnd(e, seconds: secs))
            case "error": out.append(.error(e))
            default: out.append(.other(e))
            }
        }
        return out
    }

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
        case .activity: "activity"
        case .plan(let p, _): "plan \(p.anchor)"
        }
    }

    static var cases: [[Entry]] {
        let f = Fixtures.self
        var out = [f.transcript, f.subagentTranscript, f.provenanceTurn, f.searchTurn, f.rssTranscript, f.tfTranscript]
        // The subagent transcript without its last turn end (the subagent
        // still works), and a second turn after it (done by a later end).
        let sub = f.subagentTranscript
        out.append(sub.filter { $0.kind != "turn_end" })
        let last = sub.map(\.seq).max() ?? 0
        out.append(sub + [Entry(seq: last + 1, kind: "prompt", text: "again"), Entry(seq: last + 2, kind: "turn_end", text: "end_turn")])
        // Without the daemon's status, and a subagent that started one.
        out.append(sub.map { var e = $0; e.agentStatus = ""; return e })
        out.append(nested)
        return out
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

    @Test func blocksMatchTheOldScan() {
        for entries in Self.cases {
            #expect(TranscriptBlock.blocks(entries).map(Self.sig) == Self.oldBlocks(entries).map(Self.sig))
        }
        #expect(Self.cases[1].contains { $0.kind == "subagent" }, "the fixtures cover subagents")
    }

    /// A block's place on the spine as “jg”: joined above, goes on below.
    static func places(_ blocks: [TranscriptBlock]) -> [String] {
        blocks.map { "\(Self.sig($0).split(separator: " ").first ?? "") \($0.onTrail ? "\($0.trail.joined ? "j" : "-")\($0.trail.goesOn ? "g" : "-")" : "")" }
    }

    /// One spine per turn: every block from the turn's first
    /// agent block to its end is a node on it; the turn end is the last.
    @Test func trailPositions() {
        let blocks = TranscriptBlock.blocks(Self.nested)
        let trail = Self.places(blocks)
        #expect(trail == ["prompt ", "tools -g", "subagent jg", "tools jg", "message jg", "tools jg", "turn_end j-"], "\(trail)")
        // Calls stand 4 pt apart, the agent's words 12 pt from their neighbours.
        #expect(blocks[1].trail.below == StepTrail.tight && blocks[2].trail.above == StepTrail.tight)
        #expect(blocks[3].trail.below == StepTrail.prose && blocks[4].trail.above == StepTrail.prose && blocks[4].trail.below == StepTrail.prose)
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
        #expect(SubagentWords.headline(status: SubagentStatus.unknown, startedAt: 1_000, endedAt: 0, tools: 3, files: 0, now: Date(timeIntervalSince1970: 361))
                == "unknown · started 6m ago · 3 tools")
        #expect(SubagentWords.headline(status: SubagentStatus.running, startedAt: 1_000, endedAt: 0, tools: 9, files: 3, now: Date(timeIntervalSince1970: 121))
                == "running 2m · 9 tools · 3 files")
        #expect(SubagentWords.headline(status: SubagentStatus.done, startedAt: 1_000, endedAt: 41_000, tools: 1, files: 1) == "done · 40s · 1 tool · 1 file")
    }

    /// The Subagents list: nested under their parent, newest first; a
    /// folded one hides what it started.
    @Test func subagentListTree() {
        let list = [
            Subagent(id: "a", task: "A", status: "done", depth: 1),
            Subagent(id: "b", task: "B", status: "running", depth: 1),
            Subagent(id: "b1", task: "B1", status: "running", depth: 2, parent: "b"),
            Subagent(id: "b1x", task: "B1x", status: "running", depth: 3, parent: "b1"),
        ]
        #expect(SubagentWords.visible(list, folded: []).map(\.id) == ["b", "b1", "b1x", "a"])
        #expect(SubagentWords.visible(list, folded: ["b1"]).map(\.id) == ["b", "b1", "a"])
        #expect(SubagentWords.visible(list, folded: ["b"]).map(\.id) == ["b", "a"])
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
        #expect(TurnFoldRow.words(f.summary).plain == "Worked 1m 40s · 2 reads · 2 edits +18 −4 · 1 command", "\(TurnFoldRow.words(f.summary).plain)")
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

    /// A search hit inside a folded turn opens it; the row's keys.
    @Test func foldOpensForAHitAndByKey() {
        let shown = TranscriptBlock.folded(TranscriptBlock.blocks(Self.twoTurns))
        let folds = TurnFolds()
        folds.reveal(11, in: shown)
        #expect(folds.open.isEmpty, "the last answer shows: nothing to open")
        #expect(TranscriptBlock.id(of: 4, in: shown) == 1, "hidden: the block before it, never the fold row")
        folds.reveal(4, in: shown)
        #expect(folds.open == ["12": true])
        let open = TranscriptBlock.folded(TranscriptBlock.blocks(Self.twoTurns), open: folds.open)
        #expect(TranscriptBlock.id(of: 4, in: open) == 3)

        #expect(TurnFoldRow.action(.rightArrow, [], open: false) == true)
        #expect(TurnFoldRow.action(.leftArrow, [], open: true) == false)
        #expect(TurnFoldRow.action(.return, [], open: false) == true && TurnFoldRow.action(.return, [], open: true) == false)
        #expect(TurnFoldRow.action(.space, [], open: true) == false)
        #expect(TurnFoldRow.action(.return, .command, open: false) == nil, "⌘↩ stays Allow Once's")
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

    /// The head's keys: ↩ opens its lane, Space a Quick Look, → ← fold;
    /// ⌘↩ is not the head's own (it is routed: scope `.lane`, its lane
    /// widened).
    @Test func subagentHeadKeys() {
        #expect(SubagentBranch.action(.return, []) == .focus)
        #expect(SubagentBranch.action(.space, []) == .quickLook)
        #expect(SubagentBranch.action(.rightArrow, []) == .fold(true))
        #expect(SubagentBranch.action(.leftArrow, []) == .fold(false))
        #expect(SubagentBranch.action(.return, .command) == nil)
        // The info of `session.subagents` wins over the block's ended.
        var spawn = Entry(seq: 1, kind: "subagent", toolCallId: "s", spawns: "a")
        spawn.agentStatus = SubagentStatus.running
        #expect(TranscriptBlock.ended(spawn, false, ["a": Subagent(id: "a", status: SubagentStatus.done)]))
        #expect(!TranscriptBlock.ended(spawn, false, [:]))
    }

    /// A few messages parse in place; many parse off the main actor and
    /// show plain until they land; a changed text parses again; a new
    /// session clears the memo.
    @Test func markdownMemo() async throws {
        let memo = MarkdownMemo()
        let one = Entry(seq: 1, kind: "message", text: "uses `code` here")
        memo.fill([one])
        #expect(memo.parsed[1]?.text == one.text, "one message parses in place")
        #expect(memo.blocks(one) == messageBlocks(one.text))
        #expect(Self.words(memo.blocks(one)) == "uses code here")

        let many = (1...(MarkdownMemo.inPlace + 5)).map { Entry(seq: 100 + $0, kind: "message", text: "**bold** \($0)") }
        memo.fill([one] + many)
        #expect(memo.pending == 1, "a batch parses off the main actor")
        #expect(Self.words(memo.blocks(many[0])) == "**bold** 1", "plain until it lands")
        try await waitUntil("the batch landed") { memo.pending == 0 }
        #expect(Self.words(memo.blocks(many[0])) == "bold 1")
        #expect(memo.parsed[1] != nil, "what was parsed stays")

        let changed = Entry(seq: 1, kind: "message", text: "now *other* text")
        memo.fill([changed] + many)
        #expect(Self.words(memo.blocks(changed)) == "now other text")
        #expect(Self.words(memo.blocks(one)) == one.text, "the old text is not taken for the new")

        memo.clear()
        #expect(memo.parsed.isEmpty)
        // A batch of the old session that lands after the switch is dropped.
        memo.fill(many)
        memo.clear()
        try await waitUntil("the dropped batch finished") { memo.pending == 0 }
        #expect(memo.parsed.isEmpty)

        // A new session's messages parse before it shows: the old ones
        // stay until then, and the switch finds nothing left to parse.
        memo.fill(many, for: "s1")
        try await waitUntil("s1 parsed") { memo.pending == 0 }
        let other = Entry(seq: 5, kind: "message", text: "see `x`")
        await memo.prepare([other], for: "s2")
        #expect(memo.parsed.keys.sorted() == [5])
        #expect(memo.blocks(other) == messageBlocks(other.text))
        memo.fill([other], for: "s2")
        #expect(memo.pending == 0 && memo.parsed[5] != nil)

        // Tables and fences parse into blocks, off the main actor too.
        let tables = (1...(MarkdownMemo.inPlace + 1)).map {
            Entry(seq: 200 + $0, kind: "message", text: "Prices:\n\n| Model | Price |\n|---|--:|\n| **P** \($0) | `30` |\n\n```ts\nlet a = 1\n```")
        }
        memo.fill(tables, for: "s3")
        try await waitUntil("the tables parsed") { memo.pending == 0 }
        let blocks = memo.blocks(tables[0])
        #expect(Self.words(blocks) == "Prices:|table|code")
        guard blocks.count == 3, case .table(let t) = blocks[1] else {
            Issue.record("no table")
            return
        }
        #expect(t.header.map { String($0.characters) } == ["Model", "Price"])
        #expect(t.alignments == [.leading, .trailing])
        #expect(t.rows.map { $0.map { String($0.characters) } } == [["P 1", "30"]])
        #expect(t.rows[0][1].runs.contains { $0.inlinePresentationIntent?.contains(.code) == true }, "a cell's code span is code")
        #expect(blocks[2] == .code(language: "ts", text: "let a = 1"))
        #expect(MessageBody.code(blocks) == ["let a = 1"])
    }

    /// The blocks as the person reads them: text blocks' words, the others
    /// by kind.
    static func words(_ blocks: [MessageBlock]) -> String {
        blocks.map {
            switch $0 {
            case .text(let a): String(a.characters)
            case .heading(_, let a): "# " + String(a.characters)
            case .list: "list"
            case .quote: "quote"
            case .rule: "rule"
            case .image: "image"
            case .table: "table"
            case .code: "code"
            }
        }.joined(separator: "|")
    }

    /// In the 660 pt message column: a table or code that fits stands as
    /// it is; wider, it scrolls sideways in its own scroll view, and the
    /// message stays in the column.
    /// A message's text keeps every line above a table and while one
    /// streams in: measured as the transcript lays it out (a width, any
    /// height) and as a window fits it (its fitting size).
    @Test func paragraphsKeepTheirLines() {
        func heights(_ text: String) -> (proposed: CGFloat, fitting: CGFloat) {
            let e = Entry(seq: 1, ts: 0, kind: "message", text: text)
            let view = TranscriptBlockView(block: .message(e)).frame(width: 700, alignment: .topLeading)
            let proposed = NSHostingController(rootView: view).sizeThatFits(in: CGSize(width: 700, height: 10_000)).height
            return (proposed, NSHostingView(rootView: view).fittingSize.height)
        }
        let one = heights("One line.")
        let long = String(repeating: "word ", count: 60)
        // Paragraphs are blocks 8 pt apart, so two paragraphs are a little
        // over two lines high; more lines must be more.
        for (text, lines) in [("One line.\n\nTwo below.\n\nThree.", 2.5), (long, 2.5), (long + "\n\n| a | b |\n|---|---|\n| 1 | 2 |", 2.5),
                              ("Häufig genannt werden:\n\n| Modell | Preis |", 2.0)] {
            let h = heights(text)
            #expect(h.proposed > one.proposed * lines, "\(text.prefix(20)): \(h.proposed) vs \(one.proposed)")
            #expect(h.fitting > one.fitting * lines, "\(text.prefix(20)): \(h.fitting) vs \(one.fitting)")
        }
    }

    /// A table of long links is one size wherever it stands, and its message
    /// one height however the transcript measures it. If a cell yields to
    /// the offered width, the grid squeezes the link column and the stacks
    /// get different heights, so the text runs under the turn divider.
    @Test func tablesKeepTheirSize() {
        let sites = ["osmc", "protectprevent", "proxtalks", "nws_netways_de"]
        let rows = sites.enumerated().map { i, s in "| \(s) | 2026.12.135 | 16 | 0 | https://git.example.com/web/sites/\(s)/-/merge_requests/\(i + 17) |" }
        let text = "All four merge requests are open:\n\n| Site | Version | Files | Conflicts | Merge request |\n|---|---|--:|--:|---|\n"
            + rows.joined(separator: "\n") + "\n\nBefore merging, each merge request still needs the hand steps."
        guard case .table(let table)? = messageBlocks(text).first(where: { if case .table = $0 { true } else { false } }) else {
            Issue.record("no table in \(text)")
            return
        }
        func size(_ width: CGFloat) -> CGSize {
            NSHostingController(rootView: MessageTableView(table: table)).sizeThatFits(in: CGSize(width: width, height: 10_000))
        }
        let wide = size(10_000)
        #expect(size(640) == wide)
        // The link column takes its cap, not a fifth of the room.
        #expect(wide.width > MessageTableView.cellCap + 300)

        let e = Entry(seq: 1, ts: 0, kind: "message", text: text)
        let view = TranscriptBlockView(block: .message(e)).frame(width: 900, alignment: .topLeading)
        let proposed = NSHostingController(rootView: view).sizeThatFits(in: CGSize(width: 900, height: 10_000)).height
        #expect(proposed == NSHostingView(rootView: view).fittingSize.height)
    }

    @Test func wideBlocksScrollSideways() {
        func scrollViews(_ text: String) -> (count: Int, width: CGFloat) {
            let view = MessageBody(blocks: messageBlocks(text), marks: ["b"])
                .frame(maxWidth: 660, alignment: .leading)
                .frame(width: 660, alignment: .topLeading)
            let host = NSHostingView(rootView: view)
            let rect = NSRect(x: 0, y: 0, width: 660, height: 400)
            let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -20_000, y: -20_000))
            window.contentView = host
            host.frame = rect
            window.orderFrontRegardless()
            defer { window.close() }
            for _ in 0..<4 {
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.03))
            }
            func all(_ v: NSView) -> [NSScrollView] {
                ((v as? NSScrollView).map { [$0] } ?? []) + v.subviews.flatMap(all)
            }
            let found = all(host)
            return (found.count, found.map(\.frame.width).max() ?? 0)
        }
        let narrow = "Prices:\n\n| Model | Price |\n|---|--:|\n| a | 1 |\n\n```\nlet a = 1\n```"
        #expect(scrollViews(narrow).count == 0)
        let cols = (1...14).map { "Column \($0)" }
        let wide = "| \(cols.joined(separator: " | ")) |\n|\(cols.map { _ in "---" }.joined(separator: "|"))|\n| \(cols.joined(separator: " | ")) |"
        let w = scrollViews(wide)
        #expect(w.count == 1 && w.width <= 660)
        let long = "```swift\n" + String(repeating: "let b = 1; ", count: 40) + "\n```"
        let c = scrollViews(long)
        #expect(c.count == 1 && c.width <= 660)
        // A long cell wraps instead of widening the table past the column.
        let prose = "| a | b |\n|---|---|\n| x | " + String(repeating: "word ", count: 60) + "|"
        #expect(scrollViews(prose).count == 0)
    }

    /// Approval.choices decodes once per options text (views ask in every
    /// body pass) and still answers per approval.
    @Test func approvalChoicesMemo() {
        let a = Approval(options: #"[{"optionId":"1","name":"Allow","kind":"allow_once"}]"#)
        let b = Approval(options: #"[{"optionId":"2","name":"Deny","kind":"reject_once"}]"#)
        #expect(a.choices.map(\.kind) == ["allow_once"])
        #expect(a.choices == a.choices)
        #expect(b.choices.map(\.name) == ["Deny"])
        #expect(Approval(options: "").choices.isEmpty)
        #expect(Approval(options: "not json").choices.isEmpty)
    }

    // MARK: sulky's own tools

    /// A call of sulky's tools is worded on the trail; a tool_failed after
    /// it marks it failed instead of drawing a second line.
    @Test func sulkyCallsInWords() {
        let start = Entry(seq: 2, kind: "tool_call", text: "mcp__sulky__start_workspace", toolCallId: "c1", toolStatus: "completed",
                          sulky: SulkyCall(tool: "start_workspace", input: SulkyInput(prompt: "Do a\nmore", harness: "opencode", model: "sonnet-5.5", name: "a"),
                                           result: "Started workspace go/a. Its agent…"))
        let send = Entry(seq: 3, kind: "tool_call", text: "mcp__sulky__send_prompt", toolCallId: "c2", toolStatus: "in_progress",
                         sulky: SulkyCall(tool: "send_prompt", input: SulkyInput(workspace: "b", text: "Do b"), result: "no workspace b"))
        let failed = Entry(seq: 4, kind: "tool_failed", text: "failed mcp__sulky__send_prompt", toolCallId: "c2")
        let blocks = TranscriptBlock.blocks([Entry(seq: 1, kind: "prompt", text: "Split the work"), start, send, failed])
        guard case .tools(let run, _) = blocks[1] else { Issue.record("no tool run: \(blocks)"); return }
        #expect(run.map(\.seq) == [2, 3])
        #expect(run[1].toolStatus == "failed")
        #expect(run[0].sulkyWords()?.plain == "Started workspace go/a · OpenCode · sonnet-5.5")
        #expect(run[0].sulkyWords()?.detail == "Do a")
        #expect(run[1].sulkyWords()?.plain == "failed prompt b")
        #expect(run[1].sulkyWords()?.detail == "no workspace b")
        let wait = SulkyCall(tool: "wait", input: SulkyInput(workspaces: ["a", "b"]))
        #expect(wait.words(status: "in_progress").plain == "Waiting for 2 workspaces")
        #expect(SulkyCall(tool: "wait", input: SulkyInput()).words(status: "completed").plain == "Waited for every started workspace")
        #expect(SulkyCall(tool: "commit", input: SulkyInput(message: "Round per line")).words(status: "completed").plain == "Committed “Round per line”")
        #expect(SulkyCall(tool: "send_prompt").words(status: "pending").plain == "Prompting …")
        // Other tools keep the harness's title.
        #expect(Entry(kind: "tool_call", text: "Read a.go").sulkyWords() == nil)
    }

    /// A live frame applies at once: a planner's prompt with its sender,
    /// a sulky call's update with its state and answer.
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

    @Test func aLivePlanEventSetsTheTurnsPlanEntryOrAddsOne() {
        let prompt = Entry(seq: 2, kind: "prompt", text: "plan it")
        // New: appended; the same turn again (also a replay): the text replaced in place.
        var list = SessionModel.applyLive(SessionEventData(seq: 3, kind: "plan", text: "# One", turn: 2), to: [prompt])
        #expect(list.map(\.kind) == ["prompt", "plan"] && list[1].text == "# One" && list[1].seq == 3)
        list = SessionModel.applyLive(SessionEventData(seq: 3, kind: "plan", text: "# One v2", turn: 2), to: list)
        #expect(list.count == 2 && list[1].text == "# One v2")
        // The next turn's plan is another entry; the permission after a plan may share its seq.
        list.append(Entry(seq: 3, kind: "permission", text: "Ready to code?"))
        list.append(Entry(seq: 9, kind: "turn_end", text: "end_turn"))
        list = SessionModel.applyLive(SessionEventData(seq: 12, kind: "plan", text: "# Two", turn: 10), to: list)
        #expect(list.filter { $0.kind == "plan" }.map(\.text) == ["# One v2", "# Two"])
        // An older daemon names no turn: nothing to apply; the refresh brings the fold.
        #expect(SessionModel.applyLive(SessionEventData(seq: 14, kind: "plan", text: "# X"), to: list) == list)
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

    @Test func liveFramesApply() {
        let call = Entry(seq: 2, kind: "tool_call", text: "execute", toolCallId: "c3", toolStatus: "in_progress")
        var list = SessionModel.applyLive(SessionEventData(seq: 3, method: "session/prompt", kind: "prompt"), to: [call])
        #expect(list.count == 2 && list[1].from == nil)
        let from = EntryFrom(session: "s1", workspace: "go/plan", title: "Plan it")
        list = SessionModel.applyLive(SessionEventData(seq: 4, method: "session/prompt", kind: "prompt", summary: "Do b", from: from), to: [call])
        #expect(list.last?.from == from && list.last?.text == "Do b")
        // An older frame, or one that is no prompt the agent got, adds nothing.
        #expect(SessionModel.applyLive(SessionEventData(seq: 1, method: "session/prompt", kind: "prompt"), to: [call]) == [call])
        let done = SulkyCall(tool: "wait", input: SulkyInput(workspaces: ["a"]), result: "Changed:\ngo/a: waits for input")
        list = SessionModel.applyLive(SessionEventData(seq: 5, kind: "tool_update", toolCallId: "c3", toolStatus: "completed", sulky: done), to: [call])
        #expect(list[0].sulky == done && list[0].toolStatus == "completed")
        #expect(list[0].sulkyWords()?.plain == "Waited for a" && list[0].sulkyWords()?.detail == "go/a: waits for input")
    }

    // MARK: Command runs (board 15i)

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
        #expect(r.key == TurnFolds.runKey(call: "c2") && !r.open && r.run.failed == 1)
        // The person opened it: every call is a row, in order.
        let opened = TranscriptBlock.folded(blocks, open: ["91": true], runs: [r.key: true])
        #expect(opened.map(Self.sig) == ["prompt 1", "fold 91 open", "run 2 open [2, 3, 4, 5]", "message 90", "turn_end 91 90"], "\(opened.map(Self.sig))")
        // ⌥⌘O: nothing folds and every run is open, unless the person closed it.
        #expect(TranscriptBlock.folded(blocks, keepOpen: true).map(Self.sig)[1] == "run 2 open [2, 3, 4, 5]")
        #expect(TranscriptBlock.folded(blocks, runs: [r.key: false], keepOpen: true).map(Self.sig)[1] == "run 2 [5]")
        // An earlier run's key carries its session.
        #expect(TurnFolds.runKey(run: "s0", call: "c2") == "call:s0/c2")
    }

    @Test func oneOrTwoCallsAndEditsAreNoRun() {
        let few = TranscriptBlock.blocks(Self.turn([Self.call(2, "Run a"), Self.call(3, "Run b")], running: true))
        #expect(TranscriptBlock.folded(few).map(Self.sig) == few.map(Self.sig))
        let edits = TranscriptBlock.blocks(Self.turn([Self.call(2, "Edit a +1", kind: "edit"), Self.call(3, "Edit b +1", kind: "edit"), Self.call(4, "Edit c +1", kind: "edit")], running: true))
        #expect(TranscriptBlock.folded(edits).map(Self.sig) == edits.map(Self.sig), "an edit never folds")
    }

    /// A search hit inside a closed run opens it, after the turn's fold.
    @Test func aRunOpensForAHit() {
        let es = Self.turn([Self.call(2, "Run a"), Self.call(3, "Run b"), Self.call(4, "Run c")], running: true)
        let shown = TranscriptBlock.folded(TranscriptBlock.blocks(es))
        let folds = TurnFolds()
        folds.reveal(3, in: shown)
        #expect(folds.runs == [TurnFolds.runKey(call: "c2"): true])
        #expect(TranscriptBlock.id(of: 3, in: shown) == shown[1].id, "the head stands for what it hides")
        let open = TranscriptBlock.folded(TranscriptBlock.blocks(es), runs: folds.runs)
        #expect(open.map(Self.sig)[1] == "run 2 open [2, 3, 4]")
    }

    @Test func theHeadSaysWhatItHidesAndHowLong() {
        let run = CommandRun(key: "c2", all: [2, 3, 4, 5, 6, 7], hidden: [2, 3, 4, 5, 6], counts: [.command: 4, .read: 3, .search: 2],
                             failed: 1, startMs: 100_000, endMs: 112_000)
        #expect(CommandRunHead.words(run, now: 0).plain == "Ran 4 commands · read 3 files · 2 searches · 12 s · 1 failed")
        let reads = CommandRun(key: "c2", all: [], hidden: [], counts: [.read: 3, .search: 2], failed: 0, startMs: 10_000, endMs: 16_000)
        #expect(CommandRunHead.words(reads, now: 0).plain == "Read 3 files · 2 searches · 6 s", "without commands the reads lead")
        let long = CommandRun(key: "c2", all: [], hidden: [], counts: [.command: 1], failed: 0, startMs: 0, endMs: nil)
        #expect(CommandRunHead.words(long, now: 0).plain == "Ran 1 command")
        let live = CommandRun(key: "c2", all: [], hidden: [], counts: [.command: 3], failed: 0, startMs: 100_000, endMs: 101_000, live: true)
        #expect(CommandRunHead.words(live, now: 172_000).plain == "Ran 3 commands · 1m 12s", "to now while the turn runs")
        #expect(CommandRunHead.spoken(run, now: 0) == "4 commands, 3 files read, 2 searches, 12 seconds, 1 failed")
    }

    @Test func theFactsLineLeavesOutWhatIsNotKnown() {
        func plain(_ e: Entry) -> String { CommandFactsText.runs(CommandFacts(e)).plain }
        #expect(plain(Entry(cwd: "web", exitCode: 2, startedTs: 1000, endedTs: 5200)) == "exit 2 · 4.2 s · in web/")
        #expect(plain(Entry(exitCode: 0, startedTs: 1000, endedTs: 1200)) == "0.2 s", "a success says its time only")
        #expect(plain(Entry(startedTs: 0, endedTs: 0)).isEmpty)
        #expect(CommandFactsText.spoken(CommandFacts(Entry(cwd: "web", exitCode: 2, startedTs: 1000, endedTs: 5200))) == "Exit 2, 4 seconds, in web")
        #expect(CommandFactsText.span(.minutes(1, 12)) == "1m 12s" && CommandFactsText.span(.seconds(38)) == "38 s")
    }
}
