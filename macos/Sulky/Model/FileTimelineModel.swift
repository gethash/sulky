import AppKit
import Observation
import SulkyKit

/// The Timeline under the All lens (FileTimeline README, board 46b): one
/// file's `workspace.file_history` with its pages, and the actions of its
/// menu. It follows the file tab in front or the tree's selected file. It
/// holds the `workspace.watch` lease (shared with History, `RefsLease`)
/// while its list shows, reloads when the refs move, when a turn ends and
/// when the agent edits a file, and drops an answer that a newer load
/// replaced: each load cancels the one in flight (another file, a
/// reload), and the daemon stops its git (`cancel`). One per app, owned by
/// `FileBrowserModel`.
@Observable final class FileTimelineModel {
    /// The file shown: its repo and its path in it.
    struct Target: Equatable {
        let repo: WorkspaceRepo
        let path: String

        var name: String { (path as NSString).lastPathComponent }
    }

    @ObservationIgnored weak var app: AppModel?
    /// The workspace shown.
    private(set) var ref: String?
    /// The file shown; nil: none picked.
    private(set) var target: Target?
    private(set) var state = FileTimeline()
    /// The files of commits the commit card showed, by sha; kept until the
    /// Timeline shows another repo.
    private(set) var files: [String: CommitFiles] = [:]
    /// The first page is on its way and nothing shows yet.
    private(set) var loading = false
    /// Why the timeline could not be read; what was shown before stays.
    private(set) var error: String?
    /// The daemon has no `workspace.file_history` (older than the app).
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

    init(app: AppModel? = nil) {
        self.app = app
    }

    /// Staged, or the files browser is (the gallery): nothing is fetched.
    private var offline: Bool { staged || (app?.files.staged ?? false) }

    var row: BoardRow? { app?.row(for: ref) }

    // MARK: Which file

    /// The file the Timeline follows: the file tab in front; else the
    /// tree's selected file; while a commit's or a turn's tab is in front
    /// (Diff with Previous opened it), the file shown before.
    func follow(_ files: FileBrowserModel) -> Target? {
        switch files.activeTab {
        case .file(let repo, let path)?, .filePatch(let repo, let path)?:
            if let r = files.resolve(repo: repo) { return Target(repo: r, path: path) }
        case .commit?, .turn?:
            if let target, ref == files.ref { return target }
        case nil:
            break
        }
        return Self.selectedFile(files)
    }

    /// The tree's selected row when it is a file.
    static func selectedFile(_ files: FileBrowserModel) -> Target? {
        guard let id = files.selected else { return nil }
        let parts = id.split(separator: "\u{0}", maxSplits: 1, omittingEmptySubsequences: false)
        guard parts.count == 2, !parts[1].isEmpty, let repo = files.resolve(repo: String(parts[0])) else { return nil }
        let path = String(parts[1])
        let dir = (path as NSString).deletingLastPathComponent
        if let e = files.children[FileTree.key(repo.path, dir)]?.first(where: { $0.path == path }) {
            return e.dir ? nil : Target(repo: repo, path: path)
        }
        return files.children[id] == nil ? Target(repo: repo, path: path) : nil
    }

    // MARK: Showing

    /// The section shows a workspace's file: another one starts over and
    /// cancels what was loading; the list loads and, while it shows
    /// (`lease`; not when folded to its head), the lease is taken.
    func show(ref: String, target: Target?, lease: Bool = true) {
        guard !offline else { return }
        if ref != self.ref || target != self.target {
            loadTask?.cancel()
            pageTask?.cancel()
            reloadTask?.cancel()
            pageTask = nil
            generation += 1
            if ref != self.ref || target?.repo.path != self.target?.repo.path {
                fileTasks.values.forEach { $0.cancel() }
                fileTasks = [:]
                files = [:]
            }
            self.ref = ref
            self.target = target
            state.reset()
            error = nil
            loading = false
            if let id = app?.files.lensSelected, FileTimelineRow.isRow(id) { app?.files.lensSelected = nil }
        }
        if target != nil { load() }
        if lease, target != nil { hold() } else { release() }
    }

    /// The list left the screen (folded, another lens, the sidebar closed).
    func hide() {
        release()
    }

    private func hold() {
        guard !offline, let ref else { return }
        app?.files.refsLease.hold("timeline", ref: ref)
    }

    private func release() {
        app?.files.refsLease.release("timeline")
    }

    // MARK: Loading

