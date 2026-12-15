import AppKit
import SulkyKit
import SwiftUI

/// The menu bar item: a small tile of the app icon as a template image –
/// the s on the left, the waiting count top right, the cursor along the
/// bottom right. Calm is an outline; something needs you turns it solid
/// with s, count and cursor cut out; “!” when the daemon is down. The
/// cursor's five dots fill, one per full 20 %, with the share of the
/// window the tile follows: the binding
/// window of the tightest account (`PlanAccount.tightest`, `shown`) – a
/// week too, Antigravity CLI's at 87 % running out before Claude Code's
/// five hours would. Solid when no share is known (API keys only, no
/// report, or Claude not near the limit, where it names none). A report
/// older than ten minutes dims the icon; at the limit the reset time
/// stands beside it. Never a color in the menu bar.
struct MenuBarLabel: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        // Redrawn once a minute too (`planTick`): a report grows stale and a
        // reset passes without an event.
        let _ = model.planTick
        let down = !model.isOnline && model.connection != .connecting
        let count = model.needsYou.count
        let accounts = down ? [] : model.planAccounts
        let tight = PlanAccount.tightest(accounts)
        let shown = tight?.shown
        let limit = shown?.limitReached == true ? shown?.reset : nil
        HStack(spacing: 4) {
            Image(nsImage: MenuBarMeter.image(count: down ? "!" : count > 0 ? (count > 99 ? "99" : "\(count)") : "",
                                              dots: shown?.limitReached == true ? MeterDots.count : MeterDots.filled(share: shown?.used)))
                .opacity(shown?.stale == true ? 0.45 : 1)
            if let limit, count == 0 { Text(verbatim: shown?.time(limit) ?? "") }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: Self.label(down: down, count: count, five: shown,
                                                      account: accounts.count > 1 ? tight?.name : nil,
                                                      group: shown.flatMap { tight?.groupName(of: $0) })))
    }

    /// “sulky: 3 need you, 5-hour window 62 percent” (UsageMeter). With
    /// several accounts `account` names the one the tile shows: “sulky: 3
    /// need you, Claude Code 5-hour window 62 percent”, “sulky: 2 need you,
    /// Antigravity CLI week 87 percent”. `five` is the window shown (the
    /// binding one, `PlanAccount.shown`), `group` its model group when the
    /// words name it: “sulky: Claude Code Opus week limit reached, resets
    /// Mon 09:00”.
    static func label(down: Bool, count: Int, five: PlanPace?, account: String? = nil, group: String? = nil) -> String {
        if down { return String(localized: "sulky: daemon not reachable", comment: "Menu bar item for VoiceOver") }
        var parts = [count == 0 ? String(localized: "sulky: nothing waits", comment: "Menu bar item for VoiceOver")
                                : String(localized: "sulky: \(count) need you", comment: "Menu bar item for VoiceOver")]
        if let five {
            // The main five hours and week keep their words; a group, a day
            // or another window goes by its spoken name.
            let length = group == nil ? Int(five.length ?? 0) : 0
            let window = five.spoken(group: group)
            if five.limitReached, let reset = five.reset {
                let at = five.time(reset)
                switch (account, length) {
                case (nil, 5 * 3600):
                    parts.append(String(localized: "5-hour limit reached, resets \(at)", comment: "Menu bar item for VoiceOver"))
                case (nil, 7 * 86400):
                    parts.append(String(localized: "weekly limit reached, resets \(at)", comment: "Menu bar item for VoiceOver"))
                case (let name?, 5 * 3600):
                    parts.append(String(localized: "\(name) 5-hour limit reached, resets \(at)",
                                        comment: "Menu bar item for VoiceOver: the account at its limit (Codex), then the reset"))
                case (let name?, 7 * 86400):
                    parts.append(String(localized: "\(name) weekly limit reached, resets \(at)",
                                        comment: "Menu bar item for VoiceOver: the account at its limit (Codex), then the reset"))
                case (nil, _):
                    parts.append(String(localized: "\(window) limit reached, resets \(at)",
                                        comment: "Menu bar item for VoiceOver: the window at its limit (Opus week, day), then the reset"))
                case (let name?, _):
                    parts.append(String(localized: "\(name) \(window) limit reached, resets \(at)",
                                        comment: "Menu bar item for VoiceOver: the account (Claude Code), the window at its limit (Opus week), then the reset"))
                }
            } else if let used = five.used {
                let n = Int((used * 100).rounded())
                switch (account, length) {
                case (nil, 5 * 3600):
                    parts.append(String(localized: "5-hour window \(n) percent", comment: "Menu bar item for VoiceOver"))
                case (let name?, 5 * 3600):
                    parts.append(String(localized: "\(name) 5-hour window \(n) percent",
                                        comment: "Menu bar item for VoiceOver: the account the tile shows (Claude Code), then its share"))
                case (nil, _):
                    parts.append(String(localized: "\(window) \(n) percent",
                                        comment: "Menu bar item for VoiceOver: the window the tile shows (week, Opus week), then its share"))
                case (let name?, _):
                    parts.append(String(localized: "\(name) \(window) \(n) percent",
                                        comment: "Menu bar item for VoiceOver: the account the tile shows (Antigravity CLI), its window (week), then its share"))
                }
            }
            if five.stale {
                parts.append(String(localized: "usage data is \(compactDuration(Int(five.now.timeIntervalSince(five.reportedAt)))) old", comment: "Menu bar item for VoiceOver"))
            }
        }
        return parts.joined(separator: ", ")
    }
}

