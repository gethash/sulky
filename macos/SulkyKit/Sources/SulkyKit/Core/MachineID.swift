import Foundation
import CryptoKit

/// The app-specific machine id: the app reads IOPlatformUUID itself (not
/// here) and compares with api.version's machine_id. This derives the same
/// value the Go daemon computes, byte for byte.
public enum MachineID {
    /// Derives the app-specific machine id from a raw IOPlatformUUID string.
    /// Returns nil if the input is not a valid 32-hex-char UUID (after
    /// trimming, lowercasing, removing dashes) or if it is all zeros.
    public static func appSpecific(raw: String) -> String? {
        let cleaned = raw
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
            .replacingOccurrences(of: "-", with: "")

        guard cleaned.count == 32 else { return nil }

        var bytes = [UInt8]()
        var index = cleaned.startIndex
        for _ in 0..<16 {
            let next = cleaned.index(index, offsetBy: 2)
            guard let byte = UInt8(cleaned[index..<next], radix: 16) else { return nil }
            bytes.append(byte)
            index = next
        }

        guard bytes.contains(where: { $0 != 0 }) else { return nil }

        let key = SymmetricKey(data: Data(bytes))
        let message = Data("io.sulky.machine-id.v1".utf8)
        let mac = HMAC<SHA256>.authenticationCode(for: message, using: key)

        let macBytes = Array(mac)
        return macBytes.prefix(16).map { String(format: "%02x", $0) }.joined()
    }
}