    /// The first page again – as many commits as show, at most 200. The
    /// load in flight is cancelled: its answer would be dropped, and the
    /// daemon stops its git.
    @discardableResult
    func load() -> Task<Void, Never>? {
        guard !offline, !unavailable, let app, let ref, let target else { return nil }
        loadTask?.cancel()
        pageTask?.cancel()
        pageTask = nil
        reloadTask?.cancel()
        generation += 1
        let gen = generation
        if state.history == nil { loading = true }
        let params = WorkspaceFileHistoryParams(workspace: ref, path: target.path, repo: target.repo.repoId, limit: state.reloadLimit)
        let task = Task { [weak self] in
            do {
                let h = try await app.client.callCancelling(SulkyMethods.workspaceFileHistory, params)
                guard let self, !Task.isCancelled, gen == generation else { return }
                loading = false
                state.apply(h)
                error = h.error.isEmpty ? nil : h.error
                keepSelection()
            } catch {
                guard let self, !Task.isCancelled, gen == generation else { return }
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
        guard !offline, let app, let ref, let target, let cursor = state.history?.nextCursor, !cursor.isEmpty, pageTask == nil else { return nil }
        let gen = generation
        let params = WorkspaceFileHistoryParams(workspace: ref, path: target.path, repo: target.repo.repoId, cursor: cursor, limit: FileTimeline.page)
        let task = Task { [weak self] in
            defer { if let self, gen == generation { pageTask = nil } }
            guard let h = try? await app.client.callCancelling(SulkyMethods.workspaceFileHistory, params),
                  let self, !Task.isCancelled, gen == generation else { return }
            state.append(h)
        }
        pageTask = task
        return task
    }

    /// The refs moved, a turn ended or the agent edited a file: one reload
    /// once a burst has settled. Nothing while the Timeline has not shown.
    func refresh() {
        guard !offline, ref != nil, target != nil, state.history != nil || error != nil else { return }
        reloadTask?.cancel()
        reloadTask = Task { [weak self] in
            try? await Task.sleep(for: GitLogModel.settle)
            guard !Task.isCancelled else { return }
            self?.load()
        }
    }

    /// `workspace.changed {"refs": ref}`: the shown workspace's refs moved.
    func refsMoved(_ ref: String) {
        if ref == self.ref { refresh() }
    }

    /// The rows, with the uncommitted one when the file differs from the
    /// last commit.
    func rows(diffs: [RepoDiff]) -> [FileTimelineRow] {
        guard let target else { return [] }
        let diff = diffs.first { $0.path == target.repo.path || $0.repo == target.repo.repoId }
        return state.rows(uncommitted: FileTimeline.uncommitted(diff, path: target.path))
    }

    /// The selection stays on its entry across a reload, or goes.
    private func keepSelection() {
        guard let files = app?.files, let id = files.lensSelected, FileTimelineRow.isRow(id) else { return }
        files.lensSelected = FileTimeline.keep(selection: id, in: rows(diffs: app?.diff(for: ref ?? "") ?? []))
    }

    // MARK: Actions

    /// Diff with Previous (↩, a double-click): the entry's change as a tab
    /// – the uncommitted file's patch, a commit's patch at this file, the
    /// turn's patch of this file.
    func diffWithPrevious(_ r: FileTimelineRow, keep: Bool) {
        guard r.canDiff, let files = app?.files, let target else { return }
        switch r.kind {
        case .uncommitted:
            files.openTab(.filePatch(repo: target.repo.path, path: target.path), keep: keep)
        case .commit(let e):
            files.openCommitFile(target.repo, sha: e.sha, path: e.path.isEmpty ? target.path : e.path, keep: keep)
        case .edit(let e):
            guard let a = e.attribution else { return }
            files.openTab(.turn(repo: target.repo.path, path: e.path.isEmpty ? target.path : e.path, session: a.session, seq: a.seq, turn: a.turn),
                          keep: keep)
        case .more:
            break
        }
    }

    /// Jump to Turn (⌘T, the badge).
    func jump(_ a: Attribution) {
        guard let app else { return }
        GitLogModel.jump(a, app: app, project: row?.project.id ?? "")
    }

    /// Copy Hash (⌘C on a commit).
    func copyHash(_ r: FileTimelineRow) {
        guard r.canCopyHash, let sha = r.entry?.sha else { return }
        GitLogModel.copyHash(sha, app: app)
    }

    /// Loads a commit's files once, for the commit card; a failed load
    /// tries again.
    func loadFiles(_ sha: String) {
        guard !offline, let app, let ref, let repo = target?.repo else { return }
        switch files[sha] {
        case .loaded?, .loading?: return
        default: break
        }
        files[sha] = .loading
        fileTasks[sha]?.cancel()
        fileTasks[sha] = Task { [weak self] in
            let f = await GitLogModel.commitFiles(app: app, ref: ref, repo: repo, sha: sha)
            guard let self, ref == self.ref, repo.path == target?.repo.path else { return }
            files[sha] = f
            fileTasks[sha] = nil
        }
    }

    /// Open on GitHub: the commit on the forge; nil without an address.
    func remoteURL(sha: String) -> URL? { GitHistory.commitURL(state.history?.commitUrl ?? "", sha: sha) }

    /// The forge the repo's commits open on, as History names it.
    var forge: String? { GitHistory.forge(target?.repo.forge ?? "", commitURL: state.history?.commitUrl ?? "") }

    /// The selected row when the Timeline has the keys.
    var selectedRow: FileTimelineRow? {
        guard let id = app?.files.lensSelected, FileTimelineRow.isRow(id) else { return nil }
        return rows(diffs: app?.diff(for: ref ?? "") ?? []).first { $0.id == id }
    }

    /// ⌘T's target: the selected entry's turn while the list has the keys.
    var jumpTarget: Attribution? {
        guard focused, let r = selectedRow, r.canJump else { return nil }
        return r.entry?.attribution
    }

    /// A commit of the shown file, for its tab's head.
    func commit(repo: WorkspaceRepo, sha: String) -> HistoryCommit? {
        guard target?.repo.path == repo.path,
              let e = state.history?.entries.first(where: { $0.kind == "commit" && ($0.sha == sha || $0.sha.hasPrefix(sha)) }) else { return nil }
        return HistoryCommit(sha: e.sha, subject: e.subject, author: e.author, time: e.time, attribution: e.attribution)
    }

    // MARK: Gallery and tests

    /// Stages a timeline for the gallery: no daemon.
    func stage(ref: String, target: Target?, history: FileHistory?) {
        staged = true
        self.ref = ref
        self.target = target
        state = FileTimeline()
        if let history { state.apply(history) }
    }
}
