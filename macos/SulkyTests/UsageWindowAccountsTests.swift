import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The Usage window's plan limits across accounts and model groups: the
/// sidebar's binding shares in the fixed order, chart heads by window and
/// group, the week's pace sentence, and foot with Antigravity CLI.
/// English (the scheme's test language).
@MainActor struct UsageWindowAccountsTests {
    let now = Date(timeIntervalSince1970: 1_800_000_000)

    func window(_ harness: String, _ window: String, limit: String = "", name: String = "", secs: Int = 0, used: Double?,
                left: TimeInterval = 3600, status: String = "allowed", session: String = "") -> PlanWindow {
        PlanWindow(harness: harness, limit: limit, limitName: name, window: window, windowSecs: secs, status: status, utilization: used,
                   resetsAt: Int(now.timeIntervalSince1970 + left), updatedAt: Int((now.timeIntervalSince1970 - 60) * 1000), sessionId: session)
    }

    var claude: [PlanWindow] {
        [window("claude", "five_hour", used: 0.62, session: "s1"), window("claude", "seven_day", used: 0.31, left: 4 * 86400, session: "s1"),
         window("claude", "seven_day_opus", limit: "opus", name: "Opus", secs: 604_800, used: 0.44, left: 4 * 86400, session: "s1")]
    }
    var codex: [PlanWindow] { [window("codex", "five_hour", used: 0.34), window("codex", "seven_day", used: 0.12, left: 5 * 86400)] }
    var antigravity: [PlanWindow] {
        [window("antigravity", "seven_day", limit: "gemini-models", name: "Gemini Models", secs: 604_800, used: 0.87, left: 2 * 86400),
         window("antigravity", "seven_day", limit: "claude-models", name: "Claude Models", secs: 604_800, used: 0.2, left: 2 * 86400)]
    }

    var usage: AccountUsageResult {
        AccountUsageResult(windows: antigravity + codex + claude,
                           accounts: [PlanAccountSummary(harness: "claude", binding: PlanWindowRef(limit: "", window: "five_hour")),
                                      PlanAccountSummary(harness: "codex", binding: PlanWindowRef(limit: "", window: "five_hour")),
                                      PlanAccountSummary(harness: "antigravity", binding: PlanWindowRef(limit: "gemini-models", window: "seven_day"))],
                           silent: ["opencode"])
    }

    /// Claude Code, Codex, Antigravity CLI, then OpenCode's API key; each
    /// subscription with its binding share and window, a week too.
    @Test func sidebarShowsTheBindingShare() {
        var u = UsageData.Usage()
        u.week = [UsageRow(harness: "opencode", authMode: "api_key", currency: "USD", sessions: 5, costed: 5, cost: 31.4),
                  UsageRow(harness: "claude", authMode: "subscription", sessions: 14)]
        u.month = u.week
        let rows = UsageWindow.accounts([("shop", u)], range: .week, plans: PlanAccount.group(usage, now: now))
        #expect(rows.map(\.name) == ["Claude Code", "Codex", "Antigravity CLI", "OpenCode · API key"])
        let share = { (s: Double, w: String) in PlanPace.percent(s) + " · " + w }
        #expect(Array(rows.map(\.trailing).prefix(3)) == [share(0.62, "5h"), share(0.34, "5h"), share(0.87, "7d")])
        #expect(rows[3].money && rows[3].trailing == money(31.4, "USD"))
        #expect(rows[2].note?.hasPrefix("Week · Gemini Models, ") == true)
    }

    /// A billed account shows its cost once one above zero was reported;
    /// a reported $0.00 and nothing reported show its tokens in the range.
    @Test func sidebarFallsBackToTokens() {
        var u = UsageData.Usage()
        u.week = [UsageRow(harness: "opencode", authMode: "provider", currency: "USD", sessions: 3, costed: 3, cost: 0, turns: 9,
                           inputTokens: 332_000, outputTokens: 3_500),
                  UsageRow(harness: "opencode", authMode: "api_key", currency: "USD", sessions: 2, costed: 2, cost: 12.5, turns: 4, inputTokens: 1_000)]
        u.month = u.week
        var rows = UsageWindow.accounts([("shop", u)], range: .week, plans: [])
        #expect(rows.map(\.name) == ["OpenCode · API key", "OpenCode · provider"])
        #expect(rows[0].money && rows[0].trailing == money(12.5, "USD"))
        #expect(!rows[1].money && rows[1].trailing == "336k tokens")
        // Nothing reported either: the tokens still say more than “not reported”.
        u.week[0].costed = 0
        u.week[0].cost = 0
        rows = UsageWindow.accounts([("shop", u)], range: .week, plans: [])
        #expect(rows[1].trailing == "336k tokens")
        // No tokens and no cost: “not reported”.
        u.week = [UsageRow(harness: "opencode", authMode: "provider", sessions: 1)]
        rows = UsageWindow.accounts([("shop", u)], range: .week, plans: [])
        #expect(rows[1].trailing == notReported)
    }

