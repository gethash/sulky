import AppKit
import Observation
import SulkyKit
import SwiftUI

/// What the Diff window compares: one turn, all turns, the
/// branch, or what is not committed.
enum DiffScope: String, CaseIterable, Hashable {
    /// What one turn changed (the last finished one unless a turn is picked
    /// in the rail): the daemon's snapshots before and after it.
    case lastTurn
    /// All turns: everything since the agent's first turn began (the
    /// API's scope `session`).
    case session
    /// Against the merge base with the base branch: what the pull request holds.
    case branch
    /// The files that also differ from the workspace's last commit.
    case uncommitted
}

/// A finished turn of the session the Diff window shows: the rail's rows
/// and the chips' numbers.
struct DiffTurn: Identifiable, Hashable {
    /// 1-based, in the session's order (“turn 7”).
    let number: Int
    /// The seq that ended it: the API's name for a turn.
    let seq: Int
    let startSeq: Int
    /// When it started (unix ms; 0 when not recorded).
    let startedAt: Int
    /// Files its edits named.
    let files: Int
    /// The prompt's first line; "" for a run the agent started itself.
    let prompt: String
    /// Context the turn added (tokens; nil for the first turn, whose fill
    /// holds the system prompt too).
    var added: Int? = nil

    var id: Int { seq }
    var weight: TurnWeight? { added.map(TurnWeight.init) }

    /// “7 · Round per order”, or “turn 7”.
    var title: String {
        prompt.isEmpty ? String(localized: "turn \(number)", comment: "Diff window: a turn without a prompt") : "\(number) · \(prompt)"
    }

    /// The turns of a session from `session.context_history`, each with
    /// the first line of the prompt that began it.
    static func list(_ turns: [Turn], prompts: [Entry]) -> [DiffTurn] {
        let asks = prompts.filter { $0.kind == "prompt" }.sorted { $0.seq < $1.seq }
        let sorted = turns.sorted { $0.seq < $1.seq }
        return sorted.enumerated().map { i, t in
            // The prompt the turn began with: at its start, else the last
            // one before its end.
            let p = asks.first { $0.seq >= t.startSeq && $0.seq <= t.seq && t.startSeq > 0 }
                ?? asks.last { $0.seq <= (t.startSeq > 0 ? t.startSeq : t.seq) }
            let line = p.map { String($0.text.split(separator: "\n", omittingEmptySubsequences: true).first ?? "") } ?? ""
            return DiffTurn(number: i + 1, seq: t.seq, startSeq: t.startSeq, startedAt: t.startedAt, files: t.files,
                            prompt: line.trimmingCharacters(in: .whitespaces), added: TurnWeight.added(sorted, at: i))
        }
    }
}

extension TurnWeight {
    /// “weight large” for VoiceOver.
    var spoken: String {
        switch self {
        case .s: String(localized: "weight small", comment: "A turn's weight for VoiceOver")
        case .m: String(localized: "weight medium", comment: "A turn's weight for VoiceOver")
        case .l: String(localized: "weight large", comment: "A turn's weight for VoiceOver")
        case .xl: String(localized: "weight extra large", comment: "A turn's weight for VoiceOver")
        }
    }
}

/// A comment on lines of a file, sent back to the agent with the others as
/// one prompt.
struct DiffComment: Identifiable, Hashable {
    let id = UUID()
    let fileID: String
    let repoName: String
    let path: String
    /// The commented lines as they read when the comment was written.
    let lines: [DiffLine]
    var text: String
    /// The agent changed the lines since (after a refresh).
    var outdated = false

    /// “19–20” or “19”.
    var lineLabel: String { Self.label(lines) }

    /// Whether the comment covers more than one line (“lines” or “line”).
    var plural: Bool { Set(lines.compactMap(\.number)).count > 1 }

    /// Only removed lines: their numbers are the old file's.
    var removedOnly: Bool { !lines.isEmpty && lines.allSatisfy { $0.kind == .del } }

    static func label(_ lines: [DiffLine]) -> String { DiffLine.rangeLabel(lines) }
}

/// The Diff window's state (⌘D): one workspace, its files with hunks, the
/// selected file and lines, the comments not yet sent. Comments live here
/// until sent or cleared; the API never sees them before.
@Observable final class DiffModel {
    let ref: String
    weak var app: AppModel?

