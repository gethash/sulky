import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The menu bar across accounts and model groups: the tile follows the
/// binding window of the tightest account, a week too, and VoiceOver
/// names account, group and window; the menu's sub-heads and sources;
/// the alerts of a group. English (the scheme's test language).
@MainActor struct MenuBarUsageTests {
    let now = Date(timeIntervalSince1970: 1_800_000_000)

    /// A window reported a minute ago that resets `left` seconds from now.
    func window(_ harness: String, _ window: String, limit: String = "", name: String = "", secs: Int = 0,
                used: Double?, left: TimeInterval = 3600, status: String = "allowed", ago: TimeInterval = 60) -> PlanWindow {
        PlanWindow(harness: harness, limit: limit, limitName: name, window: window, windowSecs: secs, status: status, utilization: used,
                   resetsAt: Int(now.timeIntervalSince1970 + left), updatedAt: Int((now.timeIntervalSince1970 - ago) * 1000))
    }

    func gemini(used: Double = 0.87, status: String = "allowed") -> PlanWindow {
        window("antigravity", "seven_day", limit: "gemini-models", name: "Gemini Models", secs: 604_800, used: used, left: 86400, status: status, ago: 120)
    }

    func opus(used: Double = 0.81, status: String = "allowed", left: TimeInterval = 3 * 86400) -> PlanWindow {
        window("claude", "seven_day_opus", limit: "opus", name: "Opus", secs: 604_800, used: used, left: left, status: status)
    }

    /// “A week binds”: Antigravity CLI's week at 87 % runs out before its
    /// reset; the tile fills with it and VoiceOver names it.
    @Test func aWeekBindsTheTile() throws {
        let accounts = PlanAccount.group([window("claude", "five_hour", used: nil), window("codex", "five_hour", used: 0.34), gemini()], now: now)
        let tight = try #require(PlanAccount.tightest(accounts))
        let shown = try #require(tight.shown)
        #expect(tight.harness == "antigravity" && shown.window.window == "seven_day" && shown.used == 0.87)
        #expect(tight.groupName(of: shown) == nil, "the account's only limit is not named")
        #expect(MenuBarLabel.label(down: false, count: 2, five: shown, account: tight.name, group: tight.groupName(of: shown))
            == "sulky: 2 need you, Antigravity CLI week 87 percent")
        #expect(MenuBarLabel.label(down: false, count: 0, five: shown) == "sulky: nothing waits, week 87 percent", "alone: no account")

