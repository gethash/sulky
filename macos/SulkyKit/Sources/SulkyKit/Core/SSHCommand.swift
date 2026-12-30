import CryptoKit
import Foundation

/// The paths and argument lists of the app's own ssh connection to a daemon
/// on another machine: one control master, started under `sulky ssh-guard`,
/// and short-lived mux clients that ask it things (`-O check`, `-O forward`,
/// `-O exit`, a probe, `$HOME`).
///
/// The master reads the person's `~/.ssh/config` but forwards nothing from
/// it (`ClearAllForwardings=yes`) and never forks away (`ControlPersist=no`).
/// Every client runs with `-F none`: a client would otherwise send the
/// config's own forwards through the master, and fall back to a direct
/// connection with the person's prompts when the master is gone. The control
/// path is literal for the same reason: under `-F none`, `%C` would hash the
/// bare alias and miss the master.
public enum SSHCommand {
    public static let ssh = "/usr/bin/ssh"

    /// The remote socket an empty field means.
    public static let defaultRemoteSocket = "~/.sulky/run/sulky.sock"

    /// The app's own directory for the control socket, the local end of the
    /// forward and the askpass socket: owned by the person, mode 0700.
    public static func directory(uid: UInt32) -> String { "/tmp/sulky-\(uid)" }

    /// The control master's socket. Short, because macOS limits socket
    /// paths to 104 bytes and ssh appends a 17-character temporary suffix
    /// while it binds.
    public static func controlPath(uid: UInt32, host: String, remote: String) -> String {
        directory(uid: uid) + "/cm-" + digest(host: host, remote: remote)
    }

    /// The local end of the socket forward the app dials.
    public static func localSocket(uid: UInt32, host: String, remote: String) -> String {
        directory(uid: uid) + "/" + digest(host: host, remote: remote).prefix(16) + ".sock"
    }

    /// The askpass server's socket, one per app process.
    public static func askpassSocket(uid: UInt32, pid: Int32) -> String {
        directory(uid: uid) + "/ask-\(pid).sock"
    }

    /// The local socket of the app's earlier `ssh -N -L` tunnel, removed at
    /// start.
    public static func oldLayoutSocket(uid: UInt32, host: String) -> String {
        let safe = host.map { $0.isLetter || $0.isNumber || $0 == "." || $0 == "-" ? String($0) : "_" }.joined()
        return "/tmp/sulky-\(uid)-\(safe.prefix(40)).sock"
    }

    /// What is wrong with a host or remote socket before ssh sees it.
    public enum Problem: Equatable, Sendable {
        case emptyHost
        /// A leading '-' would read as an option.
        case hostLooksLikeOption
        /// Whitespace or a control character.
        case hostHasSpace
        /// ssh's `-L local:remote` splits at ':'.
        case remoteHasColon
        /// Neither absolute nor under `~/`: the far end opens it without a
        /// shell, relative to wherever sshd runs.
        case remoteNotAbsolute
    }

    /// The first problem with a host and remote socket, or nil.
    public static func validate(host: String, remote: String) -> Problem? {
        if host.isEmpty { return .emptyHost }
        if host.hasPrefix("-") { return .hostLooksLikeOption }
        if host.unicodeScalars.contains(where: { CharacterSet.whitespacesAndNewlines.contains($0) || CharacterSet.controlCharacters.contains($0) }) {
            return .hostHasSpace
        }
        if remote.contains(":") { return .remoteHasColon }
        if !remote.hasPrefix("/") && !remote.hasPrefix("~/") { return .remoteNotAbsolute }
        return nil
    }

    /// The remote socket with `~/` replaced by the far end's `$HOME`; nil
    /// when the result would not be absolute or holds a ':'.
    public static func resolve(remote: String, home: String) -> String? {
        let path: String
        if remote.hasPrefix("~/") {
            let h = home.trimmingCharacters(in: .whitespacesAndNewlines)
            guard h.hasPrefix("/") else { return nil }
            path = (h.hasSuffix("/") ? String(h.dropLast()) : h) + "/" + remote.dropFirst(2)
        } else {
            path = remote
        }
        guard path.hasPrefix("/"), !path.contains(":") else { return nil }
        return path
    }