    var scope: DiffScope = .branch
    var listMode: DiffListMode = .changed
    /// The view options (Unified | Split, Wrap Lines, Hide Whitespace),
    /// app-wide: every Diff window shows the same, stored under `prefsKey`
    /// in the app's settings (`@AppStorage` in the window follows it).
    private(set) var prefs = DiffPrefs()
    /// The detail column's width (Split needs `DiffPrefs.splitMinWidth`);
    /// wide until the window has measured it.
    var detailWidth = Double.infinity
    /// More Context for the file shown: the lines git shows around each
    /// change (`ContextSteps`), and that file fetched with them. Another
    /// file or scope goes back to the default.
    private(set) var context = ContextSteps.default
    private var contextFile: DiffFile? {
        didSet { invalidatePatchCaches(); reindex() }
    }
    /// Word marks per file id (`WordDiff`), computed with the parse.
    private var marksByFile: [String: [DiffLine.Key: [Range<Int>]]] = [:]
    private(set) var diffs: [RepoDiff]?
    private(set) var files: [DiffFile] = [] {
        didSet { invalidatePatchCaches(); reindex() }
    }
    var selectedFile: String? {
        didSet {
            guard selectedFile != oldValue else { return }
            if contextFile != nil, contextFile?.id != selectedFile { resetContext() }
            reindex()
        }
    }
    /// Selected lines of the selected file: indices into its flat lines.
    var selection: ClosedRange<Int>?
    private var anchor: Int?
    /// A comment being written: on the selection.
    var draft: String?
    var comments: [DiffComment] = [] {
        didSet { reindex() }
    }
    /// Lines of the selected file that carry a comment, and the comments
    /// ending on each line (to place them under it).
    private(set) var commentedLines: Set<Int> = []
    private(set) var commentEnds: [Int: [DiffComment]] = [:]
    /// Files whose content changed since the diff was loaded (the stale bar).
    private(set) var staleFiles = 0
    /// An unchanged file opened from the tree: a read-only preview.
    var preview: FileContent?
    var previewRepo = ""
    var loadError: String?
    /// A sheet over the window: Commit… or Push and Open Pull Requests….
    var showCommit = false
    var showPush = false
    /// Send as One Prompt is on its way: a second ⌘↩ does nothing.
    private(set) var sending = false
    /// The session's finished turns (oldest first) and the session itself,
    /// from `session.context_history`: the rail and the chips' numbers.
    private(set) var turns: [DiffTurn] = []
    private(set) var turnSession: Session?
    /// The prompt of the turn running now (the rail's last row).
    private(set) var runningPrompt = ""
    /// The turn picked in the rail (its seq); nil: the last finished one.
    private(set) var pickedTurn: Int?
    /// The rail lists turns without file changes too.
    var showAllTurns = false
    /// The hunk whose chip was clicked: “this hunk came from” under it.
    var openHunk: OpenHunk?
    /// What the loaded diff is (its scope, and its turn): a change of
    /// scope that needs other data loads again.
    private var loadedKey: String?
    /// Given data, never loaded (the gallery).
    private var staged = false
    private var staleTask: Task<Void, Never>?
    private var lastStaleCheck = Date.distantPast

    init(ref: String, app: AppModel?) {
        self.ref = ref
        self.app = app
        prefs = app.flatMap { DiffModel.storedPrefs($0.settings.store) } ?? DiffPrefs()
    }

    // MARK: View options

    /// The `@AppStorage` key of the view options (`DiffPrefs` as JSON).
    static let prefsKey = "diffPrefs"

    static func storedPrefs(_ store: KeyValueStore) -> DiffPrefs? {
        store.string(forKey: prefsKey).flatMap(DiffPrefs.init(rawValue:))
    }

    /// The layout chosen (Unified | Split, ⌥⌘U / ⌥⌘S), kept when the
    /// window is too narrow to show it.
    var layout: DiffLayout {
        get { prefs.layout }
        set { var p = prefs; p.layout = newValue; setPrefs(p) }
    }

    /// The layout shown: Split falls back to Unified under 900 pt.
    var effectiveLayout: DiffLayout { prefs.effectiveLayout(width: detailWidth) }

    /// The detail column is wide enough for Split.
    var splitFits: Bool { detailWidth >= DiffPrefs.splitMinWidth }

    /// Wrap Lines (⌥⌘L, `w`). Split always wraps: two halves that each
    /// scroll sideways are not worth what they cost to read.
    var wrap: Bool {
        get { prefs.wrap }
        set { var p = prefs; p.wrap = newValue; setPrefs(p) }
    }

    /// Whether lines wrap as shown now.
    var wraps: Bool { prefs.wrap || effectiveLayout == .split }

    /// Hide Whitespace (⌃⌘W): the patch is diffed with git's -w.
    var ignoreWhitespace: Bool {
        get { prefs.ignoreWhitespace }
        set { var p = prefs; p.ignoreWhitespace = newValue; setPrefs(p) }
    }

    /// Changes the view options and stores them for every Diff window.
    func setPrefs(_ p: DiffPrefs) {
        guard p != prefs else { return }
        if !staged, let store = app?.settings.store { store.set(p.rawValue, forKey: Self.prefsKey) }
        adopt(p)
    }

    /// Takes view options another window stored; hiding or showing
    /// whitespace loads the patch again.
    func adopt(_ p: DiffPrefs) {
        guard p != prefs else { return }
        let reload = p.ignoreWhitespace != prefs.ignoreWhitespace
        prefs = p
        if reload, !staged, diffs != nil { Task { await load() } }
    }

    // MARK: Context

    /// More Context (⌥⌘X, `e`): the file shown with the next step of
    /// context, fetched alone (`path`); hunks that come within reach join.
    func moreContext() {
        guard canMoreContext, let f = file else { return }
        let next = ContextSteps.next(after: context)
        Task { await fetchContext(next, file: f, restoring: carried()) }
    }

    var canMoreContext: Bool {
        guard !ContextSteps.isWhole(context), let f = file else { return false }
        return !f.hunks.isEmpty
    }

    /// Default Context: back to git's 3 lines.
    func defaultContext() {
        guard context != ContextSteps.default else { return }
        let c = carried()
        resetContext()
        restore(c)
    }

    var canDefaultContext: Bool { context != ContextSteps.default }

    private func resetContext() {
        context = ContextSteps.default
        contextFile = nil
    }

