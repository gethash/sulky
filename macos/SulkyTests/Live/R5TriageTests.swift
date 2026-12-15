import AppKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Approvals, the inbox's splits, snooze and
/// acknowledge, the triage flow, the peek, the palette and the suggested
/// rule – against a throwaway daemon with the fake agent.
@Suite(.serialized)
struct R5TriageTests {
    /// An approval reaches the shown session, its card leaves once it is
    /// answered, and a session started elsewhere shows up without a reload.
    @Test func approvalCardLeaves() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            try await waitUntil("web/a in the inbox") { model.entry("web/a") != nil }
            model.select(ref: "web/a")
            try await waitUntil("the approval in the session") { !model.session.openApprovals.isEmpty }
            let approval = try #require(model.session.openApprovals.first)
            await model.decide(approval, decision: Decision.allowOnce)
            try await waitUntil("the approval card leaves") { model.session.openApprovals.isEmpty }
            try await waitUntil("web/a out of the inbox's approvals") {
                model.entry("web/a")?.approvals.contains(where: \.isOpen) != true
            }

            try await startSession(api, workspace: "web/b", prompt: "hello")
            try await waitUntil("web/b in the inbox") { model.entry("web/b") != nil }
        }
    }

    /// The splits appear when finished work waits beside what blocks; the
    /// counts and the Dock badge follow, a snooze lowers the badge.
    @Test func splitsCountsAndBadge() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/p", prompt: "PERMIT")
            try await startSession(api, workspace: "web/q", prompt: "which one?")
            try await startSession(api, workspace: "web/r", prompt: "do it")
            try await startSession(api, workspace: "web/s", prompt: "RATELIMIT:600")
            try await waitUntil("four entries") { model.inbox.count == 4 && model.entry("web/r")?.review != nil }
            #expect(model.showsSplits)
            #expect(model.count(.all) == 4 && model.count(.approve) == 1 && model.count(.ask) == 2 && model.count(.review) == 1)
            #expect(model.listed.map(\.workspace) == ["web/p", "web/q", "web/s", "web/r"] || model.listed.map(\.workspace) == ["web/p", "web/s", "web/q", "web/r"], "grouped by kind: \(model.listed.map(\.workspace))")
            #expect(NSApp.dockTile.badgeLabel == "4")
            model.show(split: .ask)
            #expect(model.listed.map(\.workspace).sorted() == ["web/q", "web/s"] && model.view == .inbox)
            model.show(split: .all)

            try await retitle(api, model, "web/s", "Slow limit")
            let s = try #require(model.entry("web/s"))
            let hour = try #require(model.snoozeChoices(s).first { $0.kind == .hour })
            await model.snooze(s, hour)
            try await waitUntil("snoozed") { model.entry("web/s")?.isSnoozed == true }
            #expect(NSApp.dockTile.badgeLabel == "3" && model.listedSnoozed.map(\.workspace) == ["web/s"] && model.count(.all) == 3)
            #expect(model.result?.text.hasPrefix("snoozed Slow limit until ") == true, "\(String(describing: model.result))")
        }
        // Only approvals and questions: no splits.
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/p", prompt: "PERMIT")
            try await startSession(api, workspace: "web/q", prompt: "which one?")
            try await waitUntil("both") { model.inbox.count == 2 }
            #expect(!model.showsSplits && model.effectiveSplit == .all)
        }
    }

    /// z: only the choices that apply – the reset time for a limit, another
    /// session of the project when one is busy, an hour always; a snoozed
    /// row returns at the reset, when that session is done, and on new
    /// activity after e.
    @Test func snoozeChoicesPerEntryAndReturn() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/q", prompt: "which one?")
            let hang = try await startSession(api, workspace: "web/h", prompt: "HANG")
            try await waitUntil("the entries") { model.entry("web/q") != nil && model.row("web/h")?.session?.state == SessionState.running }
            try await retitle(api, model, "web/q", "Which one")
            try await retitle(api, model, "web/h", "Hanging turn")
            // The limit last, so its reset is near: the snooze returns then.
            try await startSession(api, workspace: "web/s", prompt: "RATELIMIT:3")
            // The board too: it is fetched before the inbox, so its row can
            // still show web/s starting (busy, a choice of its own) while
            // the entry is limited already.
            try await waitUntil("limited") {
                model.entry("web/s")?.state == SessionState.rateLimited && model.row("web/s")?.session?.state == SessionState.rateLimited
            }

            let s = try #require(model.entry("web/s"))
            let sChoices = model.snoozeChoices(s)
            #expect(sChoices.map(\.kind) == [.reset, .session, .hour], "\(sChoices.map(\.kind))")
            #expect(sChoices.first?.accessory.contains(":") == true, "the reset time")
            let q = try #require(model.entry("web/q"))
            let qChoices = model.snoozeChoices(q)
            #expect(qChoices.map(\.kind) == [.session, .hour] && qChoices.first?.sessions.map(\.ref) == ["web/h"],
                    "\(qChoices.map(\.kind)), sessions \(qChoices.first?.sessions.map { "\($0.ref) \($0.session?.state ?? "-")" } ?? [])")

            await model.snooze(s, sChoices[0])
            #expect(model.entry("web/s")?.isSnoozed == true && model.entry("web/s")?.snoozed?.untilKind == SnoozeUntil.reset)
            try await waitUntil("back after the reset") { model.entry("web/s")?.isSnoozed == false }
            #expect(Date().timeIntervalSince1970 >= Double(s.rateLimitResetsAt), "back before the reset (\(s.rateLimitResetsAt))")

            await model.snooze(q, qChoices[0], session: hang)
            #expect(model.entry("web/q")?.snoozed?.untilKind == SnoozeUntil.session)
            #expect(model.result?.text == "snoozed Which one until Hanging turn is done", "both by their titles: \(String(describing: model.result))")
            _ = try await api.call(SulkyMethods.sessionCancel, Target(session: hang))
            try await waitUntil("back when the other session is done") { model.entry("web/q")?.isSnoozed == false }

            await model.acknowledge(q)
            #expect(model.acknowledgedNote?.hasPrefix("Which one acknowledged") == true)
            try await waitUntil("out of the inbox") { model.entry("web/q") == nil }
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(session: q.sessionId, text: "and now?"))
            try await waitUntil("back on new activity") { model.entry("web/q") != nil }

            // A review item opened counts as looked at; one highlighted does not.
            try await startSession(api, workspace: "web/r", prompt: "do it")
            try await waitUntil("the finished turn") { model.entry("web/r")?.review != nil }
            model.highlight(try #require(model.entry("web/r")))
            #expect(model.selection == .entry("web/r") && model.entry("web/r") != nil)
            model.open(try #require(model.entry("web/r")))
            try await waitUntil("acknowledged by opening") { model.entry("web/r") == nil }
            #expect(model.selection == .entry("web/r"), "the work stays on screen")
        }
    }

    /// After answering the selected row, the next one below is selected
    /// (never the top); with a second approval open the selection stays;
    /// a state change elsewhere moves nothing.
    @Test func answeringAdvancesToTheNextNotTheTop() async throws {
        try await withApp { d, model, api in
            for name in ["a", "b", "c"] { try await startSession(api, workspace: "web/\(name)", prompt: "PERMIT") }
            try await waitUntil("three") { model.inbox.count == 3 }
            model.open(try #require(model.entry("web/b")))
            #expect(model.selection == .entry("web/b"))
            // Put aside: the row leaves the list, the one below takes its place.
            let b = try #require(model.entry("web/b"))
            await model.snooze(b, try #require(model.snoozeChoices(b).first { $0.kind == .hour }))
            try await waitUntil("the next below") { model.selection == .entry("web/c") }

            // The last row: the one above.
            let c = try #require(model.entry("web/c"))
            await model.acknowledge(c)
            try await waitUntil("the one above") { model.selection == .entry("web/a") }
            #expect(model.result?.ref == "" || model.result?.text.contains("c") == true)

            // Two approvals in one session: answering one keeps the selection.
            try await startSession(api, workspace: "web/d", prompt: "PERMIT:2")
            try await waitUntil("web/d") { model.entry("web/d")?.approvals.contains(where: \.isOpen) == true }
            model.open(try #require(model.entry("web/d")))
            try await waitUntil("shown") { !model.session.openApprovals.isEmpty }
            await model.decide(try #require(model.session.openApprovals.first), decision: Decision.allowOnce)
            #expect(model.result?.ref == "web/d")
            try await waitUntil("the second approval") { model.entry("web/d")?.approvals.filter(\.isOpen).count == 1 && model.session.openApprovals.first?.id != nil }
            #expect(model.selection == .entry("web/d"))

            // Something changes state by itself: the selection stays.
            try await startSession(api, workspace: "web/e", prompt: "SLOW")
            try await waitUntil("web/e done") { model.row("web/e")?.session?.state == SessionState.awaitingInput }
            #expect(model.selection == .entry("web/d"))
        }
    }

    /// The peek: the agent's offered replies as suggestions (1–3, ⇥), ↩
    /// sends and moves on, ⌘↩ sends and opens; a, x on an approval; the
    /// one remedy of a failed setup and a stalled turn; a limit's reply
    /// waits for the reset; an empty field answers nothing.
    @Test func peekSuggestionsSendDecideRemedy() async throws {
        var o = DaemonFixture.Options()
        o.daemon["stalled_after"] = "1s"
        var web = DaemonFixture.Project.web
        var bad = DaemonFixture.Project.web
        bad.id = "bad"
        bad.repos = ["bad"]
        bad.setup = "exit 7"
        web.name = "Web"
        o.projects = [web, bad]
        try await withApp(o) { d, model, api in
            let question = "Pick one:\n1. red\n2. blue\n3. green\nWhich?"
            #expect(PeekModel.suggestions(in: question) == ["red", "blue", "green"])
            #expect(PeekModel.suggestions(in: "1. red\n2. blue").isEmpty, "no question, no suggestions")
            #expect(PeekModel.suggestions(in: "Which?\n1. a\n2. b\n3. c\n4. d").isEmpty, "four is no choice")

            try await startSession(api, workspace: "web/q", prompt: question)
            try await startSession(api, workspace: "web/p", prompt: "PERMIT")
            try await waitUntil("both") { model.entry("web/q")?.state == SessionState.awaitingInput && model.entry("web/p") != nil }
            model.open(try #require(model.entry("web/q")))
            model.peek.open(model)
            #expect(model.peek.isOpen)
            try await waitUntil("the last turn loaded") { !model.peek.entries.isEmpty && !model.peek.loading }
            #expect(model.peek.lastPrompt == question && model.peek.lastMessage == "echo: " + question)
            #expect(model.peekSuggestions == ["red", "blue", "green"])
            model.peek.pick(0, model.peekSuggestions)
            #expect(model.peek.draft == "red" && model.peek.suggestion == 0)
            model.peek.cycleSuggestion(model.peekSuggestions)
            #expect(model.peek.draft == "blue")
            let qSession = try #require(model.entry("web/q")?.sessionId)
            await model.peek.send(model)
            #expect(model.result?.text == "sent to web/q")
            try await waitUntil("the reply went out") { model.row("web/q")?.session?.lastSummary == "echo: blue" }
            let next = try #require(model.entry("web/p"))
            #expect(model.peek.isOpen && model.peek.current == PeekModel.key(next), "moved on to the next ask")
            #expect(model.selection == .entry("web/q"), "the selection did not change")

            // a in the peek answers the approval and moves on.
            await model.peek.decide(Decision.allowOnce, model)
            try await waitUntil("answered") { model.entry("web/p")?.approvals.contains(where: \.isOpen) != true }
            #expect(model.result?.text.hasPrefix("allowed once") == true)

            // The remedies: Rerun Setup, cancel a stalled turn.
            #expect(await model.createWorkspace(project: "bad", name: "f", start: nil))
            try await waitUntil("setup failed") { model.entry("bad/f")?.state == SessionState.setupFailed }
            model.peek.close()
            model.open(try #require(model.entry("bad/f")))
            model.peek.open(model)
            await model.peek.remedy(model)
            #expect(model.result?.text == "setup started")
            try await startSession(api, workspace: "web/h", prompt: "HANG")
            try await waitUntil("stalled") { model.entry("web/h")?.state == SessionState.stalled }
            model.peek.close()
            model.open(try #require(model.entry("web/h")))
            model.peek.open(model)
            await model.peek.remedy(model)
            #expect(model.result?.text == "turn cancelled")
            try await waitUntil("cancelled") { model.row("web/h")?.session?.state == SessionState.awaitingInput }

            // A limit's reply waits for the reset; an empty draft sends nothing.
            try await startSession(api, workspace: "web/l", prompt: "RATELIMIT:600")
            try await waitUntil("limited") { model.entry("web/l")?.state == SessionState.rateLimited }
            model.peek.close()
            model.open(try #require(model.entry("web/l")))
            model.peek.open(model)
            #expect(model.peek.canReply(try #require(model.entry("web/l"))))
            model.peek.draft = ""
            await model.peek.send(model)
            #expect(model.row("web/l")?.session?.promptQueued.isEmpty == true)
            model.peek.draft = "later"
            await model.peek.send(model, open: true)
            #expect(model.result?.text == "web/l sends it when the limit resets")
            #expect(!model.peek.isOpen && model.selection == .entry("web/l"), "⌘↩ sends and opens")
            try await waitUntil("held until the reset") { model.row("web/l")?.session?.promptQueued == "later" }
            _ = qSession
        }
    }

    /// The palette: “com” finds Commit…, a workspace's name jumps to it, a
    /// project opens its Board, “appro” opens Settings › Approvals, a
    /// transcript hit opens the place; ⌘↩ runs on the next that needs you
    /// and never answers an approval from there.
    @Test func paletteItemsAndRun() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/kiwi", prompt: "the vanilla pudding")
            try await startSession(api, workspace: "web/p", prompt: "PERMIT")
            try await waitUntil("both") { model.row("web/kiwi")?.session?.state == SessionState.awaitingInput && model.entry("web/p") != nil }
            try await retitle(api, model, "web/kiwi", "Vanilla pudding")
            model.open(try #require(model.entry("web/kiwi")))
            #expect(PaletteMatch.score("com", "Commit…") != nil && PaletteMatch.score("xq", "Commit…") == nil)

            let commit = PaletteItem.items(model, query: "com", hits: [])
            #expect(commit.first.map { String($0.title.characters) } == "Commit…" && commit.first?.group == .actions && commit.first?.command == .commit)

            let ws = PaletteItem.items(model, query: "kiwi", hits: []).filter { $0.group == .workspaces }
            #expect(ws.count == 1 && String(ws[0].title.characters).hasPrefix("Vanilla pudding"), "found by its short name, shown by its title")
            let byTitle = PaletteItem.items(model, query: "pudd", hits: []).filter { $0.group == .workspaces }
            #expect(byTitle.count == 1 && byTitle.first?.id == ws.first?.id, "found by its title too")
            model.selection = nil
            ws[0].perform(model)
            #expect(model.selection == .entry("web/kiwi"))

            let projects = PaletteItem.items(model, query: "web", hits: []).filter { $0.group == .projects }
            #expect(projects.count == 1)
            projects[0].perform(model)
            #expect(model.view == .board && model.selection == .project("web") && model.scope == "web", "a project narrows the Board")
            model.view = .inbox

            var opened = 0
            model.openSettings = { opened += 1 }
            let settings = PaletteItem.items(model, query: "appro", hits: []).filter { $0.group == .settings }
            #expect(settings.count == 1)
            settings[0].perform(model)
            #expect(model.settingsTab == .approvals && opened == 1)

            try await waitUntil("indexed") { (try? await api.call(SulkyMethods.sessionSearch, SessionSearchParams(query: "vanilla")))?.hits.count == 2 }
            let hits = try await api.call(SulkyMethods.sessionSearch, SessionSearchParams(query: "vanilla")).hits
            let transcript = PaletteItem.items(model, query: "vanilla", hits: hits).filter { $0.group == .transcripts }
            #expect(transcript.count == 2)
            transcript[0].perform(model)
            #expect(model.selection == .entry("web/kiwi") && model.session.revealSeq == hits[0].seq)

            // ⌘↩: on the next that needs you, never an approval's answer.
            model.open(try #require(model.entry("web/p")))
            try await waitUntil("the approval on screen") { model.answerableApproval != nil }
            model.palette.stage(model, query: "allow")
            let allow = try #require(PaletteItem.items(model, query: "Allow Once", hits: []).first { $0.command == .allowOnce })
            model.palette.run(allow, onNext: true)
            try await waitUntil("refused") { model.result?.text.contains("answers only the approval you see") == true }
            #expect(model.entry("web/p")?.approvals.contains(where: \.isOpen) == true)
            let snooze = try #require(PaletteItem.items(model, query: "snooze", hits: []).first { $0.command == .snooze } ?? PaletteItem.items(model, query: "sn", hits: []).first { $0.group == .actions })
            _ = snooze
        }
    }

    /// The third identical approval you allow today offers a rule with a
    /// preview; ⌘↩ writes it after the project's rules (comments stay),
    /// Not Now keeps quiet until midnight, Edit Pattern… opens Settings;
    /// a project that asks gets the exact command; an earlier ask rule
    /// means no offer.
    @Test func ruleOfferAfterThreeAllowsCreateDeclineEdit() async throws {
        try await withApp { d, model, api in
            for name in ["a", "b", "c"] {
                try await startSession(api, workspace: "web/\(name)", prompt: "PERMIT")
                try await waitUntil("web/\(name) asks") { model.entry("web/\(name)")?.approvals.contains(where: \.isOpen) == true }
                model.open(try #require(model.entry("web/\(name)")))
                try await waitUntil("shown") { model.session.openApprovals.first != nil && model.session.row?.ref == "web/\(name)" }
                await model.decide(try #require(model.session.openApprovals.first), decision: Decision.allowOnce)
                if name != "c" {
                    try? await Task.sleep(for: .milliseconds(300))
                    #expect(model.ruleOffer == nil, "no offer before the third")
                }
            }
            try await waitUntil("the offer") { model.ruleOffer != nil }
            let offer = try #require(model.ruleOffer)
            #expect(offer.project == "web" && offer.command == "echo hi" && offer.count == 3 && !offer.guarded)
            #expect(offer.rule.command == "^echo hi$" && offer.shown == "echo hi" && offer.rule.action == PolicyAction.allow)
            #expect(offer.preview?.checked == 3 && offer.preview?.same == 3 && offer.preview?.different.isEmpty == true)
            #expect(model.shownRuleOffer != nil && offer.session == model.session.session?.id)
            let decisions = try await api.call(SulkyMethods.approvalList, ApprovalListParams(all: true)).filter { $0.decidedBy == "user" }
            #expect(decisions.count == 3)

            await model.createRule()
            #expect(model.ruleOffer == nil && model.result?.text == "rule added: allow echo hi in web")
            let rules = try await api.call(SulkyMethods.policyList, ProjectRef(project: "web")).rules
            #expect(rules.map(\.command) == ["^echo hi$"])
            let toml = try String(contentsOfFile: d.home + "/config.toml", encoding: .utf8)
            #expect(toml.contains("[[project.web.policy]]") && toml.contains("# kept by config.Edit"))

            // With the rule in force the next one is answered by policy: no offer.
            try await startSession(api, workspace: "web/d", prompt: "PERMIT")
            try await waitUntil("by policy") { model.row("web/d")?.session?.lastSummary == "permission: allow-once" }
            #expect(model.ruleOffer == nil)
        }

        // Not Now, Edit Pattern…, and a project that asks for everything.
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.approvals = "ask"
        o.projects = [web]
        o.harnessExtra = "ask_mode = \"default\"\nask_modes = [\"default\", \"plan\"]"
        try await withApp(o) { d, model, api in
            for name in ["a", "b", "c"] {
                try await startSession(api, workspace: "web/\(name)", prompt: "PERMIT")
                try await waitUntil("asks") { model.entry("web/\(name)")?.approvals.contains(where: \.isOpen) == true }
                model.open(try #require(model.entry("web/\(name)")))
                try await waitUntil("shown") { model.session.openApprovals.first != nil && model.session.row?.ref == "web/\(name)" }
                await model.decide(try #require(model.session.openApprovals.first), decision: Decision.allowOnce)
            }
            try await waitUntil("the offer") { model.ruleOffer != nil }
            let offer = try #require(model.ruleOffer)
            #expect(offer.guarded && offer.rule.command == "^echo hi$")
            model.declineRule()
            #expect(model.ruleOffer == nil && model.declined(project: "web", command: "echo hi"))
            try await startSession(api, workspace: "web/d", prompt: "PERMIT")
            try await waitUntil("asks") { model.entry("web/d")?.approvals.contains(where: \.isOpen) == true }
            model.open(try #require(model.entry("web/d")))
            try await waitUntil("shown") { model.session.openApprovals.first != nil && model.session.row?.ref == "web/d" }
            await model.decide(try #require(model.session.openApprovals.first), decision: Decision.allowOnce)
            try? await Task.sleep(for: .milliseconds(500))
            #expect(model.ruleOffer == nil, "not again today")

            // Edit Pattern…: Settings › Approvals with the rule prefilled.
            model.settings.store.removeObject(forKey: "declinedRuleOffers")
            var opened = 0
            model.openSettings = { opened += 1 }
            let again = try #require(await AppModel.ruleOffer(project: "web", command: "echo hi", client: model.client))
            model.ruleOffer = again
            model.editRule()
            #expect(model.ruleOffer == nil && model.policyDraft?.rule.command == "^echo hi$" && model.settingsTab == .approvals && opened == 1)
        }

        // An earlier ask rule for the command stays in force: no offer.
        var asking = DaemonFixture.Options()
        var p = DaemonFixture.Project.web
        p.policies = ["kind = \"execute\"\ncommand = \"^echo\"\naction = \"ask\""]
        asking.projects = [p]
        try await withApp(asking) { d, model, api in
            for name in ["a", "b", "c"] {
                try await startSession(api, workspace: "web/\(name)", prompt: "PERMIT")
                try await waitUntil("asks") { model.entry("web/\(name)")?.approvals.contains(where: \.isOpen) == true }
                let a = try #require(model.entry("web/\(name)")?.approvals.first { $0.isOpen })
                await model.decide(a, decision: Decision.allowOnce)
            }
            #expect(await AppModel.ruleOffer(project: "web", command: "echo hi", client: model.client) == nil)
            #expect(AppModel.rulePattern("npm test search", exact: false).shown == "npm test *")
            #expect(AppModel.rulePattern("npm test search", exact: true).pattern == "^npm test search$")
            #expect(AppModel.rulePattern("git -C x status", exact: false).shown == "git -C x status")
        }
    }
}
