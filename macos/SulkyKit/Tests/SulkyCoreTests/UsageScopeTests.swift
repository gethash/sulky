import Foundation
import SulkyKit
import Testing

/// The Usage window's scope: ranges from local midnight across DST
/// changes, the day grid's keys and marks, the account selection and its
/// filter.
struct UsageScopeTests {
    static let berlin: Calendar = {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "Europe/Berlin")!
        return cal
    }()

    func date(_ iso: String) throws -> Date {
        try #require(ISO8601DateFormatter().date(from: iso))
    }

    func ms(_ iso: String) throws -> Int {
        Int(try date(iso).timeIntervalSince1970 * 1000)
    }

    let claude = UsageAccountKey(harness: "claude", authMode: "subscription")
    let claudeKey = UsageAccountKey(harness: "claude", authMode: "api_key")
    let codex = UsageAccountKey(harness: "codex", authMode: "subscription")

    @Test func dayCounts() {
        #expect(UsageRange.allCases.map(\.dayCount) == [1, 7, 30])
    }

    /// Clocks went forward on 2026-03-29 at 02:00: the days before it
    /// start at +01:00, the days after it at +02:00.
    @Test func rangeStartsAcrossTheSpringChange() throws {
        let onTheDay = try date("2026-03-29T12:00:00+02:00")
        #expect(UsageRange.today.since(now: onTheDay, calendar: Self.berlin) == (try ms("2026-03-29T00:00:00+01:00")))
        #expect(UsageRange.week.since(now: onTheDay, calendar: Self.berlin) == (try ms("2026-03-23T00:00:00+01:00")))

        let after = try date("2026-04-02T10:00:00+02:00")
        #expect(UsageRange.today.since(now: after, calendar: Self.berlin) == (try ms("2026-04-02T00:00:00+02:00")))
        #expect(UsageRange.week.since(now: after, calendar: Self.berlin) == (try ms("2026-03-27T00:00:00+01:00")))
        #expect(UsageRange.month.since(now: after, calendar: Self.berlin) == (try ms("2026-03-04T00:00:00+01:00")))
    }

    /// Clocks went back on 2026-10-25 at 03:00: the week reaches back
    /// into summer time.
    @Test func rangeStartsAcrossTheAutumnChange() throws {
        let now = try date("2026-10-27T09:00:00+01:00")
        #expect(UsageRange.today.since(now: now, calendar: Self.berlin) == (try ms("2026-10-27T00:00:00+01:00")))
        #expect(UsageRange.week.since(now: now, calendar: Self.berlin) == (try ms("2026-10-21T00:00:00+02:00")))
        #expect(UsageRange.month.since(now: now, calendar: Self.berlin) == (try ms("2026-09-28T00:00:00+02:00")))
        // Just after midnight: today already started, not 24 hours ago.
        let early = try date("2026-10-26T00:10:00+01:00")
        #expect(UsageRange.today.since(now: early, calendar: Self.berlin) == (try ms("2026-10-26T00:00:00+01:00")))
    }

    /// Half past midnight in Berlin is still yesterday in UTC: the keys
    /// follow the calendar's zone.
    @Test func dayKeysAreLocal() throws {
        let now = try date("2026-03-29T00:30:00+01:00")
        let days = UsageScope.days(now: now, calendar: Self.berlin)
        #expect(days.count == 30)
        #expect(days.first == "2026-02-28")
        #expect(days.last == "2026-03-29")
        #expect(days == days.sorted())
        #expect(Set(days).count == 30)

        var utc = Calendar(identifier: .gregorian)
        utc.timeZone = TimeZone(identifier: "UTC")!
        #expect(UsageScope.days(now: now, calendar: utc, count: 1) == ["2026-03-28"])
    }

    /// The autumn change's 25-hour day is one key, neither doubled nor
    /// skipped.
    @Test func dayKeysAcrossTheAutumnChange() throws {
        let now = try date("2026-10-27T09:00:00+01:00")
        #expect(UsageScope.days(now: now, calendar: Self.berlin, count: 4) == ["2026-10-24", "2026-10-25", "2026-10-26", "2026-10-27"])
    }

    @Test func inRangeMarks() throws {
        let now = try date("2026-04-02T10:00:00+02:00")
        let grid = UsageScope.days(now: now, calendar: Self.berlin)
        func marked(_ r: UsageRange) -> [String] { grid.filter { UsageScope.inRange($0, range: r, now: now, calendar: Self.berlin) } }
        #expect(marked(.today) == ["2026-04-02"])
        #expect(marked(.week) == ["2026-03-27", "2026-03-28", "2026-03-29", "2026-03-30", "2026-03-31", "2026-04-01", "2026-04-02"])
        #expect(marked(.month) == grid)
        #expect(UsageScope.days(in: .week, now: now, calendar: Self.berlin).count == 7)
        #expect(!UsageScope.inRange("2026-04-03", range: .month, now: now, calendar: Self.berlin))
    }

    @Test func accountsAreUniqueAndInTheSidebarOrder() {
        let keys = [codex, claudeKey, claude, codex]
        #expect(UsageScope.accounts(keys) == [claude, claudeKey, codex])
        #expect(UsageScope.selections([claude, codex]) == [.all, .account(claude), .account(codex)])
    }

    @Test func moveClampsAtBothEnds() {
        let accounts = [claude, claudeKey, codex]
        #expect(UsageScope.move(.all, by: 1, in: accounts) == .account(claude))
        #expect(UsageScope.move(.account(claude), by: 2, in: accounts) == .account(codex))
        #expect(UsageScope.move(.account(codex), by: 1, in: accounts) == .account(codex))
        #expect(UsageScope.move(.account(claude), by: -1, in: accounts) == .all)
        #expect(UsageScope.move(.all, by: -1, in: accounts) == .all)
        #expect(UsageScope.move(.all, by: 1, in: []) == .all)
        // An account no longer listed moves from "All accounts".
        let gone = UsageAccountKey(harness: "opencode", authMode: "api_key")
        #expect(UsageScope.move(.account(gone), by: 1, in: accounts) == .account(claude))
    }

    @Test func vanishedAccountFallsBackToAll() {
        #expect(UsageScope.valid(.account(codex), in: [claude, codex]) == .account(codex))
        #expect(UsageScope.valid(.account(codex), in: [claude]) == .all)
        #expect(UsageScope.valid(.all, in: []) == .all)
    }

    @Test func selectionMatches() {
        #expect(UsageSelection.all.matches(harness: "codex", authMode: "api_key"))
        #expect(UsageSelection.account(claude).matches(harness: "claude", authMode: "subscription"))
        #expect(!UsageSelection.account(claude).matches(harness: "claude", authMode: "api_key"))
        #expect(UsageSelection.all.account == nil)
        #expect(UsageSelection.account(codex).account == codex)
    }

    @Test func filterRowsAndModels() {
        let rows = [UsageRow(harness: "claude", authMode: "subscription", turns: 3),
                    UsageRow(harness: "claude", authMode: "api_key", turns: 2),
                    UsageRow(harness: "codex", authMode: "subscription", turns: 1)]
        #expect(UsageScope.filter(rows, .all) == rows)
        #expect(UsageScope.filter(rows, .account(claudeKey)).map(\.turns) == [2])
        #expect(UsageScope.filter(rows, .account(UsageAccountKey(harness: "opencode", authMode: "api_key"))).isEmpty)

        let models = [UsageModel(model: "opus", harness: "claude", authMode: "subscription"),
                      UsageModel(model: "gpt-5", harness: "codex", authMode: "subscription"),
                      UsageModel(model: "sonnet", harness: "claude", authMode: "subscription")]
        #expect(UsageScope.filter(models, .account(claude)).map(\.model) == ["opus", "sonnet"])
    }
}
