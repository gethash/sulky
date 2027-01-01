import SulkyKit
import Testing

/// The stall report: what the app did before its main thread stopped
/// answering, and when a stall begins and ends.
struct HangTrailTests {
    @Test func repeatedGeometryCollapsesAndASwingShows() {
        var t = HangTrail()
        t.geometry(content: 5344.2, viewport: 526, offset: 0, at: 1)
        t.geometry(content: 5344.4, viewport: 526, offset: 0.3, at: 1.01)
        #expect(t.geometry.count == 1, "the same whole points count up")
        #expect(t.geometry[0].count == 2)
        t.geometry(content: 1008, viewport: 526, offset: 4818, at: 1.02)
        t.geometry(content: 5344, viewport: 526, offset: 0, at: 1.03)
        #expect(t.geometry.map(\.content) == [5344, 1008, 5344], "a swing between two values stays visible")
    }

    @Test func ringsKeepTheNewestAndGeometryNeverPushesOutNotes() {
        var t = HangTrail()
        t.note("session switch", at: 0)
        for i in 0..<(HangTrail.geometryCap + 10) {
            t.geometry(content: Double(i % 2 == 0 ? 100 : 200 + i), viewport: 500, offset: 0, at: Double(i))
        }
        #expect(t.geometry.count == HangTrail.geometryCap)
        #expect(t.notes.map(\.what) == ["session switch"])
        for i in 0..<(HangTrail.noteCap + 3) { t.note("n\(i)", at: Double(i)) }
        #expect(t.notes.count == HangTrail.noteCap)
        #expect(t.notes.first?.what == "n3")
    }

    @Test func theReportListsNewestFirstWithHowLongAgo() {
        var t = HangTrail()
        t.note("session switch", at: 10)
        t.note("scroll to end", at: 10.5)
        t.geometry(content: 2668, viewport: 586, offset: 5167, at: 10.6)
        t.geometry(content: 2668, viewport: 586, offset: 5167, at: 10.7)
        #expect(t.report(now: 11) == "notes: 0.50s scroll to end, 1.00s session switch | geometry: 0.40s content 2668 view 586 offset 5167 ×2")
        #expect(HangTrail().report(now: 1) == "notes: none | geometry: none")
    }

    @Test func aStallBeginsOnceIsReportedAgainOnceAndEnds() {
        var w = StallWatch()
        var steps: [String] = []
        func step(_ what: String, _ c: StallWatch.Change?) { steps.append("\(what) \(c.map { "\($0)" } ?? "-")") }
        step("check 0", w.check(at: 0))
        let p0 = w.ping(at: 0), p1 = w.ping(at: 1)
        step("check 2", w.check(at: 2))
        step("answered 2", w.answered(at: 2))
        let p3 = w.ping(at: 3)
        step("check 6", w.check(at: 6))
        step("check 7", w.check(at: 7))
        step("check 14", w.check(at: 14))
        step("check 30", w.check(at: 30))
        step("answered 63", w.answered(at: 63))
        step("check 64", w.check(at: 64))
        let p64 = w.ping(at: 64)
        step("check 67", w.check(at: 67))
        #expect([p0, p1, p3, p64] == [true, false, true, true], "one ping at a time")
        #expect(steps == [
            "check 0 -", "check 2 -", "answered 2 -",
            "check 6 began(late: 3.0)", "check 7 -", "check 14 still(late: 11.0)", "check 30 -",
            "answered 63 ended(after: 60.0)", "check 64 -", "check 67 began(late: 3.0)",
        ])
    }

    /// A check that runs late, as timers do in an app in the background,
    /// measures from the ping it sent: the answer that came at once is no stall.
    @Test func aLateCheckIsNoStall() {
        var w = StallWatch()
        let sent = w.ping(at: 0)
        let answered = w.answered(at: 0.01)
        let late = w.check(at: 30)
        let again = w.ping(at: 30)
        let soon = w.check(at: 30.5)
        #expect(sent && again)
        #expect(answered == nil && late == nil && soon == nil)
    }
}
