import CryptoKit
import Foundation
import SulkyKit

// Files that live on a daemon's other machine, fetched to this Mac
// (board 611): Quick Look, the previews, a drag out, Save a Copy…,
// Download… and the transcript's images all read the daemon's files
// through `workspace.blob` and `session.image` and then a copy kept for
// the connection (`RemoteBlobCache`), never the host's path.

/// What to fetch: a file of a workspace (a path in a repo, in a commit or in
/// an archived turn: `workspace.blob`) or an image a message names
/// (`session.image`).
nonisolated struct RemoteFileRequest: Equatable, Sendable {
    enum Source: Equatable, Sendable {
        case blob(workspace: String, repo: String, path: String, commit: String, turn: Int, session: String)
        case image(session: String, workspace: String, seq: Int, src: String)
    }

    var source: Source
    /// The file's name: what the copy and the title are called.
    var name: String
    /// A size the file may not pass (a transcript image): the fetch ends at
    /// the first piece that says so.
    var limit: Int?

    /// A file of a workspace as it is on disk now, or, with `commit`, in
    /// that commit; with `turn` and `session`, in an archived workspace's
    /// snapshot.
    static func file(workspace: String, repo: String = "", path: String, commit: String = "", turn: Int = 0, session: String = "") -> Self {
        Self(source: .blob(workspace: workspace, repo: repo, path: path, commit: commit, turn: turn, session: session),
             name: RemoteBlobPlan.fileName(path), limit: nil)
    }

    /// An image the message at `seq` names, as it wrote it.
    static func image(session: String = "", workspace: String = "", seq: Int, src: String) -> Self {
        Self(source: .image(session: session, workspace: workspace, seq: seq, src: src), name: Self.imageName(src), limit: nil)
    }

    /// The last part of the source, without a query or fragment.
    static func imageName(_ src: String) -> String {
        let bare = src.split(whereSeparator: { $0 == "?" || $0 == "#" }).first.map(String.init) ?? src
        let last = (bare.removingPercentEncoding ?? bare).split(separator: "/").last.map(String.init) ?? bare
        return RemoteBlobPlan.fileName(last)
    }

    /// Where a copy of this request may be memoized for the connection
    /// (transcript images, which lazy rows ask for again and again).
    var memoKey: String {
        switch source {
        case .blob(let w, let r, let p, let c, let t, let s): "blob\u{0}\(w)\u{0}\(r)\u{0}\(p)\u{0}\(c)\u{0}\(t)\u{0}\(s)"
        case .image(let s, let w, let q, let src): "image\u{0}\(s)\u{0}\(w)\u{0}\(q)\u{0}\(src)"
        }
    }
}

/// A fetch under way, as the progress panel and a drag read it. Observable
/// on the main actor; `cancel()` stops the transfer.
@MainActor @Observable
final class RemoteTransfer {
    enum State: Equatable {
        case running
        case done(URL)
        case failed(String)
        case cancelled
    }

    let name: String
    let host: String
    private(set) var received = 0
    /// 0 until the daemon has said how large the file is.
    private(set) var total = 0
    private(set) var state: State = .running
    @ObservationIgnored fileprivate var task: Task<URL, any Error>?
    /// Told after every piece (a drag publishes it to the Finder).
    @ObservationIgnored var onProgress: ((_ received: Int, _ total: Int) -> Void)?

    init(name: String, host: String) {
        self.name = name
        self.host = host
    }

    /// A transfer in a given state, for the gallery.
    init(name: String, host: String, received: Int, total: Int, state: State = .running) {
        self.name = name
        self.host = host
        self.received = received
        self.total = total
        self.state = state
    }

    var fraction: Double { TransferSize.fraction(received: received, total: total) }

    func cancel() {
        guard state == .running else { return }
        state = .cancelled
        task?.cancel()
    }

