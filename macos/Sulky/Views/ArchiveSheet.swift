import SulkyKit
import SwiftUI

/// Archive (⌘⌫ on a workspace, Workspace › Archive…): every
/// check before you press Archive, from `workspace.archive_check` (the dry
/// run), each a 6 pt dot and the daemon's words. Delete branch is offered
/// as safe where the branch landed; Force is a separate checkbox with its
/// consequence spelled out, and asks once more. Nothing destructive
/// without you. The state is an `ArchiveModel`.
struct ArchiveSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let ref: String
    /// The gallery's state; the app's lives on the model.
    @State private var stagedModel: ArchiveModel?
    @State private var confirmForce = false

    init(ref: String) {
        self.ref = ref
    }

    /// The sheet with given data (the gallery).
    init(staged ref: String, checks: [ArchiveCheck], landed: Workspace?, ports: DaemonConfig?, deleteBranch: Bool) {
        self.ref = ref
        let m = AppModel(settings: AppSettings(store: MemoryStore()))
        _stagedModel = State(initialValue: ArchiveModel(model: m, staged: ref, checks: checks, landed: landed, ports: ports, deleteBranch: deleteBranch))
    }

    private var archive: ArchiveModel { stagedModel ?? model.archiveModel(for: ref) }

    var body: some View {
        @Bindable var a = archive
        let row = model.row(for: ref)
        let name = row?.workspace.displayTitle ?? shortName(ref)
        let folder = row?.workspace.isMain == true
        VStack(alignment: .leading, spacing: Space.s4) {
            if folder {
                Text("Clear the folder conversation?", comment: "Archive sheet: title for main, the project folder").font(.style(.title))
            } else {
                Text("Archive \(name)?", comment: "Archive sheet: title").font(.style(.title))
            }
            (stagedModel == nil ? a.consequenceRuns : ArchiveModel.consequence(row: row, teardown: false, ports: a.ports)).text
                .fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 10) {
                if a.checks != nil {
                    ForEach(Array(ArchiveModel.lines(a.checks ?? [], keepsFolders: row?.workspace.keepsFolders ?? false).enumerated()), id: \.offset) { _, line in ArchiveLineRow(line: line) }
                } else if a.refusal == nil {
                    ProgressView().controlSize(.small)
                }
                if let refusal = a.refusal { RefusalList(refusals: ["": refusal]) }
            }
            .accessibilityElement(children: .combine)
            VStack(alignment: .leading, spacing: 10) {
                if a.hasBranches {
                    Toggle(isOn: $a.deleteBranch) { branchLabel }
                }
                if !a.forceable.isEmpty || a.force {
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
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                Button { if a.force { confirmForce = true } else { run() } } label: {
                    if folder {
                        Text("Clear Conversation", comment: "Archive sheet: the button for main, the project folder")
                    } else {
                        Text("Archive", comment: "Archive sheet: the button")
                    }
                }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!a.canArchive)
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 540)
        .task(id: a.toggles) { await archive.check() }
        .task { await archive.load() }
        .onDisappear { if stagedModel == nil { model.dropArchiveModel(ref) } }
        .alert(Text("Archive \(name) with Force?", comment: "Archive sheet: the confirmation of Force"), isPresented: $confirmForce) {
            Button(role: .cancel) {} label: { Text("Cancel", comment: "Button") }
            Button(role: .destructive) { run() } label: { Text("Archive", comment: "Archive sheet: the button") }
        } message: {
            Text(verbatim: a.forceConsequence.prefix(1).uppercased() + a.forceConsequence.dropFirst() + ". " + String(localized: "This cannot be undone.", comment: "Archive sheet: Force"))
        }
    }

    /// “Delete branch sulky/coupon-api landed in PR #41 – safe”, or “– not
    /// merged, needs Force”.
    private var branchLabel: Text {
        var runs = TextRuns()
        runs.add(String(localized: "Delete branch", comment: "Archive sheet: the checkbox") + " ", Palette.ink)
        runs.add(archive.branches.joined(separator: ", "), Palette.ink, font: .style(.code))
        runs.add(" " + archive.branchNote, Palette.dim, font: .style(.meta))
        return runs.text
    }

    /// “web” from “shop/web”.
    static func repoName(_ id: String) -> String { ArchiveModel.repoName(id) }

    /// Where a branch landed (`WorkspaceRepo.landed_by`).
    static func landedPhrase(_ r: WorkspaceRepo) -> String { ArchiveModel.landedPhrase(r) }

    private func run() {
        Task { if await archive.archive() { dismiss() } }
    }
}

/// One check of an Archive sheet: a 6 pt dot and the words.
struct ArchiveLineRow: View {
    let line: ArchiveModel.Line

    var body: some View {
        HStack(alignment: .top, spacing: Space.s2) {
            // Centered on the first line, as dots sit everywhere.
            Dot(color: line.color).padding(.top, (TypeStyle.body.lineHeight - Layout.smallDot) / 2)
            Text(verbatim: line.text).fixedSize(horizontal: false, vertical: true)
        }
    }
}