    /// Fetches `f` with `lines` of context; the selection and a comment
    /// being written follow their lines into it.
    private func fetchContext(_ lines: Int, file f: DiffFile, restoring c: Carried) async {
        guard let app, !staged else { return }
        var p = params
        p.context = lines
        p.repo = f.repo
        p.path = f.path
        let key = self.key
        // Another file or scope meanwhile: that one starts at the default.
        func failed() {
            guard selectedFile == f.id, key == self.key else { return }
            if contextFile == nil { context = ContextSteps.default }
            restore(c)
        }
        guard let d = try? await app.client.call(SulkyMethods.workspaceDiff, p), key == self.key, selectedFile == f.id else {
            failed()
            return
        }
        let (parsed, marks) = await Task.detached { () -> ([DiffFile], [String: [DiffLine.Key: [Range<Int>]]]) in
            let parsed = PatchParser.files(d)
            return (parsed, Self.marks(parsed))
        }.value
        guard selectedFile == f.id, key == self.key, let wider = parsed.first(where: { $0.id == f.id }) else { failed(); return }
        marksByFile[wider.id] = marks[wider.id] ?? [:]
        context = lines
        contextFile = wider
        restore(c)
        markOutdated()
    }

    /// The word marks of every file, by its id.
    nonisolated static func marks(_ files: [DiffFile]) -> [String: [DiffLine.Key: [Range<Int>]]] {
        var out: [String: [DiffLine.Key: [Range<Int>]]] = [:]
        for f in files where !f.hunks.isEmpty { out[f.id] = WordDiff.marks(f.hunks) }
        return out
    }

    /// The widest line of a file in columns (Wrap Lines off), counted once
    /// per file as shown.
    func widest(_ f: DiffFile) -> Int {
        let key = "\(f.id)#\(f.lines.count)"
        if let w = widestCache[key] { return w }
        let w = PatchRows.widestLine(f.hunks)
        widestCache[key] = w
        return w
    }

    @ObservationIgnored private var widestCache: [String: Int] = [:]

    // MARK: Cached patch data

    /// The patch rows of the file shown, per (file, layout, gaps): a
    /// sideways scroll or a selection change re-runs the body and must not
    /// rebuild the rows for the whole file (`PatchLines` draws them).
    @ObservationIgnored private var patchRowsCache: [PatchRow]?
    @ObservationIgnored private var patchRowsKey: String?
    /// The file's +/− as shown, per file and Hide Whitespace: the scope
    /// bar's summary and the file rows would count every line of every
    /// file on every pass otherwise.
    @ObservationIgnored private var shownStatCache: [String: FileStat] = [:]
    /// A file's lines by key, per file id (see `lineIndex(_:)`).
    @ObservationIgnored private var lineIndexCache: [String: [DiffLine.Key: Int]] = [:]
    /// The session's transcript prompts, per session and its last event
    /// seq (see `loadTurns()`).
    @ObservationIgnored private var turnPrompts: [String: (seq: Int, prompts: [Entry])] = [:]

    /// Drops what the patch data caches hold: the files were replaced or
    /// the file shown grew with More Context, and their ids stay.
    private func invalidatePatchCaches() {
        patchRowsCache = nil
        patchRowsKey = nil
        shownStatCache = [:]
        lineIndexCache = [:]
    }

    /// The rows of `f` in `layout`, with More Context's gap rows when
    /// `gaps` (the Diff window's patch, uncapped).
    func patchRows(_ f: DiffFile, layout: DiffLayout, gaps: Bool) -> [PatchRow] {
        let key = "\(f.id)#\(layout.rawValue)#\(gaps)"
        if patchRowsKey == key, let rows = patchRowsCache { return rows }
        let rows = PatchRows.rows(f.hunks, layout: layout, gaps: gaps)
        patchRowsKey = key
        patchRowsCache = rows
        return rows
    }

    /// The file's +/− as shown (`DiffFile.shownStat`), cached per file and
    /// option.
    func shownStat(_ f: DiffFile, ignoringWhitespace: Bool) -> FileStat {
        let key = "\(f.id)#\(ignoringWhitespace)"
        if let s = shownStatCache[key] { return s }
        let s = f.shownStat(ignoringWhitespace: ignoringWhitespace)
        shownStatCache[key] = s
        return s
    }

    /// A file's lines by key, cached per file id: the comment marks, the
    /// carried selection and an edited comment all index a file's lines
    /// the same way, and rebuilding the dictionary per file selection
    /// cost its lines every time.
    private func lineIndex(_ f: DiffFile) -> [DiffLine.Key: Int] {
        if let index = lineIndexCache[f.id] { return index }
        let index = Dictionary(f.lines.enumerated().map { ($1.key, $0) }, uniquingKeysWith: { a, _ in a })
        lineIndexCache[f.id] = index
        return index
    }

    /// The word marks of the file shown.
    var marks: [DiffLine.Key: [Range<Int>]] {
        guard let f = file else { return [:] }
        return marksByFile[f.id] ?? [:]
    }

    /// Hide Whitespace is on and the file changed only in whitespace: it
    /// keeps its row and +/−, its patch has no hunk.
    func whitespaceOnly(_ f: DiffFile) -> Bool {
        prefs.ignoreWhitespace && f.hunks.isEmpty && !f.stat.binary && !f.partial && f.stat.added + f.stat.deleted > 0
    }

