import Foundation
import SulkyKit
import Testing

/// History's rows: pages merged by cursor, opened commits kept across a
/// reload, the working tree, the merge-base and the list's ends, the
/// selection kept by sha, and the names on a badge.
struct GitHistoryTests {
    /// A straight branch: three commits, each forking to the next.
    private func chain(_ shas: [String], lane: Int = 0, last: Bool = true) -> [HistoryCommit] {
        shas.enumerated().map { i, s in
            var edges: [GraphEdge] = []
            if i > 0 { edges.append(GraphEdge(from: lane, to: lane, kind: "merge")) }
            if i < shas.count - 1 || !last { edges.append(GraphEdge(from: lane, to: lane, kind: "fork")) }
            return HistoryCommit(sha: s, subject: s, graph: GraphRow(lane: lane, lanes: lane + 1, edges: edges))
        }
    }

    private func log(_ commits: [HistoryCommit], next: String = "", mergeBase: String = "", shallow: Bool = false) -> RepoHistory {
        RepoHistory(repo: "shop/web", branch: "sulky/x", base: "main", state: "ok", shallow: shallow, mergeBase: mergeBase,
                    commits: commits, nextCursor: next)
    }

    @Test func pagesMergeByCursor() {
        var h = GitHistory()
        var first = chain(["a", "b"], last: false)
        first[0].refs = [RefChip(name: "sulky/x", kind: "head")]
        h.apply(log(first, next: "p2"))
        #expect(h.rows(workingTree: nil).map(\.id).last == GitHistoryRow.moreID, "more to load")
        // The second page repeats nothing it already has and ends the list.
        let second = [HistoryCommit(sha: "b", subject: "b"), HistoryCommit(sha: "c", subject: "c",
                                                                           graph: GraphRow(lane: 0, lanes: 1, edges: [GraphEdge(from: 0, to: 0, kind: "merge")]))]
        h.append(log(second))
        #expect(h.log?.commits.map(\.sha) == ["a", "b", "c"])
        #expect(h.log?.nextCursor == "")
        #expect(!h.rows(workingTree: nil).contains { $0.id == GitHistoryRow.moreID })
        #expect(h.reloadLimit == GitHistory.page, "a reload asks for at least a page")
    }

    @Test func reloadAsksForWhatShowsUpToTheCap() {
        var h = GitHistory()
        h.apply(log((0..<120).map { HistoryCommit(sha: "s\($0)") }))
        #expect(h.reloadLimit == 120)
        h.apply(log((0..<260).map { HistoryCommit(sha: "s\($0)") }))
        #expect(h.reloadLimit == GitHistory.maxReload)
    }

    /// An opened commit keeps its files open across a reload; the files
    /// load once.
    @Test func expandedCommitSurvivesReload() {
        var h = GitHistory()
        h.apply(log(chain(["a", "b"])))
        let toLoad = h.setExpanded("b", true)
        #expect(toLoad, "its files are still to load")
        var rows = h.rows(workingTree: nil)
        #expect(rows.map(\.id) == [GitHistoryRow.commitID("a"), GitHistoryRow.commitID("b"), "n\u{0}b"])
        h.setFiles("b", .loaded([FileStat(path: "src/a.ts", added: 2, status: "M"), FileStat(path: "b.md", status: "A")]))
        // A new commit on top: the reload replaces the log, b stays open.
        h.apply(log(chain(["n", "a", "b"])))
        rows = h.rows(workingTree: nil)
        #expect(rows.map(\.id) == ["n", "a", "b"].map(GitHistoryRow.commitID) + [GitHistoryRow.fileID("b", "src/a.ts"), GitHistoryRow.fileID("b", "b.md")])
        let again = h.setExpanded("b", true)
        #expect(!again, "loaded once")
        h.setFiles("b", .failed("git failed"))
        let retry = h.setExpanded("b", true)
        #expect(retry, "a failed load is tried again")
        h.setExpanded("b", false)
        #expect(h.rows(workingTree: nil).count == 3)
        // Another scope keeps what was opened; another repo does not.
        h.setExpanded("b", true)
        h.clearLog()
        #expect(h.isExpanded("b"))
        h.reset()
        #expect(!h.isExpanded("b") && h.log == nil)
    }

    /// The selection stays on its row, falls back from a closed commit's
    /// file to the commit, and is dropped when the commit is gone.
    @Test func selectionKeptBySha() {
        var h = GitHistory()
        h.apply(log(chain(["a", "b"])))
        h.setExpanded("b", true)
        h.setFiles("b", .loaded([FileStat(path: "x.ts")]))
        let file = GitHistoryRow.fileID("b", "x.ts")
        #expect(GitHistory.keep(selection: file, in: h.rows(workingTree: nil)) == file)
        h.setExpanded("b", false)
        #expect(GitHistory.keep(selection: file, in: h.rows(workingTree: nil)) == GitHistoryRow.commitID("b"))
        h.apply(log(chain(["a"])))
        #expect(GitHistory.keep(selection: GitHistoryRow.commitID("b"), in: h.rows(workingTree: nil)) == nil)
        #expect(GitHistory.keep(selection: nil, in: h.rows(workingTree: nil)) == nil)
    }

