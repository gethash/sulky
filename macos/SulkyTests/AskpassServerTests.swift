import Darwin
import Foundation
import Testing
@testable import Sulky

/// The app's askpass server: one JSON question per connection, a token
/// that must match, an answer that is "yes" or nothing, and a hang-up the
/// app hears about.
@MainActor struct AskpassServerTests {
    /// What the server hands the app, collected across its queue.
    nonisolated private final class Inbox: @unchecked Sendable {
        private let lock = NSLock()
        private var questions: [AskpassServer.Question] = []
        private var closed: [Int] = []
        func ask(_ q: AskpassServer.Question) { lock.withLock { questions.append(q) } }
        func close(_ id: Int) { lock.withLock { closed.append(id) } }
        var asked: [AskpassServer.Question] { lock.withLock { questions } }
        var hungUp: [Int] { lock.withLock { closed } }
    }

    private func server(_ inbox: Inbox) throws -> AskpassServer {
        let path = FileManager.default.temporaryDirectory.path + "/ask-\(UUID().uuidString.prefix(8)).sock"
        return try AskpassServer(path: path, onQuestion: { inbox.ask($0) }, onClosed: { inbox.close($0) })
    }

    private func until(_ condition: () -> Bool) async throws {
        for _ in 0..<200 where !condition() { try await Task.sleep(for: .milliseconds(10)) }
    }

    /// A question with the right token reaches the app; "yes" goes back as
    /// one JSON line.
    @Test func aQuestionAndItsAnswer() async throws {
        let inbox = Inbox()
        let s = try server(inbox)
        defer { s.stop() }
        let fd = try Self.dial(s.path)
        defer { close(fd) }
        Self.send(fd, #"{"token":"\#(s.token)","prompt":"The authenticity of host 'devbox' can't be established.","hint":""}"#)
        try await until { !inbox.asked.isEmpty }
        let q = try #require(inbox.asked.first)
        #expect(q.prompt.hasPrefix("The authenticity of host"))
        #expect(q.hint == "")
        s.answer(q.id, yes: true)
        #expect(Self.readLine(fd) == #"{"answer":"yes"}"#)
    }

    /// A wrong token is dropped unanswered, and the app never sees it.
    @Test func aWrongTokenIsDropped() async throws {
        let inbox = Inbox()
        let s = try server(inbox)
        defer { s.stop() }
        let fd = try Self.dial(s.path)
        defer { close(fd) }
        Self.send(fd, #"{"token":"nope","prompt":"x","hint":""}"#)
        #expect(Self.readLine(fd) == "")
        #expect(inbox.asked.isEmpty)
    }

    /// The helper hangs up while the question is open: the app hears it.
    @Test func aHangUpClosesTheQuestion() async throws {
        let inbox = Inbox()
        let s = try server(inbox)
        defer { s.stop() }
        let fd = try Self.dial(s.path)
        Self.send(fd, #"{"token":"\#(s.token)","prompt":"Confirm user presence for key ED25519-SK SHA256:x","hint":"none"}"#)
        try await until { !inbox.asked.isEmpty }
        close(fd)
        try await until { !inbox.hungUp.isEmpty }
        #expect(inbox.hungUp == [inbox.asked[0].id])
    }

    /// The real `sulky ssh-askpass` against the server: "yes" comes out as
    /// exactly "yes\n", no as nothing and status 1.
    @Test func theGoHelperSpeaksTheSameProtocol() async throws {
        guard let bins = ProcessInfo.processInfo.environment["SULKY_TEST_BINS"],
              FileManager.default.isExecutableFile(atPath: bins + "/sulky")
        else { return }
        let inbox = Inbox()
        let s = try server(inbox)
        defer { s.stop() }
        for (yes, want, status) in [(true, "yes\n", Int32(0)), (false, "", Int32(1))] {
            let before = inbox.asked.count
            let p = Process()
            p.executableURL = URL(fileURLWithPath: bins + "/sulky")
            p.arguments = ["ssh-askpass", "Are you sure (yes/no/[fingerprint])? "]
            p.environment = ["SULKY_ASKPASS_SOCKET": s.path, "SULKY_ASKPASS_TOKEN": s.token]
            let out = Pipe()
            p.standardOutput = out
            p.standardError = FileHandle.nullDevice
            try p.run()
            try await until { inbox.asked.count > before }
            let q = try #require(inbox.asked.last)
            s.answer(q.id, yes: yes)
            let data = out.fileHandleForReading.readDataToEndOfFile()
            p.waitUntilExit()
            #expect(String(decoding: data, as: UTF8.self) == want)
            #expect(p.terminationStatus == status)
        }
    }

    // MARK: A client

    private struct DialError: Error {}

    private static func dial(_ path: String) throws -> Int32 {
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        withUnsafeMutableBytes(of: &addr.sun_path) { raw in
            raw.copyBytes(from: bytes)
            raw[bytes.count] = 0
        }
        let r = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard r == 0 else {
            close(fd)
            throw DialError()
        }
        var tv = timeval(tv_sec: 3, tv_usec: 0)
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, socklen_t(MemoryLayout<timeval>.size))
        return fd
    }

    private static func send(_ fd: Int32, _ line: String) {
        let data = Array((line + "\n").utf8)
        _ = data.withUnsafeBytes { write(fd, $0.baseAddress, $0.count) }
    }

    /// One line without its newline; "" when the server hung up.
    private static func readLine(_ fd: Int32) -> String {
        var got = [UInt8]()
        var byte: UInt8 = 0
        while read(fd, &byte, 1) == 1 {
            if byte == UInt8(ascii: "\n") { break }
            got.append(byte)
        }
        return String(decoding: got, as: UTF8.self)
    }
}
