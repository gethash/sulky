import Foundation
import SulkyKit
import SwiftUI
@testable import Sulky

/// Usage with plan windows across three accounts and their model groups.
enum UsageWindowFixtures {
    static let now = Fixtures.now

    /// A reading `ago` seconds before now at `share`.
    static func reading(_ ago: TimeInterval, _ share: Double) -> PlanReading {
        PlanReading(ts: Int((now.timeIntervalSince1970 - ago) * 1000), utilization: share)
    }

    /// Readings across a week ending in `end`, `shares` spread over what has
    /// passed, the last one `age` seconds ago at `last`.
    static func week(_ end: Date, _ shares: [Double], last: Double, age: TimeInterval) -> [PlanReading] {
        let start = end.addingTimeInterval(-7 * 86400)
        let at = now.addingTimeInterval(-age)
        let step = at.timeIntervalSince(start) / Double(shares.count + 1)
        return shares.enumerated().map { i, u in
            PlanReading(ts: Int(start.addingTimeInterval(step * Double(i + 1)).timeIntervalSince1970 * 1000), utilization: u)
        } + [reading(age, last)]
    }

    /// Claude Code's week for Opus beside its 5 hours and week (Monday
    /// 09:00), reported with the others.
    static let opusWeek: PlanWindow = {
        let week = Fixtures.twoAccountPlanWindows.first { $0.harness == "claude" && $0.window == "seven_day" }!
        let monday = Date(timeIntervalSince1970: TimeInterval(week.resetsAt))
        return PlanWindow(harness: "claude", limit: "opus", limitName: "Opus", window: "seven_day_opus", windowSecs: 7 * 86400, status: "allowed",
                          utilization: 0.44, resetsAt: week.resetsAt, updatedAt: week.updatedAt, sessionId: "s1",
                          readings: Self.week(monday, [0.08, 0.17, 0.27, 0.36], last: 0.44, age: 12 * 60))
    }()

    /// Antigravity CLI's weeks, polled from agy usage 2 minutes ago, one
    /// per model group: Gemini Models at 87 %, ahead of even use and
    /// running out before its reset; Claude Models at 20 %. The reset three
    /// days on at 09:00 puts the week about 60 % through, as the board's.
    static let antigravity: [PlanWindow] = {
        let reset = Calendar.current.date(bySettingHour: 9, minute: 0, second: 0, of: now.addingTimeInterval(3 * 86400))!
        @MainActor func group(_ id: String, _ name: String, _ shares: [Double], _ last: Double) -> PlanWindow {
            PlanWindow(harness: "antigravity", limit: id, limitName: name, window: "seven_day", windowSecs: 7 * 86400, status: "allowed",
                       utilization: last, resetsAt: Int(reset.timeIntervalSince1970), updatedAt: Int((now.timeIntervalSince1970 - 120) * 1000),
                       readings: week(reset, shares, last: last, age: 120))
        }
        return [group("gemini-models", "Gemini Models", [0.11, 0.33, 0.58], 0.87), group("claude-models", "Claude Models", [0.03, 0.08, 0.14], 0.2)]
    }()

    /// `account.usage` as the daemon sends it: three accounts in the fixed
    /// order with their binding windows, OpenCode silent.
    static let threeAccounts = AccountUsageResult(
        windows: Fixtures.twoAccountPlanWindows + [opusWeek] + antigravity,
        accounts: [PlanAccountSummary(harness: "claude", binding: PlanWindowRef(limit: "", window: "five_hour")),
                   PlanAccountSummary(harness: "codex", binding: PlanWindowRef(limit: "", window: "five_hour")),
                   PlanAccountSummary(harness: "antigravity", binding: PlanWindowRef(limit: "gemini-models", window: "seven_day"))],
        silent: ["opencode"])

