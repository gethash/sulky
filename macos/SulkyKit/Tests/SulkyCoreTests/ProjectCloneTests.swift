import Foundation
import SulkyKit
import Testing

/// Clone from URL in New Project (board 522): the name and target a URL
/// leads to, the remote's progress line as the sheet writes it, the
/// failures in words, and the flow from the click to the end.
struct ProjectCloneTests {
    @Test(arguments: [
        ("git@github.com:gethash/sulky.git", "sulky"),
        ("https://github.com/gethash/sulky", "sulky"),
        ("https://github.com/gethash/sulky.git/", "sulky"),
        ("ssh://git@host:2222/srv/git/web-app.git", "web-app"),
        ("  git@host:team/api.v2.git ", "api.v2"),
        ("/srv/git/shop.git", "shop"),
        ("~/repos/notes", "notes"),
        ("git@host:repo", "repo"),
    ])
    func repoName(url: String, name: String) {
        #expect(CloneURL.repoName(url) == name)
    }

    @Test(arguments: ["", "   ", "https://github.com/", "git@github.com:", "https://x/..", "https://x/a b", "https://x/.git", "https://x/-v"])
    func noRepoName(url: String) {
        #expect(CloneURL.repoName(url) == nil)
    }

    @Test func intoFollowsTheURLUntilTyped() {
        var f = CloneForm(cloneDir: "~/src")
        #expect(f.into == "" && !f.canClone)
        f.url = "git@github.com:gethash/sulky.git"
        #expect(f.into == "~/src/sulky" && f.dir == "" && f.target == "~/src/sulky" && f.canClone)
        f.url = "https://github.com/gethash/other"
        #expect(f.into == "~/src/other")
        f.into = "~/code/mine"
        f.url = "https://github.com/gethash/third"
        #expect(f.into == "~/code/mine" && f.dir == "~/code/mine")
        // Typing the default back, or nothing, gives the default again.
        f.into = "~/src/third"
        #expect(f.typedInto == nil)
        f.into = "~/code/mine"
        f.into = ""
        #expect(f.typedInto == nil && f.into == "~/src/third")
    }

    @Test func aTrailingSlashInTheCloneFolderIsNotDoubled() {
        var f = CloneForm(cloneDir: "/home/berk/src/")
        f.url = "git@h:o/r.git"
        #expect(f.into == "/home/berk/src/r")
        #expect(CloneForm(cloneDir: "").cloneDir == "~/src")
    }

    @Test func theNextFreeTargetCountsUp() {
        #expect(CloneForm.nextFree("~/src/sulky") == "~/src/sulky-2")
        #expect(CloneForm.nextFree("~/src/sulky-2") == "~/src/sulky-3")
        #expect(CloneForm.nextFree("~/src/sulky/") == "~/src/sulky-2")
        #expect(CloneForm.nextFree("~/src/web-app") == "~/src/web-app-2")
        #expect(CloneForm.nextFree("/-3") == "/-3-2")
    }

    @Test func theCloneIsAskedForWithTheSheetsIDAndName() {
        var f = CloneForm()
        f.url = " git@h:o/r.git "
        let p = f.params(id: "shop", name: "Shop")
        #expect(p == ProjectCloneParams(url: "git@h:o/r.git", dir: "", id: "shop", name: "Shop"))
        f.into = "~/code/r"
        #expect(f.params(id: "r", name: "").dir == "~/code/r")
    }

    @Test func theCloneCarriesTheAgentSettings() {
        var f = CloneForm()
        f.url = "git@h:o/r.git"
        let agent = ProjectAgentSettings(harness: "fake", model: "m", mode: "ask", effort: "low", stop: "", branching: "direct", trailer: false)
        let p = f.params(id: "r", name: "", agent: agent)
        #expect(p == ProjectCloneParams(url: "git@h:o/r.git", id: "r", harness: "fake", model: "m", mode: "ask", effort: "low", branching: "direct", commitTrailer: false))
    }

