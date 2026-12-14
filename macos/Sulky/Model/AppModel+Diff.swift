import AppKit
import SulkyKit
import SwiftUI

/// The Diff window, Commit and Push: which workspace they act on and
/// opening them.
extension AppModel {
    /// Diff Both (Project › Git): both workspaces' Diff windows at the file.
    func diffBoth(_ pair: OverlapPair) {
        for ref in [pair.a, pair.b] {
            guard let repo = row(for: ref)?.workspace.repos.first(where: { $0.repoId == pair.repo }) else {
                showDiff(ref: ref)
                continue
            }
            showDiff(ref: ref, repo: repo, path: pair.file)
        }
    }

    /// Tell …: prefills a prompt to the other workspace naming this one's change.
    func tell(_ pair: OverlapPair) {
        prefillComposer(ref: pair.b, text: pair.tellText)
    }

    /// ⌘D: the Diff window of a workspace, at a file when given (a changed
    /// file shows its diff, another one a read-only preview).
    func showDiff(ref: String, repo: WorkspaceRepo? = nil, path: String? = nil) {
        let d = diffModel(for: ref)
        if let repo, let path {
            if d.diffs == nil {
                Task {
                    await d.load()
                    d.open(repo: repo, path: path)
                }
            } else {
                d.open(repo: repo, path: path)
            }
        }
        openDiffWindow?(ref)
    }

    /// The Diff window of a workspace on one turn (the transcript's divider).
    func openDiff(ref: String, turn seq: Int, file: String? = nil) {
        let d = diffModel(for: ref)
        openDiffWindow?(ref)
        d.pick(turn: seq)
        // At a file of the turn (EditPatch's Open in Diff, a TurnChanges
        // row): selected now, it stays selected when the turn's diff lands.
        if let file { d.select(file: file) }
    }

    /// Compare with Base or Compare with Upstream (History's menu): the
    /// Diff window on one commit against the base or the upstream.
    func compareCommit(ref: String, repo: WorkspaceRepo, sha: String, against: String) {
        let d = diffModel(for: ref)
        d.compare(DiffModel.CommitCompare(repo: repo, sha: sha, against: against))
        openDiffWindow?(ref)
    }

    /// Commit… (⇧⌘C): in the key Diff window, else in the main window.
    func showCommit(ref: String) {
        if let d = keyDiff, d.ref == ref { d.showCommit = true } else { commitRef = ref }
    }

    /// Push and Open Pull Requests… (⇧⌘P).
    func showPush(ref: String) {
        if let d = keyDiff, d.ref == ref { d.showPush = true } else { pushRef = ref }
    }

    /// The workspace Diff, Commit and Push act on: the key Diff window's,
    /// else the selected one.
    var actionRef: String? { keyDiff?.ref ?? selectedRef }

    /// Commit and push take any workspace with git: a worktree, a direct
    /// one or the project folder's own (the daemon never pushes the
    /// default branch).
    func canCommit(_ ref: String?) -> Bool {
        guard isOnline, let row = row(for: ref) else { return false }
        return row.workspace.hasGit
    }

    /// Copy Path (⌥⌘C): the file selected in the Diff window or in Files,
    /// else the workspace's folder; an archived workspace's id (Copy
    /// Reference).
    func copyPath() {
        if keyDiff == nil, actionRef == nil, let w = restorable {
            copyReference(w)
            return
        }
        var path: String?
        if let d = keyDiff, let p = d.selectedPath {
            path = (p.repoPath as NSString).appendingPathComponent(p.path)
        } else if fileTabInFront, let f = files.picked, f.ref == selectedRef {
            path = f.absolute
        } else {
            path = selectedRow?.workspace.path
        }
        guard let path, !path.isEmpty else { return }
        AppRuntime.pasteboard.clearContents()
        AppRuntime.pasteboard.setString(path, forType: .string)
        show(ok: true, String(localized: "copied \((path as NSString).abbreviatingWithTildeInPath)", comment: "Result line"))
    }
}
