import Foundation
import Observation
import SulkyKit

/// Settings › Projects without its window: the selected project's keys
/// (`project.config`), each change written as a text edit of config.toml
/// (`project.update`, `project.add_repo`, `.remove_repo`), removing a
/// project (`project.remove`), what the daemon refuses, and the confirmation a change needs (−32010, then
/// `confirm`). The view binds to it; the tests drive it against a daemon.
@Observable final class ProjectEditor {
    private unowned let model: AppModel
    /// The gallery's throwaway model, held here because nothing else does
    /// (the app's own model owns this object, so it is unowned above).
    @ObservationIgnored private var stagedOwner: AppModel?
    /// The gallery's editor: shows given data, never loads.
    private let staged: Bool

    var selected: String?
    private(set) var config: ProjectConfig?
    private(set) var findings: [InstructionFinding] = []
    /// What the project's harness offers (model, mode, effort), from
    /// `harness.list` (`AppModel.harnessOptions`).
    private(set) var options: SessionOptions?
    /// Base branch per repo name as the main workspace knows it; "" means
    /// the repo is no git repo.
    private(set) var bases: [String: String] = [:]
    /// What the daemon refused, by the key of the field that asked.
    private(set) var refusals: [String: String] = [:]
    /// A change that waits for your yes.
    var pending: PendingChange?
    /// The write under way, so a test can wait for it.
    @ObservationIgnored private(set) var inflight: Task<Void, Never>?

    init(model: AppModel) {
        self.model = model
        staged = false
    }

    /// A project's keys without a daemon (the gallery).
    init(model: AppModel, staged config: ProjectConfig, findings: [InstructionFinding] = [], options: SessionOptions? = nil,
         bases: [String: String] = [:], refusals: [String: String] = [:]) {
        self.model = model
        stagedOwner = model
        staged = true
        selected = config.id
        self.config = config
        self.findings = findings
        self.options = options
        self.bases = bases
        self.refusals = refusals
    }

    /// Waits for the write under way (tests).
    func settle() async { await inflight?.value }

    // MARK: Reading

    /// Loads the selected project; without a selection, the first one.
    func load(projects: [ProjectSummary]) async {
        if staged { return }
        guard let id = selected else { selected = projects.first?.id; return }
        do {
            let c = try await model.client.call(SulkyMethods.projectConfig, ProjectRef(project: id))
            guard id == selected else { return }
            config = c
            refusals = [:]
        } catch {
            refusals = ["": SulkyError(error).description]
            return
        }
        bases = [:]
        if let main = model.status?.rows.first(where: { $0.project.id == id && $0.workspace.kind == "main" }) {
            for r in main.workspace.repos {
                let name = r.repoId.split(separator: "/").last.map(String.init) ?? r.repoId
                bases[name] = r.base
            }
        }
        findings = (try? await model.client.call(SulkyMethods.projectCheck, WorkspaceRef(workspace: id))) ?? []
        await loadOptions()
    }

    func loadOptions() async {
        guard let c = config else { return }
        await model.loadOptions(harness: c.harness)
        guard c.id == config?.id else { return }
        options = model.harnessOptions[c.harness]
    }

    // MARK: What the form offers

    func harnessNames(_ c: ProjectConfig) -> [String] {
        var names = model.harnesses.map(\.name)
        if !names.contains(c.harness) { names.insert(c.harness, at: 0) }
        return names
    }

    func values(_ kind: String, _ current: String) -> [OptionValue] {
        var vs = options?.options.first { $0.kind == kind }?.values ?? []
        if !current.isEmpty, !vs.contains(where: { $0.value == current }) { vs.insert(OptionValue(value: current), at: 0) }
        return vs
    }

    /// In a project that asks, a mode that never asks is not offered as
    /// the default.
    func neverAsks(_ v: OptionValue) -> Bool {
        Self.neverAsks(v, guarded: config?.guarded == true, options: options)
    }

    /// Only options with ask marks (`guarded`) say which modes ask.
    static func neverAsks(_ v: OptionValue, guarded: Bool, options: SessionOptions?) -> Bool {
        guarded && options?.guarded == true && !v.asks
    }

    /// The repo's base branch, or “no git” for a folder without one.
    func branch(_ r: ProjectRepo) -> String {
        if !r.defaultBranch.isEmpty { return r.defaultBranch }
        guard let base = bases[r.name] else { return "" }
        return base.isEmpty ? String(localized: "no git", comment: "Settings › Projects: a repo that is no git repository") : base
    }

    // MARK: Writing

    /// Writes keys of `project`, named by the form that showed it: a field
    /// left as you switch projects still goes to its own project.
    func update(_ key: String, _ project: String, confirmed: Bool = false, _ change: @escaping (inout ProjectUpdateParams) -> Void) {
        var p = ProjectUpdateParams(project: project, confirm: confirmed)
        change(&p)
        write(key, p.approvals != nil ? askTitle : nil) { [model] in
            try await model.client.call(SulkyMethods.projectUpdate, p)
        } again: { [weak self] in
            self?.update(key, project, confirmed: true, change)
        }
    }