    /// The unchanged lines before each hunk of the file shown (More
    /// Context's gap rows); none once it shows the whole file.
    var showsGaps: Bool { !ContextSteps.isWhole(context) }

    /// A hunk of a file, by its place in the file.
    struct OpenHunk: Hashable {
        let fileID: String
        let index: Int
    }

    /// A model from given data (the gallery).
    static func staged(ref: String, app: AppModel, diffs: [RepoDiff], selected: String? = nil, layout: DiffLayout = .unified,
                       prefs: DiffPrefs? = nil, scope: DiffScope = .branch, turns: [DiffTurn] = [], session: Session? = nil,
                       runningPrompt: String = "") -> DiffModel {
        let m = DiffModel(ref: ref, app: app)
        m.staged = true
        // Never the stored options: the gallery shows what it stages.
        m.prefs = prefs ?? DiffPrefs(layout: layout)
        m.scope = scope
        m.turns = turns
        m.turnSession = session
        m.runningPrompt = runningPrompt
        let parsed = PatchParser.files(diffs)
        m.marksByFile = marks(parsed)
        m.apply(diffs, parsed)
        if let selected { m.selectedFile = m.visibleFiles.first { $0.path == selected }?.id }
        return m
    }

    // MARK: Data

    /// The files the scope shows.
    var visibleFiles: [DiffFile] {
        scope == .uncommitted ? files.filter(\.stat.uncommitted) : files
    }

    // MARK: Turns

    /// The turn Last turn shows: the picked one, else the last finished.
    var shownTurn: DiffTurn? {
        pickedTurn.flatMap { seq in turns.first { $0.seq == seq } } ?? turns.last
    }

    func turn(_ seq: Int) -> DiffTurn? { turns.first { $0.seq == seq } }

    /// The turns of the shown session that wrote a hunk, oldest first: a
    /// seq of another run (`turn_refs`) is not one of this session's.
    func turns(of hunk: DiffHunk) -> [DiffTurn] {
        hunk.turns(in: turnSession?.id).compactMap { turn($0) }.sorted { $0.number < $1.number }
    }

    /// Another run of the workspace wrote some of the hunk (`turn_refs`):
    /// its chip says “earlier run”, since its seqs are not this session's.
    func fromEarlierRun(_ hunk: DiffHunk) -> Bool {
        guard let id = turnSession?.id, !id.isEmpty else { return false }
        return hunk.turnRefs.contains { $0.session != id }
    }

    /// The rail's turns: those that changed files, or all of them.
    var railTurns: [DiffTurn] { showAllTurns ? turns : turns.filter { $0.files > 0 } }

    /// Turns the rail folds away: they changed no files.
    var quietTurns: [DiffTurn] { turns.filter { $0.files == 0 } }

    /// A turn runs now: the rail's last row says so.
    var running: Bool { (turnSession?.turnStartedAt ?? 0) > 0 || (row?.session?.turnStartedAt ?? 0) > 0 }

    /// Picks a turn in the rail: Last turn shows it.
    func pick(turn seq: Int) {
        pickedTurn = seq == turns.last?.seq ? nil : seq
        openHunk = nil
        resetContext()
        if scope != .lastTurn { scope = .lastTurn }
        compare = nil
        reloadIfNeeded()
    }

    /// ⌥⌘↑ and ⌥⌘↓: the turn before or after the shown one, among those
    /// the rail lists.
    func stepTurn(_ step: Int) {
        let list = railTurns
        guard !list.isEmpty else { return }
        let i = list.firstIndex { $0.seq == shownTurn?.seq } ?? (step > 0 ? -1 : list.count)
        let j = i + step
        guard list.indices.contains(j) else { return }
        pick(turn: list[j].seq)
    }

    func canStepTurn(_ step: Int) -> Bool {
        let list = railTurns
        guard let i = list.firstIndex(where: { $0.seq == shownTurn?.seq }) else { return !list.isEmpty }
        return list.indices.contains(i + step)
    }

    /// The turn `t` jumps to: the open hunk's latest, else the shown one.
    var jumpTarget: DiffTurn? {
        if let o = openHunk, let f = files.first(where: { $0.id == o.fileID }), f.hunks.indices.contains(o.index),
           let seq = f.hunks[o.index].turns(in: turnSession?.id).max(), let t = turn(seq) { return t }
        return scope == .lastTurn ? shownTurn : nil
    }

    /// Show in Transcript (t): the session in the main window, at the
    /// turn's prompt.
    func jumpToTurn() {
        guard let app, let t = jumpTarget else { return }
        if let a = archived {
            // An archived workspace's turn: its history, at the prompt.
            app.openHistory(id: a.workspace.id, project: a.workspace.projectId, session: a.session.id, seq: t.startSeq > 0 ? t.startSeq : t.seq)
            return
        }
        app.openWindow?()
        app.view = .inbox
        app.choose(.entry(ref))
        app.session.reveal(seq: t.startSeq > 0 ? t.startSeq : t.seq)
    }

    /// Chip clicked: “this hunk came from” opens under the patch, or
    /// closes when it was open.
    func toggleProvenance(file: String, hunk: Int) {
        let h = OpenHunk(fileID: file, index: hunk)
        openHunk = openHunk == h ? nil : h
    }

