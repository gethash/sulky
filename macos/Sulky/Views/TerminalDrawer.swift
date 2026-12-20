import AppKit
import SulkyKit
import SwiftTerm
import SwiftUI

/// Mounts the terminals under the composer: the strip always
/// (TerminalStrip), the drawer under it while open. Keeps the drawer on
/// the shown workspace (also while closed, so ⌃` opens the right one)
/// and lists again when the board row's terminals change.
struct TerminalDrawerMount: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    var body: some View {
        let drawer = model.terminalDrawer
        VStack(spacing: 0) {
            if drawer.isOpen, drawer.ref == row.ref {
                TerminalDrawer(row: row, drawer: drawer)
            } else {
                // The strip's top line is the window's foot line across the three columns: `line` 0.5 like the sidebar's daemon
                // row and the files foot, which meet it.
                TerminalStrip(row: row, drawer: drawer, open: false)
                    .overlay(alignment: .top) { FootLine() }
                    .accessibilityElement(children: .contain)
                    .accessibilityIdentifier("foot.strip")
            }
        }
        .task(id: row.ref) { drawer.show(ref: row.ref) }
        .onAppear { drawer.mountStrip() }
        .onDisappear { drawer.unmountStrip() }
        .onChange(of: row.terminals) { _, _ in
            guard drawer.isOpen else { return }
            Task { await drawer.refresh() }
        }
    }
}

/// The window's foot line (one foot line): a 0.5 pt `line` hairline laid
/// over the top edge of the terminal strip and of the files sidebar's
/// foot; the sidebar's daemon row draws the same one. Each of the three
/// rows is `Layout.footH` high, its line inside it, so the three lines
/// meet across the window.
struct FootLine: View {
    var body: some View {
        Rectangle().fill(Palette.line).frame(height: 0.5)
            .accessibilityHidden(true)
    }
}

/// The drawer (TerminalDrawer README): a grip, the bar with one
/// tab per daemon terminal, the selected terminal's facts and the
/// trailing buttons, then the terminal.
struct TerminalDrawer: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    let drawer: TerminalDrawerModel
    @State private var dragStart: CGFloat?

    var body: some View {
        VStack(spacing: 0) {
            grip
            // The strip is the drawer's tab row: no second capsule.
            TerminalStrip(row: row, drawer: drawer, open: true)
            screen
        }
        .frame(height: drawer.height)
        .background(Palette.window)
        // The same line as the closed strip's; open, the drawer rises
        // above the foot line, which the sidebar's daemon row and the
        // files foot keep.
        .overlay(alignment: .top) { FootLine() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("foot.strip")
    }

    /// Dragged between 120 pt and half the window; remembered per
    /// workspace.
    private var grip: some View {
        Capsule().fill(Palette.lineStrong).frame(width: 36, height: 4)
            .frame(maxWidth: .infinity, minHeight: 10)
            .contentShape(Rectangle())
            .onHover { inside in
                if inside { NSCursor.resizeUpDown.push() } else { NSCursor.pop() }
            }
            .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .global)
                .onChanged { g in
                    let start = dragStart ?? drawer.height
                    dragStart = start
                    let half = max(TerminalDrawerModel.minHeight, (NSApp.keyWindow?.frame.height ?? 800) / 2)
                    drawer.height = min(half, max(TerminalDrawerModel.minHeight, start - g.translation.height))
                }
                .onEnded { _ in dragStart = nil })
            .accessibilityHidden(true)
    }

    @ViewBuilder private var screen: some View {
        if let t = drawer.selected {
            VStack(spacing: 0) {
                TerminalScreen(id: t.id, drawer: drawer, focusPending: drawer.focusPending,
                               label: String(localized: "Terminal, \(t.name), \(row.workspace.displayTitle)", comment: "Terminal drawer: VoiceOver label of the terminal (name, workspace)"))
                    .id(t.id)
                    // The terminal's first column on the column's
                    // 24 pt edge (`.mx-term` 4 24 10), no inner padding.
                    .padding(.horizontal, Space.s6)
                    .padding(.top, Space.s1)
                    .padding(.bottom, 10)
                if !t.running {
                    EndedStrip(code: t.exitCode ?? 0) { Task { await drawer.restart(t.id) } }
                } else if let note = offlineNote {
                    NoteStrip(text: note)
                }
            }
        } else {
            VStack(spacing: Space.s2) {
                Spacer()
                Text("No terminals yet – + opens a shell", comment: "Terminal drawer: a workspace without terminals")
                    .font(.style(.body)).foregroundStyle(Palette.dim)
                if let note = offlineNote {
                    Text(verbatim: note).font(.style(.meta)).foregroundStyle(Palette.red)
                }
                Spacer()
            }
            .frame(maxWidth: .infinity)
        }
    }

    private var offlineNote: String? {
        if !model.isOnline {
            return String(localized: "Terminal not reachable – reconnecting…", comment: "Terminal drawer: the daemon is away")
        }
        return drawer.attached ? nil : drawer.error
    }

    /// The selected terminal's facts in `meta`: “npm run dev · :10040”.
    static func facts(_ t: TerminalInfo, port: Int) -> String {
        var parts: [String] = []
        if !t.command.isEmpty {
            var cmd = t.command
            // A login shell reads as its name: “zsh -l” → “zsh”.
            if cmd.count == 2, cmd[1] == "-l" { cmd = [(cmd[0] as NSString).lastPathComponent] }
            // A script or `!` run reads as what it runs: “zsh -lc npm test” → “npm test”.
            if cmd.count == 3, cmd[1] == "-lc" { cmd = [cmd[2]] }
            parts.append(cmd.joined(separator: " "))
        }
        if t.name == "run", t.running, port > 0 { parts.append(":\(port)") }
        return parts.joined(separator: " · ")
    }
}

