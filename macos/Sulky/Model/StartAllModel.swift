import Observation
import SulkyKit
import SwiftUI

/// Start All N… without its sheet (StartAllSheet README): one row per open
/// proposal of a planner, each as its own card would start it. The rows
/// are read from the inbox while the sheet chooses; Start freezes them
/// and calls `workspace.accept_proposals` with the ticked ids. The sheet
/// binds to it; the tests drive it.
@Observable final class StartAllModel {
    enum Phase { case choose, running, result }

    private unowned let model: AppModel
    /// The gallery's throwaway model, held here because nothing else does.
    @ObservationIgnored private var stagedOwner: AppModel?
    private let staged: [ProposalEntry]?
    /// The planner workspace (a ref).
    let planner: String

    /// What the person unticked; a row that can start is ticked otherwise.
    private(set) var unticked: Set<String> = []
    private(set) var phase = Phase.choose
    /// Frozen when Start is pressed: what went stays listed after the
    /// proposals left the inbox.
    private var frozen: [ProposalEntry]?
    private var went: [ProposalEntry] = []
    /// The daemon's answer by proposal.
    private(set) var items: [String: WorkspaceAcceptProposalsItem] = [:]
    /// A failed call (nothing answered per proposal).
    private(set) var failure: String?

    init(model: AppModel, planner: String) {
        self.model = model
        self.planner = planner
        staged = nil
    }

    /// The sheet's data without a daemon (the gallery).
    init(model: AppModel, planner: String, staged entries: [ProposalEntry], unticked: Set<String> = [], phase: Phase = .choose,
         items: [WorkspaceAcceptProposalsItem] = []) {
        self.model = model
        stagedOwner = model
        self.planner = planner
        staged = entries
        self.unticked = unticked
        self.phase = phase
        self.items = Dictionary(items.map { ($0.proposal, $0) }, uniquingKeysWith: { a, _ in a })
        if phase == .result {
            went = ProposalBatch.going(entries, ticked: ProposalBatch.initialTicks(entries).subtracting(unticked))
            frozen = entries
        }
    }

    // MARK: What it says

    var plannerTitle: String { model.title(of: planner) }
    var projectName: String {
        guard let p = model.row(for: planner)?.project else { return projectID(ofRef: planner) }
        return p.name.isEmpty ? p.id : p.name
    }

    /// The planner's open proposals, oldest first, with what keeps one from
    /// starting.
    var entries: [ProposalEntry] {
        if let frozen { return frozen }
        if let staged { return staged }
        return model.workspaceProposals(for: planner).map { e in
            let r = e.review ?? InboxReview()
            let harness = model.proposedHarness(e)
            let info = model.harnesses.first { $0.name == harness }
            let refusal = ProposalBatch.refusal(plannerArchived: e.declineOnly, harness: harness, installed: info?.installed,
                                                stop: r.stop, approvals: model.projectConfigs[e.projectId]?.approvals ?? "")
            return ProposalEntry(id: r.proposal.isEmpty ? AppModel.proposalID(e) : r.proposal, name: r.title, harness: harness, model: r.model,
                                 stop: r.stop, billedPerKey: info?.auth == "api_key", refusal: refusal)
        }
    }

    var ticked: Set<String> { ProposalBatch.initialTicks(entries).subtracting(unticked) }
    func isTicked(_ id: String) -> Bool { ticked.contains(id) }

    func toggle(_ id: String) {
        guard phase == .choose, entries.first(where: { $0.id == id })?.startable == true else { return }
        if unticked.contains(id) { unticked.remove(id) } else { unticked.insert(id) }
    }

    /// “Start 2 Workspaces”.
    var buttonCount: Int { ProposalBatch.buttonCount(entries, ticked: ticked) }
    /// “2 stay on their cards”.
    var stayCount: Int { ProposalBatch.staying(entries, ticked: ticked).count }
    var canStart: Bool { phase == .choose && buttonCount > 0 && model.isOnline }

    /// The rows the sheet lists: all while choosing, those that went after.
    var rows: [ProposalEntry] { phase == .result ? went : entries }

