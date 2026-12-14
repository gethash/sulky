import Accessibility
import SulkyKit
import SwiftUI

/// The Subagents popover's two views: the tree as a list, or
/// one turn over time. `L` switches; the last choice stays.
enum SubagentsView: String, CaseIterable {
    case list, timeline

    /// The `@AppStorage` key of the choice.
    static let key = "subagentsView"

    var other: SubagentsView { self == .list ? .timeline : .list }

    var title: String {
        switch self {
        case .list: String(localized: "List", comment: "Subagents popover: the view as a tree (capsule List | Timeline)")
        case .timeline: String(localized: "Timeline", comment: "Subagents popover: the view as one turn over time (capsule List | Timeline)")
        }
    }

    /// The stored choice; the list when nothing or something unknown is stored.
    static func stored(_ defaults: UserDefaults = .standard) -> SubagentsView {
        defaults.string(forKey: key).flatMap(SubagentsView.init(rawValue:)) ?? .list
    }

    /// Flips the stored choice (`L`, the command palette).
    static func toggleStored(_ defaults: UserDefaults = .standard) {
        defaults.set(stored(defaults).other.rawValue, forKey: key)
    }
}

/// A turn the timeline can show: one of the loaded transcript's, with its
/// number in the session when the history knows it.
struct TimelineTurnChoice: Equatable, Identifiable {
    var turn: TimelineTurn
    var number: Int?
    var id: Int { turn.startMs }
    var running: Bool { turn.endMs == nil }
}

