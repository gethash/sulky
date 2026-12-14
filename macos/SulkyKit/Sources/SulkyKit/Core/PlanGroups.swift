import Foundation

/// A plan window's model group as the menu bar tile and the plan alerts
/// name it (UsageMeter): the group is named only when its account has
/// more than one limit, so Claude Code's Opus week is “Opus week” beside
/// the main windows while an account with a single group says just
/// “week”. And the sessions that wait for one limit's reset, for “2
/// agents on Opus wait for it” and Resume at Reset. Pure: words are the
/// app's.
extension PlanAccounts {
    /// The group's name the words carry for `window`, or nil for the
    /// account's main limit and for an account with one limit only.
    /// `windows` holds the account's windows (others are ignored). An older
    /// daemon lists Claude's weeks per model in the main limit
    /// (`seven_day_opus`): those are named by their model.
    public static func groupName(of window: PlanWindow, among windows: [PlanWindow]) -> String? {
        guard !window.limit.isEmpty else {
            switch window.window {
            case "seven_day_opus": return "Opus"
            case "seven_day_sonnet": return "Sonnet"
            default: return nil
            }
        }
        let limits = Set(windows.filter { $0.harness == window.harness }.map(\.limit)).union([window.limit])
        guard limits.count > 1 else { return nil }
        return window.limitName.isEmpty ? window.limit : window.limitName
    }

    /// A session's reset counts as a window's when they are this close: the
    /// harness tells the session its reset, the plan window reports its own.
    public static let resetSlack: TimeInterval = 5 * 60

    /// The sessions that wait for the reset of `limit` (“” the main one) of
    /// `harness`: every rate-limited session of the harness for its main
    /// limit or when the account has that limit alone; for a group beside
    /// others those whose reset (`rate_limit_resets_at`) is the window's,
    /// `resetsAt` (Unix seconds).
    public static func waiting(_ inbox: [InboxEntry], harness: String, limit: String, resetsAt: Int,
                               among windows: [PlanWindow]) -> [InboxEntry] {
        let paused = inbox.filter { $0.state == SessionState.rateLimited && $0.harness == harness && !$0.sessionId.isEmpty }
        let limits = Set(windows.filter { $0.harness == harness }.map(\.limit)).union([limit])
        guard !limit.isEmpty, limits.count > 1 else { return paused }
        return paused.filter { $0.rateLimitResetsAt > 0 && abs(TimeInterval($0.rateLimitResetsAt - resetsAt)) <= resetSlack }
    }
}
