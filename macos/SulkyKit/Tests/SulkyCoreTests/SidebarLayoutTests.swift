import Foundation
import SulkyKit
import Testing

/// The sidebar's sections from the daemon's project list, and the
/// workspace order every list of workspaces uses.
struct SidebarLayoutTests {
    static func project(_ id: String, group: String = "") -> ProjectSummary {
        ProjectSummary(id: id, name: id, group: group)
    }

    @Test func ungroupedComeFirstThenEachGroupInOrder() {
        let l = SidebarLayout(projects: [Self.project("shop"), Self.project("blog"), Self.project("infra", group: "Work"),
                                         Self.project("api", group: "Work"), Self.project("dotfiles", group: "Private")])
        #expect(l.ungrouped.map(\.id) == ["shop", "blog"])
        #expect(l.groups.map(\.name) == ["Work", "Private"])
        #expect(l.groups[0].projects.map(\.id) == ["infra", "api"])
        #expect(l.ordered.map(\.id) == ["shop", "blog", "infra", "api", "dotfiles"])
        #expect(l.group(of: "api") == "Work")
        #expect(l.group(of: "shop") == nil)
    }

    @Test func noGroupsIsOneFlatList() {
        let l = SidebarLayout(projects: [Self.project("a"), Self.project("b")])
        #expect(!l.hasGroups)
        #expect(l.ordered.map(\.id) == ["a", "b"])
        #expect(SidebarLayout(projects: []).ordered.isEmpty)
    }

    @Test func aGroupsProjectsAreGatheredWhereverTheyArrive() {
        let l = SidebarLayout(projects: [Self.project("a", group: "G"), Self.project("b", group: "H"), Self.project("c", group: "G")])
        #expect(l.groups.map(\.name) == ["G", "H"])
        #expect(l.groups[0].projects.map(\.id) == ["a", "c"])
    }

    @Test func theArrangementIsTheLayoutAsIdsAndRoundTrips() {
        let l = SidebarLayout(projects: [Self.project("shop"), Self.project("infra", group: "Work")])
        #expect(l.arrangement == ProjectArrangement(ungrouped: ["shop"], groups: [.init(name: "Work", projects: ["infra"])]))
        #expect(l.arrangement.params.groups == [ProjectGroup(name: "Work", projects: ["infra"])])
    }

    // MARK: WorkspaceOrder

    struct W { var ref: String; var main = false; var at: Int }

    static func order(_ ws: [W]) -> [String] {
        WorkspaceOrder.sorted(ws, isMain: \.main, createdAt: \.at, ref: \.ref).map(\.ref)
    }

    @Test func mainFirstThenNewestFirst() {
        let ws = [W(ref: "shop/old", at: 100), W(ref: "shop/new", at: 300), W(ref: "shop/main", main: true, at: 1), W(ref: "shop/mid", at: 200)]
        #expect(Self.order(ws) == ["shop/main", "shop/new", "shop/mid", "shop/old"])
    }

    @Test func equalTimesGoByRef() {
        #expect(Self.order([W(ref: "shop/b", at: 5), W(ref: "shop/a", at: 5)]) == ["shop/a", "shop/b"])
    }

    @Test func startedChildrenAreNewestFirst() {
        let kids = [W(ref: "a", at: 1), W(ref: "b", at: 3), W(ref: "c", at: 2)]
        #expect(WorkspaceOrder.newestFirst(kids, createdAt: \.at, ref: \.ref).map(\.ref) == ["b", "c", "a"])
    }
}
