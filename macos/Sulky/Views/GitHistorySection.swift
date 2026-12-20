import AppKit
import SulkyKit
import SwiftUI

// History under the Changes lens (HistorySection and CommitGraph READMEs,
// board 48g): one repo's commits as a graph, each with the agent that made
// it. `HistorySplit` puts it under the lens behind a draggable split;
// `GitHistorySection` is its head and list; `CommitGraph` draws a row's
// lanes. The rows and the graph come from SulkyKit's `GitHistory` and
// `GraphLayout`; `GitLogModel` loads them.

/// The Changes lens over History (`LensSplit`), its position and fold
/// kept per window under History's own keys.
struct HistorySplit<Top: View>: View {
    let row: BoardRow
    @ViewBuilder let top: () -> Top

    var body: some View {
        // History's rows want more room than the few changes above them
        // usually take.
        LensSplit(shareKey: "filesHistoryShare", foldedKey: "filesHistoryFolded", defaultShare: 0.62,
                  label: Text("History splitter", comment: "History: the split between the Changes lens and History, for VoiceOver"),
                  identifier: "files.history.split", top: top) { folded in
            GitHistorySection(row: row, folded: folded)
        }
    }
}

/// A lens over a section below it – History under Changes, the Timeline
/// under All: a 9 pt handle between them, each side at least
/// `split-min-h`; dragging the section below that folds it to its head.
/// Where the split stands and whether the section is folded are kept per
/// window, as the sidebar's width is, under the keys the caller names.
struct LensSplit<Top: View, Bottom: View>: View {
    /// The section's share of the height below the lens control.
    @SceneStorage private var share: Double
    @SceneStorage private var folded: Bool
    let label: Text
    let identifier: String
    @ViewBuilder let top: () -> Top
    @ViewBuilder let bottom: (Binding<Bool>) -> Bottom
    /// The section's height when a drag began.
    @State private var dragFrom: CGFloat?

    init(shareKey: String, foldedKey: String, defaultShare: Double = 0.5, label: Text, identifier: String,
         @ViewBuilder top: @escaping () -> Top, @ViewBuilder bottom: @escaping (Binding<Bool>) -> Bottom) {
        _share = SceneStorage(wrappedValue: defaultShare, shareKey)
        _folded = SceneStorage(wrappedValue: false, foldedKey)
        self.label = label
        self.identifier = identifier
        self.top = top
        self.bottom = bottom
    }

    var body: some View {
        GeometryReader { geo in
            let room = max(0, geo.size.height - Layout.splitH)
            let height = LensSplitMath.height(share: share, room: room)
            VStack(spacing: 0) {
                top()
                    .frame(maxHeight: .infinity, alignment: .top)
                handle(room: room, height: height)
                bottom($folded)
                    .frame(height: folded ? nil : height, alignment: .top)
            }
        }
    }

    /// The handle: a hairline across the column and a 24 × 3 grip.
    private func handle(room: CGFloat, height: CGFloat) -> some View {
        ZStack(alignment: .top) {
            Rectangle().fill(Palette.line).frame(height: 0.5)
            Capsule().fill(Palette.lineStrong).frame(width: 24, height: 3).padding(.top, 2.5)
        }
        .frame(maxWidth: .infinity, alignment: .top)
        .frame(height: Layout.splitH, alignment: .top)
        .contentShape(Rectangle())
        .pointerStyle(.rowResize)
        .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .global)
            .onChanged { g in
                let from = dragFrom ?? (folded ? 0 : height)
                dragFrom = from
                let h = from - g.translation.height
                // Past the minimum the section folds to its head; dragged
                // up again it opens.
                if h < Layout.splitMinH / 2 {
                    folded = true
                } else {
                    folded = false
                    if room > 0 { share = Double(min(max(h, Layout.splitMinH), room - Layout.splitMinH) / room) }
                }
            }
            .onEnded { _ in dragFrom = nil })
        .accessibilityElement()
        .accessibilityLabel(label)
        .accessibilityValue(folded ? Text("folded", comment: "History splitter for VoiceOver: History shows its head only")
                                   : Text(verbatim: (share).formatted(.percent.precision(.fractionLength(0)))))
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment:
                if folded { folded = false } else { share = min(share + 0.1, 0.9) }
            case .decrement:
                if share <= 0.2 { folded = true } else { share = max(share - 0.1, 0.1) }
            @unknown default: break
            }
        }
        .accessibilityIdentifier(identifier)
    }
}

/// Where a `LensSplit` stands.
enum LensSplitMath {
    /// The section's height for a share of the room: each side keeps
    /// `split-min-h` while the room allows both.
    static func height(share: Double, room: CGFloat) -> CGFloat {
        guard room >= 2 * Layout.splitMinH else { return room / 2 }
        return min(max(room * share, Layout.splitMinH), room - Layout.splitMinH)
    }
}

