import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The hunks the transcript's edit rows count (the turns' weights and the
/// divider's facts: SulkyCoreTests).
@MainActor struct TurnWeightTests {
    /// An edit's hunks from the session's diff with provenance,
    /// only for its turn's one edit of that file.
    @Test func editHunksByTurn() {
        let entries = [
            Entry(seq: 1, kind: "prompt", text: "go"),
            Entry(seq: 2, kind: "tool_call", text: "Edit src/a.ts", toolCallId: "e2", toolKind: "edit", files: [Location(path: "/w/web/src/a.ts")], toolStatus: "completed"),
            Entry(seq: 3, kind: "tool_call", text: "Edit src/b.ts", toolCallId: "e3", toolKind: "edit", files: [Location(path: "/w/web/src/b.ts")], toolStatus: "completed"),
            Entry(seq: 4, kind: "tool_call", text: "Edit src/b.ts", toolCallId: "e4", toolKind: "edit", files: [Location(path: "/w/web/src/b.ts")], toolStatus: "completed"),
            Entry(seq: 5, kind: "turn_end", text: "end_turn"),
            Entry(seq: 6, kind: "tool_call", text: "Edit src/a.ts", toolCallId: "e6", toolKind: "edit", files: [Location(path: "/w/web/src/a.ts")], toolStatus: "in_progress"),
        ]
        let calls = EditHunks.calls(entries)
        #expect(calls.map(\.id) == ["e2"], "two edits of b.ts in one turn cannot be told apart; e6's turn has not ended")
        let diff = [RepoDiff(repo: "web", path: "/w/web", hunks: [Hunk(path: "src/a.ts", turns: [5]), Hunk(path: "src/a.ts", turns: [5, 9]),
                                                                 Hunk(path: "src/a.ts", turns: [9]), Hunk(path: "src/b.ts", turns: [5])])]
        #expect(EditHunks.counts(calls, diffs: diff) == ["e2": 2])
        #expect(EditHunks.words(2) == "2 hunks · d shows them")
        #expect(EditHunks.words(1) == "1 hunk · d shows it")
        #expect(EditHunks.count(2) == "2 hunks")
        #expect(EditHunks.count(1) == "1 hunk")
    }

    /// EditPatch: edit of tax.ts folds open to the hunk turn 7 wrote (not
    /// turn 4's), with its lines; the foot counts past 12.
    @Test func editPatchByTurn() throws {
        let calls = EditHunks.calls(Fixtures.provenanceTurn)
        let patches = EditHunks.patches(calls, files: PatchParser.files(Fixtures.provenanceDiff))
        let p = try #require(patches["e695"])
        #expect(p.turn == 700)
        #expect(p.file == "/w/web\u{0}src/cart/tax.ts")
        #expect(p.hunks.map(\.newStart) == [42], "turn 4's hunk stays out")
        #expect(p.lines == PatchRows.count(p.hunks, layout: .unified))
        #expect(p.more == max(0, p.lines - 12))
        #expect(EditPatch.more(6) == "6 more lines · Open in Diff")
        #expect(EditPatch.more(1) == "1 more line · Open in Diff")
    }

    /// TurnChanges: each turn on screen fetched once, three at a time; a
    /// node gone before its fetch began gives it up.
    @Test func turnChangesFetchOncePerTurn() async throws {
        let gate = Gate()
        let store = TurnChangesStore(owner: "s") { seq in
            gate.asked.append(seq)
            await withCheckedContinuation { gate.release[seq] = $0 }
            return [RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "a\(seq).ts", added: seq, deleted: 1)])]
        }
        for seq in [100, 200, 300, 400, 500] { store.want(seq) }
        store.want(100)
        store.drop(500)
        try await waitUntil("three fetches") { gate.release.count == 3 }
        #expect(gate.asked == [100, 200, 300], "three at a time")
        gate.release[100]?.resume()
        try await waitUntil("the fourth fetch") { gate.release.count == 4 }
        #expect(gate.asked == [100, 200, 300, 400], "500 left the screen")
        #expect(store.changes[100]?.files.map(\.path) == ["a100.ts"])
        store.want(100)
        #expect(store.fetches == 4, "a finished turn is not asked again")
        for seq in [200, 300, 400] { gate.release[seq]?.resume() }
        try await waitUntil("four cards") { store.changes.count == 4 }
    }

    /// The fake fetch's calls and the continuations that let each finish.
    private final class Gate {
        var asked: [Int] = []
        var release: [Int: CheckedContinuation<Void, Never>] = [:]
    }
}
