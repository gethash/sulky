import Foundation

/// Loads the activity line’s thinking words from SpinnerWords.json in the
/// app bundle.
public struct SpinnerWords: Decodable, Equatable, Sendable {
    public var standard: [String]
    public var easterEggs: [String]

    public init(standard: [String], easterEggs: [String] = []) {
        self.standard = standard
        self.easterEggs = easterEggs
    }

    public static func decode(_ data: Data) throws -> Self {
        try JSONDecoder().decode(Self.self, from: data)
    }

    /// The word of a fixed clock (gallery, tests): always the same one.
    public var settled: String { standard.first ?? easterEggs.first ?? "" }
}

/// Picks the next word: one pick in `eggOdds` from the easter eggs, and
/// none of the last `recentLimit` picks again. A list too short for that
/// gives the word picked longest ago, so a word never follows itself
/// while there is another.
public struct SpinnerPicker: Sendable {
    public let words: SpinnerWords
    public let recentLimit: Int
    public let eggOdds: Int
    /// The last picks, oldest first.
    public private(set) var recent: [String] = []

    public init(words: SpinnerWords, recentLimit: Int = 60, eggOdds: Int = 25) {
        self.words = words
        self.recentLimit = max(0, recentLimit)
        self.eggOdds = max(1, eggOdds)
    }

    public mutating func next(using rng: inout some RandomNumberGenerator) -> String {
        let egg = !words.easterEggs.isEmpty && Int.random(in: 0..<eggOdds, using: &rng) == 0
        var list = egg ? words.easterEggs : words.standard
        if list.isEmpty { list = words.easterEggs }
        guard !list.isEmpty else { return "" }
        let blocked = Set(recent)
        let fresh = list.filter { !blocked.contains($0) }
        let word: String
        if let w = fresh.randomElement(using: &rng) {
            word = w
        } else {
            // Every word is recent: the one picked longest ago.
            word = list.min { (recent.lastIndex(of: $0) ?? -1) < (recent.lastIndex(of: $1) ?? -1) } ?? list[0]
        }
        recent.append(word)
        if recent.count > recentLimit { recent.removeFirst(recent.count - recentLimit) }
        return word
    }
}

/// Crossfade between activity words without moving the surrounding status
/// line.
public enum SpinnerMotion {
    /// No output for this long: quiet (the cursor stops, words hold longer).
    public static let quietAfter = 3.0
    /// The old text fades, rises and blurs over this long.
    public static let outDuration = 0.28
    /// The new text starts this long after the change…
    public static let inDelay = 0.10
    /// …and fades in over this long.
    public static let inDuration = 0.38
    /// The width blends from the old text to the new over this long.
    public static let widthDuration = 0.42
    /// The whole change: after it the old text is gone.
    public static let transition = max(outDuration, inDelay + inDuration, widthDuration)
    /// How far a text rises out and comes up from, and how blurred.
    public static let rise = 3.0
    public static let blur = 2.5

    /// How a text looks at a moment of the change.
    public struct Face: Equatable, Sendable {
        public var opacity: Double
        public var blur: Double
        /// Downward offset (negative: up).
        public var y: Double

        public init(opacity: Double, blur: Double, y: Double) {
            self.opacity = opacity
            self.blur = blur
            self.y = y
        }

        /// A text that stands.
        public static let settled = Face(opacity: 1, blur: 0, y: 0)
    }

    /// Smoothstep: slow at both ends.
    public static func ease(_ t: Double) -> Double {
        let x = clamp(t)
        return x * x * (3 - 2 * x)
    }

    /// The outgoing text, `t` after the change: up 3, blurred 2.5, gone.
    public static func outgoing(at t: Double) -> Face {
        let q = ease(t / outDuration)
        return Face(opacity: 1 - q, blur: blur * q, y: -rise * q)
    }

    /// The incoming text, `t` after the change: from 3 below and blurred,
    /// in place after `inDelay + inDuration`.
    public static func incoming(at t: Double) -> Face {
        let q = ease((t - inDelay) / inDuration)
        return Face(opacity: q, blur: blur * (1 - q), y: rise * (1 - q))
    }

