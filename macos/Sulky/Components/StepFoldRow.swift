import SulkyKit
import SwiftUI

/// A finished step of the running turn folded into one node (StepTrail;
/// board 307): a chevron in the symbol column, then the step's calls in
/// the Worked fold's words, all in `dim` – “1 edit +4 −1 · 1 command ·
/// 1 subagent · 1m 4s · 1 failed”. A click, ↩ or Space opens and closes
/// it, → opens, ← closes; an opened step stays open for the session. The
/// height change takes 0.2 s, none under Reduce Motion.
struct StepFoldRow: View {
    let fold: StepFold
    @Environment(\.turnFolds) private var folds
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @FocusState private var focused: Bool

    var body: some View {
        let open = fold.open
        let hint = open ? Text("Hide Calls", comment: "Transcript: VoiceOver action of an open command run's head")
                        : Text("Show Calls", comment: "Transcript: VoiceOver action of a folded command run's head")
        HStack(spacing: Space.s2) {
            Image(systemName: open ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .medium))
                .frame(width: StepTrail.column)
                .foregroundStyle(Palette.dim)
                .accessibilityHidden(true)
            // The stack's text is selectable and would take the click.
            Self.words(fold).text
                .lineLimit(1)
                .truncationMode(.tail)
                .textSelection(.disabled)
        }
        .frame(minHeight: StepTrail.row)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background {
            if focused { RoundedRectangle(cornerRadius: Radius.row).fill(Palette.fill1).padding(-3) }
        }
        .contentShape(Rectangle())
        .onTapGesture { toggle(!open) }
        .help(open ? Text("Hide the calls", comment: "Transcript: the tooltip of an open command run's head")
                   : Text("Show the calls", comment: "Transcript: the tooltip of a folded command run's head"))
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(keys: [.rightArrow, .leftArrow, .return, .space]) { press in
            guard let next = TurnFoldRow.action(press.key, press.modifiers, open: open) else { return .ignored }
            toggle(next)
            return .handled
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: Self.spoken(fold)))
        .accessibilityValue(Text(open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                      : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { toggle(!open) }
        .accessibilityAction(named: hint) { toggle(!open) }
        .accessibilityIdentifier("transcript.stepFold")
    }

    private func toggle(_ open: Bool) {
        guard let folds else { return }
        // Height only, eased out; a snap under Reduce Motion.
        withAnimation(reduceMotion ? nil : .easeOut(duration: 0.2)) { folds.steps[fold.key] = open }
    }

    /// “1 edit +4 −1 · 1 command · 1 subagent · 1m 4s · 1 failed”: in
    /// `dim`, the edits' counts in `add` and `del`.
    static func words(_ f: StepFold) -> TextRuns {
        var runs = TextRuns()
        let s = f.summary
        for (i, p) in s.parts.enumerated() {
            runs.add((i == 0 ? "" : " · ") + TurnFoldRow.count(p.category, p.count), Palette.dim)
            guard p.category == .edit else { continue }
            if s.added > 0 { runs.add(" +\(s.added)", Palette.add) }
            if s.deleted > 0 { runs.add(" −\(s.deleted)", Palette.del) }
        }
        if let ms = f.clockMs { runs.add(" · " + CommandFactsText.span(CommandFacts.Span(ms: ms)), Palette.dim) }
        if f.failed > 0 { runs.add(" · " + CommandRunHead.failed(f.failed), Palette.dim) }
        return runs
    }

    /// “1 edit, 4 lines added, 1 removed, 1 command, 1 minute, 4 seconds,
    /// 1 failed”; the state follows as the value.
    static func spoken(_ f: StepFold) -> String {
        let s = f.summary
        var parts: [String] = []
        for p in s.parts {
            parts.append(TurnFoldRow.count(p.category, p.count))
            if p.category == .edit, s.added + s.deleted > 0 {
                parts.append(String(localized: "\(s.added) lines added, \(s.deleted) removed", comment: "Reference list: VoiceOver for “+6 −4”"))
            }
        }
        if let ms = f.clockMs {
            switch CommandFacts.Span(ms: ms) {
            case .tenths:
                parts.append(Duration.milliseconds(ms).formatted(.units(allowed: [.seconds], width: .wide, fractionalPart: .show(length: 1))))
            case let span:
                parts.append(CommandFactsText.seconds(span.totalSeconds))
            }
        }
        if f.failed > 0 { parts.append(CommandRunHead.failed(f.failed)) }
        return parts.joined(separator: ", ")
    }
}

