import SulkyKit
import Testing

/// A transcript with rows that shows none: reported once per blank
/// stretch, with where the view stood and what happened just before.
struct TranscriptBlankTests {
    @Test func aBlankStretchIsReportedOnceAndItsEndToo() {
        var w = TranscriptBlankWatch()
        let r1 = w.rows(3, blocks: 40, earlierRun: false, at: 1)
        #expect(r1 == nil)
        let r2 = w.stillBlank()
        #expect(!r2, "rows show")
        let r3 = w.rows(0, blocks: 40, earlierRun: false, at: 2)
        #expect(r3 == .wentBlank)
        let r4 = w.rows(0, blocks: 41, earlierRun: false, at: 2.1)
        #expect(r4 == nil, "the same stretch")
        let r5 = w.stillBlank()
        #expect(r5)
        let r6 = w.stillBlank()
        #expect(!r6, "once per stretch")
        let r7 = w.rows(2, blocks: 41, earlierRun: false, at: 5.5)
        #expect(r7 == .drewAgain(after: 3.5))
        // A new stretch is reported again.
        let r8 = w.rows(0, blocks: 41, earlierRun: false, at: 6)
        #expect(r8 == .wentBlank)
        let r9 = w.stillBlank()
        #expect(r9)
    }

    @Test func aStretchThatDrewAgainBeforeTheCheckIsNotReported() {
        var w = TranscriptBlankWatch()
        let r10 = w.rows(0, blocks: 40, earlierRun: false, at: 1)
        #expect(r10 == .wentBlank)
        let r11 = w.rows(4, blocks: 40, earlierRun: false, at: 1.1)
        #expect(r11 == nil, "its end is no news either")
        let r12 = w.stillBlank()
        #expect(!r12)
    }

    @Test func nothingToShowOrAnEarlierRunIsNotBlank() {
        var w = TranscriptBlankWatch()
        let r13 = w.rows(0, blocks: 0, earlierRun: false, at: 1)
        #expect(r13 == nil)
        let r14 = w.rows(0, blocks: 40, earlierRun: true, at: 2)
        #expect(r14 == nil)
        let r15 = w.stillBlank()
        #expect(!r15)
    }

    @Test func theReportSaysWhereAndWhatCameBefore() {
        var w = TranscriptBlankWatch()
        w.record("app active", at: 10)
        w.record("scroll to end", at: 11.5)
        w.record("ancient", at: -100)
        let g = TranscriptFollow.Geometry(contentHeight: 2000, viewportHeight: 600, offset: 1700)
        let line = w.report(now: 12, geometry: g, rows: 0, blocks: 42, following: true, hand: false)
        #expect(line == "offset 1700 content 2000 view 600 past end 300 · rows 0 of 42 · following · before: 0.5s scroll to end, 2.0s app active")
        #expect(TranscriptBlankWatch().report(now: 1, geometry: nil, rows: 0, blocks: 3, following: false, hand: true)
            == "no geometry · rows 0 of 3 · let go · hand on · nothing before")
    }

    @Test func onlyTheNewestEventsAreKept() {
        var w = TranscriptBlankWatch()
        for i in 0..<40 { w.record("e\(i)", at: Double(i)) }
        #expect(w.events.count == TranscriptBlankWatch.cap)
        #expect(w.events.first?.what == "e24" && w.events.last?.what == "e39")
    }

    @Test func scrollsNameThemselves() {
        #expect(TranscriptFollow.Scroll.toEnd(animated: false).description == "scroll to end")
        #expect(TranscriptFollow.Scroll.toEnd(animated: true).description == "scroll to end, animated")
        #expect(TranscriptFollow.Scroll.by(120.4).description == "scroll by 120")
    }
}
