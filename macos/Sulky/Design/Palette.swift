import AppKit
import SwiftUI

// The hand-written side of the design tokens: how a text style becomes a font
// and a line height, the density, and motion. The tokens themselves are
// generated (Tokens.swift).

extension TypeStyle {
    var font: Font {
        mono ? .system(size: size, weight: weight, design: .monospaced) : .system(size: size, weight: weight)
    }

    /// Extra space between lines so wrapped text keeps the token's line
    /// height (SwiftUI uses the font's own, a little tighter).
    var lineSpacing: CGFloat {
        let f = mono ? NSFont.monospacedSystemFont(ofSize: size, weight: .regular) : NSFont.systemFont(ofSize: size)
        let natural = f.ascender - f.descender + f.leading
        return max(0, lineHeight - natural)
    }
}

extension Font {
    /// A text style of the design system as a font.
    static func style(_ s: TypeStyle) -> Font { s.font }
}

/// Row heights per density. There is no setting of its own: the sidebar
/// follows System Settings › Appearance › Sidebar icon size, as Finder and
/// Mail do (Small is compact; Medium and Large are regular).
enum Density: String, CaseIterable, Sendable {
    case regular, compact

    init(_ size: SidebarRowSize) { self = size == .small ? .compact : .regular }

    var oneLine: CGFloat { self == .compact ? Layout.row1Compact : Layout.row1Regular }
    var twoLine: CGFloat { self == .compact ? Layout.row2Compact : Layout.row2Regular }
}

/// Motion is functional and short; none under Reduce Motion.
enum Motion {
    static let duration: Double = 0.15
    /// The activity line's cursor: on and off every 0.6 s while output
    /// arrives, still after 3 s of silence.
    static let blink: Double = 0.6
    static let quietAfter: Double = 3

    static func animation(reduced: Bool) -> Animation? {
        reduced ? nil : .easeOut(duration: duration)
    }
}

extension Layout {
    /// The dot of terminals, results and the daemon line.
    static let smallDot: CGFloat = 6
    /// The context gauge's bar height.
    static let gaugeH: CGFloat = 4
    /// The context ring's stroke.
    static let ringStroke: CGFloat = 2.5
    /// The files sidebar's lens grid: surfaces (the lens control, a tool
    /// row, a row's fill) sit this far from both column edges.
    static let lensSurface: CGFloat = 8
    /// The files sidebar's lens grid: text starts and trailing content
    /// ends this far from the column edges.
    static let lensText: CGFloat = 16
}
