import AppKit
import SulkyKit
import SwiftUI

/// The daemon: its lines in the sidebar and the menu bar, registering,
/// starting and restarting it, the CLI link, what keys cost.
extension AppModel {
    /// What API keys cost a project since Monday (`project.usage`), for
    /// Session Info; nil without such cost.
    func weekSpend(project: String) async -> String? {
        let start = Calendar.current.dateInterval(of: .weekOfYear, for: AppClock.now)?.start ?? AppClock.now
        if let staged = stagedUsage {
            return staged.projects.first { $0.id == project }.flatMap { cost($0.usage.week.filter { $0.authMode == "api_key" })?.text }
        }
        guard isOnline, let rows = try? await client.call(SulkyMethods.projectUsage, ProjectUsageParams(project: project, since: Int(start.timeIntervalSince1970 * 1000))).rows
        else { return nil }
        return cost(rows.filter { $0.authMode == "api_key" })?.text
    }

    /// The daemon line under the sidebar and in the menu bar extra.
    var daemonLine: String {
        switch connection {
        case .connected:
            let v = version?.daemon ?? ""
            let sessions = String(localized: "\(activeSessions) agents", comment: "Daemon line: agents running")
            return settings.useExternalDaemon
                ? String(localized: "daemon \(v) · \(sessions) · external")
                : String(localized: "daemon \(v) · \(sessions)")
        case .connecting: return String(localized: "connecting to the daemon…")
        // The sidebar's foot; the menu says it retries.
        case .offline: return String(localized: "daemon not reachable", comment: "Sidebar foot")
        case .mismatch(let d, let a) where daemonElsewhere:
            let host = remoteHost ?? settings.sshHost
            return d < a ? String(localized: "daemon on \(host) too old", comment: "Sidebar foot: a daemon on another machine speaks an older API")
                : String(localized: "daemon on \(host) too new", comment: "Sidebar foot: a daemon on another machine speaks a newer API")
        case .mismatch(let d, let a): return String(localized: "the daemon speaks API \(d), this app needs \(a)")
        }
    }

    var isOnline: Bool { connection == .connected }

    /// The daemon line at the sidebar's foot (SidebarFoot): “daemon 0.9.0”,
    /// or that it is not reachable and the app retries.
    var footDaemonLine: String {
        switch connection {
        case .connected:
            let v = version?.daemon ?? ""
            return settings.useExternalDaemon ? String(localized: "daemon \(v) · external", comment: "Sidebar foot: an external daemon")
                : String(localized: "daemon \(v)", comment: "Sidebar foot: the daemon's version")
        case .offline: return remoteOfflineLine ?? String(localized: "daemon not reachable – retrying")
        default: return daemonLine
        }
    }

    /// The foot's and the menu's line while a daemon over SSH is offline
    /// (board 113), else nil.
    var remoteOfflineLine: String? {
        guard settings.useExternalDaemon, !settings.sshHost.isEmpty, case .offline = connection else { return nil }
        let host = settings.sshHost
        switch tunnel.phase {
        case .ready: return String(localized: "daemon on \(host) not reachable – retrying", comment: "Sidebar foot: the ssh connection runs, the daemon does not answer")
        case .needsYou: return String(localized: "\(host) not reachable – Reconnect", comment: "Sidebar foot: the ssh connection waits for the person")
        case .idle, .connecting, .waiting, .paused: return String(localized: "\(host) not reachable – retrying", comment: "Sidebar foot: the ssh connection retries")
        }
    }

    /// Harnesses that ran lately and cannot report plan windows, each a
    /// line “No plan limits from OpenCode” (SidebarFoot), as the daemon
    /// names them (`account.usage`'s `silent`). An older daemon names none:
    /// then, while no harness reports plan windows, the harnesses of the
    /// workspaces' agents; beside a reported plan the meters say enough.
    var silentHarnesses: [String] {
        guard planFromOlderDaemon else { return planUsage.silent }
        guard planWindows.isEmpty else { return [] }
        let reporting = Set(planWindows.map(\.harness))
        return Array(Set((status?.rows ?? []).compactMap { $0.session?.harness }.filter { !$0.isEmpty && !reporting.contains($0) })).sorted()
    }

