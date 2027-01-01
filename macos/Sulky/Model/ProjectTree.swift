import Foundation
import SulkyKit

/// A project in the sidebar's tree (ProjectTreeRow):
/// the most urgent state of its workspaces for the dot, its words with
/// counts (“2 wait · 1 working”), and the facts line (“PR 1 · run
/// :10040”). Pure, from the board's rows, so tests and the gallery give
/// it rows.
struct ProjectRollup: Equatable {
    /// The groups a project's counts name, most urgent first. Everything
    /// that needs you counts as one (“waits”): the Needs-you rows above
    /// say which ask it is.
    enum Group: CaseIterable, Equatable {
        case waits, working, handedOff, idle
    }

    /// The most urgent state among the workspaces (a session state; a
    /// failed setup is `setup_failed`); nil without workspaces.
    let state: String?
    /// Counts per group over the workspaces the tree lists (main only
    /// with a session), most urgent first, zeros left out.
    let counts: [(group: Group, count: Int)]
    /// Open pull requests (open or draft) over the project's repos.
    let pullRequests: Int
    /// The ports of the dev servers that run.
    let devServers: [Int]
    /// The project's workspaces have no git.
    let noGit: Bool
    /// What the project folder (main) is doing: its branch and changed
    /// files. Nil without a main workspace or without git there.
    let folder: FolderRow.Facts?

    static func == (a: ProjectRollup, b: ProjectRollup) -> Bool {
        a.state == b.state && a.counts.map(\.group) == b.counts.map(\.group) && a.counts.map(\.count) == b.counts.map(\.count)
            && a.pullRequests == b.pullRequests && a.devServers == b.devServers && a.noGit == b.noGit && a.folder == b.folder
    }

    init(rows: [BoardRow]) {
        var tally: [Group: Int] = [:]
        var states: [String] = []
        for r in rows {
            let s = Self.state(of: r)
            if let s { states.append(s) }
            // The counts name the rows the tree lists: main without a
            // session is the project row itself, not a workspace under it.
            if FolderRow.shows(kind: r.workspace.kind, hasSession: r.session != nil) {
                tally[Self.group(of: s), default: 0] += 1
            }
        }
        state = Counts.order.first { states.contains($0) } ?? (rows.isEmpty ? nil : SessionState.stopped)
        counts = Group.allCases.compactMap { g in tally[g].map { (g, $0) } }
        let repos = rows.flatMap(\.workspace.repos)
        pullRequests = Set(repos.filter { $0.prNumber > 0 && ($0.prState == "open" || $0.prState == "draft") }.map { "\($0.repoId)#\($0.prNumber)" }).count
        devServers = rows.compactMap { r in
            r.terminals.contains { $0.name == "run" && $0.running } && r.workspace.portBase > 0 ? r.workspace.portBase : nil
        }
        noGit = !rows.isEmpty && repos.allSatisfy { !$0.isGit }
        let own = rows.first { $0.workspace.isMain }?.workspace.repos.filter(\.isGit) ?? []
        folder = own.isEmpty ? nil : FolderRow.Facts(branches: own.map(\.branch), changed: own.map(\.changed).reduce(0, +))
    }

    /// A workspace's state: its session's, a failed setup, or nil (idle).
    static func state(of row: BoardRow) -> String? {
        if let s = row.session { return s.state }
        if row.workspace.state == WorkspaceState.error { return SessionState.setupFailed }
        if row.workspace.state == WorkspaceState.settingUp { return SessionState.starting }
        return nil
    }

    static func group(of state: String?) -> Group {
        guard let state else { return .idle }
        if StateStyle.waits(state) { return .waits }
        switch state {
        case SessionState.running, SessionState.starting: return .working
        case SessionState.external: return .handedOff
        default: return .idle
        }
    }

    /// “2 wait · 1 working”, “3 idle” (de “1 wartet · 2 arbeiten”).
    var words: String {
        counts.map { Self.word($0.group, $0.count) }.joined(separator: " · ")
    }

    static func word(_ g: Group, _ n: Int) -> String {
        switch g {
        case .waits: String(localized: "\(n) waits", comment: "Sidebar tree: workspaces of a project that wait for you (1 waits, 2 wait)")
        case .working: String(localized: "\(n) working", comment: "Sidebar tree: workspaces of a project whose agent works")
        case .handedOff: String(localized: "\(n) handed off", comment: "Sidebar tree: workspaces of a project handed off to your terminal")
        case .idle: String(localized: "\(n) idle", comment: "Sidebar tree: workspaces of a project without a running agent")
        }
    }

