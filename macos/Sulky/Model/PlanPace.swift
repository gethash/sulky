import Foundation
import SulkyKit

/// One plan window as the menu, the menu bar tile and the Usage window show
/// it (UsagePace): the share as the harness reported
/// it, the reset, the pace against even use and the reading's age. Pure, so
/// the tests and the gallery give it a fixed `now`.
struct PlanPace {
    let window: PlanWindow
    let now: Date

    init(_ window: PlanWindow, now: Date = AppClock.now) {
        self.window = window
        self.now = now
    }

    /// The pace shows only after this share of the window has passed.
    static let paceAfter = PlanAccounts.paceAfter
    /// A reading older than this dims the menu bar tile.
    static let staleAfter: TimeInterval = 10 * 60

    /// The window's length (`window_secs`, else from its name); nil for
    /// one sulky does not know.
    var length: TimeInterval? { window.length }

    /// “5-hour window”, “Week”, “Day”; a window of a limit of its own with
    /// the limit's name: “Week · Opus”, “Week · Gemini Models”.
    var name: String {
        let limit = window.limitName.isEmpty ? window.limit : window.limitName
        switch window.window {
        // An older daemon sends Claude's weeks per model without a limit.
        case "seven_day_opus" where limit.isEmpty: return String(localized: "Week · Opus", comment: "Plan window")
        case "seven_day_sonnet" where limit.isEmpty: return String(localized: "Week · Sonnet", comment: "Plan window")
        default: break
        }
        switch (Int(length ?? 0), limit.isEmpty) {
        case (5 * 3600, true): return String(localized: "5-hour window", comment: "Plan window")
        case (5 * 3600, false):
            return String(localized: "5-hour window · \(limit)", comment: "Plan window of a limit of its own: the limit's name (a model or a group of models)")
        case (7 * 86400, true): return String(localized: "Week", comment: "Plan window")
        case (7 * 86400, false):
            return String(localized: "Week · \(limit)", comment: "Plan window of a limit of its own: the limit's name (Opus, Gemini Models)")
        case (86400, true): return String(localized: "Day", comment: "Plan window")
        case (86400, false):
            return String(localized: "Day · \(limit)", comment: "Plan window of a limit of its own: the limit's name (Gemini Models)")
        case (_, true): return window.window
        case (_, false): return window.window + " · " + limit
        }
    }

    /// The order windows are listed in: five hours, then a longer window
    /// of the main limit (the week), then the windows of the other limits.
    var rank: Int {
        if !window.limit.isEmpty || window.window.hasPrefix("seven_day_") { return 2 }
        return (length ?? .infinity) <= 5 * 3600 ? 0 : 1
    }

    /// Unique across accounts and limits: two harnesses both have a
    /// `five_hour`, Antigravity a `seven_day` per model group.
    var key: String { window.harness + "|" + window.limit + "|" + window.window }

    /// The window in `PlanAlert`'s keys: for the main limit as before
    /// limits, so keys an older app stored still hold.
    var alertWindow: String { window.limit.isEmpty ? window.window : window.limit + "/" + window.window }

    var reset: Date? { window.reset }
    var start: Date? { reset.flatMap { r in length.map { r.addingTimeInterval(-$0) } } }
    var reportedAt: Date { window.reportedAt }

    /// The reading is from a period that has reset since.
    var outdated: Bool { window.outdated(at: now) }
    /// No report for ten minutes: the tile dims.
    var stale: Bool { now.timeIntervalSince(reportedAt) > Self.staleAfter }

    /// The share used, as reported; nil when the harness named none (Claude
    /// does only near a limit) or the period has reset since.
    var used: Double? { outdated ? nil : window.utilization }

    /// The share of the window that has passed by `date`.
    func elapsed(at date: Date) -> Double? {
        guard let start, let length, length > 0 else { return nil }
        return min(1, max(0, date.timeIntervalSince(start) / length))
    }

    /// Where even use would be now: the pace tick.
    var even: Double? { outdated ? nil : elapsed(at: now) }

    var limitReached: Bool { window.reached(at: now) }

