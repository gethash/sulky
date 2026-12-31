import CryptoKit
import Foundation
import SulkyKit
import Testing

/// A folder as one .tar (board 404): regular files and folders only,
/// under the folder's own name, readable by the system's tar the way the
/// agent's GNU tar reads it, with the hash `upload.begin` asks for.
struct TarArchiveTests {
    private func scratch() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appending(path: "tar-test-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    private func write(_ text: String, to url: URL) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(text.utf8).write(to: url)
    }

    private func tar(_ args: [String]) throws -> String {
        let p = Process()
        p.executableURL = URL(filePath: "/usr/bin/tar")
        p.arguments = args
        // Names come out as they are, not as octal escapes.
        p.environment = ["LC_ALL": "en_US.UTF-8"]
        let out = Pipe()
        p.standardOutput = out
        p.standardError = Pipe()
        try p.run()
        let data = out.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        #expect(p.terminationStatus == 0)
        return String(decoding: data, as: UTF8.self)
    }

    /// Files and folders go in under the folder's name; a symlink to a file
    /// and one to a folder are left out and counted; the tar unpacks to the
    /// same bytes; its hash is the file's.
    @Test func aFolderRoundTrips() throws {
        let root = try scratch()
        defer { try? FileManager.default.removeItem(at: root) }
        let folder = root.appending(path: "assets")
        try write("hello\n", to: folder.appending(path: "a.txt"))
        try write("", to: folder.appending(path: "empty"))
        try write(String(repeating: "x", count: 1500), to: folder.appending(path: "img/logo.svg"))
        try write("café ☕", to: folder.appending(path: "Ünïcode/naïve ☕.txt"))
        try FileManager.default.createDirectory(at: folder.appending(path: "void"), withIntermediateDirectories: true)
        try FileManager.default.createSymbolicLink(at: folder.appending(path: "link.txt"), withDestinationURL: folder.appending(path: "a.txt"))
        try FileManager.default.createSymbolicLink(at: folder.appending(path: "linkdir"), withDestinationURL: folder.appending(path: "img"))

        let out = try scratch()
        defer { try? FileManager.default.removeItem(at: out) }
        var seen: [Int] = []
        let (url, summary) = try TarPacker.pack(folder: folder, into: out, limit: 1 << 20) { seen.append($0) }
        #expect(summary.name == "assets.tar" && summary.files == 4 && summary.skipped == 2)
        #expect(seen == [1, 2, 3, 4])
        #expect(try Data(contentsOf: url).count == summary.size && summary.size % 512 == 0)
        #expect(FileDigest.sha256(of: url) == summary.sha256)
        #expect(summary.sha256 == FileDigest.sha256(of: try Data(contentsOf: url)))

        let listing = try tar(["-tf", url.path]).split(separator: "\n").map(String.init)
        #expect(listing.contains("assets/") && listing.contains("assets/a.txt") && listing.contains("assets/void/"))
        #expect(listing.contains("assets/Ünïcode/naïve ☕.txt"))
        #expect(!listing.contains { $0.contains("link") } && !listing.contains { $0.contains("._") })
        #expect(listing.allSatisfy { $0.hasPrefix("assets/") })

        let unpacked = try scratch()
        defer { try? FileManager.default.removeItem(at: unpacked) }
        _ = try tar(["-xf", url.path, "-C", unpacked.path])
        #expect(try String(contentsOf: unpacked.appending(path: "assets/a.txt"), encoding: .utf8) == "hello\n")
        #expect(try Data(contentsOf: unpacked.appending(path: "assets/empty")).isEmpty)
        #expect(try String(contentsOf: unpacked.appending(path: "assets/img/logo.svg"), encoding: .utf8).count == 1500)
        #expect(try String(contentsOf: unpacked.appending(path: "assets/Ünïcode/naïve ☕.txt"), encoding: .utf8) == "café ☕")
    }

