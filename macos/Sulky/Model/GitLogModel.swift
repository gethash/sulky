import AppKit
import Observation
import SulkyKit

/// History under the Changes lens (HistorySection README): one repo's
/// `workspace.history` with its pages, the scope, the opened commits and
/// their files, and the actions of its menu. It holds a `workspace.watch`
/// lease while the list shows, reloads when the refs move
/// (`workspace.changed {"refs"}`), when a turn ends and when the git facts
/// change, and drops an answer that a newer load replaced: each load
/// cancels the one in flight, and the daemon stops its git (`cancel`).
/// One per app, owned by `FileBrowserModel`; it follows the shown
/// workspace.
@Observable final class GitLogModel {
    @ObservationIgnored weak var app: AppModel?
    /// The workspace shown.
    private(set) var ref: String?
    /// The repo chosen per workspace (its path), when it has more than one.
    private var chosenRepo: [String: String] = [:]
    /// The scope per workspace.
    private var scopes: [String: GitLogScope] = [:]
    private(set) var state = GitHistory()
    /// The first page is on its way and nothing shows yet.
    private(set) var loading = false
    /// Why the log could not be read; what was shown before stays.
    private(set) var error: String?
    /// When the shown log was read (“checked 20s ago” after a failure).
    private(set) var checkedAt: Date?
    /// The daemon has no `workspace.history` (older than the app).
    private(set) var unavailable = false
    /// The list has the keys.
    var focused = false

    @ObservationIgnored private var loadTask: Task<Void, Never>?
    @ObservationIgnored private var pageTask: Task<Void, Never>?
    @ObservationIgnored private var reloadTask: Task<Void, Never>?
    @ObservationIgnored private var fileTasks: [String: Task<Void, Never>] = [:]
    /// The newest load; an answer of an older one is dropped.
    @ObservationIgnored private var generation = 0
    @ObservationIgnored var staged = false

    /// How long a burst of ref moves settles before the one reload.
    static let settle: Duration = .milliseconds(200)

    init(app: AppModel? = nil) {
        self.app = app
    }

    /// The connection's refs lease, shared with the Timeline.
    private var lease: RefsLease? { app?.files.refsLease }

    var row: BoardRow? { app?.row(for: ref) }

    /// The workspace's git repos in its order.
    var repos: [WorkspaceRepo] { (row?.workspace.repos ?? []).filter(\.isGit) }

    /// The repo History shows: the one chosen, else the first.
    var repo: WorkspaceRepo? {
        let list = repos
        if let ref, let p = chosenRepo[ref], let r = list.first(where: { $0.path == p }) { return r }
        return list.first
    }

    var scope: GitLogScope {
        get { ref.flatMap { scopes[$0] } ?? .branch }
        set {
            guard let ref, newValue != scope else { return }
            scopes[ref] = newValue
            state.scope = newValue
            state.clearLog()
            load()
        }
    }

    /// The pop-up: another repo starts over.
    func choose(repo: WorkspaceRepo) {
        guard let ref, repo.path != self.repo?.path else { return }
        chosenRepo[ref] = repo.path
        state.reset(scope: scope)
        error = nil
        load()
    }

    var log: RepoHistory? { state.log }

    /// The rows, with the working tree's when the repo has changes not
    /// committed.
    func rows(diffs: [RepoDiff]) -> [GitHistoryRow] {
        guard let repo else { return [] }
        let diff = diffs.first { $0.path == repo.path || $0.repo == repo.repoId }
        return state.rows(workingTree: WorkingTreeSize.of(diff))
    }

    // MARK: Showing

    /// The section shows the workspace: another one starts over; the list
    /// loads and, while the list shows (`lease`; not when History is
    /// folded to its head), the lease is taken.
    func show(ref: String, lease: Bool = true) {
        if ref != self.ref {
            release()
            self.ref = ref
            state = GitHistory(scope: scopes[ref] ?? .branch)
            error = nil
            checkedAt = nil
            for t in fileTasks.values { t.cancel() }
            fileTasks = [:]
        }
        load()
        if lease { hold() } else { release() }
    }

    /// The list left the screen (folded, another lens, the sidebar closed):
    /// the lease goes back; what was loaded stays for the folded head.
    func hide() {
        release()
    }

    /// Takes the lease and renews it while the list shows.
    private func hold() {
        guard !staged, let ref else { return }
        lease?.hold("history", ref: ref)
    }

