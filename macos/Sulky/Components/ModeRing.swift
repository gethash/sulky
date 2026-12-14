import AppKit
import SulkyKit
import SwiftUI

/// The ring's logic without a view: its order, the words, which stop ⇧⇥
/// moves to, the harness modes outside the ring. The daemon resolves each
/// stop per harness (`SessionOptions.stops`); the app only shows them.
enum StopRing {
    static let order = [StopID.plan, StopID.ask, StopID.edits, StopID.auto]

    /// sulky's word for a stop, translated (the agent's mode ids are not).
    static func word(_ id: String) -> String {
        switch id {
        case StopID.plan: String(localized: "Plan", comment: "Mode ring: the stop that reads and plans, changes nothing")
        case StopID.ask: String(localized: "Ask", comment: "Menu: Inbox › Show")
        case StopID.edits: String(localized: "Edits", comment: "Mode ring: the stop where edits inside the worktree pass")
        case StopID.auto: String(localized: "Auto", comment: "Mode ring: the stop where nothing asks")
        default: id
        }
    }

    /// The stops in ring order as the daemon sends them.
    static func ring(_ stops: [Stop]) -> [Stop] {
        let known = order.compactMap { id in stops.first { $0.id == id } }
        return known.isEmpty ? stops : known
    }

    /// The stop ⇧⇥ (forward) or ⌥⇧⇥ moves to from `current`: the next one
    /// the harness can do and the project does not lock, wrapping from Auto
    /// to Plan. A mode outside the ring (`""`) starts before Plan.
    static func next(from current: String, in stops: [Stop], forward: Bool = true) -> Stop? {
        let ring = ring(stops)
        let n = ring.count
        guard n > 0 else { return nil }
        let start = ring.firstIndex { $0.id == current }
        for step in 1...n {
            let i: Int
            if let start {
                i = ((start + (forward ? step : -step)) % n + n) % n
            } else {
                i = forward ? step - 1 : n - step
            }
            let s = ring[i]
            if s.available, !s.locked, s.id != current { return s }
        }
        return nil
    }

    /// The values a stop's `mode` sets (“acceptEdits”, Codex's
    /// “collaboration_mode=plan mode=read-only” → plan, read-only).
    static func modeValues(_ mode: String) -> [String] {
        mode.split(separator: " ").compactMap { $0.split(separator: "=", maxSplits: 1).last.map(String.init) }
    }

    /// The harness's modes no stop sets: “More from Claude Code”
    /// (bypassPermissions, custom OpenCode agents) – never in the ring.
    static func otherModes(_ options: SessionOptions?) -> [OptionValue] {
        guard let options, let mode = options.options.first(where: { $0.kind == OptionKind.mode }) else { return [] }
        let used = Set(options.stops.flatMap { modeValues($0.mode) })
        return mode.values.filter { !used.contains($0.value) }
    }

    /// The harness mode a stop maps to, as the menu shows it in `dim`:
    /// “acceptEdits”, “auto · approvals off”.
    static func detail(_ s: Stop) -> String {
        guard s.id == StopID.auto else { return s.mode }
        let off = String(localized: "approvals off", comment: "Session header: the mode never asks")
        return s.mode.isEmpty ? off : "\(s.mode) · \(off)"
    }

    /// A row's accessory with the stop: “Edits · 40s”, only when the stop is
    /// not Ask; nil otherwise.
    static func rowWord(_ stop: String) -> String? {
        guard !stop.isEmpty, stop != StopID.ask else { return nil }
        return word(stop)
    }

    /// The mode line under the composer (Composer README): what each
    /// stop means. A mode outside the ring says nothing.
    static func meaning(_ stop: String) -> String? {
        switch stop {
        case StopID.plan: String(localized: "Plan · reads and plans, changes nothing · ends with Approve Plan",
                                 comment: "Composer: the mode line under the field in Plan")
        case StopID.ask: String(localized: "Ask · every edit, command and network call asks you first",
                                comment: "Composer: the mode line under the field in Ask")
        case StopID.edits: String(localized: "Edits · edits in the worktree pass · commands, network and outside paths still ask",
                                  comment: "Composer: the mode line under the field in Edits")
        case StopID.auto: String(localized: "Auto · approvals off · the project’s deny rules still hold",
                                 comment: "Composer: the mode line under the field in Auto")
        default: nil
        }
    }

