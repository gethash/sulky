import AppKit
import SulkyKit

/// The dev server and links to `localhost` with a daemon on another machine
/// (board 523): localhost there is not this Mac, so the port goes through a
/// forward on the app's own ssh connection (`RemotePorts`) and the browser
/// opens the local end.
extension AppModel {
    /// The ssh connection the forwards go through, while the app has one
    /// that runs: the host (the alias the person configured) and the
    /// control socket of its master.
    var forwardRoute: (host: String, control: String)? {
        guard settings.tunnel, tunnel.isReady || remotePorts.stagedRunning else { return nil }
        let host = settings.sshHost
        return (host, SSHCommand.controlPath(uid: UInt32(getuid()), host: host, remote: settings.remoteSocket))
    }

    /// The machine's name in the words about its ports: the daemon's host,
    /// else the alias.
    var portsHost: String { remoteHost ?? settings.sshHost }

    /// Open in Browser for the dev server can work: the daemon is on this
    /// Mac, or its ports can go through the app's ssh connection.
    var canOpenDevServer: Bool { filesAreLocal || forwardRoute != nil }

    /// A workspace's block of ports on the daemon's machine, once the
    /// daemon said how wide it is.
    func portBlock(ref: String) -> PortBlock? {
        guard let base = row(for: ref)?.workspace.portBase, let size = remotePorts.blockSize else { return nil }
        return PortBlock(base: base, size: size)
    }

    /// `[daemon] port_block`, asked once per connection.
    private func loadBlockSize() async {
        guard remotePorts.blockSize == nil else { return }
        remotePorts.blockSize = try? await client.call(SulkyMethods.configDaemon).portBlock
    }

    /// The dev server's page: `localhost:<port>` on this Mac when the daemon
    /// is here, else through a forward of its port.
    func openDevServer(ref: String) async {
        guard let base = row(for: ref)?.workspace.portBase, base > 0 else { return }
        guard let url = URL(string: "http://localhost:\(base)") else { return }
        if filesAreLocal {
            NSWorkspace.shared.open(url)
            return
        }
        await openForwarded(url, port: base, ref: ref)
    }

    /// A click on `http://localhost:<port>` in workspace `ref`'s transcript
    /// with the daemon elsewhere: the port is the daemon's.
    func openLocalhostLink(_ url: URL, port: Int, ref: String?) async {
        guard forwardRoute != nil else {
            // No ssh connection of the app's own (a socket forwarded by
            // hand): the person's forwards decide, as they did before.
            NSWorkspace.shared.open(url)
            return
        }
        await openForwarded(url, port: port, ref: ref)
    }

    private func openForwarded(_ url: URL, port: Int, ref: String?) async {
        guard let route = forwardRoute else {
            show(ok: false, String(localized: "the app's ssh connection to \(portsHost) is not running", comment: "Result line: a port cannot be forwarded"))
            return
        }
        await loadBlockSize()
        let block = ref.flatMap { portBlock(ref: $0) }
        switch await remotePorts.localPort(for: port, block: block, host: route.host, control: route.control) {
        case .local(let local):
            if let opened = LocalhostLink.rewritten(url, local: local) { NSWorkspace.shared.open(opened) }
        case .declined:
            show(ok: false, String(localized: "port \(String(port)) is not forwarded – it asks again after a reconnect", comment: "Result line: the person said no to a port forward"))
        case .failed(let why):
            show(ok: false, Self.words(why, port: port, host: portsHost))
        }
    }

    private static func words(_ why: RemotePorts.Failure, port: Int, host: String) -> String {
        switch why {
        case .noFreePort:
            String(localized: "could not forward port \(String(port)): no free port on this Mac", comment: "Result line: a port cannot be forwarded")
        case .connectionEnded:
            String(localized: "could not forward port \(String(port)): the connection to \(host) ended", comment: "Result line: a port cannot be forwarded")
        case .ssh(let line):
            String(localized: "could not forward port \(String(port)) from \(host): \(line)", comment: "Result line: a port cannot be forwarded; ssh's last line")
        }
    }

    /// The tunnel changed phase: forwards belong to the master that ran
    /// when they were made.
    func forwardsFollowTunnel() {
        if !tunnel.isReady { remotePorts.reset() }
        LinkForward.perform = { [weak self] workspace, url, port in
            Task { @MainActor in await self?.openLocalhostLink(url, port: port, ref: workspace) }
        }
    }

    /// The dev server's port on this Mac, once forwarded.
    func forwardedLocal(ref: String) -> Int? {
        guard !filesAreLocal, let base = row(for: ref)?.workspace.portBase, base > 0 else { return nil }
        return remotePorts.local(for: base)
    }
}

/// What a click on a `localhost` link does with a daemon on another machine:
/// set while the app runs, so the two text views that follow links need no
/// model of their own.
enum LinkForward {
    /// Set and read on the main thread, where links are clicked.
    nonisolated(unsafe) static var perform: (@Sendable (_ workspace: String?, _ url: URL, _ port: Int) -> Void)?
}