/// History's head and rows (HistorySection README).
struct GitHistorySection: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @Binding var folded: Bool
    @FocusState private var focused: Bool

    var body: some View {
        let log = model.files.gitLog
        VStack(alignment: .leading, spacing: 0) {
            sectionHead(log)
            if !folded {
                head(log)
                list(log)
            }
        }
        .padding(.horizontal, Layout.lensSurface)
        .task(id: "\(row.ref) \(folded)") {
            log.show(ref: row.ref, lease: !folded)
        }
        .onDisappear { log.hide() }
        // A commit, a push, a rebase or a fetch the git check saw.
        .onChange(of: Self.factsKey(row)) { log.refresh() }
        .onChange(of: focused) { log.focused = focused }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: groupLabel(log)))
        .accessibilityIdentifier("files.history")
    }

    /// What History depends on besides its refs: each repo's branch, ahead
    /// and behind.
    static func factsKey(_ row: BoardRow) -> String {
        row.workspace.repos.filter(\.isGit).map { "\($0.path) \($0.branch) \($0.ahead) \($0.behind) \($0.behindOrigin) \($0.landed)" }.joined(separator: "\n")
    }

    /// “History, sulky/checkout-v2, branch”.
    private func groupLabel(_ log: GitLogModel) -> String {
        [String(localized: "History", comment: "History: the section under the Changes lens"), log.log?.branch ?? "", scopeWord(log.scope)]
            .filter { !$0.isEmpty }.joined(separator: ", ")
    }

    private func scopeWord(_ s: GitLogScope) -> String {
        switch s {
        case .branch: String(localized: "Branch", comment: "Menu: diff scope")
        case .base: String(localized: "Branch + base", comment: "History: the scope with the base's commits")
        case .all: String(localized: "All", comment: "Menu: Inbox › Show")
        }
    }

    // MARK: Head

    /// “History” with the disclosure; folded, the summary before it.
    private func sectionHead(_ log: GitLogModel) -> some View {
        Button {
            folded.toggle()
        } label: {
            HStack(spacing: Space.s2) {
                Text("History", comment: "History: the section under the Changes lens").font(.style(.section))
                Spacer(minLength: Space.s2)
                if folded, let summary = foldedSummary(log) {
                    Text(verbatim: summary).font(.style(.meta)).lineLimit(1)
                }
                Image(systemName: folded ? "chevron.right" : "chevron.down").font(.system(size: 10, weight: .semibold)).frame(width: 14)
            }
            .foregroundStyle(Palette.dim)
            .padding(.horizontal, Layout.lensText - Layout.lensSurface)
            .padding(.vertical, Space.s1)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(folded ? Text("Show History", comment: "History: the disclosure while folded") : Text("Hide History", comment: "History: the disclosure while open"))
        .accessibilityLabel(folded ? Text("Show History", comment: "History: the disclosure while folded") : Text("Hide History", comment: "History: the disclosure while open"))
        .accessibilityValue(Text(verbatim: folded ? foldedSummary(log) ?? "" : ""))
        .accessibilityAddTraits(.isHeader)
        .accessibilityIdentifier("files.history.fold")
    }

    /// “3 commits · origin ↑1”, and “· moved” while the forge says the
    /// remote has more (no button on a folded line).
    private func foldedSummary(_ log: GitLogModel) -> String? {
        guard let h = log.log, h.state != "empty" else { return nil }
        let moved = log.repo.map { FetchHints.hint($0).isUp } ?? false
        let tail = moved ? " · " + String(localized: "moved", comment: "History's folded head: the forge says origin has new commits") : ""
        if !h.upstream.isEmpty, let ahead = h.aheadUpstream {
            return String(localized: "\(h.aheadBase) commits · \(GitHistory.remote(h.upstream) + " ↑\(ahead)")",
                          comment: "History's folded head: the branch's commits and how far it is ahead of its upstream") + tail
        }
        return String(localized: "\(h.aheadBase) commits", comment: "Push sheet: a repo's commits") + tail
    }

    @ViewBuilder private func head(_ log: GitLogModel) -> some View {
        let repos = log.repos
        if repos.count > 1, let current = log.repo {
            // Board 48g: the closed pop-up a folder and the repo, its menu
            // each repo with its branch.
            SegmentPopUp(segments: repos.map { SegmentBar<String>.Segment(value: $0.path, title: repoShortName($0.repoId, path: $0.path), detail: $0.branch) },
                         selection: Binding(get: { current.path }, set: { p in if let r = repos.first(where: { $0.path == p }) { log.choose(repo: r) } }),
                         identifier: "files.history.repo", symbol: "folder")
                .controlSize(.small)
                .frame(height: 20)
                .padding(.bottom, Space.s1)
                .accessibilityLabel(Text("Repository", comment: "History: the repo pop-up for VoiceOver"))
        }
        if log.unavailable {
            note(String(localized: "History needs a newer daemon.", comment: "History: the daemon has no workspace.history"))
        } else if let h = log.log {
            branchLine(h)
            if let sub = subLine(h) {
                // Two lines: in one, the sidebar's default width cut the
                // name of the session that landed (in German almost all
                // of it).
                Text(verbatim: sub)
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .lineLimit(2).truncationMode(.tail)
                    .fixedSize(horizontal: false, vertical: true)
                    .help(Text(verbatim: sub))
                    .padding(.leading, Layout.lensText - Layout.lensSurface + 20)
                    .padding(.trailing, Layout.lensText - Layout.lensSurface)
            }
            if let r = log.repo, FetchHints.hint(r).isUp { hintRow(r) }
            if h.state != "empty" {
                scopeControl(log)
            }
            if let e = log.error {
                // The last list stays, under when it was read.
                note(log.checkedAt.map { String(localized: "checked \(age(since: Int($0.timeIntervalSince1970 * 1000))) ago", comment: "History: a reload failed; the list is from then") } ?? e)
                    .help(Text(verbatim: e))
            }
        } else if let e = log.error {
            note(e)
        } else if log.loading {
            ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(.vertical, Space.s2)
        }
    }

    private func note(_ text: String) -> some View {
        Text(verbatim: text)
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, Layout.lensText - Layout.lensSurface)
            .padding(.bottom, Space.s2)
    }

    /// The branch in SF Mono with its upstream at the trailing end:
    /// “origin ↑1 ↓0”, “no upstream”; detached, “detached at 1a2b3c4”.
    private func branchLine(_ h: RepoHistory) -> some View {
        let detached = h.state == "detached"
        let name = detached ? String(localized: "detached at \(GitHistory.short(h.commits.first?.sha ?? ""))", comment: "History: a detached HEAD")
            : (h.branch.isEmpty ? "–" : h.branch)
        return HStack(spacing: 6) {
            Image(systemName: "arrow.triangle.branch").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            Text(verbatim: name)
                .font(.style(.code)).foregroundStyle(Palette.ink)
                .lineLimit(1).truncationMode(.middle)
                .textSelection(.enabled)
            Spacer(minLength: 6)
            Text(verbatim: upstreamWords(h)).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().lineLimit(1).fixedSize()
        }
        .padding(.horizontal, Layout.lensText - Layout.lensSurface)
        .frame(minHeight: 24)
        .accessibilityElement(children: .combine)
    }

    /// The hint row under the sub line, only while the forge says so:
    /// “origin/main moved · 3 new commits” and/or “origin/<branch> has 2 new
    /// commits” in `dim` (the forge's counts; without one the words stand
    /// alone, and a fetch makes the head's numbers exact), and one Fetch
    /// button for both.
    private func hintRow(_ r: WorkspaceRepo) -> some View {
        let hint = FetchHints.hint(r)
        let project = row.project.id
        let busy = model.fetching.contains(project)
        var spoken: [String] = []
        if let base = hint.movedBase { spoken.append(FetchWords.movedSpoken(base, hint.movedBaseNew)) }
        if let branch = hint.movedBranch { spoken.append(FetchWords.branchHasSpoken(branch, hint.movedBranchNew)) }
        return HStack(alignment: .center, spacing: Space.s2) {
            VStack(alignment: .leading, spacing: 1) {
                if let base = hint.movedBase { Text(verbatim: FetchWords.moved(base, hint.movedBaseNew)) }
                if let branch = hint.movedBranch { Text(verbatim: FetchWords.branchHas(branch, hint.movedBranchNew)) }
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: Space.s2)
            Button { Task { await model.fetch([project], repos: [r.repoId]) } } label: {
                if busy { Text("Fetching…", comment: "Button: a fetch is under way") } else { Text("Fetch", comment: "Button: fetch the project's remote-tracking refs") }
            }
            .controlSize(.small)
            .disabled(busy || !model.isOnline)
            .accessibilityLabel(busy ? Text("Fetching", comment: "History: the hint row's Fetch button while it runs, for VoiceOver")
                                     : Text("Fetch", comment: "Button: fetch the project's remote-tracking refs"))
            .accessibilityIdentifier("files.history.fetch")
        }
        .padding(.leading, Layout.lensText - Layout.lensSurface + 20)
        .padding(.trailing, Layout.lensText - Layout.lensSurface)
        .padding(.top, Space.s1)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: spoken.joined(separator: ", ")))
        .accessibilityIdentifier("files.history.hint")
    }

    private func upstreamWords(_ h: RepoHistory) -> String {
        guard !h.upstream.isEmpty, let a = h.aheadUpstream, let b = h.behindUpstream else {
            return String(localized: "no upstream", comment: "History: the branch tracks no remote branch")
        }
        return GitHistory.remote(h.upstream) + " ↑\(a) ↓\(b)"
    }

    /// “↑3 ↓1 vs main · landed by Coupon endpoint”; “HEAD is not on a branch”.
    private func subLine(_ h: RepoHistory) -> String? {
        if h.state == "detached" { return String(localized: "HEAD is not on a branch", comment: "History: the sub line of a detached HEAD") }
        guard h.state != "empty", !h.base.isEmpty else { return nil }
        let names = h.landedBy.compactMap { a in [a.workspaceTitle, a.sessionTitle, a.workspaceRef].first { !$0.isEmpty } }
        if !names.isEmpty {
            return String(localized: "↑\(h.aheadBase) ↓\(h.behindBase) vs \(h.base) · landed by \(names.formatted(.list(type: .and)))",
                          comment: "History: the branch against its base, and which workspaces landed what the base gained")
        }
        return String(localized: "↑\(h.aheadBase) ↓\(h.behindBase) vs \(h.base)", comment: "History: the branch against its base")
    }

    /// Branch · Branch + base · All: the files lens's segmented control.
    private func scopeControl(_ log: GitLogModel) -> some View {
        @Bindable var log = log
        typealias S = SegmentBar<GitLogScope>.Segment
        return SegmentBar(segments: GitLogScope.allCases.map { S(value: $0, title: scopeWord($0)) }, selection: $log.scope,
                          label: Text("History scope", comment: "History: the scope control for VoiceOver"), identifier: "files.history.scope")
            .padding(.vertical, Space.s2)
    }

    // MARK: Rows

    @ViewBuilder private func list(_ log: GitLogModel) -> some View {
        let files = model.files
        let diffs = model.diff(for: row.ref)
        let rows = log.rows(diffs: diffs)
        let lanes = log.state.lanes
        if log.log?.state == "empty" {
            Text("no commits yet", comment: "History: an empty repo")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, Layout.lensText - Layout.lensSurface)
                .padding(.bottom, Space.s2)
            Spacer(minLength: 0)
        } else if let repo = log.repo {
            let items = rows.filter(\.selectable).map { LensItem.history($0, repo: repo) }
            ScrollViewReader { proxy in
                ScrollView {
                    // No spacing: the lanes run on from row to row.
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(rows) { r in
                            GitHistoryRowView(model: model, row: r, repo: repo, lanes: lanes, workspace: row)
                        }
                    }
                    .padding(.bottom, Space.s2)
                }
                .focusable()
                .focusEffectDisabled()
                .focused($focused)
                .onKeyPress(phases: .down) { press in key(press, rows: rows, items: items, repo: repo, proxy: proxy) }
                .onCopyCommand { copy(rows: rows, repo: repo) }
                .environment(\.lensActivate, LensActivate { item, keep in
                    focused = true
                    files.lensSelected = item.id
                    if let r = rows.first(where: { $0.id == item.id }) { activate(r, repo: repo, keep: keep) }
                })
                .environment(\.lensFocused, focused)
                .onChange(of: rows.map(\.id)) { old, _ in reveal(old: old, rows: rows, proxy: proxy) }
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text("History", comment: "History: the section under the Changes lens"))
        }
    }

    /// A commit that opened shows its files: the list scrolls the last
    /// one into view, then the commit, so a long list keeps its commit
    /// at the top. Only files of a commit that was already listed count:
    /// a new page or another scope leaves the list where it is.
    private func reveal(old: [String], rows: [GitHistoryRow], proxy: ScrollViewProxy) {
        let had = Set(old)
        let opened = rows.filter { r in
            guard !had.contains(r.id), case .file(let sha, _) = r.kind else { return false }
            return had.contains(GitHistoryRow.commitID(sha))
        }
        guard let last = opened.last, let sha = last.sha else { return }
        proxy.scrollTo(last.id)
        proxy.scrollTo(GitHistoryRow.commitID(sha))
    }

    /// A click, or ↩: a commit opens or closes in place, a file opens its
    /// commit's patch, the working tree selects Not committed, the last
    /// row loads more.
    private func activate(_ r: GitHistoryRow, repo: WorkspaceRepo, keep: Bool) {
        let log = model.files.gitLog
        switch r.kind {
        case .commit(let c), .mergeBase(let c?, _):
            log.toggle(c.sha)
        case .file(let sha, let f):
            model.files.openCommitFile(repo, sha: sha, path: f.path, keep: keep)
        case .workingTree:
            let diff = model.diff(for: row.ref).first { $0.path == repo.path || $0.repo == repo.repoId }
            if let first = diff?.numstat.first(where: \.uncommitted) {
                model.files.lensSelected = LensItem.file(repo, first.path, patch: true, section: "u").id
            }
        case .more:
            log.loadMore()
        case .mergeBase(nil, _), .filesNote, .shallow:
            break
        }
    }

    private func key(_ press: KeyPress, rows: [GitHistoryRow], items: [LensItem], repo: WorkspaceRepo, proxy: ScrollViewProxy) -> KeyPress.Result {
        let files = model.files
        let log = files.gitLog
        let mods = press.modifiers.intersection([.command, .option, .control, .shift])
        let selected = rows.first { $0.id == files.lensSelected }
        switch press.key {
        case .upArrow where mods.isEmpty, .downArrow where mods.isEmpty:
            guard let next = GitHistory.step(rows, from: selected?.id, by: press.key == .upArrow ? -1 : 1) else { return .ignored }
            files.lensSelected = next
            proxy.scrollTo(next)
            return .handled
        case .rightArrow where mods.isEmpty:
            guard let c = selected?.commit else { return .ignored }
            log.setExpanded(c.sha, true)
            return .handled
        case .leftArrow where mods.isEmpty:
            guard let selected else { return .ignored }
            if let c = selected.commit {
                log.setExpanded(c.sha, false)
            } else if let sha = selected.sha {
                // From a file to its commit.
                files.lensSelected = GitHistoryRow.commitID(sha)
                proxy.scrollTo(GitHistoryRow.commitID(sha))
            }
            return .handled
        case .return where mods.isEmpty:
            guard let selected else { return .ignored }
            activate(selected, repo: repo, keep: false)
            return .handled
        case .return where mods == .option:
            guard let r = items.first(where: { $0.id == files.lensSelected })?.reference else { return .ignored }
            files.addReference(r)
            return .handled
        case .escape where mods.isEmpty && model.fileTabInFront:
            files.showChat()
            return .handled
        default:
            return SingleKeys.handle(press.characters, modifiers: press.modifiers, model: model, scopes: [.files],
                                     firstResponder: NSApp.keyWindow?.firstResponder)
        }
    }

    /// ⌘C: a commit's hash; a file of an opened commit, its path.
    private func copy(rows: [GitHistoryRow], repo: WorkspaceRepo) -> [NSItemProvider] {
        guard let r = rows.first(where: { $0.id == model.files.lensSelected }) else { return [] }
        if case .file(_, let f) = r.kind {
            return [NSItemProvider(object: (repo.path as NSString).appendingPathComponent(f.path) as NSString)]
        }
        guard let c = r.commit else { return [] }
        return [NSItemProvider(object: c.sha as NSString)]
    }
}

