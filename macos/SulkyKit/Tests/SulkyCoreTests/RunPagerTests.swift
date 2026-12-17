import Foundation
import SulkyKit
import Testing

/// Paging a workspace's runs upward and an archived
/// workspace's history, the archived group's pages and what a
/// restore does per repo.
struct RunPagerTests {
    static func run(_ id: String, at t: Int, ws: String = "w1", forkedFrom: String = "") -> Session {
        var s = Session(id: id, workspaceId: ws, harness: "claude", createdAt: t)
        s.forkedFrom = forkedFrom
        return s
    }

    static func page(_ s: Session?, more: Bool, restored: [Workspace] = []) -> WorkspaceSessionsResult {
        WorkspaceSessionsResult(sessions: s.map { [$0] } ?? [], more: more, restoredFrom: restored)
    }

    @Test func purgeRequiresAnArchivedIDAndConfirmation() {
        let archived = Workspace(id: "archive-a", projectId: "shop", name: "same", archivedAt: 123)
        let active = Workspace(id: "active-a", projectId: "shop", name: "same")
        #expect(ArchivePurge.request(active, online: true, confirmed: true) == nil)
        #expect(ArchivePurge.request(archived, online: false, confirmed: true) == nil)
        #expect(ArchivePurge.request(archived, online: true, confirmed: false) == nil)
        let request = ArchivePurge.request(archived, online: true, confirmed: true)
        #expect(request?.workspace == "archive-a" && request?.confirm == true)
    }

    @Test func pagesRunsNewestFirstUntilNoneIsLeft() {
        let c = Self.run("c", at: 300), b = Self.run("b", at: 200), a = Self.run("a", at: 100)
        var p = RunPager(current: c)
        #expect(p.before == 300 && !p.done)
        #expect(p.take(Self.page(b, more: true)) == .show(b))
        #expect(p.before == 200, "the next page asks before the run just shown")
        #expect(p.take(Self.page(a, more: false)) == .show(a))
        #expect(p.done && p.before == nil)
        #expect(p.runs.map(\.id) == ["b", "a"])
        #expect(p.take(Self.page(a, more: false)) == .done, "nothing after done")
        #expect(p.next(after: a)?.id == "b" && p.next(after: b)?.id == "c" && p.next(after: c) == nil)
    }

    @Test func anEmptyPageOrAnOlderRunEnds() {
        var p = RunPager(current: Self.run("c", at: 300))
        #expect(p.take(Self.page(nil, more: false)) == .done)
        #expect(p.done)
        var q = RunPager(current: Self.run("c", at: 300))
        // An answer that is not older would page forever: it ends.
        #expect(q.take(Self.page(Self.run("c", at: 300), more: true)) == .done)
        #expect(RunPager(current: Self.run("x", at: 0)).done, "a run without a start has nothing before it")
    }

    @Test func aForksSourceIsSkippedAndNamed() {
        let fork = Self.run("f", at: 300, forkedFrom: "s")
        let source = Self.run("s", at: 200), older = Self.run("o", at: 100)
        var p = RunPager(current: fork)
        #expect(p.take(Self.page(source, more: true)) == .skip)
        #expect(p.before == 200 && p.forkSources["f"] == source)
        #expect(p.take(Self.page(older, more: false)) == .show(older))
        #expect(p.runs.map(\.id) == ["o"])
        #expect(p.boundary(above: fork, after: older) == .forked(fork, source: source))
        #expect(p.boundary(above: older, after: nil) == .restarted(older))
        // The last answer a source and nothing left: done, the fork at the top.
        var q = RunPager(current: fork)
        #expect(q.take(Self.page(source, more: false)) == .done)
        #expect(q.forkAtTop == fork)
    }

    @Test func aRestoreCrossesIntoTheArchivedWorkspace() {
        let archived = Workspace(id: "w0", name: "tax-export", archivedAt: 5_000)
        let now = Self.run("n", at: 300, ws: "w1"), old = Self.run("o", at: 100, ws: "w0")
        var p = RunPager(current: now)
        #expect(p.take(Self.page(old, more: false, restored: [archived])) == .show(old))
        #expect(p.restoredFrom["w0"] == archived)
        #expect(p.boundary(above: now, after: old) == .restored(now, from: archived))
        // Within one workspace a run restarts.
        let again = Self.run("a", at: 400, ws: "w1")
        #expect(p.boundary(above: again, after: now) == .restarted(again))
    }

