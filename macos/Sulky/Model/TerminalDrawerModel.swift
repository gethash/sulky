import AppKit
import Foundation
import Observation
import SulkyKit

/// What the drawer's terminal view does with the daemon's bytes. The model
/// keeps the bytes and the offsets; a view (SwiftTerm's) only shows them.
@MainActor protocol TerminalSink: AnyObject {
    /// Bytes that follow what the view shows.
    func feed(_ data: Data)
    /// The terminal starts over (another process, a gap the daemon could
    /// not fill): the view forgets what it shows.
    func reset()
    /// ⌘K: the view clears its screen and scrollback; the process is not
    /// told.
    func clear()
}

/// The terminal drawer under the composer (`TerminalDrawer`): one tab per daemon terminal of the shown workspace
/// (shell, run, setup, `!` runs), fed over `terminal.attach` with byte
/// offsets, typed into with `terminal.write`, sized with `terminal.resize`.
///
/// The drawer has a connection of its own: `terminal.output` arrives on
/// the connection that attached, and the board feed's connection is not
/// one a model may read. A lost connection (the daemon restarted) is
/// reopened while the drawer is open, and the shown terminal attaches
/// again from the last `next_offset`, so the view appends only what it
/// missed. An offset that jumps (chunks dropped for a slow client, a
/// buffer that no longer reaches back) attaches again; when the daemon
/// cannot fill the gap, the view starts over from its buffer.
@MainActor @Observable final class TerminalDrawerModel {
    /// One terminal's bytes as the drawer knows them.
    struct Screen: Equatable {
        /// What the view shows, at most `keep` bytes (a new view replays it).
        var bytes = Data()
        /// The offset after `bytes`: where `terminal.attach` resumes.
        var next = 0
        /// The process's start (`TerminalAttachResult.startedAt`): another
        /// value means another process, so the screen starts over.
        var startedAt = 0
    }

    /// Bytes a screen keeps for a view made later (a tab switch, the
    /// drawer opened again); the daemon's own buffer is 256 KB.
    static let keep = 512 * 1024
    /// Height limits of the drawer (TerminalDrawer README: 120 pt to half
    /// the window); the default is the token.
    static let minHeight: CGFloat = 120

    // MARK: State the views read

    /// Open or closed, remembered (one main window, so per window).
    private(set) var isOpen: Bool
    /// The workspace whose terminals show (`BoardRow.ref`).
    private(set) var ref: String?
    /// The workspace's terminals in tab order: shell, run, setup, then the
    /// others (`!` runs, the harness CLI) by start.
    private(set) var terminals: [TerminalInfo] = []
    /// The selected tab's terminal id.
    private(set) var selectedID: String?
    /// The drawer's connection is up and the selected terminal attached.
    private(set) var attached = false
    /// The last refusal or connection error, shown in the bar.
    private(set) var error: String?
    /// Focus belongs in the terminal view (⌃`, a tab picked); the view
    /// takes it and sets this back.
    var focusPending = false

    // The strip by keyboard (block B1): ⇥ into it, ← → between
    // its tabs, `e` renames, `x` / ⌘W closes, ↩ opens the drawer on it.

    /// The strip's tab group has keyboard focus.
    var stripFocused = false
    /// The tab the focus ring is on while the strip has focus.
    var cursorID: String?
    /// The tab whose name is a field now (double-click, `e`, Rename
    /// Terminal…).
    var renamingID: String?
    /// A running terminal whose Close (`x`, ⌘W, Close Terminal) waits
    /// for the person's yes: closing it stops its process.
    var confirmClose: TerminalInfo?
    /// Raised to move keyboard focus into the strip (⌃⇥ from the composer,
    /// ⇥ from the transcript); the strip takes it.
    private(set) var focusStripToken = 0
    /// How many `TerminalDrawerMount`s are on screen: a count, since one
    /// view's onDisappear may come after the next one's onAppear.
    private var stripMounts = 0
    /// The session view shows the strip now.
    var stripShown: Bool {
        get { stripMounts > 0 }
        set { stripMounts = newValue ? max(1, stripMounts) : 0 }
    }
    func mountStrip() { stripMounts += 1 }
    func unmountStrip() { stripMounts = max(0, stripMounts - 1) }
    /// The drawer's height for the shown workspace.
    var height: CGFloat {
        get { heights[ref ?? ""] ?? Layout.drawerH }
        set {
            guard let ref else { return }
            heights[ref] = newValue
            store.set(heights.mapValues { Double($0) }, forKey: Self.heightsKey)
        }
    }

