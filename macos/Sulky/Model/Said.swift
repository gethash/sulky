import Foundation
import SulkyKit

/// The daemon's texts in the app's language (internal/msg): an id and the
/// values the text puts in. The daemon sends its English text beside each
/// message; `text` is nil for an id this build does not know, and the
/// caller shows that English text instead.
extension Message {
    var text: String? {
        func arg(_ name: String) -> String { args[name] ?? "" }
        let repo = repoShortName(arg("repo"))
        switch id {
        case "harness_exited":
            let code = arg("code").isEmpty ? "?" : arg("code")
            let said = String(localized: "adapter exited with code \(code)", comment: "Error: the harness ended by itself")
            return arg("error").isEmpty ? said : said + ": " + arg("error")
        case "ended_with_system":
            return arg("event") == "logout"
                ? String(localized: "ended when you logged out", comment: "Why a stopped session ended: the person's logout took the harness down")
                : String(localized: "ended when the Mac shut down", comment: "Why a stopped session ended: a shutdown or restart took the harness down")
        case "setup_failed":
            return String(localized: "\(arg("command")) exited \(arg("exit"))", comment: "Setup failed: the setup script's first line and its exit code")
        case "setup_timed_out":
            return String(localized: "\(arg("command")) took too long", comment: "Setup failed: the setup script timed out")
        case "start_failed":
            return String(localized: "the agent did not start: \(arg("error"))", comment: "A held start failed: the daemon's reason")
        case "nothing_to_push", "no_commits":
            return String(localized: "\(repo) has nothing to push", comment: "Push sheet: outcome")
        case "push_failed":
            return String(localized: "\(repo) failed: \(Self.pushDetail(arg("detail")))", comment: "Push sheet: a repo's push failed, then git's words")
        case "push_rejected":
            return Self.pushRejected(repo: repo, branch: arg("branch"), commits: Int(arg("commits")), cause: arg("cause"))
        case "fetch_failed":
            return String(localized: "\(repo) fetch failed: \(arg("detail"))", comment: "Fetch: a repo's fetch failed, then git's words")
        case "fetch_no_origin":
            return String(localized: "\(repo) has no origin remote", comment: "Fetch: a repo without a remote named origin has nothing to fetch")
        case "no_token":
            return Self.noToken(arg("forge"))
        case "pr_in_progress":
            return String(localized: "a pull request is already being opened in \(shortName(arg("workspace")))", comment: "Push or Open Pull Request refused: another request of the workspace runs (from another window or the CLI)")
        case "uncommitted_changes":
            return String(localized: "uncommitted changes in \(repo)", comment: "Archive: a repo has changes")
        case "status_unreadable":
            return String(localized: "the status of \(repo) cannot be read: \(arg("error"))", comment: "Archive: git status failed")
        case "branch_not_landed":
            return String(localized: "\(arg("branch")) (\(repo)) is not merged into its base", comment: "Archive: the branch has not landed")
        case "session_active":
            return String(localized: "the agent is still active (\(String(localized: StateStyle(arg("state")).word))) – stop or hand it off first",
                          comment: "Archive: a session still runs")
        case "agent_stops":
            return String(localized: "agent waits for you – stops when you archive", comment: "Archive: an agent that waits stops with the archive")
        case "agent_stops_mid_turn":
            return String(localized: "agent working – stops mid-turn, the turn ends unfinished", comment: "Archive: an agent mid-turn stops with the archive")
        case "approval_open":
            return String(localized: "an approval waits – answer it first", comment: "Archive refused: an approval is open")
        case "handed_off":
            return String(localized: "handed off to your terminal – reclaim it first", comment: "Archive refused: the session runs in your terminal")
        case "proposer_ended":
            return String(localized: "the agent that proposed it has ended – decline without a reason, or reclaim it first",
                          comment: "Decline with a reason: the proposing agent's run ended and nothing in its workspace runs")
        case "session_in_use":
            let said = String(localized: "\(arg("harness")) still has this conversation open in another client – quit it, then reclaim again",
                              comment: "Reclaim refused: the harness's own command line tool, app or IDE extension still holds the session")
            return arg("fix").isEmpty ? said : said + " " + String(localized: "(or run \(arg("fix")))", comment: "Reclaim refused: the command that frees the session")
        case "workspace_archived":
            return String(localized: "\(shortName(arg("workspace"))) is archived: only its history can be read – restore it first",
                          comment: "Refused: a change asked of an archived workspace")
        case "workspace_name_taken":
            return String(localized: "“\(arg("name"))” is taken by an active workspace – restore it as \(arg("suggestion"))",
                          comment: "Restore refused: the name is taken; the next free one")
        case "repo_no_commits":
            return String(localized: "\(repo) has no commits yet – make a first commit, or start a direct workspace",
                          comment: "Refused: a new worktree, an existing branch or a proposal in a repo without a commit; the repo's name")
        case "no_editor":
            return String(localized: "No editor found – install one, or check PATH", comment: "Open in Editor: the daemon found no editor (also Settings › Daemon, the Editor row)")
        case "planner_archived":
            return String(localized: "\(shortName(arg("workspace"))) was archived, so its proposal can only be declined", comment: "Start of a proposed workspace refused: the proposing workspace was archived")
        case "arrange_unknown_project":
            return String(localized: "There is no project “\(arg("project"))”", comment: "Sidebar: the layout named a project the daemon does not know")
        case "arrange_project_twice":
            return String(localized: "“\(arg("project"))” is in the layout twice", comment: "Sidebar: the layout listed a project two times")
        case "arrange_group_empty":
            return String(localized: "A group needs a name", comment: "Sidebar: a group was named with nothing")
        case "arrange_group_too_long":
            return String(localized: "“\(arg("name"))” is longer than \(arg("max")) characters", comment: "Sidebar: a group name is too long; the name, the most characters")
        case "arrange_group_twice":
            return String(localized: "There are two groups named “\(arg("name"))”", comment: "Sidebar: two groups would have the same name")
        default:
            return nil
        }
    }

