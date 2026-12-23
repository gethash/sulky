import AppKit
import SulkyKit
import SwiftUI

// The outline (board 316): a rail of ticks at the trailing edge of the chat
// column and a panel that lists what each tick stands for. TranscriptOutline
// in SulkyKit decides which turn is in view, the dots and the ticks that fit;
// this draws them and runs the panel's life (the pointer's rest, the grace,
// the closing rules, the keyboard list).

/// Where a click or ↩ on the outline goes.
enum OutlineTarget: Equatable, Sendable {
    /// A turn (or, in the plan window, a heading) by its place in the list.
    case item(Int)
    /// A heading of a turn: its place among the turn's headings.
    case heading(item: Int, heading: Int)
}

/// One row of the panel, worded.
struct OutlineRowModel: Identifiable, Equatable {
    struct Turn: Equatable {
        var title: String
        /// The agent started this turn itself: no prompt of yours, the title in `dim`.
        var quiet: Bool
        /// “from Plan the checkout rework”, in `ink` at the end of the facts line.
        var from: String?
        /// “Turn 4 · 14:02 · 1m 40s · 2 files”: number and start time lead.
        var facts: String
        var dot: TranscriptOutline.Dot?
        /// The whole prompt and when it went out.
        var tooltip: String
    }

    enum Kind: Equatable {
        case turn(Turn)
        case heading(level: Int, text: String)
        case more(Int)
    }

    var id: String
    var kind: Kind
    var target: OutlineTarget?
    /// The turn (or heading) in view: the band and the long tick.
    var current = false
    /// What VoiceOver says.
    var spoken = ""

    var selectable: Bool { target != nil }

    /// The rail's tick this row stands for: a turn's (or, in the plan window,
    /// a heading's); a transcript heading has none.
    var railItem: Int? { if case .item(let i)? = target { i } else { nil } }
}

/// What the rail and its panel are made of.
struct OutlineSpec: Equatable {
    /// One tick per entry; the panel's rows stand for them.
    var dots: [TranscriptOutline.Dot?]
    var current: Int?
    var rows: [OutlineRowModel]
    /// The plan window's: headings only, no “Turn”.
    var plan = false
    /// VoiceOver for the rail: “Outline, turn 4 of 12”.
    var label: String
    var value: String

    var ticks: Int { dots.count }
    var currentRow: OutlineRowModel? { rows.first { $0.current } }
}

/// What the gallery shows without a pointer.
struct OutlineStage: Equatable {
    enum Open: Equatable {
        case none
        case hover(row: String?)
        case keyboard(row: String)
    }

    var open: Open
    var current: Int?
}

// MARK: - Words

enum OutlineWords {
    /// “1m 40s”, “38s”, “2m”: the turn end's narrow units.
    static func duration(_ seconds: Int, wide: Bool = false) -> String {
        Duration.seconds(seconds).formatted(.units(allowed: [.hours, .minutes, .seconds], width: wide ? .wide : .narrow))
    }

    /// The facts line of a turn: “1m 40s · 2 files”, “running 40s · 1 file”,
    /// “waits for you · 2m”, “1m 12s · failed”. A dot is never the only carrier.
    static func facts(_ f: TranscriptOutline.Facts, wide: Bool = false) -> String {
        var parts: [String] = []
        let time = f.seconds.map { duration($0, wide: wide) }
        switch f.state {
        case .done:
            if let time { parts.append(time) }
        case .failed:
            if let time { parts.append(time) }
            parts.append(String(localized: "failed", comment: "Outline: a turn that failed (facts line, VoiceOver)"))
        case .running:
            parts.append(time.map { String(localized: "running \($0)", comment: "Outline: the running turn and how long it has run, e.g. “running 40s”") }
                ?? String(localized: "running", comment: "Outline: the running turn"))
        case .waiting:
            parts.append(time.map { String(localized: "waits for you · \($0)", comment: "Outline: a turn that waits on you and for how long, e.g. “waits for you · 2m”") }
                ?? String(localized: "waits for you", comment: "Outline: a turn that waits on you"))
        }
        if f.files > 0 { parts.append(String(localized: "\(f.files) files", comment: "Inspector: number of changed files")) }
        return parts.joined(separator: " · ")
    }

