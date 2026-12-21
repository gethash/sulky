import Foundation
import SulkyKit
import Testing

/// When the composer's Compact is hidden, dimmed or live.
struct CompactAvailabilityTests {
    @Test func hiddenWithoutTheCommandOrASession() {
        #expect(CompactAvailability.of(offered: false, active: true, turnRunning: false) == .hidden)
        #expect(CompactAvailability.of(offered: true, active: false, turnRunning: false) == .hidden)
        #expect(CompactAvailability.of(offered: false, active: false, turnRunning: true) == .hidden)
    }

    @Test func waitsWhileATurnRuns() {
        #expect(CompactAvailability.of(offered: true, active: true, turnRunning: true) == .waiting)
    }

    @Test func enabledBetweenTurns() {
        #expect(CompactAvailability.of(offered: true, active: true, turnRunning: false) == .enabled)
    }

    @Test func contextShowsOnlyForALiveSessionWithASize() {
        #expect(CompactAvailability.showsContext(size: 200_000, active: true))
        #expect(!CompactAvailability.showsContext(size: 0, active: true))
        #expect(!CompactAvailability.showsContext(size: 200_000, active: false))
    }
}
