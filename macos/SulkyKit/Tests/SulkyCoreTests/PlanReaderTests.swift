import Foundation
import SulkyKit
import Testing

/// The plan window's logic: which plan a session has to read, its title and
/// length, the foot's state per harness, the stale bar, the options.
struct PlanReaderTests {
    func options() -> [ApprovalOption] {
        [ApprovalOption(optionId: "k", name: "Keep Planning", kind: "reject_once"),
         ApprovalOption(optionId: "d", name: "Exit Plan, Keep Asking", kind: "allow_once"),
         ApprovalOption(optionId: "a", name: "Exit Plan, Auto", kind: "allow_always"),
         ApprovalOption(optionId: "b", name: "Exit Plan, Bypass", kind: "allow_always")]
    }

    @Test func outlineTakesTheFirstHeading() {
        let o = PlanReader.outline("\n# Round tax per order\n\n1. Move it.\n2. Test it.\n\n")
        #expect(o.title == "Round tax per order" && o.rest == ["1. Move it.", "2. Test it."] && o.lineCount == 2)
        let plain = PlanReader.outline("Rename tax.ts\nthen run the tests")
        #expect(plain.title == "Rename tax.ts" && plain.lineCount == 1)
        let late = PlanReader.outline("Some intro\n# Plan\n- a")
        #expect(late.title == "Plan" && late.rest == ["Some intro", "- a"])
        #expect(PlanReader.outline("  \n").title.isEmpty)
        #expect(PlanReader.heading("## Checks") == "Checks" && PlanReader.heading("#hashtag") == nil)
    }

    @Test func theSessionsPlanIsTheLastOneElseTheOpenMarkdown() throws {
        var s = Session(harness: "claude", stateSince: 5)
        #expect(PlanReader.plan(of: s) == nil, "OpenCode and a session without a plan: nothing to read")
        s.planMarkdown = "# Old daemon\n- a"
        let fallback = try #require(PlanReader.plan(of: s))
        #expect(fallback.markdown == "# Old daemon\n- a" && fallback.at == 5 && fallback.decided == nil)
        s.lastPlan = LastPlan(markdown: "# Kept\n- b", path: "/w/plan.md", at: 9, turn: 3, decided: PlanDecision(kind: "allow_once", name: "Exit Plan", at: 11))
        #expect(PlanReader.plan(of: s)?.markdown == "# Kept\n- b", "the last plan wins, also with the markdown plan cleared")
        s.planMarkdown = ""
        #expect(PlanReader.plan(of: s)?.path == "/w/plan.md")
        s.lastPlan?.markdown = "  \n"
        #expect(PlanReader.plan(of: s) == nil)
    }

