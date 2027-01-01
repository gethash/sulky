import SulkyKit
import SwiftUI
import Synchronization

/// Which finished turns the person opened or closed, by `TurnFold.key`:
/// kept per session, so a turn keeps its fold when the lazy list rebuilds
/// it. The blocks themselves (`TranscriptBlock`, `StepTrail`) are Core's.
@MainActor @Observable final class TurnFolds {
    var open: [String: Bool] = [:]
    /// The command runs the person opened or closed (board 305), by
    /// `RunBlock.key`: a call being read never moves while its run grows.
    var runs: [String: Bool] = [:]
    /// The steps of the running turn the person opened or closed (board
    /// 15k), by `StepFold.key`: an opened step stays open for the session.
    var steps: [String: Bool] = [:]
    /// The ended thoughts the person opened whole (`ThoughtRow.key`).
    var thoughts: Set<String> = []

    /// Opens the fold that hides `seq` (a search hit), if one does: a
    /// finished turn's, a step's, then the command run that holds it.
    func reveal(_ seq: Int, in blocks: [TranscriptBlock]) {
        for case .fold(let f, _) in blocks where !f.open && f.hidden.contains(seq) { open[f.key] = true }
        for case .step(let s, _) in blocks where !s.open && s.hidden.contains(seq) { steps[s.key] = true }
        for case .run(let r, _) in blocks where !r.open && r.run.hidden.contains(seq) { runs[r.key] = true }
    }
}

/// One segment of the trail: from `from` (below the top) to `beyond` past
/// the bottom, or to `to` when given.
nonisolated struct TrailPath: Shape {
    var x = StepTrail.x
    var from: CGFloat
    var beyond: CGFloat = StepTrail.reach
    var to: CGFloat?

    func path(in r: CGRect) -> Path {
        var p = Path()
        p.move(to: CGPoint(x: x, y: from))
        p.addLine(to: CGPoint(x: x, y: to ?? r.height + beyond))
        return p
    }
}

/// “linear: the page is done”: the page an MCP server asked for reported
/// back (board 319), a green dot like a finished step.
struct PageDoneRow: View {
    let who: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Dot(color: Palette.green)
            Text("\(who): the page is done", comment: "Transcript: an MCP server's page was finished (a sign-in); %@ is the server")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
            Spacer(minLength: 0)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("transcript.pageDone")
    }
}

/// What a question's lines need beyond their text (board 319): who asked
/// (by the request's seq), the opened pages that reported done, and the
/// session's harness, which names Claude Code's own questions.
struct QuestionLines: Equatable {
    var askers: [Int: QuestionAsker] = [:]
    var finished: Set<Int> = []
    var harness = ""
}

/// The hairline itself: `line-strong` (its -hc value under Increase
/// Contrast), 1 px, never coloured by state, never moving, not read.
struct TrailLine: View {
    let path: TrailPath
    @Environment(\.displayScale) private var scale