    /// The panel's rows for these turns: each turn, then its headings (and
    /// “+n more”).
    static func rows(_ turns: [OutlineTurn], current: Int?, now: Int, title: (EntryFrom) -> String) -> [OutlineRowModel] {
        var out: [OutlineRowModel] = []
        for (i, t) in turns.enumerated() {
            let f = TranscriptOutline.facts(t, now: now)
            let label = String(localized: "Turn \(t.number)", comment: "Agent lens: an ended turn's section")
            let started = t.selfStarted && t.promptSeq == 0
            let name = started ? String(localized: "Started by the agent", comment: "Outline: a turn the agent began itself, no prompt of yours")
                : t.prompt.replacingOccurrences(of: "\n", with: " ")
            let from = t.from.map { String(localized: "from \(title($0))", comment: "Outline: a prompt another workspace's agent sent; the planner's title") }
            let at = t.startedAt > 0 ? clockTime(unixSeconds: t.startedAt / 1000) : ""
            let words = [label, at, facts(f)].filter { !$0.isEmpty }.joined(separator: " · ")
            let spoken = [label, name, from, facts(f, wide: true), i == current ? String(localized: "current", comment: "Outline for VoiceOver: the turn in view") : nil]
                .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ")
            out.append(OutlineRowModel(
                id: "t\(i)",
                kind: .turn(.init(title: name, quiet: started, from: from, facts: words, dot: TranscriptOutline.dot(t),
                                  tooltip: [at, t.prompt].filter { !$0.isEmpty }.joined(separator: " · "))),
                target: .item(i), current: i == current, spoken: spoken))
            for (j, h) in t.headings.enumerated() {
                out.append(OutlineRowModel(
                    id: "t\(i)h\(j)", kind: .heading(level: h.level, text: h.text), target: .heading(item: i, heading: j),
                    spoken: String(localized: "Heading level \(h.level), \(h.text)", comment: "Outline for VoiceOver: a heading of an agent's reply")))
            }
            if t.moreHeadings > 0 {
                out.append(OutlineRowModel(id: "t\(i)more", kind: .more(t.moreHeadings), target: nil, spoken: ""))
            }
        }
        return out
    }

    /// The plan window's rows: its headings, the one in view with the band.
    static func rows(_ headings: [PlanOutline.Heading], current: Int?) -> [OutlineRowModel] {
        headings.enumerated().map { i, h in
            OutlineRowModel(id: "p\(i)", kind: .heading(level: h.level, text: h.text), target: .item(i), current: i == current,
                            spoken: String(localized: "Heading level \(h.level), \(h.text)", comment: "Outline for VoiceOver: a heading of an agent's reply"))
        }
    }
}

// MARK: - State of the panel

/// The panel's life, as `HoverCard`'s: it opens after the pointer rests on
/// the rail for 0.5 s, a 250 ms grace covers the way from rail to panel, it
/// closes when the pointer leaves both, on a click elsewhere, on scrolling
/// the transcript, on Esc and when the window resigns key. ⇧⌘O opens the same
/// panel for the keyboard. It never opens by itself.
@Observable @MainActor final class OutlineState {
    /// The panel shows, for the pointer or the keyboard.
    private(set) var open = false
    private(set) var keyboard = false
    /// Staged open (tests, the gallery): the panel stands as it is, no motion.
    private(set) var instant = false
    /// The row ↩ goes to (keyboard) or the pointer is over.
    var cursor: String?
    @ObservationIgnored private var overRail = false
    @ObservationIgnored private var overPanel = false
    @ObservationIgnored private var resting: Task<Void, Never>?
    @ObservationIgnored private var closing: Task<Void, Never>?
    @ObservationIgnored private var monitor: Any?
    @ObservationIgnored private var resign: NSObjectProtocol?
    @ObservationIgnored private weak var window: NSWindow?
    /// What had the keys before the keyboard list took them.
    @ObservationIgnored private weak var previous: NSResponder?
    /// Runs when the panel closes.
    @ObservationIgnored var onClose: () -> Void = {}

    func railHover(_ inside: Bool) {
        overRail = inside
        if inside {
            closing?.cancel()
            guard !open, resting == nil else { return }
            resting = Task { [weak self] in
                try? await Task.sleep(for: HoverCardLayout.delay)
                guard !Task.isCancelled, let self else { return }
                resting = nil
                show(keyboard: false)
            }
        } else {
            resting?.cancel()
            resting = nil
            closeSoon()
        }
    }

