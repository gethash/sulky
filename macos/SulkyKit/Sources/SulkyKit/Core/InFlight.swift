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

/// What a proposed pull request's buttons do, for the card, Peek and the
/// rows: the words are the app's, the state is here.
public enum ProposalActions {
    /// Which word the primary button shows.
    public enum OpenTitle: Equatable, Sendable {
        case open, opening
    }

    /// Where a proposal stands: waiting as proposed, its open refused (the
    /// push was rejected) or that refusal sent back to the agent.
    public enum Phase: Equatable, Sendable {
        case proposed, rejected, sentBack

        /// `rejected`: the daemon stored a failure of opening it;
        /// `sentBackAt`: when the person sent it to the agent (unix
        /// seconds, 0 for never).
        public static func of(rejected: Bool, sentBackAt: Int) -> Phase {
            guard rejected else { return .proposed }
            return sentBackAt > 0 ? .sentBack : .rejected
        }
    }

    /// The button that leads.
    public enum Primary: Equatable, Sendable {
        case open, sendBack
    }

    public struct State: Equatable, Sendable {
        public var openTitle: OpenTitle
        public var canOpen: Bool
        public var canDecline: Bool
        public var phase: Phase
        public var canSendBack: Bool

        public init(openTitle: OpenTitle, canOpen: Bool, canDecline: Bool, phase: Phase = .proposed, canSendBack: Bool = false) {
            self.openTitle = openTitle
            self.canOpen = canOpen
            self.canDecline = canDecline
            self.phase = phase
            self.canSendBack = canSendBack
        }

        /// Send to Agent is offered while the rejection has not gone to the
        /// agent; after that it is gone (a second prompt would say the same).
        public var offersSendBack: Bool { phase == .rejected }

        /// Send to Agent leads on a rejected proposal; Open Pull Request
        /// otherwise, again after the agent was told.
        public var primary: Primary { phase == .rejected ? .sendBack : .open }
    }

    /// While the workspace's request runs the primary reads “Opening…” and
    /// both buttons are off (declining would race the request); without a
    /// daemon Open is off too. Send to Agent stays enabled for an ended
    /// agent (the daemon answers that), and waits for the request and the
    /// daemon.
    public static func state(opening: Bool, online: Bool, phase: Phase = .proposed) -> State {
        State(openTitle: opening ? .opening : .open, canOpen: online && !opening, canDecline: !opening,
              phase: phase, canSendBack: phase == .rejected && online && !opening)
    }
}
