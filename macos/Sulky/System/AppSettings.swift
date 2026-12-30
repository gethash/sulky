import Foundation
import Observation
import SulkyKit

/// Where the app's settings live: UserDefaults for the app, a dictionary
/// in tests and the gallery, so they never touch the person's domain.
protocol KeyValueStore: AnyObject {
    func object(forKey: String) -> Any?
    func set(_ value: Any?, forKey: String)
    func removeObject(forKey: String)
}

extension KeyValueStore {
    func bool(forKey key: String) -> Bool { (object(forKey: key) as? Bool) ?? false }
    func string(forKey key: String) -> String? { object(forKey: key) as? String }
    func dictionary(forKey key: String) -> [String: Any]? { object(forKey: key) as? [String: Any] }
}

extension UserDefaults: KeyValueStore {}

/// A store that forgets at the end of the process.
final class MemoryStore: KeyValueStore {
    private var values: [String: Any] = [:]
    init() {}
    func object(forKey key: String) -> Any? { values[key] }
    func set(_ value: Any?, forKey key: String) { values[key] = value }
    func removeObject(forKey key: String) { values[key] = nil }
}

/// What the app remembers per person (UserDefaults). Nothing here is
/// sulky's own state: that lives in the daemon.
@Observable final class AppSettings {
    /// Also for what the models remember on their own (the main view, the
    /// rule offers declined today).
    @ObservationIgnored let store: KeyValueStore
    private var defaults: KeyValueStore { store }

    /// Connect to a daemon the app does not manage (development, an SSH
    /// socket forward). The app then only connects: no registration, no
    /// restart, no takeover.
    var useExternalDaemon: Bool {
        didSet { defaults.set(useExternalDaemon, forKey: "useExternalDaemon") }
    }
    /// The external daemon's socket; empty means $SULKY_HOME or ~/.sulky.
    var externalSocketPath: String {
        didSet { defaults.set(externalSocketPath, forKey: "externalSocketPath") }
    }
    /// An external daemon on another machine: the app runs
    /// `ssh -N -L` to this host and connects to the local end. Empty: the
    /// external daemon's socket is on this Mac.
    var externalSSHHost: String {
        didSet { defaults.set(externalSSHHost, forKey: "externalSSHHost") }
    }
    /// The daemon's socket on that host.
    var externalRemoteSocket: String {
        didSet { defaults.set(externalRemoteSocket, forKey: "externalRemoteSocket") }
    }
    /// The global hotkey (Carbon key code and modifiers); off when 0.
    var hotKeyCode: Int { didSet { defaults.set(hotKeyCode, forKey: "hotKeyCode") } }
    var hotKeyModifiers: Int { didSet { defaults.set(hotKeyModifiers, forKey: "hotKeyModifiers") } }
    var hotKeyEnabled: Bool { didSet { defaults.set(hotKeyEnabled, forKey: "hotKeyEnabled") } }
    /// The TUI's single-letter keys in lists (WCAG 2.1.4: they can be off).
    var singleKeyShortcuts: Bool {
        didSet { defaults.set(singleKeyShortcuts, forKey: "singleKeyShortcuts") }
    }
    var firstRunDone: Bool {
        didSet { defaults.set(firstRunDone, forKey: "firstRunDone") }
    }
    // Settings › Notifications: app preferences; the [notify]
    // keys live in the daemon's config.toml.
    /// The app posts notifications (holds `notify.claim`) while it runs.
    var notificationsInApp: Bool { didSet { defaults.set(notificationsInApp, forKey: "notificationsInApp") } }
    var quietForShownSession: Bool { didSet { defaults.set(quietForShownSession, forKey: "quietForShownSession") } }
    var groupNotificationsByProject: Bool { didSet { defaults.set(groupNotificationsByProject, forKey: "groupNotificationsByProject") } }
    var soundForApprovals: Bool { didSet { defaults.set(soundForApprovals, forKey: "soundForApprovals") } }
    /// The ambient panel, off by default.
    var ambientPanel: Bool { didSet { defaults.set(ambientPanel, forKey: "ambientPanel") } }
    /// The summary notification (Digest), on the hour or when you come back.
    var sendSummary: Bool { didSet { defaults.set(sendSummary, forKey: "sendSummary") } }
    /// How often each composer hint's key was used (`/ @ ! # ↑`): a hint
    /// fades after three (Composer README); Show Composer Hints empties it.
    var composerHintUses: [String: Int] { didSet { defaults.set(composerHintUses, forKey: "composerHintUses") } }
    /// Minimal Vim keys in the composer (Settings › Keyboard).
    var vimKeys: Bool { didSet { defaults.set(vimKeys, forKey: "vimKeys") } }
    /// View › Show Summaries: the sidebar tree's rows carry a second line,
    /// the ask or the agent's last summary. Off by default; the app's
    /// own say, the daemon never hears of it.
    var sidebarSummaries: Bool { didSet { defaults.set(sidebarSummaries, forKey: "sidebarSummaries") } }

