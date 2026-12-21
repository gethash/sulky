import SulkyKit
import SwiftUI

/// How full a session's context is, in the three bands of the ACP usage
/// RFD: neutral below 75 %, filling to 90 %, full from 90 %.
struct ContextFill: Equatable {
    let used: Int
    let size: Int
    /// A compaction since the last report, said once (“compacted 14:02”).
    var compactedAt: Date? = nil

    var fraction: Double { size > 0 ? min(1, Double(used) / Double(size)) : 0 }
    var percent: Int { Int((fraction * 100).rounded()) }
    /// “71%” in English, “71 %” in German: the app's language, not the
    /// region (as every share in the app).
    var percentText: String { PlanPace.percent(Double(percent) / 100) }

    enum Band { case normal, filling, full }
    var band: Band { percent >= 90 ? .full : percent >= 75 ? .filling : .normal }

    var color: Color {
        switch band {
        case .normal: Palette.contextNormal
        case .filling: Palette.contextFilling
        case .full: Palette.contextFull
        }
    }

    /// A compaction to say once (ContextGauge README): the one the agent
    /// reported (`Session.compacted_at`, unix ms) while it falls in the
    /// last turn or after it. Nothing is guessed from a falling fill: the
    /// daemon knows one only from the harness or the person's `/compact`.
    static func compaction(in turns: [Turn], reported: Int) -> Date? {
        guard reported > 0 else { return nil }
        let since = turns.count >= 2 ? turns[turns.count - 2].ts : 0
        return reported > since ? Date(timeIntervalSince1970: TimeInterval(reported) / 1000) : nil
    }

    /// Lists show context only from 60 %.
    var showsInLists: Bool { percent >= 60 }

    /// “34k / 200k”, “156k / 200k · 78 %”, “186k / 200k · next turn may compact”.
    var label: String {
        let base = "\(Self.tokens(used)) / \(Self.tokens(size))"
        if let compactedAt {
            return base + " · " + String(localized: "compacted \(compactedAt.formatted(date: .omitted, time: .shortened))", comment: "Context gauge after a compaction")
        }
        switch band {
        case .normal: return base
        case .filling: return base + " · " + percentText
        case .full: return base + " · " + String(localized: "next turn may compact", comment: "Context gauge from 90 %")
        }
    }

    /// The label where the whole one does not fit: the words go, the
    /// percentage stays from 75 % (“186k / 200k · 93 %”).
    var shortLabel: String {
        let base = "\(Self.tokens(used)) / \(Self.tokens(size))"
        return band == .normal ? base : base + " · " + percentText
    }

    /// “34k”, “1M”, “1.2M”.
    static func tokens(_ n: Int) -> String {
        if n >= 1_000_000 {
            let m = Double(n) / 1_000_000
            return m == m.rounded() ? "\(Int(m))M" : m.formatted(.number.precision(.fractionLength(1)).locale(PlanPace.appLocale).grouping(.never)) + "M"
        }
        if n >= 1000 { return "\(Int((Double(n) / 1000).rounded()))k" }
        return "\(n)"
    }

    var accessibilityLabel: Text {
        var t = Text("Context \(Self.spoken(used)) of \(Self.spoken(size)) tokens, \(percent) percent")
        if band == .full { t = Text("\(t), next turn may compact") }
        return t
    }

    private static func spoken(_ n: Int) -> String {
        n.formatted(.number.notation(.compactName))
    }
}

/// The context readout in the composer's status line: the 14 pt ring and
/// the numbers beside it, `dim` (`ink` from 90 %, never yellow or red). No
/// tick for where the harness compacts: none reports it. The numbers go
/// first when the line is narrow; the ring stays.
struct ContextReadout: View {
    /// How much of the numbers a line has room for.
    enum Numbers { case whole, short, none }

    let fill: ContextFill
    var numbers = Numbers.whole

