import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The Diff window's model, the file tree,
/// Project › Git, overlaps, commit and push – against real repositories
/// and the fake GitHub.
@Suite(.serialized)
struct R4cDiffTests {
    /// A workspace of the default project whose repo holds `files`
    /// committed on main; returns the worktree's repo path.
    static func workspace(_ d: DaemonFixture, _ api: SulkyClient, _ model: AppModel, name: String, files: [String: String]) async throws -> String {
        for (f, text) in files { try d.write(f, text, in: d.repo) }
        try await d.commit(in: d.repo, "base files")
        _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: name))
        try await waitUntil("the workspace") { model.row("web/\(name)")?.workspace.state == WorkspaceState.ready }
        return try #require(repoPath(model, "web/\(name)", "web"))
    }

    /// The worktree path of the repo named `repo` in a workspace.
    static func repoPath(_ model: AppModel, _ ref: String, _ repo: String) -> String? {
        model.row(ref)?.workspace.repos.first { $0.repoId == repo || $0.repoId.hasSuffix("/" + repo) }?.path
    }

    /// ⌘D opens one Diff window per workspace; opening it again brings the
    /// same one forward.
    @Test func showDiffCallsOpenDiffWindowPerWorkspace() async throws {
        try await withApp { d, model, api in
            var opened: [String] = []
            model.openDiffWindow = { opened.append($0) }
            for name in ["a", "b"] { _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: name)) }
            try await waitUntil("both") { model.row("web/a") != nil && model.row("web/b") != nil }
            model.showDiff(ref: "web/a")
            model.showDiff(ref: "web/b")
            model.showDiff(ref: "web/a")
            #expect(opened == ["web/a", "web/b", "web/a"])
            #expect(model.diffModel(for: "web/a") === model.diffModel(for: "web/a"))
            #expect(model.diffModel(for: "web/a") !== model.diffModel(for: "web/b"))
        }
    }

    /// Select lines, write a comment, send it as one prompt: right away
    /// when the session waits, queued during a turn, asked about when a
    /// prompt is queued already, refused after a hand-off.
    @Test func selectLinesCommentAndSend() async throws {
        try await withApp { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "a", files: ["notes.txt": "one\ntwo\nthree\n"])
            try await startSession(api, workspace: "web/a", prompt: "hello", create: false)
            try await waitUntil("done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            try await retitle(api, model, "web/a", "German notes")
            try d.write("notes.txt", "one\nzwei\nthree\n", in: path)

            let diff = model.diffModel(for: "web/a")
            await diff.load()
            let file = try #require(diff.file)
            #expect(file.path == "notes.txt" && diff.visibleFiles.count == 1)
            let added = try #require(file.lines.firstIndex { $0.kind == .add })
            diff.click(line: added, extend: false)
            #expect(diff.selection == added...added)
            diff.moveSelection(-1, extend: true)
            #expect(diff.selection?.count == 2)
            #expect(diff.canComment)
            diff.commentLines()
            #expect(diff.draft == "")
            diff.draft = "why German?"
            diff.addDraft()
            #expect(diff.comments.count == 1 && diff.draft == nil && diff.selection == nil)
            let prompt = DiffModel.prompt(diff.comments, files: diff.files)
            #expect(prompt.hasPrefix("Comments on the diff:") && prompt.contains("web/notes.txt") && prompt.contains("> +zwei") && prompt.hasSuffix("why German?"))

            #expect(diff.sendBlocker == nil && diff.canSend)
            await diff.send()
            #expect(model.result?.text == "comments sent to German notes")
            #expect(diff.comments.isEmpty)
            try await waitUntil("the prompt went out") {
                (try? await api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(workspace: "web/a")))?.entries.contains { $0.kind == "prompt" && $0.text == prompt } == true
            }

            // During a turn the comments wait for its end.
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/a", text: "HANG"))
            try await waitUntil("running") { model.row("web/a")?.session?.state == SessionState.running }
            diff.click(line: added, extend: false)
            diff.commentLines()
            diff.draft = "and this"
            diff.addDraft()
            await diff.send()
            #expect(model.result?.text == "comments queued for German notes – sent when the turn ends")
            try await waitUntil("queued") { model.row("web/a")?.session?.promptQueued.isEmpty == false }
            // A second send goes behind the first (QueueList), without asking.
            diff.click(line: added, extend: false)
            diff.commentLines()
            diff.draft = "more"
            diff.addDraft()
            await diff.send()
            #expect(model.pendingConfirm == nil)
            try await waitUntil("two queued") { model.row("web/a")?.session?.promptsQueued.count == 2 }
            _ = try await api.call(SulkyMethods.sessionCancel, Target(workspace: "web/a"))
            try await waitUntil("the turn ended") { model.row("web/a")?.session?.state == SessionState.awaitingInput && model.row("web/a")?.session?.promptQueued.isEmpty == true }

            // A handed-off session takes nothing.
            model.select(ref: "web/a")
            try await waitUntil("shown") { model.session.session?.id == model.row("web/a")?.session?.id }
            await model.session.handOff()
            try await waitUntil("handed off") { model.row("web/a")?.session?.state == SessionState.external }
            #expect(diff.sendBlocker?.contains("handed off") == true && !diff.canSend)
            await model.session.reclaim()
            try await waitUntil("reclaimed") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
        }
    }

    /// The agent writes while you read: the stale bar counts the files,
    /// Refresh loads them, a comment on a line that changed says so.
    @Test func staleBarAndOutdatedComments() async throws {
        try await withApp { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "s", files: ["notes.txt": "one\ntwo\nthree\n", "other.txt": "x\n"])
            try d.write("notes.txt", "one\nzwei\nthree\n", in: path)
            let diff = model.diffModel(for: "web/s")
            await diff.load()
            let added = try #require(diff.file?.lines.firstIndex { $0.kind == .add })
            diff.click(line: added, extend: false)
            diff.commentLines()
            diff.draft = "hm"
            diff.addDraft()
            #expect(diff.comments.first?.outdated == false)

            try d.write("notes.txt", "one\ndrei\nthree\n", in: path)
            try d.write("other.txt", "y\n", in: path)
            await diff.checkStale()
            #expect(diff.staleFiles == 2)
            await diff.load()
            #expect(diff.staleFiles == 0 && diff.visibleFiles.count == 2)
            #expect(diff.comments.first?.outdated == true, "line changed since")
            // Lines that stay keep their comment.
            try d.write("notes.txt", "one\nzwei\nthree\nfour\n", in: path)
            diff.comments[0].outdated = false
            await diff.load()
            #expect(diff.comments.first?.outdated == false)
        }
    }

    /// More Context refetches the file shown with 23 lines and
    /// joins its hunks, Default Context goes back; Hide Whitespace drops
    /// whitespace from the patch and the counts (a whitespace-only file keeps
    /// its row); the selection and comments follow their lines through
    /// every reload, a comment on a line that drops out says so; the
    /// options are stored for every Diff window.
    @Test func viewOptionsContextAndWhitespace() async throws {
        try await withApp { d, model, api in
            let lines = (1...60).map { "line \($0)" }
            let path = try await Self.workspace(d, api, model, name: "v", files: [
                "a.txt": lines.joined(separator: "\n") + "\n",
                "ws.txt": "if x {\n  y()\n}\n",
                "mix.txt": "one\n  two\nthree\n",
            ])
            var changed = lines
            changed[9] = "line ten"
            changed[49] = "line fifty"
            try d.write("a.txt", changed.joined(separator: "\n") + "\n", in: path)
            try d.write("ws.txt", "if x {\n    y()\n}\n", in: path)
            try d.write("mix.txt", "one\n    two\nTHREE\n", in: path)

            let diff = model.diffModel(for: "web/v")
            #expect(diff.prefs == DiffPrefs(), "nothing stored yet")
            await diff.load()
            let a = try #require(diff.visibleFiles.first { $0.path == "a.txt" })
            diff.select(file: a.id)
            #expect(diff.file?.hunks.count == 2)
            #expect(PatchRows.gaps(diff.file?.hunks ?? []) == [6, 33], "unchanged lines above and between")
            #expect(diff.canMoreContext && !diff.canDefaultContext)

            // A selection and a comment on “line ten”.
            let ten = try #require(diff.file?.lines.firstIndex { $0.text == "line ten" })
            diff.click(line: ten, extend: false)
            diff.commentLines()
            diff.draft = "why ten?"
            diff.addDraft()
            diff.click(line: ten, extend: false)

            // More Context: 23 lines, one hunk; the selection follows.
            diff.moreContext()
            try await waitUntil("23 lines of context") { diff.context == 23 }
            #expect(diff.file?.hunks.count == 1, "the hunks join")
            let ten23 = try #require(diff.file?.lines.firstIndex { $0.text == "line ten" })
            #expect(ten23 != ten && diff.selection == ten23...ten23)
            #expect(diff.commentedLines.contains(ten23) && diff.comments.first?.outdated == false)
            // A refresh keeps the context and the selection.
            await diff.load()
            #expect(diff.context == 23 && diff.file?.hunks.count == 1 && diff.selection == ten23...ten23)
            diff.moreContext()
            try await waitUntil("63 lines") { diff.context == 63 }
            #expect(diff.file?.lines.count == 62, "the whole file: 60 lines, one changed twice over")
            diff.moreContext()
            try await waitUntil("the whole file") { diff.context == ContextSteps.maxContext }
            #expect(!diff.canMoreContext && !diff.showsGaps)
            diff.defaultContext()
            #expect(diff.context == 3 && diff.file?.hunks.count == 2 && diff.selection == ten...ten)

            // Another file goes back to 3 lines.
            diff.moreContext()
            try await waitUntil("23 again") { diff.context == 23 }
            let mix = try #require(diff.visibleFiles.first { $0.path == "mix.txt" })
            diff.select(file: mix.id)
            #expect(diff.context == 3)

            // A comment on mix.txt's re-indented line.
            let two = try #require(diff.file?.lines.firstIndex { $0.kind == .add && $0.text == "    two" })
            diff.click(line: two, extend: false)
            diff.commentLines()
            diff.draft = "four spaces?"
            diff.addDraft()

            // Hide Whitespace: stored for every window, the patch only.
            diff.ignoreWhitespace = true
            #expect(DiffModel.storedPrefs(model.settings.store)?.ignoreWhitespace == true)
            #expect(model.diffModel(for: "web/other").prefs.ignoreWhitespace, "a new window starts with the stored options")
            try await waitUntil("loaded without whitespace") {
                diff.visibleFiles.first { $0.path == "mix.txt" }?.lines.contains { $0.kind == .add && $0.text == "    two" } == false
            }
            let ws = try #require(diff.visibleFiles.first { $0.path == "ws.txt" })
            #expect(ws.hunks.isEmpty && ws.stat.added == 1 && ws.stat.deleted == 1, "listed; the daemon still counts it")
            let shown = ws.shownStat(ignoringWhitespace: diff.ignoreWhitespace)
            #expect(shown.added == 0 && shown.deleted == 0, "the row and the header count without whitespace")
            let mixShown = try #require(diff.visibleFiles.first { $0.path == "mix.txt" }).shownStat(ignoringWhitespace: true)
            #expect(mixShown.added == 1 && mixShown.deleted == 1, "mix.txt: only THREE counts, not the re-indented line")
            #expect(diff.whitespaceOnly(ws) && !diff.whitespaceOnly(mix))
            let outdated = Dictionary(diff.comments.map { ($0.text, $0.outdated) }, uniquingKeysWith: { a, _ in a })
            #expect(outdated["four spaces?"] == true, "its line dropped out: line changed since")
            #expect(outdated["why ten?"] == false)
            #expect(diff.file?.path == "mix.txt", "the file stays selected")

            // Show Whitespace: the line and its comment are back.
            diff.ignoreWhitespace = false
            try await waitUntil("whitespace back") {
                diff.visibleFiles.first { $0.path == "ws.txt" }?.hunks.isEmpty == false
            }
            #expect(diff.comments.allSatisfy { !$0.outdated })

            // Layout and Wrap Lines are stored too; Split waits for 900 pt.
            diff.layout = .split
            diff.wrap = false
            diff.detailWidth = 700
            #expect(diff.effectiveLayout == .unified && diff.layout == .split && !diff.wraps && !diff.splitFits)
            diff.detailWidth = 950
            #expect(diff.effectiveLayout == .split && diff.wraps, "Split always wraps")
            #expect(DiffModel.storedPrefs(model.settings.store) == DiffPrefs(layout: .split, wrap: false, ignoreWhitespace: false))
        }
    }

    /// The session's turns in the rail with their prompts,
    /// Last turn and Session as scopes, each hunk naming the turns that
    /// wrote it (a file written by hand names none), and `t` jumping to
    /// the turn in the transcript.
    @Test func turnsScopesAndProvenance() async throws {
        try await withApp { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "t", files: ["base.txt": "x\n"])
            _ = try await startSession(api, workspace: "web/t", prompt: "WRITE:a.txt", create: false)
            try await waitUntil("the first turn ended") { model.entry("web/t")?.review?.kind == ReviewKind.turnEnded }
            // The snapshot at its end is taken right after it; the person comes later.
            let first = model.diffModel(for: "web/t")
            try await waitUntil("the first turn's end snapshot") {
                await first.loadTurns()
                guard let seq = first.turns.first?.seq else { return false }
                _ = try await api.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: "web/t", scope: "turn", turn: seq))
                return true
            }
            try d.write("b.txt", "mine\n", in: path) // by hand, between the turns
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/t", text: "WRITE:a.txt again"))
            let diff = model.diffModel(for: "web/t")
            try await waitUntil("two turns") { await diff.loadTurns(); return diff.turns.count == 2 }
            #expect(diff.turns.map(\.title) == ["1 · WRITE:a.txt", "2 · WRITE:a.txt again"])
            let t1 = diff.turns[0].seq, t2 = diff.turns[1].seq

            // Last turn: the second turn's line only, by that turn.
            diff.setScope(.lastTurn)
            try await waitUntil("the second turn's diff") { await diff.load(); return diff.visibleFiles.map(\.path) == ["a.txt"] }
            #expect(diff.shownTurn?.number == 2)
            #expect(diff.file?.hunks.first?.turns == [t2])
            #expect(diff.jumpTarget?.seq == t2)
            // The first turn, picked in the rail.
            diff.pick(turn: t1)
            await diff.load()
            #expect(diff.shownTurn?.number == 1 && diff.visibleFiles.map(\.path) == ["a.txt"])
            #expect(diff.canStepTurn(1) && !diff.canStepTurn(-1))

            // Branch: a.txt by both turns, b.txt by nobody's turn.
            diff.setScope(.branch)
            await diff.load()
            let a = try #require(diff.visibleFiles.first { $0.path == "a.txt" })
            #expect(Set(a.hunks.flatMap(\.turns)) == [t1, t2])
            #expect(diff.visibleFiles.first { $0.path == "b.txt" }?.hunks.allSatisfy { $0.turns.isEmpty } == true)
            diff.select(file: a.id)
            diff.toggleProvenance(file: a.id, hunk: 0)
            #expect(diff.jumpTarget?.number == 2)
            diff.jumpToTurn()
            #expect(model.selection == .entry("web/t"))

            // The transcript's turn divider opens the Diff window on its turn,
            // through the action the session view puts in the environment.
            let open = try #require(model.session.turnDiffAction)
            #expect(open == model.session.turnDiffAction, "equal between passes: the dividers do not redraw")
            open(t1)
            await diff.load()
            #expect(diff.scope == .lastTurn && diff.shownTurn?.number == 1)
            #expect(TurnFact.facts(model.session.history).isEmpty || TurnFact.facts(model.session.history)[t1]?.number == 1)

            // Session: everything since its first turn began.
            diff.setScope(.session)
            await diff.load()
            #expect(Set(diff.visibleFiles.map(\.path)) == ["a.txt", "b.txt"])

            // A third turn that changes nothing takes no credit: the Diff
            // window names the turns that wrote each line, as the Files
            // preview does (`workspace.file` with turns).
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/t", text: "nothing to write"))
            try await waitUntil("three turns") { await diff.loadTurns(); return diff.turns.count == 3 }
            let t3 = diff.turns[2].seq
            try await waitUntil("the third turn's end snapshot") {
                (try? await api.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: "web/t", scope: "turn", turn: t3))) != nil
            }
            diff.setScope(.branch)
            await diff.load()
            let again = try #require(diff.visibleFiles.first { $0.path == "a.txt" })
            #expect(Set(again.hunks.flatMap(\.turns)) == [t1, t2], "the empty turn wrote nothing")
            let preview = try await api.call(SulkyMethods.workspaceFile, WorkspaceFileParams(workspace: "web/t", repo: "web", path: "a.txt", turns: true))
            #expect(Set(preview.turns.map(\.turn)) == Set(again.hunks.flatMap(\.turns)), "\(preview.turns)")
        }
    }

    /// Real patches: a rename, a deleted file, a binary, an untracked file,
    /// a file without a trailing newline, a patch too large to show whole,
    /// and the main workspace (your own checkout).
    @Test func patchKindsRenameDeleteBinaryUntrackedNoNewlineTruncatedMain() async throws {
        try await withApp { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "p", files: [
                "old.txt": "keep me\n", "gone.txt": "bye\n", "nonl.txt": "a\nb", "bin.dat": "x\u{0}y\n",
            ])
            try await d.git(path, "mv", "old.txt", "new.txt")
            try await d.git(path, "rm", "-q", "gone.txt")
            try d.write("nonl.txt", "a\nc", in: path)
            try d.writeBytes("bin.dat", Data([0x78, 0x00, 0x7a, 0x0a]), in: path)
            try d.write("fresh.txt", "new\n", in: path)
            try d.write("zz-big.txt", String(repeating: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcde\n", count: 70000), in: path)

            let diff = model.diffModel(for: "web/p")
            await diff.load()
            let repo = try #require(diff.diffs?.first)
            #expect(repo.truncated, "a patch over 4 MiB is cut")
            #expect(repo.untracked.contains("fresh.txt") && repo.untracked.contains("zz-big.txt"))
            @MainActor func file(_ p: String) -> DiffFile? { diff.files.first { $0.path == p } }
            #expect(file("new.txt")?.stat.status.hasPrefix("R") == true && file("new.txt")?.stat.oldPath == "old.txt")
            #expect(file("gone.txt")?.stat.status.hasPrefix("D") == true)
            #expect(file("bin.dat")?.stat.binary == true)
            #expect(file("fresh.txt")?.lines.contains { $0.kind == .add && $0.text == "new" } == true)
            let nonl = try #require(file("nonl.txt"))
            #expect(nonl.lines.contains { $0.kind == .note })
            #expect(nonl.lines.contains { $0.kind == .del && $0.text == "b" } && nonl.lines.contains { $0.kind == .add && $0.text == "c" })
            #expect(file("zz-big.txt")?.partial == true)
            diff.setScope(.uncommitted)
            #expect(diff.visibleFiles.count == diff.files.count, "all of it is uncommitted")

            // The main workspace is your checkout: its diff is what is uncommitted there.
            try d.write("mine.txt", "mine\n", in: d.repo)
            let main = model.diffModel(for: "web/main")
            await main.load()
            #expect(main.files.map(\.path) == ["mine.txt"] && main.files.first?.stat.uncommitted == true)
        }
    }

    /// All Files: an unchanged file opens as a read-only preview; a binary
    /// says so, a symlink is never followed, a long file is cut.
    @Test func previewUnchangedBinarySymlinkLong() async throws {
        try await withApp { d, model, api in
            // Committed on main, so none of them is a change the diff would show.
            try d.writeBytes("long.txt", Data(repeating: 0x61, count: 1_500_000), in: d.repo)
            try FileManager.default.createSymbolicLink(atPath: d.repo + "/link.md", withDestinationPath: "readme.md")
            let path = try await Self.workspace(d, api, model, name: "v", files: ["readme.md": "# hi\n", "pic.png": "\u{89}PNG\u{0}\u{0}\n"])
            _ = path
            let repo = try #require(model.row("web/v")?.workspace.repos.first)
            let diff = model.diffModel(for: "web/v")
            await diff.load()

            diff.open(repo: repo, path: "readme.md")
            try await waitUntil("the preview") { diff.preview?.text == "# hi\n" }
            #expect(diff.selectedFile == nil && diff.previewRepo == repo.path)
            diff.open(repo: repo, path: "pic.png")
            try await waitUntil("binary") { diff.preview?.binary == true }
            diff.open(repo: repo, path: "link.md")
            try await waitUntil("the link") { diff.preview?.link.isEmpty == false || model.result?.ok == false }
            #expect(diff.preview?.link.isEmpty == false && diff.preview?.text.isEmpty == true, "a symlink is never followed: \(String(describing: diff.preview)) \(String(describing: model.result))")
            diff.open(repo: repo, path: "long.txt")
            try await waitUntil("cut") { diff.preview?.truncated == true }
            #expect((diff.preview?.text.count ?? 0) < 1_500_000)
        }
    }

    /// The tree's markers from the daemon's answers: git's letters, the
    /// counts per folder, “also …”, the green dot, filter and Changed only.
    @Test func fileTreeLettersCountsAlsoAndGreenDot() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.copyFiles = [".env"]
        o.projects = [web]
        try await withApp(o) { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "t", files: [
                "src/a.txt": "a\n", "src/b.txt": "b\n", "src/deep/c.txt": "c\n", "readme.md": "r\n", "old.txt": "o\n",
            ])
            try d.write("src/a.txt", "changed\n", in: path)
            try await d.git(path, "rm", "-q", "src/b.txt")
            try await d.git(path, "mv", "old.txt", "renamed.txt")
            try d.write("src/new.txt", "n\n", in: path)
            let repo = try #require(model.row("web/t")?.workspace.repos.first)
            let diffs = try await api.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: "web/t"))
            var children: [String: [FileEntry]] = [:]
            for dir in ["", "src", "src/deep"] {
                let list = try await api.call(SulkyMethods.workspaceFiles, WorkspaceFilesParams(workspace: "web/t", repo: repo.repoId, dir: dir))
                children[FileTree.key(repo.path, dir)] = list.entries
            }
            let root = FileTree.key(repo.path, "")
            var tree = FileTree(repos: [repo], diffs: diffs, children: children, expanded: [root, FileTree.key(repo.path, "src")])
            let rows = tree.visibleRows
            @MainActor func node(_ p: String) throws -> FileTree.Node { try #require(rows.first { $0.path == p }, "\(p) in the tree") }
            #expect(rows.first?.root == true && rows.first?.name == "web")
            #expect(tree.rootNote(repo) == "4 changed")
            #expect(try tree.letter(node("src/a.txt")) == "M")
            #expect(try tree.letter(node("src/b.txt")) == "D", "a committed deletion is listed")
            #expect(try tree.letter(node("renamed.txt")) == "R")
            #expect(try tree.letter(node("src/new.txt")) == "U")
            #expect(try tree.letter(node("readme.md")) == "")
            #expect(tree.changedCount(repo, under: "src") == 3)
            #expect(!rows.contains { $0.path == "src/deep/c.txt" }, "a closed folder")
            #expect(try tree.stat(node("renamed.txt"))?.oldPath == "old.txt")

            tree.conflicts = [Conflict(with: "web/u", repo: repo.repoId, files: ["src/a.txt"])]
            #expect(try tree.also(node("src/a.txt")) == "also u")
            #expect(try tree.also(node("readme.md")) == nil)
            tree.editing = [repo.path + "/src/a.txt"]
            #expect(try tree.editsNow(node("src/a.txt")) && !tree.editsNow(node("readme.md")))

            tree.filter = "read"
            #expect(tree.visibleRows.filter { !$0.root }.map(\.path) == ["readme.md"])
            tree.filter = ""
            tree.changedOnly = true
            let changed = tree.visibleRows.filter { !$0.root }.map(\.path)
            #expect(changed.contains("src") && changed.contains("src/a.txt") && !changed.contains("readme.md"))
            tree.scope = .uncommitted
            tree.changedOnly = false
            #expect(try tree.letter(#require(tree.visibleRows.first { $0.path == "src/new.txt" })) == "U")
        }
    }

    /// Project › Git: a row per worktree repo with landed after a merged
    /// pull request, an orphan folder, and the forge's user in the footer
    /// – or none without a token.
    @Test func projectGitRowsLandedOrphanAndForgeUser() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        try await withApp(o) { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "g", files: ["index.html": "v1\n"])
            try d.write("index.html", "v2\n", in: path)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/g", message: "Rework"))
            _ = try await api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/g"))
            try FileManager.default.createDirectory(atPath: d.home + "/worktrees/web/zz", withIntermediateDirectories: true)

            var data = await ProjectGitData.load(client: model.client, project: "web")
            #expect(data.forge?.user == FakeGH.user && data.orphans.contains { $0.hasSuffix("/worktrees/web/zz") })
            // The foot names every forge account.
            let notes = try ProjectGit.forgeNotes(#require(data.forge))
            #expect(notes.contains { $0.hasPrefix("forge ") && $0.contains(" as \(FakeGH.user)") })
            // Once the daemon's poll has read the forge, the account says when.
            try await waitUntil("the forge's read time") {
                guard let f = await ProjectGitData.load(client: model.client, project: "web").forge else { return false }
                return ProjectGit.forgeNotes(f).contains { $0.contains(" as \(FakeGH.user), checked ") && $0.hasSuffix(" ago") }
            }
            #expect(ProjectGit.orphanProject(d.home + "/worktrees/web/zz") == "web")
            var ws = try #require(await ProjectGitData.workspaces(client: model.client, project: "web"))
            let g = try #require(ws.first { $0.name == "g" }?.repos.first)
            #expect(g.prNumber == 1 && g.prState == "open" && !g.landed && g.ahead == 1)
            // The table's rows: the workspace's worktree repo and the orphan last.
            let rows = ProjectGit.lines(workspaces: ws, orphans: data.orphans, conflicts: [:])
            #expect(rows.first { $0.workspace == "g" }?.repo.prNumber == 1 && rows.last?.isOrphan == true)

            try await d.fakeGH!.setMerged(true)
            ws = try #require(await ProjectGitData.workspaces(client: model.client, project: "web"))
            let merged = try #require(ws.first { $0.name == "g" }?.repos.first)
            #expect(merged.landed && merged.landedBy == "pr")

            _ = try await api.call(SulkyMethods.forgeLogout, ForgeTokenParams(forge: "github"))
            data = await ProjectGitData.load(client: model.client, project: "web")
            #expect(data.forge?.user.isEmpty == true && data.forge?.tokenSource.isEmpty == true)
            #expect(try ProjectGit.forgeNotes(#require(data.forge)).contains("no GitHub token – Settings › Harnesses › Accounts"))
        }
    }

    /// Two workspaces change the same lines: the overlap card names the
    /// range, Diff Both opens both windows at the file, Tell … fills the
    /// other workspace's composer.
    @Test func overlapCardRangesDiffBothAndTell() async throws {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        try await withApp(o) { d, model, api in
            let a = try await Self.workspace(d, api, model, name: "a", files: ["index.html": "v1\nv2\n"])
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "b"))
            try await waitUntil("b") { model.row("web/b")?.workspace.state == WorkspaceState.ready }
            let b = try #require(model.row("web/b")?.workspace.repos.first?.path)
            try d.write("index.html", "from a\nv2\n", in: a)
            try d.write("index.html", "from b\nv2\n", in: b)
            try await waitUntil("the overlap") { model.status?.conflicts["web/a"]?.first?.sameLines.contains("index.html") == true }

            let pairs = OverlapPair.pairs(rows: model.status?.rows ?? [], project: "web", conflicts: model.status?.conflicts ?? [:])
            let pair = try #require(pairs.first)
            #expect(pairs.count == 1 && pair.file == "index.html" && pair.sameLines && pair.linesText == "1")
            #expect(Set([pair.a, pair.b]) == ["web/a", "web/b"])
            #expect(pair.tellText.hasPrefix("\(shortName(pair.a)) also changes web/index.html, lines 1."))

            var opened: [String] = []
            model.openDiffWindow = { opened.append($0) }
            model.diffBoth(pair)
            #expect(Set(opened) == ["web/a", "web/b"])
            try await waitUntil("both windows at the file") {
                model.diffModel(for: "web/a").file?.path == "index.html" && model.diffModel(for: "web/b").file?.path == "index.html"
            }
            model.tell(pair)
            #expect(model.selection == .entry(pair.b) && model.view == .inbox)
        }
    }

    /// Commit: the numbers, copy_files struck and never committed, the
    /// trailer on and off; files changed since the dry run are shown again
    /// first; a failure in one repo keeps what the other committed.
    @Test func commitWithTrailerCopyFilesChangedFilesAndPartialFailure() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.copyFiles = [".env"]
        web.repos = ["web", "api"]
        o.projects = [web]
        try await withApp(o) { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "c", files: ["index.html": "v1\n"])
            try d.write(".env", "S=1\n", in: d.repo) // uncommitted in your checkout: copied, never committed
            try await startSession(api, workspace: "web/c", prompt: "hello", create: false)
            try await waitUntil("done") { model.row("web/c")?.session?.state == SessionState.awaitingInput }
            try d.write("index.html", "v2\nv3\n", in: path)
            try d.write(".env", "S=2\n", in: path)

            let c = model.commitModel(for: "web/c")
            await c.load()
            let web = try #require(c.preview?.commits.first { $0.repo.hasSuffix("web") })
            #expect(web.files == ["index.html"] && web.excluded == [".env"], "\(String(describing: c.preview))")
            #expect(c.numstat(repo: web.repo, file: "index.html")?.added == 2, "\(c.stats.map(\.repo)) vs \(web.repo)")
            #expect(c.preview?.trailers.first?.hasPrefix("Assisted-by: ") == true)
            #expect(!c.canCommit)
            c.message = "Rework index"
            #expect(c.canCommit)

            // The files changed since the dry run: shown again, not committed.
            try d.write("more.txt", "m\n", in: path)
            #expect(await c.commit(push: false) == false)
            #expect(c.filesChanged && c.preview?.commits.first { $0.repo.hasSuffix("web") }?.files == ["index.html", "more.txt"])
            #expect(await c.commit(push: false))
            #expect(c.filesChanged == false)
            #expect(model.result?.text.hasPrefix("committed web ") == true, "\(String(describing: model.result))")
            let log = try await d.git(path, "log", "-1", "--format=%B")
            #expect(log.contains("Rework index") && log.contains("Assisted-by: ") && !log.contains("Co-Authored-By"))
            #expect(!(try await d.git(path, "show", "--stat", "--format=", "HEAD")).contains(".env"), "copy_files are never committed")

            // Trailer off.
            try d.write("index.html", "v4\n", in: path)
            let again = model.commitModel(for: "web/c")
            await again.load()
            again.message = "No trailer"
            again.trailers = false
            #expect(await again.commit(push: false))
            #expect(!(try await d.git(path, "log", "-1", "--format=%B")).contains("Assisted-by"))

            // A hook refuses the second repo: the first commit stays, the
            // result line says what happened, the rest is still to commit.
            // Repos go in name order (api, then web): web's hook refuses after api committed.
            let apiPath = try #require(Self.repoPath(model, "web/c", "api"))
            try d.write("hooks/pre-commit", "#!/bin/sh\necho no; exit 1\n", in: d.repo + "/.git")
            chmod(d.repo + "/.git/hooks/pre-commit", 0o755)
            try d.write("index.html", "v5\n", in: path)
            try d.write("api.txt", "a\n", in: apiPath)
            let partial = model.commitModel(for: "web/c")
            await partial.load()
            partial.message = "Both"
            #expect(await partial.commit(push: false) == false)
            #expect(model.result?.ok == false && model.result?.text.hasPrefix("committed api ") == true && model.result?.text.contains("then:") == true, "\(String(describing: model.result))")
            #expect(partial.preview?.commits.first { $0.repo.hasSuffix("web") }?.files == ["index.html"])
            #expect(partial.preview?.commits.first { $0.repo.hasSuffix("api") }?.files.isEmpty == true)
        }
    }

    /// Push and Open Pull Requests: a new pull request, one open already,
    /// a draft, no token, and a push refused in one of two repos.
    @Test func pushCreatesPROpenAlreadyDraftNoTokenAndPartial() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        var web = DaemonFixture.Project.web
        web.repos = ["web", "api"]
        o.projects = [web]
        try await withApp(o) { d, model, api in
            let path = try await Self.workspace(d, api, model, name: "a", files: ["index.html": "v1\n"])
            try d.write("index.html", "v2\n", in: path)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Rework"))
            var r = try await api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/a"))
            var lines = PushSheet.lines(r).map(\.text)
            #expect(lines.contains("pushed web, opened PR #1") && lines.count == 2, "\(lines)")
            #expect(lines.contains("api has nothing to push"), "the repo without commits is skipped: \(lines)")
            #expect(PushSheet.lines(r).first { $0.text == "api has nothing to push" }?.skipped == true)
            #expect(PushSheet.headline(r, ref: "web/a") == "pushed web, opened PR #1 (web/a)")
            r = try await api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/a"))
            lines = PushSheet.lines(r).map(\.text)
            #expect(lines.contains("pushed web, PR #1 was open already"), "\(lines)")
            #expect(PushSheet.headline(r, ref: "web/a") == "pushed web, PR #1 open already (web/a)")

            // A draft, in a second workspace.
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "dr"))
            try await waitUntil("dr") { model.row("web/dr")?.workspace.state == WorkspaceState.ready }
            let drPath = try #require(Self.repoPath(model, "web/dr", "web"))
            try d.write("index.html", "draft\n", in: drPath)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/dr", message: "Draft"))
            let draft = try await api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/dr", title: "WIP", draft: true))
            let drWeb = try #require(draft.prs.first { $0.repo.hasSuffix("web") })
            #expect(drWeb.created && drWeb.number == 2, "\(draft)")
            let pulls = try await d.fakeGH!.pulls("web")
            #expect(pulls.count == 2 && pulls[1]["draft"] as? Bool == true && pulls[1]["title"] as? String == "WIP", "\(pulls)")

            // Commit and Push against a hook that refuses the second repo.
            try d.write("hooks/pre-receive", "#!/bin/sh\necho refused; exit 1\n", in: d.home + "/origin/web.git")
            chmod(d.home + "/origin/web.git/hooks/pre-receive", 0o755)
            let apiPath = try #require(Self.repoPath(model, "web/a", "api"))
            try d.write("index.html", "v3\n", in: path)
            try d.write("api.txt", "a\n", in: apiPath)
            _ = try await api.call(SulkyMethods.workspaceCommit, WorkspaceCommitParams(workspace: "web/a", message: "Both"))
            await PushSheet.push(ref: "web/a", model: model)
            // What was pushed, then the repo that failed in the app's
            // words (push_failed) with git's reason.
            #expect(model.result?.ok == false && model.result?.text.hasPrefix("pushed api; web failed: git push") == true, "\(String(describing: model.result))")

            // No token: the daemon's refusal, as the sheet shows it.
            _ = try await api.call(SulkyMethods.forgeLogout, ForgeTokenParams(forge: "github"))
            do {
                _ = try await api.call(SulkyMethods.workspacePr, WorkspacePRParams(workspace: "web/a"))
                Issue.record("a pull request without a token")
            } catch {
                // The remedy in the app's words.
                #expect(PushSheet.reason(SulkyError(error)) == "no GitHub token – Settings › Harnesses › Accounts", "\(error)")
            }
        }
    }

    /// A repo on GitLab says merge request and `!12` (with its
    /// project path, subgroups included); Forgejo keeps pull request and `#`.
    @Test func gitLabAndForgejoWording() {
        let mr = "https://gitlab.example.com/group/sub/shop-api/-/merge_requests/12"
        #expect(ForgeKind(url: mr) == .gitlab && ForgeKind(url: "https://codeberg.org/o/r/pulls/3") == .forgejo)
        #expect(ForgeKind(url: "https://github.com/o/r/pull/57") == .github && ForgeKind(url: "") == nil)
        #expect(ForgeKind.fullRef(url: mr, number: 12) == "group/sub/shop-api!12")
        #expect(ForgeKind.fullRef(url: "https://codeberg.org/o/r/pulls/3", number: 3) == "#3")
        let r = WorkspacePRResult(prs: [RepoPR(repo: "shop-api", number: 12, url: mr, created: true),
                                        RepoPR(repo: "web", number: 3, url: "https://codeberg.org/o/web/pulls/3")])
        #expect(PushSheet.lines(r).map(\.text) == ["pushed shop-api, opened merge request group/sub/shop-api!12", "pushed web, PR #3 was open already"])
        #expect(PushSheet.headline(r, ref: "shop/a") == "pushed shop-api and web, opened merge request group/sub/shop-api!12, PR #3 open already (shop/a)")
        #expect(ForgeKind.gitlab.draftHint?.contains("Draft:") == true && ForgeKind.github.draftHint == nil)
    }

    /// The daemon's `forge` decides before any merge request exists, the
    /// URL only without it; every label says PR #n or MR !n; the push
    /// sheet names a GitLab or Forgejo host, never GitHub's.
    @Test func forgeFromTheDaemonFirst() {
        let gl = WorkspaceRepo(repoId: "shop-api", branch: "sulky/a", ahead: 2, forge: ForgeType.gitlab, forgeHost: "gitlab.example.com")
        let gh = WorkspaceRepo(repoId: "web", branch: "sulky/a", prNumber: 57, prUrl: "https://github.com/o/web/pull/57", forgeHost: "github.com")
        #expect(ForgeKind.of(gl) == .gitlab && ForgeKind.of(gh) == .github && ForgeKind(forge: "") == nil)
        #expect(ForgeKind.of(RepoPR(forge: ForgeType.gitlab, number: 12)) == .gitlab)
        #expect(ForgeKind.label(.gitlab, 12) == "MR !12" && ForgeKind.label(gh) == "PR #57" && ForgeKind.label(nil, 3) == "PR #3")
        #expect(ForgeKind.ref(gh) == "#57" && ForgeKind.label(url: "https://gitlab.example.com/g/r/-/merge_requests/9", 9) == "MR !9")
        #expect(PushSheet.host([gl]) == "gitlab.example.com" && PushSheet.host([gh]) == nil && PushSheet.host([gl, gh]) == nil)
        let summary = PushSheet.summary(repos: [gl], mergeRequests: true, host: PushSheet.host([gl]))
        #expect(summary.hasPrefix("Pushes shop-api (2 commits) to origin on gitlab.example.com as `sulky/a` and opens a merge request."), "\(summary)")
        // A merged pull request shows no checks.
        var merged = gh
        merged.prState = "merged"
        merged.prChecks = "success"
        #expect(ProjectGit.prWords(merged) == "#57 merged")
        merged.prState = "draft"
        #expect(ProjectGit.prWords(merged) == "#57 draft · checks passing")
    }

    /// The foot lists the forges of the project's repos (a GitHub account
    /// matched by its `hosts`), none for a project without one, and an
    /// older daemon's GitHub alone.
    @Test func forgeNotesPerProject() {
        let f = ForgeStatusResult(forges: [
            ForgeAccount(forge: "github", hosts: ["github.com"], tokenSource: "keychain", user: "octo-dev"),
            ForgeAccount(forge: "gitlab", host: "gitlab.example.com", hosts: ["gitlab.example.com"], tokenSource: "keychain", user: "octo"),
        ])
        #expect(ProjectGit.forgeNotes(f) == ["forge github.com as octo-dev", "forge gitlab.example.com as octo"])
        #expect(ProjectGit.forgeNotes(f, hosts: ["gitlab.example.com", ""]) == ["forge gitlab.example.com as octo"])
        #expect(ProjectGit.forgeNotes(f, hosts: ["github.com"]) == ["forge github.com as octo-dev"])
        #expect(ProjectGit.forgeNotes(ForgeStatusResult()).isEmpty, "a project whose repos have no forge")
        #expect(ProjectGit.forgeNotes(ForgeStatusResult(name: "github.com", apiUrl: "https://api.github.com", hosts: ["github.com"], tokenSource: "GH_TOKEN", user: "octo-dev"))
            == ["forge github.com as octo-dev"])
    }

    /// A folder holding nothing but one folder shows as one row
    /// with it (“src/cart”); the row is the inner folder, so opening it
    /// opens that one. A folder with a second entry is not merged.
    @Test func compactFolders() {
        let repo = WorkspaceRepo(repoId: "web", path: "/w/web")
        let k = { (dir: String) in FileTree.key(repo.path, dir) }
        let children: [String: [FileEntry]] = [
            k(""): [FileEntry(name: "docs", path: "docs", dir: true), FileEntry(name: "src", path: "src", dir: true)],
            k("src"): [FileEntry(name: "cart", path: "src/cart", dir: true)],
            k("src/cart"): [FileEntry(name: "tax.ts", path: "src/cart/tax.ts")],
            k("docs"): [FileEntry(name: "img", path: "docs/img", dir: true), FileEntry(name: "a.md", path: "docs/a.md")],
        ]
        let tree = FileTree(repos: [repo], diffs: [], children: children, expanded: [k(""), k("src/cart")])
        let rows = tree.visibleRows
        #expect(rows.map(\.name) == ["web", "docs", "src/cart", "tax.ts"])
        let cart = rows[2]
        #expect(cart.id == k("src/cart") && cart.path == "src/cart" && cart.merged == [k("src")])
        #expect(rows[3].ancestors == [k(""), k("src/cart")])
        #expect(tree.soleFolder(repo, dir: "src")?.path == "src/cart" && tree.soleFolder(repo, dir: "docs") == nil)
    }
}
