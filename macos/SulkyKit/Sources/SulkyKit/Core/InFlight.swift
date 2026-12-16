import Foundation

/// What is being done right now, by key: a request that must not start
/// twice (a pull request being opened for a workspace). `begin` answers
/// whether this caller won, so the second one from anywhere sends nothing.
public struct InFlight<Key: Hashable & Sendable>: Equatable, Sendable {
    private var keys: Set<Key> = []

    public init() {}

    /// Marks `key` as running. False when it already was: do not start.
    @discardableResult
    public mutating func begin(_ key: Key) -> Bool { keys.insert(key).inserted }

    /// The answer is in (or the request failed): `key` may start again.
    public mutating func end(_ key: Key) { keys.remove(key) }

    public func contains(_ key: Key) -> Bool { keys.contains(key) }

    public var isEmpty: Bool { keys.isEmpty }
}

/// What a proposed pull request's buttons do while it opens, for the card,
/// Peek and the rows: the words are the app's, the state is here.
public enum ProposalActions {
    /// Which word the primary button shows.
    public enum OpenTitle: Equatable, Sendable {
        case open, opening
    }

    public struct State: Equatable, Sendable {
        public var openTitle: OpenTitle
        public var canOpen: Bool
        public var canDecline: Bool

        public init(openTitle: OpenTitle, canOpen: Bool, canDecline: Bool) {
            self.openTitle = openTitle
            self.canOpen = canOpen
            self.canDecline = canDecline
        }
    }

    /// While the workspace's request runs the primary reads “Opening…” and
    /// both buttons are off (declining would race the request); without a
    /// daemon Open is off too.
    public static func state(opening: Bool, online: Bool) -> State {
        State(openTitle: opening ? .opening : .open, canOpen: online && !opening, canDecline: !opening)
    }
}