    @Test func theSheetsChoiceIsTheSameForAddAndClone() {
        // A stop of the ring wins over the mode; "new" and the trailer stay at the daemon's defaults.
        let stop = ProjectAgentSettings(harness: "claude", model: "", mode: "ask", effort: "", stop: "review", branching: "new", trailer: true)
        #expect(stop == ProjectAgentSettings(harness: "claude", stop: "review"))
        // A folder without git has no branching.
        let plain = ProjectAgentSettings(harness: "claude", model: "", mode: "ask", effort: "", stop: "", branching: "direct", trailer: true, noGit: true)
        #expect(plain.branching.isEmpty && plain.mode == "ask")
        let add = ProjectAddParams(id: "p", name: "P", agent: stop, repos: [ProjectRepo(name: "r", path: "/r")])
        #expect(add.harness == "claude" && add.stop == "review" && add.mode.isEmpty && add.commitTrailer == nil && add.repos.count == 1)
    }

    // MARK: the remote's line

    private let en = Locale(identifier: "en_US")

    private func line(_ phase: String, _ percent: Int, _ detail: String) -> CloneProgressLine? {
        CloneProgressLine.make(CloneProgress(cloneId: "c", phase: phase, percent: percent, detail: detail), locale: en)
    }

    @Test func theLineReadsAsTheBoardShowsIt() {
        let l = line("receiving", 42, "Receiving objects:  42% (3812/9044), 18.4 MiB | 3.1 MiB/s")
        #expect(l?.text == "Receiving objects: 42 % (3,812 of 9,044) · 18.4 MiB · 3.1 MiB/s")
        #expect(l?.percent == 42)
    }

    @Test func remotePrefixAndDoneAreDropped() {
        #expect(line("compressing", 100, "remote: Compressing objects: 100% (3/3), done.")?.text == "Compressing objects: 100 % (3 of 3)")
        #expect(line("resolving", 7, "Resolving deltas:   7% (1/14)")?.text == "Resolving deltas: 7 % (1 of 14)")
        #expect(line("checkout", 100, "Updating files: 100% (45/45), done.")?.text == "Updating files: 100 % (45 of 45)")
    }

    @Test func whatIsNotAProgressLineStaysAsGiven() {
        #expect(line("starting", -1, "") == nil)
        let odd = line("counting", -1, "Enumerating objects: 1234, done.")
        #expect(odd?.text == "Enumerating objects: 1234, done." && odd?.percent == nil)
    }

    // MARK: failures

    @Test func credentialsAreToldFromTheHostsWords() {
        let denied = CloneFailure.classify(error: "git clone failed: git@github.com: Permission denied (publickey).; fatal: Could not read from remote repository.")
        #expect(denied == .credentials(lines: ["git@github.com: Permission denied (publickey).", "fatal: Could not read from remote repository."]))
        #expect(CloneFailure.classify(error: "git clone failed: fatal: Could not read from remote repository.") == .credentials(lines: ["fatal: Could not read from remote repository."]))
        if case .credentials = CloneFailure.classify(error: "git clone failed: fatal: could not read Username for 'https://github.com': terminal prompts disabled") {} else { Issue.record("prompts disabled") }
        if case .credentials = CloneFailure.classify(error: "git clone failed: fatal: Authentication failed for 'https://github.com/x/y.git/'") {} else { Issue.record("authentication failed") }
    }

    @Test func anUnreachableHostIsNotACredentialProblem() {
        let e = "git clone failed: ssh: Could not resolve hostname nope: Name or service not known; fatal: Could not read from remote repository."
        if case .other(let lines) = CloneFailure.classify(error: e) {
            #expect(lines.count == 2)
        } else {
            Issue.record("a host that does not resolve is no credential error")
        }
        if case .other = CloneFailure.classify(error: "git clone took longer than 10m0s") {} else { Issue.record("timeout") }
    }

    @Test func aTargetThatExistsIsToldBeforeAndDuringTheClone() {
        #expect(CloneFailure.classify(refusal: "/home/berk/src/sulky already exists and is not empty") == .targetExists(lines: []))
        #expect(CloneFailure.classify(refusal: "/x exists and is not a folder") == .targetExists(lines: []))
        let race = CloneFailure.classify(error: "git clone failed: fatal: destination path '/home/berk/src/sulky' already exists and is not an empty directory.")
        #expect(race == .targetExists(lines: ["fatal: destination path '/home/berk/src/sulky' already exists and is not an empty directory."]))
    }

    @Test func aTakenIDAndOtherRefusals() {
        let taken = "project sulky exists already (or is being cloned); choose another id"
        #expect(CloneFailure.classify(refusal: taken) == .idTaken(taken))
        #expect(CloneFailure.classify(refusal: "cannot clone from \"x\": no URL given") == .other(lines: ["cannot clone from \"x\": no URL given"]))
    }

