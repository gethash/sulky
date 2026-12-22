import Foundation
import SulkyKit
import Testing

/// The project layout's moves (ProjectTreeRow README): reorder, group by
/// drop, header drops, menus and VoiceOver steps.
struct ProjectArrangementTests {
    /// shop blog website | Work: infra api | Private: dotfiles
    static let base = ProjectArrangement(
        ungrouped: ["shop", "blog", "website"],
        groups: [.init(name: "Work", projects: ["infra", "api"]), .init(name: "Private", projects: ["dotfiles"])])

    static func group(_ a: ProjectArrangement, _ name: String) -> [String]? {
        a.groups.first { $0.name == name }?.projects
    }

    @Test func aProjectMovesBetweenRowsOfItsList() {
        #expect(Self.base.moving("website", before: "shop").ungrouped == ["website", "shop", "blog"])
        #expect(Self.base.moving("shop", after: "blog").ungrouped == ["blog", "shop", "website"])
        #expect(Self.base.moving("shop", after: "website").ungrouped == ["blog", "website", "shop"])
    }

    @Test func aDropLineInsideAGroupLandsInThatGroup() {
        // Board 204, cell 1: blog goes inside Work, after infra.
        let a = Self.base.moving("blog", after: "infra")
        #expect(a.ungrouped == ["shop", "website"])
        #expect(Self.group(a, "Work") == ["infra", "blog", "api"])
        #expect(Self.base.moving("blog", before: "infra").groups[0].projects == ["blog", "infra", "api"])
    }

    @Test func aProjectDroppedWhereItIsChangesNothing() {
        #expect(Self.base.moving("blog", before: "blog") == Self.base)
        #expect(Self.base.moving("blog", after: "blog") == Self.base)
        #expect(Self.base.moving("blog", to: .ungrouped(before: "blog")) == Self.base)
        #expect(Self.base.moving("nope", after: "shop") == Self.base)
        #expect(Self.base.moving("shop", after: "nope") == Self.base)
    }

    @Test func ontoAProjectRowMakesTheFirstGroupOfTheTwo() {
        // Board 204, cells 2 and 4: blog onto shop → New Group (shop, blog), first.
        let a = Self.base.grouping("blog", onto: "shop", name: "New Group")
        #expect(a.ungrouped == ["website"])
        #expect(a.groups.map(\.name) == ["New Group", "Work", "Private"])
        #expect(a.groups[0].projects == ["shop", "blog"])
    }

    @Test func aSecondNewGroupGetsANumber() {
        let a = Self.base.grouping("blog", onto: "shop", name: "New Group")
        let b = a.grouping("website", name: "New Group")
        #expect(b.groups.map(\.name) == ["New Group 2", "New Group", "Work", "Private"])
        #expect(b.ungrouped.isEmpty)
    }

    @Test func ontoARowInAGroupJoinsThatGroupAfterIt() {
        let a = Self.base.grouping("shop", onto: "infra", name: "New Group")
        #expect(Self.group(a, "Work") == ["infra", "shop", "api"])
        #expect(a.groups.count == 2)
    }

    @Test func ontoAHeaderAppendsToTheGroup() {
        let a = Self.base.moving("blog", intoGroup: "Private")
        #expect(Self.group(a, "Private") == ["dotfiles", "blog"])
        #expect(a.ungrouped == ["shop", "website"])
        #expect(Self.base.moving("blog", intoGroup: "Gone") == Self.base)
    }

    @Test func aGroupLeftEmptyDisappears() {
        let a = Self.base.moving("dotfiles", to: .ungrouped(before: nil))
        #expect(a.groups.map(\.name) == ["Work"])
        #expect(a.ungrouped == ["shop", "blog", "website", "dotfiles"])
        // Moving the only project of a group into the same group keeps it.
        #expect(Self.base.moving("dotfiles", intoGroup: "Private").groups.map(\.name) == ["Work", "Private"])
        // Grouping a one-project group's project onto another leaves no hole.
        let b = Self.base.grouping("dotfiles", onto: "shop", name: "New Group")
        #expect(b.groups.map(\.name) == ["New Group", "Work"])
    }

    @Test func noGroupPutsTheProjectAtTheEndOfTheUngrouped() {
        let a = Self.base.ungrouping("infra")
        #expect(a.ungrouped == ["shop", "blog", "website", "infra"])
        #expect(Self.group(a, "Work") == ["api"])
    }

    @Test func newGroupFromProjectMakesTheFirstGroup() {
        let a = Self.base.grouping("blog", name: "New Group")
        #expect(a.groups.first == .init(name: "New Group", projects: ["blog"]))
        #expect(a.ungrouped == ["shop", "website"])
    }

