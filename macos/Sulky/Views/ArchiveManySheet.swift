import SulkyKit
import SwiftUI

/// Archive N Workspaces (⌘⌫ on several selected workspaces): the
/// dry run of each as if archived alone, one block per workspace with its
/// checks in the single sheet's words, one Delete branches for the branches
/// sulky created that landed and one Force, which names the workspaces it
/// discards changes in. The button counts what will actually go; what is
/// refused stays, its reason left of the buttons. The state is an
/// `ArchiveManyModel`.
struct ArchiveManySheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let refs: [String]
    /// The gallery's state; the app's lives here.
    @State private var stagedModel: ArchiveManyModel?
    @State private var liveModel: ArchiveManyModel?
    @State private var confirmForce = false

    init(refs: [String]) {
        self.refs = refs
    }

    /// The sheet with given data (the gallery).
    init(staged entries: [ArchiveEntry], landed: [String: Workspace], deleteBranch: Bool, force: Bool = false) {
        refs = entries.map(\.ref)
        let m = AppModel(settings: AppSettings(store: MemoryStore()))
        _stagedModel = State(initialValue: ArchiveManyModel(model: m, staged: entries, landed: landed, deleteBranch: deleteBranch, force: force))
    }

    var body: some View {
        if let a = stagedModel ?? liveModel {
            content(a)
        } else {
            Color.clear.frame(width: 1, height: 1).onAppear { liveModel = ArchiveManyModel(model: model, refs: refs) }
        }
    }

    private func content(_ state: ArchiveManyModel) -> some View {
        @Bindable var a = state
        return VStack(alignment: .leading, spacing: Space.s4) {
            Self.title(a.entries.count).font(.style(.title))
            Text("Each as if archived alone: agents and terminals stop, teardown runs, the worktrees go and free their ports. The conversations stay.",
                 comment: "Archive N sheet")
                .foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(a.entries, id: \.ref) { e in block(e, a) }
                    if a.entries.contains(where: { $0.checks == nil }), a.refusal == nil { ProgressView().controlSize(.small) }
                    if let refusal = a.refusal { RefusalList(refusals: ["": refusal]) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxHeight: 360)
            .fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 10) {
                if a.hasBranches {
                    Toggle(isOn: $a.deleteBranch) {
                        var runs = TextRuns()
                        runs.add(String(localized: "Delete the branches sulky created that landed", comment: "Archive N sheet: the checkbox") + " ", Palette.ink)
                        runs.add(a.branchNote, Palette.dim, font: .style(.meta))
                        runs.add(a.branches.joined(separator: ", "), Palette.dim, font: .style(.code))
                        return runs.text
                    }
                }
                if a.forceable || a.force {
                    Toggle(isOn: $a.force) {
                        TextRuns()
                            .adding(String(localized: "Force", comment: "Archive sheet: the checkbox"), Palette.ink)
                            .adding(" " + a.forceConsequence, Palette.dim, font: .style(.meta))
                            .text
                    }
                }
            }
            .toggleStyle(.checkbox)
            HStack {
                Text(verbatim: a.stayNote).font(.style(.meta)).foregroundStyle(Palette.dim)
                    .lineLimit(2).fixedSize(horizontal: false, vertical: true)
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                Button { if a.force, a.forceable { confirmForce = true } else { run(a) } } label: { Self.button(a.buttonCount) }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!a.canArchive)
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 600)
        .task(id: a.toggles) { await a.check() }
        .task { await a.load() }
        .alert(Text("Archive \(a.buttonCount) workspaces with Force?", comment: "Archive N sheet: the confirmation of Force"), isPresented: $confirmForce) {
            Button(role: .cancel) {} label: { Text("Cancel", comment: "Button") }
            Button(role: .destructive) { run(a) } label: { Self.button(a.buttonCount) }
        } message: {
            Text(verbatim: a.forceConsequence.prefix(1).uppercased() + a.forceConsequence.dropFirst() + ". " + String(localized: "This cannot be undone.", comment: "Archive sheet: Force"))
        }
    }

    /// One workspace: its title and its checks.
    private func block(_ e: ArchiveEntry, _ a: ArchiveManyModel) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: e.title).fontWeight(.medium)
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(a.lines(e).enumerated()), id: \.offset) { _, line in ArchiveLineRow(line: line) }
            }
            .padding(.leading, 12)
        }
        .accessibilityElement(children: .combine)
    }

    /// “Archive 3 Workspaces?”.
    static func title(_ n: Int) -> Text {
        n == 1 ? Text("Archive 1 Workspace?", comment: "Archive N sheet: title") : Text("Archive \(n) Workspaces?", comment: "Archive N sheet: title")
    }

    /// “Archive 2 Workspaces”.
    static func button(_ n: Int) -> Text {
        switch n {
        case 0: Text("Archive", comment: "Archive sheet: the button")
        case 1: Text("Archive 1 Workspace", comment: "Archive N sheet: the button")
        default: Text("Archive \(n) Workspaces", comment: "Archive N sheet: the button")
        }
    }

    private func run(_ a: ArchiveManyModel) {
        Task { if await a.archive() { dismiss() } }
    }
}

/// The detail while several workspaces are selected in the tree: how
/// many, their titles, Archive N… for the live ones and Purge N
/// Histories… for the archived ones.
struct MultiSelectionPlaceholder: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        let count = model.multi.rows.count
        let archivable = model.multiWorkspaces.count
        let purgeable = model.multi.archivedIDs.count
        let kind = model.multi.kind
        let titles = model.multi.rows.map { row -> String in
            guard case .archived(let id) = row else {
                if case .workspace(let ref) = row { return model.title(of: ref) }
                return ""
            }
            // Beside live ones, an archived row says so.
            let title = model.archivedWorkspace(id)?.displayTitle ?? id
            return kind == .mixed ? String(localized: "\(title) (archived)", comment: "Detail while several workspaces are selected: an archived one among live ones") : title
        }
        VStack(spacing: Space.s3) {
            Group {
                if kind == .archived {
                    Text("\(count) archived workspaces selected", comment: "Detail while several archived workspaces are selected in the tree")
                } else {
                    Text("\(count) workspaces selected", comment: "Detail while several workspaces are selected in the tree")
                }
            }
            .font(.style(.display)).foregroundStyle(Palette.ink)
            Text(verbatim: titles.joined(separator: " · "))
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .multilineTextAlignment(.center)
            HStack(spacing: Space.s2) {
                if archivable > 0 {
                    Button { model.askArchiveMany() } label: {
                        HStack(spacing: 5) {
                            Self.archiveTitle(archivable)
                            Text(verbatim: AppCommand.command(.archive).shortcut?.display ?? "").foregroundStyle(Palette.dim)
                        }
                    }
                    .controlSize(.large)
                    .disabled(!model.isOnline)
                }
                if purgeable > 0 {
                    Button(role: .destructive) { model.askPurgeMany() } label: { PurgeManySheet.menuTitle(purgeable) }
                        .controlSize(.large)
                        .disabled(model.multiPurgeable.isEmpty)
                        .accessibilityIdentifier("multi.purge")
                }
            }
            .padding(.top, Space.s1)
        }
        .font(.style(.body))
        .frame(maxWidth: 480)
        .padding(Space.s6)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: .contain)
    }

    /// “Archive 3 Workspaces…”.
    static func archiveTitle(_ n: Int) -> Text {
        n == 1 ? Text("Archive 1 Workspace…", comment: "Menu and placeholder: Archive N, one") : Text("Archive \(n) Workspaces…", comment: "Menu and placeholder: Archive N")
    }
}
