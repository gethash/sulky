import SulkyKit
import SwiftUI

/// What a project's Git shows besides the status: the workspaces with
/// `landed` (`workspace.list`), the forge, folders without a workspace and
/// how often the daemon checks git.
extension WorkspaceRepo {
    /// The branch is safe to delete (`landed`, which only looks at
    /// commits) and the worktree has no change against its base. With the
    /// tip in base, any change counted there is uncommitted work (a
    /// workspace with +321 uncommitted lines read as landed).
    var nothingLeft: Bool { landed && added == 0 && deleted == 0 && changed == 0 }

    /// Work of its own landed: the branch had commits (`own_commits`) or
    /// its pull request was merged. A fresh worktree's branch is its base,
    /// so it is `landed` without having done anything.
    var landedWork: Bool { ownCommits || prState == "merged" }

    /// The work landed and nothing is left. States, “can be pruned” and the
    /// sidebar's “landed” use this; the archive sheet keeps `landed`, which
    /// answers whether deleting the branch loses a commit.
    var workLanded: Bool { nothingLeft && landedWork }

    /// A worktree workspace whose work landed: every git repo has nothing
    /// left and at least one landed work of its own (the narrowed Board's
    /// “landed – clean up?”, the sidebar's “landed”). An untouched repo
    /// beside one that landed does not hold it back.
    static func workspaceLanded(kind: String, _ repos: [WorkspaceRepo]) -> Bool {
        let git = repos.filter(\.isGit)
        return kind == "worktree" && !git.isEmpty && git.allSatisfy(\.nothingLeft) && git.contains(where: \.landedWork)
    }
}

struct ProjectGitData {
    var workspaces: [Workspace] = []
    var forge: ForgeStatusResult?
    var orphans: [String] = []
    /// `[daemon] conflict_check`, e.g. “30s”.
    var interval = ""

    /// The forge, the check interval and the project's orphan folders (a
    /// prune dry run lists folders without a workspace; it changes nothing).
    static func load(client: SulkyClient, project: String) async -> ProjectGitData {
        async let forge = try? client.call(SulkyMethods.forgeStatus, ForgeStatusParams(project: project))
        async let config = try? client.call(SulkyMethods.configDaemon)
        async let prune = try? client.call(SulkyMethods.workspacePrune, WorkspacePruneParams())
        var data = ProjectGitData()
        data.forge = await forge
        data.interval = await config?.conflictCheck ?? ""
        data.orphans = (await prune?.orphans ?? []).filter { ProjectGit.orphanProject($0) == project }
        return data
    }

    /// The workspaces with `landed` (`workspace.list`).
    static func workspaces(client: SulkyClient, project: String) async -> [Workspace]? {
        try? await client.call(SulkyMethods.workspaceList, WorkspaceListParams(project: project, landed: true))
    }
}

/// A file two workspaces both change (Project › Git › Overlapping changes).
struct OverlapPair: Identifiable {
    var id: String { "\(a)|\(b)|\(repo)|\(file)" }
    let a: String
    let b: String
    let repo: String
    let file: String
    let sameLines: Bool
    let ranges: [LineRange]

    /// “18–21”, “18–21 and 40”.
    var linesText: String? {
        guard !ranges.isEmpty else { return nil }
        return ranges.map { $0.from == $0.to ? "\($0.from)" : "\($0.from)–\($0.to)" }.formatted(.list(type: .and))
    }

    /// The prefilled prompt of Tell …, naming this workspace's change.
    var tellText: String {
        let a = shortName(self.a), file = "\(repoShortName(repo))/\(self.file)"
        return linesText.map {
            String(localized: "\(a) also changes \(file), lines \($0). Keep your change compatible with it, or say what has to be coordinated.",
                   comment: "Project › Git: the prefilled prompt of Tell …, with the lines")
        } ?? String(localized: "\(a) also changes \(file). Keep your change compatible with it, or say what has to be coordinated.",
                    comment: "Project › Git: the prefilled prompt of Tell …")
    }