    @Test func archivedGroupPages() {
        let a = Workspace(id: "a", archivedAt: 300), b = Workspace(id: "b", archivedAt: 200), c = Workspace(id: "c", archivedAt: 100)
        #expect(ArchivedPaging.before([]) == 0)
        #expect(ArchivedPaging.before([a, b]) == 200)
        #expect(ArchivedPaging.merge([a, b], [b, c]).map(\.id) == ["a", "b", "c"], "each once, newest first")
        #expect(ArchivedPaging.more(20) && !ArchivedPaging.more(7))
        #expect(ArchivedPaging.count(7, more: false) == "7" && ArchivedPaging.count(20, more: true) == "20+")
    }

    @Test func restoreWays() {
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "continued", branch: "sulky/x")) == .continues(branch: "sulky/x", fromRemote: false))
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "from_remote", branch: "sulky/x")) == .continues(branch: "sulky/x", fromRemote: true))
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "new", branch: "sulky/y", oldBranch: "sulky/x", base: "main"))
            == .fresh(branch: "sulky/y", base: "main", old: "sulky/x"))
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "direct")) == .direct)
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "left_out", oldBranch: "sulky/x")) == .leftOut(old: "sulky/x"))
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "branched", branch: "x-redo", oldBranch: "sulky/x")) == .branched(branch: "x-redo", old: "sulky/x"))
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "direct", oldBranch: "sulky/x")) == .folder(old: "sulky/x", state: .kept))
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "direct", oldBranch: "sulky/x", oldBranchDeleted: true)) == .folder(old: "sulky/x", state: .deleted))
        #expect(RestoreWay(RestoredRepo(repo: "web", how: "direct", oldBranch: "sulky/x", oldBranchUnknown: true)) == .folder(old: "sulky/x", state: .unknown))
    }

    @Test func restoreChoice() {
        // Unchosen: where the archived workspace worked; a named branch
        // makes a direct one a worktree, as the daemon decides.
        #expect(RestoreChoice().effectivePlace(kind: "worktree") == "new")
        #expect(RestoreChoice().effectivePlace(kind: "direct") == "direct")
        #expect(RestoreChoice().effectivePlace(kind: "main") == "direct")
        #expect(RestoreChoice(branch: " redo ").effectivePlace(kind: "direct") == "new")
        #expect(RestoreChoice(place: "direct").effectivePlace(kind: "worktree") == "direct")

        #expect(RestoreChoice().problem(kind: "worktree") == nil)
        #expect(RestoreChoice(place: "branch").problem(kind: "worktree") == .branchNeeded)
        #expect(RestoreChoice(place: "direct", branch: "x").problem(kind: "worktree") == .directTakesNoBranch)
        for bad in ["-x", "a..b", "a b", "a:b", "a~1", "a^", "a?", "a*", "a[", "a\\b"] {
            #expect(RestoreChoice(branch: bad).problem(kind: "worktree") == .badBranch, "\(bad)")
        }
        #expect(RestoreChoice(branch: "fix/login-redo").problem(kind: "worktree") == nil)

        var c = RestoreChoice(branch: "x")
        c.choose(place: "direct")
        #expect(c == RestoreChoice(place: "direct", branch: ""), "direct takes no branch")
        c.choose(place: "new")
        #expect(c.place == "new")

        let p = RestoreChoice(place: "new", branch: " redo ").params(workspace: "id1", name: "feat", dryRun: true)
        #expect(p.workspace == "id1" && p.name == "feat" && p.place == "new" && p.branch == "redo" && p.dryRun)
        #expect(RestoreChoice(branch: "a").key(name: "n") != RestoreChoice(branch: "b").key(name: "n"))
        #expect(RestoreChoice(branch: "a").key(name: "n") == RestoreChoice(branch: " a").key(name: "n"))
    }
}