/// One row of History: its graph in the leading slot, then the row's words.
struct GitHistoryRowView: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    let row: GitHistoryRow
    let repo: WorkspaceRepo
    let lanes: Int
    let workspace: BoardRow

    var body: some View {
        let height = row.tall ? Layout.rowCommit : 24
        let graph = CommitGraph(cell: row.graph, lanes: lanes, height: height, nodeY: row.tall ? 13 : 12)
        // The text starts 10 after the last lane: on the name line (36)
        // with one lane.
        let lead = Layout.lensText - Layout.lensSurface + CGFloat(lanes) * Layout.graphLaneW + 10
        let item = LensItem.history(row, repo: repo)
        Group {
            if row.selectable {
                LensRow(model: model, item: item, voice: voice, leading: lead, height: height, underlay: AnyView(graph), menu: menu) { content }
                    .accessibilityActions { actions }
                    .accessibilityHint(Text(verbatim: hint))
                    .commitCard(card, hover: model.files.commitHover)
            } else {
                HStack(spacing: 6) { content }
                    .padding(.leading, lead)
                    .padding(.trailing, Layout.lensText - Layout.lensSurface)
                    .frame(height: height)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(alignment: .leading) { graph.padding(.leading, Layout.lensText - Layout.lensSurface) }
                    .accessibilityElement(children: .combine)
            }
        }
        .accessibilityIdentifier(identifier)
    }

    private var identifier: String {
        switch row.kind {
        case .commit(let c): "history.commit." + GitHistory.short(c.sha)
        case .mergeBase(_, let sha): "history.mergeBase." + GitHistory.short(sha)
        case .file(_, let f): "history.file." + f.path
        case .workingTree: "history.workingTree"
        case .more: "history.more"
        case .shallow: "history.shallow"
        case .filesNote: "history.note"
        }
    }

    private var log: GitLogModel { model.files.gitLog }
    private var selected: Bool { model.files.lensSelected == row.id }

    /// The commit card of a commit's row; nil for every other row.
    private var card: CommitCardContent? {
        switch row.kind {
        case .commit(let c), .mergeBase(let c?, _): CommitCardContent(c)
        default: nil
        }
    }

    /// VoiceOver reads a commit's body after its row (the card is the
    /// pointer's).
    private var hint: String {
        guard let c = row.commit else { return "" }
        return CommitCard.paragraphs(c.body).joined(separator: " ")
    }

    @ViewBuilder private var content: some View {
        switch row.kind {
        case .workingTree(let wt):
            Text("Working tree · \(wt.files) files", comment: "History: the first row while files are not committed")
                .font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
            LineCounts(stat: FileStat(added: wt.added, deleted: wt.deleted))
        case .commit(let c):
            commitLines(c)
        case .mergeBase(_, let sha):
            Text("merge-base \(Text(verbatim: log.log?.base ?? "").fontWeight(.medium)) · \(GitHistory.short(sha))",
                 comment: "History: the separator where the branch left its base (base branch, short hash)")
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
        case .file(_, let f):
            Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            LensFileName(path: f.path, deleted: f.status.hasPrefix("D"))
            Spacer(minLength: 6)
            LineCounts(stat: f)
            Text(verbatim: String(f.status.prefix(1))).font(.style(.meta)).foregroundStyle(Palette.dim).frame(minWidth: 10, alignment: .trailing)
        case .filesNote(_, let state):
            if case .failed(let e) = state {
                Text(verbatim: e).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
            } else {
                ProgressView().controlSize(.mini)
            }
            Spacer(minLength: 0)
        case .more:
            Text("Load \(GitHistory.page) more", comment: "History: the row that loads the next page")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .underline(color: Palette.lineStrong)
            Spacer(minLength: 0)
        case .shallow(let sha):
            Text("shallow clone · history ends at \(GitHistory.short(sha))", comment: "History: the end of a shallow clone's history")
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            Spacer(minLength: 0)
        }
    }

    /// Subject and age; then the badge (or the author) and the ref chips.
    private func commitLines(_ c: HistoryCommit) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.s2) {
                Text(verbatim: c.subject.isEmpty ? GitHistory.short(c.sha) : c.subject)
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                    .lineLimit(1).truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(verbatim: age(since: c.time)).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().fixedSize()
            }
            .frame(height: 18)
            HStack(spacing: Space.s1) {
                if let a = c.attribution, let badge = GitHistory.badge(a) {
                    AttributionBadge(text: badge, attribution: a, selected: selected) { log.jump(a) }
                } else {
                    Text(verbatim: c.author).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
                        .layoutPriority(-1)
                }
                ForEach(Array(chips(c).enumerated()), id: \.offset) { _, chip in
                    RefChipView(name: chip.name, head: chip.head, selected: selected)
                }
            }
            .frame(height: 14)
        }
        .padding(.vertical, Space.s1)
    }

    /// The ref chips in order, and the pull request on HEAD's commit.
    private func chips(_ c: HistoryCommit) -> [(name: String, head: Bool)] {
        var out = GitHistory.chips(c.refs).map { r in
            (name: r.kind == "head" ? "HEAD" : GitHistory.chipName(r), head: r.kind == "head")
        }
        if let pr = log.log?.pr, pr > 0, c.refs.contains(where: { $0.kind == "head" }) {
            let r = workspace.workspace.repos.first { $0.path == repo.path } ?? repo
            out.append((name: (ForgeKind.of(r) ?? .github).ref(pr), head: false))
        }
        return out
    }

    // MARK: Menu and VoiceOver

    private var menu: AnyView? {
        switch row.kind {
        case .commit(let c), .mergeBase(let c?, _):
            return AnyView(CommitMenu(model: model, commit: c))
        case .file(let sha, let f):
            return AnyView(Group {
                Button { model.files.openCommitFile(repo, sha: sha, path: f.path, keep: true) } label: {
                    Text("Open in a Tab", comment: "Files sidebar: keep a file's tab open")
                }
                Button { model.files.addReference(FileReference(repo: FileBrowsing.refName(repo), path: f.path)) } label: {
                    Text("Add to Prompt", comment: "File tree menu")
                }
                Button { log.copyPath(f.path) } label: { Text("Copy Path", comment: "Menu") }
            })
        default:
            return nil
        }
    }

    @ViewBuilder private var actions: some View {
        if let c = row.commit {
            Button { log.toggle(c.sha) } label: { Text("Open", comment: "History: open or close a commit, for VoiceOver") }
            Button { log.copyHash(c) } label: { Text("Copy Hash", comment: "History: a commit's menu") }
            Button { log.compare(c, against: "base") } label: { Text("Compare with Base", comment: "History: a commit's menu") }
            if let a = c.attribution, GitHistory.canJump(a) {
                Button { log.jump(a) } label: { Text("Jump to Turn", comment: "Menu") }
            }
        }
    }

    /// “Round tax once per order, 12 minutes ago, by Round tax per order,
    /// Claude, head, pull request 57, 3 files”.
    private var voice: String {
        switch row.kind {
        case .workingTree(let wt):
            return String(localized: "Working tree, \(wt.files) files changed", comment: "History: the working tree's row for VoiceOver")
        case .commit(let c), .mergeBase(let c?, _):
            var parts = [c.subject.isEmpty ? GitHistory.short(c.sha) : c.subject]
            if case .mergeBase = row.kind {
                parts.insert(String(localized: "merge-base \(log.log?.base ?? "")", comment: "History: the merge-base row for VoiceOver"), at: 0)
            }
            let ago = spokenAge(since: c.time)
            if !ago.isEmpty { parts.append(String(localized: "\(ago) ago", comment: "History for VoiceOver: how long ago a commit was made")) }
            parts.append(String(localized: "by \(GitHistory.badge(c.attribution) ?? c.author)", comment: "History for VoiceOver: who made a commit"))
            if c.refs.contains(where: { $0.kind == "head" }) {
                parts.append(String(localized: "head", comment: "History for VoiceOver: the commit the branch points at"))
                if let pr = log.log?.pr, pr > 0 { parts.append(String(localized: "pull request \(pr)", comment: "History for VoiceOver: the branch's pull request")) }
            }
            if c.incoming, let base = log.log?.base, !base.isEmpty {
                parts.append(String(localized: "on \(base), not in this branch", comment: "History for VoiceOver: an incoming commit"))
            }
            if case .loaded(let list)? = log.state.files[c.sha], log.state.isExpanded(c.sha) {
                parts.append(String(localized: "\(list.count) files", comment: "Inspector: number of changed files"))
            }
            return parts.joined(separator: ", ")
        case .file(_, let f):
            return ChangesLens.voice(f, seen: nil, editing: false)
        case .more:
            return String(localized: "Load \(GitHistory.page) more", comment: "History: the row that loads the next page")
        case .mergeBase(nil, let sha):
            return String(localized: "merge-base \(log.log?.base ?? "")", comment: "History: the merge-base row for VoiceOver") + ", " + GitHistory.short(sha)
        case .shallow(let sha):
            return String(localized: "shallow clone · history ends at \(GitHistory.short(sha))", comment: "History: the end of a shallow clone's history")
        case .filesNote:
            return ""
        }
    }
}

