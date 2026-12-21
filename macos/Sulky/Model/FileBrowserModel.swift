import AppKit
import Observation
import SulkyKit

extension FileLens {
    var command: CommandID {
        switch self {
        case .changed: .filesLensChanged
        case .agent: .filesLensAgent
        case .all: .filesLensAll
        case .search: .filesLensSearch
        }
    }
}

extension HunkChip {
    /// “turn 3”, “turn 2 · earlier run”, “earlier run”.
    var label: String {
        guard earlier else { return String(localized: "turn \(number ?? 0)", comment: "Diff window: a turn without a prompt") }
        guard let number else { return String(localized: "earlier run", comment: "Files: a hunk's chip, written in an earlier run of the workspace") }
        return String(localized: "turn \(number) · earlier run", comment: "Files: a hunk's chip, a turn of an earlier run of the workspace")
    }
}

/// The files of the shown workspace (FileBrowser
/// README): the files sidebar's lenses and tree, the tabs beside Chat with
/// a file's preview (the turns that wrote its lines) or a patch, what the
/// agent read and whether its copy is out of date, ⌘P, the Search lens
/// (⇧⌘F). One per app: it follows the selected workspace and starts over
/// when that changes; the lens, the tabs and the search are kept per
/// workspace.
@Observable final class FileBrowserModel {
    @ObservationIgnored weak var app: AppModel?
    /// The workspace shown; nil until a workspace first shows.
    private(set) var ref: String?

    /// The lens the person chose, per workspace.
    private var chosen: [String: FileLens] = [:]
    /// The lens shown: the one chosen in this workspace, else Changes when
    /// it has changes and All when not; never Changes without git.
    var lens: FileLens {
        get {
            FileBrowsing.lens(chosen: ref.flatMap { chosen[$0] }, hasGit: row?.workspace.hasGit ?? true,
                      changed: ref.flatMap { FileBrowsing.changedCount(app?.diff(for: $0) ?? [], loaded: app?.diffLoaded(for: $0) ?? false) } ?? 0)
        }
        set {
            let was = lens
            if let ref, newValue != .changed || row?.workspace.hasGit ?? true { chosen[ref] = newValue }
            // The subagent's filter belongs to the Agent lens.
            if newValue != .agent { subagentFilter = nil }
            if lens == .changed, was != .changed { loadChanges() }
        }
    }

    /// The tabs beside Chat, per workspace.
    private var tabsByRef: [String: FileTabs] = [:]
    /// The shown workspace's tabs.
    var tabs: FileTabs {
        get { ref.flatMap { tabsByRef[$0] } ?? FileTabs() }
        set { if let ref { tabsByRef[ref] = newValue } }
    }
    /// The tab in front; nil while Chat shows.
    var activeTab: FileTab? { tabs.active }
    /// A commit's patch by repo path and sha, once loaded.
    private(set) var commitPatches: [String: [DiffFile]] = [:]
    /// The commits whose patch could not be loaded, with why.
    private(set) var commitErrors: [String: String] = [:]
    /// The sidebar's tree was asked for in this workspace: its folders load
    /// (`loadTree`); the tabs and the stale card need only what the agent saw.
    @ObservationIgnored private var treeLoaded = false
    /// The Changes lens's patch with the turn that wrote each hunk
    /// (`workspace.diff` with provenance), per file.
    private(set) var changes: [DiffFile] = []
    /// The turns of the workspace's other runs that wrote a hunk of the
    /// patch (`session.context_history`), by session id: their chips name
    /// the turn in its own run.
    private(set) var runTurns: [String: [Turn]] = [:]
    /// The runs in `runTurns` that ended: theirs are final.
    @ObservationIgnored private var endedRuns: Set<String> = []
    var filter = ""
    /// Filter options › Show Ignored Folders: one counted row each.
    var showIgnored = false {
        didSet { if showIgnored != oldValue { reloadLoaded() } }
    }
    /// The listings loaded so far, by `FileTree.key(repoPath, dir)`.
    var children: [String: [FileEntry]] = [:]
    var expanded: Set<String> = []
    /// The selected row's id.
    var selected: String?
    private(set) var seen: [SeenFile] = []
    /// The same rows by whose call each was, for the Agent lens's
    /// subagent sections; nil while not loaded (and in the gallery).
    private(set) var callers: SeenByCaller?
    private(set) var preview: BrowserFile?
    /// The preview's selected lines (1-based).
    var lineSelection: ClosedRange<Int>?
    /// A line to scroll the preview to (a search hit); the token changes
    /// with each request.
    private(set) var scrollTarget: (line: Int, token: Int)?
    /// The gutter's turn labels (“lines by turn”).
    var linesByTurn = true
    /// Stale files whose banner was dismissed, by id and the read it
    /// concerned (a newer read brings it back).
    var dismissed: Set<String> = []

    // ⌘P shows in the palette's panel: this model keeps its
    // state, the panel asks for it when the flag changes.
    var quickOpen = false {
        didSet { if quickOpen != oldValue { presentInPalette() } }
    }
    var quickQuery = "" {
        didSet { if quickQuery != oldValue { searchFiles() } }
    }
    private(set) var quickResults: [FileEntry] = []
    var quickIndex = 0

    /// The Search lens's search, per workspace until the app quits
    /// (nothing on disk): switching away and back finds it as it was.
    private var searches: [String: FileSearch] = [:]
    /// The shown workspace's search.
    private(set) var search: FileSearch {
        get { ref.flatMap { searches[$0] } ?? FileSearch() }
        set { if let ref { searches[ref] = newValue } }
    }
    var grepQuery: String {
        get { search.query }
        set {
            guard newValue != search.query else { return }
            // Cleared: the search it held goes to the recent ones.
            if newValue.isEmpty { rememberSearch() }
            var s = search
            if newValue.isEmpty, !s.query.isEmpty { s.recentArmed = false }
            s.query = newValue
            s.recentIndex = 0
            search = s
            grep()
        }
    }
    /// The searches run in each workspace, newest first, until the app
    /// quits (nothing on disk).
    private(set) var recentSearches: [String: [RecentSearch]] = [:]
    var grepRegex: Bool {
        get { search.regex }
        set { if newValue != search.regex { search.regex = newValue; grep() } }
    }
    var grepCase: Bool {
        get { search.matchCase }
        set { if newValue != search.matchCase { search.matchCase = newValue; grep() } }
    }
    var grepChangedOnly: Bool {
        get { search.changedOnly }
        set { if newValue != search.changedOnly { search.changedOnly = newValue; grep() } }
    }
    /// The hits, file by file as the lens lists them.
    var grepHits: [GrepHit] { search.cursor.hits }
    /// What the hits were found with: each row underlines its matches.
    var grepMatch: GrepMatch { search.match }
    var grepTruncated: Bool { search.truncated }
    var grepError: String { search.error }
    /// Why the search failed, as the lens says it; nil while it did not.
    var grepFailure: GrepFailure? {
        search.error.isEmpty ? nil : GrepFailure(search.error, query: search.query, regex: search.regex)
    }
    /// A search is on its way and has not answered yet.
    var grepSearching: Bool { search.searching }
    /// The selected hit's index in `grepHits`.
    var grepIndex: Int? { search.cursor.index }
    /// “hit 3 of 7” while a hit opened from the lens shows in its tab.
    var grepPosition: (number: Int, count: Int)? { search.opened ? search.cursor.position : nil }
    /// The files folded in the lens (`GrepCursor.file`).
    var grepFolded: Set<String> { search.folded }
    /// The recent search ↑↓ select while nothing is typed; nil while none
    /// is (the field was just emptied by typing).
    var recentIndex: Int? { search.recentArmed ? search.recentIndex : nil }
    /// The recent search under the pointer: its row shows the ×. Set by
    /// the row's hover, and by the gallery.
    var recentHover: Int?
    /// The File names section: at most five files whose names hold the
    /// words, in ⌘P's order.
    var grepNames: [FileEntry] { Array(search.names.prefix(SearchNames.shown)) }
    /// How many names matched (“5 of 9”); `grepNamesMore` when the
    /// daemon's ranking stopped at its limit.
    var grepNameCount: Int { search.names.count }
    var grepNamesMore: Bool { search.namesMore }
    /// What the names were found with: each row underlines its match.
    var grepNameMatch: GrepMatch { search.nameMatch }
    /// The selected name's index in `grepNames`.
    var grepNameIndex: Int? { search.nameIndex }
    /// ⇧⌘F asked the lens's field to take the keys, its words selected;
    /// the field takes it when it shows (the sidebar may open only now).
    var searchFocusPending = false