    /// A path over 100 bytes splits at a slash into ustar's prefix; one
    /// that does not split, and one over 255, travel as a pax record.
    @Test func longNamesSurvive() throws {
        let root = try scratch()
        defer { try? FileManager.default.removeItem(at: root) }
        let folder = root.appending(path: "deep")
        let splittable = (0..<4).map { _ in String(repeating: "d", count: 30) }.joined(separator: "/") + "/f.txt"
        let unsplittable = String(repeating: "n", count: 200) + ".txt"
        let longDirs = (0..<5).map { _ in String(repeating: "e", count: 60) }.joined(separator: "/")
        try write("1", to: folder.appending(path: splittable))
        try write("2", to: folder.appending(path: unsplittable))
        try write("3", to: folder.appending(path: longDirs + "/z.txt"))

        let out = try scratch()
        defer { try? FileManager.default.removeItem(at: out) }
        let (url, _) = try TarPacker.pack(folder: folder, into: out, limit: 1 << 20)
        let listing = Set(try tar(["-tf", url.path]).split(separator: "\n").map(String.init))
        #expect(listing.contains("deep/" + splittable))
        #expect(listing.contains("deep/" + unsplittable))
        #expect(listing.contains("deep/" + longDirs + "/z.txt"))

        let unpacked = try scratch()
        defer { try? FileManager.default.removeItem(at: unpacked) }
        _ = try tar(["-xf", url.path, "-C", unpacked.path])
        #expect(try String(contentsOf: unpacked.appending(path: "deep/" + unsplittable), encoding: .utf8) == "2")
        #expect(try String(contentsOf: unpacked.appending(path: "deep/" + longDirs + "/z.txt"), encoding: .utf8) == "3")
    }

    /// A ustar header is 512 bytes with a checksum its own bytes give.
    @Test func headerChecksum() {
        let h = TarHeader.blocks(name: "d/a.txt", size: 6, mode: 0o640, mtime: 1_700_000_000, directory: false)
        #expect(h.count == 512)
        let bytes = [UInt8](h)
        #expect(String(decoding: bytes[257..<262], as: UTF8.self) == "ustar")
        var sum = 0
        for (i, b) in bytes.enumerated() { sum += (148..<156).contains(i) ? 0x20 : Int(b) }
        let stored = String(decoding: bytes[148..<154], as: UTF8.self)
        #expect(Int(stored, radix: 8) == sum)
        #expect(TarHeader.padding(for: 0) == 0 && TarHeader.padding(for: 1) == 511 && TarHeader.padding(for: 512) == 0)
    }

    /// A folder over the limit is refused with its size before anything is
    /// written; so is one whose tar would pass it; a cancel leaves no file.
    @Test func limitAndCancel() throws {
        let root = try scratch()
        defer { try? FileManager.default.removeItem(at: root) }
        let folder = root.appending(path: "big")
        try write(String(repeating: "x", count: 3000), to: folder.appending(path: "a"))
        try write(String(repeating: "y", count: 3000), to: folder.appending(path: "b"))
        let out = try scratch()
        defer { try? FileManager.default.removeItem(at: out) }

        #expect(throws: TarPackError.tooBig(bytes: 6000)) { try TarPacker.pack(folder: folder, into: out, limit: 5000) }
        #expect(throws: TarPackError.self) { try TarPacker.pack(folder: folder, into: out, limit: 6100) }
        #expect(throws: TarPackError.cancelled) { try TarPacker.pack(folder: folder, into: out, limit: 1 << 20, isCancelled: { true }) }
        #expect(try FileManager.default.contentsOfDirectory(atPath: out.path).isEmpty)
    }

    /// The hash matches SHA-256's test vector, for data and for a file.
    @Test func digest() throws {
        let abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
        #expect(FileDigest.sha256(of: Data("abc".utf8)) == abc)
        let root = try scratch()
        defer { try? FileManager.default.removeItem(at: root) }
        try write("abc", to: root.appending(path: "f"))
        #expect(FileDigest.sha256(of: root.appending(path: "f")) == abc)
        #expect(FileDigest.sha256(of: root.appending(path: "missing")) == nil)
        #expect(FileDigest.sha256(of: root.appending(path: "f"), isCancelled: { true }) == nil)
    }
}
