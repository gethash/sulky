import Foundation

/// The lines of the workspace hover card (WorkspaceHoverCard README): all
/// the facts of a tree row, read-only, top to bottom. Pure, from plain
/// values: it decides which lines exist and in which order, the card
/// writes them in words. A line with nothing to say is left out.
public enum WorkspaceFacts {
    public enum Line: Equatable, Sendable {
        case title(String)
        /// The branch and the base it leaves; no base for the project's own
        /// folder (“on main”).
        case branch(String, base: String?)
        /// The repos stand on different branches (how many).
        case branches(Int)
        /// Commits ahead of and behind the base; `baseMoved` while origin's
        /// base has commits the branch lacks.
        case ahead(ahead: Int, behind: Int, baseMoved: Bool)
        case diff(added: Int, deleted: Int, files: Int)
        /// The folder's uncommitted files; 0 reads “clean”.
        case changed(Int)
        case pullRequest(number: Int, state: String, checks: RowFact.Checks, mergeable: Bool?)
        /// Another workspace changing the same files.
        case overlap(with: String, files: Int)
        /// The agent's checklist: entries done of all, and the open one's
        /// words (nil once every entry is done).
        case tasks(done: Int, total: Int, current: String?)
        /// A hairline between the git block and the agent block.
        case rule
        case agent(harness: String, model: String, effort: String, contextPercent: Int?)
        /// What the session cost, only for one billed per API key (a
        /// subscription never shows dollars), with the turns it ran and the
        /// seconds of agent time; each nil while unknown.
        case spend(cost: Double?, currency: String, turns: Int?, agentSeconds: Int?)
        case summary(String)
        /// When it began and when its last turn moved (unix ms; 0 unknown).
        case when(created: Int, lastTurn: Int)
    }

    public struct Repo: Equatable, Sendable {
        public var branch: String
        public var base: String
        public var ahead: Int
        public var behind: Int
        public var behindOrigin: Int
        public var added: Int
        public var deleted: Int
        public var changed: Int
        public var pullRequest: Int
        public var prState: String
        public var prChecks: String
        public var prMergeable: Bool?

        public init(branch: String = "", base: String = "", ahead: Int = 0, behind: Int = 0, behindOrigin: Int = 0, added: Int = 0, deleted: Int = 0,
                    changed: Int = 0, pullRequest: Int = 0, prState: String = "", prChecks: String = "", prMergeable: Bool? = nil) {
            self.branch = branch
            self.base = base
            self.ahead = ahead
            self.behind = behind
            self.behindOrigin = behindOrigin
            self.added = added
            self.deleted = deleted
            self.changed = changed
            self.pullRequest = pullRequest
            self.prState = prState
            self.prChecks = prChecks
            self.prMergeable = prMergeable
        }
    }

    public struct Agent: Equatable, Sendable {
        public var harness: String
        public var model: String
        public var effort: String
        /// 0…100; nil while the session reports no context size.
        public var contextPercent: Int?
        public var billedPerKey: Bool
        public var cost: Double
        public var currency: String
        public var turns: Int?
        public var agentSeconds: Int?
        /// The agent's last summary.
        public var summary: String
        /// The session's last state change or end (unix ms).
        public var lastTurn: Int

        public init(harness: String = "", model: String = "", effort: String = "", contextPercent: Int? = nil, billedPerKey: Bool = false, cost: Double = 0,
                    currency: String = "", turns: Int? = nil, agentSeconds: Int? = nil, summary: String = "", lastTurn: Int = 0) {
            self.harness = harness
            self.model = model
            self.effort = effort
            self.contextPercent = contextPercent
            self.billedPerKey = billedPerKey
            self.cost = cost
            self.currency = currency
            self.turns = turns
            self.agentSeconds = agentSeconds
            self.summary = summary
            self.lastTurn = lastTurn
        }
    }

    public struct Overlap: Equatable, Sendable {
        public var with: String
        public var files: Int

        public init(with: String, files: Int) {
            self.with = with
            self.files = files
        }
    }

