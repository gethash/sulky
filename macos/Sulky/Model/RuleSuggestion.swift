import SulkyKit
import SwiftUI

/// An approval you keep giving, offered as a rule (SuggestedRule README):
/// the third identical approval in a project today – same tool kind, same
/// command – that you allowed yourself. Always with a `policy.test`
/// preview; never applied silently.
struct RuleOffer: Equatable, Identifiable {
    let project: String
    /// The session whose approval you just answered: the card shows only
    /// there, where that approval card was.
    var session: String = ""
    /// The command you allowed, as the agent asked.
    let command: String
    /// How often today.
    let count: Int
    /// The proposed rule: a narrow pattern, the exact command in a project
    /// that asks for everything (approvals = "ask").
    let rule: Policy
    /// The pattern as people read it (“npm test *”).
    let shown: String
    let guarded: Bool
    /// The preview over your last decisions, if any were tested.
    var preview: RulePreview?

    var id: String { "\(project)\u{0}\(command)" }
}

/// What the proposed rule would have done with your last decisions.
struct RulePreview: Equatable {
    let checked: Int
    let same: Int
    /// When it would have answered otherwise (unix ms).
    let different: [Int]
}

/// A rule to add in Settings › Approvals, prefilled (Edit Pattern…).
struct PolicyDraft: Identifiable, Equatable {
    let id = UUID()
    let project: String
    let rule: Policy
}

/// Settings' tabs, so a pane can be opened by name.
enum SettingsTab: String, CaseIterable, Hashable {
    case projects, harnesses, approvals, notifications, keyboard, daemon

    var title: LocalizedStringResource {
        switch self {
        case .projects: LocalizedStringResource("Projects", comment: "Settings tab")
        case .harnesses: LocalizedStringResource("Harnesses", comment: "Settings tab")
        case .approvals: LocalizedStringResource("Approvals", comment: "Settings tab")
        case .notifications: LocalizedStringResource("Notifications", comment: "Settings tab")
        case .keyboard: LocalizedStringResource("Keyboard", comment: "Settings tab")
        case .daemon: LocalizedStringResource("Daemon", comment: "Settings tab")
        }
    }

    var symbol: String {
        switch self {
        case .projects: "folder"
        case .harnesses: "cpu"
        case .approvals: "checkmark.shield"
        case .notifications: "bell.badge"
        case .keyboard: "keyboard"
        case .daemon: "server.rack"
        }
    }
}

extension AppModel {
    /// How many identical approvals make an offer.
    nonisolated static let ruleThreshold = 3
    /// How many of your last decisions the preview checks.
    nonisolated static let previewDecisions = 20

    /// After you allowed `approval`: count the same ones today and offer a
    /// rule from the third on (commands only – a path rule would need a
    /// pattern the approval does not carry).
    func offerRule(after approval: Approval) {
        guard approval.toolKind == "execute", !approval.detail.isEmpty, ruleOffer == nil,
              let project = (status?.rows ?? []).first(where: { $0.session?.id == approval.sessionId })?.project.id else { return }
        let command = approval.detail
        guard !declined(project: project, command: command) else { return }
        let client = client
        Task { [weak self] in
            guard var offer = await Self.ruleOffer(project: project, command: command, client: client) else { return }
            guard let self, ruleOffer == nil, !declined(project: project, command: command) else { return }
            offer.session = approval.sessionId
            ruleOffer = offer
        }
    }