    /// The daemon line in the menu bar menu: who started it, or
    /// where an external one runs.
    var menuDaemonLine: String {
        if case .offline = connection { return remoteOfflineLine ?? String(localized: "daemon not reachable – retrying") }
        guard connection == .connected else { return daemonLine }
        let v = version?.daemon ?? ""
        if settings.useExternalDaemon {
            if let h = remoteHost { return String(localized: "external daemon \(v) on \(h)", comment: "Menu bar: the daemon line") }
            return String(localized: "external daemon \(v)", comment: "Menu bar: the daemon line")
        }
        switch daemonSystem?.owner {
        case "app": return String(localized: "daemon \(v) · started by sulky.app", comment: "Menu bar: the daemon line")
        case "install": return String(localized: "daemon \(v) · started by sulky install", comment: "Menu bar: the daemon line")
        case "manual": return String(localized: "daemon \(v) · started by hand", comment: "Menu bar: the daemon line")
        default: return daemonLine
        }
    }

    /// Whether the daemon's files are this Mac's: the one switch for every
    /// place that opens, previews, drags or reveals a daemon path. The
    /// bundled daemon's are; an external one's only when its machine id
    /// (or, from an older daemon, its host name) is this Mac's. Unknown
    /// counts as elsewhere (`RemoteRule`).
    var filesAreLocal: Bool {
        RemoteRule.filesAreLocal(external: settings.useExternalDaemon, daemonMachineID: daemonMachineID,
                                 localMachineID: LocalMachine.id, daemonHost: daemonSystem?.host, localHost: localHost)
    }

    /// What the daemon takes of one upload: `system.check`'s limits, the
    /// daemon's defaults from one that does not say (board 404).
    var uploadLimits: UploadLimits { UploadLimits(system: daemonSystem) }

    /// “on devbox” in every title bar while an external daemon runs on
    /// another machine: paths and terminals are remote then. Nil while the
    /// daemon's host is unknown.
    var remoteHost: String? {
        let host = RemoteRule.remoteHost(external: settings.useExternalDaemon, daemonMachineID: daemonMachineID,
                                         localMachineID: LocalMachine.id, daemonHost: daemonSystem?.host, localHost: localHost)
        return host.map { $0.split(separator: ".").first.map(String.init) ?? $0 }
    }

    /// The daemon's machine id (`api.version`, else `system.check`); nil
    /// from a daemon that predates it.
    var daemonMachineID: String? {
        [version?.machineId, daemonSystem?.machineId].compactMap { $0 }.first { !$0.isEmpty }
    }

    /// The home folder on the daemon's machine while its files are
    /// elsewhere ("" while unknown), nil while they are this Mac's:
    /// what `PathDisplay` reads as `~`.
    var remoteHome: String? {
        guard !filesAreLocal else { return nil }
        return [version?.home, daemonSystem?.home].compactMap { $0 }.first { !$0.isEmpty } ?? ""
    }

    /// Paths short against `root` and the home of the daemon's machine.
    func pathDisplay(root: String) -> PathDisplay {
        PathDisplay(root: root, remoteHome: remoteHome)
    }

    /// What the transcript of workspace `ref` may do with a path an agent
    /// names (board 301): with the daemon's files elsewhere, the repos whose
    /// files open in sulky's own file tab.
    func daemonFiles(ref: String?) -> DaemonFiles {
        guard !filesAreLocal else { return DaemonFiles() }
        let roots = ref.flatMap { row(for: $0) }?.workspace.repos.map(\.path) ?? []
        return DaemonFiles(local: false, host: remoteHost, roots: roots, workspace: ref)
    }

    /// A file link in workspace `ref`'s transcript: the workspace in the
    /// main window, the file as its tab (read through the daemon).
    func openLinkedFile(ref: String, root: String, path: String) {
        if selectedRef != ref { showWorkspace(ref) }
        files.openTab(.file(repo: root, path: path), keep: false)
    }

    /// Whether the daemon runs on another machine as far as the app knows:
    /// over its own ssh connection always, otherwise once its machine says
    /// so. Unknown here counts as this Mac, unlike `filesAreLocal`: this
    /// decides what the app offers (Take Over, Console), never what it opens.
    var daemonElsewhere: Bool { settings.tunnel || remoteHost != nil }

    /// Open TUI in Terminal: `sulky ui` against the daemon the app talks to,
    /// over ssh through the app's forward with this bundle's sulky.
    func openTUI() {
        DaemonService.openTUI(reach: settings.daemonReach, external: settings.useExternalDaemon, sshHost: settings.tunnel ? settings.sshHost : nil)
    }

    /// Open Log: a daemon on this Mac in Console, one on another machine in
    /// the log window, read over the API (board 116).
    func openLog() {
        if !daemonElsewhere, let home = settings.sulkyHome {
            DaemonService.openLog(sulkyHome: home)
        } else {
            openLogWindow?()
        }
    }