    /// Set by the gallery: nothing is fetched.
    @ObservationIgnored var staged = false
    @ObservationIgnored private var searchTask: Task<Void, Never>?
    @ObservationIgnored private var grepTasks: [String: Task<Void, Never>] = [:]
    @ObservationIgnored private var nameTasks: [String: Task<Void, Never>] = [:]
    @ObservationIgnored private var previewTask: Task<Void, Never>?
    @ObservationIgnored private var changesTask: Task<Void, Never>?
    @ObservationIgnored private var scrollToken = 0
    /// The search's ranges in the shown file's text, cached per (repo,
    /// path) and the lines and match they were found with: the preview's
    /// body re-runs on every selection change and must not rescan the
    /// file's text. It goes when the preview's content is read again
    /// (`loadPreview`, `stage`) or the search changes.
    @ObservationIgnored private var grepRangeCache: (key: String, lines: [Int], match: GrepMatch, ranges: [NSRange])?

    init(app: AppModel? = nil) {
        self.app = app
    }

    // MARK: Workspace

    var row: BoardRow? { app?.row(for: ref) }
    private var repos: [WorkspaceRepo] { row?.workspace.repos ?? [] }

    /// The repo a tab names: by path, id or short name.
    func resolve(repo name: String) -> WorkspaceRepo? {
        repos.first { $0.path == name } ?? FileBrowsing.repo(name, in: repos)
    }

    /// The sidebar shows a workspace: the first time, or another one than
    /// before, it starts over and its tree loads; back on the same one,
    /// what changed meanwhile.
    func show(ref: String) {
        if ref != self.ref {
            follow(ref: ref)
        } else if treeLoaded {
            return refresh()
        }
        loadTree()
    }

    /// The workspace shows (its tabs, the stale card): what the agent saw
    /// loads; the tree waits for the sidebar.
    func follow(ref: String) {
        guard ref != self.ref else { return }
        // A search in the workspace we leave stays with it, and among its
        // recent searches.
        rememberSearch()
        self.ref = ref
        treeLoaded = false
        children = [:]
        expanded = []
        selected = nil
        seen = []
        callers = nil
        subagentFilter = nil
        agentOnly = false
        staleOnly = false
        lensSelected = nil
        preview = nil
        grepRangeCache = nil
        lineSelection = nil
        dismissed = []
        quickOpen = false
        quickResults = []
        recentHover = nil
        changes = []
        commitFocus = nil
        runTurns = [:]
        endedRuns = []
        guard !staged else { return }
        Task { await loadSeen() }
        // A tab left open here shows its file again.
        if let t = tabs.active { load(t) }
    }

    /// The sidebar's tree: each repo's root, once per workspace.
    func loadTree() {
        guard !staged, !treeLoaded, let ref else { return }
        treeLoaded = true
        let tree = FileTree(repos: repos, diffs: app?.diff(for: ref) ?? [])
        for repo in repos {
            if !tree.noGit(repo) { expanded.insert(FileTree.key(repo.path, "")) }
            load(repo, dir: "")
        }
        if lens == .changed { loadChanges() }
    }

    /// Stages the browser for the gallery: no daemon.
    func stage(ref: String, children: [String: [FileEntry]], seen: [SeenFile], lens: FileLens, preview: BrowserFile?, selection: ClosedRange<Int>? = nil, changes: [DiffFile] = []) {
        staged = true
        self.changes = changes
        self.ref = ref
        self.children = children
        expanded = Set(children.keys)
        self.seen = seen
        self.lens = lens
        self.preview = preview
        grepRangeCache = nil
        selected = preview?.id
        lineSelection = selection
        tabsByRef[ref] = nil
        if let p = preview {
            let patch = lens == .changed && changes.contains { $0.repoPath == p.repo.path && $0.path == p.path }
            tabs.open(patch ? .filePatch(repo: p.repo.path, path: p.path) : .file(repo: p.repo.path, path: p.path), keep: false)
        }
    }

    /// The tree as computed from what is loaded now.
    func tree(diffs: [RepoDiff], conflicts: [Conflict], editing: Set<String>) -> FileTree {
        FileTree(repos: repos, diffs: diffs, filter: filter, changedOnly: lens == .changed, editing: editing,
                 conflicts: conflicts, children: children, expanded: expanded)
    }

    /// The rows the All lens's outline shows: the tree's visible rows.
    /// Changes and Agent draw their own sections (ChangesLens, AgentLens).
    func rows(_ tree: FileTree) -> [FileTree.Node] { tree.visibleRows }

    /// The Agent lens without the subagents' sections (its filter's “The
    /// agent only”).
    var agentOnly = false {
        didSet { if agentOnly { subagentFilter = nil } }
    }
    /// The Agent lens keeps the files changed since they were read.
    var staleOnly = false
    /// The Changes or Agent lens's selected row (`LensItem.id`): ↑↓ move
    /// it, ↩ opens it, ⌥↩ adds its file to the prompt.
    var lensSelected: String?

    /// Whose files the Agent lens shows.
    var agentWho: AgentWho {
        if let f = subagentFilter { return .subagent(f.id) }
        return agentOnly ? .agent : .everyone
    }

    /// The Agent lens's sections for the shown workspace.
    /// `subagents` with their own files where the daemon said whose call a
    /// row was; `editing` and `edited` the agent's own running edits (with
    /// those of subagents whose rows carry no id).
    func agentGroups(editing: Set<String>, edited: Set<String> = [], subagents: [AgentGroup.Sub]) -> [AgentGroup] {
        var subs = subagents
        // The focus view's filter names the files itself (the subagent may
        // not be in the workspace's list any more).
        if let f = subagentFilter, !subs.contains(where: { $0.id == f.id && (!$0.files.isEmpty || $0.seen != nil) }) {
            subs.removeAll { $0.id == f.id }
            subs.append(AgentGroup.Sub(id: f.id, task: f.task, files: f.files, seen: callers?.of(f.id, startedAt: f.startedAt)))
        }
        let attributed = Set(subs.filter { $0.seen != nil }.map(\.id))
        let own = callers?.own(attributed: attributed) ?? seen
        return AgentGroup.groups(seen: own, editing: editing, edited: edited, subagents: subs, who: agentWho, staleOnly: staleOnly, turnNumber: { self.turnNumber($0) },
                                 turnSeconds: { self.turnSeconds($0) })
    }

