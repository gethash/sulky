import SulkyKit
import SwiftUI
@testable import Sulky

/// Fetch and origin moved (board 40c): the Git view's section head with
/// its hint and Fetch button beside History's head with its hint row, and
/// the result line under them, state by state.
extension Scenes {
    /// shop's Git with the forge's hints: web's base moved, and/or the
    /// pull request's branch of checkout-v2 has new commits. Every repo
    /// has an origin on GitHub, so each section head has its Fetch button.
    static func fetchGit(originMoved: Bool = false, branchMoved: Bool = false) -> ProjectGitData {
        var data = Fixtures.shopGit
        for w in data.workspaces.indices {
            for r in data.workspaces[w].repos.indices {
                data.workspaces[w].repos[r].isGit = true
                data.workspaces[w].repos[r].forgeHost = "github.com"
                data.workspaces[w].repos[r].hasOrigin = true
                data.workspaces[w].repos[r].forge = ForgeType.github
                data.workspaces[w].repos[r].originMoved = originMoved && data.workspaces[w].repos[r].base == "main"
            }
        }
        if branchMoved, let i = data.workspaces.firstIndex(where: { $0.name == "checkout-v2" }) { data.workspaces[i].repos[0].branchMoved = true }
        return data
    }

    /// The window on shop's Git with the hints, `fetching` while a fetch
    /// runs and the result line it shows.
    static func fetchGitModel(originMoved: Bool = false, branchMoved: Bool = false, fetching: Bool = false, result: ResultMessage? = nil) -> AppModel {
        // No overlaps: the table has the room, as board 40c's cells do.
        var status = Fixtures.status
        status.gitCheckedAt = Fixtures.ago(20)
        let m = AppModel.staged(status: status, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
        m.view = .git
        m.scope = "shop"
        m.stagedGit = fetchGit(originMoved: originMoved, branchMoved: branchMoved)
        if fetching { m.fetching = ["shop"] }
        m.result = result
        return m
    }

    /// checkout-v2's History head with the same hints on its web repo.
    static func fetchHistoryApp(originMoved: Bool = false, branchMoved: Bool = false, fetching: Bool = false) -> AppModel {
        let m = sidebarApp(running: true, originMoved: originMoved, branchMoved: branchMoved)
        if fetching { m.fetching = ["shop"] }
        return m
    }

    static let fetchScenes: [GalleryScene] = [
        GalleryScene(id: "40c-fetch", source: .board, title: "Fetch and origin moved: every state", width: 1220, height: 2900) {
            @MainActor func cell(_ title: String, _ git: AppModel, _ history: AppModel) -> some View {
                VStack(alignment: .leading, spacing: Space.s2) {
                    Caption(title)
                    HStack(alignment: .top, spacing: Space.s4) {
                        VStack(spacing: 0) {
                            GitView().environment(git).frame(width: 860, height: 330)
                            if let r = git.result { ResultLine(message: r).environment(git) }
                        }
                        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
                        gridSidebar(history, width: 300, height: 400)
                    }
                }
            }
            return AnyView(VStack(alignment: .leading, spacing: Space.s5) {
                cell("1 · Idle: nothing moved", fetchGitModel(), fetchHistoryApp())
                cell("2 · Origin moved", fetchGitModel(originMoved: true), fetchHistoryApp(originMoved: true))
                cell("3 · Branch moved", fetchGitModel(branchMoved: true), fetchHistoryApp(branchMoved: true))
                cell("4 · Both at once", fetchGitModel(originMoved: true, branchMoved: true), fetchHistoryApp(originMoved: true, branchMoved: true))
                cell("5 · Fetching", fetchGitModel(originMoved: true, fetching: true, result: ResultMessage(ok: true, text: "fetching shop…", busy: true)),
                     fetchHistoryApp(originMoved: true, fetching: true))
                cell("6 · Fetched", fetchGitModel(result: ResultMessage(ok: true, text: "fetched web, api")), fetchHistoryApp())
                cell("8 · Fetch failed", fetchGitModel(originMoved: true, result: ResultMessage(ok: false, text: "web fetch failed: could not resolve host github.com")),
                     fetchHistoryApp(originMoved: true))
            }
            .padding(20))
        },
    ]
}
