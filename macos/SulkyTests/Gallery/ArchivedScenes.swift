import SulkyKit
import SwiftUI
@testable import Sulky

/// Shop's archived workspaces in the sidebar's group, the history of
/// “Export tax per order” (two runs, OpenCode then Claude Code, its
/// branch kept four commits ahead) and Restore… with the branch kept,
/// deleted and the name taken.
extension Fixtures {
    /// Unix ms `days` before today at a clock time.
    static func day(_ days: Int, _ hour: Int, _ minute: Int) -> Int {
        let start = Calendar.current.startOfDay(for: now)
        let d = Calendar.current.date(byAdding: .day, value: -days, to: start)!.addingTimeInterval(TimeInterval(hour * 3600 + minute * 60))
        return Int(d.timeIntervalSince1970) * 1000
    }

    static let taxExport: Workspace = {
        var web = repo("web", branch: "sulky/tax-export", pr: 63, prState: "closed")
        web.branchState = "kept"
        web.isWorktree = false
        var api = repo("api", branch: "sulky/tax-export")
        api.branchState = "kept"
        return Workspace(id: "w7tx", projectId: "shop", name: "tax-export", path: "/w/shop/tax-export", state: "archived",
                         createdAt: day(8, 10, 10), archivedAt: day(7, 18, 40), repos: [web, api], title: "Export tax per order")
    }()

    /// Seven archived workspaces, newest archive first.
    static let shopArchived: [Workspace] = {
        let rest: [(String, String, Int)] = [("faster-cart", "Try a faster cart", 12), ("coupon-limit", "Limit coupons per order", 14),
                                             ("search-page", "First search page", 20), ("checkout-v1", "Checkout page v1", 26),
                                             ("round-prices", "Fix rounded prices", 30), ("cart-icons", "Cart icons", 38)]
        return [taxExport] + rest.map { name, title, days in
            var r = repo("web", branch: "sulky/\(name)")
            r.branchState = days == 12 ? "deleted" : "kept"
            return Workspace(id: "w-\(name)", projectId: "shop", name: name, state: "archived", createdAt: day(days + 2, 9, 0),
                             archivedAt: day(days, 17, 0), repos: [r], title: title)
        }
    }()

    static let taxRun1: Session = {
        var s = session("h1", state: SessionState.stopped, since: day(8, 10, 12), harness: "opencode", model: "Sonnet 5.5")
        s.workspaceId = taxExport.id
        return s
    }()
    static let taxRun2: Session = {
        var s = session("h2", state: SessionState.stopped, since: day(7, 9, 40), used: 52_000, size: 200_000)
        s.workspaceId = taxExport.id
        return s
    }()

    /// Run 1's last turn (OpenCode).
    static let taxRun1Entries: [Entry] = [
        Entry(seq: 301, ts: day(8, 10, 40), kind: "prompt", text: "Export the tax per order as CSV for the accountant, one row per order."),
        Entry(seq: 302, ts: day(8, 10, 40), kind: "tool_call", text: "Read src/export/orders.ts", toolCallId: "r1", toolKind: "read",
              files: [Location(path: "src/export/orders.ts")], toolStatus: "completed"),
        Entry(seq: 303, ts: day(8, 10, 41), kind: "tool_call", text: "Edit src/export/tax.ts +22", toolCallId: "e1", toolKind: "edit",
              files: [Location(path: "src/export/tax.ts")], toolStatus: "completed"),
        Entry(seq: 304, ts: day(8, 10, 41), kind: "tool_call", text: "npm test export", toolCallId: "x1", toolKind: "execute", toolStatus: "completed"),
        Entry(seq: 305, ts: day(8, 10, 41), kind: "message", text: "The export writes one row per order with its rounded tax; the export tests pass."),
    ]

    /// Run 2's last turn (Claude Code), turn 7.
    static let taxRun2Entries: [Entry] = [
        Entry(seq: 701, ts: day(7, 18, 20), kind: "prompt", text: "Add the VAT id per country and a test for orders across two countries."),
        Entry(seq: 702, ts: day(7, 18, 21), kind: "tool_call", text: "Edit src/export/tax.ts +24", toolCallId: "e2", toolKind: "edit",
              files: [Location(path: "src/export/tax.ts")], toolStatus: "completed"),
        Entry(seq: 703, ts: day(7, 18, 21), kind: "tool_call", text: "Edit test/export/tax.test.ts +12", toolCallId: "e3", toolKind: "edit",
              files: [Location(path: "test/export/tax.test.ts")], toolStatus: "completed"),
        Entry(seq: 704, ts: day(7, 18, 21), kind: "tool_call", text: "npm test export", toolCallId: "x2", toolKind: "execute", toolStatus: "completed"),
        Entry(seq: 705, ts: day(7, 18, 22), kind: "message",
              text: "Each row carries the VAT id of the order's country now; the new test covers an order split across two countries."),
    ]

