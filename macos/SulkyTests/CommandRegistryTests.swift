import AppKit
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The register is the one place a key lives (design system › Keyboard).
struct CommandRegistryTests {
    @Test func testEveryCommandRegisteredOnce() {
        let ids = AppCommand.all.map(\.id)
        #expect(Set(ids).count == ids.count, "a command is registered twice")
        #expect(Set(ids) == Set(CommandID.allCases), "every CommandID needs an entry")
    }

    /// The menu bar is app-wide: a shortcut has one menu item. Commands
    /// that share it name that item as `owner`, which routes by scope.
    @Test func testShortcutsUnique() {
        var owners: [Shortcut: CommandID] = [:]
        for c in AppCommand.all where c.owner == nil {
            guard let s = c.shortcut else { continue }
            if let other = owners[s] {
                Issue.record("\(s.display) is both \(other) and \(c.id)")
            }
            owners[s] = c.id
        }
        for c in AppCommand.all {
            guard let ownerID = c.owner else { continue }
            let owner = AppCommand.command(ownerID)
            #expect(owner.owner == nil, "\(c.id): owner \(ownerID) is itself routed")
            #expect(c.shortcut == owner.shortcut, "\(c.id) shares no shortcut with its owner \(ownerID)")
            #expect(c.scope != owner.scope, "\(c.id) and its owner \(ownerID) act in the same scope")
        }
        let routed = Dictionary(grouping: AppCommand.all.filter { $0.owner != nil }) { "\($0.owner!.rawValue) \($0.scope.rawValue)" }
        for (k, v) in routed where v.count > 1 {
            Issue.record("\(k): \(v.map(\.id)) share owner and scope")
        }
    }

    /// One command per single key and scope.
    @Test func testSingleKeysUnique() {
        var seen: [String: CommandID] = [:]
        for c in AppCommand.all {
            guard let k = c.key else { continue }
            let slot = "\(c.scope.rawValue) \(k)"
            if let other = seen[slot] { Issue.record("key \(k) in \(c.scope) is both \(other) and \(c.id)") }
            seen[slot] = c.id
        }
    }

    /// “System shortcuts stay the system's”: only the command with the
    /// system's meaning may carry one.
    @Test func testSystemShortcutsKeepTheirMeaning() {
        let system: [(Shortcut, CommandID?)] = [
            (Shortcut("m"), nil), (Shortcut("h"), nil), (Shortcut("q"), .quit), (Shortcut("w"), nil), (Shortcut("n"), .newWorkspace),
            (Shortcut(","), .settings), (Shortcut("z"), nil), (Shortcut("z", [.command, .shift]), nil), (Shortcut("c"), nil), (Shortcut("v"), nil),
            (Shortcut("x"), nil), (Shortcut("a"), nil), (Shortcut("f"), .search), (Shortcut("e"), nil), (Shortcut("`"), nil),
            (Shortcut("f", [.command, .control]), nil),
            // View › Show Sidebar, which NavigationSplitView brings.
            (Shortcut("s", [.command, .control]), nil),
        ]
        for c in AppCommand.all {
            guard let s = c.shortcut, let rule = system.first(where: { $0.0 == s }) else { continue }
            #expect(c.id == rule.1, "\(c.id) takes the system shortcut \(s.display)")
        }
    }

    /// ⌘1–⌘4 are the capsule's views, ⌘5 Usage; ⌘[ stays Back and the
    /// views step on ⇧⌘[ / ⇧⌘], wrapping.
    @Test func testViewsOnCommandDigitsAndBrackets() {
        let views: [(CommandID, MainView)] = [(.showInbox, .inbox), (.showBoard, .board), (.showGit, .git), (.showActivity, .activity)]
        for (i, (id, _)) in views.enumerated() {
            #expect(AppCommand.command(id).shortcut == Shortcut(Character("\(i + 1)")) && AppCommand.command(id).menu == .view)
        }
        #expect(AppCommand.command(.usage).shortcut == Shortcut("5"))
        #expect(AppCommand.command(.back).shortcut == Shortcut("["))
        #expect(AppCommand.command(.previousTab).shortcut == Shortcut("[", [.command, .shift]))
        #expect(AppCommand.command(.nextTab).shortcut == Shortcut("]", [.command, .shift]))
        // A store of its own: the view is remembered in settings.
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        for (id, v) in views {
            AppCommand.command(id).run(model)
            #expect(model.view == v)
        }
        model.view = .inbox
        AppCommand.command(.nextTab).run(model)
        #expect(model.view == .board)
        AppCommand.command(.previousTab).run(model)
        AppCommand.command(.previousTab).run(model)
        #expect(model.view == .activity, "wraps from the first view to the last")
        #expect(MainView(rawValue: "board") == .board && MainView(rawValue: "inbox") == .inbox, "stored views keep working")
    }

    /// A project is a scope: it narrows Board, Git and
    /// Activity, never the Inbox; from the Inbox narrowing opens the
    /// Board, elsewhere the view stays; Esc widens; ⌘[ goes back through
    /// what showed.
    @Test func testScopeNarrowsAndBackRetraces() {
        let model = AppModel.staged(status: Fixtures.status, inbox: [])
        model.view = .inbox
        let back = AppCommand.command(.back)
        let start = model.backStack.count
        model.narrow(to: "shop")
        #expect(model.view == .board && model.scope == "shop" && model.narrowedProject?.id == "shop")
        #expect(model.backStack.count == start + 1, "view and scope change in one step")
        AppCommand.command(.showGit).run(model)
        #expect(model.view == .git && model.narrowedProject?.id == "shop", "Git keeps the narrowing")
        model.narrow(to: "blog")
        #expect(model.view == .git && model.scope == "blog", "the view stays, the scope moves")
        model.view = .inbox
        #expect(model.scope == "blog" && model.narrowedProject == nil, "the Inbox is never narrowed")
        model.narrow(to: nil)
        #expect(model.scope == nil && model.view == .inbox, "All Projects in the Inbox clears the scope")
        model.go(.board, scope: "shop")
        model.widen()
        #expect(model.scope == nil && model.view == .board, "Esc widens")
        back.run(model)
        #expect(model.view == .board && model.scope == "shop")
        back.run(model)
        #expect(model.view == .inbox)
        back.run(model)
        #expect(model.view == .git && model.scope == "blog")
        back.run(model)
        #expect(model.view == .git && model.scope == "shop")
        back.run(model)
        #expect(model.view == .board && model.scope == "shop")
        // The search keeps the scope; typed in Git it shows the Board.
        model.view = .activity
        AppCommand.command(.search).run(model)
        #expect(model.view == .board && model.scope == "shop")
        // ⌘N narrowed creates in that project.
        model.view = .board
        model.scope = "blog"
        AppCommand.command(.newWorkspace).run(model)
        #expect(model.creating?.project == "blog" && model.view == .inbox && model.scope == "blog")
        for _ in 0..<30 { model.stepView(1) }
        #expect(model.backStack.count <= 20, "the back stack keeps 20 steps")
    }

    /// Approve Plan's options take the single keys 1–4 on their own
    /// scope, not ⌘1–⌘4, which show the views.
    @Test func testPlanOptionsOnSingleKeys() {
        let ids: [CommandID] = [.planOption1, .planOption2, .planOption3, .planOption4]
        for (i, id) in ids.enumerated() {
            let c = AppCommand.command(id)
            #expect(c.key == "\(i + 1)" && c.scope == .planCard && c.shortcut == nil && c.menu == .none)
            #expect(AppCommand.forKey("\(i + 1)", scopes: [.main, .planCard])?.id == id)
        }
        #expect(AppCommand.forKey("1", scopes: [.main])?.id != .planOption1, "only while a plan waits")
    }

    /// Space on the Approve Plan card is Read Plan, a single key of the
    /// card's scope (no shortcut, no menu item of its own), and wins over
    /// Peek's Space while a plan waits; `PlanCardKeyRoute` looks it up
    /// this way (issue #75).
    @Test func testReadPlanOnSpace() {
        let c = AppCommand.command(.readPlanCard)
        #expect(c.key == " " && c.scope == .planCard && c.shortcut == nil && c.menu == .none)
        #expect(AppCommand.forKey(" ", scopes: [.planCard])?.id == .readPlanCard)
        #expect(AppCommand.forKey(" ", scopes: [.main, .planCard])?.id == .readPlanCard)
        #expect(AppCommand.forKey(" ", scopes: [.main])?.id == .peek, "Peek while no plan waits")
    }

