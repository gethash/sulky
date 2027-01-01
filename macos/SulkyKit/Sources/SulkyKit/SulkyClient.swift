import Foundation
import OSLog

/// A JSON-RPC notification from the daemon: `event`, `terminal.output`,
/// `terminal.exit`. The whole frame is kept so params decode straight into
/// their type.
public struct RPCNotification: Sendable {
    public let method: String
    public let frame: Data

    /// Decodes params as T (Event for `event`, TerminalOutput, TerminalExit).
    public func params<T: Decodable>(as type: T.Type) throws -> T {
        do {
            return try JSONDecoder().decode(Frame<T>.self, from: frame).params
        } catch {
            throw SulkyError.decode("\(method): \(error)")
        }
    }

    /// The bus event of an `event` notification, nil for other methods.
    public var event: Event? {
        method == SulkyNotification.event ? try? params(as: Event.self) : nil
    }

    private struct Frame<T: Decodable>: Decodable { let params: T }
}

/// A client of the sulky daemon API: JSON-RPC 2.0 as NDJSON over the Unix
/// socket `$SULKY_HOME/run/sulky.sock`.
///
/// One instance holds at most one connection. `connect()` opens it and
/// checks the API version; `call` connects on first use. A lost connection
/// fails every waiting call with `SulkyError.disconnected` and ends the
/// notification stream; the next call connects again. Reconnecting with
/// backoff and fresh snapshots is `SulkyFeed`'s job.
public actor SulkyClient {
    public nonisolated let socketPath: String
    /// The daemon's answer to `api.version` on this connection.
    public private(set) var version: VersionResult?

    private var socket: LineSocket?
    private var generation = 0
    private var nextID = 0
    private var pending: [Int: CheckedContinuation<Data, Error>] = [:]
    private var notes: AsyncStream<RPCNotification>?
    private var notesContinuation: AsyncStream<RPCNotification>.Continuation?
    private let encoder = JSONEncoder()

    public init(socketPath: String) {
        self.socketPath = socketPath
    }

    /// A client dropped without close() still ends its connection: the
    /// reader then finishes and releases the socket.
    deinit {
        socket?.shutdown()
    }

    /// The default socket: `$SULKY_HOME/run/sulky.sock`, else `~/.sulky/run/sulky.sock`.
    public static func defaultSocketPath(environment: [String: String] = ProcessInfo.processInfo.environment) -> String {
        let home = environment["SULKY_HOME"].flatMap { $0.isEmpty ? nil : $0 }
            ?? (NSHomeDirectory() as NSString).appendingPathComponent(".sulky")
        return (home as NSString).appendingPathComponent("run/sulky.sock")
    }

    /// Opens the connection (if needed) and checks the API version. Throws
    /// `SulkyError.apiMismatch` and closes when the daemon's range does not
    /// take this app (`APIRange.compatible`): the daemon is older than
    /// `SulkyAPI.minDaemonVersion`, or its `api_min` is past `SulkyAPI.version`.
    @discardableResult
    public func connect() async throws -> VersionResult {
        if let version, socket != nil { return version }
        try open()
        let v = try await call(SulkyMethods.apiVersion)
        guard APIRange.compatible(daemonAPI: v.api, daemonMin: v.apiMin, client: SulkyAPI.version,
                                  clientMinDaemon: SulkyAPI.minDaemonVersion) else {
            close()
            throw SulkyError.apiMismatch(daemon: v.api, app: SulkyAPI.version)
        }
        version = v
        return v
    }

    /// Whether the daemon offers a method (from `api.version`). Useful
    /// before calling a method a daemon older than the app may lack.
    public func supports(_ method: String) -> Bool {
        version?.methods.contains(method) ?? false
    }

    /// Notifications of the current connection, in order. One consumer per
    /// connection; the stream ends when the connection does.
    public func notifications() throws -> AsyncStream<RPCNotification> {
        guard let notes else { throw SulkyError.disconnected(reason: "not connected") }
        return notes
    }

    /// Closes the connection. Waiting calls fail with `disconnected`.
    public func close() {
        socket?.shutdown()
        dropConnection(reason: "closed")
    }

    public func call<R>(_ method: SulkyMethod<Empty, R>) async throws -> R {
        try await call(method, Empty())
    }

    /// Calls a method. An error answer throws `SulkyError.rpc`; its
    /// `RPCError.partial(as:)` gives a partial result. Cancelling the task
    /// stops waiting (the daemon may still finish the call).
    public func call<P, R>(_ method: SulkyMethod<P, R>, _ params: P) async throws -> R {
        try await perform(method, params, cancelRemote: false)
    }

    /// Calls a read that a newer one may replace (History's pages): when
    /// the task is cancelled before the answer, the daemon is told to stop
    /// the request too (`cancel {id}`, a notification), which ends its git
    /// processes. Only for reads: a write that was cancelled may still
    /// have happened, and this would only hide that. A daemon without
    /// `cancel` ignores the notification.
    public func callCancelling<P, R>(_ method: SulkyMethod<P, R>, _ params: P) async throws -> R {
        try await perform(method, params, cancelRemote: true)
    }

    private func perform<P, R>(_ method: SulkyMethod<P, R>, _ params: P, cancelRemote: Bool) async throws -> R {
        let state = Self.signposter.beginInterval("call", id: Self.signposter.makeSignpostID(), "\(method.name, privacy: .public)")
        let start = ContinuousClock.now
        var bytes = 0
        defer {
            Self.signposter.endInterval("call", state, "\(method.name, privacy: .public) \(bytes)B")
            if Self.trace {
                let d = ContinuousClock.now - start
                let ms = Double(d.components.seconds) * 1000 + Double(d.components.attoseconds) / 1e15
                Self.logger.debug("\(method.name, privacy: .public) \(ms, format: .fixed(precision: 1), privacy: .public)ms \(bytes, privacy: .public)B")
            }
        }
        let frame = try await send(method.name, params, cancelRemote: cancelRemote)
        bytes = frame.count
        let decode = Self.signposter.beginInterval("decode", id: Self.signposter.makeSignpostID(), "\(method.name, privacy: .public) \(bytes)B")
        defer { Self.signposter.endInterval("decode", decode) }
        return try Self.decodeResult(R.self, method: method.name, from: frame)
    }

    // MARK: - Tracing

    /// Each call's round trip and its decoding show as intervals in
    /// Instruments (os_signpost, subsystem io.sulky, category api), so a
    /// slow click can be split into daemon time and decode time.
    static let signposter = OSSignposter(subsystem: "io.sulky", category: "api")
    static let logger = Logger(subsystem: "io.sulky", category: "api")
    /// Also logs "<method> <ms>ms <bytes>B" per call at debug level (the
    /// app sets it from SULKY_TRACE=1), for `log stream` without Instruments.
    nonisolated(unsafe) public static var trace = false

    // MARK: - Internals

    private func open() throws {
        guard socket == nil else { return }
        let s: LineSocket
        do {
            s = try LineSocket(path: socketPath)
        } catch {
            throw error
        }
        generation += 1
        let gen = generation
        socket = s
        let (stream, cont) = AsyncStream<RPCNotification>.makeStream(bufferingPolicy: .unbounded)
        notes = stream
        notesContinuation = cont
        Task { [weak self] in
            for await line in s.lines {
                await self?.handle(line, generation: gen)
            }
            await self?.lost(generation: gen)
        }
    }

    private func send<P: Encodable>(_ method: String, _ params: P, cancelRemote: Bool = false) async throws -> Data {
        try Task.checkCancellation()
        if socket == nil { try open() }
        guard let socket else { throw SulkyError.disconnected(reason: "not connected") }
        nextID += 1
        let id = nextID
        let gen = generation
        var data: Data
        do {
            data = try encoder.encode(Request(id: id, method: method, params: params))
        } catch {
            throw SulkyError.decode("encode \(method): \(error)")
        }
        data.append(0x0A)
        let frame = data
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Data, Error>) in
                pending[id] = cont
                Task { [weak self] in
                    do {
                        try await socket.send(frame)
                    } catch {
                        await self?.resume(id, with: .failure(error))
                    }
                }
            }
        } onCancel: {
            Task { [weak self] in await self?.cancelled(id, generation: gen, remote: cancelRemote) }
        }
    }

    /// A call's task was cancelled: it stops waiting and, when asked to
    /// and the answer has not come yet, tells the daemon on the same
    /// connection to stop the request.
    private func cancelled(_ id: Int, generation gen: Int, remote: Bool) {
        guard let cont = pending.removeValue(forKey: id) else { return }
        cont.resume(throwing: CancellationError())
        guard remote, gen == generation, let socket else { return }
        var data: Data
        do {
            data = try encoder.encode(Note(method: SulkyMethods.cancel.name, params: CancelParams(id: id)))
        } catch {
            return
        }
        data.append(0x0A)
        let frame = data
        Task { try? await socket.send(frame) }
    }

    private func resume(_ id: Int, with result: Result<Data, Error>) {
        pending.removeValue(forKey: id)?.resume(with: result)
    }

    private func handle(_ line: Data, generation gen: Int) {
        guard gen == generation else { return }
        guard let head = try? JSONDecoder().decode(Head.self, from: line) else { return }
        if let method = head.method, head.id == nil {
            notesContinuation?.yield(RPCNotification(method: method, frame: line))
        } else if let id = head.id {
            resume(id, with: .success(line))
        }
    }

    private func lost(generation gen: Int) {
        guard gen == generation else { return }
        dropConnection(reason: "the daemon closed the connection")
    }

    private func dropConnection(reason: String) {
        socket = nil
        version = nil
        notesContinuation?.finish()
        notesContinuation = nil
        notes = nil
        generation += 1
        let waiting = pending
        pending.removeAll()
        for (_, cont) in waiting {
            cont.resume(throwing: SulkyError.disconnected(reason: reason))
        }
    }

    static func decodeResult<R: Decodable>(_ type: R.Type, method: String, from frame: Data) throws -> R {
        let response: Response<R>
        do {
            response = try JSONDecoder().decode(Response<R>.self, from: frame)
        } catch {
            throw SulkyError.decode("\(method): \(error)")
        }
        if let e = response.error {
            throw SulkyError.rpc(RPCError(code: e.code, message: e.message, data: e.data))
        }
        if let result = response.result { return result }
        if let empty = Empty() as? R { return empty }
        // Go encodes an empty slice as null: a list method's null is [].
        if let list = try? JSONDecoder().decode(R.self, from: Data("[]".utf8)) { return list }
        throw SulkyError.decode("\(method): no result")
    }

    private struct Request<P: Encodable>: Encodable {
        let jsonrpc = "2.0"
        let id: Int
        let method: String
        let params: P
    }

    /// A notification to the daemon: no id, no answer.
    private struct Note<P: Encodable>: Encodable {
        let jsonrpc = "2.0"
        let method: String
        let params: P
    }

    /// Only what routing needs: an id (response) or a method (notification).
    /// Ids are numbers here because this client sends numbers.
    private struct Head: Decodable {
        let id: Int?
        let method: String?

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            id = try? c.decodeIfPresent(Int.self, forKey: .id)
            method = try c.decodeIfPresent(String.self, forKey: .method)
        }

        enum CodingKeys: String, CodingKey { case id, method }
    }

    private struct ErrorBody: Decodable {
        let code: Int
        let message: String
        let data: JSONValue?
    }

    private struct Response<R: Decodable>: Decodable {
        let result: R?
        let error: ErrorBody?

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            error = try c.decodeIfPresent(ErrorBody.self, forKey: .error)
            // A failed call's result is absent; only decode it on success.
            result = error == nil ? try c.decodeIfPresent(R.self, forKey: .result) : nil
        }

        enum CodingKeys: String, CodingKey { case result, error }
    }
}
