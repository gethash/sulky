import Observation
import SulkyKit
import SwiftUI

/// The session the detail shows: its transcript, open approvals, options
/// and commands, live through a feed on `session:<id>`.
///
/// Live frames (`session.event`) trigger a fresh `session.transcript`
/// (coalesced): the daemon folds chunks into entries, and the app does not
/// repeat that fold. Only what a frame says whole shows at once: a prompt
/// with its sender, a call of sulky's tools with its state (`applyLive`);
/// `session.queued` carries the held prompts and needs no transcript.
@Observable final class SessionModel {
    private(set) var row: BoardRow?
    private(set) var session: Session?
    private(set) var entries: [Entry] = []
    /// The transcript as blocks, built where `entries` changes instead of
    /// in every body pass.
    private(set) var blocks: [TranscriptBlock] = []
    /// `EditHunks.key` of the shown entries, for the transcript's task.
    private(set) var editHunksKey = ""
    /// The session whose entries are shown. After a switch the previous
    /// session's stay on screen (dimmed, `isStale`) until the new snapshot
    /// replaces them in one frame, instead of an empty pane and a spinner.
    private(set) var shownID: String?
    /// The agent's words as Markdown, parsed once per entry text.
    let markdown = MarkdownMemo()
    private(set) var approvals: [Approval] = []
    private(set) var options: SessionOptions? {
        didSet {
            if let o = options, !o.stops.isEmpty, let key = stopsKey { knownStops[key] = o.stops }
        }
    }
    /// The stops last seen per project and harness, for the mode button's
    /// layout only (`buttonStops`): it keeps its place while a session's
    /// options load again after a switch. Their lock and availability are
    /// another session's, so nothing cycles or sets a stop from them.
    @ObservationIgnored private var knownStops: [String: [Stop]] = [:]
    private(set) var commands: [AgentCommand] = []
    /// The session's subagents (`session.subagents`), in the order they
    /// started: the Subagents chip and its popover.
    private(set) var subagents: [Subagent] = [] {
        didSet {
            subagentsByID = Dictionary(subagents.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
            // A subagent that left the list takes its lane along.
            app?.retainLanes(Set(subagentsByID.keys))
        }
    }
    /// `subagents` by id, for the transcript's heads.
    private(set) var subagentsByID: [String: Subagent] = [:]
    /// The branches the person opened or closed in this session.
    private(set) var subagentFolds = SubagentFolds()
    /// The finished turns the person opened or closed in this session and
    /// its earlier runs.
    private(set) var turnFolds = TurnFolds()
    /// The gallery's subagent transcripts, by id: the focus shows them
    /// without a daemon.
    @ObservationIgnored var stagedSubagentEntries: [String: [Entry]] = [:]
    @ObservationIgnored private var subagentsLoading = false
    @ObservationIgnored private var subagentsDirty = false
    /// `session.subagents` calls made, for tests of the coalescing.
    @ObservationIgnored private(set) var subagentLoads = 0
    /// One row per finished turn, for the context popover (fetched when it
    /// opens and when the daemon records a turn).
    private(set) var history: [Turn] = [] {
        // The row comes before its session's history (`show`, `stage`).
        didSet {
            turnFacts = TurnFact.facts(history, kind: row?.workspace.kind ?? "")
            historyBeforeFirst = false // set after it, with the history it came with
        }
    }
    /// `session.context_history`'s `before_first`: Rewind can go back to
    /// before the first turn too.
    private(set) var historyBeforeFirst = false
    /// Every turn of the shown run with its prompt, facts and the agent's
    /// headings, complete past the loaded tail (`session.outline`): the
    /// transcript's rail and its list. Dropped with the session.
    private(set) var outline: [OutlineTurn] = []
    @ObservationIgnored private var outlineLoading = false
    @ObservationIgnored private var outlineDirty = false
    /// `session.outline` calls made, for tests of the coalescing.
    @ObservationIgnored private(set) var outlineLoads = 0
    /// The last prompt and turn end of the shown entries: the outline is
    /// read again when either moves.
    @ObservationIgnored private var outlineKey = [0, 0]
    /// The turn dividers' facts from `history`, kept with it so the
    /// transcript's environment stays the same between body passes.
    private(set) var turnFacts: [Int: TurnFact] = [:]
    /// Opens the Diff window on a turn (by the seq that ended it): set once
    /// by the app model.
    @ObservationIgnored var openTurnDiff: ((Int) -> Void)?
    /// `openTurnDiff` for the transcript's environment: equal while the
    /// same session is shown, so the turn dividers do not redraw each pass.
    var turnDiffAction: EnvironmentAction<Int>? {
        openTurnDiff.map { EnvironmentAction(id: shownID ?? "", $0) }
    }
    /// Opens the Diff window on a turn at a file (`DiffFile.id`): set once
    /// by the app model.
    @ObservationIgnored var openTurnFileDiff: ((TurnFileTarget) -> Void)?
    /// `openTurnFileDiff` for the transcript's environment.
    var turnFileAction: EnvironmentAction<TurnFileTarget>? {
        openTurnFileDiff.map { EnvironmentAction(id: shownID ?? "", $0) }
    }
    /// The hunks each edit wrote, by tool call id (`EditHunks`).
    private(set) var editHunks: [String: Int] = [:]
    /// The hunks each edit folds open to, with their lines (EditPatch).
    private(set) var editPatches: [String: EditHunks.Patch] = [:]
    /// The lines each edit added and removed, as the daemon counts them
    /// (`EditHunks.lines`), by tool call id.
    private(set) var editLines: [String: EditHunks.Lines] = [:]
    /// The edits the person folded open in this session.
    private(set) var editFolds = EditFolds()
    /// The tool calls whose output the person opened in the shown
    /// session, with the output fetched for them.
    private(set) var toolOutputs = ToolOutputs(session: "") { _, _ in nil }
    /// The same for the earlier runs shown above it, by session id.
    @ObservationIgnored private var runOutputs: [String: ToolOutputs] = [:]
    /// What the shown session's finished turns changed (TurnChanges), made
    /// when the shown session changes.
    private(set) var turnChanges: TurnChangesStore?
    private(set) var loading = false
    /// How the shown session's feed is doing, for a test's failure message:
    /// connected (its snapshot not yet in), a snapshot being prepared or
    /// shown, or the last error it retries after. Nothing shows it.
    @ObservationIgnored private(set) var feedState = ""
    /// The workspace's earlier runs loaded so far, newest
    /// first: scrolling up past the first entry loads the one before.
    private(set) var earlierRuns: [EarlierRun] = []
    /// No run before the oldest loaded one.
    private(set) var noEarlierRuns = false
    /// Which run comes next upward and what the dividers say (RunPager):
    /// made at the first load, dropped with the run shown.
    private(set) var pager: RunPager?
    /// The run each forked run was copied from, by the fork's id: not
    /// loaded as an earlier run (the fork's transcript starts with it),
    /// named by the fork's divider instead.
    var forkSources: [String: Session] { pager?.forkSources ?? [:] }
    /// Changes with every load at the top, so the top row loads again
    /// while it stays in view (`TranscriptView`).
    private(set) var earlierLoads = 0
    /// The shown run has entries before the loaded ones.
    private(set) var olderInRun = false
    @ObservationIgnored private var loadingEarlier = false
    /// The entry a search hit jumped to: the transcript scrolls to it and
    /// marks it; `revealToken` changes with every jump, also to the same one.
    private(set) var revealSeq: Int?
    /// The hit's matched words, underlined in the entry.
    private(set) var revealWords: [String] = []
    private(set) var revealToken = 0
    /// The jump marks its entry (a search hit); the outline's does not: it
    /// lands the entry at the top and leaves nothing behind.
    private(set) var revealMark = true
    /// An outline jump to a heading: its place among the message's
    /// top-level headings, found in the text once the message is laid out.
    private(set) var revealHeading: Int?
    /// The stop the person asked for that the daemon has not confirmed
    /// yet: ⇧⇥ moves on from it and the ring shows it.
    private(set) var pendingStop: String?
    /// Changes with every ⇧⇥.
    private(set) var ringToken = 0
    /// The ring shows above the composer: for 1.5 s after each ⇧⇥, never
    /// again when the composer or the mode button appears anew.
    private(set) var ringShown = false
    @ObservationIgnored private var ringTask: Task<Void, Never>?
    static let ringDuration: Duration = .seconds(1.5)
    /// The agent moved the stop by itself; the next prompt
    /// dismisses it.
    var agentSwitch: AgentSwitch?
    /// Esc Esc or Session › Rewind…: the rewind sheet shows.
    var showRewind = false
    /// ⇧⌘M: the status line's model and effort menu opens.
    var showModelMenu = false
    /// ⌥⌘O: every tool call shows its output block. The transcript then
    /// comes with each tool call's output (`session.transcript {output}`).
    var expandToolOutput = false {
        didSet { if expandToolOutput != oldValue { Task { await refresh() } } }
    }
    /// Changes the person asked for are under way: an options event meanwhile
    /// is their echo, not the agent's own switch.
    /// Per session: a change asked for there that is still under way.
    @ObservationIgnored private var configuring: [String: Int] = [:]

    private var client: SulkyClient?
    private var socketPath = ""
    private weak var app: AppModel?
    private var feedTask: Task<Void, Never>?
    private var refreshTask: Task<Void, Never>?
    private var sessionID: String?
    /// A hit further back than the tail was loaded: refreshes fetch only the
    /// tail and keep the older entries before it, until the session changes.
    private var keepsOlder = false
    static let tail = 500

    var openApprovals: [Approval] { approvals.filter(\.isOpen) }

    /// What each question asked, by its request's seq, for the lines of
    /// their decisions (board 317).
    var questionTexts: [Int: String] {
        var out: [Int: String] = [:]
        for e in entries where e.kind == "permission" && e.toolKind == "question" {
            out[e.seq] = stripGlyph(e.text.components(separatedBy: "\n").first ?? e.text)
        }
        return out
    }

    /// Who asked each question and which opened pages are done (board 319),
    /// for the lines of their decisions: the transcript's permission entries
    /// say it (closed questions too); an open approval's question adds the
    /// message.
    var questionLines: QuestionLines {
        var askers = QuestionAsker.askers(entries: entries)
        for a in approvals { if let q = a.question { askers[a.requestSeq] = QuestionAsker(q) } }
        return QuestionLines(askers: askers, finished: QuestionAsker.finishedPages(entries: entries, askers: askers), harness: session?.harness ?? "")
    }

    /// The ring's stops while the session can change them (not handed off,
    /// not ended); empty for a daemon without stops.
    var stops: [Stop] {
        guard let s = session, s.isActive, s.state != SessionState.external else { return [] }
        return options?.stops ?? []
    }

    /// The stops the mode button lays out: this session's once its options
    /// are loaded, until then the last ones seen in the project with this
    /// harness, so the button neither disappears nor moves the status line.
    var buttonStops: [Stop] {
        guard let s = session, s.isActive, s.state != SessionState.external else { return [] }
        if let options { return options.stops }
        return stopsKey.flatMap { knownStops[$0] } ?? []
    }

    /// The stop shown: the one asked for, else the daemon's ("" for a mode
    /// outside the ring); the session's own while its options load.
    var currentStop: String { pendingStop ?? options?.stop ?? session?.stop ?? "" }

    /// Stops differ by harness and by the project's guard.
    private var stopsKey: String? {
        guard let row, let harness = session?.harness, !harness.isEmpty else { return nil }
        return row.project.id + "/" + harness
    }

    /// The project's default stop (`ProjectConfig.default_stop`).
    var projectStop: String { row.flatMap { app?.projectConfigs[$0.project.id]?.defaultStop } ?? "" }

    /// Whether ⇧⇥ (or ⌥⇧⇥) has somewhere to go.
    func canCycleStop(forward: Bool = true) -> Bool {
        StopRing.next(from: currentStop, in: stops, forward: forward) != nil
    }

    /// The entries on screen belong to the session shown before.
    var isStale: Bool { shownID != sessionID }

    /// A turn runs (also one waiting on an approval): a prompt is held
    /// until it ends (`after_turn`).
    var turnRunning: Bool {
        guard let s = session, s.isActive else { return false }
        return [SessionState.running, SessionState.needsApproval, SessionState.stalled, SessionState.starting].contains(s.state)
    }

    /// A turn that has gone quiet for `stalled_after` (board 410): a prompt
    /// queued behind it would wait for an end that may not come, so ↩
    /// stops the turn and sends instead.
    var stalled: Bool {
        guard let s = session, s.isActive else { return false }
        return s.state == SessionState.stalled
    }

    /// Compact in the composer and the menu: there while the agent offers
    /// `/compact` and the session runs here, live between turns.
    var compactState: CompactAvailability {
        let live = session.map { $0.isActive && $0.state != SessionState.external } ?? false
        return CompactAvailability.of(offered: commands.contains { $0.name == "compact" }, active: live, turnRunning: turnRunning)
    }

    /// Sends the agent's `/compact` (never queued: only between turns).
    func compact() async {
        guard compactState == .enabled else { return }
        _ = await send("/compact", attachments: [])
    }

    /// The gallery's sessions: shown without a daemon.
    func stage(row: BoardRow, entries: [Entry], approvals: [Approval] = [], options: SessionOptions? = nil, history: [Turn] = [],
               outline: [OutlineTurn] = [], reveal: Int? = nil, words: [String] = [], editHunks: [String: Int] = [:], editPatches: [String: EditHunks.Patch] = [:],
               ring: Bool = false, subagents: [Subagent] = [], commands: [AgentCommand] = []) {
        self.editHunks = editHunks
        self.editPatches = editPatches
        self.subagents = subagents
        self.commands = commands
        feedTask?.cancel()
        revealSeq = reveal
        revealWords = words
        self.row = row
        session = row.session
        sessionID = row.session?.id
        setEntries(entries, of: sessionID, parseNow: true)
        self.approvals = approvals
        self.options = options
        self.history = history
        self.outline = outline
        ringShown = ring
    }

    /// A session's first snapshot as the feed delivers it after `show(row:)`
    /// switched to it: the previous session's entries give way in one
    /// frame; its outline follows, as `loadOutline` brings it.
    func stage(snapshot entries: [Entry], more: Bool = false) {
        loading = false
        olderInRun = more
        setEntries(entries, of: sessionID, parseNow: true)
    }

    /// The outline as `loadOutline` brings it after a snapshot.
    func stage(outline: [OutlineTurn]) {
        self.outline = outline
    }

    /// The gallery's earlier runs: as `workspace.sessions` and
    /// their transcripts would have loaded them, newest first; `more`
    /// leaves the top row that loads the run before.
    func stage(earlierRuns runs: [EarlierRun], more: Bool) {
        earlierRuns = runs
        noEarlierRuns = !more
    }
    var ref: String? { row?.ref }
    /// What the gallery types into the composer.
    @ObservationIgnored var stagedDraft: String?
    /// The outline's panel the gallery shows without a pointer, and the
    /// turn it marks as in view.
    var stagedOutline: OutlineStage?

    func attach(client: SulkyClient, socketPath: String, app: AppModel) {
        self.client = client
        self.socketPath = socketPath
        self.app = app
        sessionID = nil
        feedTask?.cancel()
    }

    /// Stops the session's feed.
    func detach() {
        feedTask?.cancel()
        feedTask = nil
        sessionID = nil
    }

    /// Shows no workspace (an archived workspace's history took the
    /// detail, or the shown one was archived): the feed stops and nothing
    /// of the session stays for a command to act on.
    func clear() {
        feedTask?.cancel()
        feedTask = nil
        sessionID = nil
        row = nil
        session = nil
        loading = false
        approvals = []
        options = nil
        pendingStop = nil
        agentSwitch = nil
        hideRing()
        commands = []
        subagents = []
        subagentFolds = SubagentFolds()
        turnFolds = TurnFolds()
        keepsOlder = false
        revealSeq = nil
        revealWords = []
        earlierRuns = []
        noEarlierRuns = false
        pager = nil
        olderInRun = false
        setEntries([], of: nil)
        history = []
        outline = []
        outlineKey = [0, 0]
        editHunks = [:]
        editPatches = [:]
        editLines = [:]
        editFolds = EditFolds()
        toolOutputs = makeToolOutputs("")
        runOutputs = [:]
    }

    /// The opened tool outputs of an earlier run shown above the session.
    func runToolOutputs(_ id: String) -> ToolOutputs {
        if let o = runOutputs[id] { return o }
        let o = makeToolOutputs(id)
        runOutputs[id] = o
        return o
    }

    private func makeToolOutputs(_ session: String) -> ToolOutputs {
        ToolOutputs(session: session) { [weak self] sid, id in
            guard let client = self?.client, !sid.isEmpty else { return nil }
            do {
                let r = try await client.call(SulkyMethods.sessionToolOutput, SessionToolOutputParams(session: sid, toolCallId: id))
                return ToolOutputs.Output(text: r.output, cut: r.outputCut)
            } catch {
                // The daemon answered (an unknown call, an older daemon):
                // nothing to show. No answer: ask again another time.
                if case .rpc = SulkyError(error) { return ToolOutputs.Output(text: "", cut: 0) }
                return nil
            }
        }
    }

    /// Shows a board row's latest session; restarts the feed when the
    /// session changes.
    func show(row: BoardRow) {
        // A refresh brings the same row again and again: assigning it would
        // still invalidate every view that reads it.
        if row != self.row { self.row = row }
        let id = row.session?.id
        if id != sessionID {
            sessionID = id
            loading = false
            session = row.session
            // The entries, their history and hunks stay until the new
            // snapshot (`isStale`); a workspace without a session has none.
            approvals = row.approvals
            options = nil
            pendingStop = nil
            agentSwitch = nil
            hideRing()
            commands = []
            subagents = []
            subagentFolds = SubagentFolds()
            turnFolds = TurnFolds()
            editFolds = EditFolds()
            toolOutputs = makeToolOutputs(id ?? "")
            runOutputs = [:]
            // A subagent's lane belongs to the run it came from: a new run
            // (or another workspace) closes it.
            app?.closeLane()
            keepsOlder = false
            revealSeq = nil
            revealWords = []
            earlierRuns = []
            noEarlierRuns = false
            pager = nil
            olderInRun = false
            outline = []
            outlineKey = [0, 0]
            if id == nil {
                setEntries([], of: nil)
                history = []
                editHunks = [:]
                editPatches = [:]
                editLines = [:]
                Perf.endSelect("no session")
            }
            startFeed()
        } else if let s = row.session, s != session {
            session = s
        }
    }

    /// Shows `list` as the transcript of `id`. Blocks, the edits' key and
    /// the Markdown follow here, once per change; the same list again
    /// assigns nothing. `parseNow`: Markdown before returning (the
    /// gallery renders at once).
    private func setEntries(_ list: [Entry], of id: String?, parseNow: Bool = false) {
        let switched = id != shownID
        if switched {
            shownID = id
            turnChanges = id.map(turnChangesStore)
        }
        guard switched || list != entries else { return }
        if list != entries {
            entries = list
            let p = Perf.begin("blocks", log: false)
            blocks = TranscriptBlock.blocks(list)
            Perf.end(p, "\(list.count)")
        }
        let key = EditHunks.key(session: id ?? "", list)
        if key != editHunksKey { editHunksKey = key }
        markdown.fill(list, for: id, now: parseNow)
        // A prompt went out or a turn ended: the outline again.
        let outlineNow = [list.last { $0.kind == "prompt" }?.seq ?? 0, list.last { $0.kind == "turn_end" }?.seq ?? 0]
        if outlineNow != outlineKey {
            outlineKey = outlineNow
            if !switched { Task { await loadOutline() } }
        }
    }

    private func startFeed() {
        feedTask?.cancel()
        // A staged model has no daemon to follow (`stage(snapshot:)`).
        guard let id = sessionID, !socketPath.isEmpty else { return }
        loading = true
        let path = socketPath
        feedTask = Task { [weak self] in
            for await update in SulkyFeed.session(socketPath: path, id: id) {
                guard let self, sessionID == id else { return }
                switch update {
                case .snapshot(let t):
                    feedState = "snapshot, preparing"
                    // One frame: the new session's entries replace the
                    // previous one's, their Markdown parsed beforehand off
                    // the main actor; its history and hunks follow.
                    if shownID != id {
                        await markdown.prepare(t.entries, for: id)
                        guard sessionID == id else {
                            feedState = "snapshot prepared for a session no longer shown"
                            return
                        }
                        feedState = "snapshot prepared"
                        history = []
                        editHunks = [:]
                        editPatches = [:]
                        editLines = [:]
                    }
                    loading = false
                    feedState = "snapshot shown"
                    if t.session != session { session = t.session }
                    // Reaching back for a hit: keep the longer transcript;
                    // ⌥⌘O: the entries with their output.
                    if keepsOlder || expandToolOutput { await refresh() } else {
                        olderInRun = t.more
                        setEntries(t.entries, of: id)
                    }
                    Perf.endSelect("shown")
                    reachBack()
                    // Independent calls: side by side, not one after another.
                    async let a: Void = refreshApprovals()
                    async let o: Void = loadOptions()
                    async let h: Void = loadHistory()
                    async let g: Void = loadSubagents()
                    async let l: Void = loadOutline()
                    _ = await (a, o, h, g, l)
                    Perf.selectSettled()
                case .event(let e):
                    handle(e)
                case .connected:
                    feedState = "connected"
                case .disconnected(let error, _):
                    feedState = "disconnected: \(error)"
                }
            }
        }
    }

    private func handle(_ e: Event) {
        switch e.type {
        case EventType.sessionOptionsChanged:
            if let o = try? e.decodeData(as: SessionOptions.self) {
                if let change = Self.agentSwitch(from: options, to: o, configuring: (configuring[o.sessionId.isEmpty ? sessionID ?? "" : o.sessionId] ?? 0) > 0 || pendingStop != nil) { agentSwitch = change }
                options = o
            }
        case EventType.sessionCommandsChanged:
            if let c = try? e.decodeData(as: SessionCommands.self) { commands = c.commands }
        case EventType.sessionHistory:
            Task { await loadHistory() }
            Task { await loadOutline() }
        case EventType.sessionSubagent:
            Task { await loadSubagents() }
            scheduleRefresh()
        case EventType.sessionQueued:
            // The held prompts as they are now, each with its sender: the
            // event says all of it, no transcript needed.
            if let q = try? e.decodeData(as: SessionQueued.self) { applyQueued(q, to: e.sessionId) }
        case EventType.sessionEvent:
            if let d = e.sessionEvent, e.sessionId == sessionID {
                // A message or thought chunk changes nothing here: only the
                // kinds `applyLive` reads are worth the transcript's
                // comparison.
                if Self.applyLiveKinds.contains(d.kind) {
                    let live = Self.applyLive(d, to: entries)
                    if live != entries { setEntries(live, of: sessionID) }
                }
                // An open call still running: its output again after the
                // refresh, once the daemon folded the frame.
                toolOutputs.touched(d.toolCallId)
            }
            scheduleRefresh()
        default:
            scheduleRefresh()
        }
    }

    private func applyQueued(_ q: SessionQueued, to id: String) {
        guard var s = session, s.id == id else { return }
        s.promptsQueued = q.prompts
        s.promptQueuedFor = q.queuedFor
        s.promptQueuedAfterTurn = q.afterTurn
        s.promptQueued = q.text
        if s != session { session = s }
    }

    /// The event kinds `applyLive` reads: a prompt the agent got, a plan,
    /// and a tool call or its update. `handle` spares the other kinds
    /// (message, thought, turn_end, …) the transcript's comparison, since
    /// they change nothing here.
    nonisolated static let applyLiveKinds: Set<String> = ["prompt", "plan", "tool_call", "tool_update"]

    /// What a live frame says at once, before the coalesced
    /// `session.transcript` brings the daemon's fold: a prompt with its
    /// sender (a planner's, `from`), and a call of sulky's tools with its
    /// state and answer (`sulky`, `tool_status` on its update), a command's
    /// facts (command, folder, exit status, times), and a plan with its text.
    /// A frame of another kind, or one whose change does not apply, leaves
    /// `entries` as it is; the array is copied only where a change is made.
    nonisolated static func applyLive(_ d: SessionEventData, to entries: [Entry]) -> [Entry] {
        switch d.kind {
        case "prompt" where d.method == "session/prompt" && d.seq > (entries.last?.seq ?? 0):
            var out = entries
            out.append(Entry(seq: d.seq, ts: d.ts, kind: "prompt", text: d.summary, attachments: d.attachments, from: d.from))
            return out
        case "plan" where d.turn > 0 && !d.text.isEmpty:
            // The plan of the turn that started at `turn`: its entry's text
            // is replaced (a later plan of the turn, a replayed event), else
            // the entry is new.
            if let i = entries.lastIndex(where: { $0.kind == "plan" && $0.seq >= d.turn }) {
                var out = entries
                out[i].text = d.text
                return out
            }
            var out = entries
            out.append(Entry(seq: d.seq, ts: d.ts, kind: "plan", text: d.text))
            return out
        case "tool_call", "tool_update":
            // `sulky` and the command's facts (`command`, `cwd`, `exit_code`,
            // `started_ts`, `ended_ts`) are cumulative: where set they replace.
            // The touched entry is found in `entries` first; the array is
            // copied only to write it.
            guard !d.toolCallId.isEmpty, d.sulky != nil || !d.command.isEmpty,
                  let i = entries.lastIndex(where: { $0.kind == "tool_call" && $0.toolCallId == d.toolCallId }) else { return entries }
            var out = entries
            if d.sulky != nil {
                out[i].sulky = d.sulky
                if !d.toolStatus.isEmpty { out[i].toolStatus = d.toolStatus }
            }
            if !d.command.isEmpty {
                out[i].command = d.command
                out[i].cwd = d.cwd
                out[i].exitCode = d.exitCode
                if d.startedTs > 0 { out[i].startedTs = d.startedTs }
                if d.endedTs > 0 { out[i].endedTs = d.endedTs }
            }
            return out
        default:
            return entries
        }
    }

    private func scheduleRefresh() {
        guard refreshTask == nil else { return }
        refreshTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(250))
            guard let self else { return }
            refreshTask = nil
            await refresh()
        }
    }

    func refresh() async {
        guard let client, let id = sessionID else { return }
        let p = Perf.begin("session.refresh"); defer { Perf.end(p) }
        if let t = try? await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: id, limit: Self.tail, output: expandToolOutput)),
           sessionID == id {
            if t.session != session { session = t.session }
            if keepsOlder, shownID == id, let first = t.entries.first?.seq, let last = entries.last?.seq, first <= last {
                // The tail replaces what it covers; the older part stays.
                setEntries(entries.filter { $0.seq < first } + t.entries, of: id)
            } else {
                // More than a tail since the hit: the tail alone.
                keepsOlder = false
                olderInRun = t.more
                setEntries(t.entries, of: id)
            }
        }
        toolOutputs.refreshStale()
        await refreshApprovals()
    }

    func refreshApprovals() async {
        guard let client, let id = sessionID else { return }
        if let list = try? await client.call(SulkyMethods.approvalList, ApprovalListParams(session: id)), sessionID == id, list != approvals {
            approvals = list
            // A turn waits on an approval (or no longer does): its dot.
            Task { await loadOutline() }
        }
    }

    /// Reads `session.subagents`, coalesced like `scheduleRefresh`: one
    /// call at a time, and a request meanwhile marks it dirty, so it reads
    /// once more after. Replies arrive in order, so the last applied is the
    /// newest; one for a session no longer shown is dropped.
    func loadSubagents() async {
        if subagentsLoading {
            subagentsDirty = true
            return
        }
        subagentsLoading = true
        defer { subagentsLoading = false }
        repeat {
            subagentsDirty = false
            guard let client, let id = sessionID else { return }
            subagentLoads += 1
            if let r = try? await client.call(SulkyMethods.sessionSubagents, Target(session: id)), sessionID == id {
                let merged = Self.merge(subagents, r.subagents)
                if merged != subagents { subagents = merged }
            }
        } while subagentsDirty
    }

    /// New rows over the ones shown, by id. A row without `paths` (as the
    /// `session.subagent` event sends them) keeps the files known for it:
    /// the list only grows while a subagent works, so an empty one never
    /// means it named none.
    nonisolated static func merge(_ old: [Subagent], _ new: [Subagent]) -> [Subagent] {
        let known = Dictionary(old.map { ($0.id, $0.paths) }, uniquingKeysWith: { $1 })
        return new.map { a in
            guard a.paths.isEmpty, let p = known[a.id], !p.isEmpty else { return a }
            var a = a
            a.paths = p
            return a
        }
    }

    /// One subagent's own entries and those of the subagents it started
    /// (`session.transcript {subagent}`), with the subagent itself: the
    /// focus view, a page of `tail` at a time (`before`: the page before
    /// that seq; `more`: older ones are left). nil when it cannot be read.
    func subagentTranscript(_ id: String, before: Int = 0) async -> (entries: [Entry], agent: Subagent?, more: Bool)? {
        if let staged = stagedSubagentEntries[id] { return (before > 0 ? [] : staged, subagentsByID[id], false) }
        guard let client, let sid = sessionID else { return nil }
        let params = SessionTranscriptParams(session: sid, limit: Self.tail, beforeSeq: before, subagent: id)
        guard let t = try? await client.call(SulkyMethods.sessionTranscript, params), sessionID == sid else { return nil }
        return (t.entries, t.subagent ?? subagentsByID[id], t.more)
    }

    func loadHistory() async {
        guard let client, let id = sessionID else { return }
        if let h = try? await client.call(SulkyMethods.sessionContextHistory, Target(session: id)), sessionID == id {
            if h.turns != history { history = h.turns }
            if h.beforeFirst != historyBeforeFirst { historyBeforeFirst = h.beforeFirst }
        }
    }

    /// Reads `session.outline`, coalesced like `loadSubagents`: one call at a
    /// time, a request meanwhile reads once more after. A reply for a session
    /// no longer shown is dropped.
    func loadOutline() async {
        if outlineLoading {
            outlineDirty = true
            return
        }
        outlineLoading = true
        defer { outlineLoading = false }
        repeat {
            outlineDirty = false
            guard let client, let id = sessionID else { return }
            outlineLoads += 1
            if let r = try? await client.call(SulkyMethods.sessionOutline, SessionOutlineParams(session: id)), sessionID == id,
               r.turns != outline {
                outline = r.turns
            }
        } while outlineDirty
    }

    /// The hunks of the transcript's edits: one session diff with
    /// provenance, when the edits or the finished turns change
    /// (`EditHunks.key`). Each nameable edit keeps its hunks with their
    /// lines and word marks (EditPatch), parsed off the main actor; the
    /// rest of the patch is not kept. The lines each edit added and
    /// removed are the daemon's counts from the same diff (`turn_lines`).
    func loadEditHunks() async {
        guard let client, let id = sessionID, let ref, !isStale else { return }
        let calls = EditHunks.calls(entries)
        guard !calls.isEmpty else {
            editHunks = [:]
            editPatches = [:]
            editLines = [:]
            return
        }
        let params = WorkspaceDiffParams(workspace: ref, patch: true, scope: "session", session: id, provenance: true)
        guard let diffs = try? await client.call(SulkyMethods.workspaceDiff, params), sessionID == id, shownID == id else { return }
        let local = EditHunks.local(calls, diffs: diffs)
        let (counts, patches) = await Task.detached {
            (EditHunks.counts(local, diffs: diffs), EditHunks.patches(local, files: PatchParser.files(diffs), session: id))
        }.value
        guard sessionID == id, shownID == id else { return }
        if counts != editHunks { editHunks = counts }
        if patches != editPatches { editPatches = patches }
        let lines = EditHunks.lines(local, diffs: diffs, session: id)
        if lines != editLines { editLines = lines }
    }

    /// The TurnChanges of session `id`: a turn's numstat (`workspace.diff`,
    /// `scope: turn`, no patch) while that session is the one shown.
    private func turnChangesStore(_ id: String) -> TurnChangesStore {
        TurnChangesStore(owner: id) { [weak self] seq in
            guard let self, let client, let ref, sessionID == id, shownID == id else { return nil }
            let params = WorkspaceDiffParams(workspace: ref, scope: "turn", turn: seq, session: id)
            guard let d = try? await client.call(SulkyMethods.workspaceDiff, params), shownID == id else { return nil }
            return d
        }
    }

    private func loadOptions() async {
        guard let client, let id = sessionID, session?.isActive == true else { return }
        async let o = try? client.call(SulkyMethods.sessionOptions, Target(session: id))
        async let c = try? client.call(SulkyMethods.sessionCommands, Target(session: id))
        let (opts, cmds) = await (o, c)
        guard sessionID == id else { return }
        if let opts { options = opts }
        if let cmds { commands = cmds.commands }
    }

    /// Scrolls the transcript to a search hit's entry; one older than the
    /// loaded tail is fetched, page by page.
    func reveal(seq: Int, words: [String] = [], mark: Bool = true, heading: Int? = nil) {
        revealSeq = seq
        revealWords = words
        revealMark = mark
        revealHeading = heading
        revealToken += 1
        // Before the first snapshot the feed's answer decides.
        if !entries.isEmpty, !isStale { reachBack() }
    }

    /// The outline's jump has scrolled: nothing stays marked as a hit, so a
    /// fold that re-blocks the entry later never scrolls back to it.
    func finishReveal() {
        guard !revealMark else { return }
        revealSeq = nil
        revealHeading = nil
        revealMark = true
    }

    /// Fetches further back when the hit is older than the loaded entries:
    /// the pages before the first one go in front, the tail stays.
    private func reachBack() {
        guard let seq = revealSeq, let client, let id = sessionID, !isStale, let first = entries.first?.seq, first > seq else { return }
        Task { [weak self] in
            guard let older = try? await Self.pages(client, session: id, before: first, until: { $0.seq <= seq }),
                  let self, sessionID == id, revealSeq == seq else { return }
            // A refresh moved the tail meanwhile: the pages would leave a gap.
            guard entries.first?.seq == first else { return reachBack() }
            keepsOlder = true
            // From a little before the hit; later refreshes add to the end.
            let start = max(0, (older.firstIndex { $0.seq >= seq } ?? older.count) - 20)
            setEntries(Array(older[start...]) + entries, of: id)
            revealToken += 1
        }
    }

    /// The top of the transcript came into view: the shown run's older
    /// entries a page at a time, then the run before it – its
    /// last page, under a divider that names the run after it.
    var canLoadEarlier: Bool { session != nil && !isStale && (olderInRun || !noEarlierRuns) }

    func loadEarlier() async {
        guard let client, let ref, let current = session, let id = sessionID, !isStale, !loadingEarlier else { return }
        loadingEarlier = true
        defer { loadingEarlier = false }
        if olderInRun, let first = entries.first?.seq {
            guard let t = try? await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: id, limit: Self.tail, beforeSeq: first)),
                  sessionID == id, entries.first?.seq == first else { return }
            keepsOlder = true
            olderInRun = t.more
            setEntries(t.entries + entries, of: id)
            earlierLoads += 1
            return
        }
        guard !noEarlierRuns else { return }
        // Each step that changed something counts as a load (the top row
        // loads again); a failed call does not, so it is not retried in a
        // loop.
        var pager = self.pager ?? RunPager(current: current)
        while true {
            guard let before = pager.before else {
                self.pager = pager
                noEarlierRuns = true
                earlierLoads += 1
                return
            }
            guard let r = try? await client.call(SulkyMethods.workspaceSessions, WorkspaceSessionsParams(workspace: ref, before: before, limit: 1)),
                  sessionID == id else { return }
            let step = pager.take(r)
            self.pager = pager
            switch step {
            case .done:
                noEarlierRuns = true
                earlierLoads += 1
                return
            case .skip:
                continue
            case .show(let prev):
                let t = try? await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: prev.id, limit: Self.tail))
                guard sessionID == id else { return }
                earlierRuns.append(EarlierRun(session: prev, next: pager.next(after: prev) ?? current,
                                              blocks: TranscriptBlock.blocks(t?.entries ?? []), cut: t?.more ?? false))
                if pager.done { noEarlierRuns = true }
                earlierLoads += 1
                return
            }
        }
    }

    /// The divider before `run` at the top: a fork says what it was
    /// forked from.
    func divider(_ run: Session) -> String {
        RunDivider.text(run, source: forkSources[run.id])
    }

    /// The divider between an earlier run and the run after it: a restore
    /// says so (“restored from archive · archived 3 Dec”).
    func divider(_ run: EarlierRun) -> String {
        guard let pager else { return RunDivider.text(run.next, source: forkSources[run.next.id]) }
        return RunDivider.text(pager.boundary(above: run.next, after: run.session))
    }

    /// The oldest run loaded, when it is a fork and nothing is left to
    /// load: its divider stands at the top.
    var forkAtTop: Session? {
        guard let s = session, !canLoadEarlier else { return nil }
        let top = earlierRuns.last?.session ?? s
        return top.forkedFrom.isEmpty ? nil : top
    }

    /// A session's transcript before `before` (0: from its end), a page
    /// (`tail` entries) at a time with `before_seq`, until `covered` holds
    /// for the oldest entry fetched or nothing older remains.
    static func pages(_ client: SulkyClient, session: String, before: Int = 0, until covered: (Entry) -> Bool) async throws -> [Entry] {
        var entries: [Entry] = []
        var before = before
        while true {
            let t = try await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: session, limit: tail, beforeSeq: before))
            entries = t.entries + entries
            guard t.more, let first = t.entries.first, !covered(first) else { return entries }
            before = first.seq
        }
    }

    // MARK: Actions

    /// Sends a prompt to the session, or starts one in the workspace when
    /// none is active. A rate-limited session with a known reset holds the
    /// prompt until then (`after_reset`); a handed-off one takes nothing.
    func send(_ text: String, attachments: [Attachment], start: StartChoice = StartChoice(), now: Bool = false) async -> Bool {
        guard let app, let ref else { return false }
        // The foot line about the agent's switch stays until the next prompt.
        agentSwitch = nil
        if session?.state == SessionState.external {
            app.show(ok: false, String(localized: "\(ref) is handed off – reclaim it first"))
            return false
        }
        app.keep(ref)
        if let s = session, s.isActive {
            let limited = s.state == SessionState.rateLimited && Double(s.rateLimitResetsAt) > AppClock.now.timeIntervalSince1970
            // “Send Now Anyway” (now) skips the hold, and lets the prompts
            // held for the limit's end go first, in their order.
            let release = now && limited
            let wait = !now && limited
            // While a turn runs, and behind prompts already waiting, it joins
            // the queue (QueueList): the daemon sends them one per turn.
            let queue = !wait && !release && (turnRunning || !queued.isEmpty)
            let ahead = queued.count
            let done = release && ahead > 0 ? String(localized: "sent to \(ref) despite the limit, after the \(ahead) held before it", comment: "Result line: Send Now Anyway with prompts held for the limit's end")
                : wait ? String(localized: "\(ref) sends it when the limit resets")
                : queue && ahead > 0 ? String(localized: "queued for \(ref) as \(ahead + 1) – sends after the prompts before it", comment: "Result line: a prompt queued behind others")
                : queue ? String(localized: "queued for \(ref) – sends when the turn ends", comment: "Result line")
                : String(localized: "sent to \(ref)")
            return await app.perform(SulkyMethods.sessionPrompt,
                                     SessionPromptParams(session: s.id, text: text, attachments: attachments, afterReset: wait, afterTurn: queue, releaseHeld: release),
                                     done: done) != nil
        }
        if let s = session, s.state == SessionState.error, s.endedAt > 0 {
            // After a crash the prompt brings the agent back –
            // reclaimed with its conversation, the prompt held until it is
            // ready (a new start would lose the conversation).
            let name = harnessName(s.harness)
            guard let back = await app.perform(SulkyMethods.sessionReclaim, Target(session: s.id)) else { return false }
            return await app.perform(SulkyMethods.sessionPrompt,
                                     SessionPromptParams(session: back.session.id, text: text, attachments: attachments, afterTurn: true),
                                     done: String(localized: "started \(name) again – it gets your prompt once it is ready", comment: "Result line: a prompt after a crash")) != nil
        }
        let started = await app.perform(SulkyMethods.sessionStart,
                                        start.params(workspace: ref, prompt: text, attachments: attachments),
                                        done: String(localized: "started \(harnessName(start.harness.isEmpty ? (app.projectConfigs[row?.project.id ?? ""]?.harness ?? "") : start.harness)) in \(row?.workspace.displayTitle ?? ref)",
                                                      comment: "Result line: a prompt started the agent in an idle workspace"))
        return started != nil
    }

    /// The words of the daemon's BusyError that mark a prompt refused while
    /// a turn runs. They must match the BusyError text in
    /// internal/supervisor/supervisor.go, which has no error code yet.
    private static let busyWords = "wait for the turn"

    /// ⌘↩ while a turn runs: interrupts it and sends at once, ahead of the
    /// queue. The daemon refuses a prompt until the cancelled turn has
    /// ended, so it tries again for a few seconds.
    func sendNow(_ text: String, attachments: [Attachment]) async -> Bool {
        guard let app, let client, let s = session, s.isActive else { return false }
        agentSwitch = nil
        if let ref { app.keep(ref) }
        _ = try? await client.call(SulkyMethods.sessionCancel, Target(session: s.id))
        let params = SessionPromptParams(session: s.id, text: text, attachments: attachments)
        for attempt in 0..<50 {
            do {
                _ = try await client.call(SulkyMethods.sessionPrompt, params)
                app.show(ok: true, String(localized: "turn interrupted – sent to \(ref ?? "")", comment: "Result line: ⌘↩ sent now"))
                return true
            } catch SulkyError.rpc(let e) where e.message.contains(Self.busyWords) && attempt < 49 {
                try? await Task.sleep(for: .milliseconds(100))
            } catch {
                app.report(error)
                return false
            }
        }
        return false
    }

    /// The prompts waiting for the turn to end, in the order they go.
    var queued: [QueuedPrompt] { session?.promptsQueued ?? [] }

    /// Drops a held prompt (✕, ⌫ on its row, ⌘⌫); nil: the last one.
    func unqueue(id: String? = nil) async {
        guard let app, let s = session, let id = id ?? queued.last?.id else { return }
        if let r = await app.perform(SulkyMethods.sessionUnqueue, SessionUnqueueParams(session: s.id, id: id),
                                     done: String(localized: "queued prompt removed", comment: "Result line")), sessionID == r.id {
            session = r
        }
    }

    /// Edits a queued prompt in place or moves it (`before`: the prompt it
    /// goes in front of, "" to the end); it keeps its place otherwise.
    @discardableResult func requeue(id: String, text: String? = nil, before: String? = nil) async -> Bool {
        guard let app, let s = session else { return false }
        guard let r = await app.perform(SulkyMethods.sessionRequeue, SessionRequeueParams(session: s.id, id: id, text: text, before: before)) else { return false }
        if sessionID == r.id { session = r }
        if text != nil { app.show(ok: true, String(localized: "queued prompt changed", comment: "Result line")) }
        return true
    }

    /// Deny with Reason…: denies the approval, then sends the reason as the
    /// next prompt when the turn ends.
    func denyWithReason(_ approval: Approval, reason: String) async -> Bool {
        guard let app, let s = session else { return false }
        guard await app.perform(SulkyMethods.approvalDecide, ApprovalDecideParams(id: approval.id, decision: Decision.rejectOnce)) != nil else { return false }
        return await app.perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: s.id, text: reason, afterTurn: true),
                                 done: String(localized: "denied – your reason goes to \(ref ?? "") when the turn ends", comment: "Result line")) != nil
    }

    func cancelTurn() async {
        guard let app, let s = session else { return }
        await app.perform(SulkyMethods.sessionCancel, Target(session: s.id), done: String(localized: "turn cancelled"))
    }

    func stop() async {
        guard let app, let s = session else { return }
        await app.perform(SulkyMethods.sessionStop, Target(session: s.id), done: String(localized: "agent stopped"))
    }

    /// ⇧⌘H, H: asks first – the session locks and its process
    /// stops; with an approval open it says to answer first.
    func confirmHandOff() {
        guard let app, session != nil else { return }
        app.pendingConfirm = PendingConfirm(
            title: String(localized: "Hand off \(row?.workspace.displayTitle ?? "") to your terminal?", comment: "Confirm: hand off"),
            message: String(localized: "sulky waits for the turn to end, stops its process and locks the workspace until you reclaim it.", comment: "Confirm: hand off"),
            button: String(localized: "Hand Off", comment: "Confirm: hand off"), destructive: false,
            blocked: openApprovals.isEmpty ? nil : String(localized: "An approval waits – answer it first.", comment: "Confirm: hand off")) { [weak self] in
            await self?.handOff()
        }
    }

    func handOff() async {
        guard let app, let s = session else { return }
        // The clipboard changes only on an explicit copy: the card holds the
        // resume command and its Copy button.
        if await app.perform(SulkyMethods.sessionHandoff, Target(session: s.id)) != nil {
            app.show(ok: true, String(localized: "handed off – copy the resume command from the card", comment: "Result line"))
        }
    }

    func reclaim() async {
        guard let app, let s = session else { return }
        await app.perform(SulkyMethods.sessionReclaim, Target(session: s.id),
                          done: String(localized: "reclaimed \(row?.workspace.displayTitle ?? "") – it knows the turns from your terminal", comment: "Result line"))
    }

    /// Changes model, mode or effort; a guarded change needs confirmation.
    func configure(kind: String, value: String, confirm: Bool = false) async {
        guard let app, let client, let s = session else { return }
        configuring[s.id, default: 0] += 1
        defer { endConfiguring(s.id) }
        var p = SessionConfigureParams(session: s.id, confirm: confirm)
        switch kind {
        case OptionKind.model: p.model = value
        case OptionKind.mode: p.mode = value
        case OptionKind.effort: p.effort = value
        default:
            // Another option the agent offers (“fast”), by its id.
            guard kind.hasPrefix("option:") else { return }
            p.options = [String(kind.dropFirst("option:".count)): value]
        }
        do {
            let r = try await client.call(SulkyMethods.sessionConfigure, p)
            // The person may have moved on to another session meanwhile.
            guard sessionID == s.id else { return }
            options = r.options
            session = r.session
            // The change and its side effects, as a success.
            let option = r.options.options.first { $0.kind == kind || "option:" + $0.id == kind }
            let shown = option?.values.first { $0.value == value }.map { $0.name.isEmpty ? $0.value : $0.name } ?? value
            let what = option?.name.lowercased() ?? kind
            let line = ([String(localized: "\(what) changed to \(shown)", comment: "Result line: a session option changed")] + r.warnings).joined(separator: " · ")
            app.show(ok: true, line)
        } catch SulkyError.rpc(let e) where e.needsConfirm {
            let shown = options?.options.first { $0.kind == kind }?.values.first { $0.value == value }?.name ?? value
            app.pendingConfirm = PendingConfirm.approvalsOff(workspace: row?.workspace.displayTitle ?? "", mode: shown, project: row?.project.id ?? "",
                                                             fallback: e.message) { [weak self] in
                await self?.configure(kind: kind, value: value, confirm: true)
            }
        } catch {
            app.report(error)
        }
    }

    // MARK: Rewind

    /// The turns Rewind goes back to before, newest first.
    var rewindTurns: [RewindTurn] {
        RewindTurn.list(history: history, entries: entries, numbers: turnFacts.mapValues(\.number), running: turnRunning, runningFiles: session?.turnFiles ?? 0,
                        beforeFirst: historyBeforeFirst, outline: outline)
    }

    /// Forks the session at the end of the turn before `turn`
    /// (`session.fork`), with the files back at that turn's snapshot or
    /// not; before the first turn a new run, with the files back at the
    /// snapshot from before it or not. The prompt of `turn` goes back into
    /// the composer and the selection follows the new session.
    func rewind(to turn: RewindTurn, conversation: Bool, files: Bool) async {
        guard let app, let client, let s = session, let row else { return }
        let params = SessionForkParams(session: s.id, afterTurn: turn.afterTurn, beforeFirst: turn.first, files: files, filesOnly: files && !conversation, confirm: true)
        do {
            let r = try await client.call(SulkyMethods.sessionFork, params)
            app.show(ok: true, RewindTurn.result(r, turn: turn, conversation: conversation, files: files))
            if conversation {
                let composer = app.composer(for: row.ref)
                composer.setDraft(turn.prompt)
                composer.focus()
            }
            guard let new = r.session else { return }
            // The new session shows once the board has it.
            for _ in 0..<60 where app.row(for: row.ref)?.session?.id != new.id {
                try? await Task.sleep(for: .milliseconds(100))
            }
            app.select(ref: row.ref)
        } catch {
            app.report(error)
        }
    }

    // MARK: Stops

    /// ⇧⇥ / ⌥⇧⇥: the next stop the harness can do and the project does
    /// not lock; the ring shows above the mode button and VoiceOver says it.
    func cycleStop(forward: Bool) {
        guard let next = StopRing.next(from: currentStop, in: stops, forward: forward) else { return }
        ringToken += 1
        showRing()
        // The ring shows the new stop at once; the next ⇧⇥ moves on from it.
        pendingStop = next.id
        AccessibilityNotification.Announcement(StopRing.word(next.id)).post()
        // The session shown now: the task may start after another one is
        // selected, and must not move that one's stop.
        let target = session
        let place = row
        Task { await setStop(next.id, in: target, row: place) }
    }

    /// Shows the ring for `ringDuration`; another ⇧⇥ meanwhile starts the
    /// time again.
    private func showRing() {
        ringTask?.cancel()
        ringShown = true
        ringTask = Task { [weak self] in
            try? await Task.sleep(for: Self.ringDuration)
            guard !Task.isCancelled else { return }
            self?.ringShown = false
        }
    }

    private func endConfiguring(_ id: String) {
        let n = (configuring[id] ?? 1) - 1
        configuring[id] = n > 0 ? n : nil
    }

    private func hideRing() {
        ringTask?.cancel()
        ringTask = nil
        ringShown = false
    }

    /// Sets a stop (`session.configure {stop}`): the daemon picks the
    /// harness mode and how sulky answers its requests together. Edits and
    /// Auto in a project that asks need your yes (−32010, then `confirm`).
    /// `target` and `row`: the session to change and its workspace, when
    /// it may no longer be the one shown (⇧⇥ just before a switch); the
    /// shown one otherwise.
    func setStop(_ id: String, confirm: Bool = false, in target: Session? = nil, row targetRow: BoardRow? = nil) async {
        guard let app, let client, let s = target ?? session else { return }
        let place = target == nil ? row : (targetRow ?? row)
        let shown = { [weak self] in self?.sessionID == s.id }
        if shown() { pendingStop = id }
        configuring[s.id, default: 0] += 1
        defer { endConfiguring(s.id) }
        do {
            let r = try await client.call(SulkyMethods.sessionConfigure, SessionConfigureParams(session: s.id, stop: id, confirm: confirm))
            guard shown() else { return }
            if pendingStop == id { pendingStop = nil }
            options = r.options
            session = r.session
            // The ring and the button are the feedback; only side effects
            // reach the result line.
            if !r.warnings.isEmpty { app.show(ok: true, r.warnings.joined(separator: " · ")) }
        } catch SulkyError.rpc(let e) where e.needsConfirm {
            // Also for a session no longer shown: the question names its
            // workspace, so the ⇧⇥ is answered, not dropped.
            if shown(), pendingStop == id { pendingStop = nil }
            app.pendingConfirm = PendingConfirm.stopAsking(workspace: place?.workspace.displayTitle ?? "", stop: id, project: place?.project.id ?? "",
                                                           fallback: e.message) { [weak self] in
                await self?.setStop(id, confirm: true, in: s, row: place)
            }
        } catch {
            if shown(), pendingStop == id { pendingStop = nil }
            app.report(error)
        }
    }

    /// “Start new sessions in Edits · per project”: the project's default
    /// stop (`project.update {default_stop}`).
    func setProjectStop(_ id: String) async {
        guard let app, let project = row?.project.id else { return }
        let name = row.map { $0.project.name.isEmpty ? $0.project.id : $0.project.name } ?? project
        if let c = await app.perform(SulkyMethods.projectUpdate, ProjectUpdateParams(project: project, defaultStop: id),
                                     done: String(localized: "new agents in \(name) start in \(StopRing.word(id))", comment: "Result line: the project's default stop changed")) {
            app.projectConfigs[project] = c
        }
    }

    /// An options event moved the stop and the daemon marks the change as
    /// the agent's own (Exit Plan), while nothing asked for here was under
    /// way. A switch through another client (`sulky s set --stop`) is not
    /// the agent's: only the daemon can tell, through `byAgent`.
    static func agentSwitch(from old: SessionOptions?, to new: SessionOptions, configuring: Bool) -> AgentSwitch? {
        guard !configuring, new.byAgent, let old, old.sessionId.isEmpty || old.sessionId == new.sessionId,
              !old.stop.isEmpty, !new.stop.isEmpty, old.stop != new.stop else { return nil }
        return AgentSwitch(from: old.stop, to: new.stop)
    }
}

