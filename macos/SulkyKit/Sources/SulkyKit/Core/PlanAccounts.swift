import Foundation

/// The subscriptions' plan limits as `account.usage` gives them, arranged
/// for the sidebar's foot, the menu bar and the Usage window: the
/// accounts in the daemon's order, each with its windows grouped by
/// limit, the window that binds, the account the menu bar tile follows,
/// the harnesses that cannot say, and how dense the foot draws them. An
/// older daemon sends no `accounts`: then the order and the binding
/// window are worked out here. Pure: the caller gives `now`.
public struct PlanAccounts: Sendable, Equatable {
    /// One limit of an account (Claude's main one and its weeks per model,
    /// Codex' model limits, Antigravity's model groups) with its windows,
    /// the shortest first.
    public struct Group: Sendable, Equatable, Identifiable {
        /// The limit's id; "" is the account's main limit.
        public let limit: String
        /// For people (“Gemini Models”, “Opus”); the id when the harness
        /// named none, "" for the main limit.
        public let name: String
        public let windows: [PlanWindow]
        public var id: String { limit }
    }

    /// One harness's subscription.
    public struct Account: Sendable, Equatable, Identifiable {
        public let harness: String
        /// The main limit first, then the others by name.
        public let groups: [Group]
        /// The window that stops work first: the daemon's, else worked out
        /// here (`PlanAccounts.binding`); nil while every window is far
        /// from its limit.
        public let binding: PlanWindowRef?

        public var id: String { harness }
        /// Every window, in the groups' order.
        public var windows: [PlanWindow] { groups.flatMap(\.windows) }
        /// The group the foot shows a row per window of: the main limit;
        /// for an account without one (Antigravity) the binding window's,
        /// else the first.
        public var main: Group? {
            groups.first { $0.limit.isEmpty }
                ?? binding.flatMap { b in groups.first { $0.limit == b.limit } }
                ?? groups.first
        }
        public var bindingWindow: PlanWindow? { binding.flatMap(window) }
        public func window(_ ref: PlanWindowRef) -> PlanWindow? {
            windows.first { $0.limit == ref.limit && $0.window == ref.window }
        }
    }

    /// How the sidebar's foot draws the accounts: a full block each, or
    /// from three accounts on a line each with the binding window.
    public enum Layout: Sendable, Equatable { case full, dense }
    /// From this many accounts on the foot is dense.
    public static let denseFrom = 3

    public let accounts: [Account]
    /// Harnesses that ran lately and cannot report plan windows (OpenCode),
    /// by name.
    public let silent: [String]
    public let now: Date

    public init(_ usage: AccountUsageResult, now: Date) {
        self.now = now
        silent = usage.silent
        var byHarness: [String: [PlanWindow]] = [:]
        for w in usage.windows { byHarness[w.harness, default: []].append(w) }
        let summaries = usage.accounts.isEmpty
            ? Self.order(Array(byHarness.keys)).map { PlanAccountSummary(harness: $0, binding: Self.binding(byHarness[$0] ?? [], now: now)) }
            : usage.accounts
        accounts = summaries.compactMap { s in
            guard let ws = byHarness[s.harness], !ws.isEmpty else { return nil }
            return Account(harness: s.harness, groups: Self.groups(ws), binding: s.binding)
        }
    }

    public var layout: Layout { accounts.count >= Self.denseFrom ? .dense : .full }

    /// The account the menu bar tile follows.
    public var tightest: Account? { Self.tightest(accounts, now: now) }

    // MARK: Rules

    /// The built-in subscriptions first, in this order, the rest by name
    /// (the daemon's `accountOrder`).
    public static let builtinOrder = ["claude", "codex", "antigravity"]

    /// Harness names in the order accounts are shown.
    public static func order(_ harnesses: [String]) -> [String] {
        harnesses.sorted { a, b in
            let ra = builtinOrder.firstIndex(of: a) ?? builtinOrder.count
            let rb = builtinOrder.firstIndex(of: b) ?? builtinOrder.count
            return ra != rb ? ra < rb : a < b
        }
    }

    /// One account's windows by limit: the main limit first, then in the order the harness reported
    /// them (`limitPos`; by name where positions are equal, as from an older daemon);
    /// in a limit the shortest window first, one of unknown length last.
    public static func groups(_ windows: [PlanWindow]) -> [Group] {
        var order: [String] = []
        var byLimit: [String: [PlanWindow]] = [:]
        for w in windows {
            if byLimit[w.limit] == nil { order.append(w.limit) }
            byLimit[w.limit, default: []].append(w)
        }
        var position: [String: Int] = [:]
        for w in windows { position[w.limit] = min(position[w.limit] ?? .max, w.limitPos) }
        let groups = order.map { l in
            let ws = byLimit[l] ?? []
            return Group(limit: l, name: l.isEmpty ? "" : (ws.first { !$0.limitName.isEmpty }?.limitName ?? l),
                         windows: ws.sorted { a, b in
                             let la = a.length ?? .infinity, lb = b.length ?? .infinity
                             return la != lb ? la < lb : a.window < b.window
                         })
        }
        return groups.sorted { a, b in
            if a.limit.isEmpty != b.limit.isEmpty { return a.limit.isEmpty }
            let pa = position[a.limit] ?? 0, pb = position[b.limit] ?? 0
            if pa != pb { return pa < pb }
            return a.name != b.name ? a.name < b.name : a.limit < b.limit
        }
    }