    var body: some View {
        path.stroke(Palette.lineStrong, lineWidth: 1 / max(scale, 1))
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

extension View {
    /// A node that goes on the spine above stands its gap under it.
    func joinedOnTrail(_ trail: TrailLink) -> some View {
        padding(.top, trail.joined ? trail.above - StepTrail.blockGap : 0)
    }

    /// The node's segment of the spine, down to the next node's mark.
    func spineBelow(_ trail: TrailLink) -> some View {
        background(alignment: .topLeading) {
            if trail.goesOn { TrailLine(path: TrailPath(from: StepTrail.below, beyond: StepTrail.reach(after: trail.below))) }
        }
    }
}

/// A node with words beside it (the agent's text, a thought, an error):
/// its mark in the symbol column on the words' first line, the words 21 pt
/// in.
struct SpineRow<Mark: View, Content: View>: View {
    let trail: TrailLink
    @ViewBuilder var mark: Mark
    @ViewBuilder var content: Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: StepTrail.indent - StepTrail.column) {
            mark
                .frame(width: StepTrail.column, height: StepTrail.row)
                // The mark's centre on the first line's middle.
                .alignmentGuide(.firstTextBaseline) { _ in StepTrail.row / 2 + 4 }
            content
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .spineBelow(trail)
        .joinedOnTrail(trail)
    }
}

/// A search hit's block on `fill-2`; the layout stays.
struct HitMark: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        content
            .padding(.vertical, Space.s1)
            .padding(.horizontal, Space.s2)
            .background(on ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
            .padding(.vertical, -Space.s1)
            .padding(.horizontal, -Space.s2)
            .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// One block of the transcript, as the Transcript component describes it.
struct TranscriptBlockView: View {
    @Environment(\.turnFacts) private var turnFacts
    @Environment(\.markdownMemo) private var markdownMemo
    @Environment(\.streamingMessage) private var streamingMessage
    @Environment(\.streamingThought) private var streamingThought
    @Environment(\.readPlan) private var readPlan
    @Environment(\.startWarnings) private var startWarnings
    let block: TranscriptBlock
    /// A search hit's matched words, underlined in your prompt or the
    /// agent's words.
    var marks: [String] = []

    var body: some View {
        switch block {
        case .prompt(let e) where e.from != nil:
            // A prompt another workspace's agent sent: a quiet block on the
            // leading side, never your bubble.
            let from = e.from ?? EntryFrom()
            let title = from.title.isEmpty ? shortName(from.workspace) : from.title
            VStack(alignment: .leading, spacing: 4) {
                Self.fromHead(title: title, ts: e.ts)
                Text(linked(underlined(autolinked(AttributedString(e.text)), marks)))
                    .foregroundStyle(Palette.ink)
                    .textSelection(.enabled)
                    .modifier(LinkClicks())
                if !e.attachments.isEmpty {
                    Text(verbatim: e.attachments.joined(separator: " · ")).font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
            .padding(.vertical, Space.s2)
            .padding(.horizontal, Space.s3)
            .frame(maxWidth: 660, alignment: .leading)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text("Prompt from the agent in \(title): \(e.text)", comment: "Transcript for VoiceOver: a prompt another workspace's agent sent"))
            .accessibilityIdentifier("transcript.agentPrompt")
        case .prompt(let e):
            VStack(alignment: .trailing, spacing: 4) {
                Text(linked(underlined(autolinked(AttributedString(e.text)), marks)))
                    .foregroundStyle(Palette.ink)
                    .modifier(LinkClicks())
                    .padding(.vertical, Space.s2)
                    .padding(.horizontal, Space.s3)
                    .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.panel))
                if !e.attachments.isEmpty {
                    Text(verbatim: e.attachments.joined(separator: " · ")).font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
            .containerRelativeFrame(.horizontal, alignment: .trailing) { w, _ in w * 0.72 }
            .frame(maxWidth: .infinity, alignment: .trailing)
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text("You: \(e.text)"))
        case .message(let e, let trail):
            // The agent's words: a 5 pt `ink` dot on the spine; text,
            // tables and fenced code (MessageBody), the sources it ends in
            // as chips below (`SourceChips`).
            // While it streams its sources are cut before they complete;
            // the chips show once there is one.
            let cited = CitedText.split(e.text, streaming: streamingMessage == e.seq, seq: e.seq)
            let sources = cited?.sources ?? []
            let blocks = cited?.body ?? markdownMemo?.blocks(e) ?? messageBlocks(e.text)
            // A message more calls follow (interim) reads quieter: `dim`
            // words, a `faint` dot; the answer stays `ink`.
            SpineRow(trail: trail) {
                Dot(color: trail.interim ? Palette.faint : Palette.ink, size: 5)
            } content: {
                VStack(alignment: .leading, spacing: Space.s2) {
                    if !blocks.isEmpty {
                        MessageBody(blocks: blocks, marks: marks, message: e.text, entry: e.seq, quiet: trail.interim)
                            .frame(maxWidth: 660, alignment: .leading)
                    }
                    if !sources.isEmpty { SourceChips(sources: sources).frame(maxWidth: 660, alignment: .leading) }
                }
            }
            // The label on the row, not on the Text: the transcript's text
            // is selectable, so AppKit backs the Text, and SwiftUI then
            // resolves a label set on it by asking AppKit, which asks the
            // label again – an accessibility client's first read of it
            // (XCUITest, VoiceOver) overflowed the stack. With sources the
            // row contains its children, so each source is a link.
            .accessibilityElement(children: sources.isEmpty ? .ignore : .contain)
            .accessibilityLabel(Text("Agent: \(e.text)"))
            .modifier(CodeCopyActions(blocks: blocks, message: e.text))
        case .thought(let e, let trail):
            // A thought: a hollow `faint` ring, the words in italic `dim`,
            // their inline Markdown (a Codex heading's bold) rendered; three
            // lines while it streams, one once it ended.
            SpineRow(trail: trail) {
                Circle().strokeBorder(Palette.faint, lineWidth: 1.2).frame(width: 7, height: 7).accessibilityHidden(true)
            } content: {
                if streamingThought == e.seq {
                    Text(linked(InlineMemo.inline(ThoughtText.trimmed(e.text)))).italic().foregroundStyle(Palette.dim).lineLimit(3)
                        .frame(maxWidth: 660, alignment: .leading)
                        .modifier(LinkClicks())
                } else {
                    ThoughtRow(entry: e)
                }
            }
        case .step(let fold, let trail):
            StepFoldRow(fold: fold)
                .spineBelow(trail)
                .joinedOnTrail(trail)
        case .tools(let es, let trail):
            toolRows(es, trail: trail, opensFailed: true)
        case .kept(let es, let trail):
            // A finished turn folded: its failed rows stay closed rows.
            toolRows(es, trail: trail, opensFailed: false)
        case .run(let run, let trail):
            CommandRunView(block: run, trail: trail)
        case .subagent(let spawn, let children, let ended, let trail):
            SubagentBranch(spawn: spawn, children: children, ended: ended, trailBelow: trail.goesOn,
                           reach: StepTrail.reach(after: trail.below))
                .joinedOnTrail(trail)
        case .turnEnd(let e, let seconds, let trail):
            TurnDivider(entry: e, text: turnEnd(stripGlyph(e.text), seconds, number: turnFacts[e.seq]?.number), fact: turnFacts[e.seq])
                .joinedOnTrail(trail)
        case .error(let e, let trail):
            SpineRow(trail: trail) {
                Dot(color: Palette.red)
            } content: {
                Text("Error · \(stripGlyph(e.text))", comment: "Transcript: an error entry").foregroundStyle(Palette.ink)
            }
        case .fold(let fold, let trail):
            TurnFoldRow(fold: fold)
                .spineBelow(trail)
                .joinedOnTrail(trail)
        case .activity:
            // The transcript draws the activity line itself (`ActivityRow`).
            EmptyView()
        case .plan(let item, let trail):
            // The plan line: a node on the turn's spine, folding open in place.
            PlanList(entries: [], markdown: item.markdown, outcome: item.outcome,
                     read: item.canRead && readPlan != nil ? { readPlan?(()) } : nil)
                .spineBelow(trail)
                .joinedOnTrail(trail)
                .accessibilityIdentifier("transcript.plan")
        case .other(let e):
            if !StartWarnings.lines(of: e, known: startWarnings).isEmpty {
                StartWarningRow(text: stripGlyph(e.text))
            } else if e.kind == "system", let who = QuestionAsker.pageDoneWho(e.text) {
                PageDoneRow(who: who)
            } else {
                Text(verbatim: stripGlyph(e.text)).font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
    }

    private func toolRows(_ es: [Entry], trail: TrailLink, opensFailed: Bool) -> some View {
        VStack(alignment: .leading, spacing: StepTrail.tight) {
            ForEach(Array(zip(es.indices, es)), id: \.1.seq) { i, e in
                let last = i == es.count - 1
                ToolLine(entry: e, trailBelow: !last || trail.goesOn,
                         reach: StepTrail.reach(after: last ? trail.below : StepTrail.tight), opensFailed: opensFailed)
            }
        }
        .joinedOnTrail(trail)
    }

    /// “turn ended after 1m 40s”; ACP's other stop reasons in words.
    /// “Prompt from the agent in **Plan the checkout rework** · 14:02”:
    /// the words in `meta`, the title in `ink`.
    static func fromHead(title: String, ts: Int) -> Text {
        let template = String(localized: "Prompt from the agent in %@", comment: "Transcript: a prompt another workspace's agent sent; %@ is that workspace's title")
        let parts = template.components(separatedBy: "%@")
        var runs = TextRuns()
        runs.add(parts.first ?? "", Palette.dim)
        runs.add(title, Palette.ink)
        if parts.count > 1 { runs.add(parts[1...].joined(separator: "%@"), Palette.dim) }
        if ts > 0 { runs.add(" · " + clockTime(unixSeconds: ts / 1000), Palette.dim) }
        return runs.text.font(.style(.meta))
    }

    private func turnEnd(_ reason: String, _ seconds: Int?, number: Int? = nil) -> String {
        let after = seconds.map { " " + String(localized: "after \(Duration.seconds($0).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow)))", comment: "Turn end duration") } ?? ""
        switch reason {
        case "end_turn", "":
            if let number { return String(localized: "turn \(number) ended", comment: "Transcript: the divider after a turn") + after }
            return String(localized: "turn ended", comment: "Transcript") + after
        case "cancelled":
            if let number { return String(localized: "turn \(number) cancelled", comment: "Transcript: the divider after a turn") + after }
            return String(localized: "turn cancelled", comment: "Transcript") + after
        // A run the agent started on its own (a background subagent's).
        case "self-started": return String(localized: "self-started run ended", comment: "Transcript: the end of a run the agent began by itself") + after
        case "max_tokens": return String(localized: "turn ended: output limit", comment: "Transcript")
        case "refusal": return String(localized: "turn ended: the agent refused", comment: "Transcript")
        default: return reason
        }
    }
}

/// A tool call as a quiet line: its kind's symbol and verb in `dim`, the
/// argument in SF Mono `ink`, “+12 −3” in `add`/`del`; a decision or a
/// waiting permission at the end in words. A call with output ends in a
/// chevron: a click or → opens its output block under it (`ToolOutputs`),
/// ⌥⌘O opens every call's. The row is a button, not selectable text (that
/// would take the click): its context menu and ⌘C copy the command.
struct ToolLine: View {
    let entry: Entry
    /// The run goes on below: its trail segment runs from under the symbol
    /// to the next one's, beside the output when it shows.
    var trailBelow = false
    /// How far past its bottom the segment runs: to the next node's mark.
    var reach = StepTrail.reach
    /// A failed command's card opens by itself (board 306) – in the
    /// running turn and under a fold the person opened – unless the person
    /// closed it.
    var opensFailed = false
    @Environment(\.inSubagent) private var inSubagent
    @Environment(\.waitingRequests) private var waitingRequests
    @Environment(\.questionTexts) private var questionTexts
    @Environment(\.questionLines) private var questionLines
    @Environment(\.editHunks) private var editHunks
    @Environment(\.editPatches) private var editPatches
    @Environment(\.editLines) private var editLines
    @Environment(\.modelNames) private var modelNames
    @Environment(\.editFolds) private var editFolds
    @Environment(\.toolOutputs) private var toolOutputs
    @Environment(\.pathDisplay) private var pathDisplay
    @State private var localOpen = false
    @FocusState private var focused: Bool

    @Environment(\.expandToolOutput) private var expandAll

    var body: some View {
        let card = cardOpen
        let block = card ? nil : shownOutput
        VStack(alignment: .leading, spacing: 2) {
            if let patch {
                foldRow
                if patchOpen { EditPatch(patch: patch) }
            } else if toolOutputs != nil {
                outputRow(open: card || block != nil)
            } else {
                toolRow
            }
            // sulky's own tools: a short line of the answer, the prompt it
            // sends or the error under the call (the TUI's).
            if block == nil, !card, let detail = entry.sulkyWords(modelName: { modelNames[$0]?[$1] })?.detail, !detail.isEmpty {
                Text(verbatim: detail).font(.style(.meta)).foregroundStyle(Palette.dim)
                    .lineLimit(1).truncationMode(.tail)
                    .padding(.leading, StepTrail.indent)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityIdentifier("transcript.sulkyDetail")
            }
            if card {
                CommandCard(command: CommandInput.asRun(entry), output: cardOutput, facts: CommandFacts(entry),
                            all: toolOutputs?.showsAll(openKey) ?? false, showAll: { toolOutputs?.showAll(openKey) })
            } else if let block {
                ToolOutputBlock(output: block.text, cut: block.cut, all: toolOutputs?.showsAll(openKey) ?? false,
                                showAll: { toolOutputs?.showAll(openKey) })
            }
        }
        .background(alignment: .topLeading) {
            if trailBelow { TrailLine(path: TrailPath(from: StepTrail.below, beyond: reach)) }
        }
        // A card that opened by itself needs its output.
        .task(id: autoOpen) { if autoOpen { toolOutputs?.ask(entry.toolCallId) } }
    }

    // MARK: Command card

    /// An execute call, opened as the IN/OUT card instead of the plain
    /// output block (sulky's own tools and MCP calls keep theirs).
    private var isCommandCall: Bool {
        entry.kind == "tool_call" && entry.toolKind == "execute" && words == nil && mcpCall == nil && patch == nil
    }

    /// Whether the row has more to show than its line: output, a command
    /// it cannot show whole, a failure.
    private var commandHasMore: Bool {
        CommandInput.hasMore(entry, hasOutput: hasOutput, failed: failed)
    }

    /// What the card's OUT shows: the output; nothing, in words, when the
    /// daemon says the call put out none; nil while it is on its way.
    private var cardOutput: (text: String, cut: Int)? {
        if let o = output { return o }
        if !entry.hasOutput || toolOutputs?.output(entry.toolCallId)?.isEmpty == true { return ("", 0) }
        return nil
    }

    /// A failed command whose card opens by itself.
    private var autoOpen: Bool {
        opensFailed && isCommandCall && failed && toolOutputs?.opensItself(openKey) == true
    }

    /// The card shows: ⌥⌘O, opened by hand, or a failure's own opening –
    /// and the row has something to open.
    private var cardOpen: Bool {
        guard isCommandCall, toolOutputs != nil, commandHasMore else { return false }
        return expandAll || toolOutputs?.isOpen(openKey) == true || autoOpen
    }

    /// The hunks the edit folds open to (EditPatch); nil: it does not fold.
    private var patch: EditHunks.Patch? {
        entry.kind == "tool_call" ? editPatches[entry.toolCallId] : nil
    }

    private var patchOpen: Bool {
        guard patch != nil else { return false }
        return editFolds.map { $0.open.contains(entry.toolCallId) } ?? localOpen
    }

    /// The hunk words after the counts: “· 1 hunk” on an edit that folds
    /// open, “· 2 hunks · d shows them” on one whose lines the patch lacks.
    private var hunkWords: String? {
        if let patch { return EditHunks.count(patch.hunks.count) }
        guard entry.kind == "tool_call", let n = editHunks[entry.toolCallId] else { return nil }
        return EditHunks.words(n)
    }

    /// An edit that folds open (EditPatch): a chevron after its
    /// words; a click or → opens it, ← folds it.
    private var foldRow: some View {
        let open = patchOpen
        return toolRow
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
            .onTapGesture { fold(!open) }
            .help(open ? Text("Fold the hunks", comment: "Transcript: the tooltip and VoiceOver action of an open edit")
                       : Text("Show the hunks", comment: "Transcript: the tooltip and VoiceOver action of a folded edit"))
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(keys: [.rightArrow, .leftArrow]) { press in
                guard let next = Self.foldAction(press.key, press.modifiers) else { return .ignored }
                fold(next)
                return .handled
            }
            .modifier(rowCopy)
            .accessibilityValue(Text(open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                          : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { fold(!open) }
            .accessibilityAction(named: open ? Text("Fold the hunks", comment: "Transcript: the tooltip and VoiceOver action of an open edit")
                                             : Text("Show the hunks", comment: "Transcript: the tooltip and VoiceOver action of a folded edit")) { fold(!open) }
            .accessibilityIdentifier("transcript.editRow")
    }

    private func fold(_ open: Bool) {
        if let editFolds {
            if open { editFolds.open.insert(entry.toolCallId) } else { editFolds.open.remove(entry.toolCallId) }
        } else {
            localOpen = open
        }
    }

    /// → opens an edit, ← folds it; nil: not a fold key.
    static func foldAction(_ key: KeyEquivalent, _ modifiers: EventModifiers) -> Bool? {
        guard modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return nil }
        switch key {
        case .rightArrow: return true
        case .leftArrow: return false
        default: return nil
        }
    }

    // MARK: Output

    /// The row asks the daemon for its call's output: a call's own row
    /// (a permission or decision shares the call's id, and would open it
    /// twice), in a transcript that keeps opened outputs.
    private var fetches: Bool {
        toolOutputs != nil && patch == nil && !entry.toolCallId.isEmpty && ["tool_call", "tool_failed"].contains(entry.kind)
    }

    /// What `ToolOutputs` keeps the row's state by: its call, or for a
    /// permission or decision (whose output is its arguments) the entry.
    private var openKey: String {
        fetches ? entry.toolCallId : "seq:\(entry.seq)"
    }

    /// The output the row's block shows; nil: it has none. ⌥⌘O brings it
    /// with the transcript (`Entry.output`), a row opened by hand fetched
    /// it (`ToolOutputs`); a permission or decision shows what it holds
    /// itself (`localOutput`).
    private var output: (text: String, cut: Int)? {
        if !entry.output.isEmpty { return (entry.output, entry.outputCut) }
        if fetches, let o = toolOutputs?.output(entry.toolCallId), !o.isEmpty { return (o.text, o.cut) }
        return localOutput.map { ($0, 0) }
    }

    /// Whether the row offers its output: what it holds, or what the
    /// daemon says its call put out (`Entry.hasOutput`) before it is
    /// fetched.
    private var hasOutput: Bool {
        output != nil || (fetches && entry.hasOutput && toolOutputs?.output(entry.toolCallId)?.isEmpty != true)
    }

    /// The output when its block shows: ⌥⌘O, or opened by hand.
    private var shownOutput: (text: String, cut: Int)? {
        guard patch == nil, expandAll || toolOutputs?.isOpen(openKey) == true else { return nil }
        return output
    }

    /// An MCP call's arguments as `key: value` lines, never the JSON the
    /// entry holds after its title; a permission's or decision's lines
    /// after its first; nil when nothing. A call's own row shows only what
    /// it put out, never the rest of a multi-line command.
    private var localOutput: String? {
        if let call = mcpCall {
            let lines = call.lines().joined(separator: "\n")
            return lines.isEmpty ? nil : lines
        }
        guard !["tool_call", "tool_failed"].contains(entry.kind) else { return nil }
        let lines = entry.text.components(separatedBy: "\n")
        guard lines.count > 1 else { return nil }
        let rest = lines.dropFirst().joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        return rest.isEmpty ? nil : rest
    }

    private func setOpen(_ on: Bool) {
        toolOutputs?.setOpen(openKey, on)
    }

    /// The row in a transcript that opens outputs: a button with a
    /// chevron when the call has output; focusable everywhere, for ⌘C.
    private func outputRow(open: Bool) -> some View {
        let has = isCommandCall ? commandHasMore : hasOutput
        let hint = open ? Text("Hide Output", comment: "Transcript: the tooltip and VoiceOver action of a tool row whose output shows")
                        : Text("Show Output", comment: "Transcript: the tooltip and VoiceOver action of a tool row with output")
        return toolRow
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
            .onTapGesture { if has { setOpen(!open) } }
            // Selectable text would take the click for itself.
            .textSelection(.disabled)
            .help(has ? hint : Text(verbatim: ""))
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(keys: [.rightArrow, .leftArrow]) { press in
                guard has, let next = Self.foldAction(press.key, press.modifiers) else { return .ignored }
                setOpen(next)
                return .handled
            }
            .modifier(rowCopy)
            .accessibilityValue(has ? Text(open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                                : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")) : Text(verbatim: ""))
            .accessibilityAddTraits(has ? .isButton : [])
            .accessibilityActions {
                if has { Button { setOpen(!open) } label: { hint } }
            }
            .accessibilityIdentifier("transcript.toolRow")
    }

    /// Copy Command and Copy Output in the row's menu and for VoiceOver,
    /// ⌘C while it has focus; the focused row on `fill-1`.
    private var rowCopy: ToolRowCopy {
        ToolRowCopy(command: fullCommand, focused: focused,
                    hasOutput: hasOutput, copyOutput: copyOutput)
    }

    private func copyOutput() {
        if let o = output {
            FencedCode.copy(o.text)
            return
        }
        guard fetches, let toolOutputs else { return }
        let id = entry.toolCallId
        Task { if let text = await toolOutputs.text(id) { FencedCode.copy(text) } }
    }

    /// The whole command or title, not the row's middle cut: a decision's
    /// title, a failure without its leading “failed”, sulky's own tools
    /// and MCP calls in their words.
    var fullCommand: String {
        if let q = questionWords { return q.plain }
        if let w = words { return w.plain }
        if let call = mcpCall { return call.lineWords }
        // As the harness ran it, its leading `cd` included.
        if isCommandCall, !entry.command.isEmpty { return CommandInput.asRun(entry) }
        let text = stripGlyph(entry.text).trimmingCharacters(in: .whitespacesAndNewlines)
        switch entry.kind {
        case "decision": return Self.decision(text)?.title ?? text
        case "tool_failed":
            guard text.lowercased().hasPrefix("failed") else { return text }
            return String(text.dropFirst(6)).trimmingCharacters(in: CharacterSet(charactersIn: ": ").union(.whitespaces))
        default: return text
        }
    }

    private var toolRow: some View {
        let parts = withLines(Self.split(subject))
        return HStack(spacing: Space.s2) {
            // A failure: a red dot beside the words, not a symbol.
            if failed {
                Dot(color: Palette.red).frame(width: 13)
            } else if entry.kind == "permission", inSubagent || waitingRequests.contains(entry.seq) {
                // A call that waits on you carries the approval dot, a
                // subagent's ask always.
                StateDot(state: SessionState.needsApproval).frame(width: 13)
            } else if !isCommand, entry.kind == "decision", Self.decision(entry.text)?.allowed == true {
                Image(systemName: "checkmark.circle")
                    .font(.system(size: 11))
                    .frame(width: 13)
                    .foregroundStyle(Palette.dim)
            } else if questionWords != nil {
                // A question's close: its own symbol (board 317).
                Image(systemName: questionSymbol)
                    .font(.system(size: 11))
                    .frame(width: 13)
                    .foregroundStyle(Palette.dim)
            } else if let glyph = words != nil ? .other : ToolMotion.Kind(toolKind: entry.toolKind) {
                // Drawn, and at work while the call runs.
                ToolGlyph(kind: glyph, running: entry.kind == "tool_call" && ["pending", "in_progress"].contains(entry.toolStatus))
            } else {
                Image(systemName: toolSymbol(entry.toolKind))
                    .font(.system(size: 11))
                    .frame(width: 13)
                    .foregroundStyle(Palette.dim)
            }
            rowWords(parts)
            // After the words: an edit's hunks, or the call's output.
            if patch != nil || (toolOutputs != nil && (isCommandCall ? commandHasMore : output != nil)) {
                Image(systemName: (patch != nil ? patchOpen : isCommandCall ? cardOpen : shownOutput != nil) ? "chevron.down" : "chevron.right")
                    .font(.system(size: 10))
                    .foregroundStyle(Palette.dim)
                    .accessibilityHidden(true)
            }
        }
        .frame(minHeight: StepTrail.row)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: spoken))
    }

    /// The row for VoiceOver; an edit that folds open with its hunks
    /// (“Edit src/cart/tax.ts +12 −3, 1 hunk”, then its state).
    private var spoken: String {
        if let q = questionWords { return q.plain }
        if let w = words { return [w.plain, w.detail].filter { !$0.isEmpty }.joined(separator: ", ") }
        if let call = mcpCall { return [call.lineWords, mcpState].filter { !$0.isEmpty }.joined(separator: " · ") }
        var text = stripGlyph(entry.text)
        if let n = daemonLines {
            text += ", " + String(localized: "\(n.added) lines added, \(n.deleted) removed", comment: "Reference list: VoiceOver for “+6 −4”")
        }
        guard patch != nil, let h = hunkWords else { return text }
        return text + ", " + h
    }

    /// The daemon's counts for an edit whose lines can be named, when its
    /// title has none of its own (`EditHunks.lines`).
    private var daemonLines: EditHunks.Lines? {
        guard entry.kind == "tool_call", let n = editLines[entry.toolCallId] else { return nil }
        let own = ToolCounts.split(entry.text)
        return own.added == nil && own.deleted == nil ? n : nil
    }

    /// The title's parts with the daemon's counts where it has none:
    /// “Edit src/cart/tax.ts +12 −3”, a 0 left out.
    private func withLines(_ p: (verb: String, arg: String, added: String, deleted: String)) -> (verb: String, arg: String, added: String, deleted: String) {
        guard p.added.isEmpty, p.deleted.isEmpty, let n = daemonLines else { return p }
        return (p.verb, p.arg, n.added > 0 ? "+\(n.added)" : "", n.deleted > 0 ? "−\(n.deleted)" : "")
    }

    /// A call of sulky's own tools in words, instead of the harness's
    /// title (“sulky: wait”, “execute”).
    private var words: SulkyWords? { entry.sulkyWords(modelName: { modelNames[$0]?[$1] }) }

    /// Who asked this question entry, from the session's approvals: by the
    /// request's seq, which a permission entry has as its own and a
    /// decision's approval id ends with. The agent's own choice for an
    /// entry no approval is known for (older entries, an older daemon).
    private var asker: QuestionAsker {
        let seq = entry.kind == "permission" ? entry.seq : QuestionAsker.requestSeq(of: entry)
        return questionLines.askers[seq] ?? QuestionAsker(Question())
    }

    /// The SF Symbol of a question's line: a list for a choice, a check for
    /// a confirmation, a globe for a page (board 319).
    private var questionSymbol: String {
        switch asker.kind {
        case .choose: toolSymbol("question")
        case .confirm: "checkmark.circle"
        case .link: "globe"
        }
    }

    /// A question with choices and how it closed (board 317): “Choose
    /// Where should tax be rounded? · waiting for you”, “Chose Per order
    /// · Where should tax be rounded?”, “Skipped · …”, “Withdrawn · …”.
    /// One an MCP server or the harness asks names who first (“linear:
    /// …”); a confirmation reads “Continued · linear: …”, a page “Opened
    /// mcp.linear.app · waiting for the page” until its done line (board 319).
    private var questionWords: (runs: TextRuns, plain: String)? {
        guard entry.toolKind == "question", entry.kind == "permission" || entry.kind == "decision" else { return nil }
        var runs = TextRuns()
        let asker = asker
        let harness = questionLines.harness
        let first = stripGlyph(entry.text.components(separatedBy: "\n").first ?? entry.text)
        if entry.kind == "permission" {
            runs.add(asker.labelWords + " ", Palette.ink)
            runs.add(asker.attributing(asker.subject(question: first), harness: harness), Palette.ink)
            runs.add(" · " + waitingWords, Palette.dim)
            return (runs, runs.plain)
        }
        let (outcome, rest) = asker.outcome(of: first)
        // What it asked: the permission entry's line; without it the
        // decision's own words for a closing that names it, else the
        // message of a confirmation or a page.
        var asked = questionTexts[QuestionAsker.requestSeq(of: entry)] ?? ""
        switch outcome {
        case .declined, .withdrawn, .unanswered: if asked.isEmpty { asked = rest }
        default: if asked.isEmpty { asked = asker.message }
        }
        switch outcome {
        case .chose(let words):
            runs.add(String(localized: "Chose", comment: "Tool line: a question answered") + " ", Palette.dim)
            // A note beside a pick (` · “…”`) in dim, the picks in ink
            // (board 317).
            var left = Substring(words)
            while let open = left.range(of: " · “") {
                runs.add(String(left[..<open.lowerBound]), Palette.ink)
                let close = left[open.upperBound...].range(of: "”")?.upperBound ?? left.endIndex
                runs.add(String(left[open.lowerBound..<close]), Palette.dim)
                left = left[close...]
            }
            runs.add(String(left), Palette.ink)
            if asked == words { asked = "" }
        case .continued:
            runs.add(String(localized: "Continued", comment: "Tool line: a confirmation answered with Continue"), Palette.ink)
        case .opened(let host, let waiting):
            let parts = String(localized: "Opened %@", comment: "Tool line: a page an MCP server asked for was opened; %@ is its host").components(separatedBy: "%@")
            runs.add(parts.first ?? "", Palette.dim)
            runs.add(host, Palette.ink)
            runs.add(parts.count > 1 ? parts[1...].joined(separator: "%@") : "", Palette.dim)
            // The page's own done line takes the waiting away.
            if waiting, !questionLines.finished.contains(entry.seq) {
                runs.add(" · " + String(localized: "waiting for the page", comment: "Tool line: the opened page has not reported that it is done"), Palette.dim)
            }
            return (runs, runs.plain)
        case .declined:
            runs.add(asker.kind == .choose ? String(localized: "Skipped", comment: "Tool line: a question skipped")
                     : String(localized: "Declined", comment: "Tool line: a confirmation or a page to open turned down"), Palette.ink)
        case .withdrawn:
            runs.add(String(localized: "Withdrawn", comment: "Tool line: the agent took its question back"), Palette.ink)
        case .unanswered:
            runs.add(String(localized: "Not answered", comment: "Tool line: a question closed without an answer (a cancelled turn)"), Palette.ink)
        }
        if !asked.isEmpty { runs.add(" · " + asker.attributing(asked, harness: harness), Palette.dim) }
        return (runs, runs.plain)
    }

    /// A permission for an MCP tool, and its decision, in words (subject,
    /// arguments), instead of the harness's title and the JSON after it.
    private var mcpCall: MCPCallWords? { MCPCallWords(call: entry) }

    /// What the MCP call's line says after its words: that it waits, or the
    /// decision's own outcome (“allowed once”, “denied”).
    private var mcpState: String {
        switch entry.kind {
        case "permission": waitingWords
        case "decision": Self.decision(entry.text, by: entry.decidedBy, rule: entry.rule)?.words ?? ""
        default: ""
        }
    }

    private var waitingWords: String {
        inSubagent ? String(localized: "waits for you", comment: "Tool line: a subagent's permission waits")
                   : String(localized: "waiting for you", comment: "Tool line: a permission waits")
    }

    /// “Propose pull request “Builder 2026.12.139” · waiting for you”, or
    /// “Propose pull request · allowed once” for its decision.
    private func mcpLine(_ call: MCPCallWords) -> Text {
        var runs = TextRuns()
        runs.add(call.lineWords, Palette.ink)
        if !mcpState.isEmpty { runs.add(" · " + mcpState, Palette.dim) }
        return runs.text
    }

    private var failed: Bool { entry.kind == "tool_failed" || entry.toolStatus == "failed" }

    /// A command the agent ran: the verb from its status, the whole
    /// command in SF Mono (Transcript README).
    private var isCommand: Bool { entry.toolKind == "execute" && ["tool_call", "tool_failed", "decision", "permission"].contains(entry.kind) }

    typealias Parts = (verb: String, arg: String, added: String, deleted: String)

    /// The row's words at each level of cutting its paths (`PathDisplay`):
    /// the first is the whole row with its paths short, each next one cuts
    /// them a step further. The row shows the first that fits its width.
    private func rowLevels(_ parts: Parts) -> (levels: [Text], shortened: Bool) {
        if let q = questionWords { return ([q.runs.text], false) }
        if let w = words { return ([w.runs.text], false) }
        if let call = mcpCall { return ([mcpLine(call)], false) }
        if isCommand {
            let c = commandShown(parts)
            let commands = pathDisplay.textLevels(c.command)
            let dirs = c.dir.map(PathDisplay.levels) ?? []
            let levels = (0..<max(commands.count, dirs.count, 1)).map { n in
                commandLine(command: commands[min(n, commands.count - 1)], reason: c.reason,
                            dir: dirs.isEmpty ? nil : dirs[min(n, dirs.count - 1)])
            }
            return (levels, c.dir != nil || commands.count > 1 || commands[0] != c.command)
        }
        let args = parts.arg.isEmpty ? [""] : pathDisplay.textLevels(parts.arg)
        return (args.map { line(parts, arg: $0) }, args.count > 1 || args[0] != parts.arg)
    }

    /// The row's words: one level, or the first that fits; the last cuts
    /// in the middle where even it is too wide. A row whose paths or `cd`
    /// it shortened has the full text in its tooltip.
    @ViewBuilder private func rowWords(_ parts: Parts) -> some View {
        let (levels, shortened) = rowLevels(parts)
        if !shortened {
            levels[0].lineLimit(1).truncationMode(.middle)
        } else if levels.count == 1 {
            levels[0].lineLimit(1).truncationMode(.middle).help(Text(verbatim: fullCommand))
        } else {
            ViewThatFits(in: .horizontal) {
                ForEach(levels.indices, id: \.self) { n in
                    levels[n].lineLimit(1).truncationMode(.middle)
                }
            }
            .help(Text(verbatim: fullCommand))
        }
    }

    /// The command a row shows, before any cut: the title's command
    /// without its verb and failure reason, a leading `cd dir &&` taken
    /// off as its folder; else the folder the daemon read for it
    /// (`Entry.cwd`, nil at the workspace root).
    private func commandShown(_ p: Parts) -> (command: String, reason: String, dir: String?) {
        var command = p.arg.isEmpty ? p.verb : (p.verb.hasSuffix("·") ? p.arg : p.verb + " " + p.arg)
        var reason = ""
        if entry.kind == "tool_failed", let r = command.range(of: " – ", options: .backwards) {
            reason = String(command[r.upperBound...])
            command = String(command[..<r.lowerBound])
        }
        for prefix in ["Run ", "Ran ", "Running "] where command.hasPrefix(prefix) { command = String(command.dropFirst(prefix.count)) }
        if let s = PathDisplay.splitCd(command) { return (s.rest, reason, pathDisplay.folder(s.dir)) }
        let dir = entry.kind == "tool_call" && !entry.command.isEmpty ? pathDisplay.folder(entry.cwd) : nil
        return (command, reason, dir)
    }

    /// “Ran npm test search”, “Ran npm run lint · allowed by policy
    /// “lint””, “Ran npm run build · failed – exited 2”; a folder its `cd`
    /// named after it in `faint`, “Ran git log -1 in /tmp/…/bisect”.
    private func commandLine(command: String, reason: String, dir: String?) -> Text {
        var runs = TextRuns()
        let running = entry.kind == "tool_call" && ["pending", "in_progress"].contains(entry.toolStatus)
        let verb = entry.kind == "permission" ? String(localized: "Run", comment: "Tool line: a command that waits for approval")
            : running ? String(localized: "Running", comment: "Tool line: a command that runs")
            : String(localized: "Ran", comment: "Tool line: a command that ran")
        runs.add(verb + " ", Palette.dim)
        runs.add(command, Palette.ink, font: .style(.code))
        if let dir { runs.add(" " + String(localized: "in \(dir)"), Palette.faint) }
        switch entry.kind {
        case "permission":
            runs.add(" · " + (inSubagent ? String(localized: "waits for you", comment: "Tool line: a subagent's permission waits")
                                         : String(localized: "waiting for you", comment: "Tool line: a permission waits")), Palette.dim)
        case "tool_failed":
            runs.add(" · " + String(localized: "failed", comment: "Tool line") + (reason.isEmpty ? "" : " – " + reason), Palette.ink)
        case "decision":
            if let d = Self.decision(entry.text, by: entry.decidedBy, rule: entry.rule) { runs.add(" · " + d.words, Palette.dim) }
        default:
            if failed { runs.add(" · " + String(localized: "failed", comment: "Tool line"), Palette.ink) }
        }
        return runs.text
    }

    private func line(_ p: Parts, arg: String) -> Text {
        var runs = TextRuns()
        runs.add(p.verb, Palette.dim)
        if !arg.isEmpty { runs.add(" " + arg, Palette.ink, font: .style(.code)) }
        if !p.added.isEmpty { runs.add(" " + p.added, Palette.add) }
        if !p.deleted.isEmpty { runs.add(" " + p.deleted, Palette.del) }
        // “Edit src/cart/tax.ts +12 −3 · 1 hunk ›”, or “· 2 hunks ·
        // d shows them” where the patch lacks the lines.
        if let hunkWords { runs.add(" · " + hunkWords, Palette.dim) }
        switch entry.kind {
        case "permission":
            runs.add(" · " + (inSubagent ? String(localized: "waits for you", comment: "Tool line: a subagent's permission waits")
                                         : String(localized: "waiting for you", comment: "Tool line: a permission waits")), Palette.dim)
        case "tool_failed": runs.add(" · " + String(localized: "failed", comment: "Tool line"), Palette.ink)
        case "decision": if let d = Self.decision(entry.text, by: entry.decidedBy, rule: entry.rule) { runs.add(" · " + d.words, Palette.dim) }
        default: break
        }
        return runs.text
    }

    /// The line's subject: a decision's tool title, a failure without its
    /// leading “failed”, else the entry's first line.
    private var subject: String {
        let first = stripGlyph(entry.text.components(separatedBy: "\n").first ?? entry.text)
        switch entry.kind {
        case "decision":
            // The reviewer's “run docker compose up -d db” starts with a
            // capital, like every row's verb.
            let title = Self.decision(first)?.title ?? first
            return entry.decidedBy == "reviewer" && title.hasPrefix("run ") ? "Run " + title.dropFirst(4) : title
        case "tool_failed":
            guard first.lowercased().hasPrefix("failed") else { return first }
            return String(first.dropFirst(6)).trimmingCharacters(in: CharacterSet(charactersIn: ": ").union(.whitespaces))
        default: return first
        }
    }

    /// “allow_once: Run npm test” → the title and the decision in words.
    /// A decision's words: who answered when a rule did (“allowed by
    /// policy “lint””, the rule's pattern when it has no name), else how.
    static func decision(_ text: String, by: String = "", rule: String = "") -> (title: String, words: String, allowed: Bool)? {
        guard let r = text.range(of: ": ") else { return nil }
        let kind = String(text[..<r.lowerBound]), title = String(text[r.upperBound...])
        if by == "reviewer" {
            // The harness's own reviewer (Codex's Guardian Review): no
            // request of sulky's, the risk it named in place of a rule.
            let allowed = kind == Decision.allowOnce || kind == Decision.allowAlways
            let words = allowed ? String(localized: "allowed by the agent's reviewer", comment: "Tool line: the harness's own reviewer let the call run")
                                : String(localized: "denied by the agent's reviewer", comment: "Tool line: the harness's own reviewer stopped the call")
            return (title, rule.isEmpty ? words : words + " · " + String(localized: "risk \(rule)", comment: "Tool line: the risk level the agent's reviewer named"), allowed)
        }
        if by == "policy" {
            switch kind {
            case Decision.allowOnce, Decision.allowAlways:
                return (title, rule.isEmpty ? String(localized: "allowed by policy", comment: "Tool line: a rule allowed it")
                                            : String(localized: "allowed by policy “\(rule)”", comment: "Tool line: the named rule allowed it"), true)
            case Decision.rejectOnce, Decision.rejectAlways:
                return (title, rule.isEmpty ? String(localized: "denied by policy", comment: "Tool line: a rule denied it")
                                            : String(localized: "denied by policy “\(rule)”", comment: "Tool line: the named rule denied it"), false)
            default: break
            }
        }
        switch kind {
        case Decision.allowOnce: return (title, String(localized: "allowed once", comment: "Tool line: a decision"), true)
        case Decision.allowAlways: return (title, String(localized: "always allowed", comment: "Tool line: a decision"), true)
        case Decision.rejectOnce, Decision.rejectAlways: return (title, String(localized: "denied", comment: "Tool line: a decision"), false)
        case "cancelled": return (title, String(localized: "cancelled", comment: "Tool line: the request was cancelled"), false)
        default: return nil
        }
    }

    /// “Edit src/cart/tax.ts +12 −3” → verb, argument, counts. A decision
    /// (“Allowed by policy “lint” · npm run lint”) keeps its words; the part
    /// after the last “ · ” is the command.
    static func split(_ s: String) -> (verb: String, arg: String, added: String, deleted: String) {
        ToolLineParts.split(s)
    }
}

/// A subagent on the trail (SubagentHead): a node with its task
/// and how far it is, no card, one row; its calls hang 21 pt in as an
/// inner trail when opened. Once it ended its report's first line is in
/// the tooltip; only a failed one keeps it under the head, in `ink`, with
/// the failure dot before its facts. A click on the row folds it; a click on the task or ↩ opens its
/// lane beside the transcript (`SubagentLane`) when the daemon named the
/// subagent, Space its Quick Look (`SubagentQuickLook`); while it shows
/// there the head stays closed with “beside →”. ⌘↩ (its lane widened) is
/// routed, not handled here: Allow Once would take it before any view
/// while an approval waits.
struct SubagentBranch: View {
    let spawn: Entry
    let children: [Entry]
    let ended: Bool
    /// The spine goes on after it: the line runs on beside the branch,
    /// `reach` past its bottom.
    var trailBelow = false
    var reach = StepTrail.reach
    @Environment(\.subagentInfo) private var info
    @Environment(\.subagentFolds) private var folds
    @Environment(\.openSubagent) private var openSubagent
    @Environment(\.subagentInLane) private var inLane
    @Environment(\.subagentHeadFocus) private var headFocus
    @State private var localOpen: Bool?
    @State private var quickLook = false
    @FocusState private var focused: Bool

    /// The subagent's id in the API (`Entry.spawns`); empty where the
    /// daemon names none, and then there is no focus to open.
    private var id: String { spawn.spawns }
    /// Folds are the spawn call's: there is one for every branch.
    private var foldKey: String { spawn.toolCallId }
    private var agent: Subagent? { id.isEmpty ? nil : info[id] }
    private var isEnded: Bool { TranscriptBlock.ended(spawn, ended, info) }
    /// Its lane is open beside the transcript.
    private var beside: Bool { !id.isEmpty && id == inLane }

    var body: some View {
        // Folded until the person opens it, also while it runs: several
        // subagents at once (a background one outlives its turn) would
        // bury the agent's own words under their calls. The strip and the
        // lane show what one does now.
        let isOpen = !beside && (folds?.open[foldKey] ?? localOpen ?? false)
        // Its nested spawns already carry a status (`blocks`).
        let inner = isOpen ? TranscriptBlock.blocks(children) : []
        VStack(alignment: .leading, spacing: 0) {
            head(isOpen)
            if isOpen, !inner.isEmpty {
                VStack(alignment: .leading, spacing: StepTrail.blockGap) {
                    ForEach(inner) { TranscriptBlockView(block: $0) }
                }
                .environment(\.inSubagent, true)
                .padding(.leading, StepTrail.indent)
                .padding(.top, Space.s1)
                // The inner trail hangs from the head's lower edge.
                .background(alignment: .topLeading) {
                    if inner.first?.onTrail == true {
                        TrailLine(path: TrailPath(x: StepTrail.indent + StepTrail.x, from: 0, to: StepTrail.reach))
                    }
                }
            } else if !isOpen, isFailed, let report {
                // Only a failure keeps its report's line under the head, in
                // `ink`, so it reads without opening anything; every other
                // ended head is one row (its report in the tooltip, Quick
                // Look and the lane).
                Text(verbatim: report)
                    .foregroundStyle(Palette.ink)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .padding(.leading, StepTrail.indent)
                    .padding(.top, 2)
            }
        }
        .background(alignment: .topLeading) {
            if trailBelow { TrailLine(path: TrailPath(from: StepTrail.below, beyond: reach)) }
        }
    }

    private func head(_ isOpen: Bool) -> some View {
        HStack(spacing: Space.s2) {
            Image(systemName: "rectangle.stack")
                .font(.system(size: 11))
                .frame(width: 13)
                .foregroundStyle(Palette.dim)
            Text("Subagent", comment: "Transcript: a subagent's head").foregroundStyle(Palette.ink)
            Text(verbatim: task)
                .foregroundStyle(Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(Text(verbatim: tooltip))
                .onTapGesture { open() }
            Spacer(minLength: Space.s2)
            if beside { BesideTag() }
            if isFailed { Dot(color: Palette.red, size: Layout.smallDot).accessibilityHidden(true) }
            Text(verbatim: facts)
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
            Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                .font(.system(size: 10))
                .frame(width: 10)
                .foregroundStyle(Palette.dim)
        }
        .frame(minHeight: StepTrail.row)
        .contentShape(Rectangle())
        .onTapGesture { if beside { open() } else { toggle(!isOpen) } }
        // → unfolds, ← folds, ↩ opens the lane, Space a Quick
        // Look.
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        // Where ⌘↩ opens its lane widened (scope `.lane`); a head the lazy
        // list drops gives that up.
        .onChange(of: focused) { _, f in if !id.isEmpty { headFocus?.callAsFunction((id: id, focused: f)) } }
        .onDisappear { if !id.isEmpty { headFocus?.callAsFunction((id: id, focused: false)) } }
        .onKeyPress(keys: [.rightArrow, .leftArrow, .return, .space]) { press in
            switch Self.action(press.key, press.modifiers) {
            case .fold(let open)?: toggle(open)
            case .focus?: guard canOpen else { return .ignored }; open()
            case .quickLook?: guard !id.isEmpty else { return .ignored }; quickLook.toggle()
            case nil: return .ignored
            }
            return .handled
        }
        .subagentQuickLook(id: id, isPresented: $quickLook)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: ([String(localized: "Subagent", comment: "Transcript: a subagent's head"), task, facts]
                + (beside ? [BesideTag.spoken] : [])).joined(separator: ", ")))
        .accessibilityValue(Text(isOpen ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                        : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
        .accessibilityAction(named: Text(isOpen ? String(localized: "Close", comment: "VoiceOver action: fold a subagent") : String(localized: "Open", comment: "VoiceOver action: unfold a subagent"))) { toggle(!isOpen) }
        .accessibilityAction(named: Text("Open Beside", comment: "VoiceOver action: open a subagent in its lane beside the transcript")) { open() }
        .accessibilityAction(named: Text("Quick Look", comment: "VoiceOver action: a subagent's last steps in a popover")) { if !id.isEmpty { quickLook = true } }
    }

    /// What a key on the head does.
    enum HeadAction: Equatable { case fold(Bool), focus, quickLook }

    static func action(_ key: KeyEquivalent, _ modifiers: EventModifiers) -> HeadAction? {
        guard modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return nil }
        switch key {
        case .rightArrow: return .fold(true)
        case .leftArrow: return .fold(false)
        case .return: return .focus
        case .space: return .quickLook
        default: return nil
        }
    }

    private var canOpen: Bool { !id.isEmpty && openSubagent != nil }

    private func open() {
        guard canOpen else { return }
        openSubagent?.callAsFunction(id)
    }

    private func toggle(_ open: Bool) {
        if let folds { folds.open[foldKey] = open } else { localOpen = open }
    }

    private var task: String {
        let t = stripGlyph(spawn.text)
        if !t.isEmpty { return t }
        return agent?.task ?? String(localized: "Subagent", comment: "Transcript: a subagent's head")
    }

    /// “running 2m · 9 tools · 3 files”, from the daemon's numbers, else
    /// counted from its entries.
    private var facts: String {
        if let a = agent { return SubagentWords.headline(a) }
        let status = spawn.agentStatus.isEmpty ? (isEnded ? SubagentStatus.unknown : SubagentStatus.running) : spawn.agentStatus
        let tools = children.filter { ["tool_call", "tool_failed", "permission"].contains($0.kind) && $0.parent == spawn.toolCallId }.count
        let end = isEnded ? (children.last?.ts ?? spawn.ts) : 0
        return SubagentWords.headline(status: status, startedAt: spawn.ts, endedAt: end, tools: tools, files: 0)
    }

    private var isFailed: Bool {
        (agent?.status ?? spawn.agentStatus) == SubagentStatus.failed
    }

    /// The task, and once it ended its report's first line.
    private var tooltip: String {
        guard isEnded, let report else { return task }
        return task + "\n" + report
    }

    /// Its report's first line: the daemon's report, else its last
    /// message.
    private var report: String? {
        let r = agent?.report ?? ""
        let text = r.isEmpty ? (children.last { $0.kind == "message" && $0.parent == spawn.toolCallId }?.text ?? "") : r
        let first = text.split(separator: "\n", omittingEmptySubsequences: true).first.map(String.init) ?? ""
        return first.isEmpty ? nil : first
    }
}

/// “beside →” on `fill-2` before a head's status while its lane is open.
struct BesideTag: View {
    static var spoken: String { String(localized: "shown beside the transcript", comment: "VoiceOver: a subagent's head whose lane is open") }

    var body: some View {
        Text("beside →", comment: "Transcript: a subagent's head whose lane is open beside the transcript")
            .font(.style(.meta))
            .foregroundStyle(Palette.ink)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(Palette.fill2, in: RoundedRectangle(cornerRadius: Radius.key))
            .accessibilityLabel(Text(verbatim: Self.spoken))
            .accessibilityIdentifier("subagent.beside")
    }
}

/// Which subagents the person opened or closed, by id: kept per session,
/// so a branch keeps its state when the lazy list rebuilds it.
@MainActor @Observable final class SubagentFolds {
    var open: [String: Bool] = [:]
}

/// Underlines every occurrence of `words` (ignoring case), a search
/// hit: always in `ink`, never the text's colour – in `dim` words it would
/// read as a link (`linked`).
func underlined(_ text: AttributedString, _ words: [String]) -> AttributedString {
    var a = text
    for w in words where !w.isEmpty {
        var from = a.startIndex
        while from < a.endIndex, let r = a[from...].range(of: w, options: .caseInsensitive) {
            a[r].underlineStyle = Text.LineStyle(pattern: .solid, color: Palette.ink)
            from = r.upperBound
        }
    }
    return a
}

/// Inline Markdown of the agent's words; code spans in SF Mono, bare
/// URLs as links.
func markdown(_ s: String) -> AttributedString {
    let p = Perf.begin("markdown", log: false); defer { Perf.end(p) }
    return markdown(s, code: .style(.code))
}

/// Inline Markdown parsed once per text, for what the body draws again
/// and again without a memo of its own (thoughts); bounded.
@MainActor enum InlineMemo {
    private static var parsed: [String: AttributedString] = [:]
    static let limit = 2000

    static func inline(_ s: String) -> AttributedString {
        if let a = parsed[s] { return a }
        if parsed.count >= limit { parsed = [:] }
        let a = markdown(s)
        parsed[s] = a
        return a
    }
}

/// `markdown` off the main actor: the code font comes in.
nonisolated func markdown(_ s: String, code: Font) -> AttributedString {
    var a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(s)
    for run in a.runs where run.inlinePresentationIntent?.contains(.code) == true {
        a[run.range].font = code
    }
    return autolinked(a)
}

/// The agent's words as blocks (`messageBlocks`: text, tables, fenced
/// code, inline Markdown parsed) by entry, parsed once per text instead
/// of in every body pass (C0: `markdown` per message per pass). Parsing
/// many runs off the main actor: a new session's before its entries show
/// (`prepare`), a refresh's in the background with the words plain until
/// it lands; a few at a time (a streaming message) parse in place, so
/// they never flash plain. Per session (`owner`), bounded.
@Observable final class MarkdownMemo {
    struct Parsed {
        let text: String
        let value: [MessageBlock]
    }

    private(set) var parsed: [Int: Parsed] = [:]
    /// The session the parsed entries belong to.
    @ObservationIgnored private var owner: String?
    /// The messages' texts of the latest `fill`: a batch that lands late
    /// keeps only what is still current.
    @ObservationIgnored private var latest: [Int: String] = [:]
    @ObservationIgnored private var generation = 0
    /// Batches still parsing (tests wait for 0).
    @ObservationIgnored private(set) var pending = 0
    static let limit = 2000
    static let inPlace = 8
    /// Batches parsed off the main actor, started and done, for a test's
    /// diagnosis of a switch that never shows: a batch the pool never ran
    /// against one that never finished.
    nonisolated private static let batches = Mutex((started: 0, done: 0))
    nonisolated static var batchStats: String { batches.withLock { "\($0.started) started, \($0.done) done" } }

    /// The entry's blocks; one plain text block until they are parsed.
    func blocks(_ e: Entry) -> [MessageBlock] {
        if let p = parsed[e.seq], p.text == e.text { return p.value }
        return [.text(AttributedString(e.text))]
    }

    func clear() {
        generation += 1
        latest = [:]
        if !parsed.isEmpty { parsed = [:] }
    }

    /// Parses what `entries` lack: in place when few or `now`, else off
    /// the main actor.
    func fill(_ entries: [Entry], for owner: String? = nil, now: Bool = false) {
        if owner != self.owner {
            self.owner = owner
            clear()
        }
        latest = Self.texts(entries)
        let missing = latest.filter { parsed[$0.key]?.text != $0.value }.map { (seq: $0.key, text: $0.value) }
        guard !missing.isEmpty else { return }
        let code = Font.style(.code)
        if now || missing.count <= Self.inPlace {
            merge(missing.map { ($0.seq, $0.text, messageBlocks($0.text, code: code)) })
            return
        }
        let gen = generation
        pending += 1
        Task { [weak self] in
            let done = await Self.parse(missing, code: code)
            guard let self else { return }
            pending -= 1
            guard generation == gen else { return }
            merge(done)
        }
    }

    /// A new session's messages, parsed off the main actor while the
    /// previous session's transcript stays on screen; the memo changes
    /// owner only when they are done, so the switch shows them parsed.
    func prepare(_ entries: [Entry], for owner: String?) async {
        let texts = Self.texts(entries)
        let known = owner == self.owner ? parsed : [:]
        let missing = texts.filter { known[$0.key]?.text != $0.value }.map { (seq: $0.key, text: $0.value) }
        let gen = generation
        let done = missing.isEmpty ? [] : await Self.parse(missing, code: Font.style(.code))
        guard generation == gen else { return }
        if owner != self.owner {
            self.owner = owner
            generation += 1
            parsed = [:]
        }
        latest = texts
        merge(done)
    }

    private static func texts(_ entries: [Entry]) -> [Int: String] {
        Dictionary(entries.lazy.filter { $0.kind == "message" }.map { ($0.seq, $0.text) }, uniquingKeysWith: { $1 })
    }

    private static func parse(_ missing: [(seq: Int, text: String)], code: Font) async -> [(Int, String, [MessageBlock])] {
        let p = Perf.begin("markdown.batch")
        let done = await Task.detached {
            batches.withLock { $0.started += 1 }
            defer { batches.withLock { $0.done += 1 } }
            return missing.map { ($0.seq, $0.text, messageBlocks($0.text, code: code)) }
        }.value
        Perf.end(p, "\(done.count)")
        return done
    }

    private func merge(_ done: [(Int, String, [MessageBlock])]) {
        guard !done.isEmpty else { return }
        var next = parsed
        // Over the bound: only what the transcript still shows.
        if next.count + done.count > Self.limit { next = next.filter { latest[$0.key] != nil } }
        for (seq, text, value) in done where latest[seq] == text { next[seq] = Parsed(text: text, value: value) }
        parsed = next
    }
}

extension EnvironmentValues {
    /// Inside a subagent's branch: its asks carry the approval dot.
    @Entry var inSubagent = false
    /// The session's subagents by id (`session.subagents`), for the heads'
    /// status and numbers; empty: counted from the entries.
    @Entry var subagentInfo: [String: Subagent] = [:]
    /// The branches the person opened or closed; nil: kept by each view.
    @Entry var subagentFolds: SubagentFolds? = nil
    /// The finished turns the person opened or closed; nil: a fold row
    /// does not open.
    @Entry var turnFolds: TurnFolds? = nil
    /// The requests that wait on you now (`Approval.request_seq`): their
    /// calls carry the approval dot.
    @Entry var waitingRequests: Set<Int> = []
    /// What each question asks, by its request's seq (the permission
    /// entry's): a question's decision line names it.
    @Entry var questionTexts: [Int: String] = [:]
    /// Who asked each question and which links' pages are done (board 319).
    @Entry var questionLines = QuestionLines()
    /// Opens a subagent's lane (by `Subagent.id`).
    @Entry var openSubagent: EnvironmentAction<String>? = nil
    /// The subagent whose lane is open beside this transcript: its head
    /// stays closed and says “beside →”.
    @Entry var subagentInLane: String? = nil
    /// A subagent's head gained or lost keyboard focus (⌘↩ opens its lane
    /// widened).
    @Entry var subagentHeadFocus: EnvironmentAction<(id: String, focused: Bool)>? = nil
    /// The session's finished turns by the seq that ended each, for the
    /// turn dividers; empty: plain “turn ended” lines.
    @Entry var turnFacts: [Int: TurnFact] = [:]
    /// The workspaces that share the session's folder now, by title, for
    /// the note under a shared turn (`TurnFact.shared`); empty: unknown.
    @Entry var sharedFolderWith: [String] = []
    /// Opens the Diff window on a turn (by the seq that ended it).
    @Entry var openTurnDiff: EnvironmentAction<Int>? = nil
    /// The shown session's parsed Markdown; nil: parsed in the body.
    @Entry var markdownMemo: MarkdownMemo? = nil
    /// The seq of the agent's message still being written (the running
    /// turn's last block, `TranscriptBlock.streaming`): its sources list
    /// is cut from the body before it completes; nil: none streams.
    @Entry var streamingMessage: Int? = nil
    /// The seq of the agent's thought still being written
    /// (`TranscriptBlock.streamingThought`): it shows three lines, every
    /// other thought one; nil: none streams.
    @Entry var streamingThought: Int? = nil
    /// Paths in tool rows, the facts line and the strip short
    /// (`PathDisplay`, against the shown workspace's folder); without one,
    /// only the home folder reads `~`.
    @Entry var pathDisplay = PathDisplay()
    /// What a path an agent names may do (`DaemonFiles`, board 301): an
    /// image never read, a link that opens the file tab or none. The
    /// default: the daemon's files are this Mac's (`DaemonFilesScope`).
    @Entry var daemonFiles = DaemonFiles()
    /// Opens a file of the shown workspace as sulky's file tab: the repo's
    /// folder and the path inside it.
    @Entry var openDaemonFile: EnvironmentAction<(root: String, path: String)>? = nil
    /// The hunks of each edit, by tool call id (`EditHunks`); empty: the
    /// edit lines say nothing about hunks.
    @Entry var editHunks: [String: Int] = [:]
    /// The hunks each edit folds open to (EditPatch), by tool call id;
    /// an edit without one does not fold.
    @Entry var editPatches: [String: EditHunks.Patch] = [:]
    /// The lines each edit added and removed (“+12 −3”), the daemon's
    /// counts by tool call id (`EditHunks.lines`); an edit without them
    /// shows only what its title says.
    @Entry var editLines: [String: EditHunks.Lines] = [:]
    /// Models as their harness lists them, by harness and value
    /// (`AppModel.modelNames`), for sulky's start calls on the trail.
    @Entry var modelNames: [String: [String: String]] = [:]
    /// The edits the person folded open; nil: kept by each row.
    @Entry var editFolds: EditFolds? = nil
    /// Opens the Diff window on a turn at a file (`TurnFileTarget`); nil:
    /// on the turn alone (`openTurnDiff`).
    @Entry var openTurnFile: EnvironmentAction<TurnFileTarget>? = nil
    /// What each finished turn changed, for the cards under the turn ends
    /// (TurnChanges); nil: no cards.
    @Entry var turnChanges: TurnChangesStore? = nil
    /// ⌥⌘O: every tool call shows its output block.
    @Entry var expandToolOutput = false
    /// The session's opened tool outputs (`ToolOutputs`); nil: tool rows
    /// do not open (a Quick Look, the project's activity).
    @Entry var toolOutputs: ToolOutputs? = nil
    /// Opens the Plan window of the shown workspace (the plan row's Read
    /// Plan); nil: not offered.
    @Entry var readPlan: EnvironmentAction<Void>? = nil
    /// The warnings the shown run began with (`Session.warnings`): the
    /// fallback for a daemon that does not flag the entry (`Entry.warning`);
    /// a `system` entry made of them is drawn as a warning row.
    @Entry var startWarnings: [String] = []
}

/// A start warning in the transcript, at its run's start: the result
/// line's look (a 6 pt yellow dot, the statement in `ink`) without its
/// hairline or slab, one line; the tooltip has all of it. Off the spine.
struct StartWarningRow: View {
    let text: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Dot(color: Palette.yellow)
            Text(verbatim: text.replacingOccurrences(of: "\n", with: " · "))
                .foregroundStyle(Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: 0)
        }
        .frame(minHeight: StepTrail.row)
        .help(Text(verbatim: text))
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text("Warning: \(text)", comment: "VoiceOver: a warning from starting a session"))
        .accessibilityIdentifier("transcript.startWarning")
    }
}

/// An action in the environment (open a turn's diff, open a subagent),
/// called like a function as SwiftUI's `OpenURLAction`. Equal by `id` and
/// not by its closure, which never compares equal: a closure in the
/// environment would count as changed on every pass and redraw every row
/// that reads it. `id` names what the closure acts on (the shown session,
/// the app model), so a closure for something else is a change.
struct EnvironmentAction<Input>: Equatable {
    let id: AnyHashable
    let handler: (Input) -> Void

    init(id: AnyHashable, _ handler: @escaping (Input) -> Void) {
        self.id = id
        self.handler = handler
    }

    func callAsFunction(_ input: Input) { handler(input) }

    static func == (a: Self, b: Self) -> Bool { a.id == b.id }
}

/// The words of an edit's hunks (`EditHunks` in SulkyKit names them).
extension EditHunks {
    /// “2 hunks · d shows them”: d is Show Diff. For an edit whose hunks
    /// the session's patch does not hold, so it does not fold open.
    static func words(_ n: Int) -> String {
        n == 1 ? String(localized: "1 hunk · d shows it", comment: "Transcript: an edit's hunks and the key that opens the diff")
               : String(localized: "\(n) hunks · d shows them", comment: "Transcript: an edit's hunks and the key that opens the diff")
    }

    /// “1 hunk”, “2 hunks”: an edit that folds open (EditPatch).
    static func count(_ n: Int) -> String {
        String(localized: "\(n) hunks", comment: "Transcript: the hunks of an edit that folds open (plural)")
    }
}


/// The end of a turn (TurnRail), its spine's last node:
/// a hollow 9 pt square, “turn 7 ended after 1m 40s · 3 files”,
/// the weight badge and “+18k context”; no hairline across the transcript.
/// A click opens the Diff window on the turn. Under it, once the turn's
/// numbers are in, the TurnChanges card: fetched when
/// the node comes on screen, never for a turn that changed no files.
struct TurnDivider: View {
    @Environment(\.openTurnDiff) private var openTurnDiff
    @Environment(\.sharedFolderWith) private var sharedWith
    @Environment(\.turnChanges) private var turnChanges
    let entry: Entry
    let text: String
    let fact: TurnFact?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            node
            if let changes {
                TurnChangesCard(turn: entry.seq, changes: changes)
                    .padding(.leading, StepTrail.indent)
            }
        }
        // On screen: ask for its numbers (again once the turn's facts say
        // it changed files); off screen before the fetch began: give it up.
        .task(id: "\(turnChanges?.owner ?? "")/\(entry.seq)/\(fact?.files ?? 0)") {
            if let turnChanges, let fact, fact.files > 0 { turnChanges.want(entry.seq) }
        }
        .onDisappear { turnChanges?.drop(entry.seq) }
    }

