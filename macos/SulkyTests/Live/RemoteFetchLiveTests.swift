import CryptoKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Files that live on a daemon's other machine, fetched to this Mac
/// (board 611): `workspace.blob` in pieces and `session.image`, the copy in
/// the cache, a fetch that is stopped, and what the daemon refuses. The
/// fixture's daemon runs on this Mac; the service does not care, it reads
/// through the API only.
@Suite(.serialized)
struct RemoteFetchLiveTests {
    /// Bytes that differ from piece to piece.
    static func bytes(_ n: Int) -> Data {
        var x: UInt64 = 0x9E37_79B9_7F4A_7C15
        return Data((0..<n).map { _ in
            x = x &* 6364136223846793005 &+ 1442695040888963407
            return UInt8(truncatingIfNeeded: x >> 33)
        })
    }

    static func sha(_ d: Data) -> String { SHA256.hash(data: d).map { String(format: "%02x", $0) }.joined() }

    /// A service over a cache of the test's own.
    @MainActor
    static func service(_ model: AppModel) -> (RemoteFileService, URL) {
        let dir = FileManager.default.temporaryDirectory.appending(path: "remote-fetch-" + UUID().uuidString)
        return (RemoteFileService(app: model, cache: RemoteBlobCache(root: dir.appending(path: "remote"))), dir)
    }

    /// Over a few pieces: the copy is the file, read-only, named after its
    /// host's folder; a second fetch finds it in the cache; a file that is
    /// no file of the workspace fails with the daemon's words.
    @Test @MainActor func aFileComesInPiecesAndIsKeptOnce() async throws {
        try await withApp { d, model, api in
            let path = try await R4cDiffTests.workspace(d, api, model, name: "a", files: ["README.md": "hi\n"])
            let big = Self.bytes((5 << 20) + 123)
            try big.write(to: URL(fileURLWithPath: path + "/big.bin"))
            let (service, dir) = Self.service(model)
            defer { try? FileManager.default.removeItem(at: dir) }
            let repo = try #require(model.row("web/a")?.workspace.repos.first)

            let t = service.start(.file(workspace: "web/a", repo: repo.repoId, path: "big.bin"))
            let url = try await t.wait()
            #expect(try Data(contentsOf: url) == big)
            #expect(url.lastPathComponent == "big.bin" && url.path.hasPrefix(service.cache.root.path + "/"))
            #expect((try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int) == 0o400)
            #expect(t.total == big.count && t.received == big.count && t.state == .done(url))
            #expect(url.deletingLastPathComponent().lastPathComponent == String(Self.sha(big).prefix(12)))

            // The same bytes: the copy that is here, after one byte of the file.
            let again = service.start(.file(workspace: "web/a", repo: repo.repoId, path: "big.bin"))
            #expect(try await again.wait() == url)
            #expect(service.cache.totalSize == big.count)

            // A path outside the workspace: the daemon says no, nothing is left behind.
            let outside = service.start(.file(workspace: "web/a", repo: repo.repoId, path: "../../../etc/hosts"))
            await #expect(throws: RemoteFileError.self) { try await outside.wait() }
            guard case .failed(let why) = outside.state else { Issue.record("\(outside.state)"); return }
            #expect(!why.isEmpty)
            let left = try FileManager.default.contentsOfDirectory(atPath: service.cache.root.path)
            #expect(!left.contains { $0.hasPrefix(".part-") }, "\(left)")
        }
    }

    /// Esc on the panel: the transfer stops, a partial file is not kept.
    @Test @MainActor func aCancelledFetchLeavesNothing() async throws {
        try await withApp { d, model, api in
            let path = try await R4cDiffTests.workspace(d, api, model, name: "a", files: ["README.md": "hi\n"])
            try Self.bytes(40 << 20).write(to: URL(fileURLWithPath: path + "/huge.bin"))
            let (service, dir) = Self.service(model)
            defer { try? FileManager.default.removeItem(at: dir) }
            let repo = try #require(model.row("web/a")?.workspace.repos.first)

            let t = service.start(.file(workspace: "web/a", repo: repo.repoId, path: "huge.bin"))
            try await waitUntil("the first pieces") { t.received > 0 }
            t.cancel()
            await #expect(throws: CancellationError.self) { try await t.wait() }
            #expect(t.state == .cancelled && t.received < t.total)
            try await waitUntil("the partial file gone") {
                ((try? FileManager.default.contentsOfDirectory(atPath: service.cache.root.path)) ?? []).isEmpty
            }
            #expect(service.cache.totalSize == 0)
        }
    }

