import SulkyKit
import SwiftUI
@testable import Sulky

/// Fetch and origin moved (board 703): the Git view's section head with
/// its hint, count and Fetch button beside History's head with its hint
/// row, the result line under them, and the foot's forge times, state by
/// state.
extension Scenes {
    /// shop's Git with the forge's hints: web's base moved, and/or the
    /// pull request's branch of checkout-v2 has new commits. Every repo
    /// has an origin on GitHub, so each section head has its Fetch button.
    static func fetchGit(originMoved: Bool = false, branchMoved: Bool = false, originNew: Int = 0, branchNew: Int = 0,
                         forge: ForgeStatusResult = fetchForge()) -> ProjectGitData {
        var data = Fixtures.shopGit
        data.forge = forge
        for w in data.workspaces.indices {
            for r in data.workspaces[w].repos.indices {
                data.workspaces[w].repos[r].isGit = true
                data.workspaces[w].repos[r].forgeHost = "github.com"
                data.workspaces[w].repos[r].hasOrigin = true
                data.workspaces[w].repos[r].forge = ForgeType.github
                let moved = originMoved && data.workspaces[w].repos[r].base == "main"
                data.workspaces[w].repos[r].originMoved = moved
                data.workspaces[w].repos[r].originNew = moved ? originNew : 0
            }
        }
        if branchMoved, let i = data.workspaces.firstIndex(where: { $0.name == "checkout-v2" }) {
            data.workspaces[i].repos[0].branchMoved = true
            data.workspaces[i].repos[0].branchNew = branchNew
        }
        return data
    }

    /// The forge's accounts as the foot names them: github read 40 s ago,
    /// gitlab 3 min ago (`gitlab` false leaves it out; `silent` is an
    /// account that has not answered yet; `token` false is no token).
    static func fetchForge(gitlab: Bool = false, silent: Bool = false, token: Bool = true) -> ForgeStatusResult {
        var f = Fixtures.github
        f.tokenSource = token ? "keychain" : ""
        f.user = token ? "octo-dev" : ""
        var accounts = [ForgeAccount(forge: "github", apiUrl: "https://api.github.com", hosts: ["github.com"], tokenSource: token ? "keychain" : "",
                                     user: token ? "octo-dev" : "", checkedAt: token ? Fixtures.ago(40) : 0)]
        if gitlab {
            accounts.append(ForgeAccount(forge: "gitlab", host: "gitlab.example.com", apiUrl: "https://gitlab.example.com/api/v4", hosts: ["gitlab.example.com"],
                                         tokenSource: "keychain", user: "octo", checkedAt: silent ? 0 : Fixtures.ago(180)))
        }
        f.forges = accounts
        return f
    }

    /// The window on shop's Git with the hints, `fetching` while a fetch
    /// runs and the result line it shows.
    static func fetchGitModel(originMoved: Bool = false, branchMoved: Bool = false, originNew: Int = 0, branchNew: Int = 0,
                              forge: ForgeStatusResult = fetchForge(), fetching: Bool = false, result: ResultMessage? = nil) -> AppModel {
        // No overlaps: the table has the room, as board 703's cells do.
        var status = Fixtures.status
        status.gitCheckedAt = Fixtures.ago(20)
        let m = AppModel.staged(status: status, inbox: Fixtures.needs, view: .board, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
        m.view = .git
        m.scope = "shop"
        m.stagedGit = fetchGit(originMoved: originMoved, branchMoved: branchMoved, originNew: originNew, branchNew: branchNew, forge: forge)
        if fetching { m.fetching = ["shop"] }
        m.result = result
        return m
    }

    /// checkout-v2's History head with the same hints on its web repo.
    static func fetchHistoryApp(originMoved: Bool = false, branchMoved: Bool = false, originNew: Int = 0, branchNew: Int = 0, fetching: Bool = false) -> AppModel {
        let m = sidebarApp(running: true, originMoved: originMoved, branchMoved: branchMoved, originNew: originNew, branchNew: branchNew)
        if fetching { m.fetching = ["shop"] }
        return m
    }

    static let fetchScenes: [GalleryScene] = [
        GalleryScene(id: "703-fetch", source: .board, title: "Fetch and origin moved: every state", width: 1220, height: 4700) {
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
                cell("2 · Origin moved (the forge has not said how many)", fetchGitModel(originMoved: true), fetchHistoryApp(originMoved: true))
                cell("3 · Branch moved, 2 new commits", fetchGitModel(branchMoved: true, branchNew: 2), fetchHistoryApp(branchMoved: true, branchNew: 2))
                cell("4 · Both at once, 3 and 2 new commits", fetchGitModel(originMoved: true, branchMoved: true, originNew: 3, branchNew: 2),
                     fetchHistoryApp(originMoved: true, branchMoved: true, originNew: 3, branchNew: 2))
                cell("5 · Fetching", fetchGitModel(originMoved: true, originNew: 3, fetching: true, result: ResultMessage(ok: true, text: "fetching shop…", busy: true)),
                     fetchHistoryApp(originMoved: true, originNew: 3, fetching: true))
                cell("6 · Fetched", fetchGitModel(result: ResultMessage(ok: true, text: "fetched web, api")), fetchHistoryApp())
                cell("8 · Fetch failed", fetchGitModel(originMoved: true, originNew: 3, result: ResultMessage(ok: false, text: "web fetch failed: could not resolve host github.com")),
                     fetchHistoryApp(originMoved: true, originNew: 3))
                // 12: the count at 0 (not read), 1, 12 and 100 or more, in the head and in History's rows.
                cell("12 · Count: not read", fetchGitModel(originMoved: true, branchMoved: true), fetchHistoryApp(originMoved: true, branchMoved: true))
                cell("12 · Count: 1", fetchGitModel(originMoved: true, branchMoved: true, originNew: 1, branchNew: 1),
                     fetchHistoryApp(originMoved: true, branchMoved: true, originNew: 1, branchNew: 1))
                cell("12 · Count: 12", fetchGitModel(originMoved: true, branchMoved: true, originNew: 12, branchNew: 12),
                     fetchHistoryApp(originMoved: true, branchMoved: true, originNew: 12, branchNew: 12))
                cell("12 · Count: 100 or more", fetchGitModel(originMoved: true, branchMoved: true, originNew: 130, branchNew: 100),
                     fetchHistoryApp(originMoved: true, branchMoved: true, originNew: 130, branchNew: 100))
                // 13: the foot names each forge account with its last read.
                cell("13 · Foot: two accounts", fetchGitModel(forge: fetchForge(gitlab: true)), fetchHistoryApp())
                cell("13 · Foot: an account that has not answered", fetchGitModel(forge: fetchForge(gitlab: true, silent: true)), fetchHistoryApp())
                cell("13 · Foot: no token", fetchGitModel(forge: fetchForge(token: false)), fetchHistoryApp())
            }
            .padding(20))
        },
    ]
}
