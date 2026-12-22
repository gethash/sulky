import Foundation
import SulkyKit
import Testing

/// Steps in the running turn (StepTrail; board 307): a finished step's
/// calls fold into one row under its message or thought; the newest step,
/// a single call and what never folds stay; stepped gaps; interim messages.
struct StepsTests {
    static func sig(_ b: TranscriptBlock) -> String { TranscriptBlocksTests.sig(b) }

    static func call(_ seq: Int, _ title: String = "Run x", kind: String = "execute", status: String = "completed") -> Entry {
        TranscriptBlocksTests.call(seq, title, kind: kind, status: status)
    }

    static func message(_ seq: Int, _ text: String = "next") -> Entry { Entry(seq: seq, ts: seq * 1000, kind: "message", text: text) }
    static func thought(_ seq: Int) -> Entry { Entry(seq: seq, ts: seq * 1000, kind: "thought", text: "hm") }
    static let prompt = Entry(seq: 1, ts: 1000, kind: "prompt", text: "go")

    static func shown(_ es: [Entry], steps: [String: Bool] = [:], keepOpen: Bool = false, info: [String: Subagent] = [:]) -> [TranscriptBlock] {
        TranscriptBlock.folded(TranscriptBlock.blocks(es), steps: steps, info: info, keepOpen: keepOpen)
    }

    static func step(_ blocks: [TranscriptBlock]) -> StepFold? {
        for case .step(let s, _) in blocks { return s }
        return nil
    }

    @Test func aFinishedStepFoldsUnderItsHead() {
        let es = [Self.prompt, Self.thought(2), Self.call(3), Self.call(4, "Read a.go", kind: "read"), Self.message(5), Self.call(6)]
        let shown = Self.shown(es)
        #expect(shown.map(Self.sig) == ["prompt 1", "thought 2", "step 2", "message 5", "tools [6]"], "\(shown.map(Self.sig))")
        guard let s = Self.step(shown) else { Issue.record("no step"); return }
        #expect(s.counts == [.command: 1, .read: 1] && s.failed == 0 && !s.open)
        #expect(s.hidden == [3, 4] && s.key == StepFold.key(head: 2))
        // From its first call to the next message.
        #expect(s.clockMs == 2000)
        #expect(s.summary.parts.map(\.category) == [.read, .command], "the Worked fold's order")
        #expect(shown.map(\.id).count == Set(shown.map(\.id)).count, "ids stay unique")
        #expect(shown.dropFirst().allSatisfy { $0.onTrail })
    }

    @Test func oneCallTheNewestStepAndAFinishedTurnDoNotFold() {
        let single = [Self.prompt, Self.message(2), Self.call(3), Self.message(4), Self.call(5), Self.call(6)]
        #expect(Self.step(Self.shown(single)) == nil, "one call, then the newest step")
        let newest = [Self.prompt, Self.message(2), Self.call(3), Self.call(4)]
        #expect(Self.step(Self.shown(newest)) == nil)
        // Ended: the Worked fold takes over, opened it shows every call.
        let ended = TranscriptBlocksTests.turn([Self.message(2), Self.call(3), Self.call(4), Self.message(5), Self.call(6)])
        let blocks = TranscriptBlock.blocks(ended)
        #expect(Self.step(TranscriptBlock.folded(blocks)) == nil)
        #expect(Self.step(TranscriptBlock.folded(blocks, open: ["91": true])) == nil)
    }

    @Test func theCallsBeforeTheFirstWordsAreAStepToo() {
        let shown = Self.shown([Self.prompt, Self.call(2), Self.call(3), Self.message(4), Self.call(5)])
        #expect(shown.map(Self.sig) == ["prompt 1", "step 2", "message 4", "tools [5]"], "\(shown.map(Self.sig))")
    }

    @Test func aFailureIsCountedAndStaysARow() {
        let es = [Self.prompt, Self.message(2), Self.call(3), Self.call(4, "Run make", status: "failed"), Self.message(5)]
        let shown = Self.shown(es)
        #expect(shown.map(Self.sig) == ["prompt 1", "message 2", "step 2", "tools [4]", "message 5"], "\(shown.map(Self.sig))")
        if case .kept = shown[3] {} else { Issue.record("the failed call stays as a kept row") }
        guard let s = Self.step(shown) else { Issue.record("no step"); return }
        #expect(s.counts == [.command: 2] && s.failed == 1, "“2 commands · 1 failed”")
        #expect(s.hidden == [3])
    }