    func panelHover(_ inside: Bool) {
        overPanel = inside
        if inside { closing?.cancel() } else if !keyboard { closeSoon() }
    }

    /// ⇧⌘O.
    func openKeyboard(at row: String?) {
        resting?.cancel()
        resting = nil
        closing?.cancel()
        cursor = row
        let w = NSApp.keyWindow
        if !open { previous = w?.firstResponder }
        show(keyboard: true)
    }

    func close() {
        resting?.cancel()
        resting = nil
        closing?.cancel()
        let was = open
        open = false
        keyboard = false
        instant = false
        overPanel = false
        cursor = nil
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        if let resign { NotificationCenter.default.removeObserver(resign) }
        resign = nil
        if was {
            if let previous, let window, window.firstResponder !== previous { window.makeFirstResponder(previous) }
            previous = nil
            onClose()
        }
    }

    private func closeSoon() {
        closing?.cancel()
        guard open, !keyboard else { return }
        closing = Task { [weak self] in
            try? await Task.sleep(for: HoverCardLayout.grace)
            guard !Task.isCancelled, let self, !overPanel, !overRail else { return }
            close()
        }
    }

    private func show(keyboard k: Bool) {
        keyboard = k
        window = NSApp.keyWindow
        if !open { open = true }
        watch()
    }

    private func watch() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.scrollWheel, .leftMouseDown, .rightMouseDown, .otherMouseDown, .keyDown]) { @MainActor [weak self] e in
            guard let self, open else { return e }
            switch e.type {
            case .keyDown:
                // The keyboard list handles its own keys; the pointer's panel
                // closes on Esc.
                if e.keyCode == 53, !keyboard {
                    close()
                    return nil
                }
            case .scrollWheel, .leftMouseDown, .rightMouseDown, .otherMouseDown:
                if !overPanel, !overRail { close() }
            default: break
            }
            return e
        }
        if let window {
            resign = NotificationCenter.default.addObserver(forName: NSWindow.didResignKeyNotification, object: window, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.close() }
            }
        }
    }

    /// For tests and the gallery: opens without a pointer.
    func stage(_ open: OutlineStage.Open) {
        if open != .none { instant = true }
        switch open {
        case .none: break
        case .hover(let row):
            cursor = row
            self.open = true
        case .keyboard(let row):
            cursor = row
            keyboard = true
            self.open = true
        }
    }
}

// MARK: - Host

/// Where the rail's ticks stand, for the panel that grows out of them.
struct OutlineRailPlace: Equatable {
    var shown: Range<Int>
    var pitch: Double

    /// The tick's centre relative to the scroller's vertical centre (the rail
    /// and the panel are both centred there); nil for a tick the rail does not show.
    func centre(of item: Int) -> CGFloat? {
        guard shown.contains(item) else { return nil }
        return (CGFloat(item - shown.lowerBound) + 0.5 - CGFloat(shown.count) / 2) * pitch
    }

    var height: CGFloat { CGFloat(shown.count) * pitch }
}

