import Foundation

/// Why a proposal cannot start in Start All N…: its row stays unticked and
/// says so.
public enum ProposalRefusal: Equatable, Sendable {
    /// The workspace that proposed it was archived: decline only.
    case plannerArchived
    /// The harness it asks for is not installed.
    case harnessMissing(String)
    /// The project asks first (`approvals = "ask"`) and the agent asked for
    /// Edits or Auto, which answer requests themselves.
    case asksFirst
}

/// One proposal of the Start All N… sheet.
public struct ProposalEntry: Equatable, Sendable, Identifiable {
    /// The proposal's id (`InboxReview.proposal`), as `accept_proposals`
    /// takes it.
    public var id: String
    public var name: String
    public var harness: String
    public var model: String
    /// What the agent asked for; "" starts in the project's own stop.
    public var stop: String
    /// The harness bills per API key (rule 9: money stays visible).
    public var billedPerKey: Bool
    public var refusal: ProposalRefusal?

    public init(id: String, name: String, harness: String, model: String = "", stop: String = "", billedPerKey: Bool = false, refusal: ProposalRefusal? = nil) {
        self.id = id
        self.name = name
        self.harness = harness
        self.model = model
        self.stop = stop
        self.billedPerKey = billedPerKey
        self.refusal = refusal
    }

    public var startable: Bool { refusal == nil }
}

/// Start All N…: which of a planner's proposals the sheet offers, which of
/// them can start, what it sends and what its result says. Each proposal
/// starts as its own card would start it (`workspace.accept_proposals`).
public enum ProposalBatch {
    /// Start All is offered while the planner has two or more open
    /// proposals; one stays with its card.
    public static func offered(open: Int) -> Bool { open >= 2 }

    /// What keeps a proposal from starting here, nil when it can. The
    /// Edits and Auto of a held-back proposal (above the project's own
    /// stop) start: ticking is the person's own say, as Start Workspace is.
    /// `installed` nil is unknown (the harness list has not arrived): the
    /// daemon decides then.
    public static func refusal(plannerArchived: Bool, harness: String, installed: Bool?, stop: String, approvals: String) -> ProposalRefusal? {
        if plannerArchived { return .plannerArchived }
        if installed == false { return .harnessMissing(harness) }
        if approvals == "ask", ProposalStart.asksLess(stop) { return .asksFirst }
        return nil
    }

    /// The rows that start ticked: every one that can start.
    public static func initialTicks(_ entries: [ProposalEntry]) -> Set<String> {
        Set(entries.filter(\.startable).map(\.id))
    }

    /// The proposals that start, in the sheet's order: ticked and startable.
    public static func going(_ entries: [ProposalEntry], ticked: Set<String>) -> [ProposalEntry] {
        entries.filter { $0.startable && ticked.contains($0.id) }
    }

    /// “Start 2 Workspaces”: what will start.
    public static func buttonCount(_ entries: [ProposalEntry], ticked: Set<String>) -> Int {
        going(entries, ticked: ticked).count
    }

    /// “2 stay on their cards”: everything that will not start now.
    public static func staying(_ entries: [ProposalEntry], ticked: Set<String>) -> [ProposalEntry] {
        entries.filter { !($0.startable && ticked.contains($0.id)) }
    }

    /// The call for what is ticked: the ids, never `from`, so nothing
    /// starts that is not listed.
    public static func params(_ entries: [ProposalEntry], ticked: Set<String>) -> WorkspaceAcceptProposalsParams {
        WorkspaceAcceptProposalsParams(proposals: going(entries, ticked: ticked).map(\.id))
    }

    /// What the daemon answered, by proposal.
    public struct Outcome: Equatable, Sendable {
        /// Proposal id → the workspace's ref.
        public var started: [String: String] = [:]
        /// The proposals that failed, in the sheet's order.
        public var failed: [String] = []

        public init(started: [String: String] = [:], failed: [String] = []) {
            self.started = started
            self.failed = failed
        }
    }

    /// The outcome of the items for the entries that went. A proposal the
    /// answer does not mention counts as failed.
    public static func outcome(_ went: [ProposalEntry], items: [WorkspaceAcceptProposalsItem]) -> Outcome {
        var o = Outcome()
        for e in went {
            if let item = items.first(where: { $0.proposal == e.id }), item.done {
                o.started[e.id] = item.workspace
            } else {
                o.failed.append(e.id)
            }
        }
        return o
    }
}
