import Combine
import SulkyKit
import SwiftUI
import UniformTypeIdentifiers

/// The selected workspace's session: header, note, transcript, then the
/// approval bar or the composer.
struct SessionView: View {
    @Environment(AppModel.self) private var model
    /// Files dragged over the session.
    @State private var dropping = false
    /// Where the session ends in the window, as wide as the window unless
    /// the files sidebar takes the right: below 1100 pt a subagent's lane
    /// covers the chat column instead of squeezing it.
    @State private var windowWidth: CGFloat = SubagentLaneColumn.besideFrom

    var body: some View {
        let s = model.session
        VStack(spacing: 0) {
            if let draft = model.creating {
                // The composer creates a workspace in the session's place.
                NewWorkspaceView(draft: draft)
            } else if let history = model.history {
                // An archived workspace's history, read only.
                HistoryView(history: history).id(history.id)
            } else if let row = s.row, SetupView.shows(row) {
                SetupView(row: row)
            } else if model.needsYou.isEmpty, model.selection == nil, model.isOnline {
                if (model.status?.rows ?? []).contains(where: { $0.session != nil }) || model.projects.isEmpty {
                    CaughtUpView()
                } else {
                    // No session at all yet (CaughtUp README: EmptyStates instead).
                    EmptyState(message: String(localized: "No workspaces yet – N starts one", comment: "Empty state")).frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            } else if let row = s.row {
                // Above the transcript: the mode ring drops below the header.
                SessionHeaderView(row: row).zIndex(1)
                Divider()
                // The chat column, then a subagent's lane beside
                // it (below 1100 pt over it, from the trailing edge).
                let beside = windowWidth >= SubagentLaneColumn.besideFrom
                HStack(spacing: 0) {
                    VStack(spacing: 0) {
                        // Files open as tabs beside Chat; everything
                        // below stays docked.
                        FileTabsHost(row: row) {
                            if let id = model.lanes.open, model.lanes.widened {
                                // ⌘↩: the lane in the transcript's place.
                                SubagentLane(id: id, row: row, widened: true, scrollTo: model.laneScrollTo).id(id)
                            } else {
                                TranscriptView()
                            }
                        }
                        // 2-window.md › Bottom of the detail: the plan while a
                        // turn runs, the cards, the result line, the composer –
                        // always docked, a widened lane or not; a draft and its
                        // attachments belong to one workspace. The activity
                        // line stands at the end of the running turn's spine,
                        // in the transcript.
                        // The agent's plan pinned above the cards
                        // and the composer while a turn runs.
                        PlanRow()
                        // The live strip of the turn's subagents.
                        SubagentStrip(row: row)
                        SessionCard(row: row)
                        // The stale warning, open sidebar or not.
                        StaleCard(row: row)
                        ResultSlot(ref: row.ref)
                        Composer().id(row.ref)
                        // The terminal drawer under the composer (⌃`).
                        TerminalDrawerMount(row: row)
                    }
                    .frame(maxWidth: .infinity)
                    if beside, !model.lanes.widened {
                        SubagentLaneColumn(row: row)
                    }
                }
                .overlay(alignment: .trailing) {
                    if !beside, !model.lanes.widened {
                        SubagentLaneColumn(row: row)
                    }
                }
                .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).maxX } action: { windowWidth = $0 }
                // Below 1100 pt the lane covers the chat column and the outline's rail with it.
                .environment(\.outlineSuppressed, !beside && model.lanes.open != nil)
            } else {
                EmptyState.noSelection().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        // Inside the safe area: the toolbar's glass shows above.
        .background(Palette.window, ignoresSafeAreaEdges: [])
        // Drop files anywhere on the session: they join the composer's
        // attachments, with a visible target while you drag. They are this
        // Mac's files: `attachFiles` sends their content to a daemon on
        // another machine.
        .dropDestination(for: URL.self) { urls, _ in
            // While creating, the files join the new workspace's composer.
            if let draft = model.creating {
                Task { await draft.composer.attachFiles(urls) }
                return true
            }
            guard let ref = model.session.row?.ref else { return false }
            let composer = model.composer(for: ref)
            Task { await composer.attachFiles(urls) }
            return true
        } isTargeted: { dropping = $0 && (model.creating != nil || model.session.row != nil) }
        .overlay {
            if dropping, model.creating != nil {
                dropTarget(Text("Drop to attach to the new workspace", comment: "New workspace: files dragged over it"))
            } else if dropping, let row = model.session.row {
                dropTarget(Text("Drop to attach to \(row.workspace.displayTitle)", comment: "Session: files dragged over it"))
            }
        }
    }

    /// The dashed frame and its words while files are dragged over.
    private func dropTarget(_ words: Text) -> some View {
        RoundedRectangle(cornerRadius: Radius.panel)
            .strokeBorder(Palette.ink, style: StrokeStyle(lineWidth: 1.5, dash: [6, 4]))
            .overlay {
                words
                    .font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                    .padding(.horizontal, Space.s4).padding(.vertical, Space.s2)
                    .background(Palette.raised, in: Capsule())
            }
            .padding(Space.s3)
            .allowsHitTesting(false)
    }
}

// MARK: - Header

/// The header component with this session's data and actions.
struct SessionHeaderView: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    var body: some View {
        let session = model.session.session ?? row.session
        SessionHeader(
            workspace: row.workspace.displayTitle, project: row.project.name.isEmpty ? row.project.id : row.project.name,
            session: session, options: model.session.options,
            tooltip: row.workspace.tooltip(),
            buttons: HeaderButton.applicable(session),
            perform: { b in
                switch b {
                case .diff: model.showDiff(ref: row.ref)
                case .handOff: model.session.confirmHandOff()
                case .reclaim: Task { await model.session.reclaim() }
                case .cancelTurn: Task { await model.session.cancelTurn() }
                case .rerunSetup:
                    Task { await model.retrySetup(ref: row.ref) }
                }
            },
            configure: { kind, value in Task { await model.session.configure(kind: kind, value: value) } },
            showInfo: Binding(get: { model.showAgent }, set: { model.showAgent = $0 }),
            // The mode button lives in the composer's status line.
            focusMenu: model.agentFocusesMenu,
            weekSpend: { await model.weekSpend(project: row.project.id) },
            loading: model.session.isStale && !model.session.entries.isEmpty,
            chips: { AnyView(HeaderChips(row: row)) },
            renaming: Binding(get: { model.renamingRef == row.ref }, set: { model.renamingRef = $0 ? row.ref : nil }),
            shortName: row.workspace.name,
            rename: { t in Task { await model.rename(ref: row.ref, title: t) } })
    }
}

// MARK: - Transcript