/// The timeline's words (SubagentTimeline README): the label column's
/// times, the head, the turn menu and what VoiceOver says per row.
enum SubagentTimelineWords {
    /// “2m 10s”, “40s”, “1h 3m”: two units at most.
    static func duration(_ seconds: Double) -> String {
        let s = Duration.seconds(max(0, Int(seconds.rounded(.down)))).formatted(
            .units(allowed: [.hours, .minutes, .seconds], width: .narrow, maximumUnitCount: 2))
        guard Locale.current.language.languageCode == .german else { return s }
        return s.replacingOccurrences(of: #"(\d)(\p{L})"#, with: "$1\u{202F}$2", options: .regularExpression)
    }

    /// “turn 4”; nil without a number.
    static func turn(_ number: Int?) -> String? {
        number.map { String(localized: "turn \($0)", comment: "Subagent timeline: the turn it shows, e.g. “turn 4”") }
    }

    /// The head's meta: “turn 4 · 2m 48s so far”, “turn 3 · 4m 12s”.
    static func head(_ choice: TimelineTurnChoice, duration: Double) -> String {
        let d = self.duration(duration)
        let time = choice.running ? String(localized: "\(d) so far", comment: "Subagent timeline: how long the running turn has run, e.g. “2m 48s so far”") : d
        return [turn(choice.number), time].compactMap { $0 }.joined(separator: " · ")
    }

    /// The label column's time: the agent's turn, else how long it ran
    /// (“2m 10s”), “quiet 1m 52s” once it went quiet, “failed · 21s”,
    /// “cancelled · 8s”.
    static func time(_ r: TimelineRow, duration: Double, number: Int?) -> String {
        if r.id.isEmpty { return turn(number) ?? "" }
        if let q = r.quietFrom {
            return String(localized: "quiet \(self.duration(duration - q))", comment: "Subagent timeline: a running subagent with no entry for a while, e.g. “quiet 1m 52s”")
        }
        let d = self.duration(r.ran(turnDuration: duration))
        switch r.status {
        case SubagentStatus.failed: return SubagentWords.state(r.status, d)
        case SubagentStatus.cancelled: return SubagentWords.state(r.status, d)
        default: return d
        }
    }

    /// “Agent” for the agent's own row, else the task.
    static func name(_ r: TimelineRow) -> String {
        if r.id.isEmpty { return String(localized: "Agent", comment: "Subagent timeline: the agent's own row, first") }
        return r.task.isEmpty ? String(localized: "Subagent", comment: "Subagent without a task") : r.task
    }

    /// A row for VoiceOver: “Find every caller of lineTax(), waits for
    /// you, started at 0:14, running 2 minutes 10 seconds, 4 calls,
    /// waits since 2:26”.
    static func spoken(_ r: TimelineRow, duration: Double, number: Int?) -> String {
        let spelled = Duration.seconds(max(0, Int(r.ran(turnDuration: duration).rounded(.down))))
            .formatted(.units(allowed: [.hours, .minutes, .seconds], width: .wide, maximumUnitCount: 2)).replacingOccurrences(of: ",", with: "")
        var parts = [name(r)]
        if r.id.isEmpty {
            parts.append(turn(number) ?? "")
        } else {
            parts.append(SubagentWords.status(r.status))
            parts.append(String(localized: "started at \(TimelineLayout.label(r.start))", comment: "Subagent timeline for VoiceOver: when it started in the turn, e.g. “started at 0:14”"))
        }
        parts.append(r.ended ? String(localized: "took \(spelled)", comment: "Subagent timeline for VoiceOver: how long it ran, e.g. “took 1 minute 5 seconds”")
                             : String(localized: "running \(spelled)", comment: "Subagent timeline for VoiceOver: how long it has run, e.g. “running 2 minutes 10 seconds”"))
        parts.append(r.ticks.count == 1 ? String(localized: "1 call", comment: "Subagent timeline for VoiceOver: one tool call")
                                        : String(localized: "\(r.ticks.count) calls", comment: "Subagent timeline for VoiceOver: tool calls"))
        if r.status == SubagentStatus.waits, let ask = r.asks.last {
            parts.append(String(localized: "waits since \(TimelineLayout.label(ask))", comment: "Subagent timeline for VoiceOver: where in the turn it asked, e.g. “waits since 2:26”"))
        }
        if let q = r.quietFrom {
            parts.append(String(localized: "quiet since \(TimelineLayout.label(q))", comment: "Subagent timeline for VoiceOver: no entry since then, e.g. “quiet since 0:38”"))
        }
        return parts.filter { !$0.isEmpty }.joined(separator: ", ")
    }

    /// The turns the menu offers, newest first: the last turn always,
    /// earlier ones only when a subagent worked in them. Numbers come from
    /// the session's finished turns (`turnFacts`, by the turn end's seq);
    /// the running one is the next.
    static func choices(subagents: [Subagent], entries: [Entry], numbers: [Int: Int], finished: Int) -> [TimelineTurnChoice] {
        let turns = TimelineLayout.turns(entries)
        return turns.enumerated().compactMap { i, t -> TimelineTurnChoice? in
            let last = i == turns.count - 1
            if !last {
                let l = TimelineLayout.make(subagents: subagents, entries: entries, turnStartMs: t.startMs, turnEndMs: t.endMs, nowMs: t.endMs ?? t.startMs)
                if l.rows.count < 2 { return nil }
            }
            let number = t.endSeq.flatMap { numbers[$0] } ?? (t.endMs == nil && last ? finished + 1 : nil)
            return TimelineTurnChoice(turn: t, number: number)
        }
        .reversed()
    }
}

/// One turn over time (SubagentTimeline): the agent's row, then
/// a row per subagent in the tree's order, a bar from its start to its end
/// on an axis from 0:00 to now, ticks for its calls, a diamond where it
/// waits for you, a dashed line once it is quiet. A label column at the
/// left, a `Canvas` drawn from `TimelineLayout` beside it; the Canvas is
/// hidden from VoiceOver, each row speaks for itself.
struct SubagentTimeline: View {
    let layout: TimelineLayout
    let number: Int?
    let running: Bool
    /// The whole width, label column included.
    let width: CGFloat
    @Binding var selected: String?
    /// A row (or a tick on it, with the entry's seq) was clicked.
    var open: (String, Int?) -> Void = { _, _ in }
    /// The tick under the pointer; the gallery passes one.
    @State var hover: Hover? = nil

    struct Hover: Equatable {
        var row: Int
        var seq: Int
    }

    static let labelW: CGFloat = 250
    static let rowH: CGFloat = 28
    static let axisH: CGFloat = 24
    /// Room at the plot's ends for the 0:00 and “now” labels.
    static let lead: CGFloat = 16
    static let trail: CGFloat = 18

    private var canvasW: CGFloat { max(80, width - Self.labelW) }
    private var plotW: Double { Double(canvasW - Self.lead - Self.trail) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear.frame(height: Self.axisH)
            ForEach(Array(layout.rows.enumerated()), id: \.element.id) { i, r in row(i, r) }
        }
        .frame(width: width, alignment: .leading)
        .overlay(alignment: .topLeading) {
            chart
                .frame(width: canvasW, height: Self.axisH + Self.rowH * CGFloat(layout.rows.count))
                .offset(x: Self.labelW)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
        .overlay(alignment: .topLeading) { tooltip.allowsHitTesting(false) }
        .accessibilityElement(children: .contain)
        .accessibilityChartDescriptor(TimelineChart(layout: layout, number: number))
    }

