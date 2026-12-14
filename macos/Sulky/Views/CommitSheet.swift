import SulkyKit
import SwiftUI

/// Commit a workspace's repos with one message (CommitSheet
/// README): the message, the files per repo with +/−, copy_files struck
/// through as never committed, and the exact Assisted-by lines. Opens with
/// `workspace.commit_check` (nothing changes), commits with
/// `workspace.commit`, Commit and Push pushes after (`workspace.push`).
/// The state is a `CommitModel`.
struct CommitSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let ref: String
    /// The gallery's state; the app's lives on the model.
    @State private var stagedModel: CommitModel?
    /// The file list's own height: the sheet sizes to it, up to `maxList`,
    /// then the list scrolls.
    @State private var listHeight: CGFloat = 80
    private let maxList: CGFloat = 240

    init(ref: String) {
        self.ref = ref
    }

    /// The sheet with a given dry run and diff (the gallery).
    init(staged ref: String, message: String, preview: WorkspaceCommitResult, stats: [RepoDiff], trailers: Bool = true) {
        self.ref = ref
        let m = AppModel(settings: AppSettings(store: MemoryStore()))
        _stagedModel = State(initialValue: CommitModel(model: m, staged: ref, message: message, preview: preview, stats: stats, trailers: trailers))
    }

    private var commit: CommitModel { stagedModel ?? model.commitModel(for: ref) }

    var body: some View {
        @Bindable var c = commit
        VStack(alignment: .leading, spacing: Space.s3) {
            Text("Commit \(model.title(of: ref))", comment: "Commit sheet: title").font(.style(.title))
                .accessibilityAddTraits(.isHeader)
            VStack(alignment: .leading, spacing: 6) {
                // The trailer is part of the message you see, under
                // what you write – what you commit is what is shown.
                VStack(alignment: .leading, spacing: 0) {
                    TextEditor(text: $c.message)
                        .font(.style(.body))
                        .frame(height: 52)
                        .scrollContentBackground(.hidden)
                        .accessibilityLabel(Text("Commit message", comment: "Commit sheet for VoiceOver"))
                    if !c.shownTrailers.isEmpty {
                        VStack(alignment: .leading, spacing: 2) {
                            ForEach(c.shownTrailers, id: \.self) { t in
                                Text(verbatim: t).font(.style(.code)).foregroundStyle(Palette.dim).textSelection(.enabled)
                            }
                        }
                        .padding(.horizontal, 5)
                        .padding(.top, Space.s2)
                        .padding(.bottom, 2)
                        .accessibilityElement(children: .combine)
                        .accessibilityLabel(Text("Trailers: \(c.shownTrailers.joined(separator: ", "))", comment: "Commit sheet for VoiceOver: the lines added to the message"))
                    }
                }
                .padding(.horizontal, 5)
                .padding(.vertical, 6)
                .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.row))
                .overlay(RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
                Text(c.shownTrailers.isEmpty ? String(localized: "The first line is the subject.", comment: "Commit sheet")
                     : String(localized: "The first line is the subject; the trailer is part of the message you see.", comment: "Commit sheet: with Assisted-by lines"))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let preview = c.preview {
                        files(preview)
                        Toggle(isOn: $c.trailers) {
                            HStack(alignment: .firstTextBaseline, spacing: 6) {
                                Text("Note agents in commits", comment: "Settings › Projects, New Project, commit sheet: commit_trailer")
                                Text(verbatim: trailerNote(preview, c)).font(.style(.meta)).foregroundStyle(Palette.dim)
                            }
                        }
                        .toggleStyle(.checkbox)
                        .padding(.top, Space.s3)
                        .disabled(preview.trailers.isEmpty)
                        .accessibilityIdentifier("commit.trailers")
                    } else {
                        ProgressView().controlSize(.small)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { listHeight = $0 }
            }
            .frame(height: min(max(listHeight, 24), maxList))
            .scrollBounceBehavior(.basedOnSize)
            HStack(spacing: Space.s2) {
                if c.filesChanged {
                    HStack(spacing: Space.s2) {
                        Dot(color: Palette.yellow)
                        Text("The files changed – check them and commit again.", comment: "Commit sheet: the dry run differs from the click")
                            .foregroundStyle(Palette.ink)
                    }
                    .font(.style(.meta))
                    .accessibilityElement(children: .combine)
                }
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                Button { run(push: true) } label: { Text("Commit and Push", comment: "Commit sheet") }
                    .disabled(!c.canCommit)
                // The key in the button, as Send as One Prompt ⌘↩.
                Button { run(push: false) } label: {
                    HStack(spacing: 6) {
                        Text("Commit", comment: "Commit sheet")
                        Text(verbatim: "⌘↩").opacity(0.7)
                    }
                }
                    .keyboardShortcut(.return, modifiers: .command)
                    .buttonStyle(.borderedProminent)
                    .disabled(!c.canCommit)
                    .accessibilityIdentifier("commit.commit")
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 560)
        .task { await commit.load() }
        .onDisappear { if stagedModel == nil { model.dropCommitModel(ref) } }
    }

    /// “an Assisted-by line per agent · the project's setting”; when the
    /// switch differs from the project, it says this commit only.
    private func trailerNote(_ p: WorkspaceCommitResult, _ c: CommitModel) -> String {
        if p.trailers.isEmpty { return String(localized: "no agent worked here", comment: "Commit sheet: nothing to note") }
        let what = String(localized: "an Assisted-by line per agent", comment: "Commit sheet: what the switch adds")
        let whose = c.trailers == c.projectTrailers ? String(localized: "the project's setting", comment: "Commit sheet: the switch follows the project")
            : String(localized: "this commit only", comment: "Commit sheet: the switch differs from the project")
        return what + " · " + whose
    }

    /// The files per repo as key–value rows: path in SF Mono, +/− on the
    /// right; excluded copy_files struck through; a repo without changes
    /// in the daemon's words.
    @ViewBuilder private func files(_ p: WorkspaceCommitResult) -> some View {
        ForEach(p.commits, id: \.repo) { c in
            let name = repoShortName(c.repo)
            if c.files.isEmpty, c.excluded.isEmpty {
                fileRow(Text(verbatim: name).font(.style(.code)).foregroundStyle(Palette.dim)) {
                    Text(verbatim: c.skipped.isEmpty ? String(localized: "nothing to commit", comment: "Commit sheet") : c.skipped)
                        .foregroundStyle(Palette.dim)
                }
            }
            ForEach(c.files, id: \.self) { f in
                fileRow(Text(verbatim: "\(name)/\(f)").font(.style(.code)).foregroundStyle(Palette.ink)) {
                    if let s = commit.numstat(repo: c.repo, file: f) { CommitSheet.numbers(s) }
                }
            }
            ForEach(c.excluded, id: \.self) { f in
                fileRow(Text(verbatim: "\(name)/\(f)").font(.style(.code)).strikethrough().foregroundStyle(Palette.dim)) {
                    Text("copy_files, never committed", comment: "Commit sheet: an excluded file").foregroundStyle(Palette.dim)
                }
            }
        }
    }

    private func fileRow<V: View>(_ path: Text, @ViewBuilder value: () -> V) -> some View {
        HStack(spacing: 10) {
            path.lineLimit(1).truncationMode(.head)
            Spacer(minLength: 10)
            value().lineLimit(1)
        }
        .frame(minHeight: 24)
        .accessibilityElement(children: .combine)
    }

    static func numbers(_ f: FileStat) -> Text {
        var runs = TextRuns()
        if f.binary { runs.add(String(localized: "binary", comment: "Inspector"), Palette.dim) }
        if f.added > 0 { runs.add("+\(f.added)", Palette.add) }
        if f.added > 0, f.deleted > 0 { runs.add(" ", Palette.dim) }
        if f.deleted > 0 { runs.add("−\(f.deleted)", Palette.del) }
        return runs.text.monospacedDigit()
    }

    private func run(push: Bool) {
        Task { if await commit.commit(push: push) { dismiss() } }
    }
}