    /// The card's numbers: none while loading, none for a turn without files.
    private var changes: TurnChanges? {
        guard let fact, fact.files > 0, let c = turnChanges?.changes[entry.seq], !c.files.isEmpty else { return nil }
        return c
    }

    @ViewBuilder private var node: some View {
        let line = HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            RoundedRectangle(cornerRadius: 2).strokeBorder(Palette.lineStrong, lineWidth: 1)
                .frame(width: 9, height: 9)
                .frame(width: StepTrail.column, height: StepTrail.row)
                .alignmentGuide(.firstTextBaseline) { _ in StepTrail.row / 2 + 4 }
                .accessibilityHidden(true)
            Text(verbatim: words).font(.style(.meta)).foregroundStyle(Palette.dim)
            if let w = fact?.weight { WeightBadge(weight: w) }
            if let a = fact?.added, a > 0 {
                Text("+\(ContextFill.tokens(a)) context", comment: "Transcript: the context a turn added").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            if let note = sharedNote {
                Text(verbatim: "· " + note).font(.style(.meta)).foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: spoken))
        if let fact, fact.files > 0, let openTurnDiff {
            Button { openTurnDiff(entry.seq) } label: { line.contentShape(Rectangle()) }
                .buttonStyle(.plain)
                .help(Text("Show this turn's changes", comment: "Transcript: the turn divider opens the Diff window"))
                .accessibilityAddTraits(.isButton)
        } else {
            line
        }
    }

