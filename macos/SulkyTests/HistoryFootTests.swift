import Testing
@testable import Sulky

/// The history files sidebar's foot row: the newest turn that
/// changed files, across runs that come newest first.
struct HistoryFootTests {
    @Test(arguments: [
        (Fixtures.taxChanges, 7, 2),
        // A run whose turns changed nothing is skipped; the older run's
        // newest turn is the answer.
        ([HistoryRun(session: Fixtures.taxRun2, number: 2, turns: [], quiet: [4, 5]), Fixtures.taxChanges[1]], 3, 1),
        // Nothing changed: none.
        ([], nil, nil),
        ([HistoryRun(session: Fixtures.taxRun1, number: 1, turns: [], quiet: [1])], nil, nil),
    ] as [([HistoryRun], Int?, Int?)])
    func theNewestTurnThatChangedFiles(runs: [HistoryRun], number: Int?, files: Int?) {
        let t = HistoryChanges.newestTurn(runs)
        #expect(t?.turn.number == number)
        #expect(t?.files == files)
    }
}
