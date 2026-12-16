import SwiftUI

/// The outcome of the last action: one line at the bottom of the content
/// area. A 6 pt dot (green worked, red failed; a hollow gray ring while it
/// is under way) and the statement in words; no glyph, no symbol, never a
/// floating toast.
struct ResultLine: View {
    let message: ResultMessage
    var warning = false
    var action: (title: LocalizedStringResource, perform: () -> Void)? = nil

    var body: some View {
        HStack(spacing: Space.s2) {
            if message.busy {
                // Under way: the idle dot's ring, not a spinner.
                Dot(color: Palette.gray, hollow: true)
            } else {
                Dot(color: warning || message.warns ? Palette.yellow : message.ok ? Palette.ok : Palette.red)
            }
            statement.adding(message.ref.isEmpty ? "" : " · " + message.ref, Palette.dim).text
                .font(.style(.body))
                .lineLimit(warning ? nil : 1)
                .truncationMode(.middle)
                .textSelection(.enabled)
            Spacer(minLength: 0)
            if let action {
                Button { action.perform() } label: { Text(action.title) }
                    .controlSize(.small)
            } else if let a = message.action {
                Button { a.perform() } label: { Text(a.title) }
                    .controlSize(.small)
            }
        }
        .padding(.horizontal, Space.s6)
        .frame(minHeight: Layout.row1Regular)
        .background(Palette.window)
        .overlay(alignment: .top) { Rectangle().fill(Palette.line).frame(height: 0.5) }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(spoken)
    }

    private var spoken: Text {
        if message.busy { return Text(verbatim: message.text) }
        if warning { return Text("Warning: \(message.text)", comment: "VoiceOver: a warning from starting a session") }
        return message.ok ? Text("Done: \(message.text)") : Text("Failed: \(message.text)")
    }

    /// The statement with its code part (a command) in SF Mono.
    private var statement: TextRuns {
        guard !message.code.isEmpty, let r = message.text.range(of: message.code) else {
            return TextRuns().adding(message.text, Palette.ink)
        }
        return TextRuns().adding(String(message.text[..<r.lowerBound]), Palette.ink)
            .adding(message.code, Palette.ink, font: .style(.code))
            .adding(String(message.text[r.upperBound...]), Palette.ink)
    }
}
