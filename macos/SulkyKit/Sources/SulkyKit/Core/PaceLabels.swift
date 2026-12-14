import CoreGraphics
import Foundation

/// Where the Usage window's pace chart puts its words (UsagePace): “even
/// use” beside the dashed diagonal, “now” beside the latest reading and the
/// run-out time at the projection's end. The chart's lines are known, so
/// each label takes the first position of its list whose box meets none of
/// them – the curve, the diagonal, the projection, the point, the labels
/// placed before – and otherwise the one it meets least. Pure: sizes and
/// the plot area come from the chart, which draws the words in the boxes
/// this returns, so what is checked here is what the window shows.
public enum PaceLabels {
    /// Where a label sits beside its point, as Swift Charts' annotation
    /// positions say it.
    public enum Side: Equatable, Sendable {
        case top, leading, trailing, bottom
        case topLeading, topTrailing, bottomLeading, bottomTrailing
    }

    public struct Input: Sendable {
        /// The plot area in points, as the chart reports it (without its axis labels).
        public var plot: CGSize
        /// The share the y axis ends at (a little above 1; more with a run-out label).
        public var yMax: Double
        /// The latest reading: share used, and where it stands on the x axis (0…1).
        public var nowShare: Double?
        public var nowX: Double
        /// The reported readings as (x 0…1, share), oldest first.
        public var curve: [CGPoint]
        /// Where the projection runs out (x 0…1, share 1), when ahead.
        public var runsOutX: Double?
        public var evenSize: CGSize
        public var nowSize: CGSize
        public var runOutSize: CGSize

        public init(plot: CGSize, yMax: Double, nowShare: Double?, nowX: Double, curve: [CGPoint], runsOutX: Double?,
                    evenSize: CGSize, nowSize: CGSize, runOutSize: CGSize) {
            self.plot = plot
            self.yMax = yMax
            self.nowShare = nowShare
            self.nowX = nowX
            self.curve = curve
            self.runsOutX = runsOutX
            self.evenSize = evenSize
            self.nowSize = nowSize
            self.runOutSize = runOutSize
        }
    }

    public struct Placement: Equatable, Sendable {
        /// The start of the “even use” text, vertically centred: x 0…1 and share (the label hangs on the trailing side of that point).
        public var even: CGPoint
        public var now: Side
        public var runOut: Side
        /// Each word's box in the plot area's points (origin top left).
        public var evenBox: CGRect
        public var nowBox: CGRect?
        public var runOutBox: CGRect?
    }

    /// The y axis's end: room above 100 % for the run-out label.
    public static func yMax(runsOut: Bool) -> Double { runsOut ? 1.2 : 1.05 }

    /// The gap between a label and the point or line it belongs to.
    public static let gap: CGFloat = 6