/// Draws the tile of board “The menu bar meter” in the mark's units (view
/// box 11 28.5 61 40, 24.4 × 16 pt): the logo's dots in one colour, no
/// glow and no unlit dots. The s is the first cell's lit dots; the cursor
/// is the second cell's bottom row, whose five dots are the meter.
enum MenuBarMeter {
    nonisolated static let box = CGRect(x: 11, y: 28.5, width: 61, height: 40)
    /// A lit dot's radius (dot 3.84 at pitch 4.8).
    nonisolated static let dot: CGFloat = 1.92
    /// A cursor dot not yet filled: a ring stroked on its centre line.
    nonisolated static let ring: CGFloat = 1.47
    nonisolated static let ringStroke: CGFloat = 0.9
    /// The count, centred over the cursor, on this baseline.
    nonisolated static let countCenter = CGPoint(x: 54.98, y: 52.3)

    /// `dots`: how many of the cursor's five dots are filled
    /// (`MeterDots.filled`), nil for a solid cursor (no share known).
    /// AppKit may draw the image on any thread: the paths are built
    /// here, and nothing of the main actor is used inside the handler.
    static func image(count: String, dots: Int? = nil) -> NSImage {
        let size = NSSize(width: 24.4, height: 16)
        let grid = DotGrid.menuBarTile
        let filled = min(MeterDots.count, max(0, dots ?? MeterDots.count))
        let lit = CGMutablePath(), rings = CGMutablePath()
        func circle(_ c: CGPoint, _ r: CGFloat) -> CGRect { CGRect(x: c.x - r, y: c.y - r, width: 2 * r, height: 2 * r) }
        for d in DotMark.s {
            lit.addEllipse(in: circle(grid.center(cell: 0, column: d.column, row: d.row), dot))
        }
        for (i, d) in DotMark.cursor.enumerated() {
            let c = grid.center(cell: 1, column: d.column, row: d.row)
            if i < filled { lit.addEllipse(in: circle(c, dot)) } else { rings.addEllipse(in: circle(c, ring)) }
        }
        let litPath = FrozenPath(lit), ringPath = FrozenPath(rings)
        let box = Self.box, ringStroke = Self.ringStroke, countCenter = Self.countCenter
        let image = NSImage(size: size, flipped: true) { @Sendable _ in
            guard let ctx = NSGraphicsContext.current?.cgContext else { return false }
            let scale = size.height / box.height
            ctx.scaleBy(x: scale, y: scale)
            ctx.translateBy(x: -box.minX, y: -box.minY)
            ctx.setFillColor(NSColor.black.cgColor)
            ctx.setStrokeColor(NSColor.black.cgColor)
            if count.isEmpty {
                ctx.addPath(CGPath(roundedRect: box.insetBy(dx: 1.3, dy: 1.3), cornerWidth: 7.7, cornerHeight: 7.7, transform: nil))
                ctx.setLineWidth(2.6)
                ctx.strokePath()
            } else {
                ctx.addPath(CGPath(roundedRect: box, cornerWidth: 9, cornerHeight: 9, transform: nil))
                ctx.fillPath()
                // s, cursor and count are cut out: the fill is the signal.
                ctx.setBlendMode(.destinationOut)
            }
            ctx.addPath(litPath.path)
            ctx.fillPath()
            ctx.addPath(ringPath.path)
            ctx.setLineWidth(ringStroke)
            ctx.strokePath()
            if !count.isEmpty {
                let font = NSFont.systemFont(ofSize: 17, weight: .semibold)
                let text = NSAttributedString(string: count, attributes: [.font: font, .foregroundColor: NSColor.black])
                let width = text.size().width
                NSGraphicsContext.saveGraphicsState()
                NSGraphicsContext.current?.compositingOperation = .destinationOut
                text.draw(at: NSPoint(x: countCenter.x - width / 2, y: countCenter.y - font.ascender))
                NSGraphicsContext.restoreGraphicsState()
            }
            return true
        }
        image.isTemplate = true
        return image
    }
}

