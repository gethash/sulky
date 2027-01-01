import Foundation
import SulkyKit

/// Open in <editor>: the daemon finds the editors and builds the command
/// (`config.editor`, `workspace.open`); the app only runs it, and offers it
/// only where it can work (`EditorAction`). With a daemon on another machine
/// the editor is one on this Mac that opens the files over ssh (board 523):
/// the bundled sulky's `editor argv --remote` finds it and builds the
/// command, the app runs that.
extension AppModel {
    /// The daemon runs on another machine: its files are not on this Mac, so
    /// an editor found on that machine cannot open them. Until its machine
    /// is known it counts as remote (never a button that fails).
    var editorRemote: Bool { !filesAreLocal }

    /// The ssh alias the files are reached through: only the app's own
    /// connection gives one.
    var editorSSHHost: String? { settings.tunnel ? settings.sshHost : nil }

    /// `[editor] remote` as the daemon has it: `auto`, `off` or an editor id.
    var remoteEditorPref: String {
        let r = editorConfig?.remote ?? ""
        return r.isEmpty ? "auto" : r
    }

    /// What Open in <editor> may do and say now.
    var editorAction: EditorAction {
        EditorAction(config: editorConfig, legacy: editorLegacy, remote: editorRemote,
                     remoteEditor: remoteEditorProbes[remoteEditorPref], host: editorSSHHost)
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
            if editorRemote { await probeRemoteEditor(remoteEditorPref) }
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

    /// Settings › Daemon with a daemon elsewhere: sets `[editor] remote`
    /// (`auto`, `off` or an editor's id).
    func setRemoteEditor(_ pref: String) async {
        guard let c = await perform(SulkyMethods.configSetEditor, EditorPatch(remote: pref)) else { return }
        editorConfig = c
        editorLegacy = false
        await probeRemoteEditor(remoteEditorPref)
    }

    /// Asks the bundled sulky what `pref` (`auto`, an editor id) opens on
    /// this Mac for the daemon's files, and keeps the answer. `off` is no
    /// question: nothing opens. Without the app's own ssh connection there
    /// is no host to name.
    @discardableResult
    func probeRemoteEditor(_ pref: String) async -> RemoteEditorCommand.Outcome? {
        guard let host = editorSSHHost, pref != "off" else {
            remoteEditorProbes[pref] = nil
            return nil
        }
        let args = RemoteEditorCommand.arguments(host: host, pref: pref, folder: "/")
        let helper = DaemonService.helperURL.path
        guard FileManager.default.isExecutableFile(atPath: helper) else { return nil }
        let out = await Task.detached { DaemonService.run(helper, args, timeout: 10) }.value
        let outcome = RemoteEditorCommand.parse(status: out.status, output: out.output)
        if remoteEditorProbes[pref] != outcome { remoteEditorProbes[pref] = outcome }
        return outcome
    }

    /// Settings › Daemon's pop-up: every editor with a remote form asked
    /// once, with Automatic, so the items say which work here and why not.
    func probeRemoteEditors() async {
        guard let c = editorConfig else { return }
        let prefs = ["auto"] + c.known.filter(\.remote).map(\.id)
        // Each answer lands as it comes; the processes are quick (a few stats).
        for pref in prefs { await probeRemoteEditor(pref) }
    }

    /// ⌘O and the buttons: the workspace (at a file and line) in the editor.
    func openInEditor(ref: String, repo: String = "", path: String = "", line: Int = 0) async {
        guard editorAction.usable else { return }
        if editorRemote {
            await openInRemoteEditor(ref: ref, repo: repo, path: path, line: line)
            return
        }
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
        if editorRemote {
            let folder = (file as NSString).deletingLastPathComponent
            await runRemoteEditor(folder: folder.isEmpty ? "/" : folder, file: file, line: 0)
            return
        }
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

    /// Open in <editor> on the daemon's machine: the daemon says what to
    /// open (`workspace.open` with `remote`, no editor of its own), the
    /// bundled sulky says which editor here opens it and how.
    private func openInRemoteEditor(ref: String, repo: String, path: String, line: Int) async {
        guard let r = await perform(SulkyMethods.workspaceOpen, WorkspaceOpenParams(workspace: ref, repo: repo, path: path, line: line, remote: true)) else { return }
        await runRemoteEditor(folder: r.target, file: r.file, line: r.line, folders: r.folders, codeWorkspace: r.codeWorkspace)
    }

    private func runRemoteEditor(folder: String, file: String, line: Int, folders: [String] = [], codeWorkspace: String = "") async {
        guard let host = editorSSHHost else { return }
        let args = RemoteEditorCommand.arguments(host: host, pref: remoteEditorPref, folders: folders, codeWorkspace: codeWorkspace,
                                                 folder: folder, file: file, line: line)
        let helper = DaemonService.helperURL.path
        let out = await Task.detached { DaemonService.run(helper, args, timeout: 10) }.value
        switch RemoteEditorCommand.parse(status: out.status, output: out.output) {
        case .resolved(let r):
            do {
                try await DaemonService.openInEditor(argv: r.argv, name: String(localized: "\(r.editor) on \(host)", comment: "Open in …: an editor on this Mac that opens the daemon's files over ssh, e.g. “VS Code on devbox”"))
            } catch {
                show(ok: false, error.localizedDescription)
            }
        case .unavailable(let reason):
            // The editor went away since the last look: the items follow.
            await probeRemoteEditor(remoteEditorPref)
            show(ok: false, reason)
        }
    }
}

extension EditorAction {
    /// The editor's name for “Open in %@”, in the app's language: the name,
    /// or “VS Code on devbox” for an editor here that opens the daemon's
    /// files over ssh (board 523). Core's `titleName` stays without words.
    var shownName: String? {
        guard titleName != nil else { return nil }
        guard let host = onHost else { return name }
        return String(localized: "\(name) on \(host)", comment: "Open in …: an editor on this Mac that opens the daemon's files over ssh, e.g. “VS Code on devbox”")
    }
}
