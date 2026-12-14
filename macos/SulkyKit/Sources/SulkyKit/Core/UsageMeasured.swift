import Foundation

/// What the Usage window shows for an account whose harness reports no plan
/// windows (OpenCode): the figures sulky measured itself from the agent's
/// reports in the selected range, and the per-model output speed of "Where
/// it went". Pure: rows in, numbers out; wording and formats of the
/// language are the caller's.
public enum UsageMeasured {
    /// The shortest time of generating that gives a speed: below it the
    /// figure is mostly the wait for the first token.
    public static let minGenMs = 10_000

    /// Output tokens per second, rounded; nil below `minGenMs` of
    /// generation. `gen_tokens` and `gen_ms` count the turns that ran no
    /// tool call (tools and approvals do not count).
    public static func tokensPerSecond(genTokens: Int, genMs: Int) -> Int? {
        guard genMs >= minGenMs, genTokens > 0 else { return nil }
        return Int((Double(genTokens) / Double(genMs) * 1000).rounded())
    }

    /// “336k”, “3.5k”, “0.6k”, “1.2M”, “850”: thousands rounded from 10k,
    /// one decimal below; decimals in `locale`'s separator.
    public static func compact(_ n: Int, locale: Locale = Locale(identifier: "en")) -> String {
        func number(_ x: Double, _ fraction: ClosedRange<Int>) -> String {
            x.formatted(.number.precision(.fractionLength(fraction)).locale(locale).grouping(.never))
        }
        if n < 100 { return "\(n)" }
        // Whole tenths of a thousand, rounded half up (850 is 0.9k).
        if n < 10_000 { return number(Double((n + 50) / 100) / 10, 0...1) + "k" }
        if n < 999_500 { return number((Double(n) / 1000).rounded(), 0...0) + "k" }
        return number(Double(n) / 1_000_000, 0...1) + "M"
    }

    /// Everything of one account in the range, summed over its rows (one per
    /// project): the figures of the measured row.
    public struct Figures: Equatable {
        public var turns = 0
        public var inputTokens = 0
        public var outputTokens = 0
        public var cacheTokens = 0
        /// Of `outputTokens`: the thinking, where the harness names it.
        public var thoughtTokens = 0
        public var genTokens = 0
        public var genMs = 0
        /// The largest context of one turn and the window reported with it.
        public var contextPeak = 0
        public var contextSize = 0

        public init(rows: [UsageRow]) {
            for r in rows {
                turns += r.turns
                inputTokens += r.inputTokens
                outputTokens += r.outputTokens
                cacheTokens += r.cacheReadTokens + r.cacheWriteTokens
                thoughtTokens += r.thoughtTokens
                genTokens += r.genTokens
                genMs += r.genMs
            }
            let widest = rows.max { $0.contextPeak < $1.contextPeak }
            contextPeak = widest?.contextPeak ?? 0
            contextSize = widest?.contextSize ?? 0
        }

        /// Input, output and cache: the sum every share of the window uses.
        public var tokens: Int { inputTokens + outputTokens + cacheTokens }

        public var tokensPerSecond: Int? { UsageMeasured.tokensPerSecond(genTokens: genTokens, genMs: genMs) }

        /// The largest context's share of the window; nil without a peak or
        /// a window.
        public var contextShare: Double? {
            guard contextPeak > 0, contextSize > 0 else { return nil }
            return min(1, Double(contextPeak) / Double(contextSize))
        }
    }

    /// The accounts of a harness without plan windows that ran turns in the
    /// range, in the sidebar's order: each gets a row of its own. `rows` are
    /// the range's rows of all projects.
    public static func accounts(silent: [String], rows: [UsageRow]) -> [(harness: String, auth: String)] {
        var seen: [String: (harness: String, auth: String)] = [:]
        for r in rows where r.turns > 0 && silent.contains(r.harness) { seen[r.harness + "\u{0}" + r.authMode] = (r.harness, r.authMode) }
        return UsageAccounts.sorted(Array(seen.values))
    }

    /// A model as the agents name it (“” is unknown), over projects and
    /// accounts.
    public struct Model: Equatable {
        public var name: String
        public var tokens: Int
        public var genTokens: Int
        public var genMs: Int

        public var tokensPerSecond: Int? { UsageMeasured.tokensPerSecond(genTokens: genTokens, genMs: genMs) }
    }

    /// `by_model` rows merged by model name (the daemon splits them per
    /// harness and billing mode and project), most tokens first; models
    /// without tokens are dropped.
    public static func merge(_ models: [UsageModel]) -> [Model] {
        var sums: [String: Model] = [:]
        for m in models {
            var s = sums[m.model] ?? Model(name: m.model, tokens: 0, genTokens: 0, genMs: 0)
            s.tokens += m.inputTokens + m.outputTokens + m.cacheReadTokens + m.cacheWriteTokens
            s.genTokens += m.genTokens
            s.genMs += m.genMs
            sums[m.model] = s
        }
        return sums.values.filter { $0.tokens > 0 }.sorted { ($0.tokens, $1.name) > ($1.tokens, $0.name) }
    }

    /// The model name when the account used exactly one in the range.
    public static func onlyModel(_ models: [UsageModel], harness: String, auth: String) -> String? {
        let names = Set(models.filter { $0.harness == harness && $0.authMode == auth && $0.turns > 0 }.map(\.model))
        guard names.count == 1, let name = names.first, !name.isEmpty else { return nil }
        return name
    }
}
