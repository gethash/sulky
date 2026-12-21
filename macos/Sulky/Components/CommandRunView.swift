import AppKit
import SulkyKit
import SwiftUI

/// A command run on the spine (Transcript README, “Command runs”; board
/// 15i): its head, then the rows that stay under it – every call while it
/// is open, else the ones that never fold away.
struct CommandRunView: View {
    let block: RunBlock
    let trail: TrailLink

    var body: some View {
        let rows = block.rows
        VStack(alignment: .leading, spacing: StepTrail.tight) {
            CommandRunHead(block: block, trailBelow: !rows.isEmpty || trail.goesOn,
                           reach: rows.isEmpty ? StepTrail.reach(after: trail.below) : StepTrail.reach)
            ForEach(Array(zip(rows.indices, rows)), id: \.1.seq) { i, e in
                let last = i == rows.count - 1
                ToolLine(entry: e, trailBelow: !last || trail.goesOn,
                         reach: StepTrail.reach(after: last ? trail.below : StepTrail.tight), opensFailed: true)
            }
        }
        .joinedOnTrail(trail)
    }
}

/// The head row: a chevron in the symbol column, “Ran 4 commands” in
/// `ink`, then in `dim` “· read 3 files · 12 s”, “· 1 failed” in `ink`. A
/// click, ↩ or Space opens and closes it, → opens, ← closes; ⌘C copies its
/// commands, one per line. While the turn runs its clock counts up.
struct CommandRunHead: View {
    let block: RunBlock
    var trailBelow = false
    var reach = StepTrail.reach
    @Environment(\.turnFolds) private var folds
    @FocusState private var focused: Bool

    var body: some View {
        let open = block.open
        HStack(spacing: Space.s2) {
            Image(systemName: open ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .medium))
                .frame(width: StepTrail.column)
                .foregroundStyle(Palette.dim)
                .accessibilityHidden(true)
            // The stack's text is selectable and would take the click.
            headWords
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
        .onCopyCommand { [NSItemProvider(object: block.commands as NSString)] }
        .background(alignment: .topLeading) {
            if trailBelow { TrailLine(path: TrailPath(from: StepTrail.below, beyond: reach)) }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: Self.spoken(block.run, now: Self.now)))
        .accessibilityValue(Text(open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                      : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { toggle(!open) }
        .accessibilityAction(named: open ? Text("Hide Calls", comment: "Transcript: VoiceOver action of an open command run's head")
                                         : Text("Show Calls", comment: "Transcript: VoiceOver action of a folded command run's head")) { toggle(!open) }
        .accessibilityAction(named: Text("Copy Commands", comment: "Transcript: VoiceOver action of a command run's head, copies its commands one per line")) {
            FencedCode.copy(block.commands)
        }
        .accessibilityIdentifier("transcript.commandRun")
    }

    /// The words; a run that works on counts its clock up each second.
    @ViewBuilder private var headWords: some View {
        if block.run.live {
            TimelineView(.periodic(from: .now, by: 1)) { context in
                Self.words(block.run, now: Self.ms(context.date)).text
            }
        } else {
            Self.words(block.run, now: 0).text
        }
    }

    private func toggle(_ open: Bool) {
        folds?.runs[block.key] = open
    }

    static var now: Int { ms(.now) }

    static func ms(_ date: Date) -> Int { Int(date.timeIntervalSince1970 * 1000) }

    /// “Ran 4 commands · read 3 files · 12 s · 1 failed”: the first part in
    /// `ink`, the rest in `dim`, the failures in `ink`.
    static func words(_ run: CommandRun, now: Int) -> TextRuns {
        var runs = TextRuns()
        for (i, p) in run.parts.enumerated() {
            let text = count(p.category, p.count, leads: i == 0)
            runs.add(i == 0 ? text : " · " + text, i == 0 ? Palette.ink : Palette.dim)
        }
        if let ms = run.clock(now: now) {
            runs.add(" · " + CommandFactsText.span(CommandFacts.Span(wholeSecondsOf: ms)), Palette.dim)
        }
        if run.failed > 0 { runs.add(" · " + failed(run.failed), Palette.ink) }
        return runs
    }

    /// “4 commands, 3 files read, 12 seconds, 1 failed”, each part left
    /// out when zero; the state follows as the value.
    static func spoken(_ run: CommandRun, now: Int) -> String {
        var parts = run.parts.map { p -> String in
            p.category == .read ? String(localized: "\(p.count) files read", comment: "Transcript for VoiceOver: a command run's head, the files it read")
                                : TurnFoldRow.count(p.category, p.count)
        }
        if let ms = run.clock(now: now) { parts.append(CommandFactsText.seconds(CommandFacts.Span(wholeSecondsOf: ms).totalSeconds)) }
        if run.failed > 0 { parts.append(failed(run.failed)) }
        return parts.joined(separator: ", ")
    }

    /// One part of the head: commands lead with the verb, “Ran 4 commands”;
    /// reads read “Read 3 files” when they lead, else “read 3 files”.
    static func count(_ category: ToolCategory, _ n: Int, leads: Bool) -> String {
        switch category {
        case .command: String(localized: "Ran \(n) commands", comment: "Transcript: a command run's head, its commands")
        case .read:
            leads ? String(localized: "Read \(n) files", comment: "Transcript: a command run's head with no command, its reads lead")
                  : String(localized: "read \(n) files", comment: "Transcript: a command run's head, the files it read, after its commands")
        default: TurnFoldRow.count(category, n)
        }
    }

    static func failed(_ n: Int) -> String {
        String(localized: "\(n) failed", comment: "Transcript: a command run's head, its failed calls")
    }
}
