import Observation
import SulkyKit
import SwiftUI

/// An archived workspace's history in the middle column,
/// read only: every run from the first, paged upward like a live
/// workspace's (`RunPager`), with `workspace.sessions` and
/// `session.transcript` by the workspace's id; the files sidebar's runs,
/// turns and the branch's commits. Nothing here changes the workspace.
@Observable final class HistoryModel {
    let id: String
    let project: String
    @ObservationIgnored weak var app: AppModel?

    /// The archived workspace (from the group, else looked up by id).
    private(set) var workspace: Workspace?
    /// Why the history could not load.
    private(set) var failure: String?
    private(set) var loading = true
    /// The workspace's own runs, newest first (the header's “2 runs”).
    private(set) var runs: [Session] = []
    /// The newest run: it stands at the end.
    private(set) var current: Session?
    private(set) var entries: [Entry] = []
    private(set) var blocks: [TranscriptBlock] = []
    /// The newest run has entries before the loaded ones.
    private(set) var olderInRun = false
    /// The runs above it, newest first, and what pages on (RunPager).
    private(set) var earlierRuns: [EarlierRun] = []
    private(set) var pager: RunPager?
    private(set) var noEarlierRuns = false
    /// Changes with every load at the top (the top row loads again).
    private(set) var earlierLoads = 0
    @ObservationIgnored private var loadingEarlier = false
    @ObservationIgnored private var loadTask: Task<Void, Never>?
    /// The newest run's turn dividers.
    private(set) var turnFacts: [Int: TurnFact] = [:]
    /// What the newest run's turns changed (TurnChanges).
    private(set) var turnChanges: TurnChangesStore?
    let markdown = MarkdownMemo()
    let turnFolds = TurnFolds()
    /// A search hit's entry (Open History): its run and seq.
    private(set) var revealSeq: Int?
    private(set) var revealRun: String?
    private(set) var revealWords: [String] = []
    private(set) var revealToken = 0
    /// The files sidebar: the runs with the turns that changed
    /// files, then the branch's commits; nil until loaded.
    private(set) var changes: [HistoryRun]?
    private(set) var commits: [RepoCommits]?
    @ObservationIgnored private var changesLoading = false

    init(id: String, project: String, app: AppModel?) {
        self.id = id
        self.project = project
        self.app = app
        workspace = app?.archivedWorkspace(id)
    }

    /// Given data, never loaded (the gallery).
    static func staged(_ w: Workspace, runs: [Session], entries: [Entry], earlier: [EarlierRun] = [], history: [Turn] = [],
                       changes: [HistoryRun]? = nil, commits: [RepoCommits]? = nil) -> HistoryModel {
        let h = HistoryModel(id: w.id, project: w.projectId, app: nil)
        h.workspace = w
        h.runs = runs
        h.current = runs.first
        h.loading = false
        h.setEntries(entries, of: runs.first?.id)
        h.earlierRuns = earlier
        h.noEarlierRuns = true
        h.turnFacts = TurnFact.facts(history, kind: w.kind)
        h.changes = changes
        h.commits = commits
        h.loadTask = Task {}
        return h
    }

    // MARK: Loading

    /// The workspace, its runs and the newest run's last page.
    func load() async {
        if let loadTask { return await loadTask.value }
        let task = Task { await loadOnce() }
        loadTask = task
        await task.value
    }