struct TranscriptView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.transcriptJumpAnimation) private var jumpAnimation
    @Environment(\.displayAsleep) private var displayAsleep
    @State private var position = ScrollPosition(edge: .bottom)
    /// Following the output, “New output” and the pinned prompt
    /// (`TranscriptFollow`).
    @State private var follow = TranscriptFollowing()
    @State private var proseSelection = ProseSelection()
    /// A click or Tab gives the transcript focus: ⇧⇥ then moves through the
    /// mode ring as in the composer (scope `.composer`).
    @FocusState private var focused: Bool
    /// The activity line and the folded transcript, kept per change of
    /// their inputs (`TranscriptMemo`).
    @State private var memo = TranscriptMemo()
    /// The outline's panel (board 316) and where the messages' headings stand.
    @State private var outline = OutlineState()
    @State private var anchors = HeadingAnchors()
    @Environment(\.outlineSuppressed) private var outlineSuppressed

    var body: some View {
        let entries = model.session.entries
        let blocks = model.session.blocks
        let stale = model.session.isStale && !entries.isEmpty
        let activity = model.session.row.flatMap { row in memo.activity(model.session, workspace: row.workspace.displayTitle, modelName: { model.modelName(harness: $0, value: $1) }) }
        // Finished turns folded, the activity line at the running turn's end.
        let folded = memo.folded(blocks, open: model.session.turnFolds.open, runs: model.session.turnFolds.runs,
                                 steps: model.session.turnFolds.steps, info: model.session.subagentsByID,
                                 keepOpen: model.session.expandToolOutput, activity: activity != nil)
        // Every plan once, at the end of its turn (`TranscriptBlock.blocks`);
        // the last one with its outcome and Read Plan. An older daemon
        // writes no plan entries: the last plan is placed by its turn.
        let lastPlan = model.session.session.flatMap(PlanReader.plan(of:))
        let planItem = lastPlan.map { plan in
            let asking = model.session.openApprovals.contains { $0.toolKind == "switch_mode" }
            return PlanItem(markdown: plan.markdown, outcome: PlanReaderText.rowOutcome(plan, approvalOpen: asking), canRead: model.isOnline)
        }
        let shown = TranscriptBlock.placingLast(
            planItem, entrySeq: PlanReader.lastEntrySeq(in: entries, last: lastPlan),
            lastPlan.map { PlanReader.placement(turn: $0.turn, entries: entries, complete: !model.session.olderInRun) } ?? .notLoaded,
            in: folded)
        let hit = model.session.revealSeq.flatMap { TranscriptBlock.id(of: $0, in: shown) }
        let ids = shown.map(\.id)
        let streaming = TranscriptBlock.streaming(blocks, running: model.session.turnRunning)
        let thinking = TranscriptBlock.streamingThought(blocks, running: model.session.turnRunning)
        let paths = model.pathDisplay(root: model.session.row?.workspace.path ?? "")
        let messages = shown.compactMap { block -> ProseSelection.Message? in
            guard case .message(let e, _) = block else { return nil }
            return .init(entry: e.seq, text: e.text, streaming: streaming == e.seq)
        }
        // The turn ended, a background subagent works on (and may
        // ask): the sentence stands under the turn's end.
        let turnEnded: Bool = if case .turnEnd? = blocks.last { true } else { false }
        let works = [SessionState.running, SessionState.needsApproval].contains(model.session.session?.state ?? "")
        let outlived = turnEnded && works && blocks.contains { b in
            if case .subagent(let spawn, _, let ended, _) = b { !TranscriptBlock.ended(spawn, ended, model.session.subagentsByID) } else { false }
        }
        let railShown = TranscriptOutline.showsRail(turns: model.session.outline.count) && !outlineSuppressed && !model.session.isStale
        let list = ScrollView {
            LazyVStack(alignment: .leading, spacing: 14) {
                // What came before loads by the scroll's geometry
                // (`EarlierLoader`).
                if model.session.canLoadEarlier, !blocks.isEmpty {
                    Text("earlier runs load as you scroll up", comment: "Transcript: the top, where earlier runs load")
                        .font(.style(.meta)).foregroundStyle(Palette.faint)
                        .frame(maxWidth: .infinity, alignment: .center)
                        .accessibilityIdentifier("transcript.loadEarlier")
                }
                if let top = model.session.forkAtTop {
                    RunDividerView(text: model.session.divider(top))
                }
                // Earlier runs pin no prompt: their blocks are no targets of
                // the scroll, and the band stands for the shown run.
                ForEach(model.session.earlierRuns.reversed()) { run in
                    EarlierRunView(run: run, session: model.session, paths: paths,
                                   divider: run.id != model.session.earlierRuns.first?.id ? model.session.divider(run) : nil,
                                   open: model.session.turnFolds.open, runs: model.session.turnFolds.runs,
                                   steps: model.session.turnFolds.steps)
                }
                if let first = model.session.earlierRuns.first {
                    RunDividerView(text: model.session.divider(first))
                }
                ForEach(shown) { b in
                    if case .activity(let trail) = b, let activity {
                        // The activity line stands under the running turn;
                        // a turn that ended stands above it with its note.
                        if outlived { outlivedNote }
                        ActivityRow(activity: activity, trail: trail)
                    } else {
                        TranscriptBlockView(block: b, marks: b.id == hit ? model.session.revealWords : []).modifier(HitMark(on: b.id == hit && !b.underlines && model.session.revealMark))
                            .modifier(PromptFrame(id: b.id, on: b.isPrompt, follow: follow))
                    }
                }
                .environment(\.turnFacts, model.session.turnFacts)
                .environment(\.sharedFolderWith, (model.session.session?.sharedWith ?? []).map { model.title(of: $0) })
                .environment(\.editHunks, model.session.editHunks)
                .environment(\.editPatches, model.session.editPatches)
                .environment(\.editLines, model.session.editLines)
                .environment(\.modelNames, model.modelNames)
                .environment(\.editFolds, model.session.editFolds)
                .environment(\.turnChanges, model.session.turnChanges)
                .environment(\.openTurnDiff, model.session.turnDiffAction)
                .environment(\.openTurnFile, model.session.turnFileAction)
                .environment(\.markdownMemo, model.session.markdown)
                .environment(\.proseSelection, proseSelection)
                .environment(\.headingAnchors, anchors)
                .environment(\.streamingMessage, streaming)
                .environment(\.streamingThought, thinking)
                .environment(\.pathDisplay, paths)
                .environment(\.expandToolOutput, model.session.expandToolOutput)
                .environment(\.toolOutputs, model.session.toolOutputs)
                .environment(\.readPlan, EnvironmentAction(id: ObjectIdentifier(model)) { _ in
                    if let ref = model.session.row?.ref ?? model.selectedRef { model.readPlan(ref: ref) }
                })
                .environment(\.startWarnings, model.session.session?.warnings ?? [])
                .environment(\.subagentInfo, model.session.subagentsByID)
                .environment(\.subagentFolds, model.session.subagentFolds)
                .environment(\.turnFolds, model.session.turnFolds)
                .environment(\.waitingRequests, Set(model.session.openApprovals.map(\.requestSeq)))
                .environment(\.questionTexts, model.session.questionTexts)
                .environment(\.openSubagent, EnvironmentAction(id: ObjectIdentifier(model)) { model.focusSubagent($0) })
                .environment(\.subagentInLane, model.lanes.open)
                .environment(\.subagentHeadFocus, EnvironmentAction(id: ObjectIdentifier(model)) { model.headFocused($0.id, $0.focused) })
                if outlived, activity == nil { outlivedNote }
                // The handoff as the transcript's last line (an
                // overlay of the daemon, not an entry of the log).
                if let s = model.session.session, s.state == SessionState.external {
                    Text("handed off at \(clockTime(unixSeconds: s.stateSince / 1000)) after the turn ended", comment: "Transcript: the session was handed off")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .frame(maxWidth: .infinity, alignment: .center)
                }
            }
            .scrollTargetLayout()
            .font(.style(.body))
            .textSelection(.enabled)
            .padding(.leading, Space.s6)
            // A prompt bubble never runs under a tick: 40 pt while the rail shows.
            .padding(.trailing, railShown ? 40 : Space.s6)
            .padding(.vertical, Space.s4)
            .frame(maxWidth: .infinity, alignment: .leading)
            // The previous session's transcript while the new one loads:
            // dimmed, swapped in one frame when it arrives.
            .opacity(stale ? 0.6 : 1)
        }
        // One list per session: block ids are entry seqs, which every
        // session counts from 1, so a list kept across a switch would take
        // another session's rows for the same ones and size them with
        // their cached heights; the content's height then was far off and
        // the view stood where no row was drawn. A new list opens at its
        // end (`initialOffset`).
        .id(model.session.shownID)
        .accessibilityIdentifier("transcript.scroll")
        .background { EarlierLoader(follow: follow, session: model.session) }
        .onChange(of: model.session.shownID) { proseSelection.clear() }
        .onChange(of: messages, initial: true) { proseSelection.update(messages) }
        .coordinateSpace(.named(TranscriptFollowing.space))
        // Short transcripts start at the top; long ones open at their end.
        // Following the output is ours (TranscriptFollow), not a size
        // anchor's: a view let go stays where the person reads.
        .defaultScrollAnchor(.top, for: .alignment)
        .defaultScrollAnchor(.bottom, for: .initialOffset)
        .scrollPosition($position)
        let followed = follows(list, shown: shown, ids: ids, entries: entries)
        chrome(followed, shown: shown, hit: hit, entries: entries, railShown: railShown)
    }

    /// Following the output (TranscriptFollow) and the pinned prompt's inputs.
    private func follows(_ list: some View, shown: [TranscriptBlock], ids: [Int], entries: [Entry]) -> some View {
        list
            .onScrollGeometryChange(for: TranscriptFollowing.Measure.self) { g in
                TranscriptFollowing.Measure(g)
            } action: { _, m in
                follow.request(follow.update(m)) { scroll($0) }
            }
            // Only the person's own hand lets go (interacting, then its momentum).
            .onScrollPhaseChange { _, phase in
                follow.request(follow.phase(person: phase == .interacting || phase == .decelerating)) { scroll($0) }
            }
            .onScrollTargetVisibilityChange(idType: Int.self, threshold: 0.01) { follow.visible($0) }
            .onScrollTargetVisibilityChange(idType: String.self, threshold: 0.01) { follow.earlierVisible($0) }
            .onReceive(TranscriptFollowing.systemEvents) { follow.note($0) }
            .onChange(of: ids, initial: true) {
                follow.layout(ids: ids, prompts: TranscriptFollowing.places(shown))
            }
            // Output arrived: an entry, or the last one grew (streaming).
            .onChange(of: TranscriptFollowing.outputKey(entries)) { follow.outputArrived() }
            // A prompt of yours went out: follow again.
            .onChange(of: TranscriptFollowing.lastPrompt(entries)) { old, new in
                if new > old, old >= 0 { scroll(follow.promptSent()) }
            }
            // Entries loaded above (older ones, an earlier run): the view stays.
            .onChange(of: TranscriptFollowing.headKey(entries, runs: model.session.earlierRuns.count, fork: model.session.forkAtTop?.id)) {
                follow.headGrew(reveal: model.session.revealToken)
            }
            // Another session: it opens at its end, following again.
            .onChange(of: model.session.session?.id) {
                follow.reset(letGo: model.session.revealSeq != nil)
                if model.session.revealSeq == nil { position.scrollTo(edge: .bottom) }
            }
    }

    /// Focus, keys, a search hit, ⌘↑ ⌘↓, the band and the pill.
    private func chrome(_ list: some View, shown: [TranscriptBlock], hit: Int?, entries: [Entry], railShown: Bool) -> some View {
        list
            .focusable(interactions: .edit)
            .focusEffectDisabled()
            .focused($focused)
            .onChange(of: focused) { _, f in model.transcriptFocused = f }
            // ⇥ from the transcript into the terminal strip; ⇧⇥
            // stays the mode ring's.
            .onKeyPress(.tab, phases: .down) { press in
                press.modifiers.isEmpty && model.terminalDrawer.focusStrip() ? .handled : .ignored
            }
            .onAppear { model.transcriptShown = true }
            .onDisappear {
                model.transcriptFocused = false
                model.transcriptShown = false
            }
            // The edits' hunks: again when a turn with edits ends.
            .task(id: model.session.editHunksKey) { await model.session.loadEditHunks() }
            // A search hit: to its entry once it is loaded; a fold that hides
            // it opens first, and the hit moves to its own block then. It moves
            // you elsewhere on purpose, so the view lets go of the output.
            .onChange(of: "\(model.session.revealToken)#\(hit ?? -1)", initial: true) {
                if let seq = model.session.revealSeq { model.session.turnFolds.reveal(seq, in: shown) }
                if let hit {
                    follow.letGo(reveal: model.session.revealToken)
                    follow.note("scroll to entry \(hit)")
                    if model.session.revealMark {
                        position.scrollTo(id: hit, anchor: .center)
                    } else {
                        // The outline's jump: the entry at the top, no mark, nothing
                        // left set that a later fold could scroll back to; a heading
                        // then moves the view to its own place in the message.
                        position.scrollTo(id: hit, anchor: .top)
                        // The entry's own block (not one near it while a fold hides
                        // it or it is not loaded): the jump is done.
                        if let seq = model.session.revealSeq, shown.contains(where: { $0.seqs.contains(seq) }) {
                            if let heading = model.session.revealHeading { headingJump(entry: seq, index: heading) }
                            model.session.finishReveal()
                        }
                    }
                }
            }
            .onReceive(NotificationCenter.default.publisher(for: .stepPrompt)) { n in
                if let d = n.object as? Int { stepPrompt(d, shown: shown) }
            }
            // ⌘↑ / ⌘↓ (scope `.transcript`).
            .onReceive(NotificationCenter.default.publisher(for: .transcriptTop)) { _ in
                follow.letGo(reveal: model.session.revealToken)
                follow.note("scroll to top")
                animate { position.scrollTo(edge: .top) }
            }
            .onReceive(NotificationCenter.default.publisher(for: .transcriptEnd)) { _ in scroll(follow.jumpToEnd()) }
            .overlay(alignment: .top) {
                PromptBandView(follow: follow, shown: shown, trailing: railShown ? 40 : Space.s6) { jump(to: $0) }
            }
            .overlay(alignment: .trailing) {
                TranscriptOutlineOverlay(follow: follow, state: outline, jump: { outlineJump($0, shown: shown) }, step: { stepPrompt($0, shown: shown) })
            }
            .overlay(alignment: .bottom) {
                NewOutputPill(follow: follow) { scroll(follow.jumpToEnd()) }
            }
            .overlay {
                if entries.isEmpty, model.session.loading {
                    ProgressView().controlSize(.small)
                }
            }
    }

    /// Carries out the scroll the follow state asks for. Output that
    /// streams in never animates; the person's jumps do, unless Reduce
    /// Motion is on.
    private func scroll(_ s: TranscriptFollow.Scroll?) {
        if let s {
            Perf.event("transcript.scroll", log: false)
            follow.note(s.description)
        }
        switch s {
        case .toEnd(let animated)?:
            if animated {
                animate { position.scrollTo(edge: .bottom) }
                // The lazy list may have grown while it ran: the rest of the way.
                Task {
                    try? await Task.sleep(for: .milliseconds(450))
                    if let rest = follow.settledAtEnd() { scroll(rest) }
                }
            } else {
                position.scrollTo(edge: .bottom)
            }
        case .by(let d)?:
            position.scrollTo(y: follow.contentOffset + d)
        case nil: break
        }
    }

    /// The person's jumps, animated unless Reduce Motion is on or the
    /// display sleeps: then no animation moves, and an animated scroll
    /// would never leave where it started (⌘↑ left the view at the end it
    /// was let go of).
    private func animate(_ body: () -> Void) {
        if reduceMotion || (displayAsleep ?? (CGDisplayIsAsleep(CGMainDisplayID()) != 0)) { body() } else { withAnimation(jumpAnimation, body) }
    }

    /// The pinned prompt, clicked: back to the whole prompt, a little room
    /// above it; the view lets go of the output.
    private func jump(to id: Int) {
        follow.letGo(reveal: model.session.revealToken)
        follow.note("scroll to prompt \(id)")
        if let y = follow.contentY(of: id) {
            animate { position.scrollTo(y: max(0, y - Space.s3)) }
        } else {
            animate { position.scrollTo(id: id, anchor: .top) }
        }
    }

    /// A click or ↩ on the outline (board 316): the turn's prompt, or a
    /// heading in its message. The view lets go of the output and sets no
    /// search mark; what is not loaded pages back first (`reveal`).
    private func outlineJump(_ target: OutlineTarget, shown: [TranscriptBlock]) {
        let turns = model.session.outline
        switch target {
        case .item(let i):
            guard turns.indices.contains(i), let seq = TranscriptOutline.target(of: turns[i]) else { return }
            goTo(seq: seq, heading: nil, shown: shown)
        case .heading(let i, let j):
            guard turns.indices.contains(i), turns[i].headings.indices.contains(j) else { return }
            let h = turns[i].headings[j]
            goTo(seq: h.seq, heading: h.index, shown: shown)
        }
    }

    private func goTo(seq: Int, heading: Int?, shown: [TranscriptBlock]) {
        // A prompt that is loaded scrolls as the pinned band does; the
        // rest goes through `reveal`, which pages back and opens folds.
        if heading == nil, shown.contains(where: { $0.isPrompt && $0.id == seq }) {
            jump(to: seq)
        } else {
            follow.letGo(reveal: model.session.revealToken)
            model.session.reveal(seq: seq, mark: false, heading: heading)
        }
    }

    /// ⌥⌘↑ / ⌥⌘↓: the previous or next prompt.
    private func stepPrompt(_ direction: Int, shown: [TranscriptBlock]) {
        let turns = model.session.outline
        let current = TranscriptOutline.current(turns, promptSeq: follow.currentPrompt)
        guard let i = TranscriptOutline.step(turns, from: current, by: direction) else { return }
        outlineJump(.item(i), shown: shown)
    }

    /// The message is at the top of the view; its heading is where the text
    /// view lays it out, known once the message is on screen.
    private func headingJump(entry: Int, index: Int) {
        Task { @MainActor in
            for _ in 0..<15 {
                try? await Task.sleep(for: .milliseconds(80))
                if let top = anchors.top(scope: entry, index: index) {
                    animate { position.scrollTo(y: max(0, follow.contentOffset + top - Space.s3)) }
                    return
                }
            }
        }
    }

    private var outlivedNote: some View {
        Text("turn ended – a background subagent keeps working, so the agent stays running and still takes a prompt", comment: "Transcript: a subagent outlives the turn")
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The transcript's derived state, computed once per change of its inputs
/// instead of in every body pass: the activity line (`ActivityLine`) and
/// the folded transcript (`TranscriptBlock.folded`, a TurnSummary per turn).
/// A pass an unrelated observable triggers – a reveal, a fact landing, the
/// scroll's geometry – finds both keys unchanged and reuses what they hold.
@MainActor final class TranscriptMemo {
    /// The activity line's inputs: the entries, the session's turn state,
    /// the open approval, the workspace, and the model name sulky's own
    /// words resolve for the last entry's call.
    private struct ActivityKey: Equatable {
        var entries: [Entry]
        var state: String?
        var turnStartedAt: Int?
        var turnTools: Int?
        var approval: Approval?
        var workspace: String
        var model: String?
        var subagentsWorking: Int
    }

    private var activityKey: ActivityKey?
    private var activityValue: ActivityLine.Activity?

    /// The folded transcript's inputs: the blocks, the fold choices, the
    /// subagents, ⌥⌘O and whether the activity line stands.
    private struct FoldKey: Equatable {
        var blocks: [TranscriptBlock]
        var open: [String: Bool]
        var runs: [String: Bool]
        var steps: [String: Bool]
        var info: [String: Subagent]
        var keepOpen: Bool
        var activity: Bool
    }

    private var foldKey: FoldKey?
    private var foldValue: [TranscriptBlock] = []

    /// `ActivityRow.activity`, kept per change of its inputs.
    func activity(_ session: SessionModel, workspace: String, modelName: ((String, String) -> String?)?) -> ActivityLine.Activity? {
        let last = session.entries.last
        let key = ActivityKey(entries: session.entries, state: session.session?.state, turnStartedAt: session.session?.turnStartedAt,
                              turnTools: session.session?.turnTools, approval: session.openApprovals.first, workspace: workspace,
                              model: last?.sulky.flatMap { modelName?($0.input?.harness ?? "", $0.input?.model ?? "") },
                              subagentsWorking: ActivityRow.workingSubagents(session))
        if let cached = activityKey, cached == key { return activityValue }
        let value = ActivityRow.activity(session, workspace: workspace, modelName: modelName)
        activityKey = key
        activityValue = value
        return value
    }

    /// `TranscriptBlock.folded`, kept per change of its inputs.
    func folded(_ blocks: [TranscriptBlock], open: [String: Bool], runs: [String: Bool], steps: [String: Bool], info: [String: Subagent],
                keepOpen: Bool, activity: Bool) -> [TranscriptBlock] {
        let key = FoldKey(blocks: blocks, open: open, runs: runs, steps: steps, info: info, keepOpen: keepOpen, activity: activity)
        if let cached = foldKey, cached == key { return foldValue }
        let value = TranscriptBlock.folded(blocks, open: open, runs: runs, steps: steps, info: info, keepOpen: keepOpen, activity: activity)
        foldKey = key
        foldValue = value
        return value
    }
}

/// The transcript's follow state (`TranscriptFollow`) and its pinned
/// prompt (`PromptBand`) for one `TranscriptView`. The scroll's geometry
/// arrives every frame: only what the band and the pill draw is observed,
/// so scrolling never runs the transcript's body again.
@MainActor @Observable final class TranscriptFollowing {
    /// The scroll view's coordinate space: prompt rows measure their place
    /// from its top.
    nonisolated static let space = "transcript"
    /// The band's height: one line of `body` with room around it.
    static let bandHeight: CGFloat = 30

    /// “New output” shows.
    private(set) var pill = false
    /// The transcript's top lies near the view: earlier entries load.
    private(set) var nearTop = false
    /// The pinned prompt and how far the next one pushed it up.
    private(set) var band: PromptBand.Pin?
    /// The prompt of the turn being read (its block's id, the entry's seq),
    /// pinned or not: the outline's rail marks the same turn the band names.
    private(set) var currentPrompt: Int?

    @ObservationIgnored private var state = TranscriptFollow()
    /// The scroll view's own `contentOffset.y`, for `scrollTo(y:)`.
    @ObservationIgnored private(set) var contentOffset: CGFloat = 0
    /// The scroll asked for from a layout callback, not yet performed.
    @ObservationIgnored private var pending: TranscriptFollow.Scroll?
    @ObservationIgnored private var order: [Int: Int] = [:]
    @ObservationIgnored private var prompts: [PromptBand.Place] = []
    @ObservationIgnored private var frames: [Int: ClosedRange<Double>] = [:]
    @ObservationIgnored private var firstVisible: Int?
    /// The shown run's rows in view, and whether an earlier run's part
    /// shows: a transcript with rows that shows none is blank (`blank`).
    @ObservationIgnored private var rowsInView = 0
    @ObservationIgnored private var earlierInView = false
    /// The ids last reported in view: counted again when the blocks change,
    /// since the report can come before the new blocks' order.
    @ObservationIgnored private var visibleIDs: [Int] = []
    @ObservationIgnored private var blank = TranscriptBlankWatch()
    /// The search-hit token at the last jump of ours: entries a search hit
    /// fetched above are its own, not a load to keep the view for.
    @ObservationIgnored private var revealSeen: Int?

    /// What the follow state needs of the scroll geometry, in whole points
    /// so sub-point jitter does not run the geometry action.
    struct Measure: Equatable {
        let geometry: TranscriptFollow.Geometry
        let contentOffset: CGFloat

        init(_ g: ScrollGeometry) {
            let insets = g.contentInsets.top + g.contentInsets.bottom
            geometry = .init(contentHeight: (g.contentSize.height + insets).rounded(), viewportHeight: g.containerSize.height.rounded(),
                             offset: (g.contentOffset.y + g.contentInsets.top).rounded())
            contentOffset = g.contentOffset.y
        }

        /// Only the rounded geometry counts: the exact offset rides along.
        static func == (a: Measure, b: Measure) -> Bool { a.geometry == b.geometry }
    }

    /// The entries' count and the last one's length: it changes as output
    /// arrives, streaming included.
    static func outputKey(_ entries: [Entry]) -> [Int] { TranscriptFollow.outputKey(entries) }

    /// The seq of your last prompt (not another agent's); -1 for none.
    static func lastPrompt(_ entries: [Entry]) -> Int {
        entries.last { $0.kind == "prompt" && $0.from == nil }?.seq ?? -1
    }

    /// What stands at the top: the first entry, the earlier runs, the
    /// fork's divider. It changes when entries load above.
    static func headKey(_ entries: [Entry], runs: Int, fork: String?) -> String {
        TranscriptFollow.headKey(entries, runs: runs, fork: fork)
    }

    /// The prompts among the shown blocks, with their places.
    static func places(_ shown: [TranscriptBlock]) -> [PromptBand.Place] {
        shown.indices.compactMap { shown[$0].isPrompt ? PromptBand.Place(id: shown[$0].id, index: $0) : nil }
    }

    func update(_ m: Measure) -> TranscriptFollow.Scroll? {
        Perf.event("transcript.geometry", log: false)
        // A jump in height (a fold, a load, rows realized) may leave the
        // view where nothing is drawn.
        if let old = state.geometry, abs(m.geometry.contentHeight - old.contentHeight) > old.viewportHeight / 2 {
            note("content \(Int(old.contentHeight)) → \(Int(m.geometry.contentHeight))")
        }
        contentOffset = m.contentOffset
        HangWatch.shared.geometry(content: m.geometry.contentHeight, viewport: m.geometry.viewportHeight, offset: m.geometry.offset)
        defer { publish() }
        let near = m.geometry.nearTop
        if nearTop != near { nearTop = near }
        return state.update(m.geometry)
    }

    /// Asks for a scroll from a layout callback: performed once, on the next
    /// turn of the main run loop, after the layout pass that asked. A scroll
    /// made inside the geometry action moves the lazy stack, which changes
    /// the geometry again within the same frame.
    func request(_ s: TranscriptFollow.Scroll?, perform: @escaping @MainActor (TranscriptFollow.Scroll) -> Void) {
        guard let s else { return }
        Perf.event("transcript.request", log: false)
        if let p = pending {
            Perf.event("transcript.merge", log: false)
            pending = p.merged(with: s)
            return
        }
        pending = s
        DispatchQueue.main.async { [weak self] in
            MainActor.assumeIsolated {
                guard let self, let p = self.pending else { return }
                self.pending = nil
                Perf.event("transcript.perform", log: false)
                perform(p)
            }
        }
    }

    func phase(person: Bool) -> TranscriptFollow.Scroll? {
        if person != state.personScrolling { note(person ? "hand on" : "hand off") }
        return state.scrollPhase(person: person)
    }

    func outputArrived() {
        state.outputArrived()
        publish()
    }

    func promptSent() -> TranscriptFollow.Scroll {
        defer { publish() }
        return state.promptSent()
    }

    func jumpToEnd() -> TranscriptFollow.Scroll {
        defer { publish() }
        return state.jumpToEnd()
    }

    /// The animation of a jump to the end is over (`TranscriptFollow.settledAtEnd`).
    func settledAtEnd() -> TranscriptFollow.Scroll? { state.settledAtEnd() }

    /// A jump elsewhere on purpose; `reveal` is the search-hit token now.
    func letGo(reveal: Int) {
        state.letGo()
        revealSeen = reveal
        publish()
    }

    /// Entries arrived above: kept in place, unless a search hit fetched
    /// them (it scrolls to its entry itself).
    func headGrew(reveal: Int) {
        if let seen = revealSeen, seen == reveal { return }
        note("entries above")
        state.headGrew()
    }

    /// Another session: following, nothing unread, nothing pinned.
    func reset(letGo: Bool) {
        note("session switch")
        state = TranscriptFollow()
        pending = nil
        if letGo { state.letGo() }
        frames = [:]
        firstVisible = nil
        rowsInView = 0
        earlierInView = false
        publish()
        pin()
    }

    func layout(ids: [Int], prompts: [PromptBand.Place]) {
        // A fold or a load, not one more streamed entry.
        if abs(ids.count - order.count) > 2 { note("rows \(order.count) → \(ids.count)") }
        order = Dictionary(ids.enumerated().map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        self.prompts = prompts
        visible(visibleIDs)
    }

    /// The view follows the output.
    var following: Bool { state.following }

    /// The shown run's blocks in view; `unblank` gets the offset to nudge
    /// at when the view stays blank (`watchBlank`).
    /// The shown run's blocks in view.
    func visible(_ ids: [Int]) {
        visibleIDs = ids
        let shown = ids.compactMap { order[$0] }
        firstVisible = shown.min()
        rowsInView = shown.count
        pin()
        watchBlank()
    }

    /// The earlier runs in view (their ids are their sessions').
    func earlierVisible(_ ids: [String]) {
        earlierInView = !ids.isEmpty
        watchBlank()
    }

    /// Something that may explain a blank view or a stall (`HangWatch`),
    /// kept for their reports.
    func note(_ what: String) {
        blank.record(what, at: ProcessInfo.processInfo.systemUptime)
        HangWatch.shared.note(what)
    }

    /// A view that went blank is checked a moment later, once the layout
    /// that made it so has settled; still blank, it is logged with where it
    /// stands and what came before, and so is its end. Only logged: the
    /// cause is still to be found (`TranscriptBlankWatch`).
    private func watchBlank() {
        let now = ProcessInfo.processInfo.systemUptime
        switch blank.rows(rowsInView, blocks: order.count, earlierRun: earlierInView, at: now) {
        case .wentBlank?:
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { [weak self] in
                MainActor.assumeIsolated {
                    guard let self, self.blank.stillBlank() else { return }
                    let report = self.blankReport()
                    Perf.logger.notice("transcript.blank \(report, privacy: .public)")
                    NotificationCenter.default.post(name: .transcriptBlank, object: report)
                }
            }
        case .drewAgain(let after)?:
            Perf.logger.notice("transcript.blank ended after \(after, format: .fixed(precision: 1), privacy: .public)s · \(self.blankReport(), privacy: .public)")
        case nil:
            break
        }
    }

    private func blankReport() -> String {
        blank.report(now: ProcessInfo.processInfo.systemUptime, geometry: state.geometry, rows: rowsInView, blocks: order.count,
                     following: state.following, hand: state.personScrolling)
    }

    /// The app and its windows coming and going, for the blank view's
    /// report: active or not, a window shown or covered, the display
    /// waking, another Space.
    static let systemEvents: AnyPublisher<String, Never> = {
        let app = NotificationCenter.default, ws = NSWorkspace.shared.notificationCenter
        func on(_ c: NotificationCenter, _ name: Foundation.Notification.Name, _ what: @escaping (Foundation.Notification) -> String) -> AnyPublisher<String, Never> {
            c.publisher(for: name).map(what).eraseToAnyPublisher()
        }
        return Publishers.MergeMany([
            on(app, NSApplication.didBecomeActiveNotification) { _ in "app active" },
            on(app, NSApplication.didResignActiveNotification) { _ in "app inactive" },
            on(app, NSWindow.didChangeOcclusionStateNotification) { n in
                let w = n.object as? NSWindow
                return "window \(w?.title ?? "?") \(w?.occlusionState.contains(.visible) == true ? "shown" : "covered")"
            },
            on(app, NSWindow.didDeminiaturizeNotification) { _ in "window out of the Dock" },
            on(ws, NSWorkspace.screensDidWakeNotification) { _ in "display woke" },
            on(ws, NSWorkspace.activeSpaceDidChangeNotification) { _ in "another Space" },
        ]).eraseToAnyPublisher()
    }()

    /// A prompt row's place from the view's top; nil once it left the
    /// lazy list.
    func frame(_ id: Int, _ f: ClosedRange<Double>?) {
        guard frames[id] != f else { return }
        frames[id] = f
        pin()
    }

    /// A laid-out prompt's top in the content, for `scrollTo(y:)`.
    func contentY(of id: Int) -> CGFloat? {
        frames[id].map { contentOffset + $0.lowerBound }
    }

    private func publish() {
        let p = state.showsNewOutput
        if pill != p { pill = p }
    }

    private func pin() {
        let p = PromptBand.pin(prompts: prompts, firstVisible: firstVisible, frames: frames,
                               height: Self.bandHeight, gap: StepTrail.blockGap)
        if band != p { band = p }
        let c = PromptBand.current(prompts: prompts, firstVisible: firstVisible)
        if currentPrompt != c { currentPrompt = c }
    }
}

/// A prompt row tells the band where it stands.
private struct PromptFrame: ViewModifier {
    let id: Int
    let on: Bool
    let follow: TranscriptFollowing

    func body(content: Content) -> some View {
        if on {
            content
                .onGeometryChange(for: ClosedRange<Double>.self) { p in
                    let f = p.frame(in: .named(TranscriptFollowing.space))
                    let top = Double(f.minY).rounded()
                    return top...max(top, Double(f.maxY).rounded())
                } action: { follow.frame(id, $0) }
                .onDisappear { follow.frame(id, nil) }
        } else {
            content
        }
    }
}

/// The prompt of the turn being read, pinned in one line at the top once
/// its bubble scrolled away: opaque `window`, a 0.5 pt `line` hairline
/// below, “Turn 4” and its time in `meta` `dim`. A click goes back to the
/// whole prompt.
private struct PromptBandView: View {
    let follow: TranscriptFollowing
    let shown: [TranscriptBlock]
    var trailing: CGFloat = Space.s6
    let jump: (Int) -> Void
    @Environment(AppModel.self) private var model

    var body: some View {
        if let pin = follow.band, let i = shown.firstIndex(where: { $0.id == pin.id }), case .prompt(let e) = shown[i] {
            let number = Self.number(after: i, in: shown, facts: model.session.turnFacts)
            Button { jump(pin.id) } label: {
                HStack(spacing: Space.s3) {
                    if let number {
                        Text("Turn \(number)", comment: "Transcript: the pinned prompt's turn").font(.style(.meta)).foregroundStyle(Palette.dim)
                            .fixedSize()
                    }
                    Text(verbatim: Self.oneLine(e.text))
                        .font(.style(.body))
                        .foregroundStyle(Palette.ink)
                        .lineLimit(1).truncationMode(.tail)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if e.ts > 0 {
                        Text(verbatim: clockTime(unixSeconds: e.ts / 1000)).font(.style(.meta)).foregroundStyle(Palette.dim)
                            .fixedSize()
                    }
                }
                .padding(.leading, Space.s6).padding(.trailing, trailing)
                .frame(maxWidth: .infinity)
                .frame(height: TranscriptFollowing.bandHeight)
                .background(Palette.window)
                .overlay(alignment: .bottom) { Rectangle().fill(Palette.line).frame(height: 0.5) }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .offset(y: pin.y)
            // Pushed up by the next prompt: never over the header above.
            .clipped()
            .help(Text("Back to this prompt", comment: "Transcript: the pinned prompt's tooltip"))
            .accessibilityLabel(number.map { Text("Back to the prompt of turn \($0): \(e.text)", comment: "Transcript for VoiceOver: the pinned prompt") }
                                ?? Text("Back to the prompt: \(e.text)", comment: "Transcript for VoiceOver: the pinned prompt of the running turn"))
            .accessibilityIdentifier("transcript.pinnedPrompt")
        }
    }

    /// The number of the turn a prompt starts: its turn end's, once the
    /// turn ended (the running turn has none yet).
    static func number(after i: Int, in shown: [TranscriptBlock], facts: [Int: TurnFact]) -> Int? {
        for b in shown[(i + 1)...] {
            switch b {
            case .prompt: return nil
            case .turnEnd(let e, _, _): return facts[e.seq]?.number
            default: continue
            }
        }
        return nil
    }

    /// The prompt in one line: its line breaks as spaces.
    static func oneLine(_ s: String) -> String { PromptBand.oneLine(s) }
}

/// “New output” above the composer while the view is let go and output
/// arrived: `raised`, a 0.5 pt `line-strong` edge, no shadow. A click or
/// ⌘↓ jumps to the end and follows again.
private struct NewOutputPill: View {
    let follow: TranscriptFollowing
    let jump: () -> Void

    var body: some View {
        if follow.pill {
            Button(action: jump) {
                HStack(spacing: Space.s1 + 2) {
                    Image(systemName: "arrow.down").accessibilityHidden(true)
                    Text("New output", comment: "Transcript: the pill that jumps to output that arrived below")
                }
                .font(.style(.meta))
                .foregroundStyle(Palette.ink)
                .padding(.horizontal, Space.s3)
                .frame(height: 24)
                .background(Palette.raised, in: Capsule())
                .overlay(Capsule().strokeBorder(Palette.lineStrong, lineWidth: 0.5))
                .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .padding(.bottom, Space.s3)
            .help(AppCommand.command(.transcriptEnd).tooltip)
            .accessibilityLabel(Text("Jump to new output", comment: "Transcript for VoiceOver: the New output pill"))
            .accessibilityIdentifier("transcript.newOutput")
        }
    }
}

/// Loads what came before while the transcript's top is near the view:
/// the run's older entries, then the workspace's earlier runs; again after
/// each load while it stays near. Kept out of the lazy stack, whose rows
/// appear again each time it lays them out anew.
private struct EarlierLoader: View {
    let follow: TranscriptFollowing
    let session: SessionModel

    private struct Key: Equatable {
        let loads: Int
        let near: Bool
        let can: Bool
    }

    var body: some View {
        let can = session.canLoadEarlier && !session.blocks.isEmpty
        Color.clear
            .task(id: Key(loads: session.earlierLoads, near: follow.nearTop, can: can)) {
                guard follow.nearTop, session.canLoadEarlier, !session.blocks.isEmpty else { return }
                await session.loadEarlier()
            }
            .accessibilityHidden(true)
    }
}

/// An earlier run's blocks, followed by the divider of the
/// run after it – except after the newest, whose divider stands before the
/// shown run's entries. The session and the divider are passed in: a lazy
/// row SwiftUI updates after detaching it has no environment to read.
/// Equatable on the run, the divider and the fold choices, so a body pass
/// that changed none of them skips the row and its run is not folded again.
private struct EarlierRunView: View, Equatable {
    let run: EarlierRun
    let session: SessionModel
    let paths: PathDisplay
    let divider: String?
    /// The fold choices the run's blocks fold with (`TurnFolds`), passed in
    /// so equality sees a fold the person made in this run.
    let open: [String: Bool]
    let runs: [String: Bool]
    let steps: [String: Bool]

    static func == (a: Self, b: Self) -> Bool {
        a.run == b.run && a.paths == b.paths && a.divider == b.divider && a.open == b.open && a.runs == b.runs && a.steps == b.steps && a.session === b.session
    }

    var body: some View {
        VStack(alignment: .leading, spacing: StepTrail.blockGap) {
            ForEach(TranscriptBlock.folded(run.blocks, open: open, runs: runs, steps: steps, run: run.id)) { TranscriptBlockView(block: $0, marks: []) }
        }
        .environment(\.markdownMemo, session.markdown)
        .environment(\.turnFolds, session.turnFolds)
        .environment(\.toolOutputs, session.runToolOutputs(run.id))
        .environment(\.pathDisplay, paths)
        .environment(\.startWarnings, run.session.warnings)
        .opacity(0.85)
        if let divider { RunDividerView(text: divider) }
    }
}

/// “restarted · OpenCode · today 14:02” between two runs, in `meta`.
struct RunDividerView: View {
    let text: String

    var body: some View {
        HStack(spacing: Space.s2) {
            Rectangle().fill(Palette.line).frame(height: 1)
            Text(verbatim: text).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).fixedSize()
            Rectangle().fill(Palette.line).frame(height: 1)
        }
        .padding(.vertical, Space.s1)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("transcript.runDivider")
    }
}

// MARK: - Cards

/// The card above the composer: the approval card, or the ask card of a
/// state that needs you.
struct SessionCard: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    var body: some View {
        let s = model.session
        let keys = model.settings.singleKeyShortcuts
        Group {
            if let approval = s.openApprovals.first, approval.isQuestion {
                QuestionCard(approval: approval, harness: (s.session ?? row.session)?.harness ?? "", showKeys: keys)
                    .id(approval.id)
            } else if let approval = s.openApprovals.first {
                ApprovalCard(approval: approval, count: s.openApprovals.count, showKeys: keys,
                             decide: { kind, option in Task { await model.decide(approval, decision: kind, optionID: option) } },
                             denyWithReason: { NotificationCenter.default.post(name: .denyWithReason, object: nil) },
                             consequence: { kind, _ in model.planConsequence(ref: row.ref, kind: kind) },
                             readPlan: model.canReadPlan(row.ref) ? { model.readPlan(ref: row.ref) } : nil)
            } else if let offer = model.shownRuleOffer {
                // Where the approval you just answered was (SuggestedRule).
                SuggestedRuleCard(offer: offer, showKeys: keys,
                                  create: { Task { await model.createRule() } }, notNow: { model.declineRule() }, edit: { model.editRule() })
            } else {
                VStack(spacing: 10) {
                    if let session = s.session ?? row.session { askCard(session, keys: keys) }
                    // An agent's pull request proposal: Open or Decline.
                    if let p = model.proposal(for: row.ref), !p.isSnoozed { ProposalCard(entry: p) }
                    // A workspace its agent proposed: one card at a time.
                    if let p = model.shownWorkspaceProposal(for: row.ref) {
                        let all = model.workspaceProposals(for: row.ref)
                        WorkspaceProposalCard(entry: p, index: (all.firstIndex { $0.id == p.id } ?? 0) + 1, count: all.count,
                                              parentBranch: row.workspace.repos.first(where: \.isGit)?.branch ?? "")
                            .id(p.id)
                    }
                }
            }
        }
        .padding(.horizontal, Space.s6)
        .padding(.bottom, 10)
    }

    /// “The last event was terraform plan at 13:45. The agent
    /// may be stuck.”
    private var stalledText: String? {
        guard let last = model.session.entries.last(where: { $0.kind == "tool_call" }), !last.text.isEmpty else {
            return String(localized: "The agent may be stuck.", comment: "Ask card: stalled")
        }
        // Backticks: the command in SF Mono (AskCard codeSpans).
        let command = stripGlyph(last.text).replacingOccurrences(of: "`", with: "'")
        return String(localized: "The last event was `\(command)` at \(clockTime(unixSeconds: last.ts / 1000)). The agent may be stuck.", comment: "Ask card: stalled; the backticks set the command in SF Mono")
    }

    @ViewBuilder private func askCard(_ session: Session, keys: Bool) -> some View {
        let since = String(localized: "\(age(since: session.stateSince)) ago", comment: "Ask card: since when")
        switch session.state {
        case SessionState.setupFailed:
            AskCard(state: session.state, label: LocalizedStringResource("Setup failed", comment: "Ask card"),
                    meta: [row.workspace.stateMessage?.args["command"] ?? Ask.failedCommand(row.workspace.stateDetail), age(since: session.stateSince)].filter { !$0.isEmpty },
                    code: session.lastError.isEmpty ? nil : session.lastError,
                    actions: [
                        // The same card as before a session existed.
                        CardAction(title: LocalizedStringResource("Open Setup Terminal", comment: "Ask card"),
                                   key: AppCommand.command(.openTerminal).shortcut?.display) { model.openTerminal(ref: row.ref, name: "setup") },
                        CardAction(title: LocalizedStringResource("Rerun Setup", comment: "Ask card"), key: "u", role: .primary) {
                            Task { await model.retrySetup(ref: row.ref) }
                        },
                    ], showKeys: keys)
        case SessionState.rateLimited:
            // When it resets in the head, the agent's words and
            // what sulky can do in the body; Show Usage and Send at Reset… p.
            AskCard(state: session.state, label: LocalizedStringResource("Rate limit", comment: "Ask card"),
                    meta: [session.rateLimitResetsAt > 0 ? Ask.resetPhrase(session.rateLimitResetsAt) : since],
                    text: [Ask.lastLine(session.lastError), session.rateLimitResetsAt > 0
                        ? String(localized: "sulky can hold your next prompt and send it when the window resets.", comment: "Ask card: rate limit") : ""]
                        .filter { !$0.isEmpty }.joined(separator: " "),
                    actions: [
                        CardAction(title: LocalizedStringResource("Show Usage", comment: "Ask card"), key: AppCommand.command(.usage).shortcut?.display) {
                            AppCommand.command(.usage).run(model)
                        },
                    ] + (session.rateLimitResetsAt > 0 && session.promptQueuedFor == 0 ? [
                        CardAction(title: LocalizedStringResource("Send at Reset…", comment: "Ask card: write what to send when the limit resets"), key: "p", role: .primary) {
                            NotificationCenter.default.post(name: .focusComposer, object: nil)
                        },
                    ] : []), showKeys: keys)
        case SessionState.stalled:
            // How long it has been quiet and the last thing it did;
            // Nudge… writes to it after the turn, Cancel Turn stops it.
            AskCard(state: session.state, label: LocalizedStringResource("Stalled", comment: "Ask card"),
                    meta: [String(localized: "no output for \(age(since: session.stateSince))", comment: "Ask card: stalled")],
                    text: stalledText,
                    actions: [
                        CardAction(title: LocalizedStringResource("Nudge…", comment: "Ask card: write to a stalled agent"), key: "p", identifier: "ask.nudge") {
                            NotificationCenter.default.post(name: .focusComposer, object: nil)
                        },
                        CardAction(title: LocalizedStringResource("Cancel Turn", comment: "Ask card"), key: "c", role: .primary, identifier: "ask.cancelTurn") {
                            Task { await model.session.cancelTurn() }
                        },
                    ], showKeys: keys, codeSpans: true)
        case SessionState.error where session.endedAt > 0:
            // The next prompt brings it back; Reclaim does it
            // without one.
            AskCard(state: session.state, label: LocalizedStringResource("The agent exited", comment: "Ask card: the harness ended by itself"), meta: [since],
                    text: [session.lastError.isEmpty ? nil : said(session.lastErrorMessage, else: Ask.lastLine(session.lastError)) + ".",
                           String(localized: "Your next prompt starts \(harnessName(session.harness)) again and loads the conversation.", comment: "Ask card: an error that ended the harness")]
                        .compactMap { $0 }.joined(separator: " "),
                    actions: [
                        CardAction(title: LocalizedStringResource("Open Log", comment: "Ask card")) { AppCommand.command(.openLog).run(model) },
                        CardAction(title: LocalizedStringResource("Reclaim", comment: "Ask card"), key: "R") {
                            Task { await model.session.reclaim() }
                        },
                    ], showKeys: keys)
        case SessionState.error:
            AskCard(state: session.state, label: LocalizedStringResource("Error", comment: "Ask card"), meta: [since],
                    text: session.lastError.isEmpty ? nil : said(session.lastErrorMessage, else: Ask.lastLine(session.lastError)),
                    actions: [
                        CardAction(title: LocalizedStringResource("Open Log", comment: "Ask card")) { AppCommand.command(.openLog).run(model) },
                        CardAction(title: LocalizedStringResource("Reclaim", comment: "Ask card"), key: "R", role: .primary) {
                            Task { await model.session.reclaim() }
                        },
                    ], showKeys: keys)
        case SessionState.external:
            // With a daemon on another machine the resume command runs there:
            // the card shows the `ssh -t` line that runs it from this Mac
            // (board 523).
            let alias = model.filesAreLocal ? nil : model.editorSSHHost
            let host = model.portsHost
            let command = session.resumeHint.isEmpty ? nil : alias.map { HandOff.sshCommand(host: $0, resume: session.resumeHint) } ?? session.resumeHint
            AskCard(state: session.state, label: LocalizedStringResource("Handed off to your terminal", comment: "Ask card"),
                    meta: [String(localized: "since \(clockTime(unixSeconds: session.stateSince / 1000))", comment: "Ask card: handed off since a time")],
                    text: alias != nil
                        ? String(localized: "Continue on \(host), where the files are; sulky sends it nothing until you reclaim it.", comment: "Ask card: handed off, the daemon on another machine")
                        : String(localized: "Continue there; sulky sends it nothing until you reclaim it.", comment: "Ask card: handed off"),
                    code: command,
                    codeNote: command != nil && alias != nil
                        ? String(localized: "run on \(host) · from a terminal on this Mac, it connects and resumes there", comment: "Ask card: handed off, where the command runs")
                        : nil,
                    actions: [
                        CardAction(title: LocalizedStringResource("Copy", comment: "Ask card"), identifier: "ask.copy") {
                            AppRuntime.pasteboard.clearContents()
                            AppRuntime.pasteboard.setString(command ?? session.resumeHint, forType: .string)
                        },
                        CardAction(title: LocalizedStringResource("Reclaim", comment: "Ask card"), key: "R", role: .primary, identifier: "ask.reclaim") { Task { await model.session.reclaim() } },
                    ], showKeys: keys)
        default:
            EmptyView()
        }
    }
}

// MARK: - Composer

// The composer is `Composer` in Components/Composer.swift.

/// The agent's live checklist of the shown session, pinned above the cards
/// and the composer while a turn runs; nothing otherwise. The markdown plan
/// is the header's Plan chip and a row at the end of its turn in the
/// transcript.
struct PlanRow: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if let s = model.session.session, PlanList.shows(s, turnRunning: model.session.turnRunning) {
            PlanList(entries: s.plan)
                .id(s.id)
                .padding(.horizontal, Space.s6)
                .padding(.bottom, 6)
        }
    }
}

