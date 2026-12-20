import SulkyKit
import SwiftUI

/// All Projects groups the Git table by project. Each section shows the same
/// repository details as the single-project view.
struct GitAcross: View {
    @Environment(AppModel.self) private var model
    /// Per project: its workspaces, or why they could not be read.
    @State private var loads: [String: Load] = [:]
    @State private var forges: [String: ForgeStatusResult] = [:]
    @State private var selected: ProjectGit.Line.ID?

    enum Load {
        case workspaces([Workspace])
        case failed(String)
    }

    /// A project's section: its rows, or its error.
    struct Section: Identifiable {
        var id: String { project.id }
        let project: ProjectSummary
        var lines: [ProjectGit.Line] = []
        var failure: String?
        /// A git repo of the project has an origin: its Fetch button shows.
        var hasOrigin = false
    }

    var body: some View {
        GeometryReader { geo in
            VStack(alignment: .leading, spacing: 0) {
                table(width: geo.size.width - GitSectionHead.inset)
                    .frame(minHeight: 140)
                if !groups.isEmpty {
                    Divider()
                    OverlapsPane(maxHeight: geo.size.height * 0.5) { overlaps }
                }
                footer
                    .padding(.horizontal, Space.s5)
                    .padding(.vertical, Space.s3)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        // Inside the safe area: the toolbar's glass shows.
        .background(Palette.window, ignoresSafeAreaEdges: [])
        .task(id: projectIDs) { await loadForges() }
        // Live facts follow the daemon's git check.
        .task(id: "\(projectIDs)#\(model.status?.gitCheckedAt ?? 0)") { await loadWorkspaces() }
    }

    // MARK: Data

    private var projectIDs: String { model.projects.map(\.id).joined(separator: "|") }

    /// Every project's workspaces at once (`workspace.list` with landed);
    /// each section shows as soon as its answer is in, and a failure stays
    /// in its own section.
    private func loadWorkspaces() async {
        if let staged = model.stagedGitProjects {
            loads = staged.mapValues { .workspaces($0.workspaces) }
            return
        }
        let client = model.client
        await withTaskGroup(of: (String, Load).self) { group in
            for id in model.projects.map(\.id) {
                group.addTask {
                    do {
                        let w = try await client.call(SulkyMethods.workspaceList, WorkspaceListParams(project: id, landed: true))
                        return (id, .workspaces(w))
                    } catch {
                        return (id, .failed(SulkyError(error).description))
                    }
                }
            }
            for await (id, load) in group { loads[id] = load }
        }
    }

    /// `forge.status` per project, for the foot.
    private func loadForges() async {
        if let staged = model.stagedGitProjects {
            forges = staged.compactMapValues(\.forge)
            return
        }
        let client = model.client
        await withTaskGroup(of: (String, ForgeStatusResult?).self) { group in
            for id in model.projects.map(\.id) {
                group.addTask { (id, try? await client.call(SulkyMethods.forgeStatus, ForgeStatusParams(project: id))) }
            }
            for await (id, f) in group { if let f { forges[id] = f } }
        }
    }

    private var conflicts: [String: [Conflict]] { model.status?.conflicts ?? [:] }

    /// The sections in the sidebar's order: projects whose rows are in, or
    /// whose load failed. Projects without a workspace with a branch are
    /// left out (named in the foot); orphaned folders stay with the
    /// narrowed view, which offers to clean them up.
    private var sections: [Section] {
        Self.sections(projects: model.projects, loads: loads, conflicts: conflicts)
    }

    static func sections(projects: [ProjectSummary], loads: [String: Load], conflicts: [String: [Conflict]]) -> [Section] {
        projects.compactMap { p in
            switch loads[p.id] {
            case .workspaces(let w):
                let lines = ProjectGit.lines(workspaces: w, orphans: [], conflicts: conflicts)
                return lines.isEmpty ? nil : Section(project: p, lines: lines, hasOrigin: FetchHints.projectsWithOrigin(w, among: [p.id]) == [p.id])
            case .failed(let why):
                return Section(project: p, failure: why)
            case nil:
                return nil
            }
        }
    }

    /// Projects that answered without a workspace with a branch.
    private var empty: [ProjectSummary] {
        model.projects.filter { p in
            if case .workspaces(let w) = loads[p.id] { return ProjectGit.lines(workspaces: w, orphans: [], conflicts: [:]).isEmpty }
            return false
        }
    }

    private var allLines: [ProjectGit.Line] { sections.flatMap(\.lines) }

    private func line(_ ids: Set<ProjectGit.Line.ID>) -> ProjectGit.Line? {
        guard let id = ids.first else { return nil }
        return allLines.first { $0.id == id }
    }

    // MARK: Table

    private func table(width: CGFloat) -> some View {
        let sections = sections
        return Table(of: ProjectGit.Line.self, selection: $selected) {
            ProjectGit.columns
        } rows: {
            ForEach(sections) { s in
                SwiftUI.Section {
                    ForEach(s.lines) { TableRow($0) }
                } header: {
                    GitSectionHead(model: model, section: s, width: width)
                }
            }
        }
        .gitTable(model, line: line)
        .overlay {
            if sections.isEmpty, model.projects.contains(where: { loads[$0.id] == nil }) {
                ProgressView().controlSize(.small)
            } else if sections.isEmpty {
                Text("No workspaces with a branch in any project", comment: "Git across every project: empty")
                    .font(.style(.body)).foregroundStyle(Palette.dim)
            }
        }
    }

    // MARK: Overlaps

    /// The overlaps of each project, in the sections' order.
    private var groups: [(project: ProjectSummary, pairs: [OverlapPair])] {
        let rows = model.status?.rows ?? []
        return sections.compactMap { s in
            let pairs = OverlapPair.pairs(rows: rows, project: s.project.id, conflicts: conflicts)
            return pairs.isEmpty ? nil : (s.project, pairs)
        }
    }

    private var overlaps: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text("Overlapping changes", comment: "Project › Git: overlaps").font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .accessibilityAddTraits(.isHeader)
            ForEach(groups, id: \.project.id) { g in
                VStack(alignment: .leading, spacing: Space.s2) {
                    Text(verbatim: g.project.name.isEmpty ? g.project.id : g.project.name).font(.style(.meta)).foregroundStyle(Palette.dim)
                    ForEach(g.pairs) { OverlapLine(pair: $0) }
                }
            }
        }
        .font(.style(.body))
    }

