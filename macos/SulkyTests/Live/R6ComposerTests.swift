import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Exercise the composer against the daemon, including file references, shell
/// output, prompt history, folded pastes and queued prompts.
@Suite(.serialized)
struct R6ComposerTests {
    /// A fresh session is awaiting input before its first prompt has been
    /// sent, so the state alone does not say that turn is over: the next
    /// `session.prompt` would meet a running session. Selects the workspace
    /// and waits for the agent's echo of the first prompt, then for idle.
    @MainActor static func waitFirstTurnEnded(_ model: AppModel, _ ref: String, echo: String) async throws {
        model.select(ref: ref)
        try await waitUntil("the first turn of \(ref) ended") {
            model.session.row?.ref == ref && model.session.entries.contains { $0.text.contains(echo) }
                && model.session.session?.state == SessionState.awaitingInput
        }
    }

    /// `@not` lists notes.md; ↩ inserts it as a token; lines picked in
    /// Files (⌥↩) become a token with their range; the fake agent's ATTACH
    /// echo shows the link and the lines.
    @Test func referenceTokensGoAsLinks() async throws {
        try await withApp { d, model, api in
            try d.write("notes.md", "one\ntwo\nthree\n", in: d.repo)
            try await d.commit(in: d.repo, "notes")
            try await startSession(api, workspace: "web/c", prompt: "hello")
            try await waitUntil("idle") { model.row("web/c")?.session?.state == SessionState.awaitingInput }
            model.select(ref: "web/c")
            try await waitUntil("shown") { model.session.row?.ref == "web/c" && !model.session.isStale }
            let c = model.composer(for: "web/c")
            c.type("ATTACH look at @not")
            #expect(c.popover == .references)
            await c.loadReferences("not")
            let i = try #require(c.references.firstIndex { $0.name == "notes.md" })
            c.choose(i)
            await c.pick()
            #expect(c.popover == nil)
            #expect(c.tokens.count == 1 && c.plainText == "ATTACH look at @notes.md ")

            // Ask About Lines 2–3 in Files: the reference becomes a token.
            model.pendingReference = FileReference(repo: "", path: "notes.md", from: 2, to: 3)
            c.prefill(text: "and @notes.md:2-3", attach: nil)
            #expect(model.pendingReference == nil)
            #expect(c.tokens.map(\.label) == ["@notes.md", "@notes.md:2-3"])
            #expect(c.promptAttachments.last?.range == AttachmentRange(from: 2, to: 3))

            #expect(await c.send())
            #expect(c.text.isEmpty && c.tokens.isEmpty)
            try await waitUntil("the echo names both") {
                model.session.entries.contains { $0.kind == "message" && $0.text.contains("link:notes.md") && $0.text.contains("#L2-L3") }
            }
            // Sent as written, with the labels.
            #expect(model.session.entries.contains { $0.kind == "prompt" && $0.text == "ATTACH look at @notes.md and @notes.md:2-3" })
        }
    }

    /// `!echo …` runs in a daemon terminal of its own, named after the
    /// command (`terminal.open {name, command}`); the chip takes the exit
    /// code from the terminal's end. A second run of the same command
    /// while the first chip waits gets `echo-2`. Both outputs go with the
    /// next prompt as the terminals' last lines (ATTACH echoes the
    /// embedded resources).
    @Test func shellRunAttachesItsOutput() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("idle") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            model.select(ref: "web/a")
            try await waitUntil("shown") { model.session.row?.ref == "web/a" && !model.session.isStale }
            let c = model.composer(for: "web/a")
            c.setDraft("!echo shell-said-hi")
            #expect(c.mode == .shell)
            await c.submit()
            #expect(c.text.isEmpty)
            try await waitUntil("the run ended", timeout: 20) { c.runs.first.map { !$0.running } == true }
            let run = try #require(c.runs.first)
            #expect(run.terminalName == "echo", "named after the command: \(run.terminal)")
            #expect(run.exitCode == 0 && run.lines >= 1)
            #expect(run.tail.contains("shell-said-hi"))
            #expect(ComposerChips.how(run).hasPrefix("exit 0"))

