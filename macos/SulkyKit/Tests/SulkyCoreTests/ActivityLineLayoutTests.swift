import Foundation
import SulkyKit
import Testing

struct ActivityLineLayoutTests {
    @Test func baselineAndRoomStayInsideTheRow() {
        let row = ActivityLineLayout(width: 760, height: 20, wordWidth: 80, wordBaseline: 12,
                                     detailsWidth: 900, detailsHeight: 13, detailsBaseline: 10,
                                     dots: true, rightToLeft: false)
        #expect(row.word.minY + 12 == row.details.minY + 10)
        #expect(row.word.minY + 12 == row.dots.maxY)
        #expect(row.details.maxX == 748)
        #expect(row.display.size == DotGrid.activitySize)
        #expect(row.word.height == 16)
    }

    @Test(arguments: [0.0, 20, 50, 80, 320, 760])
    func narrowRowsNeverProduceNegativeSizes(_ width: Double) {
        let row = ActivityLineLayout(width: width, height: 20, wordWidth: 500, wordBaseline: 12,
                                     detailsWidth: 500, detailsHeight: 13, detailsBaseline: 10,
                                     dots: true, rightToLeft: false)
        #expect(row.word.width >= 0)
        #expect(row.details.width >= 0)
        #expect(ActivityLineLayout.wordRoom(width: width, dots: true) >= 0)
    }

    @Test func rightToLeftMirrorsEveryRegion() {
        func row(_ rtl: Bool) -> ActivityLineLayout {
            ActivityLineLayout(width: 760, height: 20, wordWidth: 80, wordBaseline: 12,
                               detailsWidth: 200, detailsHeight: 13, detailsBaseline: 10,
                               dots: true, rightToLeft: rtl)
        }
        let a = row(false), b = row(true)
        for (lhs, rhs) in [(a.display, b.display), (a.word, b.word), (a.dots, b.dots), (a.details, b.details)] {
            #expect(abs(lhs.minX + rhs.maxX - 760) < 1e-9)
            #expect(lhs.size == rhs.size)
            #expect(lhs.minY == rhs.minY)
        }
    }

    @Test(arguments: [
        (false, true, false, ActivityLineSchedule.stopped),
        (true, false, false, .stopped),
        (true, true, false, .animated),
        (true, true, true, .seconds),
    ])
    func visibleWorkChoosesItsCadence(_ args: (Bool, Bool, Bool, ActivityLineSchedule)) {
        let (shown, visible, waiting, expected) = args
        #expect(ActivityLineSchedule(shown: shown, visible: visible, waiting: waiting) == expected)
    }

    @Test func waitingClockUsesTheTurnsSecondBoundary() {
        let start = Date(timeIntervalSinceReferenceDate: 100.25)
        let now = start.addingTimeInterval(60.8)
        #expect(ActivityLineSchedule.nextSecond(after: now, started: start) == start.addingTimeInterval(61))
        #expect(ActivityLineSchedule.nextSecond(after: start, started: start) == start.addingTimeInterval(1))
    }
}
