import CoreGraphics
import Foundation
import SulkyKit
import Testing

/// The workspace hover card's lines (board 206).
struct WorkspaceFactsTests {
    private typealias F = WorkspaceFacts

    private let price = F.Repo(branch: "sulky/price-rounding", base: "main", ahead: 3, behind: 12, behindOrigin: 2, added: 212, deleted: 40, changed: 9,
                               pullRequest: 44, prState: "open", prChecks: "success", prMergeable: true)

    private let agent = F.Agent(harness: "Claude Code", model: "Opus", effort: "high", contextPercent: 42, billedPerKey: true, cost: 1.84, currency: "USD",
                                turns: 23, agentSeconds: 41 * 60, summary: "Rounded prices per line item.", lastTurn: 900)

    /// Everything the daemon knows, in the order of the card.
    @Test func aFullWorkspace() {
        let lines = F.lines(F.Input(title: "Price rounding", repos: [price], overlaps: [.init(with: "Webhook retries", files: 2)], agent: agent, created: 100))
        #expect(lines == [
            .title("Price rounding"),
            .branch("sulky/price-rounding", base: "main"),
            .ahead(ahead: 3, behind: 12, baseMoved: true),
            .diff(added: 212, deleted: 40, files: 9),
            .pullRequest(number: 44, state: "open", checks: .passing, mergeable: true),
            .overlap(with: "Webhook retries", files: 2),
            .rule,
            .agent(harness: "Claude Code", model: "Opus", effort: "high", contextPercent: 42),
            .spend(cost: 1.84, currency: "USD", turns: 23, agentSeconds: 2460),
            .summary("Rounded prices per line item."),
            .when(created: 100, lastTurn: 900),
        ])
    }

    /// A line with nothing to say is left out: no PR, no overlap, no agent.
    @Test func emptyLinesLeaveOut() {
        let quiet = F.Repo(branch: "feature/x", base: "main")
        #expect(F.lines(F.Input(title: "x", repos: [quiet])) == [.title("x"), .branch("feature/x", base: "main")])
        #expect(F.lines(F.Input(title: "x")) == [.title("x")])
        // The rule stands between two blocks only.
        #expect(!F.lines(F.Input(title: "x", repos: [quiet], agent: .init())).contains(.rule))
        let onlyAgent = F.lines(F.Input(title: "x", agent: agent))
        #expect(!onlyAgent.contains(.rule))
        #expect(onlyAgent.contains(.agent(harness: "Claude Code", model: "Opus", effort: "high", contextPercent: 42)))
    }

    /// The checklist stands after the git facts, before the agent; its open
    /// entry's words go with it, none once everything is done.
    @Test func theChecklistStandsBeforeTheAgent() {
        let plan = [PlanEntry(content: "Write tests", status: "completed"), PlanEntry(content: "Fix the rounding", status: "in_progress"),
                    PlanEntry(content: "Open the PR", status: "pending")]
        let quiet = F.Repo(branch: "feature/x", base: "main")
        let lines = F.lines(F.Input(title: "x", repos: [quiet], agent: agent, plan: plan))
        #expect(lines.prefix(4) == [.title("x"), .branch("feature/x", base: "main"), .tasks(done: 1, total: 3, current: "Fix the rounding"), .rule])
        let finished = plan.map { PlanEntry(content: $0.content, status: "completed") }
        #expect(F.lines(F.Input(title: "x", plan: finished)) == [.title("x"), .tasks(done: 3, total: 3, current: nil)])
        #expect(!F.lines(F.Input(title: "x", agent: agent)).contains { if case .tasks = $0 { true } else { false } }, "no checklist, no line")
        #expect(!F.lines(F.Input(title: "x", plan: plan)).contains(.rule), "the rule stands between two blocks only")
    }

    /// A subscription never shows dollars: its turns and time stay, the money goes.
    @Test func subscriptionsShowNoMoney() {
        var a = agent
        a.billedPerKey = false
        #expect(F.lines(F.Input(title: "x", agent: a)).contains(.spend(cost: nil, currency: "USD", turns: 23, agentSeconds: 2460)))
        a.turns = nil
        a.agentSeconds = nil
        #expect(!F.lines(F.Input(title: "x", agent: a)).contains { if case .spend = $0 { true } else { false } })
    }

    @Test func theFolderHasNoBaseAndCountsChangedFiles() {
        let dirty = F.Repo(branch: "main", base: "origin/main", ahead: 1, behind: 4, added: 8, changed: 3)
        #expect(F.lines(F.Input(title: "Your folder", isFolder: true, repos: [dirty])) == [.title("Your folder"), .branch("main", base: nil), .changed(3)])
        let clean = F.Repo(branch: "main", changed: 0)
        #expect(F.lines(F.Input(title: "Your folder", isFolder: true, repos: [clean])).contains(.changed(0)), "nothing changed still reads clean")
    }

    @Test func reposOnDifferentBranches() {
        let a = F.Repo(branch: "feat", base: "main", added: 2, changed: 1), b = F.Repo(branch: "fix", base: "main", added: 3, deleted: 1, changed: 2)
        let lines = F.lines(F.Input(title: "x", repos: [a, b]))
        #expect(lines.contains(.branches(2)))
        #expect(lines.contains(.diff(added: 5, deleted: 1, files: 3)), "numbers add up over the repos")
        #expect(F.lines(F.Input(title: "x", repos: [a, a])).contains(.branch("feat", base: "main")), "the same branch in two repos is one branch")
    }

    @Test func aheadBehindOnlyWhenThereIsSomething() {
        let level = F.Repo(branch: "b", base: "main")
        #expect(!F.lines(F.Input(title: "x", repos: [level])).contains { if case .ahead = $0 { true } else { false } })
        let moved = F.Repo(branch: "b", base: "main", behindOrigin: 5)
        #expect(F.lines(F.Input(title: "x", repos: [moved])).contains(.ahead(ahead: 0, behind: 0, baseMoved: true)))
        let ahead = F.Repo(branch: "b", base: "main", ahead: 2)
        #expect(F.lines(F.Input(title: "x", repos: [ahead])).contains(.ahead(ahead: 2, behind: 0, baseMoved: false)))
    }

    @Test func overlapsAreCapped() {
        let overlaps = (1...5).map { F.Overlap(with: "w\($0)", files: $0) }
        let lines = F.lines(F.Input(title: "x", overlaps: overlaps))
        #expect(lines.filter { if case .overlap = $0 { true } else { false } }.count == F.overlapLimit)
    }

    @Test func mergedPullRequestsStayAsFacts() {
        let r = F.Repo(branch: "b", base: "main", pullRequest: 41, prState: "merged", prChecks: "success")
        #expect(F.lines(F.Input(title: "x", repos: [r])).contains(.pullRequest(number: 41, state: "merged", checks: .passing, mergeable: nil)))
    }

    @Test func summaryIsItsFirstParagraphOnOneRun() {
        var a = agent
        a.summary = "  Rounded prices\nper line item.\n\nAnd more after the gap.  "
        #expect(F.lines(F.Input(title: "x", agent: a)).contains(.summary("Rounded prices per line item.")))
        a.summary = " \n "
        #expect(!F.lines(F.Input(title: "x", agent: a)).contains { if case .summary = $0 { true } else { false } })
    }

    @Test func whenNeedsATimeOfItsOwn() {
        #expect(F.lines(F.Input(title: "x", created: 50)).last == .when(created: 50, lastTurn: 0))
        #expect(!F.lines(F.Input(title: "x")).contains { if case .when = $0 { true } else { false } })
    }
}