    /// How the use compares with even use at the time of the reading.
    enum Pace: Equatable {
        /// Too early to tell: the pace shows after `in` seconds more.
        case early(in: TimeInterval, after: TimeInterval)
        /// Ahead of even use by `by`; at this pace it runs out at `runsOut`.
        case ahead(by: Double, runsOut: Date, early: TimeInterval)
        /// Behind even use by `by`: it lasts until the reset.
        case reserve(by: Double)
    }

    var pace: Pace? {
        guard let used, let start, let reset, let length, !limitReached else { return nil }
        let threshold = length * Self.paceAfter
        let passed = now.timeIntervalSince(start)
        if passed < threshold { return .early(in: threshold - passed, after: threshold) }
        guard let atReading = elapsed(at: reportedAt), atReading > 0 else { return nil }
        let delta = used - atReading
        guard delta > 0, used > 0 else { return .reserve(by: -delta) }
        // A straight line through the start and the reading.
        let runsOut = start.addingTimeInterval(reportedAt.timeIntervalSince(start) / used)
        guard runsOut < reset else { return .reserve(by: 0) }
        return .ahead(by: delta, runsOut: runsOut, early: reset.timeIntervalSince(runsOut))
    }

    // MARK: Words

    /// “15:40” today, “Mon 09:00” on another day.
    func time(_ date: Date) -> String {
        Calendar.current.isDate(date, inSameDayAs: now)
            ? date.formatted(date: .omitted, time: .shortened)
            : date.formatted(.dateTime.weekday(.abbreviated).hour().minute())
    }

    /// “71%” in English, “71 %” in German (6-localization.md): the
    /// percent format of the language the app speaks, not of the region,
    /// so an English app on a German Mac does not put a space before %.
    /// Every share in the app goes through here; tests build their
    /// expected strings with it.
    static func percent(_ share: Double) -> String {
        share.formatted(.percent.precision(.fractionLength(0)).locale(appLocale))
    }

    /// The app's language as a locale (“en”, “de”).
    static let appLocale = Locale(identifier: Bundle.main.preferredLocalizations.first ?? "en")

    /// The value of the window's row: “62 % · resets 15:40”, “not near the
    /// limit · resets 15:40”, “no reading since the reset”.
    var value: String {
        guard let reset else { return used.map(Self.percent) ?? "–" }
        if outdated { return String(localized: "no reading since the reset", comment: "Plan window: the last report is from before the reset") }
        let at = time(reset)
        if let used { return String(localized: "\(Self.percent(used)) · resets \(at)", comment: "Plan window: share used and reset time") }
        switch window.status {
        case "rejected": return String(localized: "limit reached · resets \(at)", comment: "Plan window without a share")
        case "allowed_warning": return String(localized: "near the limit · resets \(at)", comment: "Plan window without a share")
        default: return String(localized: "not near the limit · resets \(at)", comment: "Plan window: Claude names no share below the warning level")
        }
    }

    /// The line under the meter in the menu: “8 % ahead of even use · at
    /// this pace it runs out at 15:10, 30 min early”.
    var paceLine: String? {
        if limitReached { return String(localized: "limit reached – agents wait for the reset", comment: "Plan window: pace line") }
        switch pace {
        case .early(_, let after)?:
            return String(localized: "pace shows after \(compactDuration(Int(after))), \(Self.percent(Self.paceAfter)) of the window",
                          comment: "Plan window: pace line before 3 % of the window passed (9 min of five hours)")
        case .ahead(let by, let runsOut, let early)?:
            return String(localized: "\(Self.percent(by)) ahead of even use · at this pace it runs out at \(time(runsOut)), \(compactDuration(Int(early))) early",
                          comment: "Plan window: pace line")
        case .reserve(let by)?:
            return String(localized: "\(Self.percent(by)) in reserve · lasts until the reset", comment: "Plan window: pace line")
        case nil:
            return nil
        }
    }

