import SulkyKit
import Testing
@testable import Sulky

/// All caught up takes the content when the last waiting entry leaves:
/// only when it was answered elsewhere, never when you work in it.
struct CaughtUpTests {
    private let ref = "shop/search-ui"

    /// Without a session id, so no notification is withdrawn.
    private var waiting: InboxEntry {
        InboxEntry(projectId: "shop", projectName: "shop", workspace: ref, state: SessionState.awaitingInput, id: "session:test")
    }

    private func model() -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: ref)
        m.applyInbox([waiting])
        #expect(m.selection == .entry(ref))
        return m
    }

    @Test func answeredElsewhereShowsCaughtUp() {
        let m = model()
        m.applyInbox([])
        #expect(m.selection == nil, "the last entry answered elsewhere makes way for All caught up")
    }

    @Test func promptSentFromHereKeepsTheWorkspace() {
        let m = model()
        m.keep(ref)
        m.applyInbox([])
        #expect(m.selection == .entry(ref), "a prompt sent from here keeps its workspace on screen")
    }

    @Test func keepingAnotherWorkspaceDoesNotHold() {
        let m = model()
        m.keep("blog/redesign")
        m.applyInbox([])
        #expect(m.selection == nil)
    }
}
