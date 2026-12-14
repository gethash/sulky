import Foundation

/// The Search lens's “File names” section: while words are typed, the
/// files whose names hold them stand above the hits in their contents.
/// They come from ⌘P's source, `workspace.files` with the words, in
/// its order (changed and read by the agent first, then recent, then
/// the rest); this keeps the ones whose name, not only their folder,
/// matches as the lens matches its hits. ↑↓ run through both sections
/// as one list.
public enum SearchNames {
    /// The section shows this many at most (“5 of 9” on its head beyond).
    public static let shown = 5

    /// The files among ⌘P's ranked `entries` whose name `match` finds, in
    /// that order; with `changedOnly` only those in the diff. A regular
    /// expression finds none: ⌘P's fuzzy search cannot be asked for one,
    /// so the section would list only what happened to come back.
    public static func matching(_ entries: [FileEntry], match: GrepMatch, changedOnly: Bool) -> [FileEntry] {
        guard !match.query.isEmpty, !match.regex else { return [] }
        return entries.filter { e in
            !e.dir && !match.ranges(in: e.name).isEmpty && (!changedOnly || changed(e))
        }
    }

    /// In the diff: the daemon ranked it as changed, or git has a letter
    /// for it (an ignored file's `!` is none).
    public static func changed(_ e: FileEntry) -> Bool {
        e.why == "changed" || (!e.status.isEmpty && e.status != "!")
    }

    /// ↑↓ over the shown names (`names` of them, first) and then the hits'
    /// stops (`GrepCursor.stops`) as one list, stopping at both ends. From
    /// no selection forward is the first entry, back the last. `name` is
    /// the selected name, `hit` the selected hit (one of them at most).
    /// Returns the new selection, or nil when it does not move.
    public static func step(_ by: Int, name: Int?, hit: Int?, names: Int, stops: [Int]) -> (name: Int?, hit: Int?)? {
        let total = names + stops.count
        guard total > 0, by != 0 else { return nil }
        var at: Int?
        if let name, name < names {
            at = name
        } else if let hit, !stops.isEmpty {
            // Inside a folded file the selection stands on the file's row.
            at = names + (stops.lastIndex { $0 <= hit } ?? 0)
        }
        let next = at.map { min(max($0 + by, 0), total - 1) } ?? (by > 0 ? 0 : total - 1)
        if let at, next == at { return nil }
        return next < names ? (next, nil) : (nil, stops[next - names])
    }
}
