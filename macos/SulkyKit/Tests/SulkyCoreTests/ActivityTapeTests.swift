import Foundation
import SulkyKit
import Testing

/// Activity's tapes, a group's facts and the quiet projects.
struct ActivityTapeTests {
    private func span(_ session: String, _ state: String, _ from: Int, _ to: Int) -> StateSpan {
        StateSpan(session: session, state: state, from: from * 1000, to: to * 1000)
    }

    /// Busy spans of one session merge into a turn; waiting stays a gap;
    /// the last span, ending at the range's end, is live.
    @Test func turnsAndLive() {
        let lane = ActivityLane(workspace: "shop/a", workspaceId: "a", spans: [
            span("s1", SessionState.running, 0, 10), span("s1", SessionState.needsApproval, 10, 12),
            span("s1", SessionState.awaitingInput, 12, 30), span("s1", SessionState.running, 30, 40),
        ], commits: [CommitInfo(repo: "web", sha: "abc", subject: "x", time: 20_000)])
        let tape = ActivityTape(lane, to: 40_000)
        #expect(tape.turns == [ActivityTape.Turn(session: "s1", from: 0, to: 12_000), ActivityTape.Turn(session: "s1", from: 30_000, to: 40_000)])
        #expect(tape.events.map(\.time) == [0, 20_000, 30_000])
        #expect(tape.live?.state == SessionState.running)
        #expect(tape.happened)
        #expect(tape.number(of: tape.turns[1]) == 2)
    }

    /// A workspace that only waited, or had no spans, did nothing.
    @Test func nothingHappened() {
        let waited = ActivityLane(workspace: "shop/b", workspaceId: "b", spans: [span("s2", SessionState.awaitingInput, 0, 40)])
        #expect(!ActivityTape(waited, to: 40_000).happened)
        #expect(!ActivityTape(ActivityLane(workspace: "shop/main", workspaceId: "m"), to: 40_000).happened)
        #expect(ActivityTape(ActivityLane(workspace: "shop/c", workspaceId: "c", commits: [CommitInfo(sha: "1", time: 5)]), to: 40_000).happened)
    }

    /// Workspaces, turns and commits of the lanes shown.
    @Test func facts() {
        let a = ActivityTape(ActivityLane(workspaceId: "a", spans: [span("s1", SessionState.running, 0, 5), span("s1", SessionState.running, 20, 25)],
                                          commits: [CommitInfo(sha: "1", time: 3_000), CommitInfo(sha: "2", time: 4_000)]), to: 30_000)
        let b = ActivityTape(ActivityLane(workspaceId: "b", spans: [span("s2", SessionState.starting, 10, 12)]), to: 30_000)
        #expect(ActivityFacts([a, b]) == ActivityFacts(workspaces: 2, turns: 3, commits: 2))
        #expect(ActivityFacts([]) == ActivityFacts(workspaces: 0, turns: 0, commits: 0))
    }

    /// One axis from the earliest start to the latest end.
    @Test func sharedAxis() {
        let axis = ActivityAcross.axis([ProjectActivityResult(project: "a", from: 100, to: 900), ProjectActivityResult(project: "b", from: 50, to: 950)])
        #expect(axis?.from == 50 && axis?.to == 950)
        #expect(ActivityAcross.axis([ProjectActivityResult]()) == nil)
    }

    /// Quiet: answered, and nothing happened; in the projects' order. Not
    /// answered (loading or failed) is not quiet.
    @Test func quietProjects() {
        let busy = ProjectActivityResult(project: "shop", from: 0, to: 40_000, lanes: [
            ActivityLane(workspaceId: "a", spans: [span("s1", SessionState.running, 0, 10)]),
        ])
        let waited = ProjectActivityResult(project: "notes", from: 0, to: 40_000, lanes: [
            ActivityLane(workspaceId: "n", spans: [span("s3", SessionState.awaitingInput, 0, 40)]),
            ActivityLane(workspaceId: "m"),
        ])
        let empty = ProjectActivityResult(project: "infra", from: 0, to: 40_000)
        let results = ["shop": busy, "notes": waited, "infra": empty]
        #expect(ActivityAcross.quiet(["infra", "shop", "notes", "blog"], results) == ["infra", "notes"])
    }
}
