import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Git across every project: the sections, their facts in
/// words and the forges in the foot.
@MainActor
struct GitAcrossTests {
    private func ws(_ project: String, _ name: String, _ repos: [WorkspaceRepo]) -> Workspace {
        Workspace(projectId: project, name: name, kind: "worktree", repos: repos)
    }

    private func repo(_ id: String = "web", ahead: Int = 0, origin: Int = 0, added: Int = 0, landed: Bool = false, host: String = "github.com") -> WorkspaceRepo {
        var r = WorkspaceRepo(repoId: id, branch: "sulky/x", base: "main", isWorktree: true, ahead: ahead, behindOrigin: origin, added: added,
                              landed: landed, ownCommits: landed)
        r.isGit = true
        r.forgeHost = host
        r.hasOrigin = !host.isEmpty
        return r
    }

    /// The workspace count, then only the non-zero facts, overlaps and
    /// behind before landed; a workspace counts once however many repos.
    @Test func testFacts() {
        let conflicts = ["shop/a": [Conflict(with: "shop/b", repo: "web", files: ["x.ts"])],
                         "shop/b": [Conflict(with: "shop/a", repo: "web", files: ["x.ts"])]]
        let lines = ProjectGit.lines(workspaces: [
            ws("shop", "a", [repo(ahead: 1, added: 3), repo("api", ahead: 2)]),
            ws("shop", "b", [repo(ahead: 1)]),
            ws("shop", "c", [repo(origin: 2)]),
            ws("shop", "d", [repo("api", landed: true)]),
        ], orphans: [], conflicts: conflicts)
        let facts = GitAcross.Facts(lines)
        #expect(facts == GitAcross.Facts(workspaces: 4, overlap: 2, behind: 1, landed: 1))
        #expect(facts.words == "4 workspaces · 2 overlap · 1 behind · 1 landed")
        #expect(GitAcross.Facts(workspaces: 2).words == "2 workspaces")
    }

    /// Sections in the projects' order; a failed load keeps its section
    /// with the error, a project without a workspace with a branch and one
    /// not answered yet have none.
    @Test func testSections() {
        let projects = ["shop", "blog", "notes", "infra", "wiki"].map { ProjectSummary(id: $0, name: $0) }
        let loads: [String: GitAcross.Load] = [
            "infra": .workspaces([ws("infra", "tf", [repo("infra")])]),
            "shop": .workspaces([ws("shop", "a", [repo()]), ws("shop", "b", [repo(origin: 1)])]),
            "blog": .failed("connection refused"),
            "notes": .workspaces([]),
        ]
        let s = GitAcross.sections(projects: projects, loads: loads, conflicts: [:])
        #expect(s.map(\.id) == ["shop", "blog", "infra"])
        #expect(s[0].lines.map(\.workspace) == ["b", "a"])
        #expect(s[1].failure == "connection refused" && s[1].lines.isEmpty)
    }

    /// The forge's hints (Fetch, board 40c): a sections' Fetch button needs a
    /// repo with an origin; “branch moved” is a state per row that ranks
    /// with behind (after overlaps), the plain counts stay.
    @Test func testFetchHints() {
        var moved = repo("api")
        moved.branchMoved = true
        let wss = [ws("shop", "a", [repo(ahead: 1)]), ws("shop", "b", [moved]), ws("shop", "c", [repo(ahead: 1, host: "")])]
        let lines = ProjectGit.lines(workspaces: wss, orphans: [], conflicts: [:])
        #expect(lines.map(\.workspace) == ["b", "a", "c"], "branch moved ranks first without overlaps")
        #expect(ProjectGit.state(of: lines[0]) == .branchMoved)
        #expect(ProjectGit.state(of: lines[1]) == .ahead)
        let loads: [String: GitAcross.Load] = ["shop": .workspaces(wss), "blog": .workspaces([ws("blog", "x", [repo(host: "")])])]
        let s = GitAcross.sections(projects: ["shop", "blog"].map { ProjectSummary(id: $0, name: $0) }, loads: loads, conflicts: [:])
        #expect(s.map(\.hasOrigin) == [true, false])
    }

    /// The words of the hints with their counts; the count stays in one
    /// piece and the “·” hangs on it, so a narrow row wraps before the “·”.
    @Test func testFetchWords() {
        let nb = "\u{00A0}"
        #expect(FetchWords.moved("main", .unknown) == "origin/main moved")
        #expect(FetchWords.moved("main", .few(3)) == "origin/main moved ·\(nb)3\(nb)new\(nb)commits")
        #expect(FetchWords.moved("main", .few(1)) == "origin/main moved ·\(nb)1\(nb)new\(nb)commit")
        #expect(FetchWords.moved("main", .many) == "origin/main moved ·\(nb)99+\(nb)new\(nb)commits")
        #expect(FetchWords.movedSpoken("main", .few(3)) == "origin main has moved, 3 new commits")
        #expect(FetchWords.movedSpoken("main", .many) == "origin main has moved, more than 99 new commits")
        #expect(FetchWords.movedSpoken("sulky/x", .unknown) == "origin sulky x has moved")
        #expect(FetchWords.branchHas("sulky/x", .unknown) == "origin/sulky/x has new commits")
        #expect(FetchWords.branchHas("sulky/x", .few(2)) == "origin/sulky/x has\(nb)2\(nb)new\(nb)commits")
        #expect(FetchWords.branchHas("sulky/x", .few(1)) == "origin/sulky/x has\(nb)1\(nb)new\(nb)commit")
        #expect(FetchWords.branchHasSpoken("sulky/x", .few(2)) == "origin sulky x has\(nb)2\(nb)new\(nb)commits")
        #expect(FetchWords.branchFetchFirst("sulky/x", .unknown) == "origin/sulky/x has new commits – fetch first")
        #expect(FetchWords.branchFetchFirst("sulky/x", .few(2)) == "origin/sulky/x has\(nb)2\(nb)new\(nb)commits – fetch first")
        #expect(FetchWords.branchState(.unknown) == "branch moved")
        #expect(FetchWords.branchState(.few(2)) == "branch moved ·\(nb)2\(nb)new")
        #expect(FetchWords.branchState(.many) == "branch moved ·\(nb)99+\(nb)new")
        #expect(FetchWords.branchStateSpoken(.few(2)) == "branch moved, 2 new commits")
        #expect(FetchWords.branchStateSpoken(.unknown) == "branch moved, the pull request's branch has new commits")
    }

