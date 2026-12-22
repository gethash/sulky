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

    @Test func proposalPhase() {
        #expect(ProposalActions.Phase.of(rejected: false, sentBackAt: 0) == .proposed)
        // A failure that is gone cannot have been sent.
        #expect(ProposalActions.Phase.of(rejected: false, sentBackAt: 1_700_000_000) == .proposed)
        #expect(ProposalActions.Phase.of(rejected: true, sentBackAt: 0) == .rejected)
        #expect(ProposalActions.Phase.of(rejected: true, sentBackAt: 1_700_000_000) == .sentBack)
    }

    @Test func rejectedProposalLeadsWithSendToAgent() {
        let plain = ProposalActions.state(opening: false, online: true)
        #expect(!plain.offersSendBack && !plain.canSendBack && plain.primary == .open)

        let rejected = ProposalActions.state(opening: false, online: true, phase: .rejected)
        #expect(rejected.offersSendBack && rejected.canSendBack && rejected.primary == .sendBack)
        #expect(rejected.canOpen && rejected.canDecline)

        // Sent: Send to Agent is gone, Open Pull Request leads again.
        let sent = ProposalActions.state(opening: false, online: true, phase: .sentBack)
        #expect(!sent.offersSendBack && !sent.canSendBack && sent.primary == .open && sent.canOpen)

        // While it opens, or without a daemon, Send waits.
        #expect(!ProposalActions.state(opening: true, online: true, phase: .rejected).canSendBack)
        #expect(!ProposalActions.state(opening: false, online: false, phase: .rejected).canSendBack)
    }
}
