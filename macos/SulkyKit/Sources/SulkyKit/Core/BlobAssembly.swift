import Foundation

/// A file read from a daemon's other machine in pieces (`workspace.blob`,
/// at most 4 MiB a call): what to ask next, and when what came is one
/// state of the file (board 611). Every piece repeats the whole file's
/// size, time and SHA-256; a piece from another state means the file
/// changed meanwhile, which is read again from the start once, then an
/// error. The network and the disk are the caller's.
public struct BlobAssembly: Sendable {
    /// What one answer said (the fields of `WorkspaceBlobResult`).
    public struct Piece: Equatable, Sendable {
        public var offset: Int
        /// The bytes that came, as counted by the caller (the answer's
        /// `length` must agree with them).
        public var length: Int
        public var size: Int
        public var mtime: Int
        public var sha256: String

        public init(offset: Int, length: Int, size: Int, mtime: Int, sha256: String) {
            self.offset = offset
            self.length = length
            self.size = size
            self.mtime = mtime
            self.sha256 = sha256.lowercased()
        }
    }

    public enum Verdict: Equatable, Sendable {
        /// Ask for the next piece at this offset.
        case more(next: Int)
        /// Every byte is here: check the hash (`finish`).
        case complete
        /// The file changed: drop what was written and start at 0.
        case restart
        case failed(Failure)
    }

    public enum Failure: Equatable, Sendable {
        /// Changed again after the one new start.
        case changed
        /// A piece that is not the one asked for, or cut short.
        case badPiece
        /// The answer stopped before the size.
        case shortRead(at: Int, of: Int)
        /// The bytes do not hash to what the daemon said.
        case hashMismatch
    }

    /// Restarts allowed: one.
    public static let maxRestarts = 1

    public private(set) var first: Piece?
    public private(set) var received = 0
    public private(set) var restarts = 0

    public init() {}

    /// The file's size once the first piece said it.
    public var size: Int? { first?.size }
    /// The file's SHA-256 as the daemon gave it.
    public var sha256: String? { first?.sha256 }
    /// The file's modification time (0 for a snapshot).
    public var mtime: Int? { first?.mtime }

    /// Takes an answer; the caller writes the bytes of a `.more` and of a
    /// `.complete`. The first piece may be a probe of one byte, which
    /// tells the size and hash before the rest is asked for.
    public mutating func accept(_ p: Piece) -> Verdict {
        if let f = first, p.size != f.size || p.sha256 != f.sha256 || p.mtime != f.mtime {
            return changedAgain()
        }
        guard p.offset == received, p.length >= 0, p.offset + p.length <= p.size else { return .failed(.badPiece) }
        if first == nil { first = p }
        received += p.length
        if received >= p.size { return .complete }
        if p.length == 0 { return .failed(.shortRead(at: received, of: p.size)) }
        return .more(next: received)
    }

    /// The hash of the bytes written, against the daemon's: equal ends the
    /// transfer; not equal is a change the pieces did not show (one new
    /// start, then an error).
    public mutating func finish(computed sha256: String) -> Verdict {
        guard let f = first else { return .failed(.badPiece) }
        if f.sha256 == sha256.lowercased() { return .complete }
        if restarts < Self.maxRestarts {
            startOver()
            return .restart
        }
        return .failed(.hashMismatch)
    }

    private mutating func changedAgain() -> Verdict {
        guard restarts < Self.maxRestarts else { return .failed(.changed) }
        startOver()
        return .restart
    }

    private mutating func startOver() {
        restarts += 1
        first = nil
        received = 0
    }
}

/// How far a transfer is and how it reads: "2.1 of 8 MB" (board 611).
/// Decimal units, as the Finder counts files.
public enum TransferSize {
    /// The fraction done, 0...1; 0 while the size is unknown.
    public static func fraction(received: Int, total: Int) -> Double {
        guard total > 0 else { return 0 }
        return min(1, max(0, Double(received) / Double(total)))
    }

    public enum Unit: String, Sendable {
        case bytes = "B", kilobytes = "KB", megabytes = "MB", gigabytes = "GB"

        var divisor: Double {
            switch self {
            case .bytes: 1
            case .kilobytes: 1_000
            case .megabytes: 1_000_000
            case .gigabytes: 1_000_000_000
            }
        }
    }

    /// "2.1 of 8 MB" as its parts: both numbers in the unit of the total,
    /// one decimal place unless whole.
    public struct Pair: Equatable, Sendable {
        public var received: Double
        public var total: Double
        public var unit: Unit

        public init(received: Double, total: Double, unit: Unit) {
            self.received = received
            self.total = total
            self.unit = unit
        }
    }

    public static func pair(received: Int, total: Int) -> Pair {
        let unit = unit(for: total)
        return Pair(received: rounded(Double(received) / unit.divisor), total: rounded(Double(total) / unit.divisor), unit: unit)
    }

    public static func unit(for bytes: Int) -> Unit {
        switch bytes {
        case ..<1_000: .bytes
        case ..<1_000_000: .kilobytes
        case ..<1_000_000_000: .megabytes
        default: .gigabytes
        }
    }

    private static func rounded(_ v: Double) -> Double { (v * 10).rounded() / 10 }
}
