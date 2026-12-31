import SulkyKit
import SwiftUI

/// The sidebar contains the inbox, the middle shows the
/// selected workspace (Inbox, ⌘1), the workspaces (Board, ⌘2), their git
/// (Git, ⌘3) or what happened (Activity, ⌘4), of every project or the one
/// the scope names. Three columns: projects, the workspace, and the files sidebar on the
/// trailing side (the system's inspector, ⌥⌘I); the workspace's facts are
/// the header's chips.
struct MainWindow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.galleryFlat) private var flat
    @Environment(\.gallerySidebar) private var flatSidebar
    @State private var columns = NavigationSplitViewVisibility.all
    @FocusState private var helpFocused: Bool
    @FocusState private var searchFocused: Bool
    /// ↑↓ over transcript hits while the search field has focus.
    @State private var searchKeys: Any?
    // Window restoration: the view comes from the model's defaults, the
    // selected workspace and the files sidebar from the scene (open or
    // closed and its width per window).
    @SceneStorage("selectedRef") private var savedRef = ""
    @SceneStorage("scope") private var savedScope = ""
    @SceneStorage("filesInbox") private var savedFilesInbox = true
    @SceneStorage("filesBoard") private var savedFilesBoard = false
    @SceneStorage("filesWidth") private var savedFilesWidth = Double(Layout.filesW)
    /// The width the files sidebar opens with: the saved one, read once.
    @State private var filesIdeal: CGFloat?
    /// The window's width: below 1,180 pt the files sidebar closes first.
    @State private var windowWidth: CGFloat = 0

    var body: some View {
        split
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { w in
                windowWidth = w
                narrow(.width)
            }
            .modifier(FilesFollow())
            // Paths agents name in its transcripts (board 301).
            .modifier(DaemonFilesScope())
            // The view's name, and the project it is narrowed to.
            .navigationTitle(Text(verbatim: windowTitle))
            .toolbar(removing: .title)
            .frame(minWidth: Layout.windowMinW, minHeight: Layout.windowMinH)
            // One modifier per concern: as one chain of view modifiers the
            // body took the CI runner's type checker too long.
            .modifier(MainSearch(prompt: searchPrompt, focused: $searchFocused))
            .modifier(ScopeRestore(saved: $savedScope))
            .modifier(SearchKeysMonitor(keys: $searchKeys))
            .modifier(SelectionRestore(saved: $savedRef))
            .modifier(FilesSidebarRestore(
                windowWidth: $windowWidth, columns: columns,
                savedInbox: $savedFilesInbox, savedBoard: $savedFilesBoard, savedWidth: $savedFilesWidth,
                ideal: $filesIdeal, narrow: narrow))
        // The gallery has no split view: its toolbar hangs on the window.
        .toolbar { if flat { mainToolbar } }
        .modifier(MainSheets())
        .modifier(RemoteConnectionHost())
        .animation(.easeOut(duration: 0.2), value: model.result)
        .overlay {
            if model.showHelp {
                ZStack {
                    Color.black.opacity(0.18).ignoresSafeArea().onTapGesture { model.showHelp = false }
                    HelpOverlay(singleKeys: model.settings.singleKeyShortcuts)
                        .focusable()
                        .focusEffectDisabled()
                        .defaultFocus($helpFocused, true)
                        .focused($helpFocused)
                        .onAppear { helpFocused = true }
                        .onKeyPress(.escape) { model.showHelp = false; return .handled }
                        .onKeyPress("?") { model.showHelp = false; return .handled }
                        .accessibilityIdentifier("help.overlay")
                }
                .transition(.opacity)
            }
        }
    }

    /// Offline: retrying; an ad hoc build also says how to let macOS start
    /// its daemon again (SMAppService pins the signature).
    private func offline(_ reason: String) -> EmptyState {
        // The gallery stays the board (its build is ad hoc too).
        let adHoc = !flat && !model.settings.useExternalDaemon && DaemonService.helperIsAdHoc
        var state = EmptyState.offline(error: reason, restart: model.settings.useExternalDaemon ? nil : { model.restartDaemon() })
        if adHoc {
            // A sentence with the message; the error stays the diagnosis.
            state.message += ". " + String(localized: "This build is signed ad hoc: after a rebuild macOS starts its daemon only once you turn sulky off and on under Login Items.")
            state.actions.insert(CardAction(title: LocalizedStringResource("Open Login Items", comment: "Empty state")) { DaemonService.openLoginItemsSettings() }, at: 0)
        }
        return state
    }

    /// The split view; the gallery draws it without the sidebar's glass,
    /// which a window drawn off screen cannot capture.
    @ViewBuilder private var split: some View {
        @Bindable var model = model
        if flat {
            HStack(spacing: 0) {
                // Beside the Board, narrowed or not, too.
                if flatSidebar {
                    Sidebar().opacity(model.isOnline ? 1 : 0.55).frame(width: Layout.sidebarW).background(Palette.sidebar)
                    Rectangle().fill(Palette.line).frame(width: 0.5)
                }
                detail
                // The files sidebar drawn by hand, as the inspector shows it.
                if model.filesSidebarOpen {
                    Rectangle().fill(Palette.line).frame(width: 0.5)
                    FilesSidebar().frame(width: Layout.filesW)
                }
            }
        } else {
            NavigationSplitView(columnVisibility: $columns) {
                Sidebar()
                    .opacity(model.isOnline ? 1 : 0.55)
                    .navigationSplitViewColumnWidth(min: 220, ideal: Layout.sidebarW, max: 360)
            } detail: {
                detail
                    // On the detail column, not the split view: there macOS 26
                    // left the trailing group beside the view capsule.
                    .toolbar { mainToolbar }
                    // The system's inspector, `files-w` wide.
                    .inspector(isPresented: Binding(get: { model.filesSidebarOpen }, set: { model.filesSidebarOpen = $0 })) {
                        FilesSidebar()
                            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { w in
                                if w >= FilesLayout.minWidth { savedFilesWidth = Double(w) }
                            }
                            .inspectorColumnWidth(min: FilesLayout.minWidth, ideal: filesIdeal ?? Layout.filesW, max: FilesLayout.maxWidth)
                    }
            }
        }
    }

    /// The main window's toolbar (2-window.md › Toolbar).
    @ToolbarContentBuilder
    private var mainToolbar: some ToolbarContent {
        @Bindable var model = model
        // 2-window.md › Toolbar: three groups, no title, no waiting
        // pill. The split view's own button hides the sidebar; macOS 26
        // puts it at the sidebar's trailing edge beside the lights.
        // One capsule in every state, the project pop-up
        // beside it; a project narrows what the views show.
        ToolbarItem(placement: .navigation) {
            Picker(selection: $model.view) {
                ForEach(MainView.allCases, id: \.self) { v in Text(v.title).tag(v) }
            } label: {
                Text("View", comment: "Toolbar: the view capsule")
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
            .help(Text(verbatim: [CommandID.showInbox, .showBoard, .showGit, .showActivity].map { AppCommand.command($0).tooltip }.joined(separator: " · ")))
            .accessibilityIdentifier("toolbar.view")
        }
        ToolbarItem(placement: .navigation) {
            // A menu around the picker: a menu-style Picker would carry the
            // selected project's counts on its own label as a badge.
            Menu {
                ScopePicker(model: model).pickerStyle(.inline).labelsHidden()
            } label: {
                // The menu's own inset left the name almost on the glass's
                // edge; this matches the view capsule's segments beside it.
                // The inset belongs inside the label: outside the menu it
                // widened the glass but not the control, so the hover sat
                // as a smaller pill inside the glass.
                Text(verbatim: model.narrowedProject.map { model.projectName($0.id) } ?? String(localized: "All Projects", comment: "Project pop-up and Go › Project: every project"))
                    .padding(.horizontal, Space.s2)
            }
            .fixedSize()
                .help(Text("Project: every project or one · Esc shows all projects", comment: "Toolbar: the project pop-up's tooltip"))
                .accessibilityIdentifier("toolbar.scope")
        }
        if model.remoteHost != nil {
            ToolbarItem(placement: .navigation) { RemoteHostLabel() }
                .sharedBackgroundVisibility(.hidden)
        }
        TrailingWeight()
        if model.view == .activity {
            ToolbarItem {
                ActivityRangePicker(range: $model.activityRange)
            }
        }
        // The system's search field (`.searchable`) comes last: macOS 26
        // pins it to the window's trailing edge whatever the placement.
        trailingGroup
    }

    /// New Workspace and Show Files, one glass.
    @ToolbarContentBuilder
    private var trailingGroup: some ToolbarContent {
        // The trailing group, one glass: New Workspace and
        // Show Files, right before the search; New Workspace in every
        // view.
        ToolbarItemGroup {
            // The frequent action, one click; with no project
            // yet it opens New Project. Narrowed, it creates there.
            Button { AppCommand.command(.newWorkspace).run(model) } label: { Label("New Workspace", systemImage: "plus") }
                .help(Text(verbatim: newWorkspaceTooltip))
                .disabled(!AppCommand.command(.newWorkspace).isEnabled(model))
            if model.filesAvailable {
                let files = AppCommand.command(.toggleFiles)
                Button { files.run(model) } label: { Label { Text(files.title(for: model)) } icon: { Image(systemName: "sidebar.right") } }
                    .help(Text(verbatim: files.tooltip(for: model)))
                    .accessibilityIdentifier("toolbar.files")
            }
        }
    }

    /// “Board – shop”: the view, and the project it is narrowed to.
    private var windowTitle: String {
        let view = String(localized: model.view.title)
        guard let p = model.narrowedProject else { return view }
        return "\(view) – \(model.projectName(p.id))"
    }

    /// “Search in shop” while narrowed.
    private var searchPrompt: Text {
        guard let p = model.narrowedProject else { return Text("Search", comment: "Toolbar search field") }
        return Text("Search in \(model.projectName(p.id))", comment: "Toolbar search field while Board, Git or Activity is narrowed to a project")
    }

    /// “New Workspace in shop ⌘N” while narrowed.
    private var newWorkspaceTooltip: String {
        let c = AppCommand.command(.newWorkspace)
        guard let p = model.narrowedProject else { return c.tooltip }
        let title = String(localized: "New Workspace in \(model.projectName(p.id))", comment: "Toolbar: New Workspace's tooltip while narrowed to a project")
        return [title, c.shortcut?.display].compactMap { $0 }.joined(separator: " ")
    }

    /// The narrow window's rule: files close first, opening
    /// them hides the left sidebar, showing that closes files.
    private func narrow(_ change: FilesLayout.Change) {
        guard !flat else { return }
        let sidebar = columns != .detailOnly
        let r = FilesLayout.resolve(width: windowWidth, files: model.filesSidebarOpen, sidebar: sidebar, change: change)
        if r.files != model.filesSidebarOpen { model.filesSidebarOpen = r.files }
        if r.sidebar != sidebar { columns = r.sidebar ? .all : .detailOnly }
    }

    private var detail: some View {
        @Bindable var model = model
        return VStack(spacing: 0) {
            switch model.connection {
            case .offline(let reason):
                // The last snapshot stays in the sidebar, dimmed; sessions
                // keep running in their shims.
                if model.settings.useExternalDaemon, !model.settings.sshHost.isEmpty {
                    RemoteOffline()
                } else {
                    offline(reason).frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            case .mismatch(let d, let a) where model.daemonElsewhere:
                EmptyState.remoteMismatch(daemon: d, app: a, host: model.remoteHost ?? model.settings.sshHost, version: model.mismatchedDaemon,
                                          openSettings: { model.settingsTab = .daemon; model.openSettings?() },
                                          update: { model.beginHostSetup(.update) },
                                          copySteps: { model.copyUpdateSteps() }, reconnect: { model.reconnect() })
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .mismatch(let d, let a):
                EmptyState.mismatch(daemon: d, app: a, external: model.settings.useExternalDaemon, restart: { model.restartDaemon() },
                                    openSettings: { model.settingsTab = .daemon; model.openSettings?() }, takeOver: { model.takeOverBundled() })
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            default:
                if model.status == nil {
                    // Connecting, before the first snapshot.
                    LaunchMark()
                } else if model.multi.isMultiple {
                    // Several workspaces selected in the tree.
                    MultiSelectionPlaceholder()
                } else {
                    switch model.view {
                    case .inbox: SessionView()
                    case .board: BoardView()
                    case .git: GitView()
                    case .activity: ActivityView()
                    }
                }
                // In the Inbox the result line sits in the session (ResultSlot).
                if model.view.narrows, let result = model.result, !result.hint {
                    ResultLine(message: result)
                        .padding(.horizontal, Space.s6)
                        .padding(.bottom, Space.s3)
                        .transition(.opacity)
                }
            }
        }
        // The peek over the content: the session behind fades,
        // the selection stays.
        .overlay(alignment: .top) {
            if model.peek.isOpen, model.view == .inbox {
                ZStack(alignment: .top) {
                    Palette.window.opacity(0.6).ignoresSafeArea().onTapGesture { model.peek.close() }
                    PeekPanel().padding(.top, Space.s5)
                }
                .transition(.opacity)
            }
        }
        .onChange(of: model.view) { _, v in
            if v != .inbox { model.peek.close(); model.acknowledgedNote = nil }
        }
    }
}

/// The toolbar's search field (`.searchable`): it filters the
/// inbox and the board; in the Inbox the sidebar also lists transcript hits
/// (`session.search`): ↑↓ move over them, ↩ opens one, Esc clears (the
/// system field's own cancel).
enum SearchKeys {
    /// Keys act on hits of the query as typed, never on an older answer.
    @MainActor static func hitsShown(_ model: AppModel) -> Bool {
        model.view == .inbox && model.transcriptSearch.phase == .done && !model.transcriptSearch.hits.isEmpty
    }

    /// ↩ in the field.
    @MainActor static func openSelectedHit(_ model: AppModel) {
        guard hitsShown(model) else { return }
        let search = model.transcriptSearch
        model.openHit(search.hits[min(search.hits.count - 1, search.selected ?? 0)])
    }

    /// ↑↓ while the main window's search field is being edited: the
    /// system field has no key hooks of its own, so a local monitor takes
    /// them, and only while hits show.
    @MainActor static func install(_ model: AppModel) -> Any? {
        NSEvent.addLocalMonitorForEvents(matching: .keyDown) { @MainActor [weak model] event in
            guard let model, event.modifierFlags.intersection([.command, .option, .control, .shift]).isEmpty,
                  [125, 126].contains(event.keyCode), editingSearch(), hitsShown(model) else { return event }
            model.transcriptSearch.move(event.keyCode == 125 ? 1 : -1)
            return nil
        }
    }

    /// The first responder is the field editor of the main window's
    /// search field.
    @MainActor static func editingSearch() -> Bool {
        guard let window = NSApp.keyWindow, window.identifier?.rawValue.hasPrefix("main") == true,
              let editor = window.firstResponder as? NSTextView else { return false }
        return editor.delegate is NSSearchField
    }

    /// `searchFocused` is the way in; should the toolbar bridge not pass it
    /// on (finding 5 with the old field), AppKit makes the window's search
    /// field the first responder, found by its class, not its placeholder,
    /// so it holds in every language.
    @MainActor static func focusFallback() {
        Task { @MainActor in
            guard !editingSearch(),
                  let window = NSApp.keyWindow ?? NSApp.windows.first(where: { $0.identifier?.rawValue.hasPrefix("main") == true }),
                  let root = window.contentView?.superview ?? window.contentView else { return }
            @MainActor func find(_ v: NSView) -> NSSearchField? {
                if let f = v as? NSSearchField { return f }
                for sub in v.subviews { if let f = find(sub) { return f } }
                return nil
            }
            if let field = find(root) { window.makeFirstResponder(field) }
        }
    }
}


/// The items of the project pop-up beside the capsule
/// and of Go › Project, inline in a menu: All Projects, then every
/// project in the person's layout (the ungrouped, then a dim head per
/// group) with its counts in words as its sidebar row says them (“2 wait
/// · 1 working”, trailing as the item's badge). The Inbox is never narrowed, so there it reads All Projects
/// and a project picked opens its Board; All Projects widens.
struct ScopePicker: View {
    /// Passed in: the menu bar's commands have no environment.
    let model: AppModel

    var body: some View {
        Picker(selection: Binding(get: { model.narrowedProject?.id }, set: { model.narrow(to: $0) })) {
            Text("All Projects", comment: "Project pop-up and Go › Project: every project").tag(String?.none)
            Divider()
            // The person's order: the ungrouped first, then a dim head per
            // group (board 211).
            let layout = model.sidebarLayout
            ForEach(layout.ungrouped, id: \.id) { p in item(p) }
            ForEach(layout.groups, id: \.name) { g in
                Section(g.name) {
                    ForEach(g.projects, id: \.id) { p in item(p) }
                }
            }
        } label: {
            Text("Project", comment: "Toolbar: the project pop-up")
        }
    }
}

extension ScopePicker {
    private func item(_ p: ProjectSummary) -> some View {
        let words = ProjectRollup(rows: model.rows(of: p.id, matching: false)).words
        return Text(verbatim: p.name.isEmpty ? p.id : p.name)
            .badge(words.isEmpty ? nil : Text(verbatim: words))
            .tag(String?.some(p.id))
    }
}

extension EnvironmentValues {
    /// The gallery draws the window without the split view's glass.
    @Entry var galleryFlat = false
    /// The flat window's sidebar; off for the boards drawn with it hidden
    /// (⌃⌘S: 40, 44, 73).
    @Entry var gallerySidebar = true
}

/// Flexible space before the trailing group, weighted (2-window.md ›
/// Toolbar). macOS 26 pins the search field to the trailing
/// edge and puts a flexible space of its own before it; free space is
/// shared equally among the flexible spaces, so one space of ours left New
/// Workspace and Show Files halfway between the capsule and the search.
/// Eight of them leave the system's space a ninth: the group sits just
/// before the search (measured in the VM, ToolbarLayoutUITests).
struct TrailingWeight: ToolbarContent {
    var body: some ToolbarContent {
        ToolbarSpacer(.flexible)
        ToolbarSpacer(.flexible)
        ToolbarSpacer(.flexible)
        ToolbarSpacer(.flexible)
        ToolbarSpacer(.flexible)
        ToolbarSpacer(.flexible)
        ToolbarSpacer(.flexible)
        ToolbarSpacer(.flexible)
    }
}

/// The main window's search: the system's search field and what the query
/// does to the view.
private struct MainSearch: ViewModifier {
    @Environment(AppModel.self) private var model
    let prompt: Text
    let focused: FocusState<Bool>.Binding

    func body(content: Content) -> some View {
        @Bindable var model = model
        content
            // Board, Git and Activity sit beside the sidebar too: only ⌃⌘S, the
            // split view's own command, hides it. The system's search field: ⌘F,
            // the cancel button and VoiceOver come from macOS; ↩ opens the
            // selected transcript hit.
            .searchable(text: $model.search, placement: .toolbar, prompt: prompt)
            .searchFocused(focused)
            .onSubmit(of: .search) { SearchKeys.openSelectedHit(model) }
            // ⌘F (View › Search Sessions).
            .onReceive(NotificationCenter.default.publisher(for: .focusSearch)) { _ in
                focused.wrappedValue = true
                SearchKeys.focusFallback()
            }
            // The query filters the Inbox and the Board: typing in Git or
            // Activity shows the Board, in the same scope.
            .onChange(of: model.search) { _, q in if !q.isEmpty, model.view == .git || model.view == .activity { model.view = .board } }
    }
}

/// The scope per window: restored without a step back.
private struct ScopeRestore: ViewModifier {
    @Environment(AppModel.self) private var model
    @Environment(\.galleryFlat) private var flat
    @Binding var saved: String

    func body(content: Content) -> some View {
        content
            .onAppear {
                guard !flat, model.scope == nil, !saved.isEmpty else { return }
                model.quietly { model.scope = saved }
            }
            .onChange(of: model.scope) { _, v in if !flat { saved = v ?? "" } }
    }
}

/// ↑↓ over transcript hits while the search field has focus: the key
/// monitor lives as long as the window's content.
private struct SearchKeysMonitor: ViewModifier {
    @Environment(AppModel.self) private var model
    @Binding var keys: Any?

    func body(content: Content) -> some View {
        content
            .onAppear { if keys == nil { keys = SearchKeys.install(model) } }
            .onDisappear {
                if let keys { NSEvent.removeMonitor(keys) }
                keys = nil
            }
    }
}

/// The selected workspace per window.
private struct SelectionRestore: ViewModifier {
    @Environment(AppModel.self) private var model
    @Environment(\.galleryFlat) private var flat
    @Binding var saved: String

    func body(content: Content) -> some View {
        content
            .onAppear {
                // The gallery stages the selection itself.
                guard !flat else { return }
                if !saved.isEmpty, model.selection == nil { model.selection = .entry(saved) }
            }
            .onChange(of: model.selectedRow?.ref) { _, v in if let v { saved = v } }
    }
}

/// The files sidebar per window (open in the Inbox, on the Board, its
/// width) and the narrow-window rules when it or the left sidebar opens.
private struct FilesSidebarRestore: ViewModifier {
    @Environment(AppModel.self) private var model
    @Environment(\.galleryFlat) private var flat
    @Binding var windowWidth: CGFloat
    let columns: NavigationSplitViewVisibility
    @Binding var savedInbox: Bool
    @Binding var savedBoard: Bool
    @Binding var savedWidth: Double
    @Binding var ideal: CGFloat?
    let narrow: (FilesLayout.Change) -> Void

    func body(content: Content) -> some View {
        content
            .onAppear {
                guard !flat else { return }
                // Restoring is not opening: a narrow window keeps its left
                // sidebar and starts with files closed.
                let w = windowWidth > 0 ? windowWidth : NSApp.windows.first { $0.identifier?.rawValue.hasPrefix("main") == true }?.frame.width ?? 0
                let narrow = w > 0 && w < FilesLayout.narrowWidth && columns != .detailOnly
                model.filesSidebarInbox = savedInbox && !narrow
                model.filesSidebarBoard = savedBoard && !narrow
                if ideal == nil { ideal = min(FilesLayout.maxWidth, max(FilesLayout.minWidth, CGFloat(savedWidth))) }
            }
            .onChange(of: model.filesSidebarInbox) { _, v in if !flat { savedInbox = v } }
            .onChange(of: model.filesSidebarBoard) { _, v in if !flat { savedBoard = v } }
            .onChange(of: model.filesSidebarOpen) { _, open in if open { narrow(.files) } }
            .onChange(of: columns) { _, c in if c != .detailOnly { narrow(.sidebar) } }
    }
}

/// ssh's questions on the app's own connection to a remote daemon (board
/// 115): the host key sheet, and the security key panel over the window.
private struct RemoteConnectionHost: ViewModifier {
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        let tunnel = model.tunnel
        content
            .sheet(item: Binding(get: { tunnel.hostKeyQuestion }, set: { if $0 == nil { tunnel.answerHostKey(trust: false) } })) { q in
                HostKeySheet(host: tunnel.host, question: q) { tunnel.answerHostKey(trust: $0) }
            }
            // A link to a port outside the workspace's own (board 523).
            .sheet(item: Binding(get: { model.remotePorts.asking }, set: { if $0 == nil { model.remotePorts.finish(forward: false) } })) { ask in
                ForwardPortSheet(ask: ask) { model.remotePorts.finish(forward: $0) }
            }
            .overlay(alignment: .top) {
                if let p = tunnel.presence {
                    SecurityKeyPanel(host: tunnel.host, presence: p) { tunnel.cancelPresence() }
                        .padding(.top, Space.s5)
                        .transition(.opacity)
                }
            }
    }
}

