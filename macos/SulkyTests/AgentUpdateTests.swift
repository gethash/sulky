import Foundation
import Testing
@testable import Sulky

/// The daemon's launch agent around an update: unregistered
/// before Sparkle installs, registered again by the new version, again when
/// the daemon runs another version than the bundle, and retried after
/// “Operation not permitted”.
struct AgentUpdateTests {
    @Test func testLaunchAfterUpdateRegisters() {
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: true, agent: .notRegistered, external: false, firstRunDone: true) == .register)
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: true, agent: .notFound, external: false, firstRunDone: true) == .register)
        // Unregistering failed before the update: the usual refresh, which
        // registers again because the helper changed.
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: true, agent: .enabled, external: false, firstRunDone: true) == .refresh)
        // Waiting for the person under Login Items: registering cannot help.
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: true, agent: .requiresApproval, external: false, firstRunDone: true) == .none)
    }

    @Test func testLaunchWithoutUpdate() {
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: false, agent: .enabled, external: false, firstRunDone: true) == .refresh)
        // Not registered and no update: Uninstall… or the person turned it
        // off; the app does not bring it back on its own.
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: false, agent: .notRegistered, external: false, firstRunDone: true) == .none)
        // An external daemon and the first run leave the agent alone.
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: true, agent: .notRegistered, external: true, firstRunDone: true) == .none)
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: true, agent: .notRegistered, external: false, firstRunDone: false) == .none)
        #expect(AgentUpdate.atLaunch(pendingFromUpdate: false, agent: .enabled, external: true, firstRunDone: true) == .none)
    }

    @Test func testReregisterWhenTheDaemonRunsAnotherVersion() {
        #expect(AgentUpdate.reregisterAfterConnect(daemon: "v1.2.0", owner: "app", bundle: "v1.3.0", external: false, triedFor: nil))
        // The same version, with or without the v.
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "v1.3.0", owner: "app", bundle: "v1.3.0", external: false, triedFor: nil))
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "1.3.0", owner: "app", bundle: "v1.3.0", external: false, triedFor: nil))
        // Once per bundle version, so it cannot loop.
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "v1.2.0", owner: "app", bundle: "v1.3.0", external: false, triedFor: "v1.3.0"))
        #expect(AgentUpdate.reregisterAfterConnect(daemon: "v1.2.0", owner: "app", bundle: "v1.3.0", external: false, triedFor: "v1.2.5"))
        // Not the app's daemon, an external one, or a version unknown.
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "v1.2.0", owner: "install", bundle: "v1.3.0", external: false, triedFor: nil))
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "v1.2.0", owner: "manual", bundle: "v1.3.0", external: false, triedFor: nil))
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "v1.2.0", owner: "app", bundle: "v1.3.0", external: true, triedFor: nil))
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "v1.2.0", owner: "app", bundle: "", external: false, triedFor: nil))
        #expect(!AgentUpdate.reregisterAfterConnect(daemon: "", owner: "app", bundle: "v1.3.0", external: false, triedFor: nil))
    }

    @Test func testNotPermitted() {
        #expect(AgentUpdate.isNotPermitted(NSError(domain: NSPOSIXErrorDomain, code: Int(EPERM))))
        let wrapped = NSError(domain: "SMAppServiceErrorDomain", code: 1,
                              userInfo: [NSUnderlyingErrorKey: NSError(domain: NSPOSIXErrorDomain, code: Int(EPERM))])
        #expect(AgentUpdate.isNotPermitted(wrapped))
        #expect(AgentUpdate.isNotPermitted(NSError(domain: "x", code: 9, userInfo: [NSLocalizedDescriptionKey: "Operation not permitted"])))
        #expect(!AgentUpdate.isNotPermitted(NSError(domain: NSPOSIXErrorDomain, code: Int(ENOENT))))
        #expect(!AgentUpdate.isNotPermitted(NSError(domain: "x", code: 1, userInfo: [NSLocalizedDescriptionKey: "Invalid signature"])))
    }

    private struct Failure: Error {}

    @Test func testRetryAfterNotPermitted() async throws {
        var calls = 0
        var waits: [Duration] = []
        let eperm = NSError(domain: NSPOSIXErrorDomain, code: Int(EPERM))
        let value = try await AgentUpdate.retrying(sleep: { waits.append($0) }) { () throws -> Int in
            calls += 1
            if calls < 3 { throw eperm }
            return 7
        }
        #expect(value == 7 && calls == 3)
        #expect(waits == [.milliseconds(500), .milliseconds(500)])

        // Three attempts at most; the last error is thrown.
        calls = 0
        await #expect(throws: NSError.self) {
            try await AgentUpdate.retrying(sleep: { _ in }) { () throws -> Void in calls += 1; throw eperm }
        }
        #expect(calls == 3)

        // Other errors are not retried.
        calls = 0
        await #expect(throws: Failure.self) {
            try await AgentUpdate.retrying(sleep: { _ in }) { () throws -> Void in calls += 1; throw Failure() }
        }
        #expect(calls == 1)
    }

    @Test func testRetryNow() throws {
        var calls = 0
        var waits: [Duration] = []
        try AgentUpdate.retryingNow(sleep: { waits.append($0) }) { () throws -> Void in
            calls += 1
            if calls == 1 { throw NSError(domain: NSPOSIXErrorDomain, code: Int(EPERM)) }
        }
        #expect(calls == 2 && waits == [.milliseconds(500)])
    }

    @Test func testUpdaterOnlyInReleaseBuildsWithAKey() {
        let feed = "https://github.com/gethash/sulky/releases/latest/download/appcast.xml"
        #expect(AgentUpdate.updaterEnabled(bundleID: "io.sulky", publicKey: "pfIShU4dEXqPd5ObYNfDBiQWcXozk7estwzTnF9BamQ=", feed: feed, testing: false))
        #expect(!AgentUpdate.updaterEnabled(bundleID: "io.sulky.dev", publicKey: "pfIShU4dEXqPd5ObYNfDBiQWcXozk7estwzTnF9BamQ=", feed: feed, testing: false))
        #expect(!AgentUpdate.updaterEnabled(bundleID: "io.sulky", publicKey: "", feed: feed, testing: false))
        #expect(!AgentUpdate.updaterEnabled(bundleID: "io.sulky", publicKey: "$(SULKY_SPARKLE_PUBLIC_KEY)", feed: feed, testing: false))
        #expect(!AgentUpdate.updaterEnabled(bundleID: "io.sulky", publicKey: nil, feed: feed, testing: false))
        #expect(!AgentUpdate.updaterEnabled(bundleID: "io.sulky", publicKey: "k", feed: "http://example.invalid/a.xml", testing: false))
        #expect(!AgentUpdate.updaterEnabled(bundleID: "io.sulky", publicKey: "k", feed: feed, testing: true))
    }

    /// The test host is a development build: no updater, the menu item off.
    @Test func testNoUpdaterInTheTestHost() {
        #expect(!AppUpdater.isEnabled)
        #expect(!AppCommand.command(.checkForUpdates).isEnabled(AppModel(settings: AppSettings(store: MemoryStore()))))
    }
}
