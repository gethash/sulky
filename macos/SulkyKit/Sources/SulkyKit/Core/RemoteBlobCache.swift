import Foundation

/// The copies this Mac keeps of files that live on a daemon's other
/// machine (board 611): a Quick Look, a preview or a transcript image
/// reads the copy, never the host's path. A copy sits at
/// `<root>/<host label>/<sha prefix>/<file name>`, read-only (0400) in
/// folders only this user enters (0700), and is known by the machine's id
/// and the file's SHA-256, so the same bytes are fetched once per
/// connection. The cache is capped (oldest use first out) and cleared when
/// the connection to the machine ends; what an earlier run of the app
/// left is gone at the next start (`purgeAll`).
public enum RemoteBlobPlan {
    /// What the cache holds by default: 500 MB.
    public static let defaultCap = 500 * 1_000_000

    /// How much of the hash names its folder.
    public static let shaPrefix = 12

    /// One copy as the cache knows it.
    public struct Entry: Equatable, Sendable {
        public var key: Key
        public var path: String
        public var size: Int
        /// A counter, not a clock: larger is more recent.
        public var used: UInt64

        public init(key: Key, path: String, size: Int, used: UInt64) {
            self.key = key
            self.path = path
            self.size = size
            self.used = used
        }
    }

    /// The machine and the whole file's hash: what makes two copies the
    /// same.
    public struct Key: Hashable, Sendable {
        public var machine: String
        public var sha256: String

        public init(machine: String, sha256: String) {
            self.machine = machine
            self.sha256 = sha256.lowercased()
        }
    }

    /// The host's folder: its label as one safe path component.
    public static func hostFolder(_ host: String) -> String {
        component(host, fallback: "host")
    }

    /// The hash's folder: its first characters, lower case, hex only.
    public static func shaFolder(_ sha256: String) -> String {
        let hex = sha256.lowercased().filter { $0.isHexDigit }
        return hex.isEmpty ? "0" : String(hex.prefix(shaPrefix))
    }

    /// A file name as one safe component: the last part of what the host
    /// names it, no path separators, nothing hidden, never empty.
    public static func fileName(_ name: String) -> String {
        let last = name.split(separator: "/", omittingEmptySubsequences: true).last.map(String.init) ?? name
        return component(last, fallback: "file")
    }

    /// Where the copy of a file lives under `root`.
    public static func location(root: URL, host: String, sha256: String, name: String) -> URL {
        root.appending(path: hostFolder(host), directoryHint: .isDirectory)
            .appending(path: shaFolder(sha256), directoryHint: .isDirectory)
            .appending(path: fileName(name), directoryHint: .notDirectory)
    }

    /// The copies to remove so that the rest fits `cap`, oldest use first,
    /// never `keeping` (the copy just stored or opened: one larger than the
    /// cap stays alone).
    public static func evictions(_ entries: [Entry], cap: Int, keeping: Key? = nil) -> [Key] {
        var total = entries.reduce(0) { $0 + $1.size }
        guard total > cap else { return [] }
        var out: [Key] = []
        for e in entries.sorted(by: { $0.used < $1.used }) where e.key != keeping {
            if total <= cap { break }
            out.append(e.key)
            total -= e.size
        }
        return out
    }

    /// A name as one path component: separators and control characters
    /// turned into `_`, leading dots dropped (nothing hidden, never `..`),
    /// at most 200 bytes of UTF-8.
    private static func component(_ s: String, fallback: String) -> String {
        var out = String(s.unicodeScalars.map { u -> Character in
            u == "/" || u == ":" || u == "\0" || u.properties.generalCategory == .control ? "_" : Character(u)
        })
        while out.hasPrefix(".") { out.removeFirst() }
        out = out.trimmingCharacters(in: .whitespaces)
        while out.utf8.count > 200 { out.removeLast() }
        return out.isEmpty ? fallback : out
    }
}

/// The disk side of `RemoteBlobPlan`: stores, finds and removes copies.
/// The root is the caller's (the app's caches folder; a test's temporary
/// folder). Safe to call from any thread.
public final class RemoteBlobCache: @unchecked Sendable {
    public let root: URL
    public let cap: Int
    private let lock = NSLock()
    private var entries: [RemoteBlobPlan.Key: RemoteBlobPlan.Entry] = [:]
    private var counter: UInt64 = 0

    public init(root: URL, cap: Int = RemoteBlobPlan.defaultCap) {
        self.root = root
        self.cap = cap
    }

