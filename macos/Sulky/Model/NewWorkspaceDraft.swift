import Foundation
import Observation
import SulkyKit

/// Where a new workspace works (PlaceChip): a new branch from a
/// base, an existing branch, or the project folder itself.
enum Place: String, CaseIterable {
    case new, branch, direct

    /// The place a project starts with: its `branching` (new, pick,
    /// direct); a project without git, or a repo without a commit, always
    /// works directly (`PlaceDefault`).
    static func of(_ c: ProjectConfig?, noCommits: Bool = false) -> Place {
        guard let c else { return .new }
        switch PlaceDefault.of(noGit: c.noGit, noCommits: noCommits, branching: c.branching) {
        case .new: return .new
        case .branch: return .branch
        case .direct: return .direct
        }
    }
}

/// The new-workspace composer collects the project, place, harness and
/// first prompt. The daemon can derive the short name from the prompt.
@MainActor @Observable final class NewWorkspaceDraft {
    private(set) var project: String
    /// From a Board column's “+”: the project cannot change.
    let fixed: Bool
    /// nil: the project's default (`Place.of`).
    var chosenPlace: Place?
    /// The base of a new branch; "" each repo's default branch.
    var base = ""
    /// The existing branch of place branch.
    var branch = ""
    /// The agent: harness, model, stop and effort; empty values are the
    /// project's.
    var start = StartChoice()
    /// `workspace.create` with `dry_run` for what is chosen now.
    private(set) var preview: Workspace?
    /// The dry run's refusal (a branch checked out elsewhere, a bad base).
    private(set) var refusal: String?
    /// The Branch field's text, as typed: the short name of a new branch
    /// (after “sulky/”); "" lets the prompt name it. The view normalizes
    /// what is typed (`BranchName.normalize`).
    var branchField = ""
    /// A name the person chose that an active workspace holds, from the
    /// last dry run; counts only for that very name (`branchState`).
    private(set) var nameTaken: BranchName.Taken?
    /// `project.branches`, for the place menu.
    private(set) var branches: [RepoBranches] = []
    private(set) var ports: DaemonConfig?
    var busy = false
    /// The place menu (⌥⌘P).
    var placeOpen = false
    /// The Agent chip's menu: harness, model, effort.
    var agentOpen = false
    /// The field: the composer's own model, its references read in the
    /// project's main workspace (the project folder).
    private(set) var composer: ComposerModel
    @ObservationIgnored weak var app: AppModel?

    init(project: String, fixed: Bool, app: AppModel?) {
        self.project = project
        self.fixed = fixed
        self.app = app
        composer = ComposerModel(ref: Self.mainRef(project, app), app: app)
        hook()
    }

    /// `@` reads files in the project folder: its main workspace's ref.
    static func mainRef(_ project: String, _ app: AppModel?) -> String {
        app?.status?.rows.first { $0.project.id == project && $0.workspace.kind == "main" }?.ref ?? project + "/main"
    }

    private func hook() {
        composer.create = { [weak self] text, attachments in
            guard let self else { return false }
            return await self.create(prompt: text, attachments: attachments)
        }
        composer.leave = { [weak self] in self?.app?.endCreating() }
        composer.cycleStop = { [weak self] forward in self?.cycleStop(forward: forward) }
    }

    /// The stop the new agent starts in: chosen, else the project's.
    var stop: String { start.stop.isEmpty ? config?.defaultStop ?? "" : start.stop }

    /// ⇧⇥ in the field: the ring's next stop (⌥⇧⇥ the one before); a
    /// guarded project skips the stops that ask less.
    func cycleStop(forward: Bool) {
        start.stop = StartStops.next(from: stop, guarded: config?.guarded == true, forward: forward)
    }

    /// The gallery's draft: given data, no daemon.
    init(staged project: String, config: ProjectConfig?, preview: Workspace?, branches: [RepoBranches] = [], ports: DaemonConfig? = nil, place: Place? = nil,
         branch: String = "", app: AppModel? = nil) {
        self.project = project
        fixed = false
        // The app only for what it shows (rows sharing the folder); the
        // gallery never loads.
        self.app = app
        self.branch = branch
        composer = ComposerModel(ref: project, app: nil)
        self.preview = preview
        self.branches = branches
        self.ports = ports
        chosenPlace = place
        stagedConfig = config
    }

    @ObservationIgnored private var stagedConfig: ProjectConfig?

    var config: ProjectConfig? { app?.projectConfigs[project] ?? stagedConfig }

    /// Where it goes: chosen, else the project's branching.
    var place: Place { chosenPlace ?? Place.of(config, noCommits: noCommits) }

    /// Without git only direct is possible.
    var noGit: Bool { config?.noGit == true }