/// The rail and its panel over the trailing edge of a scroller: an overlay
/// that takes hits only on the rail and the panel.
struct OutlineHost: View {
    let spec: OutlineSpec
    let state: OutlineState
    /// Whether the rail itself shows (the panel may open for ⇧⌘O without it).
    let showsRail: Bool
    let jump: (OutlineTarget) -> Void
    let step: (Int) -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorSchemeContrast) private var contrast
    @FocusState private var focused: Bool

    /// The rail's hit area: 24 pt wide, its ticks' right edge 16 pt from the
    /// trailing edge.
    static let hitWidth: CGFloat = 24
    static let edge: CGFloat = 16
    /// The panel takes the rail's place: 4 pt from the trailing edge, with a
    /// 30 pt column of ticks whose right edge is 12 pt inside it, which puts
    /// them where the rail's ticks stand.
    static let panelEdge: CGFloat = 4
    static let panelWidth: CGFloat = 344
    static let tickColumn: CGFloat = 30
    static let tickInset: CGFloat = edge - panelEdge

    var body: some View {
        GeometryReader { geo in
            let rail = TranscriptOutline.rail(count: spec.ticks, current: spec.current, height: geo.size.height)
            let place = showsRail && spec.ticks > 0 ? OutlineRailPlace(shown: rail.shown, pitch: rail.pitch) : nil
            ZStack(alignment: .trailing) {
                if let place {
                    railView(rail, place)
                        .padding(.trailing, Self.edge)
                }
                if state.open {
                    OutlinePanel(spec: spec, state: state, place: place, maxHeight: max(120, geo.size.height - 32), select: select)
                        .padding(.trailing, Self.panelEdge)
                        .focusable(state.keyboard)
                        .focusEffectDisabled()
                        .focused($focused)
                        .onKeyPress(phases: [.down, .repeat]) { key($0) }
                        // The panel moves itself when it opens; closing is a quick fade.
                        .transition(.asymmetric(insertion: .identity, removal: .opacity))
                }
            }
            .frame(width: geo.size.width, height: geo.size.height, alignment: .trailing)
            .animation(.easeOut(duration: reduceMotion ? 0.15 : 0.12), value: state.open)
        }
        .onChange(of: state.open) { _, open in
            if open, state.keyboard { DispatchQueue.main.async { focused = true } }
        }
        .onChange(of: state.keyboard) { _, k in
            if k, state.open { DispatchQueue.main.async { focused = true } }
        }
    }

    /// The rail stays in the tree (its hit area is under the panel, which
    /// keeps the hover) but is not drawn while the panel stands in its place:
    /// at once when the ticks travel, with a cross-fade under Reduce Motion.
    private func railView(_ rail: TranscriptOutline.Rail, _ place: OutlineRailPlace) -> some View {
        let shown = Array(rail.shown)
        return OutlineRail(dots: shown.map { spec.dots[$0] }, current: spec.current.flatMap { shown.firstIndex(of: $0) },
                           pitch: rail.pitch, contrast: contrast)
            .frame(width: Self.hitWidth, height: place.height)
            .opacity(state.open ? 0 : 1)
            .animation(reduceMotion ? .easeOut(duration: 0.15) : state.open ? nil : .easeOut(duration: 0.12), value: state.open)
            .contentShape(Rectangle())
            .onHover { state.railHover($0) }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: spec.label))
            .accessibilityValue(Text(verbatim: spec.value))
            .accessibilityAction(named: Text(spec.plan ? "Previous Heading" : "Previous Turn", comment: "Outline rail: VoiceOver action")) { step(-1) }
            .accessibilityAction(named: Text(spec.plan ? "Next Heading" : "Next Turn", comment: "Outline rail: VoiceOver action")) { step(1) }
            .accessibilityAction(named: Text("Show Outline", comment: "Menu: Go › Show Outline; also the rail's VoiceOver action")) {
                state.openKeyboard(at: spec.currentRow?.id)
            }
            .accessibilityIdentifier(spec.plan ? "plan.outline" : "transcript.outline")
    }

    private func select(_ row: OutlineRowModel) {
        guard let t = row.target else { return }
        state.close()
        jump(t)
    }

    /// ↑↓ move over turns and headings alike, ↩ jumps, Esc closes.
    private func key(_ press: KeyPress) -> KeyPress.Result {
        guard state.keyboard else { return .ignored }
        let rows = spec.rows
        switch press.key {
        case .upArrow, .downArrow:
            let at = rows.firstIndex { $0.id == state.cursor }
            if let i = OutlineCursor.move(selectable: rows.map(\.selectable), from: at, by: press.key == .upArrow ? -1 : 1) { state.cursor = rows[i].id }
            return .handled
        case .return:
            if let row = rows.first(where: { $0.id == state.cursor }) { select(row) }
            return .handled
        case .escape:
            state.close()
            return .handled
        default:
            return .ignored
        }
    }
}

// MARK: - The rail

/// Ticks on a `Canvas`: 6 × 2 pt in `faint`, the turn in view 12 × 2 in
/// `ink`, right-aligned; a dot in its own column left of them. Nothing moves.
struct OutlineRail: View {
    let dots: [TranscriptOutline.Dot?]
    let current: Int?
    let pitch: Double
    let contrast: ColorSchemeContrast

