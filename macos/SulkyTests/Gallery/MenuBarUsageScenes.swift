import SulkyKit
import SwiftUI
@testable import Sulky

/// Plan limits across accounts and model groups in the menu bar – the
/// menu with Claude Code (its Opus week beside the main windows), Codex,
/// Antigravity CLI (a sub-head per model group) and OpenCode's silent
/// line; the tile following a binding week, and Codex at its limit, each
/// with its VoiceOver label.
enum MenuBarUsageFixtures {
    static let now = Fixtures.now

    /// Unix seconds `days` after today at a clock time.
    static func at(days: Int, _ hour: Int) -> Int {
        let start = Calendar.current.startOfDay(for: now)
        return Int(Calendar.current.date(byAdding: .day, value: days, to: start)!.addingTimeInterval(TimeInterval(hour * 3600)).timeIntervalSince1970)
    }

    /// A week of Antigravity CLI's model group as `agy usage` reports it,
    /// polled two minutes ago, resetting in three days at 09:00 (even use
    /// at 60 %).
    static func agyWeek(_ limit: String, _ name: String, used: Double) -> PlanWindow {
        PlanWindow(harness: "antigravity", limit: limit, limitName: name, window: "seven_day", windowSecs: 604_800, status: "allowed",
                   utilization: used, resetsAt: at(days: 3, 9), updatedAt: Fixtures.ago(120))
    }

    /// Claude Code's week for Opus at 44 %, resetting with its main week.
    static let opusWeek: PlanWindow = {
        let week = Fixtures.twoAccountPlanWindows[1]
        return PlanWindow(harness: "claude", limit: "opus", limitName: "Opus", window: "seven_day_opus", windowSecs: 604_800, status: "allowed",
                          utilization: 0.44, resetsAt: week.resetsAt, updatedAt: week.updatedAt, sessionId: "s1")
    }()

    /// Plan part: Claude Code (5 hours, week, Opus week), Codex (5 hours,
    /// week), Antigravity CLI (Gemini Models 87 %, Claude Models 20 %),
    /// OpenCode silent.
    static let threeAccounts = AccountUsageResult(
        windows: Fixtures.twoAccountPlanWindows + [opusWeek, agyWeek("gemini-models", "Gemini Models", used: 0.87),
                                                    agyWeek("claude-models", "Claude Models", used: 0.2)],
        silent: ["opencode"])

    /// “A week binds”: Claude Code not near the limit, Codex at 34 %,
    /// Antigravity CLI's week at 87 % running out before its reset.
    static let weekBinds = AccountUsageResult(
        windows: Fixtures.quietPlanWindows + Fixtures.twoAccountPlanWindows.filter { $0.harness == "codex" }
            + [agyWeek("gemini-models", "Gemini Models", used: 0.87)],
        silent: ["opencode"])

    /// “Two accounts, one at its limit”: Codex's five hours.
    static let codexReached = AccountUsageResult(windows: Fixtures.codexLimitPlanWindows)

    /// The tile in a stand-in menu bar with its VoiceOver label under it.
    @MainActor static func tile(_ usage: AccountUsageResult, inbox: [InboxEntry]) -> some View {
        let m = AppModel.staged(status: Fixtures.status, inbox: inbox)
        m.planUsage = usage
        let accounts = m.planAccounts
        let tight = PlanAccount.tightest(accounts)
        let shown = tight?.shown
        let label = MenuBarLabel.label(down: false, count: m.needsYou.count, five: shown,
                                       account: accounts.count > 1 ? tight?.name : nil, group: shown.flatMap { tight?.groupName(of: $0) })
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 12) {
                Spacer(minLength: 0)
                MenuBarLabel().environment(m).foregroundStyle(Palette.ink)
                Text(verbatim: "14:01")
            }
            .font(.system(size: 13))
            .foregroundStyle(Palette.ink)
            .padding(.horizontal, 14)
            .frame(width: 230, height: 24)
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: 6))
            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(Palette.line, lineWidth: 0.5))
            Text(verbatim: "VoiceOver: “\(label)”").font(.style(.meta)).foregroundStyle(Palette.dim)
                .frame(width: 230, alignment: .leading)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

extension Scenes {
    static let menuBarUsageScenes: [GalleryScene] = [
        GalleryScene(id: "108-menubar-accounts", source: .board, title: "Menu bar extra: three accounts and model groups, OpenCode silent",
                     width: 420, ground: Palette.raised) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Array(Fixtures.needs.prefix(3)))
            m.planUsage = MenuBarUsageFixtures.threeAccounts
            return AnyView(MenuBarContent().environment(m))
        },
        // The same menu on a screen too short for it: the part above the
        // foot scrolls, Quit stays.
        GalleryScene(id: "108-menubar-short-screen", source: .component, title: "Menu bar extra on a short screen: the limits scroll, the foot stays",
                     width: 420, ground: Palette.raised) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Array(Fixtures.needs.prefix(3)))
            m.planUsage = MenuBarUsageFixtures.threeAccounts
            return AnyView(MenuBarContent(screenHeight: 640).environment(m))
        },
        GalleryScene(id: "109-meter-week", source: .board, title: "The menu bar meter: a week binds (Antigravity CLI), Codex at its limit",
                     width: 560) {
            AnyView(HStack(alignment: .top, spacing: 24) {
                MenuBarUsageFixtures.tile(MenuBarUsageFixtures.weekBinds, inbox: Array(Fixtures.needs.prefix(2)))
                MenuBarUsageFixtures.tile(MenuBarUsageFixtures.codexReached, inbox: [])
            }.padding(20))
        },
    ]
}
