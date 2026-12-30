import Foundation

/// Watches for a blank transcript: one with rows that shows none of them,
/// as was seen (once, perhaps after coming back from another app) until
/// the person scrolled. It only reports, so the cause can be found: what
/// the view stood at and what happened to it just before. It never
/// scrolls.
///
/// The view feeds it the rows the scroll view reports in view and the
/// events that may matter (its own scrolls, a session switch, the window
/// coming back); times are seconds on one monotonic clock.
public struct TranscriptBlankWatch: Equatable, Sendable {
    public struct Event: Equatable, Sendable {
        public let at: Double
        public let what: String

        public init(at: Double, what: String) {
            self.at = at
            self.what = what
        }
    }

    /// How the view's rows changed, as far as a report goes.
    public enum Change: Equatable, Sendable {
        /// It went blank: `stillBlank` decides a moment later whether to
        /// report, once the layout that made it so has settled.
        case wentBlank
        /// A blank stretch that was reported drew rows again after this
        /// many seconds.
        case drewAgain(after: Double)
    }

    /// The newest events, oldest first; at most `cap`.
    public private(set) var events: [Event] = []
    public static let cap = 16
    /// When the current blank stretch began; nil while rows show.
    public private(set) var blankSince: Double?
    /// The current stretch was reported: once per stretch.
    private var reported = false

    public init() {}

    public mutating func record(_ what: String, at: Double) {
        events.append(Event(at: at, what: what))
        if events.count > Self.cap { events.removeFirst(events.count - Self.cap) }
    }

    /// The rows in view: `rows` of the shown run's `blocks`, and whether
    /// part of an earlier run shows (its rows count as rows). Nothing to
    /// show is not blank.
    public mutating func rows(_ rows: Int, blocks: Int, earlierRun: Bool, at: Double) -> Change? {
        let blank = blocks > 0 && rows == 0 && !earlierRun
        switch (blankSince, blank) {
        case (nil, true):
            blankSince = at
            reported = false
            return .wentBlank
        case (let since?, false):
            blankSince = nil
            defer { reported = false }
            return reported ? .drewAgain(after: at - since) : nil
        default:
            return nil
        }
    }

    /// Still blank a moment after it went so: true once per stretch, when
    /// the view should log `report`.
    public mutating func stillBlank() -> Bool {
        guard blankSince != nil, !reported else { return false }
        reported = true
        return true
    }

    /// One line: where the view stands, its rows, and the events of the
    /// last `window` seconds, newest first, with how long ago.
    public func report(now: Double, geometry: TranscriptFollow.Geometry?, rows: Int, blocks: Int,
                       following: Bool, hand: Bool, window: Double = 30) -> String {
        var parts: [String] = []
        if let g = geometry {
            parts.append("offset \(Int(g.offset)) content \(Int(g.contentHeight)) view \(Int(g.viewportHeight)) past end \(Int(g.pastEnd))")
        } else {
            parts.append("no geometry")
        }
        parts.append("rows \(rows) of \(blocks)")
        parts.append(following ? "following" : "let go")
        if hand { parts.append("hand on") }
        let recent = events.reversed().filter { now - $0.at <= window }
        let before = recent.map { "\(String(format: "%.1f", now - $0.at))s \($0.what)" }
        parts.append(before.isEmpty ? "nothing before" : "before: " + before.joined(separator: ", "))
        return parts.joined(separator: " · ")
    }
}

/// A scroll as the blank view's report names it.
extension TranscriptFollow.Scroll: CustomStringConvertible {
    public var description: String {
        switch self {
        case .toEnd(let animated): animated ? "scroll to end, animated" : "scroll to end"
        case .by(let d): "scroll by \(Int(d))"
        }
    }
}
