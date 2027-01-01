import CryptoKit
import Foundation

/// A folder from this Mac as one `.tar` for a daemon on another machine
/// (board 404): a folder of thousands of files is one transfer, and the
/// agent is told to unpack it. The writer is ours rather than
/// `/usr/bin/tar`: that one stores symlinks and Mac metadata (AppleDouble
/// `._` files, extended attributes) that the Go side leaves out
/// (`upload.PackDir`), and the entries here are exactly regular files and
/// folders, named under the folder's own name.
public enum TarHeader {
    static let block = 512

    /// The header blocks for one entry: a pax extended header first when the
    /// name does not fit ustar (over 100 bytes without a split at a `/`, or
    /// not ASCII), then the ustar header. Directory names end in `/`.
    public static func blocks(name: String, size: Int, mode: Int, mtime: Int, directory: Bool) -> Data {
        var out = Data()
        let full = directory && !name.hasSuffix("/") ? name + "/" : name
        var prefix = ""
        var short = full
        if !fits(full) {
            if let split = split(full) {
                (prefix, short) = split
            } else {
                // The header keeps what fits as a fallback; the real name is the pax record.
                short = String(decoding: Array(full.utf8.filter { $0 < 0x80 }.prefix(99)), as: UTF8.self)
                out.append(paxBlocks(records: [("path", full)], mtime: mtime, base: short))
            }
        }
        out.append(ustar(name: short, prefix: prefix, size: size, mode: mode, mtime: mtime, type: directory ? UInt8(ascii: "5") : UInt8(ascii: "0")))
        return out
    }

    /// The zero blocks that end an archive.
    public static var end: Data { Data(count: 2 * block) }

    /// Zeros that pad `size` bytes of content to a whole block.
    public static func padding(for size: Int) -> Int { (block - size % block) % block }

    private static func fits(_ name: String) -> Bool {
        name.utf8.count <= 100 && name.utf8.allSatisfy { $0 < 0x80 }
    }

    /// A name split at a `/` into a prefix of at most 155 bytes and a rest
    /// of at most 100, both ASCII; nil when none exists.
    private static func split(_ name: String) -> (String, String)? {
        guard name.utf8.allSatisfy({ $0 < 0x80 }), name.utf8.count <= 255 else { return nil }
        let chars = Array(name)
        var i = chars.count - 1
        // The trailing slash of a directory belongs to the name's end.
        if chars[i] == "/" { i -= 1 }
        while i > 0 {
            if chars[i] == "/" {
                let prefix = String(chars[..<i]), rest = String(chars[(i + 1)...])
                if prefix.utf8.count <= 155, rest.utf8.count <= 100, !rest.isEmpty { return (prefix, rest) }
            }
            i -= 1
        }
        return nil
    }

    private static func paxBlocks(records: [(String, String)], mtime: Int, base: String) -> Data {
        var body = Data()
        for (key, value) in records {
            let rest = " \(key)=\(value)\n"
            let payload = rest.utf8.count
            // The length counts its own digits.
            var length = payload + String(payload).count
            if String(length).count != String(payload).count { length = payload + String(length).count }
            body.append(Data("\(length)\(rest)".utf8))
        }
        let header = ustar(name: "PaxHeaders.0/" + String(base.prefix(80)), prefix: "", size: body.count, mode: 0o644, mtime: mtime, type: UInt8(ascii: "x"))
        var out = header
        out.append(body)
        out.append(Data(count: padding(for: body.count)))
        return out
    }

    private static func ustar(name: String, prefix: String, size: Int, mode: Int, mtime: Int, type: UInt8) -> Data {
        var h = [UInt8](repeating: 0, count: block)
        func put(_ s: String, at offset: Int, max: Int) {
            for (i, b) in s.utf8.prefix(max).enumerated() { h[offset + i] = b }
        }
        func octal(_ v: Int, at offset: Int, width: Int) {
            // width - 1 digits and a NUL.
            let digits = String(max(v, 0), radix: 8)
            put(String(repeating: "0", count: max(0, width - 1 - digits.count)) + digits, at: offset, max: width - 1)
        }
        put(name, at: 0, max: 100)
        octal(mode & 0o7777, at: 100, width: 8)
        octal(0, at: 108, width: 8)
        octal(0, at: 116, width: 8)
        octal(size, at: 124, width: 12)
        octal(mtime, at: 136, width: 12)
        for i in 148..<156 { h[i] = 0x20 }
        h[156] = type
        put("ustar", at: 257, max: 5)
        h[262] = 0
        put("00", at: 263, max: 2)
        put(prefix, at: 345, max: 155)
        let sum = h.reduce(0) { $0 + Int($1) }
        put(String(repeating: "0", count: max(0, 6 - String(sum, radix: 8).count)) + String(sum, radix: 8), at: 148, max: 6)
        h[154] = 0
        h[155] = 0x20
        return Data(h)
    }
}

/// What `TarPacker` made.
public struct TarSummary: Equatable, Sendable {
    /// `<folder>.tar`, the name the upload carries.
    public var name: String
    public var size: Int
    public var sha256: String
    /// Regular files packed.
    public var files: Int
    /// Symlinks and special files left out.
    public var skipped: Int
}

public enum TarPackError: Error, Equatable, Sendable {
    /// The folder holds more than the daemon would take, as these bytes.
    case tooBig(bytes: Int)
    /// A file could not be read, or shrank while it was read.
    case unreadable(String)
    case cancelled
}

public enum TarPacker {
    /// One thing to pack.
    struct Entry: Equatable {
        var url: URL
        var name: String
        var directory: Bool
        var size: Int
        var mode: Int
        var mtime: Int
    }

