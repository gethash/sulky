import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// “compacted 14:02” (ContextGauge): only the agent's own report, said
/// while it falls in the last turn or after it; a falling fill is no
/// compaction.
@MainActor struct ContextFillTests {
    func turn(_ ts: Int, _ used: Int) -> Turn { Turn(seq: ts, ts: ts, contextUsed: used, contextSize: 200_000) }

    @Test func reportedCompaction() {
        let turns = [turn(1_000, 150_000), turn(2_000, 160_000)]
        // Reported during the last turn: said.
        #expect(ContextFill.compaction(in: turns, reported: 1_500) == Date(timeIntervalSince1970: 1.5))
        // Reported before the turn before ended: said once already.
        #expect(ContextFill.compaction(in: turns, reported: 900) == nil)
        #expect(ContextFill.compaction(in: [turn(1_000, 150_000), turn(2_000, 40_000)], reported: 500) == nil)
    }

    @Test func noGuessWithoutAReport() {
        // The fill halved, but the agent reported no compaction: nothing said.
        #expect(ContextFill.compaction(in: [turn(1_000, 150_000), turn(2_000, 40_000)], reported: 0) == nil)
    }
}