    /// The cache's folder in the app's caches: `<Caches>/<bundle id>/remote`.
    public static func standardRoot(bundleID: String) -> URL {
        let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSTemporaryDirectory())
        return caches.appending(path: bundleID, directoryHint: .isDirectory).appending(path: "remote", directoryHint: .isDirectory)
    }

    /// The copy of the file with this hash from this machine, if the cache
    /// has it and it is still on disk; counts as used.
    public func lookup(machine: String, sha256: String) -> URL? {
        lock.lock()
        defer { lock.unlock() }
        let key = RemoteBlobPlan.Key(machine: machine, sha256: sha256)
        guard var e = entries[key] else { return nil }
        guard FileManager.default.fileExists(atPath: e.path) else {
            entries[key] = nil
            return nil
        }
        counter += 1
        e.used = counter
        entries[key] = e
        return URL(fileURLWithPath: e.path)
    }

    /// Moves a finished download into the cache and returns the copy: 0400
    /// in folders of 0700, the oldest copies out when the cache is over
    /// its cap. Another copy of the same file (same machine and hash)
    /// is replaced.
    @discardableResult
    public func store(moving temp: URL, machine: String, host: String, sha256: String, name: String) throws -> URL {
        lock.lock()
        defer { lock.unlock() }
        let fm = FileManager.default
        let dest = RemoteBlobPlan.location(root: root, host: host, sha256: sha256, name: name)
        let key = RemoteBlobPlan.Key(machine: machine, sha256: sha256)
        // Before the folders: removing it may take a folder it leaves empty.
        if let old = entries[key], old.path != dest.path { remove(old) }
        try makeFolders(dest.deletingLastPathComponent())
        if fm.fileExists(atPath: dest.path) { try fm.removeItem(at: dest) }
        try fm.moveItem(at: temp, to: dest)
        try fm.setAttributes([.posixPermissions: 0o400], ofItemAtPath: dest.path)
        let size = (try? fm.attributesOfItem(atPath: dest.path)[.size] as? Int) ?? 0
        counter += 1
        entries[key] = RemoteBlobPlan.Entry(key: key, path: dest.path, size: size, used: counter)
        for gone in RemoteBlobPlan.evictions(Array(entries.values), cap: cap, keeping: key) {
            if let e = entries[gone] { remove(e) }
        }
        return dest
    }

    /// An empty file in the cache's own folder (so the move into the cache
    /// stays on one volume) for a download to write into; private to this
    /// user. `store` takes it over; `purgeAll` removes what a crash left.
    public func newPartial() throws -> URL {
        lock.lock()
        defer { lock.unlock() }
        let fm = FileManager.default
        if !fm.fileExists(atPath: root.path) {
            try fm.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        }
        let url = root.appending(path: ".part-" + UUID().uuidString, directoryHint: .notDirectory)
        guard fm.createFile(atPath: url.path, contents: nil, attributes: [.posixPermissions: 0o600]) else {
            throw CocoaError(.fileWriteUnknown)
        }
        return url
    }

    /// What the cache holds, in bytes.
    public var totalSize: Int {
        lock.lock()
        defer { lock.unlock() }
        return entries.values.reduce(0) { $0 + $1.size }
    }

    /// Removes every copy of one machine: its connection ended.
    public func clear(machine: String) {
        lock.lock()
        defer { lock.unlock() }
        for e in entries.values where e.key.machine == machine { remove(e) }
    }

    /// Removes everything under the root, also what an earlier run left.
    public func purgeAll() {
        lock.lock()
        defer { lock.unlock() }
        entries = [:]
        let fm = FileManager.default
        guard let hosts = try? fm.contentsOfDirectory(at: root, includingPropertiesForKeys: nil) else { return }
        for host in hosts { removeTree(host) }
    }

    // MARK: Disk

    /// A copy and the folders it leaves empty. Another machine's entry
    /// that names the same file (same host label, hash and name) keeps it.
    private func remove(_ e: RemoteBlobPlan.Entry) {
        entries[e.key] = nil
        if entries.values.contains(where: { $0.path == e.path }) { return }
        let file = URL(fileURLWithPath: e.path)
        try? FileManager.default.removeItem(at: file)
        pruneEmpty(file.deletingLastPathComponent())
        pruneEmpty(file.deletingLastPathComponent().deletingLastPathComponent())
    }

    private func pruneEmpty(_ dir: URL) {
        guard dir.path.hasPrefix(root.path + "/") else { return }
        let rest = (try? FileManager.default.contentsOfDirectory(atPath: dir.path)) ?? ["."]
        if rest.isEmpty { try? FileManager.default.removeItem(at: dir) }
    }

    private func removeTree(_ url: URL) {
        let fm = FileManager.default
        // A 0400 file in a 0700 folder goes with its folder; make sure
        // the folders are ours to change first.
        if let walker = fm.enumerator(at: url, includingPropertiesForKeys: [.isDirectoryKey]) {
            for case let u as URL in walker where (try? u.resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true {
                try? fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: u.path)
            }
        }
        try? fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
        try? fm.removeItem(at: url)
    }

    /// `dir` and every folder above it under the root, mode 0700.
    private func makeFolders(_ dir: URL) throws {
        let fm = FileManager.default
        // The root itself is ours too.
        if !fm.fileExists(atPath: root.path) {
            try fm.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        }
        var missing: [URL] = []
        var at = dir
        while at.path != root.path, at.path.hasPrefix(root.path + "/"), !fm.fileExists(atPath: at.path) {
            missing.append(at)
            at = at.deletingLastPathComponent()
        }
        for d in missing.reversed() {
            try fm.createDirectory(at: d, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        }
    }
}