    /// The sentence under a pace chart in the Usage window.
    var sentence: String {
        if outdated { return String(localized: "No reading since the reset.", comment: "Usage window: pace chart") }
        if limitReached, let reset { return String(localized: "Limit reached. Agents wait for the reset at \(time(reset)).", comment: "Usage window: pace chart") }
        guard used != nil else {
            // Only Claude Code leaves the share out below its warning level.
            guard window.harness == "claude" else {
                return String(localized: "No share reported.", comment: "Usage window: pace chart of a window whose harness named no share")
            }
            return String(localized: "Not near the limit – \(harnessName(window.harness)) names the share only near it.", comment: "Usage window: pace chart without a share")
        }
        switch pace {
        case .early(let wait, _)?:
            return String(localized: "The pace shows in \(compactDuration(Int(wait))).", comment: "Usage window: pace chart")
        case .ahead(let by, let runsOut, _)? where length == 7 * 86400:
            return String(localized: "\(Self.percent(by)) ahead of even use. At this pace the week runs out \(time(runsOut)).",
                          comment: "Usage window: pace chart of a week; the time it runs out, “Thu 05:00” on another day")
        case .ahead(let by, let runsOut, _)?:
            return String(localized: "\(Self.percent(by)) ahead of even use. At this pace the window runs out around \(time(runsOut)).", comment: "Usage window: pace chart")
        case .reserve(let by)?:
            return String(localized: "\(Self.percent(by)) in reserve. Lasts until the reset.", comment: "Usage window: pace chart")
        case nil:
            return ""
        }
    }

    /// “reported 12m ago”.
    var reported: String {
        String(localized: "reported \(compactDuration(Int(now.timeIntervalSince(reportedAt)))) ago", comment: "Plan windows: the age of the last report")
    }

    /// “12m ago”: the reading's age beside the source at the sidebar's foot.
    var age: String {
        String(localized: "\(compactDuration(Int(now.timeIntervalSince(reportedAt)))) ago", comment: "Sidebar foot: the age of the plan windows' last report")
    }

    /// The time the sidebar's foot names beside the share (SidebarFoot):
    /// “~16:20” when the projection runs out before the reset, else the
    /// reset's time; nil without a reset or after it.
    var due: String? {
        guard let reset, !outdated else { return nil }
        if case .ahead(_, let runsOut, _)? = pace { return "~" + time(runsOut) }
        return time(reset)
    }

    /// The day a window resets, short (“Mon”): the week's row at the
    /// sidebar's foot. A reset later today gives its time instead, since
    /// the weekday would be today's.
    var resetDay: String? {
        guard let reset, !outdated else { return nil }
        return Calendar.current.isDate(reset, inSameDayAs: now) ? time(reset) : reset.formatted(.dateTime.weekday(.abbreviated))
    }
}

/// The plan windows of one harness's subscription as `PlanAccounts` (Core)
/// arranges them: by limit, the main one first, each limit's shortest
/// window first; with the window that binds.
struct PlanAccount: Identifiable {
    /// The account's limits and binding window.
    let plan: PlanAccounts.Account
    /// Every window, in the limits' order.
    let windows: [PlanPace]
    let now: Date

    init(_ plan: PlanAccounts.Account, now: Date) {
        self.plan = plan
        self.now = now
        windows = plan.windows.map { PlanPace($0, now: now) }
    }

    var harness: String { plan.harness }
    var id: String { harness }
    var name: String { harnessName(harness) }
    /// The newest report among the windows.
    var newest: PlanPace? { windows.max { $0.reportedAt < $1.reportedAt } }
    /// The windows of one limit.
    func windows(of group: PlanAccounts.Group) -> [PlanPace] { windows.filter { $0.window.limit == group.limit } }
    /// The windows of the main limit (`PlanAccounts.Account.main`).
    var main: [PlanPace] { plan.main.map(windows(of:)) ?? [] }
    /// The window that stops work first; nil while all are far from their
    /// limits.
    var binding: PlanPace? { plan.binding.flatMap { b in windows.first { $0.window.ref == b } } }
    /// The main limit's 5-hour window and week (an older daemon lists
    /// Claude's weeks per model in the main limit: not those).
    var fiveHour: PlanPace? { main.first { $0.length == 5 * 3600 } }
    var week: PlanPace? { main.first { $0.length == 7 * 86400 && !$0.window.window.hasPrefix("seven_day_") } }
    /// A window whose limit is reached: the binding one, else the first.
    var limit: PlanPace? { binding.flatMap { $0.limitReached ? $0 : nil } ?? windows.first { $0.limitReached } }
    /// No window names a share: one line says why.
    var quiet: Bool { windows.allSatisfy { $0.used == nil && !$0.outdated && !$0.limitReached } }