    // MARK: Byte streams (not observed: a chunk must not redraw SwiftUI)

    @ObservationIgnored private(set) var screens: [String: Screen] = [:]
    /// Every `terminal.attach` this model sent, as (id, offset): tests see
    /// that a reconnect resumes instead of replaying.
    @ObservationIgnored private(set) var attachLog: [(id: String, offset: Int)] = []
    @ObservationIgnored private var sinks: [String: WeakSink] = [:]

    // MARK: Internals

    @ObservationIgnored weak var app: AppModel?
    @ObservationIgnored private let store: KeyValueStore
    private var heights: [String: CGFloat] = [:]
    @ObservationIgnored private var client: SulkyClient?
    @ObservationIgnored private var clientPath = ""
    @ObservationIgnored private var notesTask: Task<Void, Never>?
    @ObservationIgnored private var reconnectTask: Task<Void, Never>?
    @ObservationIgnored private var connecting: Task<SulkyClient, Error>?
    /// The terminal attached on the current connection.
    @ObservationIgnored private var attachedID: String?
    /// Notifications that came while an attach was on its way.
    @ObservationIgnored private var pending: [String: [TerminalOutput]] = [:]
    @ObservationIgnored private var attaching: Set<String> = []
    /// Keystrokes in order: one task sends them, one call after another.
    @ObservationIgnored private var writes: [(id: String, data: Data)] = []
    @ObservationIgnored private var writing = false
    /// The view's size per terminal, sent debounced.
    @ObservationIgnored private var sizes: [String: (cols: Int, rows: Int)] = [:]
    @ObservationIgnored private var sentSizes: [String: (cols: Int, rows: Int)] = [:]
    @ObservationIgnored private var resizeTasks: [String: Task<Void, Never>] = [:]
    /// Ended terminals closed with ✕: the daemon keeps listing them, the
    /// drawer does not (id plus start, so a restarted one comes back).
    private var dismissed: Set<String> = []
    /// No daemon: the gallery's staged drawer.
    @ObservationIgnored private var staged = false

    private static let openKey = "terminalDrawerOpen"
    private static let heightsKey = "terminalDrawerHeights"

    init(app: AppModel?, store: KeyValueStore) {
        self.app = app
        self.store = store
        isOpen = store.bool(forKey: Self.openKey)
        heights = (store.dictionary(forKey: Self.heightsKey) as? [String: Double] ?? [:]).mapValues { CGFloat($0) }
    }

    // MARK: Showing

    /// The selected terminal's info.
    var selected: TerminalInfo? { terminals.first { $0.id == selectedID } }

    /// ⌃`, View › Show/Hide Terminal: shows the drawer with focus in the
    /// terminal, or hides it and gives the composer its focus back.
    func toggle() {
        setOpen(!isOpen)
        if isOpen {
            focusPending = true
        } else {
            focusPending = false
            NotificationCenter.default.post(name: .focusComposer, object: nil)
        }
    }

    func setOpen(_ open: Bool) {
        guard open != isOpen else { return }
        isOpen = open
        if !staged { store.set(open, forKey: Self.openKey) }
        if open {
            if ref == nil { ref = app?.selectedRef }
            Task { await refresh() }
        } else {
            detachCurrent()
        }
    }

    /// The session view shows another workspace (or the same one again).
    func show(ref new: String?) {
        guard new != ref else { return }
        detachCurrent()
        ref = new
        terminals = []
        selectedID = nil
        cursorID = nil
        renamingID = nil
        confirmClose = nil
        error = nil
        // The strip keeps focus across workspaces: its ring goes on the
        // new one's first tab.
        if stripFocused { setStripFocused(true, tabs: shownTabs) }
        if isOpen { Task { await refresh() } }
    }

    /// Lists the workspace's terminals and attaches the selected one. Also
    /// when the board row's terminals changed (a run started elsewhere).
    func refresh() async {
        guard !staged, isOpen, let ref else { return }
        do {
            let c = try await connection()
            let list = try await c.call(SulkyMethods.terminalList, WorkspaceRef(workspace: ref))
            guard ref == self.ref else { return }
            apply(list: list)
            error = nil
            if let id = selectedID, attachedID != id || !attached {
                await attach(id)
            }
        } catch {
            fail(error)
        }
    }

