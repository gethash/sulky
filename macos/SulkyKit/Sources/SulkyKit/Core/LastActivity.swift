import Foundation

/// When a workspace last moved, for the sidebar tree's ages and its stale
/// dim (WorkspaceRow README, “In the sidebar tree”). Nothing new comes from
/// the daemon: the latest of the facts `status` already carries.
public enum LastActivity {
    /// A row untouched for this long has its title in `dim`.
    public static let staleAfter: TimeInterval = 7 * 24 * 3600

    /// The latest of the session's state change and end, the workspace's
    /// state change and creation, and the repos' pull-request changes, in
    /// unix milliseconds like every time of the API. Zero or negative times
    /// mean “not known” and never win; 0 when nothing is known.
    public static func of(sessionSince: Int = 0, sessionEnded: Int = 0, workspaceSince: Int = 0, created: Int = 0, prSince: [Int] = []) -> Int {
        max(0, sessionSince, sessionEnded, workspaceSince, created, prSince.max() ?? 0)
    }

    /// Whether `last` is `staleAfter` or more before `now`. An unknown time
    /// (0) is never stale: a row the daemon says nothing about is not old.
    public static func isStale(_ last: Int, now: Date) -> Bool {
        guard last > 0 else { return false }
        return now.timeIntervalSince1970 - TimeInterval(last) / 1000 >= staleAfter
    }
}
