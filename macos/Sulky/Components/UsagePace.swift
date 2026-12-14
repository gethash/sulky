import Charts
import SulkyKit
import SwiftUI

/// The plan limits of one account in the menu bar extra (UsagePace): the
/// account with the reading's age, then every limit – the main one's
/// windows, a group beside them named in its key (“Week · Opus”), or, for
/// an account whose windows all sit in groups (Antigravity CLI), a
/// sub-head per group (“Gemini Models”) – each window shortest first as a
/// key–value row with a 6 pt meter and the pace tick, the pace line; “not
/// near the limit” rows without a meter while the harness names no share;
/// the sessions paused by the limit.
struct PlanSection: View {
    let account: PlanAccount
    /// Sessions that wait for the reset: “rss-fix · resumes 14:20”.
    var paused: [InboxEntry] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack {
                Text(verbatim: account.name).font(.style(.section)).foregroundStyle(Palette.ink)
                Spacer()
                Text(verbatim: account.newest.map(account.source) ?? "").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .padding(.bottom, 1)
            .accessibilityElement(children: .combine)
            ForEach(Array(account.plan.groups.enumerated()), id: \.element.id) { i, group in
                if account.subheads {
                    Text(verbatim: group.name).font(.style(.section)).foregroundStyle(Palette.dim)
                        .padding(.top, i > 0 ? 4 : 0)
                        .accessibilityAddTraits(.isHeader)
                }
                ForEach(account.windows(of: group), id: \.key) { w in
                    window(w, key: account.subheads ? w.windowName : w.name, first: i == 0 && w.rank == 0)
                }
            }
            if account.quiet {
                // Only Claude Code leaves the share out below its warning
                // level; another harness that names none simply did not.
                Group {
                    if account.harness == "claude" {
                        Text("\(account.name) names the share only near a limit.", comment: "Menu bar: plan windows without a share")
                    } else {
                        Text("No share reported.", comment: "Menu bar: plan windows of a harness that named no share")
                    }
                }
                .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            if let p = pausedLine {
                row(String(localized: "Paused by the limit", comment: "Menu bar: sessions waiting for the plan's reset"), p)
            }
        }
        .font(.style(.body))
    }

    /// One window: its row, and with a share its meter and pace line.
    private func window(_ w: PlanPace, key: String, first: Bool) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            row(key, w.value)
            if let used = w.used ?? (w.limitReached ? 1 : nil) {
                PlanMeter(used: used, even: w.even, week: w.rank > 0 || (w.length ?? 0) > 5 * 3600)
                if let line = w.paceLine {
                    Text(verbatim: line).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .padding(.top, first || account.subheads ? 0 : 4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: [w.name, w.value, w.paceLine].compactMap { $0 }.joined(separator: ", ")))
    }

    /// The value wraps to a second line rather than losing its end: the
    /// reset time is what the row exists to say (German).
    private func row(_ key: String, _ value: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(verbatim: key).foregroundStyle(Palette.dim).lineLimit(1).fixedSize()
            Spacer(minLength: 10)
            Text(verbatim: value).foregroundStyle(Palette.ink).monospacedDigit()
                .multilineTextAlignment(.trailing)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(minHeight: 20)
    }

    private var pausedLine: String? {
        let waiting = paused.filter { $0.state == SessionState.rateLimited && $0.harness == account.harness }
        guard let first = waiting.first else { return nil }
        let names = waiting.map { shortName($0.workspace) }.formatted(.list(type: .and))
        guard first.rateLimitResetsAt > 0 else { return names }
        return String(localized: "\(names) · resumes \(clockTime(unixSeconds: first.rateLimitResetsAt))", comment: "Menu bar: paused sessions and when they go on")
    }
}

/// A 6 pt meter with the pace tick where even use would be now (`mx-meter`):
/// the 5-hour window in `ink`, the week in `dim`.
struct PlanMeter: View {
    let used: Double
    let even: Double?
    var week = false

    var body: some View {
        GeometryReader { geo in
            // The capsules keep their 6 pt; the 12 pt tick is an overlay
            // reaching beyond them, so it cannot stretch the bar.
            ZStack(alignment: .leading) {
                Capsule().fill(Palette.fill2)
                Capsule().fill(week ? Palette.dim : Palette.ink).frame(width: max(0, geo.size.width * min(1, used)))
            }
            .frame(width: geo.size.width, height: 6)
            .overlay(alignment: .leading) {
                if let even {
                    RoundedRectangle(cornerRadius: 1).fill(Palette.contextTick)
                        .frame(width: 1.5, height: 12)
                        .offset(x: geo.size.width * even - 0.75)
                }
            }
        }
        .frame(height: 6)
        .padding(.vertical, 3)
        .accessibilityHidden(true)
    }
}

