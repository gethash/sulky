import SulkyKit
import SwiftUI

/// The live strip above the cards (SubagentStrip): one tile per
/// subagent that runs or waits – also after the agent's turn ended, as a
/// background subagent works on alone – waiting ones first: what each
/// does right now, at a glance. One that ended leaves at once and counts
/// in “+n done”, which opens the Subagents list. A click or ↩ opens its
/// lane, Space a Quick Look, ← → move between tiles. Which tiles and in
/// what order is `StripTiles` in SulkyKit's Core; the words are
/// `StripWords`.
struct SubagentStrip: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @FocusState private var focus: String?
    @State private var quickLook: String?
    @State private var contentWidth: CGFloat = SubagentTile.width
    private static let moreWidth: CGFloat = 88

    var body: some View {
        let s = model.session
        // Cheap checks first: no clock and no tiles while no subagent
        // runs or waits.
        if !s.subagents.isEmpty, s.row?.ref == row.ref, s.subagents.contains(where: { !SubagentTree.ended($0.status) }) {
            // The time ticks each second while one runs or waits.
            TimelineView(.periodic(from: Date(timeIntervalSinceReferenceDate: 0), by: 1)) { ctx in
                let nowMs = Int((AppClock.fixed ?? ctx.date).timeIntervalSince1970 * 1000)
                let made = StripWords.tiles(subagents: s.subagents, entries: s.entries, turnRunning: s.turnRunning, nowMs: nowMs)
                if !made.tiles.isEmpty {
                    strip(made.tiles, more: made.moreDone, nowMs: nowMs)
                }
            }
        }
    }

    private func strip(_ tiles: [StripTile], more: Int, nowMs: Int) -> some View {
        let tileWidth = min(SubagentTile.width, contentWidth)
        let badgeWidth = min(Self.moreWidth, contentWidth)
        let fit = StripTiles.fit(tiles, moreDone: more, width: contentWidth, tileWidth: tileWidth,
                                 moreWidth: badgeWidth, spacing: Space.s2)
        return StripRows(spacing: Space.s2) {
            ForEach(fit.tiles) { t in
                tile(t, in: fit.tiles, nowMs: nowMs, width: tileWidth)
            }
            if fit.moreDone > 0 {
                Button { model.showSubagents = true } label: {
                    Text(StripWords.more(fit.moreDone))
                        .font(.style(.meta))
                        .foregroundStyle(Palette.dim)
                        .lineLimit(1)
                        .padding(.leading, 3)
                        .frame(width: badgeWidth, alignment: .leading)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(Text(StripWords.moreSpoken(fit.moreDone)))
                .accessibilityLabel(Text(StripWords.moreSpoken(fit.moreDone)))
                .accessibilityIdentifier("subagent.strip.more")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { contentWidth = max(1, $0) }
        .onChange(of: fit.tiles.map(\.id)) { _, visible in
            if let focus, !visible.contains(focus) { self.focus = visible.last }
            if let quickLook, !visible.contains(quickLook) { self.quickLook = nil }
        }
        .padding(.horizontal, Space.s6)
        .padding(.vertical, 3)
        .padding(.bottom, 4)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Subagents of this turn", comment: "VoiceOver: the live strip of subagents above the cards"))
        .accessibilityIdentifier("subagent.strip")
    }

    private func tile(_ t: StripTile, in tiles: [StripTile], nowMs: Int, width: CGFloat) -> some View {
        let s = model.session
        return SubagentTile(tile: t, nowMs: nowMs,
                            symbolKind: StripWords.symbolKind(t, entries: s.entries),
                            paths: model.pathDisplay(root: s.row?.workspace.path ?? ""),
                            inLane: model.focusedSubagent == t.id, focused: focus == t.id, availableWidth: width)
            .contentShape(RoundedRectangle(cornerRadius: SubagentTile.radius))
            .onTapGesture {
                focus = t.id
                model.focusSubagent(t.id)
            }
            .focusable()
            .focusEffectDisabled()
            .focused($focus, equals: t.id)
            .onKeyPress(keys: [.return, .space, .leftArrow, .rightArrow]) { press in
                switch StripWords.action(press.key, press.modifiers) {
                case .open?: model.focusSubagent(t.id)
                case .quickLook?: quickLook = quickLook == t.id ? nil : t.id
                case .move(let step)?:
                    guard let next = StripWords.neighbor(of: t.id, step, in: tiles.map(\.id)) else { return .handled }
                    focus = next
                case nil: return .ignored
                }
                return .handled
            }
            .subagentQuickLook(id: t.id, isPresented: Binding(get: { quickLook == t.id },
                                                              set: { quickLook = $0 ? t.id : (quickLook == t.id ? nil : quickLook) }))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: StripWords.spoken(t, nowMs: nowMs)))
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { model.focusSubagent(t.id) }
            .accessibilityAction(named: Text("Quick Look", comment: "VoiceOver action: a subagent's last steps in a popover")) { quickLook = t.id }
            .accessibilityIdentifier("subagent.strip.\(t.id)")
    }
}