    /// $0.00 is a reported cost: shown, but not an amount in the money colour.
    @Test func zeroCostIsReported() throws {
        let zero = try #require(cost([UsageRow(harness: "opencode", authMode: "provider", currency: "USD", sessions: 2, costed: 2, cost: 0)]))
        #expect(zero.text == money(0, "USD") && !zero.positive)
        let some = try #require(cost([UsageRow(harness: "opencode", authMode: "provider", currency: "USD", sessions: 2, costed: 2, cost: 0.5)]))
        #expect(some.positive)
        #expect(cost([UsageRow(harness: "opencode", authMode: "provider", sessions: 2)]) == nil)
    }

    /// No window names a share (Claude Code below its warning level): “–”,
    /// the tooltip says why; never the 5 hours of another account.
    @Test func quietAccountShowsADash() throws {
        let quiet = claude.map { w -> PlanWindow in
            var q = w
            q.utilization = nil
            return q
        }
        let a = try #require(PlanAccount.group(AccountUsageResult(windows: quiet), now: now).first)
        let row = UsageWindow.planRow(a)
        #expect(row.trailing == "–")
        #expect(row.note?.contains("not near the limit") == true)
    }

    /// The heads name window and group, not the account (the row does);
    /// an account whose windows all sit in groups names the group first.
    @Test func chartHeads() throws {
        let accounts = PlanAccount.group(usage, now: now)
        #expect(accounts.map(\.harness) == ["claude", "codex", "antigravity"])
        let heads = accounts.map { a in
            a.windows.map { PaceChart(pace: $0, account: a.name, group: UsageAccounts.groupFirst($0.window, in: a.plan)).head }
        }
        let pc = PlanPace.percent
        #expect(heads[0] == ["5-hour window · \(pc(0.62))", "Week · \(pc(0.31))", "Week · Opus · \(pc(0.44))"])
        #expect(heads[1] == ["5-hour window · \(pc(0.34))", "Week · \(pc(0.12))"])
        #expect(heads[2] == ["Claude Models · Week · \(pc(0.2))", "Gemini Models · Week · \(pc(0.87))"])
    }

    /// A week ahead of even use says when the week runs out.
    @Test func weekAheadSentence() throws {
        // Five of seven days passed, 87 % used: ahead by 16 %.
        let w = window("antigravity", "seven_day", limit: "gemini-models", name: "Gemini Models", secs: 604_800, used: 0.87, left: 2 * 86400)
        var p = w
        p.updatedAt = Int(now.timeIntervalSince1970 * 1000)
        let pace = PlanPace(p, now: now)
        guard case .ahead(_, let runsOut, _)? = pace.pace else { Issue.record("pace \(String(describing: pace.pace))"); return }
        #expect(pace.sentence == "\(PlanPace.percent(0.87 - 5.0 / 7)) ahead of even use. At this pace the week runs out \(pace.time(runsOut)).")
    }

    /// The foot names Antigravity CLI's Google login and agy usage
    /// when it is listed on a subscription.
    @Test func harnessFoot() {
        let agy = HarnessInfo(name: "antigravity", auth: "subscription")
        let codex = HarnessInfo(name: "codex", auth: "subscription")
        #expect(!HarnessSettings.foot([HarnessInfo(name: "claude", auth: "subscription")]).contains("Antigravity"))
        let both = HarnessSettings.foot([codex, agy])
        #expect(both.contains("Codex signs in with ChatGPT"))
        #expect(both.hasSuffix("Antigravity CLI signs in with Google; plan windows from agy usage, polled (a week per model group, no tokens spent)."))
    }
}