    /// Antigravity CLI, its own ACP server from the PATH, a
    /// Google login in the keychain.
    static let antigravityHarness = HarnessInfo(name: "antigravity", command: ["agy", "acp"], auth: "subscription", ask: "mode default", installed: true,
                                                path: "/opt/homebrew/bin/agy", version: "agy 1.5.28", login: "keychain:gemini", loginChecked: true,
                                                loginProvider: "Google")
    /// Claude Code with plan windows beside OpenCode with its own provider:
    /// no plan windows, a reported cost of 0, the figures sulky measured
    /// (board 412, “Without plan limits”): 336k tokens in 9 turns, 70 tok/s
    /// over 1 400 tokens in 20 s, the largest context 35k of 262k.
    static let measuredData: UsageData = {
        var d = Fixtures.usageData
        let provider = UsageRow(harness: "opencode", authMode: "provider", currency: "USD", sessions: 3, costed: 3, cost: 0, turns: 9, inputTokens: 332_000,
                                outputTokens: 3_500, thoughtTokens: 600, genTokens: 1_400, genMs: 20_000, contextPeak: 35_000, contextSize: 262_144)
        for i in d.projects.indices {
            let keep = { (rows: [UsageRow]) in rows.filter { $0.harness != "opencode" } }
            d.projects[i].usage.today = keep(d.projects[i].usage.today)
            d.projects[i].usage.week = keep(d.projects[i].usage.week)
            d.projects[i].usage.month = keep(d.projects[i].usage.month)
        }
        d.projects[0].usage.week.append(provider)
        d.projects[0].usage.month.append(provider)
        d.projects[0].usage.models[.week] = [
            UsageModel(model: "Opus 5.5", harness: "claude", authMode: "subscription", turns: 40, inputTokens: 200_000, outputTokens: 100_000,
                       cacheReadTokens: 1_600_000, cacheWriteTokens: 100_000, genTokens: 9_600, genMs: 200_000),
            UsageModel(model: "Qwen 3.6 27B", harness: "opencode", authMode: "provider", turns: 9, inputTokens: 332_000, outputTokens: 3_500,
                       thoughtTokens: 600, genTokens: 1_400, genMs: 20_000, contextPeak: 35_000, contextSize: 262_144),
            UsageModel(model: "Haiku 5.5", harness: "claude", authMode: "subscription", turns: 3, inputTokens: 10_000, outputTokens: 2_000),
        ]
        return d
    }()

    /// Codex beside the others (board 412, “Codex selected”): its
    /// subscription in shop and blog at list price, two models, and its
    /// own workspaces and days as `project.usage` sends them for one
    /// account.
    static let codex = UsageAccountKey(harness: "codex", authMode: "subscription")
    static let codexData: UsageData = {
        var d = Fixtures.usageData
        let usage = Fixtures.usage
        // 7 days: shop 72 %, blog 28 %.
        d.projects[0].usage.today.append(usage("codex", "subscription", 1, 4.2, nil, 300))
        d.projects[0].usage.week.append(usage("codex", "subscription", 6, 21.6, nil, 1_800))
        d.projects[0].usage.month.append(usage("codex", "subscription", 15, 70.1, nil, 5_000))
        d.projects[1].usage.week.append(usage("codex", "subscription", 3, 8.3, nil, 700))
        d.projects[1].usage.month.append(usage("codex", "subscription", 6, 26.4, nil, 2_000))
        // gpt-5.5 84 %, gpt-5.5-mini 16 %.
        let model = { (name: String, turns: Int, k: Int) in
            UsageModel(model: name, harness: "codex", authMode: "subscription", turns: turns, inputTokens: k * 100, outputTokens: k * 50,
                       cacheReadTokens: k * 800, cacheWriteTokens: k * 50)
        }
        d.projects[0].usage.models[.week, default: []] += [model("gpt-5.5", 18, 1_300), model("gpt-5.5-mini", 6, 200)]
        d.projects[1].usage.models[.week, default: []] += [model("gpt-5.5", 7, 380), model("gpt-5.5-mini", 2, 120)]
        let workspace = { (ref: String, turns: Int, k: Int) in
            UsageWorkspace(workspace: ref, workspaceId: ref.replacingOccurrences(of: "/", with: "-"), turns: turns,
                           inputTokens: k * 100, outputTokens: k * 50, cacheReadTokens: k * 800, cacheWriteTokens: k * 50, turnSeconds: turns * 90)
        }
        // search-ui 38 % · 21 turns, rss-fix 28 % · 9 turns, checkout-v2 19 % · 12 turns.
        d.accounts[codex] = UsageData.Account(
            workspaces: [.today: [workspace("shop/search-ui", 3, 300)],
                         .week: [workspace("shop/search-ui", 21, 950), workspace("blog/rss-fix", 9, 700), workspace("shop/checkout-v2", 12, 475),
                                 workspace("shop/cart-fix", 4, 375)],
                         .month: [workspace("shop/search-ui", 40, 2_400), workspace("blog/rss-fix", 20, 2_000), workspace("shop/checkout-v2", 25, 1_600)]],
            days: Fixtures.usageDays([0, 0, 0, 1, 0, 2, 0, 0, 0, 1, 2, 3, 1, 0, 0,
                                      0, 1, 0, 2, 3, 0, 0, 1, 3, 4, 2, 1, 0, 0, 2]))
        return d
    }()

