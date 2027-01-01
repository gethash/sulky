import Foundation
import SulkyKit
import Testing

/// The header chips' capsule (live or plain), the hairline between the
/// groups and the fold with it.
struct HeaderChipLookTests {
    private func live(_ k: HeaderChipKind, _ f: HeaderChipFacts = HeaderChipFacts()) -> Bool { HeaderChipLook.isLive(k, f) }

    @Test func identityAndReferenceChipsAreNeverLive() {
        let busy = HeaderChipFacts(planToApprove: true, run: .running, subagentsRunning: 2, subagentsWaiting: 1, startedWaiting: 3)
        for k in [HeaderChipKind.branch, .folder, .pr, .startedBy] {
            #expect(!live(k, busy), "\(k)")
        }
    }

    @Test func planIsLiveOnlyToApprove() {
        #expect(!live(.plan))
        #expect(live(.plan, HeaderChipFacts(planToApprove: true)))
    }

    /// The checklist's capsule: a turn runs and an entry is still open.
    @Test func tasksAreLiveWhileATurnRunsWithAnOpenEntry() {
        func progress(_ statuses: [String]) -> TaskProgress { TaskProgress(statuses.map { PlanEntry(content: "x", status: $0) }) }
        let open = progress(["completed", "in_progress", "pending"])
        let done = progress(["completed", "completed"])
        #expect(!live(.tasks))
        #expect(live(.tasks, HeaderChipFacts(tasksOpen: HeaderChipLook.tasksOpen(open, turnRunning: true))))
        #expect(!live(.tasks, HeaderChipFacts(tasksOpen: HeaderChipLook.tasksOpen(open, turnRunning: false))), "after the turn the chip stays, plain")
        #expect(!live(.tasks, HeaderChipFacts(tasksOpen: HeaderChipLook.tasksOpen(done, turnRunning: true))), "nothing left open")
        #expect(!live(.tasks, HeaderChipFacts(tasksOpen: HeaderChipLook.tasksOpen(progress([]), turnRunning: true))))
    }

    @Test func runIsLiveWhenRunningOrFailed() {
        #expect(live(.run, HeaderChipFacts(run: .running)))
        #expect(live(.run, HeaderChipFacts(run: .failed)))
        #expect(!live(.run, HeaderChipFacts(run: .stopped)), "a ring is not live")
        #expect(!live(.run))
    }

    @Test func subagentsAreLiveWhileOneRunsOrWaits() {
        #expect(!live(.subagents))
        #expect(live(.subagents, HeaderChipFacts(subagentsRunning: 1)))
        #expect(live(.subagents, HeaderChipFacts(subagentsWaiting: 1)))
        let done = [Subagent(id: "a", status: SubagentStatus.done), Subagent(id: "b", status: SubagentStatus.failed)]
        let c = HeaderChipFacts.subagentCounts(done)
        #expect(!live(.subagents, HeaderChipFacts(subagentsRunning: c.running, subagentsWaiting: c.waiting)))
        let mixed = done + [Subagent(id: "c", status: SubagentStatus.running), Subagent(id: "d", status: SubagentStatus.waits)]
        #expect(HeaderChipFacts.subagentCounts(mixed) == (1, 1))
    }

    @Test func startedIsLiveWhileOneWaits() {
        #expect(!live(.started))
        #expect(live(.started, HeaderChipFacts(startedWaiting: 1)))
    }

    @Test func theRuleStandsWhileAnObjectChipIsShown() {
        #expect(!HeaderChipLook.showsRule([]))
        #expect(!HeaderChipLook.showsRule([.branch]))
        #expect(!HeaderChipLook.showsRule([.folder]))
        #expect(HeaderChipLook.showsRule([.branch, .pr]))
        #expect(HeaderChipLook.showsRule([.plan]), "no identity chip: the rule still follows Agent")
        #expect(HeaderChipKind.allCases.filter(\.isObject) == [.pr, .plan, .tasks, .run, .subagents, .started, .startedBy])
    }

    // MARK: The fold

    private let w: [CGFloat?] = [120, 60, 50, 80]

    @Test func withoutObjectChipsTheFoldIsTheChipsAlone() {
        // 120+60+50+80 + 3·6 = 328
        #expect(HeaderChipFold.shown(w, more: 30, available: 328) == 4)
        #expect(HeaderChipFold.shown(w, more: 30, available: 327) == 3)
        #expect(HeaderChipFold.shown(w, more: 30, available: 100) == 0)
        #expect(HeaderChipFold.shown([nil, nil], more: 30, available: 10) == 2, "not measured yet: all")
        #expect(HeaderChipFold.shown([], more: 30, available: 0) == 0)
    }

    @Test func theHairlineCostsItsWidthAndOneSpacing() {
        // Branch (120) | PR (60), Plan (50), Run (80): the rule from index 1.
        let one: CGFloat = HeaderChipFold.width(w, count: 1, objectsFrom: 1)
        let two: CGFloat = HeaderChipFold.width(w, count: 2, objectsFrom: 1)  // 120 + 6 + 60, + 6 + 1 for the rule
        let four: CGFloat = HeaderChipFold.width(w, count: 4, objectsFrom: 1) // 328 + 7
        #expect(one == 120, "no object chip shown: no rule")
        #expect(two == 193)
        #expect(four == 335)
        #expect(HeaderChipFold.shown(w, objectsFrom: 1, more: 30, available: 335) == 4)
        #expect(HeaderChipFold.shown(w, objectsFrom: 1, more: 30, available: 334) == 3, "120|60,50 = 249, then 6 + “+1”")
        // 120+6+60+7 = 193; + 6 + 30 = 229 for two chips.
        #expect(HeaderChipFold.shown(w, objectsFrom: 1, more: 30, available: 229) == 2)
        #expect(HeaderChipFold.shown(w, objectsFrom: 1, more: 30, available: 228) == 1, "the rule goes with the object chips")
        #expect(HeaderChipFold.shown(w, objectsFrom: 1, more: 30, available: 156) == 1)
    }

    @Test func withoutAnIdentityChipTheRuleLeadsTheRow() {
        let objects: [CGFloat?] = [60, 50]
        let one: CGFloat = HeaderChipFold.width(objects, count: 1, objectsFrom: 0) // 1 + 6 + 60
        let none: CGFloat = HeaderChipFold.width(objects, count: 0, objectsFrom: 0)
        #expect(one == 67)
        #expect(none == 0)
    }

    @Test func theNoteNeedsRoomBesideEveryChip() {
        #expect(HeaderChipFold.noteFits(chips: 300, note: 150, available: 462))
        #expect(!HeaderChipFold.noteFits(chips: 300, note: 150, available: 461))
    }
}
