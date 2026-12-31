import SulkyKit
import Testing

/// A file read in pieces from a daemon's other machine (board 611): the
/// next offset, a change mid-fetch read again once, the hash at the end,
/// and how progress reads.
struct BlobAssemblyTests {
    typealias Piece = BlobAssembly.Piece

    private func piece(_ offset: Int, _ length: Int, size: Int = 10, mtime: Int = 5, sha: String = "ab") -> Piece {
        Piece(offset: offset, length: length, size: size, mtime: mtime, sha256: sha)
    }

    @Test func piecesFollowEachOtherToTheSize() {
        var a = BlobAssembly()
        #expect(a.accept(piece(0, 1)) == .more(next: 1))
        #expect(a.size == 10 && a.sha256 == "ab" && a.mtime == 5)
        #expect(a.accept(piece(1, 4)) == .more(next: 5))
        #expect(a.accept(piece(5, 5)) == .complete)
        #expect(a.received == 10)
        #expect(a.finish(computed: "AB") == .complete)
    }

    @Test func anEmptyFileIsCompleteAtOnce() {
        var a = BlobAssembly()
        #expect(a.accept(piece(0, 0, size: 0)) == .complete)
    }

    /// A piece of another state of the file starts over once; the second
    /// change is an error.
    @Test func aFileThatChangedIsReadAgainOnce() {
        var a = BlobAssembly()
        #expect(a.accept(piece(0, 4)) == .more(next: 4))
        #expect(a.accept(piece(4, 4, mtime: 6)) == .restart)
        #expect(a.received == 0 && a.first == nil)
        #expect(a.accept(piece(0, 4, size: 12, mtime: 6, sha: "cd")) == .more(next: 4))
        #expect(a.accept(piece(4, 4, size: 11, mtime: 6, sha: "cd")) == .failed(.changed))
    }

    @Test func aHashThatDoesNotFitStartsOverOnceToo() {
        var a = BlobAssembly()
        #expect(a.accept(piece(0, 10)) == .complete)
        #expect(a.finish(computed: "ff") == .restart)
        #expect(a.accept(piece(0, 10)) == .complete)
        #expect(a.finish(computed: "ff") == .failed(.hashMismatch))
    }

    @Test func aWrongOrShortPieceFails() {
        var a = BlobAssembly()
        #expect(a.accept(piece(0, 4)) == .more(next: 4))
        #expect(a.accept(piece(5, 2)) == .failed(.badPiece))
        var b = BlobAssembly()
        #expect(b.accept(piece(0, 4)) == .more(next: 4))
        #expect(b.accept(piece(4, 0)) == .failed(.shortRead(at: 4, of: 10)))
        var c = BlobAssembly()
        #expect(c.accept(piece(0, 11)) == .failed(.badPiece))
    }

    @Test func progressReadsInTheUnitOfTheTotal() {
        #expect(TransferSize.pair(received: 2_100_000, total: 8_000_000) == .init(received: 2.1, total: 8, unit: .megabytes))
        #expect(TransferSize.pair(received: 0, total: 900) == .init(received: 0, total: 900, unit: .bytes))
        #expect(TransferSize.pair(received: 1_234, total: 56_000) == .init(received: 1.2, total: 56, unit: .kilobytes))
        #expect(TransferSize.pair(received: 1_500_000_000, total: 3_000_000_000).unit == .gigabytes)
        #expect(TransferSize.fraction(received: 2_100_000, total: 8_000_000) == 0.2625)
        #expect(TransferSize.fraction(received: 5, total: 0) == 0)
        #expect(TransferSize.fraction(received: 9, total: 4) == 1)
    }
}
