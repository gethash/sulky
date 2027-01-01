import Darwin
import Foundation

/// The app's end of `sulky ssh-askpass`: a Unix socket in the app's 0700
/// directory that takes one JSON line `{"token","prompt","hint"}` per
/// connection and answers `{"answer":"yes"}` or `{"answer":""}`
/// (internal/sshhelper/askpass.go). A peer of another user or with a wrong
/// token is dropped unanswered.
///
/// A question stays open until the app answers or closes it, or the helper
/// hangs up (ssh gave up, the far end's LoginGraceTime ran out): then
/// `onClosed` lets the app take its sheet or panel down. All socket work runs
/// on one serial queue; the callbacks come from it.
nonisolated final class AskpassServer: @unchecked Sendable {
    struct Question: Sendable {
        let id: Int
        let prompt: String
        let hint: String
    }

    struct Failure: Error, CustomStringConvertible {
        let description: String
    }

    let path: String
    let token: String

    private let queue = DispatchQueue(label: "io.sulky.askpass")
    private let onQuestion: @Sendable (Question) -> Void
    private let onClosed: @Sendable (Int) -> Void
    private var listenFD: Int32 = -1
    private var acceptSource: DispatchSourceRead?
    private var connections: [Int: Connection] = [:]
    private var nextID = 0

    /// The longest request line: ssh's prompts are short; a changed-key
    /// banner never reaches askpass.
    private static let maxLine = 64 << 10

    private final class Connection {
        let fd: Int32
        var source: DispatchSourceRead?
        var buffer = Data()
        var asked = false
        init(fd: Int32) { self.fd = fd }
    }

    init(path: String, onQuestion: @escaping @Sendable (Question) -> Void, onClosed: @escaping @Sendable (Int) -> Void) throws {
        self.path = path
        var bytes = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess else {
            throw Failure(description: "no random bytes for the askpass token")
        }
        token = bytes.map { String(format: "%02x", $0) }.joined()
        self.onQuestion = onQuestion
        self.onClosed = onClosed
        try listen()
    }

    deinit {
        acceptSource?.cancel()
        for c in connections.values { c.source?.cancel() }
    }

    /// Answers a question: "yes" only when `yes`, else no. Closes it.
    func answer(_ id: Int, yes: Bool) {
        queue.async { [self] in
            guard let c = connections[id] else { return }
            let line = Data((yes ? #"{"answer":"yes"}"# : #"{"answer":""}"#).utf8 + [UInt8(ascii: "\n")])
            line.withUnsafeBytes { raw in _ = Darwin.write(c.fd, raw.baseAddress, raw.count) }
            drop(id, notify: false)
        }
    }

    /// Closes a question without an answer: a presence notice ends, a
    /// question reads as no.
    func close(_ id: Int) {
        queue.async { [self] in drop(id, notify: false) }
    }

    /// Stops listening, drops every question and removes the socket.
    func stop() {
        queue.sync {
            for id in connections.keys { drop(id, notify: false) }
            acceptSource?.cancel()
            acceptSource = nil
            listenFD = -1
            unlink(path)
        }
    }

    // MARK: Socket work, on `queue`

    private func listen() throws {
        unlink(path)
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { throw Failure(description: "askpass socket: \(String(cString: strerror(errno)))") }
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        guard bytes.count < MemoryLayout.size(ofValue: addr.sun_path) else {
            Darwin.close(fd)
            throw Failure(description: "askpass socket path too long: \(path)")
        }
        withUnsafeMutableBytes(of: &addr.sun_path) { raw in
            raw.copyBytes(from: bytes)
            raw[bytes.count] = 0
        }
        addr.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
        let bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard bound == 0, chmod(path, 0o600) == 0, Darwin.listen(fd, 8) == 0 else {
            let message = String(cString: strerror(errno))
            Darwin.close(fd)
            unlink(path)
            throw Failure(description: "askpass socket \(path): \(message)")
        }
        _ = fcntl(fd, F_SETFL, fcntl(fd, F_GETFL) | O_NONBLOCK)
        listenFD = fd
        let source = DispatchSource.makeReadSource(fileDescriptor: fd, queue: queue)
        source.setEventHandler { [weak self] in self?.acceptAll() }
        source.setCancelHandler { Darwin.close(fd) }
        acceptSource = source
        source.resume()
    }

    private func acceptAll() {
        while true {
            let fd = accept(listenFD, nil, nil)
            guard fd >= 0 else { return }
            var uid: uid_t = 0, gid: gid_t = 0
            guard getpeereid(fd, &uid, &gid) == 0, uid == getuid() else {
                Darwin.close(fd)
                continue
            }
            var on: Int32 = 1
            setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
            _ = fcntl(fd, F_SETFL, fcntl(fd, F_GETFL) | O_NONBLOCK)
            nextID += 1
            let id = nextID
            let c = Connection(fd: fd)
            connections[id] = c
            let source = DispatchSource.makeReadSource(fileDescriptor: fd, queue: queue)
            source.setEventHandler { [weak self] in self?.readable(id) }
            source.setCancelHandler { Darwin.close(fd) }
            c.source = source
            source.resume()
            // A helper that never sends its line is dropped.
            queue.asyncAfter(deadline: .now() + 5) { [weak self] in
                guard let self, let c = connections[id], !c.asked else { return }
                drop(id, notify: false)
            }
        }
    }

    private func readable(_ id: Int) {
        guard let c = connections[id] else { return }
        var chunk = [UInt8](repeating: 0, count: 4096)
        let n = Darwin.read(c.fd, &chunk, chunk.count)
        if n == 0 || (n < 0 && errno != EAGAIN && errno != EINTR) {
            // The helper hung up: an open question is gone.
            drop(id, notify: c.asked)
            return
        }
        guard n > 0, !c.asked else { return }
        c.buffer.append(contentsOf: chunk[0..<n])
        guard let nl = c.buffer.firstIndex(of: UInt8(ascii: "\n")) else {
            if c.buffer.count > Self.maxLine { drop(id, notify: false) }
            return
        }
        struct Request: Decodable {
            let token: String
            let prompt: String
            let hint: String?
        }
        guard let request = try? JSONDecoder().decode(Request.self, from: c.buffer[..<nl]),
              Self.same(request.token, token)
        else {
            drop(id, notify: false)
            return
        }
        c.buffer = Data()
        c.asked = true
        onQuestion(Question(id: id, prompt: request.prompt, hint: request.hint ?? ""))
    }

    private func drop(_ id: Int, notify: Bool) {
        guard let c = connections.removeValue(forKey: id) else { return }
        c.source?.cancel()
        if notify { onClosed(id) }
    }

    /// Compares tokens in constant time.
    private static func same(_ a: String, _ b: String) -> Bool {
        let x = Array(a.utf8), y = Array(b.utf8)
        guard x.count == y.count else { return false }
        var diff: UInt8 = 0
        for i in x.indices { diff |= x[i] ^ y[i] }
        return diff == 0
    }
}