    /// One account per harness in the daemon's order (Claude Code, Codex,
    /// Antigravity, then by name; worked out here for an older daemon).
    static func group(_ usage: AccountUsageResult, now: Date = AppClock.now) -> [PlanAccount] {
        PlanAccounts(usage, now: now).accounts.map { PlanAccount($0, now: now) }
    }

    /// Windows alone, as from an older daemon (the gallery, tests).
    static func group(_ windows: [PlanWindow], now: Date = AppClock.now) -> [PlanAccount] {
        group(AccountUsageResult(windows: windows), now: now)
    }

    /// The account the menu bar tile follows (`PlanAccounts.tightest`): at
    /// its limit, else the binding window that runs out first, else the
    /// highest binding share; ties to the order.
    static func tightest(_ accounts: [PlanAccount]) -> PlanAccount? {
        guard let now = accounts.first?.now,
              let t = PlanAccounts.tightest(accounts.map(\.plan), now: now) else { return nil }
        return accounts.first { $0.harness == t.harness }
    }
}

/// An account-wide plan alert (Notification README): the limit
/// of a window reached, its reset, the weekly pace. Derived from
/// `account.usage`'s readings, each once per state: `key` names the state
/// (the window's period, and the day for the pace), and a key once sent
/// is not sent again. Pure, so tests give it `now`.
struct PlanAlert: Equatable {
    enum Kind: Equatable { case reached, reset, pace }
    let kind: Kind
    let harness: String
    let key: String
    let title: String
    let body: String
    /// Sessions of the harness that wait for the reset (Resume at Reset):
    /// for a model group beside others only those paused by that group.
    let waiting: [String]
    /// The window's limit, "" the main one: a group's alerts replace only
    /// their own banners.
    var limit = ""

