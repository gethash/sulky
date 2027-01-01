import Observation
import SulkyKit
import SwiftUI

/// Restore (RestoreSheet README): an archived workspace's
/// branch back as a new workspace with a fresh agent. The daemon's dry run
/// (`workspace.restore` with `dry_run`) says per repo what happens and
/// whether the name is free, checked while you type; a name an active
/// workspace holds offers the next free one. Place and branch (as in New
/// Workspace) change where it works: a new or existing branch, or the
/// project folder; a named branch goes on from the archived commit, and
/// one that holds other work offers a free one. Restore is off until the
/// dry run passed for what the fields say.
@Observable final class RestoreModel {
    let workspace: Workspace
    @ObservationIgnored weak var app: AppModel?
    /// Folder and branch name, prefilled with the old short name.
    var name: String
    /// A first prompt: with one the agent starts at once.
    var prompt = ""
    /// Where it works and on which branch ("": the archived one's).
    var choice = RestoreChoice()
    /// The dry run for `checkedKey`.
    private(set) var preview: WorkspaceRestoreResult?
    private(set) var checkedKey: String?
    /// The name an active workspace holds, and the next free one.
    private(set) var taken: (name: String, suggestion: String)?
    /// The branch that holds other work, and one no repo has.
    private(set) var held: (branch: String, suggestion: String)?
    /// Why the daemon refuses (a branch checked out elsewhere, …).
    private(set) var refusal: String?
    private(set) var busy = false
    /// The branch's commits per repo, from the history, for the repo lines.
    var commits: [RepoCommits]?
    @ObservationIgnored private var staged = false

    init(_ w: Workspace, app: AppModel?, commits: [RepoCommits]? = nil) {
        workspace = w
        self.app = app
        name = w.name
        self.commits = commits
    }

    /// The sheet with given data (the gallery).
    static func staged(_ w: Workspace, name: String? = nil, repos: [RestoredRepo], taken: String? = nil, prompt: String = "", commits: [RepoCommits]? = nil,
                       choice: RestoreChoice = RestoreChoice(), held: String? = nil) -> RestoreModel {
        let m = RestoreModel(w, app: nil, commits: commits)
        m.staged = true
        m.name = name ?? w.name
        m.prompt = prompt
        m.choice = choice
        m.preview = WorkspaceRestoreResult(workspace: w, repos: repos, place: choice.effectivePlace(kind: w.kind))
        m.checkedKey = m.key
        if let taken { m.taken = (m.name, taken) }
        if let held { m.held = (choice.trimmedBranch, held) }
        return m
    }

    private var trimmed: String { name.trimmingCharacters(in: .whitespaces) }

    /// What the dry run is asked again for: the name, place and branch.
    var key: String { choice.key(name: trimmed) }

    /// The place it ends up in: the dry run's, else as the daemon decides.
    var place: Place {
        let p = preview?.place ?? ""
        return Place(rawValue: p.isEmpty ? choice.effectivePlace(kind: workspace.kind) : p) ?? .new
    }

    /// Why place and branch cannot be asked for, before the daemon.
    var choiceProblem: String? {
        switch choice.problem(kind: workspace.kind) {
        case nil: nil
        case .branchNeeded?: String(localized: "An existing branch needs its name.", comment: "Restore sheet: place branch without a branch")
        case .directTakesNoBranch?: String(localized: "Direct works on what the project folder has checked out: no branch.", comment: "Restore sheet: direct with a branch")
        case .badBranch?: String(localized: "Not a branch name git takes.", comment: "Restore sheet: an invalid branch name")
        }
    }

    var canRestore: Bool {
        !busy && !trimmed.isEmpty && checkedKey == key && taken == nil && held == nil && refusal == nil && choiceProblem == nil && preview != nil
    }

    /// Choosing a place: direct drops the branch.
    func choose(_ p: Place) {
        choice.choose(place: p.rawValue)
    }