    /// The selected file as shown: with More Context, as fetched with it.
    var file: DiffFile? {
        guard let f = visibleFiles.first(where: { $0.id == selectedFile }) else { return nil }
        if let c = contextFile, c.id == f.id { return c }
        return f
    }

    /// A file by id as shown (the wider one for the file with More Context).
    private func shown(_ id: String?) -> DiffFile? {
        if let c = contextFile, c.id == id { return c }
        return files.first { $0.id == id }
    }

    var row: BoardRow? { app?.row(for: ref) }

    /// An archived workspace's run, opened from its history by
    /// the workspace's id: its turns and the run's diff come from the
    /// snapshots sulky keeps; the branch and the working tree are gone.
    struct ArchivedRun: Equatable {
        let workspace: Workspace
        let session: Session
    }

    private(set) var archived: ArchivedRun?

    /// Shows an archived workspace's run: Turn and Run are its scopes.
    func showArchived(_ a: ArchivedRun) {
        let other = archived?.session.id != a.session.id
        archived = a
        if scope == .branch || scope == .uncommitted { scope = .lastTurn }
        compare = nil
        if other {
            pickedTurn = nil
            loadedKey = nil
            turns = []
            turnSession = nil
        }
    }

    /// A commit of History compared with the base or the upstream
    /// (Compare with Base, Compare with Upstream): while set, it takes the
    /// scope's place; picking a scope ends it.
    struct CommitCompare: Equatable {
        let repo: WorkspaceRepo
        let sha: String
        /// "base", "upstream" or a commit (`WorkspaceDiffParams.against`).
        let against: String
    }

    private(set) var compare: CommitCompare?

    /// Shows a commit against the base or the upstream.
    func compare(_ c: CommitCompare) {
        guard archived == nil else { return }
        if c != compare { resetContext() }
        compare = c
        scope = .branch
        pickedTurn = nil
        openHunk = nil
        reloadIfNeeded()
    }

    /// The scopes this window offers: an archived run has no branch nor
    /// working tree to compare.
    var scopes: [DiffScope] {
        archived == nil ? DiffScope.allCases : [.lastTurn, .session]
    }

    /// The workspace is not in the daemon's status (archived, or a window
    /// restored for a workspace that is gone), and no history opened it.
    var gone: Bool { !staged && app?.status != nil && row == nil && archived == nil }
    var watchHolder: String { "diff:" + ref }

    /// The workspace's title (its short name once it is gone).
    var workspaceName: String { row?.workspace.displayTitle ?? archived?.workspace.displayTitle ?? shortName(ref) }

    /// What the scope asks the daemon for: Branch and Uncommitted share
    /// one diff, Last turn names its turn. Hide Whitespace drops
    /// whitespace from the patch only; More Context asks per file.
    private var params: WorkspaceDiffParams {
        var p = WorkspaceDiffParams(workspace: ref, patch: true, provenance: true, ignoreWhitespace: prefs.ignoreWhitespace)
        if let c = compare {
            p.scope = SulkyKit.DiffScope.commit
            p.commit = c.sha
            p.against = c.against
            p.repo = c.repo.repoId
            return p
        }
        switch scope {
        case .lastTurn:
            p.scope = "turn"
            p.turn = shownTurn?.seq ?? 0
            p.session = turnSession?.id ?? ""
        case .session:
            p.scope = "session"
            p.session = turnSession?.id ?? ""
        case .branch, .uncommitted:
            break
        }
        return p
    }

    private var key: String {
        if let c = compare {
            let what = "commit:\(c.repo.path):\(c.sha):\(c.against)"
            return prefs.ignoreWhitespace ? what + ":-w" : what
        }
        let what = switch scope {
        case .lastTurn: "turn:\(archived?.session.id ?? ""):\(shownTurn?.seq ?? 0)"
        case .session: "session:\(archived?.session.id ?? "")"
        case .branch, .uncommitted: "base"
        }
        return prefs.ignoreWhitespace ? what + ":-w" : what
    }

    private func reloadIfNeeded() {
        guard !staged, key != loadedKey else { return }
        Task { await load() }
    }