    // MARK: Foot

    /// “git checked 20s ago · forge github.com as octo-dev (shop, blog) ·
    /// gitlab.example.com as octo (infra)”, and on a line of its own the
    /// projects left out: “notes: no workspaces with a branch”.
    private var footer: some View {
        var parts: [String] = []
        var spoken: [String] = []
        if let at = model.status?.gitCheckedAt, at > 0 {
            parts.append(String(localized: "git checked \(age(since: at)) ago", comment: "Project › Git: footer"))
            spoken.append(String(localized: "git checked \(spokenAge(since: at)) ago", comment: "Project › Git: footer"))
        }
        let forgeProjects = sections.filter { $0.failure == nil }.compactMap { s -> (name: String, forge: ForgeStatusResult, hosts: Set<String>)? in
            guard let f = forges[s.id] else { return nil }
            return (name: s.project.name.isEmpty ? s.id : s.project.name, forge: f, hosts: Set(s.lines.map(\.repo.forgeHost)))
        }
        parts += Self.forgeNotes(forgeProjects)
        spoken += Self.forgeNotes(forgeProjects, spoken: true)
        let left = empty.map { $0.name.isEmpty ? $0.id : $0.name }
        return VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: parts.joined(separator: " · "))
                .accessibilityLabel(Text(verbatim: spoken.joined(separator: ", ")))
            if !left.isEmpty {
                Text("\(left.formatted(.list(type: .and))): no workspaces with a branch", comment: "Git across every project: footer, the projects left out")
            }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// The forges of every project, each once with the projects it serves:
    /// “forge github.com as octo-dev (shop, blog), checked 40s ago”, then
    /// “gitlab.example.com as octo (infra), checked 3m ago” – the leading
    /// “forge” only once. Accounts are told apart by what is said of them
    /// (not by when they were read: the newest read of an account stands).
    static func forgeNotes(_ projects: [(name: String, forge: ForgeStatusResult, hosts: Set<String>)], spoken: Bool = false) -> [String] {
        var order: [String] = []
        var accounts: [String: (account: ForgeAccount, name: String, projects: [String])] = [:]
        for p in projects {
            for a in ProjectGit.forgeAccounts(p.forge, hosts: p.hosts) {
                guard let key = ProjectGit.forgeNote(a, name: p.forge.name) else { continue }
                if accounts[key] == nil {
                    order.append(key)
                    accounts[key] = (a, p.forge.name, [])
                }
                if accounts[key]?.projects.contains(p.name) == false { accounts[key]?.projects.append(p.name) }
                if let e = accounts[key], a.checkedAt > e.account.checkedAt { accounts[key]?.account.checkedAt = a.checkedAt }
            }
        }
        var led = false
        return order.compactMap { key in
            guard let e = accounts[key] else { return nil }
            let note = ProjectGit.forgeNote(e.account, name: e.name, lead: !led) ?? key
            if !e.account.user.isEmpty, !e.account.tokenSource.isEmpty, e.account.error.isEmpty { led = true }
            return "\(note) (\(e.projects.joined(separator: ", ")))" + ProjectGit.forgeChecked(e.account, spoken: spoken)
        }
    }

