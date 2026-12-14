import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Plan windows as the menu, the tile and the Usage window read them
/// (UsagePace): pace against even use, the run-out time, a reading from
/// before the reset, a window without a share. English (the scheme's test
/// language); numbers and durations follow the machine's region.
@MainActor struct PlanPaceTests {
    let now = Date(timeIntervalSince1970: 1_800_000_000)

    /// A five-hour window that resets `left` seconds from now, reported
    /// `ago` seconds ago at `used`.
    func five(used: Double?, left: TimeInterval, ago: TimeInterval = 60, status: String = "allowed") -> PlanPace {
        PlanPace(PlanWindow(harness: "claude", window: "five_hour", status: status, utilization: used,
                            resetsAt: Int(now.timeIntervalSince1970 + left), updatedAt: Int((now.timeIntervalSince1970 - ago) * 1000)), now: now)
    }

    @Test func aheadRunsOutBeforeTheReset() throws {
        // Three of five hours passed at the reading (60 %), 80 % used.
        let p = five(used: 0.8, left: 2 * 3600, ago: 0)
        guard case .ahead(let by, let runsOut, let early)? = p.pace else { Issue.record("pace \(String(describing: p.pace))"); return }
        #expect(abs(by - 0.2) < 1e-9)
        // 0.8 in three hours: 100 % after 3.75 hours, 75 min before the reset.
        #expect(abs(runsOut.timeIntervalSince(now) - 45 * 60) < 1)
        #expect(abs(early - 75 * 60) < 1)
        #expect(abs((p.even ?? 0) - 0.6) < 1e-9)
        #expect(p.paceLine?.hasPrefix("\(PlanPace.percent(0.2)) ahead of even use · at this pace it runs out at ") == true)
        #expect(p.paceLine?.hasSuffix(", \(compactDuration(3600)) early") == true)
    }

    @Test func reserveLastsUntilTheReset() {
        let p = five(used: 0.4, left: 2 * 3600, ago: 0)
        guard case .reserve(let by)? = p.pace else { Issue.record("pace \(String(describing: p.pace))"); return }
        #expect(abs(by - 0.2) < 1e-9)
        #expect(p.paceLine == "\(PlanPace.percent(0.2)) in reserve · lasts until the reset")
        #expect(p.sentence == "\(PlanPace.percent(0.2)) in reserve. Lasts until the reset.")
    }

    @Test func tooEarlyForAPace() {
        // Four minutes into the window: the pace shows after 9 minutes.
        let p = five(used: 0.05, left: 5 * 3600 - 240, ago: 0)
        guard case .early(let wait, let after)? = p.pace else { Issue.record("pace \(String(describing: p.pace))"); return }
        #expect(abs(wait - 300) < 1 && abs(after - 540) < 1)
        #expect(p.paceLine == "pace shows after \(compactDuration(540)), \(PlanPace.percent(0.03)) of the window")
    }

    @Test func notNearTheLimit() {
        // Claude names no share below its warning level.
        let p = five(used: nil, left: 3600)
        #expect(p.used == nil && p.pace == nil && p.paceLine == nil)
        #expect(p.value.hasPrefix("not near the limit · resets "))
        #expect(p.sentence == "Not near the limit – Claude Code names the share only near it.")
        #expect(PlanAccount.group([p.window], now: now).first?.quiet == true)
        #expect(five(used: nil, left: 3600, status: "allowed_warning").value.hasPrefix("near the limit · resets "))
    }

    @Test func aReadingFromBeforeTheReset() {
        let p = five(used: 0.9, left: -60, ago: 4 * 3600)
        #expect(p.outdated && p.used == nil && p.even == nil)
        #expect(p.value == "no reading since the reset")
        #expect(p.sentence == "No reading since the reset.")
        #expect(p.stale)
    }

    @Test func limitReached() {
        let p = five(used: 1, left: 1800, status: "rejected")
        #expect(p.limitReached && p.pace == nil)
        #expect(p.paceLine == "limit reached – agents wait for the reset")
        #expect(MenuBarLabel.label(down: false, count: 0, five: p).hasPrefix("sulky: nothing waits, 5-hour limit reached, resets "))
    }

