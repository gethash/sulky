import SulkyKit
import SwiftUI

/// An archived workspace's history in the middle column: the
/// HistoryHeader, then every run from the first, read only, paged upward
/// like a live workspace's. No composer, no activity line, no terminal
/// strip: nothing runs here.
struct HistoryView: View {
    @Environment(AppModel.self) private var model
    let history: HistoryModel

    var body: some View {
        VStack(spacing: 0) {
            HistoryHeaderView(history: history)
            Divider()
            HistoryTranscript(history: history)
        }
        .background(Palette.window, ignoresSafeAreaEdges: [])
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("history")
    }
}

/// The header with the history's data and its one action.
struct HistoryHeaderView: View {
    @Environment(AppModel.self) private var model
    let history: HistoryModel

    var body: some View {
        let w = history.workspace
        HistoryHeader(title: w?.displayTitle ?? history.id, project: model.projectName(history.project),
                      archivedAt: w?.archivedAt ?? 0, automatic: w?.archivedBy == "auto", branch: HistoryBranch(w, commits: history.commits),
                      pr: w.flatMap(HistoryHeader.pr), runs: history.runs,
                      restore: w.map { w in { model.askRestore(w) } },
                      purge: w.flatMap { w in ArchivePurge.canPurge(w, online: model.isOnline) ? { model.askPurge(w) } : nil },
                      showChanges: { model.files.showSidebar(lens: .changed) })
    }
}

extension ArchivedBranchState {
    var label: String {
        switch self {
        case .kept: String(localized: "kept", comment: "History: the archived workspace's branch still exists")
        case .deleted: String(localized: "deleted", comment: "History: the archived workspace's branch was deleted")
        case .unknown: String(localized: "unknown", comment: "History: the branch could not be checked")
        }
    }

    static var unavailable: String {
        String(localized: "Could not check the branch. Each turn still shows what it changed.", comment: "History: branch status unavailable")
    }
}

/// The branch an archived workspace worked on, as its header and files
/// sidebar say it: “sulky/tax-export kept · ↑4” or “sulky/spike-x deleted”.
struct HistoryBranch: Equatable {
    let name: String
    let state: ArchivedBranchState
    /// The branch's own commits, when known.
    var ahead = 0
    /// Its repos, when more than one worked on it.
    var repos: [String] = []

    /// The first worktree repo's branch; nil for a direct workspace or one
    /// without git.
    init?(_ w: Workspace?, commits: [RepoCommits]?) {
        guard let w else { return nil }
        let worktrees = w.repos.filter(\.isWorktree).filter { !$0.branch.isEmpty }
        guard let first = worktrees.first else { return nil }
        name = first.branch
        state = ArchivedBranchState(first.branchState)
        ahead = commits?.filter { $0.branch == first.branch }.map(\.commits.count).max() ?? 0
        repos = worktrees.filter { $0.branch == name && ArchivedBranchState($0.branchState) == state }.map { repoShortName($0.repoId, path: $0.path) }
    }
}

