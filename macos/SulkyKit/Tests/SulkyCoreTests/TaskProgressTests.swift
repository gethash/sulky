import Foundation
import SulkyKit
import Testing

/// How far the agent's checklist has come (board 414).
struct TaskProgressTests {
    private func progress(_ statuses: [String]) -> TaskProgress {
        TaskProgress(statuses.enumerated().map { PlanEntry(content: "entry \($0.offset)", status: $0.element) })
    }

    @Test func countsDoneAndTotal() {
        let p = progress(["completed", "completed", "in_progress", "pending"])
        #expect(p.done == 2 && p.total == 4)
        #expect(p.current == 2 && p.step == 3 && p.hasOpen && !p.allDone)
        #expect(p.currentContent == "entry 2")
    }

    /// The entry in progress wins over an earlier pending one.
    @Test func theOpenEntryPrefersInProgress() {
        let p = progress(["completed", "pending", "in_progress", "pending"])
        #expect(p.current == 2 && p.step == 3)
        #expect(progress(["completed", "pending", "pending"]).current == 1, "else the first that is still pending")
    }

    @Test func everyEntryDone() {
        let p = progress(["completed", "completed"])
        #expect(p.allDone && !p.hasOpen && p.current == nil && p.step == nil && p.currentContent == nil)
        #expect(p.done == 2 && p.total == 2)
    }

    @Test func noEntriesIsNeitherOpenNorDone() {
        let p = progress([])
        #expect(p.total == 0 && p.done == 0 && !p.hasOpen && !p.allDone && p.step == nil)
    }

    /// A status the harness invented still counts as open, never as done.
    @Test func unknownStatusesAreOpen() {
        let p = progress(["completed", "blocked"])
        #expect(p.done == 1 && p.current == 1 && !p.allDone)
    }
}
