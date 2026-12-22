import SulkyKit
import SwiftUI
@testable import Sulky

/// The sidebar's foot with plan limits across accounts: Claude Code, Codex
/// and Antigravity CLI (a week per model group, no 5 hours), a fourth
/// account whose Opus week binds, and OpenCode silent. The clock is the
/// gallery's (13:57); weekdays follow the day the gallery runs.
enum FootUsageFixtures {
    static var now: Date { Fixtures.now }

    /// Unix ms `seconds` before now.
    static func ago(_ seconds: Int) -> Int { Fixtures.ago(seconds) }

    /// A week that resets `hours` from now, reported `age` seconds ago.
    static func week(_ harness: String, limit: String = "", name: String = "", window: String = "seven_day",
                     used: Double?, resetsIn hours: Double, age: Int = 60, status: String = "allowed") -> PlanWindow {
        PlanWindow(harness: harness, limit: limit, limitName: name, window: window, windowSecs: 7 * 86400, status: status, utilization: used,
                   resetsAt: Int(now.timeIntervalSince1970 + hours * 3600), updatedAt: ago(age))
    }

    /// Antigravity CLI: Gemini Models at 87 % of its week, running out a
    /// day before its reset (it binds), Claude Models at 20 %; no 5 hours.
    /// At 87 % used after 0.87 × 140 h the window runs out 28 h before its
    /// reset, as the board's “~Thu 05:00” before “Fri”.
    static let antigravity: [PlanWindow] = [
        week("antigravity", limit: "gemini-models", name: "Gemini Models", used: 0.87, resetsIn: 168 - 0.87 * 140, age: 2 * 60),
        week("antigravity", limit: "claude-models", name: "Claude Models", used: 0.2, resetsIn: 168 - 0.87 * 140, age: 2 * 60),
    ]
    static let antigravityBinding = PlanWindowRef(limit: "gemini-models", window: "seven_day")

    /// Antigravity CLI: 13 % of its week, behind even use.
    static let antigravityCalm: [PlanWindow] = antigravity.map { w in
        var c = w
        c.utilization = w.limit == "gemini-models" ? 0.13 : 0.05
        return c
    }

    /// Claude Code with headroom in all windows, last reported three minutes ago.
    static let claudeQuiet: [PlanWindow] = Fixtures.twoAccountPlanWindows.filter { $0.harness == "claude" }.map { w in
        var q = w
        q.utilization = nil
        q.updatedAt = ago(3 * 60)
        q.readings = []
        return q
    }
    /// Claude Code at 62 % of its 5 hours, ahead, and Codex at
    /// 34 % and 12 %.
    static let claude = Fixtures.twoAccountPlanWindows.filter { $0.harness == "claude" }
    static let codex = Fixtures.twoAccountPlanWindows.filter { $0.harness == "codex" }
    /// Codex at its 5-hour limit.
    static let codexLimit = Fixtures.codexLimitPlanWindows.filter { $0.harness == "codex" }

    /// claude-team, a custom harness on Claude's adapter: 41 % of its 5
    /// hours, 58 % of the week, its Opus week at 81 %, running out a day
    /// before the reset (it binds), reported 8 minutes ago.
    static let claudeTeam: [PlanWindow] = {
        let reading = { (h: Int, m: Int, u: Double) in PlanReading(ts: Fixtures.today(h, m) * 1000, utilization: u) }
        let five = PlanWindow(harness: "claude-team", window: "five_hour", windowSecs: 5 * 3600, status: "allowed", utilization: 0.41,
                              resetsAt: Fixtures.today(16, 40), updatedAt: ago(8 * 60),
                              readings: [reading(12, 0, 0.1), reading(12, 50, 0.25), reading(13, 30, 0.36), reading(13, 49, 0.41)])
        return [five,
                week("claude-team", used: 0.58, resetsIn: 168 - 0.81 * 144, age: 8 * 60),
                week("claude-team", limit: "opus", name: "Opus", window: "seven_day_opus", used: 0.81, resetsIn: 168 - 0.81 * 144, age: 8 * 60)]
    }()
    static let opusBinding = PlanWindowRef(limit: "opus", window: "seven_day_opus")

    /// Claude Code alone with its Opus week binding (the main windows calm).
    static let claudeOpus: [PlanWindow] = claudeTeam.map { w in
        var c = w
        c.harness = "claude"
        return c
    }

    static func usage(_ parts: [(windows: [PlanWindow], binding: PlanWindowRef?)], silent: [String] = ["opencode"]) -> AccountUsageResult {
        AccountUsageResult(windows: parts.flatMap(\.windows),
                           accounts: parts.compactMap { p in p.windows.first.map { PlanAccountSummary(harness: $0.harness, binding: p.binding) } },
                           silent: silent)
    }

    static let five = PlanWindowRef(limit: "", window: "five_hour")