    /// The Push sheet names a branch's commits like the section head: added
    /// up over its repos, left out while one has not been read.
    @Test func testPushSheetCount() {
        var a = repo("api"), b = repo("web")
        a.branchNew = 2
        b.branchNew = 3
        #expect(PushSheet.newCommits([a, b]) == .few(5))
        b.branchNew = 0
        #expect(PushSheet.newCommits([a, b]) == .unknown)
        #expect(PushSheet.newCommits([]) == .unknown)
    }

    /// A branch row with a count: the cell says “branch moved · 2 new”.
    @Test func testBranchMovedCountInTheState() {
        var moved = repo("api")
        moved.branchMoved = true
        moved.branchNew = 2
        #expect(FetchHints.branchNew(moved) == .few(2))
        let lines = ProjectGit.lines(workspaces: [ws("shop", "b", [moved])], orphans: [], conflicts: [:])
        #expect(ProjectGit.state(of: lines[0]) == .branchMoved)
    }

    /// Each forge account carries when it last answered: “, checked 40s
    /// ago” after the account, none for one that has not answered or has
    /// no token; VoiceOver gets the units spelled out.
    @Test func testForgeChecked() {
        let nowMs = Int(Date().timeIntervalSince1970 * 1000)
        let fresh = ForgeAccount(forge: "github", apiUrl: "https://api.github.com", hosts: ["github.com"], tokenSource: "keychain", user: "octo-dev", checkedAt: nowMs - 40_000)
        let silent = ForgeAccount(forge: "gitlab", host: "gitlab.example.com", hosts: ["gitlab.example.com"], tokenSource: "keychain", user: "octo")
        let tokenless = ForgeAccount(forge: "forgejo", host: "code.example.org", hosts: ["code.example.org"], checkedAt: nowMs - 40_000)
        let failed = ForgeAccount(forge: "gitlab", host: "gl.example.com", hosts: ["gl.example.com"], tokenSource: "keychain", user: "octo", error: "HTTP 500", checkedAt: nowMs - 40_000)
        #expect(ProjectGit.forgeChecked(fresh).hasPrefix(", checked 4") && ProjectGit.forgeChecked(fresh).hasSuffix("s ago"))
        #expect(ProjectGit.forgeChecked(fresh, spoken: true).contains(" seconds ago"))
        #expect(ProjectGit.forgeChecked(silent).isEmpty)
        #expect(ProjectGit.forgeChecked(tokenless).isEmpty)
        #expect(ProjectGit.forgeChecked(failed).isEmpty)
        let f = ForgeStatusResult(name: "github", forges: [fresh, silent])
        let notes = ProjectGit.forgeNotes(f)
        #expect(notes.count == 2)
        #expect(notes[0].hasPrefix("forge github.com as octo-dev, checked "))
        #expect(notes[1] == "forge gitlab.example.com as octo")
        #expect(GitAcross.forgeNotes([(name: "shop", forge: f, hosts: [])])[0].hasPrefix("forge github.com as octo-dev (shop), checked "))
    }

    /// Each account once, with the projects it serves; “forge” leads only
    /// the first account named by its user.
    @Test func testForgeNotes() {
        let accounts = ForgeStatusResult(name: "github", forges: [
            ForgeAccount(forge: "github", apiUrl: "https://api.github.com", hosts: ["github.com"], tokenSource: "keychain", user: "octo-dev"),
            ForgeAccount(forge: "gitlab", host: "gitlab.example.com", hosts: ["gitlab.example.com"], tokenSource: "keychain", user: "octo"),
            ForgeAccount(forge: "forgejo", host: "code.example.org", hosts: ["code.example.org"]),
        ])
        let notes = GitAcross.forgeNotes([
            (name: "shop", forge: accounts, hosts: ["github.com"]),
            (name: "blog", forge: accounts, hosts: ["github.com"]),
            (name: "infra", forge: accounts, hosts: ["gitlab.example.com", "code.example.org"]),
        ])
        #expect(notes == ["forge github.com as octo-dev (shop, blog)", "gitlab.example.com as octo (infra)",
                          "no token for code.example.org – Settings › Harnesses › Accounts (infra)"],
                "an account that has not answered shows no time")
    }
}
