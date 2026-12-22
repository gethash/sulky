import Foundation
import SulkyKit
import Testing

/// When the composer's Compact is hidden, dimmed or live.
struct CompactAvailabilityTests {
    @Test(arguments: [
        // No command, no session, or no session here: hidden.
        (false, true, false, CompactAvailability.hidden),
        (true, false, false, CompactAvailability.hidden),
        (false, false, true, CompactAvailability.hidden),
        // A turn runs: waiting; between turns: enabled.
        (true, true, true, CompactAvailability.waiting),
        (true, true, false, CompactAvailability.enabled),
    ])
    func availability(offered: Bool, active: Bool, turnRunning: Bool, state: CompactAvailability) {
        #expect(CompactAvailability.of(offered: offered, active: active, turnRunning: turnRunning) == state)
    }

    @Test func contextShowsOnlyForALiveSessionWithASize() {
        #expect(CompactAvailability.showsContext(size: 200_000, active: true))
        #expect(!CompactAvailability.showsContext(size: 0, active: true))
        #expect(!CompactAvailability.showsContext(size: 200_000, active: false))
    }
}
