import SulkyKit
import Testing
@testable import Sulky

/// The Diff window's patch reading: hunks land on their file whatever git
/// does to line ends and paths.
struct PatchParserTests {
    /// Seqs count per session: a hunk's chips follow `turn_refs` – the
    /// shown run's turns by number, an earlier run's named as such – and
    /// fall back to the bare `turns` only from a daemon without sessions.
    @Test func hunkChipsFollowTurnRefs() throws {
        let patch = "diff --git a/a.ts b/a.ts\n--- a/a.ts\n+++ b/a.ts\n@@ -1 +1,3 @@\n x\n+y\n+z\n"
        let refs = [TurnRef(seq: 9, session: "now"), TurnRef(seq: 4, session: "old"), TurnRef(seq: 6, session: "old")]
        let d = RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "a.ts", added: 2)], patch: patch,
                         hunks: [Hunk(path: "a.ts", oldStart: 1, oldLines: 1, newStart: 1, newLines: 3, turns: [9, 4, 6], turnRefs: refs)])
        let h = try #require(PatchParser.files([d]).first?.hunks.first)
        #expect(h.turnRefs.map(\.session) == ["now", "old", "old"])
        #expect(h.turns(in: "now") == [9], "another run's seqs are not this session's")
        #expect(h.turns(in: nil) == [9, 4, 6])

        // The earlier run's turns not loaded yet: one chip for that run.
        let numbers: [String: [Int: Int]] = ["now": [9: 3]]
        var chips = HunkChip.list(h, current: "now") { numbers[$0]?[$1] }
        #expect(chips.map(\.label) == [String(localized: "turn \(3)", comment: "Diff window: a turn without a prompt"),
                                        String(localized: "earlier run", comment: "Files: a hunk's chip, written in an earlier run of the workspace")])
        #expect(chips.last?.seq == 6 && chips.last?.earlier == true && chips.first?.earlier == false)
        // Loaded: each turn by its number in its own run.
        let old = [Turn(seq: 4), Turn(seq: 6)]
        chips = HunkChip.list(h, current: "now") { s, seq in s == "now" ? numbers[s]?[seq] : HunkChip.number(of: seq, in: old) }
        #expect(chips.map(\.number) == [3, 1, 2] && chips.map(\.session) == ["now", "old", "old"])

        // An older daemon: the bare turns, taken as the shown run's.
        var bare = h
        bare.turnRefs = []
        chips = HunkChip.list(bare, current: "now") { $0 == "now" && $1 == 9 ? 3 : nil }
        #expect(chips.map(\.number) == [3] && chips.allSatisfy { !$0.earlier })
    }

    @Test @MainActor func selectionSkipsNotesAndSurvivesReload() {
        let patch = "diff --git a/a.ts b/a.ts\n--- a/a.ts\n+++ b/a.ts\n@@ -1 +1 @@\n-x\n\\ No newline at end of file\n+y\n"
        let d = DiffModel.staged(ref: "p/w", app: AppModel(settings: AppSettings()),
                                 diffs: [RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "a.ts", added: 1, deleted: 1)], patch: patch)])
        d.click(line: 0, extend: false)
        d.moveSelection(1, extend: false)
        #expect(d.selection == 2...2)
        d.click(line: 1, extend: false)
        #expect(d.selection == 2...2)
    }

    /// ⌘C copies the selection; removed and added lines together keep their
    /// signs, notes never come along.
    @Test @MainActor func copiedTextOfTheSelection() {
        let patch = "diff --git a/a.ts b/a.ts\n--- a/a.ts\n+++ b/a.ts\n@@ -1,2 +1,2 @@\n keep\n-x\n\\ No newline at end of file\n+y\n"
        let d = DiffModel.staged(ref: "p/w", app: AppModel(settings: AppSettings()),
                                 diffs: [RepoDiff(repo: "web", path: "/w/web", numstat: [FileStat(path: "a.ts", added: 1, deleted: 1)], patch: patch)])
        #expect(d.copiedText == nil)
        d.click(line: 3, extend: false)
        #expect(d.copiedText == "y")
        d.click(line: 0, extend: true)
        #expect(d.copiedText == " keep\n-x\n+y")
    }
}
