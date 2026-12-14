import Foundation

/// What a lane of the History graph stands for, which decides its ink: the
/// view maps `head` to `ink`, `base` to `dim` and `other` to `faint` (the
/// graph is monochrome: color means change only).
public enum GraphRole: Equatable, Sendable {
    /// The workspace branch's own line.
    case head
    /// The base's line: its incoming commits and the shared history below
    /// the merge-base.
    case base
    /// Every other branch (the All scope).
    case other
}

/// A commit's dot on its lane.
public struct GraphNode: Equatable, Sendable {
    public var column: Int
    /// A ring instead of a dot: an incoming commit, the working tree.
    public var hollow: Bool
    public var role: GraphRole
    /// A hollow square instead of a ring: an agent's edit in a file's
    /// Timeline, the square that ends a turn in the transcript.
    public var square: Bool

    public init(column: Int, hollow: Bool = false, role: GraphRole, square: Bool = false) {
        self.column = column
        self.hollow = hollow
        self.role = role
        self.square = square
    }
}

/// One line of a row's cell, from one column at one height to another.
/// A segment whose columns differ is a curve.
public struct GraphSegment: Equatable, Sendable {
    /// Where a segment starts or ends vertically: the row's top or bottom
    /// edge (so lines run on across rows of any height) or its node.
    public enum End: Equatable, Sendable {
        case top, node, bottom
    }

    public var from: Int
    public var to: Int
    public var start: End
    public var end: End
    public var role: GraphRole
    public var dashed: Bool

    public init(from: Int, to: Int, start: End, end: End, role: GraphRole, dashed: Bool = false) {
        self.from = from
        self.to = to
        self.start = start
        self.end = end
        self.role = role
        self.dashed = dashed
    }
}

/// What one row of History draws at its leading edge: at most one node,
/// its lines, and the bars of a shallow clone's end.
public struct GraphCell: Equatable, Sendable {
    public var node: GraphNode?
    public var segments: [GraphSegment]
    /// Columns that end in a short bar across the lane at the node's
    /// height (a shallow clone's history ends there).
    public var bars: [Int]

    public init(node: GraphNode? = nil, segments: [GraphSegment] = [], bars: [Int] = []) {
        self.node = node
        self.segments = segments
        self.bars = bars
    }

    public static let empty = GraphCell()
}

/// Turns the daemon's per-row graph (`GraphRow`: a node's lane and its
/// pass, merge and fork edges) into what a row draws, and that into
/// geometry. The daemon computes the lanes; this only decides each line's
/// role, where lines stop short of a node, and folds a fourth lane and
/// later into the third.
public enum GraphLayout {
    /// The most lanes a list draws; a later lane folds into the last.
    public static let maxLanes = 3

    /// The column a lane is drawn in.
    public static func column(_ lane: Int) -> Int { min(max(lane, 0), maxLanes - 1) }

    /// How many lanes a list of rows needs, at least one, at most `maxLanes`.
    public static func lanes(_ rows: [GraphRow]) -> Int {
        min(max(rows.map(\.lanes).max() ?? 1, 1), maxLanes)
    }

    /// A commit's role: the base's when the base has it (incoming, or the
    /// shared history below the merge-base), the branch's own in Branch
    /// and Branch + base, and in All the branch's own only on the HEAD's
    /// lane.
    public static func role(_ c: HistoryCommit, scope: GitLogScope, headLane: Int) -> GraphRole {
        if scope == .branch { return .head }
        if c.incoming || c.onBase { return .base }
        if scope == .base { return .head }
        return c.graph.lane == headLane ? .head : .other
    }

    /// Walks the rows top-down and carries each column's role from the
    /// node that started its line, so a line keeps the ink of where it
    /// comes from until it ends in another node.
    public struct Tracer: Equatable, Sendable {
        /// The lines leaving the last row's bottom, by column, with role.
        public private(set) var carried: [Int: GraphRole] = [:]

        public init() {}

        /// A commit's row. `showNode` false draws the row as a joint
        /// without a dot (the merge-base separator); `fromAbove` adds a
        /// dashed line from the top into the node (the working tree above
        /// HEAD); `down` adds a line from the node to the bottom when the
        /// daemon drew none (the list's end row continues it).
        public mutating func commit(_ c: HistoryCommit, role: GraphRole, hollow: Bool = false, showNode: Bool = true,
                                    fromAbove: Bool = false, down: Bool = false) -> GraphCell {
            let lane = c.graph.lane
            var segs: [GraphSegment] = []
            var next: [Int: GraphRole] = [:]
            if fromAbove {
                segs.append(GraphSegment(from: lane, to: lane, start: .top, end: .node, role: .head, dashed: true))
            }
            var forked = false
            for e in c.graph.edges {
                switch e.kind {
                case "pass":
                    let r = carried[e.from] ?? .other
                    segs.append(GraphSegment(from: e.from, to: e.to, start: .top, end: .bottom, role: r))
                    next[e.to] = r
                case "merge":
                    segs.append(GraphSegment(from: e.from, to: lane, start: .top, end: .node, role: carried[e.from] ?? role))
                case "fork":
                    segs.append(GraphSegment(from: lane, to: e.to, start: .node, end: .bottom, role: role))
                    next[e.to] = role
                    forked = true
                default:
                    continue
                }
            }
            if down, !forked {
                segs.append(GraphSegment(from: lane, to: lane, start: .node, end: .bottom, role: role))
                next[lane] = role
            }
            carried = next
            return GraphCell(node: showNode ? GraphNode(column: lane, hollow: hollow, role: role) : nil, segments: segs)
        }

