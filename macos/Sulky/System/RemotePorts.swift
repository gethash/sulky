import Darwin
import Foundation
import SulkyKit

/// The ports of a daemon on another machine, forwarded to this Mac through
/// the app's own ssh master (board 523): `ssh -O forward -L
/// 127.0.0.1:<free>:127.0.0.1:<port>` on its control socket, bound to this
/// Mac's loopback only. Forwards last for the connection: they end with the
/// master, and the next use after a reconnect makes them again (`reset`).
///
/// A port inside the workspace's block forwards without asking, the whole
/// block at once; another port asks once per port and connection
/// (`asking`, the sheet of `ForwardPortSheet`). The pure parts (the block,
/// the picks, the arguments) are SulkyKit's `PortForwards`, `LocalPorts` and
/// `PortForwardCommand`.
@MainActor @Observable final class RemotePorts {
    /// What a use of a port came to.
    enum Outcome: Equatable {
        /// The port is on this Mac as `localhost:<n>`.
        case local(Int)
        /// The person said no (now or earlier on this connection).
        case declined
        /// No free port on this Mac, the connection ended meanwhile, or ssh
        /// refused (its last line).
        case failed(Failure)
    }

    enum Failure: Equatable {
        case noFreePort
        case connectionEnded
        case ssh(String)
    }

    /// The question of the sheet: forward a port outside the workspace's
    /// block, on a local port already picked.
    struct Ask: Identifiable, Equatable {
        let port: Int
        let local: Int
        let host: String
        /// The workspace's block, for “outside this workspace's ports”.
        let block: ClosedRange<Int>?
        var id: Int { port }
    }

    /// What `ssh` answered: its exit status and what it printed.
    typealias Runner = @Sendable ([String]) async -> (status: Int32, output: String)

    /// The forwards of the running connection.
    private(set) var forwards = PortForwards()
    /// The question waiting for the person.
    private(set) var asking: Ask?
    /// Set by `stage`: the connection counts as running without an ssh
    /// master (the gallery, tests).
    @ObservationIgnored private(set) var stagedRunning = false

    /// The block's width, `[daemon] port_block`, once the daemon said.
    @ObservationIgnored var blockSize: Int?

    @ObservationIgnored private let run: Runner
    @ObservationIgnored private let isFree: @Sendable (Int) -> Bool
    @ObservationIgnored private let random: () -> Int
    @ObservationIgnored private var epoch = 0
    @ObservationIgnored private var locked = false
    @ObservationIgnored private var waiters: [CheckedContinuation<Void, Never>] = []
    @ObservationIgnored private var answer: CheckedContinuation<Bool, Never>?

    init(run: @escaping Runner = RemotePorts.ssh, isFree: @escaping @Sendable (Int) -> Bool = RemotePorts.canBind,
         random: @escaping () -> Int = { Int.random(in: LocalPorts.range) }) {
        self.run = run
        self.isFree = isFree
        self.random = random
    }

    /// Forwards made and a question open, without ssh (the gallery, tests).
    func stage(forwards: [Int: Int] = [:], asking: Ask? = nil) {
        self.forwards.add(forwards)
        self.asking = asking
        stagedRunning = true
    }

    /// This Mac's port for the daemon's `port`, if it is forwarded.
    func local(for port: Int) -> Int? { forwards.local(for: port) }

    /// The connection ended: its forwards went with it, a question open for
    /// it is answered no, and the next use forwards again.
    func reset() {
        epoch += 1
        forwards.reset()
        blockSize = nil
        finish(forward: false)
    }

    /// The sheet's answer.
    func finish(forward: Bool) {
        asking = nil
        answer?.resume(returning: forward)
        answer = nil
    }

    /// Where `port` is on this Mac, forwarded first if it must be: a block
    /// port at once, another after the person said yes.
    func localPort(for port: Int, block: PortBlock?, host: String, control: String) async -> Outcome {
        await lock()
        defer { unlock() }
        let start = epoch
        switch forwards.need(for: port, block: block) {
        case .ready(let local):
            return .local(local)
        case .declined:
            return .declined
        case .forwardBlock(let missing):
            return await forward(missing, wanting: port, host: host, control: control, epoch: start)
        case .ask(let port):
            guard let local = LocalPorts.assign([port], avoiding: forwards.locals, random: random, isFree: isFree)?[port] else {
                return .failed(.noFreePort)
            }
            asking = Ask(port: port, local: local, host: host, block: block?.ports)
            let yes = await withCheckedContinuation { answer = $0 }
            guard epoch == start else { return .failed(.connectionEnded) }
            guard yes else {
                forwards.decline(port)
                return .declined
            }
            return await forward([port], wanting: port, host: host, control: control, epoch: start, picked: [port: local])
        }
    }

    // MARK: Forwarding

    private func forward(_ ports: [Int], wanting port: Int, host: String, control: String, epoch start: Int,
                         picked: [Int: Int]? = nil) async -> Outcome {
        guard let pairs = picked ?? LocalPorts.assign(ports, avoiding: forwards.locals, random: random, isFree: isFree) else {
            return .failed(.noFreePort)
        }
        let result = await run(PortForwardCommand.forward(control: control, host: host, pairs: pairs))
        guard epoch == start else { return .failed(.connectionEnded) }
        guard result.status == 0 else {
            // A request that failed part-way may have opened some: drop them.
            _ = await run(PortForwardCommand.cancel(control: control, host: host, pairs: pairs))
            return .failed(.ssh(SSHFailure.lastLine(result.output) ?? "exit \(result.status)"))
        }
        forwards.add(pairs)
        guard let local = pairs[port] else { return .failed(.ssh("not forwarded")) }
        return .local(local)
    }

    // MARK: One at a time

    /// Forwards are asked for one at a time: a second click while the
    /// first waits for ssh or for the sheet waits its turn, then finds the
    /// port forwarded.
    private func lock() async {
        guard locked else {
            locked = true
            return
        }
        await withCheckedContinuation { waiters.append($0) }
    }

    private func unlock() {
        if waiters.isEmpty {
            locked = false
        } else {
            waiters.removeFirst().resume()
        }
    }

    // MARK: The real world

    /// `/usr/bin/ssh` with the arguments, off the main thread.
    nonisolated static let ssh: Runner = { args in
        let out = await Task.detached { DaemonService.run(SSHCommand.ssh, args, timeout: 10) }.value
        return (out.status, out.output)
    }

    /// Whether this Mac's loopback port can be bound: ssh binds it when the
    /// forward is made.
    nonisolated static let canBind: @Sendable (Int) -> Bool = { port in
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return false }
        defer { close(fd) }
        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = in_port_t(port).bigEndian
        addr.sin_addr = in_addr(s_addr: inet_addr("127.0.0.1"))
        return withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == 0 }
        }
    }
}
