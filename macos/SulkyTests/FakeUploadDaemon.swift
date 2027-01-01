import Foundation
import SulkyKit
@testable import Sulky

/// A daemon's upload calls without a daemon (board 404): it keeps what was
/// put, checks offset and hash the way `internal/daemon/uploads.go` does,
/// answers with the same message ids, and can drop the connection at a put
/// or hold a put until the test lets it go. Tests give it to a composer's
/// `uploads.transport`, so nothing reaches a real socket.
actor FakeUploadDaemon: UploadTransport {
    struct Held {
        var name: String
        var size: Int
        var sha: String
        var data = Data()
    }

    var maxFile = 200 << 20
    var quota = 1 << 30
    var used = 0
    /// The put (0-based, counted over all uploads) that fails with a lost connection, once.
    var failPutAt: Int?
    /// After that failure the upload is gone, as when nothing was sent for 10 minutes.
    var forgetOnFail = false
    private(set) var begins: [UploadBeginParams] = []
    private(set) var putOffsets: [Int] = []
    private(set) var aborted: [String] = []
    /// `upload.delete` calls: the workspace and the stored name.
    private(set) var deleted: [[String]] = []
    private(set) var committed: [String: Held] = [:]
    private var open: [String: Held] = [:]
    private var paused = false
    private var waiting: [CheckedContinuation<Void, Never>] = []
    private var next = 0

    func configure(max: Int? = nil, quota: Int? = nil, used: Int? = nil, failPutAt: Int? = nil, forgetOnFail: Bool? = nil) {
        if let max { maxFile = max }
        if let quota { self.quota = quota }
        if let used { self.used = used }
        if let failPutAt { self.failPutAt = failPutAt }
        if let forgetOnFail { self.forgetOnFail = forgetOnFail }
    }

    /// Puts wait until `resume()`.
    func pause() { paused = true }

    func resume() {
        paused = false
        for w in waiting { w.resume() }
        waiting = []
    }

    private func rpc(_ id: String, _ args: [String: String] = [:]) -> SulkyError {
        let message = JSONValue.object(["id": .string(id), "args": .object(args.mapValues { .string($0) })])
        return .rpc(RPCError(code: ErrorCode.app, message: "english \(id)", data: .object(["error_message": message])))
    }

    func begin(_ p: UploadBeginParams) async throws -> UploadBeginResult {
        begins.append(p)
        if p.size > maxFile { throw rpc("upload_too_large", ["name": p.name, "size": String(p.size), "limit": String(maxFile)]) }
        if p.size > quota - used { throw rpc("upload_quota", ["workspace": p.workspace, "free": String(max(quota - used, 0)), "limit": String(quota)]) }
        next += 1
        let id = "up\(next)"
        open[id] = Held(name: p.name, size: p.size, sha: p.sha256)
        return UploadBeginResult(id: id, chunk: 4 << 20, max: maxFile, free: quota - used - p.size)
    }

    func put(_ p: UploadPutParams) async throws -> UploadPutResult {
        while paused { await withCheckedContinuation { waiting.append($0) } }
        let index = putOffsets.count
        putOffsets.append(p.offset)
        if failPutAt == index {
            failPutAt = nil
            if forgetOnFail { open[p.id] = nil }
            throw SulkyError.disconnected(reason: "connection lost")
        }
        guard var held = open[p.id] else { throw rpc("upload_gone") }
        guard p.offset == held.data.count else {
            throw SulkyError.rpc(RPCError(code: RPCCode.invalidParams, message: "continue at \(held.data.count)", data: .object(["received": .number(Double(held.data.count))])))
        }
        held.data.append(p.data)
        open[p.id] = held
        return UploadPutResult(received: held.data.count)
    }

    func commit(id: String) async throws -> UploadCommitResult {
        guard let held = open[id] else { throw rpc("upload_gone") }
        guard held.data.count == held.size else {
            throw SulkyError.rpc(RPCError(code: RPCCode.invalidParams, message: "short", data: .object(["received": .number(Double(held.data.count))])))
        }
        guard FileDigest.sha256(of: held.data) == held.sha else {
            open[id] = nil
            throw rpc("upload_mismatch", ["name": held.name])
        }
        open[id] = nil
        committed[id] = held
        used += held.size
        let relative = ".sulky/uploads/\(id)-\(held.name)"
        return UploadCommitResult(path: "/home/berk/wt/\(relative)", relative: relative, name: held.name, size: held.size)
    }

    func abort(id: String) async {
        aborted.append(id)
        open[id] = nil
    }

    func delete(workspace: String, name: String) async throws {
        deleted.append([workspace, name])
    }

    func openCount() -> Int { open.count }
    func beginCount() -> Int { begins.count }
}
