import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The window's session side – selection, the
/// context popover, deny with reason, send at reset, setup, dev server and
/// the offline state – as the models see it.
@Suite(.serialized)
struct R2SessionTests {
    /// A click or ↩ on a project row opens the folder: main's view in the
    /// Inbox, the selection staying on the project row; the project's Board
    /// is Narrow to Project, ⌘↓ (Go menu and the project menu).
    @Test func projectRowOpensTheFolder() async throws {
        try await withApp { d, model, api in
            model.view = .board
            model.openFolder(of: "web")
            #expect(model.view == .inbox && model.selection == .project("web") && model.selectedRef == "web/main")
            #expect(model.projectRowSelected("web") && !model.folderHasConversation("web"), "a fresh folder has no row of its own")
            let detail = try #require(AppCommand.all.first { $0.id == .projectDetail })
            #expect(detail.isEnabled(model), "⌘↓ narrows while the project row is selected")
            detail.run(model)
            #expect(model.view == .board && model.scope == "web")
        }
    }

    /// A project picked in the sidebar narrows (Narrow to Project): from the
    /// Inbox its Board shows; ⌘[ goes back to the Inbox.
    @Test func projectSelectionAndBack() async throws {
        try await withApp { d, model, api in
            model.view = .inbox
            model.selection = .project("web")
            #expect(model.selectedRef == "web/main")
            let back = try #require(AppCommand.all.first { $0.id == .back })
            let steps = model.backStack.count
            model.openProjectDetail()
            #expect(model.view == .board && model.scope == "web")
            #expect(back.isEnabled(model) && model.backStack.count == steps + 1)
            back.run(model)
            #expect(model.view == .inbox)
            #expect(model.backStack.count == steps)
        }
    }

