import AppKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Agent workspaces in the app: a workspace an agent
/// proposes through sulky's `start_workspace` waits under Review and above
/// the composer of the workspace that proposed it until you start it (with
/// the proposed agent or another) or decline it; what started nests under
/// it in the tree, its chips say Started and Started by, and its first
/// prompt is the agent's, not yours – against a throwaway daemon with the
/// fake agent as two harnesses (`fake`, `fake2`).
@Suite(.serialized)
struct R8WorkspaceProposalTests {
    static let planner = "web/plan"

    static func options() -> DaemonFixture.Options {
        var o = DaemonFixture.Options()
        o.extraHarnesses = ["fake2": [:]]
        // Branches arrive with the daemon's git check.
        o.daemon["conflict_check"] = "200ms"
        return o
    }

    /// The planner's agent proposes a workspace; returns its entry.
    @MainActor
    static func propose(_ api: SulkyClient, _ model: AppModel, name: String, harness: String = "fake2", prompt: String, stop: String = "") async throws -> InboxEntry {
        let before = model.workspaceProposals(for: planner).count
        let stopKey = stop.isEmpty ? "" : #","stop":"\#(stop)""#
        try await R7ProposalTests.say(api, model, planner,
                                      #"MCPCALL:sulky.start_workspace {"name":"\#(name)","harness":"\#(harness)","prompt":"\#(prompt)"\#(stopKey)}"#, want: "Proposed")
        try await waitUntil("the proposal of \(name) in the inbox") { model.workspaceProposals(for: planner).count == before + 1 }
        return try #require(model.workspaceProposals(for: planner).first { $0.review?.title == name })
    }

    @MainActor
    static func startPlanner(_ api: SulkyClient, _ model: AppModel) async throws {
        try await startSession(api, workspace: planner, prompt: "hello")
        try await waitUntil("\(planner) waits") { model.row(planner)?.session?.lastSummary.contains("echo: hello") == true }
        try await retitle(api, model, planner, "Plan the work")
    }

    /// A proposal is a review row that does not need you, whose row says
    /// what would start; opening it does not decline it. Started with
    /// another agent, the workspace runs that agent, is listed under the
    /// planner and nests under it in the tree; its first prompt is the
    /// agent's, and the planner hears it.
    @Test func proposalStartsWithAnotherAgent() async throws {
        try await withApp(Self.options()) { _, model, api in
            try await Self.startPlanner(api, model)
            let p = try await Self.propose(api, model, name: "tax-tests", prompt: "hello child")
            #expect(p.isWorkspaceProposal && p.isAgentProposal && !p.needsYou && InboxKind.of(p) == .review)
            #expect(p.review?.harness == "fake2" && p.review?.body == "hello child")
            #expect(!model.needsYou.contains { $0.id == p.id })
            let ask = Ask.of(p, agent: { model.proposedAgent($0) })
            #expect(ask.detail.plain == "tax-tests · fake2", "\(ask.detail.plain)")
            #expect(model.startedSummary(Self.planner) == "none yet · 1 proposed", "\(String(describing: model.startedSummary(Self.planner)))")
            #expect(model.shownWorkspaceProposal(for: Self.planner)?.id == p.id)

            model.open(p)
            #expect(model.keptRef == nil, "opening a proposal must not acknowledge (decline) it")
            await model.refreshInbox()
            #expect(model.workspaceProposals(for: Self.planner).count == 1)

            // Start With Another Agent…: the card's harness pop-up, here the call it makes.
            model.startWithAnotherAgent(p)
            #expect(model.proposalFocus == p.id)
            let started = await model.startProposal(p, harness: "fake", model: "", effort: "")
            #expect(started)
            #expect(model.result?.ok == true && model.result?.text == "started tax-tests with fake, the agent hears it after its turn", "\(String(describing: model.result))")
            try await waitUntil("the proposal leaves") { model.workspaceProposals(for: Self.planner).isEmpty }
            #expect(model.selection == .entry(Self.planner), "the selection stays on the workspace that proposed it")

            let child = "web/tax-tests"
            try await waitUntil("\(child) runs the other agent", timeout: 20) {
                let r = model.row(child)
                return r?.workspace.startedBy == Self.planner && r?.session?.harness == "fake"
                    && r?.session?.lastSummary.contains("echo: hello child") == true
            }
            #expect(model.startedWorkspaces(by: Self.planner).map(\.ref) == [child])
            // A finished turn of the started workspace counts as waiting for you.
            let summary = model.startedSummary(Self.planner) ?? ""
            #expect(summary == "1" || summary == "1 · 1 waits for you", "\(summary)")
            let tree = model.treeRows(of: "web")
            let i = try #require(tree.firstIndex { $0.row.ref == Self.planner })
            #expect(tree.indices.contains(i + 1) && tree[i + 1].row.ref == child && tree[i + 1].nested, "\(tree.map { ($0.row.ref, $0.nested) })")
            #expect(!tree[i].nested)

            // The child's first prompt came from the planner's agent.
            let t = try await api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(workspace: child))
            let prompt = try #require(t.entries.first { $0.kind == "prompt" })
            #expect(prompt.from?.workspace == Self.planner, "\(String(describing: prompt.from))")
            let blocks = TranscriptBlock.blocks(t.entries)
            #expect(blocks.contains { if case .prompt(let e) = $0 { e.from != nil } else { false } })

            try await waitUntil("the planner hears it", timeout: 20) {
                model.row(Self.planner)?.session?.lastSummary.contains("The person started the workspace web/tax-tests you proposed") == true
            }
        }
    }

