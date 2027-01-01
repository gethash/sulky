import AppKit
import QuickLook
import SulkyKit
import SwiftUI

// The files sidebar: the window's trailing column, the system's inspector,
// `files-w` wide (260–420), on the `sidebar` ground. Changes · Agent · All
// over the selected workspace; a row opens as a tab beside Chat
// (FileTabsHost.swift).
//
// The interface the lenses and the header chips use:
//
// - `ChangesLens(row:)` (ChangesLens.swift) and `AgentLens(row:)`
//   (AgentLens.swift) are the Changes and Agent lenses' content; this file
//   draws the lens picker above them and the foot below. Each takes the
//   workspace's `BoardRow` and reads `model.files` (`FileBrowserModel`).
// - A row opens a tab with `model.files.openTab(_:keep:)`:
//   `FileTab.file(repo:path:)` a file's preview, `.filePatch(repo:path:)`
//   its patch against the base, `.commit(repo:sha:)` one commit's patch.
//   `repo` is the repo's id, short name or path (`FileBrowserModel.resolve`).
//   `keep: false` is a single click (a preview tab the next click
//   replaces), `keep: true` a double click.
// - `model.files.showSidebar(lens:)` opens the sidebar, on a lens when one
//   is given: the Branch and PR chips pass `.changed`.
// - `model.files.closeTab()`, `showChat()`, `keepTab()` and `activeTab`
//   are the tab row's; `filesSidebarOpen` and `toggleFilesSidebar()` the
//   window's.

extension AppModel {
    /// The files sidebar exists here: the Inbox and the Board, narrowed or
    /// not (where it follows the selected card); not in Git or Activity.
    var filesAvailable: Bool {
        switch view {
        case .inbox, .board: true
        case .git, .activity: false
        }
    }

    /// The files sidebar of the view shown is open.
    var filesSidebarOpen: Bool {
        get { filesAvailable && (view == .inbox ? filesSidebarInbox : filesSidebarBoard) }
        set {
            if view == .inbox { filesSidebarInbox = newValue } else { filesSidebarBoard = newValue }
        }
    }

    /// ⌥⌘I, the toolbar's `sidebar.right`.
    func toggleFilesSidebar() {
        filesSidebarOpen.toggle()
    }

    /// A workspace is open: ⌘P, ⇧⌘F and ⇧⌘E work.
    var canShowFiles: Bool { selectedRef != nil && selectedRow != nil }

    /// A file tab is in front of Chat in the shown workspace.
    var fileTabInFront: Bool {
        guard view == .inbox, creating == nil, let ref = session.row?.ref, files.ref == ref else { return false }
        return files.activeTab != nil
    }

    /// The sidebar's tree or a tab's preview has focus: scope `.files`
    /// (lenses `1`–`4`, ⌥↩). Read when a key arrives, so nothing has to
    /// track focus.
    var filesHaveFocus: Bool {
        guard filesSidebarOpen || fileTabInFront, let r = NSApp?.keyWindow?.firstResponder else { return false }
        return r is FilePreviewTextView || (r as? NSView)?.identifier?.rawValue == FilesSidebar.outlineID
    }

    /// ⇧⌘E: the sidebar opens (from a view without one, in the Inbox) and
    /// its tree takes the keys.
    func focusFileTree() {
        // From Git or Activity: the Board of the same scope.
        if !filesAvailable { view = .board }
        filesSidebarOpen = true
        FileTreeFocus.request()
    }

    /// ⌘P: its list hangs in the workspace's middle, in the Inbox.
    func showFileTabs() {
        view = .inbox
        if let ref = selectedRef { files.follow(ref: ref) }
    }

    /// ⌥⌘1–⌥⌘4: the sidebar on a lens.
    func showFilesLens(_ lens: FileLens) {
        if !filesAvailable { view = .board }
        files.showSidebar(lens: lens)
    }

    /// ⇧⌘F: the sidebar on the Search lens, also when it was
    /// closed, its field focused with its words selected.
    func searchInFiles() {
        if !filesAvailable { view = .board }
        files.openGrep()
    }

    /// ⌃⌘G and ⌃⇧⌘G: the shown workspace's search has hits.
    var canStepSearchHits: Bool {
        canShowFiles && files.ref == selectedRef && files.canStepHits
    }