    private var words: String {
        guard let fact, fact.files > 0 else { return text }
        let files = fact.files == 1 ? String(localized: "1 file", comment: "Diff window: a turn's files")
                                    : String(localized: "\(fact.files) files", comment: "Inspector: number of changed files")
        return text + " · " + files
    }

    private var spoken: String {
        var parts = [words]
        if let w = fact?.weight { parts.append(w.spoken) }
        if let a = fact?.added, a > 0 { parts.append(String(localized: "+\(ContextFill.tokens(a)) context", comment: "Transcript: the context a turn added")) }
        if let note = sharedNote { parts.append(note) }
        return parts.joined(separator: ", ")
    }

    /// The turn's snapshot saw another workspace's edits in the
    /// same folder, so its changes may hold them.
    private var sharedNote: String? {
        guard fact?.shared == true else { return nil }
        let who = sharedWith.isEmpty
            ? String(localized: "another workspace", comment: "Transcript: the note under a shared turn when no workspace that shares the folder is known")
            : sharedWith.formatted(.list(type: .and))
        return String(localized: "the folder is shared: its changes may include \(who)’s",
                      comment: "Transcript: under a turn whose snapshot may hold another workspace's edits; the argument names the workspaces that share the folder")
    }
}

/// A finished turn's work folded into one node (StepTrail): a
/// chevron in the symbol column, “Worked 1m 40s” in `ink`, then in `dim`
/// “· 4 reads · 2 edits +18 −4 · 2 commands”. A click, ↩ or Space opens
/// and closes it, → opens it, ← closes it.
struct TurnFoldRow: View {
    let fold: TurnFold
    @Environment(\.turnFolds) private var folds
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: Space.s2) {
            Image(systemName: fold.open ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .medium))
                .frame(width: StepTrail.column)
                .foregroundStyle(Palette.dim)
            // The transcript's stack selects its text, and selectable text
            // takes the click for itself; the row's words are a button's label.
            Self.words(fold.summary).text
                .lineLimit(1)
                .truncationMode(.tail)
                .textSelection(.disabled)
        }
        .frame(minHeight: StepTrail.row)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
        .onTapGesture { toggle(!fold.open) }
        .help(fold.open ? Text("Hide the steps", comment: "Transcript: the tooltip of an open turn's fold row")
                        : Text("Show the steps", comment: "Transcript: the tooltip of a folded turn's row"))
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(keys: [.rightArrow, .leftArrow, .return, .space]) { press in
            guard let open = Self.action(press.key, press.modifiers, open: fold.open) else { return .ignored }
            toggle(open)
            return .handled
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: Self.spoken(fold.summary)))
        .accessibilityValue(Text(fold.open ? String(localized: "expanded", comment: "VoiceOver: a subagent's calls show")
                                           : String(localized: "collapsed", comment: "VoiceOver: a subagent's calls are hidden")))
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { toggle(!fold.open) }
        .accessibilityIdentifier("transcript.turnFold")
    }

    private func toggle(_ open: Bool) {
        folds?.open[fold.key] = open
    }

    /// What a key on the row does: the fold's next state, nil for none.
    static func action(_ key: KeyEquivalent, _ modifiers: EventModifiers, open: Bool) -> Bool? {
        guard modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return nil }
        switch key {
        case .rightArrow: return true
        case .leftArrow: return false
        case .return, .space: return !open
        default: return nil
        }
    }

    /// “Worked 1m 40s · 4 reads · 2 edits +18 −4 · 2 commands”.
    static func words(_ s: TurnSummary) -> TextRuns {
        var runs = TextRuns()
        runs.add(worked(s.seconds, width: .narrow), Palette.ink)
        for p in s.parts {
            runs.add(" · " + count(p.category, p.count), Palette.dim)
            guard p.category == .edit else { continue }
            if s.added > 0 { runs.add(" +\(s.added)", Palette.add) }
            if s.deleted > 0 { runs.add(" −\(s.deleted)", Palette.del) }
        }
        return runs
    }

    /// “Worked 1 minute, 40 seconds, 4 reads, 2 edits, 18 lines added, 4 removed”.
    static func spoken(_ s: TurnSummary) -> String {
        var parts = [worked(s.seconds, width: .wide)]
        for p in s.parts {
            parts.append(count(p.category, p.count))
            if p.category == .edit, s.added + s.deleted > 0 {
                parts.append(String(localized: "\(s.added) lines added, \(s.deleted) removed", comment: "Reference list: VoiceOver for “+6 −4”"))
            }
        }
        return parts.joined(separator: ", ")
    }

    static func worked(_ seconds: Int?, width: Duration.UnitsFormatStyle.UnitWidth) -> String {
        guard let seconds else { return String(localized: "Worked", comment: "Transcript: a folded turn whose time is not known") }
        let took = Duration.seconds(seconds).formatted(.units(allowed: [.hours, .minutes, .seconds], width: width))
        return String(localized: "Worked \(took)", comment: "Transcript: a folded turn's time, “Worked 1m 40s”")
    }

    /// A kind of call and how many the turn made, in words.
    static func count(_ category: ToolCategory, _ n: Int) -> String {
        switch category {
        case .read: String(localized: "\(n) reads", comment: "Transcript: a folded turn's calls that read a file")
        case .search: String(localized: "\(n) searches", comment: "Transcript: a folded turn's searches")
        case .edit: String(localized: "\(n) edits", comment: "Transcript: a folded turn's calls that changed files")
        case .command: String(localized: "\(n) commands", comment: "Transcript: a folded turn's commands")
        case .fetch: String(localized: "\(n) fetches", comment: "Transcript: a folded turn's web fetches")
        case .subagent: String(localized: "\(n) subagents", comment: "Transcript: a folded turn's subagents")
        case .other: String(localized: "\(n) other tools", comment: "Transcript: a folded turn's other tool calls")
        }
    }
}

/// S, M, L or XL in a 4 pt box with a hairline (`mx-weight`).
struct WeightBadge: View {
    let weight: TurnWeight

    var body: some View {
        Text(verbatim: weight.rawValue)
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .padding(.horizontal, 5)
            .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
            .help(Text(verbatim: weight.spoken))
    }
}