    /// ↑↓ skip what cannot be selected (a loading note, the Branch
    /// scope's merge-base line).
    @Test func stepSkipsNotes() {
        var h = GitHistory()
        h.apply(log(chain(["a", "b"]), mergeBase: "m"))
        h.setExpanded("a", true)
        let rows = h.rows(workingTree: WorkingTreeSize(files: 2, added: 30, deleted: 3))
        #expect(rows.map(\.id) == [GitHistoryRow.workingTreeID, GitHistoryRow.commitID("a"), "n\u{0}a", GitHistoryRow.commitID("b"), "mb\u{0}m"])
        #expect(GitHistory.step(rows, from: nil, by: 1) == GitHistoryRow.workingTreeID)
        #expect(GitHistory.step(rows, from: nil, by: -1) == GitHistoryRow.commitID("b"))
        #expect(GitHistory.step(rows, from: GitHistoryRow.commitID("a"), by: 1) == GitHistoryRow.commitID("b"))
        #expect(GitHistory.step(rows, from: GitHistoryRow.commitID("b"), by: 1) == GitHistoryRow.commitID("b"), "stays at the end")
    }

    /// Working tree: a ring on HEAD's lane with a dashed line into HEAD,
    /// which takes it in dashed.
    @Test func workingTreeJoinsHead() {
        var h = GitHistory()
        var commits = chain(["a", "b"])
        commits[0].refs = [RefChip(name: "sulky/x", kind: "head")]
        h.apply(log(commits))
        let rows = h.rows(workingTree: WorkingTreeSize(files: 2, added: 30, deleted: 3))
        #expect(rows[0].kind == .workingTree(WorkingTreeSize(files: 2, added: 30, deleted: 3)))
        #expect(rows[0].graph.node == GraphNode(column: 0, hollow: true, role: .head))
        #expect(rows[0].graph.segments == [GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: .head, dashed: true)])
        #expect(rows[1].graph.segments.first == GraphSegment(from: 0, to: 0, start: .top, end: .node, role: .head, dashed: true))
        // Nothing dirty: no row. An empty repo: no row either.
        #expect(h.rows(workingTree: nil).first?.id == GitHistoryRow.commitID("a"))
        var empty = GitHistory()
        empty.apply(log([]))
        #expect(empty.rows(workingTree: WorkingTreeSize(files: 1, added: 1, deleted: 0)).isEmpty)
    }

    /// The Branch scope ends with the merge-base line: the last commit's
    /// lane runs on into it and stops at its middle.
    @Test func branchEndsAtMergeBase() {
        var h = GitHistory()
        h.apply(log(chain(["a", "b"]), mergeBase: "8e1f20a9"))
        let rows = h.rows(workingTree: nil)
        let end = rows.last!
        #expect(end.kind == .mergeBase(nil, sha: "8e1f20a9") && !end.selectable)
        #expect(rows[1].graph.segments.contains(GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: .head)))
        #expect(end.graph.segments == [GraphSegment(from: 0, to: 0, start: .top, end: .node, role: .head)])
        #expect(end.graph.node == nil)
        // No merge-base known (no base): the list just ends.
        var noBase = GitHistory()
        noBase.apply(log(chain(["a"])))
        #expect(noBase.rows(workingTree: nil).count == 1)
    }

    /// A shallow clone ends with its bar instead of the merge-base.
    @Test func shallowCloneEnd() {
        var h = GitHistory()
        h.apply(log(chain(["a", "3f9d0aa1"]), mergeBase: "m", shallow: true))
        let end = h.rows(workingTree: nil).last!
        #expect(end.kind == .shallow(sha: "3f9d0aa1"))
        #expect(end.graph.bars == [0])
        #expect(end.graph.segments == [GraphSegment(from: 0, to: 0, start: .top, end: .node, role: .head)])
        // More pages to come: no end yet, a dashed stub instead.
        h.apply(log(chain(["a", "b"], last: false), next: "p2", shallow: true))
        let more = h.rows(workingTree: nil).last!
        #expect(more.kind == .more && more.graph.segments.allSatisfy(\.dashed))
    }