    /// The copy once it is whole; throws what went wrong, or cancellation.
    func wait() async throws -> URL {
        guard let task else { throw CancellationError() }
        return try await task.value
    }

    fileprivate func progress(_ received: Int, _ total: Int) {
        guard state == .running else { return }
        self.received = received
        self.total = total
        onProgress?(received, total)
    }

    fileprivate func finish(_ url: URL) {
        guard state == .running else { return }
        received = max(received, total)
        state = .done(url)
    }

    fileprivate func fail(_ message: String) {
        guard state == .running else { return }
        state = .failed(message)
    }
}

/// Why a fetch did not work, in words for a person.
nonisolated struct RemoteFileError: Error, Equatable, CustomStringConvertible {
    var description: String

    static func of(_ error: any Error) -> RemoteFileError {
        if let e = error as? RemoteFileError { return e }
        return RemoteFileError(description: SulkyError(error).description)
    }

    static func tooLarge(_ size: Int, limit: Int) -> RemoteFileError {
        let f = ByteCountFormatter()
        f.countStyle = .file
        return RemoteFileError(description: String(localized: "too large to show here (\(f.string(fromByteCount: Int64(size))), at most \(f.string(fromByteCount: Int64(limit))))", comment: "Remote file fetch: a transcript image over the limit"))
    }

    static func failure(_ f: BlobAssembly.Failure) -> RemoteFileError {
        switch f {
        case .changed:
            RemoteFileError(description: String(localized: "the file keeps changing on the daemon's machine – try again", comment: "Remote file fetch: it changed twice while it was read"))
        case .badPiece, .shortRead:
            RemoteFileError(description: String(localized: "the daemon's answer was not the file", comment: "Remote file fetch: a piece did not fit"))
        case .hashMismatch:
            RemoteFileError(description: String(localized: "the copy does not match the file's checksum", comment: "Remote file fetch: the SHA-256 differs"))
        }
    }
}

/// The app's fetching of files on a daemon's other machine: starts
/// transfers (in 1 to 4 MiB pieces, off the main actor, the hash checked at
/// the end), keeps the copies (`RemoteBlobCache`) and clears them when the
/// connection ends.
@MainActor
final class RemoteFileService {
    private weak var app: AppModel?
    let cache: RemoteBlobCache
    /// Transcript images already fetched on this connection, by request.
    private var memo: [String: URL] = [:]
    /// Transcript images being fetched, so rows that ask at once share it.
    private var flights: [String: Task<URL, any Error>] = [:]

    init(app: AppModel?, cache: RemoteBlobCache? = nil) {
        self.app = app
        let c = cache ?? RemoteBlobCache(root: RemoteBlobCache.standardRoot(bundleID: Bundle.main.bundleIdentifier ?? "io.sulky"))
        // What an earlier run left is of a connection that ended.
        if cache == nil { c.purgeAll() }
        self.cache = c
    }

    /// The daemon's machine for the cache's key: its id, else its host.
    private var machine: String {
        if let id = app?.daemonMachineID { return id }
        return "host:" + host
    }

    /// The label of the daemon's host: a folder name and the words “from devbox”.
    var host: String {
        if let h = app?.remoteHost { return h }
        let ssh = app?.settings.sshHost ?? ""
        return ssh.isEmpty ? "host" : ssh
    }

    // MARK: Transfers

    /// Starts a fetch of `request`. The copy is in the cache once the
    /// transfer is `done`; a cancelled or failed one leaves nothing.
    func start(_ request: RemoteFileRequest) -> RemoteTransfer {
        let t = RemoteTransfer(name: request.name, host: host)
        guard let client = app?.client else {
            t.fail(String(localized: "not connected", comment: "Remote file fetch: no connection to the daemon"))
            return t
        }
        let cache = cache, machine = machine, host = host
        t.task = Task { [weak t] in
            do {
                let url = try await RemoteBlobDownload.run(request, client: client, cache: cache, machine: machine, host: host) { received, total in
                    Task { @MainActor in t?.progress(received, total) }
                }
                t?.finish(url)
                return url
            } catch is CancellationError {
                t?.cancel()
                throw CancellationError()
            } catch {
                let e = RemoteFileError.of(error)
                t?.fail(e.description)
                throw e
            }
        }
        return t
    }

