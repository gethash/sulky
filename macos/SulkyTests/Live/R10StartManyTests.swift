import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Start several at once (issue #21): Start All N… starts the ticked
/// proposals of one planner with one call, and a new workspace goes to
/// several projects with one prompt – a dry run first, nothing renamed –
/// against a throwaway daemon with the fake agent as two harnesses.
@Suite(.serialized)
struct R10StartManyTests {
    static let planner = R8WorkspaceProposalTests.planner

    static func options() -> DaemonFixture.Options {
        var o = R8WorkspaceProposalTests.options()
        o.harnessExtra = R2SessionTests.stopsHarness
        o.extraHarnessLines["fake2"] = R2SessionTests.stopsHarness
        return o
    }

    /// Start All is offered from two open proposals; a project that asks
    /// first keeps the one that asked for Auto on its card, the rest start in
    /// one call, the planner hears about them once and the result line names
    /// what stayed.
    @Test func startAllStartsTheTickedOnes() async throws {
        try await withApp(Self.options()) { _, model, api in
            try await R8WorkspaceProposalTests.startPlanner(api, model)
            let first = try await R8WorkspaceProposalTests.propose(api, model, name: "tax-tests", prompt: "one", stop: "plan")
            model.askStartAll(planner: Self.planner)
            #expect(model.startAll == nil, "one proposal stays with its card")
            #expect(!ProposalBatch.offered(open: model.workspaceProposals(for: Self.planner).count))
            _ = try await R8WorkspaceProposalTests.propose(api, model, name: "invoice-round", harness: "fake", prompt: "two")
            _ = try await R8WorkspaceProposalTests.propose(api, model, name: "auto-one", prompt: "three", stop: "auto")
            model.askStartAll(planner: Self.planner)
            #expect(model.startAll == Self.planner)
            model.startAll = nil

            // The project began to ask after the agent proposed.
            _ = try await api.call(SulkyMethods.projectUpdate, ProjectUpdateParams(project: "web", approvals: "ask"))
            model.projectConfigs["web"] = try await api.call(SulkyMethods.projectConfig, ProjectRef(project: "web"))
            let sheet = StartAllModel(model: model, planner: Self.planner)
            #expect(sheet.entries.map(\.name) == ["tax-tests", "invoice-round", "auto-one"], "\(sheet.entries.map(\.name))")
            #expect(sheet.entries.map(\.refusal) == [nil, nil, .asksFirst], "\(sheet.entries.map(\.refusal))")
            #expect(sheet.buttonCount == 2 && sheet.stayCount == 1)
            #expect(sheet.stop(sheet.entries[0]) == "Plan" && sheet.stop(sheet.entries[1]) == nil)
            sheet.toggle("not-a-proposal")
            sheet.toggle(sheet.entries[2].id)
            #expect(sheet.buttonCount == 2, "a refused row cannot be ticked")
            sheet.toggle(sheet.entries[1].id)
            #expect(sheet.buttonCount == 1)
            sheet.toggle(sheet.entries[1].id)
            #expect(sheet.canStart)

            await sheet.start()
            #expect(sheet.phase == .result)
            #expect(sheet.outcome.started.count == 2 && sheet.outcome.failed.isEmpty, "\(sheet.outcome) \(String(describing: sheet.failure))")
            #expect(sheet.rows.map(\.name) == ["tax-tests", "invoice-round"], "the result lists what went")
            #expect(sheet.result(first.review?.proposal ?? "") == .started(branch: "sulky/tax-tests"), "\(String(describing: sheet.result(first.review?.proposal ?? "")))")
            #expect(model.result?.ok == true && model.result?.text == "started 2 workspaces – auto-one stays on its card", "\(String(describing: model.result))")
            try await waitUntil("web/tax-tests and web/invoice-round run", timeout: 20) {
                model.row("web/tax-tests")?.session?.lastSummary.contains("echo: one") == true
                    && model.row("web/invoice-round")?.session?.lastSummary.contains("echo: two") == true
            }
            #expect(model.row("web/auto-one") == nil)
            #expect(model.workspaceProposals(for: Self.planner).map { $0.review?.title } == ["auto-one"])
            try await waitUntil("the planner hears it once", timeout: 20) {
                model.row(Self.planner)?.session?.lastSummary.contains("The person started 2 workspaces you proposed") == true
            }
        }
    }

    /// One prompt in two projects: ↩ lists them first, the dry run says
    /// ready, Start makes one workspace in each; the same name again is taken
    /// in both and nothing is renamed.
    @Test func newWorkspaceInSeveralProjects() async throws {
        var o = DaemonFixture.Options()
        var api = DaemonFixture.Project.web
        api.id = "api"
        api.repos = ["api"]
        o.projects = [.web, api]
        try await withApp(o) { _, model, _ in
            try await waitUntil("both projects") { model.projects.count == 2 }
            let draft = NewWorkspaceDraft(project: "web", fixed: false, app: model)
            draft.toggleProject("api")
            #expect(draft.isMany && draft.targetIDs == ["api", "web"] && draft.chipTitle == "api, web", "\(draft.targetIDs) \(draft.chipTitle)")
            #expect(draft.place == .new && draft.eachAgent)
            draft.composer.setDraft("Round shipping per order")

            let opened = await draft.create(prompt: "Round shipping per order", attachments: [])
            #expect(!opened, "↩ never starts at once")
            let list = try #require(draft.confirming)
            await list.check()
            #expect(list.checked && !list.name.isEmpty && list.refusal == nil, "\(String(describing: list.refusal))")
            #expect(list.states.values.allSatisfy(\.ready) && list.buttonCount == 2, "\(list.states)")
            let name = list.name
            #expect(model.row("web/\(name)") == nil && model.row("api/\(name)") == nil, "the dry run makes nothing")

            await list.start()
            #expect(list.phase == .result)
            #expect(list.outcome.started.count == 2 && list.outcome.failed.isEmpty, "\(list.outcome) \(String(describing: list.failure))")
            #expect(list.result("web") == .started(branch: "sulky/\(name)"))
            #expect(model.result?.text == "started 2 workspaces in api and web", "\(String(describing: model.result))")
            try await waitUntil("a workspace in each project") { model.row("web/\(name)") != nil && model.row("api/\(name)") != nil }
            list.close()
            #expect(model.creating == nil, "a started draft is done")

            // The same prompt again: the name is held in both.
            let again = NewWorkspaceDraft(project: "web", fixed: false, app: model)
            again.toggleProject("api")
            again.composer.setDraft("Round shipping per order")
            _ = await again.create(prompt: "Round shipping per order", attachments: [])
            let second = try #require(again.confirming)
            await second.check()
            #expect(second.states["web"] == .taken(suggestion: name + "-2") && second.states["api"] == .taken(suggestion: name + "-2"), "\(second.states)")
            #expect(second.buttonCount == 0 && !second.canStart)
            // A name of your own joins them.
            second.field = "round-shipping-own"
            await second.check()
            #expect(second.buttonCount == 2 && second.name == "round-shipping-own", "\(second.states) \(second.name)")
        }
    }
}