/// The top of an archived workspace's history (HistoryHeader README), in
/// place of SessionHeader: line 1 the title, “· project” and Restore…;
/// line 2 the hollow gray dot and “archived 3 Dec”, the Branch chip
/// (a button only when kept), a pull request that was opened, and
/// the runs.
struct HistoryHeader: View {
    let title: String
    let project: String
    let archivedAt: Int
    /// Clean up archived it (`archived_by` auto): “archived automatically 20 Dec”.
    var automatic = false
    let branch: HistoryBranch?
    var pr: (number: Int, state: String)? = nil
    let runs: [Session]
    /// Restore… (nil while the workspace is unknown).
    var restore: (() -> Void)? = nil
    var purge: (() -> Void)? = nil
    var showChanges: () -> Void = {}

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(spacing: 14) {
                titleText
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .accessibilityAddTraits(.isHeader)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if let purge {
                    Button(action: purge) { Text("Purge History…", comment: "Archive: open the purge confirmation") }
                        .controlSize(.small)
                        .accessibilityIdentifier("history.purge")
                }
                if let restore {
                    // Small, not the accent: nothing here is urgent.
                    Button(action: restore) { Text("Restore…", comment: "Menu: an archived workspace back as a new one") }
                        .controlSize(.small)
                        .help(Text("Puts the branch back as a new workspace with a fresh agent", comment: "History header: Restore…'s tooltip"))
                        .accessibilityIdentifier("history.restore")
                }
            }
            HStack(spacing: 6) {
                HStack(spacing: 6) {
                    Dot(color: Palette.gray, size: Layout.dot, hollow: true)
                    Group {
                        if automatic {
                            Text("archived automatically \(ArchivedDay.text(archivedAt))", comment: "History header: the day Clean up archived the workspace")
                        } else {
                            Text("archived \(ArchivedDay.text(archivedAt))", comment: "History header: the day the workspace was archived")
                        }
                    }
                    .foregroundStyle(Palette.ink)
                }
                .font(.style(.meta))
                .fixedSize()
                if let branch { branchChip(branch) }
                if let pr {
                    HeaderChip(popup: false, action: showChanges) {
                        TextRuns().adding("PR #\(pr.number)", Palette.ink).adding(" " + prStateWord(pr.state), Palette.dim).text
                    }
                }
                if !runs.isEmpty {
                    Text(verbatim: runsLine)
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .lineLimit(1).truncationMode(.tail)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .frame(height: 22)
            .clipped()
        }
        .padding(.horizontal, Space.s6)
        .padding(.top, Space.s4)
        .padding(.bottom, Space.s3)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: spoken))
    }

    @ViewBuilder private func branchChip(_ b: HistoryBranch) -> some View {
        if b.state == .kept {
            HeaderChip(popup: false, action: showChanges) {
                TextRuns().adding(b.name, Palette.ink)
                    .adding(" " + b.state.label, Palette.dim)
                    .adding(b.ahead > 0 ? " · ↑\(b.ahead)" : "", Palette.dim).text
            }
            .accessibilityIdentifier("history.branch")
        } else {
            // No verified branch to open.
            TextRuns().adding(b.name, Palette.dim)
                .adding(" " + b.state.label, Palette.dim).text
                .font(.style(.meta))
                .lineLimit(1)
                .padding(.horizontal, 9)
                .frame(height: 22)
                .background(Palette.fill1.opacity(0.5), in: Capsule())
                .fixedSize()
                .help(Text(verbatim: b.state == .unknown ? ArchivedBranchState.unavailable
                           : String(localized: "The branch was deleted. The turns are still available.", comment: "History: the deleted branch's tooltip")))
                .accessibilityIdentifier("history.branch")
        }
    }

    /// “Export tax per order · shop”.
    private var titleText: Text {
        var runs = TextRuns()
        runs.add(title, Palette.ink)
        if !project.isEmpty { runs.add(" · " + project, Palette.dim, font: .style(.title).weight(.regular)) }
        return runs.text.font(.style(.title))
    }

    /// “2 runs · OpenCode, Claude Code”: the harnesses in the order they ran.
    var runsLine: String {
        var harnesses: [String] = []
        for s in runs.reversed() where !harnesses.contains(harnessName(s.harness)) { harnesses.append(harnessName(s.harness)) }
        let count = String(localized: "\(runs.count) runs", comment: "History header: how many runs the archived workspace had")
        return ([count] + [harnesses.joined(separator: ", ")].filter { !$0.isEmpty }).joined(separator: " · ")
    }

    /// “Export tax per order, archived workspace in shop, archived 3
    /// December, branch sulky/tax-export kept”.
    private var spoken: String {
        var parts = [String(localized: "\(title), archived workspace in \(project)", comment: "History header for VoiceOver"),
                     automatic ? String(localized: "archived automatically \(ArchivedDay.spoken(archivedAt))", comment: "History header for VoiceOver: the day Clean up archived it")
                               : String(localized: "archived \(ArchivedDay.spoken(archivedAt))", comment: "History header for VoiceOver: the day it was archived")]
        if let branch {
            switch branch.state {
            case .kept: parts.append(String(localized: "branch \(branch.name) kept", comment: "History header for VoiceOver"))
            case .deleted: parts.append(String(localized: "branch \(branch.name) deleted", comment: "History header for VoiceOver"))
            case .unknown: parts.append(String(localized: "status of branch \(branch.name) unknown", comment: "History header for VoiceOver"))
            }
        }
        return parts.joined(separator: ", ")
    }

    /// A pull request that was opened for the workspace.
    static func pr(_ w: Workspace) -> (number: Int, state: String)? {
        guard let r = w.repos.first(where: { $0.prNumber > 0 }) else { return nil }
        return (r.prNumber, r.prState)
    }
}

