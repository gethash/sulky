import Foundation

/// What the person may change on a proposed workspace's card before
/// starting it. The stop is harness-neutral, so a change of harness keeps
/// it.
public struct ProposalChoice: Equatable, Sendable {
    public var harness: String
    public var model: String
    public var effort: String
    public var stop: String

    public init(harness: String, model: String, effort: String, stop: String = "") {
        self.harness = harness
        self.model = model
        self.effort = effort
        self.stop = stop
    }
}

/// Starting a workspace an agent proposed: what `workspace.accept_proposal`
/// is sent, which stops the card offers and when a proposal waits only
/// because of the project's own stop.
public enum ProposalStart {
    /// A stop the Mode pop-up offers; `asksFirst` stops are shown as
    /// “Edits – asks first” and cannot be chosen.
    public struct Offer: Equatable, Sendable {
        public let id: String
        public let asksFirst: Bool
    }

    /// The parameters of Start Workspace for what the card shows. Only what
    /// differs from the proposal is sent; the daemon keeps the rest. Another
    /// harness drops the proposal's model and effort, which belong to the
    /// old one, but keeps the stop. An empty stop means “as proposed” to the
    /// daemon, so it is never sent.
    public static func acceptParams(proposal: String, proposedHarness: String, review r: InboxReview, chosen: ProposalChoice) -> WorkspaceAcceptProposalParams {
        var p = WorkspaceAcceptProposalParams(proposal: proposal)
        if chosen.harness != proposedHarness {
            p.harness = chosen.harness
            p.model = chosen.model
            p.effort = chosen.effort
        } else {
            if chosen.model != r.model { p.model = chosen.model }
            if chosen.effort != r.effort { p.effort = chosen.effort }
        }
        if !chosen.stop.isEmpty, chosen.stop != r.stop { p.stop = chosen.stop }
        return p
    }

    /// Whether a stop is named in a row, the trail or a result line: every
    /// stop but the default Ask (ModeRing's rule).
    public static func namesStop(_ stop: String) -> Bool {
        !stop.isEmpty && stop != StopID.ask
    }

    /// The stops in the Mode pop-up after “default mode”: the ring, with
    /// Edits and Auto marked in a project that asks before tools run.
    public static func offeredStops(guarded: Bool) -> [Offer] {
        StartStops.order.map { Offer(id: $0, asksFirst: guarded && asksLess($0)) }
    }

    /// Edits and Auto answer requests themselves.
    static func asksLess(_ stop: String) -> Bool { stop == StopID.edits || stop == StopID.auto }

    /// Plan < Ask < Edits < Auto; no stop (the project's default) counts as
    /// Ask, a word outside the ring too.
    static func rank(_ stop: String) -> Int {
        StartStops.order.firstIndex(of: stop) ?? 1
    }

    /// Whether a proposal waits only because the agent asked for Edits or
    /// Auto above the project's own stop: under `agent_workspaces = "start"`
    /// that does not start by itself. Plan and Ask never wait for it.
    public static func heldBack(stop: String, projectStop: String, agentWorkspaces: String) -> Bool {
        agentWorkspaces == AgentWorkspaces.start && asksLess(stop) && rank(stop) > rank(projectStop)
    }
}