    public static func place(_ i: Input) -> Placement {
        let w = i.plot.width, h = i.plot.height
        guard w > 0, h > 0, i.yMax > 0 else {
            return Placement(even: CGPoint(x: 0.85, y: 0.5), now: .topLeading, runOut: .top, evenBox: .zero, nowBox: nil, runOutBox: nil)
        }
        func px(_ x: Double) -> CGFloat { CGFloat(x) * w }
        func py(_ share: Double) -> CGFloat { h * CGFloat(1 - share / i.yMax) }
        let bounds = CGRect(origin: .zero, size: i.plot)

        // What a label must keep clear of, as points along the lines.
        var obstacles: [CGPoint] = []
        func line(_ a: CGPoint, _ b: CGPoint) {
            let n = max(2, Int(hypot(b.x - a.x, b.y - a.y) / 3))
            for k in 0...n {
                let t = CGFloat(k) / CGFloat(n)
                obstacles.append(CGPoint(x: a.x + (b.x - a.x) * t, y: a.y + (b.y - a.y) * t))
            }
        }
        line(CGPoint(x: px(0), y: py(0)), CGPoint(x: px(1), y: py(1)))
        for (a, b) in zip(i.curve, i.curve.dropFirst()) { line(CGPoint(x: px(a.x), y: py(a.y)), CGPoint(x: px(b.x), y: py(b.y))) }
        var dot: CGPoint?
        if let share = i.nowShare {
            let d = CGPoint(x: px(i.nowX), y: py(share))
            dot = d
            // The point itself, with its radius.
            for dx in stride(from: -3.0, through: 3.0, by: 1.5) { for dy in stride(from: -3.0, through: 3.0, by: 1.5) {
                obstacles.append(CGPoint(x: d.x + dx, y: d.y + dy))
            } }
            if let ro = i.runsOutX { line(d, CGPoint(x: px(ro), y: py(1))) }
        }

        func clamped(_ r: CGRect) -> CGRect {
            var r = r
            r.origin.x = min(max(0, r.origin.x), max(0, w - r.width))
            r.origin.y = min(max(0, r.origin.y), max(0, h - r.height))
            return r
        }
        func rect(_ size: CGSize, at p: CGPoint, _ side: Side) -> CGRect {
            let g = gap
            let o: CGPoint
            switch side {
            case .top: o = CGPoint(x: p.x - size.width / 2, y: p.y - g - size.height)
            case .bottom: o = CGPoint(x: p.x - size.width / 2, y: p.y + g)
            case .leading: o = CGPoint(x: p.x - g - size.width, y: p.y - size.height / 2)
            case .trailing: o = CGPoint(x: p.x + g, y: p.y - size.height / 2)
            case .topLeading: o = CGPoint(x: p.x - g - size.width, y: p.y - g - size.height)
            case .topTrailing: o = CGPoint(x: p.x + g, y: p.y - g - size.height)
            case .bottomLeading: o = CGPoint(x: p.x - g - size.width, y: p.y + g)
            case .bottomTrailing: o = CGPoint(x: p.x + g, y: p.y + g)
            }
            return clamped(CGRect(origin: o, size: size))
        }
        func penalty(_ r: CGRect, placed: [CGRect]) -> Int {
            let box = r.insetBy(dx: -2, dy: -2)
            var n = obstacles.filter { box.contains($0) }.count
            n += placed.filter { $0.insetBy(dx: -2, dy: -2).intersects(r) }.count * 100
            if !bounds.insetBy(dx: -0.5, dy: -0.5).contains(r) { n += 1000 }
            return n
        }
        func best<T>(_ candidates: [(T, CGRect)], placed: [CGRect]) -> (T, CGRect)? {
            var winner: (T, CGRect)?
            var least = Int.max
            for c in candidates {
                let p = penalty(c.1, placed: placed)
                if p < least { least = p; winner = c }
                if p == 0 { break }
            }
            return winner
        }

        var placed: [CGRect] = []

        // The run-out time: above the line's end, else left of it.
        var runOut = Side.top
        var runOutBox: CGRect?
        if let ro = i.runsOutX {
            let p = CGPoint(x: px(ro), y: py(1))
            let c = [Side.top, .leading, .bottom].map { ($0, rect(i.runOutSize, at: p, $0)) }
            if let (side, r) = best(c, placed: placed) { runOut = side; runOutBox = r; placed.append(r) }
        }

        // “now”: on the side of the point where no line runs.
        var now = Side.topLeading
        var nowBox: CGRect?
        if let d = dot, let share = i.nowShare {
            let above = Double(share) > i.nowX
            let order: [Side] = above
                ? [.topLeading, .leading, .bottomTrailing, .topTrailing, .bottomLeading, .trailing]
                : [.bottomTrailing, .trailing, .topTrailing, .bottomLeading, .topLeading, .leading]
            if let (side, r) = best(order.map { ($0, rect(i.nowSize, at: d, $0)) }, placed: placed) { now = side; nowBox = r; placed.append(r) }
        }

        // “even use”: under the diagonal, toward its end; above it when
        // something stands there.
        var candidates: [(CGPoint, CGRect)] = []
        let half = i.evenSize.width / 2
        func diagonalY(_ x: CGFloat) -> CGFloat { py(Double(x / w)) }
        let ends: [CGFloat] = [0.97, 0.85, 0.72, 0.59, 0.46, 0.33]
        for end in ends {
            let right = end * w, left = right - i.evenSize.width
            let top = diagonalY(left) + 6
            candidates.append((CGPoint(x: (left + half) / w, y: 0), CGRect(x: left, y: top, width: i.evenSize.width, height: i.evenSize.height)))
        }
        for end in ends.reversed() {
            let right = end * w, left = right - i.evenSize.width
            let bottom = diagonalY(right) - 6
            candidates.append((CGPoint(x: (left + half) / w, y: 0), CGRect(x: left, y: bottom - i.evenSize.height, width: i.evenSize.width, height: i.evenSize.height)))
        }
        candidates = candidates.filter { $0.1.minX >= 0 && $0.1.maxX <= w && $0.1.minY >= 0 && $0.1.maxY <= h }
        var even = CGPoint(x: 0.85, y: 0.5)
        var evenBox = rect(i.evenSize, at: CGPoint(x: 0.85 * w, y: h / 2), .trailing)
        if let (_, r) = best(candidates, placed: placed) {
            // The box's leading edge and centre as x 0…1 and share.
            even = CGPoint(x: r.minX / w, y: (1 - r.midY / h) * i.yMax)
            evenBox = r
        }
        return Placement(even: even, now: now, runOut: runOut, evenBox: evenBox, nowBox: nowBox, runOutBox: runOutBox)
    }
}
