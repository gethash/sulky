import Foundation
import SulkyKit
import Testing

/// When the quick archive skips the sheet, and what Undo restores.
struct QuickArchiveTests {
    static let waits = ArchiveCheck(ok: true, kind: "stop")
    static let midTurn = ArchiveCheck(ok: true, kind: "stop", midTurn: true)
    static let clean = ArchiveCheck(repo: "shop/web", ok: true)
    static let dirty = ArchiveCheck(repo: "shop/web", ok: false, kind: "changes")
    static let dirtyForced = ArchiveCheck(repo: "shop/web", ok: true, kind: "changes")

    static func repo(_ branch: String, landed: Bool = true, created: Bool = true, tree: Bool = true) -> WorkspaceRepo {
        var r = WorkspaceRepo()
        r.branch = branch
        r.landed = landed
        r.createdBranch = created
        r.isWorktree = tree
        return r
    }

    @Test func aGreenWorktreeGoesWithoutTheSheet() {
        #expect(QuickArchive.isClean(kind: "worktree", checks: [Self.waits, Self.clean]))
        #expect(QuickArchive.isClean(kind: "worktree", checks: [Self.clean]), "no agent at all")
    }

    @Test func anythingYellowOrRedOpensTheSheet() {
        #expect(!QuickArchive.isClean(kind: "worktree", checks: [Self.midTurn, Self.clean]), "mid-turn warns")
        #expect(!QuickArchive.isClean(kind: "worktree", checks: [Self.clean, Self.dirty]))
        #expect(!QuickArchive.isClean(kind: "worktree", checks: [Self.clean, Self.dirtyForced]), "ok only with Force: yellow")
        #expect(!QuickArchive.isClean(kind: "worktree", checks: [ArchiveCheck(ok: false, kind: "session"), Self.clean]), "an open approval")
    }

    @Test func theFolderAndADirectWorkspaceAlwaysOpenTheSheet() {
        #expect(!QuickArchive.isClean(kind: "main", checks: []))
        #expect(!QuickArchive.isClean(kind: "direct", checks: [Self.clean]))
        #expect(!QuickArchive.isClean(kind: "", checks: [Self.clean]))
    }

    @Test func undoRestoresTheBranchTheReposShared() {
        let p = QuickArchive.undoParams(id: "ws1", name: "coupon-endpoint", repos: [Self.repo("sulky/coupon-endpoint"), Self.repo("sulky/coupon-endpoint")])
        #expect(p == WorkspaceRestoreParams(workspace: "ws1", name: "coupon-endpoint", branch: "sulky/coupon-endpoint"))
    }

    @Test func undoIsNilWhenTheBranchesDiffer() {
        #expect(QuickArchive.undoParams(id: "ws1", name: "x", repos: [Self.repo("sulky/x"), Self.repo("sulky/y")]) == nil)
        #expect(QuickArchive.undoParams(id: "ws1", name: "x", repos: []) == nil, "nothing to restore a branch from")
        #expect(QuickArchive.undoParams(id: "ws1", name: "x", repos: [Self.repo("")]) == nil)
    }

    @Test func undoIgnoresReposWithoutAWorktree() {
        let docs = Self.repo("", tree: false)
        #expect(QuickArchive.undoParams(id: "ws1", name: "x", repos: [Self.repo("sulky/x"), docs])?.branch == "sulky/x")
    }

    @Test func theBranchGoesOnlyWhenEveryWorktreeLanded() {
        #expect(QuickArchive.deletesBranch([Self.repo("sulky/x")]))
        #expect(!QuickArchive.deletesBranch([Self.repo("sulky/x"), Self.repo("sulky/x", landed: false)]))
        #expect(!QuickArchive.deletesBranch([Self.repo("feature", created: false)]), "a branch sulky did not create stays")
        #expect(!QuickArchive.deletesBranch([]))
    }

    @Test func aRestoredEntryLeavesTheNote() {
        let a = QuickArchive.Undo.Entry(title: "A", params: WorkspaceRestoreParams(workspace: "a", name: "a", branch: "sulky/a"))
        let b = QuickArchive.Undo.Entry(title: "B", params: WorkspaceRestoreParams(workspace: "b", name: "b", branch: "sulky/b"))
        let undo = QuickArchive.Undo(entries: [a, b])
        #expect(undo.remaining(afterRestoring: ["a"]) == [b])
        #expect(undo.remaining(afterRestoring: []) == [a, b])
    }

    @Test func cleanUpOffersItsFourValuesAndKeepsACustomAge() {
        #expect(CleanUp.values == ["never", "now", "1d", "7d"])
        #expect(CleanUp.current("") == "never")
        #expect(CleanUp.custom("") == nil)
        #expect(CleanUp.custom("7d") == nil)
        #expect(CleanUp.custom("36h") == "36h", "shown verbatim, not rewritten")
    }
}
