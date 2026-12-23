import SulkyKit
import SwiftUI
@testable import Sulky

/// Board 216 (issue #36 A): a planner's started workspaces that wait, in
/// one Needs-you row. Four of the planner's workspaces wait (two approvals,
/// two questions), beside a workspace of its own that waits for an
/// approval, one that asks, and the planner's own question.
extension Fixtures {
    static let docsProject = Project(id: "docs", name: "docs", harness: "claude")

    private static func approval(_ id: String, _ session: String, since: Int, detail: String) -> Approval {
        Approval(id: id, sessionId: session, requestSeq: 4, requestedAt: since, toolKind: "execute", title: detail, detail: detail,
                 options: #"[{"optionId":"once","name":"Allow once","kind":"allow_once"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]"#)
    }

    private static func started(_ p: Project, _ name: String, title: String, _ s: Session, created: Int) -> BoardRow {
        var r = row(p, name, s, repos: [repo("web", branch: "sulky/\(name)", ahead: 1, added: 20, changed: 1)])
        r.workspace.title = title
        r.workspace.spawnedBy = "s20"
        r.workspace.spawnedByWorkspace = "shop/plan-checkout"
        r.workspace.createdAt = created
        return r
    }

    private static func own(_ p: Project, _ name: String, title: String, _ s: Session) -> BoardRow {
        var r = row(p, name, s, repos: [repo("web", branch: "sulky/\(name)", ahead: 0, added: 0, changed: 0)])
        r.workspace.title = title
        r.workspace.createdAt = ago(2_000)
        return r
    }

    static let groupRoundTax = session("s30", state: SessionState.needsApproval, since: ago(120), used: 34_000, size: 200_000)
    static let groupRoundTaxApproval = approval("s30:4", "s30", since: ago(120), detail: "npm test -- --watch=false")
    static let groupInvoices = session("s31", state: SessionState.needsApproval, since: ago(180), harness: "codex", model: "gpt-5.5")
    static let groupInvoicesApproval = approval("s31:4", "s31", since: ago(180), detail: "npm test invoices")
    static let groupDocs = session("s32", state: SessionState.awaitingInput, since: ago(360), model: "Haiku 4.5", summary: "Keep the changelog entry short?")
    static let groupFacets = session("s33", state: SessionState.awaitingInput, since: ago(420), harness: "opencode", model: "Sonnet 5.5",
                                     summary: "Add the price facet too?")
    static let groupNewFacet = session("s34", state: SessionState.awaitingInput, since: ago(360), harness: "opencode", model: "Sonnet 5.5",
                                       auth: "api_key", used: 142_000, size: 200_000, summary: "Should I also migrate the old facet filters?")
    static let groupPlannerAsk = session("s20", state: SessionState.awaitingInput, since: ago(540), used: 34_000, size: 200_000,
                                         summary: "Split the invoice work into two workspaces?")

    static let plannerGroupStatus: StatusResult = {
        var planner = plannerRow()
        planner.session = groupPlannerAsk
        var tests = started(shop, "tax-tests", title: "Write the tax tests", taxTests, created: ago(700))
        tests.approvals = [taxTestsApproval]
        var invoices = started(shop, "invoice-round", title: "Round invoices per order", groupInvoices, created: ago(690))
        invoices.approvals = [groupInvoicesApproval]
        let rows = [
            own(shop, "round-tax", title: "Round tax per order", groupRoundTax),
            planner, tests, invoices,
            started(docsProject, "tax-docs", title: "Document per-order tax", groupDocs, created: ago(680)),
            started(shop, "search-facets", title: "Search facets", groupFacets, created: ago(670)),
            own(shop, "facet-panel", title: "New facet panel", groupNewFacet),
        ]
        return StatusResult(projects: [ProjectSummary(id: "shop", name: "shop"), ProjectSummary(id: "docs", name: "docs")], rows: rows)
    }()

    /// Needs you, most urgent first, as the list holds it (the group stands
    /// where its first child stands).
    static let plannerGroupNeeds: [InboxEntry] = [
        entry(shop, "round-tax", groupRoundTax, approvals: [groupRoundTaxApproval]),
        entry(shop, "tax-tests", taxTests, approvals: [taxTestsApproval]),
        entry(shop, "invoice-round", groupInvoices, approvals: [groupInvoicesApproval]),
        entry(docsProject, "tax-docs", groupDocs),
        entry(shop, "search-facets", groupFacets),
        entry(shop, "facet-panel", groupNewFacet),
        entry(shop, "plan-checkout", groupPlannerAsk),
    ]

    /// The same with a workspace the planner proposed: a Review entry,
    /// which turns the splits on.
    static let plannerGroupInbox: [InboxEntry] = plannerGroupNeeds + [
        wsProposal("p6", name: "cart-fixtures", harness: "opencode", model: "haiku-4.5", since: ago(180),
                   prompt: "Plan fixtures for carts with 40 items and three tax rates.", stop: "plan"),
    ]
}

extension Scenes {
    static let plannerGroup = "waiting|shop/plan-checkout"

