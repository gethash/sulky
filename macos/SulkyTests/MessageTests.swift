import Foundation
import SulkyKit
import Testing
import UserNotifications
@testable import Sulky

/// The daemon's messages (internal/msg) in the app's words; the tests run
/// in English (the scheme's test language).
struct MessageTests {
    @Test func sessionAndSetupErrors() {
        #expect(Message(id: "harness_exited", args: ["code": "1"]).text == "adapter exited with code 1")
        #expect(Message(id: "harness_exited", args: ["code": "3", "error": "shim gone"]).text == "adapter exited with code 3: shim gone")
        #expect(Message(id: "ended_with_system", args: ["event": "shutdown"]).text == "ended when the Mac shut down")
        #expect(Message(id: "ended_with_system", args: ["event": "logout"]).text == "ended when you logged out")
        #expect(Message(id: "setup_failed", args: ["command": "npm ci", "exit": "1"]).text == "npm ci exited 1")
        #expect(Message(id: "session_in_use", args: ["harness": "codex", "fix": "codex app-server daemon stop"]).text
            == "codex still has this conversation open in another client – quit it, then reclaim again (or run codex app-server daemon stop)")
        #expect(Message(id: "session_in_use", args: ["harness": "codex"]).text
            == "codex still has this conversation open in another client – quit it, then reclaim again")
        #expect(said(nil, else: "setup failed (exit 1)") == "setup failed (exit 1)")
        // an id this build does not know: the daemon's English text
        #expect(Message(id: "from_the_future").text == nil)
        #expect(said(Message(id: "from_the_future"), else: "as the daemon says") == "as the daemon says")
    }

    @Test func pushAndArchive() {
        #expect(Message(id: "nothing_to_push", args: ["repo": "shop/api"]).text == "api has nothing to push")
        #expect(Message(id: "push_failed", args: ["repo": "shop/api", "detail": "git push: exit status 1: ! [rejected] x -> x (fetch first)"]).text
            == "api failed: rejected (non-fast-forward) – pull and push again")
        #expect(Message(id: "fetch_failed", args: ["repo": "shop/api", "detail": "git fetch: exit status 128: fatal: unable to access"]).text
            == "api fetch failed: git fetch: exit status 128: fatal: unable to access")
        #expect(Message(id: "fetch_no_origin", args: ["repo": "shop/api"]).text == "api has no origin remote")
        #expect(Message(id: "no_token", args: ["forge": "GitHub"]).text == "no GitHub token – Settings › Harnesses › Accounts")
        #expect(Message(id: "no_token", args: ["forge": "GitLab (gitlab.example.com)"]).text == "no token for gitlab.example.com – Settings › Harnesses › Accounts")
        #expect(Message(id: "uncommitted_changes", args: ["repo": "shop/web"]).text == "uncommitted changes in web")
        // the failure travels in the error's data, beside a partial result
        let rpc = RPCError(code: -32000, message: "shop/api: git push: …",
                           data: .object(["pushed": .array([.string("shop/web")]),
                                          "error_message": .object(["id": .string("push_failed"), "args": .object(["repo": .string("shop/api"), "detail": .string("x")])])]))
        #expect(rpc.errorMessage?.id == "push_failed")
        #expect(rpc.partial(as: WorkspacePushResult.self)?.pushed == ["shop/web"])
    }

    /// A rejected push says how many commits origin has and why; neither is
    /// known when sulky could not ask origin.
    @Test func pushRejected() {
        func text(_ args: [String: String]) -> String? { Message(id: "push_rejected", args: ["repo": "shop/web", "branch": "sulky/a"].merging(args) { $1 }).text }
        #expect(text(["commits": "2", "cause": "rewritten"])
            == "push rejected in web: origin/sulky/a has 2 commits that are not here – the branch was rebased or amended after it was pushed")
        #expect(text(["commits": "1", "cause": "moved"]) == "push rejected in web: origin/sulky/a has 1 commit that is not here – someone else pushed")
        #expect(text(["commits": "3", "cause": "moved"]) == "push rejected in web: origin/sulky/a has 3 commits that are not here – someone else pushed")
        #expect(text([:]) == "push rejected in web: origin/sulky/a has commits that are not here")
        #expect(text(["commits": "", "cause": ""]) == "push rejected in web: origin/sulky/a has commits that are not here")
    }

    /// The card's dim line: the remedy, then when the agent was told.
    @MainActor @Test func proposalRemedyLine() {
        #expect(ProposalCard.remedy(.rejected, sentBackAt: 0) == "Send to Agent has it pull and propose again – nothing is forced")
        let now = Date(timeIntervalSince1970: 1_700_000_000)
        #expect(ProposalCard.remedy(.sentBack, sentBackAt: 1_700_000_000 - 120, now: now) == "sent to the agent 2m ago – it proposes again when it is done")
    }

    @Test func notificationLines() {
        var n = SulkyKit.Notification(state: SessionState.needsApproval, body: "Approval needed: Run npm test\nsulky approve s:7",
                                      lines: [Message(id: "approval_needed", args: ["title": "Run npm test"])])
        #expect(n.localizedBody == "Approval needed: Run npm test")
        n = SulkyKit.Notification(state: SessionState.awaitingInput, lines: [Message(id: "waiting_for_input", args: ["summary": "Should I?"]),
                                                                              Message(id: "context_full", args: ["percent": "92"])])
        #expect(n.localizedBody == "Waiting for input: Should I?\nContext \(PlanPace.percent(0.92)) – the next turn may compact. Answer or start fresh.")
        n = SulkyKit.Notification(state: SessionState.error, lines: [Message(id: "harness_exited", args: ["code": "1"])])
        #expect(n.localizedBody == "Error: adapter exited with code 1")
        n = SulkyKit.Notification(state: SessionState.setupFailed, lines: [Message(id: "setup_failed", args: ["command": "npm ci", "exit": "1"])])
        #expect(n.localizedBody == "Setup failed: npm ci exited 1")
        n = SulkyKit.Notification(state: SessionState.error, lines: [Message(id: "error", args: ["error": "prompt: overloaded"])])
        #expect(n.localizedBody == "Error: prompt: overloaded")
        // an unknown line: the daemon's body
        n = SulkyKit.Notification(state: SessionState.error, body: "Error: x", lines: [Message(id: "from_the_future")])
        #expect(n.localizedBody == nil)
        #expect(n.localizedWhat == nil)
    }

    /// The banner's body under its subtitle (board 110): only what it is
    /// about, the state left to the subtitle.
    @Test func notificationWhat() {
        var n = SulkyKit.Notification(state: SessionState.needsApproval,
                                      lines: [Message(id: "approval_needed", args: ["title": "Run npm test", "detail": "in web/"])])
        #expect(n.localizedWhat == "Run npm test\nin web/")
        n = SulkyKit.Notification(state: SessionState.awaitingInput, lines: [Message(id: "waiting_for_input", args: ["summary": "Should I?"]),
                                                                              Message(id: "context_full", args: ["percent": "92"])])
        #expect(n.localizedWhat == "Should I?\nContext \(PlanPace.percent(0.92)) – the next turn may compact. Answer or start fresh.")
        // Nothing to say beyond the state: an empty body, the subtitle says it.
        n = SulkyKit.Notification(state: SessionState.awaitingInput, lines: [Message(id: "waiting_for_input", args: ["summary": ""])])
        #expect(n.localizedWhat == "")
        n = SulkyKit.Notification(state: SessionState.rateLimited, lines: [Message(id: "rate_limited", args: ["error": "overloaded", "resets_at": ""])])
        #expect(n.localizedWhat == "overloaded")
        n = SulkyKit.Notification(state: SessionState.stalled, lines: [Message(id: "stalled")])
        #expect(n.localizedWhat == "No activity for a while")
        n = SulkyKit.Notification(state: SessionState.error, lines: [Message(id: "harness_exited", args: ["code": "1"])])
        #expect(n.localizedWhat == "adapter exited with code 1")
        n = SulkyKit.Notification(state: SessionState.setupFailed, lines: [Message(id: "setup_failed", args: ["command": "npm ci", "exit": "1"])])
        #expect(n.localizedWhat == "npm ci exited 1")
        n = SulkyKit.Notification(state: SessionState.error, lines: [Message(id: "error", args: ["error": "prompt: overloaded"])])
        #expect(n.localizedWhat == "prompt: overloaded")
    }

    /// The subtitle: the state word or the proposal, then the project;
    /// nothing for a notification about no workspace.
    @Test func notificationSubtitle() {
        #expect(Notifier.subtitle(SulkyKit.Notification(projectId: "shop", workspace: "shop/a", state: SessionState.needsApproval)) == "approval · shop")
        #expect(Notifier.subtitle(SulkyKit.Notification(projectId: "blog", workspace: "blog/a", state: SessionState.setupFailed)) == "setup failed · blog")
        #expect(Notifier.subtitle(SulkyKit.Notification(projectId: "shop", workspace: "shop/plan", review: "pr_proposed")) == "pull request proposed · shop")
        #expect(Notifier.subtitle(SulkyKit.Notification(projectId: "shop", workspace: "shop/plan", review: "workspace_proposed")) == "workspace proposed · shop")
        #expect(Notifier.subtitle(SulkyKit.Notification(workspace: "a", state: SessionState.awaitingInput)) == "waiting")
        #expect(Notifier.subtitle(SulkyKit.Notification(test: true)).isEmpty)
    }

    /// The daemon's post through the app while it is closed
    /// (`HeadlessPoster`) builds the request as the app does: the same
    /// identifier, so either replaces the other; no buttons.
    @Test func posterRequestMatchesTheApp() {
        let n = SulkyKit.Notification(sessionId: "s7", projectId: "shop", workspace: "shop/a", state: SessionState.needsApproval,
                                      body: "Approval needed: Run npm test\nsulky approve s:7",
                                      lines: [Message(id: "approval_needed", args: ["title": "Run npm test"])])
        let settings = AppSettings(store: MemoryStore())
        let app = Notifier.request(for: n, name: "Round tax", settings: settings, category: "APPROVAL.allow_once")
        let poster = Notifier.request(for: n, name: shortName(n.workspace), settings: settings, category: "")
        #expect(app.identifier == "session:s7" && poster.identifier == app.identifier)
        #expect(app.content.title == "Round tax" && poster.content.title == "a")
        #expect(poster.content.subtitle == "approval · shop" && poster.content.subtitle == app.content.subtitle)
        #expect(poster.content.body == "Run npm test" && poster.content.body == app.content.body)
        #expect(poster.content.threadIdentifier == "shop" && poster.content.categoryIdentifier.isEmpty)
        #expect(poster.content.userInfo["workspace"] as? String == "shop/a")
        #expect(poster.content.interruptionLevel == .timeSensitive)
    }

    /// A proposal's notification (`review`, no session state) in the
    /// app's words from its args, not the daemon's English body.
    @Test func proposalNotifications() {
        var n = SulkyKit.Notification(workspace: "shop/plan", review: "workspace_proposed", body: "Workspace proposed: tax-tests",
                                      lines: [Message(id: "workspace_proposed", args: ["title": "tax-tests", "more": ""])])
        #expect(n.localizedBody == "Workspace proposed: tax-tests")
        n.lines = [Message(id: "workspace_proposed", args: ["title": "tax-tests", "more": "2"])]
        #expect(n.localizedBody == "Workspace proposed: tax-tests and 2 more")
        #expect(n.localizedWhat == "tax-tests and 2 more")
        n = SulkyKit.Notification(workspace: "shop/plan", review: "pr_proposed", lines: [Message(id: "pr_proposed", args: ["title": "Per-order tax"])])
        #expect(n.localizedBody == "Pull request proposed: Per-order tax")
        #expect(n.localizedWhat == "Per-order tax")
        #expect(Notifier.announcement(n, name: "Plan the checkout") == "Plan the checkout: Pull request proposed: Per-order tax")
        #expect(Message(id: "no_editor").text == "No editor found – install one, or check PATH")
        #expect(Message(id: "no_editor", args: ["editor": "zed"]).text == "No editor found – install one, or check PATH")
        #expect(Message(id: "planner_archived", args: ["workspace": "shop/plan"]).text == "plan was archived, so its proposal can only be declined")
    }

    /// project.arrange's refusals, and the sidebar's own use of the last two.
    @Test func arrangeRefusals() {
        #expect(Message(id: "arrange_unknown_project", args: ["project": "ghost"]).text == "There is no project “ghost”")
        #expect(Message(id: "arrange_project_twice", args: ["project": "shop"]).text == "“shop” is in the layout twice")
        #expect(Message(id: "arrange_group_empty").text == "A group needs a name")
        #expect(Message(id: "arrange_group_too_long", args: ["name": "Long", "max": "64"]).text == "“Long” is longer than 64 characters")
        #expect(Message(id: "arrange_group_twice", args: ["name": "Work"]).text == "There are two groups named “Work”")
    }

    /// A repo without a commit: the refusal's one text.
    @Test func repoWithoutCommits() {
        #expect(Message(id: "repo_no_commits", args: ["repo": "fresh"]).text == "fresh has no commits yet – make a first commit, or start a direct workspace")
        #expect(Message(id: "repo_no_commits", args: ["repo": "shop/fresh"]).text == "fresh has no commits yet – make a first commit, or start a direct workspace")
    }
}