    // MARK: Rows

    private func row(_ i: Int, _ r: TimelineRow) -> some View {
        let on = selected == r.id
        return HStack(spacing: 0) {
            label(r).frame(width: Self.labelW, alignment: .leading)
            Color.clear
                .frame(width: canvasW)
                .contentShape(Rectangle())
                .onContinuousHover(coordinateSpace: .local) { phase in
                    switch phase {
                    case .active(let p):
                        let hit = layout.hit(x: Double(p.x - Self.lead), row: i, width: plotW)
                        hover = hit?.seq.map { Hover(row: i, seq: $0) }
                    case .ended:
                        if hover?.row == i { hover = nil }
                    }
                }
        }
        .frame(height: Self.rowH)
        // `fill-1`, not the list's `fill-2`: the bars are `fill-2`.
        .background(on ? Palette.fill1 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .contentShape(Rectangle())
        .onTapGesture(coordinateSpace: .local) { p in
            selected = r.id
            let seq = p.x >= Self.labelW ? layout.hit(x: Double(p.x - Self.labelW - Self.lead), row: i, width: plotW)?.seq : nil
            open(r.id, seq)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: SubagentTimelineWords.spoken(r, duration: layout.duration, number: number)))
        .accessibilityAddTraits(on ? [.isSelected, .isButton] : .isButton)
        .accessibilityAction { open(r.id, nil) }
        .accessibilityAction(named: Text("Open", comment: "Subagent timeline for VoiceOver: open the row's subagent in its lane")) { open(r.id, nil) }
    }