    /// “Give sessions sulky's tools”: `sulky_tools`.
    func setSulkyTools(_ on: Bool, _ project: String) {
        update("sulky_tools", project) { $0.sulkyTools = on }
    }

    /// “Agent pull requests: Propose / Open”: `agent_prs`, what sulky's
    /// pull_request tool does – a proposal in the inbox, or push and open.
    func setAgentPRs(_ value: String, _ project: String) {
        update("agent_prs", project) { $0.agentPrs = value }
    }

    /// “Agent workspaces: Propose / Start / Off”:
    /// `agent_workspaces`, what sulky's start_workspace tool does.
    func setAgentWorkspaces(_ value: String, _ project: String) {
        update("agent_workspaces", project) { $0.agentWorkspaces = value }
    }

    func setMaxAgentWorkspaces(_ input: String, _ project: String) {
        let value = input.trimmingCharacters(in: .whitespacesAndNewlines)
        if value.isEmpty {
            update("max_agent_workspaces", project) { $0.maxAgentWorkspaces = -1 }
        } else if let limit = Int(value), limit >= 0 {
            update("max_agent_workspaces", project) { $0.maxAgentWorkspaces = limit }
        } else {
            refusals["max_agent_workspaces"] = String(localized: "Enter a whole number of 0 or more.", comment: "Settings › Projects: invalid agent workspace limit")
        }
    }

    /// “Start new sessions in”: the project's default stop,
    /// `""` removes it. The daemon refuses Edits and Auto while the project
    /// asks; the refusal shows under the form.
    func setDefaultStop(_ stop: String, _ project: String) {
        update("default_stop", project) { $0.defaultStop = stop }
    }

    /// “Branching”: where new workspaces work – a new branch,
    /// a picked one or the project folder; the place chip changes it per
    /// workspace. "new" removes the key (the default).
    func setBranching(_ value: String, _ project: String) {
        update("branching", project) { $0.branching = value == "new" ? "" : value }
    }

    /// “Clean up”: `archive_landed`, when the daemon archives a workspace
    /// whose work landed (never, now or an age).
    func setArchiveLanded(_ value: String, _ project: String) {
        update("archive_landed", project) { $0.archiveLanded = value }
    }

    /// `archive_landed`'s values (`CleanUp.values`) with the form's words.
    static func cleanUpTitle(_ value: String) -> LocalizedStringResource {
        switch value {
        case "never": LocalizedStringResource("Never", comment: "Settings › Projects, Clean up: archive_landed = never")
        case "now": LocalizedStringResource("Right away", comment: "Settings › Projects, Clean up: archive_landed = now")
        case "1d": LocalizedStringResource("After 1 day", comment: "Settings › Projects, Clean up: archive_landed = 1d")
        case "7d": LocalizedStringResource("After 7 days", comment: "Settings › Projects, Clean up: archive_landed = 7d")
        default: LocalizedStringResource(stringLiteral: value)
        }
    }

    /// `branching`'s values with the form's words.
    static let branchingChoices: [(value: String, title: LocalizedStringResource)] = [
        ("new", LocalizedStringResource("New branch per workspace", comment: "Settings › Projects, New Project: branching = new")),
        ("pick", LocalizedStringResource("Pick a branch", comment: "Settings › Projects, New Project: branching = pick")),
        ("direct", LocalizedStringResource("Direct in the project folder", comment: "Settings › Projects, New Project: branching = direct")),
    ]

    /// The project asks for approvals (`approvals = "ask"`).
    static func asks(_ c: ProjectConfig) -> Bool { c.approvals == "ask" || c.guarded }

    /// Edits and Auto let requests through without asking.
    static func asksLess(_ stop: String) -> Bool { stop == StopID.edits || stop == StopID.auto }

    /// The pop-up's values: the daemon's word and the form's.
    static let agentPRChoices: [(value: String, title: LocalizedStringResource)] = [
        ("propose", LocalizedStringResource("Propose", comment: "Settings › Projects: agent pull requests go into the inbox")),
        ("open", LocalizedStringResource("Open", comment: "Settings › Projects: agent pull requests are pushed and opened at once")),
    ]

    /// `agent_workspaces`' values with the form's words.
    static let agentWorkspaceChoices: [(value: String, title: LocalizedStringResource)] = [
        (AgentWorkspaces.propose, LocalizedStringResource("Propose", comment: "Settings › Projects: agent workspaces wait in the inbox")),
        (AgentWorkspaces.start, LocalizedStringResource("Start", comment: "Settings › Projects: agent workspaces start at once")),
        (AgentWorkspaces.off, LocalizedStringResource("Off", comment: "Settings › Projects: agents get no workspace tools")),
    ]