    /// The width's blend from the old text to the new, `t` after the change.
    public static func widthProgress(at t: Double) -> Double { ease(t / widthDuration) }

    /// The speed's energy: 1 at a chunk, decaying toward 0.08 at 1.5 per
    /// second (the prototype's per-frame decay, integrated).
    public static func energy(sinceOutput t: Double) -> Double { 0.08 + 0.92 * exp(-1.5 * max(0, t)) }

    /// How fast the dots' phase advances, per second.
    public static func phaseRate(energy: Double) -> Double { 0.35 + 0.65 * energy }

    /// Dot i (0...2) at a phase: how high it rises (up to 1.5) and its
    /// opacity (0.28…1); no scaling.
    public static func dot(_ i: Int, phase: Double) -> (lift: Double, opacity: Double) {
        let s = max(0, sin(phase * 2 * .pi * 0.9 - Double(i) * 0.9))
        return (1.5 * s, 0.28 + 0.72 * s)
    }

    /// How long a word stays: 5.2–7.2 s while output flows, 10–12 s when
    /// quiet; `fraction` (0..<1) is drawn once per word.
    public static func hold(quiet: Bool, fraction: Double) -> Double {
        (quiet ? 10 : 5.2) + 2 * clamp(fraction)
    }

    static func clamp(_ x: Double) -> Double { min(1, max(0, x)) }
}

/// What the activity line shows from frame to frame: a joke word or the
/// real line, the text it changes from while the change runs, and the
/// dots' phase. The app advances it on every frame of its timeline.
public struct SpinnerLine: Sendable {
    public enum Content: Hashable, Sendable {
        /// A joke word instead of “Thinking”.
        case word(String)
        /// Real work: “Editing %@” with its argument.
        case line(String, argument: String)
    }

    public private(set) var current: Content?
    /// The text the current one replaces, until the change has run.
    public private(set) var previous: Content?
    /// When the current text started to come in; distant past when it
    /// stood from the start or changed in place.
    public private(set) var changedAt = Date.distantPast
    /// When the current text was taken, for the word's hold.
    public private(set) var takenAt = Date.distantPast
    public private(set) var phase = 0.0
    private var lastFrame: Date?
    private var holdFraction = 0.5

    public init() {}

    /// Moves the line to `now`. A thinking turn keeps its word for its
    /// hold, then takes `pick()`; real work shows `what` with `argument`.
    /// Not `animated` (Reduce Motion, a fixed clock), a change happens in
    /// place. `fraction` draws the next word's hold (0..<1).
    public mutating func advance(to now: Date, thinking: Bool, what: String, argument: String, lastOutput: Date,
                                 animated: Bool, pick: () -> String, fraction: () -> Double) {
        let quiet = now.timeIntervalSince(lastOutput)
        if let lastFrame {
            // Frames far apart (a paused timeline) move the dots no more
            // than one frame's worth.
            let dt = min(0.05, max(0, now.timeIntervalSince(lastFrame)))
            phase += dt * SpinnerMotion.phaseRate(energy: SpinnerMotion.energy(sinceOutput: quiet))
        }
        lastFrame = now
        if previous != nil, elapsed(at: now) >= SpinnerMotion.transition { previous = nil }

        let next: Content?
        if thinking {
            if case .word = current,
               now.timeIntervalSince(takenAt) < SpinnerMotion.hold(quiet: quiet >= SpinnerMotion.quietAfter, fraction: holdFraction) {
                next = nil
            } else {
                next = .word(pick())
            }
        } else {
            let line = Content.line(what, argument: argument)
            next = current == line ? nil : line
        }
        guard let next else { return }
        let first = current == nil
        previous = first || !animated ? nil : current
        changedAt = first || !animated ? .distantPast : now
        current = next
        takenAt = now
        holdFraction = fraction()
    }

    /// Time since the current text started to come in.
    public func elapsed(at now: Date) -> Double { now.timeIntervalSince(changedAt) }
}