    var body: some View {
        HStack(spacing: 6) {
            // Differentiate Without Color: the percentage as text, unless
            // the numbers carry it already (from 75 %).
            ContextRing(fill: fill, showsPercent: !(numbers != .none && fill.band != .normal))
            if numbers != .none {
                Text(verbatim: numbers == .whole ? fill.label : fill.shortLabel)
                    .font(.style(.meta))
                    .monospacedDigit()
                    .foregroundStyle(fill.band == .full ? Palette.ink : Palette.dim)
                    .lineLimit(1)
            }
        }
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(fill.accessibilityLabel)
    }
}

/// A plain context bar for lists: the track and the fill in
/// its band's color, as wide as it is given.
struct ContextBar: View {
    let fill: ContextFill

    var body: some View {
        GeometryReader { proxy in
            ZStack(alignment: .leading) {
                Capsule().fill(Palette.fill2)
                Capsule().fill(fill.color).frame(width: proxy.size.width * fill.fraction)
            }
        }
        .frame(height: Layout.gaugeH)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(fill.accessibilityLabel)
    }
}

/// The ring in a sidebar row, from 60 %: 14 pt, a 2.5 pt stroke on a
/// `fill-2` track. Part of the row's label, never its own element.
struct ContextRing: View {
    let fill: ContextFill
    /// Whether Differentiate Without Color adds the percentage as text.
    var showsPercent = true
    @Environment(\.accessibilityDifferentiateWithoutColor) private var noColor

    var body: some View {
        HStack(spacing: 4) {
            ZStack {
                Circle().stroke(Palette.fill2, lineWidth: Layout.ringStroke)
                Circle().trim(from: 0, to: fill.fraction)
                    .stroke(fill.color, style: StrokeStyle(lineWidth: Layout.ringStroke, lineCap: .round))
                    .rotationEffect(.degrees(-90))
            }
            .padding(1.75)
            .frame(width: Layout.ring, height: Layout.ring)
            // Differentiate Without Color: the percentage as text.
            if noColor, showsPercent { Text(verbatim: fill.percentText).font(.style(.meta)).foregroundStyle(Palette.dim) }
        }
        .accessibilityHidden(true)
    }
}

/// The rate-limit clock that replaces the ring: the same track, two hands.
struct RateLimitClock: View {
    /// The reset (unix seconds): the ring then counts down the last hour
    /// to it; 0: a plain clock.
    var resetsAt: Int = 0

    var body: some View {
        ZStack {
            Circle().stroke(Palette.fill2, lineWidth: Layout.ringStroke)
                .padding(1.75)
            if resetsAt > 0 {
                let left = max(0, Double(resetsAt) - AppClock.now.timeIntervalSince1970)
                Circle().trim(from: 0, to: min(1, left / 3600))
                    .stroke(Palette.dim, style: StrokeStyle(lineWidth: Layout.ringStroke, lineCap: .round))
                    .rotationEffect(.degrees(-90))
                    .padding(1.75)
            }
            Canvas { ctx, size in
                let k = size.width / 16
                var p = Path()
                p.move(to: CGPoint(x: 8 * k, y: 4.5 * k))
                p.addLine(to: CGPoint(x: 8 * k, y: 8 * k))
                p.addLine(to: CGPoint(x: 10.2 * k, y: 9.4 * k))
                ctx.stroke(p, with: .color(Palette.dim), style: StrokeStyle(lineWidth: 1.4 * k, lineCap: .round, lineJoin: .round))
            }
        }
        .frame(width: Layout.ring, height: Layout.ring)
        .accessibilityHidden(true)
    }
}

/// Context at a Board card's foot: 2 pt, full width = fill, from 60 %.
struct ContextHairline: View {
    let fill: ContextFill

    var body: some View {
        GeometryReader { g in
            Rectangle().fill(fill.color).frame(width: g.size.width * fill.fraction, height: Layout.cardHairline)
        }
        .frame(height: Layout.cardHairline)
        .accessibilityHidden(true)
    }
}