    /// A git repo of the project has no commit yet: no worktree can start
    /// from it, so New and Existing branch wait for the first commit and
    /// the composer starts at Direct. The project's Branching is not
    /// touched; `branches` is re-read while this holds, so the composer
    /// follows it again once a commit exists.
    var noCommits: Bool { !noGit && branches.contains { $0.noCommits } }

    func setProject(_ id: String) {
        guard !fixed, id != project else { return }
        project = id
        // The words go along; references named files of the other project.
        let words = composer.plainText
        composer = ComposerModel(ref: Self.mainRef(id, app), app: app)
        hook()
        if !words.isEmpty { composer.setDraft(words) }
        chosenPlace = nil
        base = ""
        branch = ""
        start = StartChoice()
        preview = nil
        refusal = nil
        branchField = ""
        nameTaken = nil
        branches = []
    }

    // MARK: The agent

    /// The harness the agent starts with: chosen, else the project's.
    var harness: String { start.harness.isEmpty ? config?.harness ?? "" : start.harness }

    /// The project's model and effort are meant for its own harness; with
    /// another one the agent's own apply (as `supervisor.plan` does).
    private var projectHarness: Bool { config.map { $0.harness == harness } ?? false }

    /// The model the agent starts with: chosen, else the project's for its
    /// harness; "" the agent's own.
    var model: String { start.model.isEmpty ? defaultModel : start.model }

    /// The effort the agent starts with, as `model`.
    var effort: String { start.effort.isEmpty ? defaultEffort : start.effort }

    /// What “Default” in the Agent menu means: the project's model and
    /// effort for its own harness, else "" (the agent's own). Create sends
    /// nothing for it (`start.model`/`start.effort` stay "").
    var defaultModel: String { projectHarness ? config?.model ?? "" : "" }
    var defaultEffort: String { projectHarness ? config?.effort ?? "" : "" }

    /// Another harness: its agent's own model and effort until chosen;
    /// the stop stays.
    func choose(harness h: String) {
        start = StartChoice(harness: h == config?.harness ? "" : h, stop: start.stop)
    }

