import SulkyKit
import Testing

/// Start All N…: what can start, the count, what is sent and the outcome.
struct ProposalBatchTests {
    static func entry(_ id: String, refusal: ProposalRefusal? = nil) -> ProposalEntry {
        ProposalEntry(id: id, name: "ws-\(id)", harness: "opencode", refusal: refusal)
    }

    static let list = [entry("p1"), entry("p2"), entry("p3", refusal: .harnessMissing("claude")), entry("p4", refusal: .asksFirst)]

    @Test func offeredWithTwoOrMore() {
        #expect(!ProposalBatch.offered(open: 0))
        #expect(!ProposalBatch.offered(open: 1))
        #expect(ProposalBatch.offered(open: 2))
        #expect(ProposalBatch.offered(open: 5))
    }

    @Test func refusals() {
        func r(archived: Bool = false, installed: Bool? = true, stop: String = "", approvals: String = "") -> ProposalRefusal? {
            ProposalBatch.refusal(plannerArchived: archived, harness: "claude", installed: installed, stop: stop, approvals: approvals)
        }
        #expect(r() == nil)
        #expect(r(archived: true) == .plannerArchived)
        #expect(r(archived: true, installed: false) == .plannerArchived, "the archive comes first")
        #expect(r(installed: false) == .harnessMissing("claude"))
        #expect(r(installed: nil) == nil, "unknown: the daemon decides")
        #expect(r(stop: "auto", approvals: "ask") == .asksFirst)
        #expect(r(stop: "edits", approvals: "ask") == .asksFirst)
        #expect(r(stop: "plan", approvals: "ask") == nil)
        #expect(r(stop: "ask", approvals: "ask") == nil)
        #expect(r(stop: "auto", approvals: "") == nil, "above the project's stop is the person's say")
        #expect(r(stop: "", approvals: "ask") == nil, "no stop asked for")
    }

    @Test func ticksAndCount() {
        let ticked = ProposalBatch.initialTicks(Self.list)
        #expect(ticked == ["p1", "p2"], "only what can start is ticked")
        #expect(ProposalBatch.buttonCount(Self.list, ticked: ticked) == 2)
        #expect(ProposalBatch.buttonCount(Self.list, ticked: ["p1"]) == 1)
        #expect(ProposalBatch.buttonCount(Self.list, ticked: ["p1", "p3"]) == 1, "a refused row never counts, even ticked")
        #expect(ProposalBatch.buttonCount(Self.list, ticked: []) == 0)
        #expect(ProposalBatch.staying(Self.list, ticked: ticked).map(\.id) == ["p3", "p4"])
        #expect(ProposalBatch.staying(Self.list, ticked: ["p1"]).map(\.id) == ["p2", "p3", "p4"])
    }

    @Test func theCallListsTheTickedOnes() {
        let p = ProposalBatch.params(Self.list, ticked: ["p2", "p1", "p3"])
        #expect(p.proposals == ["p1", "p2"], "in the sheet's order, refused rows left out")
        #expect(p.from.isEmpty)
    }

    @Test func theOutcomeNamesWhatStartedAndWhatFailed() {
        let went = Array(Self.list.prefix(2))
        let items = [WorkspaceAcceptProposalsItem(proposal: "p1", workspace: "shop/ws-p1", done: true),
                     WorkspaceAcceptProposalsItem(proposal: "p2", done: false, error: "boom")]
        let o = ProposalBatch.outcome(went, items: items)
        #expect(o.started == ["p1": "shop/ws-p1"])
        #expect(o.failed == ["p2"])
        #expect(ProposalBatch.outcome(went, items: []).failed == ["p1", "p2"], "an answer without it counts as failed")
    }
}
