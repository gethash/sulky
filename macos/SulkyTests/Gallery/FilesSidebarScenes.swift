import SulkyKit
import SwiftUI
@testable import Sulky

/// A three-column window with the checkout workspace, its files sidebar and a draft
/// pull request.
extension Fixtures {
    /// web's diff against main: two files not committed, four from the
    /// branch's commits.
    static let sidebarDiff: [RepoDiff] = [
        RepoDiff(repo: "web", path: "/w/web",
                 numstat: [FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3, status: "M", uncommitted: true),
                           FileStat(path: "src/cart/tax.test.ts", added: 18, status: "A", uncommitted: true),
                           FileStat(path: "src/cart/total.ts", added: 6, deleted: 4, status: "M"),
                           FileStat(path: "src/cart/round.ts", deleted: 9, status: "D"),
                           FileStat(path: "src/lib/money.ts", added: 2, deleted: 1, status: "M"),
                           FileStat(path: "notes.md", added: 7, status: "A")],
                 ahead: 3, behindOrigin: 1),
        RepoDiff(repo: "api", path: "/w/api"),
    ]

    /// `workspace.history` of checkout-v2's web, Branch scope: three
    /// commits, two by the workspace's agent, the base gained one that
    /// Coupon endpoint landed.
    static let sidebarHistory = RepoHistory(
        repo: "shop/web", branch: "sulky/checkout-v2", base: "main", upstream: "origin/sulky/checkout-v2", state: "ok",
        mergeBase: "8e1f20a9c0", aheadBase: 3, behindBase: 1, aheadUpstream: 1, behindUpstream: 0,
        commits: [
            HistoryCommit(sha: "a1b2c3d4e5", subject: "Round tax once per order", author: "Bernd Erk", time: ago(12 * 60),
                          refs: [RefChip(name: "sulky/checkout-v2", kind: "head")], graph: lane(fork: true),
                          attribution: tax(turn: 7)),
            HistoryCommit(sha: "b2c3d4e5f6", subject: "Drop the line-item rounding helper", author: "Bernd Erk", time: ago(40 * 60),
                          refs: [RefChip(name: "origin/sulky/checkout-v2", kind: "upstream")], graph: lane(merge: true, fork: true),
                          attribution: tax(turn: 5)),
            HistoryCommit(sha: "c3d4e5f6a7", subject: "Add a notes file for the invoice work", author: "Bernd Erk", time: ago(60 * 60),
                          graph: lane(merge: true)),
        ],
        pr: 57,
        landedBy: [Attribution(session: "s9", workspaceRef: "shop/coupon", workspaceTitle: "Coupon endpoint", harness: "codex")],
        commitUrl: "https://github.com/shop/web/commit/")

    /// Branch + base: the branch, the base's incoming commit on a second
    /// lane, the merge-base where the lanes meet, the older history.
    static let sidebarHistoryBase: RepoHistory = {
        var h = sidebarHistory
        h.commits[2].graph = lane(merge: true, fork: true)
        h.commits += [
            HistoryCommit(sha: "d4e5f6a7b8", subject: "Add coupon rate limits", author: "Bernd Erk", time: ago(25 * 60),
                          refs: [RefChip(name: "origin/main", kind: "base")],
                          graph: GraphRow(lane: 1, lanes: 2, edges: [GraphEdge(from: 0, to: 0, kind: "pass"), GraphEdge(from: 1, to: 1, kind: "fork")]),
                          incoming: true, onBase: true,
                          attribution: Attribution(session: "s9", turn: 2, seq: 200, workspace: "w9", workspaceRef: "shop/coupon",
                                                   workspaceTitle: "Coupon endpoint", harness: "codex")),
            HistoryCommit(sha: "8e1f20a9c0", subject: "Merge the promo work", author: "Bernd Erk", time: ago(26 * 3600),
                          graph: GraphRow(lane: 0, lanes: 2, edges: [GraphEdge(from: 0, to: 0, kind: "merge"), GraphEdge(from: 1, to: 0, kind: "merge"),
                                                                     GraphEdge(from: 0, to: 0, kind: "fork")]),
                          onBase: true),
            HistoryCommit(sha: "f6a7b8c9d0", subject: "Fix promo banner overflow", author: "Bernd Erk", time: ago(2 * 86400),
                          refs: [RefChip(name: "v1.4", kind: "tag")], graph: lane(merge: true, fork: true), onBase: true),
            HistoryCommit(sha: "a7b8c9d0e1", subject: "Bump the lockfile", author: "Bernd Erk", time: ago(3 * 86400),
                          graph: lane(merge: true, fork: true), onBase: true),
        ]
        h.nextCursor = "more"
        return h
    }()

    /// The files of the opened commit (`workspace.diff` scope commit).
    static let sidebarCommitFiles = [FileStat(path: "src/cart/total.ts", added: 6, deleted: 4, status: "M"),
                                     FileStat(path: "src/lib/money.ts", added: 2, deleted: 1, status: "M")]

    /// One lane: the line from the child above and on to the parent below.
    static func lane(merge: Bool = false, fork: Bool = false) -> GraphRow {
        GraphRow(lane: 0, lanes: 1, edges: (merge ? [GraphEdge(from: 0, to: 0, kind: "merge")] : [])
            + (fork ? [GraphEdge(from: 0, to: 0, kind: "fork")] : []))
    }

    /// `workspace.file_history` of tax.ts (board 610): two edits of this
    /// workspace's agent, a commit another workspace's agent made, two by
    /// hand – the oldest moved the file from src/tax.ts.
    static let taxTimeline = FileHistory(
        repo: "shop/web", path: "src/cart/tax.ts",
        entries: [
            FileHistoryEntry(kind: "edit", time: ago(14 * 60), path: "src/cart/tax.ts", attribution: tax(turn: 7)),
            FileHistoryEntry(kind: "edit", time: ago(60 * 60), path: "src/cart/tax.ts", attribution: tax(turn: 4)),
            FileHistoryEntry(kind: "commit", time: ago(3 * 86400), path: "src/cart/tax.ts", sha: "6d1c0ab4f2", subject: "Fix rounding of zero-rated items",
                             author: "Bernd Erk", status: "M",
                             attribution: Attribution(session: "s2", turn: 3, seq: 300, startSeq: 201, workspace: "w2", workspaceRef: "shop/discounts",
                                                      workspaceTitle: "Tax on discounted items", harness: "claude")),
            FileHistoryEntry(kind: "commit", time: ago(5 * 86400), path: "src/cart/tax.ts", sha: "5a02c3e7d1", subject: "Add per-region tax rates",
                             author: "Bernd Erk", status: "M"),
            FileHistoryEntry(kind: "commit", time: ago(9 * 86400), path: "src/cart/tax.ts", sha: "c41be77a90", subject: "Move tax code into src/cart",
                             author: "Bernd Erk", status: "R", oldPath: "src/tax.ts"),
        ])

    /// notes.md, which git does not know yet: the agent's one edit.
    static let notesTimeline = FileHistory(
        repo: "shop/web", path: "notes.md",
        entries: [FileHistoryEntry(kind: "edit", time: ago(35 * 60), path: "notes.md", attribution: tax(turn: 2))])

    static func tax(turn: Int) -> Attribution {
        Attribution(session: "s1", turn: turn, seq: turn * 100, startSeq: turn * 100 - 99, workspace: "w1", workspaceRef: "shop/checkout-v2",
                    workspaceTitle: "Round tax per order", harness: "claude")
    }

    /// The read history groups files by turn. Each turn ends at sequence
    /// number n × 100.
    static let sidebarSeen: [FileReadInfo] = [
        FileReadInfo(path: "/w/web/src/lib/format.ts", repo: "web", rel: "src/lib/format.ts", kind: "read", seq: 240, turn: 300),
        FileReadInfo(path: "/w/web/src/cart/types.ts", repo: "web", rel: "src/cart/types.ts", kind: "read", seq: 245, turn: 300),
        FileReadInfo(path: "/w/web/src/cart/tax.ts", repo: "web", rel: "src/cart/tax.ts", kind: "read", seq: 250, turn: 300),
        FileReadInfo(path: "/w/web/src/lib/money.ts", repo: "web", rel: "src/lib/money.ts", kind: "read", seq: 260, turn: 300, stale: true,
                     changedAt: ago(5 * 60), changedBy: FileWriter(session: "s3", workspace: "shop/cart-tax", harness: "codex")),
        FileReadInfo(path: "/w/web/src/billing/export.ts", repo: "web", rel: "src/billing/export.ts", kind: "read", seq: 410, turn: 500),
        FileReadInfo(path: "/w/api/internal/order/orders.go", repo: "api", rel: "internal/order/orders.go", kind: "read", seq: 420, turn: 500),
        FileReadInfo(path: "/w/web/src/billing/invoice.ts", repo: "web", rel: "src/billing/invoice.ts", kind: "read", seq: 430, turn: 500),
        FileReadInfo(path: "/w/web/src/cart/tax.test.ts", repo: "web", rel: "src/cart/tax.test.ts", kind: "edit", seq: 640, turn: 700),
        FileReadInfo(path: "/w/web/src/cart/tax.ts", repo: "web", rel: "src/cart/tax.ts", kind: "edit", seq: 650, turn: 700),
        FileReadInfo(path: "/w/web/src/cart/total.ts", repo: "web", rel: "src/cart/total.ts", kind: "read", seq: 805, turn: 0),
    ]

    /// A subagent and the files it read.
    static let sidebarSubagent = Subagent(id: "a1", task: "Find every caller of lineTax()", status: SubagentStatus.done, tools: 9,
                                          paths: ["/w/web/src/billing/invoice.ts", "/w/api/internal/order/orders.go", "/w/web/src/billing/export.ts"])

    /// Turn 7 ended; turn 8 edits total.ts right now.
    static let sidebarRunningTurn: [Entry] = transcript + [
        Entry(seq: 800, ts: ago(60), kind: "turn_end", text: "end_turn"),
        Entry(seq: 801, ts: ago(55), kind: "prompt", text: "Now drop the rounding from orderTotal() in total.ts too."),
        Entry(seq: 806, ts: ago(10), kind: "tool_call", text: "Edit src/cart/total.ts", toolCallId: "e806", toolKind: "edit",
              files: [Location(path: "/w/web/src/cart/total.ts")], toolStatus: "in_progress"),
    ]
}

