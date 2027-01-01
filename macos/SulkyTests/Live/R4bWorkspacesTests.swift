import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// New Workspace, New Project, Start Session,
/// Archive with its dry run, and Prune – the sheets' models against the
/// daemon.
@Suite(.serialized)
struct R4bWorkspacesTests {
    /// What New Workspace says is the daemon's dry run – repos, a reused
    /// branch, the port block – and the daemon then does just that.
    @Test func newWorkspacePreviewMatchesTheDaemon() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.copyFiles = [".env"]
        o.projects = [web]
        try await withApp(o) { d, model, api in
            try d.write(".env", "SECRET=1\n", in: d.repo)
            let ports = try await api.call(SulkyMethods.configDaemon)
            // Before you type: the placeholder's dry run, the branch as sulky/….
            let blank = try await NewWorkspacePreview.load(model.client, project: "web", name: "").get()
            #expect(NewWorkspacePreview.repos(blank, name: "").plain == "web – a worktree on sulky/… from main")
            let preview = try await NewWorkspacePreview.load(model.client, project: "web", name: "p1").get()
            #expect(preview.id.isEmpty, "a dry run creates nothing")
            #expect(NewWorkspacePreview.repos(preview, name: "p1").plain == "web – a worktree on sulky/p1 from main")
            let block = try #require(NewWorkspacePreview.portBlock(preview, ports))
            #expect(block.lowerBound >= d.portRange.0 && block.count == 10)
            // A name the daemon refuses says why.
            if case .success = await NewWorkspacePreview.load(model.client, project: "web", name: "Not Valid") { Issue.record("an invalid name passed the dry run") }

            #expect(await model.createWorkspace(project: "web", name: "p1", start: nil))
            try await waitUntil("the workspace") { model.row("web/p1")?.workspace.state == WorkspaceState.ready }
            let ws = try #require(model.row("web/p1")?.workspace)
            #expect(ws.portBase == block.lowerBound)
            #expect(ws.repos.first?.branch == "sulky/p1")
            let path = try #require(ws.repos.first?.path)
            #expect(FileManager.default.fileExists(atPath: path + "/.env"), "copy_files copied")
            #expect(model.selection == .entry("web/p1"))
            // A taken name is refused too.
            if case .success = await NewWorkspacePreview.load(model.client, project: "web", name: "p1") { Issue.record("a taken name passed the dry run") }

            // The port is handed to the agent.
            try await startSession(api, workspace: "web/p1", prompt: "ENV", create: false)
            try await waitUntil("the agent's port") { model.row("web/p1")?.session?.lastSummary == "PORT=\(block.lowerBound)" }

            // A branch of that name exists (an archived workspace's): reused.
            _ = try await d.git(d.repo, "branch", "sulky/old")
            let reused = try await NewWorkspacePreview.load(model.client, project: "web", name: "old").get()
            #expect(reused.repos.first?.reused == true)
            #expect(NewWorkspacePreview.repos(reused, name: "old").plain == "web – a worktree on the existing branch sulky/old (reused)")
        }
    }

    /// ↩ with nothing typed (board 501): the daemon names the workspace
    /// with a word, makes sulky/<word> and starts no agent; the dry run
    /// already says the word, and the first prompt renames the branch.
    @Test func createWithNothingTypedOpensTheWorkspaceWithoutAnAgent() async throws {
        try await withApp { d, model, api in
            let draft = NewWorkspaceDraft(project: "web", fixed: true, app: model)
            await draft.refreshPreview(prompt: "")
            #expect(draft.newBranchName == "sulky/linden", "the dry run names the word")
            #expect(await draft.create(prompt: "", attachments: []))
            try await waitUntil("the workspace") { model.row("web/linden")?.workspace.state == WorkspaceState.ready }
            let row = try #require(model.row("web/linden"))
            #expect(row.workspace.branchAuto && row.workspace.repos.first?.branch == "sulky/linden")
            #expect(row.session == nil, "no agent starts")
            #expect(model.selection == .entry("web/linden"))
            // The first prompt starts the agent and names the branch once.
            _ = try await startSession(api, workspace: "web/linden", prompt: "round shipping", create: false)
            try await waitUntil("the branch is renamed") { model.row("web/linden")?.workspace.repos.first?.branch == "sulky/round-shipping" }
            #expect(model.row("web/linden")?.workspace.branchAuto == false)
        }
    }

    /// New Workspace with a setup script and a first prompt: the daemon
    /// holds the start (`after_setup`) and starts the session once setup is
    /// ready; after a failed setup the start waits for a rerun that works.
    @Test func setupThenFirstPromptStartsSessionOrNot() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.setup = "sleep 2; echo ready"
        var bad = DaemonFixture.Project.web
        bad.id = "bad"
        bad.repos = ["bad"]
        bad.setup = "test -f fixed || { echo broken; exit 7; }"
        o.projects = [web, bad]
        try await withApp(o) { d, model, api in
            #expect(await model.createWorkspace(project: "web", name: "s", start: SessionStartParams(prompt: "hello")))
            #expect(model.result?.text.contains("the agent starts when setup is ready") == true)
            try await waitUntil("the start held") { model.row("web/s")?.workspace.startPending == true }
            try await waitUntil("the session after setup") { model.row("web/s")?.session?.lastSummary == "echo: hello" }
            #expect(model.row("web/s")?.workspace.startPending == false)

            #expect(await model.createWorkspace(project: "bad", name: "f", start: SessionStartParams(prompt: "again")))
            try await waitUntil("the setup failed") { model.entry("bad/f")?.state == SessionState.setupFailed }
            #expect(model.row("bad/f")?.session == nil)
            #expect(model.row("bad/f")?.workspace.startPending == true, "the start waits for the next run")

            // Fixed, the rerun starts the held session.
            let path = try #require(model.row("bad/f")?.workspace.path)
            try d.write("fixed", "", in: path)
            _ = try await api.call(SulkyMethods.workspaceSetup, WorkspaceRef(workspace: "bad/f"))
            try await waitUntil("the session after the rerun") { model.row("bad/f")?.session?.lastSummary == "echo: again" }
            #expect(model.row("bad/f")?.workspace.startPending == false)
        }
    }

    /// Without a project, ⌘N opens New Project instead of New Workspace.
    @Test func newWithoutProjectsOpensNewProject() async throws {
        var o = DaemonFixture.Options()
        o.projects = []
        try await withApp(o) { d, model, api in
            #expect(model.projects.isEmpty)
            let new = try #require(AppCommand.all.first { $0.id == .newWorkspace })
            new.run(model)
            #expect(model.showNewProject && model.creating == nil)
        }
        try await withApp { d, model, api in
            let new = try #require(AppCommand.all.first { $0.id == .newWorkspace })
            new.run(model)
            #expect(model.creating?.project == "web" && !model.showNewProject)
        }
    }

    /// New Project's folder line: a git folder shows its branch, a plain
    /// folder is referenced; the project's instructions are named.
    @Test func newProjectFolderWithAndWithoutGit() async throws {
        try await withApp { d, model, api in
            let git = try await d.createRepo("shop")
            let plain = d.home + "/repos/notes"
            try FileManager.default.createDirectory(atPath: plain, withIntermediateDirectories: true)
            // The sheet's one way to look at a folder: the daemon's.
            let gitFacts = try #require(await model.inspect(path: git))
            #expect(NewProjectSheet.rowLabel(gitFacts.label) == "git · main" && gitFacts.problem == nil)
            let plainFacts = try #require(await model.inspect(path: plain))
            #expect(plainFacts.label == .noGit && NewProjectSheet.rowLabel(plainFacts.label) == "no git – referenced")
            let missing = try #require(await model.inspect(path: d.home + "/repos/nope"))
            #expect(missing.problem == .missing)

            let (p, err) = await model.addProject(ProjectAddParams(id: "shop", harness: "fake",
                                                                   repos: [ProjectRepo(name: "shop", path: git), ProjectRepo(name: "notes", path: plain)]))
            #expect(p != nil && err == nil)
            #expect(model.result?.text.contains("added project shop") == true)
            try await waitUntil("in the sidebar") { model.projects.contains { $0.id == "shop" } }
        }
    }

    /// Start Session with a model and effort of your own: the session's
    /// pill shows them; the billing line names an API-key harness.
    @Test func startWithModelAndEffortShowsOnThePill() async throws {
        try await withApp { d, model, api in
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "x"))
            try await waitUntil("the workspace") { model.row("web/x") != nil }
            model.select(ref: "web/x")
            #expect(await model.session.send("hello", attachments: [], start: StartChoice(model: "m1", effort: "low")))
            try await waitUntil("the session with its options") {
                model.session.session?.model == "m1" && model.session.session?.effort == "low"
            }
            #expect(model.session.session?.modelName == "Fake M1")
            #expect(StartChoice(model: "m1", effort: "low").summary(options: nil).contains("m1"))
            // What the harness offers comes from harness.list once a session ran.
            await model.loadOptions(harness: "fake")
            let offered = try #require(model.harnessOptions["fake"])
            #expect(StartChoice(harness: "fake", model: "m1", effort: "low").summary(options: offered).contains("Fake M1"))
        }
        let key = HarnessInfo(name: "opencode", auth: "api_key", keyEnv: "ANTHROPIC_API_KEY", keyStored: true)
        #expect(StartAuth.billing(key) == "OpenCode bills this workspace to the key in your keychain (ANTHROPIC_API_KEY).")
        #expect(StartAuth.billing(HarnessInfo(name: "opencode", auth: "api_key"))?.contains("no key is stored") == true)
        #expect(StartAuth.billing(HarnessInfo(name: "claude", auth: "subscription")) == nil)
    }

    /// An agent mid-turn stops with the archive – a yellow
    /// line, Archive on – and the workspace is gone afterwards.
    @Test func archiveStopsAnAgentMidTurn() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "HANG")
            try await waitUntil("running") { model.row("web/a")?.session?.state == SessionState.running }
            let a = model.archiveModel(for: "web/a")
            await a.load()
            await a.check()
            #expect(a.lines.first?.color == Palette.yellow)
            #expect(a.lines.first?.text == "agent working – stops mid-turn, the turn ends unfinished")
            #expect(a.canArchive && a.forceable.isEmpty)
            #expect(a.consequence.hasPrefix("Stops its agent and terminals, removes the worktrees and frees ports"))
            #expect(await a.archive())
            #expect(model.result?.text == "archived web/a")
            try await waitUntil("the workspace is gone") { model.row("web/a") == nil }
        }
    }

    /// An agent that waits for you stops with the archive, green.
    @Test func archiveStopsAnAgentThatWaits() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            // Awaiting input alone can be the moment after the handshake,
            // before the first turn: wait for its answer too.
            try await waitUntil("waiting") {
                let s = model.row("web/a")?.session
                return s?.state == SessionState.awaitingInput && s?.lastSummary == "echo: hello"
            }
            let a = model.archiveModel(for: "web/a")
            await a.check()
            #expect(a.lines.first?.color == Palette.ok)
            #expect(a.lines.first?.text == "agent waits for you – stops when you archive")
            #expect(a.canArchive)
            #expect(await a.archive())
            try await waitUntil("the workspace is gone") { model.row("web/a") == nil }
        }
    }

    /// An open approval still refuses: the red line, Archive off.
    @Test func archiveRefusesAnOpenApproval() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            try await waitUntil("the approval") { model.row("web/a")?.approvals.contains(where: \.isOpen) == true }
            let a = model.archiveModel(for: "web/a")
            await a.check()
            #expect(a.lines.first?.color == Palette.red)
            #expect(a.lines.first?.text == "an approval waits – answer it first")
            #expect(!a.canArchive)
            _ = try await api.call(SulkyMethods.sessionCancel, Target(workspace: "web/a"))
        }
    }

    /// Main archives like a direct workspace – the folders stay,
    /// no Force or Delete branch – and a fresh main takes its place, selected;
    /// the old one is under Archived.
    @Test func archiveMainStartsAFreshMain() async throws {
        try await withApp { d, model, api in
            let old = try #require(model.row("web/main")?.workspace.id)
            let a = model.archiveModel(for: "web/main")
            await a.load()
            await a.check()
            #expect(a.keepsFolders && a.forceable.isEmpty && !a.hasBranches)
            #expect(a.consequence.hasPrefix("Your folder is the project folder: sulky leaves"))
            #expect(a.lines.map(\.text) == ["agent idle", "the folders stay – nothing in them is discarded"])
            #expect(a.canArchive)
            #expect(await a.archive())
            #expect(model.result?.text == "cleared the folder conversation in web – see Archived")
            try await waitUntil("a fresh main") { model.row("web/main").map { $0.workspace.id != old } == true }
            #expect(model.selection == .entry("web/main"))
            try await waitUntil("the old main under Archived") {
                await model.refreshArchived()
                await model.loadArchived("web")
                return model.archived["web"]?.items.contains { $0.id == old } == true
            }
            // The folder is untouched.
            #expect(FileManager.default.fileExists(atPath: d.repo))
        }
    }

    /// A worktree that passes every check goes without the sheet and Undo
    /// brings it back with its branch; one with uncommitted changes opens the
    /// sheet instead.
    @Test func quickArchiveAndUndo() async throws {
        try await withApp { d, model, api in
            for n in ["q", "dirty"] { _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: n)) }
            try await waitUntil("both ready") { ["q", "dirty"].allSatisfy { model.row("web/\($0)")?.workspace.state == WorkspaceState.ready } }
            let title = try #require(model.row("web/q")?.workspace.displayTitle)
            let branch = try #require(model.row("web/q")?.workspace.repos.first?.branch)

            await model.archiveQuick(ref: "web/q")
            #expect(model.archiveRef == nil)
            #expect(model.archiveUndo?.entries.map(\.title) == [title])
            try await waitUntil("gone from the board") { model.row("web/q") == nil }

            await model.undoArchive()
            #expect(model.archiveUndo == nil)
            try await waitUntil("back") { model.row("web/q")?.workspace.state == WorkspaceState.ready }
            #expect(model.row("web/q")?.workspace.repos.first?.branch == branch, "back on the archived branch")

            // Uncommitted work: today's sheet.
            let path = try #require(model.row("web/dirty")?.workspace.repos.first?.path)
            try "x".write(toFile: path + "/new.txt", atomically: true, encoding: .utf8)
            await model.archiveQuick(ref: "web/dirty")
            #expect(model.archiveRef == "web/dirty")
            #expect(model.row("web/dirty") != nil)
        }
    }

    /// ⌘-click and ⇧-click select several rows, ⌘⌫ asks for
    /// Archive N…, and a click or esc leaves it.
    @Test func severalWorkspacesSelect() async throws {
        try await withApp { d, model, api in
            for n in ["a", "b", "c"] { _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: n)) }
            try await waitUntil("three workspaces") { ["a", "b", "c"].allSatisfy { model.row("web/\($0)")?.workspace.state == WorkspaceState.ready } }
            model.openTreeRow(.workspace("web/a"))
            model.sidebarFocused = true
            #expect(model.clickTreeRow(.workspace("web/c"), command: true, shift: false) == nil)
            #expect(model.multi.isMultiple && model.multi.contains(.workspace("web/a")) && model.multi.contains(.workspace("web/c")))
            #expect(model.multiWorkspaces.map(\.ref).sorted() == ["web/a", "web/c"])
            #expect(model.activeScopes.contains(.workspace) && !model.activeScopes.contains(.composer))
            #expect(model.archivesMany)
            AppCommand.command(.archive).run(model)
            #expect(model.archiveMany?.sorted() == ["web/a", "web/c"] && model.archiveRef == nil)
            model.archiveMany = nil
            // A plain selection elsewhere leaves it.
            model.openTreeRow(.workspace("web/b"))
            #expect(model.multi.isEmpty)
            model.openTreeRow(.workspace("web/a"))
            _ = model.clickTreeRow(.workspace("web/c"), command: false, shift: true)
            #expect(model.multi.rows.count == 3, "the range a…c")
            model.deselectMany()
            #expect(!model.multi.isMultiple)
        }
    }

    /// One sheet for several – each as if alone: an agent that
    /// waits stops, uncommitted changes stay unless Force; the button counts
    /// what goes, and what stayed stays selected.
    @Test func archiveSeveralAtOnce() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("waiting") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "c"))
            try await waitUntil("b and c") { ["b", "c"].allSatisfy { model.row("web/\($0)")?.workspace.state == WorkspaceState.ready } }
            try await retitle(api, model, "web/a", "Alpha")
            try await retitle(api, model, "web/b", "Bravo")
            try await retitle(api, model, "web/c", "Charlie")
            let path = try #require(model.row("web/c")?.workspace.repos.first?.path)
            try d.write("draft.txt", "wip\n", in: path)

            model.openTreeRow(.workspace("web/a"))
            _ = model.clickTreeRow(.workspace("web/b"), command: true, shift: false)
            _ = model.clickTreeRow(.workspace("web/c"), command: true, shift: false)
            let many = ArchiveManyModel(model: model, refs: model.multiWorkspaces.map(\.ref))
            await many.load()
            await many.check()
            // Newest first, as the tree lists them.
            #expect(many.entries.map(\.title) == ["Charlie", "Bravo", "Alpha"])
            #expect(many.buttonCount == 2 && many.canArchive)
            #expect(many.lines(many.entries[2]).first?.text == "agent waits for you – stops when you archive")
            #expect(many.forceable && many.forceConsequence == "discards uncommitted changes in Charlie")
            #expect(many.stayNote.hasPrefix("Charlie stays: uncommitted changes"))
            #expect(await many.archive())
            #expect(model.result?.text == "archived 2 workspaces – Charlie stays")
            try await waitUntil("a and b are gone") { model.row("web/a") == nil && model.row("web/b") == nil && model.row("web/c") != nil }
            #expect(model.selection == .entry("web/c") && model.multi.isEmpty, "one that stayed opens as usual")

            // With Force the last goes too.
            let rest = ArchiveManyModel(model: model, refs: ["web/c"])
            rest.force = true
            await rest.check()
            #expect(rest.buttonCount == 1 && rest.canArchive)
            #expect(await rest.archive())
            #expect(model.result?.text == "archived 1 workspace")
            try await waitUntil("c is gone") { model.row("web/c") == nil }
        }
    }

    /// Purge N Histories…: the archived rows of a selection, one purge
    /// after the other; the purged leave, what failed stays and is named.
    @Test func purgeSeveralArchivesAtOnce() async throws {
        try await withApp { d, model, api in
            for n in ["a", "b", "c"] { _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: n)) }
            try await waitUntil("three workspaces") { ["a", "b", "c"].allSatisfy { model.row("web/\($0)")?.workspace.state == WorkspaceState.ready } }
            try await retitle(api, model, "web/a", "Alpha")
            try await retitle(api, model, "web/b", "Bravo")
            try await retitle(api, model, "web/c", "Charlie")
            let many = ArchiveManyModel(model: model, refs: ["web/a", "web/b", "web/c"])
            await many.load()
            await many.check()
            #expect(await many.archive())
            try await waitUntil("the three under Archived") {
                await model.refreshArchived()
                await model.loadArchived("web")
                return ["Alpha", "Bravo", "Charlie"].allSatisfy { t in model.archived["web"]?.items.contains { $0.displayTitle == t } == true }
            }
            @MainActor func id(_ title: String) throws -> String { try #require(model.archived["web"]?.items.first { $0.displayTitle == title }).id }
            let (a, b, c) = (try id("Alpha"), try id("Bravo"), try id("Charlie"))

            model.archivedOpen.insert("web")
            model.openTreeRow(.archived(a))
            model.sidebarFocused = true
            _ = model.clickTreeRow(.archived(b), command: true, shift: false)
            _ = model.clickTreeRow(.archived(c), command: true, shift: false)
            #expect(model.multi.kind == .archived && model.multiPurgeable.count == 3)
            model.askPurgeMany()
            #expect(model.purgeMany?.count == 3)
            model.purgeMany = nil

            // Two of the three: the purged leave, the third opens as usual.
            let two = PurgeManyModel(model: model, workspaces: model.multiPurgeable.filter { $0.id != c })
            await two.load()
            #expect(two.runs.count == 2, "each archive's runs, from the daemon")
            #expect(await two.purge())
            #expect(model.result?.text == "purged history for 2 archived workspaces")
            #expect(model.archived["web"]?.items.contains { $0.id == a || $0.id == b } == false)
            #expect(model.archived["web"]?.items.contains { $0.id == c } == true)
            #expect(model.selection == .archived(c, project: "web") && model.multi.isEmpty)

            // One that fails is named and the others still go.
            let ghost = Workspace(id: "no-such", projectId: "web", name: "ghost", archivedAt: 1, title: "Ghost")
            let rest = PurgeManyModel(model: model, workspaces: [try #require(model.archivedWorkspace(c)), ghost])
            #expect(await rest.purge())
            #expect(model.result?.text == "purged 1 history – Ghost failed, stays selected" && model.result?.ok == false)
            #expect(model.archived["web"]?.items.contains { $0.id == c } != true)
        }
    }

    /// Uncommitted changes need Force: the line says so, Force's
    /// consequence names the repo, and the workspace is gone afterwards.
    @Test func archiveUncommittedNeedsForce() async throws {
        try await withApp { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
            try await waitUntil("stopped") { model.row("web/a")?.session?.isActive != true }
            let path = try #require(model.row("web/a")?.workspace.repos.first?.path)
            try d.write("draft.txt", "wip\n", in: path)
            let a = model.archiveModel(for: "web/a")
            await a.load()
            await a.check()
            #expect(a.lines.contains { $0.text.hasSuffix("commit first, or archive with Force") })
            #expect(!a.canArchive)
            #expect(a.forceConsequence == "discards uncommitted changes in web")

            a.force = true
            await a.check()
            #expect(a.canArchive)
            #expect(a.lines.contains { $0.text.hasSuffix("discarded with Force") && $0.color == Palette.yellow })
            #expect(await a.archive())
            #expect(model.result?.text == "archived web/a")
            try await waitUntil("the workspace is gone") { model.row("web/a") == nil }
        }
    }

    /// A merged pull request: Delete branch is offered checked as safe,
    /// and the branch is gone after the archive.
    @Test func mergedPRPreselectsDeleteBranch() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        try await withApp(o) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            _ = try await api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
            try await waitUntil("stopped") { model.row("web/a")?.session?.isActive != true }
            let path = try #require(model.row("web/a")?.workspace.repos.first?.path)
            try d.write("index.html", "v2\n", in: path)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Rework index"))
            _ = try await api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/a"))
            try await d.fakeGH!.setMerged(true)

            let a = model.archiveModel(for: "web/a")
            await a.load()
            #expect(a.allLanded && a.deleteBranch)
            #expect(a.branches == ["sulky/a"])
            #expect(a.branchNote == "landed in PR #1 – safe")
            await a.check()
            #expect(a.canArchive)
            #expect(await a.archive())
            try await waitUntil("gone") { model.row("web/a") == nil }
            #expect(try await d.git(d.repo, "branch", "--list", "sulky/a").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
    }

    /// A failing teardown shows in the result line; the workspace is
    /// archived all the same.
    @Test func teardownErrorInResultLine() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.teardown = "echo nope; exit 1"
        o.projects = [web]
        try await withApp(o) { d, model, api in
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "t"))
            try await waitUntil("the workspace") { model.row("web/t")?.workspace.state == WorkspaceState.ready }
            let a = model.archiveModel(for: "web/t")
            await a.load()
            #expect(a.consequence.contains("runs teardown"))
            await a.check()
            #expect(await a.archive())
            #expect(model.result?.ok == false && model.result?.text.contains("teardown") == true)
            try await waitUntil("gone") { model.row("web/t") == nil }
        }
    }

    /// ⌘⌫ on the tree's row archives the
    /// workspace and selects its project; the Archived group lists it, its
    /// history shows the run and the turn that changed a file, the turn's
    /// diff still opens, and Restore… puts the branch back as a new
    /// workspace (a taken name offers the next free one) whose next run
    /// sits under a “restored from archive” divider.
    @Test func archiveHistoryAndRestore() async throws {
        try await withApp { _, model, api in
            _ = try await startSession(api, workspace: "web/a", prompt: "WRITE:a.txt")
            try await waitUntil("the turn ended") { model.entry("web/a")?.review?.kind == ReviewKind.turnEnded }
            let live = model.diffModel(for: "web/a")
            try await waitUntil("the turn's end snapshot") {
                await live.loadTurns()
                guard let seq = live.turns.first?.seq else { return false }
                _ = try await api.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: "web/a", scope: "turn", turn: seq))
                return true
            }
            let turn = try #require(live.turns.first?.seq)
            _ = try await api.call(SulkyMethods.sessionStop, Target(workspace: "web/a"))
            try await waitUntil("stopped") { model.row("web/a")?.session?.isActive != true }
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Write a"))
            let id = try #require(model.row("web/a")?.workspace.id)

            // ⌘⌫ on the focused tree row: a commit that has not landed keeps
            // its branch (a yellow check), so the sheet opens, not the quick
            // archive.
            model.view = .inbox
            model.selection = .entry("web/a")
            model.sidebarFocused = true
            #expect(model.activeScopes.contains(.workspace))
            AppCommand.command(.archive).run(model)
            try await waitUntil("the sheet") { model.archiveRef == "web/a" }
            #expect(model.archiveUndo == nil)
            let a = model.archiveModel(for: "web/a")
            await a.load()
            await a.check()
            #expect(await a.archive())
            model.archiveRef = nil
            #expect(model.selection == .project("web") && model.selectedRef != "web/a")
            try await waitUntil("gone from the board") { model.row("web/a") == nil }

            // The Archived group of web.
            try await waitUntil("in the Archived group") {
                await model.loadArchived("web")
                return model.archived["web"]?.items.contains { $0.id == id } == true
            }
            #expect(model.archived["web"]?.items.first?.repos.first?.branchState == "kept")

            // Its history.
            model.selection = .archived(id, project: "web")
            let h = try #require(model.history)
            await h.load()
            #expect(h.failure == nil && h.workspace?.id == id && h.runs.count == 1)
            #expect(h.entries.contains { $0.kind == "message" && $0.text.contains("wrote a.txt") })
            #expect(model.selectedRef == nil && model.restorable?.id == id)
            await h.loadChanges()
            let run = try #require(h.changes?.first)
            #expect(run.turns.map(\.turn.seq) == [turn] && run.turns.first?.files == 1)
            #expect(h.commits?.first?.commits.map(\.subject) == ["Write a"])

            // The turn's diff, by the archived workspace's id.
            let w = try #require(h.workspace)
            model.openHistoryDiff(w, session: run.session, turn: turn)
            let diff = model.diffModel(for: id)
            #expect(diff.scopes == [.lastTurn, .session])
            try await waitUntil("the turn's diff") { await diff.load(); return diff.visibleFiles.map(\.path) == ["a.txt"] }

            // Restore: a taken name, then its own.
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
            try await waitUntil("web/b") { model.row("web/b") != nil }
            model.askRestore(w)
            let r = try #require(model.restoring)
            r.name = "b"
            await r.check()
            #expect(r.taken?.name == "b" && r.taken?.suggestion.isEmpty == false && !r.canRestore)
            r.name = "a"
            await r.check()
            #expect(r.taken == nil && r.refusal == nil && r.canRestore)
            #expect(r.preview?.repos.first.map { RestoreWay($0) } == .continues(branch: "sulky/a", fromRemote: false))
            #expect(await r.restore())
            #expect(model.result?.text.hasPrefix("restored ") == true && model.result?.text.hasSuffix("continues sulky/a") == true)
            #expect(model.selection == .entry("web/a") && model.history == nil)
            try await waitUntil("restored") { model.row("web/a")?.workspace.restoredFrom == id }

            // The next run sits under the divider; the archived run above it.
            _ = try await startSession(api, workspace: "web/a", prompt: "the new run", create: false)
            try await waitUntil("shown") {
                model.session.session?.workspaceId == model.row("web/a")?.workspace.id && !model.session.loading && model.session.canLoadEarlier
            }
            try await waitUntil("the archived run above") {
                await model.session.loadEarlier()
                return !model.session.earlierRuns.isEmpty
            }
            let earlier = try #require(model.session.earlierRuns.first)
            #expect(earlier.session.workspaceId == id)
            #expect(model.session.divider(earlier).hasPrefix("restored from archive · archived "), "\(model.session.divider(earlier))")
        }
    }

    /// Prune: the report changes nothing; Prune archives only what landed
    /// and deletes only landed branches; orphan folders stay.
    @Test func pruneReportThenApply() async throws {
        try await withApp { d, model, api in
            for name in ["l", "k"] {
                _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: name))
            }
            try await waitUntil("both workspaces") { model.row("web/l") != nil && model.row("web/k") != nil }
            let path = try #require(model.row("web/l")?.workspace.repos.first?.path)
            try d.write("index.html", "landed\n", in: path)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/l", message: "Landed"))
            try await d.git(d.repo, "merge", "-q", "--ff-only", "sulky/l")
            let orphan = d.home + "/worktrees/web/zz"
            try FileManager.default.createDirectory(atPath: orphan, withIntermediateDirectories: true)

            let report = try await api.call(SulkyMethods.workspacePrune, WorkspacePruneParams(olderThan: "0d"))
            #expect(!report.applied)
            #expect(report.items.first { $0.workspace == "web/l" }?.reason == "branch merged into base")
            #expect(report.items.first { $0.workspace == "web/k" }?.reason.isEmpty == false)
            #expect(report.orphans.contains { $0.hasSuffix("/zz") })
            #expect(model.row("web/l") != nil && model.row("web/k") != nil)

            let done = try await api.call(SulkyMethods.workspacePrune, WorkspacePruneParams(olderThan: "0d", apply: true))
            #expect(done.applied)
            #expect(done.items.first { $0.workspace == "web/l" }?.done == true)
            try await waitUntil("web/l archived") { model.row("web/l") == nil }
            #expect(try await d.git(d.repo, "branch", "--list", "sulky/l").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, "a landed branch is deleted")
            #expect(FileManager.default.fileExists(atPath: orphan), "orphans are never deleted")
        }
    }

    /// Prune and purge: the purge section lists only the archives older
    /// than its cutoff, the run prunes first and then purges exactly those,
    /// and an archive this prune made stays (it is newer than the cutoff).
    @Test func pruneAndPurgeOlderArchives() async throws {
        try await withApp { d, model, api in
            for n in ["a", "b", "l"] { _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: n)) }
            try await waitUntil("three workspaces") { ["a", "b", "l"].allSatisfy { model.row("web/\($0)")?.workspace.state == WorkspaceState.ready } }
            try await retitle(api, model, "web/a", "Alpha")
            try await retitle(api, model, "web/b", "Bravo")
            let path = try #require(model.row("web/l")?.workspace.repos.first?.path)
            try d.write("index.html", "landed\n", in: path)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/l", message: "Landed"))
            try await d.git(d.repo, "merge", "-q", "--ff-only", "sulky/l")

            func archivedAt(_ title: String) async throws -> Int {
                var at = 0
                try await waitUntil("\(title) archived") {
                    let list = try await api.call(SulkyMethods.workspaceList, WorkspaceListParams(project: "web", archived: true, limit: 50))
                    at = list.first { $0.title == title }?.archivedAt ?? 0
                    return at > 0
                }
                return at
            }
            _ = try await api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: "web/a"))
            let first = try await archivedAt("Alpha")
            // The second archive is made later, so a cutoff between them lists only the first.
            try await waitUntil("the clock moved on") { Int(Date().timeIntervalSince1970 * 1000) > first + 20 }
            _ = try await api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: "web/b"))
            let second = try await archivedAt("Bravo")
            #expect(second > first)

            let day = 86_400_000
            let between = (first + second) / 2
            let p = PruneModel(model: model)
            p.days = 0
            p.purgeDays = 1
            p.now = { Date(timeIntervalSince1970: Double(between + day) / 1000) }
            await p.loadReport()
            await p.loadPurge()
            #expect(p.cutoff == between)
            #expect(p.purgeList?.map(\.title) == ["Alpha"], "only the archive older than the cutoff")
            #expect(p.purgeList?.first?.branches.first?.branch == "sulky/a" && p.purgeList?.first?.runs == 0)
            #expect(p.purgeRefusal == nil)
            // Off, the list is made for its count and the button prunes.
            #expect(p.action == .prune && p.prunable >= 1)
            // On, the button prunes and purges, and asks.
            p.purgeOn = true
            #expect(p.action == .pruneAndPurge && p.action.asks && !p.action.isDefault)

            await p.run()
            #expect(p.applied && p.action == .none)
            #expect(model.result?.ok == true)
            let line = try #require(model.result?.text)
            #expect(line.hasPrefix("pruned: ") && line.hasSuffix(" archived · purged history for 1 archive"), "\(line)")
            try await waitUntil("web/l archived") { model.row("web/l") == nil }
            let rest = try await api.call(SulkyMethods.workspaceList, WorkspaceListParams(project: "web", archived: true, limit: 50)).map(\.title)
            #expect(!rest.contains("Alpha"), "the listed archive is purged")
            #expect(rest.contains("Bravo"), "an archive newer than the cutoff stays")
            #expect(rest.count >= 2, "what this prune archived is newer than the cutoff and stays: \(rest)")
        }
    }

    /// A purge that fails is named and the others still go; with nothing to
    /// prune the run only purges.
    @Test func purgeOnlyNamesWhatFailed() async throws {
        try await withApp { _, model, api in
            for n in ["a", "b"] { _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: n)) }
            try await waitUntil("two workspaces") { ["a", "b"].allSatisfy { model.row("web/\($0)")?.workspace.state == WorkspaceState.ready } }
            try await retitle(api, model, "web/a", "Alpha")
            try await retitle(api, model, "web/b", "Bravo")
            for n in ["a", "b"] { _ = try await api.call(SulkyMethods.workspaceArchive, WorkspaceArchiveParams(workspace: "web/\(n)")) }
            try await waitUntil("both archived") {
                try await api.call(SulkyMethods.workspaceList, WorkspaceListParams(project: "web", archived: true, limit: 50)).count >= 2
            }
            let p = PruneModel(model: model, project: "web")
            p.days = 90
            p.purgeDays = 1
            // Two days on: both archives are older than a day.
            p.now = { Date().addingTimeInterval(2 * 86_400) }
            p.purgeOn = true
            await p.loadReport()
            await p.loadPurge()
            #expect(Set(p.purgeList?.map(\.title) ?? []) == ["Alpha", "Bravo"])
            #expect(p.prunable == 0 && p.action == .purgeOnly)
            // One is purged behind the sheet's back: its call fails, the other goes.
            let gone = try #require(p.purgeList?.first { $0.title == "Alpha" })
            _ = try await api.call(SulkyMethods.workspacePurge, WorkspacePurgeParams(workspace: gone.id, confirm: true))
            await p.run()
            #expect(model.result?.text == "purged 1 history – Alpha failed, stays archived" && model.result?.ok == false)
            #expect(p.purgeErrors[gone.id] != nil && p.purgedIDs.count == 1)
            let rest = try await api.call(SulkyMethods.workspaceList, WorkspaceListParams(project: "web", archived: true, limit: 50)).map(\.title)
            #expect(!rest.contains("Bravo"))
        }
    }

    /// The result line counts both steps and names an archive that failed.
    @Test func pruneAndPurgeResultWords() {
        let ok = PruneChoices.Outcome(archived: 4, pruned: true, purge: PurgeBatch.outcome(["a", "b", "c"], failed: []), purged: true)
        #expect(PruneModel.result(ok, failedNames: []) == "pruned: 4 archived · purged history for 3 archives")
        let one = PruneChoices.Outcome(archived: 1, pruned: true, purge: PurgeBatch.outcome(["a"], failed: []), purged: true)
        #expect(PruneModel.result(one, failedNames: []) == "pruned: 1 archived · purged history for 1 archive")
        let bad = PruneChoices.Outcome(archived: 4, pruned: true, purge: PurgeBatch.outcome(["a", "b", "c"], failed: ["b"]), purged: true)
        #expect(PruneModel.result(bad, failedNames: ["Cart icons"]) == "pruned: 4 archived · purged 2 histories – Cart icons failed, stays archived")
        let all = PruneChoices.Outcome(purge: PurgeBatch.outcome(["a", "b"], failed: ["a", "b"]), purged: true)
        #expect(PruneModel.result(all, failedNames: ["Alpha", "Bravo"]) == "nothing purged – Alpha and Bravo failed, stay archived")
        let only = PruneChoices.Outcome(archived: 3, archiveFailed: 1, pruned: true)
        #expect(PruneModel.result(only, failedNames: []) == "pruned: 3 archived, 1 failed")
    }
}