    /// The dry run for the fields as they are now.
    func check() async {
        guard !staged, let app else { return }
        let n = trimmed, k = key
        guard !n.isEmpty, choiceProblem == nil else {
            preview = nil
            checkedKey = nil
            held = nil
            return
        }
        do {
            let r = try await app.client.call(SulkyMethods.workspaceRestore, choice.params(workspace: workspace.id, name: n, dryRun: true))
            guard k == key else { return }
            preview = r
            checkedKey = k
            taken = nil
            held = nil
            refusal = nil
        } catch is CancellationError {
            return
        } catch {
            guard k == key else { return }
            checkedKey = k
            apply(SulkyError(error), name: n)
        }
    }

    private func apply(_ e: SulkyError, name n: String) {
        taken = nil
        held = nil
        refusal = nil
        if case .rpc(let rpc) = e, rpc.errorMessage?.id == "workspace_name_taken" {
            let suggestion = rpc.partial(as: WorkspaceRestoreResult.self)?.suggestedName ?? rpc.errorMessage?.args["suggestion"] ?? ""
            taken = (n, suggestion)
        } else if case .rpc(let rpc) = e, let b = rpc.partial(as: WorkspaceRestoreResult.self)?.suggestedBranch, !b.isEmpty {
            held = (choice.trimmedBranch, b)
        } else {
            refusal = e.isDaemonOlder ? String(localized: "The daemon is older than the app – restart it")
                : (e.rpcText ?? e.description)
        }
    }

    /// Use tax-export-2.
    func useSuggestion() {
        guard let s = taken?.suggestion, !s.isEmpty else { return }
        name = s
    }

    /// Use tax-redo-2 (the branch).
    func useBranchSuggestion() {
        guard let s = held?.suggestion, !s.isEmpty else { return }
        choice.branch = s
    }

    /// Restores; true when done (the sheet closes and the new workspace is
    /// selected), false with the refusal shown.
    func restore() async -> Bool {
        guard canRestore, let app else { return false }
        busy = true
        defer { busy = false }
        let p = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        do {
            let r = try await app.client.call(SulkyMethods.workspaceRestore, choice.params(workspace: workspace.id, name: trimmed, prompt: p))
            app.show(ok: true, Self.result(title: workspace.displayTitle, r.repos))
            app.view = .inbox
            app.choose(.entry(r.workspace.ref))
            return true
        } catch {
            apply(SulkyError(error), name: trimmed)
            return false
        }
    }

    /// “restored Export tax per order – web and api continue
    /// sulky/tax-export”, “restored Try a faster cart – web: the branch
    /// was deleted, starts from main”.
    static func result(title: String, _ repos: [RestoredRepo]) -> String {
        let ways = repos.map { ($0, RestoreWay($0)) }
        let branched = ways.compactMap { r, way -> (String, String)? in
            if case .branched(let branch, _) = way { return (repoShortName(r.repo), branch) }
            return nil
        }
        if let branch = branched.first?.1 {
            let names = branched.map(\.0).formatted(.list(type: .and))
            return String(localized: "restored \(title) – \(names): \(branch) goes on from the archived commit", comment: "Result line: a restore onto a new branch the person named")
        }
        let fresh = ways.compactMap { r, way -> (String, String)? in
            if case .fresh(_, let base, _) = way { return (repoShortName(r.repo), base) }
            return nil
        }
        if let base = fresh.first?.1 {
            let names = fresh.map(\.0).formatted(.list(type: .and))
            return String(localized: "restored \(title) – \(names): the branch was deleted, starts from \(base)", comment: "Result line: a restore whose branch was deleted")
        }
        let continued = ways.compactMap { r, way -> (String, String)? in
            if case .continues(let branch, _) = way { return (repoShortName(r.repo), branch) }
            return nil
        }
        if let branch = continued.first?.1 {
            let names = continued.map(\.0).formatted(.list(type: .and))
            return continued.count == 1
                ? String(localized: "restored \(title) – \(names) continues \(branch)", comment: "Result line: a restore that continues the old branch in one repo")
                : String(localized: "restored \(title) – \(names) continue \(branch)", comment: "Result line: a restore that continues the old branch in several repos")
        }
        return String(localized: "restored \(title)", comment: "Result line: an archived workspace restored")
    }