        /// The working tree's row above HEAD: a ring on HEAD's lane and a
        /// dashed line down into HEAD's row.
        public func workingTree(lane: Int) -> GraphCell {
            GraphCell(node: GraphNode(column: lane, hollow: true, role: .head),
                      segments: [GraphSegment(from: lane, to: lane, start: .node, end: .bottom, role: .head, dashed: true)])
        }

        /// A row between commits (a file of an opened commit): the lines
        /// run straight through it.
        public func through() -> GraphCell {
            GraphCell(segments: carried.keys.sorted().map { c in
                GraphSegment(from: c, to: c, start: .top, end: .bottom, role: carried[c] ?? .other)
            })
        }

        /// The list's last row: every line ends at the row's middle –
        /// dashed while more can be loaded, with a bar where a shallow
        /// clone's history ends, plain where the branch meets its base.
        public mutating func end(dashed: Bool = false, bar: Bool = false) -> GraphCell {
            let cols = carried.keys.sorted()
            let cell = GraphCell(segments: cols.map { c in
                GraphSegment(from: c, to: c, start: .top, end: .node, role: carried[c] ?? .other, dashed: dashed)
            }, bars: bar ? cols : [])
            carried = [:]
            return cell
        }
    }

    // MARK: Geometry

    /// A point in a row's cell, from its top leading corner.
    public struct Point: Equatable, Sendable {
        public var x: Double
        public var y: Double

        public init(_ x: Double, _ y: Double) {
            self.x = x
            self.y = y
        }
    }

    /// A segment as drawn: a straight line, or a curve whose control
    /// points keep it vertical at both ends.
    public struct Stroke: Equatable, Sendable {
        public var from: Point
        public var to: Point
        /// The two control points of a curve; nil for a straight line.
        public var controls: (Point, Point)?
        public var role: GraphRole
        public var dashed: Bool

        public static func == (a: Stroke, b: Stroke) -> Bool {
            a.from == b.from && a.to == b.to && a.role == b.role && a.dashed == b.dashed
                && a.controls?.0 == b.controls?.0 && a.controls?.1 == b.controls?.1
        }
    }

    /// The measures of a row's cell: lane width (`graph-lane-w`), the
    /// node's centre from the row's top, the row's height, and the node's
    /// outer diameter (`dot`).
    public struct Metrics: Equatable, Sendable {
        public var laneWidth: Double
        public var nodeY: Double
        public var height: Double
        public var dot: Double

        public init(laneWidth: Double, nodeY: Double, height: Double, dot: Double) {
            self.laneWidth = laneWidth
            self.nodeY = nodeY
            self.height = height
            self.dot = dot
        }

        /// The centre of a column.
        public func x(_ column: Int) -> Double { Double(GraphLayout.column(column)) * laneWidth + laneWidth / 2 }
    }

    /// A cell's segments as strokes. A straight line into or out of a
    /// node stops at the node's edge (a hollow node keeps its ring free);
    /// a curve meets the node's centre, under the dot.
    public static func strokes(_ cell: GraphCell, _ m: Metrics) -> [Stroke] {
        let gap = cell.node == nil ? 0 : m.dot / 2
        return cell.segments.map { s in
            let x1 = m.x(s.from), x2 = m.x(s.to)
            func y(_ e: GraphSegment.End) -> Double {
                switch e {
                case .top: 0
                case .node: m.nodeY
                case .bottom: m.height
                }
            }
            var y1 = y(s.start), y2 = y(s.end)
            if x1 == x2 {
                if s.start == .node { y1 += gap }
                if s.end == .node { y2 -= gap }
                return Stroke(from: Point(x1, y1), to: Point(x2, y2), controls: nil, role: s.role, dashed: s.dashed)
            }
            let mid = (y1 + y2) / 2
            return Stroke(from: Point(x1, y1), to: Point(x2, y2), controls: (Point(x1, mid), Point(x2, mid)), role: s.role, dashed: s.dashed)
        }
    }
}