/// A plan window's pace chart in the Usage window: the reports
/// of the current period as a line ending in “now”, even use as a dashed
/// diagonal named “even use”, a dotted projection to the time it runs out
/// when ahead; the window's start and reset on the axis, no 100 % rule.
/// While the harness names no share the chart keeps its axis and the
/// even-use line without a curve.
struct PaceChart: View {
    let pace: PlanPace
    /// The account's name: the chart's VoiceOver label starts with it. The
    /// head leaves it to the account's row.
    var account: String?
    /// The model group, named first in an account whose windows all sit in
    /// groups (`UsageAccounts.groupFirst`): “Gemini Models · Week · 87%”.
    var group: String?

    /// The usage chart scales with the available content width.
    static let chartHeight: CGFloat = 120

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(spacing: Space.s2) {
                Text(verbatim: head).font(.style(.section)).foregroundStyle(Palette.ink)
                Spacer(minLength: Space.s2)
                if let reset = pace.reset {
                    Text("resets \(pace.time(reset))", comment: "Usage window: a plan window's reset").font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            PaceSpark(pace: pace, detailed: true)
                .frame(height: Self.chartHeight)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: [account, group, window, pace.value, pace.sentence].compactMap { $0 }.joined(separator: ", ")))
                .accessibilityIdentifier("usage.chart")
            Text(verbatim: pace.sentence).font(.style(.body)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    /// “5-hour window · 62 %”, “Week · Opus · 44 %”, “Gemini Models · Week ·
    /// 87 %”.
    var head: String {
        [group, window, pace.used.map(PlanPace.percent)].compactMap { $0 }.joined(separator: " · ")
    }

    /// The window's name; after its group without the group's name again
    /// (“Week”, not “Week · Gemini Models”).
    var window: String {
        guard group != nil else { return pace.name }
        var bare = pace.window
        bare.limit = ""
        bare.limitName = ""
        return PlanPace(bare, now: pace.now).name
    }
}

/// The pace chart itself (UsagePace): used so far as a line in `ink`, even
/// use as a dashed `faint` diagonal, a dotted projection to where it runs
/// out when ahead, a point at the latest reading. Small at the sidebar's
/// foot (96 × 16 compact, 248 × 40 expanded), without words or axis;
/// `detailed` in the Usage window, with “even use”, “now”, the run-out
/// time and the window's start and reset on the axis.
struct PaceSpark: View {
    let pace: PlanPace
    /// The foot's sizes; nil takes what the parent gives (the Usage window).
    var size: CGSize?
    var detailed = false

    private struct Point: Identifiable {
        let date: Date
        let share: Double
        var id: Date { date }
    }

    private var points: [Point] {
        guard !pace.outdated else { return [] }
        let readings = pace.window.readings.map { Point(date: Date(timeIntervalSince1970: TimeInterval($0.ts) / 1000), share: $0.utilization) }
        if readings.isEmpty, let used = pace.used { return [Point(date: pace.reportedAt, share: used)] }
        return readings
    }

    var body: some View {
        marks().frame(width: size?.width, height: size?.height)
    }

    /// The words' sizes at the `meta` style, for `PaceLabels`.
    private static func textSize(_ text: String) -> CGSize {
        let font = NSFont.systemFont(ofSize: TypeStyle.meta.size)
        let w = (text as NSString).size(withAttributes: [.font: font]).width
        return CGSize(width: ceil(w), height: CGFloat(TypeStyle.meta.lineHeight))
    }

    /// Where the detailed chart's words go: clear of its lines and of each
    /// other, in the plot area the chart reports.
    private func placement(plot size: CGSize, start: Date, reset: Date) -> PaceLabels.Placement {
        let length = max(1, reset.timeIntervalSince(start))
        func x(_ d: Date) -> Double { min(1, max(0, d.timeIntervalSince(start) / length)) }
        let runsOut = points.isEmpty ? nil : runsOutDate
        let last = points.last
        let input = PaceLabels.Input(
            plot: size, yMax: PaceLabels.yMax(runsOut: runsOutDate != nil),
            nowShare: last?.share, nowX: last.map { x($0.date) } ?? 0, curve: points.map { CGPoint(x: x($0.date), y: $0.share) },
            runsOutX: runsOut.map(x),
            evenSize: Self.textSize(String(localized: "even use", comment: "Usage window: the pace chart's dashed diagonal")),
            nowSize: Self.textSize(String(localized: "now", comment: "Usage window: the pace chart's latest reading")),
            runOutSize: Self.textSize("~" + (runsOut.map(pace.time) ?? "")))
        return PaceLabels.place(input)
    }