    /// Takes a copy as fetched already (the gallery stages a loaded image).
    func stage(_ request: RemoteFileRequest, copy: URL) {
        memo[request.memoKey] = copy
    }

    /// The copy of a request fetched earlier on this connection.
    func memoized(_ request: RemoteFileRequest) -> URL? {
        guard let url = memo[request.memoKey], FileManager.default.fileExists(atPath: url.path) else { return nil }
        return url
    }

    /// A transcript image: the memoized copy, or one fetch shared by every
    /// row that asks while it runs. Cancelling the caller does not stop it.
    func image(_ request: RemoteFileRequest) async throws -> URL {
        if let url = memoized(request) { return url }
        let key = request.memoKey
        if let flight = flights[key] { return try await flight.value }
        let transfer = start(request)
        let flight = Task { [weak self] () throws -> URL in
            let url = try await transfer.wait()
            self?.memo[key] = url
            self?.flights[key] = nil
            return url
        }
        flights[key] = flight
        do { return try await flight.value } catch {
            flights[key] = nil
            throw error
        }
    }

    /// Says in the result line what did not work.
    func report(_ text: String) {
        app?.show(ok: false, text)
    }

    // MARK: Connection

    /// The connection ended: the copies and what was memoized go.
    func connectionEnded() {
        memo = [:]
        for f in flights.values { f.cancel() }
        flights = [:]
        cache.clear(machine: machine)
    }

    /// Writes the copy to `destination` as a normal, writable file of the
    /// person's, replacing what is there (the Save panel asked).
    nonisolated static func write(copy: URL, to destination: URL) throws {
        let fm = FileManager.default
        if fm.fileExists(atPath: destination.path) { try fm.removeItem(at: destination) }
        try fm.copyItem(at: copy, to: destination)
        try fm.setAttributes([.posixPermissions: 0o644], ofItemAtPath: destination.path)
    }
}

