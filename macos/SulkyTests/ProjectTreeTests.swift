import Foundation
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

    /// The tree lists main only with a session; the counts name only what
    /// it lists (issue #76).
    @Test func testFolderWithoutSessionIsNotCounted() {
        let folder = ProjectRollup(rows: [row("main", kind: "main")])
        #expect(folder.counts.isEmpty && folder.words.isEmpty)
        #expect(folder.state == SessionState.stopped && folder.folder != nil)
        let both = ProjectRollup(rows: [row("main", kind: "main"), row("a", state: SessionState.running)])
        #expect(both.words == ProjectRollup.word(.working, 1))
        let talking = ProjectRollup(rows: [row("main", state: SessionState.stopped, kind: "main")])
        #expect(talking.words == ProjectRollup.word(.idle, 1))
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

    /// Board 205: what the folder (main) is doing leads the line.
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
        // “idle” is gone from workspace rows: a resting row with nothing to
        // say (and no known time) says nothing.
        #expect(ProjectRollup.accessory(row("a")) == "")
        #expect(ProjectRollup.accessory(row("a", state: SessionState.stopped)) == "")
        var landed = WorkspaceRepo(repoId: "web", path: "/w/web", branch: "sulky/a", isGit: true)
        landed.landed = true
        // A fresh branch is its base: nothing of its own landed.
        #expect(ProjectRollup.accessory(row("a", repos: [landed])) == "")
        landed.ownCommits = true
        #expect(ProjectRollup.accessory(row("a", repos: [landed])) == String(localized: "landed"))
        #expect(ProjectRollup.accessory(row("main", kind: "main", repos: [landed])) == "", "your checkout never lands")
    }

    /// One accessory by priority (D10): overlaps, the pull request with its
    /// dot, the diff with its age, the age alone.
    @Test func testAccessoryPriority() {
        let now = Date(timeIntervalSince1970: 2_000_000_000)
        let since = (Int(now.timeIntervalSince1970) - 3 * 3600) * 1000
        var repo = WorkspaceRepo(repoId: "web", path: "/w/web", branch: "sulky/a", isGit: true)
        repo.added = 212
        repo.deleted = 40
        func resting(_ repos: [WorkspaceRepo]) -> BoardRow {
            var r = row("a", repos: repos)
            r.workspace.stateSince = since
            return r
        }
        let age3h = age(since: since, now: now)
        let diff = ProjectRollup.treeAccessory(resting([repo]), now: now)
        #expect(diff.added == 212 && diff.deleted == 40 && diff.dot == nil)
        #expect(diff.plain == "+212 −40 · " + age3h)

        repo.prNumber = 44
        repo.prState = "open"
        repo.prChecks = "failure"
        let pr = ProjectRollup.treeAccessory(resting([repo]), now: now)
        #expect(pr.dot == .failing && pr.text == "#44" && pr.plain == "#44", "the number, a red dot, no coloured text")
        repo.prChecks = "pending"
        #expect(ProjectRollup.treeAccessory(resting([repo]), now: now).dot == .pending)
        repo.prChecks = "success"
        #expect(ProjectRollup.treeAccessory(resting([repo]), now: now).dot == .passing)
        #expect(pr.spoken.contains("44") && ProjectRollup.treeAccessory(resting([repo]), now: now).spoken.contains(RowFact.Checks.passing.words ?? "?"))

        let overlap = ProjectRollup.treeAccessory(resting([repo]), overlaps: 2, now: now)
        #expect(overlap.plain == String(localized: "overlaps \(2)") && overlap.dot == nil, "overlaps come before the pull request")

        var merged = repo
        merged.prState = "merged"
        merged.added = 0
        merged.deleted = 0
        #expect(ProjectRollup.accessory(resting([merged]), now: now) == age3h, "a merged pull request is no fact; the age alone is left")

        // Waiting and working rows keep their words before any git fact.
        var waiting = row("w", state: SessionState.needsApproval, repos: [repo])
        waiting.workspace.stateSince = since
        #expect(ProjectRollup.accessory(waiting, overlaps: 3, now: now) == String(localized: StateStyle(SessionState.needsApproval).word))
    }

    @Test func testRestingRowIsSpokenAsResting() {
        let now = Date(timeIntervalSince1970: 2_000_000_000)
        var r = row("a")
        r.workspace.stateSince = (Int(now.timeIntervalSince1970) - 7200) * 1000
        let spoken = ProjectRollup.treeAccessory(r, now: now).spoken
        #expect(spoken.hasPrefix(String(localized: "resting")) && spoken.contains(spokenAge(since: r.workspace.stateSince, now: now)))
    }

    /// Seven days without activity dim the title; any later fact keeps it lit.
    @Test func testStale() {
        let now = Date(timeIntervalSince1970: 2_000_000_000)
        func ms(daysAgo: Double) -> Int { Int((now.timeIntervalSince1970 - daysAgo * 86400) * 1000) }
        var r = row("a", state: SessionState.stopped)
        r.workspace.createdAt = ms(daysAgo: 30)
        r.workspace.stateSince = ms(daysAgo: 12)
        r.session?.stateSince = ms(daysAgo: 9)
        #expect(ProjectRollup.isStale(r, now: now))
        r.session?.endedAt = ms(daysAgo: 1)
        #expect(!ProjectRollup.isStale(r, now: now), "the session's end counts")
        r.session?.endedAt = 0
        r.workspace.repos[0].prSince = ms(daysAgo: 2)
        #expect(!ProjectRollup.isStale(r, now: now), "a pull request's change counts")
        #expect(ProjectRollup.lastActivity(of: r) == ms(daysAgo: 2))
        // Nothing known is not old.
        #expect(!ProjectRollup.isStale(row("b"), now: now))
    }

    /// View › Show Summaries: the ask while it waits, else the last summary.
    @Test func testSummary() {
        var running = row("a", state: SessionState.running)
        running.session?.lastSummary = "⚙ Editing cart/tax.ts · 6 files so far\nsecond line"
        #expect(ProjectRollup.summary(of: running, inbox: []) == "Editing cart/tax.ts · 6 files so far")
        var resting = row("b", state: SessionState.stopped)
        resting.session?.lastSummary = "Rounded prices per line item"
        #expect(ProjectRollup.summary(of: resting, inbox: []) == "Rounded prices per line item")
        #expect(ProjectRollup.summary(of: row("c", state: SessionState.running), inbox: []) == nil, "nothing to say: one line")
        #expect(ProjectRollup.summary(of: row("d"), inbox: []) == nil)
        var handed = row("e", state: SessionState.external)
        handed.session?.lastSummary = "stale words"
        #expect(ProjectRollup.summary(of: handed, inbox: []) == nil, "a handed-off session shows no summary")
        var asking = row("f", state: SessionState.awaitingInput)
        asking.session?.lastSummary = "Which banner copy to keep?"
        let line = ProjectRollup.summary(of: asking, inbox: []) ?? ""
        let label = StateStyle(SessionState.awaitingInput).ask.map { String(localized: $0) } ?? "?"
        #expect(line.hasPrefix(label), "a waiting row shows its ask: \(line)")
    }

    @Test func testTitleFallsBackToName() {
        #expect(row("round-tax", title: "Round tax per order").workspace.displayTitle == "Round tax per order")
        #expect(row("round-tax").workspace.displayTitle == "round-tax")
    }
}