    @Test func aRunningSubagentAWaitingPermissionAndYourDecisionStay() {
        let es = [
            Self.prompt, Self.message(2),
            Self.call(3, "Edit a.ts +4 −1", kind: "edit"),
            Entry(seq: 4, ts: 4000, kind: "subagent", text: "Runs", toolCallId: "s4", spawns: "a4", agentStatus: "running"),
            Entry(seq: 5, ts: 5000, kind: "subagent", text: "Done", toolCallId: "s5", spawns: "a5", agentStatus: "done"),
            Entry(seq: 6, ts: 6000, kind: "permission", text: "Run rm", toolCallId: "c6", toolKind: "execute"),
            Entry(seq: 7, ts: 7000, kind: "decision", text: "allow_once: Run ls", toolCallId: "c8", toolKind: "execute",
                  approval: "s:70", decidedBy: "user"),
            Self.call(8, "Run ls"),
            Entry(seq: 9, ts: 9000, kind: "decision", text: "allow_once: Run lint", toolCallId: "c10", toolKind: "execute",
                  approval: "s:90", decidedBy: "policy"),
            Self.call(10, "Run lint"),
            Self.message(11),
        ]
        let shown = Self.shown(es)
        #expect(shown.map(Self.sig) == ["prompt 1", "message 2", "step 2", "subagent 4 [] false", "tools [6, 7]", "message 11"],
                "\(shown.map(Self.sig))")
        guard let s = Self.step(shown) else { Issue.record("no step"); return }
        #expect(s.counts == [.edit: 1, .subagent: 1, .command: 2] && s.added == 4 && s.deleted == 1)
        #expect(s.hidden == [3, 5, 8, 9, 10])
        // The session's subagents say the running one ended: it folds too.
        let ended = Self.shown(es, info: ["a4": Subagent(id: "a4", status: SubagentStatus.done)])
        #expect(Self.step(ended)?.counts[.subagent] == 2)
        #expect(!ended.map(Self.sig).contains("subagent 4 [] false"))
    }

    @Test func openedByTheKeyOrAllWithOptionCommandO() {
        let es = [Self.prompt, Self.message(2), Self.call(3), Self.call(4), Self.message(5)]
        let key = StepFold.key(head: 2)
        let opened = Self.shown(es, steps: [key: true])
        #expect(opened.map(Self.sig) == ["prompt 1", "message 2", "step 2 open", "tools [3, 4]", "message 5"], "\(opened.map(Self.sig))")
        #expect(Self.shown(es, keepOpen: true).map(Self.sig)[2] == "step 2 open")
        #expect(Self.shown(es, steps: [key: false], keepOpen: true).map(Self.sig)[2] == "step 2", "closed by hand stays closed")
        #expect(StepFold.key(run: "s0", head: 2) == "step:s0/2")
    }

    @Test func commandRunsFoldInsideAnOpenStep() {
        let es = [Self.prompt, Self.message(2), Self.call(3), Self.call(4), Self.call(5), Self.call(6), Self.message(7), Self.call(8)]
        let key = StepFold.key(head: 2)
        #expect(Self.shown(es).map(Self.sig) == ["prompt 1", "message 2", "step 2", "message 7", "tools [8]"])
        let opened = Self.shown(es, steps: [key: true])
        #expect(opened.map(Self.sig) == ["prompt 1", "message 2", "step 2 open", "run 3 []", "message 7", "tools [8]"], "\(opened.map(Self.sig))")
    }

    /// 4 pt between calls, 6 pt from a message or thought to its own
    /// calls, 20 pt before the next one; the answer of a finished turn
    /// keeps 12 pt around it.
    @Test func steppedGapsAndInterimMessages() {
        let es = [Self.prompt, Self.thought(2), Self.call(3), Self.message(4), Self.call(5), Self.call(6)]
        let shown = Self.shown(es)
        #expect(shown.map(Self.sig) == ["prompt 1", "thought 2", "tools [3]", "message 4", "tools [5, 6]"])
        #expect(shown[1].trail.below == StepTrail.own && shown[2].trail.above == StepTrail.own)
        #expect(shown[2].trail.below == StepTrail.step && shown[3].trail.above == StepTrail.step)
        #expect(shown[3].trail.below == StepTrail.own && shown[3].trail.interim)
        // The last message of a running turn is not interim, and stands a
        // step down: it may well become one.
        let streaming = Self.shown(es + [Self.message(7)])
        #expect(!streaming.last!.trail.interim && streaming.last!.trail.above == StepTrail.step)
        // A finished, opened turn: the answer keeps 12 pt, the turn end too.
        let ended = TranscriptBlock.folded(TranscriptBlock.blocks(TranscriptBlocksTests.turn([Self.message(2), Self.call(3)])), open: ["91": true])
        #expect(ended.map(Self.sig) == ["prompt 1", "fold 91 open", "message 2", "tools [3]", "message 90", "turn_end 91 90"], "\(ended.map(Self.sig))")
        #expect(ended[2].trail.interim && ended[2].trail.above == StepTrail.step && ended[2].trail.below == StepTrail.own)
        #expect(!ended[4].trail.interim && ended[4].trail.above == StepTrail.prose && ended[4].trail.below == StepTrail.prose)
    }

    @Test func theStreamingThought() {
        let t = Self.thought(2)
        #expect(TranscriptBlock.streamingThought([.thought(t)], running: true) == 2)
        #expect(TranscriptBlock.streamingThought([.thought(t)], running: false) == nil)
        #expect(TranscriptBlock.streamingThought([.thought(t), .tools([Self.call(3)], trail: .none)], running: true) == nil)
    }
}