    /// An image a message names outside the workspace: `session.image`,
    /// checked, kept once per request; the same file named inside the repo
    /// comes through `workspace.blob`; a file that is no image is refused.
    @Test @MainActor func anImageComesThroughTheMessageThatNamesIt() async throws {
        try await withApp { d, model, api in
            let path = try await R4cDiffTests.workspace(d, api, model, name: "a", files: ["README.md": "hi\n"])
            // A 1×1 PNG, outside the workspace (an agent's /tmp screenshot) and inside it.
            let png = Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")!
            let shot = d.home + "/shot.png"
            try png.write(to: URL(fileURLWithPath: shot))
            try png.write(to: URL(fileURLWithPath: path + "/inside.png"))
            let notes = d.home + "/notes.txt"
            try Data("not a picture".utf8).write(to: URL(fileURLWithPath: notes))
            let prompt = "look at ![shot](\(shot)) and ![in](\(path)/inside.png) and \(notes) please"
            let session = try await startSession(api, workspace: "web/a", prompt: prompt, create: false)
            var seq = 0
            try await waitUntil("the message") {
                let t = try await api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: session))
                seq = t.entries.last { $0.kind == "message" && $0.text.hasSuffix(prompt) }?.seq ?? 0
                return seq != 0
            }
            let (service, dir) = Self.service(model)
            defer { try? FileManager.default.removeItem(at: dir) }
            let scope = RemoteFilesScope(service: service, workspace: "web/a", session: session)
            let files = DaemonFiles(local: false, host: "devbox", roots: [path])

            let outside = try #require(scope.request(files.imageSource(shot), seq: seq))
            let url = try await service.image(outside)
            #expect(try Data(contentsOf: url) == png && url.lastPathComponent == "shot.png")
            #expect(service.memoized(outside) == url)
            #expect(try await service.image(outside) == url)

            let inside = try #require(scope.request(files.imageSource(path + "/inside.png"), seq: seq))
            #expect(inside.limit == RemoteFilesScope.maxImage)
            let inUrl = try await service.image(inside)
            // The same bytes are one copy.
            let inBytes = try Data(contentsOf: inUrl)
            #expect(inUrl == url || inBytes == png)

            // The message does not name this one; and a text file is no image.
            let unnamed = RemoteFileRequest.image(session: session, seq: seq, src: d.home + "/other.png")
            await #expect(throws: RemoteFileError.self) { _ = try await service.start(unnamed).wait() }
            let text = RemoteFileRequest.image(session: session, seq: seq, src: notes)
            await #expect(throws: RemoteFileError.self) { _ = try await service.start(text).wait() }
        }
    }

    /// An image over the transcript's limit is refused at the first piece.
    @Test @MainActor func aTranscriptImageOverTheLimitIsNotFetched() async throws {
        try await withApp { d, model, api in
            let path = try await R4cDiffTests.workspace(d, api, model, name: "a", files: ["README.md": "hi\n"])
            try Self.bytes(300).write(to: URL(fileURLWithPath: path + "/small.png"))
            let (service, dir) = Self.service(model)
            defer { try? FileManager.default.removeItem(at: dir) }
            let repo = try #require(model.row("web/a")?.workspace.repos.first)
            var r = RemoteFileRequest.file(workspace: "web/a", repo: repo.repoId, path: "small.png")
            r.limit = 100
            let t = service.start(r)
            await #expect(throws: RemoteFileError.self) { _ = try await t.wait() }
            guard case .failed(let why) = t.state else { Issue.record("\(t.state)"); return }
            #expect(why.contains("too large"))
            #expect(service.cache.totalSize == 0)
        }
    }

    /// The copies go with the connection.
    @Test @MainActor func theCopiesGoWhenTheConnectionEnds() async throws {
        try await withApp { d, model, api in
            let path = try await R4cDiffTests.workspace(d, api, model, name: "a", files: ["README.md": "hi\n"])
            try Self.bytes(2000).write(to: URL(fileURLWithPath: path + "/a.bin"))
            let (service, dir) = Self.service(model)
            defer { try? FileManager.default.removeItem(at: dir) }
            let repo = try #require(model.row("web/a")?.workspace.repos.first)
            let url = try await service.start(.file(workspace: "web/a", repo: repo.repoId, path: "a.bin")).wait()
            #expect(FileManager.default.fileExists(atPath: url.path))
            service.connectionEnded()
            #expect(!FileManager.default.fileExists(atPath: url.path) && service.cache.totalSize == 0)
        }
    }
}
