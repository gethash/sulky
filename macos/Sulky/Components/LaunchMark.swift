import SulkyKit
import SwiftUI

/// The main window's pane while the app connects, before its first snapshot:
/// the wordmark `sulky_` as a dot display, 44 pt
/// high and centred, its cursor row blinking with the activity line's rhythm.
/// Lit dots in `ink`, unlit ones at 14 %, the cursor in the logo's orange as in
/// the About window: it is the logo, not “needs you”. Under Reduce Motion the
/// cursor stands lit. One VoiceOver element.
struct LaunchMark: View {
    static let height: CGFloat = 44
    /// The logo's cursor colour (Wordmark.imageset), light and dark.
    private static let cursorLight = Color(red: 0xb8 / 255, green: 0x42 / 255, blue: 0)
    private static let cursorDark = Color(red: 1, green: 0x6a / 255, blue: 0x1a / 255)

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Group {
            if reduceMotion {
                display(cursor: true)
            } else {
                TimelineView(.periodic(from: .now, by: ActivityDisplayMotion.blink)) { context in
                    display(cursor: ConnectionGrace.cursorVisible(at: context.date.timeIntervalSinceReferenceDate, reduceMotion: false))
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement()
        .accessibilityLabel(Text("connecting to the daemon…"))
        .accessibilityIdentifier("launch.mark")
    }

    private func display(cursor: Bool) -> some View {
        Canvas { ctx, _ in
            let g = DotGrid.wordmark(height: Self.height), r = DotGrid.wordmarkDot(height: Self.height)
            func dot(_ p: CGPoint) -> CGRect { CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r) }
            var lit = Path(), unlit = Path(), cursorRow = Path()
            for cell in 0..<6 {
                let on = cell < DotMark.wordmark.count ? Set(DotMark.wordmark[cell].map { $0.column * 8 + $0.row }) : []
                let curs = cell == 5 ? Set(DotMark.cursor.map { $0.column * 8 + $0.row }) : []
                for column in 0..<DotMark.columns {
                    for row in 0..<DotMark.rows {
                        let rect = dot(g.center(cell: cell, column: column, row: row))
                        let key = column * 8 + row
                        if on.contains(key) {
                            lit.addEllipse(in: rect)
                        } else if curs.contains(key) && cursor {
                            cursorRow.addEllipse(in: rect)
                        } else {
                            unlit.addEllipse(in: rect)
                        }
                    }
                }
            }
            ctx.fill(unlit, with: .color(Palette.ink.opacity(ActivityDisplayMotion.unlit)))
            ctx.fill(lit, with: .color(Palette.ink))
            ctx.fill(cursorRow, with: .color(scheme == .dark ? Self.cursorDark : Self.cursorLight))
        }
        .frame(width: DotGrid.wordmarkSize(height: Self.height).width, height: Self.height)
        .accessibilityHidden(true)
    }
}