    /// ⇧⇥ / ⌥⇧⇥ move through the mode ring: in no menu, only
    /// while the composer or the transcript has focus (scope `.composer`);
    /// elsewhere ⇧⇥ stays the system's pane key.
    @Test func testModeRingKeysInComposer() {
        let next = AppCommand.command(.nextStop)
        let previous = AppCommand.command(.previousStop)
        #expect(next.shortcut == Shortcut(.tab, .shift) && previous.shortcut == Shortcut(.tab, [.shift, .option]))
        #expect(next.shortcut?.display == "⇧⇥" && previous.shortcut?.display == "⌥⇧⇥")
        #expect(next.scope == .composer && previous.scope == .composer && next.menu == .none && previous.menu == .none)
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        model.view = .inbox
        #expect(!model.activeScopes.contains(.composer))
        model.composerFocused = true
        #expect(model.activeScopes.contains(.composer))
        model.composerFocused = false
        model.transcriptFocused = true
        #expect(model.activeScopes.contains(.composer), "the transcript takes ⇧⇥ too")
        model.view = .board
        #expect(!model.activeScopes.contains(.composer), "the Board keeps ⇧⇥ for its panes")
        #expect(!next.isEnabled(model), "no session, no stops")
    }

    /// Before the agent starts (a stopped workspace's composer), ⇧⇥ turns
    /// the stop it starts in: from the project's Ask to Plan, the start
    /// choice carries it and drops a harness mode; shop asks for approvals,
    /// so the ring skips Edits and Auto. Shell mode leaves ⇧⇥ alone.
    @MainActor
    @Test func testModeKeysBeforeTheStart() {
        let m = Scenes.startApp()
        let ref = m.session.row!.ref
        let next = AppCommand.command(.nextStop)
        let previous = AppCommand.command(.previousStop)
        #expect(!m.session.canCycleStop(forward: true), "no agent runs: no ring of its own")
        #expect(next.isEnabled(m) && previous.isEnabled(m), "the start mode turns instead")
        next.perform(m)
        #expect(m.composer(for: ref).start?.stop == StopID.plan, "shop starts in Ask; ⇧⇥ goes to Plan")
        #expect(m.composer(for: ref).start?.mode == "", "a stop replaces the project's harness mode")
        #expect(m.composer(for: ref).start?.model == "opus", "the rest stays the project's")
        next.perform(m)
        #expect(m.composer(for: ref).start?.stop == StopID.ask, "guarded: Edits and Auto are skipped")
        previous.perform(m)
        #expect(m.composer(for: ref).start?.stop == StopID.plan)
        m.composer(for: ref).setDraft("!ls")
        #expect(!m.startStopCycles, "a ! line has no mode")
    }

    /// ⇧⇥ goes right and wraps; a stop the harness cannot do and one the
    /// project locks are skipped; ⌥⇧⇥ goes back.
    @Test func testRingSkipsStruckAndLocked() {
        let modes = [StopID.plan: "plan", StopID.ask: "default", StopID.edits: "acceptEdits", StopID.auto: "auto"]
        let all = Fixtures.stops(modes, current: StopID.ask)
        #expect(StopRing.next(from: StopID.ask, in: all)?.id == StopID.edits)
        #expect(StopRing.next(from: StopID.auto, in: all)?.id == StopID.plan, "wraps from Auto to Plan")
        #expect(StopRing.next(from: StopID.plan, in: all, forward: false)?.id == StopID.auto)
        #expect(StopRing.next(from: "", in: all)?.id == StopID.plan, "a mode outside the ring starts before Plan")
        let noPlan = Fixtures.stops(modes, current: StopID.ask, unavailable: [StopID.plan])
        #expect(StopRing.next(from: StopID.auto, in: noPlan)?.id == StopID.ask)
        let guarded = Fixtures.stops(modes, current: StopID.ask, locked: [StopID.edits, StopID.auto])
        #expect(StopRing.next(from: StopID.ask, in: guarded)?.id == StopID.plan)
        #expect(StopRing.next(from: StopID.plan, in: guarded)?.id == StopID.ask)
        #expect(StopRing.next(from: StopID.ask, in: guarded, forward: false)?.id == StopID.plan)
        // Locked and struck alike: nowhere to go but Ask.
        let alone = Fixtures.stops(modes, current: StopID.ask, unavailable: [StopID.plan], locked: [StopID.edits, StopID.auto])
        #expect(StopRing.next(from: StopID.ask, in: alone) == nil)
        #expect(StopRing.next(from: StopID.ask, in: []) == nil)
    }

    /// The menu's “More from …”: the harness's modes no stop sets; rows
    /// name the stop unless it is Ask.
    @Test func testRingMenuAndRows() {
        #expect(StopRing.otherModes(Fixtures.claudeStops).map(\.value) == ["bypassPermissions"])
        #expect(StopRing.otherModes(Fixtures.openCodeStops).isEmpty)
        #expect(StopRing.modeValues("collaboration_mode=plan mode=read-only") == ["plan", "read-only"])
        #expect(StopRing.detail(Fixtures.claudeStops.stops[3]).hasPrefix("auto · "))
        #expect(StopRing.rowWord(StopID.ask) == nil && StopRing.rowWord("") == nil)
        #expect(StopRing.rowWord(StopID.edits) == StopRing.word(StopID.edits))
        #expect(OneLineRow.accessory(state: SessionState.running, since: 0, stop: StopID.edits).hasPrefix(StopRing.word(StopID.edits) + " · "))
    }

    /// The mode as ink: the mode line says what every stop means, Ask too;
    /// the button's step and the composer's edge grow with how little sulky
    /// asks.
    @Test func testModeInk() {
        #expect(StopRing.meaning(StopID.plan) == String(localized: "Plan · reads and plans, changes nothing · ends with Approve Plan"))
        #expect(StopRing.meaning(StopID.edits) == String(localized: "Edits · edits in the worktree pass · commands, network and outside paths still ask"))
        #expect(StopRing.meaning(StopID.auto) == String(localized: "Auto · approvals off · the project’s deny rules still hold"))
        #expect(StopRing.meaning(StopID.ask) == String(localized: "Ask · every edit, command and network call asks you first"))
        #expect(StopRing.meaning("") == nil, "a mode outside the ring is silent")

        #expect(StopInk.of(StopID.plan) == StopInk(fill: .none, outline: .dashed, inverted: false))
        #expect(StopInk.of(StopID.ask) == StopInk(fill: .none, outline: .hairline, inverted: false))
        #expect(StopInk.of(StopID.edits) == StopInk(fill: .fill2, outline: .none, inverted: false))
        #expect(StopInk.of(StopID.auto) == StopInk(fill: .ink, outline: .none, inverted: true))
        #expect(StopInk.of("") == StopInk.of(StopID.ask), "a mode outside the ring looks like Ask")

        func edge(_ stop: String?, _ lit: Bool) -> ComposerEdge { ComposerEdge.edge(stop: stop, lit: lit, displayScale: 2) }
        #expect(edge(StopID.plan, false) == ComposerEdge(ink: .dim, width: 1, dashed: true))
        #expect(edge(StopID.plan, true) == ComposerEdge(ink: .ink, width: 1, dashed: true), "focus turns the dashes ink")
        #expect(edge(StopID.ask, false) == ComposerEdge(ink: .lineStrong, width: 0.5, dashed: false), "one device pixel")
        #expect(edge(StopID.ask, true) == ComposerEdge(ink: .ink, width: 1, dashed: false))
        #expect(edge(StopID.edits, false) == ComposerEdge(ink: .dim, width: 1, dashed: false))
        #expect(edge(StopID.edits, true) == ComposerEdge(ink: .ink, width: 1, dashed: false))
        #expect(edge(StopID.auto, false) == ComposerEdge(ink: .ink, width: 1.5, dashed: false))
        #expect(edge(StopID.auto, true) == edge(StopID.auto, false), "Auto does not change with focus")
        // No stop shown (a ! or # line, no session, handed off): the
        // hairline, focus changes only its colour.
        #expect(edge(nil, false) == ComposerEdge(ink: .lineStrong, width: 0.5, dashed: false))
        #expect(edge(nil, true) == ComposerEdge(ink: .ink, width: 0.5, dashed: false))
        #expect(ComposerEdge.edge(stop: nil, lit: false, displayScale: 1).width == 1)
        #expect(edge(StopID.plan, false).style.dash.isEmpty == false && edge(StopID.edits, false).style.dash.isEmpty)
    }