    private func loadOnce() async {
        guard let app else { return }
        defer { loading = false }
        if workspace == nil { workspace = await app.findArchived(id, project: project) }
        do {
            let r = try await app.client.call(SulkyMethods.workspaceSessions, WorkspaceSessionsParams(workspace: id, limit: 50))
            runs = r.sessions.filter { $0.workspaceId == id || $0.workspaceId.isEmpty }
        } catch {
            failure = SulkyError(error).description
            return
        }
        guard let newest = runs.first else {
            noEarlierRuns = true
            return
        }
        current = newest
        // The newest run's turn cards, as far as its turn snapshots reach:
        // a turn the daemon cannot diff any more shows no card.
        turnChanges = TurnChangesStore(owner: newest.id) { [weak self] seq in
            guard let self, let client = self.app?.client else { return nil }
            return try? await client.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: id, scope: "turn", turn: seq, session: newest.id))
        }
        let t = try? await app.client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: newest.id, limit: SessionModel.tail))
        olderInRun = t?.more ?? false
        await markdown.prepare(t?.entries ?? [], for: newest.id)
        setEntries(t?.entries ?? [], of: newest.id)
        if let h = try? await app.client.call(SulkyMethods.sessionContextHistory, Target(session: newest.id)) {
            turnFacts = TurnFact.facts(h.turns, kind: workspace?.kind ?? "")
        }
    }

    private func setEntries(_ list: [Entry], of session: String?) {
        entries = list
        let p = Perf.begin("blocks", log: false)
        blocks = TranscriptBlock.blocks(list)
        Perf.end(p, "\(list.count)")
        markdown.fill(list, for: session)
    }

    /// The top came into view: the newest run's older entries, then the
    /// run before it (its last page), as in a live workspace.
    var canLoadEarlier: Bool { current != nil && (olderInRun || !noEarlierRuns) }

    func loadEarlier() async {
        guard let client = app?.client, let current, !loadingEarlier else { return }
        loadingEarlier = true
        defer { loadingEarlier = false }
        if olderInRun, let first = entries.first?.seq {
            guard let t = try? await client.call(SulkyMethods.sessionTranscript,
                                                 SessionTranscriptParams(session: current.id, limit: SessionModel.tail, beforeSeq: first)),
                  entries.first?.seq == first else { return }
            olderInRun = t.more
            setEntries(t.entries + entries, of: current.id)
            earlierLoads += 1
            return
        }
        guard !noEarlierRuns else { return }
        var pager = self.pager ?? RunPager(current: current)
        while true {
            guard let before = pager.before else {
                self.pager = pager
                noEarlierRuns = true
                earlierLoads += 1
                return
            }
            guard let r = try? await client.call(SulkyMethods.workspaceSessions, WorkspaceSessionsParams(workspace: id, before: before, limit: 1)) else { return }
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
                let t = try? await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: prev.id, limit: SessionModel.tail))
                earlierRuns.append(EarlierRun(session: prev, next: pager.next(after: prev) ?? current,
                                              blocks: TranscriptBlock.blocks(t?.entries ?? []), cut: t?.more ?? false, entries: t?.entries ?? []))
                if pager.done { noEarlierRuns = true }
                earlierLoads += 1
                return
            }
        }
    }

    /// The divider between an earlier run and the one after it.
    func divider(_ run: EarlierRun) -> String {
        guard let pager else { return RunDivider.text(run.next) }
        return RunDivider.text(pager.boundary(above: run.next, after: run.session))
    }

    /// The oldest run, when it is a fork and nothing is left to page.
    var forkAtTop: Session? {
        guard !canLoadEarlier, let current else { return nil }
        let top = earlierRuns.last?.session ?? current
        return top.forkedFrom.isEmpty ? nil : top
    }

    func divider(top: Session) -> String {
        RunDivider.text(top, source: pager?.forkSources[top.id])
    }

    // MARK: A search hit

    /// Opens the history at an entry (Open History on a hit): pages back
    /// to its run, and within the run to the entry.
    func reveal(session: String, seq: Int, words: [String]) async {
        await load()
        guard let client = app?.client, let current else { return }
        if session == current.id {
            if let first = entries.first?.seq, seq < first,
               let older = try? await SessionModel.pages(client, session: session, before: first, until: { $0.seq <= seq }) {
                setEntries(older + entries, of: current.id)
            }
        } else {
            // The runs above, one at a time, until the hit's.
            var steps = 0
            while !earlierRuns.contains(where: { $0.session.id == session }), canLoadEarlier, steps < 100 {
                let before = earlierLoads
                await loadEarlier()
                steps += 1
                if earlierLoads == before { break }
            }
            if let i = earlierRuns.firstIndex(where: { $0.session.id == session }), earlierRuns[i].cut,
               let first = earlierRuns[i].entries.first?.seq, seq < first,
               let older = try? await SessionModel.pages(client, session: session, before: first, until: { $0.seq <= seq }) {
                let r = earlierRuns[i]
                let all = older + r.entries
                earlierRuns[i] = EarlierRun(session: r.session, next: r.next, blocks: TranscriptBlock.blocks(all), cut: false, entries: all)
            }
        }
        revealRun = session
        revealSeq = seq
        revealWords = words
        revealToken += 1
    }

    // MARK: The files sidebar

    /// Its runs with the turns that changed files and their counts, and
    /// the branch's commits, once.
    func loadChanges() async {
        guard let client = app?.client, changes == nil, !changesLoading else { return }
        changesLoading = true
        defer { changesLoading = false }
        commits = try? await client.call(SulkyMethods.workspaceCommits, WorkspaceCommitsParams(workspace: id))
        var out: [HistoryRun] = []
        for (i, s) in runs.reversed().enumerated() {
            guard let h = try? await client.call(SulkyMethods.sessionContextHistory, Target(session: s.id)) else { continue }
            let t = try? await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: s.id, limit: 5000))
            let turns = DiffTurn.list(h.turns, prompts: t?.entries ?? [])
            var changed: [HistoryTurn] = []
            for turn in turns where turn.files > 0 {
                let d = try? await client.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: id, scope: "turn", turn: turn.seq, session: s.id))
                let stats = (d ?? []).flatMap(\.numstat)
                changed.append(HistoryTurn(turn: turn, files: stats.isEmpty ? turn.files : stats.count,
                                           added: stats.reduce(0) { $0 + $1.added }, deleted: stats.reduce(0) { $0 + $1.deleted }))
            }
            out.append(HistoryRun(session: s, number: i + 1, turns: changed.reversed(), quiet: turns.filter { $0.files == 0 }.map(\.number)))
        }
        changes = out.reversed()
    }

    /// ↩ on a turn, a turn divider's files: its diff in the Diff window.
    func openTurn(_ seq: Int, in session: Session, file: String? = nil) {
        guard let app, let workspace else { return }
        app.openHistoryDiff(workspace, session: session, turn: seq, file: file)
    }

    /// The newest run's turn dividers open their turn's diff.
    var turnDiffAction: EnvironmentAction<Int>? {
        guard let current else { return nil }
        return EnvironmentAction(id: "history/" + current.id) { [weak self] seq in self?.openTurn(seq, in: current) }
    }

    /// Their TurnChanges rows open it at a file.
    var turnFileAction: EnvironmentAction<TurnFileTarget>? {
        guard let current else { return nil }
        return EnvironmentAction(id: "history/" + current.id) { [weak self] t in self?.openTurn(t.turn, in: current, file: t.file) }
    }
}

/// A run in the history's files sidebar: “Run 2 · Claude Code
/// · 3 Dec”, its turns that changed files, newest first, and the numbers
/// of those that changed none.
struct HistoryRun: Identifiable, Equatable {
    let session: Session
    /// 1-based, oldest first.
    let number: Int
    let turns: [HistoryTurn]
    let quiet: [Int]
    var id: String { session.id }
}

/// A turn that changed files: “7 Add the VAT id per country · 2 files ·
/// +36 −3”.
struct HistoryTurn: Identifiable, Equatable {
    let turn: DiffTurn
    let files: Int
    let added: Int
    let deleted: Int
    var id: Int { turn.seq }
}
