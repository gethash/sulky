import Foundation

/// Where a daemon keeps API keys and forge tokens, as `system.check`'s
/// `key_store` says (board 802): the macOS keychain, systemd-creds (encrypted
/// to the host) or a 0600 file under the daemon's `keys` folder. The app only
/// names the place; the words around it are the view's, so they can be
/// localized.
public enum KeyPlace: Equatable, Sendable {
    case keychain
    case systemdCreds
    /// A 0600 file per key under `path` on the daemon's machine.
    case file(path: String)
    /// A store this app does not know (a newer daemon).
    case other(kind: String)
    /// The configured store cannot be used here; `error` is the daemon's.
    case unusable(error: String)

    /// The place `key_store` names; nil from a daemon that does not report
    /// one (older than the key store) or while it is not known.
    public static func of(_ info: KeyStoreInfo?) -> KeyPlace? {
        guard let info else { return nil }
        if !info.error.isEmpty { return .unusable(error: info.error) }
        switch info.kind {
        case KeyStoreKind.keychain: return .keychain
        case KeyStoreKind.systemdCreds: return .systemdCreds
        case KeyStoreKind.file: return .file(path: info.path)
        case "": return nil
        default: return .other(kind: info.kind)
        }
    }

    /// The folder of a file store as the sheet and the foot show it: `~/.sulky/keys`
    /// under the daemon's home, else as it is.
    public static func shortPath(_ path: String, home: String?) -> String {
        PathDisplay(root: "", home: home ?? "").short(path)
    }

    /// Whether the key stays on the daemon's machine unencrypted (only Unix
    /// permissions protect it).
    public var isPlainFile: Bool {
        if case .file = self { return true }
        return false
    }
}

/// The values of `KeyStoreInfo.kind`.
public enum KeyStoreKind {
    /// `KeyStoreInfo.setting`'s default: the daemon picks the store.
    public static let auto = "auto"
    public static let keychain = "keychain"
    public static let systemdCreds = "systemd-creds"
    public static let file = "file"
}

/// Log in on devbox… (board 802): the harness's own login command run in a
/// Terminal on this Mac through ssh, with the command from sulky's harness
/// table (`HarnessInfo.login_command`).
public enum RemoteLogin {
    /// What the button needs: a login command and an ssh alias that ssh can
    /// take as a host. A harness without a command (Antigravity CLI signs in
    /// with a browser) gets no button.
    public static func canLogin(command: [String], host: String) -> Bool {
        !command.isEmpty && command.allSatisfy { !$0.isEmpty } && validHost(host)
    }

    /// An ssh alias or host name: not empty, not read as an option, without
    /// whitespace or control characters.
    public static func validHost(_ host: String) -> Bool {
        if host.isEmpty || host.hasPrefix("-") { return false }
        return !host.unicodeScalars.contains { CharacterSet.whitespacesAndNewlines.contains($0) || CharacterSet.controlCharacters.contains($0) }
    }

    /// The line the far shell runs: every word quoted, so a word with a space
    /// or a quote arrives whole.
    public static func remoteLine(_ command: [String]) -> String {
        command.map(ShellWords.quote).joined(separator: " ")
    }

    /// The `.command` file Terminal opens: `ssh -t host '<line>'`. ssh joins
    /// its arguments with spaces and hands them to the far shell, so the line
    /// is one argument, quoted once more for this shell. `exec`: closing the
    /// window ends the login. nil when `canLogin` says no.
    public static func script(host: String, command: [String]) -> String? {
        guard canLogin(command: command, host: host) else { return nil }
        return "#!/bin/sh\nexec /usr/bin/ssh -t \(ShellWords.quote(host)) \(ShellWords.quote(remoteLine(command)))\n"
    }

    /// The command as the foot shows it: `ssh -t devbox codex login`.
    public static func display(host: String, command: [String]) -> String {
        (["ssh", "-t", host] + command).joined(separator: " ")
    }
}
