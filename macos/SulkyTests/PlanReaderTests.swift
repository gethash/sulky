import SulkyKit
import Testing
@testable import Sulky

/// The Plan window's model against a staged board: which plan a workspace
/// has to read, the foot per harness, the stale bar, the plan line after
/// the decision and where Read Plan is offered.
@MainActor
struct PlanReaderTests {
    let ref = "shop/checkout-v2"

    @Test func decidingFootFromTheOpenApproval() {
        let plan = Fixtures.lastPlan()
        let m = Fixtures.planApp(plan: plan, approval: Fixtures.planApproval)
        let r = PlanReaderModel.staged(ref: ref, app: m, plan: plan)
        #expect(r.foot == .deciding && r.canSendBack && !r.isStale)
        #expect(r.approval?.toolKind == "switch_mode")
        #expect(r.outline.title == "Round tax once per order" && r.outline.lineCount > 10)
        #expect(!r.blocks.isEmpty)
        // The first row is the default, the rejects come last.
        #expect(PlanReader.rows(r.approval!.choices).map(\.option.name) == ["Exit Plan, Keep Asking", "Exit Plan, Auto…", "Exit Plan, Bypass…", "Keep Planning"])
    }

    @Test func decidedFootIsReadOnly() {
        let decided = Fixtures.lastPlan(decided: PlanDecision(kind: "reject_once", name: "Keep Planning", at: Fixtures.ago(60)))
        let m = Fixtures.planApp(state: SessionState.running, plan: decided)
        let r = PlanReaderModel.staged(ref: ref, app: m, plan: decided, sentReason: "Keep the invoice export as it is.")
        #expect(r.foot == .decided(.sentBack, name: "Keep Planning", at: decided.decided!.at))
        #expect(r.reasonSent == "Keep the invoice export as it is.")
        #expect(!r.canSendBack, "nothing to send back once it is decided")
        r.beginSendBack()
        #expect(!r.sendBackOpen)
        #expect(PlanReaderText.lineOutcome(decided.decided!).hasPrefix("sent back"))
    }

    @Test func antigravityWaitsForAReply() {
        let plan = Fixtures.lastPlan()
        let m = Fixtures.planApp(harness: "antigravity", modelName: "Gemini 3.1 Pro", state: SessionState.awaitingInput, plan: plan)
        let r = PlanReaderModel.staged(ref: ref, app: m, plan: plan)
        #expect(r.approval == nil && r.foot == .waitsForReply && r.harness == "antigravity")
    }

    @Test func aNewerPlanRaisesTheBarAndSwapsOnlyOnRequest() {
        let old = Fixtures.lastPlan(ago: 25)
        let newer = Fixtures.lastPlan(markdown: "# Another plan\n\n1. Do it.", ago: 5)
        let m = Fixtures.planApp(state: SessionState.running, plan: newer)
        let r = PlanReaderModel.staged(ref: ref, app: m, plan: old)
        #expect(r.isStale)
        #expect(r.foot == .none, "an older plan is never decidable")
        #expect(r.outline.title == "Round tax once per order", "nothing moves under the reader")
        r.showNewer()
        #expect(!r.isStale && r.outline.title == "Another plan")
    }

    @Test func readPlanOnlyWhereThereIsAPlan() {
        let m = Fixtures.planApp(plan: Fixtures.lastPlan(), approval: Fixtures.planApproval)
        #expect(m.canReadPlan(ref))
        #expect(!m.canReadPlan("shop/search-ui"), "no plan: no Read Plan")
        #expect(!m.canReadPlan(nil))
        // An older daemon: the markdown plan of a turn that waits.
        var status = Fixtures.status
        let i = status.rows.firstIndex { $0.ref == "shop/search-ui" }!
        status.rows[i].session?.planMarkdown = "# Old daemon\n- a"
        let old = AppModel.staged(status: status, inbox: Fixtures.needs)
        #expect(old.plan(for: "shop/search-ui")?.markdown == "# Old daemon\n- a")
    }

    @Test func theCommandIsInTheWorkspaceMenu() {
        let c = AppCommand.command(.readPlan)
        #expect(c.menu == .workspace && c.shortcut?.display == "⌃⌘P")
        let m = Fixtures.planApp(plan: Fixtures.lastPlan(), approval: Fixtures.planApproval)
        #expect(!c.isEnabled(m), "the selected workspace has no plan")
        #expect(AppCommand.command(.readPlanCard).key == " " && AppCommand.command(.readPlanCard).scope == .planCard)
    }

    /// The markdown plan is the Plan chip and a transcript row; the checklist
    /// (`Session.plan`) is the Tasks chip, and one never stands for the other.
    @Test func theChecklistAndTheMarkdownPlanAreTwoThings() {
        var s = Fixtures.session("s1", state: SessionState.awaitingInput, since: Fixtures.ago(60))
        #expect(PlanReader.plan(of: s) == nil && TaskProgress(s.plan).total == 0)
        s.lastPlan = Fixtures.lastPlan(decided: PlanDecision(kind: "allow_once", name: "Exit Plan, Keep Asking", at: Fixtures.ago(60)))
        #expect(PlanReader.plan(of: s) != nil, "the chip and the row read it")
        #expect(TaskProgress(s.plan).total == 0, "a markdown plan is no checklist")
        s.lastPlan = nil
        s.plan = Fixtures.plan
        #expect(PlanReader.plan(of: s) == nil && TaskProgress(s.plan).total == Fixtures.plan.count, "a checklist is no markdown plan")
    }

    @Test func headerMetaLeavesOutWhatIsNotKnown() {
        #expect(PlanReaderText.meta(turn: nil, at: 0, lines: 0).isEmpty)
        #expect(PlanReaderText.meta(turn: 7, at: 0, lines: 21) == "turn 7 · 21 lines")
        #expect(PlanReaderText.decided(.approved, name: "Exit Plan, Keep Asking") == "approved · Exit Plan, Keep Asking")
    }
}