/// An ended thought in one line (Transcript; board 307): “Thought · ” in
/// `faint`, its first words in italic `dim`, cut at the end, a chevron at
/// the trailing edge. A click or → opens it whole, and it stays open; ←
/// or the chevron closes it. VoiceOver reads it whole either way.
struct ThoughtRow: View {
    let entry: Entry
    @Environment(\.turnFolds) private var folds
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var localOpen = false
    @FocusState private var focused: Bool

    /// What `TurnFolds.thoughts` keeps an opened thought by: its seq and
    /// time, since an earlier run's seqs repeat.
    static func key(_ e: Entry) -> String { "\(e.seq)@\(e.ts)" }

    private var isOpen: Bool { folds.map { $0.thoughts.contains(Self.key(entry)) } ?? localOpen }

    var body: some View {
        let text = ThoughtText.trimmed(entry.text)
        Group {
            if isOpen {
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    Text(linked(InlineMemo.inline(text))).italic().foregroundStyle(Palette.dim)
                        .frame(maxWidth: 660, alignment: .leading)
                        .modifier(LinkClicks())
                    Spacer(minLength: 0)
                    Button { setOpen(false) } label: { chevron("chevron.down") }
                        .buttonStyle(.plain)
                        .help(Text("Show Less", comment: "Transcript: the tooltip and VoiceOver action of an open thought, which folds it to one line"))
                }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    Text(Self.line(text))
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .textSelection(.disabled)
                    Spacer(minLength: 0)
                    chevron("chevron.right")
                }
                .contentShape(Rectangle())
                .onTapGesture { setOpen(true) }
            }
        }
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(keys: [.rightArrow, .leftArrow]) { press in
            guard let next = ToolLine.foldAction(press.key, press.modifiers) else { return .ignored }
            setOpen(next)
            return .handled
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Thought, \(text)", comment: "Transcript for VoiceOver: an agent's thought, read whole"))
        .accessibilityAction(named: isOpen ? Text("Show Less", comment: "Transcript: the tooltip and VoiceOver action of an open thought, which folds it to one line")
                                           : Text("Show All", comment: "Transcript: VoiceOver action of an ended thought, which opens it whole")) {
            setOpen(!isOpen)
        }
        .accessibilityIdentifier("transcript.thought")
    }

    private func chevron(_ name: String) -> some View {
        Image(systemName: name)
            .font(.system(size: 10))
            .frame(width: 10)
            .foregroundStyle(Palette.dim)
            .accessibilityHidden(true)
    }

    private func setOpen(_ on: Bool) {
        withAnimation(reduceMotion ? nil : .easeOut(duration: 0.2)) {
            if let folds {
                if on { folds.thoughts.insert(Self.key(entry)) } else { folds.thoughts.remove(Self.key(entry)) }
            } else {
                localOpen = on
            }
        }
    }

    /// “Thought · ” in `faint`, then the words on one line in italic `dim`
    /// with their inline Markdown.
    static func line(_ text: String) -> AttributedString {
        var head = AttributedString(String(localized: "Thought ·", comment: "Transcript: an ended thought's one line, before its first words") + " ")
        head.foregroundColor = Palette.faint
        let oneLine = text.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }.joined(separator: " ")
        var words = InlineMemo.inline(oneLine)
        words.foregroundColor = Palette.dim
        // Italic, but a code span keeps its mono face.
        for run in words.runs where run.inlinePresentationIntent?.contains(.code) != true {
            words[run.range].font = Font.style(.body).italic()
        }
        head.append(words)
        return head
    }
}
