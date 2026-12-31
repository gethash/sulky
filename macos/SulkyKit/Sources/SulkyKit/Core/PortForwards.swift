import Foundation

/// A workspace's ports on the daemon's machine (board 523): `[daemon]
/// port_block` consecutive ports from the workspace's `port_base`. The dev
/// server and whatever else the agent starts listens inside it.
public struct PortBlock: Equatable, Sendable {
    public let base: Int
    public let size: Int

    /// nil without a base (a workspace with no ports) or a size.
    public init?(base: Int, size: Int) {
        guard base > 0, size > 0, base + size - 1 <= 65535 else { return nil }
        (self.base, self.size) = (base, size)
    }

    public var ports: ClosedRange<Int> { base...(base + size - 1) }

    public func contains(_ port: Int) -> Bool { ports.contains(port) }
}

/// Which port on this Mac a forward gets. The pick is a function of an
/// injected random source and an injected "is it free" test, so a test
/// decides both.
public enum LocalPorts {
    /// Where a forward's local end is picked from: the dynamic range, away
    /// from the services people run on their own Mac.
    public static let range = 49152...65535

    /// One free port for each of `ports`, none the same, none in `taken`;
    /// nil when no free one turned up within `attempts` tries per port.
    public static func assign(_ ports: [Int], avoiding taken: Set<Int> = [], attempts: Int = 64,
                              random: () -> Int, isFree: (Int) -> Bool) -> [Int: Int]? {
        var used = taken
        var out: [Int: Int] = [:]
        for port in ports {
            var found: Int?
            for _ in 0..<attempts {
                let candidate = random()
                if range.contains(candidate), !used.contains(candidate), isFree(candidate) {
                    found = candidate
                    break
                }
            }
            guard let local = found else { return nil }
            used.insert(local)
            out[port] = local
        }
        return out
    }
}

/// The forwards of one ssh connection: which port of the daemon's machine
/// is open on which port of this Mac, and which the person declined. It
/// belongs to a connection: a new master starts with none, since its
/// forwards ended with the old one (`reset`).
public struct PortForwards: Equatable, Sendable {
    /// Daemon-side port to this Mac's port.
    public private(set) var map: [Int: Int] = [:]
    /// Ports the person said no to on this connection.
    public private(set) var declined: Set<Int> = []

    public init() {}

    /// What a use of `port` needs first.
    public enum Need: Equatable, Sendable {
        /// Forwarded already: open this local port.
        case ready(local: Int)
        /// Inside the workspace's block and not forwarded: forward these
        /// ports (the whole block's missing ones) without asking.
        case forwardBlock([Int])
        /// Outside the block: ask once.
        case ask(port: Int)
        /// Outside the block and asked already, answered no.
        case declined(port: Int)
    }

    public func need(for port: Int, block: PortBlock?) -> Need {
        if let local = map[port] { return .ready(local: local) }
        if let block, block.contains(port) {
            return .forwardBlock(block.ports.filter { map[$0] == nil })
        }
        return declined.contains(port) ? .declined(port: port) : .ask(port: port)
    }

    public func local(for port: Int) -> Int? { map[port] }

    /// This Mac's ports in use by these forwards.
    public var locals: Set<Int> { Set(map.values) }

    public mutating func add(_ pairs: [Int: Int]) {
        map.merge(pairs) { _, new in new }
        declined.subtract(pairs.keys)
    }

    public mutating func decline(_ port: Int) { declined.insert(port) }

    /// The connection ended: forwards and answers go with it.
    public mutating func reset() {
        map = [:]
        declined = []
    }

    /// “10040 → localhost:52011”: the daemon's port first, as the Dev
    /// server popover reads it.
    public static func arrow(port: Int, local: Int) -> String { "\(port) → localhost:\(local)" }
}

/// The `ssh` arguments that add and drop forwards on the app's control
/// master (`ssh -O forward`, `-O cancel`), bound to this Mac's loopback
/// only and reaching the daemon's loopback only.
public enum PortForwardCommand {
    /// `127.0.0.1:<local>:127.0.0.1:<port>`: never 0.0.0.0, never another
    /// address of the far end.
    public static func spec(port: Int, local: Int) -> String { "127.0.0.1:\(local):127.0.0.1:\(port)" }

    public static func forward(control: String, host: String, pairs: [Int: Int]) -> [String] {
        SSHCommand.clientArguments(control: control, host: host, operation: operation("forward", pairs))
    }

    public static func cancel(control: String, host: String, pairs: [Int: Int]) -> [String] {
        SSHCommand.clientArguments(control: control, host: host, operation: operation("cancel", pairs))
    }

    /// `pairs` is daemon-side port to this Mac's port.
    private static func operation(_ name: String, _ pairs: [Int: Int]) -> [String] {
        ["-O", name] + pairs.sorted { $0.key < $1.key }.flatMap { ["-L", spec(port: $0.key, local: $0.value)] }
    }
}

/// A link to a port on the machine the transcript's text was written on.
public enum LocalhostLink {
    /// The port of an `http(s)://localhost:N` or `127.0.0.1:N` URL; nil for
    /// anything else (another host, no port, `0.0.0.0`).
    public static func port(of url: URL) -> Int? {
        guard let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https",
              let host = url.host(percentEncoded: false)?.lowercased(),
              host == "localhost" || host == "127.0.0.1",
              let port = url.port, (1...65535).contains(port) else { return nil }
        return port
    }

    /// The same URL on this Mac's `local` port.
    public static func rewritten(_ url: URL, local: Int) -> URL? {
        guard var parts = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return nil }
        parts.host = "localhost"
        parts.port = local
        return parts.url
    }
}