    /// “Opus 5.5 · high”: the model and effort the status line shows, by
    /// the names the harness gives them; nil when both are the agent's own.
    func agentWords(_ options: SessionOptions?) -> String? {
        let parts = [model.isEmpty ? "" : StartPickers.label(options, OptionKind.model, model),
                     effort.isEmpty ? "" : StartPickers.label(options, OptionKind.effort, effort)].filter { !$0.isEmpty }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    // MARK: What the place says

    /// The git repos' branches merged by name, newest first: the place
    /// menu's list. A branch checked out anywhere says where.
    var branchList: [Branch] {
        var seen: Set<String> = []
        var out: [Branch] = []
        for b in branches.flatMap(\.branches).sorted(by: { $0.committedAt > $1.committedAt }) where seen.insert(b.name).inserted {
            out.append(b)
        }
        return out
    }

    /// The default branch of the first git repo: “new branch from main”.
    var defaultBase: String { branches.first { !$0.defaultBranch.isEmpty }?.defaultBranch ?? "main" }

    /// The chosen existing branch, where it is checked out: in another
    /// workspace (“open in … → go there”) or in the project folder (“→
    /// direct”).
    var checkedOut: BranchHolder? {
        guard place == .branch, !branch.isEmpty else { return nil }
        return branchList.first { $0.name == branch }?.checkedOut
    }

    /// The branch a new workspace gets once the prompt names it, as the
    /// dry run says (nil before the first letter: the menu then shows
    /// “sulky/…”).
    var newBranchName: String? {
        guard !composer.promptText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return preview?.repos.first { $0.isWorktree && !$0.branch.isEmpty }?.branch
    }

    /// The short name the person chose for a new branch, nil while the
    /// prompt names it (and for any other place: no branch is made).
    var customName: String? { place == .new ? BranchName.chosen(branchField) : nil }

    /// The Branch field's state: the prompt's name (dim), the person's own,
    /// taken by an active workspace, or an existing branch continued.
    var branchState: BranchName.State {
        let name = customName
        let continuing = name.map { n in
            (preview?.repos ?? []).contains { $0.isWorktree && $0.reused && $0.branch == BranchName.prefix + n }
        } ?? false
        return BranchName.state(field: name ?? "", derived: newBranchName.map(BranchName.short), taken: nameTaken, continuing: continuing)
    }

    /// The name chosen is held by an active workspace: nothing is created
    /// until it changes.
    var nameIsTaken: Bool {
        if case .taken = branchState { return true }
        return false
    }

    /// Use the next free name the daemon offered.
    func useSuggestedName() {
        guard let s = nameTaken?.suggestion, !s.isEmpty else { return }
        branchField = s
    }

    /// The chip's words: “new branch from main”, “fix/login-redirect”,
    /// “existing branch”, “direct”.
    var placeTitle: String {
        switch place {
        case .new: String(localized: "new branch from \(base.isEmpty ? defaultBase : base)", comment: "Place chip: a new branch from a base")
        case .branch: branch.isEmpty ? String(localized: "existing branch", comment: "Place chip: no branch picked yet") : branch
        case .direct: String(localized: "direct", comment: "Place chip: the project folder itself")
        }
    }

    /// The line beside the chips.
    var placeNote: String? {
        switch place {
        case .new:
            return nil
        case .branch:
            if let h = checkedOut {
                return h.main ? String(localized: "checked out in the project folder → direct", comment: "Place chip: the branch is the project folder's own")
                    : String(localized: "open in \(holderTitle(h))", comment: "Place chip: the branch is checked out in another workspace")
            }
            return branch.isEmpty ? String(localized: "pick a branch · ⌥⌘P", comment: "Place chip: no branch picked yet") : nil
        case .direct:
            if noGit { return String(localized: "no git: works in the folder", comment: "Place chip: a project without git") }
            if noCommits { return String(localized: "no commits yet: works in the folder", comment: "Place chip: a git repo without a commit") }
            let others = sharing
            if !others.isEmpty {
                return String(localized: "shares the folder with \(others.formatted(.list(type: .and)))", comment: "Place chip: other workspaces work in the project folder")
            }
            return String(localized: "works in the project folder, no setup, its own ports", comment: "Place chip: direct")
        }
    }

    /// Titles of the workspaces that work in the project folder now with
    /// a running agent (they would share it).
    var sharing: [String] {
        (app?.status?.rows ?? []).filter {
            $0.project.id == project && ($0.workspace.kind == "direct" || $0.workspace.kind == "main") && $0.session?.isActive == true
        }.map(\.workspace.displayTitle)
    }

    func holderTitle(_ h: BranchHolder) -> String {
        if !h.title.isEmpty { return h.title }
        return h.workspace.split(separator: "/").last.map(String.init) ?? h.workspace
    }

    /// Choosing a branch checked out elsewhere offers to go there instead
    /// of making a second worktree; one in the project folder makes the
    /// workspace direct.
    var goesThere: Bool { checkedOut.map { !$0.main && !$0.workspace.isEmpty } ?? false }

    /// What the dry run says will happen, in words: “a worktree each in
    /// web and api on sulky/round-shipping from main · ports 10070–10079
    /// · .env copied · then setup (npm ci)”.
    var plan: String {
        guard let w = preview else { return "" }
        var parts: [String] = []
        let worktrees = w.repos.filter(\.isWorktree)
        if w.kind == "direct" || worktrees.isEmpty {
            parts.append(noGit ? String(localized: "works in the project folder, no git", comment: "New workspace: what happens, a folder without git")
                               : String(localized: "works in the project folder", comment: "New workspace: what happens, direct"))
        } else {
            let names = worktrees.map(NewWorkspacePreview.repoName).formatted(.list(type: .and))
            let branchName = worktrees.first?.branch ?? ""
            let from = worktrees.first.map { $0.base }.flatMap { $0.isEmpty || place == .branch ? nil : $0 }
            let lead = worktrees.count == 1 ? String(localized: "a worktree in \(names) on \(branchName)", comment: "New workspace: what happens; a repo and the branch")
                                            : String(localized: "a worktree each in \(names) on \(branchName)", comment: "New workspace: what happens; repos and the branch")
            parts.append(from.map { lead + " " + String(localized: "from \($0)", comment: "New Workspace: the base branch") } ?? lead)
            let plain = w.repos.filter { !$0.isWorktree }.map(NewWorkspacePreview.repoName)
            if !plain.isEmpty {
                parts.append(String(localized: "\(plain.formatted(.list(type: .and))) referenced", comment: "New workspace: repos without a worktree"))
            }
        }
        if let block = NewWorkspacePreview.portBlock(w, ports) {
            parts.append(String(localized: "ports \(String(block.lowerBound))–\(String(block.upperBound))", comment: "New workspace: the port block"))
        }
        if w.kind != "direct", let c = config {
            if !c.copyFiles.isEmpty {
                parts.append(String(localized: "\(c.copyFiles.joined(separator: ", ")) copied", comment: "New workspace: copy_files"))
            }
            if !c.setup.isEmpty {
                parts.append(String(localized: "then setup (\(firstLine(c.setup)))", comment: "New workspace: the setup script's first line"))
            }
        }
        return parts.joined(separator: " · ")
    }

    private func firstLine(_ s: String) -> String {
        String(s.split(separator: "\n", omittingEmptySubsequences: true).first ?? "")
    }

    // MARK: The daemon

    /// The create call as chosen now.
    func params(prompt: String, attachments: [Attachment] = [], dryRun: Bool = false) -> WorkspaceCreateParams {
        var p = WorkspaceCreateParams(project: project, prompt: prompt, harness: start.harness, model: start.model, effort: start.effort,
                                      stop: start.stop, attachments: attachments, dryRun: dryRun)
        p.place = chosenPlace?.rawValue ?? ""
        // The default follows the repo, not the project's Branching: say it.
        if chosenPlace == nil, noCommits { p.place = Place.direct.rawValue }
        if place == .new { p.base = base }
        if place == .branch {
            p.place = Place.branch.rawValue
            p.branch = branch
        }
        // The person's own name goes along; else the prompt names the branch.
        // A dry run needs a name or a prompt: the prompt's words, else a
        // placeholder (the branch then reads sulky/…).
        if place == .new, let own = BranchName.chosen(branchField) {
            p.name = own
        } else if dryRun, prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            p.name = NewWorkspacePreview.placeholder
        }
        return p
    }

