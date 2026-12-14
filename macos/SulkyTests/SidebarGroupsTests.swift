import SulkyKit
import Testing
@testable import Sulky

/// Project order, groups and the workspace order in the app model
/// (ProjectTreeRow README): the sidebar, the Board and the pickers read the
/// same layout; a group's fold is the client's; a group name that cannot be
/// kept says why.
@MainActor
struct SidebarGroupsTests {
    private func model(_ status: StatusResult = Fixtures.groupedStatus) -> AppModel {
        AppModel.staged(status: status, inbox: [])
    }

    @Test func projectsComeInTheLayoutOrder() {
        let m = model()
        #expect(m.projects.map(\.id) == ["shop", "blog", "website", "infra", "api", "dotfiles", "recipes"])
        let l = m.sidebarLayout
        #expect(l.ungrouped.map(\.id) == ["shop", "blog", "website"])
        #expect(l.groups.map(\.name) == ["Work", "Private"])
        #expect(l.groups[0].projects.map(\.id) == ["infra", "api"])
        #expect(m.arrangement == ProjectArrangement(ungrouped: ["shop", "blog", "website"],
                                                    groups: [.init(name: "Work", projects: ["infra", "api"]), .init(name: "Private", projects: ["dotfiles", "recipes"])]))
    }

    @Test func workspacesStandMainFirstThenNewestFirst() {
        let m = model()
        // Board 10b: not by urgency, whatever each one's dot says.
        #expect(m.rows(of: "shop").map(\.ref) == ["shop/main", "shop/cart-tax", "shop/search-ui", "shop/checkout-v2", "shop/coupon-api"])
        #expect(m.rows(of: "blog").map(\.ref) == ["blog/main", "blog/rss-fix", "blog/redesign"])
        #expect(m.rows(of: "infra").map(\.ref) == ["infra/tf-upgrade", "infra/dns-cleanup"])
    }

    @Test func startedWorkspacesNestUnderTheirStarterNewestFirst() {
        let m = model(Fixtures.startedStatus)
        let tree = m.treeRows(of: "shop").map { "\($0.nested ? "  " : "")\($0.row.ref)" }
        #expect(tree == ["shop/main", "shop/cart-tax", "shop/search-ui", "shop/plan-checkout", "  shop/tax-docs", "  shop/invoice-round", "  shop/tax-tests",
                         "shop/checkout-v2", "shop/coupon-api"], "\(tree)")
        #expect(m.startedWorkspaces(by: "shop/plan-checkout").map(\.ref) == ["shop/tax-docs", "shop/invoice-round", "shop/tax-tests"])
    }

    @Test func aFoldedGroupHidesItsProjectsFromTheSelectableRows() {
        let m = model()
        let all = Set(m.selectableRows)
        #expect(all.contains(.workspace("infra/tf-upgrade")))
        m.foldedGroups = ["Work"]
        let folded = Set(m.selectableRows)
        #expect(!folded.contains(.workspace("infra/tf-upgrade")) && folded.contains(.workspace("shop/cart-tax")))
        #expect(m.groupFolded(m.projects.first { $0.id == "api" }!))
        #expect(!m.groupFolded(m.projects.first { $0.id == "shop" }!))
    }

    @Test func aGroupNameThatCannotBeKeptSaysWhy() {
        let m = model()
        m.renamingGroup = "Work"
        m.renameGroup("Work", to: "Private")
        #expect(m.renamingGroup == nil)
        #expect(m.result?.ok == false && m.result?.text == "There are two groups named “Private”")
        m.renameGroup("Work", to: String(repeating: "x", count: 65))
        #expect(m.result?.text == "“\(String(repeating: "x", count: 65))” is longer than 64 characters")
        // Nothing typed, or the same name: the layout and the line stay.
        m.result = nil
        m.renameGroup("Work", to: "   ")
        m.renameGroup("Work", to: "Work")
        #expect(m.result == nil)
    }

    @Test func theNewGroupIsCalledNewGroup() {
        #expect(AppModel.newGroupName == "New Group")
    }
}
