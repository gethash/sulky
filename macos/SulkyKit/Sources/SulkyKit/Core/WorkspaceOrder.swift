import Foundation

/// The order of a project's workspaces everywhere they are listed (the
/// sidebar's tree, the Board's cards): `main` first, then the rest newest
/// first by creation time, ties by ref. Urgency orders only the lists of
/// work (Needs you, the inbox); each row carries its own dot.
public enum WorkspaceOrder {
    /// Sorts `items` into the order. Equal keys keep their given order, so
    /// a list that arrives in the daemon's order stays in it.
    public static func sorted<T>(_ items: [T], isMain: (T) -> Bool, createdAt: (T) -> Int, ref: (T) -> String) -> [T] {
        items.enumerated().sorted { a, b in
            let (x, y) = (a.element, b.element)
            let (mx, my) = (isMain(x), isMain(y))
            if mx != my { return mx }
            let (cx, cy) = (createdAt(x), createdAt(y))
            if cx != cy { return cx > cy }
            let (rx, ry) = (ref(x), ref(y))
            if rx != ry { return rx < ry }
            return a.offset < b.offset
        }.map(\.element)
    }

    /// The workspaces an agent started under their starter, newest first.
    /// A started workspace is never `main`, so there is no main rule.
    public static func newestFirst<T>(_ items: [T], createdAt: (T) -> Int, ref: (T) -> String) -> [T] {
        sorted(items, isMain: { _ in false }, createdAt: createdAt, ref: ref)
    }
}
