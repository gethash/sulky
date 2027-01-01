import SulkyKit
import SwiftUI
@testable import Sulky

/// A scene of the app gallery: a component as its preview in the design
/// system shows it, or a view as a board shows it. The id is the
/// component's name or the board's id, so make app-gallery puts them side
/// by side.
struct GalleryScene {
    enum Source { case component, board }

    let id: String
    let source: Source
    let title: String
    let width: CGFloat
    var height: CGFloat? = nil
    var ground: Color = Palette.window
    /// Drawn as a whole window with its toolbar (needs a height).
    var window = false
    let view: () -> AnyView
}

/// A caption as the previews set it (`mx-cap`).
struct Caption: View {
    let text: String
    init(_ text: String) { self.text = text }

    var body: some View {
        Text(verbatim: text).font(.style(.meta)).foregroundStyle(Palette.dim).padding(.bottom, Space.s2)
    }
}

/// The sidebar's list on its ground (`mx-list`).
struct SidebarList<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 1) { content() }
            .padding(6)
            .background(Palette.sidebar, in: RoundedRectangle(cornerRadius: 12))
    }
}

enum Scenes {
    static let all: [GalleryScene] = components + views + agentWorkspaceScenes + filesSidebarScenes + searchLensScenes + subagentStripScenes + subagentTimelineScenes + archivedScenes + chatViewScenes + outlineScenes + usageFootScenes + bottomScenes + commandRunScenes + startManyScenes + plannerGroupScenes
        + menuBarUsageScenes
        + usageWindowScenes
        + planReaderScenes
        + questionScenes
        + editorScenes
        + remoteRuntimeScenes
        + fetchScenes
        + remoteKeysScenes
        + cloneScenes
        + remoteFilesScenes
        + hostSetupScenes

    /// More chips than a narrow column holds (Branch, PR, Run, Subagents),
    /// for the header's clipping.
    @MainActor static var wideChips: some View {
        HStack(spacing: 6) {
            HeaderChip(action: {}) { TextRuns().adding("sulky/round-tax-per-order", Palette.ink).adding(" ↑3 · +36 −7", Palette.dim).text }
            HeaderChip(action: {}) { TextRuns().adding("PR #57", Palette.ink).adding(" draft", Palette.dim).text }
            HeaderChip(live: true, action: {}) {
                HStack(spacing: 5) {
                    Dot(color: Palette.ok, size: Layout.smallDot)
                    TextRuns().adding("run", Palette.ink).adding(" :10040", Palette.dim).text
                }
            }
            HeaderChip(live: true, action: {}) { TextRuns().adding("Subagents", Palette.ink).adding(" 2 · 1 running", Palette.dim).text }
        }
    }

