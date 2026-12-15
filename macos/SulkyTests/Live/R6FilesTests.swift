import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// Files in the session's place against a real daemon: the
/// lenses and their counts, ⌘P ranked by what the agent read, ⇧⌘F, the
/// stale banner after an outside edit and Tell the Agent – plus the pure
/// parts (references, highlighting, line starts) without one.
@Suite(.serialized)
struct R6FilesTests {
    /// The agent reads money.ts and writes notes.md: Agent lists both,
    /// newest first; Changed the diff's files; ⌘P puts the read file
    /// before an unread one; ⇧⌘F finds a line and opens it; an outside
    /// edit makes money.ts stale; Tell the Agent queues the prompt.
    @Test func lensesSearchStaleAndTell() async throws {
        try await withApp { d, model, api in
            for (f, text) in ["src/money.ts": "export const round = 1\n", "src/total.ts": "const total = round(2)\n", "README.md": "hello\n"] {
                try d.write(f, text, in: d.repo)
            }
            try await d.commit(in: d.repo, "base files")
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "f"))
            try await waitUntil("the workspace") { model.row("web/f")?.workspace.state == WorkspaceState.ready }
            let path = try #require(R4cDiffTests.repoPath(model, "web/f", "web"))

            try await startSession(api, workspace: "web/f", prompt: "READ:src/money.ts", create: false)
            try await waitUntil("read") {
                let session = model.row("web/f")?.session
                return session?.state == SessionState.awaitingInput && (session?.filesRead ?? 0) >= 1
            }
            _ = try await api.call(SulkyMethods.sessionPrompt, SessionPromptParams(workspace: "web/f", text: "WRITE:notes.md"))
            try await waitUntil("written") {
                model.row("web/f")?.session?.state == SessionState.awaitingInput && (model.row("web/f")?.session?.filesRead ?? 0) >= 2
            }

            // ⌥⌘I shows the files sidebar; its title turns to Hide Files.
            model.select(ref: "web/f")
            try await waitUntil("shown") { model.session.row?.ref == "web/f" }
            AppCommand.command(.toggleFiles).run(model)
            #expect(model.filesSidebarOpen)
            #expect(String(localized: AppCommand.command(.toggleFiles).title(for: model)) == String(localized: "Hide Files"))
            #expect(AppCommand.command(.openAnyFile).isEnabled(model) && AppCommand.command(.searchInFiles).isEnabled(model))
            let files = model.files
            files.show(ref: "web/f")

