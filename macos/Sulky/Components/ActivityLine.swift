import AppKit
import SulkyKit
import SwiftUI

/// What the agent of the open session does right now, while a turn runs:
/// one line at the end of the running turn, led by the logo's `s_` as a
/// dot display: what it does (a joke word where it would say “Thinking”,
/// crossfading into the next, its three green dots waving as fast as the
/// output flows), then in `meta` the turn's time, tools, context and “esc
/// to interrupt”, which give way first where the line is narrow. The display is the block's motion: a new word lights
/// it column by column, streaming keeps it lit with the cursor row
/// blinking, silence lets the lit dots sink (`ActivityDisplayMotion`).
struct ActivityLine: View {
    struct Activity: Equatable {
        /// “Thinking”, “Editing”, “Waiting on 2 subagents”, “waiting for you”.
        var what: String
        /// The agent thinks: the line shows a joke word, VoiceOver still
        /// says `what` (“Thinking”).
        var thinking = false
        /// The tool's argument, in SF Mono (“src/cart/tax.ts”), put where
        /// `what` has its %@ (“Editing %@”, German “Bearbeitet %@”).
        var argument: String = ""
        var turnStarted: Date
        var tools: Int = 0
        /// Context added this turn, when the harness reports it mid-turn.
        var contextAdded: Int? = nil
        /// The last chunk; after 3 s of silence the cursor stands still.
        var lastOutput: Date
        var waitingForYou = false
        /// Who asks, after the turn's time.
        var note = ""
        /// The workspace, for VoiceOver (“checkout-v2 is working, …”).
        var workspace = ""
    }

    let activity: Activity
    /// Esc cancels the turn here; a subagent in focus takes Esc for back.
    var escCancels = true
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.font) private var font
    @Environment(\.layoutDirection) private var layoutDirection
    @Environment(\.locale) private var locale
    @State private var shown = false

    var body: some View {
        let inputs = ActivityAnimation.Inputs(activity: activity, escCancels: escCancels, shown: shown,
                                              reduceMotion: reduceMotion, fixedTime: AppClock.fixed,
                                              colorScheme: colorScheme, font: font, layoutDirection: layoutDirection, locale: locale)
        Group {
            if reduceMotion || inputs.fixedTime != nil {
                ActivityAnimation(inputs: inputs)
            } else {
                ActivityLineHost(inputs: inputs)
            }
        }
        .frame(maxWidth: .infinity)
        .frame(height: DotGrid.activitySize.height)
        .onAppear { shown = true }
        .onDisappear { shown = false }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("\(activity.workspace) is working, \(Self.duration(Int((AppClock.fixed ?? Date()).timeIntervalSince(activity.turnStarted)))), \(activity.what.replacingOccurrences(of: "%@", with: activity.argument))",
                                 comment: "Activity line for VoiceOver: workspace, time of the turn, what it does"))
    }

    /// The moving parts' frame rate. The motion follows the clock, so a
    /// lower rate drops frames, never time; 30 frames are smooth enough for
    /// dots and fades and cost a quarter of a 120 Hz display's.
    static let frameInterval: TimeInterval = 1.0 / 30

    /// “14s”, “1m 02s” (German “1 min 02 s”): the locale's narrow units,
    /// seconds padded so the line does not jump while it ticks.
    static func duration(_ seconds: Int) -> String {
        let s = max(0, seconds)
        guard s >= 60 else { return compactDuration(s) }
        // Two units: minutes and seconds, or hours and minutes.
        let (big, small, unit) = s >= 3600 ? (s / 3600 * 3600, s % 3600 / 60, 60) : (s / 60 * 60, s % 60, 1)
        let rest = compactDuration(small * unit)
        return compactDuration(big) + " " + (small < 10 ? "0" + rest : rest)
    }
}

/// Drawing through a layer keeps frame updates out of the window's view
/// graph. A nested NSHostingView still asks AppKit to update its constraints
/// as the contents animate, even with its sizing options disabled.
private struct ActivityLineHost: NSViewRepresentable {
    let inputs: ActivityAnimation.Inputs

    func makeNSView(context: Context) -> Host { Host(inputs: inputs) }

