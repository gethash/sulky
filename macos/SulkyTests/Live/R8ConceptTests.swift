import AppKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Workspace navigation and session controls: the header's
/// chips and the sidebar's tree against a throwaway daemon with the fake
/// agent. 4a: subagents, the chips' popovers, the project's keys for the
/// Run chip, a folded project opening for a selection from elsewhere. 4b:
/// New workspace as a composer, a prompt that brings a crashed agent back,
/// titles, direct workspaces sharing the folder, earlier runs, a held
/// start that failed. 4d: the Changes lens with its turns, Files without
/// git, a terminal's name across a restart, the cards' quick reply, the
/// project overview's columns, cleaning up what landed, a commit without
/// the trailer, the project's branching and trailer keys.
@Suite(.serialized)
struct R8ConceptTests {
    /// SUBAGENT in the shown session: `session.subagents` is read again on
    /// the `session.subagent` event (the snapshot was read before), so the
    /// chip appears and follows the run to its end; `v` is enabled and
    /// opens the popover, which closes when another workspace is shown.
    @MainActor
    @Test func subagentsFollowTheirEvents() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/sub", prompt: "hello")
            try await startSession(api, workspace: "web/other", prompt: "hello")
            try await waitUntil("both idle") {
                model.row("web/sub")?.session?.state == SessionState.awaitingInput && model.row("web/other")?.session?.state == SessionState.awaitingInput
            }
            model.view = .inbox
            model.selection = .entry("web/sub")
            try await waitUntil("shown") { model.session.session?.id == model.row("web/sub")?.session?.id && !model.session.loading }
            #expect(model.session.subagents.isEmpty)
            #expect(!AppCommand.command(.showSubagents).isEnabled(model), "no subagents: v does nothing")
            let loads = model.session.subagentLoads

            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/sub", text: "SUBAGENT please"))
            try await waitUntil("the subagent appears") { model.session.subagents.count == 1 }
            #expect(model.session.subagentLoads > loads, "read again on the event, not from a new snapshot")
            try await waitUntil("its run ends", timeout: 15) { model.session.subagents.first?.status == SubagentStatus.done }
            let a = try #require(model.session.subagents.first)
            #expect(SubagentWords.summary(model.session.subagents).hasPrefix("1"))
            #expect(SubagentWords.ordered(model.session.subagents).map(\.id) == [a.id])

            let v = AppCommand.command(.showSubagents)
            #expect(v.isEnabled(model) && AppCommand.forKey("v", scopes: [.main])?.id == .showSubagents)
            v.run(model)
            #expect(model.showSubagents && !model.showAgent)
            AppCommand.command(.sessionInfo).run(model)
            #expect(model.showAgent && !model.showSubagents, "⌘I and v close each other's popover")