    var body: some View {
        Canvas { ctx, size in
            let tick = contrast == .increased ? Palette.dim : Palette.faint
            for (i, dot) in dots.enumerated() {
                let y = (Double(i) + 0.5) * pitch
                let isCurrent = i == current
                let w: CGFloat = isCurrent ? 12 : 6
                ctx.fill(Path(roundedRect: CGRect(x: size.width - w, y: y - 1, width: w, height: 2), cornerRadius: 1),
                         with: .color(isCurrent ? Palette.ink : tick))
                guard let dot else { continue }
                let d = CGRect(x: 5, y: y - 2.5, width: 5, height: 5)
                switch dot {
                case .waiting: ctx.fill(Path(ellipseIn: d), with: .color(Palette.signal))
                case .failed: ctx.fill(Path(ellipseIn: d), with: .color(Palette.red))
                case .running: ctx.stroke(Path(ellipseIn: d.insetBy(dx: 0.5, dy: 0.5)), with: .color(Palette.dim), lineWidth: 1)
                }
            }
        }
    }
}

// MARK: - The panel

/// The list that grows out of the rail: glass (`raised` at 80 % over the
/// system material; opaque `raised` under Reduce Transparency and Increase
/// Contrast), radius 16, 344 pt wide, rows in a grid of a text block and a
/// 30 pt column of ticks on the trailing side. As tall as its rows up to
/// `maxHeight`, then it scrolls inside with a fade at the cut edges and opens
/// with the turn in view in sight.
///
/// Opening is one spring: the ticks travel from where the rail draws them to
/// their rows, the glass grows to the leading side from the tick column, the
/// words fade in a moment later. Without a rail to grow from (⇧⌘O on a short
/// run) or under Reduce Motion the panel fades in whole and nothing travels.
struct OutlinePanel: View {
    let spec: OutlineSpec
    let state: OutlineState
    /// The rail the panel grows out of; nil when none shows.
    let place: OutlineRailPlace?
    let maxHeight: CGFloat
    let select: (OutlineRowModel) -> Void
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme
    @State private var content: CGFloat = 0
    @State private var size: CGSize = .zero
    @State private var atTop = true
    @State private var atBottom = false
    /// The spring's target: false while the panel still looks like the rail.
    @State private var opened: Bool

    init(spec: OutlineSpec, state: OutlineState, place: OutlineRailPlace?, maxHeight: CGFloat, select: @escaping (OutlineRowModel) -> Void) {
        self.spec = spec
        self.state = state
        self.place = place
        self.maxHeight = maxHeight
        self.select = select
        _opened = State(initialValue: state.instant)
    }

    private static let space = "outline.panel"
    private static let spring = Animation.smooth(duration: 0.22)

    private var travels: Bool { place != nil && !reduceMotion && !state.instant }
    private var opaque: Bool { reduceTransparency || contrast == .increased }