    func updateNSView(_ host: Host, context: Context) {
        host.apply(inputs)
    }

    static func dismantleNSView(_ host: Host, coordinator: ()) {
        host.stop()
    }

    final class Host: NSView {
        private var inputs: ActivityAnimation.Inputs
        private let ticker = ActivityTicker()
        private var timer: Timer?

        init(inputs: ActivityAnimation.Inputs) {
            self.inputs = inputs
            super.init(frame: .zero)
            wantsLayer = true
        }

        required init?(coder: NSCoder) { nil }

        func apply(_ value: ActivityAnimation.Inputs) {
            guard inputs != value else { return }
            inputs = value
            needsDisplay = true
            updateTimer()
        }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            needsDisplay = true
            updateTimer()
        }

        private func updateTimer() {
            guard inputs.shown, window != nil else { stop(); return }
            guard timer == nil else { return }
            let timer = Timer(timeInterval: ActivityLine.frameInterval, repeats: true) { [weak self] _ in
                MainActor.assumeIsolated {
                    if let self, !self.visibleRect.isEmpty { self.needsDisplay = true }
                }
            }
            timer.tolerance = 0.004
            self.timer = timer
            RunLoop.main.add(timer, forMode: .common)
        }

        func stop() {
            timer?.invalidate()
            timer = nil
        }

        override var wantsUpdateLayer: Bool { true }

        override func updateLayer() {
            guard let layer, let window, bounds.width > 0 else { return }
            let renderer = ImageRenderer(content: ActivityAnimation.block(inputs, ticker: ticker, now: Date(), animated: true)
                .frame(width: bounds.width, height: bounds.height))
            renderer.scale = window.backingScaleFactor
            layer.contentsScale = renderer.scale
            layer.contents = renderer.cgImage
        }

        // The transcript still owns drag selection and scrolling over the row.
        override func hitTest(_ point: NSPoint) -> NSView? { nil }
    }
}

private struct ActivityAnimation: View {
    struct Inputs: Equatable {
        var activity: ActivityLine.Activity
        var escCancels: Bool
        var shown: Bool
        var reduceMotion: Bool
        var fixedTime: Date?
        var colorScheme: ColorScheme
        var font: Font?
        var layoutDirection: LayoutDirection
        var locale: Locale
    }

    let inputs: Inputs
    @State private var ticker = ActivityTicker()

    var body: some View {
        if let fixed = inputs.fixedTime {
            Self.block(inputs, ticker: ticker, now: fixed, animated: false)
        } else if inputs.shown {
            TimelineView(.periodic(from: inputs.activity.turnStarted, by: 1)) { ctx in
                Self.block(inputs, ticker: ticker, now: ctx.date, animated: false)
            }
        } else {
            Self.block(inputs, ticker: ticker, now: Date(), animated: false)
        }
    }