extension Scenes {
    /// Build the checkout workspace with the requested session state,
    /// sidebar lens and open file.
    static func sidebarApp(running: Bool = false, lens: FileLens = .changed, open: Bool = true, stale: Bool = false,
                           entries: [Entry] = Fixtures.transcript, subagents: [Subagent] = [], tab: FileTab? = nil,
                           diff: [RepoDiff] = Fixtures.sidebarDiff, history: RepoHistory = Fixtures.sidebarHistory,
                           scope: GitLogScope = .branch, expanded: [String: [FileStat]] = [:],
                           originMoved: Bool = false, branchMoved: Bool = false, originNew: Int = 0, branchNew: Int = 0) -> AppModel {
        var status = Fixtures.status
        var row = status.rows[0]
        row.workspace.repos[0].originMoved = originMoved
        row.workspace.repos[0].branchMoved = branchMoved
        row.workspace.repos[0].originNew = originMoved ? originNew : 0
        row.workspace.repos[0].branchNew = branchMoved ? branchNew : 0
        row.workspace.repos[0].prNumber = 57
        row.workspace.repos[0].prState = "draft"
        row.workspace.repos[0].prChecks = "pending"
        row.workspace.repos[0].prUrl = "https://github.com/shop/web/pull/57"
        var s = Fixtures.checkout
        if running {
            s.state = SessionState.running
            s.stateSince = Fixtures.ago(52)
            s.turnStartedAt = Fixtures.ago(52)
            s.turnTools = 4
            s.contextUsed = 41_000
            row.approvals = []
        }
        s.filesRead = Fixtures.sidebarSeen.count
        row.session = s
        status.rows[0] = row
        let m = AppModel.staged(status: status, inbox: running ? Array(Fixtures.needs.dropFirst()) : Fixtures.needs, selected: row.ref,
                                options: Fixtures.claudeAsk, entries: entries, approvals: running ? [] : [Fixtures.approvalTest],
                                diff: diff, history: Fixtures.browserHistory, subagents: subagents)
        m.filesSidebarInbox = open
        let web = row.workspace.repos[0]
        var preview: BrowserFile?
        var changes: [DiffFile] = []
        if case .filePatch(_, let path)? = tab {
            preview = BrowserFile(repo: web, path: path, content: Fixtures.taxFile)
            changes = PatchParser.files(Fixtures.provenanceDiff)
        }
        m.files.stage(ref: row.ref, children: Fixtures.browserFiles, seen: SeenFile.list(Fixtures.sidebarSeen, repos: row.workspace.repos),
                      lens: lens, preview: preview, changes: changes)
        m.files.gitLog.stage(ref: row.ref, log: history, scope: scope, expanded: expanded)
        if !stale, let f = m.files.staleFile { m.files.dismiss(f) }
        return m
    }

