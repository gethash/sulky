import SwiftUI

/// The empty inbox as a screen of its own: “All caught up”, one sentence,
/// then Working, While you were away and Next as quiet key–value sections.
/// Centred, 500 pt wide; no animation, no color but the dots.
struct CaughtUp: View {
    struct Line: Identifiable {
        let id = UUID()
        var key: String
        var value: String
        var code: String = ""
    }

    var sentence: String
    var working: [Line] = []
    /// “While you were away · since 13:05” (the digest).
    var awaySince: String? = nil
    var away: [Line] = []
    var next: [Line] = []

    var body: some View {
        GeometryReader { proxy in
        ScrollView {
            VStack(alignment: .leading, spacing: Space.s6) {
                VStack(alignment: .leading, spacing: Space.s2) {
                    Text("All caught up", comment: "Caught up: title").font(.style(.display)).foregroundStyle(Palette.ink)
                    Text(verbatim: sentence).foregroundStyle(Palette.dim)
                }
                section(Text("Working", comment: "Caught up section"), working)
                if let awaySince {
                    section(Text("While you were away · since \(awaySince)", comment: "Caught up section"), away, keys: Palette.dim)
                }
                section(Text("Next", comment: "Caught up section"), next, keys: Palette.dim)
            }
            .font(.style(.body))
            .frame(width: 500, alignment: .leading)
            .padding(.vertical, 48)
            // Centred in the content, scrolling when it is taller.
            .frame(maxWidth: .infinity, minHeight: proxy.size.height)
        }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("All caught up. \(sentence)"))
    }

    /// What works now has its names in `ink`; what happened and
    /// what is next stay `dim`.
    @ViewBuilder private func section(_ head: Text, _ lines: [Line], keys: Color = Palette.ink) -> some View {
        if !lines.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                head.font(.style(.section)).foregroundStyle(Palette.dim).padding(.bottom, 6)
                ForEach(lines) { l in
                    HStack(spacing: 10) {
                        Text(verbatim: l.key).foregroundStyle(keys).lineLimit(1)
                        Spacer(minLength: 10)
                        (l.code.isEmpty ? Text(verbatim: l.value).foregroundStyle(Palette.dim)
                            : TextRuns().adding(l.value, Palette.dim).adding(l.code, Palette.dim, font: .style(.code)).text)
                            .lineLimit(1)
                            .monospacedDigit()
                    }
                    .frame(minHeight: 22)
                }
            }
        }
    }
}