    /// Multiple accounts including a Claude account without a binding limit.
    static let three = usage([(claudeQuiet, nil), (codex, five), (antigravity, antigravityBinding)])
    /// … and claude-team with its Opus week.
    static let four = usage([(claudeQuiet, nil), (codex, five), (antigravity, antigravityBinding), (claudeTeam, opusBinding)])
    /// Claude Code at 62 %, Codex, Antigravity CLI at 13 %.
    static let board10 = usage([(claude, five), (codex, five), (antigravityCalm, antigravityBinding)])
    /// Codex at its limit beside Claude Code and Antigravity CLI.
    static let threeAtLimit = usage([(claude, five), (codexLimit, five), (antigravity, antigravityBinding)])
    /// Two accounts: full blocks, Antigravity CLI a week alone.
    static let claudeAndAntigravity = usage([(claude, five), (antigravity, antigravityBinding)])
    /// Antigravity CLI at its limit, beside Claude Code.
    static let antigravityAtLimit = usage([(claude, five), (antigravity.map { w in
        guard w.limit == "gemini-models" else { return w }
        var l = w
        l.utilization = 1
        l.status = "rejected"
        return l
    }, antigravityBinding)])
    /// Claude Code alone, its Opus week binding.
    static let opus = usage([(claudeOpus, opusBinding)], silent: [])

    static func accounts(_ usage: AccountUsageResult) -> [PlanAccount] { PlanAccount.group(usage, now: now) }
}

extension Scenes {
    /// The foot as the boards draw it: on the sidebar's ground, `width` wide.
    @MainActor static func usageFoot(_ usage: AccountUsageResult, width: CGFloat = 272, expanded: Bool = false, working: Int = 2, waiting: Int = 1) -> some View {
        SidebarFoot(accounts: FootUsageFixtures.accounts(usage), silent: usage.silent, online: true, daemon: "daemon 0.9.0",
                    working: working, waiting: waiting, today: Fixtures.foot, expanded: expanded, toggle: {})
            .frame(width: width)
            .background(Palette.sidebar)
    }

    /// Feet side by side, each with its caption.
    @MainActor static func footRow(_ feet: [(String, AnyView)]) -> AnyView {
        AnyView(HStack(alignment: .top, spacing: 24) {
            ForEach(Array(feet.enumerated()), id: \.offset) { _, f in
                VStack(alignment: .leading, spacing: 0) {
                    Caption(f.0)
                    f.1
                }
            }
        }.padding(20))
    }

    static let usageFootScenes: [GalleryScene] = [
        GalleryScene(id: "109-meter-dense", source: .board, title: "Three accounts and OpenCode: one row each (B), expanded every account full", width: 640) {
            footRow([("Compact · three accounts and OpenCode", AnyView(usageFoot(FootUsageFixtures.three))),
                     ("Expanded (⌃⌘U)", AnyView(usageFoot(FootUsageFixtures.three, expanded: true)))])
        },
        GalleryScene(id: "109-meter-four", source: .board, title: "Four accounts: claude-team's Opus week binds", width: 640) {
            footRow([("Compact · four accounts", AnyView(usageFoot(FootUsageFixtures.four))),
                     ("Expanded · four accounts", AnyView(usageFoot(FootUsageFixtures.four, expanded: true)))])
        },
        GalleryScene(id: "109-meter-narrow", source: .board, title: "B at the sidebar's narrowest and widest: no meter below 240 pt", width: 600) {
            AnyView(VStack(alignment: .leading, spacing: 0) {
                footRow([("220 pt · three accounts", AnyView(usageFoot(FootUsageFixtures.three, width: 220))),
                         ("280 pt · three accounts", AnyView(usageFoot(FootUsageFixtures.three, width: 280)))])
                footRow([("220 pt · four accounts", AnyView(usageFoot(FootUsageFixtures.four, width: 220))),
                         ("280 pt · four accounts", AnyView(usageFoot(FootUsageFixtures.four, width: 280)))])
            })
        },
        GalleryScene(id: "109-meter-limit", source: .board, title: "An account at its limit: a dense row, a week-only block", width: 640) {
            footRow([("Codex at its 5-hour limit", AnyView(usageFoot(FootUsageFixtures.threeAtLimit))),
                     ("Antigravity CLI at its weekly limit", AnyView(usageFoot(FootUsageFixtures.antigravityAtLimit)))])
        },
        GalleryScene(id: "109-meter-groups", source: .board, title: "Up to two accounts: full blocks; a week-only account, a binding Opus week", width: 940) {
            footRow([("Claude Code and Antigravity CLI", AnyView(usageFoot(FootUsageFixtures.claudeAndAntigravity))),
                     ("Claude Code, its Opus week binds", AnyView(usageFoot(FootUsageFixtures.opus))),
                     ("Expanded", AnyView(usageFoot(FootUsageFixtures.opus, expanded: true)))])
        },
        GalleryScene(id: "201-inbox-foot", source: .board, title: "Board 201's foot: three accounts in B beside OpenCode", width: 320) {
            footRow([("Board 201", AnyView(usageFoot(FootUsageFixtures.board10, width: 260, working: 1, waiting: 5)))])
        },
    ]
}
