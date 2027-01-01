import Foundation

/// JSON-RPC error codes of the daemon besides the app's own (`ErrorCode`).
public enum RPCCode {
    public static let parseError = -32700
    public static let invalidRequest = -32600
    /// The daemon does not know the method: it is older than the app.
    public static let methodNotFound = -32601
    public static let invalidParams = -32602
    public static let internalError = -32603
}

/// An error object from the daemon. `data` carries the partial result of a
/// handler that failed part-way (the repos already committed or pushed);
/// `partial(as:)` decodes it into the method's result type.
public struct RPCError: Error, Sendable, Equatable, CustomStringConvertible {
    public var code: Int
    public var message: String
    public var data: JSONValue?

    public init(code: Int, message: String, data: JSONValue? = nil) {
        self.code = code
        self.message = message
        self.data = data
    }

    /// The partial result in `data`, if there is one and it decodes as T.
    public func partial<T: Decodable>(as type: T.Type) -> T? {
        guard let data, data != .null, let raw = try? JSONEncoder().encode(data) else { return nil }
        return try? JSONDecoder().decode(T.self, from: raw)
    }

    /// The failure in a form a client translates: `error_message` in
    /// `data`, beside a partial result's fields (internal/msg).
    public var errorMessage: Message? {
        struct Carrier: Decodable {
            var errorMessage: Message?
            enum CodingKeys: String, CodingKey { case errorMessage = "error_message" }
        }
        return partial(as: Carrier.self)?.errorMessage
    }

    /// The daemon predates the method (−32601).
    public var isMethodNotFound: Bool { code == RPCCode.methodNotFound }
    /// The change needs `confirm: true` from the person (−32010).
    public var needsConfirm: Bool { code == ErrorCode.confirm }

    public var description: String { message }
}

public enum SulkyError: Error, Sendable, Equatable, CustomStringConvertible {
    /// The socket could not be reached (no daemon, wrong path).
    case connect(path: String, reason: String)
    /// The connection ended while a call was waiting.
    case disconnected(reason: String)
    /// The daemon's API range does not take this build of SulkyKit
    /// (`APIRange.compatible`); `daemon < app` means the daemon is too old.
    case apiMismatch(daemon: Int, app: Int)
    /// The daemon answered with an error.
    case rpc(RPCError)
    /// A frame or result did not decode.
    case decode(String)

    /// Turns any error into a SulkyError (cancellation stays separate).
    public init(_ error: any Error) {
        switch error {
        case let e as SulkyError: self = e
        case let e as RPCError: self = .rpc(e)
        default: self = .decode(String(describing: error))
        }
    }

    /// True when the daemon is older than the app: an unknown method.
    public var isDaemonOlder: Bool {
        if case .rpc(let e) = self { return e.isMethodNotFound }
        if case .apiMismatch(let daemon, let app) = self { return daemon < app }
        return false
    }

    public var description: String {
        switch self {
        case .connect(let path, let reason): "daemon not reachable at \(path): \(reason)"
        case .disconnected(let reason): "connection to the daemon ended: \(reason)"
        case .apiMismatch(let daemon, let app) where daemon < app:
            "the daemon speaks API \(daemon), this app needs \(SulkyAPI.minDaemonVersion) or newer"
        case .apiMismatch(let daemon, let app): "the daemon speaks API \(daemon) and no longer takes this app's API \(app)"
        case .rpc(let e): e.message
        case .decode(let s): "unexpected answer from the daemon: \(s)"
        }
    }
}
