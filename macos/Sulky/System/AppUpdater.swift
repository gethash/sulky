import Foundation
import Sparkle

/// Updates outside Homebrew: Sparkle 2 with the appcast of the
/// latest GitHub release (SUFeedURL) and the EdDSA public key that `make
/// release` puts into the Info.plist (SUPublicEDKey). Development builds
/// carry no key and start no updater; sulky › Check for Updates… stays
/// disabled there.
///
/// Before an update is installed, the daemon's launch agent is
/// unregistered, and the new version registers it again on its first start
/// (AgentUpdate, AppModel.startDaemonIfStopped): otherwise launchd keeps
/// the old helper running, or refuses the replaced one.
final class AppUpdater: NSObject {
    static let shared = AppUpdater()

    private var controller: SPUStandardUpdaterController?

    /// Whether this build checks for updates at all.
    static var isEnabled: Bool {
        AgentUpdate.updaterEnabled(bundleID: Bundle.main.bundleIdentifier,
                                   publicKey: Bundle.main.object(forInfoDictionaryKey: "SUPublicEDKey") as? String,
                                   feed: Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") as? String,
                                   testing: AppRuntime.isTesting || AppRuntime.isUITesting)
    }

    /// Starts the updater: it checks once a day (SUEnableAutomaticChecks)
    /// and never installs without asking (SUAllowsAutomaticUpdates).
    func start() {
        guard controller == nil, Self.isEnabled else { return }
        controller = SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: self, userDriverDelegate: nil)
    }

    /// Whether sulky › Check for Updates… can run now (not while a check
    /// runs, never without an updater).
    var canCheck: Bool { controller?.updater.canCheckForUpdates ?? false }

    func checkForUpdates() {
        controller?.checkForUpdates(nil)
    }

    /// When Sparkle last checked (About › Updates); nil without an updater
    /// or before the first check.
    var lastCheck: Date? { controller?.updater.lastUpdateCheckDate }
}

extension AppUpdater: SPUUpdaterDelegate {
    /// Right before Sparkle replaces the bundle and relaunches the app.
    nonisolated func updater(_ updater: SPUUpdater, willInstallUpdate item: SUAppcastItem) {
        MainActor.assumeIsolated { DaemonService.unregisterBeforeUpdate() }
    }
}