/// The activity line of the shown session while a turn runs, under the
/// running turn, off its spine (ActivityLine).
struct ActivityRow: View {
    let activity: ActivityLine.Activity
    var trail = TrailLink.none

    var body: some View {
        ActivityLine(activity: activity)
            .accessibilityIdentifier("transcript.activity")
            .joinedOnTrail(trail)
    }

    /// What the agent does now; nil while no turn runs and while a
    /// permission waits on you: the waiting call ends the spine then, and
    /// the card below says the rest.
    static func activity(_ session: SessionModel, workspace: String, modelName: ((String, String) -> String?)? = nil) -> ActivityLine.Activity? {
        guard let s = session.session,
              var a = ActivityLine.Activity.from(session.entries, session: s, approval: session.openApprovals.first, modelName: modelName,
                                                 subagentsWorking: session.subagents.isEmpty ? nil : workingSubagents(session)),
              !a.waitingForYou else { return nil }
        a.workspace = workspace
        return a
    }

    /// The session's subagents that run or wait.
    static func workingSubagents(_ session: SessionModel) -> Int {
        session.subagents.filter { !SubagentTree.ended($0.status) }.count
    }
}

extension Foundation.Notification.Name {
    /// Deny with Reason…: the composer sends its text as the reason.
    static let denyWithReason = Foundation.Notification.Name("io.sulky.denyWithReason")
    /// Send at Reset and the like: the composer sends what it holds.
    static let sendComposer = Foundation.Notification.Name("io.sulky.sendComposer")
    /// Tell another workspace…, Add to Prompt, Ask the Agent About This
    /// File…: text to add to the composer (`text`) and a file to attach
    /// (`attach`, an absolute path); nothing is sent.
    static let prefillComposer = Foundation.Notification.Name("io.sulky.prefillComposer")
    /// A prompt sent after a confirmation: the composer empties.
    static let composerSent = Foundation.Notification.Name("io.sulky.composerSent")
    /// ⇧⌘D: start or stop dictation in the composer.
    static let toggleDictation = Foundation.Notification.Name("io.sulky.toggleDictation")
    /// ⌘↑: the transcript to its top; it lets go of the output.
    static let transcriptTop = Foundation.Notification.Name("io.sulky.transcriptTop")
    /// A blank transcript was logged (`TranscriptBlankWatch`); its report
    /// is the object. Tests listen for it.
    static let transcriptBlank = Foundation.Notification.Name("io.sulky.transcriptBlank")
    /// ⌘↓: the transcript to its end; it follows the output again.
    static let transcriptEnd = Foundation.Notification.Name("io.sulky.transcriptEnd")
}

