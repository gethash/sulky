import Foundation
import SulkyKit
import Testing

/// The copies of a daemon's files on this Mac (board 611): where each
/// lives, which go when the cache is full, and the files and folders on
/// disk.
struct RemoteBlobCacheTests {
    let sha = "9f2c4d1e0a7b3c5d6e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d"

    @Test func aCopyLivesUnderItsHostAndHash() {
        let root = URL(fileURLWithPath: "/c/remote")
        #expect(RemoteBlobPlan.location(root: root, host: "devbox", sha256: sha, name: "tax-report.pdf").path
            == "/c/remote/devbox/9f2c4d1e0a7b/tax-report.pdf")
        // Upper case hex is the same folder.
        #expect(RemoteBlobPlan.shaFolder(sha.uppercased()) == "9f2c4d1e0a7b")
    }

    /// Nothing a host names can leave its folder or hide.
    @Test func namesAreOneSafeComponent() {
        #expect(RemoteBlobPlan.fileName("../../etc/passwd") == "passwd")
        #expect(RemoteBlobPlan.fileName("/var/log/shop/build.log") == "build.log")
        #expect(RemoteBlobPlan.fileName(".env") == "env")
        #expect(RemoteBlobPlan.fileName("..") == "file")
        #expect(RemoteBlobPlan.fileName("") == "file")
        #expect(RemoteBlobPlan.fileName("a:b\u{0}c") == "a_b_c")
        #expect(RemoteBlobPlan.fileName(String(repeating: "x", count: 400)).utf8.count == 200)
        #expect(RemoteBlobPlan.hostFolder("dev/box") == "dev_box")
        #expect(RemoteBlobPlan.hostFolder("") == "host")
        #expect(RemoteBlobPlan.hostFolder("..") == "host")
        #expect(RemoteBlobPlan.shaFolder("../..") == "0")
    }

    private func entry(_ n: Int, size: Int, used: UInt64) -> RemoteBlobPlan.Entry {
        RemoteBlobPlan.Entry(key: .init(machine: "m", sha256: String(n)), path: "/p/\(n)", size: size, used: used)
    }

    @Test func theOldestUseGoesFirstUntilItFits() {
        let all = [entry(1, size: 400, used: 3), entry(2, size: 400, used: 1), entry(3, size: 400, used: 2)]
        #expect(RemoteBlobPlan.evictions(all, cap: 1_200).isEmpty)
        #expect(RemoteBlobPlan.evictions(all, cap: 1_000).map(\.sha256) == ["2"])
        #expect(RemoteBlobPlan.evictions(all, cap: 500).map(\.sha256) == ["2", "3"])
        #expect(RemoteBlobPlan.evictions(all, cap: 500, keeping: .init(machine: "m", sha256: "2")).map(\.sha256) == ["3", "1"])
        // One copy over the cap stays alone.
        let big = [entry(1, size: 900, used: 1), entry(2, size: 900, used: 2)]
        #expect(RemoteBlobPlan.evictions(big, cap: 100, keeping: big[1].key).map(\.sha256) == ["1"])
    }

    // MARK: Disk

    private func scratch() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appending(path: "blobcache-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    private func download(_ dir: URL, _ bytes: Int, fill: UInt8 = 0x61) throws -> URL {
        let url = dir.appending(path: ".part-" + UUID().uuidString)
        try Data(repeating: fill, count: bytes).write(to: url)
        return url
    }

    private func mode(_ url: URL) throws -> Int {
        (try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int) ?? -1
    }

    @Test func aStoredCopyIsReadOnlyInPrivateFolders() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let cache = RemoteBlobCache(root: dir.appending(path: "remote"))
        let copy = try cache.store(moving: download(dir, 10), machine: "m1", host: "devbox", sha256: sha, name: "tax-report.pdf")
        #expect(copy.path == dir.appending(path: "remote/devbox/9f2c4d1e0a7b/tax-report.pdf").path)
        #expect(try mode(copy) == 0o400)
        #expect(try mode(copy.deletingLastPathComponent()) == 0o700)
        #expect(try mode(copy.deletingLastPathComponent().deletingLastPathComponent()) == 0o700)
        #expect(try mode(cache.root) == 0o700)
        #expect(cache.lookup(machine: "m1", sha256: sha) == copy)
        #expect(cache.lookup(machine: "m2", sha256: sha) == nil)
        #expect(cache.totalSize == 10)
    }

    @Test func aFileThatIsGoneIsNoHit() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let cache = RemoteBlobCache(root: dir.appending(path: "remote"))
        let copy = try cache.store(moving: download(dir, 10), machine: "m1", host: "devbox", sha256: sha, name: "a.bin")
        try FileManager.default.removeItem(at: copy)
        #expect(cache.lookup(machine: "m1", sha256: sha) == nil)
        #expect(cache.totalSize == 0)
    }

    /// Past the cap the least recently used copy goes, with its folders; a
    /// copy that was looked up counts as used.
    @Test func theCacheStaysUnderItsCap() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let cache = RemoteBlobCache(root: dir.appending(path: "remote"), cap: 250)
        let a = try cache.store(moving: download(dir, 100), machine: "m", host: "devbox", sha256: "aa", name: "a")
        let b = try cache.store(moving: download(dir, 100), machine: "m", host: "devbox", sha256: "bb", name: "b")
        #expect(cache.lookup(machine: "m", sha256: "aa") == a)
        let c = try cache.store(moving: download(dir, 100), machine: "m", host: "devbox", sha256: "cc", name: "c")
        #expect(cache.lookup(machine: "m", sha256: "bb") == nil && !FileManager.default.fileExists(atPath: b.path))
        #expect(!FileManager.default.fileExists(atPath: b.deletingLastPathComponent().path))
        #expect(cache.lookup(machine: "m", sha256: "aa") != nil && cache.lookup(machine: "m", sha256: "cc") == c)
        #expect(cache.totalSize == 200)
    }

    @Test func aConnectionEndingClearsItsHostOnly() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let cache = RemoteBlobCache(root: dir.appending(path: "remote"))
        let a = try cache.store(moving: download(dir, 10), machine: "m1", host: "devbox", sha256: "aa", name: "a")
        let b = try cache.store(moving: download(dir, 10), machine: "m2", host: "nas", sha256: "bb", name: "b")
        cache.clear(machine: "m1")
        #expect(!FileManager.default.fileExists(atPath: a.path) && cache.lookup(machine: "m1", sha256: "aa") == nil)
        #expect(!FileManager.default.fileExists(atPath: cache.root.appending(path: "devbox").path))
        #expect(cache.lookup(machine: "m2", sha256: "bb") == b)
    }

    /// Two machines with one host label and the same file share the copy:
    /// one of them going does not take it from the other.
    @Test func aSharedCopyStaysForTheOtherMachine() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let cache = RemoteBlobCache(root: dir.appending(path: "remote"))
        let a = try cache.store(moving: download(dir, 10), machine: "m1", host: "devbox", sha256: "aa", name: "a")
        let same = try cache.store(moving: download(dir, 10), machine: "m2", host: "devbox", sha256: "aa", name: "a")
        #expect(a == same)
        cache.clear(machine: "m1")
        #expect(FileManager.default.fileExists(atPath: same.path))
    }

    /// What an earlier run left, read-only files included, goes at the start.
    @Test func purgeAllTakesEverythingUnderTheRoot() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let first = RemoteBlobCache(root: dir.appending(path: "remote"))
        let left = try first.store(moving: download(dir, 10), machine: "m1", host: "devbox", sha256: "aa", name: "a")
        let next = RemoteBlobCache(root: dir.appending(path: "remote"))
        next.purgeAll()
        #expect(!FileManager.default.fileExists(atPath: left.path))
        #expect(try FileManager.default.contentsOfDirectory(atPath: next.root.path).isEmpty)
    }

    @Test func aSecondCopyOfTheSameFileReplacesTheFirst() throws {
        let dir = try scratch()
        defer { try? FileManager.default.removeItem(at: dir) }
        let cache = RemoteBlobCache(root: dir.appending(path: "remote"))
        _ = try cache.store(moving: download(dir, 10), machine: "m", host: "devbox", sha256: "aa", name: "a")
        let again = try cache.store(moving: download(dir, 10), machine: "m", host: "devbox", sha256: "aa", name: "renamed")
        #expect(again.lastPathComponent == "renamed" && cache.totalSize == 10)
        #expect(!FileManager.default.fileExists(atPath: again.deletingLastPathComponent().appending(path: "a").path))
    }
}