    /// Gives the lease back.
    private func release() {
        lease?.release("history")
    }

    // MARK: Loading

    /// The first page again – as many commits as show, at most 200 –
    /// for the shown repo and scope. The load in flight is cancelled: its
    /// answer would be dropped, and the daemon stops its git.
    @discardableResult
    func load() -> Task<Void, Never>? {
        guard !staged, !unavailable, let app, let ref, let repo else { return nil }
        loadTask?.cancel()
        pageTask?.cancel()
        reloadTask?.cancel()
        generation += 1
        let gen = generation
        if state.log == nil { loading = true }
        let params = WorkspaceHistoryParams(workspace: ref, repo: repo.repoId, scope: scope.rawValue, limit: state.reloadLimit)
        let task = Task { [weak self] in
            do {
                let r = try await app.client.callCancelling(SulkyMethods.workspaceHistory, params)
                guard let self, !Task.isCancelled, gen == generation, ref == self.ref else { return }
                loading = false
                guard let h = Self.pick(r, repo) else {
                    error = String(localized: "no git repo here: no history", comment: "History: the daemon listed no git repo for the workspace")
                    return
                }
                state.apply(h)
                error = h.error.isEmpty ? nil : h.error
                if h.error.isEmpty { checkedAt = AppClock.now }
                keepSelection()
            } catch {
                guard let self, !Task.isCancelled, gen == generation, ref == self.ref else { return }
                loading = false
                if SulkyError(error).isDaemonOlder {
                    unavailable = true
                } else {
                    self.error = SulkyError(error).description
                }
            }
        }
        loadTask = task
        return task
    }

    /// “Load 50 more”: the next page after the cursor.
    @discardableResult
    func loadMore() -> Task<Void, Never>? {
        guard !staged, let app, let ref, let repo, let cursor = state.log?.nextCursor, !cursor.isEmpty, pageTask == nil else { return nil }
        let gen = generation
        let params = WorkspaceHistoryParams(workspace: ref, repo: repo.repoId, scope: scope.rawValue, cursor: cursor, limit: GitHistory.page)
        let task = Task { [weak self] in
            defer { if let self, gen == generation { pageTask = nil } }
            guard let r = try? await app.client.callCancelling(SulkyMethods.workspaceHistory, params),
                  let self, !Task.isCancelled, gen == generation, ref == self.ref, let h = Self.pick(r, repo) else { return }
            if h.error.isEmpty { state.append(h) } else { error = h.error }
        }
        pageTask = task
        return task
    }

    /// The repo's entry of an answer.
    static func pick(_ r: [RepoHistory], _ repo: WorkspaceRepo) -> RepoHistory? {
        r.first { $0.repo == repo.repoId || repoShortName($0.repo) == repoShortName(repo.repoId, path: repo.path) } ?? (r.count == 1 ? r.first : nil)
    }

    /// The refs moved, a turn ended or the git facts changed: one reload
    /// once a burst has settled. Nothing while History has not shown.
    func refresh() {
        guard !staged, ref != nil, state.log != nil || error != nil else { return }
        reloadTask?.cancel()
        reloadTask = Task { [weak self] in
            try? await Task.sleep(for: Self.settle)
            guard !Task.isCancelled else { return }
            self?.load()
        }
    }

    /// `workspace.changed {"refs": ref}`: the shown workspace's refs moved.
    func refsMoved(_ ref: String) {
        if ref == self.ref { refresh() }
    }

    /// The selection stays on its commit across a reload (or goes to the
    /// commit of a file that is gone).
    private func keepSelection() {
        guard let files = app?.files, let id = files.lensSelected, Self.isRow(id) else { return }
        let rows = rows(diffs: app?.diff(for: ref ?? "") ?? [])
        files.lensSelected = GitHistory.keep(selection: id, in: rows)
    }

    /// Ids of History's rows, as `GitHistoryRow` makes them.
    static func isRow(_ id: String) -> Bool {
        id == GitHistoryRow.workingTreeID || id == GitHistoryRow.moreID || id.hasPrefix("c\u{0}") || id.hasPrefix("f\u{0}") || id.hasPrefix("mb\u{0}")
    }

    // MARK: Opened commits