    @ViewBuilder private func label(_ r: TimelineRow) -> some View {
        HStack(spacing: 8) {
            if r.id.isEmpty {
                Text(verbatim: SubagentTimelineWords.name(r)).font(.style(.bodyMedium))
                    .frame(maxWidth: .infinity, alignment: .leading)
            } else {
                let (color, hollow) = SubagentWords.dot(r.status)
                HStack(spacing: 8) {
                    Dot(color: color, size: Layout.dot, hollow: hollow).frame(width: 7)
                    Text(verbatim: SubagentTimelineWords.name(r)).lineLimit(1).truncationMode(.tail)
                }
                .padding(.leading, CGFloat(max(0, min(r.depth, 4) - 1)) * 16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            Text(verbatim: SubagentTimelineWords.time(r, duration: layout.duration, number: number))
                .font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
                .lineLimit(1).fixedSize()
        }
        .padding(.horizontal, Space.s2)
    }

    // MARK: Chart

    private var chart: some View {
        Canvas { ctx, size in
            let lead = Double(Self.lead), w = plotW
            func x(_ t: Double) -> Double { lead + layout.x(t, width: w) }
            let top = Double(Self.axisH) - 4
            let nowT: Double? = running ? layout.duration : nil

            // The axis: labels, a hairline under them, grid lines.
            var rule = Path()
            rule.move(to: CGPoint(x: 0, y: top))
            rule.addLine(to: CGPoint(x: size.width, y: top))
            ctx.stroke(rule, with: .color(Palette.line), lineWidth: 0.5)
            for t in layout.axis(width: w) {
                var grid = Path()
                grid.move(to: CGPoint(x: x(t), y: top))
                grid.addLine(to: CGPoint(x: x(t), y: size.height))
                ctx.stroke(grid, with: .color(Palette.line), lineWidth: 0.5)
                if !layout.hidesLabel(t, nowAt: nowT, width: w) {
                    ctx.draw(Text(verbatim: TimelineLayout.label(t)).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit(),
                             at: CGPoint(x: x(t), y: top - 9), anchor: .center)
                }
            }

            for (i, r) in layout.rows.enumerated() {
                let mid = Double(Self.axisH) + Double(Self.rowH) * (Double(i) + 0.5)
                drawRow(r, mid: mid, x: x, ctx: ctx)
            }

            if let nowT {
                var now = Path()
                now.move(to: CGPoint(x: x(nowT), y: top - 4))
                now.addLine(to: CGPoint(x: x(nowT), y: size.height))
                ctx.stroke(now, with: .color(Palette.ink), lineWidth: 1)
                ctx.draw(Text("now", comment: "Subagent timeline: the label of the now line").font(.style(.meta)).foregroundStyle(Palette.ink),
                         at: CGPoint(x: x(nowT), y: top - 11), anchor: .center)
            }
        }
    }

    private func drawRow(_ r: TimelineRow, mid: Double, x: (Double) -> Double, ctx: GraphicsContext) {
        let agent = r.id.isEmpty
        let from = x(r.start)
        // A quiet one's bar ends where it went quiet; the dashed line goes on.
        let to = max(from + 6, x(r.quietFrom ?? r.end ?? layout.duration))
        let bar = Path(roundedRect: CGRect(x: from, y: mid - 3, width: to - from, height: 6), cornerRadius: 3)
        let fill = agent ? Palette.lineStrong : Palette.fill2
        // A running one fades out at the now line.
        if r.end == nil, r.quietFrom == nil, running {
            let fade = max(0, (to - from - 40) / (to - from))
            func shade(_ c: Color) -> GraphicsContext.Shading {
                .linearGradient(Gradient(stops: [.init(color: c, location: 0), .init(color: c, location: fade), .init(color: c.opacity(0), location: 1)]),
                                startPoint: CGPoint(x: from, y: mid), endPoint: CGPoint(x: to, y: mid))
            }
            ctx.fill(bar, with: shade(fill))
            if !agent { ctx.stroke(bar, with: shade(Palette.lineStrong), lineWidth: 0.5) }
        } else {
            ctx.fill(bar, with: .color(fill))
            if !agent { ctx.stroke(bar, with: .color(Palette.lineStrong), lineWidth: 0.5) }
        }
        if let q = r.quietFrom {
            var dash = Path()
            dash.move(to: CGPoint(x: x(q), y: mid))
            dash.addLine(to: CGPoint(x: x(layout.duration), y: mid))
            ctx.stroke(dash, with: .color(Palette.faint), style: StrokeStyle(lineWidth: 1, dash: [3, 3]))
        }
        for t in r.ticks {
            let h: Double = t.edit ? 12 : 9
            ctx.fill(Path(CGRect(x: x(t.t) - 0.75, y: mid - h / 2, width: 1.5, height: h)), with: .color(t.edit ? Palette.ink : Palette.dim))
        }
        for a in r.asks {
            var d = Path()
            d.move(to: CGPoint(x: x(a), y: mid - 5))
            d.addLine(to: CGPoint(x: x(a) + 5, y: mid))
            d.addLine(to: CGPoint(x: x(a), y: mid + 5))
            d.addLine(to: CGPoint(x: x(a) - 5, y: mid))
            d.closeSubpath()
            ctx.fill(d, with: .color(Palette.stateApproval))
        }
        if r.ended, !agent {
            let end = CGRect(x: x(r.end ?? layout.duration) - 2.5, y: mid + 3, width: 5, height: 5)
            if r.failed {
                ctx.fill(Path(ellipseIn: end), with: .color(Palette.red))
            } else {
                ctx.stroke(Path(ellipseIn: end.insetBy(dx: 0.5, dy: 0.5)), with: .color(Palette.dim), lineWidth: 1)
            }
        }
    }

    // MARK: Tooltip

    @ViewBuilder private var tooltip: some View {
        if let hover, layout.rows.indices.contains(hover.row),
           let tick = layout.rows[hover.row].ticks.first(where: { $0.seq == hover.seq }) {
            let agent = layout.rows[hover.row].id.isEmpty
            let (verb, rest) = Self.split(tick.text)
            let tipH: CGFloat = 42
            let rowTop = Self.axisH + Self.rowH * CGFloat(hover.row)
            // Above the row, as the board has it; below the first rows.
            let y = rowTop - tipH - 2 >= Self.axisH ? rowTop - tipH + 4 : rowTop + Self.rowH - 2
            let x = min(Self.labelW + Self.lead + CGFloat(layout.x(tick.t, width: plotW)) - 12, width - 280)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    Text(verbatim: verb)
                    if !rest.isEmpty { Text(verbatim: rest).font(.system(size: 11, design: .monospaced)) }
                }
                .font(.style(.meta)).foregroundStyle(Palette.ink).lineLimit(1)
                Text(verbatim: TimelineLayout.label(tick.t) + " · " + (agent
                    ? String(localized: "click shows this step in the transcript", comment: "Subagent timeline: tooltip of a tick on the agent's row")
                    : String(localized: "click opens the lane at this step", comment: "Subagent timeline: tooltip of a tick on a subagent's row")))
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .frame(maxWidth: 360, alignment: .leading)
            .fixedSize()
            .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.row))
            .overlay(RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.line, lineWidth: 0.5))
            .shadow(color: .black.opacity(0.12), radius: 8, y: 2)
            .offset(x: max(0, x), y: y)
        }
    }

    /// “Read src/cart/line.ts” → (“Read”, “src/cart/line.ts”): the call's
    /// argument in the code face.
    static func split(_ text: String) -> (String, String) {
        guard let sp = text.firstIndex(of: " ") else { return (text, "") }
        return (String(text[..<sp]), String(text[text.index(after: sp)...]).trimmingCharacters(in: .whitespaces))
    }
}