    /// A section's facts after the workspace count, the non-zero ones:
    /// “4 workspaces · 2 overlap · 1 landed”, “2 workspaces · 1 behind”.
    /// They count workspaces by what the State column says of their rows.
    struct Facts: Equatable {
        var workspaces = 0
        var overlap = 0
        var behind = 0
        var landed = 0

        init(workspaces: Int = 0, overlap: Int = 0, behind: Int = 0, landed: Int = 0) {
            self.workspaces = workspaces
            self.overlap = overlap
            self.behind = behind
            self.landed = landed
        }

        init(_ lines: [ProjectGit.Line]) {
            func count(_ match: (ProjectGit.RowState) -> Bool) -> Int {
                Set(lines.filter { !$0.isOrphan && match(ProjectGit.state(of: $0)) }.map(\.ref)).count
            }
            workspaces = count { _ in true }
            overlap = count { if case .overlaps = $0 { true } else { false } }
            behind = count { $0 == .behind }
            landed = count { $0 == .landed }
        }

        var words: String {
            var parts = [String(localized: "\(workspaces) workspaces", comment: "Palette: a project's workspaces")]
            if overlap > 0 { parts.append(String(localized: "\(overlap) overlap", comment: "Git across every project: a section's workspaces that overlap another")) }
            if behind > 0 { parts.append(String(localized: "\(behind) behind", comment: "Changes lens for VoiceOver: commits of the base the branch lacks")) }
            if landed > 0 { parts.append(String(localized: "\(landed) landed", comment: "Git across every project: a section's workspaces whose work landed")) }
            return parts.joined(separator: " · ")
        }
    }
}

