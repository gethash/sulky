import Foundation

/// How a file from this Mac goes along with a prompt when it cannot go as a
/// path (board 404): to a daemon on another machine, which cannot read this
/// Mac's paths, and for every pasted image. A picture or text that fits the
/// daemon's limits (`AttachmentRule`) goes as content within the prompt;
/// anything else, a folder included, is uploaded into the workspace first
/// (`UploadPlan`) and goes as the path the daemon returns. Only a file the
/// Mac cannot read, or one the daemon refuses (`UploadFailure`), stays as a
/// refused chip. In a new workspace's composer the upload waits for the
/// workspace (`NewWorkspaceStart`).
public enum RemoteAttach {
    /// The most read from this Mac to decide between content and upload. A
    /// file over what an image may be is uploaded without being read, so a
    /// 4 GB file is never loaded here.
    public static let readCap = AttachmentRule.maxImage

    /// What a file is before it is read.
    public enum Probe: Equatable, Sendable {
        /// A regular file (after symlinks) of this many bytes.
        case file(bytes: Int)
        case folder
        /// Missing, unreadable, or not a regular file (a FIFO, a device).
        case other
    }

    /// What to do with a file from its stat alone.
    public enum Route: Equatable, Sendable {
        /// Small enough to be a picture or text: read it, then `decide`.
        case read
        /// Upload it as it is, unread.
        case upload
        /// Pack it into one tar, then upload that.
        case folder
        case refused(RemoteRefusal)
    }

    public static func route(before probe: Probe) -> Route {
        switch probe {
        case .folder: return .folder
        case .other: return .refused(.unreadable)
        case .file(let bytes): return bytes > readCap ? .upload : .read
        }
    }

    /// What `data` named `name` becomes: an attachment with its MIME type
    /// set (text as `text/plain`), or an upload when it is no picture or
    /// text the prompt can carry. `convert` turns TIFF and HEIC into PNG
    /// (the app does it with ImageIO); the PNG is decided again and keeps
    /// the name with a `.png` extension. A picture that cannot be
    /// converted, or whose PNG is over the limit, is uploaded as it is.
    public static func decide(name: String, data: Data, convert: (Data) -> Data?) -> RemoteOutcome {
        switch AttachmentRule.decide(data) {
        case .image(let mime):
            return .accepted(Attachment(data: data, mimeType: mime, name: name))
        case .text:
            return .accepted(Attachment(data: data, mimeType: "text/plain", name: name))
        case .convertToPNG:
            guard let png = convert(data), case .image = AttachmentRule.decide(png) else { return .upload }
            let base = (name as NSString).deletingPathExtension
            return .accepted(Attachment(data: png, mimeType: "image/png", name: (base.isEmpty ? "image" : base) + ".png"))
        case .refused:
            return .upload
        }
    }

    /// What a decided attachment costs of the prompt's total as sent
    /// (`AttachmentRule.jsonCost`); 0 for one that goes as a path.
    public static func cost(_ a: Attachment) -> Int {
        guard !a.data.isEmpty else { return 0 }
        let kind: AttachmentKind = a.mimeType.hasPrefix("image/") ? .image(mimeType: a.mimeType) : .text
        return AttachmentRule.jsonCost(a.data, kind: kind, name: a.name)
    }

    /// `outcome` among the chips already accepted: a content attachment
    /// that would tip the prompt over the total is uploaded instead, so the
    /// earlier ones still go as content.
    public static func admit(_ outcome: RemoteOutcome, after accepted: [Attachment]) -> RemoteOutcome {
        guard case .accepted(let a) = outcome else { return outcome }
        return AttachmentRule.fitsTotal(accepted.map(cost) + [cost(a)]) ? outcome : .upload
    }
}

/// A file's or a paste's fate in the composer.
public enum RemoteOutcome: Equatable, Sendable {
    /// Goes within the prompt.
    case accepted(Attachment)
    /// Goes to the workspace first.
    case upload
    case refused(RemoteRefusal)
}

/// Why a file stays on this Mac; the chip says it (board 404). (A new
/// workspace's file is no refusal: its chip waits, `UploadFacts.Phase.pending`.)
public enum RemoteRefusal: Equatable, Sendable {
    /// Missing, unreadable, or neither a file nor a folder.
    case unreadable
    /// Over the most one file may be on the daemon (`upload_max`).
    case overLimit(bytes: Int, limit: Int)
    /// Over what the workspace's quota holds: the file's size, the quota,
    /// and what the workspace already holds (nil for a folder over the
    /// quota alone).
    case overQuota(bytes: Int, limit: Int, used: Int?)
}