    /// Opens or closes a commit in place; its files load once.
    func setExpanded(_ sha: String, _ on: Bool) {
        guard state.setExpanded(sha, on) else { return }
        loadFiles(sha)
    }

    /// Loads a commit's files once, for the opened commit and for the
    /// commit card; a failed load tries again.
    func loadFiles(_ sha: String) {
        guard !staged, let app, let ref, let repo else { return }
        switch state.files[sha] {
        case .loaded?, .loading?: return
        default: break
        }
        state.setFiles(sha, .loading)
        fileTasks[sha]?.cancel()
        fileTasks[sha] = Task { [weak self] in
            let files = await Self.commitFiles(app: app, ref: ref, repo: repo, sha: sha)
            guard let self, ref == self.ref else { return }
            state.setFiles(sha, files)
            fileTasks[sha] = nil
        }
    }

    /// A commit's files from `workspace.diff` scope commit, without the
    /// patch; git's message when it has no files to show.
    static func commitFiles(app: AppModel, ref: String, repo: WorkspaceRepo, sha: String) async -> CommitFiles {
        do {
            let d = try await app.client.call(SulkyMethods.workspaceDiff,
                                              WorkspaceDiffParams(workspace: ref, scope: SulkyKit.DiffScope.commit, commit: sha, repo: repo.repoId))
            let mine = d.first { $0.path == repo.path || $0.repo == repo.repoId } ?? d.first
            if let e = mine?.error, !e.isEmpty, (mine?.numstat ?? []).isEmpty {
                return .failed(e)
            }
            return .loaded(mine?.numstat ?? [])
        } catch {
            return .failed(SulkyError(error).description)
        }
    }

    func toggle(_ sha: String) { setExpanded(sha, !state.isExpanded(sha)) }

    // MARK: Actions

    /// The commit a row of the shown repo names.
    func commit(_ sha: String) -> HistoryCommit? { state.commit(sha) }

    /// Copy Hash (⌘C on a commit).
    func copyHash(_ c: HistoryCommit) {
        Self.copyHash(c.sha, app: app)
    }

    /// Copy Hash of History and the Timeline: the full hash, the short one
    /// on the result line.
    static func copyHash(_ sha: String, app: AppModel?) {
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(sha, forType: .string)
        app?.show(ok: true, String(localized: "copied \(GitHistory.short(sha))", comment: "Result line: History's Copy Hash"))
    }

    /// ⌘C on a file of an opened commit: its path, as Copy Path gives it.
    func copyPath(_ path: String) {
        guard let repo else { return }
        let abs = (repo.path as NSString).appendingPathComponent(path)
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(abs, forType: .string)
        app?.show(ok: true, String(localized: "copied \((abs as NSString).abbreviatingWithTildeInPath)", comment: "Result line"))
    }

    /// The forge the repo's commits open on: “github”, “gitlab”,
    /// “forgejo”, nil for an unknown host.
    var forge: String? { GitHistory.forge(repo?.forge ?? "", commitURL: log?.commitUrl ?? "") }

    /// Open on GitHub: the commit on the forge; nil without an address.
    func remoteURL(_ c: HistoryCommit) -> URL? { GitHistory.commitURL(log?.commitUrl ?? "", sha: c.sha) }

    func openOnRemote(_ c: HistoryCommit) {
        guard let url = remoteURL(c) else { return }
        NSWorkspace.shared.open(url)
    }

    /// Compare with Base or Upstream: the Diff window on the commit.
    func compare(_ c: HistoryCommit, against: String) {
        guard let app, let ref, let repo else { return }
        app.compareCommit(ref: ref, repo: repo, sha: c.sha, against: against)
    }

    /// Compare with Upstream needs one.
    var hasUpstream: Bool { !(log?.upstream ?? "").isEmpty }

    /// Jump to Turn: the turn that made the commit – in the transcript
    /// when it is the run shown now (selecting its workspace first), in a
    /// sheet for an earlier run, in the archived workspace's history.
    func jump(_ a: Attribution) {
        guard let app else { return }
        Self.jump(a, app: app, project: row?.project.id ?? "")
    }