    /// The mode line before the agent starts when no stop is chosen.
    static var ownModeLine: String {
        String(localized: "the agent’s own mode · ⇧⇥ picks Plan, Ask, Edits or Auto",
               comment: "Composer: the mode line before the agent starts, with no stop chosen")
    }
}

/// The mode button's ink step (“the less sulky asks, the more ink”): Plan a
/// 1 pt dashed `ink` outline, Ask the `line-strong` hairline, Edits filled
/// `fill-2`, Auto filled `ink` with `on-accent` text. No hue: colours are
/// states. A mode outside the ring looks like Ask.
struct StopInk: Equatable {
    enum Fill: Equatable { case none, fill2, ink }
    enum Outline: Equatable { case none, hairline, dashed }
    let fill: Fill
    let outline: Outline
    /// `on-accent` text and glyph on the `ink` fill.
    let inverted: Bool

    static func of(_ stop: String) -> StopInk {
        switch stop {
        case StopID.plan: StopInk(fill: .none, outline: .dashed, inverted: false)
        case StopID.edits: StopInk(fill: .fill2, outline: .none, inverted: false)
        case StopID.auto: StopInk(fill: .ink, outline: .none, inverted: true)
        default: StopInk(fill: .none, outline: .hairline, inverted: false)
        }
    }

    var text: Color { inverted ? Palette.onAccent : Palette.ink }

    var background: Color {
        switch fill {
        case .none: .clear
        case .fill2: Palette.fill2
        case .ink: Palette.ink
        }
    }
}

/// The mode button's own style: its shape (radius 6, as `.cx-mode`) with
/// the stop's ink step behind and around what it holds, and the text and
/// glyph in the step's colour (the glyphs are template images, so the
/// foreground tints them). The outline is drawn inside and takes no click.
struct StopInkStyle: ViewModifier {
    let stop: String
    static let shape = RoundedRectangle(cornerRadius: 6)

    func body(content: Content) -> some View {
        let ink = StopInk.of(stop)
        content
            .foregroundStyle(ink.text)
            .background(ink.background, in: Self.shape)
            .overlay {
                Group {
                    switch ink.outline {
                    case .none: EmptyView()
                    case .hairline: Self.shape.strokeBorder(Palette.lineStrong, lineWidth: 0.5)
                    case .dashed: Self.shape.strokeBorder(Palette.ink, style: StrokeStyle(lineWidth: 1, dash: [3, 3]))
                    }
                }
                .allowsHitTesting(false)
            }
    }
}

/// The agent moved the stop by itself (Exit Plan): what it was and what it
/// is now, until the next prompt.
struct AgentSwitch: Equatable {
    let from: String
    let to: String
}

// MARK: - Glyphs

/// The four stops' glyphs, drawn by sulky so they read as one family:
/// Plan two bars, Ask one chevron, Edits two, Auto three (3-symbols.md).
nonisolated struct StopGlyph: Shape {
    let id: String

    func path(in rect: CGRect) -> Path {
        // The boards' paths on a 24 pt grid.
        let s = min(rect.width, rect.height) / 24
        let o = CGPoint(x: rect.midX - 12 * s, y: rect.midY - 12 * s)
        func p(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: o.x + x * s, y: o.y + y * s) }
        var path = Path()
        func chevron(_ x: CGFloat, width: CGFloat) {
            path.move(to: p(x, 6))
            path.addLine(to: p(x + width, 12))
            path.addLine(to: p(x, 18))
        }
        switch id {
        case StopID.plan:
            path.move(to: p(9, 6.5)); path.addLine(to: p(9, 17.5))
            path.move(to: p(15, 6.5)); path.addLine(to: p(15, 17.5))
        case StopID.edits:
            chevron(5.5, width: 6)
            chevron(12.5, width: 6)
        case StopID.auto:
            chevron(2.5, width: 5)
            chevron(9.5, width: 5)
            chevron(16.5, width: 5)
        default:
            chevron(9.5, width: 6)
        }
        return path
    }
}

/// A stop's glyph at 11 pt in the current foreground; a locked stop shows
/// the `lock` symbol instead.
struct StopIcon: View {
    let id: String
    var locked = false
    var size: CGFloat = 11