    static func block(_ inputs: Inputs, ticker: ActivityTicker, now: Date, animated: Bool) -> some View {
        let frame = ticker.frame(at: now, inputs.activity, animated: animated)
        let quiet = now.timeIntervalSince(inputs.activity.lastOutput)
        // Still while the agent waits for you, under Reduce Motion and in
        // the gallery: lit, no scan, no blink.
        let moving = animated && !inputs.activity.waitingForYou
        let display = moving ? ticker.display(at: now, quiet: quiet, sinceWord: frame.elapsed)
            : ActivityDisplay.State(level: inputs.reduceMotion || inputs.activity.waitingForYou ? 1 : ActivityDisplayMotion.level(quiet: quiet))
        return HStack(alignment: .center, spacing: 10) {
            // In the spine's symbol column, overhanging it.
            ActivityDisplay(state: display)
            // Keep the word readable as the metadata gives way in a narrow row.
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                ActivityWord(frame: frame, dots: !inputs.activity.waitingForYou, fade: inputs.reduceMotion && inputs.fixedTime == nil)
                    .font(.style(.body))
                    .frame(height: 16, alignment: .leading)
                    .layoutPriority(1)
                ActivityDetails(text: details(inputs, now: now, quiet: quiet)).equatable()
            }
            .lineLimit(1)
            .monospacedDigit()
            Spacer(minLength: 0)
        }
        .padding(.trailing, 2)
        .environment(\.colorScheme, inputs.colorScheme)
        .environment(\.font, inputs.font)
        .environment(\.layoutDirection, inputs.layoutDirection)
        .environment(\.locale, inputs.locale)
        .accessibilityHidden(true)
    }

    /// The metadata after the word: how long it is quiet, the turn's time, who asks,
    /// tools, context, and “esc to interrupt” while there is something to
    /// interrupt (the ask card has the keys while the agent waits for you).
    private static func details(_ inputs: Inputs, now: Date, quiet: TimeInterval) -> String {
        var parts: [String] = []
        let turn = now.timeIntervalSince(inputs.activity.turnStarted)
        if !inputs.activity.waitingForYou, ActivityDisplayMotion.saysQuiet(quiet: quiet, turn: turn) {
            parts.append(String(localized: "quiet for \(compactDuration(Int(quiet)))", comment: "Activity line: no output for a while"))
        }
        parts.append(ActivityLine.duration(Int(turn)))
        if !inputs.activity.note.isEmpty { parts.append(inputs.activity.note) }
        if inputs.activity.tools > 0 { parts.append(String(localized: "\(inputs.activity.tools) tools", comment: "Activity line: tool calls this turn")) }
        if let c = inputs.activity.contextAdded, c > 0 { parts.append(String(localized: "+\(ContextFill.tokens(c)) context", comment: "Activity line")) }
        if inputs.escCancels, !inputs.activity.waitingForYou { parts.append(String(localized: "esc to interrupt", comment: "Activity line")) }
        return parts.joined(separator: " · ")
    }
}

/// The joke words and the dots' phase from frame to frame, for one line.
/// A class held in `@State`: the timeline advances it while the view draws,
/// which must not invalidate the view.
@MainActor final class ActivityTicker {
    struct Frame {
        var current: SpinnerLine.Content
        var previous: SpinnerLine.Content?
        /// Seconds since the current text started to come in.
        var elapsed: Double
        /// The dots' phase; nil: they stand still.
        var phase: Double?
    }

    private var line = SpinnerLine()
    private var rng = SystemRandomNumberGenerator()
    /// One picker for every line, so a new turn does not repeat the words
    /// of the last.
    private static var picker = SpinnerPicker(words: bundled)

    static let bundled: SpinnerWords = {
        if let url = Bundle.main.url(forResource: "SpinnerWords", withExtension: "json"),
           let data = try? Data(contentsOf: url), let words = try? SpinnerWords.decode(data), !words.standard.isEmpty {
            return words
        }
        return SpinnerWords(standard: [String(localized: "Thinking", comment: "Activity line")])
    }()

    private var level = ActivityDisplayMotion.Follower()

    /// The display at `now`: the scan since the word came, the cursor's
    /// blink, the lit level sinking in silence and coming back within
    /// 0.15 s.
    func display(at now: Date, quiet: TimeInterval, sinceWord: Double) -> ActivityDisplay.State {
        let t = now.timeIntervalSinceReferenceDate
        return ActivityDisplay.State(level: level.advance(to: ActivityDisplayMotion.level(quiet: quiet), at: t),
                                     sinceWord: sinceWord,
                                     cursor: ActivityDisplayMotion.cursorVisible(at: t, quiet: quiet))
    }

    func frame(at now: Date, _ activity: ActivityLine.Activity, animated: Bool) -> Frame {
        line.advance(to: now, thinking: activity.thinking, what: activity.what, argument: activity.argument,
                     lastOutput: activity.lastOutput, animated: animated,
                     pick: { AppClock.fixed != nil ? Self.bundled.settled : Self.picker.next(using: &rng) },
                     fraction: { Double.random(in: 0..<1, using: &rng) })
        return Frame(current: line.current ?? .word(""), previous: line.previous, elapsed: line.elapsed(at: now),
                     phase: animated ? line.phase : nil)
    }
}

