import Foundation

extension SulkyClient {
    /// `system.check` takes optional parameters (`credentials: true` also
    /// asks each project's origin, over the network); a plain call sends
    /// none of them, as `call` does for a method without parameters.
    public func call<R>(_ method: SulkyMethod<SystemCheckParams, R>) async throws -> R {
        try await call(method, SystemCheckParams())
    }
}
