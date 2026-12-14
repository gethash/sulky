import Foundation
import Testing
@testable import SulkyKit

/// Collects a feed's updates for assertions.
actor Recorder<S: Sendable> {
    private(set) var updates: [FeedUpdate<S>] = []
    func add(_ u: FeedUpdate<S>) { updates.append(u) }
    var events: [Event] { updates.compactMap { if case .event(let e) = $0 { e } else { nil } } }
    var snapshots: [S] { updates.compactMap { if case .snapshot(let s) = $0 { s } else { nil } } }
    var disconnects: Int { updates.filter { if case .disconnected = $0 { true } else { false } }.count }
}

func record<S: Sendable>(_ feed: AsyncStream<FeedUpdate<S>>) -> (Recorder<S>, Task<Void, Never>) {
    let r = Recorder<S>()
    let t = Task { for await u in feed { await r.add(u) } }
    return (r, t)
}

/// Protocol edges against a fake server: what a real daemon does not do on
/// demand.
@Suite struct ClientProtocolTests {
    @Test func callDecodesResultAndChecksVersion() async throws {
        let server = try FakeServer { method, id, _ in
            switch method {
            case "api.version": [FakeServer.version(id)]
            case "status": [FakeServer.status(id, rev: 7)]
            default: []
            }
        }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        let v = try await client.connect()
        #expect(v.api == SulkyAPI.version)
        let st = try await client.call(SulkyMethods.status)
        #expect(st.rev == 7)
        await client.close()
    }

    /// Go encodes an empty slice as null; a list method still yields [].
    @Test func nullListIsEmpty() async throws {
        let server = try FakeServer { method, id, _ in
            method == "api.version" ? [FakeServer.version(id)] : [#"{"jsonrpc":"2.0","id":\#(id),"result":null}"#]
        }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        let list = try await client.call(SulkyMethods.approvalList, ApprovalListParams(session: "s1"))
        #expect(list.isEmpty)
        await #expect(throws: SulkyError.self) { try await client.call(SulkyMethods.status) }
        await client.close()
    }

    @Test func apiMismatchFailsConnect() async throws {
        let server = try FakeServer { method, id, _ in method == "api.version" ? [FakeServer.version(id, api: 99)] : [] }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        await #expect(throws: SulkyError.apiMismatch(daemon: 99, app: SulkyAPI.version)) {
            try await client.connect()
        }
    }

