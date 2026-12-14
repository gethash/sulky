import SulkyKit
import Testing

/// The edits whose hunks the transcript names and the hunks an
/// edit folds open to (EditPatch).
struct EditHunksTests {
    static let entries = [
        Entry(seq: 1, kind: "prompt", text: "go"),
        Entry(seq: 2, kind: "tool_call", text: "Edit src/a.ts", toolCallId: "e2", toolKind: "edit", files: [Location(path: "/w/web/src/a.ts")], toolStatus: "completed"),
        Entry(seq: 3, kind: "tool_call", text: "Edit src/b.ts", toolCallId: "e3", toolKind: "edit", files: [Location(path: "/w/web/src/b.ts")], toolStatus: "completed"),
        Entry(seq: 4, kind: "tool_call", text: "Edit src/b.ts", toolCallId: "e4", toolKind: "edit", files: [Location(path: "/w/web/src/b.ts")], toolStatus: "completed"),
        Entry(seq: 5, kind: "turn_end", text: "end_turn"),
        Entry(seq: 6, kind: "tool_call", text: "Edit src/a.ts", toolCallId: "e6", toolKind: "edit", files: [Location(path: "/w/web/src/a.ts")], toolStatus: "completed"),
        Entry(seq: 9, kind: "turn_end", text: "end_turn"),
    ]

    /// a.ts: three hunks, by turns 5, 5 and 9, and 9; b.ts: one by turn 5.
    /// The third hunk of a.ts has 14 lines, so a.ts's turn-9 lines run past
    /// the cap.
    static let diff: [RepoDiff] = {
        let long = (1...14).map { "+n\($0)\n" }.joined()
        let patch = "diff --git a/src/a.ts b/src/a.ts\n--- a/src/a.ts\n+++ b/src/a.ts\n"
            + "@@ -1,2 +1,2 @@\n a\n-return round(x)\n+return x\n"
            + "@@ -10,1 +10,2 @@\n b\n+c\n"
            + "@@ -20,0 +21,14 @@\n" + long
            + "diff --git a/src/b.ts b/src/b.ts\n--- a/src/b.ts\n+++ b/src/b.ts\n@@ -1,1 +1,1 @@\n-x\n+y\n"
        return [RepoDiff(repo: "web", path: "/w/web",
                         numstat: [FileStat(path: "src/a.ts", added: 16, deleted: 1), FileStat(path: "src/b.ts", added: 1, deleted: 1)],
                         patch: patch,
                         hunks: [Hunk(path: "src/a.ts", oldStart: 1, newStart: 1, turns: [5]),
                                 Hunk(path: "src/a.ts", oldStart: 10, newStart: 10, turns: [5, 9]),
                                 Hunk(path: "src/a.ts", oldStart: 20, newStart: 21, turns: [9]),
                                 Hunk(path: "src/b.ts", oldStart: 1, newStart: 1, turns: [5])])]
    }()

    /// Behind a symlink the harness names the file under the resolved
    /// folder: the call moves to the repo's own path, and counts and lines
    /// find it there.
    @Test func callsBehindASymlinkMatchTheRepoPath() {
        let real = Entry(seq: 2, kind: "tool_call", text: "Edit src/a.ts", toolCallId: "e2", toolKind: "edit",
                         files: [Location(path: "/real/web/src/a.ts")], toolStatus: "completed")
        var diff = Self.diff
        diff[0].realPath = "/real/web"
        diff[0].turnLines = [TurnLines(path: "src/a.ts", turn: 5, session: "s", added: 2, deleted: 1)]
        let calls = EditHunks.calls([Self.entries[0], real, Self.entries[4]])
        #expect(EditHunks.counts(calls, diffs: diff).isEmpty, "unmatched before")
        let local = EditHunks.local(calls, diffs: diff)
        #expect(local.map(\.path) == ["/w/web/src/a.ts"])
        #expect(EditHunks.counts(local, diffs: diff) == ["e2": 2])
        #expect(EditHunks.lines(local, diffs: diff, session: "s") == ["e2": EditHunks.Lines(added: 2, deleted: 1)])
        #expect(EditHunks.local(calls, diffs: Self.diff) == calls, "no real path, nothing moves")
    }