    /// A staged window model whose shown session is checkout-v2 in shop
    /// (Claude Code, Opus 5.5, the stop Edits), for the composer's scenes.
    /// `ring`: right after ⇧⇥, the mode ring shows.
    @MainActor static func composerApp(state: String = SessionState.awaitingInput, queued: [QueuedPrompt] = [], ring: Bool = false,
                                       contextUsed: Int = 34_000, compactedAt: Int = 0,
                                       _ setup: (ComposerModel) -> Void) -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        var s = Fixtures.session("s1", state: state, since: Fixtures.ago(60), harness: "claude", model: "Opus 5.5", used: contextUsed, size: 200_000)
        s.compactedAt = compactedAt
        s.promptsQueued = queued
        s.stop = StopID.edits
        let row = Fixtures.row(Fixtures.shop, "checkout-v2", s, repos: [Fixtures.webRepo])
        m.session.stage(row: row, entries: [], options: Fixtures.claudeStops, ring: ring, commands: [AgentCommand(name: "compact", description: "Free up context")])
        setup(m.composer(for: row.ref))
        return m
    }

    /// checkout-v2 in shop after its agent stopped: the next prompt starts
    /// one, with shop's keys in the start pickers.
    @MainActor static func startApp() -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], harnesses: Fixtures.harnesses)
        m.projectConfigs["shop"] = Fixtures.shopConfig
        m.harnessOptions["claude"] = Fixtures.claudeOptions
        var s = Fixtures.session("s1", state: SessionState.stopped, since: Fixtures.ago(600))
        s.endedAt = Fixtures.ago(300)
        let row = Fixtures.row(Fixtures.shop, "checkout-v2", s, repos: [Fixtures.webRepo])
        m.session.stage(row: row, entries: [])
        m.composer(for: row.ref).stage()
        return m
    }

    /// A staged model for New workspace's chips: shop's
    /// and a project without git, with what their harnesses offer.
    @MainActor static func newApp() -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], harnesses: Fixtures.harnesses)
        m.projectConfigs["shop"] = Fixtures.shopConfig
        m.projectConfigs["notes"] = Fixtures.notesConfig
        m.harnessOptions["claude"] = Fixtures.claudeOptions
        m.harnessOptions["opencode"] = Fixtures.openCodeOptions
        return m
    }

    /// A popover's content drawn in place, on its raised ground.
    @MainActor static func popover<V: View>(@ViewBuilder _ content: () -> V) -> some View {
        content()
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
            .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.line, lineWidth: 0.5))
            .shadow(color: .black.opacity(0.12), radius: 12, y: 4)
            .fixedSize()
    }

    /// The app connected over ssh to a daemon on devbox (Linux, home
    /// /home/berk).
    @MainActor static func devboxModel() -> AppModel {
        var devbox = Fixtures.doctor
        (devbox.host, devbox.os, devbox.owner, devbox.home) = ("devbox", "linux", "install", "/home/berk")
        let m = AppModel.staged(status: Fixtures.status, inbox: [], system: devbox)
        m.settings.useExternalDaemon = true
        m.settings.externalSSHHost = "devbox"
        return m
    }

    /// The main window as the boards draw it: 1328 × 740 pt.
    static func mainWindow(_ model: AppModel, sidebar: Bool = true) -> AnyView {
        // The sidebar's foot shows the plan meter as the boards draw it.
        if model.planWindows.isEmpty { model.planWindows = Fixtures.planWindows }
        if model.stagedFoot == nil { model.stagedFoot = Fixtures.foot }
        return AnyView(MainWindow().environment(model).environment(\.galleryFlat, true).environment(\.gallerySidebar, sidebar))
    }

    /// Checkout-v2 with its subagents, `lanes` open (outermost
    /// first, the last one's lane, the others rails).
    static func laneModel(_ lanes: [String], approvals: [Approval] = [Fixtures.approvalSubagent]) -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                entries: Fixtures.subagentTranscript, approvals: approvals, diff: Fixtures.checkoutDiff,
                                history: Fixtures.subagentHistory, subagents: Fixtures.laneSubagents)
        m.session.stagedSubagentEntries = ["agent-1": Fixtures.laneEntries, "agent-1-b": Fixtures.nestedLaneEntries, "agent-2": Fixtures.subagentFocusEntries]
        for id in lanes { m.focusSubagent(id) }
        return m
    }

    /// The window with the palette's panel over it: centred on
    /// the whole window, 12 pt under the toolbar (the scene's own chrome
    /// draws the toolbar above this content), no dimming.
    static func paletteOver<P: View>(_ model: AppModel, @ViewBuilder _ panel: () -> P) -> AnyView {
        AnyView(ZStack(alignment: .top) {
            mainWindow(model)
            panel().environment(model).padding(.top, PaletteController.below)
        })
    }

    /// The window on Git, narrowed to shop.
    static func gitModel() -> AppModel {
        var status = Fixtures.status
        status.conflicts = Fixtures.conflicts
        status.gitCheckedAt = Fixtures.ago(20)
        let m = AppModel.staged(status: status, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
        m.view = .git
        m.scope = "shop"
        m.stagedGit = Fixtures.shopGit
        return m
    }

    /// The app behind a Diff window: checkout-v2's session runs.
    /// checkout-v2 with one repo on GitLab, two commits ahead and no merge
    /// request yet.
    static func gitLabApp() -> AppModel {
        var status = Fixtures.status
        if let i = status.rows.firstIndex(where: { $0.ref == "shop/checkout-v2" }) {
            var api = Fixtures.repo("api", branch: "sulky/checkout-v2", ahead: 2)
            api.forge = ForgeType.gitlab
            api.forgeHost = "gitlab.example.com"
            status.rows[i].workspace.repos = [api]
        }
        return AppModel.staged(status: status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
    }

    static func diffApp() -> AppModel {
        var status = Fixtures.status
        status.conflicts = Fixtures.conflicts
        return AppModel.staged(status: status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
    }

    /// Turn 7 in the transcript, its edits named from the
    /// session's diff (`open` folded open, EditPatch), its end node with the
    /// TurnChanges card; `folded`: the turn folded once it ended.
    static func turnSevenTranscript(open: Set<String> = [], hit: Int? = nil, folded: Bool = false) -> some View {
        let turn = Fixtures.turnSevenEdits
        let calls = EditHunks.calls(turn)
        let patches = EditHunks.patches(calls, files: PatchParser.files(Fixtures.turnSevenDiff))
        let facts = TurnFact.facts(Fixtures.diffTurns.map { Turn(seq: $0.seq, contextUsed: 40_000 + ($0.number == 7 ? 28_000 : 0), files: $0.files) })
        let blocks = folded ? TranscriptBlock.folded(TranscriptBlock.blocks(turn), open: [:]) : TranscriptBlock.blocks(turn)
        let folds = EditFolds()
        folds.open = open
        let changes = TurnChangesStore(owner: "gallery") { _ in nil }
        changes.stage(700, TurnChanges(Fixtures.patchDiff))
        // In a ScrollView as in SessionView: the prompt's bubble takes a
        // share of its container, which is otherwise the whole window.
        return ScrollView {
            VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                ForEach(blocks) { b in
                    TranscriptBlockView(block: b).modifier(HitMark(on: hit.map { b.seqs.contains($0) } ?? false))
                }
            }
            .padding(.horizontal, Space.s5)
            .padding(.vertical, Space.s4)
        }
        .environment(\.turnFacts, facts)
        .environment(\.editHunks, EditHunks.counts(calls, diffs: Fixtures.turnSevenDiff))
        .environment(\.editPatches, patches)
        .environment(\.editFolds, folds)
        .environment(\.turnChanges, changes)
        .environment(\.turnFolds, TurnFolds())
        .environment(\.openTurnDiff, EnvironmentAction(id: "gallery") { (_: Int) in })
        .font(.style(.body))
        .background(Palette.window)
    }

    /// Checkout-v2 runs and edits tax.ts; the inspector shows Files.
    static func filesModel() -> AppModel {
        var status = Fixtures.status
        var row = status.rows[0]
        var s = Fixtures.checkout
        s.state = SessionState.running
        s.stateSince = Fixtures.ago(40)
        s.turnStartedAt = Fixtures.ago(52)
        s.turnTools = 6
        row.session = s
        row.approvals = []
        // A worktree's repos are git (the Changes lens needs it); docs is not.
        for i in row.workspace.repos.indices { row.workspace.repos[i].isGit = true }
        row.workspace.repos.append(WorkspaceRepo(repoId: "docs", path: "/w/docs"))
        status.rows[0] = row
        status.conflicts = ["shop/checkout-v2": [Conflict(with: "shop/cart-tax", repo: "web", files: ["src/cart/total.ts"])]]
        let entries = Array(Fixtures.transcript.prefix(4))
        let m = AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.claudeAsk, entries: entries, diff: Fixtures.filesDiff)
        m.stagedFiles = Fixtures.checkoutFiles
        return m
    }

    /// The files sidebar on All, tax.ts as a tab beside Chat with
    /// lines 15–24 selected, money.ts stale.
    static func browserModel() -> AppModel {
        var status = Fixtures.status
        var row = status.rows[0]
        var s = Fixtures.checkout
        s.state = SessionState.running
        s.stateSince = Fixtures.ago(52)
        s.turnStartedAt = Fixtures.ago(52)
        s.turnTools = 6
        s.filesRead = 6
        row.session = s
        row.approvals = []
        for i in row.workspace.repos.indices { row.workspace.repos[i].isGit = true }
        row.workspace.repos.append(WorkspaceRepo(repoId: "docs", path: "/w/docs"))
        status.rows[0] = row
        status.conflicts = ["shop/checkout-v2": [Conflict(with: "shop/cart-tax", repo: "web", files: ["src/cart/total.ts"])]]
        let entries = Array(Fixtures.transcript.prefix(4))
        let m = AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.claudeAsk, entries: entries,
                                diff: Fixtures.browserDiff, history: Fixtures.browserHistory)
        m.filesSidebarInbox = true
        let web = row.workspace.repos[0]
        m.files.stage(ref: "shop/checkout-v2", children: Fixtures.browserFiles, seen: SeenFile.list(Fixtures.browserSeen, repos: row.workspace.repos),
                      lens: .all, preview: BrowserFile(repo: web, path: "src/cart/tax.ts", content: Fixtures.taxFile), selection: 15...24)
        m.files.timeline.stage(ref: "shop/checkout-v2", target: FileTimelineModel.Target(repo: web, path: "src/cart/tax.ts"), history: Fixtures.taxTimeline)
        return m
    }

    /// Views with a staged model.
    static let views: [GalleryScene] = [
        GalleryScene(id: "201-inbox", source: .board, title: "Inbox and workspace", width: 1328, height: 740, window: true) {
            // The call the card asks about ends the spine.
            let waiting = Entry(seq: Fixtures.approvalTest.requestSeq, ts: Fixtures.ago(120), kind: "permission",
                                text: Fixtures.approvalTest.title, toolCallId: "t4", toolKind: "execute")
            return mainWindow(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                              entries: Fixtures.transcript + [waiting], approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff))
        },
        GalleryScene(id: "207-board", source: .board, title: "Board view", width: 1440, height: 680, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                       approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff))
        },
        GalleryScene(id: "203-sidebar-groups", source: .board, title: "Sidebar: groups, and the order of projects and workspaces", width: 1328, height: 740, window: true) {
            // The ungrouped projects, then Work (infra open, api folded) and
            // Private (folded); each project's workspaces main first, then
            // newest first.
            let m = AppModel.staged(status: Fixtures.groupedStatus, inbox: Array(Fixtures.needs.prefix(2)), selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff)
            m.foldedProjects = ["blog", "website", "api"]
            m.foldedGroups = ["Private"]
            return mainWindow(m)
        },
        GalleryScene(id: "204-sidebar-drag", source: .board, title: "Sidebar: drag to reorder, group and name", width: 1228, height: 560) {
            @MainActor func cell(_ caption: String, status: StatusResult? = nil, dragging: SidebarDragItem? = nil, feedback: DropFeedback? = nil,
                                 renaming: String? = nil) -> some View {
                let status = status ?? Fixtures.groupedStatus
                let m = AppModel.staged(status: status, inbox: [])
                m.foldedProjects = Set(status.projects.map(\.id))
                m.foldedGroups = ["Private"]
                m.renamingGroup = renaming
                return VStack(alignment: .leading, spacing: 0) {
                    Caption(caption)
                    Sidebar(dragging: dragging, feedback: feedback)
                        .environment(m).environment(\.galleryFlat, true)
                        .frame(width: 272, height: 440).background(Palette.sidebar)
                }
            }
            return AnyView(HStack(alignment: .top, spacing: 16) {
                // 1 · a line between two rows, indented to the level it lands in.
                cell("1 · Reorder: a line between two rows", dragging: .project("blog"),
                     feedback: DropFeedback(owner: "p:infra", drop: .after("infra"), slot: DropSlot(row: .project("infra"), edge: .bottom), level: 1))
                // 2 · onto a project row: a group of the two.
                cell("2 · Onto a project row: a group of the two", dragging: .project("blog"),
                     feedback: DropFeedback(owner: "p:shop", drop: .onto("shop"), target: .project("shop")))
                // 3 · onto a group header: into the group.
                cell("3 · Onto a group header: into the group", dragging: .project("blog"),
                     feedback: DropFeedback(owner: "g:Private", drop: .intoGroup("Private"), target: .group("Private")))
                // 4 · the result, its name open.
                cell("4 · The result: New Group, its name open", status: Fixtures.newGroupStatus, renaming: "New Group")
            }.padding(16))
        },
        GalleryScene(id: "211-scope-groups", source: .board, title: "Project order everywhere: the Board in layout order (the pop-up is the system's menu: ungrouped first, a dim head per group)", width: 1480, height: 640, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.groupedStatus, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                       approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff))
        },
        GalleryScene(id: "GroupHeaderRow", source: .component, title: "A group header: expanded, folded, selected, a drop target, its name open", width: 320) {
            AnyView(SidebarList {
                GroupHeaderRow(name: "Work", projects: 2)
                GroupHeaderRow(name: "Private", projects: 2, folded: true)
                GroupHeaderRow(name: "Selected", projects: 1, selected: true)
                GroupHeaderRow(name: "Drop target", projects: 1, dropTarget: true)
                GroupHeaderRow(name: "New Group", projects: 2, renaming: true)
                ProjectTreeRow(name: "blog", rollup: ProjectRollup(rows: []), dropTarget: true)
            }
            .frame(width: 300).padding(10))
        },
        GalleryScene(id: "209-project", source: .board, title: "Board, narrowed to a project", width: 1480, height: 560, window: true) {
            // Waiting, Working, Done; the selected card answers
            // in place (CardReply), a landed one offers to clean up.
            var status = Fixtures.status
            if let i = status.rows.firstIndex(where: { $0.ref == "shop/coupon-api" }) {
                status.rows[i].workspace.kind = "worktree"
                for j in status.rows[i].workspace.repos.indices { status.rows[i].workspace.repos[j].isGit = true }
            }
            let m = AppModel.staged(status: status, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff)
            m.scope = "shop"
            if let row = status.rows.first(where: { $0.ref == "shop/coupon-api" }) {
                var w = row.workspace
                for j in w.repos.indices { w.repos[j].landed = true; w.repos[j].ownCommits = true }
                m.stagedGit = ProjectGitData(workspaces: [w])
            }
            return mainWindow(m)
        },
        GalleryScene(id: "209-project-reply", source: .board, title: "A card's one-line reply", width: 1480, height: 560, window: true) {
            // The question card selected: Reply… and Snooze.
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, view: .board, selected: "shop/search-ui", options: Fixtures.claudeAsk,
                                    approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff)
            m.scope = "shop"
            return mainWindow(m)
        },
        GalleryScene(id: "507-setup", source: .board, title: "Setup running and failed", width: 980, height: 560, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "blog/redesign")
            return mainWindow(m)
        },
        GalleryScene(id: "508-runtime", source: .board, title: "Dev server, terminals, VS Code", width: 1180, height: 780, window: true) {
            let row = Fixtures.rows[0]
            var s = Fixtures.checkout
            s.state = SessionState.running
            s.stateSince = Fixtures.ago(40)
            s.turnStartedAt = Fixtures.ago(72)
            s.turnTools = 4
            var running = row
            running.session = s
            running.approvals = []
            running.terminals = [TerminalInfo(id: "t1", name: "run", command: ["npm", "run", "dev"], running: true),
                                 TerminalInfo(id: "t3", name: "setup", exitCode: 0)]
            var status = Fixtures.status
            status.rows[0] = running
            let entries = Fixtures.transcript + [Entry(seq: 8, ts: Fixtures.ago(20), kind: "tool_call", text: "npm test", toolCallId: "t9", toolKind: "execute", toolStatus: "in_progress")]
            return mainWindow(AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                              entries: entries, diff: Fixtures.checkoutDiff))
        },
        GalleryScene(id: "509-terminal", source: .board, title: "Terminals in a drawer", width: 1328, height: 740, window: true) {
            // Left window: a turn runs, the drawer is open on the dev server,
            // the shell beside it. SwiftTerm draws the staged bytes off screen
            // like any NSView.
            let row = Fixtures.rows[0]
            var s = Fixtures.checkout
            s.state = SessionState.running
            s.stateSince = Fixtures.ago(65)
            s.turnStartedAt = Fixtures.ago(65)
            s.turnTools = 2
            var running = row
            running.session = s
            running.approvals = []
            let shell = TerminalInfo(id: "\(row.workspace.id):shell", workspaceId: row.workspace.id, name: "shell", command: ["/bin/zsh", "-l"], running: true)
            let run = TerminalInfo(id: "\(row.workspace.id):run", workspaceId: row.workspace.id, name: "run", command: ["npm", "run", "dev"], running: true)
            running.terminals = [shell, run]
            var status = Fixtures.status
            status.rows[0] = running
            let m = AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Array(Fixtures.transcript.prefix(3)), diff: Fixtures.checkoutDiff)
            let vite = """
            $ npm run dev
            > shop-web@4.2.0 dev
            > vite --port 10040

              \u{1B}[32mVITE v6.0.3\u{1B}[0m  ready in 412 ms
              ➜  Local:   \u{1B}[36mhttp://localhost:10040/\u{1B}[0m
            14:02:11 \u{1B}[36m[hmr]\u{1B}[0m update /src/cart/tax.ts
            14:02:14 \u{1B}[33m[warn]\u{1B}[0m total.ts: unused import roundLine

            """
            m.terminalDrawer.stage(ref: running.ref, terminals: [shell, run], selected: run.id, text: [run.id: vite, shell.id: "$ "])
            return mainWindow(m)
        },
        GalleryScene(id: "509-strip", source: .board, title: "The terminal strip under the composer", width: 1328, height: 740, window: true) {
            // The drawer closed: the strip lists the row's terminals with
            // their dots – one renamed, one that failed, one that ended.
            var row = Fixtures.rows[0]
            row.terminals = [
                TerminalInfo(id: "t1", workspaceId: row.workspace.id, name: "run", command: ["npm", "run", "dev"], running: true),
                TerminalInfo(id: "t2", workspaceId: row.workspace.id, name: "shell", command: ["/bin/zsh", "-l"], running: true, startedAt: 1, title: "db shell"),
                TerminalInfo(id: "t3", workspaceId: row.workspace.id, name: "npm", command: ["/bin/zsh", "-lc", "npm test"], exitCode: 1, startedAt: 2),
                TerminalInfo(id: "t4", workspaceId: row.workspace.id, name: "setup", exitCode: 0, startedAt: 3),
            ]
            var status = Fixtures.status
            status.rows[0] = row
            let m = AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Array(Fixtures.transcript.prefix(3)), diff: Fixtures.checkoutDiff)
            m.terminalDrawer.stage(ref: row.ref, terminals: row.terminals, selected: "t1", text: [:], open: false)
            return mainWindow(m)
        },
        GalleryScene(id: "509-strip-empty", source: .board, title: "No terminal yet", width: 1328, height: 740, window: true) {
            var row = Fixtures.rows[0]
            row.terminals = []
            var status = Fixtures.status
            status.rows[0] = row
            let m = AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Array(Fixtures.transcript.prefix(3)), diff: Fixtures.checkoutDiff)
            m.terminalDrawer.stage(ref: row.ref, terminals: [], selected: nil, text: [:], open: false)
            return mainWindow(m)
        },
        GalleryScene(id: "509-terminal-empty", source: .board, title: "Terminal drawer without terminals", width: 1328, height: 740, window: true) {
            // A workspace without terminals: the bar shows only + and ✕,
            // no empty tab capsule; the drawer says how to open a shell.
            var row = Fixtures.rows[0]
            row.terminals = []
            var status = Fixtures.status
            status.rows[0] = row
            let m = AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Array(Fixtures.transcript.prefix(3)), diff: Fixtures.checkoutDiff)
            m.terminalDrawer.stage(ref: row.ref, terminals: [], selected: nil, text: [:])
            return mainWindow(m)
        },
        GalleryScene(id: "512-handoff", source: .board, title: "Handed off", width: 1328, height: 740, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "infra/dns-cleanup", entries: Array(Fixtures.transcript.prefix(3))))
        },
        GalleryScene(id: "410-limits", source: .board, title: "Rate limit", width: 1000, height: 600, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "blog/rss-fix", entries: Fixtures.rssTranscript)
            m.session.stagedDraft = "Continue with the feed parser."
            return mainWindow(m)
        },
        GalleryScene(id: "410-limits-stalled", source: .board, title: "Stalled", width: 1000, height: 600, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "infra/tf-upgrade", entries: Fixtures.tfTranscript)
            return mainWindow(m)
        },
        GalleryScene(id: "408-plan", source: .board, title: "Approve plan", width: 1328, height: 740, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                       entries: Array(Fixtures.transcript.prefix(2)), approvals: [Fixtures.planApproval], diff: Fixtures.checkoutDiff))
        },
        GalleryScene(id: "113-connecting", source: .board, title: "Connecting: the wordmark", width: 1100, height: 600, window: true) {
            mainWindow(AppModel.staged(status: nil, inbox: [], connection: .connecting))
        },
        GalleryScene(id: "113-offline", source: .board, title: "Daemon not reachable", width: 1100, height: 600, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    connection: .offline("dial unix ~/.sulky/run/sulky.sock: connection refused"))
            return mainWindow(m)
        },
        GalleryScene(id: "113-remote-mismatch", source: .board, title: "API mismatch with a daemon on another machine: no Take Over", width: 1100, height: 600, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, connection: .mismatch(daemon: 1, app: 2))
            m.settings.useExternalDaemon = true
            m.settings.externalSSHHost = "devbox"
            m.mismatchedDaemon = "0.4.0"
            return mainWindow(m)
        },
        GalleryScene(id: "116-remote-log", source: .board, title: "The daemon's log in a window, for a daemon on another machine", width: 1100, height: 520, window: true) {
            AnyView(LogWindow(staged: LogWindowModel(staged: Fixtures.remoteLog, path: "/home/berk/.sulky/logs/sulky.log", state: .following))
                .environment(devboxModel()))
        },
        GalleryScene(id: "116-remote-log-none", source: .board, title: "A daemon without a log file", width: 760, height: 300, window: true) {
            AnyView(LogWindow(staged: LogWindowModel(staged: [], path: "", state: .noLogFile))
                .environment(devboxModel()))
        },
        GalleryScene(id: "115-remote-connect",source: .board, title: "Connecting to a remote daemon: host key, security key", width: 1180) {
            let prompt = """
            The authenticity of host 'devbox (100.64.0.7)' can't be established.
            ED25519 key fingerprint is SHA256:Fp1x0cWl2u8m2vJxKq9b5wQ8m1t3o0b7cXz3hN6yQ0E.
            This key is not known by any other names.
            Are you sure you want to continue connecting (yes/no/[fingerprint])?
            """
            let other = """
            The authenticity of host 'devbox (100.64.0.7)' can't be established
            but keys of different type are already known for this host.
            ECDSA key fingerprint is SHA256:Q3n0aZ2b9mF0vY7c1x8kq2RrT5o4uW6eH1jL0pN9sDg.
            Are you sure you want to continue connecting (yes/no/[fingerprint])?
            """
            return AnyView(VStack(alignment: .leading, spacing: Space.s4) {
                HStack(alignment: .top, spacing: Space.s4) {
                    HostKeySheet(host: "devbox", question: .init(id: 1, keyType: "ED25519", otherTypesKnown: false, text: prompt)) { _ in }
                        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
                    HostKeySheet(host: "devbox", question: .init(id: 2, keyType: "ECDSA", otherTypesKnown: true, text: other)) { _ in }
                        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
                }
                SecurityKeyPanel(host: "devbox", presence: .init(id: 3, keyType: "ED25519-SK")) {}
            }.padding(Space.s4))
        },
        GalleryScene(id: "114-errors", source: .board, title: "Errors and refusals in place", width: 1180, height: 640, window: true) {
            var row = Fixtures.rows.first { $0.ref == "blog/redesign" }!
            row.session = Fixtures.session("s3", state: SessionState.error, since: Fixtures.ago(180), used: 61_000, size: 200_000,
                                           lastError: "adapter exited with code 1")
            row.session?.endedAt = Fixtures.ago(180)
            row.workspace.state = WorkspaceState.ready
            var status = Fixtures.status
            status.rows[5] = row
            let entries = [Entry(seq: 1, ts: Fixtures.ago(200), kind: "tool_call", text: "npm run build", toolCallId: "b1", toolKind: "execute", toolStatus: "completed"),
                           Entry(seq: 2, ts: Fixtures.ago(190), kind: "tool_failed", text: "failed npm run build – exited 2", toolCallId: "b1", toolKind: "execute")]
            let m = AppModel.staged(status: status, inbox: Fixtures.needs, selected: "blog/redesign", entries: entries)
            m.result = ResultMessage(ok: false, text: "pushed web; api failed: rejected (non-fast-forward) – pull and push again")
            return mainWindow(m)
        },
        GalleryScene(id: "809-help", source: .board, title: "Keyboard shortcuts over the window", width: 1328, height: 740, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Fixtures.transcript, approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff)
            m.showHelp = true
            return mainWindow(m)
        },
        // 652: the window's 600 pt minimum under its 52 pt toolbar; a
        // shorter scene pushed the content up under the toolbar.
        GalleryScene(id: "701-git", source: .board, title: "Git across a project's workspaces", width: 1180, height: 652, window: true) {
            AnyView(mainWindow(gitModel(), sidebar: false).frame(minWidth: 1180, minHeight: 600))
        },
        GalleryScene(id: "702-git-all", source: .board, title: "Git across every project", width: 1480, height: 740, window: true) {
            // Shop, blog and infra in sections, one overlap in
            // shop; notes has no workspace and is named in the foot.
            var status = Fixtures.status
            status.projects.append(ProjectSummary(id: "notes", name: "notes"))
            status.conflicts = Fixtures.gitAcrossConflicts
            status.gitCheckedAt = Fixtures.ago(20)
            let m = AppModel.staged(status: status, inbox: Fixtures.needs, view: .board, options: Fixtures.claudeAsk)
            m.view = .git
            m.stagedGitProjects = Fixtures.gitAcross
            return mainWindow(m)
        },
        GalleryScene(id: "708-overlaps", source: .board, title: "Overlaps before they become conflicts", width: 1180, height: 700, window: true) {
            AnyView(mainWindow(gitModel(), sidebar: false).frame(minWidth: 1180, minHeight: 648))
        },
        GalleryScene(id: "704-changes", source: .board, title: "Changes per repo, unified diff", width: 1180, height: 540, window: true) {
            let m = diffApp()
            return AnyView(DiffWindowContent(diff: DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: Fixtures.patchDiff, selected: "src/cart/tax.ts"))
                .environment(m))
        },
        GalleryScene(id: "706-split", source: .board, title: "Split diff and comments to the agent", width: 1180, height: 640, window: true) {
            let m = diffApp()
            let d = DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: Fixtures.patchDiff, selected: "src/cart/total.ts", layout: .split)
            d.click(line: 2, extend: false)
            d.commentLines()
            d.draft = "Call orderTotal() directly where total() is used."
            d.addDraft()
            d.nextFile(-1)
            d.nextFile(-1)
            d.click(line: 2, extend: false)
            d.click(line: 3, extend: true)
            d.commentLines()
            d.draft = "Keep a comment with the rounding rule in lineTax too, so callers know it is unrounded."
            return AnyView(DiffWindowContent(diff: d).environment(m))
        },
        GalleryScene(id: "705-diff-options", source: .board, title: "Diff view options: wrap, whitespace, context", width: 1180, height: 961, window: true) {
            // Wrap Lines off and Hide Whitespace on: tax.ts with its gap
            // rows (More Context), then format.ts, which changed only in
            // whitespace and keeps its row (its counts leave the whitespace out).
            let m = diffApp()
            var diffs = Fixtures.patchDiff
            diffs[0].numstat.append(FileStat(path: "src/cart/format.ts", added: 4, deleted: 4, status: "M"))
            let prefs = DiffPrefs(wrap: false, ignoreWhitespace: true)
            let tax = DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: diffs, selected: "src/cart/tax.ts", prefs: prefs)
            let format = DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: diffs, selected: "src/cart/format.ts", prefs: prefs)
            return AnyView(VStack(spacing: 0) {
                DiffWindowContent(diff: tax).frame(height: 480)
                Divider()
                DiffWindowContent(diff: format).frame(height: 480)
            }
            .environment(m))
        },
        GalleryScene(id: "709-provenance", source: .board, title: "Hunk ↔ the turn that produced it", width: 1621, height: 900, window: true) {
            let m = diffApp()
            let d = DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: Fixtures.provenanceDiff, selected: "src/cart/tax.ts",
                                     turns: Fixtures.diffTurns, session: Fixtures.turnSession, runningPrompt: "Run the tests")
            d.toggleProvenance(file: d.file?.id ?? "", hunk: 1)
            // The transcript half: turn 7's edits, tax.ts marked as the chip's
            // jump target, the test file folded open (EditPatch), and the end
            // node with what the turn changed (TurnChanges).
            return AnyView(HStack(spacing: 0) {
                // Compare the full Diff window with the narrower transcript patch
                // preview.
                DiffWindowContent(diff: d).frame(width: 1180)
                Divider()
                turnSevenTranscript(open: ["e696"], hit: 695)
                    .frame(width: 440, alignment: .topLeading)
                    .frame(maxHeight: .infinity, alignment: .topLeading)
            }
            .environment(m))
        },
        GalleryScene(id: "710-turns", source: .board, title: "Turns above the files, Last turn, comments in the tray", width: 1180, height: 941, window: true) {
            let m = diffApp()
            let d = DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: Fixtures.provenanceDiff, selected: "src/cart/tax.ts",
                                     scope: .lastTurn, turns: Fixtures.diffTurns, session: Fixtures.turnSession, runningPrompt: "Run the tests")
            d.click(line: 4, extend: false)
            d.commentLines()
            d.draft = "Round half to even here, our accounting expects banker's rounding."
            d.addDraft()
            d.click(line: 7, extend: false)
            d.commentLines()
            d.draft = "Name the rounding mode."
            d.addDraft()
            // Below, as on the board: the same turn in the transcript, folded
            // once it ended, its end node and the TurnChanges card.
            return AnyView(VStack(alignment: .leading, spacing: 0) {
                DiffWindowContent(diff: d).frame(height: 640)
                Divider()
                turnSevenTranscript(folded: true)
                    .frame(width: 560, height: 300, alignment: .topLeading)
            }
            .environment(m))
        },
        GalleryScene(id: "707-commit", source: .board, title: "Commit, push, pull request", width: 1060) {
            let m = diffApp()
            let gl = gitLabApp()
            let preview = WorkspaceCommitResult(commits: [
                RepoCommit(repo: "web", files: ["src/cart/tax.ts", "src/cart/tax.test.ts", "src/cart/total.ts"], excluded: [".env"]),
                RepoCommit(repo: "api", skipped: "nothing to commit"),
            ], trailers: ["Assisted-by: Claude Opus 5.5"], dryRun: true)
            @MainActor func panel<V: View>(_ v: V) -> some View {
                v.background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
                    .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.line, lineWidth: 0.5))
            }
            return AnyView(HStack(alignment: .top, spacing: 20) {
                VStack(alignment: .leading, spacing: 12) {
                    panel(CommitSheet(staged: "shop/checkout-v2", message: "Round tax per order\nLine items stay exact; orderTotal() rounds once.",
                                      preview: preview, stats: Fixtures.patchDiff))
                    // The switch off for this commit: no lines in the message.
                    Caption("Note agents in commits, off for this commit")
                    panel(CommitSheet(staged: "shop/checkout-v2", message: "Round tax per order", preview: preview, stats: Fixtures.patchDiff, trailers: false))
                }
                VStack(alignment: .leading, spacing: 12) {
                    panel(PushSheet(staged: "shop/checkout-v2"))
                    panel(PushSheet(staged: "shop/checkout-v2", outcome: [.init(ok: true, text: "pushed web, opened PR #57"),
                                                                       .init(ok: true, text: "api has nothing to push", skipped: true)]))
                    panel(PushSheet(staged: "shop/checkout-v2", outcome: [.init(ok: false, text: "no GitHub token – Settings › Harnesses › Accounts")]))
                    // A repo on GitLab before its first merge request – the daemon's
                    // forge and host decide.
                    Caption("A repo on GitLab: merge requests")
                    panel(PushSheet(staged: "shop/checkout-v2")).environment(gl)
                    panel(PushSheet(staged: "shop/checkout-v2", outcome: [.init(ok: true, text: "pushed api, opened merge request group/shop-api!12")])).environment(gl)
                }
            }
            .environment(m)
            .padding(20))
        },
        GalleryScene(id: "604-files", source: .board, title: "All: the tree in the files sidebar, a file as a tab beside Chat", width: 1520, height: 920, window: true) {
            // Display the stale-file card beside the window.
            let m = browserModel()
            if let f = m.files.staleFile { m.files.dismiss(f) }
            return mainWindow(m)
        },
        GalleryScene(id: "604-files-changes", source: .board, title: "Changes in the sidebar, a file's patch with each hunk's turn as a tab", width: 1328, height: 740, window: true) {
            let m = browserModel()
            guard let row = m.status?.rows.first(where: { $0.ref == "shop/checkout-v2" }) else { return AnyView(EmptyView()) }
            let web = row.workspace.repos[0]
            m.files.stage(ref: "shop/checkout-v2", children: Fixtures.browserFiles, seen: SeenFile.list(Fixtures.browserSeen, repos: row.workspace.repos),
                          lens: .changed, preview: BrowserFile(repo: web, path: "src/cart/tax.ts", content: Fixtures.taxFile),
                          changes: PatchParser.files(Fixtures.provenanceDiff))
            return mainWindow(m)
        },
        // ⇧⌘F is the files sidebar's Search lens.
        GalleryScene(id: "604-files-find", source: .board, title: "⌘P opens a file by a few letters (the palette's panel)", width: 640) {
            let m = browserModel()
            m.files.stageQuick("tot", Fixtures.quickTot)
            return AnyView(QuickOpenPanel()
                .environment(m)
                .padding(20))
        },
        GalleryScene(id: "808-quick-open", source: .board, title: "⌘P with nothing typed: what the agent touched first, over the window", width: 1328, height: 740, window: true) {
            let m = browserModel()
            m.files.stageQuick("", Fixtures.quickEmpty)
            return paletteOver(m) { QuickOpenPanel() }
        },
        GalleryScene(id: "604-files-diff", source: .board, title: "Files in the Diff window: an unchanged file as a preview", width: 1180, height: 560, window: true) {
            let m = filesModel()
            let d = DiffModel.staged(ref: "shop/checkout-v2", app: m, diffs: Fixtures.filesDiff)
            d.stagePreview(Fixtures.packageJSON, repoPath: "/w/web")
            return AnyView(DiffWindowContent(diff: d).environment(m))
        },
        GalleryScene(id: "109-meter", source: .board, title: "The menu bar meter", width: 780) {
            // Calm at 40 %, something needs you at 62 %, the limit, no share
            // known, stale (dimmed), the daemon down.
            let tiles: [(String, Double?, Bool)] = [("", 0.4, false), ("3", 0.62, false), ("", 1, false), ("", nil, false), ("3", 0.62, true), ("!", nil, false)]
            // Beside them the sidebar's foot, compact and expanded (⌃⌘U).
            let foot = { (expanded: Bool) in
                SidebarFoot(accounts: PlanAccount.group(Fixtures.planWindows), online: true, daemon: "daemon 0.9.0", working: 2, waiting: 1,
                            today: Fixtures.foot, expanded: expanded, toggle: {})
                    .frame(width: 260)
                    .background(Palette.sidebar)
            }
            return AnyView(VStack(alignment: .leading, spacing: 24) {
                HStack(spacing: 24) {
                    ForEach(Array(tiles.enumerated()), id: \.offset) { _, t in
                        VStack(spacing: 6) {
                            Image(nsImage: MenuBarMeter.image(count: t.0, dots: MeterDots.filled(share: t.1))).renderingMode(.template).foregroundStyle(Palette.ink).opacity(t.2 ? 0.45 : 1)
                            Image(nsImage: MenuBarMeter.image(count: t.0, dots: MeterDots.filled(share: t.1))).renderingMode(.template).resizable().frame(width: 97.6, height: 64)
                                .foregroundStyle(Palette.ink).opacity(t.2 ? 0.45 : 1)
                        }
                    }
                }
                HStack(alignment: .top, spacing: 24) {
                    foot(false)
                    foot(true)
                }
            }.padding(20))
        },
        GalleryScene(id: "109-meter-two", source: .board, title: "The menu bar meter with two accounts: the tightest; the foot per account", width: 780) {
            // The tile follows the tightest account: Claude Code at 62 % with
            // three waiting, then Codex at its limit with its reset beside.
            let tile = { (windows: [PlanWindow], inbox: [InboxEntry]) in
                let m = AppModel.staged(status: Fixtures.status, inbox: inbox)
                m.planWindows = windows
                return HStack(spacing: 12) {
                    Spacer(minLength: 0)
                    MenuBarLabel().environment(m).foregroundStyle(Palette.ink)
                    Text(verbatim: "14:01")
                }
                .font(.system(size: 13))
                .foregroundStyle(Palette.ink)
                .padding(.horizontal, 14)
                .frame(width: 230, height: 24)
                .background(Palette.raised, in: RoundedRectangle(cornerRadius: 6))
                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(Palette.line, lineWidth: 0.5))
            }
            let foot = { (expanded: Bool) in
                SidebarFoot(accounts: PlanAccount.group(Fixtures.twoAccountPlanWindows), online: true, daemon: "daemon 0.9.0", working: 2, waiting: 1,
                            today: Fixtures.foot, expanded: expanded, toggle: {})
                    .frame(width: 260)
                    .background(Palette.sidebar)
            }
            return AnyView(VStack(alignment: .leading, spacing: 24) {
                HStack(spacing: 24) {
                    tile(Fixtures.twoAccountPlanWindows, Array(Fixtures.needs.prefix(3)))
                    tile(Fixtures.codexLimitPlanWindows, [])
                }
                HStack(alignment: .top, spacing: 24) {
                    foot(false)
                    foot(true)
                }
            }.padding(20))
        },
        GalleryScene(id: "108-menubar-two", source: .board, title: "Menu bar extra with two accounts: one plan section each", width: 420, ground: Palette.raised) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Array(Fixtures.needs.prefix(3)))
            m.planWindows = Fixtures.twoAccountPlanWindows
            return AnyView(MenuBarContent().environment(m))
        },
        GalleryScene(id: "108-menubar", source: .board, title: "Menu bar extra; beside it while Claude names no share", width: 780, ground: Palette.raised) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Array(Fixtures.needs.prefix(3)))
            m.planWindows = Fixtures.planWindows
            let quiet = PlanAccount.group(Fixtures.quietPlanWindows)
            return AnyView(HStack(alignment: .top, spacing: 20) {
                MenuBarContent().environment(m)
                VStack(alignment: .leading) { ForEach(quiet) { PlanSection(account: $0) } }
                    .padding(.horizontal, Space.s4).padding(.vertical, Space.s3)
                    .frame(width: 380, alignment: .leading)
            })
        },
        GalleryScene(id: "112-ambient", source: .board, title: "The ambient panel", width: 360, ground: .clear) {
            AnyView(AmbientContent().environment(AppModel.staged(status: Fixtures.status, inbox: Array(Fixtures.needs.prefix(2)))).padding(10))
        },
        GalleryScene(id: "214-caught-up", source: .board, title: "All caught up", width: 1100, height: 640, window: true) {
            let m = AppModel.staged(status: Fixtures.caughtUpStatus, inbox: [])
            m.stagedCaughtUp = Fixtures.caughtUpDigest
            return mainWindow(m)
        },
        GalleryScene(id: "101-daemon", source: .board, title: "First run: the daemon", width: 1000, height: 600, window: true) {
            AnyView(FirstRunView(staged: .daemon).environment(AppModel.staged(status: Fixtures.status, inbox: [])).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "103-alerts", source: .board, title: "First run: ask for notifications", width: 1000, height: 600, window: true) {
            AnyView(FirstRunView(staged: .alerts, skipped: [.cli]).environment(AppModel.staged(status: Fixtures.status, inbox: [])).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "102-path", source: .board, title: "First run: Shell PATH", width: 1000, height: 600, window: true) {
            AnyView(FirstRunView(staged: .path, data: .init(shellPath: Fixtures.shellPath, effective: Fixtures.effectivePath))
                .environment(AppModel.staged(status: Fixtures.status, inbox: [])).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "102-path-cli", source: .board, title: "First run: the command line", width: 1000, height: 600, window: true) {
            AnyView(FirstRunView(staged: .cli).environment(AppModel.staged(status: Fixtures.status, inbox: [])).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "104-doctor", source: .board, title: "First run: system.check as a doctor", width: 1000, height: 600, window: true) {
            AnyView(FirstRunView(staged: .check, skipped: [.cli], data: .init(check: Fixtures.doctor)).environment(AppModel.staged(status: Fixtures.status, inbox: [])).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "105-takeover", source: .board, title: "First run: take over an old install", width: 1000, height: 600, window: true) {
            AnyView(FirstRunView(staged: .daemon, data: .init(legacy: true, legacyProgram: "/opt/homebrew/bin/sulky")).environment(AppModel.staged(status: Fixtures.status, inbox: [])).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "202-inbox-dark", source: .board, title: "Inbox and workspace: a question from an API-key agent", width: 1328, height: 740, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/search-ui", entries: Fixtures.searchTurn))
        },
        GalleryScene(id: "309-subagents", source: .board, title: "Subagents in the transcript", width: 1328, height: 740, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                       entries: Fixtures.subagentTranscript, approvals: [Fixtures.approvalSubagent], diff: Fixtures.checkoutDiff,
                                       history: Fixtures.subagentHistory, subagents: Fixtures.subagents))
        },
        GalleryScene(id: "310-subagent-lanes", source: .board, title: "A subagent in a lane beside the transcript", width: 1328, height: 740, window: true) {
            mainWindow(laneModel(["agent-1"]))
        },
        GalleryScene(id: "SubagentLane", source: .component, title: "A nested subagent: its parent folded to a rail", width: 980, height: 440, window: true) {
            mainWindow(laneModel(["agent-1", "agent-1-b"]), sidebar: false)
        },
        GalleryScene(id: "SubagentFocus", source: .component, title: "The widened lane (⌘↩) with the composer's chip", width: 980, height: 760, window: true) {
            let m = laneModel(["agent-1"], approvals: [])
            m.lanes.widened = true
            m.composer(for: "shop/checkout-v2").setDraft("Skip src/legacy, those callers go away next week")
            return mainWindow(m, sidebar: false)
        },
        GalleryScene(id: "309-subagents-lane", source: .board, title: "An ended subagent's lane: its report and files", width: 1328, height: 740, window: true) {
            mainWindow(laneModel(["agent-2"], approvals: []))
        },
        GalleryScene(id: "407-options", source: .board, title: "Agent info: model, mode, effort", width: 360) {
            AnyView(AgentInfo(workspace: "checkout-v2", session: Fixtures.checkout, options: Fixtures.claudeOptions)
                .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel)))
        },
        // Rewind sheet on its own: selection 6 pt in, text 16 pt in.
        GalleryScene(id: "401-rewind", source: .board, title: "Esc Esc: rewind to an earlier prompt", width: 560) {
            AnyView(RewindSheet(staged: Fixtures.rewindTurns).environment(AppModel.staged(status: Fixtures.status, inbox: [])))
        },
        GalleryScene(id: "401-composer", source: .board, title: "Composer: everything the terminal does", width: 1344) {
            let ws = "checkout-v2"
            let total = ComposerToken(kind: .file, label: "@web/src/cart/total.ts", attachment: Attachment(path: "/w/web/src/cart/total.ts"))
            let lines = ComposerToken(kind: .lines, label: "@tax.ts:15-24", attachment: Attachment(path: "/w/web/src/cart/tax.ts", range: AttachmentRange(from: 15, to: 24)))
            var failed = ShellRun(command: "npm test -- cart")
            failed.terminal = "shop-checkout-v2:npm"
            failed.running = false
            failed.exitCode = 1
            failed.lines = 84
            failed.tail = ["✓ 41 passed", "✗ mixed cart with discount: expected 23.79, got 23.80", "✗ discount on taxed shipping: expected 7.14, got 7.15"]
            let paste = FoldedPaste(text: (1...42).map { "line \($0)" }.joined(separator: "\n"))
            let full = composerApp { $0.stage(text: "Yes. The discount is applied after rounding in \(tokenMark) – compare with \(tokenMark) .\nKeep orderTotal() exact and round once at the end.",
                                               tokens: [total, lines], runs: [failed], pastes: [paste]) }
            let empty = composerApp { $0.stage() }
            let refs = composerApp { c in
                c.stage(text: "Look at @tot", popover: .references, references: Fixtures.referenceRows)
            }
            let shell = composerApp { $0.stage(text: "!npm test -- cart --reporter=dot") }
            let result = composerApp { $0.stage(runs: [failed]) }
            let history = composerApp { $0.stage(popover: .history, hits: Fixtures.promptHits, query: "round") }
            let memory = composerApp { $0.stage(text: "#Round half to even – accounting expects banker's rounding", popover: .memory) }
            let running = composerApp(state: SessionState.running, queued: [
                QueuedPrompt(id: "q1", text: "Then update the changelog entry for 4.2.1", after: QueueAfter.turn),
                QueuedPrompt(id: "q2", text: "Push when the tests are green", after: QueueAfter.turn),
            ]) { $0.stage(text: "Stop – use the fixtures in test/data instead") }
            /// One state: its caption, the list at the caret (drawn here, an
            /// NSPopover in the app), then the composer.
            @MainActor func state(_ caption: String, _ m: AppModel, list: Bool = false) -> some View {
                VStack(alignment: .leading, spacing: 6) {
                    Caption(caption)
                    if list {
                        ReferencePopover(composer: m.composer(for: "shop/\(ws)"))
                            .clipShape(RoundedRectangle(cornerRadius: Radius.card))
                            .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
                            .padding(.leading, Space.s6)
                    }
                    Composer().environment(m)
                }
            }
            return AnyView(HStack(alignment: .top, spacing: 32) {
                VStack(alignment: .leading, spacing: 18) {
                    state("The composer, in full use: chips, inline references, the status line", full)
                    state("Empty – the first character picks what the line is", empty)
                    state("@ – files, folders, terminals, lines", refs, list: true)
                    state("! – a shell command, the same in every harness", shell)
                    state("! result – the output goes with your next prompt", result)
                }
                .frame(width: 640)
                VStack(alignment: .leading, spacing: 18) {
                    state("↑ and ⌃R – your prompts, not the shell's", history, list: true)
                    VStack(alignment: .leading, spacing: 6) {
                        Caption("Esc Esc – rewind to an earlier prompt")
                        RewindSheet(staged: Fixtures.rewindTurns).environment(empty)
                            .clipShape(RoundedRectangle(cornerRadius: Radius.card))
                    }
                    state("While it runs – queue, steer, interrupt", running)
                    state("# – a note for the agent's memory file", memory, list: true)
                }
                .frame(width: 640)
            }
            .padding(16))
        },
        GalleryScene(id: "403-modes", source: .board, title: "⇧⇥ modes: one ring for every harness", width: 1180) {
            /// One state of the board's left column: the ring as ⇧⇥ shows it,
            /// then the mode button in a composer with the stop's edge and
            /// the mode line under it.
            @MainActor func state(_ caption: String, _ m: SessionModel) -> some View {
                VStack(alignment: .leading, spacing: 8) {
                    Caption(caption)
                    ModeRing(stops: m.stops, current: m.currentStop).padding(.leading, 14)
                    // No hints: the mode button sits where the frame draws them.
                    ComposerFrame(hints: "", stop: m.currentStop) { EmptyView() } field: {
                        Text(verbatim: "Message the agent…").foregroundStyle(Palette.dim)
                    }
                    .overlay(alignment: .bottomLeading) { StopButton(model: m).padding(.leading, 14).padding(.bottom, 11) }
                    if let line = StopRing.meaning(m.currentStop) { ModeLine(text: line) }
                }
            }
            /// Ink steps: the button and the composer's edge per stop, then the
            /// edge with focus.
            @MainActor func inkSteps() -> some View {
                let modes = [StopID.plan: "plan", StopID.ask: "default", StopID.edits: "acceptEdits", StopID.auto: "auto"]
                return Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 10) {
                    GridRow {
                        ForEach(StopRing.order, id: \.self) { id in
                            StopButton(model: Fixtures.stopModel(Fixtures.shop, "checkout-v2", harness: "claude", model: "Opus 5.5",
                                                                 options: SessionOptions(sessionId: "s1", options: Fixtures.claudeOptions.options,
                                                                                         stops: Fixtures.stops(modes, current: id), stop: id)))
                        }
                    }
                    GridRow {
                        ForEach(StopRing.order, id: \.self) { id in
                            ComposerEdgeStroke(shape: RoundedRectangle(cornerRadius: 10), stop: id, lit: false).frame(width: 86, height: 30)
                        }
                    }
                    GridRow {
                        ForEach(StopRing.order, id: \.self) { id in
                            ComposerEdgeStroke(shape: RoundedRectangle(cornerRadius: 10), stop: id, lit: true).frame(width: 86, height: 30)
                        }
                    }
                }
            }
            return AnyView(HStack(alignment: .top, spacing: 40) {
                VStack(alignment: .leading, spacing: 20) {
                    state("Claude Code · checkout-v2 · shop — ⇧⇥ from Ask to Edits",
                          Fixtures.stopModel(Fixtures.shop, "checkout-v2", harness: "claude", model: "Opus 5.5", options: Fixtures.claudeStops))
                    state("OpenCode · rss-fix · blog — the same four stops",
                          Fixtures.stopModel(Fixtures.blog, "rss-fix", harness: "opencode", model: "Sonnet 5.5", options: Fixtures.openCodeStops))
                    state("An agent that lists no plan mode",
                          Fixtures.stopModel(Fixtures.shop, "probe", harness: "other", model: "", options: Fixtures.noPlanStops))
                    state("Guarded project · infra asks for approvals",
                          Fixtures.stopModel(Fixtures.infra, "tf-upgrade", harness: "claude", model: "Opus 5.5", options: Fixtures.guardedStops))
                }
                .frame(width: 560)
                VStack(alignment: .leading, spacing: 20) {
                    Caption("Ink steps – the less sulky asks, the more ink: the button, the edge, the edge with focus")
                    inkSteps()
                    Caption("When the agent changes the mode – its line takes the mode line's slot")
                    VStack(alignment: .leading, spacing: 8) {
                        ComposerFrame(hints: "", stop: StopID.edits) { EmptyView() } field: {
                            Text(verbatim: "Message the agent…").foregroundStyle(Palette.dim)
                        }
                        .overlay(alignment: .bottomLeading) {
                            StopButton(model: Fixtures.stopModel(Fixtures.shop, "checkout-v2", harness: "claude", model: "Opus 5.5", options: Fixtures.claudeStops,
                                                                 switched: AgentSwitch(from: StopID.plan, to: StopID.edits)))
                                .padding(.leading, 14).padding(.bottom, 11)
                        }
                        AgentSwitchLine(change: AgentSwitch(from: StopID.plan, to: StopID.edits)).padding(.horizontal, 14)
                    }
                    Caption("Where else the mode shows")
                    SidebarList {
                        InboxRow(entry: Fixtures.entry(Fixtures.shop, "checkout-v2", Fixtures.checkout), stop: StopID.edits)
                        OneLineRow(state: SessionState.rateLimited, workspace: "rss-fix", project: "blog",
                                   accessory: OneLineRow.accessory(state: SessionState.running, since: Fixtures.ago(360), stop: StopID.plan))
                        OneLineRow(state: SessionState.running, workspace: "cart-tax", project: "shop",
                                   accessory: OneLineRow.accessory(state: SessionState.running, since: Fixtures.ago(120), stop: StopID.ask))
                    }
                    Caption("The plan pinned above the activity line while it runs (board 402)")
                    VStack(alignment: .leading, spacing: 6) {
                        PlanList(entries: Fixtures.plan)
                        ActivityLine(activity: .init(what: String(localized: "Running %@"), argument: "npm test", turnStarted: Fixtures.now.addingTimeInterval(-48), tools: 4,
                                                     lastOutput: Fixtures.now))
                    }
                    Caption("A markdown plan (plan mode) as its transcript row has it: collapsed, then open (never pinned)")
                    VStack(alignment: .leading, spacing: 6) {
                        PlanList(entries: [PlanEntry](), markdown: Fixtures.markdownPlan)
                        PlanList(entries: [PlanEntry](), markdown: Fixtures.markdownPlan, expanded: true)
                    }
                }
                .frame(width: 520)
            }
            .padding(16))
        },
        GalleryScene(id: "413-money", source: .board, title: "Money: the agent's facts by billing", width: 720) {
            var sub = Fixtures.checkout
            sub.cost = 1.12
            sub.costCurrency = "USD"
            return AnyView(HStack(alignment: .top, spacing: 20) {
                AgentInfo(workspace: "search-ui", session: Fixtures.searchUI, options: Fixtures.openCodeOptions)
                AgentInfo(workspace: "checkout-v2", session: sub, options: Fixtures.claudeOptions)
            }
            .background(Palette.raised)
            .padding(10))
        },
        GalleryScene(id: "411-usage", source: .board, title: "Context across workspaces: sidebar and board", width: 1440, height: 680, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, view: .board, selected: "shop/search-ui"))
        },
        GalleryScene(id: "404-attach", source: .board, title: "Attachments and the agent's commands", width: 700) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Attachments")
                ComposerFrame(hints: "/ commands · @ files · ! shell · # memory · ↑ history") {
                    HStack(spacing: 6) {
                        AttachmentChip(name: "checkout-mobile.png", how: "image · 412 KB")
                        AttachmentChip(name: "src/cart/tax.ts", how: "link")
                    }
                } field: {
                    Text(verbatim: "The totals on this screen are off by a cent. Compare with the spec.").foregroundStyle(Palette.ink)
                }
                Caption("/ lists the agent's commands")
                ComposerFrame(hints: "/ commands · @ files · ! shell · # memory · ↑ history") {
                    CommandSuggestions(prefix: "/", commands: Fixtures.agentCommands) { _ in }
                } field: {
                    Text(verbatim: "/").foregroundStyle(Palette.ink)
                }
            }.padding(16))
        },
        GalleryScene(id: "404-attach-remote", source: .board, title: "Attachments for a daemon on another machine", width: 1100) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("With a daemon on another machine: the bytes go along – or the file stays here")
                ComposerFrame(hints: "/ commands · @ files · ! shell · # memory · ↑ history") {
                    HStack(spacing: 6) {
                        AttachmentChip(name: "checkout-mobile.png", how: "image · 412 KB")
                        AttachmentChip(name: "rounding.txt", how: "embedded · 3 KB")
                        UploadChip(item: UploadScenes.item("invoice.pdf", .ready, 8_808_038), host: "devbox")
                        UploadChip(item: UploadScenes.item("dump.sql", .refused, 0, refusal: .overLimit(bytes: 431_000_000, limit: 200 << 20)), host: "devbox")
                    }
                } field: {
                    Text(verbatim: "Compare the invoice with the cart").foregroundStyle(Palette.ink)
                }
            }.padding(16))
        },
        GalleryScene(id: "404-attach-uploading", source: .board, title: "Uploading for a daemon on another machine: a thin bar and a ×", width: 1100) {
            AnyView(UploadScenes.frame(
                caption: "Uploading: image and text still go as content, everything else shows a thin bar and a ×; ↩ is allowed",
                strip: .uploading(files: 3, sent: 13_421_773, total: 28_940_698),
                items: UploadScenes.uploading))
        },
        GalleryScene(id: "404-attach-queued", source: .board, title: "↩ while uploads run: the message waits", width: 1100) {
            AnyView(UploadScenes.frame(
                caption: "↩ pressed while uploads run: the message waits, and goes out by itself when the last upload commits",
                strip: .uploading(files: 3, sent: 26_109_542, total: 28_940_698),
                items: UploadScenes.nearlyDone, queued: 0.97))
        },
        GalleryScene(id: "404-attach-failed", source: .board, title: "A failed upload and files too large: Send waits", width: 1100) {
            AnyView(UploadScenes.frame(
                caption: "Failed and too large: a failed upload keeps its place and offers Retry; the refused chip is only for what really cannot go",
                strip: .blocked(failed: 1, refused: 2),
                items: UploadScenes.failed, canSend: false))
        },
        GalleryScene(id: "405-dictation", source: .board, title: "Dictate a prompt", width: 700) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Listening")
                ComposerFrame(hints: "Listening · English · ⇧⌘D stops · ↩ stops and sends · Esc discards", listening: true, levels: [0.2, 0.5, 0.8, 0.6, 0.9, 0.4, 0.3, 0.1]) {
                    EmptyView()
                } field: {
                    TextRuns().adding("Round the tax per order and keep", Palette.ink).adding(" line items exact", Palette.dim).text
                }
            }.padding(16))
        },
        // 800 pt wide, as tall as its content.
        GalleryScene(id: "805-daemon", source: .board, title: "Settings › Daemon", width: 940) {
            AnyView(DaemonSettings(staged: Fixtures.doctor, path: ConfigPathResult(configured: Fixtures.shellPath, effective: Fixtures.shellPath))
                .environment(AppModel.staged(status: Fixtures.status, inbox: [])))
        },
        GalleryScene(id: "805-daemon-external", source: .board, title: "Settings › Daemon: an external daemon", width: 940) {
            // The daemon runs on devbox: the Editor row says why Open in Editor is off.
            var devbox = Fixtures.doctor
            (devbox.host, devbox.os, devbox.owner) = ("devbox", "linux", "manual")
            let m = AppModel.staged(status: Fixtures.status, inbox: [], system: devbox)
            m.settings.useExternalDaemon = true
            m.settings.externalSSHHost = "devbox"
            return AnyView(DaemonSettings(staged: Fixtures.doctor, path: ConfigPathResult(configured: Fixtures.shellPath, effective: Fixtures.shellPath))
                .environment(m))
        },
        GalleryScene(id: "812-board-terms", source: .board, title: "Terminals and dev servers on the board", width: 1440, height: 680, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.boardTerminals, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk))
        },
        GalleryScene(id: "501-new", source: .board, title: "New workspace: the composer creates it", width: 1328, height: 740, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, harnesses: Fixtures.harnesses)
            m.projectConfigs["shop"] = Fixtures.shopConfig
            m.harnessOptions["claude"] = Fixtures.claudeOptions
            let draft = NewWorkspaceDraft(staged: "shop", config: Fixtures.shopConfig, preview: Fixtures.newWorkspace,
                                          ports: DaemonConfig(portRange: [10070, 10999], portBlock: 10))
            draft.composer.stage(text: "Round shipping per order too, the same way as tax.")
            m.creating = draft
            return mainWindow(m)
        },
        GalleryScene(id: "501-new-agent", source: .board, title: "The Agent chip: harness, model and effort in one menu", width: 760) {
            let m = newApp()
            let draft = NewWorkspaceDraft(staged: "shop", config: Fixtures.shopConfig, preview: nil, branches: Fixtures.shopBranches, app: m)
            return AnyView(VStack(alignment: .leading, spacing: Space.s2) {
                CreatingComposer(draft: draft)
                popover { AgentMenu(draft: draft) }.padding(.leading, 400)
            }
            .padding(.vertical, Space.s4)
            .environment(m))
        },
        GalleryScene(id: "502-place", source: .board, title: "Where a new workspace works: the place chip", width: 1340) {
            let m = newApp()
            @MainActor func draft(_ place: Sulky.Place?, branch: String = "", project: String = "shop", words: String = "", preview: Workspace? = nil) -> NewWorkspaceDraft {
                let d = NewWorkspaceDraft(staged: project, config: project == "shop" ? Fixtures.shopConfig : Fixtures.notesConfig, preview: preview,
                                          branches: project == "shop" ? Fixtures.shopBranches : [], place: place, branch: branch, app: m)
                if !words.isEmpty { d.composer.stage(text: words) }
                return d
            }
            // What the dry run says for that prompt: the branch in full.
            let named = Workspace(projectId: "shop", name: "round-shipping", kind: "worktree",
                                  repos: [WorkspaceRepo(repoId: "shop/web", path: "/code/shop/round-shipping/web", branch: "sulky/round-shipping", base: "main", isWorktree: true)])
            let new = draft(nil, words: "Round shipping per order too", preview: named)
            let pick = draft(.branch)
            @MainActor func titled(_ t: String, _ v: some View) -> some View {
                VStack(alignment: .leading, spacing: Space.s1) {
                    Caption(t).padding(.horizontal, Space.s6)
                    v
                }
            }
            return AnyView(HStack(alignment: .top, spacing: 0) {
                VStack(alignment: .leading, spacing: Space.s3) {
                    titled("New branch from a base – the default with git (branching = \"new\")", CreatingComposer(draft: new))
                    popover { PlaceMenu(staged: new, list: false) }.padding(.leading, 110)
                    titled("Existing branch (branching = \"pick\"): one is open elsewhere", CreatingComposer(draft: pick))
                    popover { PlaceMenu(staged: pick, list: true, filter: "fix") }.padding(.leading, 110)
                }
                .frame(width: 670)
                VStack(alignment: .leading, spacing: Space.s3) {
                    titled("A branch that is checked out elsewhere: go there instead", CreatingComposer(draft: draft(.branch, branch: "fix/login-redirect")))
                    titled("Direct in the project folder (branching = \"direct\")", CreatingComposer(draft: draft(.direct, words: "Rename the invoice helpers")))
                    titled("A project without git: always direct", CreatingComposer(draft: draft(nil, project: "notes")))
                }
                .frame(width: 670)
            }
            .padding(.vertical, Space.s4)
            .environment(m))
        },
        GalleryScene(id: "504-direct", source: .board, title: "Direct workspaces sharing the project folder", width: 1180, height: 780, window: true) {
            let m = AppModel.staged(status: Fixtures.directStatus, inbox: Array(Fixtures.needs.prefix(2)), selected: "shop/tidy-invoice", options: Fixtures.claudeAsk,
                                    entries: Fixtures.directEntries)
            return mainWindow(m)
        },
        GalleryScene(id: "308-runs", source: .board, title: "One workspace, several runs; a title you can rename", width: 1328, height: 740, window: true) {
            var status = Fixtures.status
            status.rows[0].session = Fixtures.secondRun
            status.rows[0].approvals = []
            let m = AppModel.staged(status: status, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/checkout-v2", options: Fixtures.openCodeOptions,
                                    entries: Fixtures.secondRunEntries, harnesses: Fixtures.harnesses)
            m.session.stage(earlierRuns: [EarlierRun(session: Fixtures.firstRun, next: Fixtures.secondRun,
                                                     blocks: TranscriptBlock.blocks(Fixtures.firstRunEntries), cut: false)], more: true)
            return mainWindow(m)
        },
        GalleryScene(id: "506-create", source: .board, title: "New Project", width: 600) {
            let folders = ["shop-web", "shop-api", "shop-docs"].map { NSHomeDirectory() + "/code/\($0)" }
            let facts = [folders[0]: RepoFacts(path: folders[0], label: .git(branch: "main")), folders[1]: RepoFacts(path: folders[1], label: .git(branch: "main")),
                         folders[2]: RepoFacts(path: folders[2], label: .noGit)]
            return AnyView(NewProjectSheet(staged: "shop", folders: folders, choice: StartChoice(harness: "claude", model: "opus", mode: "default", effort: "high"),
                                           facts: facts)
                .environment(Fixtures.creating()))
        },
        GalleryScene(id: "513-archive", source: .board, title: "Archive, with refusals and Force", width: 540) {
            var status = Fixtures.status
            status.rows[3].workspace.portBase = 10080
            let m = Fixtures.creating(status)
            var ws = status.rows[3].workspace
            ws.repos = [Fixtures.repo("web", branch: "sulky/coupon-api"), Fixtures.repo("api", branch: "sulky/coupon-api", pr: 41, prState: "merged")]
            for i in ws.repos.indices { ws.repos[i].landed = true; ws.repos[i].landedBy = "pr"; ws.repos[i].prNumber = 41 }
            let checks = [ArchiveCheck(repo: "shop/web", ok: false, kind: "changes", reason: "uncommitted changes in shop/web"),
                          ArchiveCheck(repo: "shop/api", ok: true)]
            return AnyView(ArchiveSheet(staged: "shop/coupon-api", checks: checks, landed: ws, ports: DaemonConfig(portBlock: 10), deleteBranch: true)
                .environment(m))
        },
        GalleryScene(id: "516-archive-main", source: .board, title: "Archive main: the folder stays, a fresh main follows", width: 560) {
            var status = Fixtures.status
            let i = status.rows.firstIndex { $0.ref == "shop/main" }!
            status.rows[i].workspace.repos = ["web", "api"].map { WorkspaceRepo(repoId: "shop/\($0)", path: NSHomeDirectory() + "/code/shop-\($0)", base: "main", isGit: true) }
            let m = AppModel.staged(status: status, inbox: [])
            return AnyView(ArchiveSheet(staged: "shop/main", checks: [], landed: nil, ports: nil, deleteBranch: false).environment(m))
        },
        GalleryScene(id: "515-archive-many", source: .board, title: "Archive several workspaces at once", width: 600) {
            let ok = ArchiveCheck(repo: "shop/web", ok: true)
            var landedWs = Fixtures.status.rows.first { $0.ref == "shop/coupon-api" }!.workspace
            landedWs.repos = [Fixtures.repo("web", branch: "sulky/coupon-api")]
            for r in landedWs.repos.indices { landedWs.repos[r].landed = true; landedWs.repos[r].createdBranch = true }
            let entries = [
                ArchiveEntry(ref: "shop/coupon-api", title: "Coupon endpoint", checks: [ok, ArchiveCheck(repo: "shop/api", ok: true)]),
                ArchiveEntry(ref: "shop/search-ui", title: "New facet panel", checks: [ArchiveCheck(ok: true, kind: "stop", message: Message(id: "agent_stops")), ok]),
                ArchiveEntry(ref: "shop/cart-tax", title: "Tax on discounted items",
                             checks: [ArchiveCheck(ok: true, kind: "stop", midTurn: true, message: Message(id: "agent_stops_mid_turn")),
                                      ArchiveCheck(repo: "shop/web", ok: false, kind: "changes", reason: "uncommitted changes in shop/web")]),
            ]
            return AnyView(ArchiveManySheet(staged: entries, landed: ["shop/coupon-api": landedWs], deleteBranch: true)
                .environment(Fixtures.creating(Fixtures.status)))
        },
        GalleryScene(id: "519-purge-many", source: .board, title: "Purge several archives at once", width: 560) {
            let three = Array(Fixtures.shopArchived.prefix(3))
            return AnyView(PurgeManySheet(staged: three, runs: Dictionary(uniqueKeysWithValues: zip(three.map(\.id), [2, 1, 3])))
                .environment(Fixtures.creating(Fixtures.status)))
        },
        GalleryScene(id: "520-prune",source: .board, title: "Prune: report first, then apply", width: 900, height: 640) {
            let report = WorkspacePruneResult(items: [
                PruneItem(workspace: "shop/coupon-api", reason: "pull request merged"),
                PruneItem(workspace: "blog/old-banner", reason: "branch merged into base"),
                PruneItem(workspace: "shop/spike-x", reason: "never committed, unused for 21d"),
                PruneItem(workspace: "shop/search-ui", reason: "pull request merged", stops: true),
                PruneItem(workspace: "shop/cart-tax", reason: "branch merged", keep: "agent working"),
                PruneItem(workspace: "infra/promo", reason: "never committed, unused for 30d", keep: "commits not merged in web"),
            ], orphans: [NSHomeDirectory() + "/.sulky/worktrees/shop/tmp-1/web"])
            // Purge on, as board 520's lead cell draws it: its own age, count and archive lines.
            let purge = [
                PurgeItem(id: "w-checkout-v1", workspace: "shop/checkout-v1", title: "Checkout page v1", archivedAt: Fixtures.day(32, 17, 0), runs: 2,
                          branches: [PurgeBranch(repo: "shop/web", branch: "sulky/checkout-v1", state: "deleted")]),
                PurgeItem(id: "w-round-prices", workspace: "shop/round-prices", title: "Fix rounded prices", archivedAt: Fixtures.day(36, 17, 0), runs: 1,
                          branches: [PurgeBranch(repo: "shop/web", branch: "sulky/price-fix", state: "kept")]),
                PurgeItem(id: "w-cart-icons", workspace: "shop/cart-icons", title: "Cart icons", archivedAt: Fixtures.day(44, 17, 0), runs: 3,
                          branches: [PurgeBranch(repo: "shop/web", branch: "sulky/cart-icons", state: "deleted")]),
            ]
            return AnyView(PruneSheet(staged: report, purge: purge, purgeOn: true).environment(AppModel.staged(status: Fixtures.status, inbox: [])))
        },
        GalleryScene(id: "106-quit", source: .board, title: "Uninstall sulky?", width: 460) {
            AnyView(UninstallSheet().environment(AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)))
        },
        GalleryScene(id: "801-projects", source: .board, title: "Settings › Projects", width: 940, height: 640) {
            AnyView(ProjectSettings(staged: Fixtures.shopConfig, findings: Fixtures.shopFindings, options: Fixtures.claudeOptions, bases: ["docs": ""])
                .environment(AppModel.staged(status: Fixtures.status, inbox: [])))
        },
        GalleryScene(id: "803-policies", source: .board, title: "Settings › Approvals", width: 940, height: 500) {
            // Rule 2 selected, the tester's trace.
            AnyView(PolicySettings(staged: "shop", rules: Fixtures.shopRules, command: "npm test && rm -rf ~",
                                   result: PolicyTestResult(action: PolicyAction.deny, rule: 3,
                                                            trace: [RuleCheck(rule: 0, outcome: RuleOutcome.kind), RuleCheck(rule: 1, outcome: RuleOutcome.chained),
                                                                    RuleCheck(rule: 2, outcome: RuleOutcome.command), RuleCheck(rule: 3, outcome: RuleOutcome.match)]),
                                   selected: 1)
                .environment(AppModel.staged(status: Fixtures.status, inbox: [])))
        },
        GalleryScene(id: "804-notify", source: .board, title: "Settings › Notifications", width: 940) {
            AnyView(NotificationSettings().environment(AppModel.staged(status: Fixtures.status, inbox: [])))
        },
        GalleryScene(id: "807-search", source: .board, title: "Search across transcripts", width: 1328, height: 740, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Array(Fixtures.transcript.prefix(2)), diff: Fixtures.checkoutDiff)
            m.session.stage(row: Fixtures.rows[0], entries: Array(Fixtures.transcript.prefix(2)), reveal: 1, words: ["rounded"])
            m.transcriptSearch.stage(query: "rounding", hits: Fixtures.roundingHits, selected: 0)
            m.search = "rounding"
            return mainWindow(m)
        },
        GalleryScene(id: "810-activity", source: .board, title: "Activity, narrowed to a project: the tape", width: 1180, height: 500, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
            m.view = .activity
            m.scope = "shop"
            m.stagedActivity = [Fixtures.shopActivity]
            m.stagedActivityEntries = Fixtures.shopActivityEntries
            return mainWindow(m, sidebar: false)
        },
        GalleryScene(id: "811-activity-all", source: .board, title: "Activity across every project", width: 1440, height: 740, window: true) {
            // Every project's answer; blog/main sat there and has no lane.
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, view: .board)
            m.view = .activity
            m.stagedActivity = [Fixtures.shopActivity, Fixtures.blogActivity, Fixtures.infraActivity]
            m.stagedActivityEntries = Fixtures.shopActivityEntries
            return mainWindow(m)
        },
        GalleryScene(id: "412-usage-window-one", source: .board, title: "Usage window with Claude Code alone", width: 1328, height: 880, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            m.stagedUsage = Fixtures.usageData
            m.planWindows = Fixtures.planWindows
            return AnyView(UsageWindow().environment(m).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "412-usage-window-two", source: .board, title: "Usage window with two accounts: a pace chart per account and window", width: 1328, height: 1100, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            m.stagedUsage = Fixtures.usageData
            m.planWindows = Fixtures.twoAccountPlanWindows
            return AnyView(UsageWindow().environment(m).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "406-context", source: .board, title: "The context popover", width: 420) {
            AnyView(ContextPopover(workspace: "search-ui", session: Fixtures.searchUI, turns: Fixtures.history, canCompact: true))
        },
        GalleryScene(id: "808-palette", source: .board, title: "Command palette: nothing typed, centred on the window, 12 pt under the toolbar", width: 1328, height: 740, window: true) {
            // The call the card asks about ends the spine: the approval's actions come first.
            let waiting = Entry(seq: Fixtures.approvalTest.requestSeq, ts: Fixtures.ago(120), kind: "permission",
                                text: Fixtures.approvalTest.title, toolCallId: "t4", toolKind: "execute")
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Fixtures.transcript + [waiting], approvals: [Fixtures.approvalTest], diff: Fixtures.checkoutDiff)
            m.palette.stage(m, query: "")
            return paletteOver(m) { CommandPaletteView() }
        },
        GalleryScene(id: "808-palette-query", source: .board, title: "Command palette with a query: every match, grouped", width: 1328, height: 740, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Fixtures.transcript, diff: Fixtures.checkoutDiff)
            m.palette.stage(m, query: "com", hits: [Fixtures.componentHit])
            return paletteOver(m) { CommandPaletteView() }
        },
        GalleryScene(id: "212-peek", source: .board, title: "Peek and reply", width: 1000, height: 640, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", options: Fixtures.claudeAsk,
                                    entries: Fixtures.transcript, approvals: [Fixtures.approvalTest])
            m.peek.stage(Fixtures.needs[1], entries: Fixtures.searchTurn, draft: "Yes, and keep the old URL parameters as aliases")
            return mainWindow(m)
        },
        GalleryScene(id: "312-proposals", source: .board, title: "Pull request proposals: open or decline", width: 1328, height: 740, window: true) {
            mainWindow(AppModel.staged(status: Fixtures.proposalStatus, inbox: Fixtures.proposalInbox, selected: "shop/price-rules", options: Fixtures.claudeAsk,
                                       entries: Fixtures.proposalTranscript))
        },
        GalleryScene(id: "213-splits", source: .board, title: "Triage: splits, snooze, acknowledge, rules", width: 1000, height: 660, window: true) {
            let m = AppModel.staged(status: Fixtures.triageStatus, inbox: Fixtures.triage, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
            m.ruleOffer = Fixtures.npmTestOffer
            return mainWindow(m)
        },
        GalleryScene(id: "208-triage", source: .board, title: "Triage: answer, next, reply", width: 1328, height: 740, window: true) {
            let m = AppModel.staged(status: Fixtures.afterAllow, inbox: Array(Fixtures.needs.dropFirst()), selected: "shop/search-ui",
                                    entries: Fixtures.searchTurnPlain,
                                    diff: [RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "src/search/facets.tsx", added: 41, deleted: 17)], ahead: 5)])
            m.result = ResultMessage(ok: true, text: m.decisionWord(Decision.allowOnce) + ": npm test -- --watch=false", ref: "shop/checkout-v2")
            return mainWindow(m)
        },
        GalleryScene(id: "Sidebar", source: .component, title: "The real sidebar with four waiting workspaces", width: 300, height: 600, ground: Palette.sidebar) {
            let entries = ["main", "test", "probe", "test2"].enumerated().map { i, ws in
                InboxEntry(projectId: "sulky", projectName: "sulky", workspace: "sulky/\(ws)", sessionId: "s\(i)", state: SessionState.awaitingInput,
                           since: Fixtures.ago(60 * (i + 1)), harness: "claude", summary: "A long answer from the agent\nwith a second line", id: "session:s\(i)")
            }
            let rows = entries.map { e in
                BoardRow(project: Project(id: "sulky", name: "sulky"), workspace: Workspace(projectId: "sulky", name: shortName(e.workspace)),
                         session: Fixtures.session(e.sessionId, state: e.state, since: e.since))
            }
            let model = AppModel.staged(status: StatusResult(projects: [ProjectSummary(id: "sulky", name: "sulky")], rows: rows), inbox: entries)
            return AnyView(Sidebar().environment(model))
        },
    ]

    static let components: [GalleryScene] = [
        GalleryScene(id: "StateBadge", source: .component, title: "A 7 pt dot and the word in ink", width: 860) {
            AnyView(VStack(alignment: .leading, spacing: 10) {
                ForEach([SessionState.needsApproval, SessionState.error, SessionState.setupFailed, SessionState.rateLimited, SessionState.stalled,
                         SessionState.awaitingInput, SessionState.running, SessionState.starting, SessionState.external, SessionState.stopped], id: \.self) { st in
                    HStack(spacing: 24) {
                        StateBadge(state: st).frame(width: 160, alignment: .leading)
                        if let ask = StateStyle(st).ask { Text(ask) } else { Text(verbatim: "–").foregroundStyle(Palette.dim) }
                    }
                }
                Caption("Session header").padding(.top, 8)
                StateBadge(state: SessionState.needsApproval, age: "2m", variant: .header)
            }.padding(16))
        },
        GalleryScene(id: "InboxRow", source: .component, title: "Dot, ref, age; the ask on the second line", width: 720) {
            AnyView(VStack(alignment: .leading, spacing: 14) {
                Caption("First row selected; rings from 60 %")
                SidebarList {
                    SectionHead(title: "Needs you", count: 5, signal: true).padding(.top, -8)
                    ForEach(Array(Fixtures.needs.enumerated()), id: \.offset) { i, e in
                        InboxRow(entry: e, context: Fixtures.contexts[e.workspace], selected: i == 0)
                    }
                    SectionHead(title: "Working", count: 2)
                    OneLineRow(state: SessionState.running, workspace: "cart-tax", project: "shop",
                               accessory: OneLineRow.accessory(state: SessionState.running, since: Fixtures.cartTax.stateSince))
                    OneLineRow(state: SessionState.external, workspace: "dns-cleanup", project: "infra",
                               accessory: OneLineRow.accessory(state: SessionState.external, since: Fixtures.dnsCleanup.stateSince))
                }
                .frame(width: 300)
                Caption("Hover: quick actions replace the age")
                SidebarList {
                    InboxRow(entry: Fixtures.needs[0], hovered: true,
                             actions: RowActions(items: [.init(title: "Deny") {}, .init(title: "Allow", primary: true) {}]))
                    InboxRow(entry: Fixtures.needs[1], hovered: true, actions: RowActions(items: [.init(title: "Reply") {}]))
                }
                .frame(width: 300)
            }.padding(16))
        },
        GalleryScene(id: "ContextGauge", source: .component, title: "Context as a ring with numbers", width: 1000) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("In the composer's status line, before Compact")
                ForEach([("checkout-v2", "below 75 % · neutral", ContextFill(used: 34_000, size: 200_000)),
                         ("search-ui", "75–90 % · yellow ring, the percentage appears", ContextFill(used: 156_000, size: 200_000)),
                         ("tf-upgrade", "90 % and more · red ring, the label says why", ContextFill(used: 186_000, size: 200_000)),
                         ("api-v2", "1M model · the scale is in the label", ContextFill(used: 92_000, size: 1_000_000)),
                         // Fifth band: the agent reported a compaction.
                         ("rss-fix", "after compaction · says so once", ContextFill(used: 41_000, size: 200_000, compactedAt: Date(timeIntervalSince1970: TimeInterval(Fixtures.today(14, 2)))))],
                        id: \.0) { ws, note, fill in
                    HStack(spacing: 16) {
                        Text(verbatim: ws).frame(width: 110, alignment: .leading)
                        Text(verbatim: note).font(.style(.meta)).foregroundStyle(Palette.dim).frame(width: 280, alignment: .leading)
                        ContextReadout(fill: fill)
                    }
                }
                Caption("Sidebar row: a ring from 60 %, before the age; a rate-limited row shows a clock instead").padding(.top, 8)
                SidebarList {
                    InboxRow(entry: Fixtures.needs[1], context: Fixtures.contexts["shop/search-ui"])
                    InboxRow(entry: Fixtures.needs[4], context: Fixtures.contexts["infra/tf-upgrade"])
                    InboxRow(entry: Fixtures.needs[3])
                }
                .frame(width: 300)
            }.padding(16))
        },
        GalleryScene(id: "SessionHeader", source: .component, title: "Title, state, one pill", width: 860) {
            // The real chips of checkout-v2 (Branch, Run, Subagents) in a
            // narrow column: the tail folds into “+n”.
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs, selected: "shop/checkout-v2", subagents: Fixtures.subagents)
            let row = Fixtures.rows[0]
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Subscription")
                SessionHeader(workspace: "checkout-v2", project: "shop", session: Fixtures.checkout)
                    .background(Palette.window)
                Caption("API key, approvals off")
                SessionHeader(workspace: "search-ui", project: "shop",
                              session: { var s = Fixtures.searchUI; s.contextUsed = 156_000; return s }(),
                              options: SessionOptions(approvalsOff: true))
                Caption("Narrow column: the chips clip at its edge, the header keeps its width")
                SessionHeader(workspace: "checkout-v2", project: "shop", session: Fixtures.checkout, chips: { AnyView(Scenes.wideChips) })
                    .frame(width: 420)
                    .background(Palette.window)
                Caption("Narrow column with the real chips: what does not fit folds into “+n”")
                SessionHeader(workspace: "Round tax per order", project: "shop", session: Fixtures.checkout,
                              chips: { AnyView(HeaderChips(row: row).environment(m)) })
                    .environment(m)
                    .frame(width: 520)
                    .background(Palette.window)
                Caption("The pill's popover, ⌘I")
                AgentInfo(workspace: "checkout-v2", session: { var s = Fixtures.checkout; s.cost = 1.23; return s }(), options: nil)
                    .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
            }.padding(16))
        },
        GalleryScene(id: "ApprovalBar", source: .component, title: "A raised card with a signal edge; siblings for every other ask", width: 720) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Approval")
                ApprovalCard(approval: Fixtures.approvalTest, denyWithReason: {})
                Caption("Approve plan")
                ApprovalCard(approval: Fixtures.planApproval)
                Caption("Sibling ask cards: setup failed, rate limit, stalled, error, handed off")
                AskCard(state: SessionState.setupFailed, label: "Setup failed", meta: ["npm ci", "5m"],
                        code: #"npm ERR! code ERESOLVE · peer react@"^18" from @site/ui@2.1.0"#,
                        actions: [CardAction(title: "Open Setup Terminal"), CardAction(title: "Rerun Setup", key: "u", role: .primary)])
                AskCard(state: SessionState.rateLimited, label: "Rate limit", meta: ["5-hour window", "14m"],
                        text: "Resets at 14:20, in 23m. A prompt written now waits for the reset.",
                        actions: [CardAction(title: "Show Usage"), CardAction(title: "Send at Reset…", key: "p", role: .primary)])
                AskCard(state: SessionState.external, label: "Handed off", meta: ["1h"],
                        code: "cd ~/.sulky/worktrees/infra/dns-cleanup/tf && claude --resume 3f2a91c0",
                        actions: [CardAction(title: "Copy"), CardAction(title: "Reclaim", key: "R", role: .primary)])
            }.padding(16))
        },
        GalleryScene(id: "Transcript", source: .component, title: "Bubbles, the agent's words and tool kinds on the turn's spine, a subagent, the turn end; the turn folded", width: 680) {
            let blocks = TranscriptBlock.blocks(Fixtures.transcript + [
                Entry(seq: 8, ts: Fixtures.ago(125), kind: "subagent", text: "Find every caller of lineTax()", toolCallId: "sa1", spawns: "agent-1", agentStatus: "waits",
                      toolKind: "other", toolStatus: "completed"),
                Entry(seq: 9, ts: Fixtures.ago(124), kind: "tool_call", text: "Grep lineTax src/", toolCallId: "t9", parent: "sa1", subagent: "agent-1", toolKind: "search"),
                Entry(seq: 10, ts: Fixtures.ago(120), kind: "permission", text: "Run grep -rn lineTax src", toolCallId: "t10", parent: "sa1", subagent: "agent-1", toolKind: "execute"),
                Entry(seq: 11, ts: Fixtures.ago(200), kind: "turn_end", text: "end_turn"),
            ])
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Opened: every block a node on the turn's spine, the turn end its last")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(TranscriptBlock.folded(blocks, open: [TurnFold.key(end: 11): true])) { TranscriptBlockView(block: $0) }
                }
                Caption("Folded, as every finished turn shows: its work in one row; the last answer and the subagent that waits stay")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(TranscriptBlock.folded(blocks)) { TranscriptBlockView(block: $0) }
                }
            }
            .environment(\.subagentInfo, Dictionary(Fixtures.subagents.map { ($0.id, $0) }, uniquingKeysWith: { $1 }))
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "StepTrail", source: .component, title: "The turn's spine: calls, a nested subagent, output beside the line, the agent's words, the turn end", width: 680) {
            let e = TranscriptBlockTests.nested.map { e -> Entry in
                var e = e
                if e.toolCallId == "t1" { e.output = "export function lineTax(item) {\n  return round(item.price * item.rate)\n}" }
                if e.toolCallId == "s1" { e.text = "Find VAT rounding call sites" }
                if e.toolCallId == "s2" { e.text = "Read the invoice callers" }
                return e
            }
            let info: [String: Subagent] = [
                "a1": Subagent(id: "a1", task: "Find VAT rounding call sites", status: "running", startedAt: Fixtures.ago(120), tools: 9, files: ["a", "b", "c"], depth: 1),
                "a2": Subagent(id: "a2", task: "Read the invoice callers", report: "Two callers round per line: invoice.ts:12 and :40.", status: "done",
                               startedAt: Fixtures.ago(100), endedAt: Fixtures.ago(60), tools: 1, depth: 2, parent: "a1"),
            ]
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("A turn with a subagent: the spine runs on beside its branch; its own subagent folded to its report")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(TranscriptBlock.blocks(e)) { TranscriptBlockView(block: $0) }
                }
                .environment(\.subagentInfo, info)
                .environment(\.expandToolOutput, true)
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "SubagentList", source: .component, title: "The Subagents chip's list: a tree with status, time, tools and files", width: 720) {
            AnyView(SubagentsPopover(subagents: Fixtures.subagents, harness: "claude", stop: { _ in }, staged: .list)
                .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel)).padding(16))
        },
        GalleryScene(id: "ActivityLine", source: .component, title: "What the agent does now: the small mark in its key, its cursor blinking, a word that fades into the next, the green dots", width: 760) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Thinking: a joke word (with a fixed clock always the first) that fades into the next; the dots in the green of running")
                ActivityLine(activity: .init(what: String(localized: "Thinking"), thinking: true, turnStarted: Fixtures.now.addingTimeInterval(-14), tools: 3,
                                             lastOutput: Fixtures.now))
                Caption("A tool call by its kind")
                ActivityLine(activity: .init(what: String(localized: "Editing %@"), argument: "src/cart/tax.ts", turnStarted: Fixtures.now.addingTimeInterval(-62), tools: 5,
                                             contextAdded: 6000, lastOutput: Fixtures.now))
                Caption("Waiting on subagents")
                ActivityLine(activity: .init(what: String(localized: "Waiting on \(2) subagents"), turnStarted: Fixtures.now.addingTimeInterval(-160), tools: 11, lastOutput: Fixtures.now))
                Caption("Quiet for more than 3 s: the cursor stands still")
                ActivityLine(activity: .init(what: String(localized: "Running %@"), argument: "npm test -- --watch=false", turnStarted: Fixtures.now.addingTimeInterval(-112), tools: 7,
                                             lastOutput: Fixtures.now.addingTimeInterval(-12)))
                Caption("Where it stands: 14 pt under the running turn, off its spine, the dot display in the symbol column, overhanging it, with the activity text beside it")
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(TranscriptBlock.folded(TranscriptBlock.blocks(Fixtures.transcript), activity: true)) { b in
                        if case .activity(let trail) = b {
                            ActivityRow(activity: .init(what: String(localized: "Running %@"), argument: "npm test", turnStarted: Fixtures.now.addingTimeInterval(-48), tools: 4,
                                                        lastOutput: Fixtures.now), trail: trail)
                        } else {
                            TranscriptBlockView(block: b)
                        }
                    }
                }
            }
            .font(.style(.body)).padding(16))
        },
        GalleryScene(id: "Composer-ring", source: .component, title: "⇧⇥: the ring above the composer, the status line unmoved", width: 700) {
            // Room above each composer: the ring lies over what is there.
            let room = ModeRing.height + ModeRingOverlay.gap
            return AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Empty, right after ⇧⇥ from Ask to Edits")
                Composer().environment(composerApp(ring: true) { $0.stage() }).padding(.top, room)
                Caption("Three lines, right after ⇧⇥: the ring stays clear of the text")
                Composer().environment(composerApp(ring: true) {
                    $0.stage(text: "Move the rounding into orderTotal().\nKeep the line items exact.\nThen run the cart tests.")
                })
                .padding(.top, room)
                Caption("1.5 s later only the word stays; model and effort did not move")
                Composer().environment(composerApp { $0.stage() })
            }.padding(16))
        },
        GalleryScene(id: "Composer", source: .component, title: "Always docked", width: 700) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("Reply")
                ComposerFrame(hints: "/ commands · @ files · ! shell · # memory · ↑ history") { EmptyView() } field: {
                    Text(verbatim: "Message the agent…").foregroundStyle(Palette.dim)
                }
                Caption("While a turn runs: the activity line above, ↩ queues, Esc cancels the turn")
                ActivityLine(activity: .init(what: String(localized: "Running %@"), argument: "npm test", turnStarted: Fixtures.now.addingTimeInterval(-48), tools: 4, lastOutput: Fixtures.now))
                QueueList(prompts: [QueuedPrompt(id: "q1", text: "Then update the changelog.", after: QueueAfter.turn),
                                    QueuedPrompt(id: "q2", text: "Push when the tests are green.", after: QueueAfter.turn)])
                Composer().environment(composerApp(state: SessionState.running) { $0.stage() })
                Caption("Empty: the hints fade once each key was used three times")
                Composer().environment(composerApp { $0.stage() })
                Caption("Context from 75 %: yellow ring, the percentage in the numbers")
                Composer().environment(composerApp(contextUsed: 156_000) { $0.stage() })
                Caption("Context from 90 %: red ring, the label says why")
                Composer().environment(composerApp(contextUsed: 186_000) { $0.stage() })
                Caption("After a reported compaction: said once")
                Composer().environment(composerApp(contextUsed: 41_000, compactedAt: Fixtures.today(14, 2) * 1000) { $0.stage() })
                Caption("Before the agent starts: mode, model and effort where they stay once it runs")
                Composer().environment(startApp())
                Caption("Attachments")
                ComposerFrame(hints: "/ commands · @ files · ! shell") {
                    HStack(spacing: 6) {
                        AttachmentChip(name: "checkout-mobile.png", how: "image · 412 KB")
                        AttachmentChip(name: "src/cart/tax.ts", how: "link")
                        AttachmentChip(name: "~/notes/rounding.txt", how: "embedded · 3 KB")
                    }
                } field: {
                    Text(verbatim: "The totals on this screen are off by a cent. Compare with the spec.").foregroundStyle(Palette.ink)
                }
            }.padding(16))
        },
        GalleryScene(id: "EmptyStates", source: .component, title: "No projects, offline, version mismatch", width: 820) {
            AnyView(HStack(alignment: .top, spacing: 16) {
                EmptyState.noProjects {}.frame(height: 220)
                EmptyState.offline(error: "dial unix ~/.sulky/run/sulky.sock: connection refused") {}.frame(height: 220)
            }.padding(16))
        },
        GalleryScene(id: "CaughtUp", source: .component, title: "The empty inbox", width: 1040) {
            AnyView(CaughtUp(sentence: "Nothing waits for you. Three agents are working; sulky tells you when one needs you.",
                             working: [.init(key: "cart-tax", value: "Editing ", code: "src/cart/tax.ts"),
                                       .init(key: "checkout-v2", value: "Running ", code: "npm test"),
                                       .init(key: "rss-fix", value: "Resumed after the rate limit · 6m")],
                             awaySince: "13:05",
                             away: [.init(key: "Approvals answered by policy", value: "4"), .init(key: "Turns finished", value: "6"),
                                    .init(key: "coupon-api", value: "PR #41 merged · landed"), .init(key: "search-ui", value: "PR #57 opened · checks passing")],
                             next: [.init(key: "coupon-api", value: "can be pruned · Workspace › Prune…"), .init(key: "Plan usage", value: "Usage… ⌘5")])
                .frame(height: 620))
        },
        GalleryScene(id: "HelpOverlay", source: .component, title: "? shows every key over the window", width: 860, ground: Palette.sidebar) {
            AnyView(HelpOverlay(includeUnready: true).padding(16))
        },
        GalleryScene(id: "WorkspaceRow", source: .component, title: "Dot, name, the ask, one line of accessories", width: 760, ground: Palette.sidebar) {
            AnyView(VStack(alignment: .leading, spacing: 10) {
                WorkspaceRow(name: "checkout-v2", state: SessionState.needsApproval, age: "2m", askLabel: "Approve", ask: AskDetail("run a command"),
                             accessories: [.text("Opus 5.5"), .git(ahead: 3, added: 36, deleted: 7), .text(":10040")], selected: true,
                             approval: Fixtures.approvalTest)
                WorkspaceRow(name: "search-ui", state: SessionState.awaitingInput, age: "6m", askLabel: "Question",
                             ask: AskDetail("Should I also migrate the old facet filters?"),
                             accessories: [.text("OpenCode"), .money("API key $4.18"), .git(ahead: 5, added: 41, deleted: 17)],
                             context: ContextFill(used: 142_000, size: 200_000))
                WorkspaceRow(name: "cart-tax", state: SessionState.running, age: "40s", askLabel: nil, ask: AskDetail(prefix: "Editing ", code: "src/cart/tax.ts"),
                             accessories: [.text("Sonnet 5.5"), .ink("approvals off"), .text("overlaps search-ui")])
                WorkspaceRow(name: "tf-upgrade", state: SessionState.stalled, age: "12m", askLabel: "Stalled", ask: AskDetail("no output for 12m during a turn"),
                             accessories: [.text("Opus 5.5"), .git(ahead: 2, added: 120, deleted: 88), .text("186k / 200k")],
                             context: ContextFill(used: 186_000, size: 200_000))
                WorkspaceRow(name: "coupon-api", state: SessionState.stopped, age: "3d", ask: AskDetail("PR #41 merged · landed, can be pruned"), idle: true)
            }
            .frame(width: 320).padding(16))
        },
        GalleryScene(id: "ProjectRollup", source: .component, title: "No dot for a project; counts in meta", width: 700) {
            AnyView(HStack(alignment: .top, spacing: 24) {
                SidebarList {
                    SectionHead(title: "Projects").padding(.top, -8)
                    OneLineRow(state: nil, workspace: "shop", accessory: "4")
                    OneLineRow(state: nil, workspace: "blog", accessory: "3")
                    OneLineRow(state: nil, workspace: "infra", accessory: "2")
                }
                .frame(width: 260)
                ColumnHead(name: "shop", needsYou: 1, counts: ["2 waiting", "1 running", "1 overlap"])
            }.padding(16))
        },
        GalleryScene(id: "RepoStatus", source: .component, title: "Changes: branch, PR, not committed, the branch's commits", width: 640) {
            // The head of each repo (RepoStatus) inside the Changes lens.
            var status = Fixtures.status
            if let i = status.rows.firstIndex(where: { $0.ref == "shop/checkout-v2" }) {
                status.rows[i].workspace.repos[0].prNumber = 57
                status.rows[i].workspace.repos[0].prState = "draft"
                status.rows[i].workspace.repos[0].prChecks = "pending"
            }
            let diff = [RepoDiff(repo: "web", path: "/w/web",
                                 numstat: [FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3, status: "M", uncommitted: true),
                                           FileStat(path: "src/cart/tax.test.ts", added: 18, status: "A", uncommitted: true),
                                           FileStat(path: "src/cart/total.ts", added: 6, deleted: 4, status: "M"),
                                           FileStat(path: "src/cart/round.ts", deleted: 9, status: "D")], ahead: 3, behindOrigin: 1),
                        RepoDiff(repo: "api", path: "/w/api")]
            let m = AppModel.staged(status: status, inbox: [], selected: "shop/checkout-v2", diff: diff)
            m.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .changed, preview: nil)
            m.files.gitLog.stage(ref: "shop/checkout-v2", log: Fixtures.sidebarHistory)
            let row = m.row(for: "shop/checkout-v2")!
            return AnyView(ChangesLens(row: row).environment(m)
                .frame(width: 300, height: 520).background(Palette.sidebar))
        },
        GalleryScene(id: "AgentLens", source: .component, title: "Agent: by turn, newest first, a subagent under its task", width: 640) {
            // Turns 7, 5 and 3 of the agent, then a subagent's reads.
            let status = Fixtures.status
            let sub = Subagent(id: "a1", task: "Find every caller of lineTax()", status: SubagentStatus.done, tools: 9,
                               paths: ["/w/web/src/billing/invoice.ts", "/w/api/internal/order/orders.go"])
            let m = AppModel.staged(status: status, inbox: [], selected: "shop/checkout-v2", diff: Fixtures.checkoutDiff,
                                    history: Fixtures.browserHistory, subagents: [sub])
            let repos = m.row(for: "shop/checkout-v2")!.workspace.repos
            m.files.stage(ref: "shop/checkout-v2", children: [:], seen: SeenFile.list(Fixtures.browserSeen, repos: repos), lens: .agent, preview: nil)
            return AnyView(AgentLens(row: m.row(for: "shop/checkout-v2")!).environment(m)
                .frame(width: 300, height: 520).background(Palette.sidebar))
        },
        GalleryScene(id: "ModeRing", source: .component, title: "Four stops, the current one filled; struck through, locked", width: 640) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                Caption("⇧⇥ from Ask to Edits: the ring shows for 1.5 s above the mode button, then only the word stays")
                ModeRing(stops: Fixtures.claudeStops.stops, current: StopID.edits)
                StopButton(model: Fixtures.stopModel(Fixtures.shop, "checkout-v2", harness: "claude", model: "Opus 5.5", options: Fixtures.claudeStops))
                Caption("A stop the harness cannot do is struck through and skipped")
                ModeRing(stops: Fixtures.noPlanStops.stops, current: StopID.ask)
                Caption("Guarded project: ⇧⇥ moves between Plan and Ask; Edits and Auto confirm first, from the menu")
                ModeRing(stops: Fixtures.guardedStops.stops, current: StopID.ask)
                Caption("When the agent switches by itself, the foot line says who did it")
                StopButton(model: Fixtures.stopModel(Fixtures.shop, "checkout-v2", harness: "claude", model: "Opus 5.5", options: Fixtures.claudeStops,
                                                     switched: AgentSwitch(from: StopID.plan, to: StopID.edits)))
                AgentSwitchLine(change: AgentSwitch(from: StopID.plan, to: StopID.edits))
            }.padding(16))
        },
        GalleryScene(id: "ResultLine", source: .component, title: "A dot and statement – remedy", width: 700) {
            AnyView(VStack(alignment: .leading, spacing: 12) {
                // The app's own words, so the German scene says what the app says.
                ResultLine(message: ResultMessage(ok: true, text: String(localized: "allowed once") + ": npm test -- --watch=false", ref: "checkout-v2"))
                ResultLine(message: ResultMessage(ok: false, text: "uncommitted changes in web – commit first, or archive with Force"))
            }.padding(16))
        },
    ]
}