    /// Jump to Turn of History and the Timeline; `project` is the shown
    /// workspace's, for an archived session whose workspace is gone.
    static func jump(_ a: Attribution, app: AppModel, project: String) {
        guard GitHistory.canJump(a) else { return }
        let seq = GitHistory.revealSeq(a)
        if a.archived {
            app.openHistory(id: a.workspace, project: app.row(for: a.workspaceRef)?.project.id ?? project, session: a.session, seq: seq)
            return
        }
        guard let target = app.row(for: a.workspaceRef) ?? app.status?.rows.first(where: { $0.workspace.id == a.workspace }) else { return }
        if target.session?.id == a.session {
            if app.selectedRef != target.ref { app.choose(.entry(target.ref)) }
            app.view = .inbox
            app.files.showChat()
            app.lanes.widened = false
            app.session.reveal(seq: seq)
            return
        }
        // An earlier run of the workspace: its turn over the window.
        app.hitPeek = SearchHit(sessionId: a.session, workspace: target.ref, workspaceId: target.workspace.id, projectId: target.project.id,
                                title: a.turn > 0 ? String(localized: "turn \(a.turn)", comment: "Diff window: a turn without a prompt") : "",
                                seq: seq, ts: 0, turn: a.turn)
    }

    /// The selected row's commit when History has the keys: ⌘T's target.
    var jumpTarget: Attribution? {
        guard focused, let id = app?.files.lensSelected, id.hasPrefix("c\u{0}") || id.hasPrefix("f\u{0}") else { return nil }
        let parts = id.split(separator: "\u{0}", omittingEmptySubsequences: false)
        guard parts.count >= 2, let a = commit(String(parts[1]))?.attribution, GitHistory.canJump(a) else { return nil }
        return a
    }

    // MARK: Gallery and tests

    /// Stages a log for the gallery: no daemon.
    func stage(ref: String, log: RepoHistory, scope: GitLogScope = .branch, expanded: [String: [FileStat]] = [:]) {
        staged = true
        self.ref = ref
        scopes[ref] = scope
        state = GitHistory(scope: scope)
        state.apply(log)
        for (sha, files) in expanded {
            state.setExpanded(sha, true)
            state.setFiles(sha, .loaded(files))
        }
        checkedAt = AppClock.now
    }
}

/// The views that show one workspace share its lease. Different workspaces
/// can be visible together, and calls on the connection run in order.
final class RefsLease {
    private var holders: [String: String] = [:]
    private var client: SulkyClient?
    private var held: Set<String> = []
    private var updateTask: Task<Void, Never>?
    private var renewal: Task<Void, Never>?
    private var needsRenewal = false

    /// How often the lease is renewed (`WatchRenewSeconds`).
    static let renew: Duration = .seconds(60)

    func hold(_ holder: String, ref: String) {
        guard holders[holder] != ref else { return }
        holders[holder] = ref
        update()
    }

    func release(_ holder: String) {
        guard holders.removeValue(forKey: holder) != nil else { return }
        update()
    }

    func hasHolder(_ holder: String) -> Bool { holders[holder] != nil }

    /// The command socket can drop during a feed reconnect. Reassert every
    /// desired lease after the new snapshot, including on the same client.
    func connect(to client: SulkyClient) {
        if self.client !== client {
            held.removeAll()
            self.client = client
        }
        needsRenewal = true
        update()
    }

    func disconnect() {
        client = nil
        held.removeAll()
        renewal?.cancel()
        renewal = nil
    }

    private func update() {
        guard client != nil, updateTask == nil else { return }
        updateTask = Task { [weak self] in await self?.reconcile() }
    }

    private func reconcile() async {
        while let client {
            let wanted = Set(holders.values)
            let remove = held.subtracting(wanted)
            let add = needsRenewal ? wanted : wanted.subtracting(held)
            needsRenewal = false
            guard !remove.isEmpty || !add.isEmpty else { break }
            held = wanted
            for ref in remove where self.client === client {
                _ = try? await client.call(SulkyMethods.workspaceWatch, WorkspaceWatchParams(workspace: ref, on: false))
            }
            for ref in add where self.client === client {
                _ = try? await client.call(SulkyMethods.workspaceWatch, WorkspaceWatchParams(workspace: ref, on: true))
            }
        }
        updateTask = nil
        guard client != nil, !held.isEmpty else {
            renewal?.cancel()
            renewal = nil
            return
        }
        guard renewal == nil else { return }
        renewal = Task { [weak self] in
            try? await Task.sleep(for: Self.renew)
            guard !Task.isCancelled, let self else { return }
            renewal = nil
            needsRenewal = true
            update()
        }
    }
}