    /// Selects a tab: the previous terminal detaches (its PTY lives on),
    /// the new one attaches from where its screen ended.
    func select(_ id: String) {
        guard id != selectedID || !attached else { return }
        detachCurrent()
        selectedID = id
        focusPending = true
        guard !staged else { return }
        Task { await attach(id) }
    }

    /// Selects a terminal that may have started afresh under an id the
    /// drawer was attached to: attaches again either way.
    private func reselect(_ id: String) {
        if selectedID == id { detachCurrent() }
        select(id)
    }

    /// ⌃⇥ / ⌃⇧⇥ while the drawer has focus.
    func nextTab(_ step: Int) {
        guard !terminals.isEmpty else { return }
        let i = terminals.firstIndex { $0.id == selectedID } ?? 0
        let n = terminals.count
        select(terminals[((i + step) % n + n) % n].id)
    }

    /// `+`: a login shell of its own: `shell`, else `shell-2`, `shell-3` …
    /// (`terminal.open` with a new name opens one; a running name would
    /// only come back as it is).
    func newShell() async {
        guard let ref else { return }
        do {
            let size = defaultSize
            let c = try await connection()
            let list = (try? await c.call(SulkyMethods.terminalList, WorkspaceRef(workspace: ref))) ?? terminals
            let name = Self.uniqueName("shell", taken: Self.runningNames(list))
            let t = try await c.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: ref, name: name, rows: UInt16(size.rows), cols: UInt16(size.cols)))
            guard ref == self.ref else { return }
            apply(list: list)
            insert(t)
            // From the strip with the drawer closed: the drawer opens on it.
            if isOpen { reselect(t.id) } else { open(on: t.id) }
        } catch {
            fail(error)
        }
    }

    /// A click on a strip tab (TerminalStrip): the drawer opens on it, or
    /// shows it when already open.
    func open(on id: String) {
        guard !isOpen else { select(id); return }
        selectedID = id
        focusPending = true
        setOpen(true)
    }

    /// Double-click on a tab: the name sulky keeps for it (`terminal.rename`,
    /// stored by the daemon across restarts); an empty title gives the
    /// terminal its own name back. The board row's list follows through
    /// `workspace.changed`.
    func rename(_ id: String, to title: String) async {
        guard !staged, let app else { return }
        do {
            let info = try await app.client.call(SulkyMethods.terminalRename,
                                                 TerminalRenameParams(id: id, title: title.trimmingCharacters(in: .whitespacesAndNewlines)))
            if terminals.contains(where: { $0.id == id }) { insert(info) }
        } catch {
            app.report(error)
        }
    }

    /// A tab's label: the person's title, else the daemon's name.
    nonisolated static func label(_ t: TerminalInfo) -> String { t.title.isEmpty ? t.name : t.title }

    /// The strip's tabs while the drawer is closed: the board row's
    /// terminals in tab order, without the ones closed with ✕.
    func visible(_ list: [TerminalInfo]) -> [TerminalInfo] {
        Self.ordered(list.filter { !dismissed.contains(Self.dismissKey($0)) })
    }

    /// ✕ on a tab: a running terminal is killed (the run tab stops the dev
    /// server), an ended one leaves the drawer.
    func close(_ id: String) async {
        guard let t = terminals.first(where: { $0.id == id }) else { return }
        if t.running {
            do {
                let c = try await connection()
                let info = try await c.call(SulkyMethods.terminalKill, TerminalID(id: id))
                insert(info)
            } catch {
                fail(error)
            }
            return
        }
        dismissed.insert(Self.dismissKey(t))
        if attachedID == id { detachCurrent() }
        terminals.removeAll { $0.id == id }
        if selectedID == id {
            selectedID = nil
            if let first = terminals.first { select(first.id) }
        }
    }

    /// Close on an ended tab of the closed drawer's strip (the row's
    /// terminals): it leaves the strip, as ✕ takes it out of the drawer.
    /// A running one is stopped instead (`close` with the drawer open).
    func dismiss(_ t: TerminalInfo) {
        guard !t.running else { return }
        dismissed.insert(Self.dismissKey(t))
        if attachedID == t.id { detachCurrent() }
        terminals.removeAll { $0.id == t.id }
        if selectedID == t.id { selectedID = nil }
    }

    // MARK: The strip by keyboard

    /// The strip's tabs: the drawer's list while open, else the board
    /// row's (`status`) without the dismissed ones.
    func stripTabs(_ row: [TerminalInfo]) -> [TerminalInfo] {
        isOpen ? terminals : visible(row)
    }

    /// The tabs of the shown workspace's strip, for the menu commands.
    var shownTabs: [TerminalInfo] {
        guard stripShown, let row = app?.session.row, row.ref == ref || ref == nil else { return [] }
        return stripTabs(row.terminals)
    }

    /// What Rename Terminal… and Close Terminal act on: the focused tab
    /// while the strip has focus (never another one), else the selected one.
    var target: TerminalInfo? {
        let tabs = shownTabs
        if stripFocused { return cursorID.flatMap { id in tabs.first { $0.id == id } } }
        return selectedID.flatMap { id in tabs.first { $0.id == id } }
    }

    /// The strip's own AppKit key view (`StripKeyTarget`): ⌃⇥ and ⇥ hand
    /// the keys to it directly. A SwiftUI focus request made while AppKit
    /// moved the first responder off the composer's text view was dropped
    /// at times, and the keys then fell to the files sidebar's outline.
    @ObservationIgnored weak var keyTarget: NSView?

    /// Makes the strip's key view first responder; false when none is on
    /// screen (the caller then asks SwiftUI for focus).
    @discardableResult func takeStripKeys() -> Bool {
        guard let view = keyTarget, let window = view.window else { return false }
        return window.makeFirstResponder(view)
    }

    /// ⌃⇥ from the composer, ⇥ from the transcript: the strip takes focus
    /// when it has a tab; false leaves the key to the caller.
    @discardableResult func focusStrip() -> Bool {
        guard !shownTabs.isEmpty else { return false }
        focusStripToken += 1
        return true
    }

    /// The strip gained or lost focus: the ring starts on the selected tab.
    func setStripFocused(_ on: Bool, tabs: [TerminalInfo]) {
        stripFocused = on
        guard on else { return }
        if cursorID.map({ id in !tabs.contains { $0.id == id } }) ?? true {
            cursorID = selectedID.flatMap { id in tabs.first { $0.id == id }?.id } ?? tabs.first?.id
        }
    }

    /// ← / →: the ring to the tab before or after, not past the ends.
    func moveCursor(_ step: Int, tabs: [TerminalInfo]) {
        guard !tabs.isEmpty else { return }
        let i = tabs.firstIndex { $0.id == cursorID } ?? (step > 0 ? -1 : tabs.count)
        cursorID = tabs[min(tabs.count - 1, max(0, i + step))].id
    }

    /// `e`, Rename Terminal…: the tab's name becomes a field.
    func beginRename(_ t: TerminalInfo) {
        renamingID = t.id
    }

    /// `x`, ⌘W, Close Terminal: an ended tab leaves the strip; a running
    /// one asks first, since closing stops it.
    func requestClose(_ t: TerminalInfo) {
        if t.running {
            confirmClose = t
        } else {
            Task { await closeTab(t) }
        }
    }

    /// The tab's Close: stops a running terminal, takes an ended one out
    /// of the strip (the drawer's list while open, else the row's).
    func closeTab(_ t: TerminalInfo) async {
        let before = shownTabs
        if isOpen, terminals.contains(where: { $0.id == t.id }) {
            await close(t.id)
        } else if t.running {
            guard let app else { return }
            do { _ = try await app.client.call(SulkyMethods.terminalKill, TerminalID(id: t.id)) } catch { app.report(error) }
        } else {
            dismiss(t)
        }
        // The ring goes to the tab that takes the closed one's place.
        if cursorID == t.id, !t.running { cursorID = Self.neighbour(of: t.id, in: before) }
    }

    /// The tab after the one leaving, else the one before; nil when it
    /// was the only one.
    nonisolated static func neighbour(of id: String, in tabs: [TerminalInfo]) -> String? {
        let rest = tabs.filter { $0.id != id }
        guard !rest.isEmpty else { return nil }
        let i = tabs.firstIndex { $0.id == id } ?? 0
        return rest[min(i, rest.count - 1)].id
    }

    /// Yes to the question: the running terminal is stopped. Looked up
    /// again, since it may have ended while the question was open; then
    /// the tab just leaves.
    /// `question` is the terminal the dialog asked about: the dialog clears
    /// `confirmClose` as it goes, which can be before this runs.
    func confirmCloseNow(_ question: TerminalInfo? = nil) async {
        guard let asked = question ?? confirmClose else { return }
        confirmClose = nil
        let now = shownTabs.first { $0.id == asked.id } ?? terminals.first { $0.id == asked.id }
        guard let t = now else { return }
        await closeTab(t)
    }

    /// Restart on an ended terminal: the dev server again, setup again, an
    /// `!` run's command again, a shell again.
    func restart(_ id: String) async {
        guard let ref, let t = terminals.first(where: { $0.id == id }) else { return }
        do {
            let c = try await connection()
            switch t.name {
            case "run":
                insert(try await c.call(SulkyMethods.workspaceRun, WorkspaceRunParams(workspace: ref, restart: true)))
            case "setup":
                _ = try await c.call(SulkyMethods.workspaceSetup, WorkspaceRef(workspace: ref))
            default:
                // The same name again: an `!` run runs its command again,
                // a shell opens afresh.
                let cmd = t.command.count == 3 && t.command[1] == "-lc" ? t.command[2] : ""
                let size = defaultSize
                let info = try await c.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: ref, name: t.name, command: cmd,
                                                                                         rows: UInt16(size.rows), cols: UInt16(size.cols)))
                insert(info)
                reselect(info.id)
                return
            }
            await refresh()
        } catch {
            fail(error)
        }
    }

    // MARK: `!` runs (the composer's)

    /// Runs a composer `!` command in a daemon terminal of its own and
    /// shows it in the drawer; returns the terminal, whose id the composer
    /// sends back with the next prompt (`Attachment.terminal`).
    ///
    /// The terminal is named after the command's first word (D0's choice,
    /// “npm”), with a suffix while one of that name runs or `avoiding`
    /// names it (a chip that still points at it). The daemon runs it as
    /// `$SHELL -lc <command>`, and the terminal ends with the command's
    /// exit code (`TerminalInfo.exitCode`, “exited with code N”).
    @discardableResult
    func run(command: String, in workspace: String, avoiding: Set<String> = []) async throws -> TerminalInfo {
        let line = command.trimmingCharacters(in: .whitespacesAndNewlines)
        if ref != workspace { show(ref: workspace) }
        setOpen(true)
        let c = try await connection()
        let size = defaultSize
        let list = (try? await c.call(SulkyMethods.terminalList, WorkspaceRef(workspace: workspace))) ?? terminals
        let name = Self.uniqueName(Self.tabName(for: line), taken: Self.runningNames(list).union(avoiding))
        let t = try await c.call(SulkyMethods.terminalOpen, TerminalOpenParams(workspace: workspace, name: name, command: line,
                                                                                rows: UInt16(size.rows), cols: UInt16(size.cols)))
        if ref == workspace {
            apply(list: list)
            insert(t)
            reselect(t.id)
        }
        return t
    }

    /// The tab name of a `!` run: the command's first word without a path
    /// or leading `!` and environment assignments (`FOO=1 npm test` → npm),
    /// cut to what the daemon takes as a name (letters, digits, `. _ + -`,
    /// starting with a letter or digit, at most 40 with room for a suffix).
    nonisolated static func tabName(for command: String) -> String {
        var words = command.split(whereSeparator: \.isWhitespace).map(String.init)
        if let first = words.first, first.hasPrefix("!") { words[0] = String(first.dropFirst()) }
        words = words.filter { !$0.isEmpty }
        while let w = words.first, w.contains("="), !w.hasPrefix("=") { words.removeFirst() }
        guard let word = words.first else { return "shell" }
        let allowed = Set("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._+-")
        var base = String((word as NSString).lastPathComponent.filter { allowed.contains($0) })
        while let f = base.first, !(f.isLetter || f.isNumber) { base.removeFirst() }
        base = String(base.prefix(36))
        return base.isEmpty || reserved.contains(base) ? "shell" : base
    }

    /// The project scripts' terminals: `terminal.open` refuses a command
    /// under these names.
    nonisolated static let reserved: Set<String> = ["setup", "run", "teardown"]

    /// `npm`, else `npm-2`, `npm-3` …: the daemon returns a running
    /// terminal of a known name as it is and refuses a command for it; an
    /// ended one starts afresh.
    nonisolated static func uniqueName(_ name: String, taken: Set<String>) -> String {
        guard taken.contains(name) else { return name }
        var n = 2
        while taken.contains("\(name)-\(n)") { n += 1 }
        return "\(name)-\(n)"
    }

    nonisolated static func runningNames(_ list: [TerminalInfo]) -> Set<String> {
        Set(list.filter(\.running).map(\.name))
    }

    // MARK: The view's side

    /// A view shows a terminal: it gets the bytes so far, then each chunk.
    func register(_ sink: TerminalSink, for id: String) {
        sinks[id] = WeakSink(sink)
        if let s = screens[id], !s.bytes.isEmpty { sink.feed(s.bytes) }
    }

    /// The view's emulator starts over with the bytes so far (its first
    /// real size, see DrawerTerminalView.setFrameSize).
    func replay(_ sink: TerminalSink, for id: String) {
        guard sinks[id]?.sink === sink, let s = screens[id], !s.bytes.isEmpty else { return }
        sink.reset()
        sink.feed(s.bytes)
    }

    func unregister(_ sink: TerminalSink, for id: String) {
        if sinks[id]?.sink === sink { sinks[id] = nil }
    }

    /// Keystrokes from the view.
    func write(_ id: String, _ bytes: ArraySlice<UInt8>) {
        guard !staged else { return }
        enqueueWrite(id, Data(bytes))
    }

    /// The view's size in cells; sent after 150 ms of quiet, and again on
    /// each attach (the daemon forgets a connection's size on detach).
    func resize(_ id: String, cols: Int, rows: Int) {
        guard cols > 0, rows > 0 else { return }
        sizes[id] = (cols, rows)
        guard !staged else { return }
        resizeTasks[id]?.cancel()
        resizeTasks[id] = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled else { return }
            await self?.sendSize(id)
        }
    }

    /// ⌘K while the drawer has focus.
    func clear() {
        guard let id = selectedID else { return }
        screens[id]?.bytes = Data()
        sinks[id]?.sink?.clear()
    }

    /// The text a terminal has shown (tests): its bytes as UTF-8.
    func text(of id: String) -> String {
        String(decoding: screens[id]?.bytes ?? Data(), as: UTF8.self)
    }

    /// Whether the drawer's terminal view has keyboard focus now (⌘K
    /// clears instead of opening the palette).
    static var terminalHasFocus: Bool {
        NSApp?.keyWindow?.firstResponder is TerminalFocusable
    }

    /// Ends the connection and every task (tests, the app quitting).
    func stop() {
        reconnectTask?.cancel()
        reconnectTask = nil
        connecting?.cancel()
        connecting = nil
        dropClient()
    }

    private func dropClient() {
        notesTask?.cancel()
        notesTask = nil
        let c = client
        client = nil
        attachedID = nil
        attached = false
        attaching.removeAll()
        pending.removeAll()
        Task { await c?.close() }
    }

    // MARK: Gallery

    /// A drawer from given data, never connected (the gallery's 22b).
    func stage(ref: String, terminals: [TerminalInfo], selected: String?, text: [String: String], open: Bool = true) {
        staged = true
        isOpen = open
        self.ref = ref
        self.terminals = Self.ordered(terminals)
        selectedID = selected
        attached = true
        for (id, t) in text {
            screens[id] = Screen(bytes: Data(t.replacingOccurrences(of: "\n", with: "\r\n").utf8), next: t.utf8.count)
        }
    }

    // MARK: - Connection

    private func connection() async throws -> SulkyClient {
        let path = app?.socketPath ?? ""
        if let client, clientPath == path { return client }
        if let connecting { return try await connecting.value }
        if client != nil { dropClient() }
        let task = Task { () throws -> SulkyClient in
            let c = SulkyClient(socketPath: path)
            try await c.connect()
            return c
        }
        connecting = task
        defer { connecting = nil }
        let c = try await task.value
        client = c
        clientPath = path
        attachedID = nil
        let notes = try await c.notifications()
        notesTask?.cancel()
        notesTask = Task { [weak self] in
            for await n in notes {
                guard let self else { return }
                self.handle(n)
            }
            self?.lost(c)
        }
        return c
    }

    /// The connection ended (the daemon restarted or went away): attach
    /// again from the saved offsets once it is back, while the drawer is
    /// open.
    private func lost(_ c: SulkyClient) {
        guard client === c else { return }
        client = nil
        attachedID = nil
        attached = false
        attaching.removeAll()
        pending.removeAll()
        reconnect()
    }

    private func reconnect() {
        guard reconnectTask == nil else { return }
        reconnectTask = Task { [weak self] in
            var wait = 0.25
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(wait))
                guard let self, self.app != nil, self.isOpen, !Task.isCancelled else { break }
                await self.refresh()
                if self.attached || self.selectedID == nil && self.client != nil { break }
                wait = min(wait * 2, 4)
            }
            self?.reconnectTask = nil
        }
    }

    private func fail(_ e: Error) {
        let err = e as? SulkyError
        error = err?.description ?? e.localizedDescription
        switch err {
        case .disconnected?, .connect?:
            // Not reachable (yet): try again while the drawer is open.
            if case .disconnected? = err { dropClient() }
            reconnect()
        default:
            break
        }
    }

    // MARK: - Attach and output

    private func attach(_ id: String) async {
        guard let c = try? await connection() else { return }
        guard !attaching.contains(id) else { return }
        attaching.insert(id)
        pending[id] = []
        let screen = screens[id] ?? Screen()
        attachLog.append((id, screen.next))
        do {
            let r = try await c.call(SulkyMethods.terminalAttach, TerminalAttachParams(id: id, offset: screen.next))
            attaching.remove(id)
            guard client === c else { return }
            if selectedID != id {
                // Another tab won while this one attached.
                _ = try? await c.call(SulkyMethods.terminalDetach, TerminalID(id: id))
                pending[id] = nil
                return
            }
            take(id, r, asked: screen)
            attachedID = id
            attached = true
            error = nil
            let queued = pending[id] ?? []
            pending[id] = nil
            for o in queued { output(o) }
            sentSizes[id] = nil
            await sendSize(id)
        } catch {
            attaching.remove(id)
            pending[id] = nil
            fail(error)
        }
    }

    /// An attach's snapshot: appended when it starts where the screen
    /// ends, else (another process, a buffer that no longer reaches back)
    /// the screen starts over with it.
    private func take(_ id: String, _ r: TerminalAttachResult, asked: Screen) {
        var s = screens[id] ?? Screen()
        let sameProcess = asked.startedAt == 0 || r.startedAt == 0 || asked.startedAt == r.startedAt
        if r.offset == asked.next, sameProcess, screens[id] != nil {
            append(id, r.snapshot, to: &s)
        } else {
            s = Screen()
            sinks[id]?.sink?.reset()
            append(id, r.snapshot, to: &s)
        }
        s.next = r.nextOffset
        s.startedAt = r.startedAt
        screens[id] = s
    }

    private func output(_ o: TerminalOutput) {
        if attaching.contains(o.id) {
            pending[o.id, default: []].append(o)
            return
        }
        guard o.id == attachedID, var s = screens[o.id] else { return }
        let end = o.offset + o.data.count
        if o.offset == s.next {
            append(o.id, o.data, to: &s)
            s.next = end
        } else if o.offset > s.next {
            // Chunks were dropped: attach again from where the screen ends.
            screens[o.id] = s
            attachedID = nil
            Task { await attach(o.id) }
            return
        } else if end > s.next {
            append(o.id, o.data.dropFirst(s.next - o.offset), to: &s)
            s.next = end
        }
        screens[o.id] = s
    }

    private func append(_ id: String, _ data: Data, to s: inout Screen) {
        guard !data.isEmpty else { return }
        s.bytes.append(data)
        if s.bytes.count > Self.keep { s.bytes = s.bytes.suffix(Self.keep / 2) }
        sinks[id]?.sink?.feed(data)
    }

    private func handle(_ n: RPCNotification) {
        switch n.method {
        case SulkyNotification.terminalOutput:
            if let o = try? n.params(as: TerminalOutput.self) { output(o) }
        case SulkyNotification.terminalExit:
            guard let e = try? n.params(as: TerminalExit.self),
                  let i = terminals.firstIndex(where: { $0.id == e.id }) else { return }
            terminals[i].running = false
            terminals[i].exitCode = e.code
        default:
            break
        }
    }

    private func detachCurrent() {
        guard let id = attachedID, let c = client else { return }
        attachedID = nil
        attached = false
        Task { _ = try? await c.call(SulkyMethods.terminalDetach, TerminalID(id: id)) }
    }

    // MARK: - Writes and sizes

    private func enqueueWrite(_ id: String, _ data: Data) {
        if let last = writes.last, last.id == id {
            writes[writes.count - 1].data.append(data)
        } else {
            writes.append((id, data))
        }
        guard !writing else { return }
        writing = true
        Task { await drainWrites() }
    }

    private func drainWrites() async {
        defer { writing = false }
        while !writes.isEmpty {
            let w = writes.removeFirst()
            do {
                let c = try await connection()
                _ = try await c.call(SulkyMethods.terminalWrite, TerminalWriteParams(id: w.id, data: w.data))
            } catch {
                fail(error)
            }
        }
    }

    private func sendSize(_ id: String) async {
        guard let size = sizes[id], attachedID == id, let c = client else { return }
        if let s = sentSizes[id], s == size { return }
        sentSizes[id] = size
        _ = try? await c.call(SulkyMethods.terminalResize, TerminalResizeParams(id: id, rows: UInt16(clamping: size.rows), cols: UInt16(clamping: size.cols)))
    }

    /// The size for a terminal opened before a view measured it.
    private var defaultSize: (cols: Int, rows: Int) {
        sizes.values.first ?? (100, Int(Layout.drawerH / 16))
    }

    // MARK: - The list

    private func apply(list: [TerminalInfo]) {
        terminals = Self.ordered(list.filter { !dismissed.contains(Self.dismissKey($0)) })
        if let id = selectedID, terminals.contains(where: { $0.id == id }) { return }
        // A running dev server first, then the shell, then whatever there
        // is.
        selectedID = (terminals.first { $0.name == "run" && $0.running }
                      ?? terminals.first { $0.name == "shell" && $0.running }
                      ?? terminals.first { $0.running }
                      ?? terminals.first)?.id
    }

    private func insert(_ t: TerminalInfo) {
        dismissed.remove(Self.dismissKey(t))
        if let i = terminals.firstIndex(where: { $0.id == t.id }) {
            terminals[i] = t
        } else {
            terminals = Self.ordered(terminals + [t])
        }
    }

    nonisolated static func ordered(_ list: [TerminalInfo]) -> [TerminalInfo] {
        let rank = ["run": 0, "shell": 1, "setup": 2]  // board 22b: run, shell, setup, then the rest
        return list.sorted { a, b in
            let ra = rank[a.name] ?? 3, rb = rank[b.name] ?? 3
            return ra != rb ? ra < rb : (a.startedAt, a.name) < (b.startedAt, b.name)
        }
    }

    nonisolated private static func dismissKey(_ t: TerminalInfo) -> String { "\(t.id)@\(t.startedAt)" }
}

/// The drawer's terminal view, as the focus check knows it.
@MainActor protocol TerminalFocusable: AnyObject {}

private struct WeakSink {
    weak var sink: TerminalSink?
    init(_ s: TerminalSink) { sink = s }
}

extension AppModel {
    /// The terminal drawer of this model's window (one main window).
    var terminalDrawer: TerminalDrawerModel { TerminalDrawerModel.of(self) }
}

extension TerminalDrawerModel {
    // Kept beside AppModel instead of in it, so the drawer stays in its
    // own files; one drawer per model, dropped with the model.
    private static var byModel: [ObjectIdentifier: TerminalDrawerModel] = [:]

    static func of(_ app: AppModel) -> TerminalDrawerModel {
        let key = ObjectIdentifier(app)
        if let d = byModel[key], d.app === app { return d }
        byModel = byModel.filter { $0.value.app != nil }
        let d = TerminalDrawerModel(app: app, store: app.settings.store)
        byModel[key] = d
        return d
    }
}