    /// Branch + base: the merge-base commit is the separator where the
    /// base's lane joins, without a node; below it the shared history is
    /// the base's.
    @Test func baseScopeMergeBaseJoins() {
        var h = GitHistory(scope: .base)
        let commits = [
            HistoryCommit(sha: "a", refs: [RefChip(name: "sulky/x", kind: "head")],
                          graph: GraphRow(lane: 0, lanes: 1, edges: [GraphEdge(from: 0, to: 0, kind: "fork")])),
            HistoryCommit(sha: "i", graph: GraphRow(lane: 1, lanes: 2, edges: [GraphEdge(from: 0, to: 0, kind: "pass"), GraphEdge(from: 1, to: 1, kind: "fork")]),
                          incoming: true, onBase: true),
            HistoryCommit(sha: "m", graph: GraphRow(lane: 0, lanes: 2, edges: [GraphEdge(from: 0, to: 0, kind: "merge"), GraphEdge(from: 1, to: 0, kind: "merge"),
                                                                              GraphEdge(from: 0, to: 0, kind: "fork")]), onBase: true),
            HistoryCommit(sha: "o", graph: GraphRow(lane: 0, lanes: 1, edges: [GraphEdge(from: 0, to: 0, kind: "merge")]), onBase: true),
        ]
        h.apply(log(commits, mergeBase: "m"))
        let rows = h.rows(workingTree: nil)
        #expect(rows.map(\.id) == ["a", "i", "m", "o"].map(GitHistoryRow.commitID))
        #expect(rows[1].graph.node == GraphNode(column: 1, hollow: true, role: .base), "incoming: hollow, the base's")
        guard case .mergeBase(let c?, "m") = rows[2].kind else { Issue.record("the merge-base row"); return }
        #expect(c.sha == "m" && rows[2].selectable && rows[2].graph.node == nil)
        #expect(rows[2].graph.segments == [
            GraphSegment(from: 0, to: 0, start: .top, end: .node, role: .head),
            GraphSegment(from: 1, to: 0, start: .top, end: .node, role: .base),
            GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: .base),
        ])
        #expect(rows[3].graph.node?.role == .base && rows[3].graph.segments.first?.role == .base, "below the merge-base: dim")
        #expect(h.lanes == 2)
    }

    @Test func badgesAndJumps() {
        let a = Attribution(session: "s1", turn: 3, seq: 120, startSeq: 100, workspaceRef: "shop/tax", workspaceTitle: "Round tax per order",
                            harness: "claude")
        #expect(GitHistory.badge(a) == "Round tax per order · Claude")
        #expect(GitHistory.canJump(a) && GitHistory.revealSeq(a) == 100)
        var running = a
        running.seq = 0
        running.startSeq = 0
        #expect(GitHistory.badge(running) != nil && !GitHistory.canJump(running), "the turn still runs")
        #expect(GitHistory.badge(Attribution(session: "zz", turn: 2, unknown: true)) == nil, "unknown session: the author shows")
        #expect(GitHistory.badge(nil) == nil && !GitHistory.canJump(nil))
        #expect(GitHistory.badge(Attribution(session: "s", workspaceRef: "shop/x", harness: "opencode")) == "shop/x · OpenCode")
        #expect(["claude", "codex", "opencode", "antigravity", "pi"].map(GitHistory.agentName) == ["Claude", "Codex", "OpenCode", "Antigravity", "Pi"])
    }

    @Test func forgeAndChips() {
        #expect(GitHistory.commitURL("https://github.com/o/n/commit/", sha: "abc")?.absoluteString == "https://github.com/o/n/commit/abc")
        #expect(GitHistory.commitURL("", sha: "abc") == nil)
        #expect(GitHistory.forge("", commitURL: "https://github.com/o/n/commit/") == "github")
        #expect(GitHistory.forge("", commitURL: "https://gitlab.example.com/g/n/-/commit/") == "gitlab")
        #expect(GitHistory.forge("forgejo", commitURL: "https://git.example.com/o/n/commit/") == "forgejo")
        #expect(GitHistory.forge("", commitURL: "https://git.example.com/o/n/commit/") == nil, "an unknown host: Open on Remote")
        #expect(GitHistory.remote("origin/sulky/x") == "origin")
        let refs = [RefChip(name: "v1.4", kind: "tag"), RefChip(name: "origin/sulky/x", kind: "upstream"), RefChip(name: "sulky/x", kind: "head")]
        #expect(GitHistory.chips(refs).map(GitHistory.chipName) == ["sulky/x", "origin", "v1.4"])
    }

    @Test func workingTreeSizeFromDiff() {
        let d = RepoDiff(repo: "web", numstat: [FileStat(path: "a", added: 3, deleted: 1, uncommitted: true), FileStat(path: "b", added: 9),
                                                FileStat(path: "c", added: 1, uncommitted: true)])
        #expect(WorkingTreeSize.of(d) == WorkingTreeSize(files: 2, added: 4, deleted: 1))
        #expect(WorkingTreeSize.of(RepoDiff(repo: "web")) == nil && WorkingTreeSize.of(nil) == nil)
    }
}
