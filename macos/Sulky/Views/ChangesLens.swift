import SulkyKit
import SwiftUI

/// The files sidebar's Changes lens: git per repo. Its head
/// (`RepoStatus`): the branch, base, origin, pull request, Commit… and
/// Push; then Not committed (the diff's files that differ from the last
/// commit, with git's letter, +/− against the base and the eye when the
/// agent read it). A repo without changes is one line. Under a draggable
/// split, History: the branch's commits as a graph (GitHistorySection.swift).
/// FilesSidebar draws the lens picker above it and the foot below.
struct ChangesLens: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    var body: some View {
        let diffs = model.diff(for: row.ref)
        let repos = ChangesRepo.list(repos: row.workspace.repos, diffs: diffs)
        let acts = repos.firstIndex(where: \.hasChanges) ?? 0
        let editing = model.editingNow
        let items = Self.items(repos)
        HistorySplit(row: row) {
            LensList(items: items, label: Text("Changes of \(row.workspace.displayTitle)", comment: "Changes lens for VoiceOver")) {
                ForEach(Array(repos.enumerated()), id: \.element.id) { i, repo in
                    RepoStatus(model: model, row: row, repo: repo, actions: i == acts, first: i == 0)
                    if repo.hasChanges { sections(repo, editing: editing) }
                }
            }
        }
    }

    /// The rows the keys move over, in their order: Not committed.
    /// History's rows have keys of their own.
    static func items(_ repos: [ChangesRepo]) -> [LensItem] {
        repos.filter(\.hasChanges).flatMap { r in
            r.uncommitted.map { LensItem.file(r.repo, $0.path, patch: true, section: "u") }
        }
    }

    @ViewBuilder private func sections(_ repo: ChangesRepo, editing: Set<String>) -> some View {
        LensSectionHead(title: String(localized: "Not committed", comment: "Changes lens: the files that differ from the last commit"),
                        trailing: repo.uncommitted.isEmpty ? String(localized: "nothing", comment: "Changes lens: nothing in a section")
                            : String(localized: "\(repo.uncommitted.count) files", comment: "Inspector: number of changed files"))
        ForEach(repo.uncommitted, id: \.path) { f in
            fileRow(repo, f, editing: editing)
        }
    }

    /// A file: doc, name and folder, the eye when the agent read it, the
    /// green dot while it edits it, +/− and git's letter; struck through
    /// when deleted; a copy_files file says it is never committed.
    private func fileRow(_ repo: ChangesRepo, _ f: FileStat, editing: Set<String>) -> some View {
        let files = model.files
        let item = LensItem.file(repo.repo, f.path, patch: true, section: "u")
        let seen = files.seen(FileTree.key(repo.repo.path, f.path))
        let abs = (repo.repo.path as NSString).appendingPathComponent(f.path)
        let now = editing.contains(abs) || editing.contains(f.path)
        let copied = repo.copied.contains(f.path)
        return LensRow(model: model, item: item, voice: Self.voice(f, seen: seen, editing: now)) {
            Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            LensFileName(path: f.path, deleted: f.status == "D")
            Spacer(minLength: 6)
            HStack(spacing: 6) {
                if now { Dot(color: Palette.green) }
                if let seen { ReadMark(stale: seen.stale) }
                if copied {
                    Text("never committed", comment: "Inspector: a copy_files file").font(.style(.meta)).foregroundStyle(Palette.dim)
                } else {
                    LineCounts(stat: f)
                }
            }
            Text(verbatim: f.status).font(.style(.meta)).foregroundStyle(Palette.dim).frame(minWidth: 10, alignment: .trailing)
        }
        .help(f.oldPath.isEmpty ? Text(verbatim: f.path) : Text("renamed from \(f.oldPath)", comment: "File tree tooltip"))
    }

    /// “tax.ts in src/cart, modified, 12 added, 3 removed, in the agent's context”.
    static func voice(_ f: FileStat, seen: SeenFile?, editing: Bool) -> String {
        var parts = [(f.path as NSString).lastPathComponent]
        let dir = (f.path as NSString).deletingLastPathComponent
        if !dir.isEmpty { parts[0] += " " + String(localized: "in \(dir)", comment: "File tree for VoiceOver: the folder of a file") }
        if let w = FileTreeView.letterWord(f.status) { parts.append(w) }
        if f.added > 0 { parts.append(String(localized: "\(f.added) added", comment: "Header chip for VoiceOver")) }
        if f.deleted > 0 { parts.append(String(localized: "\(f.deleted) removed", comment: "Header chip for VoiceOver")) }
        if editing { parts.append(String(localized: "the agent is editing it now", comment: "Changes lens for VoiceOver")) }
        if let seen {
            parts.append(seen.stale ? String(localized: "changed since the agent last saw it", comment: "File tree for VoiceOver")
                                    : String(localized: "in the agent's context", comment: "File tree for VoiceOver"))
        }
        return parts.joined(separator: ", ")
    }
}
