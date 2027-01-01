import Foundation

/// What the app did just before its main thread stopped answering, kept
/// for the stall's report. The app hung twice on 2027-01-01, once right
/// after a workspace switch, the main thread in the transcript's lazy stack
/// layout: macOS's hang report shows where the thread runs, never what
/// set it off. Two rings, so a loop that repeats geometry every pass does
/// not push the rarer events out: `notes` (a switch, a scroll asked for,
/// entries loaded above) and `geometry` (the transcript's scroll geometry
/// as it changes). Times are seconds on one monotonic clock.
public struct HangTrail: Equatable, Sendable {
    public struct Note: Equatable, Sendable {
        public let at: Double
        public let what: String
    }

    /// The transcript's scroll geometry in whole points; `count` how many
    /// times in a row it came unchanged.
    public struct Geometry: Equatable, Sendable {
        public let at: Double
        public let content: Int
        public let viewport: Int
        public let offset: Int
        public var count: Int
    }

    public static let noteCap = 32
    public static let geometryCap = 64

    public private(set) var notes: [Note] = []
    public private(set) var geometry: [Geometry] = []

    public init() {}

    public mutating func note(_ what: String, at: Double) {
        notes.append(Note(at: at, what: what))
        if notes.count > Self.noteCap { notes.removeFirst(notes.count - Self.noteCap) }
    }

    public mutating func geometry(content: Double, viewport: Double, offset: Double, at: Double) {
        let g = Geometry(at: at, content: Int(content.rounded()), viewport: Int(viewport.rounded()), offset: Int(offset.rounded()), count: 1)
        if let last = geometry.last, last.content == g.content, last.viewport == g.viewport, last.offset == g.offset {
            geometry[geometry.count - 1].count += 1
            return
        }
        geometry.append(g)
        if geometry.count > Self.geometryCap { geometry.removeFirst(geometry.count - Self.geometryCap) }
    }

    /// Two lines: the notes, then the geometry, newest first, each with
    /// how long before `now` it came. A geometry that swings between the
    /// same values shows as such.
    public func report(now: Double) -> String {
        func ago(_ at: Double) -> String { String(format: "%.2fs", now - at) }
        let n = notes.reversed().map { "\(ago($0.at)) \($0.what)" }
        let g = geometry.reversed().map { g in
            "\(ago(g.at)) content \(g.content) view \(g.viewport) offset \(g.offset)" + (g.count > 1 ? " ×\(g.count)" : "")
        }
        return "notes: " + (n.isEmpty ? "none" : n.joined(separator: ", "))
            + " | geometry: " + (g.isEmpty ? "none" : g.joined(separator: ", "))
    }
}

/// Whether the main thread answers: another thread sends it a ping about
/// once a second, one at a time, and checks how long the ping waits. A
/// ping unanswered for `threshold` seconds is a stall, reported once when
/// it begins, once more at `again` seconds, and when the answer ends it.
/// Measured from the ping, not from the last answer, so a check that runs
/// late (timers in an app in the background) is no stall.
public struct StallWatch: Equatable, Sendable {
    public static let threshold = 2.5
    public static let again = 10.0

    public enum Change: Equatable, Sendable {
        /// The ping has waited this many seconds.
        case began(late: Double)
        /// Still waiting, this many seconds now.
        case still(late: Double)
        /// Answered after this many seconds.
        case ended(after: Double)
    }

    /// When the ping that waits for its answer went out.
    public private(set) var pingSince: Double?
    private var reported = false
    private var reportedAgain = false

    public init() {}

    /// Whether to send a ping now: not while one waits.
    public mutating func ping(at: Double) -> Bool {
        guard pingSince == nil else { return false }
        pingSince = at
        return true
    }

    /// The main thread answered the ping.
    public mutating func answered(at: Double) -> Change? {
        defer {
            pingSince = nil
            reported = false
            reportedAgain = false
        }
        guard reported, let since = pingSince else { return nil }
        return .ended(after: at - since)
    }

    /// The watching thread's check.
    public mutating func check(at: Double) -> Change? {
        guard let since = pingSince else { return nil }
        let late = at - since
        guard late > Self.threshold else { return nil }
        if !reported {
            reported = true
            return .began(late: late)
        }
        if late > Self.again, !reportedAgain {
            reportedAgain = true
            return .still(late: late)
        }
        return nil
    }
}