    var body: some View {
        Group {
            if locked {
                Image(systemName: "lock").font(.system(size: size - 1, weight: .medium))
            } else {
                StopGlyph(id: id).stroke(style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round))
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    /// The glyph as a template image, for menu items (a menu draws only
    /// images and text).
    static func image(_ id: String, locked: Bool = false) -> NSImage {
        let key = locked ? "lock" : id
        if let cached = cache[key] { return cached }
        let renderer = ImageRenderer(content: StopIcon(id: id, locked: locked, size: 13).foregroundStyle(.black).padding(1))
        renderer.scale = 2
        let image = renderer.nsImage ?? NSImage()
        image.isTemplate = true
        cache[key] = image
        return image
    }

    private static var cache: [String: NSImage] = [:]
}

// MARK: - The ring

/// The four stops in a capsule on `raised`, the current one in `accent`
/// with `on-accent` text; a stop the harness cannot do struck through, a
/// locked one with a lock.
struct ModeRing: View {
    let stops: [Stop]
    let current: String
    /// A stop's 22 pt capsule in 3 pt of padding.
    static let height: CGFloat = 28

    var body: some View {
        HStack(spacing: 2) {
            ForEach(StopRing.ring(stops), id: \.id) { s in
                let on = s.id == current
                HStack(spacing: 5) {
                    StopIcon(id: s.id, locked: s.locked)
                    Text(verbatim: StopRing.word(s.id)).strikethrough(!s.available)
                }
                .font(.style(on ? .section : .meta))
                .foregroundStyle(on ? Palette.onAccent : s.available ? Palette.dim : Palette.faint)
                .padding(.horizontal, 10)
                .frame(height: Self.height - 6)
                .background(on ? Palette.accent : .clear, in: Capsule())
            }
        }
        .padding(3)
        .background(Palette.raised, in: Capsule())
        .overlay(Capsule().strokeBorder(Palette.lineStrong, lineWidth: 0.5))
        .shadow(color: .black.opacity(0.12), radius: 8, y: 2)
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Mode ring", comment: "Mode ring: VoiceOver"))
        .accessibilityValue(Text(verbatim: StopRing.word(current)))
    }
}

/// The ring above the composer for 1.5 s after ⇧⇥, at the button's left
/// edge and `gap` above the composer's top. It lies over what is above the
/// composer, never over the text or the status line (as an overlay of the
/// button it sat on the status line, under the model and effort menus). It
/// only fades in and out (not with Reduce Motion), and takes no clicks.
struct ModeRingOverlay: View {
    let model: SessionModel
    static let gap: CGFloat = 8
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let stops = model.stops
        ZStack(alignment: .bottomLeading) {
            if model.ringShown, !stops.isEmpty {
                ModeRing(stops: stops, current: model.currentStop)
                    .transition(.opacity)
            }
        }
        .frame(height: ModeRing.height, alignment: .bottomLeading)
        .offset(y: -(ModeRing.height + Self.gap))
        .animation(Motion.animation(reduced: reduceMotion), value: model.ringShown)
        .allowsHitTesting(false)
    }
}

// MARK: - The mode button

/// The mode button: the stop's glyph and word in its ink step
/// (`StopInkStyle`), “⇧⇥” beside it. A click opens the menu: the ring's four stops with the
/// harness mode each maps to, the harness's other modes, and the project's
/// default stop. The ring itself is `ModeRingOverlay`, above the composer.
///
/// The button is as wide as the widest stop's word, so a switch moves
/// nothing beside it; the stop before the agent switched by itself is in the
/// tooltip (the foot line says it too).
struct StopButton: View {
    let model: SessionModel

    var body: some View {
        // Laid out from the last stops seen while this session's load; the
        // menu offers only this session's own.
        let layout = model.buttonStops
        if !layout.isEmpty {
            let current = model.currentStop
            let word = current.isEmpty ? (model.session?.mode ?? "") : StopRing.word(current)
            HStack(spacing: 6) {
                ZStack {
                    // Every stop's word, unseen: they hold the button's
                    // width, with the padding the menu's own title needs.
                    ForEach(StopRing.ring(layout), id: \.id) { s in
                        Self.label(StopRing.word(s.id), glyph: s.id).hidden()
                    }
                    if current.isEmpty { Self.label(word, glyph: current).hidden() }
                    // Drawn here, not by the menu: a borderless menu's title
                    // is AppKit's and keeps the label colour, so Auto's
                    // on-accent word would not show (StopInkStyle).
                    Self.label(word, glyph: current).accessibilityHidden(true)
                }
                .font(.style(.meta).weight(.medium))
                .padding(.horizontal, 12)
                .frame(height: 22)
                // The menu fills the button: all of it takes the click.
                .overlay { menu(model.stops, current: current, word: word) }
                .contentShape(StopInkStyle.shape)
                .modifier(StopInkStyle(stop: current))
                Text(verbatim: AppCommand.command(.nextStop).shortcut?.display ?? "⇧⇥")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .accessibilityHidden(true)
            }
        }
    }

