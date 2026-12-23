import Foundation

/// The transcript's outline (board 316): a rail of ticks, one per turn, and
/// a list that jumps. What the rail and its panel decide, without drawing:
/// which turn is in view, each turn's dot and facts, whether the rail shows,
/// which ticks fit, and where ⌥⌘↑ / ⌥⌘↓ land. The turns come from the
/// daemon's `session.outline`, complete past the loaded tail.
public enum TranscriptOutline {
    /// A rail needs this many turns; below it there is nothing to find.
    public static let minTurns = 3
    /// The rail's pitch between ticks, and the least it shrinks to.
    public static let pitch: Double = 12
    public static let tightPitch: Double = 6
    /// Room the rail leaves above and below its stack (the pinned band, the
    /// scroller's ends).
    public static let margin: Double = 64

    /// Whether the rail shows for this many turns.
    public static func showsRail(turns: Int) -> Bool { turns >= minTurns }

    // MARK: The turn in view

    /// The turn in view: the last turn whose prompt is at or above the
    /// prompt the transcript's top has reached (`PromptBand.pin`'s rule:
    /// `prompts.lastIndex(where: index <= firstVisible)`), so the pinned
    /// band, the long tick and the panel's bar always agree. A turn the
    /// agent started itself has no prompt and is never the one in view;
    /// a prompt the outline does not list (a second one inside a turn)
    /// belongs to the turn before it. nil before any prompt.
    public static func current(_ turns: [OutlineTurn], promptSeq: Int?) -> Int? {
        guard let promptSeq else { return nil }
        return turns.lastIndex { $0.promptSeq != 0 && $0.promptSeq <= promptSeq }
    }

    /// Where a click on the turn goes: its prompt, else (a turn the agent
    /// started itself) its first heading, else the entry that ended it.
    /// nil for a running turn without any of them.
    public static func target(of t: OutlineTurn) -> Int? {
        if t.promptSeq != 0 { return t.promptSeq }
        if let h = t.headings.first { return h.seq }
        return t.endSeq != 0 ? t.endSeq : nil
    }

    /// ⌥⌘↑ / ⌥⌘↓: the prompt before or after the turn in view, among the
    /// turns that have a prompt. With none in view the next one is the
    /// first; the previous one is none. nil: nowhere to go.
    public static func step(_ turns: [OutlineTurn], from current: Int?, by direction: Int) -> Int? {
        let stops = turns.indices.filter { turns[$0].promptSeq != 0 }
        guard !stops.isEmpty else { return nil }
        guard let current else { return direction > 0 ? stops.first : nil }
        // The nearest stop on the wanted side, whether or not `current` is one.
        return direction > 0 ? stops.first { $0 > current } : stops.last { $0 < current }
    }

    // MARK: State and words

    /// The state a turn shows as a dot: at most one, waiting before failed
    /// before running; a finished turn has none.
    public enum Dot: Equatable, Sendable {
        case waiting, failed, running
    }

    public static func dot(_ t: OutlineTurn) -> Dot? {
        if t.waiting { return .waiting }
        if t.failed { return .failed }
        if t.endSeq == 0 { return .running }
        return nil
    }

    /// What a turn's facts line says, before it is worded: its state, how
    /// long it took (running or waiting: how long it has), the files it
    /// changed.
    public struct Facts: Equatable, Sendable {
        public enum State: Equatable, Sendable { case done, running, waiting, failed }
        public var state: State
        public var seconds: Int?
        public var files: Int

        public init(state: State, seconds: Int?, files: Int) {
            self.state = state
            self.seconds = seconds
            self.files = files
        }
    }

    /// `now` in unix milliseconds, as the turn's times are.
    public static func facts(_ t: OutlineTurn, now: Int) -> Facts {
        let state: Facts.State = t.waiting ? .waiting : t.failed ? .failed : t.endSeq == 0 ? .running : .done
        let end = t.endSeq == 0 ? now : t.endedAt
        let seconds = t.startedAt > 0 && end >= t.startedAt ? (end - t.startedAt) / 1000 : nil
        return Facts(state: state, seconds: seconds, files: t.files)
    }

    // MARK: Which ticks fit

    /// The ticks drawn: `shown` of the entries, `pitch` apart.
    public struct Rail: Equatable, Sendable {
        public var shown: Range<Int>
        public var pitch: Double