/// The word (or the real line) coming in, the one it replaces fading out
/// above it, and the three dots right after it. The frame's width blends
/// from the old text to the new, so the rest of the line slides.
struct ActivityWord: View {
    let frame: ActivityTicker.Frame
    var dots = true
    /// Reduce Motion: a change is a plain crossfade, no rise, no blur.
    var fade = false

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 3) {
            BlendWidth(progress: frame.previous == nil ? 1 : SpinnerMotion.widthProgress(at: frame.elapsed)) {
                // The texts are equatable views: a frame that only moves them
                // (`face`) keeps their layout.
                if let previous = frame.previous {
                    ActivityWordText(content: previous).equatable().face(SpinnerMotion.outgoing(at: frame.elapsed))
                }
                if fade {
                    ActivityWordText(content: frame.current).equatable().id(frame.current).transition(.opacity)
                } else {
                    ActivityWordText(content: frame.current).equatable()
                        .face(frame.previous == nil ? .settled : SpinnerMotion.incoming(at: frame.elapsed))
                }
            }
            .animation(fade ? .easeInOut(duration: SpinnerMotion.outDuration) : nil, value: frame.current)
            if dots { ActivityDots(phase: frame.phase) }
        }
    }

    /// A word as it is (English in every language), a line with its
    /// argument in SF Mono where its %@ stands.
    static func text(_ content: SpinnerLine.Content) -> Text {
        var runs = TextRuns()
        switch content {
        case .word(let w):
            runs.add(w, Palette.ink)
        case .line(let what, let argument):
            let parts = what.components(separatedBy: "%@")
            runs.add(parts[0], Palette.ink)
            if parts.count > 1 {
                runs.add(argument, Palette.ink, font: .style(.code))
                runs.add(parts[1...].joined(), Palette.ink)
            }
        }
        return runs.text
    }
}

/// One word or line of `ActivityWord`. Equatable, so the per-frame timeline
/// re-runs its body and measures it again only when the content changes.
struct ActivityWordText: View, Equatable {
    let content: SpinnerLine.Content

    var body: some View { ActivityWord.text(content) }
}

/// The activity line's `meta` after the word. Equatable for the same reason as
/// `ActivityWordText`: its string changes about once a second.
struct ActivityDetails: View, Equatable {
    let text: String

    var body: some View {
        Text(verbatim: text)
            .font(.style(.meta))
            .foregroundStyle(Palette.dim)
    }
}

private extension View {
    /// A text at a moment of the change (`SpinnerMotion.Face`).
    func face(_ f: SpinnerMotion.Face) -> some View {
        opacity(f.opacity)
            .blur(radius: f.blur)
            .offset(y: f.y)
    }
}

/// Its children on top of each other at the leading edge, as wide as a
/// blend of the first child's width and the last's. Each child gets the
/// room offered, so a text truncates only where the line ends. Its text
/// baseline is the last child's, so the dots sit on it.
struct BlendWidth: SwiftUI.Layout {
    var progress: Double

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
        guard let first = sizes.first, let last = sizes.last else { return .zero }
        var width = first.width + (last.width - first.width) * progress
        if let room = proposal.width { width = min(width, room) }
        return CGSize(width: width, height: sizes.map(\.height).max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for s in subviews {
            let ideal = s.sizeThatFits(.unspecified)
            let width = proposal.width.map { min($0, ideal.width) } ?? ideal.width
            s.place(at: CGPoint(x: bounds.minX, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(width: width, height: ideal.height))
        }
    }

    func explicitAlignment(of guide: VerticalAlignment, in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews,
                           cache: inout ()) -> CGFloat? {
        guard guide == .firstTextBaseline || guide == .lastTextBaseline, let s = subviews.last else { return nil }
        let d = s.dimensions(in: .unspecified)
        return bounds.minY + (bounds.height - d.height) / 2 + d[guide]
    }
}

/// The three dots after the word, 3.5 pt, in the green of “running”: a
/// wave of light runs through them (opacity and a 1.5 pt lift), as fast as
/// the output flows; still, they stand full. The only colour of the line:
/// a dot is where a state's colour belongs, never a word. Hidden from
/// VoiceOver.
struct ActivityDots: View {
    var phase: Double?

    static let size: CGFloat = 3.5