    /// The folder's entries under its own name, symlinks and special files
    /// counted as skipped, and the bytes of the files together.
    static func scan(_ folder: URL, isCancelled: () -> Bool) throws -> (entries: [Entry], skipped: Int, bytes: Int) {
        let fm = FileManager.default
        // The folder itself may be a link; what is inside never is followed
        // (the enumerator reports a link and does not enter it).
        let root = folder.resolvingSymlinksInPath()
        let base = folder.lastPathComponent
        guard let walk = fm.enumerator(atPath: root.path) else { throw TarPackError.unreadable(folder.path) }
        var entries = [try entry(root, name: base + "/", directory: true)]
        var skipped = 0
        var bytes = 0
        for case let rel as String in walk {
            if isCancelled() { throw TarPackError.cancelled }
            let url = root.appending(path: rel)
            guard let attrs = try? fm.attributesOfItem(atPath: url.path) else {
                throw TarPackError.unreadable(rel)
            }
            switch attrs[.type] as? FileAttributeType {
            case .typeDirectory:
                entries.append(try entry(url, name: base + "/" + rel + "/", directory: true, attrs))
            case .typeRegular:
                let e = try entry(url, name: base + "/" + rel, directory: false, attrs)
                bytes += e.size
                entries.append(e)
            default:
                skipped += 1
            }
        }
        entries.sort { $0.name < $1.name }
        return (entries, skipped, bytes)
    }

    private static func entry(_ url: URL, name: String, directory: Bool, _ known: [FileAttributeKey: Any]? = nil) throws -> Entry {
        guard let a = known ?? (try? FileManager.default.attributesOfItem(atPath: url.path)) else { throw TarPackError.unreadable(url.lastPathComponent) }
        return Entry(url: url, name: name, directory: directory,
                     size: directory ? 0 : (a[.size] as? NSNumber)?.intValue ?? 0,
                     mode: (a[.posixPermissions] as? NSNumber)?.intValue ?? (directory ? 0o755 : 0o644),
                     mtime: Int((a[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0))
    }

    /// Packs `folder` into a new tar file in `directory`, which the caller
    /// removes. It stops before writing anything when the files add up to
    /// more than `limit`; the headers add a little, so `limit` is checked
    /// again on the finished file. `progress` gets the files packed so far.
    public static func pack(folder: URL, into directory: URL, limit: Int, progress: ((Int) -> Void)? = nil,
                            isCancelled: () -> Bool = { false }) throws -> (url: URL, summary: TarSummary) {
        let (entries, skipped, bytes) = try scan(folder, isCancelled: isCancelled)
        if bytes > limit { throw TarPackError.tooBig(bytes: bytes) }
        let fm = FileManager.default
        let out = directory.appending(path: "sulky-upload-\(UUID().uuidString).tar")
        guard fm.createFile(atPath: out.path, contents: nil, attributes: [.posixPermissions: 0o600]),
              let sink = try? FileHandle(forWritingTo: out) else { throw TarPackError.unreadable(out.path) }
        var hash = SHA256()
        var written = 0
        func emit(_ data: Data) throws {
            hash.update(data: data)
            try sink.write(contentsOf: data)
            written += data.count
        }
        do {
            var files = 0
            for e in entries {
                if isCancelled() { throw TarPackError.cancelled }
                try emit(TarHeader.blocks(name: e.name, size: e.size, mode: e.mode, mtime: e.mtime, directory: e.directory))
                guard !e.directory else { continue }
                guard let src = try? FileHandle(forReadingFrom: e.url) else { throw TarPackError.unreadable(e.name) }
                defer { try? src.close() }
                // The header says what is read: a file that grew is cut, one that shrank fails.
                var left = e.size
                while left > 0 {
                    if isCancelled() { throw TarPackError.cancelled }
                    guard let chunk = try? src.read(upToCount: min(left, 1 << 20)), !chunk.isEmpty else { throw TarPackError.unreadable(e.name) }
                    try emit(chunk)
                    left -= chunk.count
                }
                try emit(Data(count: TarHeader.padding(for: e.size)))
                files += 1
                progress?(files)
            }
            try emit(TarHeader.end)
            try sink.close()
            if written > limit { throw TarPackError.tooBig(bytes: written) }
            let sha = hash.finalize().map { String(format: "%02x", $0) }.joined()
            return (out, TarSummary(name: folder.lastPathComponent + ".tar", size: written, sha256: sha, files: files, skipped: skipped))
        } catch {
            try? sink.close()
            try? fm.removeItem(at: out)
            if let e = error as? TarPackError { throw e }
            throw TarPackError.unreadable(error.localizedDescription)
        }
    }
}

/// The hash `upload.begin` asks for (SHA-256, hex).
public enum FileDigest {
    public static func sha256(of data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }

    /// Reads `url` in 1 MiB steps, so a large file never sits in memory.
    /// Returns nil when it cannot be read (or `isCancelled`).
    public static func sha256(of url: URL, isCancelled: () -> Bool = { false }) -> String? {
        guard let handle = try? FileHandle(forReadingFrom: url) else { return nil }
        defer { try? handle.close() }
        var hash = SHA256()
        while true {
            if isCancelled() { return nil }
            // read(upToCount:) answers nil at the end of the file.
            let chunk: Data?
            do { chunk = try handle.read(upToCount: 1 << 20) } catch { return nil }
            guard let chunk, !chunk.isEmpty else { break }
            hash.update(data: chunk)
        }
        return hash.finalize().map { String(format: "%02x", $0) }.joined()
    }
}