    /// ⌥⌘F: the Agent lens with its filter's menu open. The
    /// lens may appear only now, so the menu opens a moment later.
    func openAgentFilter() {
        showFilesLens(.agent)
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(80))
            NotificationCenter.default.post(name: .openAgentFilter, object: nil)
        }
    }
}

/// Moves the keys into the sidebar's tree once it is on screen (⇧⌘E opens
/// the sidebar first, so the outline may come a moment later).
enum FileTreeFocus {
    @MainActor static func request() {
        Task { @MainActor in
            for _ in 0..<10 {
                if focus() { return }
                try? await Task.sleep(for: .milliseconds(50))
            }
        }
    }

    @MainActor private static func focus() -> Bool {
        guard let window = NSApp.windows.first(where: { $0.identifier?.rawValue.hasPrefix("main") == true && $0.isVisible }),
              let root = window.contentView else { return false }
        @MainActor func find(_ v: NSView) -> NSView? {
            if v.identifier?.rawValue == FilesSidebar.outlineID { return v }
            for sub in v.subviews { if let f = find(sub) { return f } }
            return nil
        }
        guard let outline = find(root) else { return false }
        window.makeKeyAndOrderFront(nil)
        return window.makeFirstResponder(outline)
    }
}

/// What the main window keeps loading for the selected workspace, whether
/// the sidebar is open or not: what the agent saw (the stale card), and
/// again when the diff changes, the agent sees more or a turn ends.
struct FilesFollow: ViewModifier {
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        let files = model.files
        let row = model.selectedRow
        // The keys typed apart: inferred inside the chain they cost the
        // type checker seconds.
        let ref: String? = row?.ref
        let diffs: [RepoDiff] = row.map { model.diff(for: $0.ref) } ?? []
        let filesRead: Int = row?.session?.filesRead ?? 0
        let state: String = row?.session?.state ?? ""
        content
            .task(id: ref) {
                guard let row, !files.staged else { return }
                files.follow(ref: row.ref)
            }
            .onChange(of: diffs) { if files.ref == row?.ref { files.refresh() } }
            .onChange(of: filesRead) {
                guard files.ref == row?.ref else { return }
                files.refresh(changes: false)
                // An edit the agent finished shows on the Timeline.
                files.timeline.refresh()
            }
            .onChange(of: state) { old, new in
                if files.ref == row?.ref, FileBrowsing.turnEnded(old, new) {
                    files.refresh()
                    // The agent may have committed.
                    files.gitLog.refresh()
                    files.timeline.refresh()
                }
            }
            .modifier(FilesNotifications(files: files))
    }
}

/// The menu's file commands that reach the files sidebar as notifications.
private struct FilesNotifications: ViewModifier {
    let files: FileBrowserModel

    func body(content: Content) -> some View {
        content
            .onReceive(NotificationCenter.default.publisher(for: .addFileReference)) { _ in files.addReference() }
            .onReceive(NotificationCenter.default.publisher(for: .showChat)) { _ in files.showChat() }
    }
}

/// The trailing column: the lens picker, the lens, and
/// in a git workspace the foot with the sum against the base and the Diff
/// window's ⌘D, on the window's foot line.
struct FilesSidebar: View {
    @Environment(AppModel.self) private var model

    static let outlineID = "files.browser.tree"