    /// An options event that moves the stop, marked by the daemon as the
    /// agent's own, while nothing you asked for is under way is the agent's
    /// switch (Exit Plan); your own is not, from this app or another client.
    @Test func testAgentSwitchDetection() {
        let plan = SessionOptions(sessionId: "s1", stop: StopID.plan)
        let edits = SessionOptions(sessionId: "s1", stop: StopID.edits, byAgent: true)
        #expect(SessionModel.agentSwitch(from: plan, to: edits, configuring: false) == AgentSwitch(from: StopID.plan, to: StopID.edits))
        #expect(SessionModel.agentSwitch(from: plan, to: edits, configuring: true) == nil)
        #expect(SessionModel.agentSwitch(from: nil, to: edits, configuring: false) == nil)
        #expect(SessionModel.agentSwitch(from: plan, to: SessionOptions(sessionId: "s1", stop: StopID.plan, byAgent: true), configuring: false) == nil)
        #expect(SessionModel.agentSwitch(from: plan, to: SessionOptions(sessionId: "s1", stop: "", byAgent: true), configuring: false) == nil)
        #expect(SessionModel.agentSwitch(from: SessionOptions(sessionId: "s0", stop: StopID.plan), to: edits, configuring: false) == nil)
        // `sulky s set --stop ask` from the CLI: the daemon does not mark it.
        #expect(SessionModel.agentSwitch(from: edits, to: SessionOptions(sessionId: "s1", stop: StopID.ask), configuring: false) == nil)
        #expect(AgentSwitchLine.text(AgentSwitch(from: StopID.plan, to: StopID.edits))
                == String(localized: "the agent switched to \(StopRing.word(StopID.edits)) after you approved the plan"))
    }

    /// The checklist's numbers: Fixtures.plan has three entries done, one in
    /// progress and four to do (board 414).
    @Test func testTaskProgress() {
        let p = TaskProgress(Fixtures.plan)
        #expect(p.done == 3 && p.total == 8 && p.step == 4 && p.currentContent == Fixtures.plan[3].content)
        #expect(TaskProgress(Array(Fixtures.plan.prefix(3))).allDone, "the last entry is not hidden once all are done")
    }

    /// ⇧⌘E focuses the files sidebar's tree, ⌘P and ⇧⌘F work whenever a
    /// workspace is open, the lenses keep `1`–`3` while the tree has
    /// focus, ⌥↩ adds to the prompt there (and comments in the Diff
    /// window). Close Tab is in the File menu without a key: ⌘W stays the
    /// window's unless a file tab is in front.
    @Test func testFilesKeys() throws {
        #expect(AppCommand.command(.showFiles).shortcut == Shortcut("e", [.command, .shift]))
        #expect(String(localized: AppCommand.command(.showFiles).title) == String(localized: "Focus the File Tree"))
        #expect(AppCommand.command(.openAnyFile).shortcut == Shortcut("p"))
        #expect(AppCommand.command(.searchInFiles).shortcut == Shortcut("f", [.command, .shift]))
        let close = AppCommand.command(.closeFileTab)
        #expect(close.shortcut == nil && close.menu == .file)
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        #expect(!AppCommand.command(.openAnyFile).isEnabled(model) && !AppCommand.command(.searchInFiles).isEnabled(model))
        #expect(!AppCommand.command(.showSession).isEnabled(model) && !close.isEnabled(model))
        for (k, id) in [("1", CommandID.filesLensChanged), ("2", .filesLensAgent), ("3", .filesLensAll), ("4", .filesLensSearch)] {
            #expect(AppCommand.forKey(k, scopes: [.main, .files])?.id == id)
            #expect(AppCommand.forKey(k, scopes: [.main])?.id != id, "only while the tree has focus")
        }
        let add = AppCommand.command(.addFileReference)
        #expect(add.shortcut == Shortcut(.return, .option) && add.scope == .files && add.owner == .commentLines)
        #expect(!model.activeScopes.contains(.files), "no files shown, no Files scope")

        // With a workspace: ⌘P and ⇧⌘F; a file tab in front: Close Tab, Chat.
        let staged = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        #expect(AppCommand.command(.openAnyFile).isEnabled(staged) && AppCommand.command(.searchInFiles).isEnabled(staged))
        let repo = try #require(staged.selectedRow?.workspace.repos.first)
        staged.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .all, preview: BrowserFile(repo: repo, path: "src/a.ts"))
        #expect(staged.fileTabInFront && AppCommand.command(.closeFileTab).isEnabled(staged))
        AppCommand.command(.showSession).run(staged)
        #expect(!staged.fileTabInFront && staged.files.tabs.tabs.count == 1, "Esc: Chat in front, the tab stays")
        staged.files.show(tab: staged.files.tabs.tabs[0])
        AppCommand.command(.closeFileTab).run(staged)
        #expect(!staged.fileTabInFront && staged.files.tabs.isEmpty)
    }

    /// ⇧⌘F opens the sidebar on the Search lens, also from a closed
    /// sidebar, and asks its field for the keys; ⌃⌘G and ⌃⇧⌘G step the
    /// hits from anywhere, round the ends, while there are hits, and the
    /// lens stays; ⌘G stays the system's Find Next.
    @Test func testSearchLensKeys() throws {
        let next = AppCommand.command(.nextSearchHit), previous = AppCommand.command(.previousSearchHit)
        #expect(next.shortcut == Shortcut("g", [.command, .control]) && next.menu == .view && next.scope == .main)
        #expect(previous.shortcut == Shortcut("g", [.command, .control, .shift]) && previous.menu == .view)
        #expect(!AppCommand.all.contains { $0.shortcut == Shortcut("g") }, "⌘G stays the preview's find bar")
        let lens = AppCommand.command(.filesLensSearch)
        #expect(lens.shortcut == Shortcut("4", [.command, .option]) && lens.key == "4" && lens.scope == .files)

        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let repo = try #require(m.selectedRow?.workspace.repos.first)
        m.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .all, preview: nil)
        #expect(!m.filesSidebarOpen && !next.isEnabled(m), "no search, nothing to step")
        AppCommand.command(.searchInFiles).run(m)
        #expect(m.filesSidebarOpen && m.files.lens == .search && m.files.searchFocusPending)

        let name = repoShortName(repo.repoId, path: repo.path)
        let hits = [GrepHit(repo: name, path: "a.ts", line: 3, column: 1, text: "x"), GrepHit(repo: name, path: "a.ts", line: 9, column: 1, text: "x"),
                    GrepHit(repo: name, path: "b.ts", line: 1, column: 1, text: "x")]
        m.files.stageGrep("x", hits)
        #expect(next.isEnabled(m) && previous.isEnabled(m))
        next.run(m)
        #expect(m.files.grepIndex == 0 && m.files.activeTab == .file(repo: repo.path, path: "a.ts") && m.files.lineSelection == 3...3)
        #expect(m.files.lens == .search, "the lens stays")
        #expect(m.files.hitLabel(for: .file(repo: repo.path, path: "a.ts")) == "hit 1 of 3")
        #expect(m.files.hitLabel(for: .file(repo: repo.path, path: "b.ts")) == nil)
        previous.run(m)
        #expect(m.files.grepIndex == 2 && m.files.activeTab == .file(repo: repo.path, path: "b.ts"), "round the start")
        next.run(m)
        #expect(m.files.grepIndex == 0)
        // ↑↓ only select; a selected hit opens with the next ⌃⌘G.
        m.files.moveGrep(1)
        #expect(m.files.grepIndex == 1 && m.files.hitLabel(for: .file(repo: repo.path, path: "a.ts")) == nil)
        next.run(m)
        #expect(m.files.grepIndex == 1 && m.files.lineSelection == 9...9)
        // ← folds the file: the selection stands on its row, ↓ passes it.
        m.files.setFolded(GrepCursor.file(hits[0]), true)
        #expect(m.files.grepIndex == 0)
        m.files.moveGrep(1)
        #expect(m.files.grepIndex == 2)
        // ⌃⇧⌘G opens the selected hit, then steps into the folded file
        // (every hit, not one stop) and unfolds it.
        previous.run(m)
        #expect(m.files.grepIndex == 2 && m.files.activeTab == .file(repo: repo.path, path: "b.ts"))
        previous.run(m)
        #expect(m.files.grepIndex == 1 && m.files.grepFolded.isEmpty)

        // The search belongs to its workspace: another one starts empty,
        // back again it is there.
        m.files.follow(ref: "shop/other")
        #expect(m.files.grepQuery.isEmpty && m.files.grepHits.isEmpty)
        m.files.follow(ref: "shop/checkout-v2")
        #expect(m.files.grepQuery == "x" && m.files.grepHits.count == 3 && m.files.grepIndex == 1, "with its place")
    }

    /// File names above the hits, five of them; ↑↓ run through names and
    /// hits as one list; ↩ on a name opens its file and the lens stays;
    /// ⌃⌘G steps the hits only. The recent searches: ⌫ removes the
    /// selected one (not right after the field was emptied by typing),
    /// Clear all of them.
    @Test func testSearchLensNamesAndRecents() throws {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let repo = try #require(m.selectedRow?.workspace.repos.first)
        m.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .all, preview: nil)
        let name = repoShortName(repo.repoId, path: repo.path)
        let hits = [GrepHit(repo: name, path: "a.ts", line: 3, column: 1, text: "tax"), GrepHit(repo: name, path: "b.ts", line: 1, column: 1, text: "tax")]
        let names = (1...7).map { FileEntry(name: "tax\($0).ts", path: "src/tax\($0).ts", repo: name) }
        m.files.stageGrep("tax", hits, names: names)
        #expect(m.files.grepNames.count == 5 && m.files.grepNameCount == 7)
        #expect(FileSearchLens.nameCount(shown: 5, of: 7, more: false) == "5 of 7")
        #expect(FileSearchLens.nameCount(shown: 5, of: 200, more: true) == "5 of 200+")
        #expect(FileSearchLens.nameCount(shown: 3, of: 3, more: false).isEmpty, "no count while all show")

        m.files.moveGrep(1)
        #expect(m.files.grepNameIndex == 0 && m.files.grepIndex == nil)
        for _ in 0..<5 { m.files.moveGrep(1) }
        #expect(m.files.grepNameIndex == nil && m.files.grepIndex == 0, "past the fifth name, the first hit")
        m.files.moveGrep(-1)
        #expect(m.files.grepNameIndex == 4 && m.files.grepIndex == nil)
        m.files.grepEnter()
        #expect(m.files.activeTab == .file(repo: repo.path, path: "src/tax5.ts") && m.files.tabs.preview == m.files.activeTab)
        #expect(m.files.lens == .search && m.files.grepNameIndex == 4, "the lens and the name stay")
        #expect(m.files.hitLabel(for: .file(repo: repo.path, path: "src/tax5.ts")) == nil)
        AppCommand.command(.nextSearchHit).run(m)
        #expect(m.files.grepIndex == 0 && m.files.grepNameIndex == nil && m.files.activeTab == .file(repo: repo.path, path: "a.ts"))

        // The field emptied by typing: its search goes to the recent ones,
        // and ⌫ removes nothing until ↑↓ select one.
        m.files.stageRecent(["a", "b", "c"].map { RecentSearch(query: $0, results: 1, files: 1) }, ref: "shop/checkout-v2")
        m.files.grepQuery = ""
        #expect(m.files.recent.map(\.query) == ["tax", "a", "b", "c"] && m.files.recentIndex == nil)
        m.files.removeRecent()
        #expect(m.files.recent.count == 4)
        m.files.moveGrep(1)
        #expect(m.files.recentIndex == 0)
        m.files.removeRecent()
        #expect(m.files.recent.map(\.query) == ["a", "b", "c"] && m.files.recentIndex == 0)
        m.files.moveGrep(1)
        m.files.removeRecent()
        #expect(m.files.recent.map(\.query) == ["a", "c"] && m.files.recentIndex == 1, "the next takes its place")
        // The ×: that one, the selection stays on its search.
        m.files.removeRecent(0)
        #expect(m.files.recent.map(\.query) == ["c"] && m.files.recentIndex == 0)
        // Clear: every search of this workspace, none of another's.
        m.files.stageRecent(["a", "b"].map { RecentSearch(query: $0, results: 1, files: 1) }, ref: "shop/checkout-v2")
        m.files.stageRecent([RecentSearch(query: "o", results: 1, files: 1)], ref: "shop/other")
        m.files.clearRecent()
        #expect(m.files.recent.isEmpty)
        m.files.follow(ref: "shop/other")
        #expect(m.files.recent.map(\.query) == ["o"] && m.files.recentIndex == 0, "a fresh field selects the first")
    }

    /// The files sidebar: ⌥⌘I shows and hides it, its title
    /// following the state; ⌥⌘1–⌥⌘3 open it on a lens. ⌘I stays Show
    /// Agent and opens the Agent chip, `v` the Subagents chip, both in the
    /// Workspace menu (the former Session menu, K-Q4). No ⌃⌘1–4 in the
    /// main window: those stay the Diff window's scopes.
    @Test func testHeaderChipKeys() {
        let agent = AppCommand.command(.sessionInfo)
        #expect(agent.shortcut == Shortcut("i") && agent.menu == .session)
        #expect(String(localized: agent.title) == String(localized: "Show Agent"))
        let subagents = AppCommand.command(.showSubagents)
        #expect(subagents.key == "v" && subagents.shortcut == nil && subagents.menu == .session)
        #expect(AppCommand.forKey("v", scopes: [.main])?.id == .showSubagents)
        let toggle = AppCommand.command(.toggleFiles)
        #expect(toggle.shortcut == Shortcut("i", [.command, .option]) && toggle.menu == .view)
        for (k, id) in [("1", CommandID.filesLensChanged), ("2", .filesLensAgent), ("3", .filesLensAll)] {
            let c = AppCommand.command(id)
            #expect(c.shortcut == Shortcut(Character(k), [.command, .option]) && c.menu == .view, "\(id) on ⌥⌘\(k)")
        }
        // ⌥⌘F the Agent lens's filter.
        let filter = AppCommand.command(.filterAgentFiles)
        #expect(filter.shortcut == Shortcut("f", [.command, .option]) && filter.menu == .view)
        let files = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        #expect(!files.filesSidebarOpen && String(localized: toggle.title(for: files)) == String(localized: "Show Files"))
        toggle.run(files)
        #expect(files.filesSidebarOpen && String(localized: toggle.title(for: files)) == String(localized: "Hide Files"))
        files.view = .board
        #expect(!files.filesSidebarOpen, "the Board's sidebar starts closed")
        AppCommand.command(.filesLensAll).run(files)
        #expect(files.filesSidebarOpen && files.filesSidebarBoard && files.files.lens == .all, "⌥⌘3 opens it on All")
        files.scope = "shop"
        #expect(files.filesAvailable && files.filesSidebarOpen, "the narrowed Board keeps it")
        files.view = .git
        #expect(!files.filesAvailable && !files.filesSidebarOpen && !toggle.isEnabled(files), "none in Git")
        for n in ["1", "2", "3", "4"] {
            #expect(AppCommand.all.filter { $0.shortcut == Shortcut(Character(n), [.command, .control]) }.allSatisfy { $0.scope == .diff })
        }
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        #expect(!subagents.isEnabled(model), "no subagents, no popover")
        #expect(!agent.isEnabled(model), "no agent, no popover")
    }

    /// Stop Subagent on ⇧⌘. in the Workspace menu, `x` only on a row of the
    /// Subagents list (Deny elsewhere); it acts on the list's selected row
    /// while the list is open, else on the focused subagent, and only on
    /// one the harness can stop that still runs.
    @Test func testStopSubagentKeys() throws {
        let stop = AppCommand.command(.stopSubagent)
        #expect(stop.shortcut == Shortcut(".", [.command, .shift]) && stop.menu == .session && stop.ready)
        #expect(stop.key == "x" && stop.scope == .subagentList)
        #expect(AppCommand.forKey("x", scopes: [.main, .approvalCard])?.id == .deny, "outside the list x stays Deny")
        #expect(AppCommand.forKey("x", scopes: [.subagentList])?.id == .stopSubagent)
        #expect(AppCommand.command(.cancelTurn).shortcut == Shortcut(".") && AppCommand.command(.stopSession).shortcut == Shortcut(".", [.command, .option]))

        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2", subagents: Fixtures.subagents)
        #expect(model.session.session?.isActive == true)
        #expect(!stop.isEnabled(model), "nothing selected or in a lane")
        model.focusSubagent("agent-1")
        #expect(model.stopSubagentTarget?.id == "agent-1" && stop.isEnabled(model), "the one in the lane, cancellable while it waits")
        let repo = try #require(model.selectedRow?.workspace.repos.first)
        model.files.stage(ref: "shop/checkout-v2", children: [:], seen: [], lens: .all, preview: BrowserFile(repo: repo, path: "src/a.ts"))
        #expect(stop.isEnabled(model), "a file tab in front of Chat: the lane beside it still shows")
        model.lanes.widened = true
        #expect(!stop.isEnabled(model), "a file tab in front of the widened lane")
        model.files.showChat()
        model.lanes.widened = false
        model.focusSubagent("agent-2")
        #expect(!stop.isEnabled(model), "it ended")
        model.focusSubagent("agent-1-b")
        #expect(!stop.isEnabled(model), "the harness cannot stop it alone")
        model.closeLane()
        model.showSubagents = true
        model.subagentListSelection = "agent-1"
        #expect(stop.isEnabled(model), "the list's selected row")
        model.showSubagents = false
        #expect(stop.isEnabled(model), "the list shown from the “+n” chip: showSubagents stays off, the selection counts")
        model.focusSubagent("agent-2")
        #expect(model.stopSubagentTarget?.id == "agent-1", "the list's row, not the subagent in the lane beside it")
        model.subagentListSelection = nil
        #expect(!stop.isEnabled(model), "the list closed (it clears its selection): the one in the lane, which ended")
        model.closeLane()
        #expect(AppModel.canStop(Fixtures.subagents[0]) && !AppModel.canStop(Fixtures.subagents[1]) && !AppModel.canStop(nil))
    }

    /// ⌘↑ and ⌘↓ go to the transcript's top and end while it shows (the
    /// Transcript component's keys); Narrow to Project keeps
    /// the menu item's ⌘↓ and acts where no transcript shows.
    @Test func testTranscriptKeys() throws {
        let top = AppCommand.command(.transcriptTop), end = AppCommand.command(.transcriptEnd)
        #expect(top.shortcut == Shortcut(.up) && end.shortcut == Shortcut(.down))
        #expect(top.scope == .transcript && end.scope == .transcript && top.menu == .none && end.menu == .none)
        #expect(end.owner == .projectDetail && AppCommand.command(.projectDetail).shortcut == Shortcut(.down))

        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let cmdDown = try #require(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: .command, timestamp: 0, windowNumber: 0, context: nil,
                                                     characters: "\u{F701}", charactersIgnoringModifiers: "\u{F701}", isARepeat: false, keyCode: 125))
        #expect(!model.activeScopes.contains(.transcript) && AppCommand.routed(for: cmdDown, model) == nil, "no transcript on screen")
        model.transcriptShown = true
        #expect(model.activeScopes.contains(.transcript))
        #expect(AppCommand.routed(for: cmdDown, model)?.id == .transcriptEnd)
        model.view = .board
        #expect(AppCommand.routed(for: cmdDown, model) == nil, "the Board shows no transcript")
    }

    /// The outline (board 316): ⌥⌘↑ / ⌥⌘↓ step through the transcript's
    /// prompts while it shows – the Diff window's turn keys, so each scope
    /// keeps one meaning – and ⇧⌘O lists the turns; the Plan window takes the
    /// same keys for its headings.
    @Test func testOutlineKeys() throws {
        let prev = AppCommand.command(.previousPrompt), next = AppCommand.command(.nextPrompt), show = AppCommand.command(.showOutline)
        #expect(prev.shortcut == Shortcut(.up, [.command, .option]) && next.shortcut == Shortcut(.down, [.command, .option]))
        #expect(prev.shortcut == AppCommand.command(.previousTurn).shortcut && next.shortcut == AppCommand.command(.nextTurn).shortcut)
        #expect(prev.scope == .transcript && next.scope == .transcript && prev.owner == .previousTurn && next.owner == .nextTurn)
        #expect(prev.menu == .view && next.menu == .view)
        #expect(show.shortcut == Shortcut("o", [.command, .shift]) && show.menu == .go && show.owner == nil)

        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let cmdOptUp = try #require(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [.command, .option], timestamp: 0, windowNumber: 0, context: nil,
                                                     characters: "\u{F700}", charactersIgnoringModifiers: "\u{F700}", isARepeat: false, keyCode: 126))
        #expect(!prev.isEnabled(model) && !show.isEnabled(model), "no transcript on screen")
        #expect(AppCommand.routed(for: cmdOptUp, model) == nil)
        model.transcriptShown = true
        #expect(prev.isEnabled(model) && next.isEnabled(model) && show.isEnabled(model))
        #expect(AppCommand.routed(for: cmdOptUp, model)?.id == .previousPrompt)
        model.view = .board
        #expect(AppCommand.routed(for: cmdOptUp, model) == nil, "the Board shows no transcript")
    }

    /// A subagent opens in a lane beside the transcript. ⌘↩
    /// widens it only where the lane or a head has focus (Allow Once and
    /// Send Now keep it elsewhere), ⌥↑ ⌥↓ step through the tree, a nested
    /// one folds its parent to a rail, and the composer's chip puts a line
    /// naming the subagent before the prompt until it is removed.
    @Test func testLaneKeys() throws {
        let widen = AppCommand.command(.widenLane)
        #expect(widen.shortcut == Shortcut(.return) && widen.scope == .lane && widen.owner == .allowOnce && widen.menu == .session)
        let prev = AppCommand.command(.previousSubagent), next = AppCommand.command(.nextSubagent)
        #expect(prev.shortcut == Shortcut(.up, .option) && next.shortcut == Shortcut(.down, .option))
        #expect(prev.menu == .session && next.menu == .session)

        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2", subagents: Fixtures.subagents)
        let cmdReturn = try #require(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: .command, timestamp: 0, windowNumber: 0, context: nil,
                                                       characters: "\r", charactersIgnoringModifiers: "\r", isARepeat: false, keyCode: 36))
        #expect(!widen.isEnabled(model) && !next.isEnabled(model) && !prev.isEnabled(model), "no lane")
        #expect(model.composer(for: "shop/checkout-v2").sentText == model.composer(for: "shop/checkout-v2").promptText)

        model.showSubagents = true
        model.focusSubagent("agent-1")
        #expect(model.lanes.ids == ["agent-1"] && !model.showSubagents && !model.lanes.widened)
        #expect(widen.isEnabled(model), "the menu item, while a lane is open")
        #expect(AppCommand.routed(for: cmdReturn, model)?.id != .widenLane, "⌘↩ outside the lane is not the lane's")
        model.laneFocused = true
        #expect(model.activeScopes.contains(.lane) && AppCommand.routed(for: cmdReturn, model)?.id == .widenLane)
        widen.run(model)
        #expect(model.lanes.widened)
        widen.run(model)
        #expect(!model.lanes.widened)
        model.laneFocused = false

        // A subagent's head with focus: ⌘↩ opens its lane widened.
        model.headFocused("agent-2", true)
        #expect(AppCommand.routed(for: cmdReturn, model)?.id == .widenLane)
        AppCommand.routed(for: cmdReturn, model)?.run(model)
        #expect(model.lanes.ids == ["agent-2"] && model.lanes.widened)
        model.headFocused("agent-2", false)
        #expect(model.focusedHead == nil && !model.activeScopes.contains(.lane))

        // ⌥↑ ⌥↓ in the tree's order: agent-1, agent-1-b (its child), agent-2.
        #expect(next.isEnabled(model) == false && prev.isEnabled(model))
        prev.run(model)
        #expect(model.lanes.ids == ["agent-1-b"], "from an unrelated lane: it replaces the stack")
        #expect(model.lanes.widened, "stepping keeps the lane widened")
        prev.run(model)
        #expect(model.lanes.ids == ["agent-1"])
        #expect(!prev.isEnabled(model) && next.isEnabled(model))
        model.laneUp()
        #expect(model.lanes.isEmpty && !model.lanes.widened)

        // Nested: the parent folds to a rail, Esc steps back one level.
        model.focusSubagent("agent-1")
        model.focusSubagent("agent-1-b")
        #expect(model.lanes.rails == ["agent-1"] && model.lanes.open == "agent-1-b")
        model.laneUp()
        #expect(model.lanes.ids == ["agent-1"])

        // The chip: a line about the subagent before the prompt, until removed.
        let c = model.composer(for: "shop/checkout-v2")
        c.setDraft("skip src/legacy")
        #expect(model.laneMention == "Find every caller of lineTax()")
        #expect(c.sentText == ComposerModel.mentioning("Find every caller of lineTax()", "skip src/legacy"))
        #expect(c.sentText.hasSuffix("\nskip src/legacy") && c.sentText.contains("Find every caller of lineTax()"))
        model.laneMentionOff = true
        #expect(c.sentText == "skip src/legacy" && model.laneMention == nil)
        model.focusSubagent("agent-2")
        #expect(model.laneMention == "Check the tax tests for per-line rounding", "another lane brings the chip back")

        // Another workspace closes the lane.
        model.select(ref: "shop/search-ui")
        #expect(model.lanes.isEmpty && model.focusedSubagent == nil)
    }

    /// Prune's `keep` is the daemon's API text; the sheet says it in the
    /// interface's words and keeps an unknown one as it came.
    @Test func testPruneKeepWords() {
        #expect(PruneSheet.keepWords("session active") == String(localized: "agent running", comment: "Prune sheet: a workspace stays while its agent runs"))
        #expect(PruneSheet.keepWords("uncommitted changes") == String(localized: "uncommitted changes", comment: "Prune sheet: a workspace stays for its uncommitted changes"))
        #expect(PruneSheet.keepWords("commits not merged in api") == String(localized: "commits not merged in \("api")", comment: "Prune sheet: a workspace stays for commits of a repo not in its base"))
        #expect(PruneSheet.keepWords("something new") == "something new")
    }

    /// Prune with Stop agents that wait: the Reason column says
    /// the agent beside the reason; an agent that works, asks or is handed
    /// off keeps its workspace.
    @Test func testPruneReasonWithAgents() {
        #expect(PruneSheet.reasonWords(PruneItem(workspace: "shop/a", reason: "pull request merged")) == "pull request merged")
        #expect(PruneSheet.reasonWords(PruneItem(workspace: "shop/a", reason: "pull request merged", stops: true))
                == "pull request merged · " + String(localized: "agent waits, stops", comment: "Prune sheet: the agent waits and prune stops it"))
        #expect(PruneSheet.reasonWords(PruneItem(workspace: "shop/a", reason: "branch merged", keep: "agent working"))
                == "branch merged · " + String(localized: "agent working", comment: "Prune sheet: a workspace stays while its agent is mid-turn"))
        #expect(PruneSheet.keepWords("approval waits") == String(localized: "an approval waits", comment: "Prune sheet: a workspace stays while an approval is open"))
        #expect(PruneSheet.keepWords("handed off") == String(localized: "handed off to your terminal", comment: "Prune sheet: a workspace stays while its agent runs in your terminal"))
        #expect(PruneSheet.reasonWords(PruneItem(workspace: "shop/a", reason: "never committed", keep: "uncommitted changes")) == "uncommitted changes",
                "a kept workspace that is not about its agent says why alone, as before")
    }

    /// The result line counts what was archived and names what
    /// stayed.
    @Test func testArchiveManyResultLine() {
        #expect(ArchiveManyModel.result(archived: 2, stayed: ["Tax on discounted items"]) == "archived 2 workspaces – Tax on discounted items stays")
        #expect(ArchiveManyModel.result(archived: 1, stayed: ["A", "B"]) == "archived 1 workspace – A and B stay")
        #expect(ArchiveManyModel.result(archived: 3, stayed: []) == "archived 3 workspaces")
    }

    /// A project's fold is remembered per project in the settings store,
    /// and so is its Archived group's (folded unless opened).
    @Test func testFoldedProjectsRemembered() {
        let store = MemoryStore()
        let model = AppModel(settings: AppSettings(store: store))
        model.foldedProjects.insert("shop")
        #expect(AppModel(settings: AppSettings(store: store)).foldedProjects == ["shop"])
        model.foldedProjects.remove("shop")
        #expect(AppModel(settings: AppSettings(store: store)).foldedProjects.isEmpty)
        #expect(model.archivedOpen.isEmpty, "the group is folded by default")
        model.archivedOpen.insert("shop")
        #expect(AppModel(settings: AppSettings(store: store)).archivedOpen == ["shop"])
    }

    /// View › Show Summaries is a setting with a checkmark: off by default,
    /// remembered by the app, no key, in the View menu.
    @Test func testShowSummaries() {
        let c = AppCommand.command(.showSummaries)
        #expect(c.menu == .view && c.shortcut == nil && c.key == nil && c.isOn != nil)
        let store = MemoryStore()
        let model = AppModel(settings: AppSettings(store: store))
        #expect(c.isOn?(model) == false, "off by default")
        c.run(model)
        #expect(c.isOn?(model) == true)
        #expect(AppModel(settings: AppSettings(store: store)).settings.sidebarSummaries, "remembered")
        c.run(model)
        #expect(c.isOn?(model) == false)
        #expect(!AppModel(settings: AppSettings(store: store)).settings.sidebarSummaries)
    }

    /// ⌘⌫ archives the workspace whose tree row has focus
    /// (scope `.workspace`, routed past Deny's menu item), main too (24d).
    /// An archived row shows its history and selects no
    /// workspace, so nothing acts on the one shown before; Restore… (no
    /// shortcut, ⇧⌘R stays Reclaim) and Copy Reference act on it.
    @Test func testArchiveAndRestoreFromTheTree() {
        let archive = AppCommand.command(.archive)
        #expect(archive.shortcut == Shortcut(.delete) && archive.scope == .workspace && archive.owner == .deny)
        let restore = AppCommand.command(.restore)
        #expect(restore.shortcut == nil && restore.key == nil && restore.menu == .workspace && restore.help == nil)
        #expect(AppCommand.command(.reclaim).shortcut == Shortcut("r", [.command, .shift]))

        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/search-ui")
        #expect(!m.activeScopes.contains(.workspace), "the session view keeps ⌘⌫")
        m.sidebarFocused = true
        #expect(m.activeScopes.contains(.workspace) && archive.isEnabled(m) && m.archivable?.ref == "shop/search-ui")
        #expect(!restore.isEnabled(m) && m.restorable == nil)
        let main = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/main")
        main.sidebarFocused = true
        #expect(main.activeScopes.contains(.workspace) && main.archivable?.ref == "shop/main", "main archives like a direct workspace")

        // Archived from the tree: the project's row takes the selection
        // and the archived row never comes back while the board lists it.
        m.archivedFromHere(ref: "shop/search-ui", project: "shop")
        #expect(m.justArchived.contains("shop/search-ui") && m.selectedRef != "shop/search-ui")

        m.stageHistory(Fixtures.taxHistory())
        #expect(m.selection == .archived(Fixtures.taxExport.id, project: "shop"))
        #expect(m.selectedRef == nil && m.selectedRow == nil && m.archivable == nil && !m.activeScopes.contains(.workspace))
        #expect(restore.isEnabled(m) && m.restorable?.id == Fixtures.taxExport.id)
        let copy = AppCommand.command(.copyPath)
        #expect(copy.isEnabled(m) && copy.title(for: m).key == "Copy Reference")
        #expect(!AppCommand.command(.commit).isEnabled(m) && !AppCommand.command(.rename).isEnabled(m))
        let offline = AppModel.staged(status: Fixtures.status, inbox: [], connection: .offline("gone"))
        offline.stageHistory(Fixtures.taxHistory())
        #expect(!restore.isEnabled(offline))

        // A workspace chosen elsewhere closes the history.
        m.select(ref: "shop/checkout-v2")
        #expect(m.history == nil && m.restorable == nil && copy.title(for: m).key == "Copy Path")
    }

    /// Archived rows show the day, the year only when it is
    /// another; the group counts “20+” while more are left.
    @Test func testArchivedDayAndCount() {
        let day = Fixtures.day(0, 10, 40)
        #expect(!ArchivedDay.text(day).contains(":") && ArchivedDay.withTime(day).hasPrefix(ArchivedDay.text(day) + " "))
        let lastYear = Calendar.current.date(byAdding: .year, value: -1, to: Fixtures.now)!
        let year = String(Calendar.current.component(.year, from: lastYear))
        #expect(ArchivedDay.text(Int(lastYear.timeIntervalSince1970) * 1000).contains(year))
        #expect(!ArchivedDay.text(day).contains(String(Calendar.current.component(.year, from: Fixtures.now))))
        #expect(ArchivedList(items: Fixtures.shopArchived, more: false, loaded: true).count == "7")
        #expect(ArchivedList(items: Fixtures.shopArchived, more: true, loaded: true).count == "7+")
    }

    /// Choosing a workspace in the tree marks the tree's row; any other
    /// way of selecting gives the mark back to Needs you.
    @Test func testTreeSelection() {
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        model.selection = .entry("shop/a")
        model.treeRef = "shop/a"
        model.selection = .entry("shop/a")
        #expect(model.treeRef == "shop/a", "the same row again keeps the tree's mark")
        model.selection = .entry("shop/b")
        #expect(model.treeRef == nil)
    }

    /// ⌃` in View: Show Terminal / Hide Terminal by the drawer's state,
    /// open or closed remembered in the settings store.
    @Test func testTerminalDrawerTitleFollowsState() {
        let store = MemoryStore()
        let model = AppModel(settings: AppSettings(store: store))
        let c = AppCommand.command(.terminalDrawer)
        #expect(c.ready && c.menu == .view && c.shortcut == Shortcut("`", .control))
        #expect(String(localized: c.title(for: model)) == String(localized: "Show Terminal"))
        // No workspace selected: opening lists nothing and connects nowhere.
        model.terminalDrawer.setOpen(true)
        #expect(String(localized: c.title(for: model)) == String(localized: "Hide Terminal"))
        #expect(store.bool(forKey: "terminalDrawerOpen"))
        #expect(TerminalDrawerModel(app: nil, store: store).isOpen, "the window opens with the drawer again")
        model.terminalDrawer.setOpen(false)
        #expect(String(localized: c.title(for: model)) == String(localized: "Show Terminal"))
        #expect(!c.isEnabled(model), "no session shown")
    }

    /// The strip by keyboard (WP6): View › Rename Terminal… and
    /// Close Terminal act on the focused tab, else the selected one; `e`
    /// and `x` are the strip's own (elsewhere Acknowledge and Deny), ⌘W
    /// stays the window's in the menu bar. Close asks while it runs.
    @MainActor
    @Test func testTerminalStripKeys() {
        let rename = AppCommand.command(.renameTerminal)
        let close = AppCommand.command(.closeTerminal)
        #expect(rename.menu == .view && close.menu == .view && rename.ready && close.ready)
        #expect(rename.shortcut == nil && close.shortcut == nil, "⌘W stays File › Close in the menu bar")
        #expect(rename.key == "e" && close.key == "x" && rename.scope == .terminalStrip && close.scope == .terminalStrip)
        #expect(AppCommand.forKey("x", scopes: [.main, .approvalCard])?.id == .deny, "outside the strip x stays Deny")
        #expect(AppCommand.forKey("e", scopes: [.main])?.id == .acknowledge)

        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let d = model.terminalDrawer
        let run = TerminalInfo(id: "1", name: "run", running: true)
        let shell = TerminalInfo(id: "2", name: "shell", exitCode: 0, startedAt: 1)
        d.stage(ref: "shop/checkout-v2", terminals: [run, shell], selected: "1", text: [:])
        #expect(!close.isEnabled(model) && !d.focusStrip(), "no strip shown")
        d.stripShown = true
        #expect(d.target?.id == "1" && close.isEnabled(model), "the selected tab")
        #expect(d.focusStrip())
        d.setStripFocused(true, tabs: d.shownTabs)
        #expect(d.cursorID == "1", "the ring starts on the selected tab")
        d.moveCursor(1, tabs: d.shownTabs)
        d.moveCursor(1, tabs: d.shownTabs)
        #expect(d.cursorID == "2" && d.target?.id == "2", "→ stops at the end; the menu acts on the focused tab")
        rename.run(model)
        #expect(d.renamingID == "2")
        d.moveCursor(-1, tabs: d.shownTabs)
        close.run(model)
        #expect(d.confirmClose?.id == "1", "a running terminal asks before it is stopped")
        d.setStripFocused(false, tabs: [])
        #expect(d.target?.id == "1")

        #expect(TerminalStrip.voice(run, port: 10040, index: 0, of: 2).contains("10040"))
        #expect(!TerminalStrip.voice(shell, port: 10040, index: 1, of: 2).contains("10040"))
    }

    /// `x` on an ended tab: it leaves and the ring goes to the tab in its
    /// place (the next, else the one before), so the strip keeps working;
    /// with the strip focused the menu never acts on another tab.
    @MainActor
    @Test func closingMovesTheRing() async {
        let ids = ["a", "b", "c"].map { TerminalInfo(id: $0, name: $0) }
        #expect(TerminalDrawerModel.neighbour(of: "b", in: ids) == "c")
        #expect(TerminalDrawerModel.neighbour(of: "c", in: ids) == "b")
        #expect(TerminalDrawerModel.neighbour(of: "a", in: Array(ids.prefix(1))) == nil)

        let model = AppModel.staged(status: Fixtures.status, inbox: [], selected: "shop/checkout-v2")
        let d = model.terminalDrawer
        let run = TerminalInfo(id: "1", name: "run", running: true)
        let shell = TerminalInfo(id: "2", name: "shell", exitCode: 0, startedAt: 1)
        let logs = TerminalInfo(id: "3", name: "logs", exitCode: 0, startedAt: 1)
        d.stage(ref: "shop/checkout-v2", terminals: [run, shell, logs], selected: "1", text: [:])
        d.stripShown = true
        d.setStripFocused(true, tabs: d.shownTabs)
        let order = d.shownTabs.map(\.id)
        let ended = order.firstIndex(of: "2") ?? 0
        d.cursorID = "2"
        await d.closeTab(shell)
        #expect(!d.shownTabs.contains { $0.id == "2" })
        let left = order.filter { $0 != "2" }
        #expect(d.cursorID == left[min(ended, left.count - 1)], "the ring takes the closed tab's place")
        #expect(d.target?.id == d.cursorID)
        d.cursorID = nil
        #expect(d.target == nil, "focused without a ring: nothing to close, not the selected tab")

        // A close asked while running, confirmed after the terminal ended:
        // looked up again, the tab just leaves.
        d.cursorID = "3"
        d.confirmClose = TerminalInfo(id: "3", name: "logs", running: true)
        await d.confirmCloseNow()
        #expect(!d.shownTabs.contains { $0.id == "3" } && d.cursorID == "1")
    }

    /// Default in the Agent menu: the project's model and effort for its
    /// own harness, the agent's own for another; Create sends nothing then.
    @MainActor
    @Test func agentDefaultsSendNothing() {
        let draft = NewWorkspaceDraft(staged: "shop", config: Fixtures.shopConfig, preview: nil, branches: [])
        draft.start.model = "sonnet"
        draft.start.effort = "low"
        #expect(draft.params(prompt: "x").model == "sonnet")
        draft.start.model = ""
        draft.start.effort = ""
        #expect(draft.model == "opus" && draft.effort == "high" && draft.defaultModel == "opus")
        let p = draft.params(prompt: "x")
        #expect(p.model.isEmpty && p.effort.isEmpty, "Default sends none: the daemon applies the project's")
        draft.choose(harness: "opencode")
        #expect(draft.defaultModel.isEmpty && draft.model.isEmpty, "another harness: the agent's own")
    }

    /// A subagent's row from the `session.subagent` event has no paths:
    /// merged into the shown rows, it keeps the paths known for it.
    @Test func subagentRowsKeepTheirPaths() {
        let old = [Subagent(id: "a", status: "running", paths: ["notes.md"]), Subagent(id: "b", paths: [])]
        let new = [Subagent(id: "a", status: "done"), Subagent(id: "b", paths: ["x.md"]), Subagent(id: "c")]
        let merged = SessionModel.merge(old, new)
        #expect(merged.map(\.paths) == [["notes.md"], ["x.md"], []])
        #expect(merged[0].status == "done", "everything else is the new row's")
    }

    /// `Subagent.paths` are relative to the workspace's folder: the repo
    /// that holds one and the path in it; one outside every repo has none.
    @MainActor
    @Test func subagentPathsFindTheirRepo() throws {
        let w = Workspace(path: "/w", repos: [WorkspaceRepo(repoId: "web", path: "/w/web"), WorkspaceRepo(repoId: "api", path: "/w/api")])
        let (repo, rel) = try #require(AppModel.repoFile("web/src/a.ts", in: w))
        #expect(repo.repoId == "web" && rel == "src/a.ts")
        #expect(AppModel.repoFile("/w/api/go.mod", in: w)?.1 == "go.mod")
        #expect(AppModel.repoFile("notes.md", in: w) == nil)
        let single = Workspace(path: "/w/web", repos: [WorkspaceRepo(repoId: "web", path: "/w/web")])
        #expect(AppModel.repoFile("notes.md", in: single)?.1 == "notes.md")
    }

    /// Settings › Approvals: the tester's trace marks the rule that
    /// decided and the allows a chained command passed.
    @MainActor
    @Test func testTraceMarksTheRules() {
        let r = PolicyTestResult(action: PolicyAction.deny, rule: 3, trace: [
            RuleCheck(rule: 0, outcome: RuleOutcome.kind), RuleCheck(rule: 1, outcome: RuleOutcome.chained), RuleCheck(rule: 3, outcome: RuleOutcome.match),
        ])
        #expect(PolicySettings.traceMark(rule: 0, r) == nil)
        #expect(PolicySettings.traceMark(rule: 1, r)?.decided == false)
        #expect(PolicySettings.traceMark(rule: 3, r)?.decided == true)
        #expect(PolicySettings.traceMark(rule: 2, r) == nil, "not reached")
        let stop = PolicyTestResult(action: PolicyAction.allow, rule: -1, trace: [RuleCheck(rule: -1, outcome: RuleOutcome.match, stop: StopID.auto)])
        #expect(PolicySettings.traceMark(rule: -1, stop) == nil, "the stop's entry marks no rule")
    }

    /// A `!` run's tab is the command's first word (D0); tabs go shell,
    /// run, setup, then the rest by start.
    @Test func testTerminalDrawerTabs() {
        #expect(TerminalDrawerModel.tabName(for: "npm run dev") == "npm")
        #expect(TerminalDrawerModel.tabName(for: "!./bin/test -v") == "test")
        #expect(TerminalDrawerModel.tabName(for: "FOO=1 BAR=2 go test ./...") == "go")
        #expect(TerminalDrawerModel.tabName(for: "  ") == "shell")
        #expect(TerminalDrawerModel.uniqueName("npm", taken: ["shell", "run"]) == "npm")
        #expect(TerminalDrawerModel.uniqueName("npm", taken: ["npm", "npm-2"]) == "npm-3")
        // What the daemon takes as a name: no spaces or colons, not a script's.
        #expect(TerminalDrawerModel.tabName(for: "(cd web; make)") == "cd")
        #expect(TerminalDrawerModel.tabName(for: "run --fast") == "shell")
        #expect(TerminalDrawerModel.tabName(for: "_x:y") == "xy")
        #expect(TerminalDrawerModel.tabName(for: String(repeating: "a", count: 60)).count == 36)
        #expect(TerminalDrawerModel.runningNames([TerminalInfo(name: "shell", running: true), TerminalInfo(name: "npm")]) == ["shell"])
        let order = TerminalDrawerModel.ordered([TerminalInfo(id: "4", name: "npm", startedAt: 9), TerminalInfo(id: "3", name: "setup"),
                                                 TerminalInfo(id: "2", name: "run"), TerminalInfo(id: "5", name: "go", startedAt: 3),
                                                 TerminalInfo(id: "1", name: "shell")])
        #expect(order.map(\.id) == ["2", "1", "3", "5", "4"])
        #expect(TerminalDrawer.facts(TerminalInfo(name: "run", command: ["npm", "run", "dev"], running: true), port: 10040) == "npm run dev · :10040")
        #expect(TerminalDrawer.facts(TerminalInfo(name: "shell", command: ["/bin/zsh", "-l"], running: true), port: 10040) == "zsh")
        #expect(TerminalDrawer.facts(TerminalInfo(name: "npm", command: ["/bin/zsh", "-lc", "npm test"], running: true), port: 10040) == "npm test")
    }

    /// Every ready command in a menu runs only when it may: `run` checks
    /// `isEnabled` itself, as menus can be stale.
    @Test func testRunChecksEnabled() {
        var ran = false
        let c = AppCommand(id: .about, title: "x", isEnabled: { _ in false }, perform: { _ in ran = true })
        c.run(AppModel(settings: AppSettings()))
        #expect(!ran)
    }

    /// Single keys never fire while text is typed: a Board card's Reply…
    /// field (CardReply) gets “z”, “p” and “v” as letters.
    @MainActor
    @Test func singleKeysSkipEditableText() {
        let model = AppModel(settings: AppSettings(store: MemoryStore()))
        model.settings.singleKeyShortcuts = true
        func ignored(_ r: KeyPress.Result) -> Bool { if case .ignored = r { return true }; return false }
        let field = NSTextView()
        field.isEditable = true
        for key in ["z", "p", "v"] {
            #expect(ignored(SingleKeys.handle(key, modifiers: [], model: model, scopes: Set(CommandScope.allCases), firstResponder: field)), "\(key) in a field")
        }
        // Out of the field, p is Reply; a read-only text view is no field.
        field.isEditable = false
        #expect(!ignored(SingleKeys.handle("p", modifiers: [], model: model, scopes: [.main], firstResponder: field)))
        #expect(!ignored(SingleKeys.handle("p", modifiers: [], model: model, scopes: [.main], firstResponder: nil)))
    }

    /// A branch whose tip is in base is safe to delete (`landed`), but
    /// with uncommitted changes in its worktree its work has not landed:
    /// Project › Git, the Board card and the project detail must not say
    /// “landed” or “can be pruned” for it.
    @Test func testLandedNeedsNoChangesLeft() {
        let clean = WorkspaceRepo(repoId: "web", branch: "sulky/a", base: "main", isWorktree: true, isGit: true, landed: true, landedBy: "base", ownCommits: true)
        let dirty = WorkspaceRepo(repoId: "web", branch: "sulky/b", base: "main", isWorktree: true, isGit: true, added: 321, changed: 4, landed: true, landedBy: "base", ownCommits: true)
        // A fresh worktree: its branch is its base, nothing of its own.
        let fresh = WorkspaceRepo(repoId: "web", branch: "sulky/c", base: "main", isWorktree: true, isGit: true, landed: true, landedBy: "base")
        var merged = fresh
        merged.prState = "merged"
        #expect(clean.workLanded)
        #expect(!dirty.workLanded)
        #expect(!fresh.workLanded && fresh.nothingLeft, "a fresh worktree never reads landed")
        #expect(merged.workLanded, "a merged pull request is work that landed")
        #expect(WorkspaceRepo.workspaceLanded(kind: "worktree", [clean, fresh]), "an untouched repo beside one that landed")
        #expect(!WorkspaceRepo.workspaceLanded(kind: "worktree", [fresh]))
        #expect(!WorkspaceRepo.workspaceLanded(kind: "direct", [clean]))
        let ws = [Workspace(projectId: "web", name: "b", kind: "worktree", repos: [dirty]),
                  Workspace(projectId: "web", name: "a", kind: "worktree", repos: [clean])]
        // Landed rows sort last; the dirty one stays with the open work.
        #expect(ProjectGit.lines(workspaces: ws, orphans: [], conflicts: [:]).map(\.workspace) == ["b", "a"])
    }

    /// The commit's trailer flags: `trailer` only against a project known
    /// to say no; unknown, the switch on sends nothing (the project
    /// decides), off sends `no_trailer`.
    @Test func commitTrailerFlags() {
        #expect(CommitModel.flags(trailers: true, projectTrailers: true, projectKnown: true) == (false, false))
        #expect(CommitModel.flags(trailers: true, projectTrailers: false, projectKnown: true) == (false, true))
        #expect(CommitModel.flags(trailers: false, projectTrailers: true, projectKnown: true) == (true, false))
        #expect(CommitModel.flags(trailers: true, projectTrailers: true, projectKnown: false) == (false, false))
        #expect(CommitModel.flags(trailers: true, projectTrailers: false, projectKnown: false) == (false, false))
        #expect(CommitModel.flags(trailers: false, projectTrailers: true, projectKnown: false) == (true, false))
        #expect(!CommitModel.check("web/a", projectKnown: false).trailer && CommitModel.check("web/a", projectKnown: true).trailer)
    }

    /// A trailer an agent added since the dry run stops the commit, as
    /// changed files do, while the switch is on; off, it does not matter.
    @Test func commitContentsIncludeTrailers() {
        let files = [RepoCommit(repo: "web", files: ["a.md"])]
        let shown = WorkspaceCommitResult(commits: files, trailers: ["Assisted-by: Claude Code opus"])
        let fresh = WorkspaceCommitResult(commits: files, trailers: ["Assisted-by: Claude Code opus", "Assisted-by: OpenCode sonnet"])
        #expect(CommitModel.contents(fresh, trailers: true) != CommitModel.contents(shown, trailers: true))
        #expect(CommitModel.contents(fresh, trailers: false) == CommitModel.contents(shown, trailers: false))
    }

    /// The Changes patch is read again when a turn ends, not on every
    /// state change (an approval inside a turn is none).
    @Test func filesReloadThePatchWhenATurnEnds() {
        #expect(FileBrowsing.turnEnded(SessionState.running, SessionState.awaitingInput))
        #expect(FileBrowsing.turnEnded(SessionState.running, SessionState.error))
        #expect(!FileBrowsing.turnEnded(SessionState.running, SessionState.needsApproval))
        #expect(!FileBrowsing.turnEnded(SessionState.needsApproval, SessionState.running))
        #expect(!FileBrowsing.turnEnded(SessionState.awaitingInput, SessionState.awaitingInput))
    }

    /// One state, one word: the Board card asks with the daemon's inbox
    /// entry, so a finished turn reads “Turn ended” there as in the
    /// sidebar, not “Question”; without an entry it falls back to the row.
    @Test func testBoardCardAsksLikeTheSidebar() throws {
        let s = Session(id: "s1", state: SessionState.awaitingInput, stateSince: 1, lastSummary: "planned 3")
        let row = BoardRow(project: Project(id: "shop"), workspace: Workspace(id: "w1", projectId: "shop", name: "a"), session: s)
        let entry = InboxEntry(projectId: "shop", workspace: "shop/a", sessionId: "s1", state: SessionState.awaitingInput, since: 1, summary: "planned 3",
                               id: "session:s1", review: InboxReview(kind: ReviewKind.turnEnded, files: 0))
        let card = try #require(BoardCard.askEntry(row, inbox: [entry]))
        let sidebar = Ask.of(entry)
        #expect(Ask.of(card).label.map { String(localized: $0) } == sidebar.label.map { String(localized: $0) })
        #expect(sidebar.label.map { String(localized: $0) } == String(localized: StateStyle.turnEnded))
        #expect(Ask.of(card).detail.plain == sidebar.detail.plain)
        // An entry from another state (not refreshed yet) is not used.
        let stale = InboxEntry(workspace: "shop/a", sessionId: "s1", state: SessionState.needsApproval, review: nil)
        let fallback = try #require(BoardCard.askEntry(row, inbox: [stale]))
        #expect(fallback.review == nil && fallback.state == SessionState.awaitingInput)
    }
}