    var body: some View {
        HStack(alignment: .bottom, spacing: 2.5) {
            ForEach(0..<3, id: \.self) { i in
                let d = phase.map { SpinnerMotion.dot(i, phase: $0) } ?? (lift: 0, opacity: 1)
                Circle()
                    .fill(Palette.stateRunning)
                    .frame(width: Self.size, height: Self.size)
                    .offset(y: -d.lift)
                    .opacity(d.opacity)
            }
        }
        // On the text's baseline, like the full stops they replace.
        .alignmentGuide(.firstTextBaseline) { $0[.bottom] }
        .accessibilityHidden(true)
    }
}

/// The logo's `s_` as a dot display, 26.67 × 20 pt: two cells of 5 × 8
/// dots, the lit ones (the s, the cursor row) in `ink`, the rest at 14 %
/// of `ink`, a soft glow in Dark. The cursor row is `ink`, never `signal`:
/// in the app `signal` means only “needs you”. Hidden from VoiceOver.
struct ActivityDisplay: View {
    struct State: Equatable {
        /// The lit dots' level (`ActivityDisplayMotion.level`).
        var level = 1.0
        /// Seconds since the word came; the columns light one by one.
        var sinceWord = Double.infinity
        /// The cursor row, off for the blink's dark half.
        var cursor = true
    }

    var state = State()
    @Environment(\.colorScheme) private var scheme

    /// Lit dots by cell (0: the s, 1: the cursor), as column * 8 + row.
    private static let lit: [Set<Int>] = [Set(DotMark.s.map { $0.column * 8 + $0.row }),
                                          Set(DotMark.cursor.map { $0.column * 8 + $0.row })]

    var body: some View {
        Canvas { ctx, _ in
            let g = DotGrid.activityDisplay, r = DotGrid.activityDot
            func dot(_ p: CGPoint) -> CGRect { CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r) }
            var unlit = Path()
            // One path per column: the scan lights them one after another.
            var columns = Array(repeating: Path(), count: ActivityDisplayMotion.columns)
            for cell in 0..<2 {
                for column in 0..<DotMark.columns {
                    for row in 0..<DotMark.rows {
                        let rect = dot(g.center(cell: cell, column: column, row: row))
                        let on = Self.lit[cell].contains(column * 8 + row) && (cell == 0 || state.cursor)
                        if on { columns[cell * DotMark.columns + column].addEllipse(in: rect) } else { unlit.addEllipse(in: rect) }
                    }
                }
            }
            ctx.fill(unlit, with: .color(Palette.ink.opacity(ActivityDisplayMotion.unlit)))
            ctx.drawLayer { layer in
                if scheme == .dark { layer.addFilter(.shadow(color: Palette.ink, radius: 1.2)) }
                for (i, path) in columns.enumerated() {
                    let lit = ActivityDisplayMotion.column(i, sinceWord: state.sinceWord)
                    layer.fill(path, with: .color(Palette.ink.opacity(ActivityDisplayMotion.opacity(level: state.level, lit: lit))))
                }
            }
        }
        .frame(width: DotGrid.activitySize.width, height: DotGrid.activitySize.height)
        .accessibilityHidden(true)
    }
}

extension ActivityLine.Activity {
    /// From the running turn: its start and tool count from the daemon
    /// (`turn_started_at`, `turn_tools`; they stay through approvals), what
    /// happens now from its last entry. A tool call that finished
    /// (`tool_status`) no longer runs: the agent thinks.
    /// Whether the open approval is a subagent's: the daemon names the
    /// subagent, or its request entry hangs under one.
    static func asksForSubagent(_ approval: Approval, entries: [Entry]) -> Bool {
        if !approval.subagent.isEmpty { return true }
        guard let e = entries.last(where: { $0.seq == approval.requestSeq }) else { return false }
        return !e.parent.isEmpty || !e.subagent.isEmpty
    }

