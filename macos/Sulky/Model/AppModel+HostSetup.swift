import Foundation
import SulkyKit

extension AppModel {
    /// Opens the sheet that sets up or updates sulky on the daemon's host
    /// (board 117) and starts it: from the version-mismatch pane, the
    /// "no daemon answers" pane and Settings › Daemon. Only over the app's
    /// own ssh connection, whose control master runs the commands. A run
    /// that is still going just comes forward again.
    func beginHostSetup(_ entry: HostSetupPlan.Entry) {
        guard settings.tunnel else { return }
        if let running = hostSetup, running.isRunning, running.state.host == settings.sshHost {
            openHostSetupWindow?()
            return
        }
        let host = settings.sshHost
        let env = HostSetupEnvironment.live(
            host: host, remote: settings.remoteSocket, appVersion: DaemonService.bundledHelperVersion,
            remembered: settings.sulkyPathOnHost, daemonMatches: connection == .connected, agents: activeSessions,
            remember: { [weak self] path in self?.settings.hostSulkyPaths[host] = path },
            reconnect: { [weak self] in self?.reconnect() })
        let runner = HostSetupRunner(env: env, entry: entry)
        hostSetup = runner
        runner.start()
        openHostSetupWindow?()
    }

    /// The entry the panes and rows offer: an update where the daemon
    /// speaks an older API, else a first setup.
    var hostSetupEntry: HostSetupPlan.Entry {
        if case .mismatch(let d, let a) = connection, d < a { return .update }
        return .setup
    }
}
