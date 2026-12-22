import AppKit
import SulkyKit
import SwiftUI

/// What an opened execute call shows under its row (Transcript README,
/// “The IN/OUT card”; board 15j): 21 pt in, on `fill-1` like fenced code.
/// IN is the whole command, every line, wrapped; OUT the last ten lines of
/// its output, never wrapped, “Show all n lines” on its head line
/// (`ToolOutputSlice`); then one facts line, “exit 2 · 4.2 s · in web/”.
/// Copy sits in the top corner of the section under the pointer.
struct CommandCard: View {
    let command: String
    /// The kept output; nil while the daemon has not sent it yet.
    let output: (text: String, cut: Int)?
    let facts: CommandFacts
    /// Every kept line shows (Show all was clicked).
    var all = false
    var showAll: () -> Void = {}
    @State private var hoverIn = false
    @State private var hoverOut = false
    @State private var copiedIn = false
    @State private var copiedOut = false
    @State private var showAllHover = false
    @Environment(\.pathDisplay) private var pathDisplay

    /// The facts line's folder at each level of cutting (`PathDisplay`):
    /// short first, then cut in the middle a step at a time.
    private var folderLevels: [String?] {
        guard let folder = facts.folder else { return [nil] }
        let dir = folder.hasSuffix("/") ? String(folder.dropLast()) : folder
        guard let short = pathDisplay.folder(dir) else { return [nil] }
        return PathDisplay.levels(short + "/")
    }

    private func facts(folder: String?) -> CommandFacts {
        var f = facts
        f.folder = folder
        return f
    }

    var body: some View {
        let slice = output.map { ToolOutputSlice($0.text, cut: $0.cut, all: all) }
        VStack(alignment: .leading, spacing: 0) {
            inSection
            if let slice {
                CardRule()
                outSection(slice)
            }
            if !facts.isEmpty {
                CardRule()
                // The folder short, cut further where the line is narrow;
                // VoiceOver reads it whole.
                ViewThatFits(in: .horizontal) {
                    ForEach(folderLevels.indices, id: \.self) { n in
                        CommandFactsText.runs(facts(folder: folderLevels[n])).text.lineLimit(1)
                    }
                }
                    .font(.style(.meta))
                    .lineLimit(1)
                    .padding(.horizontal, Space.s3)
                    .padding(.top, 5).padding(.bottom, 7)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(Text(verbatim: CommandFactsText.spoken(facts)))
                    .accessibilityIdentifier("transcript.command.facts")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        .padding(.leading, StepTrail.indent)
        .padding(.top, 2)
        .modifier(LinkClicks())
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Command", comment: "Transcript for VoiceOver: an opened command's card"))
        .accessibilityAction(named: Text("Copy Command", comment: "Transcript: a tool row's menu, copies the whole command or title")) { FencedCode.copy(command) }
        .accessibilityActions {
            if let output, !output.text.isEmpty {
                Button { FencedCode.copy(output.text) } label: { Text("Copy Output", comment: "Transcript: a tool row's menu, copies the call's whole kept output") }
            }
        }
        .accessibilityIdentifier("transcript.commandCard")
    }

    // MARK: IN

    private var inSection: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("IN", comment: "Transcript: a command card's section head over the command, 11 pt in dim")
                .font(.style(.section)).foregroundStyle(Palette.dim)
                .accessibilityHidden(true)
            // The label on the container, never on the selectable Text (see
            // `ToolOutputBlock`).
            VStack(alignment: .leading, spacing: 0) {
                Text(verbatim: command)
                    .font(.style(.code))
                    .lineSpacing(TypeStyle.code.lineSpacing)
                    .foregroundStyle(Palette.ink)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("Input, \(command)", comment: "Transcript for VoiceOver: an open command card's command"))
        }
        .padding(.horizontal, Space.s3)
        .padding(.top, 5).padding(.bottom, 7)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .topTrailing) {
            if hoverIn || copiedIn { copyButton(copied: copiedIn, id: "transcript.command.copyIn", help: Text("Copy Command", comment: "Transcript: a tool row's menu, copies the whole command or title")) { copy(command, in: true) } }
        }
        .onHover { hoverIn = $0 }
    }

    // MARK: OUT

    private func outSection(_ slice: ToolOutputSlice) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: Space.s2) {
                Text("OUT", comment: "Transcript: a command card's section head over the output, 11 pt in dim")
                    .font(.style(.section)).foregroundStyle(Palette.dim)
                    .accessibilityHidden(true)
                if slice.hasHead { head(slice) }
            }
            if slice.isEmpty {
                Text("no output", comment: "Transcript: a command card whose command printed nothing")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            } else {
                SideScroll {
                    Text(linked(autolinked(AttributedString(slice.text))))
                        .font(.style(.code))
                        .lineSpacing(TypeStyle.code.lineSpacing)
                        .foregroundStyle(Palette.dim)
                        .fixedSize()
                        .textSelection(.enabled)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text("Output, \(slice.lines.count) of \(slice.total) lines", comment: "Transcript for VoiceOver: an open tool output block, the lines shown of those kept"))
                .accessibilityValue(Text(verbatim: slice.text))
            }
        }
        .padding(.horizontal, Space.s3)
        .padding(.top, 5).padding(.bottom, 7)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .topTrailing) {
            if !slice.isEmpty, hoverOut || copiedOut, let output {
                copyButton(copied: copiedOut, id: "transcript.command.copyOut", help: Text("Copy Output", comment: "Transcript: a tool row's menu, copies the call's whole kept output")) { copy(output.text, in: false) }
            }
        }
        .onHover { hoverOut = $0 }
        .accessibilityIdentifier("transcript.toolOutput")
    }

    /// “… 160 lines cut · Show all 200 lines”, either part alone, on OUT's
    /// head line.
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

    // MARK: Copy

    private func copyButton(copied: Bool, id: String, help: Text, action: @escaping () -> Void) -> some View {
        Button(action: action) {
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
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.key))
        }
        .buttonStyle(.plain)
        .padding(.top, 5).padding(.trailing, Space.s3)
        .help(help)
        .accessibilityLabel(help)
        .accessibilityIdentifier(id)
    }

    private func copy(_ text: String, in input: Bool) {
        FencedCode.copy(text)
        if input { copiedIn = true } else { copiedOut = true }
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            if input { copiedIn = false } else { copiedOut = false }
        }
    }
}

