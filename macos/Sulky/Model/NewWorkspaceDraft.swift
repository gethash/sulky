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
    /// The projects the workspace goes to: just `project`, or several ticked
    /// in the project chip (a whole group too). `project` is always one of
    /// them: the composer reads its main workspace.
    private(set) var target: ManyTarget
    /// From a Board column's “+”: the project cannot change.
    let fixed: Bool
    /// The dry run of `workspace.create_many` for the projects ticked.
    private(set) var manyPreview: WorkspaceCreateManyResult?
    /// The list ↩ opens before several projects start.
    var confirming: StartManyModel?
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
    /// The project chip's pop-over of checkmarks.
    var projectsOpen = false
    /// The Agent chip's menu: harness, model, effort.
    var agentOpen = false
    /// The field: the composer's own model, its references read in the
    /// project's main workspace (the project folder).
    private(set) var composer: ComposerModel
    @ObservationIgnored weak var app: AppModel?

    init(project: String, fixed: Bool, app: AppModel?) {
        self.project = project
        target = ManyTarget([project])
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
        composer.createsEmpty = { [weak self] in self.map { !$0.isMany } ?? false }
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
         branch: String = "", app: AppModel? = nil, also: [String] = [], manyPreview: WorkspaceCreateManyResult? = nil) {
        self.manyPreview = manyPreview
        self.project = project
        target = ManyTarget([project] + also)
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
        hook()
    }

    @ObservationIgnored private var stagedConfig: ProjectConfig?

    var config: ProjectConfig? { app?.projectConfigs[project] ?? stagedConfig }

    /// Where it goes: chosen, else the project's branching.
    var place: Place { isMany ? .new : chosenPlace ?? Place.of(config, noCommits: noCommits) }

    /// Without git only direct is possible.
    var noGit: Bool { config?.noGit == true }

    /// A git repo of the project has no commit yet: no worktree can start
    /// from it, so New and Existing branch wait for the first commit and
    /// the composer starts at Direct. The project's Branching is not
    /// touched; `branches` is re-read while this holds, so the composer
    /// follows it again once a commit exists.
    var noCommits: Bool { !noGit && branches.contains { $0.noCommits } }

    /// Chooses one project (the others fall away).
    func setProject(_ id: String) {
        guard !fixed else { return }
        target = ManyTarget([id])
        manyPreview = nil
        switchPrimary(id)
    }

    // MARK: Several projects

    var isMany: Bool { target.isMany }

    /// The sidebar's sections, as the project chip lists them.
    var layout: SidebarLayout { app.map { SidebarLayout(projects: $0.projects) } ?? SidebarLayout() }

    /// The projects in the sidebar's order.
    var targetIDs: [String] { target.ordered(in: layout) }

    /// Ticks or unticks a project in the chip's pop-over.
    func toggleProject(_ id: String) {
        guard !fixed else { return }
        target.toggle(id)
        keepPrimary()
    }

    /// “Whole group: sites”.
    func toggleGroup(_ members: [String]) {
        guard !fixed else { return }
        target.toggleGroup(members)
        keepPrimary()
    }

    /// The project the composer reads stays one of the ticked ones. A
    /// choice already made (agent, name, base) is for all of them and
    /// stays; going back to one project starts that project clean.
    private func keepPrimary() {
        manyPreview = nil
        if !target.isMany {
            if let only = targetIDs.first, only != project { switchPrimary(only) }
            return
        }
        if !target.contains(project), let first = targetIDs.first {
            let (kept, name, base) = (start, branchField, self.base)
            switchPrimary(first)
            (start, branchField, self.base) = (kept, name, base)
        }
        chosenPlace = nil
        branch = ""
        preview = nil
        refusal = nil
        nameTaken = nil
    }

    /// The chip's words: the project, “shop, blog”, “3 projects”, “sites (3)”.
    var chipTitle: String {
        switch target.chip(in: layout) {
        case .project(let id): projectTitle(id)
        case .some(let ids): ids.map(projectTitle).joined(separator: ", ")
        case .count(let n): String(localized: "\(n) projects", comment: "New workspace: the project chip, three or more projects ticked")
        case .group(let name, let n): String(localized: "\(name) (\(n))", comment: "New workspace: the project chip, a whole sidebar group; its name and size")
        }
    }

    func projectTitle(_ id: String) -> String {
        app?.projects.first { $0.id == id }.map { $0.name.isEmpty ? $0.id : $0.name } ?? id
    }

    /// The agent chip's words with several projects and none chosen.
    var eachAgent: Bool { isMany && start.harness.isEmpty }

    private func switchPrimary(_ id: String) {
        guard id != project else { return }
        project = id
        // The words go along; references named files of the other project.
        let words = composer.plainText
        // Only the words go along: the files it uploaded are not wanted any more.
        composer.discard()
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
        // Several projects: the harness is named, as each project has its own.
        start = StartChoice(harness: h == config?.harness && !isMany ? "" : h, stop: start.stop)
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

    /// Nothing typed and nothing attached: ↩ creates the workspace at once
    /// with a word for a name and no agent (board 501). Several projects
    /// always need a prompt.
    var nothingTyped: Bool {
        !isMany && composer.promptText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && composer.promptAttachments.isEmpty
    }

    /// The new branch is a word until the first prompt renames it: nothing
    /// typed and no name of the person's own.
    var branchFromWord: Bool { place == .new && nothingTyped && BranchName.chosen(branchField) == nil }

    /// The branch a new workspace gets, as the dry run says: the prompt's
    /// words, or with nothing typed the free word. Several projects wait
    /// for the first letter (the menu then shows “sulky/…”).
    var newBranchName: String? {
        if isMany {
            guard !composer.promptText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
            return manyPreview.flatMap { $0.name.isEmpty ? nil : BranchName.prefix + $0.name }
        }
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
        case .new where isMany: String(localized: "new branch from each default branch", comment: "Place chip: several projects, each branches from its own default")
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
        if isMany { return manyPlan }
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
            var head = from.map { lead + " " + String(localized: "from \($0)", comment: "New Workspace: the base branch") } ?? lead
            // The word is only for now: the first prompt names the branch.
            if branchFromWord {
                head += ", " + String(localized: "renamed from your first prompt", comment: "New workspace: nothing is typed, the branch is a word until the first prompt names it")
            }
            parts.append(head)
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

    /// What the dry run says for several projects: “blog, website, docs
    /// (group sites) · sulky/round-shipping in each · ready in all 3 · ↩ lists
    /// them before anything starts”.
    var manyPlan: String {
        let ids = targetIDs
        var who = ids.map(projectTitle).joined(separator: ", ")
        if let g = target.group(in: layout) { who += " " + String(localized: "(group \(g))", comment: "New workspace in several projects: the sidebar group the projects make") }
        var parts = [who]
        guard let r = manyPreview, !r.items.isEmpty else { return who }
        let name = prompted ? BranchName.prefix + r.name : BranchName.prefix + "…"
        parts.append(String(localized: "\(name) in each", comment: "New workspace in several projects: the shared branch name"))
        let ready = r.items.filter { StartMany.state(of: $0).ready }.count
        parts.append(ready == r.items.count ? String(localized: "ready in all \(ready)", comment: "New workspace in several projects: the dry run found every project ready")
                                            : String(localized: "ready in \(ready) of \(r.items.count)", comment: "New workspace in several projects: the dry run found some projects ready"))
        parts.append(String(localized: "↩ lists them before anything starts", comment: "New workspace in several projects: what ↩ does"))
        return parts.joined(separator: " · ")
    }

    /// The prompt has words, so the dry run's name is its own and not the
    /// placeholder.
    private var prompted: Bool {
        BranchName.chosen(branchField) != nil || !composer.promptText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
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
        // The person's own name goes along; else the prompt names the branch,
        // and with nothing typed the daemon takes a free word (a dry run
        // names it too, so the branch shows as sulky/linden).
        if place == .new, let own = BranchName.chosen(branchField) {
            p.name = own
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
        if isMany { return await refreshManyPreview(prompt: prompt) }
        let p = project
        if noCommits { await reloadBranches() }
        do {
            let w = try await app.client.call(SulkyMethods.workspaceCreate, params(prompt: prompt, dryRun: true))
            guard p == project else { return }
            preview = w
            refusal = nil
            nameTaken = nil
        } catch is CancellationError {
            // A newer word replaced this dry run: its answer is the one to
            // show, not a refusal in red.
            return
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

    /// The create call for several projects as chosen now. Nothing is sent
    /// for what is not chosen: each project's own agent, model and mode
    /// apply. The place is always a new branch from each default branch
    /// (or the base typed in the place menu).
    func manyParams(prompt: String, projects: [String], name: String? = nil, dryRun: Bool) -> WorkspaceCreateManyParams {
        var p = WorkspaceCreateManyParams(projects: projects, prompt: prompt, base: base, harness: start.harness, model: start.model,
                                          effort: start.effort, stop: start.stop, dryRun: dryRun)
        // A dry run needs a name or a prompt: a placeholder while there is neither.
        if let own = name ?? BranchName.chosen(branchField) {
            p.name = own
        } else if prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            p.name = NewWorkspacePreview.placeholder
        }
        return p
    }

    /// The dry run for the ticked projects: ready, name taken, no commits.
    func refreshManyPreview(prompt: String) async {
        guard let app else { return }
        let ids = targetIDs
        do {
            let r = try await app.client.call(SulkyMethods.workspaceCreateMany, manyParams(prompt: prompt, projects: ids, dryRun: true))
            guard ids == targetIDs else { return }
            manyPreview = r
            refusal = nil
        } catch is CancellationError {
            return
        } catch {
            guard ids == targetIDs else { return }
            manyPreview = nil
            let e = SulkyError(error)
            refusal = e.isDaemonOlder ? String(localized: "The daemon is older than the app – restart it") : e.rpcText ?? e.description
        }
    }

    /// ↩ with several projects: the list first, never a start.
    private func listProjects(prompt: String, attachments: [Attachment]) -> Bool {
        guard let app, !busy else { return false }
        guard attachments.isEmpty, composer.uploads.isEmpty else {
            app.showHint(String(localized: "Attachments go to one project at a time – untick the others, or take them out", comment: "New workspace in several projects: the prompt has an attachment"))
            return false
        }
        confirming = StartManyModel(app: app, draft: self, prompt: prompt)
        return false
    }

    /// ↩: creates the workspace with the prompt (the daemon names it and
    /// starts the agent once it is ready); on a branch open elsewhere it
    /// goes there instead.
    func create(prompt: String, attachments: [Attachment]) async -> Bool {
        guard let app, !busy, !nameIsTaken else { return false }
        if isMany { return listProjects(prompt: prompt, attachments: attachments) }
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
        // Files that upload need the workspace first (a daemon on another machine).
        if !NewWorkspaceStart(pendingUploads: composer.uploads.pendingCount).createsWithPrompt {
            return await createThenUpload(prompt: prompt, params: p)
        }
        // ↩ with nothing typed: the workspace opens, no agent runs yet.
        let empty = prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && attachments.isEmpty
        busy = true
        defer { busy = false }
        guard let ws = await app.perform(SulkyMethods.workspaceCreate, p) else { return false }
        let settingUp = ws.startPending || ws.state == WorkspaceState.settingUp
        if empty {
            app.show(ok: true, settingUp
                     ? String(localized: "created \(ws.name) – setup runs; your first message starts the agent", comment: "Result line: a new workspace made with nothing typed, whose setup runs")
                     : String(localized: "created \(ws.name) – your first message starts the agent", comment: "Result line: a new workspace made with nothing typed"))
        } else {
            app.show(ok: true, settingUp
                     ? String(localized: "created \(ws.name) – the agent starts when setup is ready", comment: "Result line: a new workspace whose setup runs")
                     : String(localized: "created \(ws.name) – the agent starts", comment: "Result line: a new workspace"))
        }
        app.finishCreating()
        app.view = .inbox
        app.selection = .entry(ws.ref)
        return true
    }

    /// The daemon calls of `createThenUpload`; a test gives its own.
    struct CreateCalls {
        var create: (WorkspaceCreateParams) async -> Workspace?
        var start: (SessionStartParams) async -> Session?
    }

    @ObservationIgnored var calls: CreateCalls?

    /// ↩ with files that wait for the workspace (`NewWorkspaceStart`): the
    /// workspace is created without the prompt, named as the dry run named
    /// it for the prompt; the chips upload into it; then the session starts
    /// with the prompt, the uploaded paths and the folder notes. An upload
    /// that fails leaves the workspace (nothing is archived): it opens with
    /// the prompt and the chips in its own composer, where ↩ goes on.
    private func createThenUpload(prompt: String, params p: WorkspaceCreateParams) async -> Bool {
        guard let app else { return false }
        busy = true
        defer { busy = false }
        let create: (WorkspaceCreateParams) async -> Workspace? = calls?.create ?? { await app.perform(SulkyMethods.workspaceCreate, $0) }
        var dryName: String?
        if p.name.isEmpty {
            // Only the daemon knows the name the prompt gives; the dry run starts nothing.
            var dry = p
            (dry.dryRun, dry.attachments) = (true, [])
            if let c = calls?.create {
                dryName = await c(dry)?.name
            } else {
                dryName = try? await app.client.call(SulkyMethods.workspaceCreate, dry).name
            }
        }
        // What the daemon's own start would carry goes with session.start instead.
        var q = p
        (q.prompt, q.attachments, q.harness, q.model, q.effort, q.stop) = ("", [], "", "", "", "")
        q.name = NewWorkspaceStart.name(chosen: p.name, dryRun: dryName, newBranch: place == .new && p.place != Place.direct.rawValue)
        guard let ws = await create(q) else { return false }

        let uploads = composer.uploads
        uploads.workspace = { ws.ref }
        await uploads.startPending()
        var session: Session?
        if NewWorkspaceStart.starts(after: uploads.items.map(\.phase)) {
            let sp = SessionStartParams(workspace: ws.ref, harness: start.harness, model: start.model, effort: start.effort, stop: start.stop,
                                        prompt: UploadPlan.text(prompt, notes: uploads.notes), attachments: composer.promptAttachments, afterSetup: true)
            session = await (calls?.start ?? { await app.perform(SulkyMethods.sessionStart, $0) })(sp)
        }
        if let session {
            app.show(ok: true, session.id.isEmpty ? String(localized: "created \(ws.name) – the agent starts when setup is ready", comment: "Result line: a new workspace whose setup runs")
                                                  : String(localized: "created \(ws.name) – the agent starts", comment: "Result line: a new workspace"))
        } else {
            // Nothing is lost: the workspace opens with what was typed and the chips.
            let target = app.composer(for: ws.ref)
            target.take(composer)
            target.uploads.take(uploads)
            target.start = start == StartChoice() ? nil : start
            if target.uploads.items.contains(where: { $0.phase == .failed || $0.phase == .refused }) {
                app.show(warning: String(localized: "created \(ws.name) – an upload did not go through: Retry it in the composer, then send", comment: "Result line: a new workspace was made, a file did not upload; the prompt waits in its composer"))
            }
            Task {
                try? await Task.sleep(for: .milliseconds(80))
                target.focus()
            }
        }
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
        composer.discard()
        app.finishCreating()
        app.view = .inbox
        app.selection = .entry(h.workspace)
        Task {
            try? await Task.sleep(for: .milliseconds(80))
            target.focus()
        }
    }
}
