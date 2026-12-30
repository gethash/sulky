import Foundation
import ImageIO
import SulkyKit
import UniformTypeIdentifiers

/// Files on this Mac read for a daemon that cannot read them by path
/// (board 404; the rule: `RemoteAttach`). Runs off the main thread: a file
/// is stat'ed first and never read past `RemoteAttach.readCap`.
nonisolated enum LocalAttachments {
    /// The file at `url` as an attachment with its content, or why it stays here.
    static func read(_ url: URL) -> RemoteOutcome {
        let name = url.lastPathComponent
        let probe = probe(url)
        if let refusal = RemoteAttach.refusal(before: probe) { return .refused(refusal) }
        guard let handle = try? FileHandle(forReadingFrom: url) else { return .refused(.unreadable) }
        defer { try? handle.close() }
        // One byte past the cap tells a file that grew since the stat.
        guard let data = try? handle.read(upToCount: RemoteAttach.readCap + 1) ?? Data() else { return .refused(.unreadable) }
        if data.count > RemoteAttach.readCap { return .refused(.tooLarge(bytes: data.count)) }
        return RemoteAttach.decide(name: name, data: data, convert: png)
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
