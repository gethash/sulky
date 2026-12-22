import SulkyKit
import Testing

/// The split view's rows: a run of removed lines beside the run of added
/// lines that follows it, context on both sides, notes on neither. Word
/// marks pair lines the same way.
struct SplitRowTests {
    static func hunk(_ body: String, start: Int = 0) -> DiffHunk {
        var h = PatchParser.parse("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,9 +1,9 @@\n" + body)["f"]![0]
        h.start = start
        return h
    }

    /// “left/right” per row, “-” for a blank side.
    static func rows(_ body: String, start: Int = 0) -> [String] {
        SplitRow.rows(hunk(body, start: start)).map { r in
            "\(r.left.map(String.init) ?? "-")/\(r.right.map(String.init) ?? "-")"
        }
    }

    /// A pure run of added or removed lines, and a longer run on one side:
    /// each line pairs with the other side, blank where it has none.
    @Test(arguments: [
        (" a\n+b\n+c\n d\n", ["0/0", "-/1", "-/2", "3/3"]), // pure adds
        (" a\n-b\n-c\n d\n", ["0/0", "1/-", "2/-", "3/3"]), // pure dels
        ("-a\n-b\n-c\n+x\n", ["0/3", "1/-", "2/-"]), // a longer del run
        ("-a\n+x\n+y\n+z\n", ["0/1", "-/2", "-/3"]), // a longer add run
    ])
    func runsPairLineForLine(body: String, rows: [String]) {
        #expect(Self.rows(body) == rows)
    }

    @Test func runsSeparatedByContext() {
        #expect(Self.rows("-a\n+b\n c\n-d\n+e\n+f\n g\n") == ["0/1", "2/2", "3/4", "-/5", "6/6"])
    }

    /// A removed line after added ones starts a new pair.
    @Test func delAfterAddStartsANewRun() {
        #expect(Self.rows("-a\n+b\n-c\n+d\n") == ["0/1", "2/3"])
        #expect(Self.rows("+a\n-b\n+c\n") == ["-/0", "1/2"])
    }

    /// “\ No newline at end of file” takes no row and ends a run: the lines
    /// on either side of it are not paired.
    @Test func notesEndARun() {
        #expect(Self.rows("-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n") == ["0/-", "-/2"])
        #expect(Self.rows(" c\n-a\n+b\n\\ No newline at end of file\n") == ["0/0", "1/2"])
    }

    /// Indices count in the file's flat line list, from the hunk's start.
    @Test func indicesStartAtTheHunk() {
        #expect(Self.rows(" a\n-b\n+c\n", start: 10) == ["10/10", "11/12"])
    }
}