    @Test func groupsMoveAmongGroups() {
        #expect(Self.base.movingGroup("Private", before: "Work").groups.map(\.name) == ["Private", "Work"])
        #expect(Self.base.movingGroup("Work", before: nil).groups.map(\.name) == ["Private", "Work"])
        #expect(Self.base.movingGroup("Work", before: "Work") == Self.base)
        // The ungrouped block is never below a group.
        #expect(Self.base.movingGroup("Private", before: "Work").ungrouped == Self.base.ungrouped)
    }

    @Test func aGroupIsRenamedInPlace() {
        let a = Self.base.renaming("Work", to: "  Clients ")
        #expect(a.groups.map(\.name) == ["Clients", "Private"])
        #expect(Self.base.renaming("Work", to: "Private") == Self.base)
        #expect(Self.base.renaming("Work", to: "   ") == Self.base)
        #expect(Self.base.renaming("Work", to: String(repeating: "x", count: 65)) == Self.base)
        #expect(Self.base.renaming("Work", to: "Work") == Self.base)
    }

    @Test func ungroupMovesTheProjectsToTheEndOfTheUngrouped() {
        let a = Self.base.ungroupingGroup("Work")
        #expect(a.ungrouped == ["shop", "blog", "website", "infra", "api"])
        #expect(a.groups.map(\.name) == ["Private"])
    }

    @Test func stepsGoThroughTheWholeLayout() {
        // Down: out of the ungrouped into the first group, then through it.
        let a = Self.base.moved("website", by: 1)
        #expect(a?.ungrouped == ["shop", "blog"])
        #expect(a.flatMap { Self.group($0, "Work") } == ["website", "infra", "api"])
        #expect(Self.base.moved("shop", by: 1)?.ungrouped == ["blog", "shop", "website"])
        #expect(Self.base.moved("infra", by: 1).flatMap { Self.group($0, "Work") } == ["api", "infra"])
        // Up from a group's first project: the end of the list above.
        #expect(Self.base.moved("infra", by: -1)?.ungrouped == ["shop", "blog", "website", "infra"])
        #expect(Self.base.moved("dotfiles", by: -1).flatMap { Self.group($0, "Work") } == ["infra", "api", "dotfiles"])
        // A group of one that loses its project is gone.
        #expect(Self.base.moved("dotfiles", by: -1)?.groups.map(\.name) == ["Work"])
        // The ends.
        #expect(Self.base.moved("shop", by: -1) == nil)
        #expect(Self.base.moved("dotfiles", by: 1) == nil)
        #expect(Self.base.moved("nope", by: 1) == nil)
    }

    @Test func groupStepsSwapNeighbours() {
        #expect(Self.base.movedGroup("Work", by: 1)?.groups.map(\.name) == ["Private", "Work"])
        #expect(Self.base.movedGroup("Work", by: -1) == nil)
        #expect(Self.base.movedGroup("Private", by: 1) == nil)
    }

    @Test func paramsCarryTheFullLayout() {
        let p = Self.base.grouping("blog", onto: "shop", name: "New Group").params
        #expect(p.projects == ["website"])
        #expect(p.groups.map(\.name) == ["New Group", "Work", "Private"])
        #expect(p.groups[0].projects == ["shop", "blog"])
    }

    @Test func dropsMapToMoves() {
        let a = Self.base
        #expect(a.dropping(project: "blog", .onto("shop"), newGroupName: "New Group").groups.first?.projects == ["shop", "blog"])
        #expect(a.dropping(project: "blog", .intoGroup("Private"), newGroupName: "x") == a.moving("blog", intoGroup: "Private"))
        #expect(a.dropping(project: "infra", .ungroupedEnd, newGroupName: "x") == a.ungrouping("infra"))
        #expect(a.dropping(project: "shop", .after("blog"), newGroupName: "x").ungrouped == ["blog", "shop", "website"])
        // A project is never dropped as a group, nor a group onto a project.
        #expect(a.dropping(project: "shop", .groupBefore("Work"), newGroupName: "x") == a)
        #expect(a.dropping(group: "Work", .onto("shop")) == a)
        #expect(a.dropping(group: "Private", .groupBefore("Work")).groups.map(\.name) == ["Private", "Work"])
        #expect(a.dropping(group: "Work", .groupBefore(nil)).groups.map(\.name) == ["Private", "Work"])
        // Last group dropped after the last group: nothing moves.
        #expect(a.dropping(group: "Private", .groupBefore(nil)) == a)
        #expect(a.isGrouped("api") && !a.isGrouped("shop"))
    }

    @Test func nameValidation() {
        #expect(Self.base.validName(" Work2 ") == "Work2")
        #expect(Self.base.validName("Work") == nil)
        #expect(Self.base.validName("Work", renaming: "Work") == "Work")
        #expect(Self.base.validName("") == nil)
    }
}