/// A commit's menu (phase 1: nothing in it rewrites history).
struct CommitMenu: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    let commit: HistoryCommit

    var body: some View {
        let log = model.files.gitLog
        Button { log.compare(commit, against: "base") } label: { Text("Compare with Base", comment: "History: a commit's menu") }
            .disabled((log.log?.base ?? "").isEmpty)
        Button { log.compare(commit, against: "upstream") } label: { Text("Compare with Upstream", comment: "History: a commit's menu") }
            .disabled(!log.hasUpstream)
        Divider()
        Button { log.copyHash(commit) } label: { Text("Copy Hash", comment: "History: a commit's menu") }
            .keyboardShortcut("c")
        Button { log.openOnRemote(commit) } label: { Self.openOn(log.forge) }
            .disabled(log.remoteURL(commit) == nil)
        Divider()
        Button { if let a = commit.attribution { log.jump(a) } } label: {
            if commit.attribution != nil, !GitHistory.canJump(commit.attribution), !(commit.attribution?.unknown ?? true) {
                Text("Jump to Turn – still running", comment: "History: a commit's menu while its turn has not ended")
            } else {
                Text("Jump to Turn", comment: "Menu")
            }
        }
        .keyboardShortcut("t")
        .disabled(!GitHistory.canJump(commit.attribution))
    }

    /// “Open on GitHub”, the forge's name; “Open on Remote” for a host
    /// sulky knows no forge for.
    static func openOn(_ forge: String?) -> Text {
        switch forge {
        case "github": Text("Open on GitHub", comment: "History: a commit's menu")
        case "gitlab": Text("Open on GitLab", comment: "History: a commit's menu")
        case "forgejo": Text("Open on Forgejo", comment: "History: a commit's menu")
        default: Text("Open on Remote", comment: "History: a commit's menu, for a host sulky knows no forge for")
        }
    }
}