    /// The Agent lens's subagent sections' data: each subagent's own files
    /// from `session.files_read` when the daemon recorded whose they were
    /// (else its `paths`), and its running edits from `edits` (by caller,
    /// "" the agent's: `AppModel.turnEditsByCaller`). Newest first.
    func agentSubs(_ agents: [Subagent], in workspace: Workspace, edits: [String: (editing: Set<String>, edited: Set<String>)]) -> [AgentGroup.Sub] {
        func ids(_ paths: Set<String>) -> Set<String> {
            Set(paths.compactMap { p in AppModel.repoFile(p, in: workspace).map { FileTree.key($0.0.path, $0.1) } })
        }
        return SubagentWords.ordered(agents).map { a in
            let seen = callers?.of(a.id, startedAt: a.startedAt)
            let mine = seen == nil ? nil : edits[a.id]
            return AgentGroup.Sub(id: a.id, task: SubagentLane.task(of: a),
                                  files: a.paths.compactMap { AppModel.repoFile($0, in: workspace) }.map { (repo: $0.0, path: $0.1) },
                                  seen: seen, editing: ids(mine?.editing ?? []), edited: ids(mine?.edited ?? []))
        }
    }

    /// The agent's own running edits for `agentGroups`: the agent's, and
    /// those of every subagent without a section of its own (`subs` whose
    /// `seen` is nil, or not listed), as `FileTree.key` ids.
    static func ownEdits(_ edits: [String: (editing: Set<String>, edited: Set<String>)], subs: [AgentGroup.Sub],
                         in workspace: Workspace) -> (editing: Set<String>, edited: Set<String>) {
        let attributed = Set(subs.filter { $0.seen != nil }.map(\.id))
        var editing: Set<String> = [], edited: Set<String> = []
        for (caller, e) in edits where caller.isEmpty || !attributed.contains(caller) {
            editing.formUnion(e.editing)
            edited.formUnion(e.edited)
        }
        func ids(_ paths: Set<String>) -> Set<String> {
            Set(paths.compactMap { p in AppModel.repoFile(p, in: workspace).map { FileTree.key($0.0.path, $0.1) } })
        }
        return (ids(editing), ids(edited.subtracting(editing)))
    }

    /// The Agent lens filtered to one subagent (SubagentFocus › its files):
    /// its id, task and the files its own calls named, in their order.
    struct SubagentFilter: Equatable {
        let id: String
        let task: String
        let files: [(repo: WorkspaceRepo, path: String)]
        /// When it started (unix ms; 0 unknown): whether the daemon said
        /// whose its rows were (`SeenByCaller.of`).
        var startedAt = 0

        static func == (a: Self, b: Self) -> Bool {
            a.id == b.id && a.task == b.task && a.startedAt == b.startedAt && a.files.map { FileTree.key($0.repo.path, $0.path) } == b.files.map { FileTree.key($0.repo.path, $0.path) }
        }

        func contains(_ id: String) -> Bool { files.contains { FileTree.key($0.repo.path, $0.path) == id } }
    }

    /// The chip “subagent: <task>” above the Agent lens's list; cleared
    /// by its ✕, another lens or another workspace.
    var subagentFilter: SubagentFilter?

    /// The Agent lens's filter (⌥⌘F): everyone, the agent only, or one
    /// subagent of `subagents`.
    func setAgentWho(_ who: AgentWho, subagents: [AgentGroup.Sub]) {
        switch who {
        case .everyone:
            agentOnly = false
            subagentFilter = nil
        case .agent:
            agentOnly = true
        case .subagent(let id):
            guard let s = subagents.first(where: { $0.id == id }) else { return }
            agentOnly = false
            subagentFilter = SubagentFilter(id: s.id, task: s.task, files: Self.union(s.files, s.seen))
        }
    }

    /// Shows the Agent lens with only `a`'s files.
    func filter(subagent a: Subagent, files: [(WorkspaceRepo, String)]) {
        lens = .agent
        subagentFilter = SubagentFilter(id: a.id, task: SubagentLane.task(of: a),
                                        files: Self.union(files.map { (repo: $0.0, path: $0.1) }, callers?.of(a.id, startedAt: a.startedAt)),
                                        startedAt: a.startedAt)
    }

    /// The files a subagent's calls named, then those `session.files_read`
    /// lists as its own, each once.
    private static func union(_ files: [(repo: WorkspaceRepo, path: String)], _ seen: [SeenFile]?) -> [(repo: WorkspaceRepo, path: String)] {
        var ids: Set<String> = []
        return (files + (seen ?? []).map { (repo: $0.repo, path: $0.path) }).filter { ids.insert(FileTree.key($0.repo.path, $0.path)).inserted }
    }

    /// Agent's count: the subagent's files while filtered.
    var agentCount: Int { subagentFilter?.files.count ?? seen.count }

    /// “Changed 6”: the diff's files across the repos.
    func changedCount(_ diffs: [RepoDiff]) -> Int { diffs.reduce(0) { $0 + $1.numstat.count } }

    func seen(_ id: String) -> SeenFile? { seen.first { $0.id == id } }

    // MARK: Loading

    func setExpanded(_ n: FileTree.Node, _ on: Bool) {
        guard n.dir, on != expanded.contains(n.id) else { return }
        if on {
            expanded.insert(n.id)
            load(n.repo, dir: n.path)
        } else {
            expanded.remove(n.id)
        }
    }

    /// One folder's listing; folders that hold changes open by themselves,
    /// a folder holding nothing but one folder loads that one too (compact
    /// folders).
    func load(_ repo: WorkspaceRepo, dir: String) {
        guard !staged, let app, let ref else { return }
        let ignored = showIgnored
        Task {
            guard let list = try? await app.client.call(SulkyMethods.workspaceFiles, WorkspaceFilesParams(workspace: ref, repo: repo.repoId, dir: dir, ignored: ignored)),
                  ref == self.ref else { return }
            children[FileTree.key(repo.path, dir)] = list.entries
            let tree = self.tree(diffs: app.diff(for: ref), conflicts: [], editing: [])
            for e in list.entries where e.dir && !e.ignored && tree.changedCount(repo, under: e.path) > 0 {
                let id = FileTree.key(repo.path, e.path)
                if !expanded.contains(id), children[id] == nil {
                    expanded.insert(id)
                    load(repo, dir: e.path)
                }
            }
            if let only = tree.soleFolder(repo, dir: dir), children[FileTree.key(repo.path, only.path)] == nil {
                load(repo, dir: only.path)
            }
        }
    }

    /// The diff changed or the agent saw more: the loaded folders, what it
    /// saw and the preview are read again; the Changes lens's patch (with
    /// provenance, the costly part) only when the diff changed or a turn
    /// ended (`changes`).
    func refresh(changes: Bool = true) {
        guard !staged, ref != nil else { return }
        reloadLoaded()
        if changes, (treeLoaded && lens == .changed) || tabs.tabs.contains(where: \.isPatch) { loadChanges() }
        Task { await loadSeen() }
        if let p = preview { loadPreview(p.repo, path: p.path, keepSelection: true) }
        // The hits follow the files, keeping their place.
        if changes, !search.query.isEmpty { grep() }
    }