/// Keep the same tile views as the strip reflows, so focus and Quick
/// Look stay attached to their tiles.
private struct StripRows: SwiftUI.Layout {
    let spacing: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        let frames = frames(width: width, subviews: subviews)
        return CGSize(width: frames.map(\.maxX).max() ?? 0, height: frames.map(\.maxY).max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let frames = frames(width: bounds.width, subviews: subviews)
        for (subview, rect) in zip(subviews, frames) {
            subview.place(at: CGPoint(x: bounds.minX + rect.minX, y: bounds.minY + rect.midY),
                          anchor: .leading, proposal: ProposedViewSize(rect.size))
        }
    }

    private func frames(width: CGFloat, subviews: Subviews) -> [CGRect] {
        let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
        // All the tiles use the same height. Center the text button.
        let rowHeight = sizes.map(\.height).max() ?? 0
        var x: CGFloat = 0
        var y: CGFloat = 0
        return sizes.map { size in
            if x > 0, x + size.width > width {
                x = 0
                y += rowHeight + spacing
            }
            let frame = CGRect(x: x, y: y + (rowHeight - size.height) / 2, width: size.width, height: size.height)
            x += size.width + spacing
            return frame
        }
    }
}

/// One tile of the strip: line 1 the dot, “↳” for a nested one, the task
/// and its time; line 2 what it does now. The states are the README's:
/// running on `fill-1`; waits on `raised` with a `line-strong` edge; ended
/// without fill behind a hairline, the task dim; the one in the lane with
/// a 1.5 pt `ink` ring on `window`.
struct SubagentTile: View {
    let tile: StripTile
    let nowMs: Int
    /// The kind whose symbol leads line 2 (`StripWords.symbolKind`).
    var symbolKind = ""
    /// Paths in the call on line 2 short (`PathDisplay`).
    var paths = PathDisplay()
    var inLane = false
    /// Keyboard focus: the focus ring around it.
    var focused = false
    var availableWidth: CGFloat = Self.width