    private var runsOutDate: Date? {
        if case .ahead(_, let date, _)? = pace.pace { return date }
        return nil
    }

    /// The detailed chart's words, each in the box `PaceLabels` gave it.
    /// They are drawn over the chart rather than as its annotations, whose
    /// own placement and overflow shifts would move them off the boxes the
    /// layout kept clear of the lines and of each other.
    @ViewBuilder private func words(plot: CGRect, start: Date, reset: Date) -> some View {
        let place = placement(plot: plot.size, start: start, reset: reset)
        ZStack(alignment: .topLeading) {
            if place.evenBox != .zero {
                word(Text("even use", comment: "Usage window: the pace chart's dashed diagonal"), Palette.dim, place.evenBox, plot)
            }
            if let box = place.nowBox {
                word(Text("now", comment: "Usage window: the pace chart's latest reading"), Palette.ink, box, plot)
            }
            if let box = place.runOutBox, let runsOut = runsOutDate {
                // Where the projection runs out: “~15:10”, above its end.
                word(Text(verbatim: "~" + pace.time(runsOut)), Palette.dim, box, plot)
            }
        }
        .allowsHitTesting(false)
    }

    private func word(_ text: Text, _ color: Color, _ box: CGRect, _ plot: CGRect) -> some View {
        text.font(.style(.meta)).foregroundStyle(color)
            .fixedSize()
            .position(x: plot.minX + box.midX, y: plot.minY + box.midY)
    }

    @ViewBuilder private func marks() -> some View {
        if let start = pace.start, let reset = pace.reset {
            let chart = Chart {
                ForEach([Point(date: start, share: 0), Point(date: reset, share: 1)]) { p in
                    LineMark(x: .value("time", p.date), y: .value("share", p.share), series: .value("line", "even"))
                        .foregroundStyle(Palette.faint)
                        .lineStyle(StrokeStyle(lineWidth: 1, dash: detailed ? [4, 4] : [2, 2]))
                }
                ForEach(points) { p in
                    LineMark(x: .value("time", p.date), y: .value("share", p.share), series: .value("line", "used"))
                        .foregroundStyle(Palette.ink)
                        .lineStyle(detailed ? StrokeStyle(lineWidth: 2) : StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round))
                }
                if let last = points.last {
                    if case .ahead(_, let runsOut, _)? = pace.pace {
                        ForEach([last, Point(date: runsOut, share: 1)]) { p in
                            LineMark(x: .value("time", p.date), y: .value("share", p.share), series: .value("line", "projection"))
                                .foregroundStyle(Palette.ink)
                                .lineStyle(detailed ? StrokeStyle(lineWidth: 1.5, dash: [2, 4]) : StrokeStyle(lineWidth: 1.2, lineCap: .round, dash: [1.5, 3]))
                        }
                    }
                    if detailed {
                        PointMark(x: .value("time", last.date), y: .value("share", last.share))
                            .foregroundStyle(Palette.ink)
                            .symbolSize(40)
                    } else {
                        // A 4.4 pt point (6 pt expanded), as the boards draw it.
                        PointMark(x: .value("time", last.date), y: .value("share", last.share))
                            .foregroundStyle(Palette.ink)
                            .symbolSize(sparkDot)
                    }
                }
            }
            .chartXScale(domain: start...reset)
            .chartYAxis(.hidden)
            .chartLegend(.hidden)
            if detailed {
                chart
                    .chartYScale(domain: 0...PaceLabels.yMax(runsOut: runsOutDate != nil))
                    .chartXAxis {
                        AxisMarks(values: [start, reset]) { value in
                            AxisValueLabel(anchor: value.index == 0 ? .topLeading : .topTrailing) {
                                if let d = value.as(Date.self) { Text(verbatim: pace.time(d)).font(.style(.meta)).foregroundStyle(Palette.dim) }
                            }
                        }
                    }
                    .chartOverlay { proxy in
                        GeometryReader { geo in
                            if let frame = proxy.plotFrame {
                                words(plot: geo[frame], start: start, reset: reset)
                            }
                        }
                    }
            } else {
                chart
                    .chartYScale(domain: 0...1)
                    .chartXAxis(.hidden)
                    .accessibilityHidden(true)
            }
        } else {
            Color.clear
        }
    }

    /// The point's area: 2.2 pt radius in the 16 pt chart, 3 pt in taller ones.
    private var sparkDot: CGFloat { (size?.height ?? 40) <= 16 ? 15 : 28 }
}
