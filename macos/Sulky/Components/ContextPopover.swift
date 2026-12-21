import SulkyKit
import SwiftUI

/// What a session's context number means for the next turns,
/// opened from the ring in the composer's status line or with ⌃⌘K: the number, one bar,
/// the context after each turn, average and largest turn, money, the
/// harness's compact command, and where the numbers come from.
///
/// No harness reports where it compacts (`compact_at` was dropped from the
/// API for good), so the bar has no “until compaction” part and no tick,
/// and there is no forecast: nothing is guessed (1-decisions, “Settled in
/// review”).
struct ContextPopover: View {
    let workspace: String
    let session: Session
    let turns: [Turn]
    /// The agent offers a compact command (`/compact` for Claude).
    var canCompact = false
    var compact: () -> Void = {}

    var body: some View {
        let fill = ContextFill(used: session.contextUsed, size: session.contextSize)
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                Text("Context", comment: "Context popover title").font(.style(.meta)).fontWeight(.medium).foregroundStyle(Palette.ink)
                Spacer()
                Text(verbatim: "\(workspace) · \(session.modelLabel) · \(AppCommand.command(.showContext).shortcut?.display ?? "")")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            }
            .padding(.bottom, Space.s3)
            number(fill)
                .padding(.bottom, Space.s3)
            bar(fill)
                .padding(.bottom, Space.s2)
            legend
                .padding(.bottom, Space.s4)
            if !turns.isEmpty {
                HStack {
                    Text("After each turn", comment: "Context popover").font(.style(.meta)).foregroundStyle(Palette.ink)
                    Spacer()
                    Text("\(turns.count) turns", comment: "Context popover: number of finished turns").font(.style(.meta)).foregroundStyle(Palette.dim)
                }
                .padding(.bottom, Space.s2)
                TurnBars(turns: turns, fill: fill)
                    .frame(height: 40)
                    .padding(.bottom, Space.s3)
            }
            facts
            if canCompact {
                HStack(spacing: Space.s2) {
                    Button { compact() } label: { Text("Compact Now", comment: "Context popover: send the harness's compact command") }
                }
                .padding(.top, Space.s3)
            }
            Text(verbatim: source)
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.top, Space.s3)
        }
        .padding(.horizontal, Space.s4)
        .padding(.vertical, 14)
        .frame(width: 420)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Context, \(ContextFill.tokens(session.contextUsed)) of \(ContextFill.tokens(session.contextSize)), \(fill.percent) percent",
                                 comment: "Context popover for VoiceOver"))
    }

    private func number(_ fill: ContextFill) -> some View {
        var runs = TextRuns()
        runs.add(ContextFill.tokens(session.contextUsed), Palette.ink, font: .style(.title))
        runs.add(" " + String(localized: "of \(ContextFill.tokens(session.contextSize)) · \(fill.percentText)", comment: "Context popover: of 200k · 71 %"), Palette.dim)
        return runs.text
    }

    private func bar(_ fill: ContextFill) -> some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Capsule().fill(Palette.fill2)
                Capsule().fill(fill.color).frame(width: max(4, g.size.width * min(1, fill.fraction)))
            }
        }
        .frame(height: 8)
        .accessibilityHidden(true)
    }

    private var legend: some View {
        HStack(spacing: Space.s3) {
            HStack(spacing: 6) {
                Circle().fill(Palette.contextNormal).frame(width: 6, height: 6)
                Text("used", comment: "Context popover legend")
            }
            HStack(spacing: 6) {
                Circle().fill(Palette.fill2).frame(width: 6, height: 6)
                Text("free", comment: "Context popover legend")
            }
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
    }

    @ViewBuilder private var facts: some View {
        let added = TurnBars.added(turns)
        VStack(spacing: 0) {
            if !added.isEmpty {
                KeyValue(key: LocalizedStringResource("Average turn", comment: "Context popover")) {
                    Text(verbatim: "+" + ContextFill.tokens(added.reduce(0, +) / added.count))
                }
                .padding(.vertical, 4)
                if let i = added.indices.max(by: { added[$0] < added[$1] }) {
                    KeyValue(key: LocalizedStringResource("Largest turn", comment: "Context popover")) {
                        Text("turn \(i + 1) · +\(ContextFill.tokens(added[i]))", comment: "Context popover: turn 7 · +18k")
                    }
                    .padding(.vertical, 4)
                }
            }
            if session.billedPerKey || session.cost > 0 {
                KeyValue(key: LocalizedStringResource("Cost", comment: "Context popover")) {
                    if session.billedPerKey {
                        Text(verbatim: AgentChip.money(session)).foregroundStyle(Palette.money)
                    } else {
                        Text("At list price ≈ \(session.cost.formatted(.currency(code: session.costCurrency.isEmpty ? "USD" : session.costCurrency))) · not billed",
                             comment: "Context popover: what a subscription session would cost")
                            .foregroundStyle(Palette.dim)
                    }
                }
                .padding(.vertical, 4)
            }
        }
        .font(.style(.body))
        .foregroundStyle(Palette.ink)
    }

    /// “Reported by OpenCode after each turn · 40s ago”.
    private var source: String {
        let harness = harnessName(session.harness)
        guard let last = turns.last else {
            return String(localized: "Reported by \(harness) after each turn", comment: "Context popover: where the numbers come from")
        }
        return String(localized: "Reported by \(harness) after each turn · \(age(since: last.ts)) ago", comment: "Context popover: where the numbers come from, and when")
    }
}

