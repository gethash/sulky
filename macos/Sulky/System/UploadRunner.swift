import Foundation
import SulkyKit

/// The calls of an upload (`upload.begin`, `put`, `commit`, `abort`, and
/// `delete` for a committed file).
/// The app's own connection carries them (`DaemonUploads`); tests give a
/// stand-in.
nonisolated protocol UploadTransport: Sendable {
    func begin(_ params: UploadBeginParams) async throws -> UploadBeginResult
    func put(_ params: UploadPutParams) async throws -> UploadPutResult
    func commit(id: String) async throws -> UploadCommitResult
    /// Best effort: an upload that is gone is no error, and nobody waits for the answer.
    func abort(id: String) async
    /// `upload.delete`: a committed file leaves the workspace's upload
    /// folder. `name` is the stored one (`UploadPlan.storedName`).
    func delete(workspace: String, name: String) async throws
}

/// Uploads over the app's client; `client` reads the current one at each call, so a
/// reconnect carries the upload on.
nonisolated struct DaemonUploads: UploadTransport {
    let client: @Sendable () async -> SulkyClient

    func begin(_ params: UploadBeginParams) async throws -> UploadBeginResult {
        try await client().call(SulkyMethods.uploadBegin, params)
    }

    func put(_ params: UploadPutParams) async throws -> UploadPutResult {
        try await client().call(SulkyMethods.uploadPut, params)
    }

    func commit(id: String) async throws -> UploadCommitResult {
        try await client().call(SulkyMethods.uploadCommit, UploadCommitParams(id: id))
    }

    func abort(id: String) async {
        _ = try? await client().call(SulkyMethods.uploadAbort, UploadAbortParams(id: id))
    }

    func delete(workspace: String, name: String) async throws {
        _ = try await client().call(SulkyMethods.uploadDelete, UploadDeleteParams(workspace: workspace, name: name))
    }
}

/// What an upload sends: a file on this Mac (a folder's tar too), or bytes
/// in memory (a paste).
nonisolated enum UploadSource: Sendable, Equatable {
    case file(URL)
    case data(Data)

    /// Up to `length` bytes from `offset`; nil when they cannot be read.
    func read(offset: Int, length: Int) -> Data? {
        switch self {
        case .data(let d):
            guard offset >= 0, offset + length <= d.count else { return nil }
            return d.subdata(in: offset..<offset + length)
        case .file(let url):
            guard let h = try? FileHandle(forReadingFrom: url) else { return nil }
            defer { try? h.close() }
            do {
                try h.seek(toOffset: UInt64(offset))
                return try h.read(upToCount: length)
            } catch {
                return nil
            }
        }
    }

    func sha256() -> String? {
        switch self {
        case .data(let d): FileDigest.sha256(of: d)
        case .file(let url): FileDigest.sha256(of: url, isCancelled: { Task.isCancelled })
        }
    }
}

/// One file's upload (board 404), off the main actor: hash, begin, put in
/// chunks, commit. It never gives up on its own after a lost connection: it
/// returns what it holds (`Checkpoint`), and a retry continues there, where
/// the daemon says it is (`UploadFailure`).
nonisolated enum UploadRunner {
    /// Where an upload stands, kept by the chip for Retry.
    struct Checkpoint: Equatable, Sendable {
        var id: String?
        var sha256: String?
        /// The chunk size the daemon offered.
        var offered = 0
        /// Bytes the daemon holds, as far as we know.
        var sent = 0
    }

    enum Outcome: Equatable, Sendable {
        case done(UploadCommitResult)
        /// The daemon will not take the file, or the Mac cannot read it.
        case refused(RemoteRefusal)
        /// Retry may help; the checkpoint says where to continue.
        case failed(UploadFailure)
        case cancelled
    }

    /// Runs (or continues) the upload of `source` as `name` into `workspace`.
    /// `progress` gets the bytes the daemon holds after each chunk.
    @concurrent static func run(workspace: String, name: String, source: UploadSource, size: Int, from start: Checkpoint,
                    transport: UploadTransport, progress: @Sendable (Int) -> Void) async -> (Outcome, Checkpoint) {
        var cp = start
        var restarts = 0
        while true {
            if Task.isCancelled { return (.cancelled, await dropped(cp, transport)) }
            if cp.sha256 == nil {
                guard let sha = source.sha256() else {
                    return Task.isCancelled ? (.cancelled, Checkpoint()) : (.refused(.unreadable), Checkpoint())
                }
                cp.sha256 = sha
            }
            if cp.id == nil {
                do {
                    let begun = try await transport.begin(UploadBeginParams(workspace: workspace, name: name, size: size, sha256: cp.sha256 ?? ""))
                    cp.id = begun.id
                    cp.offered = begun.chunk
                    cp.sent = 0
                } catch {
                    if Task.isCancelled || error is CancellationError { return (.cancelled, Checkpoint()) }
                    let failure = UploadFailure.classify(error)
                    if case .refuse(let reason) = failure.recovery(size: size, restarts: restarts) { return (.refused(reason), Checkpoint()) }
                    return (.failed(failure), cp)
                }
            }
            guard let id = cp.id else { continue }
            let plan = UploadPlan(size: size, offered: cp.offered)
            var stuck = 0
            while true {
                if Task.isCancelled { return (.cancelled, await dropped(cp, transport)) }
                do {
                    switch plan.step(at: cp.sent) {
                    case .put(let offset, let length):
                        guard let data = source.read(offset: offset, length: length), data.count == length else {
                            await transport.abort(id: id)
                            return (.failed(.other("the file changed while it was read")), Checkpoint())
                        }
                        let held = try await transport.put(UploadPutParams(id: id, offset: offset, data: data))
                        cp.sent = max(held.received, offset + length)
                        progress(cp.sent)
                    case .commit:
                        return (.done(try await transport.commit(id: id)), Checkpoint())
                    }
                } catch {
                    if Task.isCancelled || error is CancellationError { return (.cancelled, await dropped(cp, transport)) }
                    let failure = UploadFailure.classify(error)
                    switch failure.recovery(size: size, restarts: restarts) {
                    case .continueAt(let received):
                        // The same answer twice at one place is no way forward.
                        stuck = received == cp.sent ? stuck + 1 : 0
                        if stuck > 1 { return (.failed(failure), cp) }
                        cp.sent = received
                        progress(received)
                        continue
                    case .restart:
                        restarts += 1
                        cp = Checkpoint(id: nil, sha256: failure == .mismatch ? nil : cp.sha256)
                    case .refuse(let reason):
                        await transport.abort(id: id)
                        return (.refused(reason), Checkpoint())
                    case .fail:
                        return (.failed(failure), cp)
                    }
                    break
                }
            }
        }
    }

    /// The daemon is told to drop an upload that was cancelled, whatever
    /// state the task is in.
    private static func dropped(_ cp: Checkpoint, _ transport: UploadTransport) async -> Checkpoint {
        if let id = cp.id { await Task.detached { await transport.abort(id: id) }.value }
        return Checkpoint()
    }
}
