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
    /// Counts per group, most urgent first, zeros left out.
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
            tally[Self.group(of: s), default: 0] += 1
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

    /// The accessory of a workspace row in the tree: the state word while
    /// it waits (“approval”), word and age while it works (“running
    /// 40s”), “landed” for a merged branch at rest, else “idle”.
    static func accessory(_ row: BoardRow) -> String {
        let s = state(of: row)
        switch group(of: s) {
        case .waits:
            return String(localized: StateStyle(s ?? "").word)
        case .working, .handedOff:
            guard let session = row.session else { return String(localized: StateStyle(s ?? "").word) }
            return OneLineRow.accessory(state: session.state, since: session.stateSince, stop: session.state == SessionState.external ? "" : session.stop)
        case .idle:
            if WorkspaceRepo.workspaceLanded(kind: row.workspace.kind, row.workspace.repos) {
                return String(localized: "landed", comment: "Sidebar tree: a workspace whose branch was merged")
            }
            return String(localized: "idle", comment: "State word: a workspace without a running agent (API stopped)")
        }
    }
}