/// The runs, read only: the newest run's last page at the end,
/// its older entries and the runs before it loading as the top comes into
/// view, “restarted” dividers between runs and a last line for the archive.
struct HistoryTranscript: View {
    @Environment(AppModel.self) private var model
    let history: HistoryModel

    /// A block's place in the history: blocks of two runs share ids.
    struct Anchor: Hashable {
        let run: String
        let block: Int
    }

    var body: some View {
        let h = history
        let shown = TranscriptBlock.folded(h.blocks, open: h.turnFolds.open, runs: h.turnFolds.runs, steps: h.turnFolds.steps)
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 14) {
                    if h.canLoadEarlier, !h.blocks.isEmpty {
                        Text("read only · earlier turns load as you scroll up", comment: "History: the top, where earlier runs load")
                            .font(.style(.meta)).foregroundStyle(Palette.faint)
                            .frame(maxWidth: .infinity, alignment: .center)
                            .task(id: h.earlierLoads) { await h.loadEarlier() }
                            .accessibilityIdentifier("history.loadEarlier")
                    }
                    if let top = h.forkAtTop {
                        RunDividerView(text: h.divider(top: top))
                    }
                    ForEach(h.earlierRuns.reversed()) { run in
                        let blocks = TranscriptBlock.folded(run.blocks, open: h.turnFolds.open, runs: h.turnFolds.runs, steps: h.turnFolds.steps, run: run.id)
                        ForEach(blocks) { b in
                            TranscriptBlockView(block: b, marks: marks(run.id, b, in: blocks))
                                .modifier(HitMark(on: hit(run.id, in: blocks) == b.id && !b.underlines))
                                .id(Anchor(run: run.id, block: b.id))
                        }
                        // Earlier runs parse their Markdown in place.
                        .environment(\.markdownMemo, nil)
                        .environment(\.startWarnings, run.session.warnings)
                        .opacity(0.85)
                        RunDividerView(text: h.divider(run))
                    }
                    if let current = h.current {
                        ForEach(shown) { b in
                            TranscriptBlockView(block: b, marks: marks(current.id, b, in: shown))
                                .modifier(HitMark(on: hit(current.id, in: shown) == b.id && !b.underlines))
                                .id(Anchor(run: current.id, block: b.id))
                        }
                        .environment(\.turnFacts, h.turnFacts)
                        .environment(\.openTurnDiff, h.turnDiffAction)
                        .environment(\.openTurnFile, h.turnFileAction)
                        .environment(\.turnChanges, h.turnChanges)
                        .environment(\.markdownMemo, h.markdown)
                        .environment(\.startWarnings, current.warnings)
                    }
                    if let w = h.workspace, w.archivedAt > 0 {
                        RunDividerView(text: Self.archivedLine(w))
                            .accessibilityIdentifier("history.archivedLine")
                    }
                }
                .environment(\.turnFolds, h.turnFolds)
                .font(.style(.body))
                .textSelection(.enabled)
                .padding(.horizontal, Space.s6)
                .padding(.vertical, Space.s4)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .defaultScrollAnchor(.top, for: .alignment)
            .defaultScrollAnchor(.bottom, for: .initialOffset)
            // A search hit (Open History): its fold opens, then to its entry.
            .onChange(of: h.revealToken) {
                guard let run = h.revealRun, let seq = h.revealSeq else { return }
                let blocks = run == h.current?.id ? h.blocks : (h.earlierRuns.first { $0.id == run }?.blocks ?? [])
                let folded = TranscriptBlock.folded(blocks, open: h.turnFolds.open, runs: h.turnFolds.runs, steps: h.turnFolds.steps, run: run == h.current?.id ? "" : run)
                h.turnFolds.reveal(seq, in: folded)
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(80))
                    let now = TranscriptBlock.folded(blocks, open: h.turnFolds.open, runs: h.turnFolds.runs, steps: h.turnFolds.steps, run: run == h.current?.id ? "" : run)
                    if let id = TranscriptBlock.id(of: seq, in: now) { proxy.scrollTo(Anchor(run: run, block: id), anchor: .center) }
                }
            }
        }
        .overlay {
            if h.loading {
                ProgressView().controlSize(.small)
            } else if let failure = h.failure {
                EmptyState(message: failure).frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if h.current == nil {
                EmptyState(message: String(localized: "No agent ever ran here", comment: "History: an archived workspace without runs"))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
    }

    /// The hit's block in a run, when the hit is there.
    private func hit(_ run: String, in blocks: [TranscriptBlock]) -> Int? {
        guard history.revealRun == run, let seq = history.revealSeq else { return nil }
        return TranscriptBlock.id(of: seq, in: blocks)
    }

    private func marks(_ run: String, _ b: TranscriptBlock, in blocks: [TranscriptBlock]) -> [String] {
        hit(run, in: blocks) == b.id ? history.revealWords : []
    }

    /// “archived 3 Dec 18:40 · worktree removed · branch kept”.
    static func archivedLine(_ w: Workspace) -> String {
        var parts = [String(localized: "archived \(ArchivedDay.withTime(w.archivedAt))", comment: "History: the last divider, when the workspace was archived")]
        if w.repos.contains(where: \.isWorktree) {
            parts.append(String(localized: "worktree removed", comment: "History: the last divider"))
            let states = Set(w.repos.filter(\.isWorktree).map(\.branchState))
            if states.contains("unknown") {
                parts.append(String(localized: "branch status unknown", comment: "History: the last divider"))
            } else if states.contains("deleted") {
                parts.append(String(localized: "branch deleted", comment: "History: the last divider"))
            } else if states.contains("kept") {
                parts.append(String(localized: "branch kept", comment: "History: the last divider"))
            }
        }
        return parts.joined(separator: " · ")
    }
}

// MARK: - The files sidebar

/// The files sidebar of an archived workspace: Changes only –
/// Agent, All and Search need the working tree. The branch, the runs with
/// their turns that changed files (a click opens the turn's diff in the
/// Diff window), the branch's commits, and at the foot the Diff window.
struct HistoryChanges: View {
    @Environment(AppModel.self) private var model
    let history: HistoryModel
    @State private var picked: String?

    var body: some View {
        let h = history
        VStack(spacing: 0) {
            SegmentBar(segments: [SegmentBar<FileLens>.Segment(value: .changed, title: String(localized: "Changes", comment: "Files lens: the patch against the base branch, with the count of files"))],
                       selection: .constant(.changed), label: Text("Lens", comment: "Files: the lens capsule for VoiceOver"), identifier: "files.lens")
                .padding(.horizontal, Layout.lensSurface)
                .padding(.vertical, Space.s2)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 1) {
                    branch
                    if let changes = h.changes {
                        ForEach(changes) { run in runSection(run) }
                        commitsSection
                    } else {
                        ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(.top, Space.s4)
                    }
                }
                .padding(.horizontal, Layout.lensSurface)
                .padding(.bottom, Space.s2)
            }
            foot
        }
        .task(id: "\(h.id) \(h.loading)") { if !h.loading { await h.loadChanges() } }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Changes of \(h.workspace?.displayTitle ?? h.id)", comment: "Changes lens for VoiceOver"))
    }

    private let inset = Layout.lensText - Layout.lensSurface

    @ViewBuilder private var branch: some View {
        let w = history.workspace
        if let b = HistoryBranch(w, commits: history.commits) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Image(systemName: "arrow.triangle.branch").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
                    Text(verbatim: b.name).font(.style(.code)).foregroundStyle(b.state == .kept ? Palette.ink : Palette.dim).lineLimit(1).truncationMode(.middle)
                    Text(verbatim: b.state.label)
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                }
                Text(verbatim: branchDetail(b))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.leading, 20)
                    .lineLimit(2)
            }
            .padding(.horizontal, inset)
            .padding(.vertical, Space.s2)
            .accessibilityElement(children: .combine)
        }
    }

    /// A kept branch shows its repos and commits. Otherwise explain why the log is unavailable.
    private func branchDetail(_ b: HistoryBranch) -> String {
        if b.state == .unknown { return ArchivedBranchState.unavailable }
        if b.state == .deleted {
            return String(localized: "The branch was deleted. The turns are still available.", comment: "History: the deleted branch's tooltip")
        }
        var parts: [String] = []
        if b.repos.count > 1 { parts.append(b.repos.joined(separator: ", ")) }
        if b.ahead > 0 { parts.append("↑\(b.ahead)") }
        parts.append(String(localized: "no working tree", comment: "History files sidebar: the worktree was removed"))
        return parts.joined(separator: " · ")
    }

    @ViewBuilder private func runSection(_ run: HistoryRun) -> some View {
        LensSectionHead(title: String(localized: "Run \(run.number) · \(harnessName(run.session.harness))", comment: "History files sidebar: a run and its agent"),
                        trailing: ArchivedDay.text(run.session.createdAt))
        ForEach(run.turns) { t in
            turnRow(t, in: run)
        }
        if !run.quiet.isEmpty {
            Text(verbatim: Self.quietLine(run.quiet))
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, inset).padding(.vertical, 2)
        }
    }

    /// “turns 4 and 5 changed no files”.
    static func quietLine(_ numbers: [Int]) -> String {
        if numbers.count == 1 {
            return String(localized: "turn \(numbers[0]) changed no files", comment: "History files sidebar: one turn without changes")
        }
        let list = numbers.map(String.init).formatted(.list(type: .and))
        return String(localized: "turns \(list) changed no files", comment: "History files sidebar: turns without changes")
    }

    private func turnRow(_ t: HistoryTurn, in run: HistoryRun) -> some View {
        let key = "\(run.id)/\(t.turn.seq)"
        let on = picked == key
        return Button {
            picked = key
            history.openTurn(t.turn.seq, in: run.session)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: "\(t.turn.number)").font(.style(.meta)).monospacedDigit().foregroundStyle(Palette.dim).frame(width: 14, alignment: .trailing)
                VStack(alignment: .leading, spacing: 1) {
                    Text(verbatim: t.turn.prompt.isEmpty ? String(localized: "turn \(t.turn.number)", comment: "Diff window: a turn without a prompt") : t.turn.prompt)
                        .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                    counts(t)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, inset)
            .padding(.vertical, 3)
            .background(on ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(Text("Opens turn \(t.turn.number)'s diff in the Diff window", comment: "History files sidebar: a turn's tooltip"))
        .accessibilityIdentifier("history.turn.\(run.number).\(t.turn.number)")
    }

    /// “2 files · +36 −3”.
    private func counts(_ t: HistoryTurn) -> some View {
        HStack(spacing: 4) {
            Text("\(t.files) files", comment: "Inspector: number of changed files").foregroundStyle(Palette.dim)
            if t.added > 0 || t.deleted > 0 { Text(verbatim: "·").foregroundStyle(Palette.dim) }
            if t.added > 0 { Text(verbatim: "+\(t.added)").foregroundStyle(Palette.add) }
            if t.deleted > 0 { Text(verbatim: "−\(t.deleted)").foregroundStyle(Palette.del) }
        }
        .font(.style(.meta)).monospacedDigit()
    }

    @ViewBuilder private var commitsSection: some View {
        let all = (history.commits ?? []).flatMap(\.commits)
        let states = history.workspace.map { PruneChoices.branches($0).map(\.state) } ?? []
        if !all.isEmpty {
            LensSectionHead(title: String(localized: "Committed on the branch", comment: "Changes lens: the branch's own commits"),
                            trailing: String(localized: "\(all.count) commits", comment: "Changes lens: how many commits the branch has"))
            ForEach(all, id: \.sha) { c in
                HStack(spacing: Space.s2) {
                    Text(verbatim: c.subject.isEmpty ? String(c.sha.prefix(7)) : c.subject)
                        .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Text(verbatim: ArchivedDay.text(c.time)).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
                }
                .padding(.leading, inset + 20).padding(.trailing, inset).padding(.vertical, 3)
                .help(Text(verbatim: String(c.sha.prefix(12)) + " " + c.subject))
                .accessibilityElement(children: .combine)
            }
        } else if states.contains(.unknown) || states.contains(.deleted) {
            LensSectionHead(title: String(localized: "Committed on the branch", comment: "Changes lens: the branch's own commits"))
            Text(verbatim: states.contains(.unknown) ? ArchivedBranchState.unavailable
                 : String(localized: "The branch was deleted. The turns are still available.", comment: "History: the deleted branch's tooltip"))
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, inset).padding(.top, 2)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    /// The one foot row of every files sidebar: the
    /// newest turn that changed files, “turn 7 · 2 files +36 −3”, and ⌘D
    /// for the newest run in the Diff window. Its top line is the window's
    /// foot line, with the sidebar's daemon row. Like the turn rows above
    /// it, a zero count is left out: “+36”, not “+36 −0”.
    private var foot: some View {
        let t = Self.newestTurn(history.changes ?? [])
        return HStack(spacing: 6) {
            if let t {
                HStack(spacing: 6) {
                    Text("turn \(t.turn.number) · \(t.files) files", comment: "Rewind row: the turn and the files it changed")
                        .foregroundStyle(Palette.dim)
                        .truncationMode(.tail)
                    if t.added > 0 {
                        Text(verbatim: "+\(t.added)").foregroundStyle(Palette.add)
                            .fixedSize().layoutPriority(1)
                    }
                    if t.deleted > 0 {
                        Text(verbatim: "−\(t.deleted)").foregroundStyle(Palette.del)
                            .fixedSize().layoutPriority(1)
                    }
                }
                .lineLimit(1)
                .monospacedDigit()
                .accessibilityElement(children: .combine)
            }
            Spacer(minLength: Space.s2)
            Button {
                if let w = history.workspace, let s = history.current { model.openHistoryDiff(w, session: s) }
            } label: {
                Text(verbatim: AppCommand.command(.diff).shortcut?.display ?? "")
                    .foregroundStyle(Palette.dim)
                    .frame(maxHeight: .infinity)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .fixedSize(horizontal: true, vertical: false)
            .disabled(history.current == nil)
            .help(Text("Open in Its Own Window", comment: "Files preview: the file's changes in the Diff window"))
            .accessibilityLabel(Text("Open in Its Own Window", comment: "Files preview: the file's changes in the Diff window"))
            .accessibilityIdentifier("history.openDiffWindow")
        }
        .font(.style(.meta))
        .padding(.horizontal, Space.s4)
        .frame(height: Layout.footH)
        .overlay(alignment: .top) { FootLine() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("foot.files")
    }

    /// The newest turn that changed files: runs and their turns come newest
    /// first, and a run whose turns changed nothing has none.
    static func newestTurn(_ runs: [HistoryRun]) -> HistoryTurn? {
        runs.lazy.compactMap(\.turns.first).first
    }
}
