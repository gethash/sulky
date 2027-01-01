import Foundation

/// Whether the transcript follows the agent's output. It follows while the
/// view is within `endSlack` of the end: every change of the content or of
/// the visible height then scrolls to the end. Only the person lets go, by
/// scrolling up with their own hand; a jump elsewhere on purpose (a search
/// hit, the pinned prompt) lets go too. Reaching the end again, sending a
/// prompt or jumping to the end follows again. Output that arrives while
/// let go is unread until the end comes into view.
///
/// The view feeds it its scroll geometry and events and carries out the
/// scroll it asks for; scrolls of its own never count as the person's.
public struct TranscriptFollow: Equatable, Sendable {
    /// Within this distance of the end the view counts as at the end.
    public static let endSlack = 48.0

    public struct Geometry: Equatable, Sendable {
        public var contentHeight: Double
        public var viewportHeight: Double
        /// The content's offset from its top (`contentOffset.y`).
        public var offset: Double

        public init(contentHeight: Double, viewportHeight: Double, offset: Double) {
            self.contentHeight = contentHeight
            self.viewportHeight = viewportHeight
            self.offset = offset
        }

        /// How far the end lies below the visible part; 0 when the content
        /// is shorter than the view.
        public var toEnd: Double { max(0, contentHeight - offset - viewportHeight) }

        /// The view's top lies within half a view of the content's top; the
        /// transcript loads earlier entries then.
        public var nearTop: Bool { offset < viewportHeight / 2 }

        /// How far the offset lies beyond the furthest one the content
        /// allows; 0 within it.
        public var pastEnd: Double { max(0, offset - max(0, contentHeight - viewportHeight)) }
    }

    /// A scroll the view should make.
    public enum Scroll: Equatable, Sendable {
        /// To the end: animated when the person asked for it, never while
        /// output streams in.
        case toEnd(animated: Bool)
        /// The content's offset moved by this much: entries loaded above
        /// keep what the person reads in place.
        case by(Double)

        /// Coalesces this request with one made after it within the same
        /// frame: the view performs at most one scroll per run-loop turn. A
        /// scroll to the end wins over a relative one (it lands at the end
        /// whatever the offset), animated when either asked for it; two
        /// relative scrolls add up.
        public func merged(with next: Scroll?) -> Scroll {
            guard let next else { return self }
            switch (self, next) {
            case let (.toEnd(a), .toEnd(b)): return .toEnd(animated: a || b)
            case let (.by(d), .by(e)): return .by(d + e)
            case (.toEnd, .by): return self
            case (.by, .toEnd): return next
            }
        }
    }

    public private(set) var following = true
    public private(set) var unread = false
    public private(set) var geometry: Geometry?
    /// The person's hand is on the scroll view (interacting, or the
    /// momentum after it).
    public private(set) var personScrolling = false
    /// Let go by a jump on purpose: being at the end does not follow
    /// again until the view has left the end once, or the person scrolls.
    private var held = false
    /// Entries are about to arrive above the view (earlier runs, older
    /// entries of the run).
    private var prepending = false
    /// Content heights, rounded to whole points, that `update` asked to
    /// scroll to the end for since the last real event. A lazy list's
    /// estimated heights can swing between two values as rows come into
    /// view; asking to scroll again for a height already asked for would
    /// chase them in a loop. The oldest drop out past `endsAskedCap`.
    private var endsAsked: [Double] = []
    private static let endsAskedCap = 8

    public init() {}

    /// The view is within `endSlack` of the end.
    public var atEnd: Bool { geometry.map { $0.toEnd < Self.endSlack } ?? true }

    /// “New output” shows: let go, and output arrived since.
    public var showsNewOutput: Bool { !following && unread }

    /// The scroll phase changed; `person` for the phases that are the
    /// person's own (interacting, decelerating). When their hand leaves
    /// and the view still follows, the end that moved meanwhile comes back.
    public mutating func scrollPhase(person: Bool) -> Scroll? {
        let was = personScrolling
        personScrolling = person
        if was != person { endsAsked.removeAll() }
        guard was, !person, following, let g = geometry, g.toEnd > 0.5 else { return nil }
        return .toEnd(animated: false)
    }

    /// New scroll geometry. Returns the scroll that keeps following, or
    /// that keeps entries loaded above from moving the view.
    public mutating func update(_ g: Geometry) -> Scroll? {
        let old = geometry
        geometry = g
        guard let old else { return nil }
        let grew = g.contentHeight - old.contentHeight
        // A new viewport is a new situation: the same heights ask again.
        if abs(g.viewportHeight - old.viewportHeight) > 0.5 { endsAsked.removeAll() }
        // Entries loaded above: what the person reads stays where it was,
        // unless the scroll view already kept it there itself.
        if prepending, grew > 0.5 {
            prepending = false
            if !following, abs(g.offset - old.offset) < 0.5 { return .by(grew) }
        }
        // Only the person's own scroll up lets go.
        if personScrolling, g.offset < old.offset - 2 {
            following = false
            held = false
        }
        if atEnd {
            if personScrolling || !held { following = true }
            unread = false
        } else {
            held = false
        }
        let changed = abs(grew) > 0.5 || abs(g.viewportHeight - old.viewportHeight) > 0.5
        // Never against the person's hand: the end comes back when it leaves.
        if following, changed, !personScrolling, g.toEnd > 0.5 {
            let height = g.contentHeight.rounded()
            if endsAsked.contains(height) { return nil }
            endsAsked.append(height)
            if endsAsked.count > Self.endsAskedCap { endsAsked.removeFirst() }
            return .toEnd(animated: false)
        }
        return nil
    }