    @Test func onlyAnEditItsTurnMadeOnceIsNamed() {
        let calls = EditHunks.calls(Self.entries)
        #expect(calls.map(\.id) == ["e2", "e6"], "two edits of b.ts in one turn cannot be told apart")
        #expect(calls.map(\.turn) == [5, 9])
        #expect(EditHunks.counts(calls, diffs: Self.diff) == ["e2": 2, "e6": 2])
    }

    @Test func anEditOpensToTheHunksItsTurnWrote() throws {
        let calls = EditHunks.calls(Self.entries)
        let patches = EditHunks.patches(calls, files: PatchParser.files(Self.diff))
        #expect(Set(patches.keys) == ["e2", "e6"])
        let e2 = try #require(patches["e2"])
        #expect(e2.turn == 5)
        #expect(e2.path == "src/a.ts")
        #expect(e2.file == "/w/web\u{0}src/a.ts", "the Diff window's file id")
        #expect(e2.hunks.map(\.newStart) == [1, 10])
        #expect(e2.hunks.map(\.start) == [0, 3], "starts counted in the lines passed, the left-out hunk leaves no gap")
        #expect(e2.lines == 5)
        #expect(e2.more == 0)
        // “return round(x)” → “return x”: the changed word marked.
        #expect(!e2.marks.isEmpty)
    }

    @Test func pastTwelveLinesTheRestIsCounted() throws {
        let patches = EditHunks.patches(EditHunks.calls(Self.entries), files: PatchParser.files(Self.diff))
        let e6 = try #require(patches["e6"])
        #expect(e6.hunks.map(\.newStart) == [10, 21])
        #expect(e6.lines == 16)
        #expect(e6.more == 16 - EditHunks.Patch.cap)
        #expect(PatchRows.rows(e6.hunks, layout: .unified, cap: EditHunks.Patch.cap).filter {
            if case .line = $0 { true } else { false }
        }.count == EditHunks.Patch.cap)
    }

    /// Another session's turn with the same seq names no hunk of this one.
    @Test func turnsOfAnotherSessionDoNotCount() {
        var d = Self.diff
        d[0].hunks = d[0].hunks.map { h in
            var h = h
            h.turnRefs = h.turns.map { TurnRef(seq: $0, session: "other") }
            return h
        }
        let calls = EditHunks.calls(Self.entries)
        #expect(EditHunks.patches(calls, files: PatchParser.files(d), session: "mine").isEmpty)
        #expect(EditHunks.patches(calls, files: PatchParser.files(d), session: "other").count == 2)
    }

    /// The lines an edit shows are the daemon's count for its turn and file
    /// in this session; an edit it did not count, or another session's
    /// turn of the same seq, shows none.
    @Test func linesAreTheDaemonsCountForTheEditsTurnAndFile() {
        var d = Self.diff
        d[0].turnLines = [TurnLines(path: "src/a.ts", turn: 5, session: "mine", added: 2, deleted: 1),
                          TurnLines(path: "src/a.ts", turn: 9, session: "other", added: 7),
                          TurnLines(path: "src/b.ts", turn: 5, session: "mine", added: 1, deleted: 1)]
        let calls = EditHunks.calls(Self.entries)
        #expect(EditHunks.lines(calls, diffs: d, session: "mine") == ["e2": EditHunks.Lines(added: 2, deleted: 1)],
                "e6's turn counted only in another session; b.ts's two edits are not named")
        #expect(EditHunks.lines(calls, diffs: d, session: "other") == ["e6": EditHunks.Lines(added: 7, deleted: 0)])
        #expect(EditHunks.lines(calls, diffs: Self.diff, session: "mine").isEmpty, "no counts from an older daemon")
    }

    /// No patch (binary, past the cap): a count, but nothing to fold open.
    @Test func noLinesNoPatch() {
        var d = Self.diff
        d[0].patch = ""
        let calls = EditHunks.calls(Self.entries)
        #expect(EditHunks.patches(calls, files: PatchParser.files(d)).isEmpty)
        #expect(EditHunks.counts(calls, diffs: d) == ["e2": 2, "e6": 2])
    }
}