/// The session badge on a commit's or an edit's second line
/// (`ProvenanceChip`'s third place): “Round tax per order · Claude”,
/// workspace · agent, in `fill-1` (`raised` on a selected row); a click
/// jumps to the turn.
struct AttributionBadge: View {
    let text: String
    let attribution: Attribution
    let selected: Bool
    let jump: () -> Void

    var body: some View {
        Button(action: jump) {
            Text(verbatim: text)
                .font(.style(.meta)).foregroundStyle(Palette.ink)
                .lineLimit(1).truncationMode(.tail)
                .padding(.horizontal, 6)
                .frame(height: 14)
                .background(selected ? Palette.raised : Palette.fill1, in: Capsule())
        }
        .buttonStyle(.plain)
        .help(GitHistory.canJump(attribution) ? Text("Jump to Turn", comment: "Menu")
                                              : Text("Jump to Turn – the turn is still running", comment: "History: the badge's tooltip while the commit's turn has not ended"))
        .layoutPriority(-1)
    }
}

/// A ref chip on a commit's second line: HEAD is the one inked chip
/// (`fill-2`, 500, a `line-strong` edge), the others `fill-1` in `dim`,
/// cut in the middle at 96 pt.
struct RefChipView: View {
    let name: String
    let head: Bool
    var selected = false