    /// The offer for a command, or nil: fewer than three today, a rule
    /// that would not decide it (an earlier one asks or denies), the daemon
    /// cannot say.
    nonisolated static func ruleOffer(project: String, command: String, client: SulkyClient) async -> RuleOffer? {
        guard let all = try? await client.call(SulkyMethods.approvalList, ApprovalListParams(all: true)),
              let board = try? await client.call(SulkyMethods.status) else { return nil }
        let sessions = Set(board.rows.filter { $0.project.id == project }.compactMap { $0.session?.id })
        let mine = all.filter { $0.decidedBy == "user" && sessions.contains($0.sessionId) && !$0.decision.isEmpty }
        let midnight = Int(Calendar.current.startOfDay(for: Date()).timeIntervalSince1970 * 1000)
        let today = mine.filter { a in
            a.toolKind == "execute" && a.detail == command && a.decidedAt >= midnight
                && (a.decision == Decision.allowOnce || a.decision == Decision.allowAlways)
        }
        guard today.count >= ruleThreshold else { return nil }
        let guarded = (try? await client.call(SulkyMethods.projectConfig, ProjectRef(project: project)))?.guarded ?? true
        let (pattern, shown) = rulePattern(command, exact: guarded)
        let candidate = Policy(kind: "execute", command: pattern, action: PolicyAction.allow)
        guard let list = try? await client.call(SulkyMethods.policyList, ProjectRef(project: project)) else { return nil }
        let rules = list.rules.map { Policy(kind: $0.kind, command: $0.command, path: $0.path, tool: $0.tool, action: $0.action, allowCompound: $0.allowCompound) }
        let with = rules + [candidate]
        // The new rule must be the one that decides: an earlier ask or
        // deny rule is the person's own choice and stays in force.
        guard let t = try? await client.call(SulkyMethods.policyTest, PolicyTestParams(project: project, kind: "execute", command: command, rules: with)),
              t.rule == rules.count, t.action == PolicyAction.allow else { return nil }
        var offer = RuleOffer(project: project, command: command, count: today.count, rule: candidate, shown: shown, guarded: guarded)
        // The preview: your last decisions in the project, tested with the
        // rule; it counts only those the rule would decide.
        let last = mine.sorted { $0.decidedAt > $1.decidedAt }.prefix(previewDecisions)
        var same = 0
        var different: [Int] = []
        for a in last where a.toolKind == "execute" && !a.detail.isEmpty {
            guard let r = try? await client.call(SulkyMethods.policyTest, PolicyTestParams(project: project, kind: "execute", command: a.detail, rules: with)) else { return offer }
            guard r.rule == rules.count else { continue }
            if a.decision.hasPrefix("allow") { same += 1 } else { different.append(a.decidedAt) }
        }
        if !last.isEmpty { offer.preview = RulePreview(checked: last.count, same: same, different: different) }
        return offer
    }

    /// The narrow pattern for a command: its first two words when the
    /// second is not an option (“npm test *”), else the exact command; the
    /// exact command in a project that asks for everything.
    nonisolated static func rulePattern(_ command: String, exact: Bool) -> (pattern: String, shown: String) {
        let words = command.split(separator: " ", omittingEmptySubsequences: true).map(String.init)
        let escaped = { (s: String) in NSRegularExpression.escapedPattern(for: s) }
        if !exact, words.count > 2, !words[1].hasPrefix("-") {
            let prefix = words[0...1].joined(separator: " ")
            return ("^" + escaped(prefix) + "( |$)", prefix + " *")
        }
        return ("^" + escaped(command) + "$", command)
    }

    /// The offer as the session view shows it: in its own session, in the
    /// Inbox, while no approval card (also Approve Plan) takes the slot.
    var shownRuleOffer: RuleOffer? {
        guard let offer = ruleOffer, view == .inbox, selection != nil, session.row != nil,
              session.session?.id == offer.session, session.openApprovals.isEmpty else { return nil }
        return offer
    }

    // MARK: The card's actions

    /// ⌘↩ Create Rule: `policy.add` after the project's rules.
    func createRule() async {
        guard let offer = ruleOffer else { return }
        ruleOffer = nil
        await perform(SulkyMethods.policyAdd, PolicyAddParams(project: offer.project, rule: offer.rule),
                      done: String(localized: "rule added: allow \(offer.shown) in \(offer.project)", comment: "Result line"))
    }

    /// Esc Not Now: not again for this command today.
    func declineRule() {
        guard let offer = ruleOffer else { return }
        ruleOffer = nil
        var d = (settings.store.dictionary(forKey: Self.declinedKey) as? [String: Double]) ?? [:]
        let day = Calendar.current.startOfDay(for: Date()).timeIntervalSince1970
        d = d.filter { $0.value >= day }
        d[offer.id] = Date().timeIntervalSince1970
        settings.store.set(d, forKey: Self.declinedKey)
    }

    /// ⌥⌘↩ Edit Pattern…: Settings › Approvals with the rule prefilled.
    func editRule() {
        guard let offer = ruleOffer else { return }
        ruleOffer = nil
        policyDraft = PolicyDraft(project: offer.project, rule: offer.rule)
        settingsTab = .approvals
        openSettings?()
    }

    nonisolated private static let declinedKey = "declinedRuleOffers"

    /// Whether Not Now was chosen for this command today.
    func declined(project: String, command: String) -> Bool {
        let d = (settings.store.dictionary(forKey: Self.declinedKey) as? [String: Double]) ?? [:]
        guard let at = d["\(project)\u{0}\(command)"] else { return false }
        return at >= Calendar.current.startOfDay(for: Date()).timeIntervalSince1970
    }
}
