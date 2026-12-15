import Foundation
import SulkyKit
import Testing

/// Done today: the entries of a digest, the day's hidden set, the archive
/// an entry opens.
struct DoneTodayTests {
    static let digest = DigestResult(
        merged: [DigestPR(workspace: "shop/coupon-api", repo: "api", number: 41, url: "https://github.com/a/api/pull/41")],
        opened: [DigestPR(workspace: "shop/coupon-api", repo: "api", number: 41),
                 DigestPR(workspace: "shop/search-ui", repo: "web", number: 57, url: "https://github.com/a/web/pull/57")])

    @Test func mergedLandAndAMergedPullRequestIsNotListedAsOpened() {
        let items = DoneToday.items(digest: Self.digest)
        #expect(items.map(\.ref) == ["shop/coupon-api", "shop/search-ui"])
        #expect(items[0].kind == .landed)
        #expect(items[1].kind == .opened(url: "https://github.com/a/web/pull/57", number: 57))
    }

    @Test func idsAreInNoLanguageAndTellEventsApart() {
        let ids = DoneToday.items(digest: Self.digest).map(\.id)
        #expect(ids == ["shop/coupon-api/landed", "shop/search-ui/opened/57"])
    }

    @Test func hidingDropsAnEntryOnTheSameDay() {
        let items = DoneToday.items(digest: Self.digest)
        let hidden = DoneToday.Hidden().hiding(items[0].id, on: "2026-12-15")
        #expect(hidden.visible(items, on: "2026-12-15") == [items[1]])
    }

    @Test func aSetFromAnOlderDayHidesNothing() {
        let items = DoneToday.items(digest: Self.digest)
        let hidden = DoneToday.Hidden().clearing(items.map(\.id), on: "2026-12-14")
        #expect(hidden.visible(items, on: "2026-12-15") == items)
    }

    @Test func hidingOnANewDayStartsAFreshSet() {
        let items = DoneToday.items(digest: Self.digest)
        let old = DoneToday.Hidden().clearing(items.map(\.id), on: "2026-12-14")
        let next = old.hiding(items[1].id, on: "2026-12-15")
        #expect(next.ids == [items[1].id])
        #expect(next.visible(items, on: "2026-12-15") == [items[0]])
    }

    @Test func clearingHidesAllAndKeepsWhatWasHidden() {
        let items = DoneToday.items(digest: Self.digest)
        let hidden = DoneToday.Hidden().hiding("shop/other/landed", on: "2026-12-15").clearing(items.map(\.id), on: "2026-12-15")
        #expect(hidden.visible(items, on: "2026-12-15").isEmpty)
        #expect(hidden.ids.contains("shop/other/landed"))
    }

    @Test func theHiddenSetRoundTripsThroughJSON() throws {
        let hidden = DoneToday.Hidden(day: "2026-12-15", ids: ["a/landed"])
        let back = try JSONDecoder().decode(DoneToday.Hidden.self, from: JSONEncoder().encode(hidden))
        #expect(back == hidden)
    }

    @Test func theDayIsTheLocalCalendarDay() {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "Europe/Berlin")!
        let late = cal.date(from: DateComponents(year: 2026, month: 12, day: 15, hour: 23, minute: 30))!
        #expect(DoneToday.day(late, calendar: cal) == "2026-12-15")
        #expect(DoneToday.day(late.addingTimeInterval(1800), calendar: cal) == "2026-12-16")
    }

    @Test func theNewestArchivedWorkspaceOfTheNameIsMeant() {
        let list = [Workspace(id: "w-old", name: "coupon-api", archivedAt: 100),
                    Workspace(id: "w-new", name: "coupon-api", archivedAt: 300),
                    Workspace(id: "w-other", name: "search-ui", archivedAt: 900)]
        #expect(DoneToday.archived(name: "coupon-api", in: list)?.id == "w-new")
        #expect(DoneToday.archived(name: "missing", in: list) == nil)
    }

    @Test func theNameIsWhatFollowsTheProject() {
        #expect(DoneToday.name(ofRef: "shop/coupon-api") == "coupon-api")
    }
}