    var body: some View {
        let foot = state.keyboard
        VStack(spacing: 0) {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(spacing: 0) {
                        ForEach(spec.rows) { row in
                            OutlineRowView(row: row, plan: spec.plan, active: state.cursor == row.id,
                                           travel: travels ? Travel(opened: opened, panelHeight: size.height, centre: row.railItem.flatMap { place?.centre(of: $0) }, space: Self.space) : nil,
                                           opened: opened,
                                           hover: { inside in
                                               if inside, row.selectable { state.cursor = row.id }
                                               else if !inside, state.cursor == row.id, !state.keyboard { state.cursor = nil }
                                           },
                                           select: { select(row) })
                                .id(row.id)
                        }
                    }
                    .padding(.top, 8).padding(.bottom, 6).padding(.leading, 6)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { content = $0 }
                }
                .scrollIndicators(.never)
                .frame(height: min(max(content, 1), maxHeight - (foot ? 33 : 0)))
                .onScrollGeometryChange(for: [Bool].self) { g in
                    [g.contentOffset.y <= 0.5, g.contentOffset.y + g.containerSize.height >= g.contentSize.height - 0.5]
                } action: { _, v in
                    atTop = v[0]
                    atBottom = v[1]
                }
                .overlay(alignment: .top) { if !atTop { fade(top: true) } }
                .overlay(alignment: .bottom) { if !atBottom { fade(top: false) } }
                .onAppear {
                    if let id = spec.currentRow?.id { proxy.scrollTo(id, anchor: .center) }
                }
                .onChange(of: state.cursor) { _, id in
                    if state.keyboard, let id { proxy.scrollTo(id) }
                }
            }
            if foot { keys }
        }
        .frame(width: OutlineHost.panelWidth)
        .clipShape(shape)
        .background { glass }
        .coordinateSpace(name: Self.space)
        .onGeometryChange(for: CGSize.self) { $0.size } action: { size = $0 }
        // Without a rail to grow from the panel fades in whole.
        .opacity(travels || opened ? 1 : 0)
        .contentShape(shape)
        .onHover { state.panelHover($0) }
        .task {
            guard !opened else { return }
            // One pass for the rows to lay out and the list to scroll to the
            // turn in view, so the ticks know where they travel from.
            try? await Task.sleep(for: .milliseconds(30))
            withAnimation(travels ? Self.spring : .easeOut(duration: 0.15)) { opened = true }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Outline", comment: "Outline: the panel's accessibility name; Go › Show Outline…"))
        .accessibilityIdentifier(spec.plan ? "plan.outline.panel" : "transcript.outline.panel")
    }

    private var shape: RoundedRectangle { RoundedRectangle(cornerRadius: 16) }

    /// The glass: it grows to the leading side from the tick column while the
    /// ticks travel, and is there at once when nothing does.
    private var glass: some View {
        let grown = opened || !travels
        let from = CGSize(width: OutlineHost.tickColumn / OutlineHost.panelWidth,
                          height: size.height > 0 ? min(1, max(place?.height ?? 0, 24) / size.height) : 1)
        return ZStack {
            if opaque {
                shape.fill(Palette.raised)
            } else {
                shape.fill(.regularMaterial)
                shape.fill(Palette.raised.opacity(0.8))
            }
        }
        .overlay(shape.strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        .overlay {
            if !opaque {
                // A hairline of light inside the top edge.
                shape.strokeBorder(Color.white.opacity(scheme == .dark ? 0.12 : 0.35), lineWidth: 0.5)
                    .mask(LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: UnitPoint(x: 0.5, y: 0.1)))
            }
        }
        .shadow(color: .black.opacity(scheme == .dark ? 0.4 : 0.18), radius: 14, y: 5)
        .scaleEffect(x: grown ? 1 : from.width, y: grown ? 1 : from.height, anchor: .trailing)
        .opacity(grown ? 1 : 0)
    }

    /// The keyboard list's foot: a hairline, then keys and their words.
    private var keys: some View {
        HStack(spacing: 16) {
            hint(["↑", "↓"]) { Text("move", comment: "Outline: the keyboard list's foot, after the arrow keys") }
            hint(["↩"]) { Text("jump", comment: "Outline: the keyboard list's foot, after the return key") }
            hint(["esc"]) { Text("close", comment: "Outline: the keyboard list's foot, after the escape key") }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
        .padding(.horizontal, 16).padding(.top, 8).padding(.bottom, 9)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .top) { Rectangle().fill(Palette.lineStrong).frame(height: 0.5) }
    }

    private func hint(_ caps: [String], @ViewBuilder word: () -> Text) -> some View {
        HStack(spacing: 3) {
            ForEach(caps, id: \.self) { KeyCap($0) }
            word().padding(.leading, 2)
        }
    }

    private func fade(top: Bool) -> some View {
        LinearGradient(colors: [Palette.raised.opacity(0.92), Palette.raised.opacity(0)], startPoint: top ? .top : .bottom, endPoint: top ? .bottom : .top)
            .frame(height: top ? 18 : 36)
            .allowsHitTesting(false)
    }
}

/// What a row needs to send its tick travelling from the rail.
private struct Travel: Equatable {
    var opened: Bool
    var panelHeight: CGFloat
    /// The rail's tick for this row, from the scroller's centre; nil when the
    /// rail does not show one (the tick fades in at its row instead).
    var centre: CGFloat?
    var space: String
}

