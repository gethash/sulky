import Foundation
import SulkyKit
import Testing

/// The accessory slot of a tree row: the first fact that applies (D10), and
/// the stale dim.
struct RowFactTests {
    private func input(_ phase: RowFact.Phase = .rest, overlaps: Int = 0, prs: [RowFact.PullRequest] = [], landed: Bool = false,
                       added: Int = 0, deleted: Int = 0, activity: Int = 0) -> RowFact.Input {
        RowFact.Input(phase: phase, overlaps: overlaps, pullRequests: prs, landed: landed, added: added, deleted: deleted, activity: activity)
    }

    /// Every fact at once: each step of the priority wins over the ones below it.
    @Test func priorityRunsOneToSeven() {
        let open = RowFact.PullRequest(number: 44, state: "open", checks: "success")
        var i = input(.waits, overlaps: 2, prs: [open], landed: true, added: 5, deleted: 1, activity: 1000)
        #expect(RowFact.of(i) == .waiting)
        i.phase = .working
        #expect(RowFact.of(i) == .working, "a running agent says how long, before any git fact")
        i.phase = .rest
        #expect(RowFact.of(i) == .overlaps(2))
        i.overlaps = 0
        #expect(RowFact.of(i) == .pullRequest(number: 44, checks: .passing))
        i.pullRequests = []
        #expect(RowFact.of(i) == .landed)
        i.landed = false
        #expect(RowFact.of(i) == .diff(added: 5, deleted: 1, since: 1000))
        i.added = 0
        i.deleted = 0
        #expect(RowFact.of(i) == .age(since: 1000))
    }

    @Test func checksBecomeDots() {
        func fact(_ checks: String) -> RowFact { RowFact.of(input(prs: [.init(number: 7, state: "open", checks: checks)])) }
        #expect(fact("success") == .pullRequest(number: 7, checks: .passing))
        #expect(fact("pending") == .pullRequest(number: 7, checks: .pending))
        #expect(fact("failure") == .pullRequest(number: 7, checks: .failing))
        #expect(fact("") == .pullRequest(number: 7, checks: .unknown), "no checks reported: no dot")
        #expect(RowFact.of(input(prs: [.init(number: 7, state: "draft", checks: "pending")])) == .pullRequest(number: 7, checks: .pending))
    }

    /// A merged or closed pull request decides nothing any more; a number of 0 is none.
    @Test func onlyAnOpenPullRequestCounts() {
        #expect(RowFact.of(input(prs: [.init(number: 41, state: "merged")], added: 3, activity: 5)) == .diff(added: 3, deleted: 0, since: 5))
        #expect(RowFact.of(input(prs: [.init(number: 41, state: "closed")])) == .age(since: 0))
        #expect(RowFact.of(input(prs: [.init(number: 0, state: "open")])) == .age(since: 0))
        // The first open one of several repos.
        let prs: [RowFact.PullRequest] = [.init(number: 3, state: "merged"), .init(number: 9, state: "open", checks: "failure"), .init(number: 10, state: "open")]
        #expect(RowFact.of(input(prs: prs)) == .pullRequest(number: 9, checks: .failing))
    }

    /// Landed beats a diff: the work is in, what is left is nothing; a diff alone says its age after it.
    @Test func diffAndAge() {
        #expect(RowFact.of(input(landed: true, added: 9)) == .landed)
        #expect(RowFact.of(input(added: 0, deleted: 4, activity: 7)) == .diff(added: 0, deleted: 4, since: 7))
        #expect(RowFact.of(input(activity: 7)) == .age(since: 7))
    }
}

/// When a row last moved, and when it counts as stale.
struct LastActivityTests {
    private let now = Date(timeIntervalSince1970: 2_000_000_000)

    private func ago(_ days: Double) -> Int { Int((now.timeIntervalSince1970 - days * 86400) * 1000) }

    @Test func theLatestOfEveryFact() {
        #expect(LastActivity.of(sessionSince: 10, sessionEnded: 30, workspaceSince: 20, created: 5, prSince: [8, 25]) == 30)
        #expect(LastActivity.of(sessionSince: 10, workspaceSince: 20, created: 5, prSince: [90, 25]) == 90, "a pull request change counts")
        #expect(LastActivity.of(workspaceSince: 20, created: 25) == 25)
        #expect(LastActivity.of(sessionEnded: 40) == 40)
    }

    @Test func nothingKnownIsZero() {
        #expect(LastActivity.of() == 0)
        #expect(LastActivity.of(sessionSince: -5, prSince: []) == 0)
    }

    @Test func staleFromSevenDays() {
        #expect(!LastActivity.isStale(ago(6.9), now: now))
        #expect(LastActivity.isStale(ago(7), now: now), "seven days is stale: the title dims")
        #expect(LastActivity.isStale(ago(12), now: now))
        #expect(!LastActivity.isStale(0, now: now), "a time nobody knows is not old")
        #expect(!LastActivity.isStale(Int(now.timeIntervalSince1970 * 1000) + 5000, now: now), "a clock skew into the future is not stale")
    }
}
