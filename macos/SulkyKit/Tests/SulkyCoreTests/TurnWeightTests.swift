import Foundation
import SulkyKit
import Testing

/// A turn's weight by the context it added (S < 5k, M < 20k, L < 60k, XL),
/// and the facts the transcript's turn divider shows.
struct TurnWeightTests {
    @Test func thresholds() {
        #expect(TurnWeight(added: 0) == .s && TurnWeight(added: 4_999) == .s)
        #expect(TurnWeight(added: 5_000) == .m && TurnWeight(added: 19_999) == .m)
        #expect(TurnWeight(added: 20_000) == .l && TurnWeight(added: 59_999) == .l)
        #expect(TurnWeight(added: 60_000) == .xl)
    }

    @Test func factsByTheSeqThatEndedEachTurn() {
        let turns = [Turn(seq: 30, contextUsed: 40_000, files: 0), Turn(seq: 10, contextUsed: 20_000, files: 2),
                     Turn(seq: 50, contextUsed: 10_000, files: 1)]
        let f = TurnFact.facts(turns)
        #expect(f[10] == TurnFact(number: 1, files: 2, added: nil), "the first turn holds the system prompt too")
        #expect(f[30]?.number == 2 && f[30]?.added == 20_000 && f[30]?.weight == .l)
        #expect(f[50]?.added == 0 && f[50]?.weight == .s, "a compaction adds nothing")
    }

    @Test func sharedOnlyInAFolderWorkspace() {
        let turns = [Turn(seq: 10, files: 1, shared: true), Turn(seq: 20, files: 2)]
        for kind in ["main", "direct"] {
            let f = TurnFact.facts(turns, kind: kind)
            #expect(f[10]?.shared == true && f[20]?.shared == false, "\(kind): the turn the daemon marked")
        }
        #expect(TurnFact.facts(turns, kind: "worktree")[10]?.shared == false, "a worktree shares no folder")
        #expect(TurnFact.facts(turns)[10]?.shared == false, "an unknown workspace says nothing")
    }
}
