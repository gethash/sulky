import SulkyKit
import SwiftUI
@testable import Sulky

/// Start several at once (issue #21): the Start All N… sheet (board 315) and
/// a new workspace in several projects (board 521).
extension Fixtures {
    // MARK: 315

    static let startAllRows = [
        ProposalEntry(id: "p1", name: "tax-tests", harness: "opencode", model: "sonnet", stop: "plan", billedPerKey: true),
        ProposalEntry(id: "p2", name: "invoice-round", harness: "codex", model: "gpt-5.5"),
        ProposalEntry(id: "p3", name: "tax-docs", harness: "claude", model: "haiku"),
    ]

    static let startAllRefused = [
        startAllRows[0], startAllRows[1],
        ProposalEntry(id: "p3", name: "tax-docs", harness: "claude", model: "haiku", refusal: .harnessMissing("claude")),
        ProposalEntry(id: "p5", name: "invoice-fix", harness: "codex", model: "gpt-5.5", stop: "auto", refusal: .asksFirst),
    ]

    static let startAllArchived = startAllRows.map { e -> ProposalEntry in
        var r = e
        r.refusal = .plannerArchived
        return r
    }

    // MARK: 521

    /// The projects as the boards draw them: shop alone, a group sites
    /// (blog, website, docs) and a group Work (infra, api).
    static let manyStatus: StatusResult = {
        var s = status
        s.projects = [ProjectSummary(id: "shop", name: "shop"),
                      ProjectSummary(id: "blog", name: "blog", group: "sites"), ProjectSummary(id: "website", name: "website", group: "sites"),
                      ProjectSummary(id: "docs", name: "docs", group: "sites"),
                      ProjectSummary(id: "infra", name: "infra", group: "Work"), ProjectSummary(id: "api", name: "api", group: "Work")]
        return s
    }()

    static func manyConfig(_ id: String, harness: String, model: String, stop: String = "") -> ProjectConfig {
        var c = shopConfig
        c.id = id
        c.name = id
        c.harness = harness
        c.model = model
        c.effort = ""
        c.defaultStop = stop
        c.approvals = ""
        c.guarded = false
        return c
    }

    static func manyItem(_ project: String, base: String = "main", error: String = "", msg: Message? = nil, done: Bool = false) -> WorkspaceCreateManyItem {
        let w = Workspace(projectId: project, name: "round-shipping", kind: "worktree",
                          repos: [WorkspaceRepo(repoId: "\(project)/web", branch: "sulky/round-shipping", base: base, isWorktree: true)])
        return WorkspaceCreateManyItem(project: project, workspace: error.isEmpty || done ? w : nil, done: done, error: error, errorMessage: msg)
    }

    static let manyPreviewReady = WorkspaceCreateManyResult(name: "round-shipping",
                                                            items: [manyItem("blog"), manyItem("website"), manyItem("docs", base: "develop")])
}

extension Scenes {
    @MainActor static func manyApp() -> AppModel {
        let m = AppModel.staged(status: Fixtures.manyStatus, inbox: Fixtures.needs, harnesses: Fixtures.harnesses + [Fixtures.codex])
        m.projectConfigs["shop"] = Fixtures.shopConfig
        m.projectConfigs["blog"] = Fixtures.manyConfig("blog", harness: "codex", model: "gpt-5.5")
        m.projectConfigs["website"] = Fixtures.manyConfig("website", harness: "opencode", model: "sonnet", stop: "plan")
        m.projectConfigs["docs"] = Fixtures.manyConfig("docs", harness: "claude", model: "opus")
        m.harnessOptions["claude"] = Fixtures.claudeOptions
        m.harnessOptions["opencode"] = Fixtures.openCodeOptions
        return m
    }

    @MainActor static func manyDraft(_ m: AppModel, also: [String] = ["blog", "website", "docs"], project: String = "blog", words: String = "Round shipping per order too, the same way as tax.",
                                     preview: WorkspaceCreateManyResult? = Fixtures.manyPreviewReady) -> NewWorkspaceDraft {
        let d = NewWorkspaceDraft(staged: project, config: m.projectConfigs[project], preview: nil, branches: Fixtures.shopBranches,
                                  ports: DaemonConfig(portRange: [10070, 10999], portBlock: 10), app: m, also: also, manyPreview: preview)
        if !words.isEmpty { d.composer.stage(text: words) }
        return d
    }

