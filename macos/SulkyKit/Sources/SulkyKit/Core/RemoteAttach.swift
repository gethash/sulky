import Foundation

/// How a file from this Mac goes along with a prompt when it cannot go as a
/// path (board 404): to a daemon on another machine, which cannot read this
/// Mac's paths, and for every pasted image. The bytes go as an image or as
/// text when they fit the daemon's limits (`AttachmentRule`); otherwise the
/// composer keeps a refused chip that says why, and sending leaves it out.
public enum RemoteAttach {
    /// The most read from this Mac for one file. A file larger than a
    /// whole prompt may carry is refused from its size alone, so a 4 GB
    /// file is never loaded.
    public static let readCap = AttachmentRule.maxTotal

    /// What a file is before it is read.
    public enum Probe: Equatable, Sendable {
        /// A regular file (after symlinks) of this many bytes.
        case file(bytes: Int)
        case folder
        /// Missing, unreadable, or not a regular file (a FIFO, a device).
        case other
    }

    /// Why a file cannot be read at all, or nil when it should be read.
    public static func refusal(before probe: Probe) -> RemoteRefusal? {
        switch probe {
        case .folder: return .folder
        case .other: return .unreadable
        case .file(let bytes): return bytes > readCap ? .tooLarge(bytes: bytes) : nil
        }
    }

    /// What `data` named `name` becomes: an attachment with its MIME type
    /// set (text as `text/plain`), or the reason it stays here. `convert`
    /// turns TIFF and HEIC into PNG (the app does it with ImageIO); the
    /// PNG is decided again and keeps the name with a `.png` extension.
    public static func decide(name: String, data: Data, convert: (Data) -> Data?) -> RemoteOutcome {
        switch AttachmentRule.decide(data) {
        case .image(let mime):
            return .accepted(Attachment(data: data, mimeType: mime, name: name))
        case .text:
            return .accepted(Attachment(data: data, mimeType: "text/plain", name: name))
        case .convertToPNG:
            guard let png = convert(data) else { return .refused(.notPictureOrText) }
            guard case .image = AttachmentRule.decide(png) else { return .refused(.tooLarge(bytes: png.count)) }
            let base = (name as NSString).deletingPathExtension
            return .accepted(Attachment(data: png, mimeType: "image/png", name: (base.isEmpty ? "image" : base) + ".png"))
        case .refused(.binary):
            return .refused(.notPictureOrText)
        case .refused(.imageTooLarge), .refused(.textTooLarge):
            return .refused(.tooLarge(bytes: data.count))
        }
    }

    /// What a decided attachment costs of the prompt's total as sent
    /// (`AttachmentRule.jsonCost`); 0 for one that goes as a path.
    public static func cost(_ a: Attachment) -> Int {
        guard !a.data.isEmpty else { return 0 }
        let kind: AttachmentKind = a.mimeType.hasPrefix("image/") ? .image(mimeType: a.mimeType) : .text
        return AttachmentRule.jsonCost(a.data, kind: kind, name: a.name)
    }

    /// `outcome` among the chips already accepted: an attachment that
    /// would tip the prompt over the total is refused instead, so the
    /// earlier ones still go.
    public static func admit(_ outcome: RemoteOutcome, after accepted: [Attachment]) -> RemoteOutcome {
        guard case .accepted(let a) = outcome else { return outcome }
        return AttachmentRule.fitsTotal(accepted.map(cost) + [cost(a)]) ? outcome : .refused(.overTotal(bytes: a.data.count))
    }
}

/// A file's or a paste's fate in the composer.
public enum RemoteOutcome: Equatable, Sendable {
    case accepted(Attachment)
    case refused(RemoteRefusal)
}

/// Why a file stays on this Mac; the chip says it (board 404).
public enum RemoteRefusal: Equatable, Sendable {
    /// Over the image or text limit, or too large to read; the file's size.
    case tooLarge(bytes: Int)
    /// Neither an image nor UTF-8 text.
    case notPictureOrText
    case folder
    case unreadable
    /// Fits alone but not with the chips before it; its size.
    case overTotal(bytes: Int)
}

/// A chip that stays in the composer to say why its file does not go.
public struct RefusedAttachment: Equatable, Sendable, Identifiable {
    public let id: UUID
    public let name: String
    public let reason: RemoteRefusal

    public init(name: String, reason: RemoteRefusal, id: UUID = UUID()) {
        self.id = id
        self.name = name
        self.reason = reason
    }
}