    /// The session's turns with their prompts (`session.context_history`,
    /// the transcript's prompts). The transcript (limit 5000) is fetched
    /// once per session state: stepping turns re-runs this, and while the
    /// session has not moved its prompts are the same.
    func loadTurns() async {
        guard let app, !staged else { return }
        let target = archived.map { Target(session: $0.session.id) } ?? Target(workspace: ref)
        guard let h = try? await app.client.call(SulkyMethods.sessionContextHistory, target) else { return }
        let prompts: [Entry]
        if let cached = turnPrompts[h.session.id], cached.seq == h.session.lastEventSeq {
            prompts = cached.prompts
        } else {
            let t = try? await app.client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: h.session.id, limit: 5000))
            prompts = (t?.entries ?? []).filter { $0.kind == "prompt" }
            turnPrompts[h.session.id] = (h.session.lastEventSeq, prompts)
        }
        turns = DiffTurn.list(h.turns, prompts: prompts)
        turnSession = h.session
        if let p = pickedTurn, turn(p) == nil { pickedTurn = nil }
        let last = turns.last?.seq ?? 0
        runningPrompt = prompts.last { $0.seq > last }
            .map { String($0.text.split(separator: "\n").first ?? "") } ?? ""
    }

    /// Loads the diff with its patch; a large patch is parsed off the main actor.
    func load() async {
        guard let app, !staged, !gone else { return }
        await loadTurns()
        // Last turn without a finished turn has nothing to show.
        if scope == .lastTurn, shownTurn == nil {
            loadError = nil
            loadedKey = key
            apply([], [])
            return
        }
        let key = self.key
        let carried = carried()
        do {
            let d = try await app.client.call(SulkyMethods.workspaceDiff, params)
            loadedKey = key
            let (parsed, marks) = await Task.detached { () -> ([DiffFile], [String: [DiffLine.Key: [Range<Int>]]]) in
                let parsed = PatchParser.files(d)
                return (parsed, Self.marks(parsed))
            }.value
            loadError = nil
            marksByFile = marks
            // More Context stays on the file shown: fetched again, the
            // selection follows its lines into the wider file.
            let wider = context != ContextSteps.default ? shown(selectedFile) : nil
            apply(d, parsed, restoring: wider == nil ? carried : nil)
            if let wider, file?.id == wider.id, let f = files.first(where: { $0.id == wider.id }) {
                await fetchContext(context, file: f, restoring: carried)
            } else if wider != nil {
                resetContext()
                restore(carried)
            }
        } catch {
            loadError = SulkyError(error).description
            if diffs == nil { diffs = [] }
        }
    }

    /// What follows its lines across a reload: the selection, the line it
    /// started from, by kind and numbers.
    struct Carried {
        let lo: DiffLine.Key?
        let hi: DiffLine.Key?
        let anchor: DiffLine.Key?
    }

    private func carried() -> Carried {
        let old = file
        func key(_ i: Int?) -> DiffLine.Key? {
            guard let i, let l = old?.lines, l.indices.contains(i) else { return nil }
            return l[i].key
        }
        return Carried(lo: key(selection?.lowerBound), hi: key(selection?.upperBound), anchor: key(anchor))
    }

    /// Puts the selection back on its lines in the file shown now; lines
    /// that are gone take it, and a comment being written, along.
    private func restore(_ c: Carried) {
        guard let f = file else { clearSelection(); return }
        let index = lineIndex(f)
        if let lo = c.lo, let hi = c.hi, let l = index[lo], let h = index[hi] {
            selection = min(l, h)...max(l, h)
            anchor = c.anchor.flatMap { index[$0] } ?? selection?.lowerBound
        } else {
            clearSelection()
        }
    }

    /// New files: the selection, the line the selection started from and
    /// a comment being written follow their lines (by kind and numbers);
    /// lines that are gone take them along. Without `restoring` the
    /// selection waits for the wider file More Context fetches next.
    private func apply(_ d: [RepoDiff], _ parsed: [DiffFile], restoring c: Carried? = nil) {
        let c = c ?? (contextFile == nil ? carried() : nil)
        contextFile = nil
        widestCache = [:]
        diffs = d
        files = parsed
        staleFiles = 0
        if file != nil {
            if let c { restore(c) }
        } else {
            selectedFile = visibleFiles.first?.id
            clearSelection()
        }
        markOutdated()
    }

    private func clearSelection() {
        selection = nil
        anchor = nil
        draft = nil
    }

    /// The workspace moved on (an event, a git check): look again soon, at
    /// most every 5 s, also while events keep coming.
    func noteActivity() {
        guard staleTask == nil, !staged else { return }
        let wait = max(1, 5 - Date().timeIntervalSince(lastStaleCheck))
        staleTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(wait))
            await self?.checkStale()
            self?.staleTask = nil
        }
    }

    /// Whether files changed since the load – their numbers or their lines
    /// (the patch, parsed off the main actor): the diff never moves under
    /// your eyes, a bar offers Refresh. The comparison runs there too: it
    /// used to walk every line of every file on the main actor every 5 s.
    func checkStale() async {
        lastStaleCheck = Date()
        guard let app, diffs != nil, !staged, !gone else { return }
        guard key == loadedKey, let d = try? await app.client.call(SulkyMethods.workspaceDiff, params) else { return }
        let before = Dictionary(files.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let changed = await Task.detached { () -> Int in
            let now = PatchParser.files(d)
            var changed = 0
            var seen = Set<String>()
            for f in now {
                seen.insert(f.id)
                if let b = before[f.id], b.stat == f.stat, b.lines == f.lines { continue }
                changed += 1
            }
            changed += before.keys.filter { !seen.contains($0) }.count
            return changed
        }.value
        if changed > 0, staleFiles == 0 {
            AccessibilityNotification.Announcement(String(localized: "\(changed) files changed while you read", comment: "Diff window: the stale bar")).post()
        }
        staleFiles = changed
    }

    /// Refresh: load again, keep the file and the comments.
    func refresh() {
        Task { await load() }
    }

    /// Comments whose lines read differently now say so.
    private func markOutdated() {
        for i in comments.indices {
            let c = comments[i]
            guard let f = shown(c.fileID) else { comments[i].outdated = true; continue }
            let now = Set(f.lines)
            comments[i].outdated = !c.lines.allSatisfy { now.contains($0) }
        }
    }

    /// The comment marks of the selected file, computed once per change.
    private func reindex() {
        guard let f = shown(selectedFile) else {
            commentedLines = []
            commentEnds = [:]
            return
        }
        let index = lineIndex(f)
        var marked = Set<Int>(), ends: [Int: [DiffComment]] = [:]
        for c in comments where c.fileID == f.id {
            let idx = c.lines.compactMap { index[$0.key] }
            marked.formUnion(idx)
            if let end = idx.max() { ends[end, default: []].append(c) }
        }
        commentedLines = marked
        commentEnds = ends
    }

    // MARK: Files

    func select(file id: String) {
        guard id != selectedFile else { return }
        selectedFile = id
        clearSelection()
        preview = nil
    }

    /// ] and ⌘↓: the next file across repos.
    func nextFile(_ step: Int) {
        let list = visibleFiles
        guard !list.isEmpty else { return }
        let i = list.firstIndex { $0.id == selectedFile } ?? (step > 0 ? -1 : list.count)
        let j = i + step
        guard list.indices.contains(j) else { return }
        listMode = .changed
        select(file: list[j].id)
    }

    func canStep(_ step: Int) -> Bool {
        let list = visibleFiles
        guard let i = list.firstIndex(where: { $0.id == selectedFile }) else { return !list.isEmpty }
        return list.indices.contains(i + step)
    }

    func setScope(_ s: DiffScope) {
        guard scopes.contains(s) else { return }
        if s != scope || compare != nil { resetContext() }
        compare = nil
        scope = s
        if s != .lastTurn { pickedTurn = nil }
        openHunk = nil
        if file == nil { selectedFile = visibleFiles.first?.id; clearSelection() }
        reloadIfNeeded()
    }

    /// Opens a file from the tree: its diff when it changed, else a preview.
    func open(repo: WorkspaceRepo, path: String) {
        if let f = files.first(where: { $0.repoPath == repo.path && $0.path == path }) {
            if !visibleFiles.contains(f) { setScope(.branch) }
            select(file: f.id)
            return
        }
        selectedFile = nil
        clearSelection()
        previewRepo = repo.path
        Task { await loadPreview(repo: repo.repoId, path: path) }
    }

    private func loadPreview(repo: String, path: String) async {
        guard let app, !staged else { return }
        preview = FileContent(repo: repo, path: path)
        if let c = await app.perform(SulkyMethods.workspaceFile, WorkspaceFileParams(workspace: ref, repo: repo, path: path)),
           preview?.path == path {
            preview = c
        }
    }

    /// Shows a preview staged by the gallery.
    func stagePreview(_ c: FileContent, repoPath: String) {
        listMode = .all
        selectedFile = nil
        previewRepo = repoPath
        preview = c
    }

    // MARK: Lines

    private func isLine(_ i: Int) -> Bool {
        guard let l = file?.lines, l.indices.contains(i) else { return false }
        return l[i].kind != .note
    }

    /// A click on a line; with ⇧ the selection grows to it.
    func click(line: Int, extend: Bool) {
        guard isLine(line) else { return }
        if extend, let a = anchor ?? selection?.lowerBound {
            selection = min(a, line)...max(a, line)
        } else {
            anchor = line
            selection = line...line
        }
    }

    /// ↑↓ move the selection, with ⇧ they grow it; notes (“No newline at
    /// end of file”) are stepped over.
    func moveSelection(_ step: Int, extend: Bool) {
        guard let lines = file?.lines, !lines.isEmpty else { return }
        guard let sel = selection else {
            let start = step > 0 ? lines.indices.first { isLine($0) } : lines.indices.last { isLine($0) }
            if let start { click(line: start, extend: false) }
            return
        }
        var head = (anchor == sel.lowerBound ? sel.upperBound : sel.lowerBound) + step
        while lines.indices.contains(head), !isLine(head) { head += step }
        guard lines.indices.contains(head) else { return }
        if extend, let a = anchor {
            selection = min(a, head)...max(a, head)
        } else {
            anchor = head
            selection = head...head
        }
    }

    /// The selected lines that can carry a comment.
    private var selectedLines: [DiffLine] {
        guard let f = file, let sel = selection, f.lines.indices.contains(sel.lowerBound), f.lines.indices.contains(sel.upperBound) else { return [] }
        return f.lines[sel].filter { $0.kind != .note }
    }

    /// ⌘C: the selected lines' text. Lines of one kind copy as the code
    /// reads; removed and added lines together keep git's +/− so the copy
    /// still says which is which.
    var copiedText: String? {
        let lines = selectedLines
        guard !lines.isEmpty else { return nil }
        let mixed = lines.contains { $0.kind == .add } && lines.contains { $0.kind == .del }
        return lines.map { l in
            guard mixed else { return l.text }
            switch l.kind {
            case .add: return "+" + l.text
            case .del: return "-" + l.text
            case .context, .note: return " " + l.text
            }
        }.joined(separator: "\n")
    }

    /// ⌥↩: write a comment on the selected lines, or add the one written.
    func commentLines() {
        if draft != nil { addDraft(); return }
        guard !selectedLines.isEmpty else { return }
        draft = ""
    }

    var canComment: Bool { draft != nil || !selectedLines.isEmpty }

    func addDraft() {
        guard let draft, let f = file else { return }
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        let lines = selectedLines
        guard !text.isEmpty, !lines.isEmpty else { return }
        comments.append(DiffComment(fileID: f.id, repoName: f.repoName, path: f.path, lines: lines, text: text))
        self.draft = nil
        selection = nil
        AccessibilityNotification.Announcement(String(localized: "Comment added to the tray", comment: "VoiceOver: a diff comment")).post()
    }

    func cancelDraft() { draft = nil }

    /// Edit: the comment goes back into the card on its lines.
    func edit(_ c: DiffComment) {
        guard files.contains(where: { $0.id == c.fileID }) else { return }
        if selectedFile != c.fileID { listMode = .changed; select(file: c.fileID) }
        guard let f = shown(c.fileID) else { return }
        let index = lineIndex(f)
        let idx = c.lines.compactMap { index[$0.key] }
        guard let lo = idx.min(), let hi = idx.max() else { return }
        remove(c)
        anchor = lo
        selection = lo...hi
        draft = c.text
    }

    func remove(_ c: DiffComment) {
        comments.removeAll { $0.id == c.id }
    }

    // MARK: Sending

    /// Why Send is off: the workspace is gone or has no session that can
    /// take a prompt.
    var sendBlocker: String? {
        guard let row else {
            return String(localized: "\(workspaceName) no longer exists", comment: "Comment tray: the workspace was archived")
        }
        if row.session?.state == SessionState.external {
            return String(localized: "handed off – reclaim it first", comment: "Comment tray")
        }
        guard let s = row.session, s.isActive else {
            return String(localized: "no agent runs in \(workspaceName) – start it first", comment: "Comment tray")
        }
        return nil
    }

    var canSend: Bool { !comments.isEmpty && !sending && sendBlocker == nil && app?.isOnline == true }

    /// The one prompt: “Comments on the diff:”, then per comment its file
    /// and lines, the lines quoted, and your words, in the order of the files.
    static func prompt(_ comments: [DiffComment], files: [DiffFile]) -> String {
        let order = Dictionary(files.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { a, _ in a })
        let sorted = comments.enumerated().sorted { a, b in
            (order[a.element.fileID] ?? .max, a.element.lines.first?.number ?? 0, a.offset)
                < (order[b.element.fileID] ?? .max, b.element.lines.first?.number ?? 0, b.offset)
        }.map(\.element)
        var parts = [String(localized: "Comments on the diff:", comment: "The prompt of diff comments: its first line")]
        for c in sorted {
            let file = "\(c.repoName)/\(c.path)"
            let where_: String
            switch (c.removedOnly, c.plural) {
            case (true, true): where_ = String(localized: "\(file), removed, old lines \(c.lineLabel):", comment: "The prompt of diff comments: removed lines")
            case (true, false): where_ = String(localized: "\(file), removed, old line \(c.lineLabel):", comment: "The prompt of diff comments: a removed line")
            case (false, true): where_ = String(localized: "\(file), lines \(c.lineLabel):", comment: "The prompt of diff comments: a file and lines")
            case (false, false): where_ = String(localized: "\(file), line \(c.lineLabel):", comment: "The prompt of diff comments: a file and a line")
            }
            let quote = c.lines.map { "> \($0.kind == .add ? "+" : $0.kind == .del ? "-" : " ")\($0.text)" }.joined(separator: "\n")
            parts.append([where_, quote, c.text].joined(separator: "\n"))
        }
        return parts.joined(separator: "\n\n")
    }

    /// Send as One Prompt (⌘↩): to the workspace's session; while a turn
    /// runs it waits until the turn ends (`after_turn`), behind prompts
    /// already queued (QueueList). Only the comments sent leave the tray;
    /// ones added meanwhile stay.
    func send() async {
        guard let app, canSend, let s = row?.session else { return }
        app.keep(ref)
        sending = true
        defer { sending = false }
        let sent = Set(comments.map(\.id))
        let text = Self.prompt(comments, files: files)
        let running = [SessionState.running, SessionState.needsApproval, SessionState.stalled, SessionState.starting].contains(s.state)
        let done = running ? String(localized: "comments queued for \(workspaceName) – sent when the turn ends", comment: "Result line")
            : String(localized: "comments sent to \(workspaceName)", comment: "Result line")
        if await app.perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: s.id, text: text, afterTurn: true), done: done) != nil {
            comments.removeAll { sent.contains($0.id) }
            AccessibilityNotification.Announcement(done).post()
        }
    }

    /// The window a confirmation asked from here belongs to.
    var confirmOrigin: String { "diff:" + ref }

    // MARK: Paths

    /// The selected file's path and the line to open it at: the selection's
    /// first new-side line, or the nearest one to removed lines.
    var selectedPath: (repoPath: String, path: String, line: Int)? {
        if let f = file {
            var line = f.hunks.first?.newStart ?? 0
            if let sel = selection, f.lines.indices.contains(sel.lowerBound) {
                let i = sel.lowerBound
                if let n = f.lines[i].new {
                    line = n
                } else if let n = f.lines[i...].first(where: { $0.new != nil })?.new ?? f.lines[..<i].last(where: { $0.new != nil })?.new {
                    line = n
                }
            }
            return (f.repoPath, f.path, line)
        }
        if let p = preview { return (previewRepo, p.path, 0) }
        return nil
    }

    /// Open in <editor> at the selected file and line.
    func openInEditor() {
        guard let app, let p = selectedPath else { return }
        let repo = row?.workspace.repos.first { $0.path == p.repoPath }?.repoId ?? ""
        Task { await app.openInEditor(ref: ref, repo: repo, path: p.path, line: p.line) }
    }

    /// Whether and how the file heads offer Open in <editor>.
    var editorAction: EditorAction { app?.editorAction ?? EditorAction(config: nil, remote: false) }
}
