import Foundation
import Observation
import SulkyKit

/// The log window of a daemon on another machine (board 116): the last
/// lines of its log through `system.log`, then, while Follow is on, the
/// lines its follow sends as `system.log.lines`. It reads over a connection
/// of its own, so a busy log never slows the inbox's feed; closing the
/// window ends the follow and the connection. The daemon redacts secrets
/// before it sends; the window shows what it got.
@Observable final class LogWindowModel {
    enum State: Equatable {
        case loading
        case following
        case paused
        /// The daemon was started without `--log`.
        case noLogFile
        /// A daemon without `system.log`.
        case olderDaemon
        case failed(String)
        /// The connection ended; the lines up to then stay.
        case closed
    }

    /// The last lines to ask for.
    static let lines = 200

    private(set) var buffer = LogFollowBuffer()
    private(set) var state = State.loading
    /// The log on the daemon's machine.
    private(set) var path = ""
    /// Older lines were left out to keep the answer small.
    private(set) var truncated = false

    @ObservationIgnored private let socketPath: String
    @ObservationIgnored private var client: SulkyClient?
    @ObservationIgnored private var listener: Task<Void, Never>?
    @ObservationIgnored private var followID: String?
    /// Follows this window ended: a line of theirs still under way is
    /// dropped.
    @ObservationIgnored private var ended: Set<String> = []
    @ObservationIgnored private var staged = false

    init(socketPath: String) {
        self.socketPath = socketPath
    }

    /// The gallery's window: these lines, nothing read.
    init(staged lines: [String], path: String, state: State) {
        socketPath = ""
        staged = true
        buffer.asked()
        buffer.answer(lines)
        self.path = path
        self.state = state
    }

    var following: Bool { state == .following }

    /// Reads the last lines and, with `follow`, keeps reading. Again after
    /// Follow was off: the lines start afresh from the log's end.
    func open(follow: Bool = true) async {
        guard !staged else { return }
        if state != .following { state = .loading }
        do {
            let c = try await connected()
            guard await c.supports(SulkyMethods.systemLog.name) else {
                state = .olderDaemon
                return
            }
            buffer.asked()
            followID = nil
            let r = try await c.call(SulkyMethods.systemLog, SystemLogParams(lines: Self.lines, follow: follow))
            path = r.path
            truncated = r.truncated
            followID = r.followId.isEmpty ? nil : r.followId
            buffer.answer(r.lines)
            state = follow ? .following : .paused
        } catch {
            state = Self.state(for: SulkyError(error))
        }
    }

    /// Follow off: the window keeps what it has and stops reading.
    func pause() async {
        guard !staged else { return }
        state = .paused
        guard let id = followID, let c = client else { return }
        followID = nil
        ended.insert(id)
        _ = try? await c.call(SulkyMethods.systemLogStop, SystemLogStopParams(followId: id))
    }

    /// The window closed: the follow and the connection end.
    func close() {
        guard !staged else { return }
        listener?.cancel()
        listener = nil
        let c = client, id = followID
        client = nil
        followID = nil
        Task {
            if let c, let id { _ = try? await c.call(SulkyMethods.systemLogStop, SystemLogStopParams(followId: id)) }
            await c?.close()
        }
    }

    /// Every line shown, for Copy.
    var text: String { buffer.lines.joined(separator: "\n") }

    // MARK: Internals

    /// This window's own connection, opened (again) when needed, with a
    /// listener for its follow's lines.
    private func connected() async throws -> SulkyClient {
        if let client { return client }
        let c = SulkyClient(socketPath: socketPath)
        try await c.connect()
        let notes = try await c.notifications()
        client = c
        ended = []
        listener = Task { [weak self] in
            for await note in notes where note.method == SulkyNotification.systemLogLines {
                guard let self, let p = try? note.params(as: SystemLogLines.self) else { continue }
                received(p)
            }
            self?.lost(c)
        }
        return c
    }

    private func received(_ p: SystemLogLines) {
        guard !ended.contains(p.followId) else { return }
        // Before the answer names the follow its lines wait in the buffer;
        // after it only this follow's count.
        if let id = followID, p.followId != id { return }
        guard state == .following || state == .loading else { return }
        buffer.notified(p.lines)
    }

    private func lost(_ c: SulkyClient) {
        guard client === c else { return }
        client = nil
        followID = nil
        listener = nil
        if state == .following || state == .loading { state = .closed }
    }

    static func state(for error: SulkyError) -> State {
        switch error {
        case .rpc(let e) where e.isMethodNotFound: return .olderDaemon
        case .rpc(let e) where LogErrors.noLogFile(code: e.code, message: e.message): return .noLogFile
        default: return .failed(error.description)
        }
    }
}