    /// Start acts as Propose in a project that asks whose agent runs MCP
    /// tools without asking (OpenCode, `HarnessInfo.askSkipsMcp`). The
    /// harness's name, or nil.
    func startProposes(_ c: ProjectConfig, harnesses: [HarnessInfo]) -> String? {
        guard Self.asks(c), let h = harnesses.first(where: { $0.name == c.harness }), h.askSkipsMcp else { return nil }
        return harnessName(h.name)
    }

    private var askTitle: String? {
        guard let c = config else { return nil }
        return String(localized: "Stop asking for approvals in \(c.name)?", comment: "Settings › Projects: alert title")
    }

    /// Runs a write; a refusal shows under the form, a change that needs
    /// confirmation asks first and runs `again` with confirm.
    private func write(_ key: String, _ confirmTitle: String? = nil, _ call: @escaping () async throws -> ProjectConfig, again: (() -> Void)? = nil) {
        let id = config?.id
        let harness = config?.harness
        inflight = Task { [weak self] in
            do {
                let c = try await call()
                guard let self, c.id == selected else { return }
                config = c
                refusals[key] = nil
                if c.harness != harness { await loadOptions() }
            } catch SulkyError.rpc(let e) where e.needsConfirm && again != nil {
                guard let self, let again else { return }
                let name = config?.name ?? ""
                if let confirmTitle {
                    pending = PendingChange(
                        title: confirmTitle,
                        message: String(localized: "New agents in \(name) run tools without asking, and nothing from them reaches your inbox. Running agents keep their settings.",
                                        comment: "Settings › Projects: alert when approvals are turned off"),
                        button: String(localized: "Stop Asking", comment: "Settings › Projects: alert button"),
                        resend: again)
                } else {
                    pending = PendingChange(title: String(localized: "Confirm"), message: e.message,
                                            button: String(localized: "Continue"), resend: again)
                }
            } catch {
                guard let self, id == selected else { return }
                refusals[key] = SulkyError(error).description
            }
        }
    }

    /// The − of a repo asks first: the repo leaves config.toml and is
    /// archived in the daemon's store.
    func confirmRemoveRepo(_ name: String, from c: ProjectConfig) {
        pending = PendingChange(
            title: String(localized: "Remove \(name) from \(c.name)?", comment: "Settings › Projects: alert title"),
            message: String(localized: "New workspaces no longer get a worktree of \(name); sulky archives the repo in its store, older workspaces keep theirs. The folder itself is not touched.",
                            comment: "Settings › Projects: alert when a repo is removed"),
            button: String(localized: "Remove", comment: "Settings › Projects: alert button"),
            resend: { [weak self] in self?.removeRepo(name) })
    }

    func removeRepo(_ name: String) {
        guard let id = config?.id else { return }
        write("repos") { [model] in try await model.client.call(SulkyMethods.projectRemoveRepo, ProjectRemoveRepoParams(project: id, name: name)) }
    }

    // MARK: Removing a project

    /// The − under the project list asks first; the daemon may ask again
    /// (−32010: an active session or a workspace not archived), in its own
    /// words, and then gets `confirm`.
    func confirmRemoveProject(_ id: String, name: String) {
        let shown = name.isEmpty ? id : name
        pending = PendingChange(
            title: String(localized: "Remove project \(shown)?", comment: "Settings › Projects: alert title for the − under the list"),
            message: String(localized: "Its workspaces stay on disk. sulky takes the project out of config.toml; comments elsewhere in the file stay.",
                            comment: "Settings › Projects: alert when a project is removed"),
            button: String(localized: "Remove", comment: "Settings › Projects: alert button"),
            resend: { [weak self] in self?.removeProject(id, name: shown) })
    }

    /// Called with the removed project's id, so the view can move the
    /// selection on and drop what it keeps of the project.
    @ObservationIgnored var onRemoved: ((String) -> Void)?

    func removeProject(_ id: String, name: String, confirmed: Bool = false) {
        inflight = Task { [weak self, model] in
            do {
                _ = try await model.client.call(SulkyMethods.projectRemove, ProjectRemoveParams(project: id, confirm: confirmed))
                guard let self else { return }
                refusals["project"] = nil
                if selected == id {
                    selected = nil
                    config = nil
                }
                onRemoved?(id)
            } catch SulkyError.rpc(let e) where e.needsConfirm && !confirmed {
                guard let self else { return }
                pending = PendingChange(
                    title: String(localized: "Remove project \(name) anyway?", comment: "Settings › Projects: alert title when the daemon asks again"),
                    message: e.message,
                    button: String(localized: "Remove Anyway", comment: "Settings › Projects: alert button"),
                    resend: { [weak self] in self?.removeProject(id, name: name, confirmed: true) })
            } catch {
                self?.refusals["project"] = SulkyError(error).description
            }
        }
    }

    /// A repo by path; its name is the folder's name.
    func addRepo(path: String) {
        guard let id = config?.id else { return }
        let repo = ProjectRepo(name: (path as NSString).lastPathComponent, path: path)
        write("repos") { [model] in try await model.client.call(SulkyMethods.projectAddRepo, ProjectAddRepoParams(project: id, repo: repo)) }
    }
}
