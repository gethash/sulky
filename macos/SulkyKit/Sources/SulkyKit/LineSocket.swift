import Darwin
import Foundation

/// A Unix stream socket that reads and writes newline-delimited frames.
///
/// Reading runs on a thread of its own and hands each line to `lines` in
/// order; writing runs on a serial queue, so a large prompt never blocks a
/// cooperative thread and two frames never interleave. The descriptor is
/// closed only in deinit, so a write that races with `shutdown()` fails
/// with EPIPE instead of hitting a reused descriptor.
final class LineSocket: @unchecked Sendable {
    let path: String
    let lines: AsyncStream<Data>
    private let fd: Int32
    private let writeQueue = DispatchQueue(label: "io.sulky.kit.write")

    init(path: String) throws(SulkyError) {
        self.path = path
        let fd = Darwin.socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { throw .connect(path: path, reason: String(cString: strerror(errno))) }
        var on: Int32 = 1
        _ = setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))

        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        let capacity = MemoryLayout.size(ofValue: addr.sun_path)
        guard bytes.count < capacity else {
            Darwin.close(fd)
            throw .connect(path: path, reason: "socket path longer than \(capacity - 1) bytes")
        }
        withUnsafeMutableBytes(of: &addr.sun_path) { $0.copyBytes(from: bytes) }
        addr.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
        let rc = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                Darwin.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }
        guard rc == 0 else {
            let reason = String(cString: strerror(errno))
            Darwin.close(fd)
            throw .connect(path: path, reason: reason)
        }
        self.fd = fd

        let (stream, continuation) = AsyncStream<Data>.makeStream(bufferingPolicy: .unbounded)
        self.lines = stream
        let thread = Thread { [fd] in LineSocket.readLoop(fd: fd, into: continuation) }
        thread.name = "io.sulky.kit.read"
        thread.start()
    }

    deinit { Darwin.close(fd) }

    /// Wakes the reader (which then finishes `lines`) and makes later writes fail.
    func shutdown() { Darwin.shutdown(fd, SHUT_RDWR) }

    /// Writes one frame; data must end with a newline.
    func send(_ data: Data) async throws {
        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
            writeQueue.async { [self] in
                let failure: Int32? = data.withUnsafeBytes { raw -> Int32? in
                    guard var p = raw.baseAddress else { return nil }
                    var left = raw.count
                    while left > 0 {
                        let n = Darwin.write(fd, p, left)
                        if n < 0 {
                            if errno == EINTR { continue }
                            return errno
                        }
                        left -= n
                        p += n
                    }
                    return nil
                }
                if let failure {
                    // Half a line would corrupt the stream: close instead.
                    Darwin.shutdown(fd, SHUT_RDWR)
                    cont.resume(throwing: SulkyError.disconnected(reason: String(cString: strerror(failure))))
                } else {
                    cont.resume()
                }
            }
        }
    }

    private static func readLoop(fd: Int32, into continuation: AsyncStream<Data>.Continuation) {
        var pending = Data()
        var buffer = [UInt8](repeating: 0, count: 1 << 16)
        while true {
            let n = buffer.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress, $0.count) }
            if n < 0 && errno == EINTR { continue }
            if n <= 0 { break }
            // Only the new bytes can hold a newline: a 10 MB frame is
            // scanned once, not once per read.
            var scan = pending.endIndex
            pending.append(contentsOf: buffer[0..<n])
            var start = pending.startIndex
            while let nl = pending[scan...].firstIndex(of: 0x0A) {
                if nl > start { continuation.yield(Data(pending[start..<nl])) }
                start = pending.index(after: nl)
                scan = start
            }
            if start > pending.startIndex { pending.removeSubrange(pending.startIndex..<start) }
        }
        continuation.finish()
    }
}