    /// The stop an agent chose (`start_workspace` `stop`) is on the review,
    /// in the row's words, and kept when the person starts it as it is; a
    /// stop picked on the card replaces it and a harness change keeps it.
    /// Then the project begins to ask first: the daemon refuses Auto, the
    /// result line says so and the proposal stays.
    @Test func proposalStartsWithItsStop() async throws {
        var o = Self.options()
        o.harnessExtra = R2SessionTests.stopsHarness
        o.extraHarnessLines["fake2"] = R2SessionTests.stopsHarness
        try await withApp(o) { _, model, api in
            try await Self.startPlanner(api, model)
            let plan = try await Self.propose(api, model, name: "plan-first", prompt: "plan it", stop: "plan")
            #expect(plan.review?.stop == "plan")
            #expect(Ask.of(plan, agent: { model.proposedAgent($0) }).detail.plain == "plan-first · fake2 · Plan")
            #expect(model.proposedAgent(plan) == "fake2 · Plan")
            let picked = try await Self.propose(api, model, name: "picked", prompt: "other stop", stop: "plan")
            let auto = try await Self.propose(api, model, name: "auto-one", prompt: "no guard yet", stop: "auto")
            let plain = try await Self.propose(api, model, name: "plain", prompt: "no stop")
            #expect(plain.review?.stop == "" && model.proposedAgent(plain) == "fake2")

            // As proposed: the stop is not sent, the child starts in it.
            #expect(await model.startProposal(plan))
            #expect(model.result?.text == "started plan-first with fake2 · Plan, the agent hears it after its turn", "\(String(describing: model.result))")
            try await waitUntil("web/plan-first starts in Plan", timeout: 20) { model.row("web/plan-first")?.session?.stop == "plan" }

            // Another stop on the card replaces it; Ask is not named.
            #expect(await model.startProposal(picked, stop: "ask"))
            #expect(model.result?.text == "started picked with fake2, the agent hears it after its turn", "\(String(describing: model.result))")
            try await waitUntil("web/picked starts in Ask", timeout: 20) { model.row("web/picked")?.session?.stop == "ask" }

            // Another harness keeps the stop; the proposal had none, the card chose Edits.
            #expect(await model.startProposal(plain, harness: "fake", model: "", effort: "", stop: "edits"))
            #expect(model.result?.text == "started plain with fake · Edits, the agent hears it after its turn", "\(String(describing: model.result))")
            try await waitUntil("web/plain starts in Edits", timeout: 20) { model.row("web/plain")?.session?.stop == "edits" }

            // The project began to ask after the agent proposed: refused, the proposal stays.
            _ = try await api.call(SulkyMethods.projectUpdate, ProjectUpdateParams(project: "web", approvals: "ask"))
            #expect(await model.startProposal(auto) == false)
            let refusal = try #require(model.result)
            #expect(!refusal.ok && refusal.text.contains("asks before edits and commands"), "\(refusal.text)")
            #expect(model.workspaceProposals(for: Self.planner).map(\.id) == [auto.id])
            // …and another stop on the card starts it.
            #expect(await model.startProposal(auto, stop: "plan"))
            try await waitUntil("web/auto-one starts in Plan", timeout: 20) { model.row("web/auto-one")?.session?.stop == "plan" }
        }
    }

