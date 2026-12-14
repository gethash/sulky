import SulkyKit
import Testing

/// Word marks: the words that changed inside a paired removed and added
/// line, as Character offsets into the line's text.
struct WordDiffTests {
    static func ranges(_ old: String, _ new: String) -> [[Range<Int>]]? {
        WordDiff.ranges(old: old, new: new).map { [$0.old, $0.new] }
    }

    @Test func oneWordChanged() {
        #expect(Self.ranges("let x = round(a)", "let x = floor(a)") == [[8..<13], [8..<13]])
    }

    /// Changed tokens next to each other, and the whitespace between two
    /// changed ones, make one mark.
    @Test func adjacentChangesMerge() {
        #expect(Self.ranges("return a + b", "return c - d") == [[7..<12], [7..<12]])
        #expect(Self.ranges("x = f(a b)", "x = f(c d)") == [[6..<9], [6..<9]])
        #expect(Self.ranges("x = foo(1)", "x = bar.baz(1)") == [[4..<7], [4..<11]])
    }

    /// Only whitespace joins two changes; an unchanged “.” keeps them apart.
    @Test func punctuationSeparates() {
        #expect(Self.ranges("x = foo.bar(1)", "x = baz.qux(1)") == [[4..<7, 8..<11], [4..<7, 8..<11]])
    }

    /// Unchanged words between changes keep the marks apart.
    @Test func separateChangesStaySeparate() {
        #expect(Self.ranges("a = one(b, two)", "a = uno(b, dos)") == [[4..<7, 11..<14], [4..<7, 11..<14]])
    }

    /// Words only added: the removed line has no marks.
    @Test func insertionMarksOnlyTheNewSide() {
        #expect(Self.ranges("f(a)", "f(a, b)") == [[], [3..<6]])
        #expect(Self.ranges("f(a, b)", "f(a)") == [[3..<6], []])
    }

    /// Offsets count Characters, not bytes or UTF-16 units.
    @Test func offsetsAreCharacters() {
        #expect(Self.ranges("café = 1", "café = 2") == [[7..<8], [7..<8]])
        #expect(Self.ranges("👍🏽 ok", "👍🏽 no") == [[2..<4], [2..<4]])
    }

    @Test func nothingChangedHasNoMarks() {
        #expect(Self.ranges("same line", "same line") == nil)
        #expect(Self.ranges("", "") == nil)
    }

    /// Under half the tokens shared: the line keeps only its tint.
    @Test func tooDifferentHasNoMarks() {
        #expect(Self.ranges("alpha beta", "gamma delta") == nil)
        #expect(Self.ranges("", "something") == nil)
    }

    @Test func longLinesHaveNoMarks() {
        let at = String(repeating: "a ", count: 299)
        #expect(Self.ranges(at + "xy", at + "zy") == [[598..<600], [598..<600]])
        let past = String(repeating: "a ", count: 300)
        #expect(Self.ranges(past + "x", past + "y") == nil)
        // 301 two-byte characters: 602 bytes.
        #expect(Self.ranges(String(repeating: "é", count: 301), "x") == nil)
    }

    /// A middle too large for the table, though under the byte cap.
    @Test func largeTableHasNoMarks() {
        let mid = String(repeating: " a", count: 150)
        #expect(Self.ranges("q" + mid + " q", "z" + mid + " z") == nil)
    }

    /// A hunk's marks land on the lines SplitRow pairs; an unpaired line
    /// and a pair too different get none.
    @Test func marksFollowSplitRowPairs() {
        let h = SplitRowTests.hunk(" keep\n-let x = round(a)\n-gone\n+let x = floor(a)\n keep2\n-alpha beta\n+gamma delta\n", start: 10)
        let m = WordDiff.marks(h)
        #expect(m.count == 2)
        #expect(m[h.lines[1].key] == [8..<13])
        #expect(m[h.lines[3].key] == [8..<13])
        #expect(m[h.lines[2].key] == nil)
        #expect(m[h.lines[5].key] == nil)
        #expect(m[h.lines[6].key] == nil)
    }

    @Test func marksPairRunsAfterAnAdd() {
        let h = SplitRowTests.hunk("-a b\n+a c\n-d e\n+d f\n")
        let m = WordDiff.marks(h)
        #expect(m[h.lines[0].key] == [2..<3])
        #expect(m[h.lines[1].key] == [2..<3])
        #expect(m[h.lines[2].key] == [2..<3])
        #expect(m[h.lines[3].key] == [2..<3])
    }

    /// Lines split by a note are not paired, so they get no marks.
    @Test func noMarksAcrossANote() {
        let h = SplitRowTests.hunk("-a b\n\\ No newline at end of file\n+a c\n")
        #expect(WordDiff.marks(h).isEmpty)
    }
}