    /// One line of a notification's body (`Notification.lines`), in the
    /// state the notification is about.
    func notificationLine(state: String) -> String? {
        func arg(_ name: String) -> String { args[name] ?? "" }
        switch id {
        case "approval_needed":
            let title = arg("title")
            let head = title.isEmpty ? String(localized: "Approval needed", comment: "Notification")
                : String(localized: "Approval needed: \(title)", comment: "Notification: the tool the agent wants to run")
            return arg("detail").isEmpty ? head : head + "\n" + arg("detail")
        case "question_asked":
            // An older daemon says no “who”: the agent's own question.
            return arg("who").isEmpty ? String(localized: "Choose: \(arg("question"))", comment: "Notification: the agent's question with choices")
                : String(localized: "\(arg("who")) asks: \(arg("question"))", comment: "Notification: an MCP server or the harness asks; who, what")
        case "question_confirm":
            return Self.askedWords(who: arg("who"), arg("message"))
        case "question_link":
            return Self.openWords(who: arg("who"), host: arg("host"), arg("message"))
        case "waiting_for_input":
            return arg("summary").isEmpty ? String(localized: "Waiting for input", comment: "Notification")
                : String(localized: "Waiting for input: \(arg("summary"))", comment: "Notification: what the agent asked")
        case "rate_limited":
            guard let resets = Int(arg("resets_at")) else {
                return String(localized: "Rate limited: \(arg("error"))", comment: "Notification")
            }
            let at = Date(timeIntervalSince1970: TimeInterval(resets)).formatted(date: .omitted, time: .shortened)
            return String(localized: "Rate limited: \(arg("error")) – resets at \(at)", comment: "Notification: the error, then when the limit lifts")
        case "stalled":
            return String(localized: "No activity for a while (stalled)", comment: "Notification")
        case "context_full":
            // “92%” in English, “92 %” in German.
            let percent = Double(arg("percent")).map { PlanPace.percent($0 / 100) } ?? arg("percent")
            return String(localized: "Context \(percent) – the next turn may compact. Answer or start fresh.", comment: "Notification: a waiting session's context is nearly full; the share as “92%”")
        case "test":
            return String(localized: "Test notification: this is how sulky tells you that something waits.", comment: "Notification: Settings › Notifications › Test")
        case "workspace_proposed":
            // “Workspace proposed: tax-tests”, “… and 2 more”.
            guard let more = Int(arg("more")), more > 0 else {
                return String(localized: "Workspace proposed: \(arg("title"))", comment: "Notification: an agent proposed a workspace; its name")
            }
            return String(localized: "Workspace proposed: \(arg("title")) and \(more) more", comment: "Notification: an agent proposed several workspaces; the first one's name, how many others")
        case "pr_proposed":
            return String(localized: "Pull request proposed: \(arg("title"))", comment: "Notification: an agent proposed a pull request; its title")
        default:
            // An error or a failed setup: sulky's own words by id, else the text.
            guard let inner = id == "error" ? args["error"] : text else { return nil }
            if id == "start_failed" { return inner }
            return state == SessionState.setupFailed ? String(localized: "Setup failed: \(inner)", comment: "Notification")
                : String(localized: "Error: \(inner)", comment: "Notification")
        }
    }

