import AppKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// sulky's agent tools in the app: a pull request an agent proposes waits
/// in the inbox and above the composer until you open or decline it, and
/// the approval tester takes a stop and tool rules – against a throwaway
/// daemon with the fake agent and the fake GitHub.
@Suite(.serialized)
struct R7ProposalTests {
    /// A workspace whose agent committed a change and proposed a pull
    /// request through sulky's tools; returns the proposal's entry.
    @MainActor
    static func propose(_ d: DaemonFixture, _ api: SulkyClient, _ model: AppModel, name: String, title: String, extra: String = "") async throws -> InboxEntry {
        let ref = "web/\(name)"
        try await startSession(api, workspace: ref, prompt: "hello")
        try await waitUntil("\(ref) waits") { model.row(ref)?.session?.lastSummary.contains("echo: hello") == true }
        let path = try #require(R4cDiffTests.repoPath(model, ref, "web"))
        try d.write("\(name).txt", "agent\n", in: path)
        try await say(api, model, ref, #"MCPCALL:sulky.commit {"message":"agent change"}"#, want: "committed")
        try await say(api, model, ref, #"MCPCALL:sulky.pull_request {"title":"\#(title)"\#(extra)}"#, want: "Proposed")
        try await waitUntil("the proposal in the inbox") { model.proposal(for: ref) != nil }
        return try #require(model.proposal(for: ref))
    }

    @MainActor
    static func say(_ api: SulkyClient, _ model: AppModel, _ ref: String, _ text: String, want: String) async throws {
        _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: ref, text: text))
        try await waitUntil("\(ref): \(want)", timeout: 20) {
            let s = model.row(ref)?.session
            return s?.state == SessionState.awaitingInput && s?.lastSummary.contains(want) == true
        }
    }

