import Observation
import SulkyKit
import SwiftUI

/// The list ↩ opens before a new workspace starts in several projects
/// (board 521): the dry run of `workspace.create_many` per project with
/// agent · model · stop · “API key $” and its state, the shared Branch
/// name (a change runs the dry run again for all), and the start of the
/// ticked, ready ones. Nothing is renamed or created behind your back.
/// The sheet binds to it; the tests drive it.
@Observable final class StartManyModel {
    enum Phase { case choose, running, result }

    private unowned let app: AppModel
    /// The gallery's throwaway model, held here because nothing else does.
    @ObservationIgnored private var stagedOwner: AppModel?
    @ObservationIgnored private weak var draft: NewWorkspaceDraft?
    private let staged: Bool
    let prompt: String
    /// The projects, in the sidebar's order.
    let projects: [String]
    /// The sidebar group they make, for the sub-title.
    let group: String?
    /// What the agent chip chose; "" each project's own.
    private let chosen: StartChoice

    /// The Branch field's text, as typed; "" lets the prompt name it.
    var field: String
    /// The name every project gets: the dry run's, once it ran.
    private(set) var name = ""
    private(set) var states: [String: ManyState] = [:]
    /// The dry run for the name as it stands; false while it runs.
    private(set) var checked = false
    private(set) var refusal: String?
    private(set) var unticked: Set<String> = []
    private(set) var phase = Phase.choose
    private var went: [String] = []
    private(set) var items: [String: WorkspaceCreateManyItem] = [:]
    private(set) var failure: String?

    init(app: AppModel, draft: NewWorkspaceDraft, prompt: String) {
        self.app = app
        self.draft = draft
        self.prompt = prompt
        projects = draft.targetIDs
        group = draft.target.group(in: draft.layout)
        chosen = draft.start
        field = draft.branchField
        staged = false
    }

    /// The sheet's data without a daemon (the gallery).
    init(app: AppModel, prompt: String, projects: [String], group: String?, chosen: StartChoice = StartChoice(), name: String, field: String = "",
         states: [String: ManyState], unticked: Set<String> = [], phase: Phase = .choose, items: [WorkspaceCreateManyItem] = []) {
        self.app = app
        stagedOwner = app
        self.prompt = prompt
        self.projects = projects
        self.group = group
        self.chosen = chosen
        self.name = name
        self.field = field
        self.states = states
        self.unticked = unticked
        self.phase = phase
        self.items = Dictionary(items.map { ($0.project, $0) }, uniquingKeysWith: { a, _ in a })
        staged = true
        checked = true
        if phase == .result { went = StartMany.going(projects, states: states, ticked: ticked) }
    }

    // MARK: What it says

    func title(_ id: String) -> String { draft?.projectTitle(id) ?? app.projects.first { $0.id == id }.map { $0.name.isEmpty ? $0.id : $0.name } ?? id }

    /// “group sites” or “shop, blog”.
    var scope: String {
        if let group { return String(localized: "group \(group)", comment: "Start in several projects sheet: the sidebar group") }
        return projects.map(title).joined(separator: ", ")
    }

    var ticked: Set<String> { StartMany.initialTicks(states).subtracting(unticked) }
    func isTicked(_ id: String) -> Bool { ticked.contains(id) }

    func toggle(_ id: String) {
        guard phase == .choose, states[id]?.ready == true else { return }
        if unticked.contains(id) { unticked.remove(id) } else { unticked.insert(id) }
    }

    /// “Start in 2 Projects”.
    var buttonCount: Int { StartMany.buttonCount(projects, states: states, ticked: ticked) }
    var canStart: Bool { phase == .choose && checked && buttonCount > 0 && app.isOnline }
    /// The projects left out: “blog and docs stay out”.
    var staying: [String] { StartMany.staying(projects, states: states, ticked: ticked) }

    var rows: [String] { phase == .result ? went : projects }

    /// The branch's short name for the field's placeholder.
    var derivedName: String { name }

    // MARK: A row

    private func config(_ id: String) -> ProjectConfig? { app.projectConfigs[id] }

    /// The harness a project starts with: the one chosen, else its own.
    func harness(_ id: String) -> String { chosen.harness.isEmpty ? config(id)?.harness ?? app.projectHarness(id) : chosen.harness }

    /// “Codex · gpt-5.5”: the chosen model, else the project's for its own
    /// harness.
    func agent(_ id: String) -> String {
        let h = harness(id)
        let own = config(id)?.harness == h
        let model = chosen.model.isEmpty ? (own ? config(id)?.model ?? "" : "") : chosen.model
        return app.agentWords(harness: h, model: model)
    }

    /// The stop when it is not Ask.
    func stop(_ id: String) -> String? {
        let s = chosen.stop.isEmpty ? config(id)?.defaultStop ?? "" : chosen.stop
        return ProposalStart.namesStop(s) ? StopRing.word(s) : nil
    }

    func billedPerKey(_ id: String) -> Bool { app.harnesses.first { $0.name == harness(id) }?.auth == "api_key" }

