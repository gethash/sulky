import Foundation
import SulkyKit
import Testing

/// Workspace › Prune…: ages, the purge cutoff, which button, the outcome.
struct PruneChoicesTests {
    @Test func theAgesIncludeOneDayAndTheDefaultsAreAsDecided() {
        #expect(PruneChoices.ages == [1, 7, 14, 30, 90])
        #expect(PruneChoices.ages.contains(PruneChoices.defaultPruneDays))
        #expect(PruneChoices.ages.contains(PruneChoices.defaultPurgeDays))
        #expect(PruneChoices.defaultPruneDays == 14 && PruneChoices.defaultPurgeDays == 30)
    }

    @Test func theCutoffIsAPointInTimeInUnixMilliseconds() {
        let now = Date(timeIntervalSince1970: 1_800_000_000.789)
        #expect(PruneChoices.cutoff(days: 1, now: now) == 1_800_000_000_789 - 86_400_000)
        #expect(PruneChoices.cutoff(days: 30, now: now) == 1_800_000_000_789 - 30 * 86_400_000)
        // A fixed cutoff does not move with the clock; an archive made after
        // it is always newer.
        let cutoff = PruneChoices.cutoff(days: 1, now: now)
        #expect(1_800_000_000_790 > cutoff)
    }

    @Test func purgeOffPrunesAndIsTheDefault() {
        let a = PruneChoices.action(prunable: 4, purgeOn: false, purgeable: 3, online: true)
        #expect(a == .prune && a.isDefault && !a.asks && a.prunes && !a.purges)
        #expect(PruneChoices.action(prunable: 0, purgeOn: false, purgeable: 3, online: true) == .none)
    }

    @Test func purgeOnAsksAndLeavesReturnToClose() {
        let both = PruneChoices.action(prunable: 4, purgeOn: true, purgeable: 3, online: true)
        #expect(both == .pruneAndPurge && !both.isDefault && both.asks && both.prunes && both.purges)
        let only = PruneChoices.action(prunable: 0, purgeOn: true, purgeable: 3, online: true)
        #expect(only == .purgeOnly && !only.isDefault && only.asks && !only.prunes && only.purges)
    }

    @Test func theRunIsBoundToTheRowsNothingKeeps() {
        let items = [
            PruneItem(workspace: "shop/coupon-api", reason: "pull request merged"),
            PruneItem(workspace: "shop/cart-tax", reason: "branch merged", keep: "agent working"),
            PruneItem(workspace: "shop/search-ui", reason: "pull request merged", stops: true),
            PruneItem(workspace: "infra/promo", keep: "commits not merged in web"),
        ]
        #expect(PruneChoices.prunableRefs(items) == ["shop/coupon-api", "shop/search-ui"])
        #expect(PruneChoices.prunableRefs([]).isEmpty)
    }

    @Test func purgeOnWithNoArchiveThatOldIsPurgeOff() {
        #expect(PruneChoices.action(prunable: 4, purgeOn: true, purgeable: 0, online: true) == .prune)
        #expect(PruneChoices.action(prunable: 0, purgeOn: true, purgeable: 0, online: true) == .none)
    }

    @Test func offlineAndAnAppliedReportHaveNoButton() {
        #expect(PruneChoices.action(prunable: 4, purgeOn: true, purgeable: 3, online: false) == .none)
        #expect(PruneChoices.action(prunable: 4, purgeOn: false, purgeable: 0, online: false) == .none)
        #expect(PruneChoices.action(prunable: 4, purgeOn: true, purgeable: 3, online: true, applied: true) == .none)
    }

    @Test func theOutcomeKeepsTheReportsOrderAndNamesWhatFailed() {
        let p = PurgeBatch.outcome(["a", "b", "c"], failed: ["b"])
        #expect(p.purged == ["a", "c"] && p.failed == ["b"])
        #expect(PruneChoices.Outcome(archived: 4, pruned: true, purge: p, purged: true).ok == false)
        #expect(PruneChoices.Outcome(archived: 4, pruned: true).ok)
        #expect(PruneChoices.Outcome(archived: 3, archiveFailed: 1, pruned: true).ok == false)
    }

    @Test func anArchivesBranchesAreEachListedOnce() {
        let item = PurgeItem(id: "w", branches: [
            PurgeBranch(repo: "web", branch: "sulky/x", state: "kept"),
            PurgeBranch(repo: "api", branch: "sulky/x", state: "kept"),
            PurgeBranch(repo: "docs", branch: "sulky/x", state: "deleted"),
            PurgeBranch(repo: "away", branch: "sulky/x", state: "unknown"),
            PurgeBranch(repo: "odd", branch: "sulky/y", state: "mystery"),
            PurgeBranch(repo: "none", branch: "", state: "kept"),
        ])
        let b = PruneChoices.branches(item)
        #expect(b.map(\.name) == ["sulky/x", "sulky/x", "sulky/x", "sulky/y"])
        #expect(b.map(\.state) == [.kept, .deleted, .unknown, .unknown])
        #expect(PruneChoices.branches(PurgeItem(id: "w")).isEmpty)
        var w = Workspace(id: "w")
        w.repos = item.branches.map { WorkspaceRepo(branch: $0.branch, isWorktree: true, branchState: $0.state) }
        w.repos.append(WorkspaceRepo(branch: "main", isWorktree: false))
        #expect(PruneChoices.branches(w).map(\.state) == b.map(\.state))
    }
}