    /// The proposal is a review row that does not count as needing you;
    /// selecting it does not drop it (acknowledging would decline it);
    /// Open opens the pull request with the agent's title, body and draft
    /// flag and the row leaves.
    @Test func proposalOpens() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        try await withApp(o) { d, model, api in
            let p = try await Self.propose(d, api, model, name: "p", title: "agent pr", extra: #","body":"why it changed","draft":true"#)
            #expect(p.isProposal && !p.needsYou && InboxKind.of(p) == .review)
            #expect(p.review?.body == "why it changed" && p.review?.draft == true)
            let ask = Ask.of(p)
            #expect(ask.detail.plain == "draft: agent pr", "\(ask.detail.plain)")
            #expect(!model.needsYou.contains { $0.id == p.id })
            #expect(model.snoozeChoices(p).contains { $0.kind == .hour })

            model.open(p)
            #expect(model.keptRef == nil, "opening a proposal must not acknowledge (decline) it")
            await model.refreshInbox()
            #expect(model.proposal(for: "web/p") != nil)

            let opened = await model.openProposal(p)
            #expect(opened)
            #expect(model.result?.ok == true && model.result?.text.hasPrefix("pushed web, opened PR #1") == true, "\(String(describing: model.result))")
            let pulls = try await d.fakeGH!.pulls("web")
            #expect(pulls.count == 1 && pulls.first?["title"] as? String == "agent pr" && pulls.first?["body"] as? String == "why it changed"
                && pulls.first?["draft"] as? Bool == true, "\(pulls)")
            try await waitUntil("the proposal leaves") { model.proposal(for: "web/p") == nil }
        }
    }

    /// One request per workspace: while the forge holds the open, the
    /// model says so (the result line, the buttons' state), a second open
    /// and a decline send nothing, and the answer leaves one pull request.
    @Test func proposalOpensOnce() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        try await withApp(o) { d, model, api in
            let p = try await Self.propose(d, api, model, name: "o", title: "once")
            #expect(model.proposalActions(for: "web/o") == ProposalActions.state(opening: false, online: true))
            try await d.fakeGH!.setDelay(ms: 2000)

            let first = Task { @MainActor in await model.openProposal(p) }
            try await waitUntil("web/o is opening") { model.isOpeningPR("web/o") }
            #expect(model.result?.busy == true && model.result?.text == "opening the pull request in \(model.title(of: "web/o"))…", "\(String(describing: model.result))")
            #expect(model.proposalActions(for: "web/o") == ProposalActions.state(opening: true, online: true))

            let clock = ContinuousClock()
            var second = true
            var declined = true
            let took = await clock.measure {
                second = await model.openProposal(p)
                declined = await model.declineProposal(p)
            }
            #expect(!second && !declined)
            #expect(took < .seconds(1), "a refused open answers at once, took \(took)")
            #expect(model.isOpeningPR("web/o") && model.proposal(for: "web/o") != nil)

            #expect(await first.value)
            #expect(!model.isOpeningPR("web/o"))
            #expect(model.result?.ok == true && model.result?.busy != true && model.result?.text.hasPrefix("pushed web, opened PR #1") == true, "\(String(describing: model.result))")
            #expect(try await d.fakeGH!.pulls("web").count == 1)
            try await waitUntil("the proposal leaves") { model.proposal(for: "web/o") == nil }
        }
    }

    /// A failed open: the red reason stays in the result line, the proposal
    /// stays, nothing is left in flight and the buttons come back.
    @Test func proposalOpenFailureBringsTheButtonsBack() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        o.forgeToken = false
        try await withApp(o) { d, model, api in
            let p = try await Self.propose(d, api, model, name: "f", title: "no token")
            let opened = await model.openProposal(p)
            #expect(!opened)
            #expect(model.result?.ok == false && model.result?.busy != true, "\(String(describing: model.result))")
            #expect(!model.isOpeningPR("web/f"))
            #expect(model.proposalActions(for: "web/f") == ProposalActions.state(opening: false, online: true))
            #expect(model.proposal(for: "web/f") != nil)
            #expect(try await d.fakeGH!.pulls("web").isEmpty)
        }
    }

    /// Origin refuses the push because someone else pushed the branch: the
    /// result line only says that it happened, the card's reason and
    /// Send to Agent come from the stored failure, Send to Agent queues the
    /// prompt (pull, propose again) to the agent and is gone afterwards,
    /// and the agent proposing again clears it. Nothing is forced.
    @Test func proposalPushRejectedSendsBack() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        try await withApp(o) { d, model, api in
            let ref = "web/s"
            let p = try await Self.propose(d, api, model, name: "s", title: "rejected")
            let repo = try #require(model.row(ref)?.workspace.repos.first)
            let bare = d.home + "/origin/web.git"
            let other = d.home + "/other"
            // origin holds main and someone else's commit on the branch.
            try await d.git(repo.path, "push", "-q", "origin", "main")
            try await d.git(d.home, "clone", "-q", bare, other)
            try await d.git(other, "checkout", "-q", "-b", repo.branch, "origin/main")
            try d.write("theirs.txt", "theirs\n", in: other)
            try await d.commit(in: other, "theirs")
            try await d.git(other, "push", "-q", "origin", repo.branch)
            let theirs = try await d.git(other, "rev-parse", "HEAD").trimmingCharacters(in: .whitespacesAndNewlines)

            #expect(model.proposalActions(for: ref) == ProposalActions.state(opening: false, online: true))
            #expect(await !model.openProposal(p))
            #expect(model.result?.ok == false && model.result?.text == "push rejected in web", "\(String(describing: model.result))")
            let e = try #require(model.proposal(for: ref))
            #expect(e.proposalPhase == .rejected)
            // The fixture's origin is a gh.test URL with a local push URL, so
            // sulky cannot fetch to count: the words without count and cause
            // (MessageTests covers the others).
            #expect(e.rejectionReason == "push rejected in web: origin/\(repo.branch) has commits that are not here", "\(e.rejectionReason)")
            let buttons = model.proposalActions(for: ref)
            #expect(buttons.offersSendBack && buttons.canSendBack && buttons.primary == .sendBack && buttons.canOpen && buttons.canDecline)
            #expect(Ask.of(e).label.map { String(localized: $0) } == "Push rejected")
            #expect(!e.needsYou)
            // b on the selected row.
            model.open(e, acknowledgeReview: false)
            model.view = .inbox
            #expect(AppCommand.command(.sendToAgent).isEnabled(model))
            #expect(try await d.git(bare, "rev-parse", repo.branch).trimmingCharacters(in: .whitespacesAndNewlines) == theirs, "the push was forced")

            #expect(await model.sendBackProposal(e))
            #expect(model.result?.ok == true && model.result?.text == "sent to the agent in \(model.title(of: ref))", "\(String(describing: model.result))")
            let sent = try #require(model.proposal(for: ref))
            #expect(sent.proposalPhase == .sentBack && (sent.review?.sentBackAt ?? 0) > 0)
            #expect(sent.rejectionReason == e.rejectionReason)
            let after = model.proposalActions(for: ref)
            #expect(!after.offersSendBack && !after.canSendBack && after.primary == .open)
            #expect(!AppCommand.command(.sendToAgent).isEnabled(model))
            #expect(Ask.of(sent).label.map { String(localized: $0) } == "Sent to the agent")
            #expect(await !model.sendBackProposal(sent), "a second send says the same words twice")
            try await waitUntil("the agent hears why", timeout: 20) {
                model.row(ref)?.session?.lastSummary.contains("the push of \(repo.branch) to origin was rejected") == true
            }
            #expect(try await d.fakeGH!.pulls("web").isEmpty)

            // The agent proposes again: a plain proposal.
            try await Self.say(api, model, ref, #"MCPCALL:sulky.pull_request {"title":"rebased"}"#, want: "Proposed")
            try await waitUntil("a plain proposal again") { model.proposal(for: ref)?.proposalPhase == .proposed }
        }
    }

    /// Decline with a reason: the proposal leaves, no pull request opens,
    /// and the agent hears why once its turn ended. Without a reason it
    /// just leaves.
    @Test func proposalDeclinesWithReason() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        try await withApp(o) { d, model, api in
            let p = try await Self.propose(d, api, model, name: "q", title: "not wanted")
            try await retitle(api, model, "web/q", "Unwanted change")
            let declined = await model.declineProposal(p, reason: "  one change per pull request ")
            #expect(declined)
            #expect(model.result?.text == "declined the pull request proposed in Unwanted change, the agent hears why", "\(String(describing: model.result))")
            try await waitUntil("the proposal leaves") { model.proposal(for: "web/q") == nil }
            try await waitUntil("the agent hears why", timeout: 20) {
                model.row("web/q")?.session?.lastSummary.contains(#"I declined your pull request proposal "not wanted". Reason: one change per pull request"#) == true
            }
            #expect(try await d.fakeGH!.pulls("web").isEmpty)

            let r = try await Self.propose(d, api, model, name: "r", title: "also not")
            try await retitle(api, model, "web/r", "Also unwanted")
            #expect(await model.declineProposal(r))
            #expect(model.result?.text == "declined the pull request proposed in Also unwanted")
            try await waitUntil("the second proposal leaves") { model.proposal(for: "web/r") == nil }
        }
    }

    /// Settings › Approvals: the tester's stop after the rules, and a rule
    /// that names one of sulky's tools.
    @Test func testerStopsAndToolRules() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.policies = ["kind = \"execute\"\ncommand = \"^ls\"\naction = \"allow\""]
        o.projects = [web]
        try await withApp(o) { d, model, api in
            @MainActor func verdict(_ command: String, stop: String, kind: String = "execute", tool: String = "") async throws -> String {
                let r = try await api.call(SulkyMethods.policyTest, PolicyTestParams(project: "web", kind: kind, command: command, tool: tool, stop: stop))
                let rules = try await api.call(SulkyMethods.policyList, ProjectRef(project: "web")).rules
                return PolicySettings.verdict(r, rules: rules)
            }
            #expect(try await verdict("ls -la", stop: StopID.auto) == "rule 1 allows")
            #expect(try await verdict("make", stop: StopID.ask) == "no rule matches – sulky asks")
            #expect(try await verdict("make", stop: StopID.plan) == "no rule matches – sulky asks")
            #expect(try await verdict("make", stop: StopID.auto) == "no rule matches · mode Auto allows it once")
            #expect(try await verdict("make", stop: StopID.edits) == "no rule matches · mode Edits answers only edits – sulky asks")
            #expect(try await verdict("ls; rm x", stop: StopID.auto) == "rule 1 does not match (chained) · mode Auto allows it once")
            #expect(try await verdict("ls; rm x", stop: StopID.ask) == "rule 1 does not match (chained) · sulky asks")

            // A tool rule: listed with its tool, decides only for that tool.
            _ = try await api.call(SulkyMethods.policyAdd, PolicyAddParams(project: "web", rule: Policy(tool: "sulky.commit", action: PolicyAction.allow)))
            let rules = try await api.call(SulkyMethods.policyList, ProjectRef(project: "web")).rules
            #expect(rules.last?.tool == "sulky.commit" && rules.last?.kind == "", "\(rules)")
            #expect(try await verdict("", stop: StopID.ask, kind: "other", tool: "sulky.commit") == "rule 2 allows")
            #expect(try await verdict("", stop: StopID.ask, kind: "other", tool: "sulky.pull_request") == "no rule matches – sulky asks")
            let text = try String(contentsOfFile: d.home + "/config.toml", encoding: .utf8)
            #expect(text.contains("tool = 'sulky.commit'") || text.contains("tool = \"sulky.commit\""), "\(text)")
        }
    }
}
