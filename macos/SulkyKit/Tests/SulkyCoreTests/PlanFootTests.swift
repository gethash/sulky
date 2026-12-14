import Foundation
import SulkyKit
import Testing

/// The plan accounts at the sidebar's foot (`PlanFoot`): which windows a
/// block shows, the dense row's window, the meter's width rule and the
/// head's ages.
struct PlanFootTests {
    let now = Date(timeIntervalSince1970: 1_800_000_000)

    func window(_ harness: String, _ window: String, limit: String = "", name: String = "", secs: Int = 0,
                used: Double?, left: TimeInterval = 3600, age: TimeInterval = 60, status: String = "allowed") -> PlanWindow {
        PlanWindow(harness: harness, limit: limit, limitName: name, window: window, windowSecs: secs, status: status, utilization: used,
                   resetsAt: Int(now.timeIntervalSince1970 + left), updatedAt: Int((now.timeIntervalSince1970 - age) * 1000))
    }

    func accounts(_ windows: [PlanWindow], _ summaries: [PlanAccountSummary] = []) -> [PlanAccounts.Account] {
        PlanAccounts(AccountUsageResult(windows: windows, accounts: summaries), now: now).accounts
    }

    @Test func mainWindowsOnlyWhileTheyBind() throws {
        let ws = [window("claude", "five_hour", used: 0.4),
                  window("claude", "seven_day", used: 0.3, left: 3 * 86400),
                  window("claude", "seven_day_opus", limit: "opus", name: "Opus", used: 0.5, left: 3 * 86400)]
        let calm = try #require(accounts(ws, [PlanAccountSummary(harness: "claude", binding: PlanWindowRef(limit: "", window: "five_hour"))]).first)
        #expect(PlanFoot.windows(calm).map(\.window) == ["five_hour", "seven_day"], "Opus does not bind: no row")
        #expect(PlanFoot.otherLimit(calm.windows[0], of: calm) == nil)

        let opus = try #require(accounts(ws, [PlanAccountSummary(harness: "claude", binding: PlanWindowRef(limit: "opus", window: "seven_day_opus"))]).first)
        let rows = PlanFoot.windows(opus)
        #expect(rows.map(\.window) == ["five_hour", "seven_day", "seven_day_opus"], "the binding Opus week after the main windows")
        #expect(PlanFoot.otherLimit(rows[2], of: opus) == "Opus")
        #expect(PlanFoot.otherLimit(rows[1], of: opus) == nil)
    }

    @Test func olderDaemonFilesClaudesModelWeeksUnderTheMainLimit() throws {
        // No limits and no accounts: the Opus week binds at 81 %.
        let a = try #require(accounts([window("claude", "five_hour", used: 0.2),
                                       window("claude", "seven_day", used: 0.3, left: 3 * 86400),
                                       window("claude", "seven_day_opus", used: 0.81, left: 3 * 86400)]).first)
        let rows = PlanFoot.windows(a)
        #expect(rows.map(\.window) == ["five_hour", "seven_day", "seven_day_opus"])
        #expect(PlanFoot.otherLimit(rows[2], of: a) == "Opus")
        // Not binding: left out.
        let calm = try #require(accounts([window("claude", "five_hour", used: 0.9),
                                          window("claude", "seven_day_sonnet", used: 0.1, left: 3 * 86400)]).first)
        #expect(PlanFoot.windows(calm).map(\.window) == ["five_hour"])
    }

    @Test func weekOnlyAccountHasItsWeekAlone() throws {
        let ws = [window("antigravity", "seven_day", limit: "gemini-models", name: "Gemini Models", secs: 604_800, used: 0.87, left: 86400),
                  window("antigravity", "seven_day", limit: "claude-models", name: "Claude Models", secs: 604_800, used: 0.2, left: 86400)]
        let a = try #require(accounts(ws, [PlanAccountSummary(harness: "antigravity", binding: PlanWindowRef(limit: "gemini-models", window: "seven_day"))]).first)
        let rows = PlanFoot.windows(a)
        #expect(rows.count == 1 && rows[0].limit == "gemini-models", "the binding group's week, no empty 5-hour row")
        #expect(PlanFoot.otherLimit(rows[0], of: a) == nil, "the block's own group is not named")
        #expect(PlanFoot.denseWindow(a, now: now)?.utilization == 0.87)
    }

    @Test func denseWindowNeedsAShareOrTheLimit() throws {
        // Claude below its warning level names no share: no binding window.
        let quiet = try #require(accounts([window("claude", "five_hour", used: nil), window("claude", "seven_day", used: nil, left: 86400)]).first)
        #expect(PlanFoot.denseWindow(quiet, now: now) == nil)
        // At its limit without a share: the window, reached.
        let limit = window("claude", "five_hour", used: nil, status: "rejected")
        let reached = try #require(accounts([limit], [PlanAccountSummary(harness: "claude", binding: limit.ref)]).first)
        #expect(PlanFoot.denseWindow(reached, now: now)?.reached(at: now) == true)
        // A reading from before its reset no longer binds.
        let old = window("codex", "five_hour", used: 0.9, left: -60)
        let outdated = try #require(accounts([old], [PlanAccountSummary(harness: "codex", binding: old.ref)]).first)
        #expect(PlanFoot.denseWindow(outdated, now: now) == nil)
    }

    @Test func layoutAndMeterWidth() {
        #expect(PlanFoot.layout(accounts: 1) == .full)
        #expect(PlanFoot.layout(accounts: 2) == .full)
        #expect(PlanFoot.layout(accounts: 3) == .dense)
        #expect(PlanFoot.layout(accounts: 4) == .dense)
        #expect(PlanFoot.showsMeter(width: 272))
        #expect(PlanFoot.showsMeter(width: 240))
        #expect(!PlanFoot.showsMeter(width: 239.5))
        #expect(!PlanFoot.showsMeter(width: 220))
        #expect(PlanFoot.showsMeter(width: 0), "not measured yet")
    }

    @Test func agesAndTheirRange() throws {
        let a = accounts([window("claude", "five_hour", used: 0.6, age: 8 * 60), window("codex", "five_hour", used: 0.3, age: 60),
                          window("codex", "seven_day", used: 0.1, left: 86400, age: 5 * 60)])
        let ages = try #require(PlanFoot.ages(a, now: now))
        #expect(ages.low == 60 && ages.high == 8 * 60, "each account's newest reading")
        #expect(PlanFoot.ages([], now: now) == nil)

        #expect(PlanFoot.range("1m", "8m") == "1–8m")
        #expect(PlanFoot.range("1\u{202F}Min.", "8\u{202F}Min.") == "1–8\u{202F}Min.")
        #expect(PlanFoot.range("40s", "8m") == "40s–8m")
        #expect(PlanFoot.range("3m", "3m") == "3m")
    }
}
