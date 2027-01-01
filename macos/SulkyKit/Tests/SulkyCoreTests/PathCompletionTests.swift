import SulkyKit
import Testing

/// The path field's list for a daemon on another machine (board 522), and
/// the labels a folder gets from what the daemon says about it.
struct PathCompletionTests {
    private func answer(_ prefix: String, _ dirs: [FSDir]) -> FSDirsResult {
        FSDirsResult(dir: "/home/berk/src", prefix: prefix, dirs: dirs)
    }

    private let dirs = [
        FSDir(name: "sulky", path: "/home/berk/src/sulky", git: true, branch: "main"),
        FSDir(name: "sulky-website", path: "/home/berk/src/sulky-website", git: true, branch: "gh-pages"),
        FSDir(name: "sulky-notes", path: "/home/berk/src/sulky-notes"),
        FSDir(name: "sulphur", path: "/home/berk/src/sulphur", git: true, detached: true),
    ]

    @Test func onlyAbsoluteAndHomePathsAreAsked() {
        #expect(PathCompletion.wantsCompletion("~/src/sul"))
        #expect(PathCompletion.wantsCompletion(" /srv/"))
        #expect(!PathCompletion.wantsCompletion("src/sul"))
        #expect(!PathCompletion.wantsCompletion("~"))
        #expect(!PathCompletion.wantsCompletion(""))
    }

    @Test func rowsKeepThePathAsTyped() {
        var c = PathCompletion()
        c.update(typed: "~/src/sul", result: answer("sul", dirs))
        #expect(c.rows.map(\.display) == ["~/src/sulky", "~/src/sulky-website", "~/src/sulky-notes", "~/src/sulphur"])
        #expect(c.rows.map(\.label) == [.git(branch: "main"), .git(branch: "gh-pages"), .noGit, .detached])
        #expect(c.rows[0].matched == 3 && c.rows[0].path == "/home/berk/src/sulky")
        #expect(c.isShown && c.selected == 0)
    }

    @Test func tabCompletesTheChosenRowForTheNextLevel() {
        var c = PathCompletion()
        c.update(typed: "~/src/sul", result: answer("sul", dirs))
        #expect(c.tabCompletion == "~/src/sulky/")
        c.moveDown()
        c.moveDown()
        #expect(c.tabCompletion == "~/src/sulky-notes/")
    }

    @Test func arrowsStopAtTheEnds() {
        var c = PathCompletion()
        c.update(typed: "~/src/sul", result: answer("sul", dirs))
        c.moveUp()
        #expect(c.selected == 0)
        for _ in 0..<10 { c.moveDown() }
        #expect(c.selected == 3)
    }

    @Test func returnAddsTheChosenFolderOrWhatWasTyped() {
        var c = PathCompletion()
        c.update(typed: "~/src/sul", result: answer("sul", dirs))
        #expect(c.submission == "/home/berk/src/sulky")
        // A typed folder with a trailing slash lists its children but is the one to add.
        var d = PathCompletion()
        d.update(typed: "~/src/", result: answer("", dirs))
        #expect(d.selected == nil && d.submission == "~/src/")
        d.moveDown()
        #expect(d.submission == "/home/berk/src/sulky")
        d.moveUp()
        #expect(d.selected == 0)
    }

    @Test func anAnswerForOlderTextIsDropped() {
        var c = PathCompletion()
        c.update(typed: "~/src/sulk", result: answer("sulk", Array(dirs.prefix(3))))
        #expect(c.rows.count == 3)
        // "~/src/sulp" was typed meanwhile; the answer for "sulk" arrives late.
        c.typing("~/src/sulp")
        c.update(typed: "~/src/sulp", result: answer("sulk", dirs))
        #expect(c.rows.count == 3, "kept: the late answer is not for this text")
    }

    @Test func typingChoosesNothingUntilTheAnswerComes() {
        var c = PathCompletion()
        c.update(typed: "~/src/sul", result: answer("sul", dirs))
        c.typing("~/src/sulk")
        #expect(c.selected == nil && c.submission == "~/src/sulk")
        c.update(typed: "~/src/sulk", result: answer("sulk", Array(dirs.prefix(3))))
        #expect(c.selected == 0 && c.rows.count == 3)
        c.typing("src")
        #expect(!c.isShown && c.typed == "src")
    }

    @Test func theChoiceStaysOnItsFolderWhenTheListChanges() {
        var c = PathCompletion()
        c.update(typed: "~/src/su", result: answer("su", dirs))
        c.moveDown()
        c.moveDown()
        #expect(c.rows[c.selected!].name == "sulky-notes")
        c.update(typed: "~/src/sulky", result: answer("sulky", Array(dirs.prefix(3))))
        #expect(c.rows[c.selected!].name == "sulky-notes")
    }

    @Test func noRowsNoCompletion() {
        var c = PathCompletion()
        c.update(typed: "~/nope/x", result: FSDirsResult(dir: "/home/berk/nope", prefix: "x"))
        #expect(!c.isShown && c.tabCompletion == nil)
        c.moveDown()
        #expect(c.selected == nil)
    }

    // MARK: what a folder is

    private func inspect(_ edit: (inout ProjectInspectResult) -> Void) -> RepoFacts {
        var r = ProjectInspectResult(path: "/home/berk/src/sulky", exists: true, isDir: true)
        edit(&r)
        return RepoFacts(r)
    }

    @Test func aFolderIsLabelledFromTheDaemonsFacts() {
        #expect(inspect { _ in }.label == .noGit)
        #expect(inspect { $0.isGit = true; $0.hasCommits = true; $0.currentBranch = "main" }.label == .git(branch: "main"))
        #expect(inspect { $0.isGit = true }.label == .noCommits)
        #expect(inspect { $0.isGit = true; $0.hasCommits = true }.label == .detached)
        let refused = inspect { $0.isGit = true; $0.error = "dubious ownership" }
        #expect(refused.label == .git(branch: "") && refused.problem == nil)
    }

    @Test func aFolderThatCannotBeAddedSaysWhy() {
        #expect(inspect { $0.exists = false; $0.isDir = false }.problem == .missing)
        #expect(inspect { $0.isDir = false }.problem == .notAFolder)
        #expect(inspect { $0.error = "permission denied" }.problem == .refused("permission denied"))
        #expect(inspect { $0.isGit = true; $0.hasCommits = true; $0.currentBranch = "main" }.problem == nil)
    }
}
