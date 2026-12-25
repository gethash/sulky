import Foundation
import SulkyKit
import Testing

/// The transcript's tool icons in motion: which kinds have
/// one, and where their parts stand.
struct ToolMotionTests {
    @Test func kindsByTheCallsKind() {
        #expect(ToolMotion.Kind(toolKind: "fetch") == .fetch)
        #expect(ToolMotion.Kind(toolKind: "read") == .read)
        #expect(ToolMotion.Kind(toolKind: "search") == .search)
        #expect(ToolMotion.Kind(toolKind: "edit") == .edit)
        #expect(ToolMotion.Kind(toolKind: "execute") == .execute)
        // sulky's tools and kinds the app does not know: the gear.
        #expect(ToolMotion.Kind(toolKind: "other") == .other)
        #expect(ToolMotion.Kind(toolKind: "") == .other)
        #expect(ToolMotion.Kind(toolKind: "mcp_thing") == .other)
        // Think keeps its brain, the rest their symbols.
        for k in ["think", "delete", "move", "switch_mode", "policy"] { #expect(ToolMotion.Kind(toolKind: k) == nil) }
    }

    @Test func theGlobeTurns() {
        // At rest: turned 25°, the meridians 60° apart.
        let rest = ToolMotion.meridians(at: nil)
        #expect(rest.count == 3)
        #expect(abs(rest[0].rx - 6.5 * sin(25 * Double.pi / 180)) < 1e-9)
        #expect(abs(rest[0].opacity - (0.35 + 0.65 * cos(25 * Double.pi / 180))) < 1e-9)
        // At 0 s the first meridian stands in front: a straight line, full.
        let start = ToolMotion.meridians(at: 0)
        #expect(start[0].rx == 0 && abs(start[0].opacity - 1) < 1e-9)
        // 60°: one on the right, one at the left limb (folded to −60°), faint.
        #expect(start[1].rx > 0 && abs(start[1].rx - 6.5 * sin(Double.pi / 3)) < 1e-9)
        #expect(start[2].rx < 0 && abs(start[2].opacity - (0.35 + 0.65 * 0.5)) < 1e-9)
        // 50°/s: after 1.2 s each has moved on to the next one's place.
        let later = ToolMotion.meridians(at: 1.2)
        #expect(abs(later[0].rx - start[1].rx) < 1e-9 && abs(later[2].rx - start[0].rx) < 1e-9)
        // Never wider than the globe.
        for t in stride(from: 0.0, to: 4, by: 0.05) {
            for m in ToolMotion.meridians(at: t) { #expect(abs(m.rx) <= 6.5 && m.opacity >= 0.35 - 1e-9) }
        }
    }

    @Test func theBookTurnsAPageThenRests() {
        #expect(ToolMotion.page(at: nil) == nil)
        let start = ToolMotion.page(at: 0)!
        #expect(abs(start.x - 14.5) < 1e-9 && abs(start.lift) < 1e-9)
        let mid = ToolMotion.page(at: 0.35)!
        #expect(abs(mid.x - 8) < 1e-9 && abs(mid.lift - 1.6) < 1e-9)
        #expect(ToolMotion.page(at: 0.7) == nil)
        #expect(ToolMotion.page(at: 1.1) == nil)
        #expect(ToolMotion.page(at: 1.2) != nil)
    }

    @Test func theLensPencilTerminalAndGear() {
        #expect(ToolMotion.lens(at: nil) == (0, 0))
        let l = ToolMotion.lens(at: 0.35)
        #expect(abs(l.x) < 1e-9 && abs(l.y - 0.9) < 1e-9)

        #expect(ToolMotion.pencil(at: nil) == (0, 0))
        let p = ToolMotion.pencil(at: 0.45 / 4)
        #expect(abs(p.degrees - 6) < 1e-9)
        #expect(abs(ToolMotion.pencil(at: 0).x + 0.8) < 1e-9)
        #expect(abs(ToolMotion.pencil(at: 1.35 / 2).x) < 1e-9)

        // From nothing to four steps of 0.16 s, held one step, then over.
        #expect(abs(ToolMotion.typed(at: nil) - 4.2) < 1e-9)
        let typed = [0.0, 0.17, 0.33, 0.49, 0.65, 0.81, 0.97].map { ToolMotion.typed(at: $0) }
        #expect(zip(typed, [0, 1.4, 2.8, 4.2, 5.6, 5.6, 0]).allSatisfy { abs($0 - $1) < 1e-9 }, "\(typed)")

        #expect(ToolMotion.gear(at: nil) == 0)
        #expect(abs(ToolMotion.gear(at: 1.5) - 90) < 1e-9)
        #expect(abs(ToolMotion.gear(at: 7) - 60) < 1e-9)
    }

    @Test func oneClockWrapsWhereEveryMotionRepeats() {
        let a = Date(timeIntervalSinceReferenceDate: 1512 * 1000 + 0.3)
        #expect(abs(ToolMotion.clock(a) - 0.3) < 1e-6)
        // Every period divides the wrap: nothing jumps there.
        for period in [1.2, 1.4, 0.45, 1.35, 0.96, 6.0, 3.6] {
            let n = 1512 / period
            #expect(abs(n - n.rounded()) < 1e-9, "\(period)")
        }
    }

    /// A running icon loops through frames drawn once, so each kind must
    /// look the same again after its period.
    @Test(arguments: ToolMotion.Kind.allCases)
    func everyKindRepeatsAfterItsPeriod(kind: ToolMotion.Kind) {
        let period = ToolMotion.period(of: kind)
        func close(_ a: Double, _ b: Double) -> Bool { abs(a - b) < 1e-6 }
        for t in stride(from: 0.0, to: 7, by: 0.137) {
            let u = t + period
            switch kind {
            case .fetch:
                // The meridians swap places: the same set, in another order.
                let a = ToolMotion.meridians(at: t).sorted { $0.rx < $1.rx }
                let b = ToolMotion.meridians(at: u).sorted { $0.rx < $1.rx }
                #expect(zip(a, b).allSatisfy { close($0.rx, $1.rx) && close($0.opacity, $1.opacity) }, "\(t)")
            case .read:
                let a = ToolMotion.page(at: t), b = ToolMotion.page(at: u)
                #expect((a == nil) == (b == nil), "\(t)")
                if let a, let b { #expect(close(a.x, b.x) && close(a.lift, b.lift), "\(t)") }
            case .search:
                let a = ToolMotion.lens(at: t), b = ToolMotion.lens(at: u)
                #expect(close(a.x, b.x) && close(a.y, b.y), "\(t)")
            case .edit:
                let a = ToolMotion.pencil(at: t), b = ToolMotion.pencil(at: u)
                #expect(close(a.degrees, b.degrees) && close(a.x, b.x), "\(t)")
            case .execute:
                // Steps of 0.16 s: compare inside a step, not on its edge.
                let mid = (t / 0.16).rounded(.down) * 0.16 + 0.08
                #expect(ToolMotion.typed(at: mid) == ToolMotion.typed(at: mid + period), "\(t)")
            case .other:
                let a = ToolMotion.gear(at: t), b = ToolMotion.gear(at: u)
                #expect(close(a, b) || close(abs(a - b), 360), "\(t)")
            }
        }
    }

    @Test(arguments: ToolMotion.Kind.allCases)
    func framesStayInTheLoop(kind: ToolMotion.Kind) {
        let count = ToolMotion.frames(of: kind, fps: 30)
        #expect(count == Int((ToolMotion.period(of: kind) * 30).rounded(.up)))
        var seen = Set<Int>()
        for t in stride(from: -3.0, to: 20, by: 1.0 / 90) {
            let f = ToolMotion.frame(of: kind, at: t, fps: 30)
            #expect(f >= 0 && f < count, "\(t)")
            seen.insert(f)
        }
        #expect(seen.count == count, "every frame of the loop shows")
        #expect(ToolMotion.frame(of: kind, at: 0, fps: 30) == 0)
        #expect(ToolMotion.time(ofFrame: 3, fps: 30) == 0.1)
    }
}