    /// Approve Plan's options take the single keys 1–4 while the plan waits
    /// in the shown session: 4 is the fourth in the card's order, “No, keep
    /// planning”.
    @Test func planOptionsOnNumberKeys() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PLANEXIT")
            try await waitUntil("web/a asks") { model.row("web/a")?.session?.state == SessionState.needsApproval }
            model.select(ref: "web/a")
            try await waitUntil("the plan in the shown session") { model.planApproval != nil }
            #expect(model.activeScopes.contains(.planCard) && !model.activeScopes.contains(.approvalCard))
            let four = try #require(AppCommand.forKey("4", scopes: model.activeScopes))
            #expect(four.id == .planOption4 && four.isEnabled(model))
            four.run(model)
            try await waitUntil("the plan kept") { model.session.entries.contains { $0.kind == "message" && $0.text.contains("plan kept") } }
            #expect(model.planApproval == nil)
        }
    }

    /// The fake agent's modes as the four stops, like Claude's.
    static let stopsHarness = #"stops = { plan = ["plan"], ask = ["default"], edits = ["acceptEdits"], auto = ["auto"] }"# + "\nask_mode = \"default\""

    /// Runs Next Mode (⇧⇥) or Previous Mode (⌥⇧⇥) as the composer's key
    /// would and waits until the daemon reports `want`.
    @MainActor private func press(_ id: CommandID, _ model: AppModel, expect want: String) async throws {
        let c = AppCommand.command(id)
        #expect(model.activeScopes.contains(c.scope) && c.isEnabled(model))
        let token = model.session.ringToken
        c.run(model)
        #expect(model.session.ringToken == token + 1, "the ring shows")
        #expect(model.session.currentStop == want, "the ring shows the stop at once")
        try await waitUntil("stop \(want)") { model.session.options?.stop == want && model.session.pendingStop == nil }
    }

    /// Waits until the session shown is `ref`'s and its four stops loaded.
    /// On CI's runner the shown session's snapshot did not arrive at times:
    /// a timeout says which part was missing and how the feed did.
    @MainActor private func waitForStops(_ ref: String, _ model: AppModel) async throws {
        do {
            try await waitUntil("\(ref)'s stops") { model.session.session?.id == model.row(ref)?.session?.id && model.session.stops.count == 4 }
        } catch {
            let s = model.session
            Issue.record("""
                \(ref): shown \(s.session?.id ?? "-") (\(s.session?.state ?? "-"), active \(s.session?.isActive ?? false)), \
                row \(model.row(ref)?.session?.id ?? "-"), options \(s.options == nil ? "not loaded" : "\(s.options?.stops.count ?? 0) stops"), \
                loading \(s.loading), stale \(s.isStale), feed \(s.feedState.isEmpty ? "-" : s.feedState), \
                markdown batches \(MarkdownMemo.batchStats), \(ProcessInfo.processInfo.activeProcessorCount) cores
                """)
            throw error
        }
    }

    /// ⇧⇥ cycles the ring and the daemon follows (`session.options.stop`);
    /// ⌥⇧⇥ goes back. In a project that asks, ⇧⇥ skips the locked Edits
    /// and Auto; the menu's Edits is refused (−32010), confirmed, then set.
    @Test func stopsCycleAndGuard() async throws {
        var o = DaemonFixture.Options()
        o.harnessExtra = Self.stopsHarness
        o.projects = [.web, DaemonFixture.Project(id: "infra", approvals: "ask", repos: ["infra"])]
        try await withApp(o) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            // Awaiting input alone can be the moment after the handshake,
            // before the first turn: wait for its answer too.
            try await waitUntil("web/a done") { model.row("web/a")?.session?.lastSummary == "echo: hello" && model.row("web/a")?.session?.state == SessionState.awaitingInput }
            model.select(ref: "web/a")
            try await waitForStops("web/a", model)
            // The fake agent starts in auto, like Claude's adapter.
            #expect(model.session.currentStop == StopID.auto)
            #expect(model.session.stops.allSatisfy { $0.available && !$0.locked })
            model.composerFocused = true
            for want in [StopID.plan, StopID.ask, StopID.edits, StopID.auto] {
                try await press(.nextStop, model, expect: want)
            }
            try await press(.previousStop, model, expect: StopID.edits)
            try await waitUntil("the row's session has the stop") { model.row("web/a")?.session?.stop == StopID.edits }
            #expect(model.session.agentSwitch == nil, "your own changes are not the agent's")
            // Another client (`sulky s set --stop ask`): still not the agent's.
            _ = try await api.call(SulkyMethods.sessionConfigure, SessionConfigureParams(workspace: "web/a", stop: StopID.ask))
            try await waitUntil("the other client's stop") { model.session.options?.stop == StopID.ask }
            #expect(model.session.agentSwitch == nil, "a switch from another client is not the agent's")

            // Guarded: starts in Ask, Edits and Auto locked.
            try await startSession(api, workspace: "infra/g", prompt: "hello")
            try await waitUntil("infra/g done") { model.row("infra/g")?.session?.lastSummary == "echo: hello" && model.row("infra/g")?.session?.state == SessionState.awaitingInput }
            try await retitle(api, model, "infra/g", "Guarded rollout")
            model.select(ref: "infra/g")
            try await waitForStops("infra/g", model)
            #expect(model.session.currentStop == StopID.ask)
            #expect(model.session.stops.filter(\.locked).map(\.id) == [StopID.edits, StopID.auto])
            try await press(.nextStop, model, expect: StopID.plan)
            try await press(.nextStop, model, expect: StopID.ask)
            // The menu still offers Edits: it asks first.
            await model.session.setStop(StopID.edits)
            let confirm = try #require(model.pendingConfirm)
            #expect(confirm.title == String(localized: "Stop asking in \("Guarded rollout")?"), "the workspace by its title")
            #expect(model.session.options?.stop == StopID.ask)
            model.pendingConfirm = nil
            await confirm.resend()
            try await waitUntil("stop edits after the yes") { model.session.options?.stop == StopID.edits }
            // Auto stays locked: ⇧⇥ goes on to Plan.
            try await press(.nextStop, model, expect: StopID.plan)
        }
    }

    /// The agent leaves Plan by itself after you approve the plan: the foot
    /// line says so, and the next prompt dismisses it.
    @Test func agentSwitchAfterPlanApproval() async throws {
        var o = DaemonFixture.Options()
        o.harnessExtra = Self.stopsHarness
        try await withApp(o) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("web/a done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            model.select(ref: "web/a")
            try await waitForStops("web/a", model)
            await model.session.setStop(StopID.plan)
            #expect(model.session.options?.stop == StopID.plan)
            #expect(await model.session.send("PLANEXIT", attachments: []))
            try await waitUntil("the plan waits") { model.planApproval != nil }
            let a = try #require(model.planApproval)
            await model.decide(a, decision: Decision.allowOnce, optionID: "exit-plan-default")
            try await waitUntil("the agent switched") { model.session.agentSwitch != nil }
            #expect(model.session.agentSwitch == AgentSwitch(from: StopID.plan, to: StopID.ask))
            #expect(AgentSwitchLine.text(model.session.agentSwitch!).contains("approved the plan"))
            #expect(await model.session.send("thanks", attachments: []))
            #expect(model.session.agentSwitch == nil)
        }
    }

    /// The agent's plan (`PLAN:3`): `Session.plan` with three entries, the
    /// header's Tasks chip (board 414), which stays after the turn.
    @Test func planListShowsEntries() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PLAN:3")
            model.select(ref: "web/a")
            try await waitUntil("the plan, all done") {
                guard let p = model.session.session?.plan else { return false }
                return p.count == 3 && p.allSatisfy { $0.status == PlanStatus.completed }
            }
            let s = try #require(model.session.session)
            #expect(s.plan.map(\.content) == ["step 1", "step 2", "step 3"])
            let progress = model.tasks(of: "web/a")
            #expect(progress.done == 3 && progress.total == 3 && progress.allDone && !progress.hasOpen)
            try await waitUntil("the turn ended") { model.session.session?.state == SessionState.awaitingInput }
            #expect(model.tasks(of: "web/a").total == 3, "the chip stays after the turn")
            // A turn without a plan keeps it.
            #expect(await model.session.send("hello", attachments: []))
            try await waitUntil("echo") { model.session.entries.contains { $0.text == "echo: hello" } }
            #expect(model.session.session?.plan.count == 3)
            #expect(AppCommand.command(.showTasks).isEnabled(model))
        }
    }

    /// The context popover's bars: one row per finished turn, loaded when
    /// the daemon records a turn.
    @Test func contextHistoryGrowsPerTurn() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("web/a done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            model.select(ref: "web/a")
            try await waitUntil("shown") { model.session.session?.id != nil && !model.session.loading }
            // The popover fetches the history when it opens…
            await model.session.loadHistory()
            try await waitUntil("one turn in the history") { model.session.history.count == 1 }
            #expect(model.session.history.first?.contextUsed == 1200)
            // …and the feed refreshes it when the daemon records a turn.
            #expect(await model.session.send("again", attachments: []))
            try await waitUntil("two turns in the history") { model.session.history.count == 2 }
            #expect(model.session.session?.contextUsed == 1200)
        }
    }

    /// Compact (the composer's button, Session › Compact Context) is offered
    /// when the agent has /compact and sends it between turns.
    @Test func compactSendsSlashCommand() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("web/a done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            model.select(ref: "web/a")
            try await waitUntil("the agent's commands") { model.session.commands.contains { $0.name == "compact" } }
            #expect(model.session.compactState == .enabled)
            let compact = try #require(AppCommand.all.first { $0.id == .compactContext })
            #expect(compact.isEnabled(model))
            compact.run(model)
            try await waitUntil("the command went out") { model.session.entries.contains { $0.text == "echo: /compact" } }
        }
    }

    /// While a turn runs Compact waits: dimmed, never queued.
    @Test func compactWaitsWhileATurnRuns() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            model.select(ref: "web/a")
            try await waitUntil("the approval") { !model.session.openApprovals.isEmpty }
            try await waitUntil("the agent's commands") { model.session.commands.contains { $0.name == "compact" } }
            #expect(model.session.compactState == .waiting)
            let compact = try #require(AppCommand.all.first { $0.id == .compactContext })
            #expect(!compact.isEnabled(model))
            compact.run(model)
            await model.session.compact()
            #expect(model.session.queued.isEmpty, "Compact never queues")
        }
    }

    /// Deny with Reason…: the approval is denied and the reason goes out
    /// as the next prompt when the turn ends.
    @Test func denyWithReasonSendsAfterTurn() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            model.select(ref: "web/a")
            try await waitUntil("the approval") { !model.session.openApprovals.isEmpty }
            let approval = try #require(model.session.openApprovals.first)
            #expect(await model.session.denyWithReason(approval, reason: "no thanks"))
            #expect(model.result?.text.contains("your reason goes to web/a") == true)
            try await waitUntil("denied, then the reason") {
                model.session.entries.contains { $0.text == "permission: reject" } && model.session.entries.contains { $0.text == "echo: no thanks" }
            }
        }
    }

    /// Send at Reset: a prompt to a rate-limited session waits for the
    /// reset, then goes out by itself – not before it is due. The daemon's
    /// grace after the reset is 1 s here instead of 10 (the fake agent's
    /// clock is ours).
    @Test func sendAtResetAfterRateLimit() async throws {
        var o = DaemonFixture.Options()
        o.env["SULKY_TEST_RESET_GRACE"] = "1s"
        try await withApp(o) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "RATELIMIT:3")
            try await waitUntil("rate limited") { model.row("web/a")?.session?.state == SessionState.rateLimited }
            model.select(ref: "web/a")
            try await waitUntil("shown") { model.session.session?.state == SessionState.rateLimited }
            let resets = model.session.session?.rateLimitResetsAt ?? 0
            #expect(resets > Int(Date().timeIntervalSince1970))
            #expect(await model.session.send("later", attachments: []))
            #expect(model.result?.text.contains("when the limit resets") == true)
            try await waitUntil("held") { model.session.session?.promptQueued == "later" }
            let due = try #require(model.session.session?.promptQueuedFor)
            #expect(due >= resets + 1, "due after the reset and the grace: \(due) vs \(resets)")
            // Watched until it goes out: never before it is due. The clock
            // is read after each look, so a slow look cannot make a prompt
            // sent on time look early.
            let deadline = AwakeDeadline(seconds: 15)
            while !model.session.entries.contains(where: { $0.text == "echo: later" }) {
                guard !deadline.passed else { throw FixtureError("timed out waiting for: sent after the reset") }
                try await Task.sleep(for: .milliseconds(50))
            }
            #expect(Date().timeIntervalSince1970 >= Double(due), "sent before it was due (\(due))")
        }
    }

    /// A failed setup is an inbox entry with the setup terminal's output;
    /// Rerun Setup runs it again, and the entry leaves once it works.
    @Test func failedSetupShowsInInboxWithTerminal() async throws {
        let flag = "/tmp/skk-flag-\(UUID().uuidString)"
        defer { try? FileManager.default.removeItem(atPath: flag) }
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.setup = "test -f \(flag) || { echo broken; exit 7; }"
        o.projects = [web]
        try await withApp(o) { d, model, api in
            #expect(await model.createWorkspace(project: "web", name: "bad", start: nil))
            try await waitUntil("setup failed in the inbox") { model.entry("web/bad")?.state == SessionState.setupFailed }
            let entry = try #require(model.entry("web/bad"))
            #expect(entry.lastError.contains("exit 7"))
            #expect(InboxKind.of(entry) == .ask)
            try await waitUntil("the workspace in error") { model.row("web/bad")?.workspace.state == WorkspaceState.error }
            let setup = try #require(model.row("web/bad")?.terminals.first { $0.name == "setup" })
            #expect(!setup.running && setup.exitCode == 7)
            let out = try await api.call(SulkyMethods.terminalAttach, TerminalAttachParams(id: setup.id))
            #expect(String(decoding: out.snapshot, as: UTF8.self).contains("broken"))

            model.selection = .entry("web/bad")
            let rerun = try #require(AppCommand.all.first { $0.id == .rerunSetup })
            #expect(rerun.isEnabled(model))
            FileManager.default.createFile(atPath: flag, contents: nil)
            rerun.run(model)
            try await waitUntil("ready after the rerun") { model.row("web/bad")?.workspace.state == WorkspaceState.ready }
            try await waitUntil("the entry leaves") { model.entry("web/bad") == nil }
            #expect(!rerun.isEnabled(model))
        }
    }

    /// Dev server: Start binds the workspace's port, Stop frees it, a new
    /// start gets a new process; the row carries the terminal. The
    /// terminal drawer lists the run terminal, attaches from
    /// offset 0 and, after a daemon restart, attaches again from the last
    /// `next_offset` instead of replaying the output. Its `+` opens
    /// `shell`, then `shell-2`.
    @Test func devServerStartStopRestart() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        // The fake agent serves like python's http.server, so the runner
        // needs nothing installed besides the binaries under test.
        web.run = "exec '\(try DaemonFixture.binaries())/fakeagent' serve 127.0.0.1:$PORT"
        o.projects = [web]
        try await withApp(o) { d, model, api in
            #expect(await model.createWorkspace(project: "web", name: "srv", start: nil))
            try await waitUntil("the workspace") { model.row("web/srv") != nil }
            let port = try #require(model.row("web/srv")?.workspace.portBase)
            #expect(port >= d.portRange.0 && port <= d.portRange.1)
            let url = URL(string: "http://127.0.0.1:\(port)/")!
            func status() async -> Int? {
                guard let (_, resp) = try? await URLSession.shared.data(from: url) else { return nil }
                return (resp as? HTTPURLResponse)?.statusCode
            }

            let first = try await api.call(SulkyMethods.workspaceRun, WorkspaceRunParams(workspace: "web/srv"))
            #expect(first.name == "run" && first.running)
            try await waitUntil("the server answers") { await status() == 200 }
            try await waitUntil("the row shows it running") { model.row("web/srv")?.terminals.first { $0.name == "run" }?.running == true }

            // The drawer on web/srv: the running dev server is its first tab.
            model.select(ref: "web/srv")
            let drawer = model.terminalDrawer
            drawer.show(ref: "web/srv")
            drawer.setOpen(true)
            #expect(model.settings.store.bool(forKey: "terminalDrawerOpen"), "open is remembered")
            try await waitUntil("the drawer lists run") { drawer.terminals.contains { $0.id == first.id } }
            #expect(drawer.selectedID == first.id)
            try await waitUntil("run attached with the server's output") {
                drawer.attached && drawer.text(of: first.id).contains("Serving HTTP")
            }
            #expect(drawer.attachLog.first.map { $0.id == first.id && $0.offset == 0 } == true)
            // The server logs each request to stderr: live output appends.
            @MainActor func requests() -> Int { drawer.text(of: first.id).components(separatedBy: "GET / HTTP").count - 1 }
            let seen = requests()
            _ = await status()
            try await waitUntil("a request's line arrives") { requests() > seen }
            let screen = try #require(drawer.screens[first.id])
            #expect(screen.next > 0 && screen.startedAt > 0)

            // The daemon restarts, the dev server's terminal shim does not:
            // the drawer attaches again from where its screen ended.
            try await d.restart()
            try await waitUntil("online again", timeout: 20) { model.isOnline }
            try await waitUntil("attached again", timeout: 20) { drawer.attached && drawer.attachLog.count >= 2 }
            let resumed = try #require(drawer.attachLog.last)
            #expect(resumed.id == first.id && resumed.offset >= screen.next, "resumes from next_offset")
            let before = requests()
            _ = await status()
            try await waitUntil("output after the restart") { requests() > before }
            #expect(drawer.text(of: first.id).components(separatedBy: "Serving HTTP").count == 2, "nothing replayed twice")

            _ = try await api.call(SulkyMethods.workspaceRun, WorkspaceRunParams(workspace: "web/srv", stop: true))
            try await waitUntil("the server is gone") { await status() == nil }
            try await waitUntil("the row shows it stopped") { model.row("web/srv")?.terminals.first { $0.name == "run" }?.running != true }

            let again = try await api.call(SulkyMethods.workspaceRun, WorkspaceRunParams(workspace: "web/srv", restart: true))
            #expect(again.pid != first.pid && again.running)
            try await waitUntil("the server answers again") { await status() == 200 }
            _ = try await api.call(SulkyMethods.workspaceRun, WorkspaceRunParams(workspace: "web/srv", stop: true))

            // `+` opens a login shell of its own each time: shell, shell-2.
            await drawer.newShell()
            try await waitUntil("shell opened") { drawer.selected?.name == "shell" && drawer.selected?.running == true }
            await drawer.newShell()
            try await waitUntil("shell-2 opened") { drawer.selected?.name == "shell-2" && drawer.selected?.running == true }
            #expect(drawer.terminals.filter { $0.name.hasPrefix("shell") }.count == 2)
            for t in drawer.terminals where t.name.hasPrefix("shell") {
                _ = try? await api.call(SulkyMethods.terminalKill, TerminalID(id: t.id))
            }
            drawer.stop()
        }
    }

    /// The daemon stops: the window goes offline with “not reachable”; it
    /// comes back by itself when the daemon returns, inbox included.
    @Test func daemonStopShowsOfflineAndReconnects() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            try await waitUntil("web/a waits") { model.entry("web/a") != nil }
            // Not reachable only after the grace period: short here.
            model.offlineGrace = .milliseconds(500)
            await d.stopDaemon()
            try await waitUntil("offline") { if case .offline = model.connection { true } else { false } }
            #expect(model.daemonLine.contains("not reachable"))
            try await d.restart()
            try await waitUntil("online again", timeout: 20) { model.isOnline }
            try await waitUntil("the inbox is back") { model.entry("web/a")?.approvals.contains(where: \.isOpen) == true }
        }
    }

    /// A click on another workspace keeps the shown transcript (dimmed)
    /// until the new session's arrives: the entries never go empty and end
    /// as the new session's (cleanup C1).
    @Test func switchKeepsTranscriptUntilTheNewOne() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "first one")
            try await startSession(api, workspace: "web/b", prompt: "second one")
            try await waitUntil("both done") {
                ["web/a", "web/b"].allSatisfy { model.row($0)?.session?.state == SessionState.awaitingInput }
            }
            let a = try #require(model.row("web/a")?.session?.id)
            let b = try #require(model.row("web/b")?.session?.id)
            model.select(ref: "web/a")
            try await waitUntil("web/a shown") {
                model.session.session?.id == a && !model.session.loading && model.session.entries.contains { $0.text == "echo: first one" }
            }
            model.select(ref: "web/b")
            #expect(model.session.isStale && !model.session.entries.isEmpty, "the old transcript stays while the new one loads")
            var emptied = false
            let deadline = AwakeDeadline(seconds: 10)
            while !(model.session.session?.id == b && !model.session.loading) {
                if model.session.entries.isEmpty { emptied = true }
                guard !deadline.passed else { throw FixtureError("timed out waiting for web/b") }
                try await Task.sleep(for: .milliseconds(2))
            }
            #expect(!emptied)
            #expect(!model.session.isStale)
            #expect(model.session.entries.contains { $0.text == "echo: second one" })
            #expect(!model.session.entries.contains { $0.text == "echo: first one" })
            #expect(model.session.blocks.count > 0)
        }
    }

    /// Background turn completion still scans its workspace, but a status
    /// that reports that check leaves the selected workspace's diff alone.
    @Test func diffFetchedOnlyWhenItMayChange() async throws {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "5m"
        try await withApp(o) { _, model, api in
            let a = "web/a"
            let b = "web/b"
            try await startSession(api, workspace: a, prompt: "first")
            try await startSession(api, workspace: b, prompt: "second")
            try await waitUntil("initial checks finished") {
                [a, b].allSatisfy {
                    (model.row($0)?.gitCheckRevision ?? 0) > 0
                        && model.row($0)?.session?.state == SessionState.awaitingInput
                }
            }
            model.select(ref: a)
            try await waitUntil("the diff loaded") { model.diffRef == a && !model.session.loading }

            @MainActor func waitForQuietDiff() async throws {
                var fetched = model.diffFetches
                var quiet = AwakeDeadline(seconds: 0.5)
                try await waitUntil("diff requests settled") {
                    if fetched != model.diffFetches {
                        fetched = model.diffFetches
                        quiet = AwakeDeadline(seconds: 0.5)
                    }
                    return quiet.passed
                }
            }

            try await waitForQuietDiff()
            let aCheck = try #require(model.row(a)?.gitCheckRevision)
            let bCheck = try #require(model.row(b)?.gitCheckRevision)
            var base = model.diffFetches
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: b, text: "LONG:50"))
            try await waitUntil("background turn finished and its Git check reached the app") {
                (model.row(b)?.gitCheckRevision ?? 0) > bCheck
                    && model.row(b)?.session?.state == SessionState.awaitingInput
            }
            try await waitForQuietDiff()
            #expect(model.row(a)?.gitCheckRevision == aCheck)
            #expect(model.diffFetches == base, "background work requested the selected diff")

            // Two different patches with the same added and deleted counts.
            let folder = try #require(model.row(a)?.workspace.repos.first?.path)
            let file = URL(fileURLWithPath: folder).appending(path: "same-size.txt")
            try "one\n".write(to: file, atomically: true, encoding: .utf8)
            #expect(await model.session.send("record first", attachments: []))
            try await waitUntil("the first patch and Git check reached the app") {
                model.diff(for: a).contains { $0.files.contains("same-size.txt") }
                    && (model.row(a)?.gitCheckRevision ?? 0) > aCheck
            }
            try await waitForQuietDiff()
            let firstCheck = try #require(model.row(a)?.gitCheckRevision)
            let first = try await api.call(SulkyMethods.workspaceDiff,
                                           WorkspaceDiffParams(workspace: a, patch: true))
            try "two\n".write(to: file, atomically: true, encoding: .utf8)
            base = model.diffFetches
            #expect(await model.session.send("record second", attachments: []))
            try await waitUntil("the same-size patch advances only this workspace's check") {
                (model.row(a)?.gitCheckRevision ?? 0) > firstCheck && model.diffFetches > base
            }
            let second = try await api.call(SulkyMethods.workspaceDiff,
                                            WorkspaceDiffParams(workspace: a, patch: true))
            #expect(first.map(\.numstat) == second.map(\.numstat))
            #expect(first.map(\.patch) != second.map(\.patch))

            model.select(ref: b)
            try await waitUntil("web/b's diff") { model.diffRef == b }
            model.select(ref: a)
            #expect(model.diffRef == a, "a recent diff shows at once")
        }
    }

    @Test func diffCheckFallsBackForAnOlderDaemon() throws {
        var before = Fixtures.status
        let ref = try #require(before.rows.first?.ref)
        before.gitCheckedAt = 1
        var after = before
        after.gitCheckedAt = 2
        #expect(AppModel.diffChanged(ref: ref, before, after))

        before.rows[0].gitCheckRevision = 0
        after.rows[0].gitCheckRevision = 0
        #expect(!AppModel.diffChanged(ref: ref, before, after))
        after.rows[0].gitCheckRevision = 3
        #expect(AppModel.diffChanged(ref: ref, before, after))
    }
}