    static let width: CGFloat = 230
    static let radius: CGFloat = Radius.row + 2

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Self.radius)
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                let dot = StripWords.dot(tile)
                Dot(color: dot.0, size: Layout.smallDot, hollow: dot.1)
                if tile.depth > 1 {
                    Text(verbatim: "↳").foregroundStyle(Palette.faint)
                }
                Text(verbatim: StripWords.task(tile))
                    .foregroundStyle(tile.ended ? Palette.dim : Palette.ink)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(verbatim: StripWords.time(tile, nowMs: nowMs))
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .monospacedDigit()
                    .fixedSize()
            }
            .font(.style(.body))
            .frame(height: 18)
            now
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
                .lineLimit(1)
                .frame(height: 16, alignment: .leading)
        }
        .padding(.vertical, 7)
        .padding(.horizontal, 10)
        .frame(width: availableWidth, alignment: .leading)
        .background(ground, in: shape)
        .overlay { edge(shape) }
        .overlay {
            if focused {
                RoundedRectangle(cornerRadius: Self.radius + 3)
                    .strokeBorder(Palette.focusRing, lineWidth: 2)
                    .padding(-3)
            }
        }
        .help(Text(verbatim: StripWords.task(tile)))
    }

    @ViewBuilder private var now: some View {
        switch tile.now {
        case .call(_, let text):
            let p = StripWords.call(text, kind: symbolKind)
            HStack(spacing: 6) {
                Image(systemName: toolSymbol(symbolKind))
                    .font(.system(size: 10))
                    .frame(width: 11)
                if !p.verb.isEmpty {
                    // Its whole width first, yet cut where it alone is
                    // too wide: the tile never grows past its frame.
                    Text(verbatim: p.verb)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .layoutPriority(1)
                }
                if !p.arg.isEmpty {
                    // Its paths short, cut further where the tile is narrow.
                    let levels = paths.textLevels(p.arg)
                    ViewThatFits(in: .horizontal) {
                        ForEach(levels.indices, id: \.self) { n in
                            Text(verbatim: levels[n])
                                .font(.system(size: 11, design: .monospaced))
                                .lineLimit(1)
                                .truncationMode(.tail)
                        }
                    }
                }
            }
        case .mcpAsk(let call):
            // An MCP tool's permission in the approval card's words.
            HStack(spacing: 6) {
                Image(systemName: toolSymbol(symbolKind))
                    .font(.system(size: 10))
                    .frame(width: 11)
                Text(verbatim: call.lineWords).truncationMode(.tail)
            }
        case .quiet(let since):
            Text(StripWords.quiet(sinceMs: since, nowMs: nowMs))
        case .report(let line):
            Text(verbatim: line).truncationMode(.tail)
        case .none:
            Color.clear.frame(height: 1)
        }
    }

    private var ground: Color {
        if inLane { return Palette.window }
        if tile.waits { return Palette.raised }
        if tile.ended { return .clear }
        return Palette.fill1
    }

    @ViewBuilder private func edge(_ shape: RoundedRectangle) -> some View {
        if inLane {
            shape.strokeBorder(Palette.ink, lineWidth: 1.5)
        } else if tile.waits {
            shape.strokeBorder(Palette.lineStrong, lineWidth: 1)
        } else if tile.ended {
            shape.strokeBorder(Palette.lineStrong, lineWidth: 0.5)
        }
    }
}

/// The strip's words and rules, without a view (tested in
/// `SubagentStripTests`).
enum StripWords {
    /// The strip's tiles, what runs or waits, and how many ended in the
    /// running turn (it starts at the agent's last prompt); after the turn,
    /// or without a prompt in the loaded entries, none count.
    static func tiles(subagents: [Subagent], entries: [Entry], turnRunning: Bool, nowMs: Int) -> (tiles: [StripTile], moreDone: Int) {
        guard !subagents.isEmpty else { return ([], 0) }
        let start = turnRunning ? TimelineLayout.turnBounds(entries)?.startMs ?? Int.max : Int.max
        return StripTiles.make(subagents: subagents, entries: entries, turnStartMs: start, nowMs: nowMs)
    }

    /// Whether the strip shows at all.
    static func visible(subagents: [Subagent], entries: [Entry], turnRunning: Bool, nowMs: Int) -> Bool {
        !tiles(subagents: subagents, entries: entries, turnRunning: turnRunning, nowMs: nowMs).tiles.isEmpty
    }

    /// How long it runs for, or ran: from its start to now or its end.
    static func seconds(_ t: StripTile, nowMs: Int) -> Int? {
        guard t.startedAt > 0 else { return nil }
        let end = t.ended && t.endedAt > 0 ? t.endedAt : nowMs
        return max(0, end - t.startedAt) / 1000
    }

    /// “40s”, “2m 10s”, “1h 5m”: empty without a start.
    static func time(_ t: StripTile, nowMs: Int) -> String {
        seconds(t, nowMs: nowMs).map(duration) ?? ""
    }

    /// Two units at most, narrow; German with a narrow no-break space
    /// before the unit, as `compactDuration` writes it.
    static func duration(_ seconds: Int) -> String {
        narrowDuration(seconds, units: [.hours, .minutes, .seconds], maximumUnitCount: 2)
    }

