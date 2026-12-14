import Foundation
import SulkyKit

/// The tree's wording (the tree itself: SulkyKit, Core/FileTree.swift).
extension FileTree {
    /// “also cart-tax”: another workspace changes the same file.
    func also(_ n: Node) -> String? {
        guard !n.dir else { return nil }
        let others = conflicts.filter { ($0.repo == n.repo.repoId || $0.repo.isEmpty) && $0.files.contains(n.path) }
        guard !others.isEmpty else { return nil }
        return String(localized: "also \(others.map { shortName($0.with) }.joined(separator: ", "))", comment: "File tree: another workspace changes this file")
    }

    /// “no git”, the diff's error, “3 changed” or “no changes”.
    func rootNote(_ repo: WorkspaceRepo) -> String {
        if noGit(repo) { return String(localized: "no git", comment: "File tree: a folder without git") }
        if let d = diff(repo), !d.error.isEmpty { return d.error }
        let c = changed(repo).count
        if diffs.isEmpty { return "" }
        return c == 0 ? String(localized: "no changes", comment: "Inspector: a repo without changes")
            : String(localized: "\(c) changed", comment: "File tree: changed files in a repo")
    }
}
