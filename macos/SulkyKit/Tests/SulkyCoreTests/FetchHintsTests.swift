import Foundation
import SulkyKit
import Testing

/// Fetch and the forge's hints: which projects can fetch, the bases the
/// section head names once, History's hint per repo and the names of the
/// result line.
struct FetchHintsTests {
    private func repo(_ id: String, base: String = "main", branch: String = "sulky/x", host: String = "github.com",
                      behind: Int = 0, originMoved: Bool = false, branchMoved: Bool = false, git: Bool = true,
                      origin: Bool = true, originNew: Int = 0, branchNew: Int = 0) -> WorkspaceRepo {
        WorkspaceRepo(repoId: id, branch: branch, base: base, isGit: git, behindOrigin: behind,
                      originMoved: originMoved, branchMoved: branchMoved, originNew: originNew, branchNew: branchNew,
                      hasOrigin: origin, forgeHost: host)
    }

    private func workspace(_ project: String, _ repos: [WorkspaceRepo]) -> Workspace {
        Workspace(id: "\(project)/w", projectId: project, name: "w", repos: repos)
    }

    @Test func aRepoHasAnOriginAsTheDaemonSays() {
        #expect(FetchHints.hasOrigin(repo("shop/web")))
        #expect(FetchHints.hasOrigin(repo("shop/web", host: "")), "a local-path origin names no host")
        #expect(!FetchHints.hasOrigin(repo("shop/web", origin: false)))
        #expect(!FetchHints.hasOrigin(repo("shop/web", git: false)), "a folder without git has no origin")
    }

    @Test func projectsWithAnOriginKeepTheScopesOrder() {
        let ws = [workspace("blog", [repo("blog/site", origin: false)]),
                  workspace("shop", [repo("shop/web", origin: false)]),
                  workspace("shop", [repo("shop/api")]),
                  workspace("infra", [repo("infra/tf")])]
        #expect(FetchHints.projectsWithOrigin(ws, among: ["infra", "blog", "shop"]) == ["infra", "shop"])
        #expect(FetchHints.projectsWithOrigin(ws, among: ["blog"]) == [])
        #expect(FetchHints.projectsWithOrigin([], among: ["shop"]) == [])
    }

    @Test func movedBasesStandOncePerBase() {
        let repos = [repo("shop/web", originMoved: true), repo("shop/api", originMoved: true),
                     repo("shop/docs", base: "release", originMoved: true), repo("shop/x", base: "dev"),
                     repo("shop/y", base: "", originMoved: true)]
        #expect(FetchHints.movedBases(repos).map(\.base) == ["main", "release"])
        #expect(FetchHints.movedBases([repo("shop/web")]).isEmpty)
    }

    @Test func theCountIsCappedAtNinetyNinePlus() {
        #expect(FetchHints.NewCommits(0) == .unknown, "0 is not read yet")
        #expect(FetchHints.NewCommits(-1) == .unknown)
        #expect(FetchHints.NewCommits(1) == .few(1))
        #expect(FetchHints.NewCommits(99) == .few(99))
        #expect(FetchHints.NewCommits(100) == .many)
        #expect(FetchHints.NewCommits(4000) == .many)
        #expect(!FetchHints.NewCommits(0).isKnown && FetchHints.NewCommits(7).isKnown)
    }

    @Test func aBaseCountsItsReposCommits() {
        let one = FetchHints.movedBases([repo("shop/web", originMoved: true, originNew: 3)])
        #expect(one == [.init(base: "main", count: .few(3))])
        let two = [repo("shop/web", originMoved: true, originNew: 3), repo("shop/api", originMoved: true, originNew: 2),
                   repo("shop/docs", base: "release", originMoved: true, originNew: 1)]
        #expect(FetchHints.movedBases(two) == [.init(base: "main", count: .few(5)), .init(base: "release", count: .few(1))])
        let unread = [repo("shop/web", originMoved: true, originNew: 3), repo("shop/api", originMoved: true)]
        #expect(FetchHints.movedBases(unread) == [.init(base: "main", count: .unknown)], "a repo not read yet leaves the count out")
        let unreadFirst = [repo("shop/web", originMoved: true), repo("shop/api", originMoved: true, originNew: 3)]
        #expect(FetchHints.movedBases(unreadFirst) == [.init(base: "main", count: .unknown)])
        let big = [repo("shop/web", originMoved: true, originNew: 60), repo("shop/api", originMoved: true, originNew: 60)]
        #expect(FetchHints.movedBases(big) == [.init(base: "main", count: .many)])
        #expect(FetchHints.movedBases([repo("shop/web", originNew: 3)]).isEmpty, "a count without the hint says nothing")
        let workspaces = [repo("shop/web", originMoved: true, originNew: 3), repo("shop/web", originMoved: true, originNew: 3),
                          repo("shop/api", originMoved: true, originNew: 2)]
        #expect(FetchHints.movedBases(workspaces) == [.init(base: "main", count: .few(5))],
                "two workspaces of one repo share its origin/main: counted once")
    }

    @Test func theCountsOfHistoryAndTheStateCell() {
        let both = FetchHints.hint(repo("shop/web", branch: "sulky/x", originMoved: true, branchMoved: true, originNew: 3, branchNew: 120))
        #expect(both == .init(movedBase: "main", movedBaseNew: .few(3), movedBranch: "sulky/x", movedBranchNew: .many))
        let stale = FetchHints.hint(repo("shop/web", originNew: 3, branchNew: 2))
        #expect(!stale.isUp && stale.movedBaseNew == .unknown && stale.movedBranchNew == .unknown)
        #expect(FetchHints.branchNew(repo("shop/web", branchMoved: true, branchNew: 2)) == .few(2))
        #expect(FetchHints.branchNew(repo("shop/web", branchMoved: true)) == .unknown)
        #expect(FetchHints.branchNew(repo("shop/web", branchNew: 2)) == .unknown, "only while the branch moved")
    }

    @Test func aCountStaysInOnePiece() {
        #expect(FetchHints.unbreakable("3 new commits") == "3\u{00A0}new\u{00A0}commits")
        #expect(FetchHints.tail("3 new commits") == " ·\u{00A0}3\u{00A0}new\u{00A0}commits")
    }

    @Test func historysHintIsPerRepo() {
        #expect(!FetchHints.hint(repo("shop/web")).isUp)
        #expect(FetchHints.hint(repo("shop/web", originMoved: true)) == .init(movedBase: "main", movedBranch: nil))
        let both = FetchHints.hint(repo("shop/web", branch: "sulky/checkout-v2", originMoved: true, branchMoved: true))
        #expect(both == .init(movedBase: "main", movedBranch: "sulky/checkout-v2"))
        #expect(both.isUp)
        #expect(!FetchHints.hint(repo("shop/web", branch: "", branchMoved: true)).isUp, "no branch to name")
    }

    @Test func theResultNamesReposOfOneProjectAndProjectsOfSeveral() {
        #expect(FetchHints.fetchedNames([("shop", ["shop/web", "shop/api"])]) == ["web", "api"])
        #expect(FetchHints.fetchedNames([("shop", ["shop/web"]), ("blog", [])]) == ["web"], "a project that fetched nothing is no reason to name projects")
        #expect(FetchHints.fetchedNames([("shop", ["shop/web", "shop/api"]), ("blog", ["blog/site"])]) == ["shop", "blog"])
        #expect(FetchHints.fetchedNames([("shop", [])]).isEmpty)
    }
}