    /// The alerts due now, and the keys to remember (an alert with nothing
    /// to do – a reset no session waits for – is remembered, not posted).
    /// One waiting workspace is named by `name` (its title in the app).
    /// A model group is named when its account has more than one limit
    /// (`PlanAccounts.groupName`): “Weekly limit for Opus reached
    /// – resets Mon 09:00. 2 agents on Opus wait for it.”; the main limit
    /// and an account's only limit keep the words they had.
    static func due(_ windows: [PlanWindow], inbox: [InboxEntry], sent: Set<String>, now: Date = AppClock.now,
                    name: (String) -> String = { shortName($0) }) -> (alerts: [PlanAlert], keys: Set<String>) {
        var alerts: [PlanAlert] = []
        var keys: Set<String> = []
        func waiting(_ harness: String, _ limit: String, _ resetsAt: Int) -> [InboxEntry] {
            PlanAccounts.waiting(inbox, harness: harness, limit: limit, resetsAt: resetsAt, among: windows)
        }
        func title(_ harness: String) -> String { String(localized: "sulky · \(harnessName(harness))", comment: "Notification title: a plan alert of an account") }
        for w in windows {
            let p = PlanPace(w, now: now)
            guard let reset = p.reset else { continue }
            let group = PlanAccounts.groupName(of: w, among: windows)
            let week = p.length == 7 * 86400
            // Reached: once per period.
            let reached = "reached|\(w.harness)|\(p.alertWindow)|\(w.resetsAt)"
            if p.limitReached, !sent.contains(reached) {
                let wait = waiting(w.harness, w.limit, w.resetsAt)
                let at = p.time(reset)
                var body = switch (group, Int(p.length ?? 0)) {
                case (nil, 5 * 3600):
                    String(localized: "5-hour limit reached – resets \(at).", comment: "Notification: the plan's 5-hour window is used up")
                case (nil, 7 * 86400):
                    String(localized: "Weekly limit reached – resets \(at).", comment: "Notification: the plan's week is used up")
                case (nil, 86400):
                    String(localized: "Daily limit reached – resets \(at).", comment: "Notification: the plan's day is used up")
                case (let g?, 5 * 3600):
                    String(localized: "5-hour limit for \(g) reached – resets \(at).", comment: "Notification: a model group's 5-hour window is used up (Opus)")
                case (let g?, 7 * 86400):
                    String(localized: "Weekly limit for \(g) reached – resets \(at).", comment: "Notification: a model group's week is used up (Opus, Gemini Models)")
                case (let g?, 86400):
                    String(localized: "Daily limit for \(g) reached – resets \(at).", comment: "Notification: a model group's day is used up (Gemini Models)")
                default:
                    String(localized: "Limit reached: \(p.name) – resets \(at).",
                           comment: "Notification: a plan window other than the main 5 hours and week is used up; its name (Week · Gemini Models, Day)")
                }
                if wait.count == 1 {
                    body += " " + String(localized: "\(name(wait[0].workspace)) waits for it.", comment: "Notification: after the limit reached; the one waiting workspace's title")
                } else if wait.count > 1, let group {
                    body += " " + String(localized: "\(wait.count) agents on \(group) wait for it.",
                                         comment: "Notification: after a model group's limit reached; how many agents wait, the group (Opus)")
                } else if wait.count > 1 {
                    body += " " + String(localized: "\(wait.count) agents wait for it.", comment: "Notification: after the limit reached")
                }
                alerts.append(PlanAlert(kind: .reached, harness: w.harness, key: reached, title: title(w.harness), body: body,
                                        waiting: wait.map(\.sessionId), limit: w.limit))
                keys.insert(reached)
            }
            // The pace of a week: at most once a day, ahead of even use
            // (after 3 % of the window, `PlanPace.pace`).
            if week, case .ahead(_, let runsOut, _)? = p.pace {
                let day = Calendar.current.dateComponents([.year, .month, .day], from: now)
                let key = "pace|\(w.harness)|\(p.alertWindow)|\(w.resetsAt)|\(day.year ?? 0)-\(day.month ?? 0)-\(day.day ?? 0)"
                if !sent.contains(key) {
                    let body = if let group {
                        String(localized: "At this pace the weekly limit for \(group) runs out \(p.time(runsOut)).",
                               comment: "Notification: a model group's weekly pace, once a day (Gemini Models), then the time")
                    } else {
                        String(localized: "At this pace the weekly limit runs out \(p.time(runsOut)).", comment: "Notification: the week's pace, once a day")
                    }
                    alerts.append(PlanAlert(kind: .pace, harness: w.harness, key: key, title: title(w.harness), body: body, waiting: [], limit: w.limit))
                    keys.insert(key)
                }
            }
        }
        // Reset: a period whose limit was reached has passed.
        for key in sent.sorted() where key.hasPrefix("reached|") {
            let parts = key.split(separator: "|").map(String.init)
            guard parts.count == 4, let at = Int(parts[3]), now.timeIntervalSince1970 >= TimeInterval(at) else { continue }
            let resetKey = "reset|" + parts[1...].joined(separator: "|")
            guard !sent.contains(resetKey) else { continue }
            keys.insert(resetKey)
            // The key names the window as `alertWindow`: “limit/window”
            // for a limit of its own, the window alone for the main one.
            let limit = parts[2].contains("/") ? String(parts[2].prefix { $0 != "/" }) : ""
            let wait = waiting(parts[1], limit, at)
            guard !wait.isEmpty else { continue }
            let body = wait.count == 1 ? String(localized: "Limit reset – \(name(wait[0].workspace)) can continue.", comment: "Notification: the plan's window reset; the one waiting workspace's title")
                                       : String(localized: "Limit reset – \(wait.count) agents can continue.", comment: "Notification: the plan's window reset")
            alerts.append(PlanAlert(kind: .reset, harness: parts[1], key: resetKey, title: title(parts[1]), body: body,
                                    waiting: wait.map(\.sessionId), limit: limit))
        }
        return (alerts, keys)
    }

    /// Keys of periods that ended more than eight days ago: forgotten.
    static func pruned(_ sent: Set<String>, now: Date = AppClock.now) -> Set<String> {
        sent.filter { key in
            let parts = key.split(separator: "|")
            guard parts.count >= 4, let at = Int(parts[3]) else { return false }
            return now.timeIntervalSince1970 - TimeInterval(at) < 8 * 86400
        }
    }
}
