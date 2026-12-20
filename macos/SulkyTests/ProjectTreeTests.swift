import SulkyKit
import Testing
@testable import Sulky

/// The sidebar's tree (ProjectTreeRow): a project's most urgent state,
/// its words with counts, its facts line, and the accessory of each
/// workspace.
struct ProjectTreeTests {
    private func row(_ name: String, state: String? = nil, kind: String = "worktree", title: String = "",
                     repos: [WorkspaceRepo] = [WorkspaceRepo(repoId: "web", path: "/w/web", branch: "sulky/x", isGit: true)],
                     terminals: [TerminalInfo] = [], port: Int = 0, workspaceState: String = WorkspaceState.ready) -> BoardRow {
        BoardRow(project: Project(id: "shop", name: "shop"),
                 workspace: Workspace(id: name, projectId: "shop", name: name, kind: kind, portBase: port, state: workspaceState, repos: repos, title: title),
                 session: state.map { Session(id: "s-" + name, state: $0, stateSince: 0) },
                 terminals: terminals)
    }

    @Test func testCountsMostUrgentFirst() {
        let rows = [row("a", state: SessionState.running), row("b", state: SessionState.awaitingInput),
                    row("c", state: SessionState.needsApproval), row("d"), row("e", state: SessionState.external)]
        let r = ProjectRollup(rows: rows)
        #expect(r.state == SessionState.needsApproval, "the dot is the most urgent state's")
        #expect(r.counts.map(\.group) == [.waits, .working, .handedOff, .idle])
        #expect(r.counts.map(\.count) == [2, 1, 1, 1])
        #expect(r.words == [ProjectRollup.word(.waits, 2), ProjectRollup.word(.working, 1),
                            ProjectRollup.word(.handedOff, 1), ProjectRollup.word(.idle, 1)].joined(separator: " · "))
    }

    @Test func testIdleProjectAndFailedSetup() {
        let idle = ProjectRollup(rows: [row("a"), row("b", state: SessionState.stopped)])
        #expect(idle.state == SessionState.stopped && idle.counts.map(\.group) == [.idle] && idle.counts.first?.count == 2)
        let failed = ProjectRollup(rows: [row("a", workspaceState: WorkspaceState.error)])
        #expect(failed.state == SessionState.setupFailed && failed.counts.map(\.group) == [.waits])
        #expect(ProjectRollup(rows: []).state == nil && ProjectRollup(rows: []).words.isEmpty)
    }

    @Test func testFactsLine() {
        var pr = WorkspaceRepo(repoId: "web", path: "/w/web", branch: "sulky/a", isGit: true)
        pr.prNumber = 57
        pr.prState = "open"
        var merged = pr
        merged.prNumber = 41
        merged.prState = "merged"
        let rows = [row("a", repos: [pr], terminals: [TerminalInfo(id: "t", name: "run", running: true)], port: 10040),
                    row("b", repos: [merged])]
        let r = ProjectRollup(rows: rows)
        #expect(r.pullRequests == 1 && r.devServers == [10040] && !r.noGit)
        #expect(r.facts == String(localized: "PR \(1)") + " · run :10040")
        let plain = ProjectRollup(rows: [row("a", repos: [WorkspaceRepo(repoId: "notes", path: "/w/notes")])])
        #expect(plain.noGit && plain.facts == String(localized: "no git"))
    }

    /// Board 10d: what the folder (main) is doing leads the line.
    @Test func testFactsLineLeadsWithTheFolder() {
        func folder(_ changed: Int, branches: [String] = ["main"]) -> BoardRow {
            row("main", kind: "main", repos: branches.enumerated().map {
                WorkspaceRepo(repoId: "r\($0.offset)", path: "/w/\($0.offset)", branch: $0.element, isGit: true, changed: changed)
            })
        }
        var pr = WorkspaceRepo(repoId: "web", path: "/w/web", branch: "sulky/a", isGit: true)
        pr.prNumber = 57
        pr.prState = "open"
        let a = row("a", repos: [pr], terminals: [TerminalInfo(id: "t", name: "run", running: true)], port: 10040)
        let on = { (b: String) in String(localized: "on \(b)") }
        #expect(ProjectRollup(rows: [folder(3), a]).facts
                == on("main") + " · " + String(localized: "\(3) changed") + " · " + String(localized: "PR \(1)") + " · run :10040")
        #expect(ProjectRollup(rows: [folder(0)]).facts == on("main") + " · " + String(localized: "clean"))
        #expect(ProjectRollup(rows: [folder(0, branches: ["feature/vpc"])]).facts == on("feature/vpc") + " · " + String(localized: "clean"))
        // Two repos on different branches are counted; their changed files add up.
        #expect(ProjectRollup(rows: [folder(2, branches: ["main", "dev"])]).facts
                == String(localized: "on \(2) branches") + " · " + String(localized: "\(4) changed"))
        // Without a main workspace, or without git there, the line has nothing on the folder.
        #expect(ProjectRollup(rows: [a]).facts == String(localized: "PR \(1)") + " · run :10040")
        let plain = ProjectRollup(rows: [row("main", kind: "main", repos: [WorkspaceRepo(repoId: "notes", path: "/w/notes")])])
        #expect(plain.facts == String(localized: "no git"))
    }

    @Test func testTheFolderIsYourFolder() {
        #expect(row("main", kind: "main").workspace.displayTitle == String(localized: "Your folder"))
        // Whatever title main carries, one name everywhere.
        #expect(row("main", kind: "main", title: "Old title").workspace.displayTitle == String(localized: "Your folder"))
    }

    @Test func testAccessory() {
        #expect(ProjectRollup.accessory(row("a", state: SessionState.needsApproval)) == String(localized: StateStyle(SessionState.needsApproval).word))
        #expect(ProjectRollup.accessory(row("a", state: SessionState.running)).hasPrefix(String(localized: StateStyle(SessionState.running).word)))
        #expect(ProjectRollup.accessory(row("a")) == String(localized: "idle"))
        var landed = WorkspaceRepo(repoId: "web", path: "/w/web", branch: "sulky/a", isGit: true)
        landed.landed = true
        // A fresh branch is its base: nothing of its own landed.
        #expect(ProjectRollup.accessory(row("a", repos: [landed])) == String(localized: "idle"))
        landed.ownCommits = true
        #expect(ProjectRollup.accessory(row("a", repos: [landed])) == String(localized: "landed"))
        #expect(ProjectRollup.accessory(row("main", kind: "main", repos: [landed])) == String(localized: "idle"), "your checkout never lands")
    }

    @Test func testTitleFallsBackToName() {
        #expect(row("round-tax", title: "Round tax per order").workspace.displayTitle == "Round tax per order")
        #expect(row("round-tax").workspace.displayTitle == "round-tax")
    }
}