        public init(shown: Range<Int>, pitch: Double) {
            self.shown = shown
            self.pitch = pitch
        }
    }

    /// 12 pt apart while they fit in the scroller less `margin`, closer (6 pt
    /// at the least) while that makes them fit, else a window of the entries
    /// around the one in view at 6 pt. The panel still lists all of them.
    public static func rail(count: Int, current: Int?, height: Double) -> Rail {
        guard count > 0 else { return Rail(shown: 0..<0, pitch: pitch) }
        let room = max(0, height - margin)
        if Double(count) * pitch <= room { return Rail(shown: 0..<count, pitch: pitch) }
        if Double(count) * tightPitch <= room { return Rail(shown: 0..<count, pitch: (room / Double(count)).rounded(.down)) }
        let fit = max(1, Int(room / tightPitch))
        let centre = min(max(current ?? count - 1, 0), count - 1)
        let start = min(max(0, centre - fit / 2), count - fit)
        return Rail(shown: start..<(start + fit), pitch: tightPitch)
    }
}

/// The plan window's rail (board 316, panel 5): the plan's headings of
/// level 1 to 3, one tick each, the first one the title.
public enum PlanOutline {
    /// A plan needs this many headings, and a window this wide (pt).
    public static let minHeadings = 3
    public static let minWidth: Double = 720

    public struct Heading: Equatable, Sendable, Identifiable {
        public var level: Int
        public var text: String
        /// Its place among all of the plan's top-level headings, any level
        /// (the text view's heading anchors count the same way).
        public var index: Int
        public var id: Int { index }

        public init(level: Int, text: String, index: Int) {
            self.level = level
            self.text = text
            self.index = index
        }
    }

    public static func shows(headings: Int, width: Double) -> Bool {
        headings >= minHeadings && width >= minWidth
    }

    /// The headings of levels 1 to 3 of a Markdown plan, in order; a
    /// heading inside a quote or list does not count, as in a message.
    public static func headings(_ markdown: String) -> [Heading] {
        var out: [Heading] = []
        var index = 0
        for b in MarkdownBlocks.split(markdown) {
            guard case .heading(let level, let text) = b else { continue }
            if level <= 3 { out.append(Heading(level: level, text: plain(text), index: index)) }
            index += 1
        }
        return out
    }

    /// The heading in view: the last whose top is at or above `slack` points
    /// under the scroller's top (nil: not laid out). The first before any
    /// has reached it.
    public static func current(tops: [Double?], slack: Double = 8) -> Int? {
        guard !tops.isEmpty else { return nil }
        return tops.lastIndex { ($0 ?? .infinity) <= slack } ?? 0
    }

    /// The heading's words without the Markdown marks of code, emphasis and
    /// links.
    static func plain(_ s: String) -> String {
        var t = s
        for mark in ["`", "**", "__", "*"] { t = t.replacingOccurrences(of: mark, with: "") }
        // [text](url) → text
        while let open = t.range(of: "["), let mid = t.range(of: "](", range: open.upperBound..<t.endIndex),
              let close = t.range(of: ")", range: mid.upperBound..<t.endIndex) {
            t.replaceSubrange(open.lowerBound..<close.upperBound, with: String(t[open.upperBound..<mid.lowerBound]))
        }
        return t.trimmingCharacters(in: .whitespaces)
    }
}

/// The keyboard cursor of the outline's list: ↑ and ↓ over the rows that
/// can be jumped to (a “+n more” row cannot).
public enum OutlineCursor {
    /// The row `direction` steps away from `from`, skipping rows that cannot
    /// be selected; stops at the ends. With no cursor, ↓ takes the first and
    /// ↑ the last. nil when nothing can be selected.
    public static func move(selectable: [Bool], from: Int?, by direction: Int) -> Int? {
        let ok = selectable.indices.filter { selectable[$0] }
        guard !ok.isEmpty else { return nil }
        guard let from else { return direction > 0 ? ok.first : ok.last }
        if direction > 0 { return ok.first { $0 > from } ?? (selectable.indices.contains(from) && selectable[from] ? from : ok.last) }
        return ok.last { $0 < from } ?? (selectable.indices.contains(from) && selectable[from] ? from : ok.first)
    }
}