/// The workspace's terminals as tabs (TerminalStrip README):
/// always under the composer, the drawer's tab row while it is open. A
/// click opens the drawer on a tab, a double-click renames it in place,
/// + opens a shell and ⌥+ asks for a command. By keyboard (block B1) the
/// tabs are one stop of the focus chain: ← → move the ring, ↩ opens the
/// drawer on the tab, `e` renames it, `x` and ⌘W close it (asking while
/// it runs), Esc and ⇧⇥ go back to the composer.
struct TerminalStrip: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    let drawer: TerminalDrawerModel
    /// The drawer is open under it: the selected terminal's facts and the
    /// drawer's buttons instead of the hint.
    let open: Bool
    @State private var hover: String?
    @State private var draft = ""
    @State private var asking = false
    @State private var command = ""
    @FocusState private var fieldFocused: Bool
    @FocusState private var stripFocus: Bool

    /// The drawer's list while open; closed, the board row's (`status`),
    /// so the strip needs no connection of its own.
    private var tabs: [TerminalInfo] {
        drawer.stripTabs(row.terminals)
    }

    private var selectedID: String? { drawer.ref == row.ref ? drawer.selectedID : nil }

    /// The ring's tab while the strip has focus.
    private var cursor: TerminalInfo? {
        guard drawer.stripFocused, let id = drawer.cursorID else { return nil }
        return tabs.first { $0.id == id }
    }

    var body: some View {
        HStack(spacing: Space.s2) {
            let list = tabs
            if !list.isEmpty {
                HStack(spacing: 2) {
                    ForEach(Array(list.enumerated()), id: \.element.id) { i, t in
                        tab(t, index: i, of: list.count)
                    }
                }
                .accessibilityElement(children: .contain)
                .accessibilityLabel(Text("Terminals", comment: "Terminal strip: the tab group for VoiceOver"))
                // One stop of the focus chain; the ring is drawn on a tab.
                .focusable(drawer.renamingID == nil, interactions: .edit)
                .focusEffectDisabled()
                .focused($stripFocus)
                .background { StripKeyTarget(drawer: drawer, tabs: list, handle: keyDown) }
                .onKeyPress(keys: [.leftArrow, .rightArrow, .return, .escape, .tab, Self.backtab], phases: .down) { press in stripKey(press, list) }
                .onKeyPress(characters: CharacterSet(charactersIn: "exw"), phases: .down) { press in stripLetter(press, list) }
            }
            if open {
                if let t = drawer.selected {
                    Text(verbatim: TerminalDrawer.facts(t, port: row.workspace.portBase))
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                        .lineLimit(1).truncationMode(.middle)
                }
                Spacer(minLength: Space.s2)
                plus
                if let t = drawer.selected {
                    BarButton(symbol: "arrow.up.forward.app", help: AppCommand.command(.openTerminal).tooltip) {
                        model.openTerminal(ref: row.ref, name: t.name)
                    }
                }
                BarButton(symbol: "xmark", help: AppCommand.command(.terminalDrawer).tooltip(for: model)) {
                    drawer.toggle()
                }
            } else {
                plus
                if list.isEmpty {
                    Text("no terminals yet · + opens a shell, ⌥+ runs a command", comment: "Terminal strip: a workspace without terminals")
                        .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                }
                Spacer(minLength: Space.s2)
                if drawer.stripFocused {
                    // The focused strip's hint is its keys.
                    Text("← → tab · ↩ open · e rename · x close", comment: "Terminal strip: the hint while its tabs have keyboard focus")
                        .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                } else if !list.isEmpty {
                    Text("\(AppCommand.command(.terminalDrawer).shortcut?.display ?? "⌃`") open · ⌥+ run a command", comment: "Terminal strip: the trailing hint (the drawer's shortcut)")
                        .font(.style(.meta)).foregroundStyle(Palette.faint).lineLimit(1)
                }
            }
        }
        // One leading edge in the workspace column, 24 pt: the
        // closed strip 0 24, the drawer's bar 0 16 0 24 (buttons keep 16).
        .padding(.leading, Space.s6)
        .padding(.trailing, open ? Space.s4 : Space.s6)
        // `foot-h`: the sidebar's daemon row and the files foot are as
        // high, so their lines meet this one's.
        .frame(height: Layout.footH)
        .onChange(of: stripFocus) { _, on in drawer.setStripFocused(on, tabs: tabs) }
        // The tabs changed under the ring (closed, ended elsewhere, another
        // workspace): it stays on a tab; with none left the strip gives
        // its focus back.
        .onChange(of: tabs.map(\.id)) { _, ids in
            guard drawer.stripFocused else { return }
            if ids.isEmpty {
                drawer.setStripFocused(false, tabs: [])
                leaveStrip()
            } else {
                drawer.setStripFocused(true, tabs: tabs)
            }
        }
        .onChange(of: drawer.focusStripToken) { if !drawer.takeStripKeys() { stripFocus = true } }
        .onChange(of: drawer.renamingID) { _, id in
            guard let id, let t = tabs.first(where: { $0.id == id }) else { return }
            draft = TerminalDrawerModel.label(t)
            DispatchQueue.main.async { fieldFocused = true }
        }
        .onDisappear { if stripFocus { drawer.setStripFocused(false, tabs: []) } }
        .confirmationDialog(Text("Stop \(drawer.confirmClose.map(TerminalDrawerModel.label) ?? "")?", comment: "Terminal strip: closing a running terminal asks first"),
                            isPresented: Binding(get: { drawer.confirmClose != nil && drawer.ref == row.ref }, set: { if !$0 { drawer.confirmClose = nil } }),
                            presenting: drawer.confirmClose) { asked in
            // The terminal comes with the dialog: the binding above clears
            // `confirmClose` as the dialog goes, before a Task started here would read it.
            Button(role: .destructive) { Task { await drawer.confirmCloseNow(asked) } } label: {
                Text("Stop and Close", comment: "Terminal strip: confirm closing a running terminal")
            }
        } message: { _ in
            Text("It is still running; closing the tab stops its process.", comment: "Terminal strip: why closing a running terminal asks")
        }
    }

    // MARK: Keys (block B1)

    /// ⇧⇥ arrives as backtab (U+0019), not as ⇥ with ⇧.
    static let backtab = KeyEquivalent("\u{19}")

    /// Esc and ⇧⇥ go back to the composer.
    private func leaveStrip() {
        NotificationCenter.default.post(name: .focusComposer, object: nil)
    }

    /// The strip's key view has the keys (⌃⇥, ⇥ from the transcript, the
    /// end of a rename): the same keys as `stripKey` and `stripLetter` take
    /// when SwiftUI has the focus (a click). False leaves the event to the
    /// next responder.
    private func keyDown(_ event: NSEvent) -> Bool {
        guard drawer.renamingID == nil else { return false }
        let mods = event.modifierFlags.intersection([.command, .option, .control, .shift])
        switch event.keyCode {
        case 123 where mods.isEmpty: drawer.moveCursor(-1, tabs: tabs) // ←
        case 124 where mods.isEmpty: drawer.moveCursor(1, tabs: tabs) // →
        case 36 where mods.isEmpty: // ↩
            guard let t = cursor else { return false }
            drawer.open(on: t.id)
        case 53 where mods.isEmpty, 48 where mods == .shift: leaveStrip() // Esc, ⇧⇥
        default:
            guard let t = cursor else { return false }
            switch (event.charactersIgnoringModifiers?.lowercased() ?? "", mods) {
            case ("e", []): drawer.beginRename(t)
            case ("x", []), ("w", .command): drawer.requestClose(t)
            default: return false
            }
        }
        return true
    }

    private func stripKey(_ press: KeyPress, _ list: [TerminalInfo]) -> KeyPress.Result {
        // The rename field sits inside the group: its keys are its own.
        guard drawer.renamingID == nil else { return .ignored }
        let mods = press.modifiers.intersection([.command, .option, .control, .shift])
        switch press.key {
        case .leftArrow where mods.isEmpty: drawer.moveCursor(-1, tabs: list)
        case .rightArrow where mods.isEmpty: drawer.moveCursor(1, tabs: list)
        case .return where mods.isEmpty:
            guard let t = cursor else { return .ignored }
            drawer.open(on: t.id)
        case .escape where mods.isEmpty, .tab where mods == .shift, Self.backtab:
            // Esc, ⇧⇥: back to the composer, the stop before the strip.
            leaveStrip()
        default:
            return .ignored
        }
        return .handled
    }

    /// `e` renames and `x` closes the focused tab; ⌘W closes it too, as
    /// in Terminal.app (only while the strip has focus).
    private func stripLetter(_ press: KeyPress, _ list: [TerminalInfo]) -> KeyPress.Result {
        guard drawer.renamingID == nil, let t = cursor else { return .ignored }
        let mods = press.modifiers.intersection([.command, .option, .control, .shift])
        switch (press.characters.lowercased(), mods) {
        case ("e", []): drawer.beginRename(t)
        case ("x", []), ("w", .command): drawer.requestClose(t)
        default: return .ignored
        }
        return .handled
    }

    // MARK: A tab

    // A tab in parts (the rename field, the tab's face, its clicks and
    // VoiceOver): as one body it took the type checker too long.
    @ViewBuilder private func tab(_ t: TerminalInfo, index: Int, of count: Int) -> some View {
        if drawer.renamingID == t.id {
            renameField(t)
        } else {
            plainTab(t, index: index, of: count)
        }
    }

    private func renameField(_ t: TerminalInfo) -> some View {
        HStack(spacing: 5) {
            dot(t)
            TextField(text: $draft) { Text(verbatim: t.name) }
                .textFieldStyle(.plain)
                .font(.style(.meta))
                .frame(width: max(60, CGFloat(draft.count) * 7 + 12))
                .focused($fieldFocused)
                .onSubmit { commit(t) }
                .onExitCommand { endRename() }
                .onChange(of: fieldFocused) { _, focused in
                    // Clicked elsewhere: dropped, like Esc.
                    if !focused, drawer.renamingID == t.id { endRename(refocus: false) }
                }
                .accessibilityLabel(Text("Rename terminal", comment: "Terminal strip: the rename field for VoiceOver"))
                .accessibilityIdentifier("terminal.rename")
        }
        .padding(.horizontal, 8)
        .frame(height: 20)
        .background(RoundedRectangle(cornerRadius: Radius.key).strokeBorder(Palette.ink, lineWidth: 1))
    }

    private func tabFace(_ t: TerminalInfo, on: Bool) -> some View {
        let ink: SwiftUI.Color = on ? Palette.ink : (t.running ? Palette.dim : Palette.faint)
        return HStack(spacing: 5) {
            dot(t)
            Text(verbatim: TerminalDrawerModel.label(t))
                .foregroundStyle(ink)
                .lineLimit(1)
            if open, hover == t.id {
                Button { Task { await drawer.close(t.id) } } label: {
                    Image(systemName: "xmark").font(.system(size: 8, weight: .semibold)).foregroundStyle(Palette.dim)
                }
                .buttonStyle(.plain)
                .help(Self.closeTitle(t))
            }
        }
        .font(.style(.meta))
        .padding(.horizontal, 8)
        .frame(height: 20)
        .background {
            if on { RoundedRectangle(cornerRadius: Radius.key).fill(Palette.fill2) }
        }
        // The focused tab carries the focus ring.
        .overlay {
            if cursor?.id == t.id {
                RoundedRectangle(cornerRadius: Radius.key).strokeBorder(Palette.ink, lineWidth: 1)
            }
        }
    }

    private func plainTab(_ t: TerminalInfo, index: Int, of count: Int) -> some View {
        let on = t.id == selectedID
        let voice: String = Self.voice(t, port: row.workspace.portBase, index: index, of: count)
        let traits: AccessibilityTraits = on ? [.isButton, .isSelected] : .isButton
        return tabFace(t, on: on)
            .contentShape(Rectangle())
            .onTapGesture(count: 2) { drawer.beginRename(t) }
            .onTapGesture { drawer.open(on: t.id) }
            .onHover { inside in
                if inside { hover = t.id } else if hover == t.id { hover = nil }
            }
            .help(Self.state(t))
            .contextMenu {
                Button(String(localized: "Rename…", comment: "Terminal strip: a tab's context menu")) { drawer.beginRename(t) }
                Button(Self.closeTitle(t)) { Task { await drawer.closeTab(t) } }
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: voice))
            .accessibilityAddTraits(traits)
            .accessibilityAction { drawer.open(on: t.id) }
            .accessibilityAction(named: Text("Rename", comment: "Terminal strip: VoiceOver action")) { drawer.beginRename(t) }
            .accessibilityAction(named: Text(verbatim: Self.closeTitle(t))) { drawer.requestClose(t) }
            .accessibilityIdentifier("terminal.tab.\(t.name)")
    }

    /// “run, running, port 10040, tab 1 of 4” (5-accessibility.md); the
    /// dot is never read.
    static func voice(_ t: TerminalInfo, port: Int, index: Int, of count: Int) -> String {
        let name = TerminalDrawerModel.label(t)
        if t.name == "run", t.running, port > 0 {
            return String(localized: "\(name), \(state(t)), port \(String(port)), tab \(index + 1) of \(count)",
                          comment: "Terminal strip: the dev server's tab for VoiceOver (name, state, port, position)")
        }
        return String(localized: "\(name), \(state(t)), tab \(index + 1) of \(count)", comment: "Terminal strip: a tab for VoiceOver (name, state, position)")
    }

    /// 6 pt: green while it runs, red after a non-zero exit, a ring when
    /// it ended cleanly or has not started.
    private func dot(_ t: TerminalInfo) -> some View {
        Group {
            if t.running {
                Circle().fill(Palette.green)
            } else if let code = t.exitCode, code != 0 {
                Circle().fill(Palette.red)
            } else {
                Circle().strokeBorder(Palette.faint, lineWidth: 1)
            }
        }
        .frame(width: 6, height: 6)
    }

    /// The field goes; a rename begun on the focused tab gives the strip
    /// its focus back.
    private func endRename(refocus: Bool = true) {
        let back = refocus && drawer.renamingID != nil && drawer.renamingID == drawer.cursorID
        drawer.renamingID = nil
        if back { DispatchQueue.main.async { if !drawer.takeStripKeys() { stripFocus = true } } }
    }

    /// ↩ keeps the name; an empty one gives the terminal its own back.
    private func commit(_ t: TerminalInfo) {
        endRename()
        let title = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard title != t.title, !(title == t.name && t.title.isEmpty) else { return }
        Task { await drawer.rename(t.id, to: title == t.name ? "" : title) }
    }

    // MARK: + and ⌥+

    /// + opens a shell; with ⌥ it asks for a command first (the modifier
    /// read from the click's event, as a Button has no modifiers).
    private var plus: some View {
        BarButton(symbol: "plus", help: String(localized: "New Shell · ⌥ runs a command", comment: "Terminal strip: the + button")) {
            if NSEvent.modifierFlags.contains(.option) {
                command = ""
                asking = true
            } else {
                if drawer.ref != row.ref { drawer.show(ref: row.ref) }
                Task { await drawer.newShell() }
            }
        }
        .accessibilityIdentifier("terminal.new")
        .accessibilityAction(named: Text("Run a Command…", comment: "Terminal strip: VoiceOver action on +")) {
            command = ""
            asking = true
        }
        .popover(isPresented: $asking, arrowEdge: .top) {
            VStack(alignment: .leading, spacing: Space.s2) {
                Text("Run a command in a new terminal", comment: "Terminal strip: the ⌥+ popover's title")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                TextField(text: $command) { Text("npm run storybook", comment: "Terminal strip: the command field's placeholder") }
                    .textFieldStyle(.roundedBorder)
                    .font(.style(.code))
                    .frame(width: 320)
                    .onSubmit(runCommand)
                    .accessibilityIdentifier("terminal.command")
                Text("↩ runs · the tab takes the command's first word · esc", comment: "Terminal strip: the ⌥+ popover's hint")
                    .font(.style(.meta)).foregroundStyle(Palette.faint)
            }
            .padding(Space.s3)
        }
    }

    private func runCommand() {
        let line = command.trimmingCharacters(in: .whitespacesAndNewlines)
        asking = false
        guard !line.isEmpty else { return }
        Task {
            do { try await drawer.run(command: line, in: row.ref) } catch { model.report(error) }
        }
    }

    /// What the dot says, for hover and VoiceOver.
    static func state(_ t: TerminalInfo) -> String {
        if t.running { return String(localized: "running", comment: "Terminal strip: a tab's state") }
        if let code = t.exitCode { return String(localized: "exited with code \(code)", comment: "Terminal drawer: a terminal that ended") }
        return t.startedAt == 0 ? String(localized: "not started", comment: "Terminal strip: a tab's state")
            : String(localized: "ended", comment: "Terminal strip: a tab's state")
    }

    /// ✕ stops a running terminal and closes an ended one.
    static func closeTitle(_ t: TerminalInfo) -> String {
        t.running ? String(localized: "Stop \(t.name)", comment: "Terminal drawer: kill a running terminal, e.g. “Stop run”")
            : String(localized: "Close \(t.name)", comment: "Terminal drawer: remove an ended terminal's tab, e.g. “Close setup”")
    }
}

private struct BarButton: View {
    let symbol: String
    let help: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol).font(.system(size: 12)).foregroundStyle(Palette.dim)
                .frame(width: 22, height: 22).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(help)
        .accessibilityLabel(Text(verbatim: help))
    }
}

/// A terminal that ended stays readable; the strip says how it ended.
private struct EndedStrip: View {
    let code: Int
    let restart: () -> Void

    var body: some View {
        HStack(spacing: Space.s3) {
            Text("exited with code \(code)", comment: "Terminal drawer: a terminal that ended")
                .font(.style(.meta)).foregroundStyle(code == 0 ? Palette.dim : Palette.red)
            Spacer()
            Button(action: restart) { Text("Restart", comment: "Inspector: dev server") }
                .controlSize(.small)
        }
        .padding(.horizontal, Space.s4)
        .padding(.vertical, Space.s1)
        .background(Palette.fill1)
    }
}

private struct NoteStrip: View {
    let text: String

    var body: some View {
        Text(verbatim: text).font(.style(.meta)).foregroundStyle(Palette.red)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, Space.s4)
            .padding(.vertical, Space.s1)
            .background(Palette.fill1)
    }
}

// MARK: - The terminal view

/// SwiftTerm's view around one daemon terminal.
struct TerminalScreen: NSViewRepresentable {
    let id: String
    let drawer: TerminalDrawerModel
    /// Read here so a request to focus updates the view.
    let focusPending: Bool
    let label: String

    func makeNSView(context: Context) -> DrawerTerminalView {
        DrawerTerminalView(drawer: drawer, id: id)
    }

    func updateNSView(_ view: DrawerTerminalView, context: Context) {
        view.setAccessibilityLabel(label)
        guard focusPending else { return }
        // After this update: the view may not be in its window yet.
        DispatchQueue.main.async {
            guard let window = view.window, drawer.focusPending else { return }
            if window.makeFirstResponder(view) { drawer.focusPending = false }
        }
    }

    static func dismantleNSView(_ view: DrawerTerminalView, coordinator: ()) {
        view.leave()
    }
}

/// The emulator: the daemon's bytes in, keystrokes and sizes out. The
/// drawer's keys (⌃`, ⌃⇥, ⌃⇧⇥, ⌘K) are caught before the PTY and before
/// the menu while this view has focus; every other key, Esc included, goes
/// to the PTY.
final class DrawerTerminalView: TerminalView, TerminalViewDelegate, TerminalSink, TerminalFocusable {
    private weak var drawer: TerminalDrawerModel?
    let terminalID: String
    private var monitor: Any?
    /// The size the view starts at, before SwiftUI lays it out.
    private static let placeholder = CGSize(width: 640, height: 200)
    /// Whether the view had its first real size and was fed again at it.
    private var sized = false
    /// Set at the end of `init`: a frame change before it has no terminal yet.
    private var ready = false
    /// Whether the left button went down in this view and is still held.
    private var pressed = false
    /// The pointer's last position while `pressed`, in window coordinates.
    private var pointer: NSPoint = .zero
    private var autoScrollTimer: Timer?
    var autoScrolling: Bool { autoScrollTimer != nil }
    /// Guards against a lost mouse-up, so a stale press never turns a plain
    /// scroll into a selection. Tests replace it: synthetic events press no
    /// button.
    var isButtonHeld: () -> Bool = { NSEvent.pressedMouseButtons & 1 != 0 }

    init(drawer: TerminalDrawerModel, id: String) {
        self.drawer = drawer
        terminalID = id
        super.init(frame: CGRect(origin: .zero, size: Self.placeholder), font: NSFont.monospacedSystemFont(ofSize: 12, weight: .regular))
        terminalDelegate = self
        // Option types characters (é, @ on German keyboards), as in Terminal.app.
        optionAsMetaKey = false
        applyTheme()
        drawer.register(self, for: id)
        ready = true
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("not from a nib") }

    /// The screen so far is fed at the placeholder size in `init`; resized
    /// to the real size, SwiftTerm loses the cursor line (a drawer opened
    /// again showed “s▯” for the prompt “sh-3.2$ ”). So the first real size
    /// starts the emulator over with the same bytes.
    override func setFrameSize(_ newSize: NSSize) {
        // An unchanged size must not reach SwiftTerm: its resize
        // (`resizeSubviews`) and any feed, the empty one below included,
        // clear the selection, and SwiftUI sets the same size again on
        // layout passes.
        guard newSize != frame.size else { return }
        super.setFrameSize(newSize)
        guard ready else { return }
        // SwiftTerm places the caret before it resizes the terminal: when
        // the rows change without output after it (the reconnect note
        // going away, the grip), the caret stays a row off. An empty feed
        // places it again.
        feed(byteArray: [])
        guard !sized, newSize.width > 0, newSize.height > 0, newSize != Self.placeholder else { return }
        sized = true
        drawer?.replay(self, for: terminalID)
    }

    func leave() {
        drawer?.unregister(self, for: terminalID)
        removeMonitor()
        pressed = false
        stopAutoScroll()
    }

    // MARK: TerminalSink

    func feed(_ data: Data) {
        feed(byteArray: ArraySlice([UInt8](data)))
    }

    func reset() {
        // RIS: the emulator starts over, screen and modes.
        feed(byteArray: [0x1B, 0x63])
    }

    func clear() {
        // Screen and scrollback, cursor home; the process is not told.
        feed(byteArray: ArraySlice(Array("\u{1B}[2J\u{1B}[3J\u{1B}[H".utf8)))
    }

    // MARK: TerminalViewDelegate

    func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
        drawer?.resize(terminalID, cols: newCols, rows: newRows)
    }

    func send(source: TerminalView, data: ArraySlice<UInt8>) {
        drawer?.write(terminalID, data)
    }

    func setTerminalTitle(source: TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
    func scrolled(source: TerminalView, position: Double) {}
    func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
    /// OSC 52 from a program in the terminal: not put on the clipboard
    /// without the person (copy with ⌘C works).
    func clipboardCopy(source: TerminalView, content: Data) {}

    // MARK: Keys

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        removeMonitor()
        pressed = false
        stopAutoScroll()
        guard window != nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .leftMouseDown, .leftMouseDragged, .leftMouseUp, .scrollWheel]) { [weak self] event in
            // AppKit calls local monitors on the main thread.
            let swallowed = MainActor.assumeIsolated { () -> Bool in
                guard let self else { return false }
                return self.route(event) == nil
            }
            return swallowed ? nil : event
        }
    }

    /// The monitor's whole logic: nil swallows the event. Tests drive it
    /// with synthetic events and then hand the event to the window as
    /// AppKit would.
    func route(_ event: NSEvent) -> NSEvent? {
        switch event.type {
        case .keyDown:
            guard event.window === window, window?.firstResponder === self else { return event }
            return drawerKey(event) ? nil : event
        case .leftMouseDown:
            pressed = pressesInThisView(event)
            if pressed { pointer = event.locationInWindow }
        case .leftMouseDragged:
            if pressed {
                pointer = event.locationInWindow
                updateAutoScroll()
            }
        case .leftMouseUp:
            pressed = false
            stopAutoScroll()
        case .scrollWheel:
            guard extending else { return event }
            // The scroll moves the text under a held pointer: the selection
            // end follows it. Swallowed, or the view under the pointer
            // would scroll a second time.
            scrollWheel(with: event)
            extendToPointer()
            return nil
        default:
            break
        }
        return event
    }

    private func removeMonitor() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
    }

    /// The drawer's own keys while it has focus (4-keyboard.md, Terminal drawer).
    private func drawerKey(_ e: NSEvent) -> Bool {
        let flags = e.modifierFlags.intersection([.command, .control, .option, .shift])
        let key = e.charactersIgnoringModifiers ?? ""
        switch true {
        case flags == .control && (key == "`" || e.keyCode == 50):
            drawer?.toggle()
        case flags == .command && key.lowercased() == "k":
            drawer?.clear()
        case flags == .command && key.lowercased() == "w":
            // ⌘W closes the shown tab while the drawer has focus, as in
            // Terminal.app (asking while it runs); elsewhere it closes the window.
            guard let t = drawer?.selected else { return false }
            drawer?.requestClose(t)
        case e.keyCode == 48 && (flags == .control || flags == [.control, .shift]):
            drawer?.nextTab(flags.contains(.shift) ? -1 : 1)
        default:
            return false
        }
        return true
    }

    // MARK: Selection while scrolling

    // SwiftTerm's mouse methods are public, not open, so they cannot be
    // overridden here. Its `scrollWheel` never moves the selection end
    // (only `mouseDragged` does) and its auto-scroll timer at the edges is
    // never started, so a selection held with the button and scrolled with
    // two fingers, or dragged past the edge, stayed put (issue #20). The
    // monitor follows the press and calls `mouseDragged` itself.

    /// Whether the button went down on this view or its text, not on its scroller.
    private func pressesInThisView(_ event: NSEvent) -> Bool {
        guard event.window === window, !isHiddenOrHasHiddenAncestor,
              let hit = window?.contentView?.hitTest(event.locationInWindow) else { return false }
        return hit === self || (hit.isDescendant(of: self) && !(hit is NSScroller))
    }

    /// While a program has mouse reporting on, SwiftTerm does not select,
    /// so there is nothing to extend.
    private var extending: Bool {
        pressed && isButtonHeld() && selectionActive && !(allowMouseReporting && terminal.mouseMode != .off)
    }

    /// Moves the selection end to the pointer's last position. Not clamped:
    /// SwiftTerm maps a point outside the view the same way for its own drag
    /// events. Without a selection `mouseDragged` would start a new one.
    private func extendToPointer() {
        guard selectionActive, let window,
              let drag = NSEvent.mouseEvent(
                  with: .leftMouseDragged, location: pointer, modifierFlags: [],
                  timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
                  context: nil, eventNumber: 0, clickCount: 1, pressure: 1)
        else { return }
        mouseDragged(with: drag)
    }

    /// How far the pointer is above (positive) or below (negative) the view,
    /// in points; 0 inside. The view is not flipped: y grows upward.
    private func distanceOutside() -> CGFloat {
        let y = convert(pointer, from: nil).y
        if y > bounds.height { return y - bounds.height }
        return y < 0 ? y : 0
    }

    private func updateAutoScroll() {
        guard extending, distanceOutside() != 0 else { return stopAutoScroll() }
        guard autoScrollTimer == nil else { return }
        let timer = Timer(timeInterval: TerminalAutoScroll.interval, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.autoScrollTick() }
        }
        RunLoop.main.add(timer, forMode: .common)
        autoScrollTimer = timer
    }

    /// One step of the scroll while the pointer rests outside the view with
    /// the button held, then the selection end follows.
    func autoScrollTick() {
        guard extending else { return stopAutoScroll() }
        let outside = distanceOutside()
        guard outside != 0 else { return stopAutoScroll() }
        let rowHeight = Double(bounds.height) / Double(max(1, terminal.rows))
        let lines = TerminalAutoScroll.lines(distance: Double(abs(outside)), rowHeight: rowHeight)
        if outside > 0 { scrollUp(lines: lines) } else { scrollDown(lines: lines) }
        extendToPointer()
    }

    private func stopAutoScroll() {
        autoScrollTimer?.invalidate()
        autoScrollTimer = nil
    }

    // MARK: Theme

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyTheme()
    }

    /// `window` ground, `ink` text and caret, the ANSI colors from the
    /// tokens; resolved for the view's appearance (Light, Dark, Increase
    /// Contrast), so it follows a change.
    private func applyTheme() {
        var palette: [SwiftTerm.Color] = []
        effectiveAppearance.performAsCurrentDrawingAppearance {
            let dark = effectiveAppearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
            nativeBackgroundColor = Self.token("window")
            nativeForegroundColor = Self.token("ink")
            caretColor = Self.token("ink")
            // black, red, green, yellow, blue, magenta, cyan, white, then
            // the bright ones; no magenta token, so the signal colour.
            let names = [dark ? "faint" : "ink", "red", "green", "yellow", "blue", "signal", "cyan", "dim",
                         "dim", "red", "green", "yellow", "blue", "signal", "cyan", "ink"]
            palette = names.map { Self.terminalColor(Self.token($0)) }
        }
        installColors(palette)
    }

    private static func token(_ name: String) -> NSColor {
        let c = NSColor(named: name) ?? .textColor
        return c.usingColorSpace(.sRGB) ?? c
    }

    private static func terminalColor(_ c: NSColor) -> SwiftTerm.Color {
        let s = c.usingColorSpace(.sRGB) ?? c
        func v(_ x: CGFloat) -> UInt16 { UInt16(max(0, min(1, x)) * 65535) }
        return SwiftTerm.Color(red: v(s.redComponent), green: v(s.greenComponent), blue: v(s.blueComponent))
    }
}