    /// The pairs of a project's conflicts, in the rows' order (most
    /// urgent first), the same lines first: they are what git will not
    /// merge.
    static func pairs(rows: [BoardRow], project: String, conflicts: [String: [Conflict]]) -> [OverlapPair] {
        var out: [OverlapPair] = []
        var seen = Set<String>()
        let mine = Set(rows.filter { $0.project.id == project }.map(\.ref))
        let order = rows.map(\.ref).filter { conflicts[$0] != nil }
        for a in order where mine.contains(a) {
            for c in conflicts[a] ?? [] {
                for f in c.files {
                    let key = [a, c.with].sorted().joined(separator: "|") + "|\(c.repo)|\(f)"
                    guard seen.insert(key).inserted else { continue }
                    out.append(OverlapPair(a: a, b: c.with, repo: c.repo, file: f, sameLines: c.sameLines.contains(f), ranges: c.ranges[f] ?? []))
                }
            }
        }
        return out.enumerated().sorted { ($0.element.sameLines ? 0 : 1, $0.offset) < ($1.element.sameLines ? 0 : 1, $1.offset) }.map(\.element)
    }
}

/// Git (⌘3): narrowed to a project, its table (ProjectGit); across
/// every project, a section per project (GitAcross).
struct GitView: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if let project = model.narrowedProject {
            ProjectGit(project: project)
        } else {
            GitAcross()
        }
    }
}

/// Git narrowed to a project: every worktree repo of the project's
/// workspaces in a table with branch vs base, ahead, behind origin,
/// changes, the pull request and a state in words; overlaps first. Under it
/// the overlaps between workspaces: who touches the same files, and whether
/// the same lines. ↑↓ select a row, ↩ or a double click opens its Diff
/// window.
struct ProjectGit: View {
    @Environment(AppModel.self) private var model
    let project: ProjectSummary
    @State private var data = ProjectGitData()
    @State private var loaded = false
    @State private var selected: Line.ID?