/// The transfer itself, off the main actor.
nonisolated enum RemoteBlobDownload {
    /// The first piece asks for one byte: the size and hash that tell
    /// whether the cache has the file already.
    static let probe = 1
    static let firstPiece = 1 << 20
    /// The most `workspace.blob` returns in one answer.
    static let maxPiece = 4 << 20

    static func run(_ request: RemoteFileRequest, client: SulkyClient, cache: RemoteBlobCache, machine: String, host: String,
                    progress: @escaping @Sendable (Int, Int) -> Void) async throws -> URL {
        switch request.source {
        case .blob(let workspace, let repo, let path, let commit, let turn, let session):
            return try await blob(client: client, cache: cache, machine: machine, host: host, name: request.name, limit: request.limit, progress: progress) { offset, length in
                try await client.call(SulkyMethods.workspaceBlob, WorkspaceBlobParams(
                    workspace: workspace, repo: repo, path: path, offset: offset, length: length, commit: commit, turn: turn, session: session))
            }
        case .image(let session, let workspace, let seq, let src):
            return try await image(client: client, cache: cache, machine: machine, host: host, name: request.name, progress: progress) {
                try await client.call(SulkyMethods.sessionImage, SessionImageParams(session: session, workspace: workspace, seq: seq, src: src))
            }
        }
    }

    /// A file in pieces: written to a partial file in the cache's folder,
    /// hashed as it comes, moved into the cache when the whole file hashes to
    /// what the daemon said. A file that changed meanwhile is read again
    /// once (`BlobAssembly`).
    static func blob(client: SulkyClient, cache: RemoteBlobCache, machine: String, host: String, name: String, limit: Int? = nil,
                     progress: @Sendable (Int, Int) -> Void,
                     piece: (_ offset: Int, _ length: Int) async throws -> WorkspaceBlobResult) async throws -> URL {
        var assembly = BlobAssembly()
        var hasher = SHA256()
        var partial: URL?
        var handle: FileHandle?
        defer {
            try? handle?.close()
            if let partial { try? FileManager.default.removeItem(at: partial) }
        }
        func reset() throws {
            try handle?.close()
            handle = nil
            if let partial { try? FileManager.default.removeItem(at: partial) }
            partial = nil
            hasher = SHA256()
        }
        var offset = 0
        var length = probe
        while true {
            try Task.checkCancellation()
            let r = try await piece(offset, length)
            guard r.data.count == r.length else { throw RemoteFileError.failure(.badPiece) }
            let verdict = assembly.accept(.init(offset: r.offset, length: r.data.count, size: r.size, mtime: r.mtime, sha256: r.sha256))
            switch verdict {
            case .failed(let f): throw RemoteFileError.failure(f)
            case .restart:
                try reset()
                progress(0, 0)
                (offset, length) = (0, probe)
                continue
            case .more, .complete:
                break
            }
            if let limit, r.size > limit { throw RemoteFileError.tooLarge(r.size, limit: limit) }
            // The first piece tells the file: this machine has it already.
            if handle == nil, let hit = cache.lookup(machine: machine, sha256: r.sha256) {
                progress(r.size, r.size)
                return hit
            }
            if handle == nil {
                let url = try cache.newPartial()
                partial = url
                handle = try FileHandle(forWritingTo: url)
            }
            try handle?.write(contentsOf: r.data)
            hasher.update(data: r.data)
            progress(assembly.received, r.size)
            if case .more(let next) = verdict {
                offset = next
                length = length == probe ? firstPiece : min(length * 2, maxPiece)
                continue
            }
            let sum = hasher.finalize().map { String(format: "%02x", $0) }.joined()
            switch assembly.finish(computed: sum) {
            case .complete:
                try handle?.close()
                handle = nil
                guard let done = partial else { throw RemoteFileError.failure(.badPiece) }
                partial = nil
                return try cache.store(moving: done, machine: machine, host: host, sha256: sum, name: name)
            case .restart:
                try reset()
                progress(0, 0)
                (offset, length) = (0, probe)
            case .failed(let f):
                throw RemoteFileError.failure(f)
            case .more:
                throw RemoteFileError.failure(.badPiece)
            }
        }
    }

    /// An image in one answer: checked against its hash, stored under its
    /// name with the extension its type needs.
    static func image(client: SulkyClient, cache: RemoteBlobCache, machine: String, host: String, name: String,
                      progress: @Sendable (Int, Int) -> Void,
                      call: () async throws -> SessionImageResult) async throws -> URL {
        try Task.checkCancellation()
        let r = try await call()
        let sum = SHA256.hash(data: r.data).map { String(format: "%02x", $0) }.joined()
        guard sum == r.sha256.lowercased() else { throw RemoteFileError.failure(.hashMismatch) }
        progress(r.data.count, r.data.count)
        if let hit = cache.lookup(machine: machine, sha256: sum) { return hit }
        let url = try cache.newPartial()
        do {
            try r.data.write(to: url)
            return try cache.store(moving: url, machine: machine, host: host, sha256: sum, name: namedFor(name, mime: r.mime))
        } catch {
            try? FileManager.default.removeItem(at: url)
            throw error
        }
    }

    /// `name` with the extension of `mime` when it has none of an image's.
    static func namedFor(_ name: String, mime: String) -> String {
        let ext: String
        switch mime {
        case "image/png": ext = "png"
        case "image/jpeg": ext = "jpg"
        case "image/gif": ext = "gif"
        case "image/webp": ext = "webp"
        default: return name
        }
        return DaemonFiles.isImagePath(name) ? name : name + "." + ext
    }
}