/// Where a hover card stands: the commit card before its row, the workspace card after it.
struct HoverCardLayoutTests {
    private let window = CGRect(x: 0, y: 0, width: 1400, height: 900)
    private let size = CGSize(width: 320, height: 240)

    @Test func trailingCardStandsAfterTheRowWithItsArrowOnTheNode() {
        let (frame, arrow) = HoverCardLayout.place(card: size, edge: 282, side: .trailing, nodeY: 600, in: window)
        #expect(frame.minX == 282 + HoverCardLayout.tip, "the arrow's tip reaches the row's edge")
        #expect(frame.maxY == 600 + HoverCardLayout.nodeFromTop)
        #expect(arrow == HoverCardLayout.nodeFromTop)
    }

    @Test func leadingCardKeepsTheCommitCardsPlace() {
        let a = HoverCardLayout.place(card: size, edge: 1100, side: .leading, nodeY: 600, in: window)
        let b = CommitCard.place(card: size, rowLeading: 1100, nodeY: 600, in: window)
        #expect(a.frame == b.frame && a.arrow == b.arrow)
        #expect(a.frame.maxX == 1100 - HoverCardLayout.tip)
    }

    @Test func staysInsideTheWindow() {
        let low = HoverCardLayout.place(card: size, edge: 282, side: .trailing, nodeY: 20, in: window)
        #expect(low.frame.minY == 8, "pushed up from the window's foot")
        #expect(low.arrow > HoverCardLayout.nodeFromTop)
        let high = HoverCardLayout.place(card: size, edge: 282, side: .trailing, nodeY: 899, in: window)
        #expect(high.frame.maxY == window.maxY - 8)
        #expect(high.arrow >= 16, "the arrow stays off the rounded corner")
    }
}