extension EnvironmentValues {
    /// The animation of the person's jumps in the transcript (⌘↑, ⌘↓, the
    /// pinned prompt). Tests give one that never arrives, as none does
    /// while the display sleeps.
    @Entry var transcriptJumpAnimation: Animation = .smooth(duration: 0.3)
    /// Whether the display sleeps (nothing draws, so no animation moves);
    /// nil asks the main display. Tests say so without putting the
    /// person's display to sleep.
    @Entry var displayAsleep: Bool? = nil
}

/// The result line in the session: between the cards and the composer,
/// where the action happened.
struct ResultSlot: View {
    @Environment(AppModel.self) private var model
    let ref: String

    var body: some View {
        // Start warnings stand in the transcript, at their run's start; only
        // one that no entry carries (a shim without start_warnings) shows
        // here, once the transcript is read.
        let shown = model.session.row?.ref == ref && !model.session.loading
        let warnings = shown ? StartWarnings.uncarried(known: model.session.session?.warnings ?? [], entries: model.session.entries,
                                                       complete: !model.session.olderInRun) : []
        VStack(spacing: 0) {
            ForEach(warnings, id: \.self) { warning in
                ResultLine(message: ResultMessage(ok: false, text: warning), warning: true)
                    .accessibilityIdentifier("session.startWarning")
            }
            if let result = model.result, !warnings.contains(result.text) {
                ResultLine(message: result)
                    .transition(.opacity)
            }
            // Files uploading for a daemon on another machine, or one that blocks sending (board 404).
            if shown {
                UploadStripLine(strip: model.composer(for: ref).uploads.strip, host: model.filesAreLocal ? nil : model.remoteHost)
            }
        }
        .padding(.horizontal, Space.s2)
    }
}

