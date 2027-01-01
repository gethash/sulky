import Foundation

/// What ssh's stderr means for the reconnect decision: transient failures
/// the policy keeps retrying, and failures that need the person before any
/// retry can work. The app maps each case to its own words; Core holds no
/// text.
public enum SSHFailure: Equatable, Sendable {
    // Transient: the tunnel comes back on its own.
    case dns
    case timeout
    case refused
    case unreachable
    case closed
    case daemonNotRunning
    case muxDisabled
    case unknown

    // The person has to act first.
    case hostKeyChanged
    case hostKeyDeclined
    case publicKeyDenied
    case passphraseNeeded
    case pinNeeded
    /// A password, keyboard-interactive or one-time-code prompt (also from a
    /// ProxyJump host): sulky signs in with keys only.
    case passwordNeeded

    /// Whether no automatic retry can fix this; the app waits for the
    /// person instead of dialing again.
    public var needsPerson: Bool {
        switch self {
        case .hostKeyChanged, .hostKeyDeclined, .publicKeyDenied, .passphraseNeeded, .pinNeeded, .passwordNeeded:
            return true
        case .dns, .timeout, .refused, .unreachable, .closed, .daemonNotRunning, .muxDisabled, .unknown:
            return false
        }
    }

    /// Classify ssh's stderr. Case-insensitive substring rules, checked in
    /// order so the most specific message wins. `passphraseNeeded`,
    /// `pinNeeded` and `passwordNeeded` are never produced here; the app sets
    /// them from askpass.
    public static func classify(_ stderr: String) -> SSHFailure {
        let s = stderr.lowercased()
        if s.contains("remote host identification has changed") { return .hostKeyChanged }
        if s.contains("host key verification failed") { return .hostKeyDeclined }
        if s.contains("permission denied (publickey") || s.contains("too many authentication failures") { return .publicKeyDenied }
        if s.contains("could not resolve hostname") || s.contains("nodename nor servname") || s.contains("name or service not known") || s.contains("temporary failure in name resolution") { return .dns }
        if s.contains("operation timed out") || s.contains("connection timed out") || s.contains("not responding") { return .timeout }
        if s.contains("connection refused") { return .refused }
        if s.contains("network is unreachable") || s.contains("no route to host") || s.contains("host is down") { return .unreachable }
        if s.contains("open failed") { return .daemonNotRunning }
        if s.contains("disabling multiplexing") { return .muxDisabled }
        if s.contains("connection closed") || s.contains("connection reset") || s.contains("broken pipe") || s.contains("kex_exchange_identification") { return .closed }
        return .unknown
    }

    /// The last line worth showing: the last non-empty trimmed line,
    /// skipping ssh's '@' banner rows and its "Warning: Permanently added"
    /// notices.
    public static func lastLine(_ stderr: String) -> String? {
        for line in stderr.split(separator: "\n", omittingEmptySubsequences: false).reversed() {
            let t = line.trimmingCharacters(in: .whitespaces)
            if t.isEmpty || t.allSatisfy({ $0 == "@" }) || t.hasPrefix("Warning: Permanently added") { continue }
            return t
        }
        return nil
    }
}
