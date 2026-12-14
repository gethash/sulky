import CoreGraphics
import Foundation
import SulkyKit
import Testing

/// The commit card's message, files and place.
struct CommitCardTests {
    @Test func paragraphsReflowWhatGitWrapped() {
        let body = "Apply the rounding to the order total\ninstead of to every line item.\n\nThe helper keeps its signature."
        #expect(CommitCard.paragraphs(body) == ["Apply the rounding to the order total instead of to every line item.",
                                                "The helper keeps its signature."])
        #expect(CommitCard.paragraphs("") == [])
        #expect(CommitCard.paragraphs("one\r\n\r\n\r\ntwo") == ["one", "two"], "CRLF and several blank lines")
    }

    @Test func listItemsAndIndentedLinesKeepTheirBreak() {
        let body = "Changes:\n- total.ts calls it once\n- money.ts keeps\n  its signature\n1. first\n2) second\n    code()"
        #expect(CommitCard.paragraphs(body) == ["Changes:\n- total.ts calls it once\n- money.ts keeps\n  its signature\n1. first\n2) second\n    code()"])
        #expect(CommitCard.paragraphs("the year\n2026 was good") == ["the year 2026 was good"], "a number alone starts no list")
    }

    @Test func filesCountAllAndShowEight() {
        let all = (1...22).map { FileStat(path: "src/f\($0).ts", added: $0, deleted: 1, status: "M") }
        let f = CommitCard.files(all)
        #expect(f.shown.count == CommitCard.fileLimit)
        #expect(f.more == 14)
        #expect(f.count == 22)
        #expect(f.added == (1...22).reduce(0, +))
        #expect(f.deleted == 22)
        let small = CommitCard.files(Array(all.prefix(3)))
        #expect(small.more == 0 && small.shown.count == 3)
    }

    @Test func theTimelinesFileComesFirst() {
        let all = [FileStat(path: "a.ts"), FileStat(path: "b.ts"), FileStat(path: "src/tax.ts")]
        #expect(CommitCard.files(all, first: "src/tax.ts").shown.map(\.path) == ["src/tax.ts", "a.ts", "b.ts"])
        #expect(CommitCard.files(all, first: "gone.ts").shown.map(\.path) == ["a.ts", "b.ts", "src/tax.ts"], "not in the commit: order kept")
    }

    @Test func theCardHangsBeforeTheRowWithItsArrowOnTheNode() {
        let window = CGRect(x: 0, y: 0, width: 1400, height: 900)
        let size = CGSize(width: CommitCard.width, height: 300)
        let (frame, arrow) = CommitCard.place(card: size, rowLeading: 1100, nodeY: 600, in: window)
        #expect(frame.maxX == 1100 - CommitCard.tip)
        #expect(frame.maxY == 628, "top 28 above the node")
        #expect(arrow == 28)
    }

    @Test func theCardStaysInsideTheWindow() {
        let window = CGRect(x: 0, y: 0, width: 1400, height: 900)
        let size = CGSize(width: CommitCard.width, height: 300)
        // A row near the bottom: the card moves up, the arrow follows the node.
        let low = CommitCard.place(card: size, rowLeading: 1100, nodeY: 40, in: window)
        #expect(low.frame.minY == 8)
        #expect(low.arrow == 268, "308 − 40: the card's top moved up")
        // A row near the top edge.
        let high = CommitCard.place(card: size, rowLeading: 1100, nodeY: 895, in: window)
        #expect(high.frame.maxY == 892)
        #expect(high.arrow == 16, "kept off the rounded corner")
    }
}