            // Another workspace: its popovers start closed, its subagents empty.
            model.selection = .entry("web/other")
            #expect(!model.showAgent && !model.showSubagents)
            try await waitUntil("the other shown") { model.session.session?.id == model.row("web/other")?.session?.id && !model.session.loading }
            #expect(model.session.subagents.isEmpty && !v.isEnabled(model))
        }
    }

    /// 4c, SUBAGENT NESTED PERMIT: the subagent shows as a branch of the
    /// transcript, not a card; its status is its run's (waits, then done),
    /// never its tool call's; the branch folds when it ends; its lane
    /// beside the transcript reads its own entries with the nested one's,
    /// a nested one folds it to a rail, Esc steps back; the composer stays;
    /// the list orders the nested one under its parent and folds it.
    @MainActor
    @Test func subagentBranchFocusAndList() async throws {
        try await withApp { _, model, api in
            try await startSession(api, workspace: "web/sub", prompt: "hello")
            try await waitUntil("idle") { model.row("web/sub")?.session?.state == SessionState.awaitingInput }
            model.view = .inbox
            model.selection = .entry("web/sub")
            try await waitUntil("shown") { model.session.session?.id == model.row("web/sub")?.session?.id && !model.session.loading }

            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/sub", text: "SUBAGENT NESTED PERMIT please"))
            @MainActor func branch() -> (spawn: Entry, children: [Entry], ended: Bool)? {
                for b in model.session.blocks { if case let .subagent(spawn, children, ended, _) = b { return (spawn, children, ended) } }
                return nil
            }
            try await waitUntil("it waits for you", timeout: 15) {
                model.session.subagents.first?.status == SubagentStatus.waits &&
                    branch()?.spawn.agentStatus == SubagentStatus.waits &&
                    model.session.approvals.contains(where: \.isOpen)
            }
            let waiting = try #require(branch())
            #expect(!waiting.ended, "a subagent that waits stays open")
            #expect(!model.session.blocks.contains { if case .tools(let es, _) = $0 { es.contains { $0.spawns != "" } } else { false } },
                    "no subagent among the plain tool lines")
            let top = try #require(model.session.subagents.first { $0.depth == 1 })
            #expect(SubagentWords.headline(top).hasPrefix("waits for you"))

            let openApproval = model.session.approvals.first(where: \.isOpen)
            let approval = try #require(openApproval)
            // ↩ on the head while its approval waits: no routed command
            // takes a plain ↩ (⌘↩ is Allow Once's), the head opens the
            // lane, nothing is approved.
            let enter = try #require(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
                                                      characters: "\r", charactersIgnoringModifiers: "\r", isARepeat: false, keyCode: 36))
            #expect(AppCommand.routed(for: enter, model) == nil)
            #expect(AppCommand.forKey("\r", scopes: model.activeScopes) == nil, "no single key either")
            #expect(SubagentBranch.action(.return, []) == .focus && waiting.spawn.spawns == top.id)
            model.focusSubagent(top.id)
            try await Task.sleep(for: .milliseconds(800))
            #expect(model.focusedSubagent == top.id && model.lanes.ids == [top.id])
            #expect(model.session.approvals.contains { $0.id == approval.id && $0.isOpen }, "the approval still waits")
            #expect(model.answerableApproval?.id == approval.id, "answered where every ask is, under the transcript")
            #expect(model.session.subagentsByID[top.id]?.status == SubagentStatus.waits)
            model.closeLane()
            _ = try await api.call(SulkyMethods.approvalDecide, ApprovalDecideParams(id: approval.id, decision: "allow_once"))
            try await waitUntil("its run ends", timeout: 15) {
                model.session.subagents.allSatisfy { $0.status == SubagentStatus.done } && branch()?.ended == true
            }
            // The subagent's run ends before the agent's turn does: a
            // prompt sent below meets the turn still open ("session … is
            // running") unless the session has gone idle first.
            try await waitUntil("the turn ends", timeout: 15) { model.row("web/sub")?.session?.state == SessionState.awaitingInput }
            let done = try #require(branch())
            #expect(done.spawn.agentStatus == SubagentStatus.done && done.spawn.spawns == top.id && done.spawn.toolStatus == "completed")
            #expect(done.children.contains { $0.text == "wc -l" }, "the nested one's entries belong to the branch")
            #expect(SubagentWords.headline(model.session.subagentsByID[top.id]!).hasPrefix("done"))

            // The list: the nested one under its parent, gone when it folds.
            let nested = try #require(model.session.subagents.first { $0.parent == top.id })
            #expect(nested.depth == 2)
            #expect(SubagentWords.visible(model.session.subagents, folded: []).map(\.id) == [top.id, nested.id])
            #expect(SubagentWords.visible(model.session.subagents, folded: [top.id]).map(\.id) == [top.id])

            // Its lane and closed again: only the list closes, the
            // transcript and Chat stay.
            model.showSubagents = true
            model.focusSubagent(top.id)
            #expect(model.focusedSubagent == top.id && !model.showSubagents && !model.fileTabInFront && !model.lanes.widened)
            let tr = try #require(await model.session.subagentTranscript(top.id))
            #expect(tr.agent?.prompt == "list the files" && tr.agent?.report == "3 files")
            #expect(tr.entries.map(\.text).starts(with: ["ls", "found notes.md", "Count lines", "wc -l", "12 lines"]))
            #expect(TranscriptBlock.blocks(tr.entries).contains { if case .subagent(let s, _, true, _) = $0 { s.spawns == nested.id } else { false } },
                    "the nested one is a branch in the lane, ended")
            model.closeLane()
            #expect(model.focusedSubagent == nil && model.lanes.isEmpty)

            // From one subagent to the one it started: the parent folds to
            // a rail, its own entries load, Esc goes up one level at a time.
            model.focusSubagent(top.id)
            model.focusSubagent(nested.id)
            #expect(model.lanes.rails == [top.id] && model.focusedSubagent == nested.id)
            #expect(SubagentTree.chain(nested.id, byID: model.session.subagentsByID) == [top.id, nested.id])
            let inner = try #require(await model.session.subagentTranscript(nested.id))
            #expect(inner.entries.map(\.text) == ["wc -l", "12 lines"] && inner.agent?.id == nested.id)
            model.laneUp()
            #expect(model.focusedSubagent == top.id && model.lanes.rails.isEmpty)
            model.laneUp()
            #expect(model.focusedSubagent == nil)

            // The composer stays while a lane is open: what you send goes
            // to the agent with a line naming the subagent (its chip).
            model.focusSubagent(top.id)
            let c = model.composer(for: "web/sub")
            c.setDraft("thanks, carry on")
            #expect(model.laneMention == top.task)
            #expect(await c.send())
            let said = ComposerModel.mentioning(top.task, "thanks, carry on")
            try await waitUntil("the prompt names the subagent", timeout: 15) {
                model.session.entries.contains { $0.kind == "prompt" && $0.text == said }
            }
            try await waitUntil("idle again", timeout: 15) { model.row("web/sub")?.session?.state == SessionState.awaitingInput }
            #expect(model.focusedSubagent == top.id, "a turn of the same run keeps the lane")

            // A new run in the workspace while the lane is open closes it.
            model.focusSubagent(nested.id)
            let old = try #require(model.session.session?.id)
            _ = try await api.call(SulkyMethods.sessionStop, Target(workspace: "web/sub"))
            try await waitUntil("stopped") { model.row("web/sub")?.session?.isActive == false }
            let fresh = try await startSession(api, workspace: "web/sub", prompt: "hello", create: false)
            try await waitUntil("the new run shows") { model.session.session?.id == fresh && fresh != old }
            #expect(model.focusedSubagent == nil, "a new run closes the lane")

            // Another workspace closes it too.
            model.focusSubagent(nested.id)
            #expect(model.focusedSubagent == nested.id)
            try await startSession(api, workspace: "web/other", prompt: "hello")
            model.selection = .entry("web/other")
            #expect(model.focusedSubagent == nil, "another workspace closes the lane")
        }
    }

    /// SUBAGENT HANG: a foreground subagent the harness can stop alone.
    /// Stop Subagent (⇧⌘.) is offered for the list's selected row and the
    /// focused subagent, stops only it without a confirm, says so on the
    /// result line; the turn goes on, the agent answers the stop, the
    /// subagent reads cancelled and Stop is gone.
    @MainActor
    @Test func stopOneSubagent() async throws {
        try await withApp { _, model, api in
            try await startSession(api, workspace: "web/stop", prompt: "hello")
            try await waitUntil("idle") { model.row("web/stop")?.session?.state == SessionState.awaitingInput }
            model.view = .inbox
            model.selection = .entry("web/stop")
            try await waitUntil("shown") { model.session.session?.id == model.row("web/stop")?.session?.id && !model.session.loading }

            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/stop", text: "SUBAGENT HANG please"))
            try await waitUntil("a subagent that can be stopped", timeout: 15) {
                model.session.subagents.contains { $0.cancellable && $0.status == SubagentStatus.running }
            }
            let a = try #require(model.session.subagents.first { $0.cancellable })
            let stop = AppCommand.command(.stopSubagent)
            #expect(!stop.isEnabled(model), "neither selected in the list nor in focus")
            model.showSubagents = true
            model.subagentListSelection = a.id
            #expect(model.stopSubagentTarget?.id == a.id, "the list's selected row")
            model.showSubagents = false
            model.subagentListSelection = nil
            model.focusSubagent(a.id)
            #expect(stop.isEnabled(model) && model.stopSubagentTarget?.id == a.id, "the subagent in focus")

            stop.run(model)
            try await waitUntil("the result line says so") { model.result?.ok == true && model.result?.text.hasPrefix("stopped the subagent") == true }
            try await waitUntil("it reads cancelled", timeout: 15) { model.session.subagentsByID[a.id]?.status == SubagentStatus.cancelled }
            try await waitUntil("the agent answers the stop and the turn ends", timeout: 15) {
                model.row("web/stop")?.session?.state == SessionState.awaitingInput
                    && model.row("web/stop")?.session?.lastSummary.contains("subagent cancelled") == true
            }
            #expect(model.row("web/stop")?.session?.isActive == true, "only the subagent stopped, not the agent")
            #expect(!stop.isEnabled(model) && !AppModel.canStop(model.session.subagentsByID[a.id]), "Stop is gone once it ended")
            #expect(model.focusedSubagent == a.id, "the focus stays on it")
        }
    }

    /// Selecting a workspace reads its project's keys once (the Run chip
    /// needs `run`); a workspace chosen from elsewhere unfolds its folded
    /// project when Needs you has no row for it.
    @MainActor
    @Test func selectionLoadsKeysAndUnfolds() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.run = "sleep 30"
        o.projects = [web]
        try await withApp(o) { d, model, api in
            // A workspace without a session: nothing of it waits in Needs you.
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "a"))
            try await waitUntil("listed") { model.row("web/a") != nil }
            #expect(model.entry("web/a") == nil)
            model.foldedProjects = ["web"]
            model.view = .board
            // The palette, a notification or the Board select like this.
            model.selection = .entry("web/a")
            #expect(!model.foldedProjects.contains("web"), "the selection is not hidden in a folded project")
            try await waitUntil("the project's keys") { model.projectConfigs["web"]?.run == "sleep 30" }
        }
    }

    // MARK: 4b

    /// ⌘N turns the session's place into a composer: no name;
    /// ⌥⌘P opens the place menu; direct creates a workspace in the project
    /// folder named from the prompt, and the agent starts with it.
    @MainActor
    @Test func createDirectFromTheComposer() async throws {
        try await withApp { d, model, api in
            AppCommand.command(.newWorkspace).run(model)
            let draft = try #require(model.creating)
            #expect(draft.project == "web" && draft.place == .new && !draft.fixed)
            await draft.load()
            #expect(draft.branchList.contains { $0.name == "main" }, "project.branches")
            #expect(draft.plan.contains("worktree"), "\(draft.plan)")
            #expect(AppCommand.command(.choosePlace).isEnabled(model))
            AppCommand.command(.choosePlace).run(model)
            #expect(draft.placeOpen)
            draft.placeOpen = false
            draft.chosenPlace = .direct
            draft.composer.setDraft("tidy the invoice helpers")
            await draft.refreshPreview(prompt: draft.composer.promptText)
            #expect(draft.preview?.kind == "direct" && draft.refusal == nil)
            #expect(draft.plan.contains("project folder"), "\(draft.plan)")

            #expect(await draft.composer.send())
            #expect(model.creating == nil)
            guard case .entry(let ref)? = model.selection else { Issue.record("nothing selected"); return }
            #expect(shortName(ref).hasPrefix("tidy"), "named from the prompt: \(ref)")
            try await waitUntil("its agent answered") { model.row(ref)?.session?.lastSummary == "echo: tidy the invoice helpers" }
            #expect(model.row(ref)?.workspace.kind == "direct")
            #expect(model.row(ref)?.workspace.hasGit == true && model.canCommit(ref), "direct with git commits")
            // Esc leaves creating; an empty draft is dropped.
            model.startCreating()
            #expect(model.creating != nil)
            #expect(model.creating?.composer.escape() == true)
            #expect(model.creating == nil && model.parkedDraft == nil)
        }
    }

    /// The draft stays while the person has not chosen anything: ↑↓ in the
    /// sidebar, the next row after an answer and n leave it in place; Esc
    /// and a chosen row leave it, with its words kept for the next ⌘N.
    @MainActor
    @Test func theDraftStaysUntilYouChoose() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/k", prompt: "hello")
            try await waitUntil("listed") { model.row("web/k") != nil }
            model.startCreating()
            let draft = try #require(model.creating)
            draft.composer.setDraft("half a thought")
            model.selectQuietly(.entry("web/k"))
            model.nextWaiting()
            #expect(model.creating === draft, "a selection the person did not make keeps it")
            #expect(draft.composer.escape())
            #expect(model.creating == nil && model.parkedDraft === draft, "Esc keeps the words")
            model.startCreating()
            #expect(model.creating === draft && model.creating?.composer.plainText == "half a thought")
            model.choose(.entry("web/k"))
            #expect(model.creating == nil && model.selection == .entry("web/k"))
            model.startCreating()
            #expect(model.creating?.composer.plainText == "half a thought", "back with the next ⌘N")
            // Another project: the words go along.
            model.endCreating()
            model.startCreating(project: "web")
            #expect(model.creating?.fixed == true && model.creating?.composer.plainText == "half a thought")
        }
    }

    /// While New workspace shows, the hidden session's composer keys do
    /// not reach it: no `.composer` scope (⌘↩ Send Now, ⇧⇥, ⌃R), and ⇧⇥
    /// in the field turns the new agent's stop, not the session's.
    @MainActor
    @Test func creatingKeepsKeysOffTheHiddenSession() async throws {
        try await withApp { d, model, api in
            let id = try await startSession(api, workspace: "web/busy", prompt: "HANG")
            model.view = .inbox
            model.selection = .entry("web/busy")
            try await waitUntil("shown") { model.session.session?.id == id && model.session.turnRunning }
            let hidden = model.composer(for: "web/busy")
            hidden.setDraft("not for the hidden session")
            model.composerFocused = true
            #expect(model.activeScopes.contains(.composer))
            let stop = model.session.session?.stop

            model.startCreating()
            let draft = try #require(model.creating)
            model.composerFocused = true
            #expect(model.activeScopes == [.main], "\(model.activeScopes)")
            let before = draft.stop
            draft.composer.cycleStop?(true)
            #expect(draft.start.stop != "" && draft.stop != before, "\(before) → \(draft.stop)")
            draft.composer.cycleStop?(false)
            #expect(draft.stop == before || before.isEmpty)
            #expect(model.session.session?.stop == stop)

            // ⌘↩ in the field creates; the hidden session gets nothing.
            draft.chosenPlace = .direct
            draft.composer.setDraft("tidy the hidden helpers")
            await draft.composer.sendNow()
            try await waitUntil("created") { model.creating == nil }
            #expect(model.parkedDraft == nil, "a created draft is done")
            let busy = try #require(model.row("web/busy")?.session)
            #expect(busy.promptsQueued.isEmpty && busy.id == id)
            #expect(hidden.plainText == "not for the hidden session")
            // The new workspace's agent answers before the test ends, so
            // the fixture never stops a daemon still starting it.
            try await waitUntil("the new agent answered", timeout: 15) {
                model.status?.rows.contains { $0.ref != "web/busy" && $0.session?.state == SessionState.awaitingInput } == true
            }
        }
    }

    /// A branch open in another workspace: Go There moves what was typed
    /// into that workspace's composer, unsent; an empty field goes too.
    @MainActor
    @Test func goThereTakesTheWordsAlong() async throws {
        try await withApp { d, model, api in
            let ws = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "topic"))
            try await waitUntil("listed") { model.row(ws.ref) != nil }
            let branch = try #require(ws.repos.first?.branch)
            @MainActor func choose() async throws -> NewWorkspaceDraft {
                model.startCreating(project: "web")
                let draft = try #require(model.creating)
                await draft.load()
                draft.chosenPlace = .branch
                draft.branch = branch
                #expect(draft.goesThere, "\(draft.branchList.map { "\($0.name) \($0.checkedOut?.workspace ?? "-")" })")
                return draft
            }
            var draft = try await choose()
            let file = ComposerToken(kind: .file, label: "@README.md", attachment: Attachment(path: "README.md"))
            draft.composer.setDraft("look at \(tokenMark) first", tokens: [file])
            #expect(await draft.composer.send() == false, "↩ goes there, nothing is sent")
            #expect(model.creating == nil && model.parkedDraft == nil && model.selection == .entry(ws.ref))
            let there = model.composer(for: ws.ref)
            #expect(there.plainText == "look at @README.md first" && there.tokens.map(\.label) == ["@README.md"])
            #expect(model.row(ws.ref)?.session == nil, "not sent")

            there.clear()
            draft = try await choose()
            #expect(draft.composer.plainText.isEmpty)
            draft.goThere()
            #expect(model.creating == nil && model.selection == .entry(ws.ref), "an empty field goes there too")
        }
    }

    /// A new branch: the short name and the branch come from the prompt's
    /// first words; the agent's title shows everywhere once it sends one.
    @MainActor
    @Test func newBranchNamedFromThePromptTakesTheAgentsTitle() async throws {
        try await withApp { d, model, api in
            model.startCreating(project: "web")
            let draft = try #require(model.creating)
            #expect(draft.fixed, "from a column: the project stays")
            draft.composer.setDraft("Round shipping per order too")
            #expect(await draft.composer.send())
            guard case .entry(let ref)? = model.selection else { Issue.record("nothing selected"); return }
            #expect(shortName(ref).hasPrefix("round-shipping"), "\(ref)")
            try await waitUntil("the agent's title") { model.row(ref)?.workspace.title == "Fake session" }
            let w = try #require(model.row(ref)?.workspace)
            #expect(w.kind == "worktree" && w.repos.first?.branch == "sulky/" + w.name)
            #expect(model.title(of: ref) == "Fake session" && !w.titleByPerson)
        }
    }

    /// The Agent chip picks the first run's model and effort: the dry run
    /// and Create send them, the status line names them, and the started
    /// agent reports them. Another harness drops them for the agent's own;
    /// the project's harness again brings the project's.
    @MainActor
    @Test func createWithModelAndEffort() async throws {
        try await withApp { d, model, api in
            model.startCreating(project: "web")
            let draft = try #require(model.creating)
            await draft.load()
            let project = try #require(draft.config)
            #expect(draft.harness == project.harness && draft.model == project.model && draft.effort == project.effort)
            draft.chosenPlace = .direct
            draft.start.model = "m1"
            draft.start.effort = "low"
            #expect(draft.agentWords(nil) == "m1 · low")
            draft.composer.setDraft("pick a model please")
            await draft.refreshPreview(prompt: draft.composer.promptText)
            #expect(draft.preview?.start?.model == "m1" && draft.preview?.start?.effort == "low", "\(String(describing: draft.preview?.start))")
            draft.choose(harness: "other")
            #expect(draft.start.model.isEmpty && draft.model.isEmpty && draft.effort.isEmpty, "another harness: the agent's own")
            draft.choose(harness: project.harness)
            #expect(draft.start.harness.isEmpty && draft.model == project.model, "the project's harness: the project's model again")
            draft.start.model = "m1"
            draft.start.effort = "low"

            #expect(await draft.composer.send())
            guard case .entry(let ref)? = model.selection else { Issue.record("nothing selected"); return }
            try await waitUntil("its agent answered") { model.row(ref)?.session?.lastSummary == "echo: pick a model please" }
            let s = try #require(model.row(ref)?.session)
            #expect(s.model == "m1" && s.effort == "low", "model \(s.model) effort \(s.effort)")
        }
    }

    /// After a crash the composer stays open: the prompt reclaims the
    /// session (its conversation comes back) and is sent once it is ready.
    @MainActor
    @Test func aPromptBringsACrashedAgentBack() async throws {
        try await withApp { d, model, api in
            let id = try await startSession(api, workspace: "web/c", prompt: "CRASH")
            try await waitUntil("crashed") { model.row("web/c")?.session.map { $0.state == SessionState.error && $0.endedAt > 0 } ?? false }
            model.view = .inbox
            model.selection = .entry("web/c")
            try await waitUntil("shown") { model.session.session?.id == id && !model.session.loading }
            let c = model.composer(for: "web/c")
            c.setDraft("pick up where you left off")
            #expect(await c.send())
            try await waitUntil("answered after the reclaim", timeout: 15) {
                model.row("web/c")?.session?.lastSummary == "echo: pick up where you left off"
            }
            #expect(model.row("web/c")?.session?.id == id, "reclaimed, not a new run")
            #expect(model.result?.text.contains("again") == true)
        }
    }

    /// A handed-off session stays locked: the prompt is refused until
    /// Reclaim.
    @MainActor
    @Test func handedOffStillNeedsReclaim() async throws {
        try await withApp { d, model, api in
            let id = try await startSession(api, workspace: "web/h", prompt: "hello")
            try await waitUntil("idle") { model.row("web/h")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionHandoff, Target(session: id))
            try await waitUntil("handed off") { model.row("web/h")?.session?.state == SessionState.external }
            model.selection = .entry("web/h")
            try await waitUntil("shown") { model.session.session?.state == SessionState.external }
            #expect(await model.session.send("hello there", attachments: []) == false)
        }
    }

    /// Workspace › Rename… and the header's field: the person's title wins
    /// over the agent's, also after a daemon restart; Use the Agent's
    /// Title gives it back.
    @MainActor
    @Test func aRenameSurvivesARestart() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/r", prompt: "hello")
            try await waitUntil("the agent's title") { model.row("web/r")?.workspace.title == "Fake session" }
            model.selection = .entry("web/r")
            #expect(AppCommand.command(.rename).isEnabled(model))
            #expect(!AppCommand.command(.useAgentTitle).isEnabled(model))
            // From New workspace: the header's field needs the session view.
            model.startCreating()
            AppCommand.command(.rename).run(model)
            #expect(model.creating == nil && model.renamingRef == "web/r")
            // Words left as they were rename nothing.
            #expect(RenameField.renamed(" Fake session ", from: "Fake session") == nil)
            #expect(RenameField.renamed("Round tax", from: "Fake session") == "Round tax")
            #expect(await model.rename(ref: "web/r", title: "Round tax per order"))
            #expect(model.renamingRef == nil)
            try await waitUntil("renamed") { model.row("web/r")?.workspace.title == "Round tax per order" }
            #expect(model.row("web/r")?.workspace.titleByPerson == true)

            try await d.restart()
            try await waitUntil("back after the restart", timeout: 20) { model.isOnline && model.row("web/r")?.session?.isActive == true }
            #expect(model.row("web/r")?.workspace.title == "Round tax per order")
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/r", text: "TITLE:otherwords"))
            try await waitUntil("the turn") { model.row("web/r")?.session?.lastSummary.contains("titled otherwords") == true }
            #expect(model.row("web/r")?.workspace.title == "Round tax per order", "the agent no longer renames it")

            model.selection = .entry("web/r")
            #expect(AppCommand.command(.useAgentTitle).isEnabled(model))
            #expect(await model.rename(ref: "web/r", title: ""))
            try await waitUntil("the agent's again") { model.row("web/r")?.workspace.titleByPerson == false }
        }
    }

    /// Two direct workspaces in one project folder: each says it shares
    /// the folder with the other; a third direct one says so before it is
    /// made.
    @MainActor
    @Test func twoDirectWorkspacesShareTheFolder() async throws {
        try await withApp { d, model, api in
            for name in ["d1", "d2"] {
                _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: name, place: "direct"))
                try await startSession(api, workspace: "web/" + name, prompt: "hello", create: false)
            }
            try await waitUntil("each shares with the other") {
                model.row("web/d1")?.session?.sharedWith == ["web/d2"] && model.row("web/d2")?.session?.sharedWith == ["web/d1"]
            }
            #expect(model.row("web/d1")?.workspace.kind == "direct" && model.row("web/d1")?.workspace.hasGit == true)
            try await retitle(api, model, "web/d2", "Fix login redirect")
            model.startCreating(project: "web")
            let draft = try #require(model.creating)
            draft.chosenPlace = .direct
            #expect(draft.placeNote?.contains("Fix login redirect") == true, "\(draft.placeNote ?? "")")
            #expect(draft.sharing.count == 2)
        }
    }

    /// A new run after the last one ended: a divider names it, and the
    /// top of the transcript loads the run before it.
    @MainActor
    @Test func earlierRunsLoadAboveADivider() async throws {
        try await withApp { d, model, api in
            let first = try await startSession(api, workspace: "web/e", prompt: "the first run")
            try await waitUntil("idle") { model.row("web/e")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionStop, Target(session: first))
            try await waitUntil("ended") { (model.row("web/e")?.session?.endedAt ?? 0) > 0 }
            model.view = .inbox
            model.selection = .entry("web/e")
            try await waitUntil("shown") { model.session.session?.id == first && !model.session.loading }
            // The idle composer starts the agent again with the prompt.
            let c = model.composer(for: "web/e")
            c.setDraft("the second run")
            #expect(await c.send())
            try await waitUntil("a new run") {
                let s = model.row("web/e")?.session
                return s?.id != first && s?.lastSummary == "echo: the second run"
            }
            try await waitUntil("shown") { model.session.session?.id != first && !model.session.isStale && !model.session.loading }
            #expect(model.session.canLoadEarlier && model.session.earlierRuns.isEmpty)
            let loads = model.session.earlierLoads
            await model.session.loadEarlier()
            #expect(model.session.earlierLoads > loads, "the top row loads again while it stays in view")
            let run = try #require(model.session.earlierRuns.first)
            #expect(run.session.id == first)
            #expect(run.blocks.contains { if case .prompt(let e) = $0 { e.text.contains("the first run") } else { false } })
            #expect(RunDivider.text(run.next).hasPrefix("restarted · "), "\(RunDivider.text(run.next))")
            #expect(run.next.id == model.session.session?.id)
            await model.session.loadEarlier()
            #expect(model.session.noEarlierRuns && model.session.earlierRuns.count == 1)
            #expect(model.session.forkAtTop == nil)
        }
    }

    /// A fork's transcript starts with its source's: the source is not
    /// loaded again as an earlier run, and the divider says forked from.
    @MainActor
    @Test func aForkIsNotLoadedTwice() async throws {
        try await withApp { d, model, api in
            let source = try await startSession(api, workspace: "web/f", prompt: "the source run")
            try await waitUntil("idle") { model.row("web/f")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionFork, SessionForkParams(workspace: "web/f"))
            try await waitUntil("the fork shown") {
                let s = model.row("web/f")?.session
                return s?.id != source && s?.forkedFrom == source
            }
            model.view = .inbox
            model.selection = .entry("web/f")
            try await waitUntil("shown") { model.session.session?.forkedFrom == source && !model.session.isStale && !model.session.loading }
            while model.session.canLoadEarlier {
                let loads = model.session.earlierLoads
                await model.session.loadEarlier()
                try #require(model.session.earlierLoads > loads)
            }
            #expect(model.session.earlierRuns.isEmpty, "the source is in the fork's transcript already")
            let fork = try #require(model.session.forkAtTop)
            #expect(model.session.forkSources[fork.id]?.id == source)
            #expect(model.session.divider(fork).hasPrefix("forked from today"), "\(model.session.divider(fork))")
            let prompts = model.session.entries.filter { $0.kind == "prompt" && $0.text.contains("the source run") }
            #expect(prompts.count == 1, "\(prompts.count)")
        }
    }

    /// A fork of a fork: its transcript starts with its source's, which
    /// starts with the first run's. Neither is loaded again as an earlier
    /// run (the `forked_from` chain as a set, like the TUI), each fork's
    /// divider knows its source.
    @MainActor
    @Test func aForkChainIsNotLoadedTwice() async throws {
        try await withApp { _, model, api in
            let source = try await startSession(api, workspace: "web/ff", prompt: "the source run")
            try await waitUntil("idle") { model.row("web/ff")?.session?.state == SessionState.awaitingInput }
            let first = try await api.call(SulkyMethods.sessionFork, SessionForkParams(workspace: "web/ff"))
            let firstID = try #require(first.session?.id)
            try await waitUntil("the first fork") { model.row("web/ff")?.session?.forkedFrom == source }
            // A fork can be forked only after a turn of its own.
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/ff", text: "the fork's own turn"))
            try await waitUntil("its own turn", timeout: 15) {
                let s = model.row("web/ff")?.session
                return s?.state == SessionState.awaitingInput && s?.lastSummary == "echo: the fork's own turn"
            }
            _ = try await api.call(SulkyMethods.sessionFork, SessionForkParams(workspace: "web/ff"))
            try await waitUntil("the second fork") { model.row("web/ff")?.session?.forkedFrom == firstID }
            model.view = .inbox
            model.selection = .entry("web/ff")
            try await waitUntil("shown") { model.session.session?.forkedFrom == firstID && !model.session.isStale && !model.session.loading }
            let second = try #require(model.session.session)
            while model.session.canLoadEarlier {
                let loads = model.session.earlierLoads
                await model.session.loadEarlier()
                try #require(model.session.earlierLoads > loads)
            }
            #expect(model.session.earlierRuns.isEmpty, "\(model.session.earlierRuns.map(\.session.id)): both are in the transcript already")
            #expect(model.session.forkAtTop?.id == second.id)
            #expect(model.session.forkSources[second.id]?.id == firstID && model.session.forkSources[firstID]?.id == source)
            #expect(model.session.divider(second).hasPrefix("forked from today"), "\(model.session.divider(second))")
            let prompts = model.session.entries.filter { $0.kind == "prompt" && $0.text.contains("the source run") }
            #expect(prompts.count == 1, "\(prompts.count)")
        }
    }

    /// A held start the daemon could not start (an unknown harness): the
    /// workspace says the agent did not start, the inbox row too, and
    /// Retry starts it with the kept prompt once the harness exists.
    @MainActor
    @Test func aFailedHeldStartShowsWithRetry() async throws {
        try await withApp { d, model, api in
            model.startCreating(project: "web")
            let draft = try #require(model.creating)
            draft.chosenPlace = .direct
            draft.start.harness = "later"
            draft.composer.setDraft("hello later")
            #expect(await draft.composer.send())
            guard case .entry(let ref)? = model.selection else { Issue.record("nothing selected"); return }
            try await waitUntil("the start failed") { model.row(ref)?.workspace.startFailed == true }
            let row = try #require(model.row(ref))
            #expect(SetupView.shows(row) && row.workspace.startPending, "the prompt is kept")
            #expect(row.workspace.stateMessage?.text?.hasPrefix("the agent did not start") == true)
            try await waitUntil("in the inbox") { model.entry(ref) != nil }
            let entry = try #require(model.entry(ref))
            let label = Ask.of(entry).label.map { String(localized: $0) }
            #expect(label == "Agent did not start")
            model.selection = .entry(ref)
            #expect(String(localized: AppCommand.command(.rerunSetup).title(for: model)) == "Retry Start")

            let config = d.home + "/config.toml"
            let toml = try String(contentsOfFile: config, encoding: .utf8)
                + "\n[harness.later]\ncommand = [\(DaemonFixture.q(d.bin + "/fakeagent"))]\nauth    = \"provider\"\n"
            try toml.write(toFile: config, atomically: true, encoding: .utf8)
            _ = try await api.call(SulkyMethods.configReload)
            await model.retrySetup(ref: ref)
            try await waitUntil("started with the kept prompt", timeout: 15) { model.row(ref)?.session?.lastSummary == "echo: hello later" }
            #expect(model.row(ref)?.workspace.startFailed == false && model.row(ref)?.workspace.startPending == false)
            #expect(model.row(ref)?.session?.harness == "later")
        }
    }

    // MARK: 4d

    /// Files › Changes: the workspace's patch against its base, each hunk
    /// with the turn that wrote it (`workspace.diff` provenance); key 1
    /// picks it.
    @MainActor
    @Test func changesLensShowsThePatchWithItsTurns() async throws {
        try await withApp { d, model, api in
            let first = try await startSession(api, workspace: "web/c", prompt: "WRITE:notes.md")
            try await waitUntil("the turn") { model.row("web/c")?.session?.lastSummary.contains("wrote notes.md") == true }
            model.select(ref: "web/c")
            try await waitUntil("shown") { model.session.row?.ref == "web/c" }
            model.filesSidebarOpen = true
            let files = model.files
            files.show(ref: "web/c")
            #expect(AppCommand.forKey("1", scopes: [.files])?.isEnabled(model) == true)
            AppCommand.forKey("1", scopes: [.files])?.run(model)
            #expect(files.lens == .changed)
            let repo = try #require(model.row("web/c")?.workspace.repos.first)
            try await waitUntil("the patch") { files.change(repo, "notes.md")?.hunks.isEmpty == false }
            // The turn's end snapshot may come after the first patch: the
            // browser loads again on refresh, as after a turn. Each load is
            // awaited, since a new one cancels the one in flight (under load
            // a diff with provenance takes longer than one poll).
            try await waitUntil("the hunk's turn chip") {
                await model.session.loadHistory()
                if files.change(repo, "notes.md")?.hunks.first?.turns.compactMap(files.turnNumber) == [1] { return true }
                await files.loadChanges()?.value
                return false
            }
            let hunk = try #require(files.change(repo, "notes.md")?.hunks.first)
            #expect(hunk.lines.contains { $0.kind == .add && $0.text.contains("written") })
            #expect(hunk.turnRefs.map(\.session) == [first], "the turn names its session")
            let chip = try #require(files.chips(hunk).first)
            #expect(files.chips(hunk).count == 1 && !chip.earlier && chip.label == "turn 1")
            // The patch as a tab beside Chat; a chip's click brings Chat
            // back in front, at that turn.
            files.openTab(.filePatch(repo: repo.path, path: "notes.md"), keep: false)
            #expect(model.fileTabInFront && files.activeTab?.isPatch == true)
            files.openTurn(chip)
            #expect(!model.fileTabInFront && model.session.revealSeq != nil)

            // A new run: the hunk is the earlier run's turn 1, and a click
            // opens that run at the turn.
            _ = try await api.call(SulkyMethods.sessionStop, Target(session: first))
            try await waitUntil("stopped") { model.row("web/c")?.session?.isActive == false }
            let next = try await startSession(api, workspace: "web/c", prompt: "hello", create: false)
            try await waitUntil("the new run shows") { model.session.session?.id == next && !model.session.loading }
            model.filesSidebarOpen = true
            #expect(model.filesSidebarOpen)
            try await waitUntil("the earlier run's chip") {
                if let h = files.change(repo, "notes.md")?.hunks.first, files.chips(h).map(\.label) == ["turn 1 · earlier run"] { return true }
                await files.loadChanges()?.value
                return false
            }
            let earlier = try #require(files.change(repo, "notes.md")?.hunks.first.flatMap { files.chips($0).first })
            #expect(earlier.earlier && earlier.session == first && earlier.number == 1)
            files.openTurn(earlier)
            #expect(model.hitPeek?.sessionId == first && model.hitPeek?.turn == 1 && model.hitPeek?.workspace == "web/c")
        }
    }

    /// A project without git: no Changes lens (key 1 disabled, the lens
    /// falls back to All), and All lists the folder through the daemon.
    @MainActor
    @Test func filesWithoutGitListAll() async throws {
        try await withApp { d, model, api in
            let plain = d.home + "/repos/notes"
            try FileManager.default.createDirectory(atPath: plain, withIntermediateDirectories: true)
            try "hi\n".write(toFile: plain + "/readme.txt", atomically: true, encoding: .utf8)
            let (p, err) = await model.addProject(ProjectAddParams(id: "notes", harness: "fake", repos: [ProjectRepo(name: "notes", path: plain)]))
            #expect(p != nil && err == nil)
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "notes", name: "n"))
            try await waitUntil("listed") { model.row("notes/n") != nil }
            #expect(model.row("notes/n")?.workspace.hasGit == false)
            // The lens is kept per workspace: Agent chosen in main.
            let files = model.files
            model.select(ref: "web/main")
            files.show(ref: "web/main")
            files.lens = .agent
            model.select(ref: "notes/n")
            model.filesSidebarOpen = true
            files.show(ref: "notes/n")
            #expect(files.lens == .all, "no Changes lens without git, nothing chosen here")
            files.lens = .changed
            #expect(files.lens == .all, "Changes cannot be chosen without git")
            #expect(AppCommand.forKey("1", scopes: [.files])?.isEnabled(model) != true)
            try await waitUntil("the folder's files") {
                files.children[FileTree.key(plain, "")]?.contains { $0.path == "readme.txt" } == true
            }
            model.select(ref: "web/main")
            files.show(ref: "web/main")
            #expect(files.lens == .agent, "main's lens comes back with it")
        }
    }

    /// A terminal's name (`terminal.rename`) is the daemon's: it stays
    /// across a daemon restart; an empty title gives the name back.
    @MainActor
    @Test func aTerminalNameSurvivesARestart() async throws {
        try await withApp { d, model, api in
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "t"))
            try await waitUntil("listed") { model.row("web/t") != nil }
            let drawer = model.terminalDrawer
            drawer.show(ref: "web/t")
            #expect(!drawer.isOpen)
            // + on the strip: a shell, and the drawer opens on it.
            await drawer.newShell()
            #expect(drawer.isOpen)
            let shell = try #require(drawer.terminals.first { $0.name == "shell" })
            #expect(drawer.selectedID == shell.id)
            await drawer.rename(shell.id, to: " db shell ")
            #expect(drawer.terminals.first { $0.id == shell.id }.map(TerminalDrawerModel.label) == "db shell")
            try await waitUntil("on the row") { model.row("web/t")?.terminals.first { $0.id == shell.id }?.title == "db shell" }
            drawer.setOpen(false)
            // Closed, the strip shows the row's list.
            #expect(drawer.visible(model.row("web/t")?.terminals ?? []).map(TerminalDrawerModel.label) == ["db shell"])

            try await d.restart()
            try await waitUntil("back after the restart", timeout: 20) { model.isOnline && model.row("web/t") != nil }
            try await waitUntil("the name kept") { model.row("web/t")?.terminals.first { $0.id == shell.id }?.title == "db shell" }
            await drawer.rename(shell.id, to: "")
            try await waitUntil("its own name again") { model.row("web/t")?.terminals.first { $0.id == shell.id }?.title == "" }
            _ = try await api.call(SulkyMethods.terminalKill, TerminalID(id: shell.id))
            // The daemon saw the exit (and acknowledged it to the terminal
            // shim, which then goes) before the teardown counts leftovers.
            try await waitUntil("the shell ended") {
                let list = (try? await api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/t"))) ?? []
                return list.first { $0.id == shell.id }.map { !$0.running } ?? true
            }
            // Close on the ended tab of the closed strip takes it away, as ✕ does.
            try await waitUntil("ended on the row") { model.row("web/t")?.terminals.first { $0.id == shell.id }?.running == false }
            let ended = try #require(model.row("web/t")?.terminals.first { $0.id == shell.id })
            drawer.dismiss(ended)
            let strip = drawer.visible(model.row("web/t")?.terminals ?? [])
            #expect(strip.isEmpty)
        }
    }

    /// The strip by keyboard (WP6): ⌃⇥ reaches it only with a
    /// tab; the ring starts on the selected tab and moves without wrapping;
    /// Rename Terminal… and Close Terminal act on the focused tab; Close
    /// asks while it runs and stops it on yes, an ended tab leaves at once.
    @MainActor
    @Test func theStripByKeyboard() async throws {
        try await withApp { d, model, api in
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "k"))
            try await waitUntil("listed") { model.row("web/k")?.workspace.state == WorkspaceState.ready }
            model.view = .inbox
            model.selection = .entry("web/k")
            try await waitUntil("shown") { model.session.row?.ref == "web/k" }
            let drawer = model.terminalDrawer
            drawer.show(ref: "web/k")
            // The session view mounts the strip; no view here.
            drawer.stripShown = true
            let rename = AppCommand.command(.renameTerminal)
            let close = AppCommand.command(.closeTerminal)
            #expect(!rename.isEnabled(model) && !close.isEnabled(model), "no tab, nothing to rename or close")
            #expect(!drawer.focusStrip(), "no tab: ⌃⇥ goes to the next view")

            await drawer.newShell()
            await drawer.newShell()
            #expect(drawer.error == nil, "\(drawer.error ?? "")")
            #expect(drawer.terminals.map(\.name).sorted() == ["shell", "shell-2"])
            drawer.setOpen(false)
            // The closed strip shows the row's list: a new terminal reaches
            // it through workspace.changed, as an exit does.
            try await waitUntil("two tabs on the row") { (model.row("web/k")?.terminals.filter(\.running).count ?? 0) == 2 }
            let tabs = drawer.shownTabs
            #expect(tabs.count == 2)
            #expect(drawer.focusStrip())
            drawer.setStripFocused(true, tabs: tabs)
            #expect(drawer.cursorID == drawer.selectedID, "the ring starts on the selected tab")
            drawer.cursorID = tabs[0].id
            drawer.moveCursor(-1, tabs: tabs)
            #expect(drawer.cursorID == tabs[0].id, "← stops at the first tab")
            drawer.moveCursor(1, tabs: tabs)
            drawer.moveCursor(1, tabs: tabs)
            #expect(drawer.cursorID == tabs[1].id, "→ stops at the last tab")
            #expect(drawer.target?.id == tabs[1].id && rename.isEnabled(model) && close.isEnabled(model))

            rename.run(model)
            #expect(drawer.renamingID == tabs[1].id, "e and Rename Terminal… open the tab's field")
            drawer.renamingID = nil
            close.run(model)
            let asked = try #require(drawer.confirmClose, "a running terminal asks first")
            #expect(asked.id == tabs[1].id)
            await drawer.confirmCloseNow()
            #expect(drawer.confirmClose == nil)
            try await waitUntil("it stopped") { model.row("web/k")?.terminals.first { $0.id == asked.id }?.running == false }
            close.run(model)
            #expect(drawer.confirmClose == nil, "an ended tab closes without asking")
            try await waitUntil("gone from the strip") { !drawer.shownTabs.contains { $0.id == asked.id } }

            drawer.setStripFocused(false, tabs: [])
            #expect(drawer.target?.id == drawer.selectedID, "out of the strip: the selected tab")
            _ = try await api.call(SulkyMethods.terminalKill, TerminalID(id: tabs[0].id))
            try await waitUntil("the other ended") {
                let list = (try? await api.call(SulkyMethods.terminalList, WorkspaceRef(workspace: "web/k"))) ?? []
                return list.allSatisfy { !$0.running }
            }
        }
    }

    /// A subagent's files (WP3): `Subagent.paths` lists what its own calls
    /// named; opening one shows Files with the Agent lens filtered to them
    /// behind a chip, and clearing the chip shows what the agent saw.
    @MainActor
    @Test func aSubagentsFilesOpenFilteredInFiles() async throws {
        try await withApp { d, model, api in
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "sf"))
            try await waitUntil("ready") { model.row("web/sf")?.workspace.state == WorkspaceState.ready }
            try await startSession(api, workspace: "web/sf", prompt: "WRITE:own.md", create: false)
            try await waitUntil("idle") { model.row("web/sf")?.session?.state == SessionState.awaitingInput }
            model.view = .inbox
            model.selection = .entry("web/sf")
            try await waitUntil("shown") { model.session.session?.id == model.row("web/sf")?.session?.id && !model.session.loading }

            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/sf", text: "SUBAGENT READ:notes.md"))
            try await waitUntil("its files", timeout: 15) { model.session.subagents.first?.paths == ["notes.md"] }
            try await waitUntil("its run ends", timeout: 15) { model.session.subagents.first?.status == SubagentStatus.done }
            let a = try #require(model.session.subagents.first)
            #expect(a.paths == ["notes.md"], "the event's rows keep the paths: \(a.paths)")
            model.focusSubagent(a.id)
            let row = try #require(model.session.row)
            model.openSubagentFile("notes.md", subagent: a, row: row)
            let files = model.files
            #expect(model.filesSidebarOpen && files.lens == .agent && model.fileTabInFront)
            #expect(files.subagentFilter?.id == a.id && files.subagentFilter?.task == SubagentLane.task(of: a))
            // The lens shows that subagent's section alone.
            let filtered = files.agentGroups(editing: [], subagents: [])
            #expect(files.agentWho == .subagent(a.id) && filtered.map(\.id) == ["subagent " + a.id])
            #expect(filtered.flatMap { $0.rows.map(\.path) } == ["notes.md"], "only the subagent's files")
            #expect(files.agentCount == 1 && files.selected == FileTree.key(row.workspace.repos[0].path, "notes.md"))

            files.subagentFilter = nil
            await files.loadSeen()
            let all = files.agentGroups(editing: [], subagents: [])
            #expect(Set(all.flatMap { $0.rows.map(\.path) }) == Set(files.seen.map(\.path)))
            #expect(files.seen.contains { $0.path == "own.md" }, "\(files.seen.map(\.path))")
            // Another lens drops the filter.
            model.openSubagentFile("notes.md", subagent: a, row: row)
            files.lens = .all
            #expect(files.subagentFilter == nil)
        }
    }

    /// CardReply on the Board, through the actions its buttons and field
    /// call: Allow answers the approval where the card stands (only on the
    /// selected card); the finished turn then takes a one-line reply, which
    /// reaches the agent. z snoozes the selected card's entry, not another.
    @MainActor
    @Test func aCardAllowsAndReplies() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/o", prompt: "which one?")
            try await startSession(api, workspace: "web/q", prompt: "PERMIT")
            try await waitUntil("asks") { model.row("web/q")?.approvals.contains(where: \.isOpen) == true && model.entry("web/o") != nil }
            model.view = .board
            model.select(ref: "web/q")
            let row = try #require(model.row("web/q"))
            let entry = BoardCard.askEntry(row, inbox: model.inbox)
            #expect(CardReply.shows(row, entry: entry, selected: true))
            #expect(!CardReply.shows(row, entry: entry, selected: false), "hover offers no Allow")
            #expect(await CardReply.decide(model, row, Decision.allowOnce))
            try await waitUntil("allowed") { model.row("web/q")?.session?.lastSummary.contains("permission:") == true }
            #expect(model.selectedRow?.ref == "web/q", "the selection stays on the card")

            try await waitUntil("waits for a reply") {
                model.row("web/q").map { BoardCard.askEntry($0, inbox: model.inbox).map(PeekModel.canReply) == true } == true
            }
            let row2 = try #require(model.row("web/q"))
            let e = try #require(BoardCard.askEntry(row2, inbox: model.inbox))
            #expect(CardReply.approval(row2) == nil && CardReply.shows(row2, entry: e, selected: false), "a reply also on hover")
            #expect(!(await CardReply.decide(model, row2, Decision.allowOnce)), "nothing left to allow")
            #expect(await CardReply.send(model, e, "  one more line  "))
            try await waitUntil("the agent got it") { model.row("web/q")?.session?.lastSummary == "echo: one more line" }
            #expect(!(await CardReply.send(model, e, "   ")), "nothing to send")

            // z on the Board: the selected card's entry.
            try await waitUntil("the turn ended again") { model.entry("web/q").map { !$0.id.isEmpty && $0.review != nil } == true }
            let z = try #require(AppCommand.forKey("z", scopes: model.activeScopes.union([.main])))
            #expect(z.id == .snooze && z.isEnabled(model))
            let target = try #require(model.snoozeTarget)
            #expect(target.workspace == "web/q" && target.id == model.entry("web/q")?.id)
            let hour = try #require(model.snoozeChoices(target).first { $0.kind == .hour })
            await model.snooze(target, hour)
            try await waitUntil("snoozed") { model.entry("web/q")?.isSnoozed == true }
            #expect(model.entry("web/o")?.isSnoozed == false, "the other card stays")
        }
    }

    /// Project › Overview: Waiting (an approval, a question), Working (a
    /// turn that runs), Done (a finished turn, the main workspace).
    @MainActor
    @Test func theOverviewSortsCardsIntoColumns() async throws {
        var o = DaemonFixture.Options()
        // A setup that runs until the test lets it end (`go`), and one that
        // fails until fixed, then runs the same way.
        let wait = "while [ ! -f go ]; do sleep 0.1; done"
        var slow = DaemonFixture.Project.web
        slow.id = "slow"
        slow.repos = ["slow"]
        slow.setup = wait
        var bad = DaemonFixture.Project.web
        bad.id = "bad"
        bad.repos = ["bad"]
        bad.setup = "test -f fixed || { echo broken; exit 7; }; " + wait
        o.projects = [.web, slow, bad]
        try await withApp(o) { d, model, api in
            // Whatever fails below, the setups end (they wait for `go`);
            // the teardown ends any terminal left as well.
            defer {
                for ref in ["slow/s", "bad/f"] {
                    if let path = model.row(ref)?.workspace.path { try? d.write("go", "", in: path) }
                }
            }
            try await startSession(api, workspace: "web/p", prompt: "PERMIT")
            try await startSession(api, workspace: "web/q", prompt: "which one?")
            try await startSession(api, workspace: "web/h", prompt: "HANG")
            try await startSession(api, workspace: "web/r", prompt: "do it")
            try await startSession(api, workspace: "web/c", prompt: "CRASH")
            let off = try await startSession(api, workspace: "web/x", prompt: "hello")
            try await waitUntil("each in its state") {
                model.row("web/p")?.session?.state == SessionState.needsApproval && model.entry("web/q") != nil
                    && model.row("web/h")?.session?.state == SessionState.running && model.entry("web/r")?.review != nil
                    && model.row("web/c")?.session?.state == SessionState.error
                    && model.row("web/x")?.session?.state == SessionState.awaitingInput
            }
            _ = try await api.call(SulkyMethods.sessionHandoff, Target(session: off))
            try await waitUntil("handed off") { model.row("web/x")?.session?.state == SessionState.external }
            model.selection = .project("web")
            model.openProjectDetail()
            #expect(model.view == .board && model.narrowedProject?.id == "web")
            @MainActor func column(_ ref: String) -> ProjectDetail.Column? { model.row(ref).map { ProjectDetail.column($0, inbox: model.inbox) } }
            #expect(column("web/p") == .waiting && column("web/q") == .waiting)
            #expect(column("web/c") == .waiting, "a crash waits for you")
            #expect(column("web/h") == .working && column("web/x") == .working, "a handed-off session works in your terminal")
            #expect(column("web/r") == .done && column("web/main") == .done)
            AppCommand.command(.nextTab).run(model)
            #expect(model.view == .git && model.narrowedProject?.id == "web", "the next view keeps the scope")

            // The fixture's 100 ports hold ten workspace blocks: free two.
            for ref in ["web/r", "web/c"] {
                _ = try? await api.call(SulkyMethods.sessionStop, Target(workspace: ref))
                _ = try await api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: ref, force: true))
            }
            try await waitUntil("archived") { model.row("web/r") == nil && model.row("web/c") == nil }

            // Setting up, with a start held for it: Working.
            #expect(await model.createWorkspace(project: "slow", name: "s", start: SessionStartParams(prompt: "hello")))
            try await waitUntil("setting up") {
                model.row("slow/s")?.workspace.state == WorkspaceState.settingUp && model.row("slow/s")?.workspace.startPending == true
            }
            #expect(column("slow/s") == .working)
            // A failed setup waits, also with its start held; its rerun works.
            #expect(await model.createWorkspace(project: "bad", name: "f", start: SessionStartParams(prompt: "again")))
            try await waitUntil("the setup failed") { model.row("bad/f")?.workspace.state == WorkspaceState.error }
            #expect(model.row("bad/f")?.workspace.startPending == true)
            #expect(column("bad/f") == .waiting)
            let path = try #require(model.row("bad/f")?.workspace.path)
            try d.write("fixed", "", in: path)
            _ = try await api.call(SulkyMethods.workspaceSetup, WorkspaceRef(workspace: "bad/f"))
            try await waitUntil("the rerun") { model.row("bad/f")?.workspace.state == WorkspaceState.settingUp }
            #expect(column("bad/f") == .working)

            // Let both setups end: their sessions start and nothing lingers.
            for ref in ["slow/s", "bad/f"] { try d.write("go", "", in: try #require(model.row(ref)?.workspace.path)) }
            try await waitUntil("both started") {
                model.row("slow/s")?.session?.lastSummary == "echo: hello" && model.row("bad/f")?.session?.lastSummary == "echo: again"
            }
            _ = try await api.call(SulkyMethods.sessionCancel, Target(workspace: "web/h"))
        }
    }

    /// A branch that landed (merged into main, nothing left): the Done card
    /// offers to clean it up, and the archive sheet deletes the branch.
    @MainActor
    @Test func aLandedBranchIsCleanedUp() async throws {
        var o = DaemonFixture.Options()
        // The counts of what is left come with the git check.
        o.daemon["conflict_check"] = "200ms"
        try await withApp(o) { d, model, api in
            // A fresh worktree beside it: its branch is its base, which is
            // no work that landed (`own_commits`).
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "n"))
            try await startSession(api, workspace: "web/l", prompt: "WRITE:notes.md")
            try await waitUntil("the turn") { model.row("web/l")?.session?.lastSummary.contains("wrote notes.md") == true }
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/l", message: "notes"))
            _ = try await d.git(d.repo, "merge", "--ff-only", "sulky/l")
            _ = try await api.call(SulkyMethods.sessionStop, Target(workspace: "web/l"))
            var list: [Workspace] = []
            try await waitUntil("landed with nothing left") {
                list = (try? await api.call(SulkyMethods.workspaceList, WorkspaceListParams(project: "web", landed: true))) ?? []
                return list.first { $0.ref == "web/l" }.map { ProjectDetail.landed(list).contains($0.id) } == true
            }
            try await waitUntil("done") { model.row("web/l").map { ProjectDetail.column($0, inbox: model.inbox) } == .done }
            // The global Board and the sidebar know it from status (the git
            // check), without workspace.list and without the forge.
            try await waitUntil("the Board's card offers the clean-up") { model.row("web/l").map(BoardCard.cleansUp) == true }
            #expect(ProjectRollup.accessory(try #require(model.row("web/l"))) == String(localized: "landed"))
            #expect(model.row("web/n").map(BoardCard.cleansUp) == false, "a fresh worktree is offered nothing on the Board either")
            let fresh = try #require(list.first { $0.ref == "web/n" })
            #expect(fresh.repos.allSatisfy { $0.landed && !$0.ownCommits }, "the daemon: landed, nothing of its own")
            #expect(!ProjectDetail.landed(list).contains(fresh.id), "a fresh worktree is offered no clean-up")
            #expect(list.first { $0.ref == "web/l" }?.repos.contains { $0.ownCommits } == true)

            let archive = ArchiveModel(model: model, ref: "web/l")
            await archive.load()
            #expect(archive.deleteBranch, "Delete Branch checked when every branch landed")
            await archive.check()
            #expect(await archive.archive())
            try await waitUntil("gone") { model.row("web/l") == nil }
            #expect(try await d.git(d.repo, "branch", "--list", "sulky/l").isEmpty)
        }
    }

    /// The commit sheet's switch: off, the commit has no Assisted-by line;
    /// on in a project that turns the trailer off, it has one. Never a
    /// Co-Authored-By.
    @MainActor
    @Test func aCommitWithAndWithoutTheTrailer() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/m", prompt: "WRITE:a.md")
            try await waitUntil("the turn") { model.row("web/m")?.session?.lastSummary.contains("wrote a.md") == true }
            var commit = CommitModel(model: model, ref: "web/m")
            await commit.load()
            #expect(commit.trailers && commit.shownTrailers.contains { $0.hasPrefix("Assisted-by: ") })
            commit.trailers = false
            #expect(commit.shownTrailers.isEmpty)
            commit.message = "first"
            #expect(await commit.commit(push: false))
            let worktree = try #require(model.row("web/m")?.workspace.repos.first?.path)
            var log = try await d.git(worktree, "log", "-1", "--format=%B")
            #expect(!log.contains("Assisted-by") && !log.contains("Co-Authored-By"), "\(log)")

            _ = try await api.call(SulkyMethods.projectUpdate, ProjectUpdateParams(project: "web", commitTrailer: false))
            model.projectConfigs["web"] = nil
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/m", text: "WRITE:a.md"))
            try await waitUntil("changed again") { (model.row("web/m")?.workspace.repos.first?.changed ?? 0) > 0 }
            commit = CommitModel(model: model, ref: "web/m")
            await commit.load()
            #expect(!commit.trailers && !commit.projectTrailers, "the project's default")
            #expect(commit.shownTrailers.isEmpty)
            commit.trailers = true
            #expect(!commit.shownTrailers.isEmpty, "the dry run names the lines either way")
            commit.message = "second"
            #expect(await commit.commit(push: false))
            log = try await d.git(worktree, "log", "-1", "--format=%B")
            #expect(log.contains("Assisted-by: ") && !log.contains("Co-Authored-By"), "\(log)")
        }
    }

    /// Settings › Projects and New Project: `branching` and `commit_trailer`
    /// are written to config.toml (new removes the key); a project without
    /// git says so.
    @MainActor
    @Test func branchingAndTrailerAreSaved() async throws {
        try await withApp { d, model, api in
            let editor = ProjectEditor(model: model)
            editor.selected = "web"
            await editor.load(projects: model.projects)
            #expect(editor.config?.branching == "new" || editor.config?.branching == "")
            editor.setBranching("pick", "web")
            await editor.settle()
            #expect(editor.config?.branching == "pick")
            var toml = try String(contentsOfFile: d.home + "/config.toml", encoding: .utf8)
            #expect(toml.range(of: #"branching\s*=\s*["']pick["']"#, options: .regularExpression) != nil, "\(toml)")
            editor.update("commit_trailer", "web") { $0.commitTrailer = false }
            await editor.settle()
            #expect(editor.config?.commitTrailer == false)
            editor.setBranching("new", "web")
            await editor.settle()
            toml = try String(contentsOfFile: d.home + "/config.toml", encoding: .utf8)
            #expect(!toml.contains("branching"), "new is the default: no key")
            #expect(toml.range(of: #"commit_trailer\s*=\s*false"#, options: .regularExpression) != nil, "\(toml)")

            // New Project with both keys.
            let git = try await d.createRepo("shop")
            let (p, err) = await model.addProject(ProjectAddParams(id: "shop", harness: "fake", branching: "direct", commitTrailer: false,
                                                                   repos: [ProjectRepo(name: "shop", path: git)]))
            #expect(p != nil && err == nil)
            let shop = try await api.call(SulkyMethods.projectConfig, ProjectRef(project: "shop"))
            #expect(shop.branching == "direct" && !shop.commitTrailer && !shop.noGit)

            let plain = d.home + "/repos/notes"
            try FileManager.default.createDirectory(atPath: plain, withIntermediateDirectories: true)
            _ = await model.addProject(ProjectAddParams(id: "notes", harness: "fake", repos: [ProjectRepo(name: "notes", path: plain)]))
            let notes = try await api.call(SulkyMethods.projectConfig, ProjectRef(project: "notes"))
            #expect(notes.noGit)
        }
    }
}