    /// What the dry run says in words under a project; nil while it runs.
    func state(_ id: String) -> (dot: Color, text: String)? {
        switch states[id] {
        case nil: nil
        case .ready(let base)?:
            (Palette.green, base.isEmpty ? String(localized: "ready · new branch", comment: "Start in several projects sheet: the dry run found the project ready")
                                         : String(localized: "ready · new branch from \(base)", comment: "Start in several projects sheet: the dry run found the project ready; the base"))
        case .taken(let suggestion)?:
            (Palette.yellow, String(localized: "name taken by an active workspace – next free: \(suggestion) · skipped unless the name changes",
                                    comment: "Start in several projects sheet: the name is taken; the next free one"))
        case .noCommits?:
            (Palette.red, String(localized: "repo without commits – skipped", comment: "Start in several projects sheet: a repo without a commit"))
        case .failed(let why)?:
            (Palette.red, why)
        }
    }

    // MARK: The result

    enum RowResult: Equatable { case started(branch: String), failed(String) }

    func result(_ id: String) -> RowResult? {
        guard phase == .result, went.contains(id) else { return nil }
        guard let item = items[id], item.done else {
            guard let item = items[id] else {
                return .failed(failure ?? String(localized: "the daemon did not answer for it", comment: "Start All sheet: no answer for a proposal"))
            }
            if item.errorMessage?.id == StartMany.nameTaken {
                let suggestion = item.errorMessage?.args["suggestion"] ?? ""
                return .failed(String(localized: "the name \(BranchName.prefix + name) was taken meanwhile by an active workspace – next free: \(suggestion)",
                                      comment: "Start in several projects sheet: the name was taken between the dry run and the start; the next free one"))
            }
            return .failed(said(item.errorMessage, else: item.error))
        }
        let branch = item.workspace?.repos.first { $0.isWorktree && !$0.branch.isEmpty }?.branch ?? ""
        return .started(branch: branch)
    }

    var outcome: StartMany.Outcome { StartMany.outcome(went, items: went.compactMap { items[$0] }) }

    /// “Started 2 of 3 Workspaces”.
    var resultCount: (started: Int, of: Int) { (outcome.started.count, went.count) }

    // MARK: Calls

    /// The dry run for the name as it is now; the shared name comes back
    /// from the daemon.
    func check() async {
        guard !staged, let draft else { return }
        checked = false
        let key = field
        do {
            let r = try await app.client.call(SulkyMethods.workspaceCreateMany,
                                              draft.manyParams(prompt: prompt, projects: projects, name: BranchName.chosen(field), dryRun: true))
            guard key == field else { return }
            name = r.name
            states = Dictionary(r.items.map { ($0.project, StartMany.state(of: $0, text: $0.errorMessage?.text)) }, uniquingKeysWith: { a, _ in a })
            unticked = []
            refusal = nil
            checked = true
        } catch is CancellationError {
            return
        } catch {
            guard key == field else { return }
            let e = SulkyError(error)
            refusal = e.isDaemonOlder ? String(localized: "The daemon is older than the app – restart it") : e.rpcText ?? e.description
        }
    }

    /// Starts what is ticked and ready, in one call.
    func start() async {
        guard canStart, let draft else { return }
        let list = StartMany.going(projects, states: states, ticked: ticked)
        went = list
        phase = .running
        do {
            let r = try await app.client.call(SulkyMethods.workspaceCreateMany,
                                              draft.manyParams(prompt: prompt, projects: list, name: BranchName.chosen(field) ?? name, dryRun: false))
            items = Dictionary(r.items.map { ($0.project, $0) }, uniquingKeysWith: { a, _ in a })
        } catch {
            failure = SulkyError(error).rpcText ?? SulkyError(error).description
        }
        phase = .result
        let o = outcome
        let stays = projects.filter { !o.started.keys.contains($0) }
        app.show(ok: o.failed.isEmpty, Self.resultLine(startedIn: projects.filter { o.started.keys.contains($0) }.map(title),
                                                      stays: stays.map { ($0, reason($0)) }.map { (title($0.0), $0.1) }))
    }

    /// A short reason a project stayed out, nil when you left it out.
    private func reason(_ id: String) -> String? {
        if case .failed(let why)? = result(id) { return why }
        switch states[id] {
        case .taken?: return String(localized: "name taken", comment: "Result line: a project stayed out because the name is taken")
        case .noCommits?: return String(localized: "no commits", comment: "Result line: a project stayed out because its repo has no commit")
        case .failed(let why)?: return why
        default: return nil
        }
    }

    /// “started 2 workspaces in website, docs – blog stays: name taken”.
    static func resultLine(startedIn: [String], stays: [(name: String, reason: String?)]) -> String {
        let n = startedIn.count
        var text = n == 1 ? String(localized: "started 1 workspace in \(startedIn.formatted(.list(type: .and)))", comment: "Result line: new workspace in several projects, one started")
                          : String(localized: "started \(n) workspaces in \(startedIn.formatted(.list(type: .and)))", comment: "Result line: new workspace in several projects")
        guard !stays.isEmpty else { return text }
        let names = stays.map(\.name).formatted(.list(type: .and))
        text += " – " + (stays.count == 1 ? String(localized: "\(names) stays", comment: "Result line: new workspace in several projects, the project that stayed out")
                                           : String(localized: "\(names) stay", comment: "Result line: new workspace in several projects, the projects that stayed out"))
        if stays.count == 1, let why = stays[0].reason { text += ": " + why }
        return text
    }

    /// The sheet closes: what was typed in the Branch field goes back to
    /// the composer; once something started the draft is done.
    func close() {
        guard let draft else { return }
        if phase == .result, !outcome.started.isEmpty {
            app.finishCreating()
            return
        }
        draft.branchField = field
        draft.confirming = nil
    }
}