/// A row of the panel: a turn or a heading as a text block and a tick in the
/// trailing column.
private struct OutlineRowView: View {
    let row: OutlineRowModel
    let plan: Bool
    let active: Bool
    let travel: Travel?
    let opened: Bool
    let hover: (Bool) -> Void
    let select: () -> Void
    @Environment(\.colorSchemeContrast) private var contrast
    /// The tick column's centre in the panel while it stands on the rail.
    @State private var tickMid: CGFloat?

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            Group {
                switch row.kind {
                case .turn(let t): turnText(t)
                case .heading(let level, let text): headingText(level, text)
                case .more(let n):
                    Text("+\(n) more", comment: "Outline: headings left out after the first 8")
                        .font(.style(.meta)).foregroundStyle(Palette.faint)
                        .padding(.leading, 22).padding(.vertical, 1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .padding(.trailing, 4)
            .opacity(travel == nil || opened ? 1 : 0)
            .animation(.easeOut(duration: 0.12).delay(0.06), value: opened)
            tickColumn
        }
        .contentShape(Rectangle())
        .onHover(perform: hover)
        .onTapGesture { if row.selectable { select() } }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: row.spoken))
        .accessibilityAddTraits(row.selectable ? .isButton : [])
        .accessibilityIdentifier("outline.row.\(row.id)")
    }

    // MARK: Text blocks

    private func turnText(_ t: OutlineRowModel.Turn) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(verbatim: t.title)
                .font(.system(size: 13, weight: row.current ? .semibold : .regular))
                .foregroundStyle(t.quiet ? Palette.dim : Palette.ink)
                .lineLimit(1).truncationMode(.tail)
                .frame(height: 18, alignment: .leading)
            factsLine(t)
                .font(.system(size: 11)).monospacedDigit().lineLimit(1).truncationMode(.tail)
                .frame(height: 15, alignment: .leading)
        }
        .padding(.horizontal, 10).padding(.vertical, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(fill, in: RoundedRectangle(cornerRadius: 9))
        .help(t.tooltip)
    }

    /// Number and time lead; a planner's title ends the line in `ink`.
    private func factsLine(_ t: OutlineRowModel.Turn) -> Text {
        var runs = TextRuns()
        runs.add(t.facts, Palette.dim)
        if let from = t.from {
            runs.add(" · ", Palette.dim)
            runs.add(from, Palette.ink, font: .system(size: 11, weight: .medium))
        }
        return runs.text
    }

    private func headingText(_ level: Int, _ text: String) -> some View {
        let step = CGFloat(level - 1) * 12
        return Text(verbatim: text)
            .font(.system(size: 12, weight: plan && row.current ? .semibold : .regular))
            .foregroundStyle(plan && row.current ? Palette.ink : Palette.dim)
            .lineLimit(1).truncationMode(.tail)
            .padding(.leading, plan ? 10 + step : 22 + step).padding(.trailing, 10)
            .padding(.vertical, plan ? 3 : 1)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(fill, in: RoundedRectangle(cornerRadius: 6))
    }

    /// The pointer's or the cursor's `fill-2` over the turn in view's `fill-1`.
    private var fill: Color {
        active ? Palette.fill2 : row.current ? Palette.fill1 : .clear
    }

    // MARK: The tick column

    /// Height of the first line, where the tick stands level.
    private var lineHeight: CGFloat {
        switch row.kind {
        case .turn: 18
        case .heading: plan ? 24 : 20
        case .more: 0
        }
    }

    private var lineTop: CGFloat {
        switch row.kind {
        case .turn: 6
        default: 0
        }
    }

    private var tickColumn: some View {
        let faint = contrast == .increased ? Palette.dim : Palette.faint
        let tick: (width: CGFloat, height: CGFloat, color: Color, opacity: Double)? = {
            switch row.kind {
            case .turn:
                return (active ? 12 : row.current ? 12 : 6, 2, active ? Palette.dim : row.current ? Palette.ink : faint, 1)
            case .heading:
                if plan { return (active || row.current ? 12 : 6, 2, row.current && !active ? Palette.ink : active ? Palette.dim : faint, 1) }
                return active ? (6, 1.5, Palette.dim, 1) : (3, 1.5, faint, 0.7)
            case .more:
                return nil
            }
        }()
        let dot: TranscriptOutline.Dot? = { if case .turn(let t) = row.kind { t.dot } else { nil } }()
        return ZStack(alignment: .trailing) {
            if let tick {
                RoundedRectangle(cornerRadius: tick.height / 2).fill(tick.color).opacity(tick.opacity)
                    .frame(width: tick.width, height: tick.height)
                    .padding(.trailing, OutlineHost.tickInset)
            }
            if let dot {
                dotView(dot).frame(maxWidth: .infinity, alignment: .leading).padding(.leading, -1)
            }
        }
        .frame(width: OutlineHost.tickColumn, height: lineHeight)
        .padding(.top, lineTop)
        .modifier(TickTravel(travel: travel, tickMid: $tickMid))
    }

    @ViewBuilder private func dotView(_ d: TranscriptOutline.Dot) -> some View {
        switch d {
        case .waiting: Circle().fill(Palette.signal).frame(width: 5, height: 5)
        case .failed: Circle().fill(Palette.red).frame(width: 5, height: 5)
        case .running: Circle().strokeBorder(Palette.dim, lineWidth: 1).frame(width: 5, height: 5)
        }
    }
}