    static let claudeAndOpenCode = AccountUsageResult(
        windows: Fixtures.planWindows,
        accounts: [PlanAccountSummary(harness: "claude", binding: PlanWindowRef(limit: "", window: "five_hour"))],
        silent: ["opencode"])

    static let harnessChecks = Fixtures.harnessChecks + [CheckItem(id: "harness:antigravity", title: "harness antigravity", status: CheckStatus.ok)]
}

extension Scenes {
    static let usageWindowScenes: [GalleryScene] = [
        GalleryScene(id: "412-usage-window", source: .board, title: "Usage window: three accounts with model groups, a row per account", width: 1328, height: 1180,
                     window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            m.stagedUsage = Fixtures.usageData
            m.planUsage = UsageWindowFixtures.threeAccounts
            return AnyView(UsageWindow().environment(m).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "412-usage-window-account", source: .board, title: "Usage window: Codex selected, every section filtered to it", width: 1328,
                     height: 760, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            m.stagedUsage = UsageWindowFixtures.codexData
            m.planUsage = UsageWindowFixtures.threeAccounts
            return AnyView(UsageWindow(selection: .account(UsageWindowFixtures.codex)).environment(m).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "412-usage-window-today", source: .board, title: "Usage window: Today, the grid frames today and the tables band it", width: 1328,
                     height: 1180, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            m.stagedUsage = Fixtures.usageData
            m.planUsage = UsageWindowFixtures.threeAccounts
            return AnyView(UsageWindow(range: .today).environment(m).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "412-usage-window-measured", source: .board, title: "Usage window: OpenCode with its own provider, measured figures", width: 1328,
                     height: 900, window: true) {
            let m = AppModel.staged(status: Fixtures.status, inbox: Fixtures.needs)
            m.stagedUsage = UsageWindowFixtures.measuredData
            m.planUsage = UsageWindowFixtures.claudeAndOpenCode
            return AnyView(UsageWindow().environment(m).environment(\.galleryFlat, true))
        },
        GalleryScene(id: "802-harnesses", source: .board, title: "Settings › Harnesses with Codex and Antigravity CLI", width: 940, height: 520) {
            AnyView(HarnessSettings(staged: Fixtures.harnesses + [Fixtures.codex, UsageWindowFixtures.antigravityHarness],
                                    checks: UsageWindowFixtures.harnessChecks, forge: Fixtures.github)
                .environment(AppModel.staged(status: Fixtures.status, inbox: [])))
        },
    ]
}
