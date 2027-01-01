import AppKit
import Observation
import SulkyKit
import SwiftUI

/// What the panel does: ⌘K and `/` the palette, ⌘P Quick Open. One panel
/// for both, in one place; ⇧⌘F is the files sidebar's Search
/// lens.
enum PaletteMode { case commands, quickOpen }

/// ⌘K or `/` (CommandPalette README): one field over the window
/// to run any action, jump to any workspace or project, open a Settings
/// pane, or find words in every transcript. ⌘P opens the same panel for
/// files (its state stays in `FileBrowserModel`). A floating panel of
/// its own, a child of the main window, that closes when it loses focus;
/// ↩ runs, ⌘↩ runs on the next that needs you, Esc closes.
@Observable final class PaletteController {
    var query = "" {
        didSet {
            if query != oldValue {
                selected = 0
                if mode == .commands, let model { transcripts.update(query, client: model.client) }
            }
        }
    }
    var selected = 0
    private(set) var mode = PaletteMode.commands
    /// `session.search` for the In transcripts group: the palette's own,
    /// so the toolbar search keeps its words.
    let transcripts = TranscriptSearch()
    /// The panel's width: 580 pt, at least 40 pt from each window edge.
    private(set) var width = PaletteController.width
    /// The tallest the panel grows: down to 24 pt above the window's bottom.
    private(set) var maxHeight: CGFloat = 640

    private var panel: PalettePanel?
    private weak var model: AppModel?
    private var resign: NSObjectProtocol?
    /// The gallery shows the palette without a panel.
    private(set) var staged = false

    var isOpen: Bool { panel?.isVisible == true }
    /// The palette is the key window: its keys are its own.
    var isKey: Bool { panel?.isKeyWindow == true }

    func stage(_ model: AppModel, query: String, hits: [SearchHit] = []) {
        staged = true
        transcripts.stage(query: query, hits: hits)
        self.model = model
        self.query = query
    }

    /// ⌘K and `/` open it; again closes it.
    func toggle(_ model: AppModel) {
        if isOpen, mode == .commands { close(); return }
        if isOpen { close() }
        open(.commands, model)
    }

    /// The files model asked for ⌘P, or let go of it.
    func filesChanged(_ model: AppModel) {
        let files = model.files
        if files.quickOpen {
            if !isOpen || mode != .quickOpen { open(.quickOpen, model) }
        } else if isOpen, mode != .commands {
            close()
        }
    }

    private func open(_ mode: PaletteMode, _ model: AppModel) {
        self.model = model
        self.mode = mode
        query = ""
        selected = 0
        // The tests and the gallery have no window to put it in.
        guard !AppRuntime.isTesting, !staged else { return }
        let panel = self.panel ?? make(model)
        self.panel = panel
        place(panel)
        panel.makeKeyAndOrderFront(nil)
        let word = switch mode {
        case .commands: String(localized: "Command palette", comment: "Palette for VoiceOver")
        case .quickOpen: String(localized: "Quick Open", comment: "Files: ⌘P panel for VoiceOver")
        }
        AccessibilityNotification.Announcement(word).post()
    }

    func close() {
        let was = mode
        if let panel, panel.isVisible {
            panel.parent?.removeChildWindow(panel)
            panel.orderOut(nil)
            query = ""
        }
        // ⌘P is the files model's: it forgets it with the panel.
        if was != .commands, let files = model?.files {
            files.quickOpen = false
        }
    }

    /// The view's height: the panel keeps its top edge where it opened.
    func fit(height: CGFloat) {
        guard let panel, height > 0 else { return }
        var f = panel.frame
        let top = f.maxY
        f.size.height = min(height, maxHeight)
        f.origin.y = top - f.size.height
        panel.setFrame(f, display: true)
    }