    /// Copy Update Steps (board 113): the shell lines that put this app's
    /// sulky on the daemon's machine.
    func copyUpdateSteps() {
        let known = remoteHost ?? settings.sshHost
        let host = known.isEmpty ? String(localized: "the daemon's machine", comment: "Copy Update Steps: the host while unknown") : known
        let steps = UpdateSteps.text(host: host, version: DaemonService.bundledHelperVersion)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(steps, forType: .string)
        show(ok: true, String(localized: "update steps copied – run them on \(host), then Reconnect", comment: "Result line after Copy Update Steps"))
    }

    /// The version of the daemon that speaks another API (board 113), asked
    /// once after the mismatch on a connection of its own: `api.version`
    /// answers whatever the version.
    func lookUpMismatchedDaemon() {
        let path = settings.socketPath
        Task { [weak self] in
            let c = SulkyClient(socketPath: path)
            let v = try? await c.call(SulkyMethods.apiVersion)
            await c.close()
            guard let self, case .mismatch = connection else { return }
            mismatchedDaemon = v?.daemon
        }
    }

    /// Install Command Line Tool…: links /usr/local/bin/sulky to the helper.
    /// The administrator prompt may wait for the person: the app stays
    /// usable meanwhile, and the result line appears when it ends.
    func installCLI() {
        Task {
            do {
                try await DaemonService.linkCLI()
                show(ok: true, String(localized: "linked /usr/local/bin/sulky"))
            } catch {
                show(ok: false, error.localizedDescription)
            }
        }
    }

    /// Take Over from the version conflict: leave the external
    /// daemon, register and start the bundled one.
    func takeOverBundled() {
        // The bundled daemon would leave the agents of a daemon on another
        // machine behind: never from here (board 113).
        guard !daemonElsewhere else { return }
        settings.useExternalDaemon = false
        do {
            if DaemonService.installAgentLoaded() { try DaemonService.takeOver() } else if DaemonService.agentState != .enabled { try DaemonService.register() }
        } catch {
            show(ok: false, error.localizedDescription)
        }
        connect()
    }

    /// Restart Daemon: kickstart the bundled agent (never an external one).
    func restartDaemon() {
        guard !settings.useExternalDaemon else { return }
        Task {
            do {
                if try await !DaemonService.reregisterIfHelperChanged() {
                    try DaemonService.kickstartDaemon(restart: true)
                }
            } catch {
                show(ok: false, error.localizedDescription)
            }
            connect()
        }
    }

    /// At launch: register the agent again after an update unregistered it
    /// (AgentUpdate.atLaunch), else register it again if this is another
    /// build than the one registered (DaemonService.reregisterIfHelperChanged),
    /// else start the daemon if it is registered but not running, as after
    /// "Quit and Stop Daemon". Before the first run the first-run window
    /// registers it.
    func startDaemonIfStopped() {
        let defaults = UserDefaults.standard
        let action = AgentUpdate.atLaunch(pendingFromUpdate: defaults.bool(forKey: DaemonService.pendingUpdateKey),
                                          agent: DaemonService.agentState,
                                          external: settings.useExternalDaemon, firstRunDone: settings.firstRunDone)
        guard action != .none else { return }
        Task {
            do {
                if action == .register {
                    try await DaemonService.registerRetrying()
                    show(ok: true, String(localized: "started the daemon of this sulky.app"))
                } else if try await DaemonService.reregisterIfHelperChanged() {
                    show(ok: true, String(localized: "started the daemon of this sulky.app"))
                } else {
                    try DaemonService.kickstartDaemon(restart: false)
                }
                defaults.removeObject(forKey: DaemonService.pendingUpdateKey)
            } catch {
                show(ok: false, error.localizedDescription)
            }
        }
    }

    /// After connecting: the daemon this app's agent started runs another
    /// version than the helper in this bundle (an update or a replaced
    /// bundle the helper stamp did not catch): register the agent again,
    /// once per bundle version (AgentUpdate.reregisterAfterConnect).
    func checkDaemonVersion(_ system: SystemCheckResult?) {
        guard let system, !AppRuntime.isTesting, !AppRuntime.isUITesting else { return }
        let defaults = UserDefaults.standard
        let bundle = DaemonService.bundledHelperVersion
        guard AgentUpdate.reregisterAfterConnect(daemon: system.daemon, owner: system.owner, bundle: bundle,
                                                 external: settings.useExternalDaemon,
                                                 triedFor: defaults.string(forKey: DaemonService.versionReregisterKey)) else { return }
        defaults.set(bundle, forKey: DaemonService.versionReregisterKey)
        Task {
            do {
                try await DaemonService.reregister()
                show(ok: true, String(localized: "started the daemon of this sulky.app"))
            } catch {
                show(ok: false, error.localizedDescription)
            }
            connect()
        }
    }
}
