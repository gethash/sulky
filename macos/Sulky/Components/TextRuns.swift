import SwiftUI

/// Text in runs of different color and font, as one `Text` (one line that
/// truncates as a whole). Built from an AttributedString so no format key
/// like “%@%@” reaches the string catalog.
struct TextRuns {
    private(set) var value = AttributedString()

    init() {}

    mutating func add(_ s: String, _ color: Color, font: Font? = nil) {
        var run = AttributedString(s)
        run.foregroundColor = color
        if let font { run.font = font }
        value.append(run)
    }

    /// Appends other runs as they are styled.
    mutating func append(_ other: TextRuns) { value.append(other.value) }

    /// `add` for chains: `TextRuns().adding(a, ink).adding(b, dim).text`.
    func adding(_ s: String, _ color: Color, font: Font? = nil) -> TextRuns {
        var copy = self
        copy.add(s, color, font: font)
        return copy
    }

    var text: Text { Text(value) }

    /// The words without their styling (tests, VoiceOver).
    var plain: String { String(value.characters) }
}