    var body: some View {
        GeometryReader { geo in
            VStack(alignment: .leading, spacing: 0) {
                table(width: geo.size.width - GitSectionHead.inset)
                    .frame(minHeight: 140)
                footer
                    .padding(.horizontal, Space.s5)
                    .padding(.vertical, Space.s3)
                if !pairs.isEmpty {
                    Divider()
                    OverlapsPane(maxHeight: geo.size.height * 0.5) { overlaps }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        // Inside the safe area: the toolbar's glass shows.
        .background(Palette.window, ignoresSafeAreaEdges: [])
        .task(id: project.id) { await loadOnce() }
        // Live facts follow the daemon's git check.
        .task(id: "\(project.id)#\(model.status?.gitCheckedAt ?? 0)") { await loadWorkspaces() }
        .onKeyPress(.escape) { model.widen(); return .handled }
    }

    // MARK: Data

    private func loadOnce() async {
        if let staged = model.stagedGit { data = staged; loaded = true; return }
        let workspaces = data.workspaces
        data = await ProjectGitData.load(client: model.client, project: project.id)
        data.workspaces = workspaces
    }

    private func loadWorkspaces() async {
        guard model.stagedGit == nil else { return }
        if let w = await ProjectGitData.workspaces(client: model.client, project: project.id) { data.workspaces = w }
        loaded = true
    }

    /// The project of a folder under `worktrees/<project>/<workspace>/…`.
    static func orphanProject(_ path: String) -> String? {
        let parts = path.split(separator: "/").map(String.init)
        guard let i = parts.lastIndex(of: "worktrees"), parts.count > i + 1 else { return nil }
        return parts[i + 1]
    }

    // MARK: Rows

    struct Line: Identifiable {
        var id: String { "\(ref)#\(repo.repoId)#\(orphan)" }
        let ref: String
        let workspace: String
        let repo: WorkspaceRepo
        var orphan = ""
        var overlaps: [String] = []
        var rank = 0

        var isOrphan: Bool { !orphan.isEmpty }
    }

    private var conflicts: [String: [Conflict]] { model.status?.conflicts ?? [:] }

    private var lines: [Line] { Self.lines(workspaces: data.workspaces, orphans: data.orphans, conflicts: conflicts) }

    /// Worktree repos of the project's workspaces, overlaps and behind
    /// first (like the inbox), what landed and orphans last. This is the table's order; its columns do not sort,
    /// since sorting by a column would tear a workspace's repos apart.
    static func lines(workspaces: [Workspace], orphans: [String], conflicts: [String: [Conflict]]) -> [Line] {
        // A workspace's repos stay together; it ranks by its most urgent repo.
        var groups: [[Line]] = []
        for w in workspaces where w.kind != "main" && w.archivedAt == 0 {
            let ref = "\(w.projectId)/\(w.name)"
            var group: [Line] = []
            for r in w.repos where r.isWorktree {
                let with = (conflicts[ref] ?? []).filter { $0.repo == r.repoId || $0.repo.isEmpty }.map { shortName($0.with) }
                var l = Line(ref: ref, workspace: w.name, repo: r, overlaps: with)
                l.rank = !with.isEmpty ? 0 : r.behindOrigin > 0 || r.branchMoved ? 1 : r.workLanded ? 3 : 2
                group.append(l)
            }
            if !group.isEmpty { groups.append(group) }
        }
        var out = groups.enumerated()
            .sorted { ($0.element.map(\.rank).min() ?? 9, $0.offset) < ($1.element.map(\.rank).min() ?? 9, $1.offset) }
            .flatMap(\.element)
        for o in orphans {
            let parts = o.split(separator: "/").map(String.init)
            let i = parts.lastIndex(of: "worktrees") ?? 0
            let name = parts.count > i + 2 ? parts[i + 2] : (o as NSString).lastPathComponent
            let repo = parts.count > i + 3 ? parts[i + 3] : ""
            out.append(Line(ref: "", workspace: name, repo: WorkspaceRepo(repoId: repo, path: o), orphan: o, rank: 4))
        }
        return out
    }

    /// Eight columns as a system table: resizable columns, row selection
    /// with the keyboard, table semantics for VoiceOver; PR and State
    /// take the room German needs.
    private func table(width: CGFloat) -> some View {
        // One section, so the project has a head with its Fetch button,
        // as in Git across every project.
        let sections = lines.isEmpty ? [] : [GitAcross.Section(project: project, lines: lines, hasOrigin: FetchHints.projectsWithOrigin(data.workspaces, among: [project.id]) == [project.id])]
        return Table(of: Line.self, selection: $selected) {
            Self.columns
        } rows: {
            ForEach(sections) { s in
                SwiftUI.Section {
                    ForEach(s.lines) { TableRow($0) }
                } header: {
                    GitSectionHead(model: model, section: s, narrowable: false, width: width)
                }
            }
        }
        .gitTable(model, line: line)
            .overlay {
                if loaded, lines.isEmpty {
                    Text("No workspaces with a branch in \(project.id)", comment: "Project › Git: empty")
                        .font(.style(.body)).foregroundStyle(Palette.dim)
                } else if !loaded {
                    ProgressView().controlSize(.small)
                }
            }
    }

    /// The table's columns, shared with Git across every project.
    @TableColumnBuilder<Line, Never>
    static var columns: some TableColumnContent<Line, Never> {
        TableColumn(Text("Workspace", comment: "Prune sheet: column")) { l in
            Text(verbatim: l.workspace).foregroundStyle(l.isOrphan ? Palette.dim : Palette.ink).fontWeight(l.isOrphan ? .regular : .medium)
                .help(l.isOrphan ? Text(verbatim: (l.orphan as NSString).abbreviatingWithTildeInPath) : Text("Show the diff of \(l.workspace)", comment: "Project › Git: a row's tooltip"))
        }
        .width(min: 80, ideal: 130)
        TableColumn(Text("Repo", comment: "Project › Git: column")) { l in
            Text(verbatim: repoShortName(l.repo.repoId, path: l.repo.path)).foregroundStyle(l.isOrphan ? Palette.dim : Palette.ink)
        }
        .width(min: 40, ideal: 60)
        TableColumn(Text("Branch → base", comment: "Project › Git: column")) { l in
            if l.isOrphan {
                Text("folder without workspace", comment: "Project › Git: an orphaned folder").foregroundStyle(Palette.dim)
            } else {
                Text(verbatim: "\(l.repo.branch) → \(l.repo.base.isEmpty ? "–" : l.repo.base)").font(.style(.code)).foregroundStyle(Palette.ink)
                    .truncationMode(.middle)
            }
        }
        .width(min: 140, ideal: 250)
        TableColumn(Text("Ahead", comment: "Project › Git: column")) { l in
            Text(verbatim: l.isOrphan ? "" : "\(l.repo.ahead)").monospacedDigit()
        }
        .width(min: 40, ideal: 56)
        TableColumn(Text("Behind origin", comment: "Project › Git: column")) { l in
            Text(verbatim: l.isOrphan ? "" : "\(l.repo.behindOrigin)").monospacedDigit()
        }
        .width(min: 50, ideal: 96)
        TableColumn(Text("Changes", comment: "Inspector on the Board")) { l in
            if l.isOrphan {
                Text(verbatim: "")
            } else if l.repo.added > 0 || l.repo.deleted > 0 {
                CommitSheet.numbers(FileStat(added: l.repo.added, deleted: l.repo.deleted))
            } else {
                Text(verbatim: "–").foregroundStyle(Palette.dim)
            }
        }
        .width(min: 60, ideal: 86)
        TableColumn(Text("PR", comment: "Project › Git: column")) { l in pr(l.repo, orphan: l.isOrphan) }
            .width(min: 80, ideal: 190)
        TableColumn(Text("State", comment: "Project › Git: column")) { l in state(l) }
            .width(min: 90, ideal: 180)
    }

    private func line(_ ids: Set<Line.ID>) -> Line? {
        guard let id = ids.first else { return nil }
        return lines.first { $0.id == id }
    }

    @ViewBuilder static func pr(_ r: WorkspaceRepo, orphan: Bool) -> some View {
        if r.prNumber > 0 {
            Button {
                if let url = URL(string: r.prUrl) { NSWorkspace.shared.open(url) }
            } label: {
                Text(verbatim: Self.prWords(r)).foregroundStyle(Palette.ink)
            }
            .buttonStyle(.plain)
            .help(Text(verbatim: r.prUrl))
        } else {
            Text(verbatim: orphan ? "" : "–").foregroundStyle(Palette.dim)
        }
    }

    /// “#57 open · checks passing”, “#41 merged”, “!12 open” on GitLab.
    /// Checks only for an open or draft pull request: on a merged or
    /// closed one they no longer decide anything.
    static func prWords(_ r: WorkspaceRepo) -> String {
        var parts = [ForgeKind.ref(r) + " " + prStateWord(r.prState)]
        if let checks = checksWord(r) { parts.append(checks) }
        return parts.joined(separator: " · ")
    }

    /// “checks passing”, “checks running”, “checks failing” for an open or
    /// draft pull request; nil otherwise.
    static func checksWord(_ r: WorkspaceRepo) -> String? {
        guard r.prState == "open" || r.prState == "draft" else { return nil }
        switch r.prChecks {
        case "success": return String(localized: "checks passing", comment: "Inspector: pull request")
        case "pending": return String(localized: "checks running", comment: "Inspector: pull request")
        case "failure": return String(localized: "checks failing", comment: "Inspector: pull request")
        default: return nil
        }
    }

    /// Use the same state priority for each row and its section summary.
    enum RowState: Equatable {
        case orphaned, landed, overlaps([String]), notMerged, branchMoved, behind, ahead, notCommitted, noChanges
    }

    static func state(of l: Line) -> RowState {
        let r = l.repo
        if l.isOrphan { return .orphaned }
        if r.workLanded { return .landed }
        if !l.overlaps.isEmpty { return .overlaps(l.overlaps) }
        if r.prState == "closed" { return .notMerged }
        // The pull request's branch has commits the local one lacks (the
        // forge says so, with a count once read): per row, ranked with behind.
        if r.branchMoved { return .branchMoved }
        if r.behindOrigin > 0, r.ahead == 0 { return .behind }
        if r.ahead > 0 { return .ahead }
        if r.added > 0 || r.deleted > 0 || r.changed > 0 { return .notCommitted }
        return .noChanges
    }

    /// States as words; only “landed” has a dot – it invites an action (prune).
    @ViewBuilder static func state(_ l: Line) -> some View {
        switch state(of: l) {
        case .orphaned:
            Text("orphaned", comment: "Project › Git: state").foregroundStyle(Palette.dim)
        case .landed:
            HStack(spacing: 6) {
                Dot(color: Palette.ok)
                Text("landed", comment: "Project › Git: state")
            }
        case .overlaps(let with):
            Text("overlaps \(with.formatted(.list(type: .and)))", comment: "Project › Git: state")
        case .notMerged:
            Text("not merged", comment: "Project › Git: state")
        case .branchMoved:
            let count = FetchHints.branchNew(l.repo)
            Text(verbatim: FetchWords.branchState(count))
                .accessibilityLabel(Text(verbatim: FetchWords.branchStateSpoken(count)))
        case .behind:
            Text("behind", comment: "Project › Git: state")
        case .ahead:
            Text("ahead", comment: "Project › Git: state")
        case .notCommitted:
            Text("not committed", comment: "Project › Git: state")
        case .noChanges:
            Text("no changes", comment: "Inspector: a repo without changes").foregroundStyle(Palette.dim)
        }
    }

    /// “git checked 20s ago · next check in 10s or when a turn ends ·
    /// forge github.com as octo-dev, checked 40s ago · forge gitlab.example.com
    /// as octo”: each forge account with the time of its last read.
    private var footer: some View {
        var parts: [String] = []
        var spoken: [String] = []
        if let at = model.status?.gitCheckedAt, at > 0 {
            let checked = Date(timeIntervalSince1970: TimeInterval(at) / 1000)
            parts.append(String(localized: "git checked \(age(since: at)) ago", comment: "Project › Git: footer"))
            spoken.append(String(localized: "git checked \(spokenAge(since: at)) ago", comment: "Project › Git: footer"))
            if let every = Self.seconds(data.interval), every > 0 {
                let next = max(0, Int(every - AppClock.now.timeIntervalSince(checked)))
                parts.append(String(localized: "next check in \(compactDuration(next)) or when a turn ends", comment: "Project › Git: footer"))
                spoken.append(String(localized: "next check in \(compactDuration(next)) or when a turn ends", comment: "Project › Git: footer"))
            }
        }
        if let f = data.forge {
            let hosts = Set(data.workspaces.flatMap { $0.repos.map(\.forgeHost) })
            parts += Self.forgeNotes(f, hosts: hosts)
            spoken += Self.forgeNotes(f, hosts: hosts, spoken: true)
        }
        return Text(verbatim: parts.joined(separator: " · ")).font(.style(.meta)).foregroundStyle(Palette.dim)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityLabel(Text(verbatim: spoken.joined(separator: ", ")))
    }

    /// Every forge account `forge.status {project}` reports: the forges
    /// that serve the project's repos, GitHub first – who sulky is there,
    /// or why not. A GitLab or Forgejo host without a token is configured
    /// on purpose, so it says so. `hosts` are the repos' origin hosts
    /// (`WorkspaceRepo.forge_host`): when known, only the accounts serving
    /// one of them count (a GitHub account has no `host`, so its `hosts`
    /// are matched), also with a daemon that lists every forge. A daemon
    /// before the forges list names GitHub alone; one that lists none for
    /// the project gets no note.
    static func forgeNotes(_ f: ForgeStatusResult, hosts: Set<String> = [], spoken: Bool = false) -> [String] {
        forgeAccounts(f, hosts: hosts).compactMap { a in forgeNote(a, name: f.name).map { $0 + forgeChecked(a, spoken: spoken) } }
    }

    /// “, checked 40s ago”: when the forge last answered this account, for
    /// an account that is in good standing and has answered (else empty:
    /// no time, not “never”). `spoken` writes the units out for VoiceOver.
    static func forgeChecked(_ a: ForgeAccount, spoken: Bool = false) -> String {
        guard a.checkedAt > 0, !a.tokenSource.isEmpty, a.error.isEmpty, !a.user.isEmpty else { return "" }
        let ago = spoken ? spokenAge(since: a.checkedAt) : age(since: a.checkedAt)
        return String(localized: ", checked \(ago) ago", comment: "Project › Git: footer, after a forge account: when it last answered; the age, e.g. 40s")
    }

    /// The accounts `forgeNotes` speaks of, in its order.
    static func forgeAccounts(_ f: ForgeStatusResult, hosts: Set<String> = []) -> [ForgeAccount] {
        var accounts = f.forges
        if accounts.isEmpty, !f.apiUrl.isEmpty {
            accounts = [ForgeAccount(forge: "github", apiUrl: f.apiUrl, hosts: f.hosts, tokenSource: f.tokenSource, user: f.user, error: f.error)]
        }
        let known = hosts.subtracting([""])
        if !known.isEmpty {
            accounts = accounts.filter { a in !known.isDisjoint(with: a.hosts.map { $0.lowercased() } + [a.host.lowercased()]) }
        }
        return accounts
    }

    /// One account in words: “forge github.com as octo-dev”, or without the
    /// leading “forge” after the first, why there is no token, or the
    /// forge's error. Nil when there is nothing to say.
    static func forgeNote(_ a: ForgeAccount, name: String, lead: Bool = true) -> String? {
        let host = a.host.isEmpty ? (a.hosts.first ?? name) : a.host
        if a.tokenSource.isEmpty {
            return a.forge == "github" ? String(localized: "no GitHub token – Settings › Harnesses › Accounts", comment: "Project › Git: footer")
                                       : String(localized: "no token for \(host) – Settings › Harnesses › Accounts", comment: "Project › Git: footer, a GitLab or Forgejo host")
        }
        if !a.error.isEmpty { return "\(host): \(a.error)" }
        guard !a.user.isEmpty else { return nil }
        return lead ? String(localized: "forge \(host) as \(a.user)", comment: "Project › Git: footer")
                    : String(localized: "\(host) as \(a.user)", comment: "Git across every project: footer, a forge after the first, e.g. gitlab.example.com as octo")
    }

    /// Seconds of a Go duration like “30s”, “1m30s”, “2m”.
    static func seconds(_ s: String) -> Double? {
        var total = 0.0, number = ""
        for c in s {
            if c.isNumber || c == "." { number.append(c); continue }
            guard let n = Double(number) else { return nil }
            switch c {
            case "h": total += n * 3600
            case "m": total += n * 60
            case "s": total += n
            default: return nil
            }
            number = ""
        }
        return number.isEmpty ? total : nil
    }

    // MARK: Overlaps

    typealias Pair = OverlapPair

    private var pairs: [Pair] {
        OverlapPair.pairs(rows: model.status?.rows ?? [], project: project.id, conflicts: conflicts)
    }

    private var overlaps: some View {
        let involved = (model.status?.rows ?? []).map(\.ref).filter { r in pairs.contains { $0.a == r || $0.b == r } }
        return VStack(alignment: .leading, spacing: Space.s3) {
            Text("Overlapping changes", comment: "Project › Git: overlaps").font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .accessibilityAddTraits(.isHeader)
            matrix(involved)
            ForEach(pairs) { p in OverlapCard(pair: p) }
        }
        .font(.style(.body))
    }

    /// Who overlaps whom: “1 file · same lines”, “1 file”, “–”.
    private func matrix(_ refs: [String]) -> some View {
        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s4, verticalSpacing: 0) {
            GridRow {
                Text(verbatim: "")
                ForEach(refs, id: \.self) { r in Text(verbatim: shortName(r)).font(.style(.section)).foregroundStyle(Palette.dim) }
            }
            .padding(.bottom, 6)
            Divider()
            ForEach(refs, id: \.self) { a in
                GridRow {
                    Text(verbatim: shortName(a)).font(.style(.meta)).foregroundStyle(Palette.dim)
                    ForEach(refs, id: \.self) { b in
                        Text(verbatim: cellText(a, b))
                    }
                }
                .padding(.vertical, 8)
                Divider()
            }
        }
    }

    private func cellText(_ a: String, _ b: String) -> String {
        let cs = (conflicts[a] ?? []).filter { $0.with == b }
        let files = cs.flatMap(\.files)
        guard a != b, !files.isEmpty else { return "–" }
        var s = String(localized: "\(files.count) files", comment: "Inspector: number of changed files")
        if cs.contains(where: { !$0.sameLines.isEmpty }) { s += " · " + String(localized: "same lines", comment: "Project › Git: overlaps") }
        return s
    }
}

/// The overlaps under Git's table: as tall as they are, at most
/// `maxHeight` (half the window, so the table keeps the rest); beyond that
/// they scroll on their own.
struct OverlapsPane<Content: View>: View {
    let maxHeight: CGFloat
    @ViewBuilder let content: Content
    @State private var height: CGFloat = 0

    var body: some View {
        ScrollView {
            content
                .padding(.horizontal, Space.s5)
                .padding(.vertical, Space.s4)
                .frame(maxWidth: .infinity, alignment: .leading)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .frame(height: min(height, maxHeight))
    }
}

extension View {
    /// The look and the actions of Git's table, narrowed or across every
    /// project: a row's menu, and ↩ or a double click opens its diff.
    func gitTable(_ model: AppModel, line: @escaping (Set<ProjectGit.Line.ID>) -> ProjectGit.Line?) -> some View {
        tableStyle(.inset(alternatesRowBackgrounds: false))
            .scrollContentBackground(.hidden)
            .font(.style(.body))
            .contextMenu(forSelectionType: ProjectGit.Line.ID.self) { ids in
                if let l = line(ids), !l.isOrphan {
                    Button { model.showDiff(ref: l.ref) } label: { Text("Show Diff", comment: "Project › Git: a row's menu") }
                    if let url = URL(string: l.repo.prUrl), l.repo.prNumber > 0 {
                        Button { NSWorkspace.shared.open(url) } label: {
                            Text("Open \(ForgeKind.ref(l.repo)) in the Browser", comment: "Project › Git: a row's menu; the pull request, e.g. #57 or !12")
                        }
                    }
                }
            } primaryAction: { ids in
                if let l = line(ids), !l.isOrphan { model.showDiff(ref: l.ref) }
            }
    }
}

/// One file two workspaces change: the lines, and what to do about it.
private struct OverlapCard: View {
    @Environment(AppModel.self) private var model
    let pair: ProjectGit.Pair

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Text(verbatim: "\(repoShortName(pair.repo))/\(pair.file)").font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.head)
                Spacer(minLength: Space.s2)
                Text(verbatim: "\(shortName(pair.a)), \(shortName(pair.b))").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            sentence
            if pair.sameLines {
                HStack(spacing: 6) {
                    Button { diffBoth() } label: { Text("Diff Both", comment: "Project › Git: overlaps") }
                    if let row = model.row(for: pair.b), row.session?.isActive == true, row.session?.state != SessionState.external {
                        Button { tell() } label: { Text("Tell \(shortName(pair.b))…", comment: "Project › Git: overlaps") }
                    }
                }
                .controlSize(.small)
                .padding(.top, 2)
            }
        }
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.card))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.line, lineWidth: 0.5))
        .accessibilityElement(children: .contain)
    }

    /// The consequence in words, not in yellow.
    private var sentence: some View {
        Group {
            if !pair.sameLines {
                Text("different lines – likely merges cleanly", comment: "Project › Git: overlaps").foregroundStyle(Palette.dim)
            } else if let lines = linesText {
                TextRuns()
                    .adding(String(localized: "\(shortName(pair.a)) and \(shortName(pair.b)) both change lines \(lines)", comment: "Project › Git: overlaps"), Palette.ink)
                    .adding(" – " + String(localized: "the same lines", comment: "Project › Git: overlaps"), Palette.ink, font: .style(.bodyMedium))
                    .text
            } else {
                TextRuns()
                    .adding(String(localized: "\(shortName(pair.a)) and \(shortName(pair.b)) change it in ways git cannot merge line by line", comment: "Project › Git: overlaps"), Palette.ink)
                    .text
            }
        }
        .font(.style(.body))
    }

    private var linesText: String? { pair.linesText }

    private func diffBoth() { model.diffBoth(pair) }

    private func tell() { model.tell(pair) }
}
