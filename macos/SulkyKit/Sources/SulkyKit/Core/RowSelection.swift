import Foundation

/// A row of the sidebar's tree that can be one of several selected: a
/// workspace by its ref, an archived one by its id. Needs-you rows and
/// project rows keep a single selection.
public enum SelectableRow: Hashable, Sendable {
    case workspace(String)
    case archived(String)
}

/// The sidebar's selection of several workspaces: ⌘-click toggles a row,
/// ⇧-click takes the range from the anchor, a plain click leaves it. The
/// selection is kept in the order of the rows on screen. One row is no
/// multi-selection: the click opens it as usual.
public struct RowSelection: Equatable, Sendable {
    /// What a click makes of the selection.
    public enum Click: Equatable, Sendable {
        /// Several rows are selected now; the detail shows the placeholder.
        case selected
        /// One row, to open as usual (a plain click, or the selection
        /// shrank to it).
        case open(SelectableRow)
    }

    public private(set) var rows: [SelectableRow] = []
    /// The row a ⇧-click ranges from: the last one clicked.
    public private(set) var anchor: SelectableRow?

    public init() {}

    public var isMultiple: Bool { rows.count > 1 }
    public var isEmpty: Bool { rows.isEmpty }

    public func contains(_ row: SelectableRow) -> Bool { rows.contains(row) }

    /// The workspaces among the rows, by ref, in order.
    public var workspaces: [String] {
        rows.compactMap { if case .workspace(let ref) = $0 { ref } else { nil } }
    }

    /// The archived workspaces among the rows, by id, in order.
    public var archivedIDs: [String] {
        rows.compactMap { if case .archived(let id) = $0 { id } else { nil } }
    }

    /// What the selection holds, for the menu and the detail: Archive N
    /// counts the live rows, Purge N the archived ones.
    public enum Kind: Equatable, Sendable {
        case live, archived, mixed
    }

    public var kind: Kind {
        switch (workspaces.isEmpty, archivedIDs.isEmpty) {
        case (_, true): .live
        case (true, false): .archived
        default: .mixed
        }
    }

    public mutating func clear() {
        rows = []
        anchor = nil
    }

    /// After a purge: the purged archives leave the selection, the rows
    /// that failed (and any live ones) stay. One row left is no selection
    /// any more: it is returned, to open as usual.
    @discardableResult
    public mutating func settle(purged ids: Set<String>) -> SelectableRow? {
        let kept = rows.filter { if case .archived(let id) = $0 { !ids.contains(id) } else { true } }
        guard kept.count > 1 else {
            let only = kept.first
            rows = []
            anchor = only
            return only
        }
        rows = kept
        if let a = anchor, !kept.contains(a) { anchor = kept.last }
        return nil
    }

    /// A click on `row`. `visible` is every selectable row in the order on
    /// screen; `current` is the row the detail shows now, which a ⌘-click
    /// or ⇧-click starts from.
    @discardableResult
    public mutating func click(_ row: SelectableRow, visible: [SelectableRow], current: SelectableRow?, command: Bool, shift: Bool) -> Click {
        guard command || shift else {
            clear()
            anchor = row
            return .open(row)
        }
        var next = rows
        if next.isEmpty, let current, visible.contains(current) { next = [current] }
        if shift {
            let from = anchor ?? current
            if let from, let a = visible.firstIndex(of: from), let b = visible.firstIndex(of: row) {
                let range = visible[min(a, b)...max(a, b)]
                // ⇧⌘-click adds the range to what is selected.
                next = command ? next + range.filter { !next.contains($0) } : Array(range)
            } else {
                next = [row]
            }
        } else if let i = next.firstIndex(of: row) {
            next.remove(at: i)
        } else {
            next.append(row)
        }
        anchor = row
        rows = Self.ordered(next, in: visible)
        guard rows.count > 1 else {
            let only = rows.first ?? row
            clear()
            anchor = only
            return .open(only)
        }
        return .selected
    }

    /// Drops what no longer shows (an archived row, a folded project).
    public mutating func keep(only visible: [SelectableRow]) {
        let kept = rows.filter { visible.contains($0) }
        if kept != rows { rows = kept }
        if let a = anchor, !visible.contains(a) { anchor = nil }
        if rows.count < 2 { rows = [] }
    }

    /// Selects exactly these rows (what stayed after an archive).
    public mutating func select(_ rows: [SelectableRow]) {
        self.rows = rows.count > 1 ? rows : []
        anchor = rows.last
    }

    private static func ordered(_ rows: [SelectableRow], in visible: [SelectableRow]) -> [SelectableRow] {
        let index = Dictionary(visible.enumerated().map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        return rows.enumerated()
            .sorted { (index[$0.element] ?? Int.max, $0.offset) < (index[$1.element] ?? Int.max, $1.offset) }
            .map(\.element)
    }
}
