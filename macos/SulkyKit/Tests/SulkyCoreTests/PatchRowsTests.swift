import SulkyKit
import Testing

/// The shared line rows (`PatchLines`): what rows a patch makes, the row cap
/// the transcript's EditPatch uses, and word marks on the hanging code.
struct PatchRowsTests {
    /// Two hunks of one file, starts counted as `PatchParser.files` does.
    static func hunks() -> [DiffHunk] {
        let patch = "diff --git a/x.ts b/x.ts\n--- a/x.ts\n+++ b/x.ts\n@@ -1,3 +1,3 @@\n a\n-b\n+c\n d\n@@ -10,2 +10,3 @@\n e\n+f\n+g\n"
        var hs = PatchParser.parse(patch)["x.ts"] ?? []
        var start = 0
        for i in hs.indices { hs[i].start = start; start += hs[i].lines.count }
        return hs
    }

    @Test func unifiedRowsCountInTheFlatLineList() {
        let rows = PatchRows.rows(Self.hunks(), layout: .unified)
        #expect(rows == [.head(hunk: 0), .line(hunk: 0, index: 0), .line(hunk: 0, index: 1), .line(hunk: 0, index: 2), .line(hunk: 0, index: 3),
                         .head(hunk: 1), .line(hunk: 1, index: 4), .line(hunk: 1, index: 5), .line(hunk: 1, index: 6)])
        #expect(PatchRows.count(Self.hunks(), layout: .unified) == 7)
    }

    @Test func splitPairsRemovedWithAdded() {
        let rows = PatchRows.rows(Self.hunks(), layout: .split)
        #expect(rows.first == .head(hunk: 0))
        guard case .split(0, let pair) = rows[2] else { Issue.record("no split row: \(rows[2])"); return }
        #expect(pair.left == 1 && pair.right == 2)
        #expect(PatchRows.count(Self.hunks(), layout: .split) == 6)
    }

    /// EditPatch: at most n line rows; a hunk past the cap loses its head too.
    @Test func capStopsAtLinesAndDropsLaterHeads() {
        let four = PatchRows.rows(Self.hunks(), layout: .unified, cap: 4)
        #expect(four.filter { if case .line = $0 { true } else { false } }.count == 4)
        #expect(!four.contains(.head(hunk: 1)))
        let five = PatchRows.rows(Self.hunks(), layout: .unified, cap: 5)
        #expect(five.last == .line(hunk: 1, index: 4))
        #expect(PatchRows.rows(Self.hunks(), layout: .unified, cap: 99) == PatchRows.rows(Self.hunks(), layout: .unified))
    }

    @Test func marksMoveOntoTheHangingCode() {
        // "    return round(x)": the indent is four characters.
        let t = "    return round(x)"
        #expect(PatchRows.codeMarks([11..<17], text: t) == [7..<13])
        // A mark reaching into the indent is cut at the code's start; one
        // only in the indent is dropped; one past the end is cut there.
        #expect(PatchRows.codeMarks([2..<6, 0..<3, 17..<40], text: t) == [0..<2, 13..<15])
        // A tab indent counts as one character of the text.
        #expect(PatchRows.codeMarks([1..<7], text: "\treturn x") == [0..<6])
        #expect(PatchRows.codeMarks([0..<3], text: "abc") == [0..<3])
        #expect(PatchRows.codeMarks([], text: t).isEmpty)
    }

    /// More Context: the unchanged lines above the first hunk
    /// and between hunks, on the old side; gap rows before their heads.
    @Test func gapsCountTheUnchangedLinesLeftOut() {
        // Old 1–3, then old 10–11: nothing above, six between.
        #expect(PatchRows.gaps(Self.hunks()) == [0, 6])
        let rows = PatchRows.rows(Self.hunks(), layout: .unified, gaps: true)
        #expect(rows.first == .head(hunk: 0), "no gap row for nothing")
        let i = rows.firstIndex(of: .head(hunk: 1))
        #expect(i.map { rows[$0 - 1] } == .gap(hunk: 1, lines: 6))
        #expect(!PatchRows.rows(Self.hunks(), layout: .unified).contains { if case .gap = $0 { true } else { false } })
        // 17 lines above a hunk at 18; an insertion after old line 5 (-5,0)
        // follows a hunk that ended at 2: lines 3–5 between.
        let patch = "diff --git a/y.ts b/y.ts\n--- a/y.ts\n+++ b/y.ts\n@@ -1,2 +1,2 @@\n a\n-b\n+B\n@@ -5,0 +6,1 @@\n+x\n@@ -18,1 +19,1 @@\n-q\n+Q\n"
        let hs = PatchParser.parse(patch)["y.ts"] ?? []
        #expect(PatchRows.gaps(hs) == [0, 3, 12])
        // A new file has nothing above.
        let new = PatchParser.parse("diff --git a/n b/n\nnew file mode 100644\n--- /dev/null\n+++ b/n\n@@ -0,0 +1,2 @@\n+a\n+b\n")["n"] ?? []
        #expect(PatchRows.gaps(new) == [0])
    }

    /// Wrap Lines off: rows as wide as the widest line, tabs of the indent
    /// as four columns, a very long line as far as it is shown.
    @Test func widestLineInColumns() {
        #expect(PatchRows.widestLine(Self.hunks()) == 1)
        let patch = "diff --git a/z b/z\n--- a/z\n+++ b/z\n@@ -1,2 +1,2 @@\n-\treturn x\n+\treturn x + y\n"
        #expect(PatchRows.widestLine(PatchParser.parse(patch)["z"] ?? []) == 16)
        let long = String(repeating: "x", count: 5000)
        let p2 = "diff --git a/m b/m\n--- a/m\n+++ b/m\n@@ -1 +1 @@\n-a\n+\(long)\n"
        #expect(PatchRows.widestLine(PatchParser.parse(p2)["m"] ?? []) == PatchRows.maxShown)
    }

    /// VoiceOver names a line's changed words after it.
    @Test func markedWordsForVoiceOver() {
        let t = "return round(item.net * rate);"
        #expect(PatchRows.markedWords([7..<13, 28..<29, 40..<50, 3..<3], text: t) == ["round(", ")"])
        #expect(PatchRows.markedWords([6..<7], text: t).isEmpty, "only a space")
    }
}