            c.setDraft("!echo bye-for-now; exit 4")
            await c.submit()
            try await waitUntil("the second run ended", timeout: 20) { c.runs.count == 2 && !c.runs[1].running }
            let second = c.runs[1]
            #expect(second.terminalName == "echo-2", "the first chip still points at echo: \(second.terminal)")
            #expect(second.exitCode == 4 && second.tail.contains("bye-for-now"))
            #expect(ComposerChips.how(second).hasPrefix("exit 4"))
            let drawer = model.terminalDrawer
            try await waitUntil("the drawer has both tabs") {
                drawer.isOpen && drawer.terminals.contains { $0.name == "echo" } && drawer.terminals.contains { $0.name == "echo-2" && $0.exitCode == 4 }
            }
            #expect(drawer.selectedID == second.terminal)

            c.setDraft("ATTACH what did it say")
            #expect(await c.send())
            #expect(c.runs.isEmpty)
            try await waitUntil("the output went along") {
                model.session.entries.contains {
                    $0.kind == "message" && $0.text.contains("resource:") && $0.text.contains("shell-said-hi") && $0.text.contains("bye-for-now")
                }
            }
            drawer.stop()
        }
    }

    /// ↑ walks this session's prompts and ↓ comes back; ⌃R lists the
    /// project's prompts with this session's first, a query narrows them,
    /// ↩ puts the whole prompt in the field. A long paste folds and goes
    /// in full.
    @Test func historySearchAndPaste() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "first prompt")
            try await Self.waitFirstTurnEnded(model, "web/a", echo: "echo: first prompt")
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "second prompt"))
            try await waitUntil("the second turn ended") {
                model.session.entries.contains { $0.text.contains("echo: second prompt") }
                    && model.session.session?.state == SessionState.awaitingInput
            }
            try await startSession(api, workspace: "web/b", prompt: "third from b")
            // ⌃R searches once when it opens: b's prompt must be in the
            // search index by then (its start returns before it is sent).
            try await waitUntil("b's prompt recorded") {
                let r = try await api.call(SulkyMethods.sessionSearch, SessionSearchParams(query: "third", project: "web", limit: 5, kinds: ["prompt"]))
                return r.hits.contains { $0.snippet.contains("third from b") }
            }
            model.select(ref: "web/a")
            try await waitUntil("both prompts shown") {
                model.session.row?.ref == "web/a" && model.session.entries.filter { $0.kind == "prompt" }.count == 2
                    && model.session.session?.state == SessionState.awaitingInput
            }
            let c = model.composer(for: "web/a")
            #expect(c.up() && c.text == "second prompt")
            #expect(c.up() && c.text == "first prompt")
            #expect(c.down() && c.text == "second prompt")
            #expect(c.down() && c.text.isEmpty)
            #expect(model.settings.composerHintUses["↑"] == 2)

            c.searchPrompts()
            #expect(c.popover == .history)
            try await waitUntil("prompts of the project") {
                c.search.hits.count >= 3 && c.search.hits.contains { !$0.mine && $0.snippet.contains("third from b") }
            }
            #expect(c.search.hits.first?.mine == true)
            // This session's prompts say their turn.
            #expect(c.search.mine.map(\.turn) == [2, 1])
            #expect(HistoryList.meta(c.search.mine[0]).hasPrefix(String(localized: "turn \(2) · \(clockTime(unixSeconds: c.search.mine[0].ts / 1000))")))
            c.searchType("third")
            try await waitUntil("narrowed") { c.search.hits.count == 1 }
            await c.pick()
            #expect(c.popover == nil && c.text == "third from b")

            c.setDraft("ATTACH see the log")
            let log = (1...20).map { "log line \($0)" }.joined(separator: "\n")
            #expect(PasteFold.folds(log))
            c.addPaste(log)
            #expect(c.pastes.first?.lines == 20)
            #expect(await c.send())
            try await waitUntil("sent in full") {
                model.session.entries.contains { $0.kind == "prompt" && $0.text.hasPrefix("ATTACH see the log\n\nlog line 1\n") && $0.text.hasSuffix("log line 20") }
            }
        }
    }

    /// Three prompts queue during a turn (“Queue as 4” next); dragging the
    /// last before the first reorders them; ↑ on an empty field takes the
    /// last to edit and ↩ puts it back at its place; ✕ removes one; they go
    /// out in the new order.
    @Test func queueOfThreeReorderedAndEdited() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "HANG")
            try await waitUntil("running") { model.row("web/a")?.session?.state == SessionState.running }
            model.select(ref: "web/a")
            try await waitUntil("the turn runs") { model.session.turnRunning }
            let c = model.composer(for: "web/a")
            for t in ["one", "two", "three"] {
                c.setDraft(t)
                await c.submit()
                try await waitUntil("queued \(t)") { model.session.queued.last?.text == t }
            }
            #expect(model.session.queued.map(\.text) == ["one", "two", "three"])
            #expect(String(localized: QueueList.sendTitle(waiting: model.session.queued.count)) == String(localized: "Queue as \(4)"))

            let q = model.session.queued
            #expect(await model.session.requeue(id: q[2].id, before: q[0].id))
            try await waitUntil("reordered") { model.session.queued.map(\.text) == ["three", "one", "two"] }

            #expect(c.up())
            #expect(c.editingQueued == q[1].id && c.text == "two")
            c.setDraft("two, edited")
            await c.submit()
            #expect(c.editingQueued == nil && c.text.isEmpty)
            try await waitUntil("edited in place") { model.session.queued.map(\.text) == ["three", "one", "two, edited"] }

            await model.session.unqueue(id: q[0].id)
            try await waitUntil("removed") { model.session.queued.map(\.text) == ["three", "two, edited"] }

            await model.session.cancelTurn()
            try await waitUntil("out in order") {
                let texts = model.session.entries.filter { $0.kind == "message" }.map(\.text)
                guard let a = texts.firstIndex(of: "echo: three"), let b = texts.firstIndex(of: "echo: two, edited") else { return false }
                return a < b && !texts.contains("echo: one")
            }
        }
    }

    /// A stalled turn (board 410): ↩ does not queue behind it but stops it
    /// and sends at once, as ⌘↩ does; nothing is left in the queue and the
    /// agent answers the nudge.
    @Test func stalledTurnReturnStopsAndSends() async throws {
        var o = DaemonFixture.Options()
        o.daemon["stalled_after"] = "1s"
        try await withApp(o) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "HANG")
            try await waitUntil("stalled") { model.row("web/a")?.session?.state == SessionState.stalled }
            model.select(ref: "web/a")
            try await waitUntil("shown stalled") { model.session.row?.ref == "web/a" && model.session.stalled }
            let c = model.composer(for: "web/a")
            c.setDraft("go on")
            await c.submit()
            #expect(c.text.isEmpty, "sent, not kept")
            #expect(model.session.queued.isEmpty, "nothing queued behind the stalled turn")
            try await waitUntil("the agent answers the nudge") {
                model.session.entries.contains { $0.kind == "message" && $0.text == "echo: go on" }
            }
            try await waitUntil("its turn ends") { model.session.session?.state == SessionState.awaitingInput }
            #expect(!model.session.stalled)
        }
    }

    /// Rewind to before turn 2 with the files: the fake agent forks at the
    /// turn (method fork), the file turn 2 wrote is gone, the files as they
    /// were stay in a new workspace, the prompt of turn 2 is back in the
    /// composer and the selection shows the new session.
    @Test func rewindForksAndRestoresFiles() async throws {
        try await withApp { d, model, api in
            let first = try await startSession(api, workspace: "web/a", prompt: "first")
            try await Self.waitFirstTurnEnded(model, "web/a", echo: "echo: first")
            let path = try #require(R4cDiffTests.repoPath(model, "web/a", "web"))
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "WRITE:notes.md"))
            try await waitUntil("written") {
                FileManager.default.fileExists(atPath: path + "/notes.md") && model.row("web/a")?.session?.state == SessionState.awaitingInput
            }
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "WRITE:more.md"))
            model.select(ref: "web/a")
            try await waitUntil("three turns") { model.session.history.count == 3 && model.session.session?.state == SessionState.awaitingInput }
            // The turn rows (context history) and the transcript's prompts arrive apart.
            try await waitUntil("the prompts in the transcript") { model.session.entries.filter { $0.kind == "prompt" }.count == 3 }

            // The first turn too: its files were saved before its prompt.
            try await waitUntil("before the first turn") { model.session.rewindTurns.map(\.number) == [3, 2, 1] }
            let turns = model.session.rewindTurns
            #expect(turns.map(\.first) == [false, false, true])
            let t = turns[1]
            #expect(t.prompt == "WRITE:notes.md")
            // Each row counts the files its own turn wrote, not
            // those of the later turns too; Both puts back both.
            #expect(turns.map(\.files) == [1, 1, 0])
            #expect(t.restores == 2)
            #expect(RewindSheet.facts(t) == String(localized: "turn \(2) · \(1) files"))
            #expect(AppCommand.command(.rewind).isEnabled(model))
            await model.session.rewind(to: t, conversation: true, files: true)
            #expect(model.result?.text.hasPrefix("rewound to after turn 1") == true)
            #expect(model.result?.text.contains("files back as after turn 1") == true)
            #expect(!FileManager.default.fileExists(atPath: path + "/notes.md"))
            #expect(!FileManager.default.fileExists(atPath: path + "/more.md"))
            #expect(model.composer(for: "web/a").text == "WRITE:notes.md")
            try await waitUntil("the new session shows") { model.session.session.map { $0.id != first && $0.forkedFrom == first } == true }
            try await waitUntil("the files as they were in their own workspace") { model.row("web/a-before-rewind") != nil }
        }
    }

    /// Rewind to before turn 1 with the files: no conversation to fork, so
    /// a new run (no forked_from); the file turn 1 wrote is gone, the files
    /// as they were stay in a new workspace, turn 1's prompt is back in the
    /// composer.
    @Test func rewindBeforeTheFirstTurn() async throws {
        try await withApp { d, model, api in
            let first = try await startSession(api, workspace: "web/a", prompt: "WRITE:notes.md")
            // The row (and its repo path) reaches the model with the feed,
            // after the start returns.
            try await waitUntil("the row's repo") { R4cDiffTests.repoPath(model, "web/a", "web") != nil }
            let path = try #require(R4cDiffTests.repoPath(model, "web/a", "web"))
            try await waitUntil("written") {
                FileManager.default.fileExists(atPath: path + "/notes.md") && model.row("web/a")?.session?.state == SessionState.awaitingInput
            }
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "second"))
            model.select(ref: "web/a")
            try await waitUntil("two turns") { model.session.history.count == 2 && model.session.session?.state == SessionState.awaitingInput }
            try await waitUntil("the prompts in the transcript") { model.session.entries.filter { $0.kind == "prompt" }.count == 2 }
            try await waitUntil("before the first turn") { model.session.rewindTurns.last?.first == true }
            let t = try #require(model.session.rewindTurns.last)
            #expect(t.number == 1 && t.prompt == "WRITE:notes.md" && t.afterTurn == 0 && t.restores == 1)
            await model.session.rewind(to: t, conversation: true, files: true)
            #expect(model.result?.text.hasPrefix("a new run, as before turn 1") == true)
            #expect(model.result?.text.contains("files back as before turn 1") == true)
            #expect(!FileManager.default.fileExists(atPath: path + "/notes.md"))
            #expect(model.composer(for: "web/a").text == "WRITE:notes.md")
            try await waitUntil("the new session shows") { model.session.session.map { $0.id != first && $0.forkedFrom.isEmpty } == true }
            try await waitUntil("the files as they were in their own workspace") { model.row("web/a-before-rewind") != nil }
        }
    }

    /// A harness without fork: a new session with the transcript, and the
    /// result line says so.
    @Test func rewindWithoutForkSaysTranscript() async throws {
        var o = DaemonFixture.Options()
        o.harnessEnv["FAKE_NOFORK"] = "1"
        try await withApp(o) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "first")
            try await Self.waitFirstTurnEnded(model, "web/a", echo: "echo: first")
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "second"))
            try await waitUntil("two turns") { model.session.history.count == 2 && model.session.session?.state == SessionState.awaitingInput }
            try await waitUntil("the prompts in the transcript") { model.session.entries.filter { $0.kind == "prompt" }.count == 2 }
            let t = try #require(model.session.rewindTurns.first)
            #expect(t.number == 2 && t.prompt == "second")
            await model.session.rewind(to: t, conversation: true, files: false)
            #expect(model.result?.text.hasPrefix("no fork: a new run with the transcript") == true)
            #expect(model.composer(for: "web/a").text == "second")
        }
    }
    /// ⌥⌘O: the transcript comes with each tool call's output, the tool
    /// line shows it; off again, the entries come without it.
    @Test func toolOutputExpands() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "TOOLOUT:3")
            try await waitUntil("idle") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            model.select(ref: "web/a")
            try await waitUntil("the tool line") { model.session.entries.contains { $0.kind == "tool_call" && $0.toolCallId == "o1" } }
            #expect(model.session.entries.first { $0.toolCallId == "o1" }?.output == "", "not asked for")
            AppCommand.command(.expandToolOutput).run(model)
            #expect(model.session.expandToolOutput)
            try await waitUntil("the output") { model.session.entries.first { $0.toolCallId == "o1" }?.output == "out 1\nout 2\nout 3" }
            AppCommand.command(.expandToolOutput).run(model)
            try await waitUntil("without it again") { model.session.entries.first { $0.toolCallId == "o1" }?.output == "" }
        }
    }

    /// `@` rows of changed files say “+N −M” (FileEntry.added, .deleted).
    @Test func referenceRowsCountLines() async throws {
        try await withApp { d, model, api in
            try d.write("notes.md", "one\ntwo\nthree\n", in: d.repo)
            try await d.commit(in: d.repo, "notes")
            try await startSession(api, workspace: "web/c", prompt: "hello")
            try await waitUntil("idle") { model.row("web/c")?.session?.state == SessionState.awaitingInput }
            let path = try #require(R4cDiffTests.repoPath(model, "web/c", "web"))
            try d.write("notes.md", "one\n2\nthree\nfour\n", in: path)
            model.select(ref: "web/c")
            try await waitUntil("shown") { model.session.row?.ref == "web/c" && !model.session.isStale }
            let c = model.composer(for: "web/c")
            c.type("look at @not")
            try await waitUntil("the row counts its lines") {
                await c.loadReferences("not")
                return c.references.first { $0.name == "notes.md" }.map { $0.added == 2 && $0.deleted == 1 } == true
            }
            #expect(c.references.first { $0.name == "notes.md" }?.detail == "M")
        }
    }

    /// Plan mode's plan (PLANEXIT): `Session.plan_markdown` once the agent
    /// asks to leave plan mode, kept after the approval; PlanList takes
    /// its first heading as the title.
    @Test func markdownPlanPins() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PLANEXIT")
            try await waitUntil("web/a asks") { model.row("web/a")?.session?.state == SessionState.needsApproval }
            model.select(ref: "web/a")
            try await waitUntil("the markdown plan") { model.session.session?.planMarkdown.hasPrefix("# Write hi.txt") == true }
            let s = try #require(model.session.session)
            // The plan is read (chip, transcript row) until a newer one replaces it; it is never pinned.
            #expect(PlanReader.plan(of: s) != nil && !PlanList.shows(s, turnRunning: true) && !PlanList.shows(s, turnRunning: false))
            #expect(PlanList.outline(s.planMarkdown).title == "Write hi.txt" && PlanList.outline(s.planMarkdown).rest.count == 2)
            // The approval comes with the session's approvals, which may
            // land after its plan.
            try await waitUntil("the plan's approval") { model.planApproval != nil }
            let a = try #require(model.planApproval)
            await model.decide(a, decision: Decision.allowOnce, optionID: "exit-plan-default")
            try await waitUntil("approved") { model.session.entries.contains { $0.kind == "message" && $0.text.contains("plan approved") } }
            #expect(model.session.session?.planMarkdown.hasPrefix("# Write hi.txt") == true)
        }
    }

    /// New Project with a stop (`project.add {stop}`): written as the
    /// project's stop; edits refused together with approvals = "ask".
    @Test func newProjectWithStop() async throws {
        var o = DaemonFixture.Options()
        o.harnessExtra = R2SessionTests.stopsHarness
        try await withApp(o) { d, model, api in
            let repo = d.home + "/extra"
            try FileManager.default.createDirectory(atPath: repo, withIntermediateDirectories: true)
            let params = ProjectAddParams(id: "extra", harness: "fake", stop: StopID.plan, repos: [ProjectRepo(name: "extra", path: repo)])
            let (p, refused) = await model.addProject(params)
            #expect(refused == nil && p?.id == "extra")
            let config = try await api.call(SulkyMethods.projectConfig, ProjectRef(project: "extra"))
            #expect(config.defaultStop == StopID.plan)
            let guarded = ProjectAddParams(id: "guarded", harness: "fake", stop: StopID.edits, approvals: "ask", repos: [ProjectRepo(name: "extra", path: repo)])
            let (_, refusal) = await model.addProject(guarded)
            #expect(refusal?.contains("answers permission requests itself") == true)
        }
    }

    /// ⇧⇥: the mode button keeps its stops while
    /// `session.configure` runs and while a session's options load again
    /// after a switch, so it never disappears and the status line never
    /// moves; the ring shows once for 1.5 s, not again when another
    /// session is shown.
    @Test func stopsStayWhileConfiguring() async throws {
        var o = DaemonFixture.Options()
        o.harnessExtra = R2SessionTests.stopsHarness
        try await withApp(o) { d, model, api in
            for ref in ["web/m", "web/n"] {
                try await startSession(api, workspace: ref, prompt: "hello")
                try await waitUntil("\(ref) idle") { model.row(ref)?.session?.state == SessionState.awaitingInput }
            }
            model.select(ref: "web/m")
            let s = model.session
            try await waitUntil("the stops") { s.stops.count == 4 && s.options?.stop == StopID.auto }
            #expect(!s.ringShown)

            /// The stops the button has, sampled while `change` runs.
            @MainActor func stopsDuring(_ change: () async throws -> Void) async throws -> [Int] {
                let watch = Task { @MainActor in
                    var counts: [Int] = []
                    while !Task.isCancelled {
                        counts.append(s.stops.count)
                        try? await Task.sleep(for: .milliseconds(5))
                    }
                    return counts
                }
                try await change()
                watch.cancel()
                return await watch.value
            }

            // From the menu: no ring, the stops stay.
            var counts = try await stopsDuring { await s.setStop(StopID.plan) }
            #expect(s.options?.stop == StopID.plan)
            #expect(!counts.isEmpty && counts.allSatisfy { $0 == 4 }, "stops while configuring: \(counts)")
            #expect(!s.ringShown, "the menu shows no ring")

            // ⇧⇥: the ring, the stops stay, the ring goes after 1.5 s.
            model.composerFocused = true
            counts = try await stopsDuring {
                AppCommand.command(.nextStop).run(model)
                #expect(s.ringShown)
                try await waitUntil("stop ask") { s.options?.stop == StopID.ask && s.pendingStop == nil }
            }
            #expect(counts.allSatisfy { $0 == 4 }, "stops while ⇧⇥ configures: \(counts)")
            try await waitUntil("the ring fades", timeout: 4) { !s.ringShown }

            // Another session of the same project and harness: its stop and
            // the stops at once, before its options arrive; no ring.
            AppCommand.command(.nextStop).run(model)
            #expect(s.ringShown)
            model.select(ref: "web/n")
            #expect(s.session?.id == model.row("web/n")?.session?.id)
            #expect(s.buttonStops.count == 4, "the button keeps its place while the options load")
            #expect(s.options == nil || s.stops.count == 4, "only the session's own stops cycle")
            #expect(s.currentStop == StopID.auto, "the session's own stop")
            #expect(!s.ringShown, "the ring stays with the switch it showed")
            try await waitUntil("its options") { s.options?.sessionId == model.row("web/n")?.session?.id }
            #expect(s.stops.count == 4 && s.currentStop == StopID.auto)
            // The ⇧⇥ before the switch moved web/m, never the session shown after it.
            try await waitUntil("web/m in edits") { model.row("web/m")?.session?.stop == StopID.edits }
            #expect(model.row("web/n")?.session?.stop == StopID.auto)
            #expect(s.options?.stop == StopID.auto && s.pendingStop == nil)
        }
    }

    /// A project that asks (approvals = "ask"): another session's unlocked
    /// Edits never lets ⇧⇥ reach a locked stop after a switch, and a stop
    /// that needs a yes, answered after a switch, still asks and names its
    /// workspace.
    @Test func guardedStopsAcrossASwitch() async throws {
        var o = DaemonFixture.Options()
        o.harnessExtra = R2SessionTests.stopsHarness
        o.projects = [.web, DaemonFixture.Project(id: "infra", approvals: "ask", repos: ["infra"])]
        try await withApp(o) { d, model, api in
            for ref in ["infra/g1", "infra/g2"] {
                try await startSession(api, workspace: ref, prompt: "hello")
                try await waitUntil("\(ref) idle") { model.row(ref)?.session?.state == SessionState.awaitingInput }
            }
            // Titles of their own, so the question below can only name g2.
            try await retitle(api, model, "infra/g1", "First guard")
            try await retitle(api, model, "infra/g2", "Second guard")
            let s = model.session
            // g1 in Edits, confirmed: Edits is its current stop, so not locked there.
            model.select(ref: "infra/g1")
            try await waitUntil("g1's stops") { s.options?.sessionId == model.row("infra/g1")?.session?.id && s.stops.count == 4 }
            await s.setStop(StopID.edits)
            let yes = try #require(model.pendingConfirm)
            model.pendingConfirm = nil
            await yes.resend()
            try await waitUntil("g1 in edits") { s.options?.stop == StopID.edits }
            #expect(s.stops.first { $0.id == StopID.edits }?.locked == false)

            // g2 in Ask: until its own options arrive, nothing cycles.
            model.composerFocused = true
            model.select(ref: "infra/g2")
            #expect(s.buttonStops.count == 4, "the button keeps its place")
            #expect(s.options != nil || (s.stops.isEmpty && !s.canCycleStop()), "no ⇧⇥ from g1's locks")
            try await waitUntil("g2's options") { s.options?.sessionId == model.row("infra/g2")?.session?.id }
            #expect(s.currentStop == StopID.ask)
            #expect(s.stops.filter(\.locked).map(\.id) == [StopID.edits, StopID.auto])
            AppCommand.command(.nextStop).run(model)
            #expect(s.currentStop == StopID.plan, "⇧⇥ skips the locked stops")
            try await waitUntil("g2 in plan") { s.options?.stop == StopID.plan && s.pendingStop == nil }
            #expect(model.pendingConfirm == nil)

            // Edits for g2, refused (−32010) after g1 is shown again: the
            // question stays and names g2; the yes changes g2, not g1.
            let target = s.session
            let place = s.row
            model.select(ref: "infra/g1")
            await s.setStop(StopID.edits, in: target, row: place)
            let ask = try #require(model.pendingConfirm, "the question did not vanish")
            #expect(ask.title == String(localized: "Stop asking in \("Second guard")?"), "names g2, not g1")
            model.pendingConfirm = nil
            await ask.resend()
            try await waitUntil("g2 in edits") { model.row("infra/g2")?.session?.stop == StopID.edits }
            #expect(s.session?.id == model.row("infra/g1")?.session?.id && s.options?.stop == StopID.edits && s.pendingStop == nil)
        }
    }

    /// Deny with Reason… on an empty field waits for a reason; the first Esc
    /// only leaves that wait (hint gone, the approval and its turn stay, and
    /// it does not count toward Esc Esc). The next Esc interrupts as before.
    @Test func escLeavesTheDenyReasonBeforeItCancelsTheTurn() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            model.select(ref: "web/a")
            try await waitUntil("the approval") { !model.session.openApprovals.isEmpty && !model.session.isStale }
            let c = model.composer(for: "web/a")
            #expect(model.session.turnRunning, "an open approval counts as a running turn")
            c.askForDenyReason()
            #expect(c.awaitingDenyReason)
            #expect(model.result?.ok == false && model.result?.text.contains("write the reason below") == true)

            #expect(c.escape(), "the Esc is taken")
            #expect(!c.awaitingDenyReason && model.result == nil, "the wait and its hint are gone")
            try await Task.sleep(for: .milliseconds(600))
            #expect(!model.session.openApprovals.isEmpty && model.session.turnRunning, "the turn was not cancelled")

            // Not the first of an Esc Esc: this one interrupts, no Rewind.
            #expect(c.escape())
            #expect(!model.session.showRewind)
            try await waitUntil("the turn was cancelled") { model.session.openApprovals.isEmpty }
        }
    }
}
