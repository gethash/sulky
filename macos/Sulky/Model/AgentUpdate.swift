import Foundation

/// Decides how to register the daemon around an app update; `DaemonService` and `AppModel` carry them
/// out. After Sparkle replaces the bundle, the SMAppService agent would keep
/// running the old helper from memory, and launchd may even refuse the
/// replaced one (a launch constraint violation). So the app unregisters the
/// agent just before an update is installed (`willInstallUpdate`) and
/// registers it again on the first start of the new version; as a safety
/// net, it registers again when the daemon it started reports another
/// version than the helper in its bundle.
nonisolated enum AgentUpdate {
    /// What to do with the agent when the app starts.
    enum LaunchAction: Equatable {
        /// Nothing: an external daemon, before the first run, or no agent.
        case none
        /// Register it: the update before this start unregistered it.
        case register
        /// The usual start: register again if the helper changed since it
        /// was registered, else start a daemon that is not running.
        case refresh
    }

    /// The decision at launch. `pendingFromUpdate` is set by
    /// `willInstallUpdate` and cleared once the agent is registered again;
    /// it also brings the agent back when the update failed and the old
    /// version starts once more.
    static func atLaunch(pendingFromUpdate: Bool, agent: DaemonService.AgentState,
                         external: Bool, firstRunDone: Bool) -> LaunchAction {
        guard !external, firstRunDone else { return .none }
        if agent == .enabled { return .refresh }
        // Waiting for approval under Login Items: registering again would
        // not help, the person has to allow it there.
        if pendingFromUpdate, agent != .requiresApproval { return .register }
        return .none
    }

    /// Whether to register the agent again after connecting: the daemon was
    /// started by this app's agent (owner `app`) and runs another version
    /// than the helper in this bundle. At most once per bundle version
    /// (`triedFor`), so a version string that never matches cannot loop.
    static func reregisterAfterConnect(daemon: String, owner: String, bundle: String,
                                       external: Bool, triedFor: String?) -> Bool {
        guard !external, owner == "app", !bundle.isEmpty, !daemon.isEmpty, triedFor != bundle else { return false }
        return normalized(daemon) != normalized(bundle)
    }

    /// `git describe` versions with or without the leading v.
    static func normalized(_ v: String) -> String {
        let t = v.trimmingCharacters(in: .whitespaces)
        return t.hasPrefix("v") ? String(t.dropFirst()) : t
    }

    /// Whether an SMAppService call failed with “Operation not permitted”:
    /// right after unregistering, registering again can fail that way for a
    /// moment (Apple forum, thread 768592). Such a call is tried again.
    static func isNotPermitted(_ error: Error) -> Bool {
        var e: NSError? = error as NSError
        while let n = e {
            if n.domain == NSPOSIXErrorDomain, n.code == Int(EPERM) { return true }
            if n.localizedDescription.localizedCaseInsensitiveContains("Operation not permitted") { return true }
            e = n.userInfo[NSUnderlyingErrorKey] as? NSError
        }
        return false
    }

    /// The wait before trying again after “Operation not permitted”.
    static let retryDelay: Duration = .milliseconds(500)

    /// Runs `op`, and again after `retryDelay` while it fails with
    /// “Operation not permitted”, at most `attempts` times in all. Other
    /// errors and the last one are thrown.
    static func retrying<T>(attempts: Int = 3, sleep: (Duration) async -> Void = { try? await Task.sleep(for: $0) },
                            _ op: () async throws -> T) async throws -> T {
        var attempt = 1
        while true {
            do {
                return try await op()
            } catch where attempt < attempts && isNotPermitted(error) {
                attempt += 1
                await sleep(retryDelay)
            }
        }
    }

    /// The same for a caller that cannot wait asynchronously
    /// (`willInstallUpdate` runs on the main thread just before the app
    /// quits).
    static func retryingNow<T>(attempts: Int = 3, sleep: (Duration) -> Void = { Thread.sleep(forTimeInterval: Double($0.components.seconds) + Double($0.components.attoseconds) / 1e18) },
                               _ op: () throws -> T) throws -> T {
        var attempt = 1
        while true {
            do {
                return try op()
            } catch where attempt < attempts && isNotPermitted(error) {
                attempt += 1
                sleep(retryDelay)
            }
        }
    }

    /// Whether this build may check for updates: only a release build with
    /// Sparkle's public key and a feed (development builds have no key),
    /// and never while tests host the app.
    static func updaterEnabled(bundleID: String?, publicKey: String?, feed: String?, testing: Bool) -> Bool {
        guard !testing, bundleID == "io.sulky" else { return false }
        let key = publicKey?.trimmingCharacters(in: .whitespaces) ?? ""
        let url = feed?.trimmingCharacters(in: .whitespaces) ?? ""
        // An unexpanded build setting is no key.
        return !key.isEmpty && !key.hasPrefix("$(") && url.hasPrefix("https://")
    }
}
