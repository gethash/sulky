import Foundation
import SulkyKit

/// A row of the Changes or Agent lens that the keys move over: the tab it
/// opens and, for a file, the reference ⌥↩ adds to the prompt.
struct LensItem: Identifiable, Equatable {
    let id: String
    let tab: FileTab
    var reference: FileReference?

    /// A file's row: its preview (or, `patch`, its patch against the base).
    static func file(_ repo: WorkspaceRepo, _ path: String, patch: Bool, section: String) -> LensItem {
        LensItem(id: section + "\u{0}" + FileTree.key(repo.path, path),
                 tab: patch ? .filePatch(repo: repo.path, path: path) : .file(repo: repo.path, path: path),
                 reference: FileReference(repo: FileBrowsing.refName(repo), path: path))
    }

    /// A row of History (its id is the row's): a commit or a file of an
    /// opened commit opens the commit's tab; the file's row adds its
    /// reference to the prompt (⌥↩).
    static func history(_ row: GitHistoryRow, repo: WorkspaceRepo) -> LensItem {
        let sha = row.sha ?? ""
        if case .file(_, let f) = row.kind {
            return LensItem(id: row.id, tab: .commit(repo: repo.path, sha: sha), reference: FileReference(repo: FileBrowsing.refName(repo), path: f.path))
        }
        return LensItem(id: row.id, tab: .commit(repo: repo.path, sha: sha))
    }

    /// The row's file on disk for Quick Look (Space); nil for a commit,
    /// and for a daemon on another Mac (its paths are not this one's).
    func quickLookURL(remote: Bool) -> URL? {
        guard !remote, let path = tab.path, tab.repo.hasPrefix("/") else { return nil }
        return URL(fileURLWithPath: (tab.repo as NSString).appendingPathComponent(path))
    }

    /// The row after or before `id` (↑↓); the first or last when none is
    /// selected; nil without rows.
    static func step(_ items: [LensItem], from id: String?, by d: Int) -> LensItem? {
        guard !items.isEmpty else { return nil }
        guard let id, let i = items.firstIndex(where: { $0.id == id }) else { return d > 0 ? items.first : items.last }
        return items[min(max(i + d, 0), items.count - 1)]
    }
}