    /// One line of a notification's body as the banner shows it (board
    /// 110): only what it is about, since the subtitle already says the
    /// state – the tool call, the agent's last line, the error. nil for an
    /// id this build does not know.
    func notificationWhat(state: String) -> String? {
        func arg(_ name: String) -> String { args[name] ?? "" }
        switch id {
        case "approval_needed":
            return [arg("title"), arg("detail")].filter { !$0.isEmpty }.joined(separator: "\n")
        case "waiting_for_input":
            return arg("summary")
        case "question_asked":
            return arg("who").isEmpty ? arg("question") : String(localized: "\(arg("who")) asks: \(arg("question"))", comment: "Notification: an MCP server or the harness asks; who, what")
        case "question_confirm":
            return Self.askedWords(who: arg("who"), arg("message"))
        case "question_link":
            return Self.openWords(who: arg("who"), host: arg("host"), arg("message"))
        case "rate_limited":
            guard let resets = Int(arg("resets_at")) else { return arg("error") }
            let at = Date(timeIntervalSince1970: TimeInterval(resets)).formatted(date: .omitted, time: .shortened)
            return String(localized: "\(arg("error")) – resets at \(at)", comment: "Notification body under the subtitle “rate limit”: the error, then when the limit lifts")
        case "stalled":
            return String(localized: "No activity for a while", comment: "Notification body under the subtitle “stalled”")
        case "workspace_proposed":
            // “tax-tests”, “tax-tests and 2 more”.
            guard let more = Int(arg("more")), more > 0 else { return arg("title") }
            return String(localized: "\(arg("title")) and \(more) more", comment: "Notification body under the subtitle “workspace proposed”: the first proposal's name, how many others")
        case "pr_proposed":
            return arg("title")
        case "context_full", "test":
            return notificationLine(state: state)
        default:
            // An error or a failed setup: sulky's own words by id, else the text.
            return id == "error" ? args["error"] : text
        }
    }

    /// “linear asks: Enable the plugin?” (board 319).
    private static func askedWords(who: String, _ message: String) -> String {
        who.isEmpty ? message : String(localized: "\(who) asks: \(message)", comment: "Notification: an MCP server or the harness asks; who, what")
    }

    /// “linear asks you to open mcp.linear.app: Authenticate with …”.
    private static func openWords(who: String, host: String, _ message: String) -> String {
        who.isEmpty ? [host, message].filter { !$0.isEmpty }.joined(separator: ": ")
            : String(localized: "\(who) asks you to open \(host): \(message)", comment: "Notification: an MCP server asks you to open a page; who, its host, what")
    }

    /// A missing forge token points to Settings, not to the CLI: the
    /// daemon names the forge as “GitHub” or “GitLab
    /// (gitlab.example.com)”.
    static func noToken(_ forge: String) -> String {
        if forge.isEmpty || forge == "GitHub" {
            return String(localized: "no GitHub token – Settings › Harnesses › Accounts", comment: "Push sheet: outcome")
        }
        var host = forge
        if let open = forge.firstIndex(of: "("), let close = forge.lastIndex(of: ")"), open < close {
            host = String(forge[forge.index(after: open)..<close])
        }
        return String(localized: "no token for \(host) – Settings › Harnesses › Accounts", comment: "Project › Git: footer, a GitLab or Forgejo host")
    }

    /// A push origin refused because its branch holds commits the local one
    /// lacks: how many, and whether the branch was rebased or amended after
    /// it was pushed (“rewritten”) or someone else pushed (“moved”). Neither
    /// is known when sulky could not ask origin.
    static func pushRejected(repo: String, branch: String, commits: Int?, cause: String) -> String {
        guard let n = commits, n > 0 else {
            return String(localized: "push rejected in \(repo): origin/\(branch) has commits that are not here",
                          comment: "Card of a proposed pull request, result of a push origin refused: the repo, its branch; neither the count nor the cause is known")
        }
        switch cause {
        case "rewritten":
            return String(localized: "push rejected in \(repo): origin/\(branch) has \(n) commits that are not here – the branch was rebased or amended after it was pushed",
                          comment: "Card of a proposed pull request, push refused: the repo, its branch, how many commits origin has that are not here (plural); origin holds an earlier version of the branch")
        case "moved":
            return String(localized: "push rejected in \(repo): origin/\(branch) has \(n) commits that are not here – someone else pushed",
                          comment: "Card of a proposed pull request, push refused: the repo, its branch, how many commits origin has that are not here (plural); someone else pushed")
        default:
            return String(localized: "push rejected in \(repo): origin/\(branch) has commits that are not here",
                          comment: "Card of a proposed pull request, result of a push origin refused: the repo, its branch; neither the count nor the cause is known")
        }
    }

    /// Git's words for a rejected push, in the app's: what to do about it.
    static func pushDetail(_ detail: String) -> String {
        if detail.contains("non-fast-forward") || detail.contains("[rejected]") || detail.contains("fetch first") {
            return String(localized: "rejected (non-fast-forward) – pull and push again", comment: "Push sheet: git refused a push that is behind")
        }
        return detail
    }
}

/// A message's text, else the daemon's English one.
func said(_ m: Message?, else english: String) -> String {
    m?.text ?? english
}

extension SulkyKit.Notification {
    /// The body in the app's language, or nil when a line has an id this
    /// build does not know (the daemon's English body then).
    var localizedBody: String? {
        guard !lines.isEmpty else { return nil }
        var out: [String] = []
        for l in lines {
            guard let t = l.notificationLine(state: state) else { return nil }
            out.append(t)
        }
        return out.joined(separator: "\n")
    }

    /// The banner's body in the app's language (board 110): what it is
    /// about, line by line, without the state the subtitle says; nil when a
    /// line has an id this build does not know.
    var localizedWhat: String? {
        guard !lines.isEmpty else { return nil }
        var out: [String] = []
        for l in lines {
            guard let t = l.notificationWhat(state: state) else { return nil }
            if !t.isEmpty { out.append(t) }
        }
        return out.joined(separator: "\n")
    }
}
