import AppKit
import SwiftUI
import Testing
@testable import Sulky

/// The grounds of a diff line and of its changed words: in every
/// appearance the words stand out from the line they sit on (the dark
/// `add-strong` once sat on `add-bg` at a CIE76 distance of 13 where
/// `del-strong` had 18, and the word marks on the + side vanished), and the
/// code's dim text stays readable on them.
@MainActor
struct DiffColorsTests {
    private func rgb(_ color: Color, _ appearance: NSAppearance.Name) -> (r: Double, g: Double, b: Double) {
        var out = (r: 0.0, g: 0.0, b: 0.0)
        NSAppearance(named: appearance)?.performAsCurrentDrawingAppearance {
            let c = NSColor(color).usingColorSpace(.sRGB) ?? .black
            func lin(_ v: CGFloat) -> Double { v <= 0.04045 ? Double(v) / 12.92 : pow((Double(v) + 0.055) / 1.055, 2.4) }
            out = (lin(c.redComponent), lin(c.greenComponent), lin(c.blueComponent))
        }
        return out
    }

    private func luminance(_ c: (r: Double, g: Double, b: Double)) -> Double { 0.2126 * c.r + 0.7152 * c.g + 0.0722 * c.b }

    private func contrast(_ a: Color, _ b: Color, _ appearance: NSAppearance.Name) -> Double {
        let x = luminance(rgb(a, appearance)), y = luminance(rgb(b, appearance))
        return (max(x, y) + 0.05) / (min(x, y) + 0.05)
    }

    /// CIE76 distance in Lab: a hue and saturation step counts, which the
    /// contrast ratio (luminance only) cannot see between two greens.
    private func distance(_ a: Color, _ b: Color, _ appearance: NSAppearance.Name) -> Double {
        func lab(_ c: (r: Double, g: Double, b: Double)) -> [Double] {
            let x = (0.4124 * c.r + 0.3576 * c.g + 0.1805 * c.b) / 0.95047
            let y = 0.2126 * c.r + 0.7152 * c.g + 0.0722 * c.b
            let z = (0.0193 * c.r + 0.1192 * c.g + 0.9505 * c.b) / 1.08883
            func f(_ t: Double) -> Double { t > 0.008856 ? cbrt(t) : 7.787 * t + 16.0 / 116 }
            return [116 * f(y) - 16, 500 * (f(x) - f(y)), 200 * (f(y) - f(z))]
        }
        let p = lab(rgb(a, appearance)), q = lab(rgb(b, appearance))
        return sqrt(zip(p, q).map { ($0 - $1) * ($0 - $1) }.reduce(0, +))
    }

    @Test func changedWordsStandOutOfTheirLine() {
        // Light's steps are lighter ground on lighter ground (distances 18
        // and 8); dark has to carry the weight by hue and saturation.
        for (appearance, least) in [(NSAppearance.Name.aqua, 8.0), (.darkAqua, 15.0)] {
            #expect(distance(Palette.addStrong, Palette.addBg, appearance) >= least, "add-strong on add-bg in \(appearance.rawValue)")
            #expect(distance(Palette.delStrong, Palette.delBg, appearance) >= least, "del-strong on del-bg in \(appearance.rawValue)")
        }
    }

    @Test func dimCodeStaysReadableOnTheChangedWords() {
        for appearance in [NSAppearance.Name.aqua, .darkAqua] {
            #expect(contrast(Palette.dim, Palette.addStrong, appearance) >= 4.5, "dim on add-strong in \(appearance.rawValue)")
            #expect(contrast(Palette.dim, Palette.delStrong, appearance) >= 4.5, "dim on del-strong in \(appearance.rawValue)")
        }
    }
}
