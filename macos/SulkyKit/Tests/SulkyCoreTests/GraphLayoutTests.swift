import Foundation
import SulkyKit
import Testing

/// The History graph: the daemon's per-row edges turned into cells (roles
/// carried down from the node a line leaves), lanes folded after the
/// third, and the strokes a cell draws.
struct GraphLayoutTests {
    private let m = GraphLayout.Metrics(laneWidth: 10, nodeY: 13, height: 40, dot: 7)

    private func commit(_ sha: String, lane: Int, _ edges: [(Int, Int, String)], incoming: Bool = false, onBase: Bool = false) -> HistoryCommit {
        HistoryCommit(sha: sha, graph: GraphRow(lane: lane, lanes: (edges.flatMap { [$0.0, $0.1] } + [lane]).max()! + 1,
                                                edges: edges.map { GraphEdge(from: $0.0, to: $0.1, kind: $0.2) }),
                      incoming: incoming, onBase: onBase)
    }

    /// A merge commit on the branch: its second parent's line leaves in a
    /// curve with the branch's role and comes back in a later row.
    @Test func mergeCommitForksAndJoins() {
        var t = GraphLayout.Tracer()
        let merge = commit("m", lane: 0, [(0, 0, "fork"), (0, 1, "fork")])
        let side = commit("s", lane: 1, [(0, 0, "pass"), (1, 1, "merge"), (1, 0, "fork")])
        let base = commit("b", lane: 0, [(0, 0, "merge"), (0, 0, "merge")])
        let c1 = t.commit(merge, role: .head)
        #expect(c1.segments == [GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: .head),
                                GraphSegment(from: 0, to: 1, start: .node, end: .bottom, role: .head)])
        #expect(t.carried == [0: .head, 1: .head])
        let c2 = t.commit(side, role: .other)
        #expect(c2.segments[0].role == .head, "the pass keeps the line's role")
        #expect(c2.segments[1] == GraphSegment(from: 1, to: 1, start: .top, end: .node, role: .head), "the merge-in carries the parent line's role")
        #expect(c2.segments[2] == GraphSegment(from: 1, to: 0, start: .node, end: .bottom, role: .other))
        let c3 = t.commit(base, role: .base)
        #expect(c3.node == GraphNode(column: 0, role: .base))
        #expect(c3.segments.map(\.end) == [.node, .node])
        #expect(t.carried.isEmpty, "the list's root")
        // A file row under the side commit: the lines run straight on.
        var u = GraphLayout.Tracer()
        _ = u.commit(merge, role: .head)
        #expect(u.through().segments == [GraphSegment(from: 0, to: 0, start: .top, end: .bottom, role: .head),
                                         GraphSegment(from: 1, to: 1, start: .top, end: .bottom, role: .head)])
    }

    /// A fourth lane and later fold into the third: same x, a straight
    /// line where the lanes differ only beyond it.
    @Test func lanesFoldAfterTheThird() {
        #expect(GraphLayout.lanes([GraphRow(lanes: 1), GraphRow(lanes: 5)]) == 3)
        #expect(GraphLayout.lanes([]) == 1)
        #expect((0..<6).map(GraphLayout.column) == [0, 1, 2, 2, 2, 2])
        #expect(m.x(0) == 5 && m.x(1) == 15 && m.x(2) == 25 && m.x(4) == 25)
        let cell = GraphCell(node: GraphNode(column: 4, role: .other),
                             segments: [GraphSegment(from: 3, to: 4, start: .top, end: .node, role: .other),
                                        GraphSegment(from: 4, to: 1, start: .node, end: .bottom, role: .other)])
        let s = GraphLayout.strokes(cell, m)
        #expect(s[0].controls == nil && s[0].from == .init(25, 0) && s[0].to == .init(25, 9.5), "folded: straight, stops at the dot")
        #expect(s[1].controls != nil && s[1].from == .init(25, 13) && s[1].to == .init(15, 40), "a curve leaves from the node's centre")
    }

    /// Straight lines stop at the node's edge (7 pt dot: 3.5 either
    /// side); without a node they meet at its height.
    @Test func strokesStopAtTheNode() {
        let cell = GraphCell(node: GraphNode(column: 0, role: .head),
                             segments: [GraphSegment(from: 0, to: 0, start: .top, end: .node, role: .head),
                                        GraphSegment(from: 0, to: 0, start: .node, end: .bottom, role: .head),
                                        GraphSegment(from: 1, to: 1, start: .top, end: .bottom, role: .base)])
        let s = GraphLayout.strokes(cell, m)
        #expect(s.map(\.from) == [.init(5, 0), .init(5, 16.5), .init(15, 0)])
        #expect(s.map(\.to) == [.init(5, 9.5), .init(5, 40), .init(15, 40)])
        let joint = GraphCell(segments: [GraphSegment(from: 1, to: 0, start: .top, end: .node, role: .base)])
        let j = GraphLayout.strokes(joint, GraphLayout.Metrics(laneWidth: 10, nodeY: 12, height: 24, dot: 7))
        #expect(j[0].from == .init(15, 0) && j[0].to == .init(5, 12) && j[0].controls?.0 == .init(15, 6) && j[0].controls?.1 == .init(5, 6))
    }

    /// Roles: Branch is all the branch's; with the base, what the base
    /// has is the base's; in All, another branch's lane is other.
    @Test func rolesByScope() {
        let own = commit("a", lane: 0, [])
        let incoming = commit("i", lane: 1, [], incoming: true, onBase: true)
        let shared = commit("o", lane: 0, [], onBase: true)
        let other = commit("x", lane: 2, [])
        #expect(GraphLayout.role(incoming, scope: .branch, headLane: 0) == .head)
        #expect(GraphLayout.role(own, scope: .base, headLane: 0) == .head)
        #expect(GraphLayout.role(incoming, scope: .base, headLane: 0) == .base)
        #expect(GraphLayout.role(shared, scope: .all, headLane: 0) == .base)
        #expect(GraphLayout.role(other, scope: .all, headLane: 0) == .other)
        #expect(GraphLayout.role(own, scope: .all, headLane: 0) == .head)
    }

    /// The list's end: dashed stubs while more can load, a bar for a
    /// shallow clone; nothing is carried after it.
    @Test func endsOfTheList() {
        var t = GraphLayout.Tracer()
        _ = t.commit(commit("a", lane: 0, [(0, 0, "fork"), (0, 1, "fork")]), role: .head)
        let more = t.end(dashed: true)
        #expect(more.segments.count == 2 && more.segments.allSatisfy { $0.dashed && $0.end == .node } && more.bars.isEmpty)
        #expect(t.carried.isEmpty)
        var u = GraphLayout.Tracer()
        _ = u.commit(commit("a", lane: 0, []), role: .head, down: true)
        #expect(u.end(bar: true).bars == [0], "a lane the daemon left open still reaches the bar")
    }
}
