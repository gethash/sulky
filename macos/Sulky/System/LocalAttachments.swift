import Foundation
import ImageIO
import SulkyKit
import UniformTypeIdentifiers

/// Files on this Mac read for a daemon that cannot read them by path
/// (board 404; the rule: `RemoteAttach`). Runs off the main thread: a file
/// is stat'ed first and never read past `RemoteAttach.readCap`.
nonisolated enum LocalAttachments {
    /// How a file from this Mac goes.
    enum Read: Equatable, Sendable {
        /// Within the prompt: a picture or text that fits.
        case content(Attachment)
        /// To the workspace first, as it is; its size.
        case upload(bytes: Int)
        /// To the workspace first, as one tar.
        case folder
        case refused(RemoteRefusal)
    }

    /// The file at `url` as content, an upload or a refusal. Only a file
    /// small enough to be a picture or text is read.
    static func read(_ url: URL) -> Read {
        let probe = probe(url)
        switch RemoteAttach.route(before: probe) {
        case .refused(let reason): return .refused(reason)
        case .folder: return .folder
        case .upload:
            guard case .file(let bytes) = probe else { return .refused(.unreadable) }
            return .upload(bytes: bytes)
        case .read: break
        }
        guard let handle = try? FileHandle(forReadingFrom: url) else { return .refused(.unreadable) }
        defer { try? handle.close() }
        // One byte past the cap tells a file that grew since the stat.
        guard let data = try? handle.read(upToCount: RemoteAttach.readCap + 1) ?? Data() else { return .refused(.unreadable) }
        if data.count > RemoteAttach.readCap { return .upload(bytes: data.count) }
        switch RemoteAttach.decide(name: url.lastPathComponent, data: data, convert: png) {
        case .accepted(let a): return .content(a)
        case .upload: return .upload(bytes: data.count)
        case .refused(let reason): return .refused(reason)
        }
    }

    /// What `url` is after symlinks, without opening it: a FIFO or a
    /// device is never read.
    static func probe(_ url: URL) -> RemoteAttach.Probe {
        let target = url.resolvingSymlinksInPath()
        guard let v = try? target.resourceValues(forKeys: [.isDirectoryKey, .isRegularFileKey, .fileSizeKey]) else { return .other }
        if v.isDirectory == true { return .folder }
        guard v.isRegularFile == true else { return .other }
        return .file(bytes: v.fileSize ?? 0)
    }

    /// A file's size in bytes (0 when it cannot be stat'ed).
    static func size(_ url: URL) -> Int {
        if case .file(let bytes) = probe(url) { return bytes }
        return 0
    }

    /// TIFF or HEIC as PNG, the first image only; nil when ImageIO cannot read it.
    static func png(_ data: Data) -> Data? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              let image = CGImageSourceCreateImageAtIndex(source, 0, nil) else { return nil }
        let out = NSMutableData()
        guard let dest = CGImageDestinationCreateWithData(out, UTType.png.identifier as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(dest, image, nil)
        return CGImageDestinationFinalize(dest) ? out as Data : nil
    }
}