    /// The project's keys, its branches and the port block; once per
    /// project.
    func load() async {
        guard let app else { return }
        let p = project
        await app.loadStartDefaults(project: p)
        if ports == nil { ports = try? await app.client.call(SulkyMethods.configDaemon) }
        await reloadBranches()
        await refreshPreview(prompt: composer.promptText)
    }

    /// `project.branches` again.
    func reloadBranches() async {
        guard let app else { return }
        let p = project
        if let b = try? await app.client.call(SulkyMethods.projectBranches, ProjectBranchesParams(project: p)), p == project {
            branches = b.repos
        }
    }

    /// The dry run for what is chosen and typed now. While the repo has no
    /// commit the branches are read again first, so the first commit
    /// (made in a terminal) takes the composer back to the project's
    /// Branching without a reload.
    func refreshPreview(prompt: String) async {
        guard let app else { return }
        let p = project
        if noCommits { await reloadBranches() }
        do {
            let w = try await app.client.call(SulkyMethods.workspaceCreate, params(prompt: prompt, dryRun: true))
            guard p == project else { return }
            preview = w
            refusal = nil
            nameTaken = nil
        } catch {
            guard p == project else { return }
            if case .rpc(let rpc) = SulkyError(error), let m = rpc.errorMessage, m.id == "workspace_name_taken" {
                // Not a refusal in red: the Branch field says it.
                nameTaken = BranchName.Taken(name: m.args["name"] ?? "", suggestion: m.args["suggestion"] ?? "")
                refusal = nil
                return
            }
            nameTaken = nil
            // The daemon's text in the app's language, else its English one.
            let e = SulkyError(error)
            refusal = e.rpcText ?? e.description
        }
    }

    /// ↩: creates the workspace with the prompt (the daemon names it and
    /// starts the agent once it is ready); on a branch open elsewhere it
    /// goes there instead.
    func create(prompt: String, attachments: [Attachment]) async -> Bool {
        guard let app, !busy, !nameIsTaken else { return false }
        if goesThere {
            goThere()
            return false
        }
        if place == .branch, branch.isEmpty {
            placeOpen = true
            return false
        }
        // A branch checked out in the project folder works there directly.
        var p = params(prompt: prompt, attachments: attachments)
        if place == .branch, checkedOut?.main == true {
            p.place = Place.direct.rawValue
            p.branch = ""
        }
        busy = true
        defer { busy = false }
        guard let ws = await app.perform(SulkyMethods.workspaceCreate, p) else { return false }
        app.show(ok: true, ws.startPending || ws.state == WorkspaceState.settingUp
                 ? String(localized: "created \(ws.name) – the agent starts when setup is ready", comment: "Result line: a new workspace whose setup runs")
                 : String(localized: "created \(ws.name) – the agent starts", comment: "Result line: a new workspace"))
        app.finishCreating()
        app.view = .inbox
        app.selection = .entry(ws.ref)
        return true
    }

    /// Go There: the workspace that has the branch, with what was typed
    /// here moved into its composer (not sent); an empty field goes too.
    func goThere() {
        guard let app, goesThere, let h = checkedOut else { return }
        let target = app.composer(for: h.workspace)
        target.take(composer)
        app.finishCreating()
        app.view = .inbox
        app.selection = .entry(h.workspace)
        Task {
            try? await Task.sleep(for: .milliseconds(80))
            target.focus()
        }
    }
}
