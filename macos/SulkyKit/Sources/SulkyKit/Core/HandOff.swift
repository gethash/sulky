import Foundation

/// Hand Off with a daemon on another machine (board 523): the session's
/// resume command runs on the daemon's machine, so the person runs it from
/// a terminal on this Mac through ssh.
public enum HandOff {
    /// `ssh -t <host> bash -lc '<hint>'`, quoted for this Mac's shell as
    /// the CLI quotes it (`sulky s handoff`): `bash -lc` is one word of
    /// the remote command line, which ssh joins from its arguments. A login
    /// shell, since `claude` and `codex` are often on the PATH only that
    /// one sets up.
    public static func sshCommand(host: String, resume hint: String) -> String {
        line(["ssh", "-t", host, line(["bash", "-lc", hint])])
    }

    /// A shell line of `words`, each in single quotes when it holds
    /// anything the shell would read (the CLI's `shellLine`).
    static func line(_ words: [String]) -> String {
        let special = Set(" \t\n'\"\\$`&;|<>()*?[]{}!#~")
        return words.map { w in
            guard w.isEmpty || w.contains(where: special.contains) else { return w }
            return "'" + w.replacingOccurrences(of: "'", with: "'\\''") + "'"
        }.joined(separator: " ")
    }
}