    var body: some View {
        Text(verbatim: name)
            .font(head ? .style(.section) : .style(.meta))
            .foregroundStyle(head ? Palette.ink : Palette.dim)
            .lineLimit(1).truncationMode(.middle)
            .padding(.horizontal, 6)
            .frame(height: 14)
            .background(head ? Palette.fill2 : (selected ? Palette.raised : Palette.fill1), in: Capsule())
            .overlay { if head { Capsule().strokeBorder(Palette.lineStrong, lineWidth: 0.5) } }
            .frame(maxWidth: 96, alignment: .leading)
            .fixedSize(horizontal: name.count < 12, vertical: false)
    }
}

/// The lanes at a History row's leading edge (CommitGraph README): one
/// Canvas per row, `graph-lane-w` per lane; HEAD's lane in `ink`, the
/// base's in `dim`, the others in `faint`; a 7 pt node (`dot`), hollow
/// for an incoming commit and the working tree, a hollow square for an
/// agent's edit in the Timeline; 1.5 pt lines.
struct CommitGraph: View {
    let cell: GraphCell
    let lanes: Int
    let height: CGFloat
    let nodeY: CGFloat

    static let line: CGFloat = 1.5

    var body: some View {
        Canvas { ctx, _ in
            let m = GraphLayout.Metrics(laneWidth: Double(Layout.graphLaneW), nodeY: Double(nodeY), height: Double(height), dot: Double(Layout.dot))
            for s in GraphLayout.strokes(cell, m) {
                var p = Path()
                p.move(to: CGPoint(x: s.from.x, y: s.from.y))
                if let (c1, c2) = s.controls {
                    p.addCurve(to: CGPoint(x: s.to.x, y: s.to.y), control1: CGPoint(x: c1.x, y: c1.y), control2: CGPoint(x: c2.x, y: c2.y))
                } else {
                    p.addLine(to: CGPoint(x: s.to.x, y: s.to.y))
                }
                ctx.stroke(p, with: .color(Self.color(s.role)), style: StrokeStyle(lineWidth: Self.line, dash: s.dashed ? [2, 2] : []))
            }
            for b in cell.bars {
                let x = m.x(b)
                var p = Path()
                p.move(to: CGPoint(x: x - Layout.graphLaneW * 0.3, y: Double(nodeY)))
                p.addLine(to: CGPoint(x: x + Layout.graphLaneW * 0.3, y: Double(nodeY)))
                ctx.stroke(p, with: .color(Palette.dim), lineWidth: Self.line)
            }
            if let n = cell.node {
                let c = CGPoint(x: m.x(n.column), y: Double(nodeY))
                if n.square {
                    // An agent's edit in a file's Timeline: the square that
                    // ends a turn, as wide as the ring.
                    let r = (Layout.dot - Self.line) / 2
                    let rect = CGRect(x: c.x - r, y: c.y - r, width: 2 * r, height: 2 * r)
                    ctx.stroke(Path(roundedRect: rect, cornerRadius: 1), with: .color(Self.color(n.role)), lineWidth: Self.line)
                } else if n.hollow {
                    let r = (Layout.dot - Self.line) / 2
                    ctx.stroke(Path(ellipseIn: CGRect(x: c.x - r, y: c.y - r, width: 2 * r, height: 2 * r)), with: .color(Self.color(n.role)), lineWidth: Self.line)
                } else {
                    let r = Layout.dot / 2
                    ctx.fill(Path(ellipseIn: CGRect(x: c.x - r, y: c.y - r, width: 2 * r, height: 2 * r)), with: .color(Self.color(n.role)))
                }
            }
        }
        .frame(width: CGFloat(lanes) * Layout.graphLaneW, height: height)
        .accessibilityHidden(true)
    }

    static func color(_ r: GraphRole) -> Color {
        switch r {
        case .head: Palette.ink
        case .base: Palette.dim
        case .other: Palette.faint
        }
    }
}
