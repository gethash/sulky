import Foundation

/// How a command the app starts in Terminal.app (`sulky ui`, `sulky ws
/// term …`) finds the daemon the app talks to: through its home, or, for a
/// socket that is not `<home>/run/sulky.sock` (the local end of the app's
/// ssh forward), through the socket itself.
public enum DaemonReach: Equatable, Sendable {
    /// `SULKY_HOME`: the daemon's home on this Mac.
    case home(String)
    /// `SULKY_SOCKET`: a socket that belongs to no home on this Mac.
    case socket(String)

    /// The reach for the app's socket. A daemon over the app's own ssh
    /// connection is always reached by its socket: its home is on another
    /// machine, and the forward's folder (`/tmp`) is nobody's home.
    public static func of(socket: String, tunnel: Bool) -> DaemonReach {
        if !tunnel, let home = SulkyHome.of(socket: socket) { return .home(home) }
        return .socket(socket)
    }

    /// The shell line that points a `sulky` command at the daemon. With
    /// `sshHost` (the ssh alias of a daemon on another machine) it also
    /// says which host that is: `o` in the TUI and `sulky ws open` start an
    /// editor here that opens the files there, and `sulky s handoff` prints
    /// the `ssh -t` command that resumes the session there.
    public func export(sshHost: String? = nil) -> String {
        var line: String
        switch self {
        case .home(let h): line = "export SULKY_HOME=\(ShellWords.quote(h))"
        case .socket(let s): line = "export SULKY_SOCKET=\(ShellWords.quote(s))"
        }
        if let sshHost, !sshHost.isEmpty { line += "\nexport SULKY_SSH_HOST=\(ShellWords.quote(sshHost))" }
        return line
    }

    /// A `.command` file that runs `binary arguments…` against the daemon:
    /// `exec`, so closing the window ends the command.
    public func script(binary: String, arguments: [String], sshHost: String? = nil) -> String {
        let command = ([binary == "sulky" ? "sulky" : ShellWords.quote(binary)] + arguments.map(ShellWords.quote)).joined(separator: " ")
        return "#!/bin/sh\n\(export(sshHost: sshHost))\nexec \(command)\n"
    }
}

/// The `SULKY_HOME` of a socket on this Mac, and which homes the app may
/// delete.
public enum SulkyHome {
    /// The home whose socket this is (`<home>/run/sulky.sock`), nil for a
    /// socket anywhere else, such as the app's ssh forward
    /// (`/tmp/sulky-<uid>-<host>.sock`), whose folders are nobody's home.
    public static func of(socket: String) -> String? {
        let url = URL(fileURLWithPath: (socket as NSString).expandingTildeInPath).standardizedFileURL
        guard url.lastPathComponent == "sulky.sock", url.deletingLastPathComponent().lastPathComponent == "run" else { return nil }
        let home = url.deletingLastPathComponent().deletingLastPathComponent().path
        return home == "/" ? nil : home
    }

    /// Whether Uninstall may delete `path` as sulky's home: an absolute
    /// folder at least two levels deep that is none of the system's or the
    /// person's own folders. A wrong guess here deletes a disk.
    public static func deletable(_ path: String, userHome: String) -> Bool {
        guard path.hasPrefix("/") else { return false }
        let p = URL(fileURLWithPath: path).standardizedFileURL.path
        let home = URL(fileURLWithPath: userHome).standardizedFileURL.path
        let never: Set<String> = ["/", "/tmp", "/private", "/private/tmp", "/var", "/private/var", "/Users", "/Applications",
                                  "/Library", "/System", "/Volumes", "/opt", "/usr", "/etc", "/private/etc", home]
        guard !never.contains(p), !home.hasPrefix(p + "/") else { return false }
        return p.split(separator: "/").count >= 2
    }
}

/// POSIX shell quoting for the scripts the app writes.
public enum ShellWords {
    /// `s` as one shell word: bare when it holds only safe characters,
    /// else in single quotes.
    public static func quote(_ s: String) -> String {
        let safe = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=@%+,")
        if !s.isEmpty, s.unicodeScalars.allSatisfy(safe.contains) { return s }
        return "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }
}