    private func make(_ model: AppModel) -> PalettePanel {
        let panel = PalettePanel(contentRect: NSRect(x: 0, y: 0, width: Self.width, height: 300),
                                 styleMask: [.nonactivatingPanel, .borderless, .fullSizeContentView], backing: .buffered, defer: false)
        panel.isFloatingPanel = true
        panel.level = .floating
        panel.hidesOnDeactivate = true
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.isReleasedWhenClosed = false
        panel.onCancel = { [weak self] in self?.close() }
        let host = NSHostingView(rootView: CommandPaletteView().environment(model))
        host.sizingOptions = []
        panel.contentView = host
        // Closes on focus loss (README › Build); AppKit posts on the main thread.
        resign = NotificationCenter.default.addObserver(forName: NSWindow.didResignKeyNotification, object: panel, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.close() }
        }
        return panel
    }

    static let width: CGFloat = 580
    /// Between the toolbar's bottom edge and the panel; and the least
    /// distance from the panel's bottom edge to the window's.
    static let below: CGFloat = 12
    static let above: CGFloat = 24

    /// Centred on the whole window, both sidebars included, 12 pt under the
    /// toolbar: a child of the main window, placed from its
    /// frame and never from a column.
    private func place(_ panel: PalettePanel) {
        let main = NSApp.windows.first { $0.identifier?.rawValue.hasPrefix("main") == true && $0.isVisible }
        let frame = main?.frame ?? NSScreen.main?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1200, height: 800)
        width = min(Self.width, max(240, frame.width - 80))
        // The toolbar's height: what the content layout leaves of the top.
        var toolbar: CGFloat = 52
        if let main {
            let h = main.frame.height - main.contentLayoutRect.maxY
            if h >= 20 { toolbar = h }
        }
        let top = main == nil ? frame.maxY - 75 : frame.maxY - toolbar - Self.below
        maxHeight = max(160, top - frame.minY - Self.above)
        let height = min(max(panel.frame.height, 120), maxHeight)
        panel.setFrame(NSRect(x: frame.midX - width / 2, y: top - height, width: width, height: height), display: false)
        if let main, panel.parent == nil { main.addChildWindow(panel, ordered: .above) }
    }


    // MARK: Running

    func move(_ by: Int, count: Int) {
        guard count > 0 else { return }
        selected = max(0, min(count - 1, selected + by))
    }

    /// ↩ (⌘↩: on the next that needs you first).
    func run(_ item: PaletteItem, onNext: Bool = false) {
        guard let model else { return }
        close()
        let perform = item.perform
        Task { @MainActor in
            // The main window is key again before the action looks at it.
            await Task.yield()
            guard onNext, let id = item.command else { perform(model); return }
            let c = AppCommand.command(id)
            // An answer to an approval you have not seen is never given
            // from here: ⌘↩ only moves on.
            guard c.scope != .approvalCard else {
                model.show(ok: false, String(localized: "\(String(localized: c.title)) answers only the approval you see – ↩ runs it here", comment: "Palette: ⌘↩ on an approval action"))
                return
            }
            model.nextWaiting()
            if c.isEnabled(model) {
                c.run(model)
            } else {
                let ref = model.selectedRow?.workspace.displayTitle ?? ""
                model.show(ok: false, String(localized: "\(String(localized: c.title)) cannot run on \(ref)", comment: "Palette: ⌘↩, the next one cannot take the action"))
            }
        }
    }

    /// ⌘↩ while the palette is key: the menu's ⌘↩ (Allow Once) must not
    /// act on the window behind it.
    func handles(_ event: NSEvent, _ model: AppModel) -> Bool {
        guard isKey, Shortcut(.return).matches(event) else { return false }
        let items = PaletteItem.items(model, query: query, hits: transcripts.hits)
        if items.indices.contains(selected) { run(items[selected], onNext: true) }
        return true
    }
}

/// The palette's window: borderless, can become key for its field.
final class PalettePanel: NSPanel {
    var onCancel: (() -> Void)?
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
    override func cancelOperation(_ sender: Any?) { onCancel?() }
}

/// One result of the palette.
struct PaletteItem: Identifiable {
    enum Group: Int, CaseIterable { case actions, commands, workspaces, projects, settings, transcripts }

    let id: String
    let group: Group
    let title: AttributedString
    /// The shortcut, or the accessory (“approval 2m”, “search-ui · 2d”).
    var trailing: String = ""
    /// A workspace's dot.
    var state: String?
    /// An action's command, for ⌘↩.
    var command: CommandID?
    var score = 0
    let perform: (AppModel) -> Void

    /// Everything that matches, grouped, best first within a group.
    static func items(_ model: AppModel, query: String, hits: [SearchHit]) -> [PaletteItem] {
        let q = query.trimmingCharacters(in: .whitespaces)
        var out: [PaletteItem] = []
        // Actions for the selection first; the app's other commands as
        // their own group, so the head “Actions for …” stays true.
        let all = actions(model, q)
        // Nothing typed: the actions and the workspaces, five each; the rest
        // comes with the first letter.
        out += best(all.filter { $0.group == .actions }, limit: q.isEmpty ? 5 : 6)
        if !q.isEmpty { out += best(all.filter { $0.group == .commands }, limit: 4) }
        out += best(workspaces(model, q), limit: 5)
        if !q.isEmpty {
            out += best(projects(model, q), limit: 3)
            out += best(settings(q), limit: 3)
            out += hits.prefix(4).map { transcript($0, title: model.title(of: $0.workspace)) }
        }
        return out
    }

