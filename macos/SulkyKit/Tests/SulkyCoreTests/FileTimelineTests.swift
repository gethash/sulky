import Foundation
import SulkyKit
import Testing

/// A file's Timeline: pages merged, the uncommitted row on top, a rename's
/// “was …”, which actions each row offers, and its one-lane graph.
struct FileTimelineTests {
    private func commit(_ sha: String, path: String = "src/cart/tax.ts", oldPath: String = "", status: String = "M",
                        time: Int = 0, attribution: Attribution? = nil) -> FileHistoryEntry {
        FileHistoryEntry(kind: "commit", time: time, path: path, sha: sha, subject: sha, author: "Bernd Erk", status: status,
                         oldPath: oldPath, attribution: attribution)
    }

    private func edit(turn: Int, seq: Int, session: String = "s1", time: Int = 0) -> FileHistoryEntry {
        FileHistoryEntry(kind: "edit", time: time, path: "src/cart/tax.ts",
                         attribution: Attribution(session: session, turn: turn, seq: seq, workspaceTitle: "Round tax per order", harness: "claude"))
    }

    private func page(_ entries: [FileHistoryEntry], next: String = "") -> FileHistory {
        FileHistory(repo: "shop/web", path: "src/cart/tax.ts", entries: entries, nextCursor: next)
    }

    @Test func pagesMergeWithoutRepeats() {
        var t = FileTimeline()
        t.apply(page([edit(turn: 7, seq: 700), commit("a")], next: "p2"))
        #expect(t.rows(uncommitted: nil).map(\.id).last == FileTimelineRow.moreID, "more to load")
        // The second page repeats nothing it already has and ends the list.
        t.append(page([commit("a"), edit(turn: 4, seq: 400), commit("b")]))
        #expect(t.history?.entries.map(FileTimelineRow.id) == [edit(turn: 7, seq: 700), commit("a"), edit(turn: 4, seq: 400), commit("b")].map(FileTimelineRow.id))
        #expect(t.history?.nextCursor == "")
        #expect(!t.rows(uncommitted: nil).contains { $0.id == FileTimelineRow.moreID })
        #expect(t.reloadLimit == FileTimeline.page, "a reload asks for at least a page of commits")
    }

    @Test func reloadAsksForTheCommitsShownUpToTheCap() {
        var t = FileTimeline()
        t.apply(page((0..<120).map { commit("c\($0)") } + [edit(turn: 1, seq: 100)]))
        #expect(t.reloadLimit == 120, "commits count, edits do not")
        t.apply(page((0..<300).map { commit("c\($0)") }))
        #expect(t.reloadLimit == FileTimeline.maxReload)
    }

    @Test func uncommittedRowOnTopWithADashedLine() {
        var t = FileTimeline()
        t.apply(page([edit(turn: 7, seq: 700), commit("a")]))
        let stat = FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3, status: "M", uncommitted: true)
        let rows = t.rows(uncommitted: stat)
        #expect(rows.map(\.id) == [FileTimelineRow.uncommittedID, FileTimelineRow.id(edit(turn: 7, seq: 700)), FileTimelineRow.id(commit("a"))])
        #expect(rows[0].kind == .uncommitted(stat) && !rows[0].tall)
        #expect(rows[0].graph.node == GraphNode(column: 0, hollow: true, role: .head), "a ring")
        #expect(rows[0].graph.segments == [GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: .other, dashed: true)])
        #expect(rows[1].graph.segments.first?.dashed == true, "the dashed line runs into the newest entry")
        #expect(rows[1].graph.node?.square == true && rows[1].graph.node?.role == .base, "an edit: a square in dim")
        #expect(rows[2].graph.node == GraphNode(column: 0, role: .head), "a commit: a filled dot")
        #expect(rows[2].graph.segments.count == 1, "the oldest entry ends the line")
    }

    @Test func uncommittedOnlyWhenTheFileDiffersFromTheLastCommit() {
        let diff = RepoDiff(repo: "web", path: "/w/web", numstat: [
            FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3, status: "M", uncommitted: true),
            FileStat(path: "src/cart/total.ts", added: 6, deleted: 4, status: "M"),
        ])
        #expect(FileTimeline.uncommitted(diff, path: "src/cart/tax.ts")?.added == 12)
        #expect(FileTimeline.uncommitted(diff, path: "src/cart/total.ts") == nil, "committed on the branch, clean in the tree")
        #expect(FileTimeline.uncommitted(nil, path: "src/cart/tax.ts") == nil)
        // A new file nobody committed: the uncommitted row alone, no line.
        let rows = FileTimeline().rows(uncommitted: FileStat(path: "notes.md", added: 7, status: "A", uncommitted: true))
        #expect(rows.count == 1 && rows[0].graph.segments.isEmpty)
    }

    @Test func aRenameSaysWhereTheFileWas() {
        var t = FileTimeline()
        t.apply(page([commit("c", path: "src/cart/tax.ts"),
                      commit("b", path: "src/cart/tax.ts", oldPath: "src/tax.ts", status: "R"),
                      commit("a", path: "src/tax.ts")]))
        let rows = t.rows(uncommitted: nil)
        #expect(rows.map(\.renamedFrom) == ["", "src/tax.ts", ""])
        // Without old_path, the path the older commit knew.
        t.apply(page([commit("b", path: "src/cart/tax.ts"), edit(turn: 1, seq: 100), commit("a", path: "src/tax.ts")]))
        #expect(t.rows(uncommitted: nil).map(\.renamedFrom) == ["src/tax.ts", "", ""])
    }

    @Test func actionsPerRow() {
        var t = FileTimeline()
        let mine = Attribution(session: "s1", turn: 5, seq: 500, workspaceTitle: "Round tax per order", harness: "claude")
        let running = FileHistoryEntry(kind: "edit", path: "src/cart/tax.ts", attribution: Attribution(session: "s1", turn: 8))
        t.apply(page([running, edit(turn: 7, seq: 700), commit("a", attribution: mine), commit("b")], next: "p2"))
        let rows = t.rows(uncommitted: FileStat(path: "src/cart/tax.ts", added: 1, uncommitted: true))
        // uncommitted, running edit, ended edit, attributed commit, plain commit, more
        #expect(rows.map(\.canDiff) == [true, false, true, true, true, false], "a running turn has no patch yet")
        #expect(rows.map(\.canJump) == [false, false, true, true, false, false])
        #expect(rows.map(\.canCopyHash) == [false, false, false, true, true, false], "only commits have a hash")
    }

    @Test func selectionKeptOrDroppedAndStepped() {
        var t = FileTimeline()
        t.apply(page([edit(turn: 7, seq: 700), commit("a"), commit("b")]))
        let rows = t.rows(uncommitted: nil)
        let a = FileTimelineRow.id(commit("a"))
        #expect(FileTimeline.keep(selection: a, in: rows) == a)
        #expect(FileTimeline.keep(selection: FileTimelineRow.id(commit("gone")), in: rows) == nil)
        #expect(FileTimeline.step(rows, from: nil, by: 1) == rows.first?.id)
        #expect(FileTimeline.step(rows, from: nil, by: -1) == rows.last?.id)
        #expect(FileTimeline.step(rows, from: a, by: 1) == FileTimelineRow.id(commit("b")))
        #expect(FileTimeline.step(rows, from: rows.last?.id, by: 1) == rows.last?.id, "stays at the end")
        #expect(FileTimelineRow.isRow(a) && !FileTimelineRow.isRow("c\u{0}a"))
    }
}
