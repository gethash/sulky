import Foundation

/// How the activity line's dot display moves (boards “The activity block
/// and its dot display”, “The dots react”): a new word lights it column by
/// column, streaming keeps it lit with the cursor row blinking, silence
/// lets the lit dots sink toward the unlit ones, the next chunk brings them
/// back. Brightness says how busy the agent is. Under Reduce Motion the
/// display is lit and still.
public enum ActivityDisplayMotion {
    /// Two cells of five columns.
    public static let columns = 10
    /// One column lights this long after the one before it: about 0.3 s
    /// for the ten, as an old LCD redraws.
    public static let columnDelay = 0.03
    /// The cursor row's blink, on and off, while chunks arrive.
    public static let blink = 0.6
    /// Without a chunk this long, the cursor row stands and the dots sink.
    public static let quietAfter = 3.0
    /// The next chunk brings the dots back to full in this time.
    public static let recover = 0.15
    /// What an unlit dot shows, as a share of `ink`; a lit dot never sinks
    /// below `floor`.
    public static let unlit = 0.14
    public static let floor = 0.45

    /// Whether the activity line says “quiet for …” beside the turn's time:
    /// after the quiet threshold, and only when the agent has said something
    /// this turn. A turn that has said nothing yet is quiet for exactly its
    /// own length, which the turn's time already tells.
    public static func saysQuiet(quiet: Double, turn: Double) -> Bool {
        quiet >= quietAfter && turn - quiet >= 1
    }

    /// The lit dots' level after `quiet` seconds without a chunk: full
    /// until 3 s, 75 % at 6 s, 55 % at 10 s, then down to the 45 % floor.
    public static func level(quiet: Double) -> Double {
        let steps: [(t: Double, v: Double)] = [(quietAfter, 1), (6, 0.75), (10, 0.55), (14, floor)]
        guard quiet > steps[0].t else { return 1 }
        for (a, b) in zip(steps, steps.dropFirst()) where quiet <= b.t {
            return a.v + (b.v - a.v) * (quiet - a.t) / (b.t - a.t)
        }
        return floor
    }

    /// How far column `column` (0…9, both cells) has lit, 0…1, `sinceWord`
    /// seconds after a new word came: each column takes one delay to come
    /// up, starting one delay after the column before it.
    public static func column(_ column: Int, sinceWord: Double) -> Double {
        // Rounded to a millionth, so a column that is due exactly is full
        // (or still dark) despite the delays' binary rounding.
        let r = ((sinceWord - Double(column) * columnDelay) / columnDelay * 1e6).rounded() / 1e6
        return min(1, max(0, r))
    }

    /// Whether the cursor row shows: it blinks while chunks arrive, stands
    /// once the output is quiet.
    public static func cursorVisible(at time: Double, quiet: Double) -> Bool {
        quiet >= quietAfter || Int((time / blink).rounded(.down)) % 2 == 0
    }

    /// The opacity a lit dot is drawn with: between the unlit share and
    /// `level`, as far as its column has lit.
    public static func opacity(level: Double, lit: Double) -> Double {
        unlit + (level - unlit) * lit
    }

    /// Follows the sinking level down as it is, and back up within
    /// `recover` when a chunk arrives, so the display never jumps to full.
    public struct Follower: Equatable, Sendable {
        public private(set) var shown = 1.0
        private var at: Double?

        public init() {}

        public mutating func advance(to target: Double, at time: Double) -> Double {
            let dt = at.map { max(0, time - $0) } ?? 0
            at = time
            if target <= shown {
                shown = target
            } else {
                let next = shown + dt / ActivityDisplayMotion.recover * (1 - ActivityDisplayMotion.floor)
                shown = next >= target - 1e-9 ? target : next
            }
            return shown
        }
    }
}