    @Test func theWindowLearnsTheDecisionOfItsOwnPlan() {
        let shown = LastPlan(markdown: "# A\n- a", path: "", at: 9, turn: 3, decided: nil)
        var now = shown
        now.decided = PlanDecision(kind: "allow_once", name: "Exit Plan", at: 11)
        now.path = "/w/plan.md"
        #expect(PlanReader.refreshed(shown: shown, current: now) == now, "the same text: its decision and file arrive")
        #expect(PlanReader.foot(harness: "claude", plan: PlanReader.refreshed(shown: shown, current: now), current: true, approvalOpen: false)
            == .decided(.approved, name: "Exit Plan", at: 11))
        var newer = now
        newer.markdown = "# B\n- b"
        #expect(PlanReader.refreshed(shown: shown, current: newer) == shown, "another text stays the snapshot")
        #expect(PlanReader.refreshed(shown: shown, current: nil) == shown)
    }

    @Test func staleOnlyForAnotherNewerPlan() {
        let shown = LastPlan(markdown: "# A", at: 10)
        #expect(!PlanReader.isStale(shown: shown, current: nil))
        #expect(!PlanReader.isStale(shown: shown, current: LastPlan(markdown: "# A", at: 20, decided: PlanDecision(kind: "allow_once", at: 20))), "the same plan, decided")
        #expect(PlanReader.isStale(shown: shown, current: LastPlan(markdown: "# B", at: 20)))
        #expect(!PlanReader.isStale(shown: shown, current: LastPlan(markdown: "# B", at: 5)), "an older one never replaces")
    }

    @Test func turnNumbers() {
        #expect(PlanReader.turnNumber(planTurn: 40, finished: [10, 40, 90]) == 2)
        #expect(PlanReader.turnNumber(planTurn: 120, finished: [10, 40, 90]) == 4, "the running turn comes next")
        #expect(PlanReader.turnNumber(planTurn: 0, finished: [10]) == nil)
        #expect(PlanReader.turnNumber(planTurn: 40, finished: []) == nil)
        #expect(PlanReader.turnNumber(planTurn: 20, finished: [10, 40]) == nil, "a turn the list does not know")
    }

    @Test func outcomes() {
        #expect(PlanReader.outcome(of: PlanDecision(kind: "allow_once")) == .approved)
        #expect(PlanReader.outcome(of: PlanDecision(kind: "allow_always")) == .approved)
        #expect(PlanReader.outcome(of: PlanDecision(kind: "reject_once")) == .sentBack)
        #expect(PlanReader.outcome(of: PlanDecision(kind: "cancelled")) == .closed)
    }

    @Test func theFootPerHarness() {
        let open = LastPlan(markdown: "# A", at: 1)
        #expect(PlanReader.foot(harness: "claude", plan: open, current: true, approvalOpen: true) == .deciding)
        #expect(PlanReader.foot(harness: "codex", plan: open, current: true, approvalOpen: true) == .deciding)
        // An approval of a newer plan never decides the older one.
        #expect(PlanReader.foot(harness: "claude", plan: open, current: false, approvalOpen: true) == .none)
        var done = open
        done.decided = PlanDecision(kind: "reject_once", name: "Keep Planning", at: 99)
        #expect(PlanReader.foot(harness: "claude", plan: done, current: true, approvalOpen: false) == .decided(.sentBack, name: "Keep Planning", at: 99))
        #expect(PlanReader.foot(harness: "claude", plan: done, current: false, approvalOpen: false) == .decided(.sentBack, name: "Keep Planning", at: 99))
        // Antigravity asks nothing: it waits for your reply, while its plan is the newest.
        #expect(PlanReader.foot(harness: "antigravity", plan: open, current: true, approvalOpen: false) == .waitsForReply)
        #expect(PlanReader.foot(harness: "antigravity", plan: open, current: false, approvalOpen: false) == .none)
        #expect(PlanReader.foot(harness: "claude", plan: open, current: true, approvalOpen: false) == .none)
    }

    @Test func optionsAllowsFirstRejectsLast() {
        let rows = PlanReader.rows(options())
        #expect(rows.map(\.option.name) == ["Exit Plan, Keep Asking", "Exit Plan, Auto", "Exit Plan, Bypass", "Keep Planning"])
        #expect(rows.map(\.key) == ["↩", "2", "3", "4"])
        #expect(rows.map(\.isDefault) == [true, false, false, false])
        let codex = PlanReader.rows([ApprovalOption(optionId: "n", name: "Keep planning", kind: "reject_once"),
                                      ApprovalOption(optionId: "y", name: "Implement plan", kind: "allow_once")])
        #expect(codex.map(\.option.name) == ["Implement plan", "Keep planning"] && codex.map(\.key) == ["↩", "2"])
        let many = PlanReader.rows((0..<6).map { ApprovalOption(optionId: "\($0)", name: "o\($0)", kind: "allow_once") })
        #expect(many.map(\.key) == ["↩", "2", "3", "4", nil, nil])
    }

    @Test func sendBackAndPeekOptions() {
        #expect(PlanReader.sendBackOption(options())?.name == "Keep Planning")
        #expect(PlanReader.sendBackOption([ApprovalOption(optionId: "y", name: "Go", kind: "allow_once")]) == nil)
        let peek = PlanReader.peekOptions(options())
        #expect(peek?.accept.name == "Exit Plan, Keep Asking" && peek?.reject?.name == "Keep Planning")
        #expect(PlanReader.peekOptions([ApprovalOption(optionId: "n", name: "No", kind: "reject_once")]) == nil)
    }

    /// Claude's real ids (exit-plan-auto, …) name no mode: the kind decides,
    /// as in the daemon's guard.
    @Test func consequencesByKind() {
        let notes = PlanReader.order(options()).map { PlanReader.consequence(kind: $0.kind, guarded: true) }
        #expect(notes == [.approvalsStayOn, .approvalsOff(confirms: true), .approvalsOff(confirms: true), .staysInPlan])
        #expect(PlanReader.consequence(kind: "allow_always", guarded: false) == .approvalsOff(confirms: false))
        #expect(PlanReader.consequence(kind: "reject_always", guarded: false) == .staysInPlan)
    }

    // MARK: The chip and the row

    @Test func theChipSaysHowThePlanStands() {
        var plan = LastPlan(markdown: "# P\n- a", at: 100, turn: 4)
        #expect(PlanReader.chip(for: plan, approvalOpen: true) == .toApprove)
        #expect(PlanReader.chip(for: plan, approvalOpen: false) == .written(at: 100), "a harness that asks nothing")
        plan.decided = PlanDecision(kind: "allow_once", name: "Exit Plan", at: 120)
        #expect(PlanReader.chip(for: plan, approvalOpen: false) == .approved(at: 120))
        #expect(PlanReader.chip(for: plan, approvalOpen: true) == .approved(at: 120), "a decided plan is no longer to approve")
        plan.decided = PlanDecision(kind: "reject_once", name: "Keep Planning", at: 130)
        #expect(PlanReader.chip(for: plan, approvalOpen: false) == .sentBack(at: 130))
        plan.decided = PlanDecision(kind: "cancelled", name: "", at: 140)
        #expect(PlanReader.chip(for: plan, approvalOpen: false) == .closed(at: 140))
    }

    private func turns() -> [Entry] {
        [Entry(seq: 2, kind: "prompt", text: "plan it"), Entry(seq: 3, kind: "message", text: "ok"),
         Entry(seq: 9, kind: "turn_end", text: "end_turn"),
         Entry(seq: 11, kind: "prompt", text: "go"), Entry(seq: 12, kind: "message", text: "done"),
         Entry(seq: 20, kind: "turn_end", text: "end_turn"),
         Entry(seq: 22, kind: "prompt", text: "more"), Entry(seq: 23, kind: "message", text: "working")]
    }

    @Test func theRowStandsBeforeTheEndOfTheTurnThatMadeIt() {
        #expect(PlanReader.placement(turn: 2, entries: turns(), complete: true) == .beforeTurnEnd(9))
        #expect(PlanReader.placement(turn: 1, entries: turns(), complete: true) == .beforeTurnEnd(9), "the start seq may precede the prompt")
        #expect(PlanReader.placement(turn: 11, entries: turns(), complete: true) == .beforeTurnEnd(20))
    }

    @Test func aTurnThatHasNotEndedPutsItAtTheEnd() {
        #expect(PlanReader.placement(turn: 22, entries: turns(), complete: true) == .atEnd)
        #expect(PlanReader.placement(turn: 0, entries: turns(), complete: true) == .atEnd, "an older daemon names no turn")
    }

    @Test func aTurnAboveWhatIsLoadedHasNoRowYet() {
        let loaded = Array(turns().suffix(5))
        #expect(PlanReader.placement(turn: 2, entries: loaded, complete: false) == .notLoaded, "its end would be another turn's")
        #expect(PlanReader.placement(turn: 11, entries: loaded, complete: false) == .beforeTurnEnd(20))
        #expect(PlanReader.placement(turn: 2, entries: loaded, complete: true) == .beforeTurnEnd(20), "nothing older exists")
        #expect(PlanReader.placement(turn: 5, entries: [], complete: true) == .notLoaded)
    }

    @Test func aSubagentsTurnEndIsNotTheTurnsEnd() {
        var es = turns()
        es.insert(Entry(seq: 5, kind: "turn_end", text: "end_turn", parent: "spawn-1"), at: 2)
        #expect(PlanReader.placement(turn: 2, entries: es, complete: true) == .beforeTurnEnd(9))
    }

    // MARK: Plan entries

    private func plan(_ seq: Int, _ text: String, parent: String = "") -> Entry {
        Entry(seq: seq, kind: "plan", text: text, parent: parent)
    }

    private func last(_ md: String) -> LastPlan {
        LastPlan(markdown: md, path: "", at: 1, turn: 2, decided: nil)
    }

    @Test func planEntriesAreTheAgentsOwnWithText() {
        let es = turns() + [plan(4, "# A"), plan(10, "  \n"), plan(13, "# B"), plan(14, "# Sub", parent: "spawn-1")]
        #expect(PlanReader.planEntries(in: es).map(\.seq) == [4, 13])
    }

    @Test func theLastPlansRowIsTheNewestEntryWithItsText() {
        let es = turns() + [plan(4, "# A"), plan(13, "# B"), plan(15, "# B\n")]
        #expect(PlanReader.lastEntrySeq(in: es, last: last("# B")) == 15, "the newest of equal texts, trailing whitespace aside")
        #expect(PlanReader.lastEntrySeq(in: es, last: last("# A")) == 4)
    }

    @Test func noEntryForTheLastPlanFallsBackToItsPlacement() {
        #expect(PlanReader.lastEntrySeq(in: turns(), last: last("# A")) == nil, "an older daemon writes no plan entries")
        #expect(PlanReader.lastEntrySeq(in: turns() + [plan(4, "# A")], last: last("# Z")) == nil, "no entry has this text")
        #expect(PlanReader.lastEntrySeq(in: turns() + [plan(4, "# A")], last: nil) == nil)
    }
}