/// One earlier run of the shown workspace: its session, the
/// last page of its transcript, and the run after it, which its divider
/// names (“restarted · OpenCode · today 14:02”). Equatable so the row that
/// shows it can be skipped while none of it changed.
struct EarlierRun: Identifiable, Equatable {
    let session: Session
    let next: Session
    let blocks: [TranscriptBlock]
    /// Only its last page is shown.
    let cut: Bool
    /// Its entries, where a history keeps them to page back to a hit.
    var entries: [Entry] = []
    var id: String { session.id }
}

/// The divider before a run: “restarted · OpenCode · today 14:02”, never
/// the word session.
enum RunDivider {
    /// A fork (`forked_from`) says “forked from” and, when known, when its
    /// source run started: “forked from today 13:40 · Claude · today 14:02”.
    static func text(_ s: Session, source: Session? = nil, now: Date = AppClock.now) -> String {
        let when = self.when(s.createdAt, now: now)
        if !s.forkedFrom.isEmpty {
            guard let source, source.createdAt > 0 else {
                return String(localized: "forked from an earlier run · \(harnessName(s.harness)) · \(when)", comment: "Run divider: a run forked from another, which is not known")
            }
            return String(localized: "forked from \(self.when(source.createdAt, now: now)) · \(harnessName(s.harness)) · \(when)",
                          comment: "Run divider: a run forked from the run that started at the first time")
        }
        return String(localized: "restarted · \(harnessName(s.harness)) · \(when)", comment: "Run divider: a new run of the workspace's agent")
    }

    /// What a boundary between two runs says (RunPager).
    static func text(_ b: RunBoundary, now: Date = AppClock.now) -> String {
        switch b {
        case .restarted(let s): text(s, now: now)
        case .forked(let s, let source): text(s, source: source, now: now)
        case .restored(_, let from): restored(from)
        }
    }

    /// “restored from archive · archived 3 Dec”.
    static func restored(_ from: Workspace?) -> String {
        guard let from, from.archivedAt > 0 else {
            return String(localized: "restored from archive", comment: "Run divider: the first run after a restore, when the archive's date is not known")
        }
        return String(localized: "restored from archive · archived \(ArchivedDay.text(from.archivedAt))",
                      comment: "Run divider: the first run after a restore and the day the workspace it came from was archived")
    }

    private static func when(_ ms: Int, now: Date) -> String {
        let at = Date(timeIntervalSince1970: TimeInterval(ms) / 1000)
        return Calendar.current.isDate(at, inSameDayAs: now)
            ? String(localized: "today \(at.formatted(date: .omitted, time: .shortened))", comment: "Run divider: when a run started today")
            : at.formatted(date: .abbreviated, time: .shortened)
    }
}
