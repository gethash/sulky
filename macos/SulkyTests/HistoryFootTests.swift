import Testing
@testable import Sulky

/// The history files sidebar's foot row: the newest turn that
/// changed files, across runs that come newest first.
struct HistoryFootTests {
    @Test func takesTheNewestRunsNewestTurn() {
        let t = HistoryChanges.newestTurn(Fixtures.taxChanges)
        #expect(t?.turn.number == 7)
        #expect(t?.files == 2)
    }

    @Test func skipsARunWhoseTurnsChangedNothing() {
        let quiet = HistoryRun(session: Fixtures.taxRun2, number: 2, turns: [], quiet: [4, 5])
        let older = Fixtures.taxChanges[1]
        #expect(HistoryChanges.newestTurn([quiet, older])?.turn.number == 3)
    }

    @Test func noneWithoutChanges() {
        #expect(HistoryChanges.newestTurn([]) == nil)
        let quiet = HistoryRun(session: Fixtures.taxRun1, number: 1, turns: [], quiet: [1])
        #expect(HistoryChanges.newestTurn([quiet]) == nil)
    }
}
