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

    // MARK: Selection and range

    let codexKey = UsageAccountKey(harness: "codex", authMode: "subscription")

    /// shop and blog with Claude Code's and Codex' subscriptions, OpenCode's
    /// API key in shop; Codex' workspaces and days loaded for it alone.
    var mixed: UsageData {
        var shop = UsageData.Usage(), blog = UsageData.Usage()
        shop.week = [UsageRow(harness: "claude", authMode: "subscription", currency: "USD", sessions: 4, costed: 4, cost: 38.2, inputTokens: 2_000),
                     UsageRow(harness: "codex", authMode: "subscription", currency: "USD", sessions: 2, costed: 2, cost: 21.6, inputTokens: 1_800),
                     UsageRow(harness: "opencode", authMode: "api_key", currency: "USD", sessions: 5, costed: 5, cost: 31.4, inputTokens: 600)]
        shop.today = [shop.week[1]]
        shop.month = shop.week
        shop.models[.week] = [UsageModel(model: "Opus 5.5", harness: "claude", authMode: "subscription", turns: 4, inputTokens: 2_000),
                              UsageModel(model: "gpt-5.5", harness: "codex", authMode: "subscription", turns: 2, inputTokens: 1_800)]
        shop.workspaces[.week] = [UsageWorkspace(workspace: "shop/checkout-v2", turns: 6, inputTokens: 3_800)]
        shop.days = [UsageDay(day: "2026-12-19", inputTokens: 100)]
        blog.week = [UsageRow(harness: "codex", authMode: "subscription", currency: "USD", sessions: 1, costed: 1, cost: 8.3, inputTokens: 700)]
        blog.month = blog.week
        blog.days = [UsageDay(day: "2026-12-19", inputTokens: 50), UsageDay(day: "2026-12-20", inputTokens: 70)]
        var d = UsageData(projects: [("shop", shop), ("blog", blog)])
        d.accounts[codexKey] = UsageData.Account(workspaces: [.week: [UsageWorkspace(workspace: "blog/rss-fix", turns: 3, inputTokens: 700)]],
                                                 days: [UsageDay(day: "2026-12-20", inputTokens: 40)])
        return d
    }

    /// “All accounts” first, then the accounts in the fixed order, each
    /// with the key a click selects; ↑↓ walk the list, clamped at both
    /// ends.
    @Test func sidebarStartsWithAllAccounts() {
        let rows = UsageWindow.accounts(mixed.projects, range: .week, plans: PlanAccount.group(usage, now: now))
        let keys = rows.map(\.key)
        #expect(rows.map(\.name) == ["Claude Code", "Codex", "Antigravity CLI", "OpenCode · API key"])
        #expect(keys.map(\.harness) == ["claude", "codex", "antigravity", "opencode"])
        #expect(UsageScope.selections(keys).first == .all)
        #expect(UsageScope.move(.all, by: 1, in: keys) == .account(UsageAccountKey(harness: "claude", authMode: "subscription")))
        #expect(UsageScope.move(.all, by: -1, in: keys) == .all)
        #expect(UsageScope.move(.account(codexKey), by: -2, in: keys) == .all)
        // An account gone after a load gives way to “All accounts”.
        #expect(UsageScope.valid(.account(UsageAccountKey(harness: "gone", authMode: "api_key")), in: keys) == .all)
    }

    /// An account selected: Where it went's rows and models are its own,
    /// Busiest and the days its own load's (their refs name the project);
    /// before that load they are nil, not every account's.
    @Test func selectionScopesEverySection() throws {
        let d = mixed
        let codex = UsageSelection.account(codexKey)
        let scoped = d.scoped(codex)
        #expect(scoped.map { $0.usage.week.map(\.harness) } == [["codex"], ["codex"]])
        #expect(scoped[0].usage.models[.week]?.map(\.model) == ["gpt-5.5"])
        #expect(d.scoped(.all)[0].usage.week.count == 3)
        let ws = try #require(d.workspaces(codex, .week))
        #expect(ws.map(\.project) == ["blog"] && ws.map(\.w.workspace) == ["blog/rss-fix"])
        #expect(d.workspaces(.all, .week)?.map(\.project) == ["shop"])
        #expect(d.dayTokens(codex) == ["2026-12-20": 40])
        #expect(d.dayTokens(.all) == ["2026-12-19": 150, "2026-12-20": 70])
        let claude = UsageSelection.account(UsageAccountKey(harness: "claude", authMode: "subscription"))
        #expect(d.workspaces(claude, .week) == nil && d.dayTokens(claude) == nil)
    }

    /// The cost tables keep their three columns and follow the selection;
    /// a subscription selected empties the billed table with a line that
    /// says why.
    @Test func costTablesFollowTheSelection() {
        let d = mixed
        let all = d.scoped(.all), codex = d.scoped(.account(codexKey))
        #expect(CostTable.lines(all, billed: true).map(\.account) == ["OpenCode · API key"])
        #expect(CostTable.lines(all, billed: false).map(\.account) == ["Claude Code · subscription", "Codex · subscription", "Codex · subscription"])
        #expect(CostTable.lines(codex, billed: true).isEmpty)
        let lines = CostTable.lines(codex, billed: false)
        #expect(lines.map(\.project) == ["shop", "blog"] && lines.allSatisfy { $0.values.count == 3 })
        #expect(lines[0].values.map(\.text) == ["≈ " + money(21.6, "USD"), "≈ " + money(21.6, "USD"), "≈ " + money(21.6, "USD")])
        #expect(lines[1].values[0].text == "–")
        #expect(UsageWindow.nothingBilled(.account(codexKey), listPriceBeside: true) == "Nothing billed – Codex runs on a subscription (list price beside).")
        #expect(UsageWindow.nothingBilled(.account(codexKey), listPriceBeside: false) == "Nothing billed – Codex runs on a subscription.")
        #expect(UsageWindow.nothingBilled(.all, listPriceBeside: true) == "Nothing billed per API key in the last 30 days")
    }

    /// The picked range's column sits on the band.
    @Test func costTableBandsTheRange() {
        #expect(CostTable.band(.today) == [true, false, false])
        #expect(CostTable.band(.week) == [false, true, false])
        #expect(CostTable.band(.month) == [false, false, true])
    }

    /// 30 local days, empty ones included; the range frames today, the
    /// last 7 or all 30. The days are local: half past midnight in Berlin
    /// is the new day, while UTC still counts the old one.
    @Test func dayGridFramesTheRange() throws {
        var berlin = Calendar(identifier: .gregorian)
        berlin.timeZone = try #require(TimeZone(identifier: "Europe/Berlin"))
        // 2026-12-21 00:30 in Berlin, 2026-12-20 23:30 UTC.
        let early = try #require(berlin.date(from: DateComponents(year: 2026, month: 12, day: 21, hour: 0, minute: 30)))
        let sums = ["2026-12-21": 900, "2026-12-15": 100, "2026-11-22": 50, "2026-11-21": 999]
        let week = TokensPerDay.cells(sums, range: .week, now: early, calendar: berlin)
        #expect(week.count == 30 && week.first?.day == "2026-11-22" && week.last?.day == "2026-12-21")
        #expect(week.map(\.tokens).reduce(0, +) == 1_050, "the day before the grid stays out")
        #expect(week.suffix(7).allSatisfy { $0.framed } && week.prefix(23).allSatisfy { !$0.framed })
        #expect(week.first { $0.day == "2026-12-15" }?.framed == true)
        #expect(TokensPerDay.cells(sums, range: .today, now: early, calendar: berlin).filter(\.framed).map(\.day) == ["2026-12-21"])
        let month = TokensPerDay.cells(sums, range: .month, now: early, calendar: berlin)
        #expect(month.allSatisfy { $0.framed })
        // The tooltip's day is the local one: noon of it in the zone.
        let noon = berlin.date(from: DateComponents(year: 2026, month: 12, day: 21, hour: 12))
        #expect(TokensPerDay.date("2026-12-21", timeZone: berlin.timeZone) == noon)
    }

    /// Every call names this Mac's zone and asks for the grid's 30 days;
    /// an account's calls name it, across every project.
    @Test func paramsAskForLocalDays() {
        let p = UsageWindow.params(project: "", range: .week, now: now, account: codexKey)
        #expect(p.tz == TimeZone.current.identifier && p.days == 30 && p.project.isEmpty)
        #expect(p.harness == "codex" && p.authMode == "subscription")
        #expect(p.since == UsageRange.week.since(now: now, calendar: .current))
        let all = UsageWindow.params(project: "shop", range: .today, now: now)
        #expect(all.harness.isEmpty && all.authMode.isEmpty && all.project == "shop")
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