    /// `subagentsWorking`: how many subagents run or wait by
    /// `session.subagents` (a background one's spawn call completes at
    /// launch, so the entries alone undercount); nil: counted from them.
    static func from(_ entries: [Entry], session: Session, approval: Approval? = nil, now: Date = AppClock.now,
                     modelName: ((String, String) -> String?)? = nil, subagentsWorking: Int? = nil) -> Self? {
        guard session.state == SessionState.running || session.state == SessionState.needsApproval else { return nil }
        let promptIndex = entries.lastIndex(where: { $0.kind == "prompt" })
        let startMS = session.turnStartedAt > 0 ? session.turnStartedAt : promptIndex.map { entries[$0].ts } ?? 0
        guard startMS > 0 else { return nil }
        let turn = entries.filter { $0.ts >= startMS && $0.kind != "prompt" }
        let started = Date(timeIntervalSince1970: TimeInterval(startMS) / 1000)
        let last = turn.last
        let lastOutput = last.map { Date(timeIntervalSince1970: TimeInterval($0.ts) / 1000) } ?? started
        let tools = max(session.turnTools, turn.filter { $0.kind == "tool_call" }.count)
        // A subagent's ask: waiting for you, and who asks; the
        // approval card names the subagent. The open approval decides, by
        // its own entry, not whatever asked last.
        let waiting = session.state == SessionState.needsApproval
        if waiting, let approval, Self.asksForSubagent(approval, entries: entries) {
            return Self(what: String(localized: "waiting for you", comment: "Activity line"), turnStarted: started, tools: tools,
                        lastOutput: lastOutput, waitingForYou: true, note: String(localized: "subagent asks", comment: "Activity line: the open approval is a subagent's"))
        }
        // The agent only waits on its subagents (one of theirs is the last
        // entry): how many, never a task – each one's tile in the strip
        // says what it does.
        if let last, last.kind == "subagent" || !last.parent.isEmpty {
            let counted = turn.filter { $0.kind == "subagent" && $0.toolStatus != "completed" && $0.toolStatus != "failed" }.count
            let n = max(subagentsWorking ?? counted, 1)
            return Self(what: String(localized: "Waiting on \(n) subagents", comment: "Activity line: the agent only waits on its subagents"),
                        turnStarted: started, tools: tools, lastOutput: lastOutput, waitingForYou: waiting)
        }
        if waiting {
            return Self(what: String(localized: "waiting for you", comment: "Activity line"), turnStarted: started, tools: tools,
                        lastOutput: lastOutput, waitingForYou: true)
        }
        // The agent thinks: the line shows a joke word, VoiceOver “Thinking”.
        let thinking = Self(what: String(localized: "Thinking", comment: "Activity line"), thinking: true, turnStarted: started, tools: tools,
                            lastOutput: lastOutput)
        guard let last else {
            var empty = thinking
            empty.tools = 0
            return empty
        }
        switch last.kind {
        case "thought", "message", "prompt", "permission", "decision", "tool_failed":
            return thinking
        default:
            if last.toolStatus == "completed" || last.toolStatus == "failed" || last.toolKind == "think" { return thinking }
            if let w = last.sulkyWords(modelName: modelName) {
                // sulky's own tools by what they do (“Waiting for tax-tests”).
                let t = w.template
                return Self(what: t.text + w.agent, argument: t.subject, turnStarted: started, tools: tools, lastOutput: lastOutput)
            }
            let parts = ToolLine.split(stripGlyph(last.text))
            let what = verb(last.toolKind) ?? (parts.verb + (parts.arg.isEmpty ? "" : " %@"))
            // A command's title is the whole command (“npm test”).
            let argument = last.toolKind == "execute" ? stripGlyph(last.text) : parts.arg
            return Self(what: what, argument: argument, turnStarted: started, tools: tools, lastOutput: lastOutput)
        }
    }

    private static func verb(_ kind: String) -> String? {
        switch kind {
        case "edit": String(localized: "Editing %@", comment: "Activity line: the file in SF Mono")
        case "execute": String(localized: "Running %@", comment: "Activity line: the command in SF Mono")
        case "read": String(localized: "Reading %@", comment: "Activity line: the file in SF Mono")
        case "search": String(localized: "Searching %@", comment: "Activity line: the pattern in SF Mono")
        case "fetch": String(localized: "Fetching %@", comment: "Activity line: the URL in SF Mono")
        default: nil
        }
    }
}