    private static func best(_ items: [PaletteItem], limit: Int) -> [PaletteItem] {
        Array(items.enumerated().sorted { ($0.element.score, -$0.offset) > ($1.element.score, -$1.offset) }.map(\.element).prefix(limit))
    }

    private static func plain(_ s: String) -> AttributedString { AttributedString(s) }

    /// Actions for the selection, ranked by its state: an approval puts
    /// Allow Once first.
    static func actions(_ model: AppModel, _ q: String) -> [PaletteItem] {
        let first = rank(model)
        return AppCommand.all.enumerated().compactMap { i, c in
            guard c.ready, c.menu != .none, c.id != .commandPalette, c.isEnabled(model) else { return nil }
            // “Show Terminal” or “Hide Terminal” by state.
            let title = String(localized: c.title(for: model))
            let lead = first.firstIndex(of: c.id).map { 100 - $0 } ?? 0
            let score: Int
            if q.isEmpty {
                score = lead
            } else {
                guard let s = PaletteMatch.score(q, title) else { return nil }
                score = s + lead
            }
            let forSelection = [MenuID.session, .workspace, .inbox].contains(c.menu)
            return PaletteItem(id: "a:\(c.id.rawValue)", group: forSelection ? .actions : .commands, title: plain(title), trailing: c.shortcut?.display ?? c.key ?? "",
                               command: c.id, score: score * 100 - i, perform: { m in c.run(m) })
        }
    }

    /// The commands the selection's state asks for, in order.
    static func rank(_ model: AppModel) -> [CommandID] {
        if model.answerableApproval != nil { return [.allowOnce, .deny, .allowAlways, .diff, .handOff, .denyWithReason, .reply] }
        if let e = model.currentEntry, e.review != nil { return [.diff, .commit, .push, .acknowledge, .reply] }
        if model.selectedRow?.workspace.state == WorkspaceState.error { return [.rerunSetup, .openTerminal] }
        switch model.session.session?.state {
        case SessionState.awaitingInput: return [.reply, .peek, .snooze, .acknowledge]
        case SessionState.rateLimited: return [.sendAtReset, .snooze, .reply]
        case SessionState.stalled: return [.cancelTurn, .stopSession]
        case SessionState.error: return [.reclaim]
        case SessionState.running: return [.cancelTurn, .handOff, .diff]
        default: return []
        }
    }

    static func workspaces(_ model: AppModel, _ q: String) -> [PaletteItem] {
        let rows = model.status?.rows ?? []
        let waiting = model.listed.map(\.workspace)
        // Those that need you first, then the most recent.
        let rest = rows.filter { !waiting.contains($0.ref) }
            .sorted { max($0.session?.stateSince ?? 0, $0.workspace.stateSince, $0.workspace.createdAt) > max($1.session?.stateSince ?? 0, $1.workspace.stateSince, $1.workspace.createdAt) }
        let ordered = waiting.compactMap { ref in rows.first { $0.ref == ref } } + rest
        return ordered.compactMap { row in
            let project = row.project.name.isEmpty ? row.project.id : row.project.name
            let score: Int
            if q.isEmpty {
                score = 0
            } else {
                guard let s = PaletteMatch.score(q, "\(row.workspace.displayTitle) \(project)") ?? PaletteMatch.score(q, "\(row.workspace.name) \(project)") ?? PaletteMatch.score(q, row.ref) else { return nil }
                score = s
            }
            var title = AttributedString(row.workspace.displayTitle)
            var p = AttributedString(" · " + project)
            p.foregroundColor = Palette.dim
            title.append(p)
            var accessory = row.session.map { OneLineRow.accessory(state: $0.state, since: $0.stateSince) }
                ?? String(localized: "idle", comment: "State word: a workspace without a running agent (API stopped)")
            if !row.workspace.repos.isEmpty, row.workspace.repos.allSatisfy(\.landed) {
                accessory += " · " + String(localized: "landed", comment: "Palette: every branch of the workspace landed")
            }
            let ref = row.ref
            return PaletteItem(id: "w:\(ref)", group: .workspaces, title: title, trailing: accessory, state: row.session?.state ?? "",
                               score: score, perform: { m in
                                   m.view = .inbox
                                   if let e = m.listed.first(where: { $0.workspace == ref }) { m.open(e, acknowledgeReview: false) } else { m.choose(.entry(ref)) }
                                   m.bringMainForward()
                               })
        }
    }