            // Agent: what it read or edited, newest first.
            try await waitUntil("what the agent saw") { files.seen.count == 2 }
            #expect(files.seen.map(\.path) == ["notes.md", "src/money.ts"])
            #expect(files.seen.allSatisfy { !$0.stale })
            try await waitUntil("the diff") { files.changedCount(model.diff(for: "web/f")) == 1 }
            files.lens = .agent
            // By turn, newest first – turn 2 wrote notes.md, turn 1 read money.ts.
            try await waitUntil("the turns") {
                await model.session.loadHistory()
                return model.session.turnFacts.count >= 2
            }
            let groups = files.agentGroups(editing: [], subagents: [])
            #expect(groups.map(\.kind) == [.turn(seq: files.seen[0].editTurn ?? -1, number: 2), .turn(seq: files.seen[1].readTurn ?? -1, number: 1)],
                    "\(groups.map(\.kind))")
            #expect(groups.map { $0.rows.map(\.path) } == [["notes.md"], ["src/money.ts"]])
            #expect(groups.map { $0.rows.map(\.mark) } == [[.edited], [.read]])
            #expect(AgentGroup.summary(groups) == (files: 2, edited: 1, read: 1, stale: 0))
            var tree = files.tree(diffs: model.diff(for: "web/f"), conflicts: [], editing: [])
            // Changed: only the diff's file, under its repo's root.
            AppCommand.forKey("1", scopes: [.files])?.run(model)
            #expect(files.lens == .changed)
            try await waitUntil("the root listing") { files.children.keys.contains(FileTree.key(path, "")) }
            tree = files.tree(diffs: model.diff(for: "web/f"), conflicts: [], editing: [])
            #expect(files.rows(tree).filter { !$0.dir }.map(\.path) == ["notes.md"])
            // The Changes lens: notes.md is not committed.
            let changes = ChangesRepo.list(repos: try #require(model.row("web/f")).workspace.repos, diffs: model.diff(for: "web/f"))
            #expect(changes.first?.uncommitted.map(\.path) == ["notes.md"] && changes.first?.hasChanges == true)
            let note = try #require(changes.first?.uncommitted.first)
            let seen = try #require(files.seen(FileTree.key(path, note.path)))
            #expect(ChangesLens.voice(note, seen: seen, editing: false).contains("in the agent's context"))
            AppCommand.forKey("3", scopes: [.files])?.run(model)
            tree = files.tree(diffs: model.diff(for: "web/f"), conflicts: [], editing: [])
            #expect(files.rows(tree).contains { $0.path == "src" && $0.dir })

            // ⌘P: the read file ranks before an unread one; ↩ opens it.
            AppCommand.command(.openAnyFile).run(model)
            #expect(files.quickOpen)
            files.quickQuery = "ts"
            try await waitUntil("⌘P results") { files.quickResults.contains { $0.path == "src/total.ts" } }
            let paths = files.quickResults.map(\.path)
            let money = try #require(paths.firstIndex(of: "src/money.ts"))
            #expect(money < (paths.firstIndex(of: "src/total.ts") ?? .max), "read before unread: \(paths)")
            #expect(files.quickResults[money].why == "read" && files.quickResults[money].read)
            files.openQuickResult(money)
            #expect(!files.quickOpen && files.preview?.path == "src/money.ts" && files.lens == .all)
            // It opens as a preview tab beside Chat.
            #expect(files.activeTab == .file(repo: path, path: "src/money.ts") && files.tabs.preview == files.activeTab && model.fileTabInFront)
            try await waitUntil("the preview") { files.preview?.content?.text == "export const round = 1\n" }
            // The turn numbers come from the session's turns (the browser
            // loads them when it appears; no view here).
            try await waitUntil("the turns") {
                await model.session.loadHistory()
                return model.session.turnFacts.count >= 2
            }
            #expect(files.contextLine(files.seen(files.preview!.id)).contains("read in turn 1"))

            // ⇧⌘F: the sidebar on the Search lens, its field asked for; a
            // line in total.ts; ↩ opens the preview at it.
            AppCommand.command(.searchInFiles).run(model)
            #expect(files.lens == .search && model.filesSidebarOpen && files.searchFocusPending)
            files.grepQuery = "round("
            try await waitUntil("grep hits") { files.grepHits.contains { $0.path == "src/total.ts" } }
            let hit = try #require(files.grepHits.firstIndex { $0.path == "src/total.ts" })
            #expect(files.grepHits[hit].line == 1 && files.grepHits[hit].column == 15)
            #expect(AppCommand.command(.nextSearchHit).isEnabled(model), "⌃⌘G while there are hits")
            files.openGrepHit(hit)
            #expect(files.preview?.path == "src/total.ts" && files.lineSelection == 1...1)
            // The lens stays, the hit stays selected, the tab says where it is.
            #expect(files.lens == .search && files.grepIndex == hit)
            #expect(files.hitLabel(for: .file(repo: path, path: "src/total.ts")) == "hit \(hit + 1) of \(files.grepHits.count)")
            #expect(files.recent.first?.query == "round(", "an opened hit keeps its search among the recent ones")
            // The hit replaced the preview tab in its place.
            #expect(files.tabs.tabs == [.file(repo: path, path: "src/total.ts")])
            // File names above the hits: ⌘P's source, only names that hold the words.
            files.grepQuery = "money"
            try await waitUntil("file names") { files.grepNames.contains { $0.path == "src/money.ts" } }
            #expect(!files.grepNames.contains { $0.path == "src/total.ts" }, "a hit in its contents is no name")
            // ⌥↩: the line as a reference for the composer; the edit keeps the tab.
            #expect(files.reference?.text.hasSuffix("src/total.ts:1") == true)
            files.addReference()
            #expect(model.pendingReference?.path == "src/total.ts" && model.pendingReference?.from == 1)
            #expect(files.tabs.preview == nil)

            // You edit money.ts outside the session: the agent's copy is stale.
            try d.write("src/money.ts", "export const round = 22 // changed by you\n", in: path)
            try await waitUntil("stale") {
                await files.loadSeen()
                return files.staleFile?.path == "src/money.ts"
            }
            let stale = try #require(files.staleFile)
            #expect(files.contextLine(stale).contains("changed since"))
            // Written by you, not by a sulky session: changed outside sulky, with its time.
            #expect(stale.change?.writer == .outside && (stale.change?.at ?? 0) > 0)
            // Tell the Agent: the prompt waits for the turn's end – the
            // session is idle, so it goes out now.
            await files.tellAgent(stale)
            #expect(files.staleFile == nil, "dismissed once told")
            let told = FileBrowserModel.tellText(stale)
            #expect(told == "money.ts changed since you read it – read it again before you use it.")
            try await waitUntil("the prompt went out") {
                (try? await api.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(workspace: "web/f")))?.entries.contains { $0.kind == "prompt" && $0.text == told } == true
            }

            // Hidden: ⌘P still works; ⌘W's command closes the tab, Chat comes back.
            AppCommand.command(.toggleFiles).run(model)
            #expect(!model.filesSidebarOpen && AppCommand.command(.openAnyFile).isEnabled(model))
            AppCommand.command(.closeFileTab).run(model)
            #expect(!model.fileTabInFront && files.tabs.isEmpty)
        }
    }

    /// Against a real daemon: two commits in the workspace show in History
    /// (`workspace.history`, Branch scope) under the working tree's row
    /// and above the merge-base; a third arrives without asking (the
    /// lease's refs event, or the git facts); an opened commit lists its
    /// file (`workspace.diff` scope commit), which opens the commit's
    /// patch as a tab; Compare with Base diffs the commit against the base.
    @Test func historyListsTheBranchsCommits() async throws {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms" // ahead comes with the git check
        try await withApp(o) { d, model, api in
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "cm"))
            try await waitUntil("the workspace") { model.row("web/cm")?.workspace.state == WorkspaceState.ready }
            let path = try #require(R4cDiffTests.repoPath(model, "web/cm", "web"))
            model.select(ref: "web/cm")
            try await waitUntil("shown") { model.session.row?.ref == "web/cm" }
            HeaderChips.openChanges(model)
            let files = model.files
            let log = files.gitLog
            #expect(model.filesSidebarOpen && files.lens == .changed && files.ref == "web/cm")
            log.show(ref: "web/cm")
            await log.load()?.value
            #expect(log.log?.state == "ok" && log.log?.commits.isEmpty == true, "a fresh branch has none of its own")
            #expect(log.log?.mergeBase.isEmpty == false && log.log?.upstream == "")

            try d.write("src/price.ts", "export const price = 1\n", in: path)
            try await d.commit(in: path, "Add the price module")
            try d.write("src/price.ts", "export const price = 2\n", in: path)
            try await d.commit(in: path, "Raise the price")
            try d.write("src/price.ts", "export const price = 3\n", in: path)
            try await waitUntil("the commits listed") {
                if log.log?.commits.map(\.subject) == ["Raise the price", "Add the price module"] { return true }
                await log.load()?.value
                return false
            }
            try await waitUntil("the uncommitted edit") { model.diff(for: "web/cm").first?.numstat.contains(where: \.uncommitted) == true }
            let rows = log.rows(diffs: model.diff(for: "web/cm"))
            let shas = try #require(log.log?.commits.map(\.sha))
            #expect(rows.map(\.id) == [GitHistoryRow.workingTreeID] + shas.map(GitHistoryRow.commitID) + ["mb\u{0}" + (log.log?.mergeBase ?? "")])
            #expect(rows[1].graph.segments.first?.dashed == true, "the working tree's line runs into HEAD")
            #expect(log.log?.commits.first?.refs.contains { $0.kind == "head" } == true)
            #expect(log.log?.aheadBase == 2 && log.log?.commits.allSatisfy { $0.attribution == nil } == true, "made by hand: the author shows")

            // A third commit shows without a load of ours.
            try await d.commit(in: path, "Price three")
            try await waitUntil("the third commit", timeout: 20) { log.log?.commits.first?.subject == "Price three" }

            // The first commit opened: its file under it, the file opens
            // the commit's tab.
            let first = shas[1]
            log.setExpanded(first, true)
            try await waitUntil("its files") {
                log.rows(diffs: model.diff(for: "web/cm")).contains { $0.id == GitHistoryRow.fileID(first, "src/price.ts") }
            }
            let web = try #require(files.resolve(repo: path))
            files.openCommitFile(web, sha: first, path: "src/price.ts", keep: false)
            #expect(model.fileTabInFront && files.activeTab == .commit(repo: path, sha: first))
            try await waitUntil("the commit's patch") { files.commitPatch(path, sha: first) != nil || files.commitError(path, sha: first) != nil }
            let patch = try #require(files.commitPatch(path, sha: first))
            #expect(patch.first?.hunks.first?.lines.contains { $0.kind == .add && $0.text.contains("price = 1") } == true, "the commit, not the worktree")
            #expect(files.commit(path, sha: first)?.subject == "Add the price module")

            // Compare with Base: the commit against the base, the branch's
            // work up to it.
            let diff = model.diffModel(for: "web/cm")
            diff.compare(DiffModel.CommitCompare(repo: web, sha: shas[0], against: "base"))
            await diff.load()
            #expect(diff.compare != nil && diff.files.map(\.path) == ["src/price.ts"])
            #expect(diff.files.first?.lines.contains { $0.kind == .add && $0.text.contains("price = 2") } == true)
            diff.setScope(.branch)
            #expect(diff.compare == nil)
        }
    }

    /// The Timeline of a file with two commits: two rows, newest first,
    /// under the uncommitted one while the file differs from the last
    /// commit; Diff with Previous on the older opens its patch as a tab,
    /// and the Timeline stays on the file while that tab is in front.
    @Test func timelineListsAFilesCommits() async throws {
        var o = DaemonFixture.Options()
        o.daemon["conflict_check"] = "200ms"
        try await withApp(o) { d, model, api in
            _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: "web", name: "tl"))
            try await waitUntil("the workspace") { model.row("web/tl")?.workspace.state == WorkspaceState.ready }
            let path = try #require(R4cDiffTests.repoPath(model, "web/tl", "web"))
            try d.write("src/price.ts", "export const price = 1\n", in: path)
            try await d.commit(in: path, "Add the price module")
            try d.write("src/price.ts", "export const price = 2\n", in: path)
            try await d.commit(in: path, "Raise the price")
            model.select(ref: "web/tl")
            try await waitUntil("shown") { model.session.row?.ref == "web/tl" }
            let files = model.files
            files.showSidebar(lens: .all)
            let web = try #require(files.resolve(repo: path))
            let timeline = files.timeline
            let target = FileTimelineModel.Target(repo: web, path: "src/price.ts")
            timeline.show(ref: "web/tl", target: target)
            try await waitUntil("the commits listed") {
                if timeline.state.history?.entries.map(\.subject) == ["Raise the price", "Add the price module"] { return true }
                await timeline.load()?.value
                return false
            }
            #expect(timeline.error == nil && !timeline.unavailable)
            #expect(timeline.state.history?.entries.allSatisfy { $0.kind == "commit" && $0.attribution == nil } == true, "made by hand: no session")
            var rows = timeline.rows(diffs: model.diff(for: "web/tl"))
            #expect(rows.count == 2 && rows.allSatisfy { if case .commit = $0.kind { true } else { false } })

            // An uncommitted change puts its row on top.
            try d.write("src/price.ts", "export const price = 3\n", in: path)
            try await waitUntil("the uncommitted row") {
                rows = timeline.rows(diffs: model.diff(for: "web/tl"))
                return rows.first?.id == FileTimelineRow.uncommittedID
            }
            #expect(rows.count == 3)

            // Diff with Previous on the older commit: its patch at the file.
            let last = try #require(rows.last)
            let older = try #require(last.entry)
            timeline.diffWithPrevious(last, keep: false)
            #expect(model.fileTabInFront && files.activeTab == .commit(repo: path, sha: older.sha))
            try await waitUntil("the commit's patch") { files.commitPatch(path, sha: older.sha) != nil || files.commitError(path, sha: older.sha) != nil }
            let patch = try #require(files.commitPatch(path, sha: older.sha))
            #expect(patch.first?.hunks.first?.lines.contains { $0.kind == .add && $0.text.contains("price = 1") } == true, "the commit, not the worktree")
            #expect(files.commit(path, sha: older.sha)?.subject == "Add the price module", "the tab's head from the Timeline")
            #expect(timeline.follow(files) == target, "the Timeline stays on the file")
        }
    }

    /// One row per file, newest first; the newest call decides stale;
    /// Dismiss hides the banner.
    @Test func seenFilesFoldPerFile() {
        let web = WorkspaceRepo(repoId: "shop/web", path: "/w/web")
        let api = WorkspaceRepo(repoId: "shop/api", path: "/w/api")
        let rows = [
            FileReadInfo(repo: "shop/web", rel: "src/a.ts", kind: "read", seq: 10, turn: 20),
            FileReadInfo(repo: "shop/web", rel: "src/a.ts", kind: "edit", seq: 30, turn: 40),
            FileReadInfo(repo: "api", rel: "go.mod", kind: "read", seq: 35, turn: 40, stale: true),
            FileReadInfo(repo: "elsewhere", rel: "x", kind: "read", seq: 50, turn: 0),
        ]
        let seen = SeenFile.list(rows, repos: [web, api])
        #expect(seen.map(\.path) == ["go.mod", "src/a.ts"], "newest first, a foreign repo left out")
        #expect(seen[1].readTurn == 20 && seen[1].editTurn == 40 && !seen[1].stale)
        #expect(seen[0].stale && seen[0].repo == api, "found by short name")

        let m = FileBrowserModel()
        m.stage(ref: "shop/x", children: [:], seen: seen, lens: .agent, preview: nil)
        #expect(m.staleFile?.path == "go.mod")
        m.dismiss(seen[0])
        #expect(m.staleFile == nil)
    }

    /// `@web/src/cart/tax.ts:15-24`, a single line, a whole file.
    @Test func referenceText() {
        #expect(FileReference(repo: "web", path: "src/cart/tax.ts", from: 15, to: 24).text == "@web/src/cart/tax.ts:15-24")
        #expect(FileReference(repo: "web", path: "src/cart/tax.ts", from: 4, to: 4).text == "@web/src/cart/tax.ts:4")
        #expect(FileReference(repo: "", path: "README.md").text == "@README.md")
        #expect(FileReference(repo: "web", path: "a.ts", from: 15, to: 24).lines == "15–24")
    }

    /// Comments and strings dim, the rest ink; an apostrophe in prose does
    /// not dim the rest of the file.
    @Test func monochromeHighlighting() {
        let ts = "const a = 'x' // note\n/* block */ let b = 2\n"
        let ranges = FileHighlight.dimRanges(ts, path: "a.ts").map { (ts as NSString).substring(with: $0) }
        #expect(ranges == ["'x'", "// note", "/* block */"])
        #expect(FileHighlight.dimRanges("# heading\nit's fine\n", path: "notes.md").isEmpty)
        let py = FileHighlight.dimRanges("x = 1  # comment\n", path: "a.py").map { ("x = 1  # comment\n" as NSString).substring(with: $0) }
        #expect(py == ["# comment"])
    }

    /// Line starts for the gutter and the selection's lines.
    @Test func lineStarts() {
        #expect(FilePreviewText.lineStarts("a\nbb\nc") == [0, 2, 5])
        #expect(FilePreviewText.lineStarts("a\nbb\n") == [0, 2], "a final newline starts no line")
        #expect(FilePreviewText.lineStarts("") == [0])
    }

    /// The gutter: this session's turns as bars in `add` with their number,
    /// an earlier session's in `faint` without one.
    @Test func gutterMarks() {
        let marks = GutterMark.marks([LineTurns(from: 4, to: 7, turn: 700, session: "s1"), LineTurns(from: 9, to: 9, turn: 100, session: "old")],
                                     session: "s1", number: { $0 == 700 ? 7 : nil })
        #expect(marks[0] == GutterMark(from: 4, to: 7, label: "turn 7", current: true))
        #expect(marks[1] == GutterMark(from: 9, to: 9, label: "", current: false))
    }
    /// In the Changed lens: `src` holds the changed `cart` and the
    /// unchanged `search`, which the lens hides, so the row is
    /// “src/cart”; in All both show under `src`.
    @Test func compactFoldersInChangedLens() {
        let repo = WorkspaceRepo(repoId: "web", path: "/w/web")
        let k = { (dir: String) in FileTree.key(repo.path, dir) }
        let children: [String: [FileEntry]] = [
            k(""): [FileEntry(name: "src", path: "src", dir: true, status: "M"), FileEntry(name: "README.md", path: "README.md")],
            k("src"): [FileEntry(name: "cart", path: "src/cart", dir: true, status: "M"), FileEntry(name: "search", path: "src/search", dir: true)],
            k("src/cart"): [FileEntry(name: "tax.ts", path: "src/cart/tax.ts", status: "M"), FileEntry(name: "total.ts", path: "src/cart/total.ts")],
            k("src/search"): [FileEntry(name: "facets.ts", path: "src/search/facets.ts")],
        ]
        let diffs = [RepoDiff(repo: "web", path: "/w/web", files: ["src/cart/tax.ts"], numstat: [FileStat(path: "src/cart/tax.ts", added: 6, deleted: 4, status: "M")])]
        let expanded: Set<String> = [k(""), k("src"), k("src/cart")]
        var tree = FileTree(repos: [repo], diffs: diffs, changedOnly: true, children: children, expanded: expanded)
        #expect(tree.visibleRows.map(\.name) == ["web", "src/cart", "tax.ts"])
        #expect(tree.visibleRows[1].merged == [k("src")])
        tree.changedOnly = false
        #expect(tree.visibleRows.map(\.name) == ["web", "src", "cart", "tax.ts", "total.ts", "search", "README.md"])
    }

    /// The Search lens's rows: every match of the query underlined, case
    /// as asked; a regular expression found again; a bad one marks nothing.
    @Test func grepMatchesUnderlined() {
        let line = "return round(exact, 2) + Round(x)"
        #expect(GrepMatch(query: "round(").ranges(in: line).map { String(line[$0]) } == ["round(", "Round("])
        #expect(GrepMatch(query: "round(", matchCase: true).ranges(in: line).map { String(line[$0]) } == ["round("])
        #expect(GrepMatch(query: "r[a-z]+d\\(", regex: true).ranges(in: line).map { String(line[$0]) } == ["round(", "Round("])
        #expect(GrepMatch(query: "(", regex: true).ranges(in: line).isEmpty)
        let runs = GrepHitRow.line("    " + line, match: GrepMatch(query: "exact"))
        #expect(String(runs.characters) == line, "without its indent")
        let marked = runs.runs.filter { $0.underlineStyle != nil }.map { String(runs[$0.range].characters) }
        #expect(marked == ["exact"])
    }
}
