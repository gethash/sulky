import SulkyKit
import Testing

/// The Diff window's patch reading: hunks land on their file whatever git
/// does to line ends and paths.
struct PatchParserTests {
    @Test func crlfKeepsLinesAndFiles() {
        let patch = "diff --git a/x.txt b/x.txt\r\n--- a/x.txt\r\n+++ b/x.txt\r\n@@ -1,2 +1,2 @@\r\n a\r\n-b\r\n+c\r\ndiff --git a/y.txt b/y.txt\n--- a/y.txt\n+++ b/y.txt\n@@ -1 +1 @@\n-d\n+e\n"
        let h = PatchParser.parse(patch)
        #expect(h["x.txt"]?.first?.lines.map(\.text) == ["a", "b", "c"])
        #expect(h["y.txt"]?.first?.lines.map(\.text) == ["d", "e"])
    }

    @Test func quotedTabbedAndUnprefixedPaths() {
        #expect(PatchParser.headerPath("b/with space.txt\t") == "with space.txt")
        #expect(PatchParser.headerPath("\"b/caf\\303\\251.txt\"") == "café.txt")
        #expect(PatchParser.headerPath("/dev/null") == nil)
        #expect(PatchParser.gitHeaderPath("a/with space.txt b/with space.txt") == "with space.txt")
        #expect(PatchParser.gitHeaderPath("\"a/caf\\303\\251.txt\" \"b/caf\\303\\251.txt\"") == "café.txt")
        #expect(PatchParser.gitHeaderPath("plain.txt plain.txt") == "plain.txt")
        let patch = "diff --git x.txt x.txt\n--- x.txt\n+++ x.txt\n@@ -1 +1 @@\n-a\n+b\n"
        #expect(PatchParser.parse(patch)["x.txt"]?.first?.lines.count == 2)
    }

    @Test func deletedFileUsesItsOldPath() {
        let patch = "diff --git a/gone.ts b/gone.ts\ndeleted file mode 100644\n--- a/gone.ts\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-a\n-b\n"
        #expect(PatchParser.parse(patch)["gone.ts"]?.first?.lines.count == 2)
    }

    @Test func truncatedPatchMarksTheCutFile() {
        let d = RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "a.ts", added: 1), FileStat(path: "b.ts", added: 1)],
                         patch: "diff --git a/a.ts b/a.ts\n--- a/a.ts\n+++ b/a.ts\n@@ -0,0 +1 @@\n+x\n", truncated: true)
        let files = PatchParser.files([d])
        #expect(files.map(\.partial) == [true, true])
    }

    /// Hide Whitespace: the patch was diffed with -w, so the counts are its
    /// lines; the daemon's numstat still counts the whitespace changes.
    @Test func shownStatCountsThePatchWhileWhitespaceIsHidden() {
        let patch = "diff --git a/x.txt b/x.txt\n--- a/x.txt\n+++ b/x.txt\n@@ -1,2 +1,2 @@\n a\n-b\n+c\n"
        let d = RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "x.txt", added: 5, deleted: 4), FileStat(path: "ws.txt", added: 3, deleted: 3)], patch: patch)
        let files = PatchParser.files([d])
        let x = files.first { $0.path == "x.txt" }!, ws = files.first { $0.path == "ws.txt" }!
        #expect(x.shownStat(ignoringWhitespace: false).added == 5)
        #expect(x.shownStat(ignoringWhitespace: true).added == 1 && x.shownStat(ignoringWhitespace: true).deleted == 1)
        // A file that changed only in whitespace has no hunk: nothing counts.
        let none = ws.shownStat(ignoringWhitespace: true)
        #expect(none.added == 0 && none.deleted == 0)
        #expect(ws.shownStat(ignoringWhitespace: false).added == 3)
    }

    /// A wrapped line hangs under its code; tabs count four.
    @Test func hangingIndent() {
        func split(_ s: String) -> [String] { let h = DiffLine.hanging(s); return [h.indent, h.code] }
        #expect(split("    return x") == ["    ", "return x"])
        #expect(split("\treturn x") == ["    ", "return x"])
        #expect(split("return x") == ["", "return x"])
        #expect(split("    ") == ["", "    "])
        #expect(DiffLine.hanging(String(repeating: " ", count: 48) + "x").indent.isEmpty)
    }
}