/// An immutable path, safe to read on the thread AppKit draws on.
nonisolated struct FrozenPath: @unchecked Sendable {
    let path: CGPath
    init(_ path: CGPath) { self.path = path.copy() ?? path }
}

/// The menu: Needs you with one quick action per approval, the
/// plan limits once per account (`account.usage`), what API keys cost, the
/// ways into the app, the daemon, Quit.
struct MenuBarContent: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openWindow) private var openWindow
    @State private var spend: (today: Double, week: Double, currency: String)?
    /// The row ↑↓ moves to.
    @State private var selected: Int?
    @State private var optionDown = false
    @FocusState private var focused: Bool
    /// The scrolling part's and the foot's natural heights, measured.
    @State private var upperHeight: CGFloat = 0
    @State private var footHeight: CGFloat = 0
    /// The usable height of the screen the menu opens on; a gallery scene
    /// passes a short one.
    var screenHeight: CGFloat?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if daemonDown {
                down
            } else {
                // The part that grows with the accounts scrolls once the
                // menu would outgrow the screen; the foot, Quit at its end,
                // stays where it is.
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) { upper }
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { upperHeight = $0 }
                }
                .scrollBounceBehavior(.basedOnSize)
                .frame(height: upperHeight > 0 ? scrollHeight : nil)
                VStack(alignment: .leading, spacing: 0) { foot }
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { footHeight = $0 }
            }
        }
        .padding(.horizontal, Space.s4)
        .padding(.vertical, Space.s3)
        // Daemon down: three short lines need no 380 pt.
        .frame(width: daemonDown ? 300 : 380)
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(.downArrow) { move(1) }
        .onKeyPress(.upArrow) { move(-1) }
        .onKeyPress(.return) {
            guard let e = selectedEntry else { return .ignored }
            open(e.workspace)
            return .handled
        }
        .onKeyPress(characters: CharacterSet(charactersIn: "ax")) { press in
            guard let e = selectedEntry, let a = e.approvals.first(where: \.isOpen) else { return .ignored }
            let d = press.characters == "a" ? Decision.allowOnce : Decision.rejectOnce
            guard model.canQuickDecide(a, d) else { return .ignored }
            Task { await model.decide(a, decision: d) }
            return .handled
        }
        .onModifierKeysChanged(mask: .option) { _, keys in optionDown = keys.contains(.option) }
        .onAppear { focused = true }
        .task { await loadSpend() }
    }

    private var daemonDown: Bool { !model.isOnline && model.connection != .connecting }

    /// The scrolling part's height: all of it while the menu fits the screen.
    private var scrollHeight: CGFloat {
        MenuBarFit.scrollHeight(content: upperHeight, pinned: footHeight, padding: 2 * Space.s3,
                                screen: screenHeight ?? NSScreen.main?.visibleFrame.height ?? 800)
    }

    /// Needs you, the plan limits per account, silent harnesses, API keys.
    @ViewBuilder private var upper: some View {
        needsYou
        ForEach(model.planAccounts) { a in
            divider
            PlanSection(account: a, paused: model.inbox)
        }
        // Harnesses that report no plan windows close the part, beside accounts with windows too.
        if !model.silentHarnesses.isEmpty {
            divider
            VStack(alignment: .leading, spacing: 4) {
                ForEach(model.silentHarnesses, id: \.self) { h in
                    Text("No plan limits from \(harnessName(h))", comment: "Sidebar foot: a harness that reports no plan windows")
                }
            }
            .font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        if let spend, spend.week > 0 {
            divider
            apiKeys(spend)
        }
    }

    /// The ways into the app, the daemon, Quit: always on the screen.
    @ViewBuilder private var foot: some View {
        divider
        commands
        divider
        HStack(spacing: Space.s2) {
            Dot(color: Palette.ok, size: Layout.smallDot)
            Text(verbatim: model.menuDaemonLine).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
        }
        .padding(.vertical, 6)
        // With ⌥ held: Quit and Stop Daemon, as in the sulky menu.
        if optionDown, !model.settings.useExternalDaemon {
            item(LocalizedStringResource("Quit and Stop Daemon", comment: "Menu: the ⌥ alternate of Quit"), symbol: "power", shortcut: "⌥⌘Q") {
                AppCommand.command(.quitAndStopDaemon).run(model)
            }
            .keyboardShortcut("q", modifiers: [.command, .option])
        } else {
            item(LocalizedStringResource("Quit sulky", comment: "Menu bar"), symbol: "power", shortcut: "⌘Q") { NSApp.terminate(nil) }
                .keyboardShortcut("q")
        }
    }

    private var rows: [InboxEntry] { Array(model.needsYou.prefix(6)) }

    private var selectedEntry: InboxEntry? {
        guard let i = selected, rows.indices.contains(i) else { return nil }
        return rows[i]
    }

    private func move(_ by: Int) -> KeyPress.Result {
        guard !rows.isEmpty else { return .ignored }
        selected = min(max((selected ?? (by > 0 ? -1 : rows.count)) + by, 0), rows.count - 1)
        return .handled
    }

    private var divider: some View {
        Rectangle().fill(Palette.line).frame(height: 1).padding(.vertical, 6)
    }

    @ViewBuilder private var needsYou: some View {
        HStack {
            Text("Needs you", comment: "Menu bar").font(.style(.section)).foregroundStyle(Palette.ink)
            Spacer()
            Text(verbatim: "\(model.needsYou.count)").font(.style(.section)).monospacedDigit()
                .foregroundStyle(model.needsYou.isEmpty ? Palette.dim : Palette.attention)
        }
        .padding(.bottom, 4)
        if model.needsYou.isEmpty {
            Text("Nothing waits for you", comment: "Menu bar").font(.style(.body)).foregroundStyle(Palette.dim).padding(.vertical, 4)
        }
        ForEach(Array(rows.enumerated()), id: \.element.id) { i, entry in
            MenuInboxRow(entry: entry, selected: selected == i) { open(entry.workspace) }
        }
        if model.needsYou.count > 6 {
            Button { open(nil) } label: {
                Text("and \(model.needsYou.count - 6) more – open sulky", comment: "Menu bar").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .buttonStyle(.plain)
            .padding(.top, 4)
        }
    }

    private func apiKeys(_ s: (today: Double, week: Double, currency: String)) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                Text("API keys", comment: "Menu bar section").font(.style(.section)).foregroundStyle(Palette.dim)
                Spacer()
                Text("reported by the harness", comment: "Menu bar: where API-key money comes from").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .padding(.bottom, 2)
            KeyValue(key: LocalizedStringResource("Today", comment: "Menu bar: API-key spend")) {
                Text(verbatim: s.today.formatted(.currency(code: s.currency))).foregroundStyle(Palette.money)
            }
            KeyValue(key: LocalizedStringResource("This week", comment: "Menu bar: API-key spend")) {
                Text(verbatim: s.week.formatted(.currency(code: s.currency))).foregroundStyle(Palette.money)
            }
        }
        .font(.style(.body))
    }

    @ViewBuilder private var commands: some View {
        item(LocalizedStringResource("Open sulky", comment: "Menu bar"), symbol: "macwindow", shortcut: "⌘O") { open(nil) }
            .keyboardShortcut("o")
        if AppCommand.command(.usage).ready {
            item(LocalizedStringResource("Usage…", comment: "Menu bar"), symbol: "chart.bar", shortcut: AppCommand.command(.usage).shortcut?.display ?? "") { AppCommand.command(.usage).run(model) }
        }
        item(LocalizedStringResource("Open TUI in Terminal", comment: "Menu bar"), symbol: "terminal") {
            DaemonService.openTUI(sulkyHome: model.settings.sulkyHome, external: model.settings.useExternalDaemon)
        }
        item(LocalizedStringResource("Open Log", comment: "Menu bar"), symbol: "doc.text") { DaemonService.openLog(sulkyHome: model.settings.sulkyHome) }
    }

    /// Daemon down: the reason, Restart Daemon, Open Log.
    @ViewBuilder private var down: some View {
        HStack(spacing: Space.s2) {
            Dot(color: Palette.red)
            Text("daemon not reachable – retrying", comment: "Menu bar").font(.style(.body)).foregroundStyle(Palette.ink)
        }
        .padding(.vertical, 4)
        divider
        if !model.settings.useExternalDaemon {
            item(LocalizedStringResource("Restart Daemon", comment: "Menu bar"), symbol: "arrow.clockwise") { model.restartDaemon() }
        }
        item(LocalizedStringResource("Open Log", comment: "Menu bar"), symbol: "doc.text") { DaemonService.openLog(sulkyHome: model.settings.sulkyHome) }
    }

    private func item(_ title: LocalizedStringResource, symbol: String, shortcut: String = "", action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: Space.s2) {
                Image(systemName: symbol).frame(width: 16).foregroundStyle(Palette.dim)
                Text(title).foregroundStyle(Palette.ink)
                Spacer()
                if !shortcut.isEmpty { Text(verbatim: shortcut).foregroundStyle(Palette.dim) }
            }
            .font(.style(.body))
            .frame(maxWidth: .infinity, minHeight: 26, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    /// What sessions billed per API key cost today and this week, over all
    /// projects (`project.usage`; subscriptions never show dollars).
    private func loadSpend() async {
        guard model.isOnline else { return }
        let cal = Calendar.current
        let now = Date()
        let today = Int(cal.startOfDay(for: now).timeIntervalSince1970 * 1000)
        let week = Int((cal.dateInterval(of: .weekOfYear, for: now)?.start ?? now).timeIntervalSince1970 * 1000)
        var t = 0.0, w = 0.0, currency = "USD"
        for p in model.projects {
            for (since, today) in [(week, false), (today, true)] {
                guard let r = try? await model.client.call(SulkyMethods.projectUsage, ProjectUsageParams(project: p.id, since: since)) else { continue }
                for row in r.rows where row.authMode == "api_key" {
                    if !row.currency.isEmpty { currency = row.currency }
                    if today { t += row.cost } else { w += row.cost }
                }
            }
        }
        spend = (t, w, currency)
    }

    private func open(_ ref: String?) {
        openWindow(id: "main")
        NSApp.activate()
        if let ref {
            model.view = .inbox
            model.choose(.entry(ref))
        }
    }
}