    /// The facts line under an open project, what the folder is doing then
    /// the rest: “on main · 3 changed · PR 2 · run :10040”, “on feature/vpc
    /// · clean”, “on 2 branches · 4 changed”, “no git”; empty when there is
    /// nothing to say.
    var facts: String {
        var parts: [String] = []
        if noGit { parts.append(String(localized: "no git", comment: "Sidebar tree: a project without git")) }
        if let folder, let branch = Self.branchWords(folder.branch) {
            parts.append(branch)
            parts.append(folder.changed == 0 ? String(localized: "clean", comment: "Sidebar tree: the project folder has no uncommitted changes")
                                             : String(localized: "\(folder.changed) changed", comment: "Sidebar tree: the project folder's changed files"))
        }
        if pullRequests > 0 { parts.append(String(localized: "PR \(pullRequests)", comment: "Sidebar tree: the project's open pull requests")) }
        if !devServers.isEmpty {
            parts.append("run " + devServers.map { ":" + String($0) }.joined(separator: " "))
        }
        return parts.joined(separator: " · ")
    }

    /// “on main”, “on 2 branches”; nil when there is no branch to name.
    static func branchWords(_ b: FolderRow.Facts.Branch) -> String? {
        switch b {
        case .none: nil
        case .one(let name): String(localized: "on \(name)", comment: "Sidebar tree: the project folder's branch")
        case .several(let n): String(localized: "on \(n) branches", comment: "Sidebar tree: the project folder's repos are on different branches")
        }
    }


    // MARK: Workspace rows

    /// What a tree row's session is doing, for the first two places of the
    /// accessory's priority.
    static func phase(of row: BoardRow) -> RowFact.Phase {
        switch group(of: state(of: row)) {
        case .waits: .waits
        case .working, .handedOff: .working
        case .idle: .rest
        }
    }

    /// When the row last moved (`LastActivity`, unix ms).
    static func lastActivity(of row: BoardRow) -> Int {
        LastActivity.of(sessionSince: row.session?.stateSince ?? 0, sessionEnded: row.session?.endedAt ?? 0, workspaceSince: row.workspace.stateSince,
                        created: row.workspace.createdAt, prSince: row.workspace.repos.map(\.prSince))
    }

    /// Untouched for seven days: the title goes `dim`.
    static func isStale(_ row: BoardRow, now: Date = AppClock.now) -> Bool {
        LastActivity.isStale(lastActivity(of: row), now: now)
    }

    /// The one fact of the row's accessory slot. `overlaps` is how many
    /// other workspaces change the same files (`status.conflicts[ref]`).
    static func fact(of row: BoardRow, overlaps: Int = 0) -> RowFact {
        let repos = row.workspace.repos.filter(\.isGit)
        return RowFact.of(RowFact.Input(
            phase: phase(of: row), overlaps: overlaps,
            pullRequests: repos.map { RowFact.PullRequest(number: $0.prNumber, state: $0.prState, checks: $0.prChecks) },
            landed: WorkspaceRepo.workspaceLanded(kind: row.workspace.kind, row.workspace.repos),
            added: repos.reduce(0) { $0 + $1.added }, deleted: repos.reduce(0) { $0 + $1.deleted }, activity: lastActivity(of: row)))
    }

    /// The accessory of a workspace row as text (VoiceOver, tests, the
    /// gallery): the first fact that applies, `TreeAccessory.plain`.
    static func accessory(_ row: BoardRow, overlaps: Int = 0, now: Date = AppClock.now) -> String {
        treeAccessory(row, overlaps: overlaps, now: now).plain
    }

    /// The accessory of a workspace row in the tree (D10): the state word
    /// while it waits (“approval”), word and age while it works (“running
    /// 40s”, or “6/10 · 38m” while its checklist has an entry open), “overlaps 1”, the open pull request's number with a dot for
    /// its checks, “landed”, “+212 −40 · 3h”, or the age alone. “idle” is
    /// not among them: a resting row says what it holds and when it moved.
    static func treeAccessory(_ row: BoardRow, overlaps: Int = 0, now: Date = AppClock.now) -> TreeAccessory {
        var out = factAccessory(row, overlaps: overlaps, now: now)
        // A resting row says so first, as the state word does for the others.
        if phase(of: row) == .rest {
            out.spoken = [String(localized: "resting", comment: "Sidebar tree for VoiceOver: a workspace without a running agent"), out.spoken]
                .filter { !$0.isEmpty }.joined(separator: ", ")
        }
        return out
    }

