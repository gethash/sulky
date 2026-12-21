import SulkyKit
import Testing

/// The pure helpers of Core/Diff.swift: the project id of a workspace ref,
/// a repo's short name and the line range a comment reads as.
struct DiffHelpersTests {
    @Test func theProjectIdIsThePartBeforeTheFirstSlash() {
        #expect(projectID(ofRef: "shop/coupon-api") == "shop")
        #expect(projectID(ofRef: "a/b/c") == "a", "the first part, not the last")
        #expect(projectID(ofRef: "coupon-api") == "coupon-api", "a ref without a slash is its own project")
        #expect(projectID(ofRef: "") == "")
    }

    @Test func theRepoShortNameIsTheLastPartOfTheId() {
        #expect(repoShortName("shop/web") == "web")
        #expect(repoShortName("web") == "web", "an id without a slash is its own short name")
        #expect(repoShortName("") == "", "an empty id reads as empty, as the app's repoName read it")
    }

    /// The lines of “@@ -18,7 +18,9 @@” with `body`: context 18, a removed
    /// line 19, an added line 19, context 20.
    static func lines(_ body: String) -> [DiffLine] {
        PatchParser.parse("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -18,7 +18,9 @@\n" + body)["f"]![0].lines
    }

    @Test func theRangeLabelIsTheNewSideNumbers() {
        #expect(DiffLine.rangeLabel(Self.lines(" a\n-b\n+c\n d\n")) == "18–20")
        #expect(DiffLine.rangeLabel([Self.lines(" a\n-b\n+c\n d\n")[2]]) == "19", "one line reads as its number")
    }

    @Test func removedLinesReadAsTheirOldNumbers() {
        let dels = PatchParser.parse("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,3 +0,0 @@\n-a\n-b\n")["f"]![0].lines
        #expect(dels.allSatisfy { $0.new == nil })
        #expect(DiffLine.rangeLabel(dels) == "1–2")
    }

    @Test func linesWithoutNumbersReadAsNothing() {
        #expect(DiffLine.rangeLabel([]) == "")
        let note = PatchParser.parse("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,1 +1,1 @@\n\\ No newline at end of file\n")["f"]![0].lines
        #expect(DiffLine.rangeLabel(note) == "")
    }
}