    /// Whether `ssh -G <host>` says the person's config already refuses
    /// unknown host keys: then the master keeps `yes`, never weaker.
    public static func strictKeepsYes(sshG: String) -> Bool {
        for line in sshG.split(separator: "\n") {
            let parts = line.split(separator: " ", maxSplits: 1)
            guard parts.count == 2, parts[0].lowercased() == "stricthostkeychecking" else { continue }
            let v = parts[1].trimmingCharacters(in: .whitespaces).lowercased()
            return v == "yes" || v == "true"
        }
        return false
    }

    /// The control master's arguments, after `/usr/bin/ssh`. `knownHosts`
    /// replaces the known_hosts file (UI tests only).
    public static func masterArguments(control: String, host: String, strictYes: Bool, knownHosts: String? = nil) -> [String] {
        var options = [
            "ControlPersist=no",
            "ForkAfterAuthentication=no",
            "ClearAllForwardings=yes",
            "ForwardAgent=no",
            "ForwardX11=no",
            "ConnectTimeout=10",
            "ServerAliveInterval=15",
            "ServerAliveCountMax=3",
            "ExitOnForwardFailure=yes",
            "StreamLocalBindUnlink=yes",
            "RequestTTY=no",
            "PermitLocalCommand=no",
            "PasswordAuthentication=no",
            "KbdInteractiveAuthentication=no",
            "StrictHostKeyChecking=\(strictYes ? "yes" : "ask")",
        ]
        if let knownHosts {
            options.append("UserKnownHostsFile=\(knownHosts)")
            options.append("GlobalKnownHostsFile=/dev/null")
        }
        return ["-M", "-S", control, "-N"] + options.flatMap { ["-o", $0] } + ["--", host]
    }

    /// A mux client's arguments: `operation` (`-O check`, `-O forward -L …`)
    /// before the host, `command` after it. A client with a command whose
    /// master is gone would dial the host itself; the ProxyCommand that
    /// fails at once keeps it from that (a mux session never runs it).
    public static func clientArguments(control: String, host: String, operation: [String] = [], command: String? = nil) -> [String] {
        ["-F", "none", "-o", "BatchMode=yes", "-o", "ControlMaster=no", "-o", "ProxyCommand=/usr/bin/false", "-S", control]
            + operation + ["--", host] + (command.map { [$0] } ?? [])
    }

    /// The `-O forward` operation for the local end and the resolved remote
    /// socket.
    public static func forward(local: String, remote: String) -> [String] {
        ["-O", "forward", "-L", "\(local):\(remote)"]
    }

    /// The pid in `-O check`'s "Master running (pid=N)", or nil.
    public static func masterPID(check: String) -> Int32? {
        guard let m = check.firstMatch(of: #/Master running \(pid=(\d+)\)/#) else { return nil }
        return Int32(m.1)
    }

    /// The host key file whose fingerprint the far end prints with
    /// `ssh-keygen -lf`, for a key type as ssh names it ("ED25519").
    public static func hostKeyFile(keyType: String) -> String? {
        let t = keyType.lowercased()
        guard ["ed25519", "ecdsa", "rsa"].contains(t) else { return nil }
        return "/etc/ssh/ssh_host_\(t)_key.pub"
    }

    /// The key type in a FIDO presence prompt ("Confirm user presence for
    /// key ED25519-SK SHA256:…"), or nil.
    public static func presenceKeyType(_ prompt: String) -> String? {
        prompt.firstMatch(of: #/for key (\S+) /#).map { String($0.1) }
    }

    private static func digest(host: String, remote: String) -> String {
        Insecure.SHA1.hash(data: Data((host + "\n" + remote).utf8)).map { String(format: "%02x", $0) }.joined()
    }
}

/// The last bytes a long-running process wrote to stderr: a master that
/// runs for days must never block on a full pipe, so its stderr is drained
/// all the time and only the tail is kept.
public struct StderrTail: Sendable {
    public let capacity: Int
    private var bytes: [UInt8] = []
    /// Bytes were dropped from the front: the first line may be cut.
    private var trimmed = false

    public init(capacity: Int = 16 << 10) {
        self.capacity = capacity
    }

    public mutating func append(_ data: some Sequence<UInt8>) {
        bytes.append(contentsOf: data)
        if bytes.count > capacity {
            bytes.removeFirst(bytes.count - capacity)
            trimmed = true
        }
    }

    /// The kept text, from the first whole line.
    public var text: String {
        var slice = bytes[...]
        if trimmed, let nl = slice.firstIndex(of: UInt8(ascii: "\n")) {
            slice = slice[slice.index(after: nl)...]
        }
        return String(decoding: slice, as: UTF8.self)
    }
}
