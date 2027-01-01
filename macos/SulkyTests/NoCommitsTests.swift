import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// A git repo without a commit: the composer starts at Direct and says
/// why; New Project says it in the repo row.
@MainActor struct NoCommitsTests {
    private func draft(noCommits: Bool, branching: String = "new") -> NewWorkspaceDraft {
        var config = Fixtures.shopConfig
        config.branching = branching
        return NewWorkspaceDraft(staged: "shop", config: config, preview: nil,
                                 branches: [RepoBranches(repo: "shop", defaultBranch: noCommits ? "" : "main", noCommits: noCommits)])
    }

    @Test func startsAtDirectAndSaysWhy() {
        for branching in ["new", "pick", "direct"] {
            let d = draft(noCommits: true, branching: branching)
            #expect(d.noCommits && d.place == .direct)
            #expect(d.placeNote == "no commits yet: works in the folder")
            // the default is sent as direct: the project's Branching would be refused
            #expect(d.params(prompt: "x", dryRun: true).place == "direct")
        }
    }

    @Test func followsBranchingOnceThereIsACommit() {
        #expect(draft(noCommits: false, branching: "new").place == .new)
        #expect(draft(noCommits: false, branching: "pick").place == .branch)
        #expect(draft(noCommits: false, branching: "new").params(prompt: "x").place == "")
    }

    /// The repo row's words come from what the daemon says about the folder
    /// (`project.inspect_path`), not from reading this Mac's files.
    @Test func newProjectRepoRow() {
        var r = ProjectInspectResult(path: "/home/berk/src/shop", exists: true, isDir: true, isGit: true, hasCommits: false, currentBranch: "main")
        #expect(NewProjectSheet.rowLabel(RepoFacts(r).label) == "git · no commits yet")
        r.hasCommits = true
        #expect(NewProjectSheet.rowLabel(RepoFacts(r).label) == "git · main")
        r.isGit = false
        #expect(NewProjectSheet.rowLabel(RepoFacts(r).label) == "no git – referenced")
    }
}