/// A section's head: the project's name (which narrows to it, except in
/// the narrowed view itself) and its facts in words, then at the trailing
/// end – only when the forge says so – “origin/main moved” in `dim` (each
/// base once; one Fetch clears it) and the project's Fetch button, which
/// is there while the project has an origin. A project whose workspaces
/// could not be read says why.
struct GitSectionHead: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    let section: GitAcross.Section
    /// A click on the name narrows the view to the project.
    var narrowable = true
    /// The table's width less its margins: a table puts a section's head
    /// in its first column, so the head spans the rest itself, which puts
    /// Fetch at the trailing end.
    var width: CGFloat?

    static let inset: CGFloat = 36

    var body: some View {
        let name = section.project.name.isEmpty ? section.project.id : section.project.name
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                if narrowable {
                    Button { model.narrow(to: section.project.id) } label: {
                        Text(verbatim: name).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                    }
                    .buttonStyle(.plain)
                    .help(Text("Show only \(name)", comment: "Git across every project: a section name's tooltip"))
                } else {
                    Text(verbatim: name).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                }
                if section.failure == nil {
                    Text(verbatim: GitAcross.Facts(section.lines).words).font(.style(.meta)).foregroundStyle(Palette.dim)
                }
                Spacer(minLength: Space.s2)
                if section.failure == nil, section.hasOrigin { fetch(name: name) }
            }
            if let why = section.failure {
                Text(verbatim: why).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.tail)
            }
        }
        .frame(width: width, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isHeader)
        .accessibilityIdentifier("git.section." + section.project.id)
    }

    /// “origin/main moved · 3 new commits” (one line per base) and Fetch; busy, “Fetching…” and not pressable.
    @ViewBuilder private func fetch(name: String) -> some View {
        let id = section.project.id
        let busy = model.fetching.contains(id)
        let bases = FetchHints.movedBases(section.lines.filter { !$0.isOrphan }.map(\.repo))
        if !bases.isEmpty {
            // One base per line, right-aligned before Fetch (board 40b): joined,
            // a count would read as belonging to the wrong base.
            VStack(alignment: .trailing, spacing: 1) {
                ForEach(bases, id: \.base) { b in
                    Text(verbatim: FetchWords.moved(b.base, b.count))
                        .multilineTextAlignment(.trailing)
                        .accessibilityLabel(Text(verbatim: FetchWords.movedSpoken(b.base, b.count)))
                }
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim)
            .fixedSize(horizontal: false, vertical: true)
        }
        Button { Task { await model.fetch([id]) } } label: {
            if busy { Text("Fetching…", comment: "Button: a fetch is under way") } else { Text("Fetch", comment: "Button: fetch the project's remote-tracking refs") }
        }
        .controlSize(.small)
        .disabled(busy || !model.isOnline)
        .accessibilityLabel(busy ? Text("Fetching \(name)…", comment: "Git: the section head's Fetch button while it runs, for VoiceOver")
                                 : Text("Fetch \(name)", comment: "Git: the section head's Fetch button for VoiceOver"))
        .accessibilityIdentifier("git.fetch." + id)
    }
}

/// One overlap in a line: who, where, which lines, and Diff
/// Both when git will not merge it line by line.
private struct OverlapLine: View {
    @Environment(AppModel.self) private var model
    let pair: OverlapPair

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            TextRuns()
                .adding("\(shortName(pair.a)) ↔ \(shortName(pair.b))", Palette.ink)
                .adding(" · \(repoShortName(pair.repo)) · ", Palette.dim)
                .adding(pair.file, Palette.dim, font: .style(.code))
                .adding(" · " + lines, Palette.dim)
                .text
                .lineLimit(1).truncationMode(.middle)
            Spacer(minLength: Space.s2)
            if pair.sameLines {
                Button { model.diffBoth(pair) } label: { Text("Diff Both", comment: "Project › Git: overlaps") }
                    .controlSize(.small)
            }
        }
    }

    private var lines: String {
        guard pair.sameLines else { return String(localized: "different lines – likely merges cleanly", comment: "Project › Git: overlaps") }
        return pair.linesText.map { String(localized: "same lines \($0)", comment: "Git across every project: an overlap's lines, e.g. same lines 18–21") }
            ?? String(localized: "same lines", comment: "Project › Git: overlaps")
    }
}