    @MainActor static func manySheet(_ states: [String: ManyState], unticked: Set<String> = [], phase: StartManyModel.Phase = .choose,
                                     items: [WorkspaceCreateManyItem] = [], projects: [String] = ["blog", "website", "docs"],
                                     group: String? = "sites") -> some View {
        let m = manyApp()
        let model = StartManyModel(app: m, prompt: "Round shipping per order too, the same way as tax.", projects: projects, group: group,
                                   name: "round-shipping", field: "round-shipping", states: states, unticked: unticked, phase: phase, items: items)
        return StartManySheet(a: model).environment(m)
    }

    static let startManyScenes: [GalleryScene] = [
        GalleryScene(id: "315-start-all", source: .board, title: "Start 3 Workspaces?", width: 600) {
            let m = proposalsApp()
            return AnyView(StartAllSheet(staged: Fixtures.startAllRows, planner: "shop/plan-checkout", app: m).environment(m))
        },
        GalleryScene(id: "315-start-all-refused", source: .board, title: "Some cannot start: they stay unticked and say why", width: 600) {
            let m = proposalsApp()
            return AnyView(StartAllSheet(staged: Fixtures.startAllRefused, planner: "shop/plan-checkout", app: m).environment(m))
        },
        GalleryScene(id: "315-start-all-archived", source: .board, title: "The planner was archived: all stay decline-only", width: 600) {
            let m = proposalsApp()
            return AnyView(StartAllSheet(staged: Fixtures.startAllArchived, planner: "shop/plan-checkout", app: m).environment(m))
        },
        GalleryScene(id: "315-start-all-result", source: .board, title: "After Start: a dot per row, Done closes", width: 600) {
            let m = proposalsApp()
            let items = [WorkspaceAcceptProposalsItem(proposal: "p1", workspace: "shop/tax-tests", done: true),
                         WorkspaceAcceptProposalsItem(proposal: "p2", done: false,
                                                      error: "shop began to ask before edits and commands after the agent proposed (approvals = “ask”) – it stays on its card"),
                         WorkspaceAcceptProposalsItem(proposal: "p3", workspace: "shop/tax-docs", done: true)]
            return AnyView(StartAllSheet(staged: Fixtures.startAllRows, planner: "shop/plan-checkout", phase: .result, items: items, app: m).environment(m))
        },
        GalleryScene(id: "521-new-many", source: .board, title: "New workspace in 3 projects: the sites group", width: 1328, height: 740, window: true) {
            let m = manyApp()
            m.creating = manyDraft(m)
            return mainWindow(m)
        },
        GalleryScene(id: "521-new-many-pickers", source: .board, title: "The project chip’s pop-over, the fixed place", width: 1120) {
            let m = manyApp()
            let group = manyDraft(m)
            let picks = manyDraft(m, also: ["shop", "blog"], project: "shop")
            return AnyView(HStack(alignment: .top, spacing: Space.s4) {
                VStack(alignment: .leading, spacing: Space.s1) {
                    Caption("The whole group: the head's item ticks all three")
                    popover { ProjectPicker(draft: group) }
                }
                VStack(alignment: .leading, spacing: Space.s1) {
                    Caption("One by one, across groups: the chip reads “shop, blog”")
                    popover { ProjectPicker(draft: picks) }
                }
                VStack(alignment: .leading, spacing: Space.s1) {
                    Caption("The place is fixed; only the shared Branch name stays")
                    popover { PlaceMenu(staged: group, list: false) }
                }
            }
            .padding(Space.s4)
            .environment(m))
        },
        GalleryScene(id: "521-new-many-list", source: .board, title: "↩ opens the list first: every project with its dry run", width: 600) {
            AnyView(manySheet(["blog": .ready(base: "main"), "website": .ready(base: "main"), "docs": .ready(base: "develop")]))
        },
        GalleryScene(id: "521-new-many-conflicts", source: .board, title: "Conflicts the dry run found: nothing is renamed", width: 600) {
            AnyView(manySheet(["blog": .taken(suggestion: "round-shipping-2"), "website": .ready(base: "main"), "docs": .noCommits]))
        },
        GalleryScene(id: "521-new-many-result", source: .board, title: "After Start: a dot per project, a taken name is not renamed", width: 600) {
            let taken = Fixtures.manyItem("blog", error: "name taken", msg: Message(id: StartMany.nameTaken, args: ["name": "round-shipping", "suggestion": "round-shipping-2"]))
            return AnyView(manySheet(["blog": .ready(base: "main"), "website": .ready(base: "main"), "docs": .ready(base: "develop")], phase: .result,
                              items: [taken, Fixtures.manyItem("website", done: true), Fixtures.manyItem("docs", base: "develop", done: true)]))
        },
    ]
}
