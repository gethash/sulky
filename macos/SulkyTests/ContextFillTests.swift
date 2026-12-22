import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// “compacted 14:02” (ContextGauge): only the agent's own report, said
/// while it falls in the last turn or after it; a falling fill is no
/// compaction.
@MainActor struct ContextFillTests {
    nonisolated static func turn(_ ts: Int, _ used: Int) -> Turn { Turn(seq: ts, ts: ts, contextUsed: used, contextSize: 200_000) }

    @Test(arguments: [
        // Reported during the last turn: said.
        ([turn(1_000, 150_000), turn(2_000, 160_000)], 1_500, Date(timeIntervalSince1970: 1.5)),
        // Reported before the turn before ended: said once already.
        ([turn(1_000, 150_000), turn(2_000, 160_000)], 900, nil),
        ([turn(1_000, 150_000), turn(2_000, 40_000)], 500, nil),
        // The fill halved, but the agent reported no compaction: nothing said.
        ([turn(1_000, 150_000), turn(2_000, 40_000)], 0, nil),
    ] as [([Turn], Int, Date?)])
    func onlyTheAgentsReportIsSaid(in turns: [Turn], reported: Int, expected: Date?) {
        #expect(ContextFill.compaction(in: turns, reported: reported) == expected)
    }
}
