import Foundation
import SulkyKit

/// Today's work over every project for the sidebar's foot (SidebarFoot):
/// turns, agents, agent time, tokens with the cached share, what API keys
/// billed, 14 days of turns and the pull requests merged. Derived from
/// `project.usage` without a project (every project) and `digest`, both
/// since the start of the local day. Pure, so tests and the gallery give
/// it staged results.
struct FootUsage: Equatable {
    var turns = 0
    /// Workspaces that ran turns today.
    var agents = 0
    /// The seconds agents worked on turns today.
    var agentSeconds = 0
    var tokens = 0
    /// The share of the tokens read from the cache; nil without tokens.
    var cached: Double?
    /// What sessions on API keys billed today (“$4.18”); nil without such cost.
    var apiCost: String?
    /// Turns per day, the last 14 days, today last.
    var days: [Int] = []
    /// Pull requests merged today (the digest); nil when it did not answer.
    var merged: Int?

    init() {}

    init(_ usage: ProjectUsageResult, digest: DigestResult?) {
        turns = usage.rows.reduce(0) { $0 + $1.turns }
        agents = usage.byWorkspace.count
        agentSeconds = usage.byWorkspace.reduce(0) { $0 + $1.turnSeconds }
        tokens = usage.rows.reduce(0) { $0 + $1.inputTokens + $1.outputTokens + $1.cacheReadTokens + $1.cacheWriteTokens }
        let read = usage.rows.reduce(0) { $0 + $1.cacheReadTokens }
        cached = tokens > 0 ? Double(read) / Double(tokens) : nil
        apiCost = cost(usage.rows.filter { $0.authMode == "api_key" })?.text
        days = usage.byDay.suffix(14).map(\.turns)
        merged = digest?.merged.count
    }

    // MARK: Words

    /// “3h 12m”, two units at most (German “3 h 12 min”).
    var agentTime: String { Self.duration(agentSeconds) }

    /// “1.24M”, “812k”, “940”: three digits at most.
    var tokenCount: String { Self.tokens(tokens) }

    /// “today 37 turns · 3h 12m · 1.24M tok” in its parts: the turns stand
    /// out in `ink`.
    var turnsText: String { String(localized: "\(turns) turns", comment: "Context popover: number of finished turns") }

    /// “92% cached”.
    /// “92% cached”, where “tokens · 92% cached” does not fit.
    var cachedShort: String? { cached.map { String(localized: "\(PlanPace.percent($0)) cached", comment: "Sidebar foot, expanded: the tokens' share read from the cache, short") } }
    var cachedText: String? { cached.map { String(localized: "tokens · \(PlanPace.percent($0)) cached", comment: "Sidebar foot, expanded: the tokens' share read from the cache") } }

    /// VoiceOver: “Today, 37 turns, 3h 12m, 1.24M tokens”.
    var spoken: String {
        [String(localized: "Today", comment: "Menu bar: API-key spend"), turnsText, agentTime,
         String(localized: "\(tokenCount) tokens", comment: "Sidebar foot for VoiceOver: today's tokens")].joined(separator: ", ")
    }

    static func duration(_ seconds: Int) -> String {
        let s = Duration.seconds(max(0, seconds)).formatted(.units(allowed: [.hours, .minutes], width: .narrow, maximumUnitCount: 2))
        guard Locale.current.language.languageCode == .german else { return s }
        return s.replacingOccurrences(of: #"(\d)(\p{L})"#, with: "$1\u{202F}$2", options: .regularExpression)
    }

    static func tokens(_ n: Int) -> String {
        switch n {
        case 100_000_000...: "\(Int((Double(n) / 1_000_000).rounded()))M"
        case 10_000_000...: (Double(n) / 1_000_000).formatted(.number.precision(.fractionLength(1)).locale(PlanPace.appLocale).grouping(.never)) + "M"
        case 1_000_000...: (Double(n) / 1_000_000).formatted(.number.precision(.fractionLength(2)).locale(PlanPace.appLocale).grouping(.never)) + "M"
        case 1000...: "\(Int((Double(n) / 1000).rounded()))k"
        default: "\(n)"
        }
    }
}

/// The sidebar's foot: today's numbers, loaded while the main window shows
/// them.
extension AppModel {
    /// What the foot shows: the gallery's staged numbers, else the loaded ones.
    var footUsage: FootUsage? { stagedFoot ?? foot }

    /// The details of the foot are open: asked for (⌃⌘U, the chevron) and
    /// the window tall enough.
    var footOpen: Bool { footExpanded && footFits }

    /// Today's numbers again (`project.usage` over every project, `digest`).
    /// An older daemon wants a project and refuses: the foot keeps no today
    /// line then.
    func refreshFoot(now: Date = Date()) async {
        guard stagedFoot == nil, isOnline else { return }
        let since = Int(Calendar.current.startOfDay(for: now).timeIntervalSince1970 * 1000)
        guard let usage = try? await client.call(SulkyMethods.projectUsage, ProjectUsageParams(project: "", since: since)) else {
            foot = nil
            return
        }
        let digest = try? await client.call(SulkyMethods.digest, DigestParams(since: since))
        let next = FootUsage(usage, digest: digest)
        if next != foot { foot = next }
    }
}