    /// The button's face: the stop's glyph and word (also the start mode's,
    /// StartPickers).
    static func label(_ word: String, glyph: String) -> some View {
        Label {
            Text(verbatim: word)
        } icon: {
            Image(nsImage: StopIcon.image(glyph))
        }
    }

    private func menu(_ stops: [Stop], current: String, word: String) -> some View {
        let harness = harnessName(model.session?.harness ?? "")
        let others = StopRing.otherModes(model.options)
        let guarded = model.options?.guarded == true
        let mode = model.options?.options.first { $0.kind == OptionKind.mode }
        let menu = Menu {
            Section(String(localized: "Ring · ⇧⇥", comment: "Mode menu head")) {
                ForEach(StopRing.ring(stops), id: \.id) { s in
                    Toggle(isOn: Binding(get: { s.id == current }, set: { _ in
                        if s.id != current { Task { await model.setStop(s.id) } }
                    })) {
                        Label {
                            Text(verbatim: StopRing.word(s.id))
                            Text(verbatim: StopRing.detail(s))
                        } icon: {
                            Image(nsImage: StopIcon.image(s.id, locked: s.locked))
                        }
                    }
                    .disabled(!s.available)
                }
            }
            if !others.isEmpty, let mode {
                Section(String(localized: "More from \(harness)", comment: "Mode menu: the harness's other modes")) {
                    ForEach(others, id: \.value) { v in
                        Button {
                            Task { await model.configure(kind: OptionKind.mode, value: v.value) }
                        } label: {
                            Text(verbatim: v.name.isEmpty ? v.value : v.name)
                            if guarded, !v.asks {
                                Text("confirms each time", comment: "Mode menu: a mode that stops asking")
                            }
                        }
                        .disabled(v.value == mode.current)
                    }
                }
            }
            if !current.isEmpty {
                Divider()
                Toggle(isOn: Binding(get: { model.projectStop == current }, set: { _ in
                    if model.projectStop != current { Task { await model.setProjectStop(current) } }
                })) {
                    Text("Start new agents in \(StopRing.word(current))", comment: "Mode menu: make this stop the project's default")
                    Text("per project", comment: "Mode menu: the default stop is set per project")
                }
            }
        } label: {
            // Unseen: the word is drawn under the menu, which only takes the click.
            Self.label(word, glyph: current).hidden()
        }
        return menu
            .menuStyle(.button)
            .buttonStyle(.borderless)
            .menuIndicator(.hidden)
            .font(.style(.meta).weight(.medium))
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .help(help(word))
            .accessibilityLabel(Text("Mode, \(word)", comment: "Mode button: VoiceOver"))
            .accessibilityValue(Text(verbatim: was ?? ""))
            .accessibilityIdentifier("composer.mode")
    }

    /// “was Plan” after the agent switched by itself.
    private var was: String? {
        model.agentSwitch.map { String(localized: "was \(StopRing.word($0.from))", comment: "Mode button: the stop before the agent switched by itself") }
    }

    /// “Mode: Edits (⇧⇥ next)”, and after the agent switched by itself
    /// “ · was Plan”.
    private func help(_ word: String) -> String {
        let mode = String(localized: "Mode: \(word) (⇧⇥ next)", comment: "Mode button tooltip")
        guard let was else { return mode }
        return mode + " · " + was
    }
}

/// The line under the composer after the agent switched by itself: who did
/// it, dismissed by the next prompt.
struct AgentSwitchLine: View {
    let change: AgentSwitch

    var body: some View {
        HStack(spacing: 6) {
            Dot(color: Palette.stateRunning)
            Text(verbatim: Self.text(change))
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .accessibilityElement(children: .combine)
    }

    static func text(_ c: AgentSwitch) -> String {
        let to = StopRing.word(c.to)
        return c.from == StopID.plan
            ? String(localized: "the agent switched to \(to) after you approved the plan", comment: "Mode ring: the agent left plan mode after the approval")
            : String(localized: "the agent switched to \(to)", comment: "Mode ring: the agent changed its mode by itself")
    }
}
