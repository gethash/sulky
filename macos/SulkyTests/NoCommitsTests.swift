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

    @Test func newProjectRepoRow() throws {
        let dir = FileManager.default.temporaryDirectory.appending(path: "nocommits-" + UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let git = dir.appending(path: ".git")
        try FileManager.default.createDirectory(at: git.appending(path: "refs/heads"), withIntermediateDirectories: true)
        try "ref: refs/heads/main\n".write(to: git.appending(path: "HEAD"), atomically: true, encoding: .utf8)
        #expect(NewProjectSheet.gitLabel(dir) == "git · no commits yet")
        // a loose ref: the first commit exists
        try "0123456789012345678901234567890123456789\n".write(to: git.appending(path: "refs/heads/main"), atomically: true, encoding: .utf8)
        #expect(NewProjectSheet.gitLabel(dir) == "git · main")
        // a packed ref counts too
        try FileManager.default.removeItem(at: git.appending(path: "refs/heads/main"))
        try "# pack-refs\n0123456789012345678901234567890123456789 refs/heads/main\n".write(to: git.appending(path: "packed-refs"), atomically: true, encoding: .utf8)
        #expect(NewProjectSheet.gitLabel(dir) == "git · main")
    }
}