    static func projects(_ model: AppModel, _ q: String) -> [PaletteItem] {
        model.projects.compactMap { p in
            let name = p.name.isEmpty ? p.id : p.name
            guard let s = PaletteMatch.score(q, name) else { return nil }
            let id = p.id
            return PaletteItem(id: "p:\(id)", group: .projects, title: plain(name),
                               trailing: String(localized: "\(model.workspaceCount(of: id)) workspaces", comment: "Palette: a project's workspaces"),
                               score: s, perform: { m in
                                   m.choose(.project(id))
                                   m.narrow(to: id)
                                   m.bringMainForward()
                               })
        }
    }

    static func settings(_ q: String) -> [PaletteItem] {
        let word = String(localized: "Settings", comment: "Palette: the Settings group")
        return SettingsTab.allCases.compactMap { tab in
            let title = String(localized: tab.title)
            guard let s = PaletteMatch.score(q, title) ?? PaletteMatch.score(q, "\(word) \(title)").map({ $0 / 2 }) else { return nil }
            return PaletteItem(id: "s:\(tab.rawValue)", group: .settings, title: plain(title), score: s,
                               perform: { m in
                                   m.settingsTab = tab
                                   m.openSettings?()
                               })
        }
    }

    /// A transcript hit; `title` names its workspace as every list outside
    /// the Git view does (board 808).
    static func transcript(_ hit: SearchHit, title workspace: String) -> PaletteItem {
        var title = AttributedString("“…")
        title.foregroundColor = Palette.dim
        title.append(hit.highlighted)
        var end = AttributedString("…”")
        end.foregroundColor = Palette.dim
        title.append(end)
        return PaletteItem(id: "t:\(hit.id)", group: .transcripts, title: title, trailing: "\(workspace) · \(age(since: hit.ts))",
                           perform: { m in
                               m.openHit(hit)
                               m.bringMainForward()
                           })
    }
}

/// Fuzzy matching over names, refs and titles: a run of the letters wins
/// over scattered ones, a word's start over its middle.
enum PaletteMatch {
    static func score(_ query: String, _ text: String) -> Int? {
        let q = query.lowercased().filter { !$0.isWhitespace }
        let t = text.lowercased()
        guard !q.isEmpty else { return 0 }
        if let r = t.range(of: query.lowercased().trimmingCharacters(in: .whitespaces)) {
            let start = t.distance(from: t.startIndex, to: r.lowerBound)
            let wordStart = r.lowerBound == t.startIndex || !t[t.index(before: r.lowerBound)].isLetter
            return 1000 - min(start, 200) + (wordStart ? 300 : 0)
        }
        // Scattered letters count only at a word's start or right after the
        // last match (“np t” → npm test), so “com” finds Commit, not every
        // title with a c, an o and an m.
        var score = 0
        var i = t.startIndex
        var last: String.Index?
        for c in q {
            var found: String.Index?
            var j = i
            while j < t.endIndex {
                if t[j] == c {
                    let wordStart = j == t.startIndex || !t[t.index(before: j)].isLetter
                    let next = last.map { t.index(after: $0) == j } ?? false
                    if wordStart || next { found = j; score += wordStart ? 8 : 5; break }
                }
                j = t.index(after: j)
            }
            guard let f = found else { return nil }
            last = f
            i = t.index(after: f)
        }
        return score
    }
}

/// The panel: ⌘K's palette, or ⌘P's files panel.
struct CommandPaletteView: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        switch model.palette.mode {
        case .commands: CommandsPanel()
        case .quickOpen: QuickOpenPanel()
        }
    }
}

/// The frame both share: the field, one hairline, the list, one
/// hairline, the foot. The list grows with its rows, down to 24 pt above
/// the window's bottom, then scrolls under its pinned heads; a panel
/// without rows has only the hairline between field and foot. Geometry as
/// in a menu: the highlight 6 pt from the edge, every text 16 pt in, rows
/// 26 pt, heads 11 pt `dim` (the shared rule of popovers and panels).
struct PaletteShell<Field: View, Rows: View, Foot: View>: View {
    @Environment(AppModel.self) private var model
    /// The row count of each section that shows (each has a head, but with
    /// `headless`).
    let sections: [Int]
    var headless = false
    /// Instead of rows: why there are none.
    var message: String?
    /// The selected row's id, kept in view.
    var selected: String?
    let label: String
    @ViewBuilder let field: () -> Field
    /// The sections as `Section`s; the closure gets the space to leave
    /// before each, to be put at the end of the section before.
    @ViewBuilder let rows: ([CGFloat]) -> Rows
    @ViewBuilder let foot: () -> Foot

