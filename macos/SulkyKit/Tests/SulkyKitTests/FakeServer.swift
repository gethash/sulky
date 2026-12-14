import Darwin
import Foundation

/// A tiny NDJSON server on a Unix socket, for what a real daemon does not
/// do on demand: never answering, partial results, a resync. `reply` gets
/// each request (method, id, raw line) and returns the lines to send back.
final class FakeServer: @unchecked Sendable {
    let path: String
    private let fd: Int32
    private let lock = NSLock()
    private var clients: [Int32] = []
    private let reply: @Sendable (_ method: String, _ id: Int, _ line: [String: Any]) -> [String]
    /// Notifications from the client (no id): `cancel`.
    private let notes: @Sendable (_ method: String, _ line: [String: Any]) -> Void

    init(notes: @escaping @Sendable (_ method: String, _ line: [String: Any]) -> Void = { _, _ in },
         reply: @escaping @Sendable (_ method: String, _ id: Int, _ line: [String: Any]) -> [String]) throws {
        var template = Array("/tmp/skf.XXXXXX".utf8CString)
        guard let dir = mkdtemp(&template) else { throw FixtureError("mkdtemp") }
        path = String(cString: dir) + "/s.sock"
        self.reply = reply
        self.notes = notes
        fd = socket(AF_UNIX, SOCK_STREAM, 0)
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &addr.sun_path) { $0.copyBytes(from: Array(path.utf8)) }
        let size = socklen_t(MemoryLayout<sockaddr_un>.size)
        let rc = withUnsafePointer(to: &addr) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, size) } }
        guard rc == 0, listen(fd, 8) == 0 else { throw FixtureError("bind \(path)") }
        Thread { [self] in acceptLoop() }.start()
    }

    /// Sends a line to every connected client (a notification).
    func broadcast(_ line: String) {
        lock.lock()
        for c in clients { send(c, line) }
        lock.unlock()
    }

    /// Drops every connection, as a daemon restart would.
    func dropClients() {
        // Under the lock: serve() closes an fd only under it, so no fd here
        // can have been closed and reused.
        lock.lock()
        for c in clients { shutdown(c, SHUT_RDWR) }
        lock.unlock()
    }

    func close() {
        dropClients()
        shutdown(fd, SHUT_RDWR)
        Darwin.close(fd)
        try? FileManager.default.removeItem(atPath: (path as NSString).deletingLastPathComponent)
    }

    private func acceptLoop() {
        while true {
            let c = accept(fd, nil, nil)
            if c < 0 { return }
            var on: Int32 = 1
            setsockopt(c, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
            lock.lock()
            clients.append(c)
            lock.unlock()
            Thread { [self] in serve(c) }.start()
        }
    }

    private func serve(_ c: Int32) {
        var pending = Data()
        var buf = [UInt8](repeating: 0, count: 4096)
        while true {
            let n = buf.withUnsafeMutableBytes { read(c, $0.baseAddress, $0.count) }
            if n <= 0 { break }
            pending.append(contentsOf: buf[0..<n])
            while let nl = pending.firstIndex(of: 0x0A) {
                let line = pending[pending.startIndex..<nl]
                pending.removeSubrange(pending.startIndex...nl)
                guard let obj = try? JSONSerialization.jsonObject(with: Data(line)) as? [String: Any],
                      let method = obj["method"] as? String else { continue }
                guard let id = obj["id"] as? Int else {
                    notes(method, obj)
                    continue
                }
                for out in reply(method, id, obj) { send(c, out) }
            }
        }
        // Forget the fd before closing it, so a later broadcast never hits a
        // reused number that belongs to another test.
        lock.lock()
        clients.removeAll { $0 == c }
        Darwin.close(c)
        lock.unlock()
    }

    /// Connections currently open.
    var connectionCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return clients.count
    }

    private func send(_ c: Int32, _ line: String) {
        let data = Array((line + "\n").utf8)
        _ = data.withUnsafeBytes { write(c, $0.baseAddress, $0.count) }
    }

    /// The answer to api.version every fake gives, so connect() succeeds.
    static func version(_ id: Int, api: Int = 1) -> String {
        #"{"jsonrpc":"2.0","id":\#(id),"result":{"api":\#(api),"daemon":"fake","methods":["status"]}}"#
    }

    static func status(_ id: Int, rev: Int) -> String {
        #"{"jsonrpc":"2.0","id":\#(id),"result":{"rev":\#(rev),"projects":[],"rows":[]}}"#
    }

    static func event(rev: Int, type: String) -> String {
        #"{"jsonrpc":"2.0","method":"event","params":{"rev":\#(rev),"type":"\#(type)"}}"#
    }
}
