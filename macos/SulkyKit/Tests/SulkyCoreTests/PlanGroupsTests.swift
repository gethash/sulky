import Foundation
import SulkyKit
import Testing

/// A model group's name in the tile's and the alerts' words, and the
/// sessions that wait for one limit's reset.
struct PlanGroupsTests {
    let at = 1_800_000_000

    func window(_ harness: String, _ window: String, limit: String = "", name: String = "") -> PlanWindow {
        PlanWindow(harness: harness, limit: limit, limitName: name, window: window, windowSecs: 604_800, status: "allowed", utilization: 0.5,
                   resetsAt: at, updatedAt: 0)
    }

    @Test func namedOnlyBesideAnotherLimit() {
        let opus = window("claude", "seven_day_opus", limit: "opus", name: "Opus")
        let claude = [window("claude", "five_hour"), window("claude", "seven_day"), opus]
        #expect(PlanAccounts.groupName(of: opus, among: claude) == "Opus")
        #expect(PlanAccounts.groupName(of: claude[1], among: claude) == nil, "the main limit keeps its words")
        let gemini = window("antigravity", "seven_day", limit: "gemini-models", name: "Gemini Models")
        #expect(PlanAccounts.groupName(of: gemini, among: [gemini]) == nil, "an account with one limit")
        let other = window("antigravity", "seven_day", limit: "claude-models")
        #expect(PlanAccounts.groupName(of: gemini, among: [gemini, other]) == "Gemini Models")
        #expect(PlanAccounts.groupName(of: other, among: [gemini, other]) == "claude-models", "no name: the id")
        // Another harness's limits do not count.
        #expect(PlanAccounts.groupName(of: gemini, among: [gemini] + claude) == nil)
        // An older daemon: Claude's week per model in the main limit.
        #expect(PlanAccounts.groupName(of: window("claude", "seven_day_opus"), among: claude) == "Opus")
    }

    @Test func waitingForOneLimit() {
        let paused = { (id: String, reset: Int) in
            InboxEntry(workspace: "shop/" + id, sessionId: id, state: SessionState.rateLimited, harness: "claude", rateLimitResetsAt: reset)
        }
        let inbox = [paused("a", at), paused("b", at + 60), paused("c", at + 3 * 86400), paused("d", 0),
                     InboxEntry(workspace: "shop/e", sessionId: "e", state: SessionState.running, harness: "claude"),
                     InboxEntry(workspace: "blog/f", sessionId: "f", state: SessionState.rateLimited, harness: "codex")]
        let claude = [window("claude", "five_hour"), window("claude", "seven_day_opus", limit: "opus", name: "Opus")]
        #expect(PlanAccounts.waiting(inbox, harness: "claude", limit: "", resetsAt: at, among: claude).map(\.sessionId) == ["a", "b", "c", "d"],
                "the main limit: every paused session of the harness")
        #expect(PlanAccounts.waiting(inbox, harness: "claude", limit: "opus", resetsAt: at, among: claude).map(\.sessionId) == ["a", "b"],
                "a group: the sessions whose reset is its")
        #expect(PlanAccounts.waiting(inbox, harness: "claude", limit: "opus", resetsAt: at, among: []).map(\.sessionId) == ["a", "b", "c", "d"],
                "the only limit: all")
    }
}
