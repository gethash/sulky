import Foundation

/// The Usage window's rules for plan limits: the order of its sidebar's
/// accounts, the window whose share the sidebar names, a chart's group
/// named first in an account whose windows all sit in model groups, and
/// where an account's windows come from. Pure: the caller gives `now`.
public enum UsageAccounts {
    /// The sidebar's accounts: the harnesses in the fixed order (Claude
    /// Code, Codex, Antigravity, then by name), a harness's subscription
    /// before its other billing modes, those by name.
    public static func sorted(_ keys: [(harness: String, auth: String)]) -> [(harness: String, auth: String)] {
        let order = PlanAccounts.order(Array(Set(keys.map(\.harness))))
        func rank(_ h: String) -> Int { order.firstIndex(of: h) ?? order.count }
        return keys.sorted { a, b in
            if a.harness != b.harness { return rank(a.harness) < rank(b.harness) }
            if (a.auth == "subscription") != (b.auth == "subscription") { return a.auth == "subscription" }
            return a.auth < b.auth
        }
    }

    /// The window whose share the sidebar names beside the account (“87% ·
    /// 7d”): the binding one while its period runs and it names a share or
    /// is at its limit; else the binding window worked out from the
    /// windows themselves; nil while no window names a share.
    public static func shown(_ a: PlanAccounts.Account, now: Date) -> PlanWindow? {
        if let b = a.bindingWindow, !b.outdated(at: now), b.utilization != nil || b.reached(at: now) { return b }
        return PlanAccounts.binding(a.windows, now: now).flatMap(a.window)
    }

    /// Every window of the account sits in a limit of its own (Antigravity:
    /// a week per model group): each chart's head names its group first,
    /// “Gemini Models · Week · 87%”. Beside a main limit the group follows
    /// the window instead (“Week · Opus”), as `PlanPace.name` has it.
    public static func groupsFirst(_ a: PlanAccounts.Account) -> Bool {
        !a.groups.isEmpty && a.groups.allSatisfy { !$0.limit.isEmpty }
    }

    /// The group named first in the head of `w`'s chart; nil unless the
    /// account's windows all sit in groups.
    public static func groupFirst(_ w: PlanWindow, in a: PlanAccounts.Account) -> String? {
        guard groupsFirst(a) else { return nil }
        return a.groups.first { $0.limit == w.limit }?.name
    }

    /// The daemon polls the account's windows (Codex, Antigravity): its
    /// newest window came from no session. Claude Code's come with a
    /// session's turns.
    public static func polled(_ a: PlanAccounts.Account) -> Bool {
        guard let newest = a.windows.max(by: { $0.updatedAt < $1.updatedAt }) else { return false }
        return newest.sessionId.isEmpty
    }

    /// What the row head names as the windows' source when it is not the
    /// harness itself: the command the daemon polls (Antigravity CLI's
    /// `agy usage`). Nil names the harness.
    public static func source(_ harness: String) -> String? {
        harness == "antigravity" ? "agy usage" : nil
    }
}
