import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The app around a daemon on another machine (boards 113, 116): what
/// Terminal.app commands reach, what Uninstall may delete, the mismatch
/// without Take Over, the log window's states, the keys foot. The pure
/// rules are in SulkyCoreTests' RemoteLifecycleTests.
@MainActor
struct RemoteLifecycleAppTests {
    private func overSSH() -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        m.settings.useExternalDaemon = true
        m.settings.externalSSHHost = "devbox"
        return m
    }

    /// Over ssh the socket is the forward's in /tmp: no home on this Mac
    /// (never "/" or "/tmp" for Uninstall), commands go by the socket.
    @Test func overSSHThereIsNoHomeOnThisMac() {
        let m = overSSH()
        #expect(m.settings.tunnel)
        #expect(m.settings.sulkyHome == nil)
        #expect(m.settings.daemonReach == .socket(m.settings.socketPath))
        #expect(m.settings.socketPath.hasPrefix("/tmp/"))
        #expect(m.daemonElsewhere)
    }

    @Test func theBundledDaemonGoesByItsHome() {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        #expect(!m.settings.tunnel && !m.daemonElsewhere)
        let home = m.settings.sulkyHome
        #expect(home != nil && home!.hasSuffix(".sulky"))
        #expect(m.settings.daemonReach == .home(home!))
    }

    /// An external daemon on this Mac whose machine is not known yet keeps
    /// Take Over and Console: unknown counts as here for what is offered.
    @Test func aLocalExternalDaemonKeepsTakeOver() {
        let m = AppModel.staged(status: Fixtures.status, inbox: [])
        m.settings.useExternalDaemon = true
        m.settings.externalSocketPath = "/tmp/skdev/run/sulky.sock"
        #expect(!m.daemonElsewhere)
        #expect(m.settings.sulkyHome == "/tmp/skdev")
    }

    @Test func remoteMismatchOffersUpdateStepsNotTakeOver() {
        let older = EmptyState.remoteMismatch(daemon: 1, app: 2, host: "devbox", version: "0.4.0", openSettings: {}, copySteps: {}, reconnect: {})
        #expect(older.actions.map(\.identifier) == ["", "remote.copyUpdateSteps", "remote.reconnect"])
        #expect(older.message.contains("0.4.0") && older.message.contains("devbox"))
        let newer = EmptyState.remoteMismatch(daemon: 3, app: 2, host: "devbox", version: nil, openSettings: {}, copySteps: {}, reconnect: {})
        #expect(!newer.actions.contains { $0.identifier == "remote.copyUpdateSteps" })
        #expect(m(for: .mismatch(daemon: 1, app: 2)).daemonLine.contains("devbox"))
    }

    private func m(for connection: AppModel.Connection) -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], connection: connection)
        m.settings.useExternalDaemon = true
        m.settings.externalSSHHost = "devbox"
        return m
    }

    @Test func logErrorsBecomeStates() {
        let none = SulkyError.rpc(RPCError(code: ErrorCode.app, message: "this daemon writes no log file: it was started without --log (sulky install and the app start it with --log)"))
        #expect(LogWindowModel.state(for: none) == .noLogFile)
        #expect(LogWindowModel.state(for: .rpc(RPCError(code: RPCCode.methodNotFound, message: "no such method"))) == .olderDaemon)
        guard case .failed = LogWindowModel.state(for: .disconnected(reason: "closed")) else {
            Issue.record("a dropped connection is a failure with its reason")
            return
        }
    }

    @Test func keysFootSaysKeysStayOnTheMac() {
        let foot = HarnessSettings.foot([HarnessInfo(name: "claude", auth: "subscription")], remoteHost: "devbox")
        #expect(foot.contains("devbox") && !foot.contains("Mac the daemon runs on"))
        #expect(HarnessSettings.foot([HarnessInfo(name: "claude", auth: "subscription")]).contains("Mac the daemon runs on"))
    }
}