    public struct Input: Equatable, Sendable {
        public var title: String
        /// The project's own folder: no base, no ahead and behind, a count of changed files.
        public var isFolder: Bool
        /// The git repos of the workspace.
        public var repos: [Repo]
        public var overlaps: [Overlap]
        public var agent: Agent?
        public var created: Int
        /// The session's checklist; empty: no tasks line.
        public var plan: [PlanEntry]

        public init(title: String, isFolder: Bool = false, repos: [Repo] = [], overlaps: [Overlap] = [], agent: Agent? = nil, created: Int = 0,
                    plan: [PlanEntry] = []) {
            self.title = title
            self.isFolder = isFolder
            self.repos = repos
            self.overlaps = overlaps
            self.agent = agent
            self.created = created
            self.plan = plan
        }
    }

    /// Overlaps listed; the Git view has the rest.
    public static let overlapLimit = 3

    public static func lines(_ i: Input) -> [Line] {
        var git: [Line] = []
        let distinct = Set(i.repos.map(\.branch).filter { !$0.isEmpty })
        if distinct.count > 1 {
            git.append(.branches(distinct.count))
        } else if let first = i.repos.first(where: { !$0.branch.isEmpty }) {
            git.append(.branch(first.branch, base: i.isFolder || first.base.isEmpty ? nil : first.base))
        }
        if i.isFolder {
            if !i.repos.isEmpty { git.append(.changed(i.repos.reduce(0) { $0 + $1.changed })) }
        } else {
            let ahead = i.repos.reduce(0) { $0 + $1.ahead }, behind = i.repos.reduce(0) { $0 + $1.behind }
            let moved = i.repos.contains { $0.behindOrigin > 0 }
            if ahead > 0 || behind > 0 || moved { git.append(.ahead(ahead: ahead, behind: behind, baseMoved: moved)) }
            let added = i.repos.reduce(0) { $0 + $1.added }, deleted = i.repos.reduce(0) { $0 + $1.deleted }
            if added > 0 || deleted > 0 { git.append(.diff(added: added, deleted: deleted, files: i.repos.reduce(0) { $0 + $1.changed })) }
        }
        for r in i.repos where r.pullRequest > 0 {
            git.append(.pullRequest(number: r.pullRequest, state: r.prState, checks: RowFact.Checks(r.prChecks), mergeable: r.prMergeable))
        }
        for o in i.overlaps.prefix(overlapLimit) { git.append(.overlap(with: o.with, files: o.files)) }

        var agent: [Line] = []
        if let a = i.agent {
            if !a.harness.isEmpty || !a.model.isEmpty {
                agent.append(.agent(harness: a.harness, model: a.model, effort: a.effort, contextPercent: a.contextPercent))
            }
            let cost = a.billedPerKey ? a.cost : nil
            if cost != nil || a.turns != nil || a.agentSeconds != nil {
                agent.append(.spend(cost: cost, currency: a.currency, turns: a.turns, agentSeconds: a.agentSeconds))
            }
            let summary = firstParagraph(a.summary)
            if !summary.isEmpty { agent.append(.summary(summary)) }
        }

        // After the git facts, before the agent: what the agent has left to do.
        var tasks: [Line] = []
        let progress = TaskProgress(i.plan)
        if progress.total > 0 { tasks.append(.tasks(done: progress.done, total: progress.total, current: progress.currentContent)) }

        var out: [Line] = [.title(i.title)] + git + tasks
        if !git.isEmpty || !tasks.isEmpty, !agent.isEmpty { out.append(.rule) }
        out += agent
        let lastTurn = i.agent?.lastTurn ?? 0
        if i.created > 0 || lastTurn > 0 { out.append(.when(created: i.created, lastTurn: lastTurn)) }
        return out
    }

    /// The summary's first paragraph as one run of text: the card shows up
    /// to three lines of it.
    static func firstParagraph(_ s: String) -> String {
        let text = s.replacingOccurrences(of: "\r\n", with: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        let first = text.components(separatedBy: "\n\n").first ?? ""
        return first.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }.joined(separator: " ")
    }
}