/// The timeline for VoiceOver's Audio Graph: how long each row ran, in
/// the rows' order.
/// The words are made on the main actor (`init`); the descriptor only
/// puts them together, wherever the system asks for it.
nonisolated private struct TimelineChart: AXChartDescriptorRepresentable {
    let names: [String]
    let values: [Double]
    let spoken: [String]
    let duration: Double
    let grid: [Double]
    let words: (x: String, y: String, series: String, title: String)

    @MainActor init(layout: TimelineLayout, number: Int?) {
        // Category names must be unique: a task can repeat.
        names = layout.rows.enumerated().map { i, r in "\(i + 1). \(SubagentTimelineWords.name(r))" }
        values = layout.rows.map { ($0.end ?? layout.duration) - $0.start }
        spoken = layout.rows.map { SubagentTimelineWords.spoken($0, duration: layout.duration, number: number) }
        duration = max(1, layout.duration)
        grid = layout.axis(width: 600)
        words = (String(localized: "Agent and subagents", comment: "Subagent timeline for VoiceOver's chart: the axis of its rows"),
                 String(localized: "Seconds running", comment: "Subagent timeline for VoiceOver's chart: the axis of how long each row ran"),
                 String(localized: "Time running", comment: "Subagent timeline for VoiceOver's chart: its one series"),
                 String(localized: "Subagents over the turn", comment: "Subagent timeline for VoiceOver's chart: its title"))
    }

    func makeChartDescriptor() -> AXChartDescriptor {
        let x = AXCategoricalDataAxisDescriptor(title: words.x, categoryOrder: names)
        let y = AXNumericDataAxisDescriptor(title: words.y, range: 0...duration, gridlinePositions: grid) { TimelineLayout.label($0) }
        let points = names.indices.map { i in
            AXDataPoint(x: names[i], y: values[i], additionalValues: [], label: spoken[i])
        }
        let series = AXDataSeriesDescriptor(name: words.series, isContinuous: false, dataPoints: points)
        return AXChartDescriptor(title: words.title, summary: nil, xAxis: x, yAxis: y, additionalAxes: [], series: [series])
    }
}

/// The popover's switch: a small segmented capsule as the inbox's splits
/// draw it (`fill-2`, the chosen one on `raised`).
struct SubagentsViewCapsule: View {
    let view: SubagentsView
    var pick: (SubagentsView) -> Void

    var body: some View {
        HStack(spacing: 2) {
            ForEach(SubagentsView.allCases, id: \.self) { v in
                let on = v == view
                Button { pick(v) } label: {
                    Text(verbatim: v.title)
                        .font(.style(.meta))
                        .foregroundStyle(on ? Palette.ink : Palette.dim)
                        .lineLimit(1)
                        .fixedSize()
                        .padding(.horizontal, 8)
                        .frame(height: 20)
                        .background(on ? Palette.raised : .clear, in: Capsule())
                        .shadow(color: .black.opacity(on ? 0.08 : 0), radius: 1, y: 0.5)
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
                .accessibilityIdentifier("subagents.view.\(v.rawValue)")
            }
        }
        .padding(2)
        .background(Palette.fill2, in: Capsule())
        .help(Text(verbatim: String(localized: "List or Timeline", comment: "Subagents popover: tooltip of the capsule List | Timeline") + " (L)"))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Subagents view", comment: "Subagents popover for VoiceOver: the capsule List | Timeline"))
    }
}
