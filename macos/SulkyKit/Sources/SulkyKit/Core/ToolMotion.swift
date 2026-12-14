import Foundation

/// The transcript's tool icons that work while their call runs: which
/// kinds have one and where each moving part stands at a time. Geometry in
/// the icon's 16 × 16 box, times in seconds; `t` nil is the icon at rest
/// (a call that ended, Reduce Motion), the same shape as a moving one,
/// never a jump.
public enum ToolMotion {
    /// The kinds with a drawn icon; the rest keep their SF Symbol (think's
    /// brain, a decision's check, delete, move, a mode switch).
    public enum Kind: String, CaseIterable, Sendable {
        case fetch, read, search, edit, execute, other

        /// By the call's ACP kind; unknown kinds are `other` (the gear).
        public init?(toolKind: String) {
            switch toolKind {
            case "fetch": self = .fetch
            case "read": self = .read
            case "search": self = .search
            case "edit": self = .edit
            case "execute": self = .execute
            case "think", "delete", "move", "switch_mode", "policy": return nil
            default: self = .other
            }
        }
    }

    /// The globe's radius.
    public static let radius = 6.5

    /// One meridian of the globe: half an ellipse from pole to pole, `rx`
    /// wide (negative: on the left), faded toward the limb. `rx` 0 draws
    /// it as a straight line.
    public struct Meridian: Equatable, Sendable {
        public var rx: Double
        public var opacity: Double
    }

    /// The globe's three meridians, 60° apart, turning east at 50°/s; at
    /// rest turned 25°.
    public static func meridians(at t: Double?) -> [Meridian] {
        let rot = (t.map { $0 * 50 } ?? 25) * .pi / 180
        return (0..<3).map { k in
            // The longitude folded into −90°…90°: the meridian in front.
            var l = (rot + Double(k) * .pi / 3 + .pi / 2).truncatingRemainder(dividingBy: .pi)
            if l < 0 { l += .pi }
            l -= .pi / 2
            let rx = radius * sin(l)
            return Meridian(rx: abs(rx) < 0.15 ? 0 : rx, opacity: 0.35 + 0.65 * cos(l))
        }
    }

    /// The book's turning page: its free edge at `x`, lifted `lift`; nil
    /// while it rests (0.5 s after each 0.7 s turn, and at rest).
    public static func page(at t: Double?) -> (x: Double, lift: Double)? {
        guard let t else { return nil }
        let cycle = positive(t, 1.2)
        guard cycle < 0.7 else { return nil }
        let th = SpinnerMotion.ease(cycle / 0.7) * .pi
        return (8 + 6.5 * cos(th), 1.6 * sin(th))
    }

    /// The lens's offset: a circle of 0.9 every 1.4 s.
    public static func lens(at t: Double?) -> (x: Double, y: Double) {
        guard let t else { return (0, 0) }
        let a = t * 2 * .pi / 1.4
        return (0.9 * cos(a), 0.9 * sin(a))
    }

    /// The pencil: its tilt in degrees about its tip (±6° every 0.45 s)
    /// and its drift to the right (1.6 every 1.35 s, then back).
    public static func pencil(at t: Double?) -> (degrees: Double, x: Double) {
        guard let t else { return (0, 0) }
        return (6 * sin(t * 2 * .pi / 0.45), positive(t, 1.35) / 1.35 * 1.6 - 0.8)
    }

    /// The terminal's typed line after the prompt: a step of 1.4 every
    /// 0.16 s from nothing to four, held a step, then over; at rest three.
    public static func typed(at t: Double?) -> Double {
        let steps = t.map { Int(positive($0, 0.96) / 0.16) % 6 } ?? 3
        return Double(min(steps, 4)) * 1.4
    }

    /// The gear's turn in degrees: 60°/s.
    public static func gear(at t: Double?) -> Double {
        guard let t else { return 0 }
        return positive(t * 60, 360)
    }

    /// One clock for every icon: seconds that wrap where all the motions
    /// repeat (1512 s), so a long run keeps its precision.
    public static func clock(_ date: Date) -> Double {
        positive(date.timeIntervalSinceReferenceDate, 1512)
    }

    static func positive(_ x: Double, _ m: Double) -> Double {
        let r = x.truncatingRemainder(dividingBy: m)
        return r < 0 ? r + m : r
    }
}