    @Test func accountsAndTheTile() {
        let week = PlanWindow(harness: "claude", window: "seven_day", status: "allowed", utilization: 0.41,
                              resetsAt: Int(now.timeIntervalSince1970) + 86400, updatedAt: Int(now.timeIntervalSince1970 - 720) * 1000)
        let accounts = PlanAccount.group([week, five(used: 0.62, left: 3600, ago: 120).window], now: now)
        #expect(accounts.count == 1 && accounts[0].name == "Claude Code")
        #expect(accounts[0].windows.map(\.name) == ["5-hour window", "Week"])
        #expect(accounts[0].newest?.reported == "reported \(compactDuration(120)) ago")
        #expect(MenuBarLabel.label(down: false, count: 3, five: accounts[0].fiveHour) == "sulky: 3 need you, 5-hour window 62 percent")
        #expect(MenuBarLabel.label(down: false, count: 0, five: five(used: 0.4, left: 3600, ago: 14 * 60))
            == "sulky: nothing waits, 5-hour window 40 percent, usage data is \(compactDuration(14 * 60)) old")
        #expect(MenuBarLabel.label(down: true, count: 3, five: nil) == "sulky: daemon not reachable")
    }

    /// A window of `harness` reported a minute ago, resetting `left`
    /// seconds from now.
    func window(_ harness: String, _ window: String, used: Double?, left: TimeInterval = 3600, status: String = "allowed") -> PlanWindow {
        PlanWindow(harness: harness, window: window, status: status, utilization: used,
                   resetsAt: Int(now.timeIntervalSince1970 + left), updatedAt: Int((now.timeIntervalSince1970 - 60) * 1000))
    }

    /// Claude Code and Codex: one account each, in the
    /// order `account.usage` lists them, each with its windows in rank; a
    /// window per account and kind has its own key (the Usage window's grid).
    @Test func twoAccounts() {
        let accounts = PlanAccount.group([window("claude", "seven_day", used: 0.31, left: 3 * 86400), window("claude", "five_hour", used: 0.62),
                                          window("codex", "five_hour", used: 0.34), window("codex", "seven_day", used: 0.12, left: 4 * 86400)], now: now)
        #expect(accounts.map(\.name) == ["Claude Code", "Codex"])
        #expect(accounts.map { $0.windows.map(\.window.window) } == [["five_hour", "seven_day"], ["five_hour", "seven_day"]])
        #expect(Set(accounts.flatMap(\.windows).map(\.key)).count == 4)
        #expect(accounts.allSatisfy { !$0.quiet && $0.limit == nil })
        // The Usage window's headings leave the account to its row.
        #expect(PaceChart(pace: accounts[1].windows[1], account: "Codex").head == "Week · \(PlanPace.percent(0.12))")
        #expect(PaceChart(pace: accounts[0].windows[0]).head == "5-hour window · \(PlanPace.percent(0.62))")
        // The order is the daemon's; an older daemon's windows alone go
        // Claude Code, Codex, Antigravity, then by name.
        let swapped = [window("codex", "five_hour", used: 0.3), window("claude", "five_hour", used: 0.6)]
        let daemon = AccountUsageResult(windows: swapped, accounts: [PlanAccountSummary(harness: "codex"), PlanAccountSummary(harness: "claude")])
        #expect(PlanAccount.group(daemon, now: now).map(\.harness) == ["codex", "claude"])
        #expect(PlanAccount.group(swapped, now: now).map(\.harness) == ["claude", "codex"])
    }

    /// Antigravity: a week per model group, no main
    /// limit and no 5-hour window. Names carry the group, keys the limit;
    /// the foot's week is the binding group's.
    @Test func antigravityGroups() throws {
        let gemini = PlanWindow(harness: "antigravity", limit: "gemini-models", limitName: "Gemini Models", window: "seven_day", windowSecs: 604_800,
                                status: "allowed", utilization: 0.87, resetsAt: Int(now.timeIntervalSince1970) + 86400,
                                updatedAt: Int(now.timeIntervalSince1970 - 60) * 1000)
        var claude = gemini
        claude.limit = "claude-models"
        claude.limitName = "Claude Models"
        claude.utilization = 0.2
        let usage = AccountUsageResult(windows: [gemini, claude],
                                       accounts: [PlanAccountSummary(harness: "antigravity", binding: PlanWindowRef(limit: "gemini-models", window: "seven_day"))])
        let a = try #require(PlanAccount.group(usage, now: now).first)
        #expect(a.windows.map(\.name) == ["Week · Claude Models", "Week · Gemini Models"])
        #expect(Set(a.windows.map(\.key)) == ["antigravity|claude-models|seven_day", "antigravity|gemini-models|seven_day"])
        #expect(a.fiveHour == nil)
        #expect(a.week?.window.limit == "gemini-models" && a.binding?.window.limit == "gemini-models")
        #expect(a.week.map(SidebarFoot.short) == "7d")
        #expect(a.windows.allSatisfy { $0.rank == 2 && $0.length == 7 * 86400 })
        // Without a share a harness other than Claude says only that.
        var quiet = gemini
        quiet.utilization = nil
        #expect(PlanPace(quiet, now: now).sentence == "No share reported.")
        // A day: its own words.
        var day = gemini
        day.window = "one_day"
        day.windowSecs = 0
        #expect(PlanPace(day, now: now).name == "Day · Gemini Models" && SidebarFoot.short(PlanPace(day, now: now)) == "1d")
        day.limit = ""
        day.limitName = ""
        #expect(PlanPace(day, now: now).name == "Day")
        // Claude's week for Opus, from a daemon with limits and from an older one.
        let opus = window("claude", "seven_day_opus", used: 0.81, left: 3 * 86400)
        #expect(PlanPace(opus, now: now).name == "Week · Opus")
        var limited = opus
        limited.limit = "opus"
        limited.limitName = "Opus"
        #expect(PlanPace(limited, now: now).name == "Week · Opus" && PlanPace(limited, now: now).key == "claude|opus|seven_day_opus")
    }

    /// The daemon names the silent harnesses; for an older daemon the app
    /// guesses them while no harness reports plan windows.
    @Test func silentHarnesses() {
        let m = AppModel.staged(status: StatusResult(), inbox: [])
        m.planUsage = AccountUsageResult(silent: ["opencode"])
        #expect(m.silentHarnesses == ["opencode"])
        m.planUsage = AccountUsageResult(windows: [window("claude", "five_hour", used: 0.2)], silent: ["opencode"])
        #expect(m.silentHarnesses == ["opencode"], "beside an account too")
        m.planFromOlderDaemon = true
        #expect(m.silentHarnesses.isEmpty, "an older daemon: the meters say enough")
    }

    /// The tile follows the tightest account: one at its limit,
    /// else the binding window that runs out first, else the highest
    /// binding share, ties to the first; VoiceOver names it only when there
    /// are several.
    @Test func tightestAccount() throws {
        #expect(PlanAccount.tightest([]) == nil)
        let one = PlanAccount.group([window("claude", "five_hour", used: nil)], now: now)
        #expect(PlanAccount.tightest(one)?.harness == "claude", "a single account, even without a share")

        let both = PlanAccount.group([window("claude", "five_hour", used: 0.62), window("claude", "seven_day", used: 0.31, left: 3 * 86400),
                                      window("codex", "five_hour", used: 0.34), window("codex", "seven_day", used: 0.12, left: 4 * 86400)], now: now)
        let claude = try #require(PlanAccount.tightest(both))
        #expect(claude.harness == "claude")
        #expect(MenuBarLabel.label(down: false, count: 3, five: claude.fiveHour, account: claude.name)
            == "sulky: 3 need you, Claude Code 5-hour window 62 percent")
        let higher = PlanAccount.group([window("claude", "five_hour", used: 0.2), window("codex", "five_hour", used: 0.34)], now: now)
        #expect(PlanAccount.tightest(higher)?.harness == "codex", "the highest 5-hour share")
        let tie = PlanAccount.group([window("claude", "five_hour", used: 0.4), window("codex", "five_hour", used: 0.4)], now: now)
        #expect(PlanAccount.tightest(tie)?.harness == "claude", "a tie goes to the first")
        let quiet = PlanAccount.group([window("claude", "five_hour", used: nil), window("codex", "five_hour", used: 0.1)], now: now)
        #expect(PlanAccount.tightest(quiet)?.harness == "codex", "a named share beats none")

        // Codex at its 5-hour limit wins over Claude's higher share.
        let limit = PlanAccount.group([window("claude", "five_hour", used: 0.62),
                                       window("codex", "five_hour", used: 1, left: 1800, status: "rejected")], now: now)
        let codex = try #require(PlanAccount.tightest(limit))
        #expect(codex.harness == "codex" && codex.limit?.window.window == "five_hour")
        let reset = try #require(codex.limit?.reset)
        #expect(MenuBarLabel.label(down: false, count: 0, five: codex.limit, account: codex.name)
            == "sulky: nothing waits, Codex 5-hour limit reached, resets \(codex.limit?.time(reset) ?? "")")
        // A week at its limit counts too.
        let week = PlanAccount.group([window("claude", "five_hour", used: 0.9),
                                      window("codex", "five_hour", used: 0.2), window("codex", "seven_day", used: 1, left: 86400, status: "rejected")], now: now)
        let weekly = try #require(PlanAccount.tightest(week))
        #expect(weekly.harness == "codex" && weekly.limit?.window.window == "seven_day")
        #expect(MenuBarLabel.label(down: false, count: 0, five: weekly.limit, account: weekly.name).hasPrefix("sulky: nothing waits, Codex weekly limit reached, resets "))
        #expect(MenuBarLabel.label(down: false, count: 0, five: weekly.limit).hasPrefix("sulky: nothing waits, weekly limit reached, resets "))
        // Only a week binds: Antigravity at 87 % of its week, running out
        // before the reset, beats a quiet Claude and Codex at 34 %.
        let agy = PlanWindow(harness: "antigravity", limit: "gemini-models", limitName: "Gemini Models", window: "seven_day", windowSecs: 604_800,
                             status: "allowed", utilization: 0.87, resetsAt: Int(now.timeIntervalSince1970) + 86400,
                             updatedAt: Int(now.timeIntervalSince1970 - 60) * 1000)
        let three = PlanAccount.group([window("claude", "five_hour", used: nil), window("codex", "five_hour", used: 0.34), agy], now: now)
        #expect(three.map(\.harness) == ["claude", "codex", "antigravity"])
        #expect(PlanAccount.tightest(three)?.harness == "antigravity")
        #expect(PlanAccount.tightest(three)?.binding?.name == "Week · Gemini Models")
    }

    /// The sidebar's foot: “~16:20” only when the projection
    /// runs out before the reset, else the reset's time; nothing after it.
    @Test func footDueTime() throws {
        let ahead = five(used: 0.8, left: 2 * 3600, ago: 0)
        #expect(ahead.due == "~" + ahead.time(now.addingTimeInterval(45 * 60)))
        let reserve = five(used: 0.4, left: 2 * 3600, ago: 0)
        #expect(reserve.due == reserve.time(try #require(reserve.reset)))
        let quiet = five(used: nil, left: 3600)
        #expect(quiet.due == quiet.time(try #require(quiet.reset)), "no share: the reset")
        #expect(five(used: 0.9, left: -60, ago: 4 * 3600).due == nil, "a reading from before the reset")
    }

    /// The week's row at the foot: the reset's weekday (“Mon”), its time
    /// when it resets later today; the reading's age (“12m ago”).
    @Test func footResetDayAndAge() throws {
        let inThreeDays = now.addingTimeInterval(3 * 86400)
        let week = PlanPace(PlanWindow(harness: "claude", window: "seven_day", status: "allowed", utilization: 0.31,
                                       resetsAt: Int(inThreeDays.timeIntervalSince1970), updatedAt: Int(now.timeIntervalSince1970 - 720) * 1000), now: now)
        #expect(week.resetDay == inThreeDays.formatted(.dateTime.weekday(.abbreviated)))
        #expect(week.age == "\(compactDuration(720)) ago")
        let soon = five(used: 0.5, left: 60)
        let reset = try #require(soon.reset)
        if Calendar.current.isDate(reset, inSameDayAs: now) { #expect(soon.resetDay == soon.time(reset)) }
        #expect(five(used: 0.9, left: -60, ago: 4 * 3600).resetDay == nil)
        let accounts = PlanAccount.group([week.window, five(used: 0.62, left: 3600).window], now: now)
        #expect(accounts.first?.week?.window.window == "seven_day" && accounts.first?.fiveHour?.window.window == "five_hour")
        // The pace under the expanded chart.
        #expect(SidebarFoot.paceWords(five(used: 0.8, left: 2 * 3600, ago: 0))?.hasPrefix("ahead · runs out ~") == true)
        #expect(SidebarFoot.paceWords(five(used: 0.4, left: 2 * 3600, ago: 0)) == "\(PlanPace.percent(0.2)) in reserve")
        #expect(SidebarFoot.paceWords(five(used: nil, left: 3600)) == "not near the limit")
        #expect(SidebarFoot.paceWords(five(used: 1, left: 1800, status: "rejected")) == "limit reached")
    }

    /// The limit reached once per period, its reset while
    /// sessions wait, the weekly pace once a day.
    @Test func planAlertsOncePerState() {
        let reached = five(used: 1, left: 1800, status: "rejected").window
        let waiting = [InboxEntry(workspace: "blog/rss-fix", sessionId: "s4", state: SessionState.rateLimited, harness: "claude"),
                       InboxEntry(workspace: "shop/x", sessionId: "s9", state: SessionState.running, harness: "claude")]
        let first = PlanAlert.due([reached], inbox: waiting, sent: [], now: now)
        #expect(first.alerts.count == 1)
        #expect(first.alerts.first?.kind == .reached && first.alerts.first?.waiting == ["s4"])
        #expect(first.alerts.first?.body.hasPrefix("5-hour limit reached – resets ") == true)
        #expect(first.alerts.first?.body.hasSuffix(". rss-fix waits for it.") == true)
        // Sent once: not again while it holds.
        #expect(PlanAlert.due([reached], inbox: waiting, sent: first.keys, now: now).alerts.isEmpty)
        // The reset passed: once, while a session waits.
        let later = now.addingTimeInterval(1900)
        let reset = PlanAlert.due([], inbox: waiting, sent: first.keys, now: later)
        #expect(reset.alerts.map(\.body) == ["Limit reset – rss-fix can continue."])
        // The app names it by its title.
        let titled = PlanAlert.due([], inbox: waiting, sent: first.keys, now: later, name: { $0 == "blog/rss-fix" ? "RSS feed fix" : $0 })
        #expect(titled.alerts.map(\.body) == ["Limit reset – RSS feed fix can continue."])
        #expect(PlanAlert.due([], inbox: waiting, sent: first.keys.union(reset.keys), now: later).alerts.isEmpty)
        // Nobody waits: remembered, not posted.
        let quiet = PlanAlert.due([], inbox: [], sent: first.keys, now: later)
        #expect(quiet.alerts.isEmpty && quiet.keys.count == 1)
    }

    @Test func weeklyPaceOnceADay() {
        // Half the week passed, 70 % used: ahead, runs out before the reset.
        let week = PlanWindow(harness: "claude", window: "seven_day", status: "allowed", utilization: 0.7,
                              resetsAt: Int(now.timeIntervalSince1970) + 7 * 43200, updatedAt: Int(now.timeIntervalSince1970 - 60) * 1000)
        let due = PlanAlert.due([week], inbox: [], sent: [], now: now)
        #expect(due.alerts.map(\.kind) == [.pace])
        #expect(due.alerts.first?.body.hasPrefix("At this pace the weekly limit runs out ") == true)
        #expect(PlanAlert.due([week], inbox: [], sent: due.keys, now: now.addingTimeInterval(60)).alerts.isEmpty, "once a day")
        #expect(PlanAlert.due([week], inbox: [], sent: due.keys, now: now.addingTimeInterval(86400)).alerts.map(\.kind) == [.pace], "again the next day")
        #expect(PlanAlert.pruned(due.keys, now: now.addingTimeInterval(20 * 86400)).isEmpty)
    }

    /// Every window with a reset alerts; an account's only limit and a day
    /// by their plain words (groups: MenuBarUsageTests); keys name the
    /// limit, the main one's as before limits.
    @Test func planAlertsOfEveryLimit() {
        let at = Int(now.timeIntervalSince1970) + 86400
        let agy = PlanWindow(harness: "antigravity", limit: "gemini-models", limitName: "Gemini Models", window: "seven_day", windowSecs: 604_800,
                             status: "rejected", utilization: 1, resetsAt: at, updatedAt: Int(now.timeIntervalSince1970 - 60) * 1000)
        let due = PlanAlert.due([agy], inbox: [], sent: [], now: now)
        #expect(due.alerts.map(\.kind) == [.reached])
        #expect(due.alerts.first?.body.hasPrefix("Weekly limit reached – resets ") == true)
        #expect(due.keys == ["reached|antigravity|gemini-models/seven_day|\(at)"])
        // Its reset comes once the period passed.
        #expect(PlanAlert.due([], inbox: [], sent: due.keys, now: now.addingTimeInterval(86400 + 60)).keys
            == ["reset|antigravity|gemini-models/seven_day|\(at)"])
        // A day of the main limit; the 5-hour key unchanged.
        let day = PlanWindow(harness: "codex", window: "one_day", status: "rejected", utilization: 1, resetsAt: at,
                             updatedAt: Int(now.timeIntervalSince1970 - 60) * 1000)
        #expect(PlanAlert.due([day], inbox: [], sent: [], now: now).alerts.first?.body.hasPrefix("Daily limit reached – resets ") == true)
        let five = five(used: 1, left: 1800, status: "rejected").window
        #expect(PlanAlert.due([five], inbox: [], sent: [], now: now).keys == ["reached|claude|five_hour|\(five.resetsAt)"])
        // The pace of the only group's week.
        var ahead = agy
        ahead.status = "allowed"
        ahead.utilization = 0.7
        ahead.resetsAt = Int(now.timeIntervalSince1970) + 7 * 43200
        #expect(PlanAlert.due([ahead], inbox: [], sent: [], now: now).alerts.first?.body.hasPrefix("At this pace the weekly limit runs out ") == true)
    }
}
