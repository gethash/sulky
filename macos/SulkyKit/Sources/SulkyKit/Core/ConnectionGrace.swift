import Foundation

/// How long a failed dial still counts as connecting (`LaunchMark`):
/// at launch the daemon is often still being started by launchd, and the feed
/// retries within a quarter second, so "not reachable" would mostly mean
/// "not yet". The app says it only once the grace period has passed.
public enum ConnectionGrace {
    /// The grace period after launch, Restart Daemon, Take Over, a changed
    /// socket or a dropped connection.
    public static let period: Duration = .seconds(10)

    /// Whether a connection that has failed since `since` should now show as
    /// offline: once `period` has passed. Without a start it shows at once.
    public static func showsOffline(since: Date?, now: Date, period: Duration = period) -> Bool {
        guard let since else { return true }
        return now.timeIntervalSince(since) >= seconds(period)
    }

    /// What is left of the grace period at `now`, never negative.
    public static func remaining(since: Date, now: Date, period: Duration = period) -> Duration {
        let left = seconds(period) - now.timeIntervalSince(since)
        return left > 0 ? .milliseconds(Int((left * 1000).rounded(.up))) : .zero
    }

    /// Whether the launch mark's cursor row is lit at `time` seconds: it
    /// blinks with the activity line's rhythm, and stands lit under Reduce
    /// Motion.
    public static func cursorVisible(at time: Double, reduceMotion: Bool) -> Bool {
        reduceMotion || Int((time / ActivityDisplayMotion.blink).rounded(.down)) % 2 == 0
    }

    static func seconds(_ d: Duration) -> Double {
        let c = d.components
        return Double(c.seconds) + Double(c.attoseconds) / 1e18
    }
}
