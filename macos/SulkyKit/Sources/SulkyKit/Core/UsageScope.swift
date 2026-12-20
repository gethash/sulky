import Foundation

/// The Usage window's ranges. Every range starts at a local midnight:
/// today, or today and the 6 or 29 days before it.
public enum UsageRange: String, CaseIterable, Hashable, Sendable {
    case today, week, month

    /// The local days the range covers, today included.
    public var dayCount: Int {
        switch self {
        case .today: 1
        case .week: 7
        case .month: 30
        }
    }

    /// The range's start in unix ms: the local midnight `dayCount - 1`
    /// days before today's. Calendar arithmetic, so a day across a DST
    /// change keeps its 23 or 25 hours.
    public func since(now: Date, calendar: Calendar) -> Int {
        let start = UsageScope.midnight(daysBack: dayCount - 1, now: now, calendar: calendar)
        return Int((start.timeIntervalSince1970 * 1000).rounded())
    }
}

/// One account of the Usage window's sidebar: a harness and its billing
/// mode.
public struct UsageAccountKey: Hashable, Sendable {
    public var harness: String
    public var authMode: String

    public init(harness: String, authMode: String) {
        self.harness = harness
        self.authMode = authMode
    }
}

/// What the Usage window shows: every account, or one.
public enum UsageSelection: Hashable, Sendable {
    case all
    case account(UsageAccountKey)

    /// `.all` matches every account.
    public func matches(harness: String, authMode: String) -> Bool {
        switch self {
        case .all: true
        case let .account(k): k.harness == harness && k.authMode == authMode
        }
    }

    /// The selected account, nil for `.all`: what `project.usage`'s
    /// `harness` and `auth_mode` name.
    public var account: UsageAccountKey? {
        if case let .account(k) = self { return k }
        return nil
    }
}

/// Anything the Usage window counts per account.
public protocol UsageAccountScoped {
    var harness: String { get }
    var authMode: String { get }
}

extension UsageRow: UsageAccountScoped {}
extension UsageModel: UsageAccountScoped {}

/// The Usage window's scope: which local days a range covers, the
/// sidebar's selection and the rows it lets through. Pure: the caller
/// gives `now` and the calendar.
public enum UsageScope {
    /// Local midnight `daysBack` days before today's.
    static func midnight(daysBack: Int, now: Date, calendar: Calendar) -> Date {
        let today = calendar.startOfDay(for: now)
        guard daysBack > 0, let d = calendar.date(byAdding: .day, value: -daysBack, to: today) else { return today }
        // A zone whose midnight is skipped on that day (a DST change at
        // 00:00) gives a time after it: the day's first moment.
        return calendar.startOfDay(for: d)
    }

    /// The day keys as the daemon names them: "yyyy-MM-dd", Gregorian, in
    /// the calendar's zone.
    static func dayFormatter(_ calendar: Calendar) -> DateFormatter {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        var gregorian = Calendar(identifier: .gregorian)
        gregorian.timeZone = calendar.timeZone
        f.calendar = gregorian
        f.timeZone = calendar.timeZone
        f.dateFormat = "yyyy-MM-dd"
        return f
    }

    /// The last `count` local days up to today, oldest first: the day
    /// grid's keys.
    public static func days(now: Date, calendar: Calendar, count: Int = 30) -> [String] {
        guard count > 0 else { return [] }
        let f = dayFormatter(calendar)
        // Noon of each day: never a skipped or doubled hour.
        let today = calendar.startOfDay(for: now)
        return (0..<count).reversed().compactMap { back in
            calendar.date(byAdding: .day, value: -back, to: today)
                .flatMap { calendar.date(byAdding: .hour, value: 12, to: calendar.startOfDay(for: $0)) }
                .map(f.string(from:))
        }
    }

    /// The day keys the range covers.
    public static func days(in range: UsageRange, now: Date, calendar: Calendar) -> Set<String> {
        Set(days(now: now, calendar: calendar, count: range.dayCount))
    }

    /// Whether the day grid marks `day` for the range.
    public static func inRange(_ day: String, range: UsageRange, now: Date, calendar: Calendar) -> Bool {
        days(in: range, now: now, calendar: calendar).contains(day)
    }

    /// The sidebar's accounts without repeats, in the fixed order of
    /// `UsageAccounts.sorted`.
    public static func accounts(_ keys: [UsageAccountKey]) -> [UsageAccountKey] {
        let unique = Array(Set(keys))
        return UsageAccounts.sorted(unique.map { ($0.harness, $0.authMode) })
            .map { UsageAccountKey(harness: $0.harness, authMode: $0.auth) }
    }

    /// The sidebar's rows: "All accounts" first, then the accounts.
    public static func selections(_ accounts: [UsageAccountKey]) -> [UsageSelection] {
        [.all] + accounts.map(UsageSelection.account)
    }

    /// ↑↓: `step` rows from `selection`, clamped at both ends. A selection
    /// not in the list moves from "All accounts".
    public static func move(_ selection: UsageSelection, by step: Int, in accounts: [UsageAccountKey]) -> UsageSelection {
        let list = selections(accounts)
        let at = list.firstIndex(of: selection) ?? 0
        return list[min(max(at + step, 0), list.count - 1)]
    }

    /// The selection after the account list changed: an account that is
    /// no longer listed gives way to "All accounts".
    public static func valid(_ selection: UsageSelection, in accounts: [UsageAccountKey]) -> UsageSelection {
        guard let k = selection.account, !accounts.contains(k) else { return selection }
        return .all
    }

    /// The rows (`UsageRow`, `UsageModel`) of the selected account.
    public static func filter<T: UsageAccountScoped>(_ items: [T], _ selection: UsageSelection) -> [T] {
        guard selection != .all else { return items }
        return items.filter { selection.matches(harness: $0.harness, authMode: $0.authMode) }
    }
}
