import SulkyKit
import Testing
@testable import Sulky

/// A planner's started workspaces in one Needs-you row (board 216): which
/// entries group, what a folded and an open group list, the keys' model
/// (fold, skip, n, ← on a child), and that the actions leave the group row
/// alone.
@MainActor
struct PlannerGroupTests {
    static let planner = "shop/plan-checkout"

    private func model(review: Bool = false, split: InboxSplit = .all, open: Bool = false, selected: String? = nil) -> AppModel {
        Scenes.plannerGroupApp(review: review, split: split, open: open, selected: selected)
    }

    /// The rows as the sidebar lists them: "Plan the checkout rework" for
    /// the group, ">name" for a child of an open group.
    private func shape(_ m: AppModel) -> [String] {
        m.listedRows.map { row in
            switch row {
            case .entry(let e, let nested): (nested ? ">" : "") + shortName(e.workspace)
            case .group(let g): "[\(g.title) \(g.total)]"
            }
        }
    }

    @Test func aPlannersStartedWorkspacesFormOneFoldedRow() {
        let m = model()
        #expect(shape(m) == ["round-tax", "[Plan the checkout rework 4]", "facet-panel", "plan-checkout"])
        guard case .group(let g)? = m.listedRows.dropFirst().first else { Issue.record("no group"); return }
        // Counts by state, most urgent first, in the project row's words.
        #expect(g.counts.map(\.state) == [SessionState.needsApproval, SessionState.awaitingInput])
        #expect(g.counts.map(\.count) == [2, 2])
        #expect(g.lead == SessionState.needsApproval)
        #expect(g.words == "2 approval · 2 wait")
        #expect(g.head == "4 started workspaces need you")
        #expect(g.isOpen == false)
    }

    @Test func theGroupStandsOpenWithItsChildrenOneLevelIn() {
        let m = model(open: true)
        #expect(shape(m) == ["round-tax", "[Plan the checkout rework 4]", ">tax-tests", ">invoice-round", ">tax-docs", ">search-facets", "facet-panel", "plan-checkout"])
    }

    @Test func theCountsStayPerEntry() {
        let m = model()
        #expect(m.listed.count == 7)
        #expect(m.needsYou.count == 7)
        #expect(m.listed.filter(\.needsYou).count == 7)
    }

    @Test func aReviewEntryTurnsTheSplitsOnAndEachSplitGroupsForItself() {
        let m = model(review: true)
        #expect(m.showsSplits)
        // All heads by kind: the planner's two approvals and two questions
        // are two groups.
        #expect(shape(m) == ["round-tax", "[Plan the checkout rework 2]", "[Plan the checkout rework 2]", "facet-panel", "plan-checkout", "plan-checkout"])
        #expect(m.listedRows.compactMap { row -> String? in if case .group(let g) = row { g.id } else { nil } }
            == ["approve|\(Self.planner)", "ask|\(Self.planner)"])
        // The Review entry never groups; the planner's own question is its own row.
        m.split = .approve
        #expect(shape(m) == ["round-tax", "[Plan the checkout rework 2]"])
        m.split = .ask
        #expect(shape(m) == ["[Plan the checkout rework 2]", "facet-panel", "plan-checkout"])
    }

    @Test func aSingleEntryOfAPlannerStaysARow() {
        var inbox = Fixtures.plannerGroupNeeds
        inbox.removeAll { $0.workspace == "docs/tax-docs" || $0.workspace == "shop/search-facets" || $0.workspace == "shop/invoice-round" }
        let m = AppModel.staged(status: Fixtures.plannerGroupStatus, inbox: inbox)
        #expect(shape(m) == ["round-tax", "tax-tests", "facet-panel", "plan-checkout"])
    }

    @Test func reviewEntriesNeverGroup() {
        // Two proposals of one planner: each stays a Review row.
        let m = AppModel.staged(status: Fixtures.plannerGroupStatus, inbox: Fixtures.wsProposals)
        #expect(m.listedRows.allSatisfy { if case .entry = $0 { true } else { false } })
    }

    @Test func theFoldIsPerPlannerAndToggles() {
        let m = model()
        m.togglePlanner(Self.planner)
        #expect(m.openPlanners == [Self.planner])
        m.togglePlanner(Self.planner)
        #expect(m.openPlanners.isEmpty)
        m.setPlanner(Self.planner, open: true)
        #expect(m.plannerGroup("waiting|" + Self.planner)?.isOpen == true)
    }

    @Test func nextWaitingReachesEveryChildAndUnfoldsItsGroup() {
        let m = model(selected: "shop/round-tax")
        #expect(m.openPlanners.isEmpty)
        m.nextWaiting()
        // The first child after round-tax in the list.
        #expect(m.selectedRef == "shop/tax-tests" || m.selection == .entry("shop/tax-tests"))
        #expect(m.openPlanners == [Self.planner])
        #expect(m.plannerRowID == nil)
    }

    @Test func leftOnAChildFoldsItsGroupAndSelectsTheGroupRow() {
        let m = model(open: true, selected: "shop/invoice-round")
        let child = m.currentEntry!
        #expect(m.foldGroup(of: child))
        #expect(m.openPlanners.isEmpty)
        #expect(m.plannerRowID == "waiting|" + Self.planner)
        // The detail keeps what it showed.
        #expect(m.selection == .entry("shop/invoice-round"))
        // An entry that is not in a group has nothing to fold.
        let alone = m.inbox.first { $0.workspace == "shop/round-tax" }!
        #expect(!m.foldGroup(of: alone))
    }

    @Test func actionsActOnAChildOnly() {
        let m = model(open: true, selected: "shop/invoice-round")
        #expect(m.currentEntry?.workspace == "shop/invoice-round")
        m.selectPlannerRow("waiting|" + Self.planner)
        // The group row is selected: no entry is current, so snooze and
        // acknowledge have no target.
        #expect(m.currentEntry == nil)
        #expect(m.snoozeTarget == nil)
        // Any other way of selecting leaves the group row.
        m.highlight(m.inbox.first { $0.workspace == "shop/round-tax" }!)
        #expect(m.plannerRowID == nil)
        #expect(m.currentEntry?.workspace == "shop/round-tax")
    }

    @Test func anEntryOpenedAnotherWayUnfoldsItsGroup() {
        let m = model()
        let hidden = m.inbox.first { $0.workspace == "docs/tax-docs" }!
        #expect(m.hiddenInFoldedGroup(hidden))
        m.open(hidden)
        #expect(m.openPlanners == [Self.planner])
        #expect(!m.hiddenInFoldedGroup(hidden))
    }

    @Test func anArchivedPlannerKeepsItsTitleOnTheRow() {
        var status = Fixtures.plannerGroupStatus
        status.rows.removeAll { $0.ref == Self.planner }
        var inbox = Fixtures.plannerGroupNeeds
        inbox.removeAll { $0.workspace == Self.planner }
        let m = AppModel.staged(status: status, inbox: inbox)
        var w = Workspace(id: "shop-plan-checkout", projectId: "shop", name: "plan-checkout", title: "Plan the checkout rework")
        w.archivedAt = Fixtures.ago(60)
        m.archived["shop"] = ArchivedList(items: [w], more: false, loaded: true)
        guard case .group(let g)? = m.listedRows.dropFirst().first else { Issue.record("no group"); return }
        #expect(g.title == "Plan the checkout rework")
    }
}
