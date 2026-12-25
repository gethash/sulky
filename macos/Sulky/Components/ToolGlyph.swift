import SulkyKit
import SwiftUI

/// A tool call's icon in the transcript, drawn instead of its SF Symbol
/// for fetch (a globe), read (a book), search (a lens), edit (a pencil),
/// execute (a terminal) and the rest (a gear). While the call runs it
/// works, in `ink`: the globe turns, a page turns, the lens scans, the
/// pencil writes, the command types, the gear turns. A call that ended
/// shows the same icon at rest in `dim`, so nothing jumps; Reduce Motion
/// and a fixed clock stand it still. A running icon moves through a
/// layer (`ToolGlyphHost`), never through the transcript's view graph;
/// it pauses off screen. Hidden from VoiceOver: the row says what it is.
struct ToolGlyph: View {
    let kind: ToolMotion.Kind
    var running = false
    var size: CGFloat = 13

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Group {
            if Self.animates(running: running, reduceMotion: reduceMotion, fixedClock: AppClock.fixed != nil) {
                ToolGlyphHost(kind: kind, size: size)
            } else {
                Canvas { g, sz in
                    Self.draw(kind, at: nil, in: &g, size: sz, color: running ? Palette.ink : Palette.dim)
                }
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    /// Whether the icon moves: only while its call runs, never under
    /// Reduce Motion or a fixed clock (tests, the gallery).
    static func animates(running: Bool, reduceMotion: Bool, fixedClock: Bool) -> Bool {
        running && !reduceMotion && !fixedClock
    }

    /// The icon at `t` (nil: at rest), from its 16 × 16 box, stroke 1.2.
    static func draw(_ kind: ToolMotion.Kind, at t: Double?, in g: inout GraphicsContext, size: CGSize, color: Color) {
        let k = min(size.width, size.height) / 16
        g.scaleBy(x: k, y: k)
        let ink = GraphicsContext.Shading.color(color)
        let line = StrokeStyle(lineWidth: 1.2, lineCap: .round, lineJoin: .round)
        func stroke(_ p: Path, opacity: Double = 1, in c: GraphicsContext? = nil) {
            var c = c ?? g
            c.opacity *= opacity
            c.stroke(p, with: ink, style: line)
        }

        switch kind {
        case .fetch:
            stroke(Path(ellipseIn: CGRect(x: 1.5, y: 1.5, width: 13, height: 13)))
            var lat = Path()
            for (y, x0, x1) in [(8.0, 1.5, 14.5), (4.2, 2.7, 13.3), (11.8, 2.7, 13.3)] {
                lat.move(to: CGPoint(x: x0, y: y))
                lat.addLine(to: CGPoint(x: x1, y: y))
            }
            stroke(lat, opacity: 0.75)
            for m in ToolMotion.meridians(at: t) { stroke(meridian(m.rx), opacity: m.opacity) }
        case .read:
            stroke(bookHalf(1))
            stroke(bookHalf(-1))
            if let page = ToolMotion.page(at: t) {
                var p = Path()
                p.move(to: CGPoint(x: 8, y: 4.2))
                p.addLine(to: CGPoint(x: page.x, y: 3.6 - page.lift))
                p.addLine(to: CGPoint(x: page.x, y: 13 - page.lift))
                p.addLine(to: CGPoint(x: 8, y: 13.6))
                p.closeSubpath()
                // The page hides what lies under it, whatever the ground.
                var clear = g
                clear.blendMode = .destinationOut
                clear.fill(p, with: .color(.black))
                stroke(p)
            }
        case .search:
            let o = ToolMotion.lens(at: t)
            var c = g
            c.translateBy(x: o.x, y: o.y)
            var p = Path(ellipseIn: CGRect(x: 6.8 - 4.3, y: 6.8 - 4.3, width: 8.6, height: 8.6))
            p.move(to: CGPoint(x: 9.9, y: 9.9))
            p.addLine(to: CGPoint(x: 14, y: 14))
            stroke(p, in: c)
        case .edit:
            let pen = ToolMotion.pencil(at: t)
            var c = g
            c.translateBy(x: pen.x, y: 0)
            // About the tip.
            c.translateBy(x: 2.6, y: 13.4)
            c.rotate(by: .degrees(pen.degrees))
            c.translateBy(x: -2.6, y: -13.4)
            var p = Path()
            p.addLines([CGPoint(x: 11, y: 2.4), CGPoint(x: 13.6, y: 5), CGPoint(x: 5.4, y: 13.2), CGPoint(x: 2.4, y: 13.6), CGPoint(x: 2.8, y: 10.6)])
            p.closeSubpath()
            p.move(to: CGPoint(x: 9.6, y: 3.8))
            p.addLine(to: CGPoint(x: 12.2, y: 6.4))
            stroke(p, in: c)
        case .execute:
            var p = Path(roundedRect: CGRect(x: 1.5, y: 2.5, width: 13, height: 11), cornerRadius: 2.2)
            p.addLines([CGPoint(x: 4.4, y: 6), CGPoint(x: 6.6, y: 8), CGPoint(x: 4.4, y: 10)])
            // The typed line; empty, a dot where it starts.
            p.move(to: CGPoint(x: 8, y: 10.4))
            p.addLine(to: CGPoint(x: 8 + max(0.01, ToolMotion.typed(at: t)), y: 10.4))
            stroke(p)
        case .other:
            var c = g
            c.translateBy(x: 8, y: 8)
            c.rotate(by: .degrees(ToolMotion.gear(at: t)))
            c.translateBy(x: -8, y: -8)
            func ring(_ r: CGFloat) -> Path { Path(ellipseIn: CGRect(x: 8 - r, y: 8 - r, width: 2 * r, height: 2 * r)) }
            // The teeth: a wide ring, dashed.
            c.stroke(ring(5.6), with: ink, style: StrokeStyle(lineWidth: 2.4, lineCap: .butt, dash: [1.75, 1.77]))
            stroke(ring(4.2), in: c)
            stroke(ring(1.6), in: c)
        }
    }

    /// A meridian from pole to pole, `rx` wide (negative: the left half);
    /// two quarter ellipses as cubics.
    private static func meridian(_ rx: Double) -> Path {
        var p = Path()
        let top = CGPoint(x: 8, y: 1.5), bottom = CGPoint(x: 8, y: 14.5)
        p.move(to: top)
        guard rx != 0 else {
            p.addLine(to: bottom)
            return p
        }
        let r = ToolMotion.radius, kappa = 0.5523
        p.addCurve(to: CGPoint(x: 8 + rx, y: 8), control1: CGPoint(x: 8 + kappa * rx, y: 1.5), control2: CGPoint(x: 8 + rx, y: 8 - kappa * r))
        p.addCurve(to: bottom, control1: CGPoint(x: 8 + rx, y: 8 + kappa * r), control2: CGPoint(x: 8 + kappa * rx, y: 14.5))
        return p
    }

    /// One half of the open book: 1 the right, −1 the left.
    private static func bookHalf(_ side: CGFloat) -> Path {
        func x(_ dx: CGFloat) -> CGFloat { 8 + side * dx }
        var p = Path()
        p.move(to: CGPoint(x: 8, y: 4.2))
        p.addCurve(to: CGPoint(x: x(6.5), y: 3.6), control1: CGPoint(x: x(2), y: 3.2), control2: CGPoint(x: x(4.4), y: 3.1))
        p.addLine(to: CGPoint(x: x(6.5), y: 13))
        p.addCurve(to: CGPoint(x: 8, y: 13.6), control1: CGPoint(x: x(4.4), y: 12.5), control2: CGPoint(x: x(2), y: 12.6))
        p.closeSubpath()
        return p
    }
}
