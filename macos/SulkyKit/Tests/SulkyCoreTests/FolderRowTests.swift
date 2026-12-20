import Testing
@testable import SulkyKit

/// The project folder in the tree (ProjectTreeRow README): main's row is
/// hidden while it is fresh, and the facts line reads the folder's branch
/// and changed files.
struct FolderRowTests {
    @Test func aFreshMainIsHiddenAndEveryOtherWorkspaceListed() {
        #expect(!FolderRow.shows(kind: "main", hasSession: false))
        #expect(FolderRow.shows(kind: "main", hasSession: true))
        #expect(FolderRow.shows(kind: "worktree", hasSession: false))
        #expect(FolderRow.shows(kind: "worktree", hasSession: true))
        #expect(FolderRow.shows(kind: "direct", hasSession: false))
    }

    @Test func oneBranchAcrossReposIsOneBranch() {
        let f = FolderRow.Facts(branches: ["main", "main"], changed: 3)
        #expect(f.branch == .one("main") && f.changed == 3)
    }

    @Test func differentBranchesAreCounted() {
        #expect(FolderRow.Facts(branches: ["main", "feature/vpc"], changed: 4).branch == .several(2))
        #expect(FolderRow.Facts(branches: ["a", "b", "a", "c"], changed: 0).branch == .several(3))
    }

    @Test func detachedAndNoGitSayNothingAboutTheBranch() {
        #expect(FolderRow.Facts(branches: [], changed: 0).branch == .none)
        #expect(FolderRow.Facts(branches: [""], changed: 2).branch == .none)
        // A detached repo beside one on a branch does not make two branches.
        #expect(FolderRow.Facts(branches: ["", "main"], changed: 0).branch == .one("main"))
    }

    @Test func changedNeverGoesBelowZero() {
        #expect(FolderRow.Facts(branches: ["main"], changed: -1).changed == 0)
    }
}