    @Test func unknownMethodMeansOlderDaemon() async throws {
        let server = try FakeServer { method, id, _ in
            method == "api.version" ? [FakeServer.version(id)]
                : [#"{"jsonrpc":"2.0","id":\#(id),"error":{"code":-32601,"message":"unknown method \#(method)"}}"#]
        }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        do {
            _ = try await client.call(SulkyMethods.workspaceArchiveCheck, WorkspaceArchiveParams(workspace: "web/x"))
            Issue.record("expected an error")
        } catch let e as SulkyError {
            #expect(e.isDaemonOlder)
        }
    }

    /// config.editor and config.set_editor: Go's null lists are empty, the
    /// patch carries only the keys set, and an older daemon (no method) is
    /// told apart so the app keeps its VS Code of old.
    @Test func editorMethods() async throws {
        let patches = PatchLog()
        let server = try FakeServer { method, id, line in
            switch method {
            case "api.version": return [FakeServer.version(id)]
            case "config.editor":
                return [#"{"jsonrpc":"2.0","id":\#(id),"result":{"name":"auto","available":true,"resolved":{"id":"zed","name":"Zed","path":"/usr/local/bin/zed"},"found":[{"id":"zed","name":"Zed","path":"/usr/local/bin/zed"}],"known":null}}"#]
            case "config.set_editor":
                patches.add(line["params"] as? [String: Any] ?? [:])
                return [#"{"jsonrpc":"2.0","id":\#(id),"result":{"name":"nova","name_label":"Nova","available":false,"found":null,"known":[]}}"#]
            default:
                return [#"{"jsonrpc":"2.0","id":\#(id),"error":{"code":-32601,"message":"unknown method \#(method)"}}"#]
            }
        }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        let c = try await client.call(SulkyMethods.configEditor)
        #expect(c.available && c.resolved?.name == "Zed" && c.found.map(\.id) == ["zed"] && c.known.isEmpty && c.command.isEmpty)
        let set = try await client.call(SulkyMethods.configSetEditor, EditorPatch(name: "nova"))
        #expect(set.name == "nova" && set.nameLabel == "Nova" && !set.available && set.resolved == nil && set.found.isEmpty)
        #expect(patches.all.count == 1 && patches.all[0]["name"] as? String == "nova" && patches.all[0]["command"] == nil)
        do {
            _ = try await client.call(SulkyMethods.workspaceOpen, WorkspaceOpenParams(workspace: "web/main"))
            Issue.record("expected an error")
        } catch let e as SulkyError {
            #expect(e.isDaemonOlder)
        }
        await client.close()
    }

    @Test func partialResultFromErrorData() async throws {
        let server = try FakeServer { method, id, _ in
            method == "workspace.push"
                ? [#"{"jsonrpc":"2.0","id":\#(id),"error":{"code":-32000,"message":"push theme: rejected","data":{"pushed":["web"],"skipped":["theme: rejected"]}}}"#]
                : []
        }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        do {
            _ = try await client.call(SulkyMethods.workspacePush, WorkspaceRef(workspace: "p/feat"))
            Issue.record("expected an error")
        } catch SulkyError.rpc(let e) {
            #expect(e.message == "push theme: rejected")
            let partial = try #require(e.partial(as: WorkspacePushResult.self))
            #expect(partial.pushed == ["web"])
            #expect(partial.skipped == ["theme: rejected"])
        }
    }

    @Test func cancelStopsWaitingAndKeepsConnection() async throws {
        let server = try FakeServer { method, id, _ in
            switch method {
            case "status": [FakeServer.status(id, rev: 1)]
            default: [] // "workspace.conflicts" never answers
            }
        }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        let call = Task { try await client.call(SulkyMethods.workspaceConflicts) }
        try await Task.sleep(for: .milliseconds(100))
        call.cancel()
        await #expect(throws: CancellationError.self) { try await call.value }
        #expect(try await client.call(SulkyMethods.status).rev == 1)
    }

    /// callCancelling tells the daemon which request to stop; a plain
    /// call does not.
    @Test func cancellingCallSendsCancel() async throws {
        let seen = Box()
        let server = try FakeServer(notes: { method, line in
            if method == "cancel", let p = line["params"] as? [String: Any], let id = p["id"] as? Int { seen.add(id) }
        }) { method, id, _ in
            switch method {
            case "status": [FakeServer.status(id, rev: 1)]
            default: [] // the history never answers
            }
        }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        let plain = Task { try await client.call(SulkyMethods.workspaceConflicts) }
        try await Task.sleep(for: .milliseconds(100))
        plain.cancel()
        await #expect(throws: CancellationError.self) { try await plain.value }
        let read = Task { try await client.callCancelling(SulkyMethods.workspaceHistory, WorkspaceHistoryParams(workspace: "web/x")) }
        try await Task.sleep(for: .milliseconds(100))
        read.cancel()
        await #expect(throws: CancellationError.self) { try await read.value }
        // The notification goes out after the call stopped waiting.
        for _ in 0..<50 where seen.ids.isEmpty { try await Task.sleep(for: .milliseconds(20)) }
        #expect(seen.ids == [2], "only the history's request (the second id) is cancelled")
        #expect(try await client.call(SulkyMethods.status).rev == 1)
    }

    @Test func lostConnectionFailsWaitingCalls() async throws {
        let server = try FakeServer { _, _, _ in [] }
        defer { server.close() }
        let client = SulkyClient(socketPath: server.path)
        let call = Task { try await client.call(SulkyMethods.workspaceConflicts) }
        try await Task.sleep(for: .milliseconds(100))
        server.dropClients()
        do {
            _ = try await call.value
            Issue.record("expected disconnected")
        } catch SulkyError.disconnected {
        }
    }

    @Test func noDaemonIsConnectError() async throws {
        let client = SulkyClient(socketPath: "/tmp/sulky-no-such-dir/run/sulky.sock")
        do {
            _ = try await client.connect()
            Issue.record("expected connect error")
        } catch SulkyError.connect {
        }
    }

    @Test func defaultSocketPath() {
        #expect(SulkyClient.defaultSocketPath(environment: ["SULKY_HOME": "/tmp/sk1"]) == "/tmp/sk1/run/sulky.sock")
        #expect(SulkyClient.defaultSocketPath(environment: [:]).hasSuffix("/.sulky/run/sulky.sock"))
    }

    /// Snapshot, then only newer events; a resync brings a fresh snapshot
    /// and a dropped connection a reconnect with another one.
    @Test func feedFiltersByRevResyncsAndReconnects() async throws {
        let revs = RevCounter()
        let server = try FakeServer { method, id, _ in
            switch method {
            case "api.version": [FakeServer.version(id)]
            case "subscribe": [#"{"jsonrpc":"2.0","id":\#(id),"result":{"rev":0}}"#]
            case "status": [FakeServer.status(id, rev: revs.next())]
            default: []
            }
        }
        defer { server.close() }
        let (rec, task) = record(SulkyFeed.board(socketPath: server.path, backoff: Backoff(initial: .milliseconds(50))))
        defer { task.cancel() }

        try await eventually("first snapshot") { await rec.snapshots.count == 1 }
        #expect(await rec.snapshots.first?.rev == 10)
        server.broadcast(FakeServer.event(rev: 9, type: "session.summary"))   // older than the snapshot
        server.broadcast(FakeServer.event(rev: 11, type: "session.summary"))
        try await eventually("event 11") { await rec.events.map(\.rev) == [11] }

        server.broadcast(FakeServer.event(rev: 12, type: "resync"))
        try await eventually("snapshot after resync") { await rec.snapshots.count == 2 }
        #expect(await rec.snapshots.last?.rev == 20)
        server.broadcast(FakeServer.event(rev: 19, type: "session.summary"))
        server.broadcast(FakeServer.event(rev: 21, type: "session.summary"))
        try await eventually("event 21") { await rec.events.map(\.rev) == [11, 21] }

        server.dropClients()
        try await eventually("reconnect with a fresh snapshot") { await rec.snapshots.count == 3 }
        #expect(await rec.disconnects == 1)
        #expect(await rec.snapshots.last?.rev == 30)
    }
}

extension ClientProtocolTests {
    /// A cancelled feed closes its connection (and with it the daemon's
    /// subscription); a session switch must not leave one behind.
    @Test func cancelledFeedClosesItsConnection() async throws {
        let server = try FakeServer { method, id, _ in
            switch method {
            case "api.version": [FakeServer.version(id)]
            case "subscribe": [#"{"jsonrpc":"2.0","id":\#(id),"result":{"rev":0}}"#]
            case "status": [FakeServer.status(id, rev: 1)]
            default: []
            }
        }
        defer { server.close() }
        let (rec, task) = record(SulkyFeed.board(socketPath: server.path))
        try await eventually("snapshot") { await rec.snapshots.count == 1 }
        #expect(server.connectionCount == 1)
        task.cancel()
        try await eventually("connection closed") { server.connectionCount == 0 }
    }
}

/// 10, 20, 30, …: the rev of each status snapshot the fake hands out.
final class RevCounter: @unchecked Sendable {
    private let lock = NSLock()
    private var n = 0
    func next() -> Int {
        lock.lock()
        defer { lock.unlock() }
        n += 10
        return n
    }
}

/// The params a fake server saw, from its reader thread.
final class PatchLog: @unchecked Sendable {
    private let lock = NSLock()
    private var list: [[String: Any]] = []
    func add(_ p: [String: Any]) { lock.lock(); list.append(p); lock.unlock() }
    var all: [[String: Any]] { lock.lock(); defer { lock.unlock() }; return list }
}

/// Ids a fake server saw, from its reader thread.
final class Box: @unchecked Sendable {
    private let lock = NSLock()
    private var list: [Int] = []
    func add(_ id: Int) { lock.lock(); list.append(id); lock.unlock() }
    var ids: [Int] { lock.lock(); defer { lock.unlock() }; return list }
}