    static let taxRun2History: [Turn] = (1...7).map {
        Turn(seq: $0 * 100 + 5, ts: day(7, 18, 22), startedAt: day(7, 18, 20), startSeq: $0 * 100 + 1,
             contextUsed: 10_000 + $0 * 6_000, contextSize: 200_000, files: $0 == 7 ? 2 : 0)
    }

    static let taxCommits: [RepoCommits] = [
        RepoCommits(repo: "web", branch: "sulky/tax-export", base: "main", commits: [
            BranchCommit(sha: "d4e5f6a7b8", subject: "Add the VAT id per country", time: day(7, 18, 22)),
            BranchCommit(sha: "c3d4e5f6a7", subject: "Test orders across two countries", time: day(7, 18, 22)),
            BranchCommit(sha: "b2c3d4e5f6", subject: "Export tax per order as CSV", time: day(8, 10, 41)),
            BranchCommit(sha: "a1b2c3d4e5", subject: "Read the order totals once", time: day(8, 10, 20)),
        ]),
        RepoCommits(repo: "api", branch: "sulky/tax-export", base: "main"),
    ]

    static let taxChanges: [HistoryRun] = [
        HistoryRun(session: taxRun2, number: 2, turns: [
            HistoryTurn(turn: DiffTurn(number: 7, seq: 705, startSeq: 701, startedAt: day(7, 18, 20), files: 2, prompt: "Add the VAT id per country"),
                        files: 2, added: 36, deleted: 0),
            HistoryTurn(turn: DiffTurn(number: 6, seq: 605, startSeq: 601, startedAt: day(7, 16, 2), files: 1, prompt: "Split orders across countries"),
                        files: 1, added: 14, deleted: 3),
        ], quiet: [4, 5]),
        HistoryRun(session: taxRun1, number: 1, turns: [
            HistoryTurn(turn: DiffTurn(number: 3, seq: 305, startSeq: 301, startedAt: day(8, 10, 40), files: 1, prompt: "Export the tax per order"),
                        files: 1, added: 22, deleted: 0),
            HistoryTurn(turn: DiffTurn(number: 1, seq: 105, startSeq: 101, startedAt: day(8, 10, 12), files: 1, prompt: "Read the export module"),
                        files: 1, added: 4, deleted: 1),
        ], quiet: []),
    ]

    static func taxHistory() -> HistoryModel {
        HistoryModel.staged(taxExport, runs: [taxRun2, taxRun1], entries: taxRun2Entries,
                            earlier: [EarlierRun(session: taxRun1, next: taxRun2, blocks: TranscriptBlock.blocks(taxRun1Entries), cut: false,
                                                 entries: taxRun1Entries)],
                            history: taxRun2History, changes: taxChanges, commits: taxCommits)
    }

    /// The main window with shop's archived group open and `history`
    /// selected (nil: the group only, checkout-v2 selected).
    static func archivedApp(history: HistoryModel?) -> AppModel {
        let m = AppModel.staged(status: status, inbox: needs, selected: history == nil ? "shop/checkout-v2" : nil, options: claudeAsk,
                                entries: searchTurnPlain)
        m.archived["shop"] = ArchivedList(items: shopArchived, more: false, loaded: true)
        m.archivedOpen = ["shop"]
        m.foldedProjects = ["blog", "infra"]
        if let history { m.stageHistory(history) }
        return m
    }

    static let restoreKept: [RestoredRepo] = [
        RestoredRepo(repo: "web", how: "continued", branch: "sulky/tax-export", oldBranch: "sulky/tax-export", base: "main"),
        RestoredRepo(repo: "api", how: "continued", branch: "sulky/tax-export", oldBranch: "sulky/tax-export", base: "main"),
    ]
    static let restoreDeleted: [RestoredRepo] = [
        RestoredRepo(repo: "web", how: "new", branch: "sulky/spike-x", oldBranch: "sulky/faster-cart", base: "main"),
    ]
    /// The restore's places: a branch of one's choosing, made
    /// at the archived commit; the project folder, the work staying on its
    /// branch.
    static let restoreBranched: [RestoredRepo] = [
        RestoredRepo(repo: "web", how: "branched", branch: "tax-redo", oldBranch: "sulky/tax-export", base: "main"),
        RestoredRepo(repo: "api", how: "branched", branch: "tax-redo", oldBranch: "sulky/tax-export", base: "main"),
    ]
    static let restoreDirect: [RestoredRepo] = [
        RestoredRepo(repo: "web", how: "direct", branch: "main", oldBranch: "sulky/tax-export", base: "main"),
        RestoredRepo(repo: "api", how: "direct", branch: "main", oldBranch: "sulky/tax-export", base: "main"),
    ]
}