    /// The same time as VoiceOver says it: “2 minutes, 10 seconds”.
    static func spokenDuration(_ seconds: Int) -> String {
        Duration.seconds(max(0, seconds)).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .wide, maximumUnitCount: 2))
    }

    /// “no output for 1m 40s”.
    static func quiet(sinceMs: Int, nowMs: Int) -> String {
        String(localized: "no output for \(duration(max(0, nowMs - sinceMs) / 1000))",
               comment: "Subagent strip: a running subagent said nothing for a while")
    }

    /// The task, else a word for one without.
    static func task(_ t: StripTile) -> String {
        t.task.isEmpty ? String(localized: "Subagent", comment: "Subagent without a task") : t.task
    }

    /// A call's title as verb and argument: “Bash” and “grep -rn lineTax
    /// src”. A command is its whole title, as the activity line shows it.
    /// The strip shows calls, never decisions, so a “ · ” in a command or
    /// pattern stays in the argument.
    static func call(_ text: String, kind: String = "") -> (verb: String, arg: String) {
        let t = stripGlyph(text)
        if kind == "execute" { return ("", t) }
        let p = ToolLineParts.splitCall(t)
        return (p.verb, p.arg)
    }

    /// The symbol's kind: a permission names no tool kind in the tile, so
    /// the kind of the call that asks.
    static func symbolKind(_ t: StripTile, entries: [Entry]) -> String {
        if case .mcpAsk = t.now { return entries.last { $0.subagent == t.id && $0.kind == "permission" }?.toolKind ?? "other" }
        guard case .call(let kind, _) = t.now else { return "" }
        guard kind == "permission" else { return kind }
        return entries.last { $0.subagent == t.id && $0.kind == "permission" }?.toolKind ?? "other"
    }

    /// The dot: yellow while it is quiet, else the subagent's status dot.
    static func dot(_ t: StripTile) -> (Color, Bool) {
        if case .quiet = t.now { return (Palette.yellow, false) }
        return SubagentWords.dot(t.status)
    }

    /// “+1 done”.
    static func more(_ n: Int) -> String {
        String(localized: "+\(n) done", comment: "Subagent strip: ended subagents not shown as tiles; opens the Subagents list")
    }

    /// “1 more subagent done, show all”.
    static func moreSpoken(_ n: Int) -> String {
        n == 1 ? String(localized: "1 more subagent done, show all", comment: "VoiceOver: the strip's “+1 done”, which opens the Subagents list")
               : String(localized: "\(n) more subagents done, show all", comment: "VoiceOver: the strip's “+n done”, which opens the Subagents list")
    }

    /// VoiceOver: “Find every caller of lineTax(), waits for you, 2
    /// minutes, 10 seconds, now: Bash grep -rn lineTax src”.
    static func spoken(_ t: StripTile, nowMs: Int) -> String {
        var parts = [task(t), SubagentWords.status(t.status)]
        if let s = seconds(t, nowMs: nowMs) { parts.append(spokenDuration(s)) }
        switch t.now {
        case .call(_, let text):
            let p = call(text)
            let what = p.arg.isEmpty ? p.verb : p.verb + " " + p.arg
            parts.append(String(localized: "now: \(what)", comment: "VoiceOver: what a subagent of the strip does right now"))
        case .mcpAsk(let call):
            parts.append(String(localized: "now: \(call.lineWords)", comment: "VoiceOver: what a subagent of the strip does right now"))
        case .quiet(let since):
            parts.append(String(localized: "no output for \(spokenDuration(max(0, nowMs - since) / 1000))",
                                comment: "Subagent strip: a running subagent said nothing for a while"))
        case .report(let line): parts.append(line)
        case .none: break
        }
        return parts.joined(separator: ", ")
    }

    /// What a key on a focused tile does.
    enum Action: Equatable { case open, quickLook, move(Int) }

    static func action(_ key: KeyEquivalent, _ modifiers: EventModifiers) -> Action? {
        guard modifiers.intersection([.command, .option, .control, .shift]).isEmpty else { return nil }
        switch key {
        case .return: return .open
        case .space: return .quickLook
        case .leftArrow: return .move(-1)
        case .rightArrow: return .move(1)
        default: return nil
        }
    }

    /// The tile `step` places from `id`; nil past either end.
    static func neighbor(of id: String, _ step: Int, in ids: [String]) -> String? {
        guard let i = ids.firstIndex(of: id), ids.indices.contains(i + step) else { return nil }
        return ids[i + step]
    }
}