    /// The field (42 pt), two hairlines and the foot (30 pt), with a little
    /// to spare.
    private static var chrome: CGFloat { 76 }
    private static var pad: CGFloat { 6 }

    var body: some View {
        let palette = model.palette
        let viewport = max(PaletteLayout.rowHeight, palette.maxHeight - Self.chrome)
        let gaps = headless ? sections.map { _ in CGFloat(0) } : PaletteLayout.gaps(rows: sections, viewport: viewport - Self.pad)
        let showsMessage = sections.isEmpty && message != nil
        let content = 2 * Self.pad + gaps.reduce(0, +) + CGFloat(sections.reduce(0, +)) * PaletteLayout.rowHeight
            + (headless ? 0 : CGFloat(sections.count) * PaletteLayout.headHeight) + (showsMessage ? 34 : 0)
        VStack(alignment: .leading, spacing: 0) {
            field()
                .padding(.horizontal, Space.s4)
                .padding(.vertical, Space.s3)
            if !sections.isEmpty || showsMessage {
                hairline
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 0, pinnedViews: .sectionHeaders) {
                            Color.clear.frame(height: Self.pad)
                            if let message, showsMessage {
                                Text(verbatim: message)
                                    .font(.style(.body)).foregroundStyle(Palette.dim)
                                    .padding(.horizontal, Space.s4).padding(.vertical, Space.s2)
                            }
                            rows(gaps)
                            Color.clear.frame(height: Self.pad)
                        }
                    }
                    .scrollBounceBehavior(.basedOnSize)
                    .frame(height: min(content, viewport))
                    .onChange(of: selected) { _, id in if let id { proxy.scrollTo(id) } }
                }
            }
            hairline
            foot()
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .lineLimit(1)
                .padding(.horizontal, Space.s4)
                .padding(.vertical, Space.s2)
        }
        .frame(width: palette.width)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
        .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.line, lineWidth: 0.5))
        .onGeometryChange(for: CGFloat.self, of: { $0.size.height }) { palette.fit(height: $0) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: label))
    }

    private var hairline: some View { Rectangle().fill(Palette.line).frame(height: 0.5) }
}

/// A section head: 11 pt 500 `dim`, 6 pt above and 4 pt below, its text 16
/// pt in; on the panel's ground, so rows pass under it when it is pinned.
struct PaletteHead: View {
    let title: String
    var trailing = ""

    var body: some View {
        HStack(spacing: Space.s2) {
            Text(verbatim: title).font(.style(.section))
            Spacer(minLength: Space.s2)
            if !trailing.isEmpty { Text(verbatim: trailing).font(.style(.meta)) }
        }
        .foregroundStyle(Palette.dim)
        .lineLimit(1)
        .padding(.horizontal, Space.s4)
        .padding(.top, 6)
        .padding(.bottom, Space.s1)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.raised)
        .accessibilityAddTraits(.isHeader)
    }
}

/// The foot: the keys, and on the trailing side what leaves (“Esc close”).
struct PaletteFoot: View {
    let keys: [String]
    var trailing = String(localized: "Esc close", comment: "Palette foot")

    var body: some View {
        HStack(spacing: 14) {
            ForEach(Array(keys.enumerated()), id: \.offset) { _, k in Text(verbatim: k) }
            Spacer(minLength: 14)
            Text(verbatim: trailing)
        }
    }
}

extension View {
    /// A row of the panel: 26 pt tall, the highlight 6 pt from the panel's
    /// edge with radius 6, the text 16 pt in.
    func paletteRow(selected: Bool) -> some View {
        self
            .padding(.horizontal, 10)
            .frame(maxWidth: .infinity, minHeight: PaletteLayout.rowHeight, maxHeight: PaletteLayout.rowHeight, alignment: .leading)
            .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: 6))
            .padding(.horizontal, 6)
            .contentShape(Rectangle())
    }
}

/// ⌘K: the field, the results under `section` heads, the foot.
struct CommandsPanel: View {
    @Environment(AppModel.self) private var model
    @FocusState private var focused: Bool