        // Two groups: the binding one is named.
        let two = PlanAccount.group([gemini(), window("antigravity", "seven_day", limit: "claude-models", name: "Claude Models", secs: 604_800,
                                                      used: 0.2, left: 86400)], now: now)
        let agy = try #require(two.first)
        let bound = try #require(agy.shown)
        #expect(agy.groupName(of: bound) == "Gemini Models")
        #expect(MenuBarLabel.label(down: false, count: 0, five: bound, account: agy.name, group: agy.groupName(of: bound))
            == "sulky: nothing waits, Antigravity CLI Gemini Models week 87 percent")
    }

    /// The tile falls back to the 5-hour window while nothing binds (Claude
    /// Code not near the limit): no share, the cursor solid.
    @Test func quietClaudeShowsItsFiveHours() throws {
        let accounts = PlanAccount.group([window("claude", "five_hour", used: nil), window("claude", "seven_day", used: nil, left: 3 * 86400)], now: now)
        let shown = try #require(PlanAccount.tightest(accounts)?.shown)
        #expect(shown.window.window == "five_hour" && shown.used == nil)
        #expect(MenuBarLabel.label(down: false, count: 2, five: shown) == "sulky: 2 need you")
    }

    /// Codex at its limit (“Two accounts, one at its limit”) and
    /// Claude Code's Opus week at its limit, named by its group.
    @Test func reachedLimits() throws {
        let codex = PlanAccount.group([window("claude", "five_hour", used: 0.62),
                                       window("codex", "five_hour", used: 1, left: 1800, status: "rejected")], now: now)
        let c = try #require(PlanAccount.tightest(codex))
        let five = try #require(c.shown)
        let at = five.time(try #require(five.reset))
        #expect(MenuBarLabel.label(down: false, count: 0, five: five, account: c.name, group: c.groupName(of: five))
            == "sulky: nothing waits, Codex 5-hour limit reached, resets \(at)")

        let claude = PlanAccount.group([window("claude", "five_hour", used: 0.4), window("claude", "seven_day", used: 0.5, left: 3 * 86400),
                                        opus(used: 1, status: "rejected"), window("codex", "five_hour", used: 0.3)], now: now)
        let t = try #require(PlanAccount.tightest(claude))
        let week = try #require(t.shown)
        let reset = week.time(try #require(week.reset))
        #expect(t.harness == "claude" && week.window.limit == "opus")
        #expect(MenuBarLabel.label(down: false, count: 0, five: week, account: t.name, group: t.groupName(of: week))
            == "sulky: nothing waits, Claude Code Opus week limit reached, resets \(reset)")
        #expect(MenuBarLabel.label(down: false, count: 0, five: week, group: "Opus") == "sulky: nothing waits, Opus week limit reached, resets \(reset)")
    }

    /// Menu: Claude Code's Opus week beside its main windows (no sub-head,
    /// named in its key), Antigravity CLI's groups under sub-heads with
    /// their windows' plain names, its source polled.
    @Test func menuGroups() throws {
        let claudeGemini = [window("claude", "five_hour", used: 0.62), window("claude", "seven_day", used: 0.31, left: 3 * 86400), opus(used: 0.44),
                            gemini(), window("antigravity", "seven_day", limit: "claude-models", name: "Claude Models", secs: 604_800,
                                             used: 0.2, left: 86400, ago: 120)]
        let accounts = PlanAccount.group(claudeGemini, now: now)
        let claude = try #require(accounts.first)
        let agy = try #require(accounts.last)
        #expect(!claude.subheads && agy.subheads)
        #expect(claude.windows.map(\.name) == ["5-hour window", "Week", "Week · Opus"])
        #expect(claude.plan.groups.map(\.limit) == ["", "opus"])
        #expect(agy.plan.groups.map(\.name) == ["Claude Models", "Gemini Models"])
        #expect(agy.plan.groups.map { agy.windows(of: $0).map(\.windowName) } == [["Week"], ["Week"]])
        #expect(claude.source(try #require(claude.newest)) == "reported \(compactDuration(60)) ago")
        #expect(agy.source(try #require(agy.newest)) == "polled \(compactDuration(120)) ago")
        // Codex without a share is quiet, but not Claude's kind of quiet:
        // the menu says “No share reported.” there (PlanSection).
        #expect(PlanAccount.group([window("codex", "five_hour", used: nil)], now: now).first?.quiet == true)
    }

    /// A group's limit reached names the group and counts only
    /// the agents paused by it; the main limit keeps its words and its key.
    @Test func groupAlerts() throws {
        let opusAt = Int(now.timeIntervalSince1970 + 3 * 86400)
        let paused = { (id: String, reset: Int) in
            InboxEntry(workspace: "shop/" + id, sessionId: id, state: SessionState.rateLimited, harness: "claude", rateLimitResetsAt: reset)
        }
        let inbox = [paused("a", opusAt), paused("b", opusAt), paused("c", Int(now.timeIntervalSince1970) + 1800)]
        let windows = [window("claude", "five_hour", used: 0.4), opus(used: 1, status: "rejected")]
        let due = PlanAlert.due(windows, inbox: inbox, sent: [], now: now)
        let alert = try #require(due.alerts.first)
        let at = PlanPace(windows[1], now: now).time(Date(timeIntervalSince1970: TimeInterval(opusAt)))
        #expect(due.alerts.count == 1)
        #expect(alert.title == "sulky · Claude Code")
        #expect(alert.body == "Weekly limit for Opus reached – resets \(at). 2 agents on Opus wait for it.")
        #expect(alert.waiting == ["a", "b"] && alert.limit == "opus")
        #expect(due.keys == ["reached|claude|opus/seven_day_opus|\(opusAt)"])
        // Its reset: only the agents paused by Opus.
        let reset = PlanAlert.due(windows, inbox: inbox, sent: due.keys, now: now.addingTimeInterval(3 * 86400 + 60))
        #expect(reset.alerts.map(\.waiting) == [["a", "b"]] && reset.alerts.first?.limit == "opus")
        #expect(reset.alerts.first?.body == "Limit reset – 2 agents can continue.")

        // The main 5-hour window beside it: every paused agent, as before.
        let five = window("claude", "five_hour", used: 1, left: 1800, status: "rejected")
        let main = PlanAlert.due([five, opus(used: 0.3)], inbox: inbox, sent: [], now: now)
        #expect(main.alerts.first?.body.hasPrefix("5-hour limit reached – resets ") == true)
        #expect(main.alerts.first?.body.hasSuffix(". 3 agents wait for it.") == true)
        #expect(main.alerts.first?.limit == "" && main.keys == ["reached|claude|five_hour|\(five.resetsAt)"])

        // One agent on the group: named by its title.
        let one = PlanAlert.due(windows, inbox: [paused("a", opusAt)], sent: [], now: now, name: { _ in "Fix RSS feed dates" })
        #expect(one.alerts.first?.body.hasSuffix(". Fix RSS feed dates waits for it.") == true)
    }

    /// The pace of a group's week, named when the account has
    /// another limit; a group's 5-hour window and day by their words.
    @Test func groupPaceAndOtherWindows() {
        // Half the week passed, 70 % used: ahead, runs out before the reset.
        var ahead = gemini(used: 0.7)
        ahead.resetsAt = Int(now.timeIntervalSince1970) + 7 * 43200
        ahead.updatedAt = Int(now.timeIntervalSince1970 - 60) * 1000
        let other = window("antigravity", "seven_day", limit: "claude-models", name: "Claude Models", secs: 604_800, used: 0.1, left: 7 * 43200)
        let pace = PlanAlert.due([ahead, other], inbox: [], sent: [], now: now)
        #expect(pace.alerts.map(\.kind) == [.pace])
        #expect(pace.alerts.first?.title == "sulky · Antigravity CLI")
        #expect(pace.alerts.first?.body.hasPrefix("At this pace the weekly limit for Gemini Models runs out ") == true)

        let main = window("codex", "five_hour", used: 0.2)
        let fiveOfGroup = window("codex", "five_hour", limit: "gpt-5-codex", name: "GPT-5 Codex", secs: 18000, used: 1, left: 1800, status: "rejected")
        #expect(PlanAlert.due([main, fiveOfGroup], inbox: [], sent: [], now: now).alerts.first?.body
            .hasPrefix("5-hour limit for GPT-5 Codex reached – resets ") == true)
        let dayOfGroup = window("codex", "one_day", limit: "gpt-5-codex", name: "GPT-5 Codex", secs: 86400, used: 1, left: 1800, status: "rejected")
        #expect(PlanAlert.due([main, dayOfGroup], inbox: [], sent: [], now: now).alerts.first?.body
            .hasPrefix("Daily limit for GPT-5 Codex reached – resets ") == true)
    }
}