/// The card's 0.5 pt `line-strong` rule between its sections.
private struct CardRule: View {
    var body: some View {
        Rectangle().fill(Palette.lineStrong).frame(height: 0.5)
            .padding(.horizontal, Space.s3)
            .accessibilityHidden(true)
    }
}

/// The facts line's words, and the clock's (a command run's head): the
/// numbers in the app's language (as the words, not the region's
/// separator: “4.2 s” beside English words), the words the catalog's.
enum CommandFactsText {
    /// “4.2 s”, “38 s”, “1m 12s”.
    static func span(_ s: CommandFacts.Span) -> String {
        switch s {
        case .tenths(let t): String(localized: "\(t.formatted(.number.precision(.fractionLength(1)).locale(PlanPace.appLocale))) s", comment: "Transcript: a command's time under 10 seconds, “4.2 s”")
        case .seconds(let n): String(localized: "\(n.formatted()) s", comment: "Transcript: a command's or a run's time in seconds, “38 s”")
        case .minutes(let m, let s): String(localized: "\(m)m \(s)s", comment: "Transcript: a command's or a run's time from a minute, “1m 12s”")
        }
    }

    /// “exit 2 · 4.2 s · in web/”: “exit 2” in `ink`, the rest `dim`.
    static func runs(_ f: CommandFacts) -> TextRuns {
        var runs = TextRuns()
        var first = true
        func part(_ s: String, _ color: Color) {
            runs.add((first ? "" : " · ") + s, color)
            first = false
        }
        if let code = f.exit { part(String(localized: "exit \(code)", comment: "Transcript: a command card's facts, its exit code when it is not 0"), Palette.ink) }
        if let span = f.span { part(Self.span(span), Palette.dim) }
        if let folder = f.folder { part(String(localized: "in \(folder)"), Palette.dim) }
        return runs
    }

    /// “Exit 2, 4.2 seconds, in web”, each part left out when unknown.
    static func spoken(_ f: CommandFacts) -> String {
        var parts: [String] = []
        if let code = f.exit { parts.append(String(localized: "Exit \(code)", comment: "Transcript for VoiceOver: a command card's exit code")) }
        if let span = f.span { parts.append(seconds(span.totalSeconds)) }
        if let folder = f.folder {
            let name = folder.hasSuffix("/") ? String(folder.dropLast()) : folder
            parts.append(String(localized: "in \(name)"))
        }
        return parts.joined(separator: ", ")
    }

    /// “12 seconds”, “1 minute, 12 seconds”.
    static func seconds(_ n: Int) -> String {
        Duration.seconds(n).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .wide))
    }
}