/// The strip's keys as an AppKit responder of its own. ⌃⇥ from the
/// composer made SwiftUI move focus to the strip while AppKit took the
/// first responder off the text view; that request was lost at times and
/// the keys went to the next view in the loop (the files sidebar's
/// outline). Here ⌃⇥ makes this view first responder directly
/// (`TerminalDrawerModel.takeStripKeys`); a click on the strip still
/// focuses its SwiftUI group, and both set the drawer's focus state.
private struct StripKeyTarget: NSViewRepresentable {
    let drawer: TerminalDrawerModel
    let tabs: [TerminalInfo]
    let handle: (NSEvent) -> Bool

    func makeNSView(context: Context) -> KeyView {
        let view = KeyView()
        configure(view)
        return view
    }

    func updateNSView(_ view: KeyView, context: Context) { configure(view) }

    private func configure(_ view: KeyView) {
        let drawer = drawer, tabs = tabs
        view.handle = handle
        view.focusChanged = { on in drawer.setStripFocused(on, tabs: tabs) }
        drawer.keyTarget = view
    }

    final class KeyView: NSView {
        var handle: (NSEvent) -> Bool = { _ in false }
        var focusChanged: (Bool) -> Void = { _ in }

        override var acceptsFirstResponder: Bool { true }
        override var focusRingType: NSFocusRingType { get { .none } set {} }

        override func becomeFirstResponder() -> Bool {
            focusChanged(true)
            return true
        }

        override func resignFirstResponder() -> Bool {
            focusChanged(false)
            return true
        }

        override func keyDown(with event: NSEvent) {
            // ⇥ goes on in the key loop, as it did when SwiftUI had the focus
            // and ignored it.
            if event.keyCode == 48, event.modifierFlags.intersection([.command, .option, .control, .shift]).isEmpty {
                window?.selectNextKeyView(self)
                return
            }
            if !handle(event) { super.keyDown(with: event) }
        }
    }
}
