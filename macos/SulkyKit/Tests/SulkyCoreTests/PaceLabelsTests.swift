import CoreGraphics
import Foundation
import SulkyKit
import Testing

/// Where the pace chart's words go (`PaceLabels`): none of them on another
/// word, the curve, the diagonal, the projection or the latest point.
struct PaceLabelsTests {
    let plot = CGSize(width: 290, height: 96)
    let even = CGSize(width: 48, height: 14)
    let now = CGSize(width: 24, height: 14)
    let runOut = CGSize(width: 80, height: 14)

    func input(nowX: Double, share: Double, runsOutX: Double? = nil, curve: [CGPoint]? = nil) -> PaceLabels.Input {
        PaceLabels.Input(plot: plot, yMax: PaceLabels.yMax(runsOut: runsOutX != nil), nowShare: share, nowX: nowX,
                         curve: curve ?? [CGPoint(x: 0.05, y: 0.02), CGPoint(x: nowX, y: share)], runsOutX: runsOutX,
                         evenSize: even, nowSize: now, runOutSize: runOut)
    }

    /// The box “even use” gets, in points.
    func evenBox(_ p: PaceLabels.Placement, yMax: Double) -> CGRect {
        let cx = p.even.x * plot.width + even.width / 2, cy = plot.height * (1 - p.even.y / yMax)
        return CGRect(x: cx - even.width / 2, y: cy - even.height / 2, width: even.width, height: even.height)
    }

    @Test func evenUseKeepsAwayFromAPointAtTheOldSpot() {
        // A week at 42 % late in the window: the point sat where “even use” used to stand.
        let i = input(nowX: 0.92, share: 0.42)
        let p = PaceLabels.place(i)
        let box = evenBox(p, yMax: i.yMax)
        let dot = CGPoint(x: 0.92 * plot.width, y: plot.height * (1 - 0.42 / i.yMax))
        #expect(!box.insetBy(dx: -4, dy: -4).contains(dot))
        // It stays inside the plot.
        #expect(CGRect(origin: .zero, size: plot).contains(box))
    }

    @Test func evenUseKeepsClearOfTheDiagonal() {
        let i = input(nowX: 0.5, share: 0.2)
        let box = evenBox(PaceLabels.place(i), yMax: i.yMax)
        for k in 0...100 {
            let x = Double(k) / 100
            let q = CGPoint(x: x * plot.width, y: plot.height * (1 - x / i.yMax))
            #expect(!box.contains(q))
        }
    }

    @Test func nowGoesBeyondTheProjectionNotAlongIt() {
        // Ahead: the projection climbs to the right, so the word goes left.
        let i = input(nowX: 0.4, share: 0.6, runsOutX: 0.8)
        let p = PaceLabels.place(i)
        #expect([.topLeading, .leading].contains(p.now))
        #expect(p.runOut == .top)
    }

    @Test func nowBelowTheDiagonalTakesTheFreeSideBelow() {
        let p = PaceLabels.place(input(nowX: 0.5, share: 0.2))
        #expect(p.now == .bottomTrailing || p.now == .trailing, "\(p.now)")
    }

    @Test func runOutAndNowDoNotMeetWhenTheRunOutIsClose() {
        // Run-out close after the point near the top: the two words stay apart.
        let i = input(nowX: 0.7, share: 0.9, runsOutX: 0.78)
        let p = PaceLabels.place(i)
        #expect(p.now != .topTrailing)
        #expect(p.now != p.runOut || p.now == .bottom)
    }

    /// The boxes the chart draws the words in: inside the plot, apart from
    /// each other and off the latest point.
    func expectApart(_ i: PaceLabels.Input, _ note: String) {
        let p = PaceLabels.place(i)
        let area = CGRect(origin: .zero, size: i.plot)
        var boxes = [("even use", p.evenBox)]
        if let b = p.nowBox { boxes.append(("now", b)) }
        if let b = p.runOutBox { boxes.append(("run-out", b)) }
        #expect(p.nowBox != nil, "\(note): no box for now")
        #expect((p.runOutBox != nil) == (i.runsOutX != nil), "\(note): run-out box")
        for (name, box) in boxes {
            #expect(area.insetBy(dx: -0.5, dy: -0.5).contains(box), "\(note): \(name) \(box) leaves the plot")
        }
        for (k, (a, ra)) in boxes.enumerated() {
            for (b, rb) in boxes.dropFirst(k + 1) {
                #expect(!ra.intersects(rb), "\(note): \(a) \(ra) meets \(b) \(rb)")
            }
        }
        if let share = i.nowShare {
            let dot = CGPoint(x: i.nowX * i.plot.width, y: i.plot.height * (1 - share / i.yMax))
            for (name, box) in boxes {
                #expect(!box.insetBy(dx: -2, dy: -2).contains(dot), "\(note): \(name) covers the point")
            }
        }
    }

    @Test func theWordsStayApartInTheTourCharts() {
        // The Usage window's charts the website tour showed with “now” on
        // “even use” and the run-out time on the lines: one reading each.
        let wide = CGSize(width: 530, height: 98)
        func one(_ x: Double, _ share: Double, runsOutX: Double? = nil) -> PaceLabels.Input {
            PaceLabels.Input(plot: wide, yMax: PaceLabels.yMax(runsOut: runsOutX != nil), nowShare: share, nowX: x,
                             curve: [CGPoint(x: x, y: share)], runsOutX: runsOutX, evenSize: even, nowSize: now, runOutSize: runOut)
        }
        expectApart(one(0.8, 0.34), "Codex 5 h")
        expectApart(one(0.57, 0.12), "Codex week")
        expectApart(one(0.57, 0.31), "Claude week")
        expectApart(one(0.6, 0.62, runsOutX: 0.98), "Claude 5 h")
    }

    @Test func theWordsStayApartAcrossTheWindow() {
        for x in stride(from: 0.05, through: 0.95, by: 0.15) {
            for share in stride(from: 0.05, through: 0.95, by: 0.15) {
                let ahead = share > x
                expectApart(input(nowX: x, share: share, runsOutX: ahead ? min(0.99, x + (1 - share) * x / share) : nil),
                            "now at \(x), \(share)")
            }
        }
    }

    @Test func roomAboveOneHundredOnlyWithARunOut() {
        #expect(PaceLabels.yMax(runsOut: true) > PaceLabels.yMax(runsOut: false))
    }
}