    /// Several proposals: the card shows one at a time, oldest first.
    /// Decline with a reason tells the agent, without one it just leaves;
    /// e on the row asks for the reason instead of acknowledging it.
    @Test func proposalsDecline() async throws {
        try await withApp(Self.options()) { _, model, api in
            try await Self.startPlanner(api, model)
            let a = try await Self.propose(api, model, name: "first-one", prompt: "one")
            let b = try await Self.propose(api, model, name: "second-one", harness: "fake", prompt: "two")
            #expect(model.workspaceProposals(for: Self.planner).map(\.id) == [a.id, b.id])
            #expect(model.shownWorkspaceProposal(for: Self.planner)?.id == a.id)
            #expect(model.startedSummary(Self.planner) == "none yet · 2 proposed")

            // e (Acknowledge) on a proposal opens the Decline… alert.
            model.open(b, acknowledgeReview: false)
            #expect(model.shownWorkspaceProposal(for: Self.planner)?.id == b.id, "the row you chose is the card shown")
            AppCommand.command(.acknowledge).run(model)
            #expect(model.decliningProposal == b.id)
            model.decliningProposal = nil
            await model.refreshInbox()
            #expect(model.workspaceProposals(for: Self.planner).count == 2, "e must not drop the proposal without the alert")

            #expect(await model.declineWorkspaceProposal(a, reason: "  one at a time "))
            #expect(model.result?.text == "declined the workspace proposed in Plan the work, the agent hears why", "\(String(describing: model.result))")
            try await waitUntil("the agent hears why", timeout: 20) {
                model.row(Self.planner)?.session?.lastSummary.contains(#"I declined your proposal to start the workspace "first-one". Reason: one at a time"#) == true
            }
            #expect(model.workspaceProposals(for: Self.planner).map(\.id) == [b.id])

            #expect(await model.declineWorkspaceProposal(b))
            #expect(model.result?.text == "declined the workspace proposed in Plan the work")
            try await waitUntil("the second proposal leaves") { model.workspaceProposals(for: Self.planner).isEmpty }
            #expect(model.startedSummary(Self.planner) == nil)
            #expect(model.row("web/first-one") == nil && model.row("web/second-one") == nil)
        }
    }

    /// Settings › Projects: Agent workspaces writes `agent_workspaces`;
    /// with Start the agent's workspace starts at once, with the Started
    /// by chip's facts in place.
    @Test func settingStartsAtOnce() async throws {
        try await withApp(Self.options()) { d, model, api in
            let editor = model.projectEditor
            editor.selected = "web"
            await editor.load(projects: model.projects)
            #expect(editor.config?.agentWorkspaces == AgentWorkspaces.propose)
            editor.setAgentWorkspaces(AgentWorkspaces.start, "web")
            await editor.settle()
            #expect(editor.config?.agentWorkspaces == AgentWorkspaces.start && editor.refusals.isEmpty, "\(editor.refusals)")
            let text = try String(contentsOfFile: d.home + "/config.toml", encoding: .utf8)
            #expect(text.contains("agent_workspaces = 'start'") || text.contains("agent_workspaces = \"start\""), "\(text)")
            #expect(editor.startProposes(try #require(editor.config), harnesses: model.harnesses) == nil)

            try await Self.startPlanner(api, model)
            try await R7ProposalTests.say(api, model, Self.planner,
                                          #"MCPCALL:sulky.start_workspace {"name":"at-once","harness":"fake2","prompt":"go now"}"#, want: "mcp ok")
            try await waitUntil("web/at-once runs", timeout: 20) {
                model.row("web/at-once")?.session?.lastSummary.contains("echo: go now") == true
            }
            #expect(model.workspaceProposals(for: Self.planner).isEmpty)
            #expect(model.row("web/at-once")?.workspace.startedBy == Self.planner)
            // A finished turn of the started workspace counts as waiting for you.
            let summary = model.startedSummary(Self.planner) ?? ""
            #expect(summary == "1" || summary == "1 · 1 waits for you", "\(summary)")
            #expect(model.startedSummary("web/at-once") == nil)
        }
    }
}
