import Foundation
import SulkyKit

/// The menu bar's words for plan windows across accounts and model
/// groups: the window under a group's sub-head, the source beside the
/// account, the window the tile follows and how VoiceOver names it.
extension PlanPace {
    /// The window's name without its limit's: “Week” under the sub-head
    /// “Gemini Models”.
    var windowName: String {
        switch Int(length ?? 0) {
        case 5 * 3600: String(localized: "5-hour window", comment: "Plan window")
        case 7 * 86400: String(localized: "Week", comment: "Plan window")
        case 86400: String(localized: "Day", comment: "Plan window")
        default: window.window
        }
    }

    /// The window as VoiceOver names it in the tile's label, lower case:
    /// “week”, “Opus week”, “Gemini Models day”. `group` is the model
    /// group, when the words name it (`PlanAccounts.groupName`).
    func spoken(group: String?) -> String {
        switch (Int(length ?? 0), group) {
        case (5 * 3600, nil): String(localized: "5-hour window", comment: "Plan window")
        case (5 * 3600, let g?): String(localized: "\(g) 5-hour window", comment: "Menu bar item for VoiceOver: a model group's 5-hour window (Opus)")
        case (7 * 86400, nil): String(localized: "week", comment: "Menu bar item for VoiceOver: the plan's week, lower case")
        case (7 * 86400, let g?): String(localized: "\(g) week", comment: "Menu bar item for VoiceOver: a model group's week (Opus, Gemini Models)")
        case (86400, nil): String(localized: "day", comment: "Menu bar item for VoiceOver: the plan's day, lower case")
        case (86400, let g?): String(localized: "\(g) day", comment: "Menu bar item for VoiceOver: a model group's day (Gemini Models)")
        case (_, nil): window.window
        case (_, let g?): g + " " + window.window
        }
    }

    /// “polled 2m ago”: windows the daemon asks the harness for itself.
    var polled: String {
        String(localized: "polled \(compactDuration(Int(now.timeIntervalSince(reportedAt)))) ago",
               comment: "Menu bar: the age of plan windows the daemon polls (Antigravity CLI's agy usage)")
    }
}

extension PlanAccount {
    /// Every window sits in a group (Antigravity CLI): a sub-head per
    /// group, its windows by their plain names.
    var subheads: Bool { !plan.groups.contains { $0.limit.isEmpty } }

    /// The group's name for the tile's and the alerts' words, nil for the
    /// main limit and for an account with one limit.
    func groupName(of pace: PlanPace) -> String? {
        PlanAccounts.groupName(of: pace.window, among: plan.windows)
    }

    /// The source beside the account's name: “polled 2m ago”
    /// for Antigravity CLI, whose `agy usage` the daemon polls; “reported
    /// 12m ago” for the rest.
    func source(_ newest: PlanPace) -> String {
        harness == "antigravity" ? newest.polled : newest.reported
    }

    /// The window the menu bar tile shows (UsageMeter): the
    /// binding one, a week too; without one the window at its limit, else
    /// the 5-hour window, else the first.
    var shown: PlanPace? { binding ?? limit ?? fiveHour ?? main.first ?? windows.first }
}
