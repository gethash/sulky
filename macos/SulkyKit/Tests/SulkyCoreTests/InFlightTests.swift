import Foundation
import SulkyKit
import Testing

/// The in-flight set behind “Opening…” and the proposal buttons' state.
struct InFlightTests {
    @Test func secondBeginIsRefused() {
        var f = InFlight<String>()
        #expect(f.isEmpty)
        let first = f.begin("web/a")
        #expect(first)
        #expect(f.contains("web/a"))
        let again = f.begin("web/a")
        #expect(!again)
        let other = f.begin("web/b")
        #expect(other)
        f.end("web/a")
        #expect(!f.contains("web/a") && f.contains("web/b"))
        let restarted = f.begin("web/a")
        #expect(restarted)
    }

    @Test func endOfAnUnknownKeyChangesNothing() {
        var f = InFlight<String>()
        f.end("x")
        #expect(f == InFlight<String>())
    }

    @Test func proposalButtons() {
        #expect(ProposalActions.state(opening: false, online: true)
                == .init(openTitle: .open, canOpen: true, canDecline: true))
        #expect(ProposalActions.state(opening: true, online: true)
                == .init(openTitle: .opening, canOpen: false, canDecline: false))
        let offline = ProposalActions.state(opening: false, online: false)
        #expect(offline.openTitle == .open && !offline.canOpen && offline.canDecline)
    }
}