    /// One repo's line: what happens, and in `meta` what it means.
    static func line(_ r: RestoredRepo, commits: [RepoCommits]?, base: String) -> (lead: String, code: String, tail: String, meta: String) {
        switch RestoreWay(r) {
        case .continues(let branch, let remote):
            let n = commits?.first { repoShortName($0.repo) == repoShortName(r.repo) && $0.branch == branch }?.commits.count
            let meta: String = switch n {
            case nil: ""
            case 0?: String(localized: "even with \(base)", comment: "Restore sheet: the branch has no commits of its own")
            case let n?: String(localized: "\(n) commits", comment: "Push sheet: a repo's commits")
            }
            return (String(localized: "continues", comment: "Restore sheet: the repo goes on on its old branch") + " ", branch,
                    remote ? " " + String(localized: "from its remote", comment: "Restore sheet: the branch comes back from the remote") : "", meta)
        case .fresh(let branch, let base, let old):
            if old.isEmpty { // worked in the project folder, or a branch named whose commit is gone
                return (String(localized: "new", comment: "Restore sheet: before a new branch's name") + " ", branch,
                        " " + String(localized: "from \(base)", comment: "New Workspace: the base branch"), "")
            }
            return (String(localized: "branch deleted: new", comment: "Restore sheet: before the new branch's name") + " ", branch,
                    " " + String(localized: "from \(base)", comment: "New Workspace: the base branch"),
                    String(localized: "old commits gone", comment: "Restore sheet: the deleted branch's commits"))
        case .branched(let branch, _):
            return (String(localized: "new", comment: "Restore sheet: before a new branch's name") + " ", branch,
                    " " + String(localized: "at the archived commit", comment: "Restore sheet: a named branch starts where the work was"), "")
        case .direct:
            return (String(localized: "works in the project folder again", comment: "Restore sheet: a direct workspace"), "", "", "")
        case .folder(let old, let state):
            if state == .unknown {
                return (String(localized: "works in the project folder;", comment: "Restore sheet: a worktree restored direct") + " ", old,
                        " · " + String(localized: "branch status unknown", comment: "History: the last divider"), "")
            }
            return state == .deleted
                ? (String(localized: "works in the project folder;", comment: "Restore sheet: a worktree restored direct") + " ", old,
                   " " + String(localized: "was deleted: the work is on no branch", comment: "Restore sheet: restored direct, its branch deleted"), "")
                : (String(localized: "works in the project folder; the work stays on", comment: "Restore sheet: a worktree restored direct, its branch kept") + " ", old, "", "")
        case .leftOut:
            return (String(localized: "no longer in the project: left out", comment: "Restore sheet: a repo the project no longer has"), "", "", "")
        }
    }
}

extension SulkyError {
    /// The daemon's text in the app's language, when it sent one.
    @MainActor var rpcText: String? {
        if case .rpc(let e) = self { return e.errorMessage?.text }
        return nil
    }
}

/// The main window's Restore sheet: from the history, an
/// archived row's menu, Workspace › Restore….
struct ArchiveSheetHost: ViewModifier {
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        content
            .sheet(isPresented: Binding(get: { model.restoring != nil }, set: { if !$0 { model.restoring = nil } })) {
                if let r = model.restoring { RestoreSheet(restore: r) }
            }
            .sheet(isPresented: Binding(get: { model.archiveMany != nil }, set: { if !$0 { model.archiveMany = nil } })) {
                ArchiveManySheet(refs: model.archiveMany ?? [])
            }
            .sheet(isPresented: Binding(get: { model.startAll != nil }, set: { if !$0 { model.startAll = nil } })) {
                if let planner = model.startAll { StartAllSheet(planner: planner) }
            }
            .sheet(isPresented: Binding(get: { model.purgeCandidate != nil }, set: { if !$0 { model.purgeCandidate = nil } })) {
                if let w = model.purgeCandidate { PurgeHistorySheet(workspace: w) }
            }
            .sheet(isPresented: Binding(get: { model.purgeMany != nil }, set: { if !$0 { model.purgeMany = nil } })) {
                PurgeManySheet(workspaces: model.purgeMany ?? [])
            }
    }
}