/// A workspace whose setup runs or failed: the setup terminal's
/// tail live; while it runs a session held for it waits (`start_pending`:
/// the daemon starts it when setup is ready, after a failure once a rerun
/// succeeds), a failure says what failed and offers the terminal and a
/// rerun.
struct SetupView: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @State private var tail = ""

    /// Setup runs or failed before any run, or the held start failed and
    /// nothing runs (the card offers Retry).
    static func shows(_ row: BoardRow) -> Bool {
        if row.workspace.startFailed { return row.session?.isActive != true }
        return row.session == nil && (row.workspace.state == WorkspaceState.settingUp || row.workspace.state == WorkspaceState.error)
    }

    var body: some View {
        let failed = row.workspace.state == WorkspaceState.error
        let startFailed = row.workspace.startFailed
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: row.workspace.displayTitle).font(.style(.title)).foregroundStyle(Palette.ink)
                    HStack(spacing: 6) {
                        if startFailed {
                            Dot(color: Palette.red, size: Layout.dot)
                            Text("agent did not start", comment: "Session header: a held start failed").fontWeight(.medium).foregroundStyle(Palette.ink)
                        } else if failed {
                            StateBadge(state: SessionState.setupFailed, variant: .header)
                        } else {
                            Dot(color: Palette.gray, size: Layout.dot, hollow: true)
                            Text("setting up", comment: "Session header while setup runs").fontWeight(.medium).foregroundStyle(Palette.ink)
                        }
                        Text(verbatim: "·")
                        Text(verbatim: age(since: row.workspace.stateSince)).monospacedDigit()
                        Text(verbatim: "·")
                        Text(verbatim: row.project.name.isEmpty ? row.project.id : row.project.name)
                    }
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                }
                Spacer()
                if failed {
                    Button { AppCommand.command(.rerunSetup).run(model) } label: { Image(systemName: "arrow.clockwise").frame(width: 28, height: 28) }
                        .buttonStyle(.borderless)
                        .foregroundStyle(Palette.dim)
                        .help(Text(verbatim: AppCommand.command(.rerunSetup).tooltip))
                }
            }
            .padding(.horizontal, Space.s6)
            .padding(.top, Space.s4)
            .padding(.bottom, 14)
            ScrollView {
                if !tail.isEmpty {
                    CodeBlock(text: tail)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .defaultScrollAnchor(.bottom)
            .padding(.horizontal, Space.s6)
            .padding(.vertical, Space.s4)
            if startFailed {
                // The held start was refused when it was due (an unknown
                // harness, a missing key): setup is fine, the agent did not
                // start. Retry starts it again with the held prompt.
                AskCard(state: SessionState.setupFailed, label: LocalizedStringResource("Agent did not start", comment: "Ask card: a held start failed"),
                        meta: [String(localized: "\(age(since: row.workspace.stateSince)) ago", comment: "Ask card: when")],
                        text: [said(row.workspace.stateMessage, else: row.workspace.stateDetail),
                               String(localized: "Your prompt is kept; Retry starts the agent with it.", comment: "Ask card: a held start failed")].joined(separator: " "),
                        actions: [
                            CardAction(title: LocalizedStringResource("Settings…", comment: "Ask card: a held start failed, fix the harness")) {
                                model.settingsTab = .harnesses
                                model.openSettings?()
                            },
                            CardAction(title: LocalizedStringResource("Retry", comment: "Ask card: start the agent again"), key: "u", role: .primary,
                                       identifier: "setup.retryStart") {
                                Task { await model.retrySetup(ref: row.ref) }
                            },
                        ], showKeys: model.settings.singleKeyShortcuts)
                    .padding(.horizontal, Space.s6)
                    .padding(.bottom, Space.s4)
            } else if failed {
                AskCard(state: SessionState.setupFailed, label: LocalizedStringResource("Setup failed", comment: "Ask card"),
                        meta: [String(localized: "\(age(since: row.workspace.stateSince)) ago", comment: "Ask card: when")],
                        text: failureText,
                        actions: [
                            CardAction(title: LocalizedStringResource("Open Setup Terminal", comment: "Ask card"),
                                       key: AppCommand.command(.openTerminal).shortcut?.display) { model.openTerminal(ref: row.ref, name: "setup") },
                            CardAction(title: LocalizedStringResource("Rerun Setup", comment: "Ask card"), key: "u", role: .primary) {
                                AppCommand.command(.rerunSetup).run(model)
                            },
                        ], showKeys: model.settings.singleKeyShortcuts)
                    .padding(.horizontal, Space.s6)
                    .padding(.bottom, Space.s4)
            } else {
                Rectangle().fill(Palette.line).frame(height: 1)
                Group {
                    if row.workspace.startPending {
                        Text("the agent starts when setup is ready", comment: "Bottom of a workspace whose setup runs")
                    } else {
                        Text("you can write to the agent once setup is ready", comment: "Bottom of a workspace whose setup runs, no session waits for it")
                    }
                }
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, Space.s6)
                .padding(.vertical, Space.s3)
            }
        }
        .task(id: row.workspace.state) { await follow() }
    }

    /// What failed, and that a held session waits for a rerun that succeeds.
    private var failureText: String? {
        let failed = row.workspace.stateDetail.isEmpty ? nil : said(row.workspace.stateMessage, else: row.workspace.stateDetail)
        guard row.workspace.startPending else { return failed }
        let waits = String(localized: "The agent starts once a rerun of setup succeeds.", comment: "Ask card: setup failed, a session start waits for it")
        return [failed, waits].compactMap { $0 }.joined(separator: " ")
    }

    /// The setup terminal's output, read again while setup runs.
    private func follow() async {
        let id = row.workspace.id + ":setup"
        repeat {
            if let r = try? await model.client.call(SulkyMethods.terminalRead, TerminalID(id: id)) {
                tail = Self.lastLines(String(decoding: r.output, as: UTF8.self), 12)
            }
            if row.workspace.state != WorkspaceState.settingUp { return }
            try? await Task.sleep(for: .seconds(1))
        } while !Task.isCancelled
    }

    /// The last lines of terminal output, without escape sequences.
    static func lastLines(_ s: String, _ n: Int) -> String {
        ShellRun.plain(s).split(separator: "\n", omittingEmptySubsequences: false).suffix(n).joined(separator: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }
}