    @MainActor static func plannerGroupApp(review: Bool = false, split: InboxSplit = .all, open: Bool = false, selected: String? = nil) -> AppModel {
        let m = AppModel.staged(status: Fixtures.plannerGroupStatus, inbox: review ? Fixtures.plannerGroupInbox : Fixtures.plannerGroupNeeds,
                                selected: selected, options: Fixtures.claudeAsk, harnesses: Fixtures.harnesses + [Fixtures.codex])
        m.harnessOptions["opencode"] = Fixtures.openCodeOptions
        m.split = split
        if open { m.openPlanners = ["shop/plan-checkout"] }
        return m
    }

    /// One column of the board: a caption over the real sidebar.
    @MainActor static func plannerGroupColumn(_ caption: String, _ m: AppModel) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Caption(caption)
            Sidebar().environment(m).frame(width: 272, height: 560)
                .background(Palette.sidebar, in: RoundedRectangle(cornerRadius: 12))
                .environment(\.galleryFlat, true)
        }
    }

    static let plannerGroupScenes: [GalleryScene] = [
        // The board's five columns; the Review entry of its first, second and
        // fifth are left out here, since a Review entry turns the splits on
        // and All then heads by kind (see 216-planner-all-splits).
        GalleryScene(id: "216-inbox-planner-group", source: .board, title: "Inbox: a planner's started workspaces in one row", width: 1500, height: 620) {
            AnyView(HStack(alignment: .top, spacing: 16) {
                plannerGroupColumn("Folded, the default: one row for a planner's four", plannerGroupApp())
                plannerGroupColumn("Open: each child's row as it was, one level in", plannerGroupApp(open: true, selected: "shop/invoice-round"))
                plannerGroupColumn("Splits on, Approve: the group forms within the split", plannerGroupApp(review: true, split: .approve))
                plannerGroupColumn("Splits on, Ask: its own group, open here", plannerGroupApp(review: true, split: .ask, open: true))
                plannerGroupColumn("Open, the group row selected (dark in the dark theme)", {
                    let m = plannerGroupApp(open: true, selected: "shop/invoice-round")
                    m.selectPlannerRow(plannerGroup)
                    return m
                }())
            }.padding(16))
        },
        GalleryScene(id: "216-planner-all-splits", source: .component, title: "With a Review entry the splits are on and All heads by kind: the planner's four form two groups", width: 304, height: 620) {
            AnyView(plannerGroupColumn("All, splits on", plannerGroupApp(review: true, open: true)).padding(16))
        },
        GalleryScene(id: "314-nested-no-guide", source: .component, title: "A workspace's started ones in the tree: indented, no guide beside them", width: 296) {
            let m = startedApp(selected: "shop/plan-checkout", entries: Fixtures.plannerTranscript)
            return AnyView(SidebarList {
                ForEach(m.treeRows(of: "shop"), id: \.row.ref) { item in
                    TreeWorkspaceRow(title: item.row.workspace.displayTitle, state: ProjectRollup.state(of: item.row), accessory: ProjectRollup.accessory(item.row),
                                     project: "shop", nested: item.nested)
                }
            }.frame(width: 272).padding(12))
        },
    ]
}