private struct PurgeHistorySheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var working = false
    @State private var failure: String?
    let workspace: Workspace

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            Text("Purge history for “\(workspace.displayTitle)”?", comment: "Purge history sheet title")
                .font(.style(.title))
                .accessibilityAddTraits(.isHeader)
            Text("This permanently removes the archived workspace’s conversations, turn history and snapshots. Its branches and the commits on them stay.",
                 comment: "Purge history sheet describes what is removed")
                .foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("purge.details")
            if let failure {
                Text(verbatim: failure).textSelection(.enabled)
            }
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }
                    .keyboardShortcut(.cancelAction)
                    .disabled(working)
                Button(role: .destructive, action: confirm) {
                    Text("Purge History", comment: "Purge history sheet confirmation button")
                }
                .disabled(working || !model.isOnline)
                .accessibilityIdentifier("purge.confirm")
            }
        }
        .padding(Space.s6)
        .frame(width: 440)
        .interactiveDismissDisabled(working)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("purge.sheet")
    }

    private func confirm() {
        working = true
        failure = nil
        Task {
            defer { working = false }
            do {
                try await model.purge(workspace)
            } catch {
                failure = SulkyError(error).rpcText ?? SulkyError(error).description
            }
        }
    }
}

struct RestoreSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @Bindable var restore: RestoreModel
    @FocusState private var nameFocused: Bool

    var body: some View {
        let title = restore.workspace.displayTitle
        VStack(alignment: .leading, spacing: Space.s4) {
            VStack(alignment: .leading, spacing: Space.s1) {
                Text("Restore “\(title)”?", comment: "Restore sheet: title").font(.style(.title))
                Text("Puts the branch back as a new workspace with a fresh agent. The earlier runs stay above, behind a divider.", comment: "Restore sheet")
                    .foregroundStyle(Palette.dim)
                    .fixedSize(horizontal: false, vertical: true)
            }
            field(String(localized: "Name", comment: "Restore sheet: the name field's label")) {
                TextField(String(localized: "Name", comment: "Restore sheet: the name field's label"), text: $restore.name)
                    .textFieldStyle(.roundedBorder)
                    .font(.style(.code))
                    .focused($nameFocused)
                    .accessibilityIdentifier("restore.name")
                nameNote
            }
            field(String(localized: "Place", comment: "Restore sheet: where the restored workspace works")) {
                Picker(selection: Binding(get: { restore.place }, set: { restore.choose($0) })) {
                    Text("New branch", comment: "Restore sheet: place, a worktree on a new branch").tag(Place.new)
                    Text("Existing branch", comment: "Restore sheet: place, a worktree on an existing branch").tag(Place.branch)
                    Text("Direct", comment: "Restore sheet: place, the project folder itself").tag(Place.direct)
                } label: {
                    Text("Place", comment: "Restore sheet: where the restored workspace works")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .accessibilityIdentifier("restore.place")
                if restore.place != .direct {
                    TextField(String(localized: "Branch: the archived one’s", comment: "Restore sheet: the branch field's placeholder"), text: $restore.choice.branch)
                        .textFieldStyle(.roundedBorder)
                        .font(.style(.code))
                        .accessibilityIdentifier("restore.branch")
                }
                placeNote
            }
            if !repos.isEmpty || restore.refusal != nil {
                field(String(localized: "Repos", comment: "Restore sheet: the repos' lines")) {
                    Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s2, verticalSpacing: 6) {
                        ForEach(Array(repos.enumerated()), id: \.offset) { _, r in repoLine(r) }
                    }
                    if let refusal = restore.refusal {
                        Text(verbatim: refusal)
                            .foregroundStyle(Palette.ink)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityIdentifier("restore.refusal")
                    }
                }
            }
            field(String(localized: "Prompt", comment: "Restore sheet: the optional first prompt")) {
                TextField(String(localized: "Optional: a first prompt for the agent…", comment: "Restore sheet: the prompt's placeholder"),
                          text: $restore.prompt, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(2...5)
                    .accessibilityIdentifier("restore.prompt")
                Text("Without one the workspace waits; your first prompt starts the agent.", comment: "Restore sheet: under the prompt")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                Button { run() } label: { Text("Restore", comment: "Restore sheet: the button") }
                    .keyboardShortcut(.return, modifiers: .command)
                    .buttonStyle(.borderedProminent)
                    .disabled(!restore.canRestore)
                    .accessibilityIdentifier("restore.button")
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 540)
        // The name, place and branch are checked while you type.
        .task(id: restore.key) {
            try? await Task.sleep(for: .milliseconds(200))
            guard !Task.isCancelled else { return }
            await restore.check()
        }
        .onAppear { nameFocused = true }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Restore \(title)", comment: "Restore sheet for VoiceOver"))
    }

    private var repos: [RestoredRepo] { restore.preview?.repos ?? [] }

    private func field<Content: View>(_ label: String, @ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: label).font(.style(.section))
            content()
        }
    }

    /// “folder and branch name · the title stays “…””, or the name is
    /// taken: the line in ink and the next free name as a button.
    @ViewBuilder private var nameNote: some View {
        if let taken = restore.taken {
            HStack(spacing: Space.s2) {
                Text("“\(taken.name)” is taken by an active workspace.", comment: "Restore sheet: the name is taken")
                    .foregroundStyle(Palette.ink)
                if !taken.suggestion.isEmpty {
                    Button { restore.useSuggestion() } label: { Text("Use \(taken.suggestion)", comment: "Restore sheet: take the next free name") }
                        .controlSize(.small)
                        .accessibilityIdentifier("restore.useSuggestion")
                }
            }
            .font(.style(.meta))
        } else {
            Text("folder and branch name · the title stays “\(restore.workspace.displayTitle)”", comment: "Restore sheet: under the name field")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
        }
    }

    /// Under place and branch: what they mean, a branch that holds other
    /// work with a free one as a button, or why they cannot be asked for.
    @ViewBuilder private var placeNote: some View {
        if let held = restore.held {
            HStack(spacing: Space.s2) {
                Text("“\(held.branch)” holds other work.", comment: "Restore sheet: the branch named holds another's work")
                    .foregroundStyle(Palette.ink)
                Button { restore.useBranchSuggestion() } label: { Text("Use \(held.suggestion)", comment: "Restore sheet: take the next free name") }
                    .controlSize(.small)
                    .accessibilityIdentifier("restore.useBranchSuggestion")
            }
            .font(.style(.meta))
        } else if let problem = restore.choiceProblem {
            Text(verbatim: problem).font(.style(.meta)).foregroundStyle(Palette.ink)
                .accessibilityIdentifier("restore.choiceProblem")
        } else {
            Group {
                switch restore.place {
                case .direct:
                    Text("works in the project folder as it is; the archived work stays on its branch", comment: "Restore sheet: under place direct")
                case .branch:
                    Text("an existing branch: one that holds the archived work goes on", comment: "Restore sheet: under place existing branch")
                case .new:
                    Text("every repo; a new branch starts at the archived commit", comment: "Restore sheet: under place new branch")
                }
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim)
        }
    }

    @ViewBuilder private func repoLine(_ r: RestoredRepo) -> some View {
        let base = r.base.isEmpty ? "main" : r.base
        let l = RestoreModel.line(r, commits: restore.commits, base: base)
        GridRow {
            Image(systemName: "arrow.triangle.branch").font(.system(size: 11)).foregroundStyle(Palette.dim)
            Text(verbatim: repoShortName(r.repo))
            TextRuns().adding(l.lead, Palette.ink).adding(l.code, Palette.ink, font: .style(.code)).adding(l.tail, Palette.ink).text
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(verbatim: l.meta).font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize()
        }
        .accessibilityElement(children: .combine)
    }

    private func run() {
        Task { if await restore.restore() { dismiss() } }
    }
}