/// The main window's sheets and its confirmation alert.
private struct MainSheets: ViewModifier {
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        @Bindable var model = model
        content
            .sheet(isPresented: $model.showNewProject) { NewProjectSheet() }
            .sheet(isPresented: Binding(get: { model.archiveRef != nil }, set: { if !$0 { model.archiveRef = nil } })) {
                ArchiveSheet(ref: model.archiveRef ?? "")
            }
            .sheet(isPresented: $model.showPrune) { PruneSheet() }
            .modifier(ArchiveSheetHost())
            .sheet(isPresented: $model.showUninstall) { UninstallSheet() }
            .sheet(item: $model.hitPeek) { HitPeekSheet(hit: $0) }
            .sheet(isPresented: Binding(get: { model.commitRef != nil }, set: { if !$0 { model.commitRef = nil } })) {
                CommitSheet(ref: model.commitRef ?? "")
            }
            .sheet(isPresented: Binding(get: { model.pushRef != nil }, set: { if !$0 { model.pushRef = nil } })) {
                PushSheet(ref: model.pushRef ?? "")
            }
            // A confirmation asked from a Diff window shows there.
            .alert(Text(verbatim: model.pendingConfirm?.title ?? String(localized: "Confirm")),
                   isPresented: Binding(get: { model.pendingConfirm != nil && model.pendingConfirm?.origin == nil },
                                        set: { if !$0 { model.pendingConfirm = nil } }),
                   presenting: model.pendingConfirm) { pending in
                Button("Cancel", role: .cancel) {}
                Button(role: pending.destructive ? .destructive : nil) { Task { await pending.resend() } } label: {
                    Text(verbatim: pending.button ?? String(localized: "Continue"))
                }
                .disabled(pending.blocked != nil)
            } message: { pending in
                Text(verbatim: [pending.message, pending.blocked].compactMap { $0 }.joined(separator: "\n\n"))
            }
    }
}
