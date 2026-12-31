import Foundation

/// Sizes as an upload's chip and strip say them (board 404): binary units,
/// as the daemon counts its limits (`200 MB` is `upload_max`, `1 GB` the
/// quota), one decimal that is dropped when it is zero.
public enum UploadSizeWords {
    private enum Unit: Int, CaseIterable {
        case bytes, kilo, mega, giga

        var divisor: Double { pow(1024, Double(rawValue)) }
        var symbol: String { ["bytes", "KB", "MB", "GB"][rawValue] }
    }

    private static func unit(for bytes: Int) -> Unit {
        Unit.allCases.last { bytes >= Int($0.divisor) } ?? .bytes
    }

    private static func number(_ bytes: Int, in unit: Unit) -> String {
        switch unit {
        case .bytes: return String(bytes)
        case .kilo: return String(Int((Double(bytes) / unit.divisor).rounded()))
        default:
            let value = (Double(bytes) / unit.divisor * 10).rounded() / 10
            return value == value.rounded() ? String(Int(value)) : String(format: "%.1f", value)
        }
    }

    /// “412 KB”, “7.2 MB”, “1 GB”, “200 MB”.
    public static func size(_ bytes: Int) -> String {
        let u = unit(for: bytes)
        return number(bytes, in: u) + " " + u.symbol
    }

    /// “2.1 of 8.4 MB”: both in the unit of the total.
    public static func progress(sent: Int, total: Int) -> String {
        let u = unit(for: total)
        return number(min(sent, total), in: u) + " of " + number(total, in: u) + " " + u.symbol
    }
}
