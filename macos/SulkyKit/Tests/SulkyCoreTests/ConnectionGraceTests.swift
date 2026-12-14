import CoreGraphics
import Foundation
import SulkyKit
import Testing

/// The grace period before the app says the daemon is not reachable, and
/// the launch mark's geometry and blink.
struct ConnectionGraceTests {
    let start = Date(timeIntervalSince1970: 1_000)

    @Test func offlineOnlyAfterThePeriod() {
        #expect(!ConnectionGrace.showsOffline(since: start, now: start))
        #expect(!ConnectionGrace.showsOffline(since: start, now: start.addingTimeInterval(9.9)))
        #expect(ConnectionGrace.showsOffline(since: start, now: start.addingTimeInterval(10)))
        #expect(ConnectionGrace.showsOffline(since: start, now: start.addingTimeInterval(60)))
        // A shorter period (the live tests).
        #expect(ConnectionGrace.showsOffline(since: start, now: start.addingTimeInterval(1), period: .seconds(1)))
        #expect(ConnectionGrace.showsOffline(since: start, now: start.addingTimeInterval(0.6), period: .milliseconds(500)))
    }

    /// Without a start (nothing to wait for) it shows at once.
    @Test func noStartShowsAtOnce() {
        #expect(ConnectionGrace.showsOffline(since: nil, now: start))
    }

    @Test func remaining() {
        #expect(ConnectionGrace.remaining(since: start, now: start) == .seconds(10))
        #expect(ConnectionGrace.remaining(since: start, now: start.addingTimeInterval(7.5)) == .milliseconds(2500))
        #expect(ConnectionGrace.remaining(since: start, now: start.addingTimeInterval(12)) == .zero)
    }

    /// 0.6 s lit, 0.6 s dark; lit and still under Reduce Motion.
    @Test func cursorBlinks() {
        #expect(ConnectionGrace.cursorVisible(at: 0, reduceMotion: false))
        #expect(ConnectionGrace.cursorVisible(at: 0.59, reduceMotion: false))
        #expect(!ConnectionGrace.cursorVisible(at: 0.6, reduceMotion: false))
        #expect(!ConnectionGrace.cursorVisible(at: 1.19, reduceMotion: false))
        #expect(ConnectionGrace.cursorVisible(at: 1.2, reduceMotion: false))
        #expect(ConnectionGrace.cursorVisible(at: 0.9, reduceMotion: true))
    }

    /// The wordmark's dots where Wordmark.imageset draws them, scaled.
    @Test func wordmarkGrid() {
        let g = DotGrid.wordmark(height: 78)
        func close(_ p: CGPoint, _ x: CGFloat, _ y: CGFloat) -> Bool { abs(p.x - x) < 0.005 && abs(p.y - y) < 0.005 }
        #expect(close(g.center(cell: 0, column: 0, row: 0), 4, 4))
        #expect(close(g.center(cell: 1, column: 0, row: 0), 60, 4))
        #expect(close(g.center(cell: 5, column: 4, row: 7), 324, 74))
        #expect(DotGrid.wordmarkDot(height: 78) == 4)
        let half = DotGrid.wordmark(height: 39)
        #expect(close(half.center(cell: 5, column: 4, row: 7), 162, 37))
        #expect(DotGrid.wordmarkSize(height: 39) == CGSize(width: 164, height: 39))
    }
}
