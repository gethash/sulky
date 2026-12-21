import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// When a refreshed board replaces `AppModel.status`: only when something
/// shown changed, not with every frame of a running session.
struct BoardRefreshTests {
    private func board(seq: Int, tools: Int = 1, rev: Int = 1) -> StatusResult {
        let s = Session(id: "s1", state: SessionState.running, lastEventSeq: seq, turnTools: tools)
        let row = BoardRow(project: Project(id: "shop", name: "shop"),
                           workspace: Workspace(id: "w1", projectId: "shop", name: "w1"), session: s)
        return StatusResult(rev: rev, rows: [row])
    }

    @Test func testFrameSeqAloneIsNoChange() {
        #expect(!AppModel.differs(board(seq: 20, rev: 9), board(seq: 10, rev: 1)), "rev and lastEventSeq move with every frame")
        #expect(AppModel.differs(board(seq: 20, tools: 2), board(seq: 10, tools: 1)), "a new tool call is shown")
        #expect(AppModel.differs(board(seq: 1), nil))
    }

    /// The index lists a project's rows as the scan it replaces did: that
    /// project's rows, `main` first, then newest first, ties by ref.
    @Test func testIndexKeepsTheOrder() {
        func row(_ project: String, _ name: String, kind: String = "worktree", created: Int) -> BoardRow {
            BoardRow(project: Project(id: project, name: project),
                     workspace: Workspace(id: project + name, projectId: project, name: name, kind: kind, createdAt: created))
        }
        let rows = [row("shop", "b", created: 2), row("api", "x", created: 5), row("shop", "main", kind: "main", created: 1),
                    row("shop", "c", created: 3), row("shop", "a", created: 3), row("api", "main", kind: "main", created: 1)]
        let index = BoardIndex(rows)
        for project in ["shop", "api"] {
            let scan = WorkspaceOrder.sorted(rows.filter { $0.project.id == project }, isMain: { $0.workspace.isMain },
                                             createdAt: { $0.workspace.createdAt }, ref: { $0.ref })
            #expect(index.byProject[project]?.map(\.ref) == scan.map(\.ref))
        }
        #expect(index.byProject["shop"]?.map(\.workspace.name) == ["main", "a", "c", "b"])
        #expect(index.byRef["api/x"]?.workspace.createdAt == 5)
        #expect(index.byRef["web/x"] == nil)
    }
}