    /// The agent, model and stop of a row: “OpenCode · Sonnet 5.5” and the
    /// stop apart (its own column).
    func agent(_ e: ProposalEntry) -> String { model.agentWords(harness: e.harness, model: e.model) }
    func stop(_ e: ProposalEntry) -> String? { ProposalStart.namesStop(e.stop) ? StopRing.word(e.stop) : nil }

    /// Why a row cannot start, in words.
    func reason(_ r: ProposalRefusal) -> String {
        switch r {
        case .plannerArchived:
            String(localized: "\(plannerTitle) was archived – these can only be declined", comment: "Start All sheet: the planner's workspace was archived, the proposals are decline only")
        case .harnessMissing(let h):
            String(localized: "\(harnessName(h)) is not installed – install it, or start this one with another agent on its card", comment: "Start All sheet: the proposed harness is not installed")
        case .asksFirst:
            String(localized: "\(projectName) asks before edits and commands (approvals = “ask”) – start it in plan or ask on its card", comment: "Start All sheet: the project asks first and the agent asked for Edits or Auto")
        }
    }

    // MARK: The result

    /// The row's result: the branch it started on, or the daemon's words.
    enum RowResult: Equatable { case started(branch: String), failed(String) }

    func result(_ id: String) -> RowResult? {
        guard phase == .result, went.contains(where: { $0.id == id }) else { return nil }
        if let item = items[id], item.done {
            return .started(branch: branch(of: item.workspace))
        }
        return .failed(items[id].map { said($0.errorMessage, else: $0.error) } ?? failure ?? String(localized: "the daemon did not answer for it", comment: "Start All sheet: no answer for a proposal"))
    }

    private func branch(of ref: String) -> String {
        if let b = model.row(for: ref)?.workspace.repos.first(where: { $0.isWorktree && !$0.branch.isEmpty })?.branch { return b }
        return ref.isEmpty ? "" : BranchName.prefix + shortName(ref)
    }

    var outcome: ProposalBatch.Outcome {
        ProposalBatch.outcome(went, items: went.compactMap { items[$0.id] })
    }

    /// “Started 2 of 3 Workspaces”.
    var resultCount: (started: Int, of: Int) { (outcome.started.count, went.count) }

    // MARK: Calls

    /// Starts what is ticked, in one call; the sheet then shows the result.
    func start() async {
        guard canStart else { return }
        let list = entries
        let ticks = ticked
        went = ProposalBatch.going(list, ticked: ticks)
        frozen = list
        phase = .running
        // The planner hears it and runs a turn, so its entry leaves the inbox;
        // that is not an answer from elsewhere.
        model.keep(planner)
        do {
            let r = try await model.client.call(SulkyMethods.workspaceAcceptProposals, ProposalBatch.params(list, ticked: ticks))
            items = Dictionary(r.items.map { ($0.proposal, $0) }, uniquingKeysWith: { a, _ in a })
        } catch {
            failure = SulkyError(error).rpcText ?? SulkyError(error).description
        }
        phase = .result
        let o = outcome
        let stayed = list.filter { !o.started.keys.contains($0.id) }.map(\.name)
        model.show(ok: o.failed.isEmpty, Self.resultLine(started: o.started.count, stayed: stayed, planner: plannerTitle))
        await model.refreshInbox()
    }

    /// “started 2 workspaces – invoice-round stays on its card”, or – when
    /// every one started – “started 3 workspaces, the agent in Plan the
    /// checkout rework hears it after its turn”.
    static func resultLine(started n: Int, stayed: [String], planner: String) -> String {
        var text = n == 1 ? String(localized: "started 1 workspace", comment: "Result line: Start All N")
                          : String(localized: "started \(n) workspaces", comment: "Result line: Start All N")
        if stayed.isEmpty {
            return text + ", " + String(localized: "the agent in \(planner) hears it after its turn", comment: "Result line: Start All N, the proposing agent is told after its turn")
        }
        let names = stayed.formatted(.list(type: .and))
        text += " – " + (stayed.count == 1 ? String(localized: "\(names) stays on its card", comment: "Result line: Start All N, the proposal that stayed")
                                            : String(localized: "\(names) stay on their cards", comment: "Result line: Start All N, the proposals that stayed"))
        return text
    }
}