/// The context after each turn as bars, the last in the band's color.
struct TurnBars: View {
    let turns: [Turn]
    let fill: ContextFill

    var body: some View {
        let shown = Array(turns.suffix(24))
        let top = max(1, shown.map(\.contextUsed).max() ?? 1)
        HStack(alignment: .bottom, spacing: 4) {
            ForEach(Array(shown.enumerated()), id: \.offset) { i, t in
                RoundedRectangle(cornerRadius: 2)
                    .fill(i == shown.count - 1 ? fill.color : Palette.fill2)
                    .frame(width: 18, height: max(4, 40 * CGFloat(t.contextUsed) / CGFloat(top)))
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(summary)
        .accessibilityChartDescriptor(self)
    }

    private var summary: Text {
        let added = Self.added(turns)
        guard let i = added.indices.max(by: { added[$0] < added[$1] }) else {
            return Text("\(turns.count) turns", comment: "Context popover bars for VoiceOver")
        }
        return Text("\(turns.count) turns, largest turn \(i + 1) with \(ContextFill.tokens(added[i]))", comment: "Context popover bars for VoiceOver")
    }

    /// Context each turn added (a compaction's drop counts as nothing).
    static func added(_ turns: [Turn]) -> [Int] {
        var out: [Int] = []
        var before = 0
        for t in turns where t.contextUsed > 0 {
            out.append(max(0, t.contextUsed - before))
            before = t.contextUsed
        }
        return out
    }
}

extension TurnBars: AXChartDescriptorRepresentable {
    func makeChartDescriptor() -> AXChartDescriptor {
        let x = AXCategoricalDataAxisDescriptor(title: String(localized: "Turn", comment: "Chart axis"), categoryOrder: turns.indices.map { "\($0 + 1)" })
        let y = AXNumericDataAxisDescriptor(title: String(localized: "Context", comment: "Chart axis"), range: 0...Double(max(1, turns.map(\.contextUsed).max() ?? 1)),
                                            gridlinePositions: []) { "\(ContextFill.tokens(Int($0)))" }
        let series = AXDataSeriesDescriptor(name: String(localized: "Context after each turn", comment: "Chart series"), isContinuous: false,
                                            dataPoints: turns.enumerated().map { AXDataPoint(x: "\($0.offset + 1)", y: Double($0.element.contextUsed)) })
        return AXChartDescriptor(title: String(localized: "Context after each turn", comment: "Chart title"), summary: nil, xAxis: x, yAxis: y, additionalAxes: [], series: [series])
    }
}
