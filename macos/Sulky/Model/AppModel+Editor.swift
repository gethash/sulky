import Foundation
import SulkyKit

/// Open in <editor>: the daemon finds the editors and builds the command
/// (`config.editor`, `workspace.open`); the app only runs it, and offers it
/// only where it can work (`EditorAction`).
extension AppModel {
    /// The daemon runs on another machine: its files are not on this Mac, so
    /// no editor here can open them. Over SSH the daemon counts as remote
    /// until `system.check` names its host (never a button that fails).
    var editorRemote: Bool {
        guard settings.useExternalDaemon else { return false }
        if remoteHost != nil { return true }
        return !settings.sshHost.isEmpty && daemonSystem == nil
    }

    /// What Open in <editor> may do and say now.
    var editorAction: EditorAction {
        EditorAction(config: editorConfig, legacy: editorLegacy, remote: editorRemote)
    }

    /// Asks the daemon which editor opens files and which it found: on
    /// connect, when the app becomes active and after Settings changed
    /// something (a freshly installed editor shows up unasked).
    func refreshEditor() async {
        guard connection == .connected || connection == .connecting else { return }
        do {
            let c = try await client.call(SulkyMethods.configEditor)
            if editorConfig != c { editorConfig = c }
            if editorLegacy { editorLegacy = false }
        } catch {
            // An older daemon has no such method and opens VS Code only.
            if SulkyError(error).isDaemonOlder, !editorLegacy {
                editorConfig = nil
                editorLegacy = true
            }
        }
    }

    /// Settings › Daemon: sets `[editor] name` (“auto” or an editor's id).
    func setEditor(_ name: String) async {
        guard let c = await perform(SulkyMethods.configSetEditor, EditorPatch(name: name)) else { return }
        editorConfig = c
        editorLegacy = false
    }

    /// ⌘O and the buttons: the workspace (at a file and line) in the editor.
    func openInEditor(ref: String, repo: String = "", path: String = "", line: Int = 0) async {
        guard editorAction.usable else { return }
        guard let r = await perform(SulkyMethods.workspaceOpen, WorkspaceOpenParams(workspace: ref, repo: repo, path: path, line: line)) else { return }
        do {
            if !r.argv.isEmpty {
                try await DaemonService.openInEditor(argv: r.argv, name: r.editor)
            } else if let m = r.msg {
                // The editor went away since the last look: the items follow.
                await refreshEditor()
                show(ok: false, said(m, else: r.note))
            } else {
                // A daemon that answers with the folder only.
                try await DaemonService.openInVSCodeLegacy(target: r.target, file: r.file, line: r.line)
            }
        } catch {
            show(ok: false, error.localizedDescription)
        }
    }

    /// A file that is in no workspace (the plan the harness wrote): the
    /// resolved editor's command with the file, which the daemon cannot
    /// build for a path outside the worktrees.
    func openFileInEditor(_ file: String) async {
        guard editorAction.usable else { return }
        do {
            if let argv = EditorAction.argv(opening: file, with: editorConfig) {
                try await DaemonService.openInEditor(argv: argv, name: editorAction.name)
            } else if editorLegacy {
                try await DaemonService.openInVSCodeLegacy(target: file, file: nil, line: 0)
            }
        } catch {
            show(ok: false, error.localizedDescription)
        }
    }
}