    var body: some View {
        Group {
            if let history = model.history, model.view == .inbox {
                // An archived workspace's runs, turns and commits.
                HistoryChanges(history: history).id(history.id)
            } else if let row = model.selectedRow {
                content(row)
                    .task(id: row.ref) {
                        model.files.show(ref: row.ref)
                        // The turn numbers of the context line and the gutter.
                        if model.session.turnFacts.isEmpty, !model.files.staged, model.session.row?.ref == row.ref { await model.session.loadHistory() }
                    }
            } else {
                Text("Select a workspace to see its files", comment: "Files sidebar: nothing selected")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .multilineTextAlignment(.center)
                    .padding(Space.s4)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(Palette.sidebar)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("files.sidebar")
    }

    private func content(_ row: BoardRow) -> some View {
        @Bindable var files = model.files
        let diffs = model.diff(for: row.ref)
        return VStack(spacing: 0) {
            // The lens control from one surface line to the
            // other, 8 above and 8 under it.
            lensBar(row, browser: files, diffs: diffs, loaded: model.diffLoaded(for: row.ref))
                .padding(.horizontal, Layout.lensSurface)
                .padding(.vertical, Space.s2)
            Group {
                switch files.lens {
                case .changed: ChangesLens(row: row)
                case .agent: AgentLens(row: row)
                case .all: TimelineSplit(row: row) { FileLensTree(row: row) }
                case .search: FileSearchLens(row: row)
                }
            }
            // The lens takes the height, so the foot stays on the bottom.
            .frame(maxHeight: .infinity, alignment: .top)
            // One foot line: the foot in every lens of a git workspace, so the
            // line never comes and goes as the lens changes; without git none.
            // The diff is the selected workspace's, loaded whatever the lens
            // (`AppModel. refreshDiff`), as the Changes count in the lens bar
            // needs.
            if row.workspace.hasGit {
                FilesFoot(row: row, diffs: diffs, loaded: model.diffLoaded(for: row.ref))
            }
        }
    }

    /// The lens control: the standard segments, each as
    /// wide as its words and count, stretched to the row; when the column
    /// is too narrow for them, a pop-up button that shows only the lens in
    /// use (“Search 1”; its menu has a separator before Search). Search is
    /// a magnifier with its hit count while it has hits (“200+” when cut
    /// off); it replaced the search button beside the capsule.
    private func lensBar(_ row: BoardRow, browser: FileBrowserModel, diffs: [RepoDiff], loaded: Bool) -> some View {
        @Bindable var files = browser
        let hits = files.grepHits.isEmpty || files.grepQuery.isEmpty ? "" : "\(files.grepHits.count)" + (files.grepTruncated ? "+" : "")
        // Without git there is nothing to compare: no Changes.
        // The count stays out until the first diff has arrived (0 reads as
        // "no changes").
        let changes = row.workspace.hasGit
            ? FileBrowsing.changedCount(diffs, loaded: loaded).map {
                String(localized: "Changes \($0)", comment: "Files lens: the patch against the base branch, with the count of files")
            } ?? String(localized: "Changes", comment: "Files: the Changes lens (⌥⌘1, key 1)") : nil
        let agent = String(localized: "Agent \(files.agentCount)", comment: "Files lens: what the agent read or edited this session, with the count")
        let all = String(localized: "All", comment: "Files lens: the whole tree")
        let search = String(localized: "Search \(hits)", comment: "Files lens: the search in the files' contents, with the count of hits (none while it has none)")
        typealias S = SegmentBar<FileLens>.Segment
        let segments = (changes.map { [S(value: .changed, title: $0)] } ?? [])
            + [S(value: .agent, title: agent), S(value: .all, title: all),
               S(value: .search, title: search, image: Self.searchSegment(hits, voice: search), separated: true)]
        return SegmentBar(segments: segments, selection: $files.lens,
                          label: Text("Lens", comment: "Files: the lens capsule for VoiceOver"), identifier: "files.lens")
    }

    /// The Search segment's content: `magnifyingglass` and, while there
    /// are hits, their count in 11 pt, as a template image the segment
    /// tints like its words (a segment shows a text or an image, not both).
    static func searchSegment(_ count: String, voice: String = "") -> NSImage {
        let config = NSImage.SymbolConfiguration(pointSize: 11, weight: .regular)
        guard let symbol = NSImage(systemSymbolName: "magnifyingglass", accessibilityDescription: nil)?.withSymbolConfiguration(config) else { return NSImage() }
        let text = NSAttributedString(string: count, attributes: [.font: NSFont.systemFont(ofSize: 11), .foregroundColor: NSColor.black])
        let gap: CGFloat = count.isEmpty ? 0 : 3
        let ts = count.isEmpty ? .zero : text.size()
        let s = symbol.size
        let image = NSImage(size: NSSize(width: ceil(s.width + gap + ts.width), height: ceil(max(s.height, ts.height))), flipped: false) { r in
            symbol.draw(in: NSRect(x: 0, y: (r.height - s.height) / 2, width: s.width, height: s.height))
            if !count.isEmpty { text.draw(at: NSPoint(x: s.width + gap, y: (r.height - ts.height) / 2)) }
            return true
        }
        image.isTemplate = true
        image.accessibilityDescription = voice
        return image
    }
}

/// The files sidebar's foot (one foot line): one `foot-h` row on the
/// window's foot line, “vs main · 6 files +36 −7” leading and a small
/// “⌘D” trailing that opens the Diff window (“Open in Its Own Window”).
struct FilesFoot: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    let diffs: [RepoDiff]
    /// The first diff has arrived; before it the foot names no files.
    let loaded: Bool

    var body: some View {
        let stats = diffs.flatMap(\.numstat)
        let bases = Set(row.workspace.repos.filter(\.isGit).map(\.base).filter { !$0.isEmpty })
        let base = bases.count == 1 ? bases.first! : String(localized: "base", comment: "Files sidebar foot: the base branch when the repos differ")
        HStack(spacing: 6) {
            HStack(spacing: 6) {
                if loaded {
                    Text("vs \(base) · \(stats.count) files", comment: "Files sidebar foot: the changes against the base branch")
                        .foregroundStyle(Palette.dim)
                        .truncationMode(.tail)
                    Text(verbatim: "+\(stats.reduce(0) { $0 + $1.added })").foregroundStyle(Palette.add)
                        .fixedSize().layoutPriority(1)
                    Text(verbatim: "−\(stats.reduce(0) { $0 + $1.deleted })").foregroundStyle(Palette.del)
                        .fixedSize().layoutPriority(1)
                } else {
                    Text("vs \(base)", comment: "Files sidebar foot: the base branch while the diff loads")
                        .foregroundStyle(Palette.dim)
                        .truncationMode(.tail)
                }
            }
            .lineLimit(1)
            .monospacedDigit()
            .accessibilityElement(children: .combine)
            Spacer(minLength: Space.s2)
            Button { model.showDiff(ref: row.ref) } label: {
                Text(verbatim: AppCommand.command(.diff).shortcut?.display ?? "")
                    .foregroundStyle(Palette.dim)
                    .frame(maxHeight: .infinity)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .fixedSize(horizontal: true, vertical: false)
            .help(Text("Open in Its Own Window", comment: "Files preview: the file's changes in the Diff window"))
            .accessibilityLabel(Text("Open in Its Own Window", comment: "Files preview: the file's changes in the Diff window"))
            .accessibilityIdentifier("files.openDiffWindow")
        }
        .font(.style(.meta))
        .padding(.horizontal, Space.s4)
        .frame(height: Layout.footH)
        // Its top line is the window's foot line, with the terminal strip's
        // and the sidebar's daemon row's.
        .overlay(alignment: .top) { FootLine() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("foot.files")
    }
}

// MARK: - The tree

/// A lens as today's tree (FileTree README): the filter field with its
/// options, then the outline – for All the repos, for Changes the changed
/// files, for Agent the files the agent saw, newest first. A click opens a
/// preview tab, a double click keeps it, ↩ opens; Space is Quick Look.
struct FileLensTree: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @State private var quickLook: URL?
    @State private var optionsAnchor = MenuAnchor.Box()

    var body: some View {
        @Bindable var files = model.files
        let diffs = model.diff(for: row.ref)
        let tree = files.tree(diffs: diffs, conflicts: model.status?.conflicts[row.ref] ?? [], editing: model.editingNow)
        let rows = files.rows(tree)
        let holding = Set(rows.first { $0.id == files.selected }?.ancestors ?? [])
        VStack(spacing: 0) {
            // A tool row from one surface line to the other, its
            // icon on the text line and its words on the rows' name line.
            HStack(spacing: 6) {
                Image(systemName: "line.3.horizontal.decrease").font(.system(size: 11)).foregroundStyle(Palette.dim)
                    .frame(width: 14)
                TextField(String(localized: "Filter by name", comment: "File tree filter field: narrows the lens's rows by file name"), text: $files.filter)
                    .textFieldStyle(.plain)
                    .font(.style(.body))
                // A plain button with its menu: a borderless Menu pads its
                // symbol and would end 4 pt short of the text line.
                Button {
                    let menu = NSMenu()
                    let item = MenuAnchor.item(String(localized: "Show Ignored Folders", comment: "Files: filter options")) { files.showIgnored.toggle() }
                    item.state = files.showIgnored ? .on : .off
                    menu.addItem(item)
                    if let v = optionsAnchor.view { menu.popUp(positioning: nil, at: NSPoint(x: 0, y: v.bounds.maxY + 4), in: v) }
                } label: {
                    Image(systemName: "ellipsis.circle").font(.system(size: 13)).foregroundStyle(Palette.dim)
                }
                .buttonStyle(.plain)
                .background(MenuAnchor(box: optionsAnchor))
                .help(Text("Filter options", comment: "Files: the filter options button"))
                .accessibilityLabel(Text("Filter options", comment: "Files: the filter options button"))
            }
            .padding(.horizontal, Layout.lensText - Layout.lensSurface)
            .frame(height: 26)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
            .padding(.horizontal, Layout.lensSurface)
            FilterHints()
                .padding(.horizontal, Layout.lensText)
                .padding(.top, Space.s1)
                .padding(.bottom, Space.s2)
            if rows.isEmpty {
                Text(emptyText(tree))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, Layout.lensText)
                    .padding(.vertical, Space.s1)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            } else {
                ScrollView {
                    FileOutline(rows: rows, expanded: files.expanded, selected: files.selected, rowHeight: FileTreeView.rowH,
                                content: { n in FileTreeRow(content: content(n, tree: tree, holding: holding)) },
                                actions: actions(tree), outlineID: FilesSidebar.outlineID)
                        .padding(.horizontal, Layout.lensSurface)
                        .padding(.bottom, Space.s2)
                }
            }
        }
        .quickLookPreview($quickLook)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Files of \(row.workspace.displayTitle)", comment: "File tree for VoiceOver"))
    }

    private func emptyText(_ tree: FileTree) -> String {
        switch model.files.lens {
        case .changed: String(localized: "No changes against the base branch", comment: "Files: the Changes lens is empty")
        case .agent: String(localized: "The agent has not read or edited a file yet", comment: "Files: the Agent lens is empty")
        case .all, .search: model.files.filter.isEmpty ? String(localized: "Loading…", comment: "Files: the tree loads")
            : String(localized: "No file matches the filter", comment: "Files: the filter hides every row")
        }
    }

    typealias Node = FileTree.Node

    /// A row: the tree's markers plus what the agent saw.
    private func content(_ n: Node, tree: FileTree, holding: Set<String>) -> FileTreeRow.Content {
        let files = model.files
        var c = FileTreeView.content(n, tree: tree, holding: holding, expanded: files.expanded.contains(n.id), scope: .base)
        // A top-level chevron on the text line, the trailing
        // marks ending on it.
        c.lead = Layout.lensText - Layout.lensSurface
        c.trail = Layout.lensText - Layout.lensSurface
        guard !n.dir else { return c }
        if let s = files.seen(n.id) {
            c.read = !s.stale
            c.stale = s.stale
        } else if let e = entry(n) {
            c.read = e.read && !e.stale
            c.stale = e.stale
        }
        if files.lens == .agent {
            let dir = (n.path as NSString).deletingLastPathComponent
            let repo = row.workspace.repos.count > 1 ? repoShortName(n.repo.repoId, path: n.repo.path) : ""
            c.detail = [repo, dir].filter { !$0.isEmpty }.joined(separator: "/")
        }
        if c.read { c.voice += ", " + String(localized: "in the agent's context", comment: "File tree for VoiceOver") }
        if c.stale { c.voice += ", " + String(localized: "changed since the agent last saw it", comment: "File tree for VoiceOver") }
        return c
    }

    /// The listing's entry of a row (its read marks).
    private func entry(_ n: Node) -> FileEntry? {
        let dir = (n.path as NSString).deletingLastPathComponent
        return model.files.children[FileTree.key(n.repo.path, dir)]?.first { $0.path == n.path }
    }

    private func actions(_ tree: FileTree) -> FileOutline.Actions {
        let files = model.files
        return FileOutline.Actions(
            select: { files.select($0) },
            setExpanded: { files.setExpanded($0, $1) },
            click: { n in
                if n.dir { files.setExpanded(n, !files.expanded.contains(n.id)) } else { open(n, tree: tree, keep: false) }
            },
            doubleClick: { n in if !n.dir { open(n, tree: tree, keep: true) } },
            activate: { n in
                if n.dir { files.setExpanded(n, !files.expanded.contains(n.id)) } else { open(n, tree: tree, keep: false) }
            },
            quickLook: { n in
                guard !n.dir else { return false }
                guard model.filesAreLocal else {
                    model.quickLookRemote(ref: row.ref, repo: n.repo, path: n.path)
                    return true
                }
                quickLook = URL(fileURLWithPath: FileTreeView.absolute(n))
                return true
            },
            menu: { n in
                n.dir ? folderMenu(n)
                    : FileTreeView.fileMenu(n, changed: !tree.letter(n).isEmpty, row: row, model: model, relativePath: false) { repo, path in
                        let changed = tree.changed(repo).contains { $0.path == path }
                        files.openTab(changed ? .filePatch(repo: repo.path, path: path) : .file(repo: repo.path, path: path), keep: true)
                    }
            },
            url: { model.filesAreLocal ? URL(fileURLWithPath: FileTreeView.absolute($0)) : nil },
            promise: model.filesAreLocal ? nil : { n in model.remoteDrag(ref: row.ref, repo: n.repo, path: n.path, dir: n.dir) },
            key: { e, _ in lensKey(e) })
    }

    /// `1`–`4` while the tree has focus (scope `.files`, single keys on);
    /// Esc brings Chat back in front of a file tab.
    private func lensKey(_ e: NSEvent) -> Bool {
        if e.keyCode == 53, e.modifierFlags.intersection([.command, .option, .control, .shift]).isEmpty, model.fileTabInFront {
            model.files.showChat()
            return true
        }
        guard model.settings.singleKeyShortcuts,
              e.modifierFlags.intersection(.deviceIndependentFlagsMask).subtracting([.numericPad, .function]).isEmpty,
              let chars = e.characters, let c = AppCommand.forKey(chars, scopes: [.files]), c.isEnabled(model) else { return false }
        c.run(model)
        return true
    }

    /// A file as a tab beside Chat: in Changes a changed file's patch,
    /// otherwise its preview (File | Diff vs main switches).
    private func open(_ n: Node, tree: FileTree, keep: Bool) {
        let changed = tree.changed(n.repo).contains { $0.path == n.path }
        let tab: FileTab = model.files.lens == .changed && changed ? .filePatch(repo: n.repo.path, path: n.path) : .file(repo: n.repo.path, path: n.path)
        model.files.openTab(tab, keep: keep)
    }

    private func folderMenu(_ n: Node) -> [FileOutline.MenuEntry] {
        let files = model.files
        var out: [FileOutline.MenuEntry] = [
            .item(String(localized: "Show Ignored Folders", comment: "Files: filter options"), on: files.showIgnored) { files.showIgnored.toggle() },
            .separator,
            .item(String(localized: "Copy Path", comment: "Menu"), shortcut: AppCommand.command(.copyPath).shortcut) { FileTreeView.copy(FileTreeView.absolute(n)) },
        ]
        if !n.path.isEmpty {
            out.append(.item(String(localized: "Copy Relative Path", comment: "File tree menu")) { FileTreeView.copy(n.path) })
        }
        if model.filesAreLocal {
            out.append(.item(String(localized: "Reveal in Finder", comment: "File tree menu")) { FileTreeView.reveal(n) })
        }
        return out
    }
}

/// Under the Filter field: the other way to find a file,
/// a click away – “⇧⌘F searches names and contents” (the Search lens) – so
/// the field reads as what it is, a filter by name.
struct FilterHints: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        let c = AppCommand.command(.searchInFiles)
        Button { c.run(model) } label: {
            Text(verbatim: (c.shortcut?.display ?? "") + " "
                + String(localized: "searches names and contents", comment: "Files filter field: ⇧⌘F opens the Search lens, which finds file names and contents"))
                .foregroundStyle(Palette.dim)
                .underline(true, color: Palette.lineStrong)
        }
        .buttonStyle(.plain)
        .help(Text(verbatim: c.tooltip))
        .accessibilityLabel(Text(c.title))
        .font(.style(.meta))
        .lineLimit(1)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

extension Foundation.Notification.Name {
    /// Esc in a tab's preview: back to Chat.
    static let showChat = Foundation.Notification.Name("io.sulky.showChat")
}