    // MARK: the flow

    private func result(_ id: String = "c1") -> ProjectCloneResult {
        ProjectCloneResult(cloneId: id, dir: "/home/berk/src/sulky", id: "sulky")
    }

    private func progress(_ id: String, _ percent: Int, _ detail: String = "") -> CloneUpdate {
        .progress(CloneProgress(cloneId: id, phase: "receiving", percent: percent, detail: detail))
    }

    @Test func aCloneRunsAndEnds() {
        var f = CloneFlow()
        #expect(!f.isBusy)
        f.begin()
        #expect(f.phase == .starting && f.isBusy)
        f.apply(progress("c1", 5))
        #expect(f.progress == nil, "nothing counts before the call returned")
        f.started(result())
        f.apply(progress("other", 99))
        #expect(f.progress == nil, "another clone's progress is not ours")
        f.apply(progress("c1", 42, "Receiving objects:  42% (21/50)"))
        #expect(f.phase == .running && f.fraction == 0.42 && f.line(locale: en)?.text == "Receiving objects: 42 % (21 of 50)")
        f.apply(.done(CloneDone(cloneId: "c1", dir: "/home/berk/src/sulky", project: "sulky")))
        #expect(f.phase == .done(project: "sulky", dir: "/home/berk/src/sulky") && !f.isBusy)
        f.apply(progress("c1", 50))
        #expect(f.progress?.percent == 42, "nothing after the end")
    }

    @Test func theEndMayComeBeforeTheCallReturned() {
        // The model holds events until `started`, then applies them in order.
        var f = CloneFlow()
        f.begin()
        let early: [CloneUpdate] = [progress("c1", 100), .done(CloneDone(cloneId: "c1", dir: "/d", project: "sulky"))]
        f.started(result())
        early.forEach { f.apply($0) }
        #expect(f.phase == .done(project: "sulky", dir: "/d"))
    }

    @Test func cancelWaitsForTheEnd() {
        var f = CloneFlow()
        f.begin()
        f.cancelRequested()
        #expect(f.phase == .starting, "no clone to cancel yet")
        f.started(result())
        f.cancelRequested()
        #expect(f.phase == .cancelling && f.isBusy)
        f.apply(progress("c1", 60))
        #expect(f.fraction == 0.6)
        f.apply(.done(CloneDone(cloneId: "c1", dir: "/home/berk/src/sulky", cancelled: true)))
        #expect(f.phase == .cancelled(dir: "/home/berk/src/sulky"))
    }

    @Test func aFailureAndARefusalLeaveTheFormToTryAgain() {
        var f = CloneFlow()
        f.begin()
        f.refused("/x already exists and is not empty")
        #expect(f.phase == .failed(.targetExists(lines: [])) && !f.isBusy)
        f.reset()
        #expect(f.phase == .idle)
        f.begin()
        f.started(result())
        f.apply(.done(CloneDone(cloneId: "c1", dir: "/d", error: "git clone failed: fatal: Could not read from remote repository.")))
        #expect(f.phase == .failed(.credentials(lines: ["fatal: Could not read from remote repository."])))
    }

    @Test func aProjectOnTheBoardEndsACloneThatLostItsEnd() {
        var f = CloneFlow()
        f.begin()
        f.boardHasProject(["sulky"])
        #expect(f.phase == .starting, "the id is not known before the call returned")
        f.started(result())
        f.boardHasProject(["shop"])
        #expect(f.phase == .running)
        f.boardHasProject(["shop", "sulky"])
        #expect(f.phase == .done(project: "sulky", dir: "/home/berk/src/sulky"))
    }

    @Test func updatesComeFromEvents() {
        let e = Event(type: EventType.projectCloneProgress, data: .object(["clone_id": .string("c1"), "phase": .string("receiving"), "percent": .number(3)]))
        #expect(CloneUpdate(e)?.cloneID == "c1")
        let done = Event(type: EventType.projectCloneDone, data: .object(["clone_id": .string("c2"), "dir": .string("/d"), "cancelled": .bool(true)]))
        #expect(CloneUpdate(done) == .done(CloneDone(cloneId: "c2", dir: "/d", cancelled: true)))
        #expect(CloneUpdate(Event(type: EventType.workspaceChanged)) == nil)
    }
}