    private struct Block: Identifiable {
        let group: PaletteItem.Group
        let rows: [(index: Int, item: PaletteItem)]
        var id: Int { group.rawValue }
    }

    var body: some View {
        @Bindable var palette = model.palette
        let items = PaletteItem.items(model, query: palette.query, hits: palette.transcripts.hits)
        let blocks = PaletteItem.Group.allCases.compactMap { g -> Block? in
            let rows = items.enumerated().filter { $0.element.group == g }.map { (index: $0.offset, item: $0.element) }
            return rows.isEmpty ? nil : Block(group: g, rows: rows)
        }
        PaletteShell(sections: blocks.map(\.rows.count),
                     message: items.isEmpty && !palette.query.isEmpty ? String(localized: "Nothing matches “\(palette.query)”", comment: "Palette: no results") : nil,
                     selected: items.indices.contains(palette.selected) ? items[palette.selected].id : nil,
                     label: String(localized: "Command palette", comment: "Palette for VoiceOver")) {
            HStack(spacing: Space.s2) {
                Text(verbatim: "⌘K").font(.style(.meta)).foregroundStyle(Palette.dim)
                TextField(String(localized: "Search actions, workspaces, transcripts", comment: "Palette field"), text: $palette.query)
                    .textFieldStyle(.plain)
                    .font(.system(size: 13))
                    .focused($focused)
                    .accessibilityLabel(Text("Command palette", comment: "Palette for VoiceOver"))
                    .accessibilityAddTraits(.isSearchField)
                    .onKeyPress(.downArrow) { step(1, items); return .handled }
                    .onKeyPress(.upArrow) { step(-1, items); return .handled }
                    .onKeyPress(.escape) { palette.close(); return .handled }
                    .onKeyPress(.return) {
                        if items.indices.contains(palette.selected) { palette.run(items[palette.selected]) }
                        return .handled
                    }
            }
            .onAppear { focused = true }
            .defaultFocus($focused, true)
        } rows: { gaps in
            ForEach(Array(blocks.enumerated()), id: \.element.id) { k, block in
                Section {
                    ForEach(block.rows, id: \.item.id) { i, item in
                        PaletteRow(item: item, selected: i == palette.selected, group: head(block.group))
                            .id(item.id)
                            .onTapGesture { palette.run(item) }
                    }
                    Color.clear.frame(height: k + 1 < gaps.count ? gaps[k + 1] : 0)
                } header: {
                    PaletteHead(title: head(block.group))
                }
            }
        } foot: {
            PaletteFoot(keys: [String(localized: "↩ run", comment: "Palette foot"),
                               String(localized: "⌘↩ run on the next that needs you", comment: "Palette foot")])
        }
    }

    private func step(_ by: Int, _ items: [PaletteItem]) {
        model.palette.move(by, count: items.count)
        let i = model.palette.selected
        guard items.indices.contains(i) else { return }
        // Focus stays in the field: VoiceOver hears the row it moved to.
        let item = items[i]
        AccessibilityNotification.Announcement("\(head(item.group)), \(String(item.title.characters)), \(item.trailing)").post()
    }

    private func head(_ g: PaletteItem.Group) -> String {
        switch g {
        case .actions:
            if let ref = model.selectedRow?.workspace.displayTitle {
                return String(localized: "Actions for \(ref)", comment: "Palette group")
            }
            return String(localized: "Actions", comment: "Palette group")
        case .commands: return String(localized: "Commands", comment: "Palette group")
        case .workspaces: return String(localized: "Workspaces", comment: "Palette group")
        case .projects: return String(localized: "Projects", comment: "Palette group")
        case .settings: return String(localized: "Settings", comment: "Palette group")
        case .transcripts: return String(localized: "In transcripts", comment: "Palette group")
        }
    }
}

/// A result: the title (a workspace with its dot, a hit with its match
/// underlined), the shortcut or accessory in `meta` on the right.
struct PaletteRow: View {
    let item: PaletteItem
    var selected = false
    var group = ""

    var body: some View {
        HStack(spacing: Space.s2) {
            if let state = item.state {
                if state.isEmpty { Color.clear.frame(width: Layout.dot, height: Layout.dot) } else { StateDot(state: state) }
            }
            Text(item.title)
                .font(.style(.body))
                .foregroundStyle(Palette.ink)
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: Space.s2)
            if !item.trailing.isEmpty {
                Text(verbatim: item.trailing).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).fixedSize()
            }
        }
        .paletteRow(selected: selected)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: [group, String(item.title.characters), item.trailing].filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }
}
