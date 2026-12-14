import Foundation
import SulkyKit
import Testing

/// The plan limits by account (`account.usage`): order, limits, the binding
/// window, the tile's account, the foot's layout, and an older daemon.
struct PlanAccountsTests {
    let now = Date(timeIntervalSince1970: 1_800_000_000)

    /// A window reported a minute ago that resets `left` seconds from now.
    func window(_ harness: String, _ window: String, limit: String = "", name: String = "", secs: Int = 0,
                used: Double?, left: TimeInterval = 3600, status: String = "allowed") -> PlanWindow {
        PlanWindow(harness: harness, limit: limit, limitName: name, window: window, windowSecs: secs, status: status, utilization: used,
                   resetsAt: Int(now.timeIntervalSince1970 + left), updatedAt: Int((now.timeIntervalSince1970 - 60) * 1000))
    }

    /// Antigravity's two model groups, each with a week only (no main limit).
    func antigravity(gemini: Double = 0.87, left: TimeInterval = 86400) -> [PlanWindow] {
        [window("antigravity", "seven_day", limit: "gemini-models", name: "Gemini Models", secs: 604_800, used: gemini, left: left),
         window("antigravity", "seven_day", limit: "claude-models", name: "Claude Models", secs: 604_800, used: 0.2, left: left)]
    }

    @Test func antigravityWeekOnlyTwoGroups() throws {
        let bind = PlanWindowRef(limit: "gemini-models", window: "seven_day")
        let p = PlanAccounts(AccountUsageResult(windows: antigravity(), accounts: [PlanAccountSummary(harness: "antigravity", binding: bind)]), now: now)
        let a = try #require(p.accounts.first)
        #expect(a.groups.map(\.name) == ["Claude Models", "Gemini Models"], "no main limit: by name")
        #expect(a.groups.map { $0.windows.map(\.window) } == [["seven_day"], ["seven_day"]])
        #expect(a.main?.limit == "gemini-models", "without a main limit the binding window's group")
        #expect(a.bindingWindow?.utilization == 0.87)
        #expect(a.windows.allSatisfy { $0.length == 7 * 86400 })
        #expect(p.layout == .full)
        // An older daemon: the binding window worked out here, the same.
        let old = PlanAccounts(AccountUsageResult(windows: antigravity()), now: now)
        #expect(old.accounts.first?.binding == bind)
    }

    /// Limits keep the order the harness reported them in (`limitPos`), the
    /// main one first; equal positions fall back to the name.
    @Test func limitsKeepReportedOrder() {
        func w(_ limit: String, _ name: String, _ pos: Int) -> PlanWindow {
            var x = window("codex", "seven_day", limit: limit, name: name, secs: 604_800, used: 0.1)
            x.limitPos = pos
            return x
        }
        let ws = [w("zeta", "Zeta", 0), w("", "", 1), w("alpha", "Alpha", 2), w("mid", "Mid", 3)]
        #expect(PlanAccounts.groups(ws).map(\.limit) == ["", "zeta", "alpha", "mid"])
        let same = [w("zeta", "Zeta", 0), w("alpha", "Alpha", 0)]
        #expect(PlanAccounts.groups(same).map(\.limit) == ["alpha", "zeta"], "equal positions: by name")
    }

    /// Claude's main limit first (5-hour window, then the week), its week
    /// for Opus after it; lengths from the names when the daemon sent none.
    @Test func claudeLimits() throws {
        let p = PlanAccounts(AccountUsageResult(windows: [
            window("claude", "seven_day_opus", limit: "opus", name: "Opus", used: 0.81, left: 3 * 86400),
            window("claude", "seven_day", used: 0.3, left: 3 * 86400),
            window("claude", "five_hour", used: 0.5),
        ]), now: now)
        let a = try #require(p.accounts.first)
        #expect(a.groups.map(\.limit) == ["", "opus"])
        #expect(a.windows.map(\.window) == ["five_hour", "seven_day", "seven_day_opus"])
        let lengths: [TimeInterval?] = [5 * 3600, 7 * 86400, 7 * 86400]
        #expect(a.windows.map(\.length) == lengths)
        #expect(a.main?.limit == "")
        #expect(a.binding == PlanWindowRef(limit: "opus", window: "seven_day_opus"), "the highest share")
        #expect(window("x", "one_day", used: nil).length == 86400 && window("x", "monthly", used: nil).length == nil)
    }

    /// Variant B: from three accounts on the foot is dense. A quiet Claude
    /// (no share) still counts; the daemon's order holds.
    @Test func denseFromThree() {
        let usage = AccountUsageResult(
            windows: [window("claude", "five_hour", used: nil), window("codex", "five_hour", secs: 18000, used: 0.34)] + antigravity(),
            accounts: [PlanAccountSummary(harness: "claude"),
                       PlanAccountSummary(harness: "codex", binding: PlanWindowRef(window: "five_hour")),
                       PlanAccountSummary(harness: "antigravity", binding: PlanWindowRef(limit: "gemini-models", window: "seven_day"))],
            silent: ["opencode"])
        let p = PlanAccounts(usage, now: now)
        #expect(p.accounts.map(\.harness) == ["claude", "codex", "antigravity"])
        #expect(p.layout == .dense)
        #expect(p.silent == ["opencode"])
        #expect(p.accounts[0].binding == nil && p.accounts[0].bindingWindow == nil)
        let two = PlanAccounts(AccountUsageResult(windows: [window("claude", "five_hour", used: nil), window("codex", "five_hour", used: 0.34)]), now: now)
        #expect(two.layout == .full)
    }