    init(store: KeyValueStore = UserDefaults.standard) {
        self.store = store
        let defaults = store
        useExternalDaemon = defaults.bool(forKey: "useExternalDaemon")
        externalSocketPath = defaults.string(forKey: "externalSocketPath") ?? ""
        externalSSHHost = defaults.string(forKey: "externalSSHHost") ?? ""
        externalRemoteSocket = defaults.string(forKey: "externalRemoteSocket") ?? "~/.sulky/run/sulky.sock"
        hotKeyCode = defaults.object(forKey: "hotKeyCode") as? Int ?? GlobalHotKey.defaultKeyCode
        hotKeyModifiers = defaults.object(forKey: "hotKeyModifiers") as? Int ?? GlobalHotKey.defaultModifiers
        hotKeyEnabled = defaults.object(forKey: "hotKeyEnabled") as? Bool ?? true
        singleKeyShortcuts = defaults.object(forKey: "singleKeyShortcuts") as? Bool ?? true
        firstRunDone = defaults.bool(forKey: "firstRunDone")
        notificationsInApp = defaults.object(forKey: "notificationsInApp") as? Bool ?? true
        quietForShownSession = defaults.object(forKey: "quietForShownSession") as? Bool ?? true
        groupNotificationsByProject = defaults.object(forKey: "groupNotificationsByProject") as? Bool ?? true
        soundForApprovals = defaults.bool(forKey: "soundForApprovals")
        ambientPanel = defaults.bool(forKey: "ambientPanel")
        sendSummary = defaults.object(forKey: "sendSummary") as? Bool ?? true
        composerHintUses = defaults.dictionary(forKey: "composerHintUses") as? [String: Int] ?? [:]
        vimKeys = defaults.bool(forKey: "vimKeys")
        sidebarSummaries = defaults.bool(forKey: "sidebarSummaries")
    }

    /// The socket the app talks to. The bundled daemon always uses
    /// ~/.sulky: its launchd agent gets no SULKY_HOME, so one the app was
    /// started with would point at another daemon than the one it manages.
    /// A throwaway home is an external daemon.
    var socketPath: String {
        let custom = externalSocketPath.trimmingCharacters(in: .whitespaces)
        if useExternalDaemon, !sshHost.isEmpty { return SSHTunnel.localSocket(host: sshHost, remote: remoteSocket) }
        if useExternalDaemon {
            return custom.isEmpty ? SulkyClient.defaultSocketPath() : (custom as NSString).expandingTildeInPath
        }
        // A UI test of the bundled daemon's controls (Settings › Projects'
        // Add Folder…, Open in Terminal) runs them against its throwaway
        // daemon: the app is not external, its socket is the test's.
        if AppRuntime.isUITesting, let test = ProcessInfo.processInfo.environment["SULKY_TEST_SOCKET"], !test.isEmpty { return test }
        return SulkyClient.defaultSocketPath(environment: [:])
    }

    /// The SSH host of an external daemon, trimmed; empty for a local one.
    var sshHost: String { externalSSHHost.trimmingCharacters(in: .whitespaces) }

    /// The daemon's socket on the SSH host, trimmed; the default when empty.
    var remoteSocket: String {
        let r = externalRemoteSocket.trimmingCharacters(in: .whitespaces)
        return r.isEmpty ? SSHCommand.defaultRemoteSocket : r
    }

    /// Whether the app reaches its daemon over its own ssh connection.
    var tunnel: Bool { useExternalDaemon && !sshHost.isEmpty }

    /// The SULKY_HOME on this Mac that belongs to the socket
    /// (…/run/sulky.sock); nil over ssh, whose home is on another machine
    /// (the forward's socket lies in /tmp), and for a socket of no home.
    var sulkyHome: String? {
        tunnel ? nil : SulkyHome.of(socket: socketPath)
    }

    /// How Terminal.app commands reach the daemon (`DaemonReach`).
    var daemonReach: DaemonReach { .of(socket: socketPath, tunnel: tunnel) }
}
