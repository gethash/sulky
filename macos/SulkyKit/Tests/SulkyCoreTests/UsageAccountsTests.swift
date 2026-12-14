import Foundation
import SulkyKit
import Testing

/// The Usage window's plan limits: the sidebar's
/// order and share, group-first heads, where the windows come from.
struct UsageAccountsTests {
    let now = Date(timeIntervalSince1970: 1_800_000_000)

    func window(_ harness: String, _ window: String, limit: String = "", name: String = "", secs: Int = 0,
                used: Double?, left: TimeInterval = 3600, status: String = "allowed", session: String = "") -> PlanWindow {
        PlanWindow(harness: harness, limit: limit, limitName: name, window: window, windowSecs: secs, status: status, utilization: used,
                   resetsAt: Int(now.timeIntervalSince1970 + left), updatedAt: Int((now.timeIntervalSince1970 - 60) * 1000), sessionId: session)
    }

    func account(_ windows: [PlanWindow], binding: PlanWindowRef? = nil) throws -> PlanAccounts.Account {
        let h = try #require(windows.first?.harness)
        let summaries = binding.map { [PlanAccountSummary(harness: h, binding: $0)] } ?? []
        return try #require(PlanAccounts(AccountUsageResult(windows: windows, accounts: summaries), now: now).accounts.first)
    }

    var antigravity: [PlanWindow] {
        [window("antigravity", "seven_day", limit: "gemini-models", name: "Gemini Models", secs: 604_800, used: 0.87, left: 86400),
         window("antigravity", "seven_day", limit: "claude-models", name: "Claude Models", secs: 604_800, used: 0.2, left: 86400)]
    }

    @Test func sidebarOrder() {
        let keys: [(harness: String, auth: String)] = [("opencode", "api_key"), ("antigravity", "subscription"), ("claude", "api_key"),
                                                       ("codex", "subscription"), ("claude", "subscription"), ("aider", "api_key")]
        let sorted = UsageAccounts.sorted(keys).map { $0.harness + "/" + $0.auth }
        #expect(sorted == ["claude/subscription", "claude/api_key", "codex/subscription", "antigravity/subscription", "aider/api_key", "opencode/api_key"])
    }

    /// The binding window, a week too; a binding window whose period has
    /// reset gives way to one worked out from the rest.
    @Test func shownIsTheBindingWindow() throws {
        let agy = try account(antigravity, binding: PlanWindowRef(limit: "gemini-models", window: "seven_day"))
        #expect(UsageAccounts.shown(agy, now: now)?.limit == "gemini-models")

        let claude = [window("claude", "five_hour", used: 0.62, session: "s1"), window("claude", "seven_day", used: 0.31, left: 3 * 86400, session: "s1")]
        let c = try account(claude, binding: PlanWindowRef(limit: "", window: "five_hour"))
        #expect(UsageAccounts.shown(c, now: now)?.window == "five_hour")
        // The 5-hour window has reset since: the week.
        #expect(UsageAccounts.shown(c, now: now.addingTimeInterval(2 * 3600))?.window == "seven_day")
        // Not near the limit: no share, nothing shown.
        let quiet = try account(claude.map { var w = $0; w.utilization = nil; return w })
        #expect(UsageAccounts.shown(quiet, now: now) == nil)
        // At its limit without a share: shown.
        let rejected = try account([window("claude", "five_hour", used: nil, status: "rejected")], binding: PlanWindowRef(limit: "", window: "five_hour"))
        #expect(UsageAccounts.shown(rejected, now: now)?.status == "rejected")
    }

    /// Antigravity's windows all sit in groups: the group first. Claude's
    /// Opus week beside the main limit: not.
    @Test func groupsFirst() throws {
        let agy = try account(antigravity)
        #expect(UsageAccounts.groupsFirst(agy))
        #expect(agy.windows.map { UsageAccounts.groupFirst($0, in: agy) } == ["Claude Models", "Gemini Models"])
        let claude = try account([window("claude", "five_hour", used: 0.5), window("claude", "seven_day_opus", limit: "opus", name: "Opus", used: 0.44, left: 86400)])
        #expect(!UsageAccounts.groupsFirst(claude))
        #expect(claude.windows.allSatisfy { UsageAccounts.groupFirst($0, in: claude) == nil })
    }

    @Test func source() throws {
        #expect(UsageAccounts.polled(try account(antigravity)))
        #expect(!UsageAccounts.polled(try account([window("claude", "five_hour", used: 0.5, session: "s1")])))
        #expect(UsageAccounts.source("antigravity") == "agy usage")
        #expect(UsageAccounts.source("codex") == nil)
    }
}