    private static func factAccessory(_ row: BoardRow, overlaps: Int, now: Date) -> TreeAccessory {
        let s = state(of: row)
        let word = s.map { String(localized: StateStyle($0).word) } ?? ""
        switch fact(of: row, overlaps: overlaps) {
        case .waiting:
            return TreeAccessory(text: word, spoken: word)
        case .working:
            guard let session = row.session else { return TreeAccessory(text: word, spoken: word) }
            // While the agent works through its checklist the row says how far
            // it has come, then how long it runs (board 414).
            let tasks = TaskProgress(session.plan)
            if tasks.hasOpen, session.state != SessionState.external {
                return TreeAccessory(text: "\(tasks.done)/\(tasks.total) · \(age(since: session.stateSince, now: now))",
                                     spoken: String(localized: "\(word), \(spokenAge(since: session.stateSince, now: now)), \(tasks.done) of \(tasks.total) tasks done",
                                                    comment: "Sidebar tree for VoiceOver: a running workspace's state word, its age and how many checklist entries are done"))
            }
            let text = OneLineRow.accessory(state: session.state, since: session.stateSince, stop: session.state == SessionState.external ? "" : session.stop)
            return TreeAccessory(text: text, spoken: "\(word), \(spokenAge(since: session.stateSince, now: now))")
        case .overlaps(let n):
            return TreeAccessory(text: String(localized: "overlaps \(n)", comment: "Sidebar tree: a workspace row whose files another workspace also changes (how many)"),
                                 spoken: String(localized: "overlaps \(n) workspaces", comment: "Sidebar tree for VoiceOver: how many other workspaces change the same files"))
        case .pullRequest(let number, let checks):
            let repo = row.workspace.repos.first { $0.prNumber == number }
            let ref = repo.map { ForgeKind.ref($0) } ?? "#\(number)"
            let spoken = [String(localized: "pull request \(number)", comment: "Sidebar tree for VoiceOver: a workspace's open pull request"), checks.words]
                .compactMap { $0 }.joined(separator: ", ")
            return TreeAccessory(dot: checks, text: ref, spoken: spoken)
        case .landed:
            let landed = String(localized: "landed", comment: "Sidebar tree: a workspace whose branch was merged")
            return TreeAccessory(text: landed, spoken: landed)
        case .diff(let added, let deleted, let since):
            let when = age(since: since, now: now)
            return TreeAccessory(added: added, deleted: deleted, text: when,
                                 spoken: [String(localized: "\(added) added, \(deleted) deleted", comment: "Sidebar tree for VoiceOver: lines a workspace added and deleted"),
                                          spokenAge(since: since, now: now)].filter { !$0.isEmpty }.joined(separator: ", "))
        case .age(let since):
            return TreeAccessory(text: age(since: since, now: now), spoken: spokenAge(since: since, now: now))
        }
    }

    /// The row's second line under View › Show Summaries: the ask while it
    /// waits, else the agent's last summary; nil when there is nothing to
    /// say, and the row stays one line.
    static func summary(of row: BoardRow, inbox: [InboxEntry]) -> String? {
        if let entry = BoardCard.askEntry(row, inbox: inbox), phase(of: row) == .waits {
            let ask = Ask.of(entry)
            let line = [ask.label.map { String(localized: $0) } ?? "", ask.detail.plain].filter { !$0.isEmpty }.joined(separator: " · ")
            return line.isEmpty ? nil : line
        }
        guard let s = row.session, s.state != SessionState.external else { return nil }
        let last = stripGlyph(s.lastSummary).split(separator: "\n").first.map(String.init)?.trimmingCharacters(in: .whitespaces) ?? ""
        return last.isEmpty ? nil : last
    }
}

/// A tree row's accessory as the row draws it: a dot for a pull request's
/// checks, the lines added and deleted in their colours, then the words.
struct TreeAccessory: Equatable {
    /// The pull request's checks; only passing, pending and failing draw a dot.
    var dot: RowFact.Checks? = nil
    var added = 0
    var deleted = 0
    /// The words: the state word and age, “overlaps 1”, “#44”, “landed”,
    /// the age.
    var text: String
    /// What VoiceOver says instead of dots and signs.
    var spoken: String

    /// The accessory without styling: “+212 −40 · 3h”, “#44”, “landed”.
    var plain: String {
        var parts: [String] = []
        let diff = [added > 0 ? "+\(added)" : "", deleted > 0 ? "−\(deleted)" : ""].filter { !$0.isEmpty }.joined(separator: " ")
        if !diff.isEmpty { parts.append(diff) }
        if !text.isEmpty { parts.append(text) }
        return parts.joined(separator: " · ")
    }
}

extension RowFact.Checks {
    /// “checks passing” for VoiceOver and the card; nil without checks.
    var words: String? {
        switch self {
        case .passing: String(localized: "checks passing", comment: "Inspector: pull request")
        case .pending: String(localized: "checks running", comment: "Inspector: pull request")
        case .failing: String(localized: "checks failing", comment: "Inspector: pull request")
        case .unknown: nil
        }
    }
}