    /// An older daemon: claude, codex, antigravity, then the rest by name.
    @Test func orderFallback() {
        let p = PlanAccounts(AccountUsageResult(windows: [
            window("zed", "five_hour", used: 0.1), window("antigravity", "seven_day", limit: "g", used: 0.2),
            window("codex", "five_hour", used: 0.3), window("acme", "five_hour", used: 0.1), window("claude", "five_hour", used: nil),
        ]), now: now)
        #expect(p.accounts.map(\.harness) == ["claude", "codex", "antigravity", "acme", "zed"])
        #expect(p.accounts[0].binding == nil, "no share: nothing binds")
        #expect(p.accounts[1].binding == PlanWindowRef(window: "five_hour"))
        // The daemon's order wins over the fixed one.
        let daemon = PlanAccounts(AccountUsageResult(windows: [window("claude", "five_hour", used: 0.1), window("codex", "five_hour", used: 0.2)],
                                                     accounts: [PlanAccountSummary(harness: "codex"), PlanAccountSummary(harness: "claude")]), now: now)
        #expect(daemon.accounts.map(\.harness) == ["codex", "claude"])
    }

    /// Only a week binds: Antigravity at 87 % of its week (runs out before
    /// the reset) beats a quiet Claude and Codex at 34 % of five hours.
    @Test func tightestWhenOnlyAWeekBinds() {
        let usage = AccountUsageResult(
            windows: [window("claude", "five_hour", used: nil), window("codex", "five_hour", secs: 18000, used: 0.34)] + antigravity(),
            accounts: [PlanAccountSummary(harness: "claude"),
                       PlanAccountSummary(harness: "codex", binding: PlanWindowRef(window: "five_hour")),
                       PlanAccountSummary(harness: "antigravity", binding: PlanWindowRef(limit: "gemini-models", window: "seven_day"))])
        let p = PlanAccounts(usage, now: now)
        #expect(p.tightest?.harness == "antigravity")
        #expect(p.tightest?.bindingWindow?.limitName == "Gemini Models")
        // Nothing runs out: the highest binding share.
        let calm = PlanAccounts(AccountUsageResult(windows: [window("claude", "five_hour", used: nil), window("codex", "five_hour", secs: 18000, used: 0.34)]
            + antigravity(gemini: 0.3)), now: now)
        #expect(calm.accounts.allSatisfy { $0.bindingWindow?.runsOut(at: now) == nil })
        #expect(calm.tightest?.harness == "codex")
        // No share anywhere: the first.
        #expect(PlanAccounts(AccountUsageResult(windows: [window("codex", "five_hour", used: nil), window("claude", "five_hour", used: nil)]), now: now)
            .tightest?.harness == "claude")
        #expect(PlanAccounts(AccountUsageResult(), now: now).tightest == nil)
    }

    /// A limit reached wins over a window that runs out, and over a higher
    /// share.
    @Test func aReachedLimitWins() {
        let p = PlanAccounts(AccountUsageResult(windows: [window("claude", "five_hour", used: 0.9),
                                                          window("codex", "seven_day", used: 1, left: 86400, status: "rejected")]
            + antigravity()), now: now)
        #expect(p.accounts.map(\.harness) == ["claude", "codex", "antigravity"])
        #expect(p.tightest?.harness == "codex")
        #expect(p.accounts[1].binding == PlanWindowRef(window: "seven_day"))
        // A reading from before the reset counts for nothing.
        let past = PlanAccounts(AccountUsageResult(windows: [window("codex", "five_hour", used: 1, left: -60, status: "rejected"),
                                                             window("claude", "five_hour", used: 0.2)]), now: now)
        #expect(past.accounts.first { $0.harness == "codex" }?.binding == nil)
        #expect(past.tightest?.harness == "claude")
    }

    /// A straight line from the period's start through the reading.
    @Test func runsOut() throws {
        // Three of five hours passed at the reading, 80 % used: out after
        // 3.75 hours, 45 minutes after the reading.
        let ahead = window("codex", "five_hour", used: 0.8, left: 2 * 3600 - 60)
        let at = try #require(ahead.runsOut(at: now))
        #expect(abs(at.timeIntervalSince(ahead.reportedAt) - 45 * 60) < 1)
        #expect(window("codex", "five_hour", used: 0.4, left: 2 * 3600).runsOut(at: now) == nil, "in reserve")
        #expect(window("codex", "five_hour", used: 0.05, left: 5 * 3600 - 120).runsOut(at: now) == nil, "too early to tell")
        #expect(window("codex", "monthly", used: 0.9).runsOut(at: now) == nil, "unknown length")
    }

    /// A daemon without `accounts` is told apart from one that has no
    /// accounts to list.
    @Test func olderDaemon() throws {
        let old = try JSONDecoder().decode(PlanUsageReply.self, from: Data(#"{"windows":[{"harness":"claude","window":"five_hour"}]}"#.utf8))
        #expect(old.olderDaemon && old.usage.windows.count == 1)
        let new = try JSONDecoder().decode(PlanUsageReply.self, from: Data(#"{"windows":[],"accounts":[],"silent":["opencode"]}"#.utf8))
        #expect(!new.olderDaemon && new.usage.silent == ["opencode"])
    }
}
