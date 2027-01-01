import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Ports and the editor with a daemon on another machine (board 523): the
/// forwards through the app's ssh master with a stand-in for ssh, and what
/// the model offers because of them. The pure rules are SulkyCoreTests'
/// RemoteRuntimeTests.
@MainActor
struct RemoteRuntimeAppTests {
    /// What the stand-in for ssh was asked, and what it answers.
    nonisolated final class FakeSSH: @unchecked Sendable {
        private let lock = NSLock()
        private var seen: [[String]] = []
        var status: Int32 = 0
        var output = ""

        var calls: [[String]] { lock.withLock { seen } }
        /// The `-O forward` calls: each one's `-L` specs.
        var forwards: [[String]] { calls.filter { $0.contains("forward") }.map(Self.specs) }
        var cancels: [[String]] { calls.filter { $0.contains("cancel") }.map(Self.specs) }

        func run(_ args: [String]) -> (status: Int32, output: String) {
            lock.withLock { seen.append(args) }
            return (status, output)
        }

        private static func specs(_ args: [String]) -> [String] {
            args.indices.filter { args[$0] == "-L" }.map { args[$0 + 1] }
        }
    }

    nonisolated final class Counter: @unchecked Sendable {
        var next = 52010
        func take() -> Int {
            defer { next += 1 }
            return next
        }
    }

    private func ports(_ ssh: FakeSSH, free: @escaping @Sendable (Int) -> Bool = { _ in true }) -> RemotePorts {
        let counter = Counter()
        return RemotePorts(run: { args in ssh.run(args) }, isFree: free, random: { counter.take() })
    }

    private let block = PortBlock(base: 10040, size: 10)

    private func use(_ p: RemotePorts, _ port: Int, block: PortBlock?) async -> RemotePorts.Outcome {
        await p.localPort(for: port, block: block, host: "devbox", control: "/tmp/sulky-501/cm-x")
    }

    private func settle(_ what: String, _ ok: () -> Bool) async throws {
        let deadline = AwakeDeadline(seconds: 10)
        while !ok() {
            guard !deadline.passed else { throw FixtureError("timed out waiting for: \(what)") }
            await Task.yield()
        }
    }

    // MARK: Ports

    /// The first use of a port of the block forwards the whole block with
    /// one call, bound to loopback; later uses ask ssh nothing.
    @Test func theBlockForwardsOnFirstUse() async {
        let ssh = FakeSSH()
        let p = ports(ssh)
        #expect(await use(p, 10040, block: block) == .local(52010))
        #expect(ssh.forwards.count == 1 && ssh.forwards[0].count == 10)
        #expect(ssh.forwards[0].first == "127.0.0.1:52010:127.0.0.1:10040")
        #expect(ssh.calls[0].contains("-S") && ssh.calls[0].contains("devbox"))
        #expect(await use(p, 10045, block: block) == .local(52015))
        #expect(ssh.calls.count == 1)
        #expect(p.local(for: 10040) == 52010 && p.asking == nil)
    }

    /// A busy port of this Mac is skipped, never handed to ssh.
    @Test func busyLocalPortsAreSkipped() async {
        let ssh = FakeSSH()
        let p = ports(ssh) { $0 != 52010 }
        #expect(await use(p, 10040, block: PortBlock(base: 10040, size: 2)) == .local(52011))
        #expect(!ssh.forwards[0].contains { $0.contains("52010") })
    }

    /// Two clicks at once forward once.
    @Test func twoUsesAtOnceForwardOnce() async {
        let ssh = FakeSSH()
        let p = ports(ssh)
        async let a = use(p, 10040, block: block)
        async let b = use(p, 10041, block: block)
        let (x, y) = await (a, b)
        #expect(x == .local(52010) && y == .local(52011))
        #expect(ssh.forwards.count == 1)
    }

    /// A port outside the block asks, with the local port already picked,
    /// and forwards only that port after Forward Port.
    @Test func anotherPortAsksOnceAndForwardsOnlyIt() async throws {
        let ssh = FakeSSH()
        let p = ports(ssh)
        let task = Task { await use(p, 5173, block: block) }
        try await settle("the question") { p.asking != nil }
        #expect(p.asking == RemotePorts.Ask(port: 5173, local: 52010, host: "devbox", block: 10040...10049))
        #expect(ssh.calls.isEmpty)
        p.finish(forward: true)
        #expect(await task.value == .local(52010))
        #expect(ssh.forwards == [["127.0.0.1:52010:127.0.0.1:5173"]])
        // Asked once: the next use goes straight through.
        #expect(await use(p, 5173, block: block) == .local(52010))
        #expect(p.asking == nil && ssh.calls.count == 1)
    }

    @Test func declinedStaysDeclinedForTheConnection() async throws {
        let ssh = FakeSSH()
        let p = ports(ssh)
        let task = Task { await use(p, 5173, block: block) }
        try await settle("the question") { p.asking != nil }
        p.finish(forward: false)
        #expect(await task.value == .declined)
        #expect(await use(p, 5173, block: block) == .declined)
        #expect(p.asking == nil && ssh.calls.isEmpty)
        // A reconnect asks again.
        p.reset()
        let again = Task { await use(p, 5173, block: block) }
        try await settle("the question again") { p.asking != nil }
        p.finish(forward: false)
        #expect(await again.value == .declined)
    }