extension Scenes {
    static let archivedScenes: [GalleryScene] = [
        GalleryScene(id: "517-history", source: .board, title: "Archived workspace: its history, read only", width: 1600, height: 900, window: true) {
            let m = Fixtures.archivedApp(history: Fixtures.taxHistory())
            m.filesSidebarInbox = true
            return mainWindow(m)
        },
        GalleryScene(id: "518-restore", source: .board, title: "Restore: the branch back, a fresh agent", width: 1720) {
            let m = Fixtures.archivedApp(history: nil)
            var cart = Fixtures.shopArchived[1]
            cart.name = "spike-x"
            let sheets: [(String, RestoreModel)] = [
                ("The branch was kept: it continues", RestoreModel.staged(Fixtures.taxExport, repos: Fixtures.restoreKept, commits: Fixtures.taxCommits)),
                ("The branch was deleted when it was archived", RestoreModel.staged(cart, repos: Fixtures.restoreDeleted,
                                                                                    prompt: "Try the cart cache again, behind a flag this time.")),
                ("The name is taken: the field offers the next free one", RestoreModel.staged(Fixtures.taxExport, repos: Fixtures.restoreKept,
                                                                                             taken: "tax-export-2", commits: Fixtures.taxCommits)),
            ]
            return AnyView(HStack(alignment: .top, spacing: 20) {
                ForEach(sheets.indices, id: \.self) { i in
                    VStack(alignment: .leading, spacing: 8) {
                        Caption(sheets[i].0)
                        RestoreSheet(restore: sheets[i].1)
                            .background(Palette.window)
                            .clipShape(RoundedRectangle(cornerRadius: 10))
                    }
                }
            }.padding(16).environment(m))
        },
        GalleryScene(id: "516-restore-place", source: .board, title: "Restore: the place picker, a branch of one's own, a branch with other work", width: 1720) {
            let m = Fixtures.archivedApp(history: nil)
            let sheets: [(String, RestoreModel)] = [
                ("A new branch of one's own name, at the archived commit",
                 RestoreModel.staged(Fixtures.taxExport, repos: Fixtures.restoreBranched, commits: Fixtures.taxCommits,
                                     choice: RestoreChoice(place: "new", branch: "tax-redo"))),
                ("Direct in the project folder: the work stays on its branch",
                 RestoreModel.staged(Fixtures.taxExport, repos: Fixtures.restoreDirect, commits: Fixtures.taxCommits,
                                     choice: RestoreChoice(place: "direct"))),
                ("A branch that holds other work: the field offers the next free one",
                 RestoreModel.staged(Fixtures.taxExport, repos: Fixtures.restoreKept, commits: Fixtures.taxCommits,
                                     choice: RestoreChoice(place: "branch", branch: "main"), held: "main-2")),
            ]
            return AnyView(HStack(alignment: .top, spacing: 20) {
                ForEach(sheets.indices, id: \.self) { i in
                    VStack(alignment: .leading, spacing: 8) {
                        Caption(sheets[i].0)
                        RestoreSheet(restore: sheets[i].1)
                            .background(Palette.window)
                            .clipShape(RoundedRectangle(cornerRadius: 10))
                    }
                }
            }.padding(16).environment(m))
        },
        GalleryScene(id: "ArchivedGroup", source: .component, title: "Archived · n under a project: folded, open, more to load", width: 320) {
            let m = Fixtures.archivedApp(history: nil)
            return AnyView(VStack(alignment: .leading, spacing: 4) {
                ArchivedGroupRow(count: "7", folded: true)
                ArchivedGroupRow(count: "20+", folded: true, selected: true)
                ArchivedGroupRow(count: "7", folded: false)
                ForEach(Fixtures.shopArchived.prefix(3), id: \.id) { w in
                    TreeWorkspaceRow(title: w.displayTitle, state: nil, accessory: ArchivedDay.text(w.archivedAt), project: "shop",
                                     nested: true, dim: true)
                }
            }
            .frame(width: 300).padding(10).environment(m))
        },
    ]
}
