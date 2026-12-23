import SulkyKit
import Testing

/// A planner's started workspaces in one Needs-you row (board 216): which
/// entries group, where the group stands, what it counts and what an open
/// or folded group lists.
struct InboxGroupsTests {
    /// An entry: its name, the planner that started it (nil: nobody, or a
    /// review entry) and the state it waits in.
    struct E: Equatable {
        var name: String
        var planner: String?
        var state: String
    }

    static let order = ["needs_approval", "error", "setup_failed", "rate_limited", "stalled", "awaiting_input"]

    static func rows(_ entries: [E], open: Set<String> = []) -> [InboxGroups.Row<E>] {
        InboxGroups.rows(entries, planner: \.planner, state: \.state, order: order, open: open)
    }

    static func e(_ name: String, _ planner: String?, _ state: String = "awaiting_input") -> E {
        E(name: name, planner: planner, state: state)
    }

    /// A short form of a row for the assertions: "a", "[P:3]", ">b".
    static func shape(_ rows: [InboxGroups.Row<E>]) -> [String] {
        rows.map { row in
            switch row {
            case .entry(let e, let nested): (nested ? ">" : "") + e.name
            case .group(let g): "[\(g.planner):\(g.total)\(g.isOpen ? " open" : "")]"
            }
        }
    }

    @Test func twoOrMoreOfOnePlannerGroup() {
        let list = [Self.e("a", "P"), Self.e("b", "P"), Self.e("c", nil)]
        #expect(Self.shape(Self.rows(list)) == ["[P:2]", "c"])
    }

    @Test func aSingleEntryStaysARow() {
        let list = [Self.e("a", "P"), Self.e("b", "Q")]
        #expect(Self.shape(Self.rows(list)) == ["a", "b"])
    }

    @Test func entriesThatNeverGroupStayRows() {
        // The app gives them no planner: review entries, workspaces started
        // by the person.
        let list = [Self.e("rev1", nil), Self.e("rev2", nil)]
        #expect(Self.shape(Self.rows(list)) == ["rev1", "rev2"])
    }

    @Test func theGroupStandsWhereItsFirstChildStands() {
        let list = [Self.e("x", nil, "needs_approval"), Self.e("a", "P", "needs_approval"), Self.e("y", nil), Self.e("b", "P"), Self.e("z", nil)]
        #expect(Self.shape(Self.rows(list)) == ["x", "[P:2]", "y", "z"])
    }

    @Test func openListsTheChildrenInTheListsOrder() {
        let list = [Self.e("a", "P"), Self.e("y", nil), Self.e("b", "P"), Self.e("c", "P")]
        #expect(Self.shape(Self.rows(list, open: ["P"])) == ["[P:3 open]", ">a", ">b", ">c", "y"])
    }

    @Test func foldedByDefaultAndPerPlanner() {
        let list = [Self.e("a", "P"), Self.e("b", "P"), Self.e("c", "Q"), Self.e("d", "Q")]
        #expect(Self.shape(Self.rows(list)) == ["[P:2]", "[Q:2]"])
        #expect(Self.shape(Self.rows(list, open: ["Q"])) == ["[P:2]", "[Q:2 open]", ">c", ">d"])
    }

    @Test func countsByStateMostUrgentFirst() {
        let list = [Self.e("a", "P"), Self.e("b", "P", "needs_approval"), Self.e("c", "P"), Self.e("d", "P", "needs_approval"), Self.e("f", "P", "error")]
        guard case .group(let g)? = Self.rows(list).first else { Issue.record("no group"); return }
        #expect(g.counts == [.init(state: "needs_approval", count: 2), .init(state: "error", count: 1), .init(state: "awaiting_input", count: 2)])
        #expect(g.lead == "needs_approval")
        #expect(g.total == 5)
    }

    @Test func countsKeepTheOrderOfAStateTheOrderDoesNotName() {
        let c = InboxGroups.counts(["zzz", "awaiting_input", "aaa", "zzz"], order: Self.order)
        #expect(c == [.init(state: "awaiting_input", count: 1), .init(state: "zzz", count: 2), .init(state: "aaa", count: 1)])
    }

    @Test func eachListGroupsOnItsOwn() {
        // With the splits on, an approval and a question of one planner are
        // in different lists: neither makes a group.
        let approve = [Self.e("a", "P", "needs_approval")]
        let ask = [Self.e("b", "P")]
        #expect(Self.shape(Self.rows(approve)) == ["a"])
        #expect(Self.shape(Self.rows(ask)) == ["b"])
    }

    @Test func plannersWithAGroup() {
        let list = [Self.e("a", "P"), Self.e("b", "P"), Self.e("c", "Q"), Self.e("d", nil)]
        #expect(InboxGroups.planners(list, planner: \.planner) == ["P"])
    }

    @Test func emptyAndUngroupedListsPassThrough() {
        #expect(Self.rows([]).isEmpty)
        #expect(Self.shape(Self.rows([Self.e("a", nil), Self.e("b", nil)])) == ["a", "b"])
    }
}