/// A tick column that starts where the rail draws its tick and travels to its
/// row; one with no tick on the rail fades in at its row. It measures only
/// while it still stands on the rail, so scrolling the list costs nothing.
private struct TickTravel: ViewModifier {
    let travel: Travel?
    @Binding var tickMid: CGFloat?

    func body(content: Content) -> some View {
        if let travel {
            // Until the panel and the row are measured the tick stays unseen.
            let delta = travel.centre.flatMap { c in tickMid.map { c - ($0 - travel.panelHeight / 2) } }
            let measured = travel.panelHeight > 0 && (travel.centre == nil || tickMid != nil)
            content
                .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(travel.space)).midY } action: { y in
                    if !travel.opened { tickMid = y }
                }
                .offset(y: travel.opened ? 0 : delta ?? 0)
                .opacity(travel.opened ? 1 : travel.centre != nil && measured ? 1 : 0)
        } else {
            content
        }
    }
}

// MARK: - The transcript's

/// The transcript's outline: the rail over the chat column's trailing edge,
/// the panel beside it, ⇧⌘O, and the jumps.
struct TranscriptOutlineOverlay: View {
    @Environment(AppModel.self) private var model
    @Environment(\.outlineSuppressed) private var suppressed
    let follow: TranscriptFollowing
    let state: OutlineState
    let jump: (OutlineTarget) -> Void
    let step: (Int) -> Void

    var body: some View {
        let session = model.session
        let turns = session.outline
        let now = Int((AppClock.fixed ?? Date()).timeIntervalSince1970 * 1000)
        let staged = session.stagedOutline
        let current = staged?.current ?? TranscriptOutline.current(turns, promptSeq: follow.currentPrompt)
        let rows = OutlineWords.rows(turns, current: current, now: now, title: { $0.title.isEmpty ? shortName($0.workspace) : $0.title })
        let spec = OutlineSpec(
            dots: turns.map(TranscriptOutline.dot), current: current, rows: rows,
            label: current.map { String(localized: "Outline, turn \($0 + 1) of \(turns.count)", comment: "Outline rail for VoiceOver: the turn in view of the turns") }
                ?? String(localized: "Outline, \(turns.count) turns", comment: "Outline rail for VoiceOver, no turn in view"),
            value: rows.first { $0.current }?.spoken ?? "")
        let rail = TranscriptOutline.showsRail(turns: turns.count) && !suppressed && !session.isStale
        OutlineHost(spec: spec, state: state, showsRail: rail, jump: jump, step: step)
            .onReceive(NotificationCenter.default.publisher(for: .showOutline)) { _ in
                guard !turns.isEmpty, !session.isStale else { return }
                state.openKeyboard(at: spec.currentRow?.id ?? spec.rows.first?.id)
            }
            .onChange(of: session.shownID) { state.close() }
            .task(id: staged) {
                if let staged { state.stage(staged.open) }
            }
    }
}

extension EnvironmentValues {
    /// A subagent's lane covers the chat column (below 1100 pt): the rail
    /// goes with it.
    @Entry var outlineSuppressed = false
}

extension Foundation.Notification.Name {
    /// ⇧⌘O: the outline as a list for the keyboard.
    static let showOutline = Foundation.Notification.Name("io.sulky.showOutline")
    /// ⌥⌘↑ / ⌥⌘↓ in the transcript: object is −1 or 1.
    static let stepPrompt = Foundation.Notification.Name("io.sulky.stepPrompt")
    /// ⇧⌘O in the plan window.
    static let showPlanOutline = Foundation.Notification.Name("io.sulky.showPlanOutline")
    /// ⌥⌘↑ / ⌥⌘↓ in the plan window.
    static let stepPlanHeading = Foundation.Notification.Name("io.sulky.stepPlanHeading")
}
