import AppKit
import SulkyKit
import SwiftUI

/// One tool call's output under its row (board 15h): 21 pt in, a 0.5 pt
/// `line-strong` hairline on its left, the text 8 pt after it in SF Mono 12
/// `dim`, never wrapped – a long line scrolls sideways, like fenced code.
/// It shows the last ten lines (`ToolOutputSlice`); one `meta` line on top
/// says what is cut and opens the rest in place, with no inner scroller.
/// The text is selectable; Copy in the top corner, while the pointer is
/// over the block, copies the whole kept output.
struct ToolOutputBlock: View {
    let output: String
    let cut: Int
    /// Every kept line shows (Show all was clicked).
    var all = false
    var showAll: () -> Void = {}
    @State private var hovering = false
    @State private var showAllHover = false
    @State private var copied = false

    var body: some View {
        let slice = ToolOutputSlice(output, cut: cut, all: all)
        VStack(alignment: .leading, spacing: 2) {
            if slice.hasHead { head(slice) }
            SideScroll {
                Text(linked(autolinked(AttributedString(slice.text))))
                    .font(.style(.code))
                    .lineSpacing(TypeStyle.code.lineSpacing)
                    .foregroundStyle(Palette.dim)
                    .fixedSize()
                    .textSelection(.enabled)
            }
            // The label on the container, never on the selectable Text:
            // AppKit backs that, and a label set on it overflowed the
            // stack (see the message row in `TranscriptBlockView`).
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("Output, \(slice.lines.count) of \(slice.total) lines", comment: "Transcript for VoiceOver: an open tool output block, the lines shown of those kept"))
            .accessibilityValue(Text(verbatim: slice.text))
        }
        .padding(.leading, Space.s2)
        .overlay(alignment: .leading) { Hairline() }
        .overlay(alignment: .topTrailing) {
            if hovering || copied { copyButton }
        }
        .onHover { hovering = $0 }
        .padding(.leading, StepTrail.indent)
        .frame(maxWidth: .infinity, alignment: .leading)
        .modifier(LinkClicks())
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("transcript.toolOutput")
    }

    /// “… 160 lines cut · Show all 200 lines”, either part alone.
    private func head(_ slice: ToolOutputSlice) -> some View {
        HStack(spacing: 0) {
            if slice.cut > 0 {
                Text("… \(slice.cut) lines cut", comment: "Transcript: a tool's output block, the lines the daemon left out above")
                    .foregroundStyle(Palette.dim)
            }
            if slice.hidden > 0 {
                if slice.cut > 0 { Text(verbatim: " · ").foregroundStyle(Palette.dim) }
                Button(action: showAll) {
                    Text("Show all \(slice.total) lines", comment: "Transcript: a tool's output block, opens the kept lines above the last ten")
                        .foregroundStyle(showAllHover ? Palette.ink : Palette.dim)
                }
                .buttonStyle(.plain)
                .onHover { showAllHover = $0 }
                .accessibilityIdentifier("transcript.toolOutput.showAll")
            }
        }
        .font(.style(.meta))
        .lineLimit(1)
    }

    private var copyButton: some View {
        Button(action: copy) {
            Group {
                if copied {
                    Text("Copied", comment: "Code block in the transcript: its code is on the clipboard")
                } else {
                    Text("Copy")
                }
            }
            .font(.style(.meta))
            .foregroundStyle(Palette.ink)
            .padding(.horizontal, Space.s1)
            .background(Palette.window, in: RoundedRectangle(cornerRadius: Radius.key))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("transcript.toolOutput.copy")
    }

    private func copy() {
        FencedCode.copy(output)
        copied = true
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            copied = false
        }
    }
}

/// The block's left edge: 0.5 pt `line-strong`, top to bottom.
private struct Hairline: View {
    var body: some View {
        Rectangle().fill(Palette.lineStrong).frame(width: 0.5)
            .frame(maxHeight: .infinity)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

/// A tool row's copying: its context menu (Copy Command, Copy Output –
/// dimmed when the call has no output), the same as VoiceOver actions, ⌘C
/// while the row has focus; the focused row on `fill-1`, 3 pt beyond its
/// edges, the visible target of → and ⌘C.
struct ToolRowCopy: ViewModifier {
    let command: String
    let focused: Bool
    let hasOutput: Bool
    let copyOutput: () -> Void

    func body(content: Content) -> some View {
        content
            .background {
                if focused {
                    RoundedRectangle(cornerRadius: Radius.row).fill(Palette.fill1).padding(-3)
                }
            }
            .onCopyCommand { [NSItemProvider(object: command as NSString)] }
            .contextMenu {
                Button { FencedCode.copy(command) } label: { Text("Copy Command", comment: "Transcript: a tool row's menu, copies the whole command or title") }
                Button(action: copyOutput) { Text("Copy Output", comment: "Transcript: a tool row's menu, copies the call's whole kept output") }
                    .disabled(!hasOutput)
            }
            .accessibilityAction(named: Text("Copy Command", comment: "Transcript: a tool row's menu, copies the whole command or title")) { FencedCode.copy(command) }
            .accessibilityActions {
                if hasOutput {
                    Button(action: copyOutput) { Text("Copy Output", comment: "Transcript: a tool row's menu, copies the call's whole kept output") }
                }
            }
    }
}