    /// Forwards end with the master: after a reset the next use makes them
    /// again, on fresh ports.
    @Test func aReconnectForwardsAgainOnNextUse() async {
        let ssh = FakeSSH()
        let p = ports(ssh)
        #expect(await use(p, 10040, block: PortBlock(base: 10040, size: 1)) == .local(52010))
        p.reset()
        #expect(p.local(for: 10040) == nil)
        #expect(await use(p, 10040, block: PortBlock(base: 10040, size: 1)) == .local(52011))
        #expect(ssh.forwards.count == 2)
    }

    /// A question open when the connection ends is answered no and the
    /// forward is not made on the dead master.
    @Test func aConnectionThatEndsWhileAskingMakesNoForward() async throws {
        let ssh = FakeSSH()
        let p = ports(ssh)
        let task = Task { await use(p, 5173, block: block) }
        try await settle("the question") { p.asking != nil }
        p.reset()
        #expect(await task.value == .failed(.connectionEnded))
        #expect(ssh.calls.isEmpty && p.asking == nil)
    }

    /// ssh refusing says its last line, drops what it may have opened and
    /// remembers nothing.
    @Test func aRefusedForwardSaysWhyAndIsDropped() async {
        let ssh = FakeSSH()
        ssh.status = 255
        ssh.output = "mux_client_forward: forwarding request failed: Port forwarding failed\n"
        let p = ports(ssh)
        #expect(await use(p, 10040, block: PortBlock(base: 10040, size: 2))
            == .failed(.ssh("mux_client_forward: forwarding request failed: Port forwarding failed")))
        #expect(ssh.cancels.count == 1 && p.local(for: 10040) == nil)
    }

    @Test func noFreePortIsSaid() async {
        let p = ports(FakeSSH()) { _ in false }
        #expect(await use(p, 10040, block: block) == .failed(.noFreePort))
    }

    // MARK: The model

    private func devbox() -> AppModel {
        var system = Fixtures.doctor
        (system.host, system.machineId) = ("devbox.lan", "0123456789abcdef0123456789abcdef")
        let m = AppModel.staged(status: Fixtures.status, inbox: [], system: system)
        m.settings.useExternalDaemon = true
        m.settings.externalSSHHost = "devbox"
        return m
    }

    /// Open in Browser works with the app's own ssh connection (the
    /// forward), not otherwise; a forwarded port reads host port first.
    @Test func openInBrowserNeedsTheAppsConnectionWithADaemonElsewhere() {
        let m = devbox()
        #expect(!m.filesAreLocal && !m.canOpenDevServer && m.forwardRoute == nil)
        #expect(m.forwardedLocal(ref: "shop/checkout-v2") == nil)
        m.remotePorts.stage(forwards: [10040: 52011])
        let route = m.forwardRoute
        #expect(m.canOpenDevServer && route?.host == "devbox" && route?.control.hasPrefix("/tmp/sulky-") == true)
        #expect(m.forwardedLocal(ref: "shop/checkout-v2") == 52011)
        #expect(m.portsHost == "devbox")
        // The bundled daemon is on this Mac: nothing is forwarded.
        let here = AppModel.staged(status: Fixtures.status, inbox: [])
        #expect(here.canOpenDevServer && here.forwardedLocal(ref: "shop/checkout-v2") == nil)
    }

    /// The transcript's links know their workspace, for its block.
    @Test func linksKnowTheirWorkspace() {
        #expect(devbox().daemonFiles(ref: "shop/checkout-v2").workspace == "shop/checkout-v2")
    }

    /// The workspace's block is as wide as the daemon says, from its port base.
    @Test func theBlockIsTheWorkspacesPortBaseAndTheDaemonsWidth() {
        let m = devbox()
        #expect(m.portBlock(ref: "shop/checkout-v2") == nil)
        m.remotePorts.blockSize = 10
        #expect(m.portBlock(ref: "shop/checkout-v2")?.ports == 10040...10049)
        #expect(m.portBlock(ref: "no/such") == nil)
    }

    private let vscode = RemoteEditorCommand.Outcome.resolved(.init(id: "vscode", editor: "VS Code", argv: ["code", "--remote", "ssh-remote+devbox", "/"]))

    /// The editor on this Mac names the host; the daemon's own editors are
    /// no help.
    @Test func openInEditorNamesTheEditorOnTheHost() {
        let m = devbox()
        m.editorConfig = EditorConfig(name: "auto", resolved: EditorInfo(id: "zed", name: "Zed", path: "/usr/bin/zed"), available: true)
        #expect(!m.editorAction.usable && m.editorAction.titleName == nil)
        m.remoteEditorProbes["auto"] = vscode
        #expect(m.remoteEditorPref == "auto")
        #expect(m.editorAction.usable && m.editorAction.titleName == "VS Code on devbox")
        // A set preference decides which answer counts; Off has none.
        m.editorConfig?.remote = "zed"
        #expect(m.remoteEditorPref == "zed" && !m.editorAction.usable)
        m.remoteEditorProbes["zed"] = .unavailable("Zed is not installed on this machine")
        #expect(!m.editorAction.usable)
        m.editorConfig?.remote = "off"
        #expect(!m.editorAction.usable)
    }

    /// Without the app's own connection there is no host to name.
    @Test func withoutAnSSHHostNothingOpens() {
        let m = devbox()
        m.settings.externalSSHHost = ""
        m.remoteEditorProbes["auto"] = vscode
        #expect(m.editorSSHHost == nil && !m.editorAction.usable)
    }
}
