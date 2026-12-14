import CoreGraphics
import Foundation

/// The rules of the palette's panel that need no view: what a
/// section head does at the panel's end, how ⌘P groups its files, which
/// searches ⇧⌘F keeps.
public enum PaletteLayout {
    /// A row: the highlight is 26 pt tall (4 + 18 + 4).
    public static let rowHeight: CGFloat = 26
    /// A section head: 11 pt text, 6 pt above and 4 pt below (14 + 10).
    public static let headHeight: CGFloat = 24

    /// The space to leave before each section so that no head stands alone
    /// at the bottom of the list: a head whose first row would fall below
    /// the viewport's end starts below it instead (it comes back, pinned,
    /// when the list scrolls). One entry per section, in order; `rows` is
    /// the row count of each, `viewport` the list's visible height.
    public static func gaps(rows: [Int], viewport: CGFloat) -> [CGFloat] {
        var y: CGFloat = 0
        var out: [CGFloat] = []
        for n in rows {
            guard n > 0 else { out.append(0); continue }
            var gap: CGFloat = 0
            if y + headHeight <= viewport, y + headHeight + rowHeight > viewport { gap = viewport - y }
            out.append(gap)
            y += gap + headHeight + CGFloat(n) * rowHeight
        }
        return out
    }
}

/// ⌘P with nothing typed: the daemon's ranking (changed, read, recent),
/// grouped by `FileEntry.why`.
public struct QuickOpenGroup: Equatable, Sendable {
    public let why: String
    public var entries: [FileEntry]

    public init(why: String, entries: [FileEntry]) {
        self.why = why
        self.entries = entries
    }
}

public enum QuickOpenGroups {
    /// The reasons that get a head, in the order the heads stand.
    public static let order = ["changed", "read", "recent"]

    /// At most `limit` files per reason; files without one are not shown
    /// before a letter is typed.
    public static func group(_ entries: [FileEntry], limit: Int = 5) -> [QuickOpenGroup] {
        order.compactMap { why in
            let some = entries.filter { $0.why == why && !$0.dir }.prefix(limit)
            return some.isEmpty ? nil : QuickOpenGroup(why: why, entries: Array(some))
        }
    }
}

/// A search in files, as ⇧⌘F lists it before anything is typed.
public struct RecentSearch: Equatable, Sendable {
    public let query: String
    public let regex: Bool
    public let matchCase: Bool
    public let changedOnly: Bool
    public let results: Int
    public let files: Int

    public init(query: String, regex: Bool = false, matchCase: Bool = false, changedOnly: Bool = false, results: Int, files: Int) {
        self.query = query
        self.regex = regex
        self.matchCase = matchCase
        self.changedOnly = changedOnly
        self.results = results
        self.files = files
    }

    /// The same search: the same words with the same options.
    public func isSame(as other: RecentSearch) -> Bool {
        query == other.query && regex == other.regex && matchCase == other.matchCase && changedOnly == other.changedOnly
    }
}

public enum RecentSearches {
    /// The newest first, each search once (a repeat moves to the front).
    public static func remembering(_ s: RecentSearch, in list: [RecentSearch], limit: Int = 8) -> [RecentSearch] {
        Array(([s] + list.filter { !$0.isSame(as: s) }).prefix(limit))
    }

    /// ⌫ on the selected search or the × on a row: the list without the
    /// search at `index`, and the selection after it – on the same search
    /// when another one went, on the one that took the removed one's
    /// place, else on the new last. An index out of range changes
    /// nothing. Clear is the empty list.
    public static func removing(at index: Int, from list: [RecentSearch], selected: Int) -> (list: [RecentSearch], selected: Int) {
        guard list.indices.contains(index) else { return (list, selected) }
        var out = list
        out.remove(at: index)
        let s = index < selected ? selected - 1 : selected
        return (out, max(0, min(s, out.count - 1)))
    }
}
