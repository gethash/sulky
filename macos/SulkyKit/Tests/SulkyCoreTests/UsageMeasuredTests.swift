import Foundation
import SulkyKit
import Testing

/// The Usage window's measured row for an account without plan windows:
/// which accounts get one, the sums over projects, the output speed with
/// its 10 s threshold, the largest context, models merged by name.
struct UsageMeasuredTests {
    let en = Locale(identifier: "en")

    @Test func compactNumbers() {
        #expect(UsageMeasured.compact(0, locale: en) == "0")
        #expect(UsageMeasured.compact(850, locale: en) == "0.9k")
        #expect(UsageMeasured.compact(600, locale: en) == "0.6k")
        #expect(UsageMeasured.compact(42, locale: en) == "42")
        #expect(UsageMeasured.compact(3500, locale: en) == "3.5k")
        #expect(UsageMeasured.compact(3000, locale: en) == "3k")
        #expect(UsageMeasured.compact(336_000, locale: en) == "336k")
        #expect(UsageMeasured.compact(262_144, locale: en) == "262k")
        #expect(UsageMeasured.compact(999_700, locale: en) == "1M")
        #expect(UsageMeasured.compact(1_200_000, locale: en) == "1.2M")
        #expect(UsageMeasured.compact(3500, locale: Locale(identifier: "de")) == "3,5k")
    }

    @Test func speedNeedsTenSecondsOfGenerating() {
        #expect(UsageMeasured.tokensPerSecond(genTokens: 700, genMs: 10_000) == 70)
        #expect(UsageMeasured.tokensPerSecond(genTokens: 2_000, genMs: 28_500) == 70)
        #expect(UsageMeasured.tokensPerSecond(genTokens: 900, genMs: 9_999) == nil)
        #expect(UsageMeasured.tokensPerSecond(genTokens: 0, genMs: 20_000) == nil)
    }

    /// Rows of several projects add up; the context is the largest peak with
    /// the window reported beside it, never a mix.
    @Test func figuresSumRowsAndKeepTheLargestContext() {
        let a = UsageRow(harness: "opencode", authMode: "provider", turns: 5, inputTokens: 200_000, outputTokens: 2_000, cacheReadTokens: 1000,
                         thoughtTokens: 300, genTokens: 1_000, genMs: 12_000, contextPeak: 20_000, contextSize: 128_000)
        let b = UsageRow(harness: "opencode", authMode: "provider", turns: 4, inputTokens: 132_000, outputTokens: 1_500, cacheWriteTokens: 500,
                         thoughtTokens: 300, genTokens: 500, genMs: 6_000, contextPeak: 35_000, contextSize: 262_144)
        let f = UsageMeasured.Figures(rows: [a, b])
        #expect(f.turns == 9)
        #expect(f.inputTokens == 332_000 && f.outputTokens == 3_500 && f.thoughtTokens == 600)
        #expect(f.tokens == 332_000 + 3_500 + 1_500)
        #expect(f.tokensPerSecond == Int((1_500.0 / 18_000 * 1000).rounded()))
        #expect(f.contextPeak == 35_000 && f.contextSize == 262_144)
        let share = f.contextShare ?? 0
        #expect(abs(share - 35_000.0 / 262_144) < 1e-9)
        #expect(UsageMeasured.Figures(rows: []).contextShare == nil)
        #expect(UsageMeasured.Figures(rows: [UsageRow(contextPeak: 5, contextSize: 0)]).contextShare == nil)
    }

    @Test func accountsWithTurnsOnly() {
        let rows = [UsageRow(harness: "opencode", authMode: "provider", sessions: 2, turns: 9),
                    UsageRow(harness: "opencode", authMode: "api_key", sessions: 1, turns: 0),
                    UsageRow(harness: "claude", authMode: "subscription", sessions: 3, turns: 12),
                    UsageRow(harness: "aider", authMode: "api_key", turns: 2),
                    UsageRow(harness: "opencode", authMode: "api_key", turns: 4)]
        let keys = UsageMeasured.accounts(silent: ["opencode", "aider"], rows: rows).map { $0.harness + "/" + $0.auth }
        #expect(keys == ["aider/api_key", "opencode/api_key", "opencode/provider"])
        #expect(UsageMeasured.accounts(silent: ["opencode"], rows: [UsageRow(harness: "opencode", authMode: "provider", sessions: 1)]).isEmpty)
        #expect(UsageMeasured.accounts(silent: [], rows: rows).isEmpty)
    }

    /// The daemon splits models per project, harness and billing mode: one
    /// name is one bar, speeds from the summed generation.
    @Test func modelsMergeByName() {
        func m(_ name: String, _ h: String, _ auth: String, tokens: Int, gen: Int = 0, ms: Int = 0) -> UsageModel {
            UsageModel(model: name, harness: h, authMode: auth, turns: 1, inputTokens: tokens, genTokens: gen, genMs: ms)
        }
        let all = [m("Opus 5.5", "claude", "subscription", tokens: 100, gen: 480, ms: 5_000), m("Opus 5.5", "claude", "subscription", tokens: 50, gen: 480, ms: 5_000),
                   m("Qwen", "opencode", "provider", tokens: 80, gen: 700, ms: 10_000), m("Qwen", "opencode", "api_key", tokens: 20),
                   m("Haiku", "claude", "subscription", tokens: 0)]
        let merged = UsageMeasured.merge(all)
        #expect(merged.map(\.name) == ["Opus 5.5", "Qwen"])
        #expect(merged.map(\.tokens) == [150, 100])
        #expect(merged.map(\.tokensPerSecond) == [96, 70])
        #expect(UsageMeasured.onlyModel(all, harness: "opencode", auth: "provider") == "Qwen")
        #expect(UsageMeasured.onlyModel(all, harness: "claude", auth: "subscription") == nil)
        #expect(UsageMeasured.onlyModel([m("", "opencode", "provider", tokens: 1)], harness: "opencode", auth: "provider") == nil)
    }
}