/// A row of Needs you in the menu: dot, ref, the ask; Allow Once for an
/// approval the menu can settle.
struct MenuInboxRow: View {
    @Environment(AppModel.self) private var model
    let entry: InboxEntry
    var selected = false
    let open: () -> Void

    var body: some View {
        let ask = Ask.of(entry)
        HStack(spacing: Space.s2) {
            StateDot(state: entry.state)
            // A long title truncates: it goes before the ask, but the ask
            // keeps its minimum and Allow Once its whole width.
            Text(verbatim: model.title(of: entry.workspace)).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .lineLimit(1).truncationMode(.tail)
                .layoutPriority(1)
            // An approval shows its command; everything else its ask label.
            Group {
                if let a = entry.approvals.first(where: \.isOpen) {
                    // An MCP call is words, not a command.
                    if let call = a.mcpCall {
                        Text(verbatim: call.words).foregroundStyle(Palette.dim)
                    } else {
                        Text(verbatim: stripGlyph(a.detail.isEmpty ? a.title : a.detail)).font(.style(.code)).foregroundStyle(Palette.dim)
                    }
                } else {
                    // Everything but an approval shows its whole
                    // ask in dim; the name is the row's only weight.
                    AskLine(label: entry.state == SessionState.awaitingInput ? nil : ask.label, detail: ask.detail, labelColor: Palette.dim)
                }
            }
            .lineLimit(1)
            .frame(minWidth: 60, maxWidth: .infinity, alignment: .leading)
            if let a = entry.approvals.first(where: \.isOpen) {
                Group {
                    if model.canQuickDecide(a, Decision.allowOnce) {
                        Button { Task { await model.decide(a, decision: Decision.allowOnce) } } label: { Text("Allow Once", comment: "Menu bar quick action") }
                            .buttonStyle(.borderedProminent)
                            .controlSize(.small)
                    } else {
                        Button { open() } label: { Text("Open", comment: "Menu bar") }.controlSize(.small)
                    }
                }
                .fixedSize()
                .layoutPriority(2)
            }
        }
        .frame(minHeight: 28)
        .padding(.horizontal, 6)
        .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .padding(.horizontal, -6)
        .contentShape(Rectangle())
        .onTapGesture(perform: open)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("menubar.row." + entry.workspace)
        .accessibilityAction(named: Text("Open", comment: "Menu bar")) { open() }
        .accessibilityActions {
            if let a = entry.approvals.first(where: \.isOpen) {
                if model.canQuickDecide(a, Decision.allowOnce) {
                    Button { Task { await model.decide(a, decision: Decision.allowOnce) } } label: { Text("Allow Once", comment: "Menu bar quick action") }
                }
                if model.canQuickDecide(a, Decision.rejectOnce) {
                    Button { Task { await model.decide(a, decision: Decision.rejectOnce) } } label: { Text("Deny", comment: "Notification action") }
                }
            }
        }
    }
}