    /// The binding window of one account for an older daemon (the daemon's
    /// `store.Binding` without the pace): a window at its limit, the one
    /// that resets first; else the highest share used, ties to the shorter
    /// window. A window whose period has reset, or without a share, never
    /// binds.
    public static func binding(_ windows: [PlanWindow], now: Date) -> PlanWindowRef? {
        let live = windows.filter { !$0.outdated(at: now) }
        func shorter(_ a: PlanWindow, _ b: PlanWindow) -> Bool { (a.length ?? .infinity) < (b.length ?? .infinity) }
        let reached = live.filter { $0.reached(at: now) }
        if let r = reached.min(by: { a, b in
            let ra = a.resetsAt > 0 ? a.resetsAt : Int.max, rb = b.resetsAt > 0 ? b.resetsAt : Int.max
            return ra != rb ? ra < rb : shorter(a, b)
        }) { return r.ref }
        let shared = live.filter { $0.utilization != nil }
        return shared.min { a, b in
            let ua = a.utilization ?? 0, ub = b.utilization ?? 0
            return ua != ub ? ua > ub : shorter(a, b)
        }?.ref
    }

    /// The account the menu bar tile follows: the first whose
    /// binding window is at its limit; else the one whose binding window
    /// runs out first at its pace (before its reset); else the highest
    /// share of a binding window; else the first. Ties go to the order.
    public static func tightest(_ accounts: [Account], now: Date) -> Account? {
        if let reached = accounts.first(where: { $0.bindingWindow?.reached(at: now) == true }) { return reached }
        var best: (Account, Date)?
        for a in accounts {
            if let at = a.bindingWindow?.runsOut(at: now), best.map({ at < $0.1 }) ?? true { best = (a, at) }
        }
        if let best { return best.0 }
        var top: (Account, Double)?
        for a in accounts {
            guard let w = a.bindingWindow, !w.outdated(at: now), let used = w.utilization else { continue }
            if top.map({ used > $0.1 }) ?? true { top = (a, used) }
        }
        return top?.0 ?? accounts.first
    }

    /// The pace shows, and a window can run out by it, only after this share
    /// of the window has passed.
    public static let paceAfter = 0.03
}

/// `account.usage`'s answer and whether it came from a daemon older than
/// `accounts` (then `silent` is missing too, and the app guesses the
/// silent harnesses itself). The generated result type reads a missing
/// `accounts` as empty, which a daemon without plan windows also sends.
public struct PlanUsageReply: Decodable, Sendable, Equatable {
    public let usage: AccountUsageResult
    public let olderDaemon: Bool

    /// `account.usage`, read as a `PlanUsageReply`.
    public static let method = SulkyMethod<Empty, PlanUsageReply>(SulkyMethods.accountUsage.name)

    public init(usage: AccountUsageResult, olderDaemon: Bool = false) {
        self.usage = usage
        self.olderDaemon = olderDaemon
    }

    private enum Keys: String, CodingKey { case accounts }

    public init(from decoder: Decoder) throws {
        usage = try AccountUsageResult(from: decoder)
        olderDaemon = try !decoder.container(keyedBy: Keys.self).contains(.accounts)
    }
}

extension PlanWindow {
    /// The window as `account.usage`'s binding names it.
    public var ref: PlanWindowRef { PlanWindowRef(limit: limit, window: window) }

    /// The window's length: as reported, else for the windows sulky knows
    /// by name (an older daemon); nil for the rest.
    public var length: TimeInterval? {
        if windowSecs > 0 { return TimeInterval(windowSecs) }
        switch window {
        case "five_hour": return 5 * 3600
        case "one_day": return 86400
        case "seven_day": return 7 * 86400
        case _ where window.hasPrefix("seven_day_"): return 7 * 86400
        default: return nil
        }
    }

    public var reset: Date? { resetsAt > 0 ? Date(timeIntervalSince1970: TimeInterval(resetsAt)) : nil }
    public var reportedAt: Date { Date(timeIntervalSince1970: TimeInterval(updatedAt) / 1000) }

    /// The reading is from a period that has reset since.
    public func outdated(at now: Date) -> Bool { reset.map { now >= $0 } ?? false }

    /// At its limit: rejected, or used up, in the current period.
    public func reached(at now: Date) -> Bool {
        !outdated(at: now) && (status == "rejected" || (utilization ?? 0) >= 1)
    }

    /// When the window runs out at its pace, if before its reset: a straight
    /// line from the period's start at 0 through the last reading. Nil
    /// without a share, a reset or a known length, at the limit, or before
    /// `PlanAccounts.paceAfter` of the window had passed at the reading.
    public func runsOut(at now: Date) -> Date? {
        guard !outdated(at: now), !reached(at: now), let used = utilization, used > 0,
              let reset, let length, length > 0 else { return nil }
        let start = reset.addingTimeInterval(-length)
        let passed = reportedAt.timeIntervalSince(start)
        guard passed >= length * PlanAccounts.paceAfter else { return nil }
        let at = start.addingTimeInterval(passed / used)
        return at < reset ? at : nil
    }
}
