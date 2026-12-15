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
        #expect(GitSectionHead.moved(["main", "release"]) == "origin/main moved · origin/release moved")
        #expect(GitSectionHead.movedSpoken(["sulky/x"]) == "origin sulky x has moved")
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
                          "no token for code.example.org – Settings › Harnesses › Accounts (infra)"])
    }
}
