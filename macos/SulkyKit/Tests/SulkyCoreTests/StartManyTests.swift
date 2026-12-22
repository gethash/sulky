import SulkyKit
import Testing

/// New workspace in several projects: the target, the dry run's states and
/// the outcome.
struct StartManyTests {
    static func project(_ id: String, group: String = "") -> ProjectSummary { ProjectSummary(id: id, name: id, group: group) }

    /// shop alone, a group sites (blog, website, docs) and a group work
    /// (infra, api).
    static let layout = SidebarLayout(projects: [
        project("shop"), project("blog", group: "sites"), project("website", group: "sites"), project("docs", group: "sites"),
        project("infra", group: "work"), project("api", group: "work"),
    ])

    @Test func theLastProjectStays() {
        var t = ManyTarget(["shop"])
        t.toggle("shop")
        #expect(t.ids == ["shop"])
        t.toggle("blog")
        #expect(t.isMany)
        t.toggle("shop")
        #expect(t.ids == ["blog"])
        #expect(!t.isMany)
    }

    @Test func aWholeGroupTicksAndUnticks() {
        var t = ManyTarget(["shop"])
        let sites = ["blog", "website", "docs"]
        t.toggleGroup(sites)
        #expect(t.ids == ["shop", "blog", "website", "docs"])
        #expect(t.isWhole(sites))
        t.toggleGroup(sites)
        #expect(t.ids == ["shop"])
        var only = ManyTarget(sites)
        only.toggleGroup(sites)
        #expect(only.ids == Set(sites), "never empty")
    }

    @Test func theOrderIsTheSidebars() {
        let t = ManyTarget(["api", "docs", "shop", "blog"])
        #expect(t.ordered(in: Self.layout) == ["shop", "blog", "docs", "api"])
        #expect(ManyTarget(["gone", "shop"]).ordered(in: Self.layout) == ["shop", "gone"], "unknown projects follow")
    }

    @Test func theChipReads() {
        #expect(ManyTarget(["shop"]).chip(in: Self.layout) == .project("shop"))
        #expect(ManyTarget(["blog", "shop"]).chip(in: Self.layout) == .some(["shop", "blog"]))
        #expect(ManyTarget(["blog", "shop", "api"]).chip(in: Self.layout) == .count(3))
        #expect(ManyTarget(["blog", "website", "docs"]).chip(in: Self.layout) == .group("sites", 3))
        #expect(ManyTarget(["infra", "api"]).chip(in: Self.layout) == .group("work", 2))
        #expect(ManyTarget(["blog", "website"]).chip(in: Self.layout) == .some(["blog", "website"]), "part of a group is not the group")
        #expect(ManyTarget(["blog", "website", "docs", "shop"]).chip(in: Self.layout) == .count(4))
        #expect(ManyTarget(["blog", "website", "docs"]).group(in: Self.layout) == "sites")
    }

    private func item(_ project: String, error: String = "", msg: Message? = nil, done: Bool = false, base: String = "main") -> WorkspaceCreateManyItem {
        let w = Workspace(projectId: project, name: "round-shipping", kind: "worktree",
                          repos: [WorkspaceRepo(repoId: "\(project)/web", branch: "sulky/round-shipping", base: base, isWorktree: true)])
        return WorkspaceCreateManyItem(project: project, workspace: error.isEmpty || done ? w : nil, done: done, error: error, errorMessage: msg)
    }

    @Test func statesFromTheDryRun() {
        #expect(StartMany.state(of: item("blog")) == .ready(base: "main"))
        #expect(StartMany.state(of: item("docs", base: "develop")) == .ready(base: "develop"))
        let taken = item("blog", error: "name taken", msg: Message(id: "workspace_name_taken", args: ["name": "round-shipping", "suggestion": "round-shipping-2"]))
        #expect(StartMany.state(of: taken) == .taken(suggestion: "round-shipping-2"))
        #expect(StartMany.state(of: item("docs", error: "no commits", msg: Message(id: "repo_no_commits"))) == .noCommits)
        #expect(StartMany.state(of: item("api", error: "boom")) == .failed("boom"))
        #expect(StartMany.state(of: item("api", error: "boom"), text: "kaputt") == .failed("kaputt"))
    }

    @Test func onlyReadyAndTickedStart() {
        let order = ["blog", "website", "docs"]
        let states: [String: ManyState] = ["blog": .taken(suggestion: "x-2"), "website": .ready(base: "main"), "docs": .noCommits]
        let ticks = StartMany.initialTicks(states)
        #expect(ticks == ["website"], "conflicts stay unticked")
        #expect(StartMany.going(order, states: states, ticked: ticks) == ["website"])
        #expect(StartMany.buttonCount(order, states: states, ticked: ticks) == 1)
        #expect(StartMany.buttonCount(order, states: states, ticked: ["blog", "docs", "website"]) == 1, "a conflict never counts, even ticked")
        #expect(StartMany.staying(order, states: states, ticked: ticks) == ["blog", "docs"])
        #expect(StartMany.buttonCount(order, states: [:], ticked: ["blog"]) == 0, "not checked yet")
    }

    @Test func theOutcome() {
        let items = [item("blog", error: "gone meanwhile", msg: Message(id: "workspace_name_taken")),
                     item("website", done: true)]
        let o = StartMany.outcome(["blog", "website", "docs"], items: items)
        #expect(o.started == ["website": "sulky/round-shipping"])
        #expect(o.failed == ["blog", "docs"])
    }
}
