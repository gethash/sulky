import Foundation

/// The rule for how a local file can be attached for a remote daemon.
/// Mirrors the daemon's limits in internal/supervisor/attach.go.
public enum AttachmentRule {
    /// Maximum base64 size for an image (mirrors MaxImage in attach.go).
    public static let maxImage = 5 << 20
    /// Maximum raw bytes for text (mirrors MaxEmbedded in attach.go).
    public static let maxText = 1 << 20
    /// Maximum total size (mirrors MaxAttachments in attach.go).
    public static let maxTotal = 20 << 20
    /// Margin reserved for other data.
    public static let totalMargin = 512 << 10

    /// Decides how the data can be attached.
    public static func decide(_ data: Data) -> AttachmentKind {
        let bytes = [UInt8](data)
        let n = bytes.count

        // PNG: 89 50 4E 47 0D 0A 1A 0A
        if n >= 8, bytes[0] == 0x89, bytes[1] == 0x50, bytes[2] == 0x4E, bytes[3] == 0x47,
           bytes[4] == 0x0D, bytes[5] == 0x0A, bytes[6] == 0x1A, bytes[7] == 0x0A {
            return imageOrRefuse(bytes, "image/png")
        }

        // JPEG: FF D8 FF
        if n >= 3, bytes[0] == 0xFF, bytes[1] == 0xD8, bytes[2] == 0xFF {
            return imageOrRefuse(bytes, "image/jpeg")
        }

        // GIF: "GIF87a" or "GIF89a"
        if n >= 6 {
            let header = Array(bytes[0..<6])
            if header == Array("GIF87a".utf8) || header == Array("GIF89a".utf8) {
                return imageOrRefuse(bytes, "image/gif")
            }
        }

        // WEBP: "RIFF" at 0 and "WEBP" at 8
        if n >= 12 {
            if Array(bytes[0..<4]) == Array("RIFF".utf8),
               Array(bytes[8..<12]) == Array("WEBP".utf8) {
                return imageOrRefuse(bytes, "image/webp")
            }
        }

        // TIFF: 49 49 2A 00 or 4D 4D 00 2A
        if n >= 4 {
            let header = Array(bytes[0..<4])
            if header == [0x49, 0x49, 0x2A, 0x00] || header == [0x4D, 0x4D, 0x00, 0x2A] {
                return .convertToPNG
            }
        }

        // HEIC/HEIF: bytes 4..<12 are "ftypheic", "ftypheix", "ftypmif1" or "ftyphevc"
        if n >= 12 {
            let brand = Array(bytes[4..<12])
            let brands: [[UInt8]] = [
                Array("ftypheic".utf8),
                Array("ftypheix".utf8),
                Array("ftypmif1".utf8),
                Array("ftyphevc".utf8),
            ]
            if brands.contains(brand) {
                return .convertToPNG
            }
        }

        // Text or binary
        if bytes.contains(0) || String(data: data, encoding: .utf8) == nil {
            return .refused(.binary)
        }

        if n > maxText {
            return .refused(.textTooLarge(bytes: n))
        }

        return .text
    }

    /// The JSON cost of an attachment: the base64 or escaped length plus
    /// overhead and the name.
    public static func jsonCost(_ data: Data, kind: AttachmentKind, name: String) -> Int {
        switch kind {
        case .image:
            let base64Len = 4 * ((data.count + 2) / 3)
            return base64Len + 128 + name.utf8.count
        case .text:
            let escapedLen = jsonEscapedLength(data)
            return escapedLen + 128 + name.utf8.count
        case .convertToPNG, .refused:
            return 0
        }
    }

    /// Whether the total cost fits within the limit.
    public static func fitsTotal(_ costs: [Int]) -> Bool {
        let sum = costs.reduce(0, +)
        return sum <= maxTotal - totalMargin
    }

    private static func imageOrRefuse(_ bytes: [UInt8], _ mimeType: String) -> AttachmentKind {
        let n = bytes.count
        let base64Len = 4 * ((n + 2) / 3)
        if base64Len > maxImage {
            return .refused(.imageTooLarge(base64Bytes: base64Len))
        }
        return .image(mimeType: mimeType)
    }

    private static func jsonEscapedLength(_ data: Data) -> Int {
        guard let string = String(data: data, encoding: .utf8) else {
            return 0
        }

        var length = 0
        for scalar in string.unicodeScalars {
            switch scalar {
            case "<", ">", "&":
                length += 6
            case "\u{2028}", "\u{2029}":
                length += 6
            case "\"", "\\":
                length += 2
            case "\n", "\r", "\t":
                length += 2
            default:
                if scalar.value < 0x20 {
                    length += 6
                } else {
                    length += String(scalar).utf8.count
                }
            }
        }

        return length
    }
}

/// How a local file can be attached for a remote daemon.
public enum AttachmentKind: Equatable, Sendable {
    case image(mimeType: String)
    case text
    case convertToPNG
    case refused(AttachmentRefusal)
}

/// Why an attachment was refused.
public enum AttachmentRefusal: Equatable, Sendable {
    case imageTooLarge(base64Bytes: Int)
    case textTooLarge(bytes: Int)
    case binary
}
