import Foundation

/// The rule for whether the daemon's files are on this Mac.
public enum RemoteRule {
    /// Whether the daemon's files are local to this Mac.
    ///
    /// Unknown counts as remote, so the app never opens a daemon path on the
    /// Mac by mistake; empty ids never count as equal.
    public static func filesAreLocal(
        external: Bool,
        daemonMachineID: String?,
        localMachineID: String?,
        daemonHost: String?,
        localHost: String?
    ) -> Bool {
        if !external { return true }

        if let d = daemonMachineID, !d.isEmpty,
           let l = localMachineID, !l.isEmpty {
            return d == l
        }

        if daemonMachineID?.isEmpty ?? true {
            if let dh = daemonHost, !dh.isEmpty,
               let lh = localHost, !lh.isEmpty {
                return shortHost(dh) == shortHost(lh)
            }
        }

        return false
    }

    /// The daemon's host for the "on <host>" label, only when external, the
    /// daemon host is known (non-empty) and filesAreLocal is false; otherwise
    /// nil (no label while unknown).
    public static func remoteHost(
        external: Bool,
        daemonMachineID: String?,
        localMachineID: String?,
        daemonHost: String?,
        localHost: String?
    ) -> String? {
        guard external, let host = daemonHost, !host.isEmpty else { return nil }
        guard !filesAreLocal(
            external: external,
            daemonMachineID: daemonMachineID,
            localMachineID: localMachineID,
            daemonHost: daemonHost,
            localHost: localHost
        ) else { return nil }
        return host
    }

    private static func shortHost(_ host: String) -> String {
        let lower = host.lowercased()
        if let dotIndex = lower.firstIndex(of: ".") {
            return String(lower[lower.startIndex..<dotIndex])
        }
        return lower
    }
}