    static let filesSidebarScenes: [GalleryScene] = [
        GalleryScene(id: "601-layout", source: .board, title: "Three columns: projects, workspace, files and git", width: 1600, height: 900, window: true) {
            mainWindow(sidebarApp())
        },
        GalleryScene(id: "602-changes", source: .board, title: "Changes: git in the sidebar, a file's patch as a tab", width: 1520, height: 900, window: true) {
            mainWindow(sidebarApp(running: true, tab: .filePatch(repo: "/w/web", path: "src/cart/tax.ts")))
        },
        GalleryScene(id: "603-agent", source: .board, title: "Agent: what it read and touched; the stale card", width: 1520, height: 900, window: true) {
            mainWindow(sidebarApp(running: true, lens: .agent, stale: true, entries: Fixtures.sidebarRunningTurn, subagents: [Fixtures.sidebarSubagent]))
        },
        GalleryScene(id: "605-hidden", source: .board, title: "Hidden: the chips stay the summary", width: 1240, height: 760, window: true) {
            mainWindow(sidebarApp(open: false))
        },
        GalleryScene(id: "605-narrow", source: .board, title: "A narrow window: files open, the left sidebar steps aside", width: 1000, height: 760, window: true) {
            mainWindow(sidebarApp(), sidebar: false)
        },
        // One grid for every lens – surfaces 8 from both edges,
        // text from 16, trailing content to 16; the sidebars alone.
        GalleryScene(id: "607-changes", source: .board, title: "Changes on the grid: no tool row, the content 8 under the control", width: 300, height: 560) {
            gridSidebar(sidebarApp(running: true))
        },
        GalleryScene(id: "607-agent", source: .board, title: "Agent on the grid: the filter as a field-like tool row", width: 300, height: 560) {
            gridSidebar(sidebarApp(running: true, lens: .agent, entries: Fixtures.sidebarRunningTurn, subagents: [Fixtures.sidebarSubagent]))
        },
        GalleryScene(id: "607-all", source: .board, title: "All on the grid: the Filter field, one hint 4 under it, the tree's chevrons on 16", width: 300, height: 560) {
            gridSidebar(browserModel())
        },
        GalleryScene(id: "607-narrow", source: .board, title: "The narrowest column, 260 pt: the segments still fit", width: 260, height: 240) {
            gridSidebar(sidebarApp(running: true), width: 260, height: 240)
        },
        GalleryScene(id: "607-popup", source: .board, title: "Too narrow for the segments: the lens pop-up from 8 to 8", width: 200, height: 160) {
            gridSidebar(sidebarApp(running: true), width: 200, height: 160)
        },
        // The Timeline under All's tree (board 610): tax.ts with its
        // edits and commits, nothing selected, a new file.
        GalleryScene(id: "610-timeline", source: .board, title: "Timeline: one file's commits and agent edits", width: 1600, height: 920, window: true) {
            mainWindow(timelineApp(selected: FileTimelineRow.id(Fixtures.taxTimeline.entries[1])))
        },
        GalleryScene(id: "610-sidebar", source: .board, title: "Timeline: tax.ts under the tree, a rename says where it was", width: 320, height: 760) {
            gridSidebar(timelineApp(), width: 320, height: 760)
        },
        GalleryScene(id: "610-empty", source: .board, title: "Timeline: nothing selected", width: 320, height: 560) {
            gridSidebar(timelineApp(path: nil, history: nil), width: 320)
        },
        GalleryScene(id: "610-new-file", source: .board, title: "Timeline: a new file, only the agent's edit", width: 320, height: 560) {
            var diff = Fixtures.sidebarDiff
            diff[0].numstat[5].uncommitted = true
            return gridSidebar(timelineApp(path: "notes.md", history: Fixtures.notesTimeline, diff: diff), width: 320)
        },
        // History under the split (board 608): the Branch scope, a
        // commit opened, Branch + base with the merge-base.
        GalleryScene(id: "608-history", source: .board, title: "History: the branch as a graph, each commit with its agent", width: 300, height: 760) {
            gridSidebar(sidebarApp(running: true), height: 760)
        },
        GalleryScene(id: "608-opened", source: .board, title: "History: a commit opened, its files under it", width: 300, height: 760) {
            gridSidebar(sidebarApp(running: true, expanded: ["b2c3d4e5f6": Fixtures.sidebarCommitFiles]), height: 760)
        },
        GalleryScene(id: "608-base", source: .board, title: "History: Branch + base, what landed and the merge-base", width: 300, height: 760) {
            gridSidebar(sidebarApp(running: true, history: Fixtures.sidebarHistoryBase, scope: .base), height: 760)
        },
        GalleryScene(id: "607-splits", source: .board, title: "The inbox filter: the standard segments from 10 to 10, All without a count", width: 272, height: 420) {
            splitsSidebar(width: 272)
        },
        GalleryScene(id: "607-splits-narrow", source: .board, title: "The inbox filter at 220 pt: the pop-up button", width: 220, height: 300) {
            splitsSidebar(width: 220, split: .approve)
        },
    ]

