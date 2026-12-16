import SulkyKit
import Testing

/// Start Workspace on a proposal: what is sent, the stops offered and the
/// held-back rule.
struct ProposalStartTests {
    static let review = InboxReview(kind: "workspace_proposed", proposal: "p1", harness: "opencode", model: "sonnet", effort: "low", stop: "plan")
    static let proposed = ProposalChoice(harness: "opencode", model: "sonnet", effort: "low", stop: "plan")

    private func params(_ chosen: ProposalChoice, review: InboxReview = Self.review) -> WorkspaceAcceptProposalParams {
        ProposalStart.acceptParams(proposal: "p1", proposedHarness: "opencode", review: review, chosen: chosen)
    }

    @Test func whatIsAsProposedSendsOnlyTheProposal() {
        #expect(params(Self.proposed) == WorkspaceAcceptProposalParams(proposal: "p1"))
    }

    @Test func aChangedModelOrEffortIsSent() {
        var c = Self.proposed
        c.model = "haiku"
        #expect(params(c) == WorkspaceAcceptProposalParams(proposal: "p1", model: "haiku"))
        c.effort = "high"
        #expect(params(c) == WorkspaceAcceptProposalParams(proposal: "p1", model: "haiku", effort: "high"))
    }

    @Test func aChangedStopIsSent() {
        var c = Self.proposed
        c.stop = "ask"
        #expect(params(c) == WorkspaceAcceptProposalParams(proposal: "p1", stop: "ask"))
    }

    @Test func anotherHarnessSendsItsOwnModelAndKeepsTheStop() {
        // The proposal's model and effort are the old harness's: the
        // chosen ones replace them, even when empty.
        let c = ProposalChoice(harness: "codex", model: "", effort: "", stop: "plan")
        #expect(params(c) == WorkspaceAcceptProposalParams(proposal: "p1", harness: "codex"))
        let both = ProposalChoice(harness: "codex", model: "gpt-5.5", effort: "", stop: "edits")
        #expect(params(both) == WorkspaceAcceptProposalParams(proposal: "p1", harness: "codex", model: "gpt-5.5", stop: "edits"))
    }

    @Test func aProposalWithoutAStopNeverSendsOne() {
        var r = Self.review
        r.stop = ""
        #expect(params(ProposalChoice(harness: "opencode", model: "sonnet", effort: "low"), review: r) == WorkspaceAcceptProposalParams(proposal: "p1"))
        #expect(params(ProposalChoice(harness: "opencode", model: "sonnet", effort: "low", stop: "auto"), review: r).stop == "auto")
        // “default mode” cannot clear a stop the agent chose: nothing is sent.
        #expect(params(ProposalChoice(harness: "opencode", model: "sonnet", effort: "low", stop: "")).stop == "")
    }

    @Test func onlyAStopOtherThanAskIsNamed() {
        #expect(ProposalStart.namesStop("plan"))
        #expect(ProposalStart.namesStop("edits"))
        #expect(ProposalStart.namesStop("auto"))
        #expect(!ProposalStart.namesStop(""))
        #expect(!ProposalStart.namesStop("ask"))
    }

    @Test func aGuardedProjectDoesNotOfferEditsAndAuto() {
        #expect(ProposalStart.offeredStops(guarded: false).map(\.id) == ["plan", "ask", "edits", "auto"])
        #expect(ProposalStart.offeredStops(guarded: false).allSatisfy { !$0.asksFirst })
        let g = ProposalStart.offeredStops(guarded: true)
        #expect(g.map(\.id) == ["plan", "ask", "edits", "auto"])
        #expect(g.filter(\.asksFirst).map(\.id) == ["edits", "auto"])
    }

    @Test func editsAndAutoAboveTheProjectsStopWaitUnderStart() {
        let start = AgentWorkspaces.start
        // No project stop counts as Ask.
        #expect(ProposalStart.heldBack(stop: "auto", projectStop: "", agentWorkspaces: start))
        #expect(ProposalStart.heldBack(stop: "edits", projectStop: "", agentWorkspaces: start))
        #expect(ProposalStart.heldBack(stop: "auto", projectStop: "ask", agentWorkspaces: start))
        #expect(ProposalStart.heldBack(stop: "auto", projectStop: "edits", agentWorkspaces: start))
        #expect(ProposalStart.heldBack(stop: "edits", projectStop: "plan", agentWorkspaces: start))
    }

    @Test func nothingElseIsHeldBack() {
        let start = AgentWorkspaces.start
        #expect(!ProposalStart.heldBack(stop: "auto", projectStop: "auto", agentWorkspaces: start), "the person's own say")
        #expect(!ProposalStart.heldBack(stop: "edits", projectStop: "auto", agentWorkspaces: start))
        #expect(!ProposalStart.heldBack(stop: "edits", projectStop: "edits", agentWorkspaces: start))
        #expect(!ProposalStart.heldBack(stop: "plan", projectStop: "", agentWorkspaces: start))
        #expect(!ProposalStart.heldBack(stop: "ask", projectStop: "plan", agentWorkspaces: start))
        #expect(!ProposalStart.heldBack(stop: "", projectStop: "", agentWorkspaces: start))
        // Under propose every proposal waits anyway: the line says nothing.
        #expect(!ProposalStart.heldBack(stop: "auto", projectStop: "", agentWorkspaces: AgentWorkspaces.propose))
        #expect(!ProposalStart.heldBack(stop: "auto", projectStop: "", agentWorkspaces: AgentWorkspaces.off))
        // A project config that names none of it (an older daemon).
        #expect(!ProposalStart.heldBack(stop: "auto", projectStop: "", agentWorkspaces: ""))
    }
}
