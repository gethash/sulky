import Foundation
import SulkyKit
import Testing

/// Fetch and the forge's hints: which projects can fetch, the bases the
/// section head names once, History's hint per repo and the names of the
/// result line.
struct FetchHintsTests {
    private func repo(_ id: String, base: String = "main", branch: String = "sulky/x", host: String = "github.com",
                      behind: Int = 0, originMoved: Bool = false, branchMoved: Bool = false, git: Bool = true) -> WorkspaceRepo {
        WorkspaceRepo(repoId: id, branch: branch, base: base, isGit: git, behindOrigin: behind,
                      originMoved: originMoved, branchMoved: branchMoved, forgeHost: host)
    }

    private func workspace(_ project: String, _ repos: [WorkspaceRepo]) -> Workspace {
        Workspace(id: "\(project)/w", projectId: project, name: "w", repos: repos)
    }

    @Test func aRepoHasAnOriginByItsHostOrWhatOnlyAnOriginGives() {
        #expect(FetchHints.hasOrigin(repo("shop/web")))
        #expect(!FetchHints.hasOrigin(repo("shop/web", host: "")))
        #expect(FetchHints.hasOrigin(repo("shop/web", host: "", behind: 2)))
        #expect(FetchHints.hasOrigin(repo("shop/web", host: "", originMoved: true)))
        #expect(FetchHints.hasOrigin(repo("shop/web", host: "", branchMoved: true)))
        #expect(!FetchHints.hasOrigin(repo("shop/web", git: false)), "a folder without git has no origin")
    }

    @Test func projectsWithAnOriginKeepTheScopesOrder() {
        let ws = [workspace("blog", [repo("blog/site", host: "")]),
                  workspace("shop", [repo("shop/web", host: "")]),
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
        #expect(FetchHints.movedBases(repos) == ["main", "release"])
        #expect(FetchHints.movedBases([repo("shop/web")]).isEmpty)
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