    /// An animated jump to the end has run its course. The lazy list may
    /// have grown while it ran, and a scroll asked for during the animation
    /// can be lost with no geometry change after it to ask again: a view
    /// that follows and stopped short of the end goes the rest, without
    /// animation. Never against the person's hand.
    public func settledAtEnd() -> Scroll? {
        guard following, !personScrolling, let g = geometry, g.toEnd > 0.5 else { return nil }
        return .toEnd(animated: false)
    }

    /// The agent's output grew (an entry arrived, a message grew). While
    /// let go and away from the end it is unread.
    public mutating func outputArrived() {
        endsAsked.removeAll()
        if !following, !atEnd { unread = true }
    }

    /// The person sent a prompt: follow again.
    public mutating func promptSent() -> Scroll {
        follow()
        return .toEnd(animated: true)
    }

    /// The person jumped to the end (“New output”, ⌘↓): follow again.
    public mutating func jumpToEnd() -> Scroll {
        follow()
        return .toEnd(animated: true)
    }

    /// A jump elsewhere on purpose (a search hit, the pinned prompt): let
    /// go, even when it lands near the end.
    public mutating func letGo() {
        endsAsked.removeAll()
        following = false
        held = true
        prepending = false
    }

    /// Entries are about to arrive above what shows.
    public mutating func headGrew() {
        prepending = true
    }

    private mutating func follow() {
        endsAsked.removeAll()
        following = true
        unread = false
        held = false
    }

    /// The entries' count and the last one's length: it changes as output
    /// arrives, streaming included. The view watches it to know when to
    /// call `outputArrived`.
    public static func outputKey(_ entries: [Entry]) -> [Int] {
        [entries.count, entries.last?.seq ?? -1, entries.last?.text.utf8.count ?? 0]
    }

    /// What stands at the top: the first entry, the earlier runs, the
    /// fork's divider. It changes when entries load above; the view
    /// watches it to know when to call `headGrew`.
    public static func headKey(_ entries: [Entry], runs: Int, fork: String?) -> String {
        "\(entries.first?.seq ?? -1)#\(runs)#\(fork ?? "")"
    }
}

/// The prompt pinned at the transcript's top: the prompt of the turn whose
/// part of the transcript reaches the top, once its own bubble has left
/// the view; the next turn's prompt pushes it out, like a pinned section
/// header. One line only, so it never covers the reply.
public enum PromptBand {
    /// A prompt's place among the transcript's blocks.
    public struct Place: Equatable, Sendable {
        /// The prompt block's id.
        public let id: Int
        /// Its index among the shown blocks.
        public let index: Int

        public init(id: Int, index: Int) {
            self.id = id
            self.index = index
        }
    }

    /// The pinned prompt and how far the next one pushed it up (0 or less).
    public struct Pin: Equatable, Sendable {
        public let id: Int
        public let y: Double

        public init(id: Int, y: Double) {
            self.id = id
            self.y = y
        }
    }

    /// The prompt of the turn being read: the last whose block is at or
    /// above the topmost one in view. `pin` pins it once its bubble is gone;
    /// the outline's rail marks it either way.
    public static func current(prompts: [Place], firstVisible: Int?) -> Int? {
        guard let first = firstVisible, let i = prompts.lastIndex(where: { $0.index <= first }) else { return nil }
        return prompts[i].id
    }

    /// `prompts` in the transcript's order; `firstVisible` the index of
    /// the topmost block in view; `frames` the vertical extent, measured
    /// from the view's top, of the prompts laid out now (a lazy list lays
    /// out only those near the view). A bubble that reaches more than
    /// `slack` into the view still shows, so nothing pins.
    public static func pin(prompts: [Place], firstVisible: Int?, frames: [Int: ClosedRange<Double>],
                           height: Double, gap: Double, slack: Double = 4) -> Pin? {
        guard let first = firstVisible,
              let i = prompts.lastIndex(where: { $0.index <= first }) else { return nil }
        let p = prompts[i]
        if let f = frames[p.id], f.upperBound > slack { return nil }
        var y = 0.0
        if i + 1 < prompts.count, let next = frames[prompts[i + 1].id] {
            y = min(0, next.lowerBound - gap - height)
        }
        guard y > -height else { return nil }
        return Pin(id: p.id, y: y.rounded())
    }

    /// The prompt in one line: its line breaks as spaces.
    public static func oneLine(_ s: String) -> String {
        s.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }.joined(separator: " ")
    }
}