    /// The All lens with a file in front and its Timeline staged; `path`
    /// nil: no file picked.
    static func timelineApp(path: String? = "src/cart/tax.ts", history: FileHistory? = Fixtures.taxTimeline, selected: String? = nil,
                            diff: [RepoDiff] = Fixtures.sidebarDiff) -> AppModel {
        let m = sidebarApp(running: true, lens: .all, diff: diff)
        guard let row = m.status?.rows.first else { return m }
        let web = row.workspace.repos[0]
        m.files.stage(ref: row.ref, children: Fixtures.browserFiles, seen: SeenFile.list(Fixtures.sidebarSeen, repos: row.workspace.repos),
                      lens: .all, preview: path.map { BrowserFile(repo: web, path: $0, content: Fixtures.taxFile) })
        if let f = m.files.staleFile { m.files.dismiss(f) }
        m.files.timeline.stage(ref: row.ref, target: path.map { FileTimelineModel.Target(repo: web, path: $0) }, history: history)
        m.files.lensSelected = selected
        return m
    }

    /// The files sidebar in isolation.
    static func gridSidebar(_ m: AppModel, width: CGFloat = 300, height: CGFloat = 560) -> AnyView {
        AnyView(FilesSidebar()
            .environment(m)
            .frame(width: width, height: height)
            .environment(\.galleryFlat, true))
    }

    /// The inbox contains six entries in three groups.
    static func splitsSidebar(width: CGFloat, split: InboxSplit = .all) -> AnyView {
        let m = AppModel.staged(status: Fixtures.triageStatus, inbox: Fixtures.triage, selected: "shop/checkout-v2", options: Fixtures.claudeAsk)
        m.split = split
        return AnyView(Sidebar()
            .environment(m)
            .frame(width: width)
            .environment(\.galleryFlat, true))
    }
}