    private func reloadLoaded() {
        guard !staged else { return }
        for key in children.keys {
            let parts = key.split(separator: "\u{0}", omittingEmptySubsequences: false)
            guard parts.count == 2, let repo = repos.first(where: { $0.path == String(parts[0]) }) else { continue }
            load(repo, dir: String(parts[1]))
        }
    }

    /// The workspace's patch against its base with provenance: the
    /// Changes lens's preview.
    /// The load in flight, returned so a caller can wait for it (a newer
    /// call cancels it).
    @discardableResult
    func loadChanges() -> Task<Void, Never>? {
        guard !staged, let app, let ref, row?.workspace.hasGit ?? false else { return nil }
        changesTask?.cancel()
        let task = Task {
            guard let d = try? await app.client.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: ref, patch: true, provenance: true)),
                  !Task.isCancelled, ref == self.ref else { return }
            let files = await Task.detached { PatchParser.files(d) }.value
            if files != changes { changes = files }
            await loadRunTurns(files)
        }
        changesTask = task
        return task
    }

    /// The turns of the other runs the patch names. An ended run's turns
    /// do not change, so they are read once; a run still going (one shown
    /// while the current run was not known yet) is read again with each
    /// patch. A run whose history fails is left for the next load.
    private func loadRunTurns(_ files: [DiffFile]) async {
        guard let app, let ref else { return }
        let current = app.session.row?.ref == ref ? app.session.session?.id ?? "" : ""
        let runs = Set(files.flatMap { $0.hunks.flatMap { $0.turnRefs.map(\.session) } }).subtracting([current, ""])
        for id in runs.sorted() where !endedRuns.contains(id) {
            let h = try? await app.client.call(SulkyMethods.sessionContextHistory, Target(session: id))
            guard !Task.isCancelled, ref == self.ref else { return }
            guard let h else { continue }
            if runTurns[id] != h.turns { runTurns[id] = h.turns }
            if h.session.endedAt > 0 { endedRuns.insert(id) }
        }
    }

    /// The chips of a hunk in the Changes lens (`HunkChip.list`): the
    /// shown run's turns by their number, another run's as an earlier one.
    func chips(_ h: DiffHunk) -> [HunkChip] {
        let current = app?.session.row?.ref == ref ? app?.session.session?.id ?? "" : ""
        return HunkChip.list(h, current: current) { session, seq in
            if session == current { return self.turnNumber(seq) }
            return self.runTurns[session].flatMap { HunkChip.number(of: seq, in: $0) }
        }
    }

    /// A chip clicked: the shown run's turn in the transcript, at its
    /// prompt; another run's in a sheet over the window, at its prompt.
    func openTurn(_ chip: HunkChip) {
        guard let app, let ref, let row else { return }
        if !chip.earlier {
            let start = app.session.history.first { $0.seq == chip.seq }?.startSeq ?? 0
            app.view = .inbox
            showChat()
            // The transcript, not a widened lane in its place.
            app.lanes.widened = false
            app.session.reveal(seq: start > 0 ? start : chip.seq)
            return
        }
        let t = runTurns[chip.session]?.first { $0.seq == chip.seq }
        app.hitPeek = SearchHit(sessionId: chip.session, workspace: ref, workspaceId: row.workspace.id, projectId: row.project.id,
                                title: chip.number.map { String(localized: "turn \($0)", comment: "Diff window: a turn without a prompt") } ?? "",
                                seq: t.map { $0.startSeq > 0 ? $0.startSeq : $0.seq } ?? chip.seq,
                                ts: t.map { $0.startedAt > 0 ? $0.startedAt : $0.ts } ?? 0, turn: chip.number ?? 0)
    }

    /// The Changes lens's patch of a file; nil when it has none.
    func change(_ repo: WorkspaceRepo, _ path: String) -> DiffFile? {
        changes.first { $0.repoPath == repo.path && $0.path == path }
    }

    /// `session.files_read` of the workspace's session; none without one.
    func loadSeen() async {
        guard !staged, let app, let ref else { return }
        guard let r = try? await app.client.call(SulkyMethods.sessionFilesRead, Target(workspace: ref)), ref == self.ref else { return }
        let list = SeenFile.list(r.files, repos: repos, session: r.session)
        if list != seen { seen = list }
        let by = SeenByCaller(rows: r.files, repos: repos, session: r.session)
        if by != callers { callers = by }
    }

    // MARK: Selection and preview

    /// The tree's selection: ↑↓ only move it, a click or ↩ opens a tab.
    func select(_ n: FileTree.Node?) {
        selected = n?.id
    }

    /// `workspace.file` with the turns that wrote its lines.
    func loadPreview(_ repo: WorkspaceRepo, path: String, line: Int = 0, keepSelection: Bool = false) {
        if !keepSelection { lineSelection = line > 0 ? line...line : nil }
        if preview?.id != FileTree.key(repo.path, path) { preview = BrowserFile(repo: repo, path: path) }
        if line > 0 { scrollTo(line) }
        guard !staged, let app, let ref else { return }
        previewTask?.cancel()
        previewTask = Task {
            let r: FileContent
            do {
                r = try await app.client.call(SulkyMethods.workspaceFile, WorkspaceFileParams(workspace: ref, repo: repo.repoId, path: path, turns: true))
            } catch {
                guard !Task.isCancelled, preview?.id == FileTree.key(repo.path, path) else { return }
                preview?.error = error.localizedDescription
                return
            }
            guard !Task.isCancelled, ref == self.ref, preview?.id == FileTree.key(repo.path, path) else { return }
            if preview?.content != r {
                preview?.content = r
                preview?.error = ""
                // The text the search's ranges were found in changed.
                grepRangeCache = nil
            }
        }
    }

    private func scrollTo(_ line: Int) {
        scrollToken += 1
        scrollTarget = (line, scrollToken)
    }

    /// The file in front as Copy Path and ⌘O take it: its tab's.
    var picked: PickedFile? {
        guard let ref, let p = preview, let t = activeTab, t.path == p.path, resolve(repo: t.repo)?.path == p.repo.path else { return nil }
        return PickedFile(ref: ref, repoID: p.repo.repoId, repoPath: p.repo.path, path: p.path)
    }

    /// Shows a file in the tree and as a preview tab (⌘P, a search hit, a
    /// subagent's file): the lens stays when it lists the file, else All;
    /// its folders open.
    func reveal(_ repo: WorkspaceRepo, path: String, line: Int = 0) {
        let id = FileTree.key(repo.path, path)
        let diff = app?.diff(for: ref ?? "").first { $0.path == repo.path || $0.repo == repo.repoId }
        let changed = (diff?.numstat ?? []).contains { $0.path == path }
        switch lens {
        case .agent where subagentFilter.map({ $0.contains(id) }) ?? (seen(id) != nil): break
        case .changed where changed: break
        default: lens = .all
        }
        var dir = ""
        let parts = path.split(separator: "/").dropLast()
        expanded.insert(FileTree.key(repo.path, ""))
        for p in parts {
            dir = dir.isEmpty ? String(p) : dir + "/" + p
            let key = FileTree.key(repo.path, dir)
            expanded.insert(key)
            if children[key] == nil { load(repo, dir: dir) }
        }
        selected = id
        openTab(.file(repo: repo.path, path: path), keep: false, line: line)
    }

    /// The reference ⌥↩ adds: the selected lines, else the whole file.
    var reference: FileReference? {
        guard let p = preview else { return nil }
        let repo = FileBrowsing.refName(p.repo)
        guard let s = lineSelection else { return FileReference(repo: repo, path: p.path) }
        return FileReference(repo: repo, path: p.path, from: s.lowerBound, to: s.upperBound)
    }

    /// ⌥↩: the reference goes to the composer (`pendingReference` for the
    /// composer rework; its text into today's field). Nothing is sent.
    func addReference(_ r: FileReference? = nil) {
        guard let app, let r = r ?? reference else { return }
        // An edit keeps the preview tab.
        tabs.keep()
        app.pendingReference = r
        NotificationCenter.default.post(name: .prefillComposer, object: nil, userInfo: ["text": r.text])
    }

    // MARK: What the agent saw

    /// The turn number the transcript shows for a turn's end seq (0: the
    /// running turn); nil when the turns are not loaded.
    func turnNumber(_ seq: Int) -> Int? {
        guard let facts = app?.session.turnFacts else { return nil }
        if seq == 0 { return facts.count + 1 }
        return facts[seq]?.number
    }

    /// An ended turn's length by its end seq; nil for the running turn
    /// (its elapsed time would redraw the sidebar every second) and for a
    /// turn recorded without its start.
    func turnSeconds(_ seq: Int) -> Int? {
        guard seq != 0, let t = app?.session.history.first(where: { $0.seq == seq }) else { return nil }
        return AgentGroup.turnSeconds(startedAt: t.startedAt, endedAt: t.ts)
    }

    /// The preview's context line.
    func contextLine(_ f: SeenFile?) -> String {
        guard let f else { return String(localized: "Not in the agent's context in this run.", comment: "Files: the agent has not read the shown file") }
        let r = f.readTurn.flatMap(turnNumber)
        let e = f.editTurn.flatMap(turnNumber)
        if f.stale {
            if let n = r ?? e { return String(localized: "Read in turn \(n) · changed since", comment: "Files: the agent's copy of the file is out of date") }
            return String(localized: "Changed since the agent read it", comment: "Files: the agent's copy of the file is out of date, turn unknown")
        }
        switch (r, e) {
        case let (r?, e?):
            return String(localized: "In the agent's context: read in turn \(r), edited in turn \(e) – it has the current version.", comment: "Files: context line")
        case let (r?, nil):
            return String(localized: "In the agent's context: read in turn \(r) – it has the current version.", comment: "Files: context line")
        case let (nil, e?):
            return String(localized: "In the agent's context: edited in turn \(e) – it has the current version.", comment: "Files: context line")
        default:
            return String(localized: "In the agent's context – it has the current version.", comment: "Files: context line, turn unknown")
        }
    }

    /// The stale file the banner names: the newest one not dismissed.
    var staleFile: SeenFile? {
        seen.first { $0.stale && !dismissed.contains(Self.dismissKey($0)) }
    }

    private static func dismissKey(_ f: SeenFile) -> String { f.id + "\u{0}\(f.seq)" }

    func dismiss(_ f: SeenFile) { dismissed.insert(Self.dismissKey(f)) }

    /// The prompt Tell the Agent queues.
    static func tellText(_ f: SeenFile) -> String {
        String(localized: "\(f.name) changed since you read it – read it again before you use it.", comment: "The prompt Tell the Agent queues about a stale file")
    }

    /// Tell the Agent: the prompt waits for the turn's end (`after_turn`;
    /// an idle session gets it at once). Only on a click.
    func tellAgent(_ f: SeenFile) async {
        guard let app, let ref, let s = app.row(for: ref)?.session, s.isActive else { return }
        let done = String(localized: "queued for \(app.title(of: ref)): \(f.name) changed", comment: "Result line: Tell the Agent about a stale file")
        if await app.perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: s.id, text: Self.tellText(f), afterTurn: true), done: done) != nil {
            dismiss(f)
        }
    }

    // MARK: Tabs and the sidebar (the lenses' interface, FilesSidebar.swift)

    /// Opens a tab beside Chat: `keep: false` is a single click
    /// (a preview tab the next click replaces), `keep: true` a double click.
    /// The workspace's detail comes forward in the Inbox; the file (and for
    /// a patch the workspace's patch, for a commit its own) loads.
    func openTab(_ tab: FileTab, keep: Bool) {
        openTab(tab, keep: keep, line: 0)
    }

    private func openTab(_ tab: FileTab, keep: Bool, line: Int) {
        guard let app else { return }
        if let r = app.selectedRef, r != ref { follow(ref: r) }
        guard ref != nil else { return }
        if app.view != .inbox {
            // From the Board's sidebar: the card's workspace, its files
            // open; the scope stays for ⌘2.
            if app.filesSidebarBoard { app.filesSidebarInbox = true }
            app.view = .inbox
        }
        tabs.open(tab, keep: keep)
        load(tab, line: line)
    }

    /// What a tab shows, loaded.
    private func load(_ tab: FileTab, line: Int = 0) {
        guard let repo = resolve(repo: tab.repo) else { return }
        switch tab {
        case .file(_, let path), .filePatch(_, let path):
            if preview?.id != FileTree.key(repo.path, path) || line > 0 { loadPreview(repo, path: path, line: line) }
            if tab.isPatch, change(repo, path) == nil { loadChanges() }
        case .commit(_, let sha):
            Task { await loadCommit(repo, sha: sha) }
        case .turn(_, let path, let session, let seq, _):
            Task { await loadTurn(repo, path: path, session: session, seq: seq) }
        }
    }

    /// Brings an open tab to the front.
    func show(tab: FileTab) {
        tabs.show(tab)
        load(tab)
    }

    /// Esc: back to Chat; the tabs stay.
    func showChat() { tabs.show(nil) }

    /// ⌘W: closes the tab in front (or `tab`); the one before it comes
    /// forward, after the last one Chat.
    func closeTab(_ tab: FileTab? = nil) {
        tabs.close(tab)
        if let t = tabs.active { load(t) }
    }

    /// A double click on a tab, or an edit in it: the next click opens
    /// beside it.
    func keepTab(_ tab: FileTab? = nil) { tabs.keep(tab) }

    /// File | Diff vs main in a file's tab: the same tab as the other kind.
    func toggleKind() {
        guard let t = activeTab, t.toggled != t else { return }
        tabs.open(t.toggled, keep: tabs.preview != t)
        load(t.toggled)
    }

    /// Opens the files sidebar, on `lens` when one is given (⌥⌘1–⌥⌘4; the
    /// Branch and PR chips pass `.changed`). Without git Changes shows All.
    func showSidebar(lens: FileLens?) {
        guard let app else { return }
        if let r = app.selectedRef, r != ref { follow(ref: r) }
        app.filesSidebarOpen = true
        if let lens { self.lens = lens }
    }

    /// A commit's patch, once loaded (`FileTab.commit`); nil meanwhile.
    func commitPatch(_ repo: String, sha: String) -> [DiffFile]? {
        resolve(repo: repo).flatMap { commitPatches[$0.path + "\u{0}" + sha] }
    }

    /// Why a commit's patch could not be loaded.
    func commitError(_ repo: String, sha: String) -> String? {
        resolve(repo: repo).flatMap { commitErrors[$0.path + "\u{0}" + sha] }
    }

    /// A commit's patch, once: commits do not change.
    private func loadCommit(_ repo: WorkspaceRepo, sha: String) async {
        let key = repo.path + "\u{0}" + sha
        guard !staged, let ref, commitPatches[key] == nil else { return }
        do {
            let files = try await fetchCommitPatch(ref: ref, repo: repo, sha: sha)
            guard ref == self.ref else { return }
            commitPatches[key] = files
            commitErrors[key] = nil
        } catch {
            guard ref == self.ref else { return }
            commitErrors[key] = error.localizedDescription
        }
    }

    /// One commit's patch from the daemon: `workspace.diff` with scope
    /// "commit" (against its first parent), kept to its repo. A daemon
    /// older than the scope rejects it as unknown: the tab says so.
    func fetchCommitPatch(ref: String, repo: WorkspaceRepo, sha: String) async throws -> [DiffFile] {
        guard let app else { return [] }
        do {
            let d = try await app.client.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: ref, patch: true, scope: SulkyKit.DiffScope.commit,
                                                                                               commit: sha, repo: repo.repoId))
            return await Task.detached { PatchParser.files(d) }.value
        } catch {
            if CommitPatchUnavailable.olderDaemon(error) { throw CommitPatchUnavailable() }
            throw error
        }
    }

    // MARK: History

    /// History under the Changes lens: one repo's commits as a graph.
    @ObservationIgnored private(set) lazy var gitLog = GitLogModel(app: app)

    /// A commit's subject and age for its tab's head: from History's log,
    /// else from the Timeline's entries.
    func commit(_ repo: String, sha: String) -> HistoryCommit? {
        guard let r = resolve(repo: repo) else { return nil }
        if gitLog.repo?.path == r.path, let c = gitLog.commit(sha) { return c }
        return timeline.commit(repo: r, sha: sha)
    }

    // MARK: Timeline

    /// The `workspace.watch` lease History and the Timeline share.
    @ObservationIgnored private(set) lazy var refsLease = RefsLease(app: app)

    /// The Timeline under the All lens: one file's commits and edits.
    @ObservationIgnored private(set) lazy var timeline = FileTimelineModel(app: app)

    /// The commit card over History's and the Timeline's commits.
    @ObservationIgnored private(set) lazy var commitHover = HoverCard(app: app)

    /// What one turn did to one file (`FileTab.turn`), by repo path,
    /// session, seq and path, once loaded.
    private(set) var turnPatches: [String: [DiffFile]] = [:]
    /// The turn patches that could not be loaded, with why.
    private(set) var turnErrors: [String: String] = [:]

    private static func turnKey(_ repo: WorkspaceRepo, path: String, session: String, seq: Int) -> String {
        [repo.path, session, "\(seq)", path].joined(separator: "\u{0}")
    }

    /// A turn tab's patch, once loaded; nil meanwhile.
    func turnPatch(_ repo: String, path: String, session: String, seq: Int) -> [DiffFile]? {
        resolve(repo: repo).flatMap { turnPatches[Self.turnKey($0, path: path, session: session, seq: seq)] }
    }

    func turnError(_ repo: String, path: String, session: String, seq: Int) -> String? {
        resolve(repo: repo).flatMap { turnErrors[Self.turnKey($0, path: path, session: session, seq: seq)] }
    }

    /// An ended turn's patch of one file (`workspace.diff` scope turn with
    /// its session and the path), once: an ended turn does not change.
    private func loadTurn(_ repo: WorkspaceRepo, path: String, session: String, seq: Int) async {
        let key = Self.turnKey(repo, path: path, session: session, seq: seq)
        guard !staged, let app, let ref, turnPatches[key] == nil else { return }
        do {
            let d = try await app.client.call(SulkyMethods.workspaceDiff,
                                              WorkspaceDiffParams(workspace: ref, patch: true, scope: "turn", turn: seq, session: session,
                                                                  repo: repo.repoId, path: path))
            let files = await Task.detached { PatchParser.files(d) }.value
            guard ref == self.ref else { return }
            turnPatches[key] = files
            turnErrors[key] = nil
        } catch {
            guard ref == self.ref else { return }
            turnErrors[key] = SulkyError(error).description
        }
    }

    /// Stages a turn tab's patch for the gallery and the tests.
    func stageTurn(_ repo: WorkspaceRepo, path: String, session: String, seq: Int, files: [DiffFile]) {
        turnPatches[Self.turnKey(repo, path: path, session: session, seq: seq)] = files
    }

    /// The file of a commit's tab to scroll to (a file row of an opened
    /// commit in History); nil: the top.
    var commitFocus: String?

    /// A file of a commit opened from History: the commit's tab, at the file.
    func openCommitFile(_ repo: WorkspaceRepo, sha: String, path: String, keep: Bool) {
        commitFocus = path
        openTab(.commit(repo: repo.path, sha: sha), keep: keep)
    }

    /// Stages a commit's patch for the gallery and the tests.
    func stageCommit(_ repo: WorkspaceRepo, sha: String, files: [DiffFile]) {
        commitPatches[repo.path + "\u{0}" + sha] = files
    }

    // MARK: ⌘P

    /// The panel with ⌘P's field: nothing typed, nothing found yet.
    func openQuick() {
        if !quickOpen {
            quickQuery = ""
            quickResults = []
            quickIndex = 0
        }
        quickOpen = true
        searchFiles()
    }

    private func presentInPalette() {
        guard !staged, let app else { return }
        app.palette.filesChanged(app)
    }

    /// What ⌘P lists: with nothing typed the daemon's ranking grouped by
    /// why (changed, read, recent; five each), else every match.
    var quickShown: [FileEntry] {
        quickQuery.isEmpty ? QuickOpenGroups.group(quickResults).flatMap(\.entries) : quickResults
    }

    /// `workspace.files` with the query: changed and read first, then
    /// recent, then the rest (the daemon ranks).
    func searchFiles() {
        guard quickOpen, !staged, let app, let ref else { return }
        let q = quickQuery
        searchTask?.cancel()
        searchTask = Task {
            try? await Task.sleep(for: .milliseconds(80))
            guard !Task.isCancelled,
                  let r = try? await app.client.call(SulkyMethods.workspaceFiles, WorkspaceFilesParams(workspace: ref, query: q, limit: 20)),
                  !Task.isCancelled, q == quickQuery, ref == self.ref else { return }
            quickResults = r.entries
            quickIndex = min(quickIndex, max(0, quickShown.count - 1))
        }
    }

    /// Stages ⌘P's results for the gallery.
    func stageQuick(_ query: String, _ results: [FileEntry]) {
        staged = true
        quickOpen = true
        quickQuery = query
        quickResults = results
    }

    func moveQuick(_ d: Int) {
        let n = quickShown.count
        guard n > 0 else { return }
        quickIndex = (quickIndex + d + n) % n
    }

    /// ↩ in ⌘P: the file in the tree and the preview.
    func openQuickResult(_ i: Int? = nil) {
        let i = i ?? quickIndex
        let shown = quickShown
        guard shown.indices.contains(i) else { return }
        let e = shown[i]
        guard let repo = FileBrowsing.repo(e.repo, in: repos) else { return }
        quickOpen = false
        reveal(repo, path: e.path)
    }

    // MARK: The Search lens (⇧⌘F)

    /// ⇧⌘F: the files sidebar opens on Search (also when it was closed)
    /// and its field takes the keys with its words selected, to type over.
    func openGrep() {
        showSidebar(lens: .search)
        searchFocusPending = true
        if search.query.isEmpty { search.recentArmed = true }
    }

    var grepGroups: [GrepGroup] { search.cursor.groups }

    /// The searches of this workspace, newest first.
    var recent: [RecentSearch] { recentSearches[ref ?? ""] ?? [] }

    /// Keeps the search the hits belong to among the recent ones (a hit
    /// opens, ↩ in the field, the field is cleared, another workspace).
    func rememberSearch() {
        let s = search
        guard let ref, !s.query.isEmpty, !s.cursor.hits.isEmpty, s.match.query == s.query else { return }
        let r = RecentSearch(query: s.query, regex: s.match.regex, matchCase: s.match.matchCase, changedOnly: s.changedOnly,
                             results: s.cursor.hits.count, files: s.cursor.groups.count)
        recentSearches[ref] = RecentSearches.remembering(r, in: recentSearches[ref] ?? [])
    }

    /// ⌫ on the selected recent search, or the × on a row (`i`): it goes;
    /// the selection stays on its search or takes the next one.
    func removeRecent(_ i: Int? = nil) {
        guard let ref, let i = i ?? recentIndex else { return }
        let r = RecentSearches.removing(at: i, from: recent, selected: search.recentIndex)
        recentSearches[ref] = r.list
        search.recentIndex = r.selected
        recentHover = nil
    }

    /// Clear on the head of the recent searches: all of this workspace's.
    func clearRecent() {
        guard let ref else { return }
        recentSearches[ref] = []
        search.recentIndex = 0
        recentHover = nil
    }

    /// ↩ on a recent search: the same words and options, searched again.
    func runRecent(_ i: Int? = nil) {
        guard let i = i ?? recentIndex, recent.indices.contains(i) else { return }
        let r = recent[i]
        var s = search
        s.regex = r.regex
        s.matchCase = r.matchCase
        s.changedOnly = r.changedOnly
        s.query = r.query
        s.recentIndex = 0
        search = s
        grep()
    }

    /// ↩ in the field: a recent search runs again; the selected name
    /// opens, else a hit (the selected one, else the first; with no hits
    /// the first name), and the lens stays.
    func grepEnter() {
        if search.query.isEmpty { return runRecent() }
        if let n = search.nameIndex { return openGrepName(n) }
        if search.cursor.index == nil, grepHits.isEmpty, !grepNames.isEmpty { return openGrepName(0) }
        openGrepHit(search.cursor.index ?? (grepHits.isEmpty ? nil : 0))
    }

    /// ⌥↩: the selected name's file, or the selected hit's line, as a
    /// reference in the prompt.
    func addGrepSelection() {
        if let n = search.nameIndex { return addGrepName(n) }
        addGrepHit()
    }

    /// There is a name or a hit selected for ↩ and ⌥↩ in the list.
    var grepHasSelection: Bool { search.nameIndex != nil || search.cursor.index != nil }

    /// ↑↓ in the field or the list: the recent searches while nothing is
    /// typed, else the names and then the hits as one list (a folded file
    /// is one stop). Only selects.
    func moveGrep(_ d: Int) {
        if search.query.isEmpty {
            let n = recent.count
            guard n > 0 else { return }
            var s = search
            // The first ↑↓ after the field was emptied selects, from the top.
            s.recentIndex = s.recentArmed ? min(max(s.recentIndex + d, 0), n - 1) : 0
            s.recentArmed = true
            search = s
            return
        }
        var s = search
        guard let next = SearchNames.step(d, name: s.nameIndex, hit: s.cursor.index, names: grepNames.count,
                                          stops: s.cursor.stops(folded: s.folded)) else { return }
        s.nameIndex = next.name
        s.cursor.select(next.hit)
        s.opened = false
        search = s
    }

    /// Selects a hit in the list without opening it.
    func selectGrepHit(_ i: Int?) {
        var s = search
        s.cursor.select(i)
        s.nameIndex = nil
        s.opened = false
        search = s
    }

    /// ↩ or a click on a name: its file as a preview tab (a double click
    /// keeps it), as ⌘P opens it, but the lens stays and the name stays
    /// selected in it.
    func openGrepName(_ i: Int, keep: Bool = false) {
        let names = grepNames
        guard names.indices.contains(i), let repo = FileBrowsing.repo(names[i].repo, in: repos) else { return }
        var s = search
        s.nameIndex = i
        s.cursor.select(nil)
        s.opened = false
        search = s
        rememberSearch()
        selected = FileTree.key(repo.path, names[i].path)
        openTab(.file(repo: repo.path, path: names[i].path), keep: keep)
    }

    /// ⌥↩ on a name: its file as a reference in the prompt.
    func addGrepName(_ i: Int) {
        let names = grepNames
        guard names.indices.contains(i), let repo = FileBrowsing.repo(names[i].repo, in: repos) else { return }
        addReference(FileReference(repo: FileBrowsing.refName(repo), path: names[i].path))
    }

    /// ← and → in the list, or a click on a file's row: folds or opens the
    /// file's hits. Folding the selected hit's file leaves the selection
    /// on its row (its first hit).
    func setFolded(_ file: String, _ on: Bool) {
        var s = search
        guard on != s.folded.contains(file) else { return }
        if on {
            s.folded.insert(file)
            if let h = s.cursor.hit, GrepCursor.file(h) == file {
                s.cursor.select(s.cursor.hits.firstIndex { GrepCursor.file($0) == file })
            }
        } else {
            s.folded.remove(file)
        }
        search = s
    }

    /// `workspace.grep`: .gitignore respected, at most 200 hits with line
    /// and column. Other words start without a selection; the same words
    /// again (an option, the files changed) keep the place.
    func grep() {
        guard !staged, let app, let ref else { return }
        let s = search
        grepTasks[ref]?.cancel()
        nameTasks[ref]?.cancel()
        guard !s.query.isEmpty else {
            var c = s
            c.cursor = GrepCursor()
            c.folded = []
            c.opened = false
            c.error = ""
            c.truncated = false
            c.searching = false
            c.names = []
            c.nameIndex = nil
            c.namesMore = false
            search = c
            return
        }
        search.searching = true
        searchNames(ref: ref, app: app)
        let params = WorkspaceGrepParams(workspace: ref, query: s.query, regex: s.regex, matchCase: s.matchCase, changedOnly: s.changedOnly, limit: 200)
        grepTasks[ref] = Task {
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled else { return }
            // The answer belongs to the workspace it was asked for, shown
            // or not: the search is still there when you come back.
            let current = { @MainActor () -> Bool in
                guard let n = self.searches[ref] else { return false }
                return n.query == params.query && n.regex == params.regex && n.matchCase == params.matchCase && n.changedOnly == params.changedOnly
            }
            do {
                let r = try await app.client.call(SulkyMethods.workspaceGrep, params)
                guard !Task.isCancelled, current(), var n = searches[ref] else { return }
                let same = n.match.query == params.query
                n.cursor.reload(r.hits, keepPlace: same)
                if !same || n.cursor.index == nil { n.opened = false }
                let files = Set(n.cursor.hits.map(GrepCursor.file))
                n.folded = same ? n.folded.intersection(files) : []
                n.match = GrepMatch(query: params.query, regex: params.regex, matchCase: params.matchCase)
                n.truncated = r.truncated
                n.error = ""
                n.searching = false
                searches[ref] = n
            } catch {
                guard !Task.isCancelled, current(), var n = searches[ref] else { return }
                n.cursor = GrepCursor()
                n.opened = false
                n.match = GrepMatch()
                n.error = error.localizedDescription
                n.searching = false
                searches[ref] = n
            }
        }
    }

    /// The File names section: ⌘P's source (`workspace.files` with the
    /// words, ranked by the daemon: changed and read first), kept to the
    /// files whose names match as the hits do. A selected name stays
    /// selected while it is still there.
    private func searchNames(ref: String, app: AppModel) {
        let s = search
        let match = GrepMatch(query: s.query, regex: s.regex, matchCase: s.matchCase)
        let changedOnly = s.changedOnly
        // ⌘P's fuzzy search cannot be asked for a regular expression.
        guard !s.regex else {
            setNames([], match: match, more: false)
            return
        }
        let limit = 200
        nameTasks[ref] = Task {
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled,
                  let r = try? await app.client.call(SulkyMethods.workspaceFiles, WorkspaceFilesParams(workspace: ref, query: match.query, limit: limit)),
                  !Task.isCancelled, let n = searches[ref], n.query == match.query, n.regex == match.regex, n.matchCase == match.matchCase,
                  n.changedOnly == changedOnly else { return }
            setNames(SearchNames.matching(r.entries, match: match, changedOnly: changedOnly), match: match, more: r.entries.count >= limit, ref: ref)
        }
    }

    private func setNames(_ names: [FileEntry], match: GrepMatch, more: Bool, ref: String? = nil) {
        guard let ref = ref ?? self.ref, var n = searches[ref] else { return }
        let was = n.nameIndex.flatMap { n.names.indices.contains($0) ? n.names[$0] : nil }
        n.names = names
        n.nameMatch = match
        n.namesMore = more
        n.nameIndex = was.flatMap { w in
            names.prefix(SearchNames.shown).firstIndex { $0.repo == w.repo && $0.path == w.path }
        }
        searches[ref] = n
    }

    /// Stages the Search lens for the gallery and the tests: the words,
    /// the hits (none and `error` for the error state), a selected hit and
    /// whether it opened (“hit n of m” in its tab), folded files; the
    /// names that match (all of them, the lens shows five) and a selected
    /// one.
    func stageGrep(_ query: String, _ hits: [GrepHit], truncated: Bool = false, error: String = "", regex: Bool = false, changedOnly: Bool = false,
                   selected: Int? = nil, opened: Bool = false, folded: Set<String> = [], names: [FileEntry] = [], selectedName: Int? = nil) {
        staged = true
        lens = .search
        search = FileSearch(query: query, regex: regex, changedOnly: changedOnly, cursor: GrepCursor(hits: hits, index: selectedName == nil ? selected : nil),
                            match: GrepMatch(query: query, regex: regex), truncated: truncated, error: error, folded: folded,
                            opened: opened && selected != nil && selectedName == nil,
                            names: names, nameMatch: GrepMatch(query: query, regex: regex), nameIndex: selectedName)
    }

    /// Stages the searches of a workspace for the gallery.
    func stageRecent(_ list: [RecentSearch], ref: String) {
        recentSearches[ref] = list
    }

    /// ↩ or a click on a hit: its file as a preview tab, at its line and
    /// selected there. The lens stays, and the hit stays selected in it.
    func openGrepHit(_ i: Int? = nil, keep: Bool = false) {
        var s = search
        guard let i = i ?? s.cursor.index, s.cursor.hits.indices.contains(i) else { return }
        s.cursor.select(i)
        s.nameIndex = nil
        let h = s.cursor.hits[i]
        guard let repo = FileBrowsing.repo(h.repo, in: repos) else { return }
        s.folded.remove(GrepCursor.file(h))
        s.opened = true
        search = s
        rememberSearch()
        selected = FileTree.key(repo.path, h.path)
        openTab(.file(repo: repo.path, path: h.path), keep: keep, line: h.line)
    }

    /// ⌃⌘G and ⌃⇧⌘G, from anywhere in the workspace: the next or previous
    /// hit (round the ends) opens in the preview, its file unfolded. A hit
    /// selected but not opened yet opens first.
    func stepHit(_ d: Int) {
        var c = search.cursor
        if c.index == nil || search.opened { c.step(d, wrap: true) }
        openGrepHit(c.index)
    }

    /// There is a hit to step to in the shown workspace.
    var canStepHits: Bool { !search.query.isEmpty && !search.cursor.hits.isEmpty }

    /// The search's matches in a file the preview shows, as ranges in its
    /// text: the preview underlines them as the lens's rows do. The ranges
    /// are cached per (repo, path) and the lines and match they were found
    /// with; the text they were found in goes with the preview's content
    /// (`loadPreview`, `stage` drop the cache).
    func grepRanges(_ repo: WorkspaceRepo, _ path: String, text: String) -> [NSRange] {
        guard !search.query.isEmpty else { return [] }
        let lines = grepHits.filter { $0.path == path && FileBrowsing.repo($0.repo, in: repos)?.path == repo.path }.map(\.line)
        let key = repo.path + "\u{0}" + path
        if let c = grepRangeCache, c.key == key, c.lines == lines, c.match == search.match { return c.ranges }
        let ranges = search.match.ranges(in: text, lines: lines)
        grepRangeCache = (key, lines, search.match, ranges)
        return ranges
    }

    /// “hit 3 of 7” for the tab that shows the hit opened from the lens
    /// (“of 200+” when the daemon cut the list); nil for any other tab.
    func hitLabel(for tab: FileTab) -> String? {
        guard let p = grepPosition, let h = search.cursor.hit, let repo = FileBrowsing.repo(h.repo, in: repos),
              tab == .file(repo: repo.path, path: h.path) else { return nil }
        let total = "\(p.count)" + (search.truncated ? "+" : "")
        return String(localized: "hit \(p.number) of \(total)", comment: "Files: a tab shows a hit of the Search lens, its place among the hits (“hit 3 of 7”)")
    }

    /// ⌥↩ on a hit: its line as a reference in the prompt.
    func addGrepHit(_ i: Int? = nil) {
        guard let i = i ?? search.cursor.index, grepHits.indices.contains(i), let repo = FileBrowsing.repo(grepHits[i].repo, in: repos) else { return }
        let h = grepHits[i]
        addReference(FileReference(repo: FileBrowsing.refName(repo), path: h.path, from: h.line, to: h.line))
    }
}

/// A workspace's search in the Search lens: the words and
/// options, the hits with the selected one, how the daemon answered.
struct FileSearch: Equatable {
    var query = ""
    var regex = false
    var matchCase = false
    var changedOnly = false
    var cursor = GrepCursor()
    /// What the hits were found with (the words may have changed since).
    var match = GrepMatch()
    /// The daemon stopped at the limit.
    var truncated = false
    var error = ""
    /// The files whose hits are folded (`GrepCursor.file`).
    var folded: Set<String> = []
    /// The selected hit was opened in the preview (“hit n of m”).
    var opened = false
    var searching = false
    /// The files whose names hold the words (`SearchNames.matching`), in
    /// ⌘P's order; the lens shows the first five.
    var names: [FileEntry] = []
    /// What the names were found with.
    var nameMatch = GrepMatch()
    /// The daemon's ranking stopped at its limit: there may be more.
    var namesMore = false
    /// The selected name; while one is, no hit is.
    var nameIndex: Int?
    /// The recent search ↑↓ select while nothing is typed.
    var recentIndex = 0
    /// ⌫ may remove the selected recent search: not right after the field
    /// was emptied by typing (the last ⌫ of the words would go on to the
    /// list) until ↑↓ select one.
    var recentArmed = true
}
