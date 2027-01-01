import Foundation

/// The notification after a daemon on another machine was out of reach for
/// a while: "3 waiting on devbox". While the app was offline it held no
/// notification claim, so the daemon could not reach this Mac; this counts
/// what began to wait meanwhile. Entries are compared by key, never by
/// time: the daemon's clock is another machine's.
public struct ReconnectSummary: Equatable, Sendable {
    /// Offline for less than this: the notifications that would have come
    /// are few, and the inbox shows them at once.
    public static let minimumOffline: TimeInterval = 60

    /// When the connection was lost.
    public let since: Date
    /// The keys of what waited at that moment.
    public let before: Set<String>

    public init(since: Date, before: Set<String>) {
        self.since = since
        self.before = before
    }

    /// The key of a waiting entry: the same ask stays the same key; a new
    /// ask of the same session is a new one.
    public static func key(id: String, state: String, since: Int) -> String {
        "\(id)|\(state)|\(since)"
    }

    /// How many of `now` began to wait while offline, nil when there is
    /// nothing to say: back within `minimumOffline`, or nothing new.
    public func waiting(now keys: [String], at time: Date) -> Int? {
        guard time.timeIntervalSince(since) > Self.minimumOffline else { return nil }
        let new = Set(keys).subtracting(before).count
        return new > 0 ? new : nil
    }
}
