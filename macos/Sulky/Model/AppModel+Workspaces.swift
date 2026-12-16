import AppKit
import SulkyKit
import SwiftUI

/// Workspaces and projects: choosing, creating, renaming, setup, start
/// defaults, the editor, terminals and the dev server.
extension AppModel {
    /// The person chose a row (a click or ↩, the palette, a notification,
    /// the menu bar): New workspace makes way, its draft kept.
    func choose(_ item: SidebarItem?) {
        endCreating()
        selection = item
    }

    /// `workspace.rename`: the person's title; "" gives the title back to
    /// the agent. Folder and branch keep the short name.
    @discardableResult
    func rename(ref: String, title: String) async -> Bool {
        let t = title.trimmingCharacters(in: .whitespacesAndNewlines)
        let old = self.title(of: ref)
        renamingRef = nil
        guard t != old || t.isEmpty else { return true }
        let done = t.isEmpty ? String(localized: "\(old) follows the agent's title again", comment: "Result line: the person's title dropped")
            : String(localized: "renamed \(old) to \(t)", comment: "Result line: a workspace's new title")
        return await perform(SulkyMethods.workspaceRename, WorkspaceRenameParams(workspace: ref, title: t), done: done) != nil
    }

    /// Rerun Setup, Retry: `workspace.setup` reruns a failed setup, or
    /// starts again a held start that could not start (`start_failed`).
    func retrySetup(ref: String) async {
        let start = row(for: ref)?.workspace.startFailed == true
        await perform(SulkyMethods.workspaceSetup, WorkspaceRef(workspace: ref),
                      done: start ? String(localized: "starting the agent again", comment: "Result line: Retry after a held start failed") : String(localized: "setup started"))
    }

    /// Workspace › Rename…, the sidebar's menu: the selected workspace's
    /// title becomes a field in the header.
    func beginRename(ref: String) {
        // The field is in the session's header, which New workspace hides:
        // renaming is a choice of that workspace.
        endCreating()
        if selection != .entry(ref) {
            view = .inbox
            selection = .entry(ref)
        }
        renamingRef = ref
    }

    /// Prefills the composer of a workspace's session and shows it (Tell
    /// cart-tax…, Ask the Agent About This File…); nothing is sent.
    func prefillComposer(ref: String, text: String = "", attach: String? = nil) {
        view = .inbox
        endCreating()
        if selection != .entry(ref) { selection = .entry(ref) }
        openWindow?()
        Task {
            // The composer of another workspace makes way first.
            try? await Task.sleep(for: .milliseconds(150))
            NotificationCenter.default.post(name: .prefillComposer, object: nil, userInfo: ["text": text, "attach": attach ?? ""])
        }
    }

    /// Brings the main window forward unless it is the key window already
    /// (⌘1–⌘4 from the Usage or a Diff window).
    func bringMainForward() {
        // No window at all (all closed): open the main one again.
        if let key = NSApp.keyWindow, key.identifier?.rawValue.hasPrefix("main") == true { return }
        openWindow?()
    }

    /// New Workspace: `workspace.create`, then `session.start` with the
    /// sheet's choice and `after_setup`: while setup runs the daemon holds
    /// the start (also across a restart, and after a failed setup until a
    /// rerun succeeds) and the workspace shows `start_pending`.
    func createWorkspace(project: String, name: String, start: SessionStartParams?) async -> Bool {
        guard let ws = await perform(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: project, name: name)) else { return false }
        if var p = start {
            p.workspace = ws.ref
            p.afterSetup = true
            // A refusal (a missing key) shows instead; the workspace stays.
            if let s = await perform(SulkyMethods.sessionStart, p) {
                show(ok: true, s.id.isEmpty ? String(localized: "created \(ws.ref) – the agent starts when setup is ready", comment: "Result line")
                                            : String(localized: "started the agent in \(ws.ref)"))
            }
        } else {
            show(ok: true, String(localized: "created \(ws.ref)"))
        }
        view = .inbox
        choose(.entry(ws.ref))
        return true
    }

    /// New Project: `project.add`, then `project.check` for the result line.
    /// Nil when it worked, else the daemon's refusal.
    func addProject(_ params: ProjectAddParams) async -> (Project?, String?) {
        let p: Project
        do {
            p = try await client.call(SulkyMethods.projectAdd, params)
        } catch {
            return (nil, SulkyError(error).description)
        }
        let findings = (try? await client.call(SulkyMethods.projectCheck, WorkspaceRef(workspace: p.id))) ?? []
        let found = findings.filter { $0.level == CheckStatus.ok }.map(\.repo)
        if let m = findings.first(where: { $0.level == CheckStatus.warn && $0.msg?.id == "repo_no_commits" })?.msg {
            // A repo without a commit: a warning beats “AGENTS.md found”.
            let repo = repoShortName(m.args["repo"] ?? "")
            show(warning: String(localized: "added project \(p.id) – \(repo) has no commits yet: workspaces work direct until its first commit",
                                 comment: "Result line: a project was added whose repo has no commit; the id, the repo's name"))
        } else if !found.isEmpty {
            show(ok: true, String(localized: "added project \(p.id) – AGENTS.md found in \(found.formatted(.list(type: .and)))", comment: "Result line"))
        } else if let f = findings.first(where: { $0.level != CheckStatus.ok }) {
            show(ok: true, String(localized: "added project \(p.id) – \(f.repo): \(f.message)", comment: "Result line"))
        } else {
            show(ok: true, String(localized: "added project \(p.id)", comment: "Result line"))
        }
        return (p, nil)
    }

    /// Loads what prefills a start in `project`: its keys and what its
    /// harness offers.
    func loadStartDefaults(project: String) async {
        if let c = try? await client.call(SulkyMethods.projectConfig, ProjectRef(project: project)) {
            projectConfigs[project] = c
            await loadOptions(harness: c.harness)
        }
    }

    /// What `harness` offers: the list holds it from the harness's newest
    /// session; one that had none when the list came (no session had run)
    /// asks the daemon again.
    func loadOptions(harness: String) async {
        guard !harness.isEmpty, harnessOptions[harness] == nil else { return }
        await refreshHarnesses()
    }

    /// Terminal.app on one of the workspace's daemon terminals.
    func openTerminal(ref: String, name: String = "shell") {
        DaemonService.openWorkspaceTerminal(ref: ref, name: name, sulkyHome: settings.sulkyHome,
                                            external: settings.useExternalDaemon, sshHost: settings.useExternalDaemon ? settings.sshHost : "")
    }

    /// r / ⌃⌘R: starts the dev server, or stops it while it runs.
    func toggleDevServer() {
        guard let row = selectedRow else { return }
        let running = row.terminals.contains { $0.name == "run" && $0.running }
        Task {
            await perform(SulkyMethods.workspaceRun, WorkspaceRunParams(workspace: row.ref, stop: running),
                          done: running ? String(localized: "dev server stopped", comment: "Result line") : String(localized: "dev server started", comment: "Result line"))
        }
    }
}
