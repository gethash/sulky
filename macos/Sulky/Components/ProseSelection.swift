import AppKit
import SwiftUI

// One selection across the agent's messages of a transcript. Each prose
// run is a text view of its own (`ProseTextView`), and the transcript's
// lazy stack makes and drops them while it scrolls, so the selection lives
// here as two points in transcript order. Each view draws its own part.
// Copy reads the messages in the current fold, including those outside
// the viewport. Code blocks, tables and images between are copied whole.
// Prompts, thoughts and tool rows have separate selection behavior.

/// A segment of an agent message in transcript order: the message's seq,
/// then the segment's index in its body.
nonisolated struct ProseKey: Hashable, Comparable, Sendable {
    var entry: Int
    var segment: Int

    static func < (a: ProseKey, b: ProseKey) -> Bool {
        (a.entry, a.segment) < (b.entry, b.segment)
    }
}

@MainActor @Observable final class ProseSelection {
    /// Retain the source of each displayed answer. A fast drag can skip
    /// entire rows before the lazy stack has created them.
    struct Message: Equatable {
        let entry: Int
        var text: String
        var streaming = false

        var segments: [ProseSegment] {
            let blocks = CitedText.split(text, streaming: streaming, seq: entry)?.body ?? messageBlocks(text)
            return MessageProse.segments(MessageProse.leaves(blocks))
        }
    }

    /// A block as plain text: code as it is, a table's cells tab-separated,
    /// an image's alt text or source; a rule as nothing.
    private static func blockText(_ leaf: ProseLeaf) -> String {
        guard case .block(let b) = leaf.content else { return "" }
        switch b {
        case .code(_, let text):
            return text
        case .table(let t):
            let rows = [t.header] + t.rows
            return rows.map { $0.map { String($0.characters) }.joined(separator: "\t") }.joined(separator: "\n")
        case .image(let source, let alt):
            return alt.isEmpty ? source : alt
        case .rule, .text, .heading, .list, .quote:
            return ""
        }
    }

    struct Point: Equatable {
        var key: ProseKey
        /// A UTF-16 offset, as returned by NSTextView.
        var offset: Int
    }

    private(set) var anchor: Point?
    private(set) var focus: Point?
    /// A drag runs: the view it started in may leave the window meanwhile.
    @ObservationIgnored private(set) var tracking = false
    @ObservationIgnored private var messages: [Message] = []
    @ObservationIgnored private var views: [ProseKey: Weak] = [:]

    private struct Weak {
        weak var view: ProseTextView?
    }

    /// Start and end in transcript order; nil when nothing is selected.
    var range: (start: Point, end: Point)? {
        guard let anchor, let focus, anchor != focus else { return nil }
        return (anchor.key, anchor.offset) <= (focus.key, focus.offset) ? (anchor, focus) : (focus, anchor)
    }

    var isEmpty: Bool { range == nil }

    // MARK: Segments and views

    func update(_ messages: [Message]) {
        self.messages = messages
        if let range, !messages.contains(where: { $0.entry == range.start.key.entry })
            || !messages.contains(where: { $0.entry == range.end.key.entry }) {
            clear()
        }
    }

    func register(_ view: ProseTextView, as key: ProseKey) {
        views[key] = Weak(view: view)
        view.showSelection(selected(key, length: view.textLength))
    }

    func unregister(_ view: ProseTextView, as key: ProseKey) {
        if views[key]?.view === view { views[key] = nil }
    }

    // MARK: Changing it

    func begin(_ p: Point) {
        for v in liveViews { v.setSelectedRange(NSRange(location: 0, length: 0)) }
        anchor = p
        focus = p
        tracking = true
        refresh()
    }

    func extend(_ p: Point) {
        guard anchor != nil, focus != p else { return }
        focus = p
        refresh()
    }

    func end() {
        tracking = false
    }

    func clear() {
        guard anchor != nil else { return }
        anchor = nil
        focus = nil
        tracking = false
        refresh()
    }

    private var liveViews: [ProseTextView] { views.values.compactMap(\.view) }

    private func refresh() {
        for (key, w) in views {
            guard let v = w.view else { continue }
            v.showSelection(selected(key, length: v.textLength))
        }
    }

    // MARK: Reading it

    /// The part of a prose run inside the selection.
    func selected(_ key: ProseKey, length: Int) -> NSRange? {
        guard let r = range, r.start.key <= key, key <= r.end.key else { return nil }
        let (start, end) = r
        let from = start.key == key ? min(start.offset, length) : 0
        let to = end.key == key ? min(end.offset, length) : length
        return to > from ? NSRange(location: from, length: to - from) : nil
    }

    /// Whether a block lies inside the selection: it is copied whole.
    func covers(_ key: ProseKey) -> Bool {
        guard let r = range else { return false }
        let (start, end) = r
        let after = start.key < key || (start.key == key && start.offset == 0)
        let before = key < end.key || (end.key == key && end.offset > 0)
        return after && before
    }

    /// The selection as plain text: each piece's part, a blank line between.
    var text: String {
        guard let r = range else { return "" }
        let (start, end) = r
        var parts: [String] = []
        for message in messages where (start.key.entry...end.key.entry).contains(message.entry) {
            for (i, segment) in message.segments.enumerated() {
                let key = ProseKey(entry: message.entry, segment: i)
                guard start.key <= key, key <= end.key else { continue }
                switch segment {
                case .prose(let leaves):
                    let s = ProseStyle.attributed(leaves, marks: [])
                    guard let part = selected(key, length: s.length) else { continue }
                    parts.append(MessageProse.plain(s.attributedSubstring(from: part)))
                case .block(let leaf):
                    let text = Self.blockText(leaf)
                    if covers(key), !text.isEmpty { parts.append(text) }
                }
            }
        }
        return parts.joined(separator: "\n\n")
    }

    /// Where a point in a window falls: in a prose run under it, else at
    /// the end of the nearest run above it, else at the start of the first
    /// one below.
    func point(at p: NSPoint, in window: NSWindow) -> Point? {
        var above: (ProseKey, ProseTextView)?
        var below: (ProseKey, ProseTextView)?
        for (key, w) in views {
            guard let v = w.view, v.window === window else { continue }
            let local = v.convert(p, from: nil)
            if local.y >= 0, local.y <= v.bounds.height {
                return Point(key: key, offset: v.characterIndexForInsertion(at: local))
            }
            if local.y > v.bounds.height {
                if above.map({ key > $0.0 }) ?? true { above = (key, v) }
            } else if below.map({ key < $0.0 }) ?? true {
                below = (key, v)
            }
        }
        if let above { return Point(key: above.0, offset: above.1.textLength) }
        if let below { return Point(key: below.0, offset: 0) }
        return nil
    }

    /// The live view of a segment, for the keys after a drag.
    func view(_ key: ProseKey) -> ProseTextView? { views[key]?.view }
}

extension EnvironmentValues {
    /// The transcript's selection across messages; nil: each prose run
    /// selects on its own (the plan reader, earlier runs, lanes).
    @Entry var proseSelection: ProseSelection? = nil
}
